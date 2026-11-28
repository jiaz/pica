## Summary

<!-- What changed and why? Keep PRs focused on a single concern. -->

## Verification

<!-- How did you test this change? -->

- [ ] `gofmt -l $(git ls-files '*.go')` returns no unformatted files
- [ ] `go tool nsgo check -target macos_arm64,windows_x64,linux_x64` passes
- [ ] `go tool nsgo test` passes
- [ ] `go tool nsgo test -target macos` passes (if macOS UI/decoding changed)
- [ ] Updated `docs/requirements.md` (if behavior or decisions changed)

## Screenshots

<!-- Include before/after screenshots if what the window shows changed. -->
