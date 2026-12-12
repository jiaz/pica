---
name: release-pica
description: End-to-end release playbook for Pica (jiaz/pica): audit commits and docs drift, capture and approve privacy-safe visuals, ship docs/manual/site updates, cut the version/CHANGELOG PR, tag and monitor CI, verify live GitHub Release + pica.flintwright.com + Sparkle appcasts, and recover cleanly from failures.
---

# Releasing Pica (`jiaz/pica`)

Use this skill whenever preparing, cutting, verifying, or rolling back a Pica release (`v<version>`).

## Core Principles

- **Two-PR cadence**:
  1. **PR 1 (`docs-v<ver>-manual-site`)**: User-facing visual assets, `README.md`, `docs/manual/`, and `site/`.
  2. **PR 2 (`chore-release-<ver>`)**: Only `nsgo.yaml` (`version`) and `CHANGELOG.md` (`## [<ver>] - YYYY-MM-DD`). Keeping the version bump tiny makes final review fast and lets parallel feature PRs land cleanly before tagging.
- **Branch & staging hygiene**: Never commit directly on `main`. Always use `<kind>-<slug>` branches, stage explicit file paths (never `git add -A` or `git add .`), and wait for CI green before merging.
- **NSGo toolchain**: Always run Go builds, vets, and tests via `go tool nsgo ...` (except `go run ./cmd/changelog` and `go run ./cmd/manual`, which are standalone CLI helpers also invoked by CI workflows).
- **Privacy hard gate**: Never publish photos containing identifiable people or private information. Always present new/updated visual assets to the user for explicit approval **before pushing** to GitHub.
- **Single source of truth**: `docs/releasing.md`, `.github/workflows/release.yml`, and `.github/workflows/site.yml` define the release pipeline. Re-read them if CI behavior changes.

---

## Phase 1: Scope & Readiness Audit

1. **Sync with latest `origin/main` and inspect changes since the last tag**:
   ```sh
   git fetch origin --tags
   last_tag=$(git describe --tags --abbrev=0 origin/main)
   git log "$last_tag..origin/main" --oneline --no-merges
   git log "$last_tag..origin/main" --oneline --merges
   ```
2. **Check release invariants early**:
   - RAW FFI sync: `./scripts/raw-ffi.sh check-sync` (must report in sync with `internal/rawengine/nsgo-natives.yaml`).
   - `go.mod`: verify Go version, pinned `github.com/nsgo-dev/nsgo` version, and whether any temporary `replace` directive needs upstream cleanup or documenting.
3. **Audit docs & website drift** across `README.md`, `site/index.html`, `docs/manual/`, `docs/performance.md`, and `docs/requirements.md`:
   - Measured speed numbers (cold launch, cached RAW revisit, cold small-preview RAW jump, NAS Grid FPS & thumbnail latency, live Grid resize Hz, idle CPU).
   - macOS DMG download size (`~XX MB`).
   - Keyboard shortcuts, Inspector/HUD controls, lens correction modes, and supported RAW/image formats.
   - Check whether any newly added user-facing feature is missing a chapter or section in `docs/manual/`.
4. **Confirm with the user before starting heavy work**:
   - Target SemVer (e.g. `0.1.8` vs `0.2.0`).
   - Scope of manual/site/visual refresh.
   - Whether any parallel PRs are still in flight that must be included before cutting the tag.

---

## Phase 1.5: Performance Gate

Run on the exact `origin/main` commit to be tagged, before PR 1 (its numbers feed the docs):

1. `./scripts/release-perf.sh --remote test-mac` (about 40 minutes; the test Mac's screen must be
   unlocked and its NAS share mounted; see `docs/performance.md`, "Before a Release"). Without
   it, run it on this Mac with nobody using it.
2. Show the user the scorecard (`~/.pica-perf/releases/<id>/gate.md`): each target missed (most
   over first), anything not measured, and what got worse than the last release.
3. A miss or a regression is fixed (each in its own `perf(...)` PR) and the gate run again, or
   the user accepts it for this release; record accepted misses in the release PR's description.
   Targets marked `proposed` in `scripts/perf-targets.json` are changed only with the user.
4. Once the user is satisfied: `./scripts/release-perf.sh accept v<ver>`, which the next
   release is compared with. Refresh the measured numbers in `docs/performance.md` and
   `docs/requirements.md` from this run in PR 1.

---

## Phase 2: Visual Assets & Privacy Gate

Only refresh visuals when user-visible UI, performance storytelling, or key features changed since the last release.

1. **Curate zero-people demo media**:
   - Stage approved demo photos in gitignored `.nsgo/showcase-album/` (never commit raw source photos).
   - Visually inspect every frame and candidate photo to guarantee zero identifiable people or private details.
