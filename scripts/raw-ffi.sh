#!/usr/bin/env bash
set -euo pipefail

# Helper for Pica's prebuilt libpica_raw FFI pipeline.
#
# Subcommands:
#   source-hash [--src DIR]
#       Prints the deterministic 12-hex-char SHA-256 of native/pica-raw-ffi
#       build inputs (excluding target/, .git/, .DS_Store, and *.md).
#   manifest-hash [--manifest FILE]
#       Prints the `# source-hash: <hex>` recorded in nsgo-natives.yaml (or
#       empty string if absent).
#   check-sync [--src DIR] [--manifest FILE]
#       Exits 0 iff source-hash matches manifest-hash; otherwise prints an
#       error and exits 1.
#   render-manifest --tag TAG --repo OWNER/REPO --source-hash HASH --dir DIST_DIR [--out FILE]
#       Generates internal/rawengine/nsgo-natives.yaml from *.sha256 files in
#       DIST_DIR (produced by raw-ffi.yml).
#   stage-local-macos --lib DYLIB_PATH [--manifest FILE]
#       Copies DYLIB_PATH into <manifest-dir>/.ci-local/libpica_raw.dylib and
#       rewrites only the macos_arm64 entry in FILE to reference it via local
#       `path:` + SHA-256 so `go tool nsgo test -target macos` bundles and tests
#       the freshly compiled library before a release is published.

DEFAULT_SRC="native/pica-raw-ffi"
DEFAULT_MANIFEST="internal/rawengine/nsgo-natives.yaml"

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

sha256_stdin() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum | awk '{print $1}'
  else
    shasum -a 256 | awk '{print $1}'
  fi
}

cmd_source_hash() {
  local src="$DEFAULT_SRC"
  while [ $# -gt 0 ]; do
    case "$1" in
      --src) src="$2"; shift 2 ;;
      *) echo "source-hash: unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  if [ ! -d "$src" ]; then
    echo "source-hash: directory not found: $src" >&2
    exit 1
  fi
  local listing
  listing="$(
    cd "$src"
    LC_ALL=C find . \
      \( -path './target' -o -path './target/*' -o -path './.git' -o -path './.git/*' \) -prune -o \
      -type f ! -name '*.md' ! -name '.DS_Store' -print \
    | sed 's|^\./||' \
    | LC_ALL=C sort \
    | while IFS= read -r rel; do
        printf '%s  %s\n' "$(sha256_file "$rel")" "$rel"
      done
  )"
  if [ -z "$listing" ]; then
    echo "source-hash: no build inputs found in $src" >&2
    exit 1
  fi
  printf '%s\n' "$listing" | sha256_stdin | cut -c1-12
}

cmd_manifest_hash() {
  local manifest="$DEFAULT_MANIFEST"
  while [ $# -gt 0 ]; do
    case "$1" in
      --manifest) manifest="$2"; shift 2 ;;
      *) echo "manifest-hash: unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  if [ ! -f "$manifest" ]; then
    echo "manifest-hash: file not found: $manifest" >&2
    exit 1
  fi
  awk '/^#[[:space:]]*source-hash:[[:space:]]*[0-9a-fA-F]+/ { print tolower($3); exit }' "$manifest"
}

cmd_check_sync() {
  local src="$DEFAULT_SRC"
  local manifest="$DEFAULT_MANIFEST"
  while [ $# -gt 0 ]; do
    case "$1" in
      --src) src="$2"; shift 2 ;;
      --manifest) manifest="$2"; shift 2 ;;
      *) echo "check-sync: unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  local src_hash manifest_hash
  src_hash="$(cmd_source_hash --src "$src")"
  manifest_hash="$(cmd_manifest_hash --manifest "$manifest")"
  if [ "$src_hash" != "$manifest_hash" ]; then
    local msg="${manifest} (source-hash: ${manifest_hash:-none}) is out of sync with ${src} (source-hash: ${src_hash}). Wait for CI to publish raw-ffi-${src_hash} on main or run raw-ffi.yml before cutting a release."
    if [ "${GITHUB_ACTIONS:-}" = "true" ]; then
      echo "::error::${msg}"
    else
      echo "error: ${msg}" >&2
    fi
    exit 1
  fi
  echo "RAW FFI manifest is in sync with ${src} (source-hash: ${src_hash})."
}

