#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
_EV_TMP_WT=""
_EV_COPIED_TEST=""
_EV_STAGE_DIR=""
_EV_TMP_INDEX=""

cleanup_all() {
  if [[ -n "$_EV_COPIED_TEST" && -f "$_EV_COPIED_TEST" ]]; then
    rm -f "$_EV_COPIED_TEST"
  fi
  if [[ -n "$_EV_TMP_WT" && -d "$_EV_TMP_WT" ]]; then
    git -C "$ROOT" worktree remove --force "$_EV_TMP_WT" >/dev/null 2>&1 || rm -rf "$_EV_TMP_WT"
  fi
  if [[ -n "$_EV_STAGE_DIR" && -d "$_EV_STAGE_DIR" ]]; then
    rm -rf "$_EV_STAGE_DIR"
  fi
  if [[ -n "$_EV_TMP_INDEX" && -f "$_EV_TMP_INDEX" ]]; then
    rm -f "$_EV_TMP_INDEX"
  fi
}
trap cleanup_all EXIT

usage() {
  cat <<'EOF'
Usage: ./scripts/pr-evidence.sh <command> [options]

Captures, converts, and publishes UI PR evidence (before/after screenshots and
interaction screen recordings) to an orphan GitHub branch (`pr-evidence`) so
PR descriptions render durable inline images and animated recordings without
polluting `main`'s git history.

Commands:
  capture   Run a macOS screenshot/video capture test on the working tree or a git ref
  crop      Crop a PNG image (`W:H:X:Y`) for focused before/after close-ups
  gif       Convert an MP4/MOV recording to a crisp palette-optimized GitHub GIF
  upload    Publish screenshots/recordings to `origin/pr-evidence` and print PR Markdown

Run `./scripts/pr-evidence.sh <command> -h` for command-specific options.
EOF
}

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "error: required tool '$1' is not installed" >&2
    exit 1
  fi
}

sanitize_name() {
  printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9._-]+/-/g; s/^-+//; s/-+$//'
}