2. **Capture Retina UI screenshots & animated demos**:
   - Prefer the headless Tart VM (`./scripts/test-vm.sh`) or `./scripts/showcase.sh` so host windows are never disturbed.
   - Remember: `go tool nsgo test -target macos` accepts `-env KEY=VALUE` before `-run` and does **not** accept Go's bare `-v` flag.
   - For lightweight animated WebPs on macOS (Homebrew `ffmpeg` often lacks `libwebp_anim`), extract PNG frames with `ffmpeg` and assemble deduplicated loops with `img2webp -loop 0 -lossy -q 78`.
3. **Lens correction / RAW vs. JPEG comparisons**:
   - When demonstrating Adobe `.lcp` / camera-matched alignment, render using the exact pinned `libpica_raw.dylib` ABI on a host with the lens profiles available so framing and alignment match real user output.
   - Export crisp Retina resolution (`>= 1800px` wide for multi-panel comparisons) and avoid synthetic reference lines or noisy overlays unless requested.
   - Refresh `site/assets/og-card.jpg` if the hero screenshot or key messaging changed substantially.
4. **Hard Gate — Get explicit user approval**:
   - Show all new/updated screenshots, comparisons, and animations to the user (e.g. via a concise visual review summary with direct image references).
   - Do **not** push public media branches until the user explicitly confirms the visuals look right.

---

## Phase 3: PR 1 — Docs, User Manual, Website & Media

1. **Branch off latest `origin/main`**:
   ```sh
   git fetch origin
   git checkout -b docs-v<ver>-manual-site origin/main
   ```
2. **Update content**:
   - `docs/manual/*.md` and `docs/manual/images/*` (keep chapter ordering/metadata in `internal/manual/manual.go` in sync if adding or renaming chapters).
   - `README.md` (highlights, measured benchmarks, screenshots, links to `/manual/` and `/releases/`).
   - `site/index.html` and `site/assets/*` (hero highlights, view explorer, interactive comparisons, measured speed tiles, feature bento cards, shortcuts, OG card).
   - Remember: generated `site/manual/` and `site/releases/` are gitignored and built automatically during `.github/workflows/site.yml`.
   - Respect `internal/changelog/changelog_test.go` invariants when touching `internal/changelog/site.go` (the `/releases/` header intentionally stays minimal and forbids `#views`, `#speed`, `#download`, and `>Changelog<`).
3. **Run full local verification**:
   ```sh
   gofmt -l $(git ls-files '*.go')
   ./scripts/raw-ffi.sh check-sync
   go tool nsgo check -target macos_arm64,windows_x64,linux_x64
   go tool nsgo test
   go run ./cmd/manual check -in docs/manual
   go run ./cmd/manual site -in docs/manual -out site/manual
   go run ./cmd/changelog site -in CHANGELOG.md -out site/releases
   ```
4. **Visually verify the rendered static site** (local HTTP server + headless Chrome):
   - Check `site/index.html`, `site/manual/`, and `site/releases/` at desktop (`1440px`) and mobile (`500px`; macOS headless Chrome clamps outer window width to ~500px).
   - Confirm all responsive single-column grids use `minmax(0, 1fr)` with zero horizontal overflow, clean typography, and working interactive sliders/tabs.
5. **Open PR 1, wait for CI green, and merge**:
   - Stage explicit file paths only (never commit temporary capture tests or `.nsgo/` artifacts).
   - Wait for `CI / Check & Test (macOS)` to pass, then merge to `main`.
   - Merging PR 1 triggers `.github/workflows/site.yml` to deploy updated landing page and `/manual/` to `pica.flintwright.com`.

---

## Phase 4: PR 2 — Version Bump & `CHANGELOG.md`

1. **Re-fetch `origin/main` right before cutting** so any parallel PRs merged since Phase 1 are included:
   ```sh
   git fetch origin
   git log "$last_tag..origin/main" --oneline --merges
   git checkout -b chore-release-<ver> origin/main
   ```
2. **Update the two release files**:
   - `nsgo.yaml`: bump `version:` to `<ver>`.
   - `CHANGELOG.md`: add `## [<ver>] - YYYY-MM-DD` (Keep a Changelog sections: `Added`, `Performance`, `Changed`, `Fixed`).
     - Note: `release_notes.go` embeds `CHANGELOG.md` directly via `//go:embed CHANGELOG.md`, and `TestRepoChangelogMatchesNsgoVersion` enforces that `CHANGELOG.md` has a non-empty entry matching `nsgo.yaml`'s version.
     - Keep notes crisp, user-focused, and accurate — they feed GitHub Release notes, `pica.flintwright.com/releases/v<ver>/`, and Sparkle/WinSparkle/Linux update prompts.