cmd_render_manifest() {
  local tag="" repo="" src_hash="" dir="" out=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --tag) tag="$2"; shift 2 ;;
      --repo) repo="$2"; shift 2 ;;
      --source-hash) src_hash="$2"; shift 2 ;;
      --dir) dir="$2"; shift 2 ;;
      --out) out="$2"; shift 2 ;;
      *) echo "render-manifest: unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  if [ -z "$tag" ] || [ -z "$repo" ] || [ -z "$src_hash" ] || [ -z "$dir" ]; then
    echo "render-manifest: --tag, --repo, --source-hash, and --dir are required" >&2
    exit 2
  fi
  local content
  content="$(
    {
      echo "version: 2"
      echo "# Prebuilt libpica_raw shared libraries built by CI"
      echo "# (release ${tag}). NSGo downloads, caches, verifies SHA-256, signs,"
      echo "# and bundles these automatically on every \`nsgo dev\`, \`nsgo build\`, and"
      echo "# \`nsgo test -target ...\` run, failing the build if any library is missing or"
      echo "# mismatched."
      echo "# source-hash: ${src_hash}"
      echo "libraries:"
      for t in macos_arm64 windows_x64 linux_x64; do
        local meta="${dir}/${t}.sha256"
        if [ ! -f "$meta" ]; then
          echo "render-manifest: missing checksum metadata: ${meta}" >&2
          exit 1
        fi
        read -r target name asset sha < "$meta"
        if [ "$target" != "$t" ] || [ -z "$name" ] || [ -z "$asset" ] || [ -z "$sha" ]; then
          echo "render-manifest: malformed metadata in ${meta}" >&2
          exit 1
        fi
        echo "  ${target}:"
        echo "    - name: ${name}"
        echo "      url: https://github.com/${repo}/releases/download/${tag}/${asset}"
        echo "      sha256: \"${sha}\""
        echo "      licenses: [licenses/RAWmakase-MIT.txt, licenses/Adobe-DNG-SDK.txt]"
      done
      echo "  macos_x64: []"
      echo "  windows_arm64: []"
      echo "  linux_arm64: []"
      echo "  ios: []"
      echo "  ios_simulator: []"
      echo "  tvos: []"
      echo "  tvos_simulator: []"
    }
  )"
  if [ -n "$out" ]; then
    printf '%s\n' "$content" > "$out"
  else
    printf '%s\n' "$content"
  fi
}

cmd_stage_local_macos() {
  local lib="" manifest="$DEFAULT_MANIFEST"
  while [ $# -gt 0 ]; do
    case "$1" in
      --lib) lib="$2"; shift 2 ;;
      --manifest) manifest="$2"; shift 2 ;;
      *) echo "stage-local-macos: unknown argument: $1" >&2; exit 2 ;;
    esac
  done
  if [ -z "$lib" ] || [ ! -f "$lib" ]; then
    echo "stage-local-macos: library not found: ${lib:-<empty>}" >&2
    exit 1
  fi
  if [ ! -f "$manifest" ]; then
    echo "stage-local-macos: manifest not found: $manifest" >&2
    exit 1
  fi
  local pkg_dir stage_dir stage_file sha tmp_manifest
  pkg_dir="$(dirname "$manifest")"
  stage_dir="${pkg_dir}/.ci-local"
  stage_file="${stage_dir}/libpica_raw.dylib"
  mkdir -p "$stage_dir"
  cp "$lib" "$stage_file"
  sha="$(sha256_file "$stage_file")"
  tmp_manifest="${manifest}.tmp.$$"
  awk -v rel_path=".ci-local/libpica_raw.dylib" -v sha="$sha" '
    BEGIN { in_mac = 0; replaced_src = 0; replaced_sha = 0 }
    /^  macos_arm64:/ { in_mac = 1; print; next }
    /^  [a-z0-9_]+:/ && in_mac { in_mac = 0 }
    in_mac && /^      (url|path):/ {
      print "      path: " rel_path
      replaced_src = 1
      next
    }
    in_mac && /^      sha256:/ {
      print "      sha256: \"" sha "\""
      replaced_sha = 1
      next
    }
    { print }
    END {
      if (!replaced_src || !replaced_sha) {
        print "stage-local-macos: failed to update macos_arm64 entry in manifest" > "/dev/stderr"
        exit 1
      }
    }
  ' "$manifest" > "$tmp_manifest"
  mv "$tmp_manifest" "$manifest"
  echo "Staged local macOS RAW FFI library (${sha}) in ${manifest}."
}

usage() {
  cat >&2 <<'EOF'
Usage: scripts/raw-ffi.sh <subcommand> [options]

Subcommands:
  source-hash       Print 12-char SHA-256 of native/pica-raw-ffi build inputs
  manifest-hash     Print `# source-hash:` recorded in nsgo-natives.yaml
  check-sync        Verify nsgo-natives.yaml matches native/pica-raw-ffi
  render-manifest   Generate nsgo-natives.yaml from dist-raw-ffi/*.sha256
  stage-local-macos Point macos_arm64 in nsgo-natives.yaml at a locally built dylib
EOF
  exit 2
}

[ $# -ge 1 ] || usage
sub="$1"
shift
case "$sub" in
  source-hash) cmd_source_hash "$@" ;;
  manifest-hash) cmd_manifest_hash "$@" ;;
  check-sync) cmd_check_sync "$@" ;;
  render-manifest) cmd_render_manifest "$@" ;;
  stage-local-macos) cmd_stage_local_macos "$@" ;;
  *) usage ;;
esac
