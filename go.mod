module github.com/jiaz/pica

go 1.27.3

require (
	github.com/ebitengine/purego v0.11.3
	github.com/evanoberholster/imagemeta v1.1.0
	github.com/nsgo-dev/nsgo v0.4.1-0.20261129161024-343c87713f53
	golang.org/x/sys v0.50.0
)

require (
	cloud.google.com/go/compute/metadata v0.3.0 // indirect
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/evanw/esbuild v0.28.2 // indirect
	github.com/gdamore/encoding v1.0.1 // indirect
	github.com/gdamore/tcell/v3 v3.6.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/google/licenseclassifier/v2 v2.0.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/makiuchi-d/gozxing v0.1.1 // indirect
	github.com/modelcontextprotocol/go-sdk v1.8.0 // indirect
	github.com/nsgo-dev/goja v0.1.0-nsgo.2.0.20261122032045-fee2b34506fc // indirect
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/sergi/go-diff v1.1.0 // indirect
	github.com/tinylib/msgp v1.6.3 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.15.0 // indirect
	golang.org/x/xerrors v0.0.0-20200804184101-5ec99f83aff1 // indirect
	rsc.io/qr v0.2.0 // indirect
)

tool github.com/nsgo-dev/nsgo/cmd/nsgo

// Temporary soft-fork patch queue on jiaz/nsgo (branch pica) carrying pending
// upstream fixes; drop once merged upstream and Pica upgrades:
//   - https://github.com/nsgo-dev/nsgo/pull/2797 (keep List visible trailing cells during animated ScrollTo)
//   - https://github.com/nsgo-dev/nsgo/pull/2798 (cancel in-flight local file: image reads and report progress)
//   - https://github.com/nsgo-dev/nsgo/pull/2801 (support edge and corner resizing for TitleBarHidden windows on Linux)
//   - https://github.com/nsgo-dev/nsgo/pull/2804 (use backtracking pick in Windows windowDragAt)
replace github.com/nsgo-dev/nsgo => github.com/jiaz/nsgo v0.0.0-20261130101538-a51e6449d1cb

// Temporary soft fork on jiaz/imagemeta (branch pica: v1.1.0 plus pending
// upstream fixes); drop once merged upstream and Pica upgrades:
//   - Sony maker-note offsets are TIFF-relative (branch fix-sony-makernote-offsets,
//     https://github.com/evanoberholster/imagemeta/issues/86): the lens of every
//     Sony ARW read as junk, and some ILCE-7M5 ARWs failed to decode.
replace github.com/evanoberholster/imagemeta => github.com/jiaz/imagemeta v0.0.0-20261201041937-5c19d78081ab
