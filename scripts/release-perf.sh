#!/usr/bin/env bash
set -euo pipefail

# The performance check before a release: every benchmark suite on the NAS corpus, scored
# against scripts/perf-targets.json and the last accepted release baseline.
# Outputs live under ~/.pica-perf (outside git): runs/<id>-r<n>/ and releases/<id>/gate.md.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PERF_HOME="${PICA_PERF_HOME:-$HOME/.pica-perf}"
TARGETS="$ROOT/scripts/perf-targets.json"

usage() {
  cat <<'EOF'
Usage:
  ./scripts/release-perf.sh [run] [options]   run the suites, write and print the scorecard
  ./scripts/release-perf.sh accept <name> [<release dir>]
                                              save a scored run as baseline release-<name>
                                              (default: the newest under ~/.pica-perf/releases)

Run options:
  --repeat <N>         Run the suites N times; each metric is scored on its median (default: 2)
  --suite <list>       Suites to run (default: all; see perf-bench.sh --help)
  --baseline <x>       Baseline to compare with: a name under ~/.pica-perf/baselines or a file
                       (default: the newest release-*.json there, else baseline.json)
  --remote <host>      Run on another Mac over ssh (e.g. forge.local), score here
  --skip-build         Reuse the existing dist/Pica.app for the launch suite
  --no-wait            Don't wait for the machine to go quiet before starting
  -h, --help           Show this help

Exit status: 0 when every target is met, 1 when one is missed or not measured.
The run takes over the screen: Pica's test windows come to the front, so leave the
keyboard and mouse alone, and quit any other Pica first.
EOF
}

die() { echo "error: $*" >&2; exit 2; }

newest_release_baseline() {
  ls -t "$PERF_HOME"/baselines/release-*.json 2>/dev/null | head -n 1 || true
}

resolve_baseline() {
  local b="$1"
  if [[ -z "$b" ]]; then
    b="$(newest_release_baseline)"
    [[ -z "$b" && -f "$PERF_HOME/baselines/baseline.json" ]] && b="$PERF_HOME/baselines/baseline.json"
    echo "$b"
    return
  fi
  if [[ -f "$b" ]]; then echo "$b"; return; fi
  for cand in "$PERF_HOME/baselines/$b.json" "$PERF_HOME/baselines/release-$b.json"; do
    if [[ -f "$cand" ]]; then echo "$cand"; return; fi
  done
  die "baseline not found: $b"
}

cmd_accept() {
  local name="${1:-}" dir="${2:-}"
  [[ -n "$name" ]] || die "accept needs a name, e.g. accept v0.2.0"
  if [[ -z "$dir" ]]; then
    dir="$(ls -dt "$PERF_HOME"/releases/*/ 2>/dev/null | head -n 1 || true)"
    dir="${dir%/}"
  fi
  [[ -f "$dir/median.json" ]] || die "no scored run in ${dir:-$PERF_HOME/releases}"
  if python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1]))["meta"].get("git_dirty") else 1)' "$dir/median.json"; then
    die "$dir ran on uncommitted changes; run again on a commit to accept it"
  fi
  if [[ -f "$dir/gate.json" ]] && python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1])).get("partial") else 1)' "$dir/gate.json"; then
    die "$dir ran some suites only; a baseline needs every suite"
  fi
  mkdir -p "$PERF_HOME/baselines"
  cp "$dir/median.json" "$PERF_HOME/baselines/release-$name.json"
  cp "$dir/gate.md" "$PERF_HOME/baselines/release-$name.md"
  echo "Saved baseline release-$name from $dir"
}

