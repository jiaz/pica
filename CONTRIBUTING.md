# Contributing to Pica

Thank you for your interest in contributing to Pica!

Before making behavior changes, please read [docs/requirements.md](docs/requirements.md) (what Pica does and how fast it must be) and [AGENTS.md](AGENTS.md) (codebase layout and NSGo rules).

## Project Scope

- **v1 focuses on macOS.** Every feature, UI behavior, and performance target is verified on macOS.
- **Windows and Linux only need to compile.** Keep platform-specific code behind Go build tags (`_darwin.go` / `_other.go`) so cross-target checks keep passing.
- **Viewer only.** Editing, libraries/catalogs, and cloud sync are intentionally out of scope. If you have a larger feature idea, open an issue to discuss it before writing code.

## Development Setup

### Requirements

- **Go 1.27.3+**
- **macOS with Xcode** (for native macOS builds and real-window tests)

### Toolchain Rules

1. **Always use `go tool nsgo`** instead of raw `go build`, `go vet`, `go test`, or `go run`:
   - `go tool nsgo` generates localization catalogs and validates platform build tags.
2. **No cgo and no hand-written C.** Access system APIs through NSGo services first, then `purego` or `syscall`. NSGo rejects app packages containing cgo files.
3. **No hardcoded UI strings.** Every user-visible string belongs in `locales/en.yaml` (ICU MessageFormat) and must be accessed through the generated `locales` package.
4. **Keep pure logic in `internal/`.** Put UI-independent logic under `internal/` with standard Go unit tests, and test UI interactions with `nsgotest`.

## Local Verification

Run these checks before opening a pull request:

```sh
# 1. Check formatting (CI fails on unformatted Go files)
gofmt -l $(git ls-files '*.go')

# 2. Vet every desktop target
go tool nsgo check -target macos_arm64,windows_x64,linux_x64

# 3. Run headless tests across all packages
go tool nsgo test

# 4. (On macOS, for UI/decoding/layout changes) Run real-window macOS tests
go tool nsgo test -target macos
```

If your change affects startup latency, decoding, scrolling, or memory usage, also run:

```sh
go tool nsgo test -target macos -run TestPerformanceOnMac
```

## Pull Requests

- **Branch naming:** `<kind>-<slug>` where `<kind>` is one of `feat`, `fix`, `perf`, `refactor`, `chore`, `docs`, or `ci` (e.g., `fix-zoom-clamp`).
- **One concern per PR:** Keep pull requests focused and small enough to review in one sitting.
- **PR / Commit title format:** `<kind>(<area>): <what it does>`
  - Common areas: `viewer`, `zoom`, `info`, `thumbs`, `files`, `build`, `ci`, `docs`.
- **Update requirements:** If your PR changes intended behavior, update [docs/requirements.md](docs/requirements.md) in the same PR.
- **Screenshots:** Attach before/after screenshots when your change alters what the window displays (`app.Screenshot("name")` writes screenshots to `.nsgo/test/screenshots/`).

## Reporting Bugs & Suggesting Features

- Search existing [GitHub Issues](https://github.com/jiaz/pica/issues) first to avoid duplicates.
- Use the **Bug Report** or **Feature Request** issue template and include your macOS version, reproduction steps, and sample format details where relevant.
- For security issues, see [SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

By contributing to Pica, you agree that your contributions will be licensed under the [MIT License](LICENSE).
