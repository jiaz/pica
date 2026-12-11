module github.com/jiaz/pica

go 1.27.5

require (
	github.com/ebitengine/purego v0.11.3
	github.com/evanoberholster/imagemeta v1.1.0
	github.com/nsgo-dev/nsgo v0.6.1-nightly.20261210.0.20261211115845-d43bcf66037f
	github.com/yuin/goldmark v1.8.7
	golang.org/x/sys v0.51.0
)

require (
	cloud.google.com/go/compute/metadata v0.10.0 // indirect
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/gdamore/encoding v1.0.1 // indirect
	github.com/gdamore/tcell/v3 v3.6.0 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/google/licenseclassifier/v2 v2.0.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/makiuchi-d/gozxing v0.1.1 // indirect
	github.com/modelcontextprotocol/go-sdk v1.9.0 // indirect
	github.com/philhofer/fwd v1.2.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/sergi/go-diff v1.4.5 // indirect
	github.com/tinylib/msgp v1.6.3 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.60.0 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/xerrors v0.0.0-20240903120638-7835f813f4da // indirect
	rsc.io/qr v0.2.0 // indirect
)

tool github.com/nsgo-dev/nsgo/cmd/nsgo

// Temporary soft fork on jiaz/imagemeta (branch pica: upstream master plus pending
// upstream fixes); drop once merged upstream and Pica upgrades:
//   - Sony maker-note offsets are TIFF-relative (branch fix-sony-makernote-offsets,
//     https://github.com/evanoberholster/imagemeta/issues/86): the lens of every
//     Sony ARW read as junk, and some ILCE-7M5 ARWs failed to decode.
replace github.com/evanoberholster/imagemeta => github.com/jiaz/imagemeta v0.0.0-20261204203457-9fda8bac6203

// Temporary soft fork on jiaz/nsgo (branch pica: upstream main plus pending
// upstream fixes); drop once merged upstream and Pica upgrades:
//   - A test's hover enters a view again after a pick left it (branch
//     fix/macos-test-hover-reenter, https://github.com/nsgo-dev/nsgo/pull/4195).
//   - Scroll edges show only over content scrolled under and fade it over a
//     see-through background, as AppKit's do (branch fix/macos-edge-under,
//     https://github.com/nsgo-dev/nsgo/pull/4197): the Navigation list's rows
//     soften under its header as in Finder's sidebar, and stay drawn while
//     the list scrolls, as the fade follows the content's translation.
replace github.com/nsgo-dev/nsgo => github.com/jiaz/nsgo v0.0.1-nightly.20261208.0.20261211213724-ad22d48fe228