3. **Run release preflight checks**:
   ```sh
   ./scripts/raw-ffi.sh check-sync
   go run ./cmd/changelog check -in CHANGELOG.md -version <ver>
   go run ./cmd/changelog extract -in CHANGELOG.md -version <ver>
   go run ./cmd/changelog site -in CHANGELOG.md -out site/releases
   go tool nsgo check -target macos_arm64,windows_x64,linux_x64
   go tool nsgo test ./internal/changelog . -run 'TestRepoChangelog|TestReleaseNotes'
   ```
4. **Commit, push, open PR 2, wait for CI, and merge**:
   ```sh
   git add nsgo.yaml CHANGELOG.md
   git commit -m "chore(build): bump version to <ver>"
   git push -u origin chore-release-<ver>
   ```
   - Open PR titled `chore(build): bump version to <ver>`, wait for all CI checks to pass, and merge into `main`.

---

## Phase 5: Tag & Monitor Release Pipeline

1. **Tag the merged `origin/main` commit and push**:
   ```sh
   git fetch origin
   git rev-parse origin/main
   git tag v<ver> origin/main
   git push origin v<ver>
   ```
2. **Monitor both GitHub Actions workflows** (wait for completion rather than tight-loop polling):
   ```sh
   gh run list --workflow=site.yml --limit 3
   gh run list --workflow=release.yml --limit 3
   gh run watch <site_run_id> --exit-status
   gh run watch <release_run_id> --exit-status
   ```
   - `site.yml` (~1–2 min): rebuilds `/releases/` (including `/releases/v<ver>/`) and `/manual/`, then deploys `site/` to Cloudflare Pages.
   - `release.yml` (~4–10 min depending on Apple notarization queue): validates tag vs `nsgo.yaml`, checks RAW FFI sync, vets/tests all 3 targets, builds signed & notarized macOS arm64 DMG + Windows x64 installer + Linux x64 packages + signed appcasts, and publishes GitHub Release `v<ver>`.

---

## Phase 6: Post-Release Live Verification

Run these checks once both `site.yml` and `release.yml` succeed:

1. **Verify GitHub Release assets and sizes**:
   ```sh
   gh release view v<ver> --json url,tagName,isDraft,isPrerelease,assets \
     --jq '{url, tagName, isDraft, isPrerelease, assets: [.assets[] | {name, size}]}'
   ```
   Confirm all expected artifacts exist:
   - `pica-<ver>-macos-arm64.dmg` (compare actual MB against `README.md`, `site/index.html`, and `docs/manual/performance-and-nas.md`; if drifted by `> 1 MB`, follow up with a tiny docs PR so the live site stays accurate)
   - `pica-<ver>-windows-x64-setup.exe`
   - `pica-<ver>-linux-x64.deb`, `pica-<ver>-linux-x64.pkg.tar.gz`, `pica-<ver>-linux-x64.AppImage`, `pica-<ver>-linux-x64.AppImage.zsync`
   - `appcast-macos_arm64.xml`, `appcast-windows_x64.xml`, `appcast-linux_x64.xml`
   - `install.sh`, `install.ps1`, `*.sha256`

2. **Verify Sparkle appcast feed**:
   ```sh
   curl -fsSL https://github.com/jiaz/pica/releases/latest/download/appcast-macos_arm64.xml | head -n 40
   ```
   Confirm `<ver>` is advertised with `sparkle:edSignature` and release notes.

3. **Verify live website & media (`pica.flintwright.com`)**:
   ```sh
   for url in \
     "https://pica.flintwright.com/" \
     "https://pica.flintwright.com/manual/" \
     "https://pica.flintwright.com/releases/" \
     "https://pica.flintwright.com/releases/v<ver>/"; do
     code=$(curl -sS -o /dev/null -w "%{http_code}" "$url")
     echo "$code $url"
   done
   ```
   Confirm every URL returns `200`, `/releases/v<ver>/` renders the new version's notes, and key `/assets/*` files return `200`.

4. **Optional GitHub Release visual polish**:
   - First verify tag-pinned raw asset URLs (`https://raw.githubusercontent.com/jiaz/pica/v<ver>/site/assets/...`) return HTTP `200`.
   - Prepend a clean visual preview block to the GitHub Release body via `gh release edit v<ver> --notes-file ...`. This only edits the GitHub Release page and leaves Sparkle appcasts untouched.

---

## Phase 7: Rollback & Recovery

- **Failed `release.yml` before `Publish`**: Nothing was published and `releases/latest` is untouched.
  1. Fix the root cause on `main` via a normal PR.
  2. Delete the failed tag locally and remotely, then re-tag the fixed `origin/main`:
     ```sh
     git push origin :v<ver>
     git tag -d v<ver>
     git fetch origin
     git tag v<ver> origin/main
     git push origin v<ver>
     ```
- **Issue found after `Publish` succeeded**: Never silently overwrite or delete a live release tag that Sparkle clients may already have fetched. Prefer shipping a fast patch release (`v<ver+patch>`) unless the user explicitly asks to yank/re-tag.
