#!/usr/bin/env bash
# Dual-push helper for Pica: pushes the current branch to GitHub (`origin`) first
# so the commit SHA exists when GitLab (`gitlab`) starts `macos-test` and posts
# `gitlab-ci/macos` back as a GitHub commit status.
#
# Usage:
#   ./scripts/push-ci.sh [--force-with-lease] [--dry-run]
#   ./scripts/push-ci.sh --sync-main [--dry-run]
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  ./scripts/push-ci.sh [--force-with-lease] [--dry-run]
  ./scripts/push-ci.sh --sync-main [--dry-run]

Pushes the current feature branch to both `origin` (GitHub) and `gitlab`
(the self-hosted GitLab) so a `macos` runner runs gofmt, `nsgo check`, and headless tests
and reports `gitlab-ci/macos` back to the GitHub PR.

Options:
  --force-with-lease   Pass --force-with-lease to both remotes
  --dry-run            Pass --dry-run to both remotes
  --sync-main          Fast-forward `gitlab/main` from `origin/main` (with ci.skip)
  -h, --help           Show this help
EOF
}

force_lease=0
dry_run=0
sync_main=0

for arg in "$@"; do
  case "$arg" in
    --force-with-lease) force_lease=1 ;;
    --dry-run) dry_run=1 ;;
    --sync-main) sync_main=1 ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown option: $arg" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if ! git remote get-url origin >/dev/null 2>&1; then
  echo "error: missing 'origin' git remote" >&2
  exit 1
fi
if ! git remote get-url gitlab >/dev/null 2>&1; then
  echo "error: missing 'gitlab' git remote (add the self-hosted GitLab's copy of pica: git remote add gitlab <its URL>)" >&2
  exit 1
fi

extra=()
if [[ "$dry_run" -eq 1 ]]; then
  extra+=(--dry-run)
fi

if [[ "$sync_main" -eq 1 ]]; then
  if [[ "$force_lease" -eq 1 ]]; then
    echo "error: --sync-main only allows fast-forward pushes (do not combine with --force-with-lease)" >&2
    exit 2
  fi
  git fetch origin main
  echo "Fast-forwarding gitlab/main to origin/main (ci.skip)..."
  git push ${extra[@]+"${extra[@]}"} -o ci.skip gitlab origin/main:refs/heads/main
  exit 0
fi

branch="$(git symbolic-ref --quiet --short HEAD || true)"
if [[ -z "$branch" ]]; then
  echo "error: detached HEAD; check out a feature branch first" >&2
  exit 1
fi
if [[ "$branch" == "main" ]]; then
  echo "error: refusing to push 'main' directly (use a feature branch, or --sync-main to fast-forward gitlab/main)" >&2
  exit 1
fi

if [[ "$force_lease" -eq 1 ]]; then
  extra+=(--force-with-lease)
fi

echo "Pushing $branch to origin (GitHub)..."
git push -u ${extra[@]+"${extra[@]}"} origin "HEAD:refs/heads/$branch"

echo "Pushing $branch to gitlab (triggers gitlab-ci/macos)..."
git push ${extra[@]+"${extra[@]}"} gitlab "HEAD:refs/heads/$branch"

echo "Done. Check 'gitlab-ci/macos' on the GitHub PR, and run './scripts/test-vm.sh -run OnMac -- -short' for native macOS window tests."
