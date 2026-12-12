#!/usr/bin/env bash
# Posts a GitHub Commit Status from a GitLab CI job so jiaz/pica PRs reflect
# self-hosted macOS runner test results under context `gitlab-ci/macos`.
#
# Usage: scripts/gitlab-gh-status.sh <pending|success|failure|error> <description>
#
# Required env (to actually post; skips gracefully when unset):
#   GITHUB_STATUS_TOKEN    Fine-grained GitHub PAT with `Commit statuses: Read and write`
#   CI_COMMIT_SHA          40-hex commit SHA
#
# Optional env:
#   GITHUB_STATUS_REPO     Default: jiaz/pica
#   GITHUB_STATUS_CONTEXT  Default: gitlab-ci/macos
#   GITHUB_STATUS_URL      Defaults to CI_JOB_URL, then CI_PIPELINE_URL
#   GITHUB_STATUS_RETRIES  Retries on HTTP 422 (commit not yet pushed to GitHub); default: 5
set -euo pipefail

if [[ $# -lt 2 ]]; then
  echo "usage: $0 <pending|success|failure|error> <description>" >&2
  exit 2
fi

state="$1"
shift
description="$*"

case "$state" in
  pending|success|failure|error) ;;
  *)
    echo "error: invalid GitHub commit status state: $state" >&2
    exit 2
    ;;
esac

if [[ -z "${GITHUB_STATUS_TOKEN:-}" ]]; then
  echo "notice: GITHUB_STATUS_TOKEN is not set; skipping GitHub commit status ($state)."
  exit 0
fi

export _GH_STATE="$state"
export _GH_DESC="$description"

exec python3 - <<'PY'
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request

token = os.environ.get("GITHUB_STATUS_TOKEN", "").strip()
repo = os.environ.get("GITHUB_STATUS_REPO", "jiaz/pica").strip()
context = os.environ.get("GITHUB_STATUS_CONTEXT", "gitlab-ci/macos").strip()
sha = os.environ.get("CI_COMMIT_SHA", "").strip()
state = os.environ["_GH_STATE"]
desc = os.environ["_GH_DESC"].strip()[:140]
target_url = (
    os.environ.get("GITHUB_STATUS_URL")
    or os.environ.get("CI_JOB_URL")
    or os.environ.get("CI_PIPELINE_URL")
    or ""
).strip()
retries_422 = max(1, int(os.environ.get("GITHUB_STATUS_RETRIES", "5")))

if not token:
    print(f"notice: GITHUB_STATUS_TOKEN is empty; skipping GitHub commit status ({state}).")
    sys.exit(0)

if not re.fullmatch(r"[A-Za-z0-9._-]+/[A-Za-z0-9._-]+", repo):
    print(f"warning: invalid GITHUB_STATUS_REPO {repo!r}; skipping.", file=sys.stderr)
    sys.exit(0)

if not re.fullmatch(r"[0-9a-fA-F]{40}", sha):
    print(f"warning: invalid CI_COMMIT_SHA {sha!r}; skipping.", file=sys.stderr)
    sys.exit(0)

payload = {
    "state": state,
    "context": context,
    "description": desc,
}
if target_url.startswith(("https://", "http://")):
    payload["target_url"] = target_url

body = json.dumps(payload).encode("utf-8")
url = f"https://api.github.com/repos/{repo}/statuses/{sha}"
headers = {
    "Accept": "application/vnd.github+json",
    "Authorization": f"Bearer {token}",
    "Content-Type": "application/json",
    "User-Agent": "pica-gitlab-ci-status",
    "X-GitHub-Api-Version": "2022-11-28",
}

max_attempts = max(retries_422, 3)
for attempt in range(1, max_attempts + 1):
    req = urllib.request.Request(url, data=body, headers=headers, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            print(f"GitHub status updated: {repo}@{sha[:12]} {context}={state} (HTTP {resp.status})")
            sys.exit(0)
    except urllib.error.HTTPError as err:
        detail = ""
        try:
            err_body = err.read().decode("utf-8", errors="replace")
            parsed = json.loads(err_body)
            detail = parsed.get("message", err_body[:200])
        except Exception:
            detail = err.reason
        if err.code == 422 and attempt < retries_422:
            print(f"notice: GitHub returned HTTP 422 ({detail}); retrying in 3s ({attempt}/{retries_422})...")
            time.sleep(3)
            continue
        if err.code == 422:
            print(f"notice: commit {sha[:12]} not found on {repo} ({detail}); skipping GitHub status ({state}).")
            sys.exit(0)
        if err.code in (401, 403):
            print(
                f"warning: GitHub rejected GITHUB_STATUS_TOKEN with HTTP {err.code} ({detail}); "
                "verify it is a fine-grained PAT for this repo with Commit statuses: Read and write.",
                file=sys.stderr,
            )
            sys.exit(0)
        if err.code >= 500 and attempt < 3:
            print(f"warning: GitHub HTTP {err.code} ({detail}); retrying in 3s ({attempt}/3)...", file=sys.stderr)
            time.sleep(3)
            continue
        print(f"warning: failed to update GitHub status: HTTP {err.code} ({detail})", file=sys.stderr)
        sys.exit(0)
    except urllib.error.URLError as err:
        if attempt < 3:
            print(f"warning: GitHub request error ({err.reason}); retrying in 3s ({attempt}/3)...", file=sys.stderr)
            time.sleep(3)
            continue
        print(f"warning: failed to reach GitHub API ({err.reason}); skipping status ({state}).", file=sys.stderr)
        sys.exit(0)
PY