# Checks that the measurements will mean something on this Mac.
preflight() {
  local wait_quiet="$1"
  local front
  front="$(lsappinfo info -only name "$(lsappinfo front)" 2>/dev/null || true)"
  if [[ "$front" == *loginwindow* ]]; then
    die "the screen is locked: unlock it (test windows can't come to the front)"
  fi
  if pgrep -x Pica >/dev/null 2>&1; then
    die "another Pica is running: quit it first (it competes for the NAS and the CPU)"
  fi
  if pmset -g 2>/dev/null | grep -Eq 'lowpowermode[[:space:]]+1'; then
    die "Low Power Mode is on: turn it off for comparable numbers"
  fi
  local nas
  nas="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("nas_root",""))' "$PERF_HOME/corpus.json" 2>/dev/null || true)"
  [[ -n "$nas" && -d "$nas" ]] || die "NAS corpus root not mounted: ${nas:-no $PERF_HOME/corpus.json}"

  if [[ "$wait_quiet" -eq 1 ]]; then
    local ncpu limit waited=0
    ncpu="$(sysctl -n hw.ncpu)"
    limit="$(python3 -c "print($ncpu * 0.3)")"
    while :; do
      local load ci=""
      load="$(sysctl -n vm.loadavg | awk '{print $2}')"
      ci_jobs_running && ci=", a CI job running"
      if [[ -z "$ci" ]] && python3 -c "import sys; sys.exit(0 if $load < $limit else 1)"; then
        break
      fi
      if [[ "$waited" -ge 600 ]]; then
        echo "warning: still busy after 10 minutes (load $load, limit $limit$ci); running anyway" >&2
        break
      fi
      [[ "$waited" -eq 0 ]] && echo "Waiting for the machine to go quiet (load $load, limit $limit$ci) ..."
      sleep 30
      waited=$((waited + 30))
    done
  fi
}

# ci_jobs_running says whether a GitLab runner on this Mac has a job going (a job is
# a child process of `gitlab-runner run`).
ci_jobs_running() {
  local pid
  for pid in $(pgrep -f 'gitlab-runner run' 2>/dev/null); do
    pgrep -P "$pid" >/dev/null 2>&1 && return 0
  done
  return 1
}

# watch_ci adds 10 to the file every 10 seconds a CI job runs, until this script exits.
watch_ci() {
  local out="$1"
  echo 0 >"$out"
  (
    while kill -0 $$ 2>/dev/null; do
      if ci_jobs_running; then
        echo $(($(cat "$out") + 10)) >"$out"
      fi
      sleep 10
    done
  ) &
}

# Runs the suites here REPEAT times as runs/<id>-r<n>.
run_local() {
  local id="$1" repeat="$2" suites="$3" skip_build="$4" wait_quiet="$5"
  preflight "$wait_quiet"
  caffeinate -dimsu -w $$ &
  mkdir -p "$PERF_HOME/runs"
  watch_ci "$PERF_HOME/runs/$id.ci-busy"
  local i build_flag=()
  [[ "$skip_build" -eq 1 ]] && build_flag=(--skip-build)
  for ((i = 1; i <= repeat; i++)); do
    echo ""
    echo "=== Release perf run $i of $repeat ($id-r$i) ==="
    "$ROOT/scripts/perf-bench.sh" --run-id "$id-r$i" --suite "$suites" ${build_flag[@]+"${build_flag[@]}"}
    build_flag=(--skip-build)
  done
}

# Runs the suites on another Mac. Tests that bring windows to the front have to start
# from that Mac's Terminal (it holds the Screen Recording and Accessibility grants), so
# this copies the tree there, opens a .command in Terminal and waits for its exit file.
run_remote() {
  local host="$1" id="$2" repeat="$3" suites="$4" skip_build="$5" wait_quiet="$6"
  local rdir="pica-perf/src" front
  front="$(ssh "$host" 'lsappinfo info -only name "$(lsappinfo front)"' 2>/dev/null || true)"
  [[ "$front" != *loginwindow* ]] || die "$host's screen is locked: unlock it first"

  echo "Copying the tree and the corpus manifest to $host ..."
  ssh "$host" "mkdir -p $rdir .pica-perf"
  rsync -a --delete --exclude .git --exclude .nsgo --exclude dist "$ROOT/" "$host:$rdir/"
  rsync -a "$PERF_HOME/corpus.json" "$PERF_HOME/sets" "$host:.pica-perf/"

  local sha branch dirty
  sha="$(git -C "$ROOT" rev-parse --short=12 HEAD)"
  branch="$(git -C "$ROOT" rev-parse --abbrev-ref HEAD)"
  dirty=0
  [[ -n "$(git -C "$ROOT" status --porcelain)" ]] && dirty=1
  local flags="--repeat $repeat --suite $suites --run-id $id --runs-only"
  [[ "$skip_build" -eq 1 ]] && flags="$flags --skip-build"
  [[ "$wait_quiet" -eq 0 ]] && flags="$flags --no-wait"

  ssh "$host" "rm -f pica-perf/$id.exit; cat > pica-perf/$id.command; chmod +x pica-perf/$id.command" <<EOF
#!/bin/zsh -l
cd ~/$rdir
export PICA_PERF_GIT_SHA=$sha PICA_PERF_GIT_BRANCH=$branch PICA_PERF_GIT_DIRTY=$dirty
./scripts/release-perf.sh run $flags > ~/pica-perf/$id.log 2>&1
echo \$? > ~/pica-perf/$id.exit
EOF
  ssh "$host" "open -a Terminal pica-perf/$id.command"
  echo "Started on $host; log: $host:pica-perf/$id.log"

  local limit=$((repeat * 45 * 60)) waited=0
  until ssh "$host" "test -f pica-perf/$id.exit" 2>/dev/null; do
    if [[ "$waited" -ge "$limit" ]]; then
      die "$host's run didn't finish in $((limit / 60)) minutes; see $host:pica-perf/$id.log"
    fi
    sleep 30
    waited=$((waited + 30))
  done
  local status
  status="$(ssh "$host" "cat pica-perf/$id.exit")"
  mkdir -p "$PERF_HOME/runs"
  rsync -a --exclude cache-thumbs --exclude cache-renders "$host:.pica-perf/runs/$id-r*" "$host:.pica-perf/runs/$id.ci-busy" "$PERF_HOME/runs/"
  scp -q "$host:pica-perf/$id.log" "$PERF_HOME/runs/$id.remote.log" || true
  [[ "$status" == "0" ]] || die "$host's run failed (exit $status); see $PERF_HOME/runs/$id.remote.log"
}