resolve_github_repo() {
  local remote="$1"
  local url
  url="$(git -C "$ROOT" remote get-url "$remote")"
  # Supports https://github.com/owner/repo(.git) and git@github.com:owner/repo(.git)
  local slug
  slug="$(printf '%s' "$url" | sed -E 's#^https?://github\.com/##; s#^git@github\.com:##; s#\.git$##')"
  if [[ "$slug" != */* ]]; then
    echo "error: could not parse GitHub owner/repo from remote '$remote' ($url)" >&2
    exit 1
  fi
  printf '%s' "$slug"
}

convert_to_gif() {
  local in_file="$1"
  local out_file="$2"
  local fps="${3:-15}"
  local width="${4:-960}"
  local crop="${5:-}"
  local start="${6:-}"
  local duration="${7:-}"

  need_cmd ffmpeg
  mkdir -p "$(dirname "$out_file")"

  local vf=""
  if [[ -n "$crop" ]]; then
    vf="crop=${crop},"
  fi
  vf="${vf}fps=${fps},scale='min(${width},iw)':-1:flags=lanczos,split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3"

  local args=(-y -loglevel error)
  if [[ -n "$start" ]]; then
    args+=(-ss "$start")
  fi
  args+=(-i "$in_file")
  if [[ -n "$duration" ]]; then
    args+=(-t "$duration")
  fi
  args+=(-vf "$vf" -loop 0 "$out_file")

  ffmpeg "${args[@]}"
}

cmd_capture() {
  local ref=""
  local out_dir=""
  local run_regex=""
  local test_file=""
  local preview_mode=0
  local preview_platforms="macos"
  local use_vm=1

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --ref)
        ref="$2"; shift 2 ;;
      --out)
        out_dir="$2"; shift 2 ;;
      --run)
        run_regex="$2"; shift 2 ;;
      --test-file)
        test_file="$2"; shift 2 ;;
      --preview)
        preview_mode=1
        if [[ $# -ge 2 && "$2" != --* ]]; then
          preview_platforms="$2"; shift 2
        else
          shift
        fi
        ;;
      --no-vm)
        use_vm=0; shift ;;
      -h|--help)
        cat <<'EOF'
Usage: ./scripts/pr-evidence.sh capture [options]

Options:
  --ref <git-ref>          Capture in a temporary detached worktree at <git-ref> (e.g. origin/main, HEAD)
  --out <dir>              Host directory to copy captured evidence into (required)
  --preview [platforms]    Run TestPreviewPackOnMac (default platforms: macos)
  --run <TestRegex>        Run a specific `-target macos` test with PICA_EVIDENCE_DIR set
  --test-file <path>       Copy a Go test file into the temporary `--ref` worktree before running
  --no-vm                  Run directly on host macOS instead of the headless Tart VM
EOF
        return 0
        ;;
      *)
        echo "error: unknown capture option: $1" >&2
        exit 1 ;;
    esac
  done

  if [[ -z "$out_dir" ]]; then
    echo "error: capture requires --out <dir>" >&2
    exit 1
  fi
  if [[ "$preview_mode" -eq 0 && -z "$run_regex" ]]; then
    preview_mode=1
  fi
  if [[ "$use_vm" -eq 1 ]] && ! command -v tart >/dev/null 2>&1; then
    use_vm=0
  fi

  mkdir -p "$out_dir"
  out_dir="$(cd "$out_dir" && pwd)"

  local work_root="$ROOT"

  if [[ -n "$ref" ]]; then
    _EV_TMP_WT="$(mktemp -d "${TMPDIR:-/tmp}/pica-evidence-wt.XXXXXX")"
    echo "Creating temporary worktree for '$ref' at $_EV_TMP_WT ..." >&2
    git -C "$ROOT" worktree add --detach "$_EV_TMP_WT" "$ref" >/dev/null
    work_root="$_EV_TMP_WT"
    if [[ -n "$test_file" ]]; then
      local abs_tf="$test_file"
      [[ "$abs_tf" = /* ]] || abs_tf="$ROOT/$test_file"
      _EV_COPIED_TEST="$work_root/$(basename "$abs_tf")"
      cp "$abs_tf" "$_EV_COPIED_TEST"
    fi
  fi

  if [[ "$use_vm" -eq 1 ]]; then
    local rel_stage=".nsgo/evidence-stage"
    local host_stage="$work_root/$rel_stage"
    local vm_stage="/Volumes/My Shared Files/workspace/$rel_stage"
    rm -rf "$host_stage"
    mkdir -p "$host_stage"

    if [[ "$preview_mode" -eq 1 ]]; then
      "$work_root/scripts/test-vm.sh" exec env \
        PICA_PREVIEW_DIR="$vm_stage" \
        PICA_PREVIEW_PLATFORMS="$preview_platforms" \
        go tool nsgo test -target macos -run TestPreviewPackOnMac
    else
      "$work_root/scripts/test-vm.sh" exec env \
        PICA_EVIDENCE_DIR="$vm_stage" \
        go tool nsgo test -target macos -run "$run_regex"
    fi

    rm -rf "$out_dir"/*
    cp -R "$host_stage"/. "$out_dir"/
    rm -rf "$host_stage"
  else
    rm -rf "$out_dir"/*
    if [[ "$preview_mode" -eq 1 ]]; then
      (cd "$work_root" && env \
        PICA_PREVIEW_DIR="$out_dir" \
        PICA_PREVIEW_PLATFORMS="$preview_platforms" \
        go tool nsgo test -target macos -run TestPreviewPackOnMac)
    else
      (cd "$work_root" && env \
        PICA_EVIDENCE_DIR="$out_dir" \
        go tool nsgo test -target macos -run "$run_regex")
    fi
  fi

  echo "Captured evidence into $out_dir" >&2
}

cmd_crop() {
  if [[ $# -eq 1 && ( "$1" == "-h" || "$1" == "--help" ) ]]; then
    cat <<'EOF'
Usage: ./scripts/pr-evidence.sh crop <input.png> <output.png> <W:H:X:Y>
EOF
    return 0
  fi
  if [[ $# -ne 3 ]]; then
    echo "error: crop expects <input.png> <output.png> <W:H:X:Y>" >&2
    exit 1
  fi
  need_cmd ffmpeg
  mkdir -p "$(dirname "$2")"
  ffmpeg -y -loglevel error -i "$1" -vf "crop=$3" "$2"
  echo "Cropped $1 -> $2 ($3)" >&2
}

cmd_gif() {
  if [[ $# -lt 2 || "$1" == "-h" || "$1" == "--help" ]]; then
    cat <<'EOF'
Usage: ./scripts/pr-evidence.sh gif <input.mp4> <output.gif> [options]

Options:
  --fps <n>          Frame rate (default: 15)
  --width <px>       Maximum output width in pixels (default: 960)
  --crop <W:H:X:Y>   Optional crop rectangle before scaling
  --start <sec>      Optional start timestamp (seconds or HH:MM:SS)
  --duration <sec>   Optional duration to keep (seconds)
EOF
    [[ $# -eq 1 && ( "$1" == "-h" || "$1" == "--help" ) ]] && return 0
    exit 1
  fi
  local in_file="$1" out_file="$2"
  shift 2
  local fps=15 width=960 crop="" start="" duration=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --fps) fps="$2"; shift 2 ;;
      --width) width="$2"; shift 2 ;;
      --crop) crop="$2"; shift 2 ;;
      --start) start="$2"; shift 2 ;;
      --duration) duration="$2"; shift 2 ;;
      *) echo "error: unknown gif option: $1" >&2; exit 1 ;;
    esac
  done
  convert_to_gif "$in_file" "$out_file" "$fps" "$width" "$crop" "$start" "$duration"
  echo "Encoded GIF $out_file ($(du -h "$out_file" | awk '{print $1}'))" >&2
}

cmd_upload() {
  local pairs=()
  local shots=()
  local videos=()
  local pair_count=0
  local shot_count=0
  local video_count=0
  local slug=""
  local branch="pr-evidence"
  local remote="origin"
  local fps=15
  local width=960
  local dry_run=0

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --pair)
        pairs+=("$2"); pair_count=$((pair_count + 1)); shift 2 ;;
      --shot)
        shots+=("$2"); shot_count=$((shot_count + 1)); shift 2 ;;
      --video)
        videos+=("$2"); video_count=$((video_count + 1)); shift 2 ;;
      --slug)
        slug="$2"; shift 2 ;;
      --branch)
        branch="$2"; shift 2 ;;
      --remote)
        remote="$2"; shift 2 ;;
      --fps)
        fps="$2"; shift 2 ;;
      --width)
        width="$2"; shift 2 ;;
      --dry-run)
        dry_run=1; shift ;;
      -h|--help)
        cat <<'EOF'
Usage: ./scripts/pr-evidence.sh upload [options]

Publishes UI evidence to an orphan GitHub branch (`pr-evidence` by default)
without modifying the working tree or `main`, and prints GitHub-ready Markdown
using immutable commit-SHA URLs.

Options:
  --pair  "Title=before:after"   Side-by-side Before / After table (PNG/JPG/GIF/MP4)
  --shot  "Title=path"           Single screenshot or GIF
  --video "Title=path"           Recording (MP4/MOV auto-converted to inline GIF + MP4 link)
  --slug  <name>                 Folder under the evidence branch (default: <branch>-<timestamp>)
  --branch <name>                Orphan branch name (default: pr-evidence)
  --remote <name>                Git remote (default: origin)
  --fps   <n>                    GIF FPS when converting MP4/MOV (default: 15)
  --width <px>                   Max GIF width when converting MP4/MOV (default: 960)
  --dry-run                      Convert & print Markdown without pushing
EOF
        return 0
        ;;
      *)
        echo "error: unknown upload option: $1" >&2
        exit 1 ;;
    esac
  done

  if [[ $((pair_count + shot_count + video_count)) -eq 0 ]]; then
    echo "error: upload requires at least one --pair, --shot, or --video" >&2
    exit 1
  fi

  local repo
  repo="$(resolve_github_repo "$remote")"
  if [[ -z "$slug" ]]; then
    local cur_branch
    cur_branch="$(git -C "$ROOT" branch --show-current || true)"
    [[ -n "$cur_branch" ]] || cur_branch="ui-evidence"
    slug="$(sanitize_name "$cur_branch")-$(date +%Y%m%d-%H%M%S)"
  else
    slug="$(sanitize_name "$slug")"
  fi

  _EV_STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/pica-evidence-upload.XXXXXX")"
  _EV_TMP_INDEX="$(mktemp "${TMPDIR:-/tmp}/pica-evidence-index.XXXXXX")"
  rm -f "$_EV_TMP_INDEX"
  local stage_dir="$_EV_STAGE_DIR"
  local tmp_index="$_EV_TMP_INDEX"

  # Collect files to upload as "repo_rel_path|local_path".
  local upload_entries=()
  local file_seq=0
  local staged_rel=""
  stage_asset() {
    local src="$1"
    local label="$2"
    if [[ ! -f "$src" ]]; then
      echo "error: evidence file not found: $src" >&2
      exit 1
    fi
    file_seq=$((file_seq + 1))
    local ext="${src##*.}"
    ext="$(printf '%s' "$ext" | tr '[:upper:]' '[:lower:]')"
    local base
    base="$(printf '%02d-%s.%s' "$file_seq" "$(sanitize_name "$label")" "$ext")"
    staged_rel="$slug/$base"
    upload_entries+=("$staged_rel|$src")
  }

  # Stage media and build Markdown descriptors using __SHA__ placeholder.
  local md_blocks=()

  if [[ "$pair_count" -gt 0 ]]; then
    for spec in "${pairs[@]}"; do
      local title="${spec%%=*}"
      local rest="${spec#*=}"
      local before_src="${rest%%:*}"
      local after_src="${rest#*:}"
      if [[ "$spec" != *=* || "$rest" != *:* ]]; then
        echo "error: --pair must be 'Title=before:after', got: $spec" >&2
        exit 1
      fi
      local before_ext="${before_src##*.}" after_ext="${after_src##*.}"
      before_ext="$(printf '%s' "$before_ext" | tr '[:upper:]' '[:lower:]')"
      after_ext="$(printf '%s' "$after_ext" | tr '[:upper:]' '[:lower:]')"

      local before_display="$before_src" after_display="$after_src"
      if [[ "$before_ext" == "mp4" || "$before_ext" == "mov" ]]; then
        before_display="$stage_dir/pair-before-${file_seq}.gif"
        convert_to_gif "$before_src" "$before_display" "$fps" "$width"
      fi
      if [[ "$after_ext" == "mp4" || "$after_ext" == "mov" ]]; then
        after_display="$stage_dir/pair-after-${file_seq}.gif"
        convert_to_gif "$after_src" "$after_display" "$fps" "$width"
      fi

      local b_rel a_rel
      stage_asset "$before_display" "${title}-before"
      b_rel="$staged_rel"
      stage_asset "$after_display" "${title}-after"
      a_rel="$staged_rel"
      md_blocks+=("$(cat <<EOF
### ${title}

| Before | After |
| :---: | :---: |
| ![${title} — Before](https://github.com/${repo}/blob/__SHA__/${b_rel}?raw=true) | ![${title} — After](https://github.com/${repo}/blob/__SHA__/${a_rel}?raw=true) |
EOF
)")
    done
  fi

  if [[ "$shot_count" -gt 0 ]]; then
    for spec in "${shots[@]}"; do
      local title="${spec%%=*}"
      local src="${spec#*=}"
      if [[ "$spec" != *=* ]]; then
        echo "error: --shot must be 'Title=path', got: $spec" >&2
        exit 1
      fi
      stage_asset "$src" "$title"
      local rel="$staged_rel"
      md_blocks+=("$(cat <<EOF
### ${title}

![${title}](https://github.com/${repo}/blob/__SHA__/${rel}?raw=true)
EOF
)")
    done
  fi

  if [[ "$video_count" -gt 0 ]]; then
    for spec in "${videos[@]}"; do
      local title="${spec%%=*}"
      local src="${spec#*=}"
      if [[ "$spec" != *=* ]]; then
        echo "error: --video must be 'Title=path', got: $spec" >&2
        exit 1
      fi
      local ext="${src##*.}"
      ext="$(printf '%s' "$ext" | tr '[:upper:]' '[:lower:]')"
      if [[ "$ext" == "mp4" || "$ext" == "mov" ]]; then
        local ext_upper
        ext_upper="$(printf '%s' "$ext" | tr '[:lower:]' '[:upper:]')"
        local gif_tmp="$stage_dir/video-${file_seq}.gif"
        convert_to_gif "$src" "$gif_tmp" "$fps" "$width"
        local gif_rel mp4_rel
        stage_asset "$gif_tmp" "$title"
        gif_rel="$staged_rel"
        stage_asset "$src" "$title"
        mp4_rel="$staged_rel"
        md_blocks+=("$(cat <<EOF
### ${title}

![${title}](https://github.com/${repo}/blob/__SHA__/${gif_rel}?raw=true)

[Download full-resolution recording (${ext_upper})](https://github.com/${repo}/blob/__SHA__/${mp4_rel}?raw=true)
EOF
)")
      else
        stage_asset "$src" "$title"
        local rel="$staged_rel"
        md_blocks+=("$(cat <<EOF
### ${title}

![${title}](https://github.com/${repo}/blob/__SHA__/${rel}?raw=true)
EOF
)")
      fi
    done
  fi

  local commit_sha="DRY_RUN_SHA"
  if [[ "$dry_run" -eq 0 ]]; then
    local parent_sha=""
    if git -C "$ROOT" fetch --quiet "$remote" "refs/heads/$branch" >/dev/null 2>&1; then
      parent_sha="$(git -C "$ROOT" rev-parse FETCH_HEAD)"
      GIT_INDEX_FILE="$tmp_index" git -C "$ROOT" read-tree "$parent_sha"
    fi

    for entry in "${upload_entries[@]}"; do
      local rel="${entry%%|*}"
      local local_path="${entry#*|}"
      local blob_sha
      blob_sha="$(git -C "$ROOT" hash-object -w "$local_path")"
      GIT_INDEX_FILE="$tmp_index" git -C "$ROOT" update-index --add --cacheinfo "100644,${blob_sha},${rel}"
    done

    local tree_sha
    tree_sha="$(GIT_INDEX_FILE="$tmp_index" git -C "$ROOT" write-tree)"
    if [[ -n "$parent_sha" ]]; then
      commit_sha="$(git -C "$ROOT" commit-tree "$tree_sha" -p "$parent_sha" -m "evidence: add ${slug}")"
    else
      commit_sha="$(git -C "$ROOT" commit-tree "$tree_sha" -m "evidence: add ${slug}")"
    fi

    echo "Pushing ${#upload_entries[@]} evidence file(s) to ${remote}/${branch} (${commit_sha:0:8}) ..." >&2
    git -C "$ROOT" push --quiet "$remote" "${commit_sha}:refs/heads/${branch}"
  else
    echo "Dry run: would upload ${#upload_entries[@]} file(s) to ${remote}/${branch} under ${slug}/" >&2
  fi

  local first=1
  for block in "${md_blocks[@]}"; do
    if [[ "$first" -eq 0 ]]; then
      printf '\n'
    fi
    first=0
    printf '%s\n' "${block//__SHA__/$commit_sha}"
  done
}

cmd="${1:-}"
case "$cmd" in
  capture) shift; cmd_capture "$@" ;;
  crop)    shift; cmd_crop "$@" ;;
  gif)     shift; cmd_gif "$@" ;;
  upload)  shift; cmd_upload "$@" ;;
  -h|--help|"") usage ;;
  *)
    echo "error: unknown command: $cmd" >&2
    usage >&2
    exit 1 ;;
esac