main() {
  local sub="run"
  if [[ $# -gt 0 && ( "$1" == "run" || "$1" == "accept" ) ]]; then
    sub="$1"; shift
  fi
  if [[ "$sub" == "accept" ]]; then
    cmd_accept "$@"
    return
  fi

  local repeat=2 suites="all" baseline="" remote="" skip_build=0 wait_quiet=1 runs_only=0 id=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --repeat) repeat="$2"; shift 2 ;;
      --suite) suites="$2"; shift 2 ;;
      --baseline) baseline="$2"; shift 2 ;;
      --remote) remote="$2"; shift 2 ;;
      --skip-build) skip_build=1; shift ;;
      --no-wait) wait_quiet=0; shift ;;
      --run-id) id="$2"; shift 2 ;;
      --runs-only) runs_only=1; shift ;;
      -h|--help) usage; exit 0 ;;
      *) echo "error: unknown option: $1" >&2; usage >&2; exit 2 ;;
    esac
  done
  [[ "$repeat" =~ ^[1-9][0-9]*$ ]] || die "--repeat takes a positive number"
  [[ -n "$id" ]] || id="rel-$(date -u +%Y%m%d-%H%M%S)-$(git -C "$ROOT" rev-parse --short=8 HEAD 2>/dev/null || echo nogit)"
  local base
  base="$(resolve_baseline "$baseline")"

  if [[ -n "$remote" ]]; then
    run_remote "$remote" "$id" "$repeat" "$suites" "$skip_build" "$wait_quiet"
  else
    run_local "$id" "$repeat" "$suites" "$skip_build" "$wait_quiet"
  fi
  [[ "$runs_only" -eq 1 ]] && return 0

  local reports=() i
  for ((i = 1; i <= repeat; i++)); do
    local r="$PERF_HOME/runs/$id-r$i/report.json"
    [[ -f "$r" ]] || die "missing $r"
    reports+=("$r")
  done
  local out="$PERF_HOME/releases/$id" base_args=()
  [[ -n "$base" ]] && base_args=(--baseline "$base")
  [[ "$suites" != "all" ]] && base_args+=(--partial)
  local busy=0
  [[ -f "$PERF_HOME/runs/$id.ci-busy" ]] && busy="$(cat "$PERF_HOME/runs/$id.ci-busy")"
  if [[ "$busy" -gt 0 ]]; then
    base_args+=(--note "CI jobs ran on the Mac for about $busy s during the runs: numbers from then may be slow; run again if a miss looks off.")
  fi
  echo ""
  echo ">>> Scoring $repeat run(s) against $TARGETS${base:+ and $base} ..."
  local rc=0
  python3 "$ROOT/scripts/perf-gate.py" --targets "$TARGETS" ${base_args[@]+"${base_args[@]}"} --out "$out" "${reports[@]}" >/dev/null || rc=$?
  cat "$out/gate.md"
  echo ""
  echo "Scorecard: $out/gate.md"
  if [[ "$rc" -eq 0 ]]; then
    echo "Every target met. To make this the next comparison: ./scripts/release-perf.sh accept <version>"
  fi
  return "$rc"
}

main "$@"
