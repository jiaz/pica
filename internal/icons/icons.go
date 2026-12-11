// Package icons provides Pica's 16px optical-grid UI icons, based on
// Pierre Computer Company's open-source icon library (Apache-2.0,
// https://github.com/pierrecomputer/icons).
package icons

import (
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

// NSGo mounts a core.Icon as an empty view, and never redraws it, until the
// process has parsed an SVG (core.ParseSVG turns icon mounting on). The icons
// here parse on first use, often in an SVGFunc that runs after its icon
// mounts, so the first icon a window mounts (the empty window's sidebar
// toggle) would stay blank. Parsing one at start makes every icon draw.
func init() { Check() }

type lazyIcon struct {
	once sync.Once
	svg  *core.SVG
}

func (l *lazyIcon) get(src string) *core.SVG {
	l.once.Do(func() {
		l.svg = core.MustParseSVG([]byte(src))
	})
	return l.svg
}

// Aperture returns a Pierre-matched 16px camera lens / aperture (1.25px stroke) icon.
func Aperture() *core.SVG {
	return cacheAperture.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><circle cx=\"8\" cy=\"8\" r=\"6.25\" stroke=\"currentColor\" stroke-width=\"1.25\"/><path d=\"M9.8 5.2L13.1 10.9M6.2 5.2H12.8M4.4 8L7.7 2.3M6.2 10.8L2.9 5.1M9.8 10.8H3.2M11.6 8L8.3 13.7\" stroke=\"currentColor\" stroke-width=\"1.15\" stroke-linecap=\"round\"/></svg>")
}

var cacheAperture lazyIcon

// ArrowUp returns a Pierre-matched 16px upward arrow (1.25px stroke) icon.
func ArrowUp() *core.SVG {
	return cacheArrowUp.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M8 13.375V2.875M3.875 7L8 2.875L12.125 7\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/></svg>")
}

var cacheArrowUp lazyIcon

// Check returns the Pierre v2 Beta IconCheck (outline-16px) icon.
func Check() *core.SVG {
	return cacheCheck.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13.0068 3.11635C13.2187 2.844 13.6113 2.79509 13.8837 3.00698C14.1561 3.21892 14.205 3.61151 13.9931 3.88393L6.99312 12.8839C6.8831 13.0253 6.71778 13.113 6.53902 13.1242C6.36009 13.1353 6.18433 13.0683 6.05757 12.9415L2.05757 8.94155C1.81395 8.69745 1.81368 8.30169 2.05757 8.05776C2.30165 7.81368 2.69826 7.81368 2.94234 8.05776L6.44136 11.5568L13.0068 3.11635Z\" fill=\"currentColor\"/></svg>")
}

var cacheCheck lazyIcon

// ChevronDown returns the Pierre v2 Beta IconChevron (outline-16px) icon.
func ChevronDown() *core.SVG {
	return cacheChevronDown.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M11.5576 5.55757C11.8016 5.31349 12.1983 5.31349 12.4423 5.55757C12.6864 5.80165 12.6864 6.19826 12.4423 6.44234L8.44234 10.4423C8.19826 10.6864 7.80165 10.6864 7.55757 10.4423L3.55757 6.44234C3.31349 6.19826 3.31349 5.80165 3.55757 5.55757C3.80165 5.31349 4.19826 5.31349 4.44234 5.55757L7.99995 9.11519L11.5576 5.55757Z\" fill=\"currentColor\"/></svg>")
}

var cacheChevronDown lazyIcon

// ChevronFirst returns the Pierre v2 Beta IconArrowBarLeft (outline-16px) icon.
func ChevronFirst() *core.SVG {
	return cacheChevronFirst.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M2.375 13V3C2.375 2.65482 2.65482 2.375 3 2.375C3.34518 2.375 3.625 2.65482 3.625 3V13C3.625 13.3452 3.34518 13.625 3 13.625C2.65482 13.625 2.375 13.3452 2.375 13ZM8.55762 4.55762C8.80169 4.31354 9.19831 4.31354 9.44238 4.55762C9.68646 4.80169 9.68646 5.19831 9.44238 5.44238L7.50977 7.375H13C13.3452 7.375 13.625 7.65482 13.625 8C13.625 8.34518 13.3452 8.625 13 8.625H7.50977L9.44238 10.5576C9.68646 10.8017 9.68646 11.1983 9.44238 11.4424C9.19831 11.6865 8.80169 11.6865 8.55762 11.4424L5.55762 8.44238C5.31354 8.19831 5.31354 7.80169 5.55762 7.55762L8.55762 4.55762Z\" fill=\"currentColor\"/></svg>")
}

var cacheChevronFirst lazyIcon

// ChevronLast returns the Pierre v2 Beta IconArrowBarRight (outline-16px) icon.
func ChevronLast() *core.SVG {
	return cacheChevronLast.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M12.375 13V3C12.375 2.65482 12.6548 2.375 13 2.375C13.3452 2.375 13.625 2.65482 13.625 3V13C13.625 13.3452 13.3452 13.625 13 13.625C12.6548 13.625 12.375 13.3452 12.375 13ZM6.55762 4.55762C6.80169 4.31354 7.19831 4.31354 7.44238 4.55762L10.4424 7.55762C10.6865 7.80169 10.6865 8.19831 10.4424 8.44238L7.44238 11.4424C7.19831 11.6865 6.80169 11.6865 6.55762 11.4424C6.31354 11.1983 6.31354 10.8017 6.55762 10.5576L8.49023 8.625H3C2.65482 8.625 2.375 8.34518 2.375 8C2.375 7.65482 2.65482 7.375 3 7.375H8.49023L6.55762 5.44238C6.31354 5.19831 6.31354 4.80169 6.55762 4.55762Z\" fill=\"currentColor\"/></svg>")
}

var cacheChevronLast lazyIcon

// ChevronLeft returns the Pierre v2 Beta IconChevron rotated 90deg icon.
func ChevronLeft() *core.SVG {
	return cacheChevronLeft.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><g transform=\"rotate(90 8 8)\"><path d=\"M11.5576 5.55757C11.8016 5.31349 12.1983 5.31349 12.4423 5.55757C12.6864 5.80165 12.6864 6.19826 12.4423 6.44234L8.44234 10.4423C8.19826 10.6864 7.80165 10.6864 7.55757 10.4423L3.55757 6.44234C3.31349 6.19826 3.31349 5.80165 3.55757 5.55757C3.80165 5.31349 4.19826 5.31349 4.44234 5.55757L7.99995 9.11519L11.5576 5.55757Z\" fill=\"currentColor\"/></g></svg>")
}

var cacheChevronLeft lazyIcon

// ChevronRight returns the Pierre v2 Beta IconChevron rotated -90deg icon.
func ChevronRight() *core.SVG {
	return cacheChevronRight.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><g transform=\"rotate(-90 8 8)\"><path d=\"M11.5576 5.55757C11.8016 5.31349 12.1983 5.31349 12.4423 5.55757C12.6864 5.80165 12.6864 6.19826 12.4423 6.44234L8.44234 10.4423C8.19826 10.6864 7.80165 10.6864 7.55757 10.4423L3.55757 6.44234C3.31349 6.19826 3.31349 5.80165 3.55757 5.55757C3.80165 5.31349 4.19826 5.31349 4.44234 5.55757L7.99995 9.11519L11.5576 5.55757Z\" fill=\"currentColor\"/></g></svg>")
}

var cacheChevronRight lazyIcon

// Copy returns the Pierre v2 Beta IconCopy (outline-16px) icon.
func Copy() *core.SVG {
	return cacheCopy.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13 10.75V12H7V10.75H13ZM14.75 9V3C14.75 2.0335 13.9665 1.25 13 1.25H7C6.0335 1.25 5.25 2.0335 5.25 3V9C5.25 9.9665 6.0335 10.75 7 10.75V12C5.34315 12 4 10.6569 4 9V3C4 1.34315 5.34315 0 7 0H13C14.6569 0 16 1.34315 16 3V9C16 10.6569 14.6569 12 13 12V10.75C13.9665 10.75 14.75 9.9665 14.75 9Z\" fill=\"currentColor\"/><path opacity=\"0.5\" d=\"M2.75 5.26953C1.90205 5.39095 1.25 6.11847 1.25 7V13C1.25 13.9665 2.0335 14.75 3 14.75H9C9.88153 14.75 10.6091 14.0979 10.7305 13.25H11.9883C11.8612 14.7898 10.5726 16 9 16H3C1.34315 16 0 14.6569 0 13V7C0 5.42735 1.21014 4.1378 2.75 4.01074V5.26953Z\" fill=\"currentColor\"/></svg>")
}

var cacheCopy lazyIcon

// Desktop returns the Pierre v1 IconDesktop (16px) icon.
func Desktop() *core.SVG {
	return cacheDesktop.get("<svg width=\"16\" height=\"16\" viewBox=\"0 0 16 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path fill-rule=\"evenodd\" clip-rule=\"evenodd\" d=\"M2.25 0C1.00736 0 0 1.00736 0 2.25V9.75C0 10.9926 1.00736 12 2.25 12H6.5V14.5H6C5.58579 14.5 5.25 14.8358 5.25 15.25C5.25 15.6642 5.58579 16 6 16H10C10.4142 16 10.75 15.6642 10.75 15.25C10.75 14.8358 10.4142 14.5 10 14.5H9.5V12H13.75C14.9926 12 16 10.9926 16 9.75V2.25C16 1.00736 14.9926 0 13.75 0H2.25ZM1.5 2.25C1.5 1.83579 1.83579 1.5 2.25 1.5H13.75C14.1642 1.5 14.5 1.83579 14.5 2.25V9.75C14.5 10.1642 14.1642 10.5 13.75 10.5H2.25C1.83579 10.5 1.5 10.1642 1.5 9.75V2.25Z\" fill=\"currentColor\"/></svg>")
}

var cacheDesktop lazyIcon

// Download returns a Pierre-matched 16px arrow down to a line (1.25px stroke) icon: import.
func Download() *core.SVG {
	return cacheDownload.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M8 2.4V10.4M4.6 7.1L8 10.5L11.4 7.1M3 13.4H13\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/></svg>")
}

var cacheDownload lazyIcon

// Eject returns a Pierre-matched 16px eject (1.25px stroke) icon: a
// triangle over a bar, as Finder's sidebar shows beside a removable disk.
func Eject() *core.SVG {
	return cacheEject.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M7.52 2.95C7.77 2.65 8.23 2.65 8.48 2.95L12.6 7.93C12.94 8.34 12.65 8.95 12.12 8.95H3.88C3.35 8.95 3.06 8.34 3.4 7.93L7.52 2.95Z\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><path d=\"M3.5 12.5H12.5\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\"/></svg>")
}

var cacheEject lazyIcon

// Ellipsis returns the Pierre 16px optical-weight horizontal ellipsis icon.
func Ellipsis() *core.SVG {
	return cacheEllipsis.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><circle cx=\"2.75\" cy=\"8\" r=\"1.35\" fill=\"currentColor\"/><circle cx=\"8\" cy=\"8\" r=\"1.35\" fill=\"currentColor\"/><circle cx=\"13.25\" cy=\"8\" r=\"1.35\" fill=\"currentColor\"/></svg>")
}

var cacheEllipsis lazyIcon

// ExternalLink returns the Pierre v2 Beta IconArrowUpRight (outline-16px) icon.
func ExternalLink() *core.SVG {
	return cacheExternalLink.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13.6252 9.5C13.6252 9.84518 13.3454 10.125 13.0002 10.125C12.655 10.125 12.3752 9.84518 12.3752 9.5V4.50977L3.44258 13.4424C3.1985 13.6865 2.80189 13.6865 2.55781 13.4424C2.31374 13.1983 2.31374 12.8017 2.55781 12.5576L11.4904 3.625H6.5002C6.15502 3.625 5.8752 3.34518 5.8752 3C5.8752 2.65482 6.15502 2.375 6.5002 2.375H13.0002C13.3454 2.375 13.6252 2.65482 13.6252 3V9.5Z\" fill=\"currentColor\"/></svg>")
}

var cacheExternalLink lazyIcon

// Film returns a Pierre-matched 16px film strip (1.25px stroke) icon: a clip with no thumbnail.
func Film() *core.SVG {
	return cacheFilm.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><rect x=\"2.125\" y=\"2.125\" width=\"11.75\" height=\"11.75\" rx=\"2\" stroke=\"currentColor\" stroke-width=\"1.25\"/><path d=\"M5 2.4V13.6M11 2.4V13.6M2.4 8H5M11 8H13.6M2.4 5.2H5M11 5.2H13.6M2.4 10.8H5M11 10.8H13.6\" stroke=\"currentColor\" stroke-width=\"1.15\"/></svg>")
}

var cacheFilm lazyIcon

// Folder returns the Pierre v2 Beta IconFolder (outline-16px) icon.
func Folder() *core.SVG {
	return cacheFolder.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M4.33301 1C4.76575 1 5.18701 1.14075 5.5332 1.40039L6.4668 2.09961C6.76966 2.32676 7.12972 2.46272 7.50488 2.49316L7.66699 2.5H13.5C14.8807 2.5 16 3.61929 16 5V12.5C16 13.8807 14.8807 15 13.5 15H2.5C1.11929 15 0 13.8807 0 12.5V3.5C0 2.11929 1.11929 1 2.5 1H4.33301ZM2.5 2.25C1.80964 2.25 1.25 2.80964 1.25 3.5V12.5C1.25 13.1904 1.80964 13.75 2.5 13.75H13.5C14.1904 13.75 14.75 13.1904 14.75 12.5V5C14.75 4.30964 14.1904 3.75 13.5 3.75H7.66699C6.96379 3.75 6.27936 3.52153 5.7168 3.09961L4.7832 2.40039C4.65338 2.30302 4.49529 2.25 4.33301 2.25H2.5ZM13 5C13.2761 5 13.5 5.22386 13.5 5.5V6.25H2.5V5.5C2.5 5.22386 2.72386 5 3 5H13Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolder lazyIcon

// FolderDown returns the Pierre v2 Beta IconArrowTrayDown (outline-16px) icon.
func FolderDown() *core.SVG {
	return cacheFolderDown.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M0.375 13V8C0.375 7.65482 0.654822 7.375 1 7.375C1.34518 7.375 1.625 7.65482 1.625 8V13C1.625 13.7594 2.24061 14.375 3 14.375H13C13.7594 14.375 14.375 13.7594 14.375 13V8C14.375 7.65482 14.6548 7.375 15 7.375C15.3452 7.375 15.625 7.65482 15.625 8V13C15.625 14.4497 14.4497 15.625 13 15.625H3C1.55025 15.625 0.375 14.4497 0.375 13ZM7.375 1C7.375 0.654822 7.65482 0.375 8 0.375C8.34518 0.375 8.625 0.654822 8.625 1V8.49023L11.0576 6.05762C11.3017 5.81354 11.6983 5.81354 11.9424 6.05762C12.1865 6.30169 12.1865 6.69831 11.9424 6.94238L8.44238 10.4424C8.19831 10.6865 7.80169 10.6865 7.55762 10.4424L4.05762 6.94238C3.81354 6.69831 3.81354 6.30169 4.05762 6.05762C4.30169 5.81354 4.69831 5.81354 4.94238 6.05762L7.375 8.49023V1Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolderDown lazyIcon

// FolderOpen returns the Pierre v2 Beta IconFolderOpen (outline-16px) icon.
func FolderOpen() *core.SVG {
	return cacheFolderOpen.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M4.33301 1C4.76575 1 5.18701 1.14075 5.5332 1.40039L6.4668 2.09961C6.76966 2.32676 7.12972 2.46272 7.50488 2.49316L7.66699 2.5H12C13.3807 2.5 14.5 3.61929 14.5 5V6.26562C15.2276 6.68369 15.6572 7.5412 15.459 8.43359L14.4619 12.915C14.447 13.004 14.4283 13.0912 14.4043 13.1768L14.3477 13.4336C14.1443 14.3487 13.3329 15 12.3955 15H2.5C1.11929 15 0 13.8807 0 12.5V3.5C0 2.11929 1.11929 1 2.5 1H4.33301ZM2.5 2.25C1.80964 2.25 1.25 2.80964 1.25 3.5V11.626L2.15234 7.56641C2.35569 6.65133 3.16709 6 4.10449 6H13.25V5C13.25 4.30964 12.6904 3.75 12 3.75H7.66699C6.96379 3.75 6.27936 3.52153 5.7168 3.09961L4.7832 2.40039C4.65338 2.30302 4.49529 2.25 4.33301 2.25H2.5Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolderOpen lazyIcon

// FolderTree returns the Pierre v2 Beta IconFileTree (outline-16px) icon.
func FolderTree() *core.SVG {
	return cacheFolderTree.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M2.125 0V2C2.125 2.75939 2.74061 3.375 3.5 3.375H5.375V1.75C5.375 0.990608 5.99061 0.375 6.75 0.375H8.68945C9.05388 0.37503 9.40334 0.519778 9.66113 0.777344L10.2227 1.33887C10.246 1.36201 10.2776 1.37497 10.3105 1.375H13.25C14.0094 1.375 14.625 1.99061 14.625 2.75V6.25C14.625 7.00939 14.0094 7.625 13.25 7.625H6.75C5.99061 7.625 5.375 7.00939 5.375 6.25V4.625H3.5C2.99508 4.625 2.52527 4.47949 2.125 4.23242V10C2.125 10.7594 2.74061 11.375 3.5 11.375H5.375V9.75C5.375 8.99061 5.99061 8.375 6.75 8.375H8.68945C9.05388 8.37503 9.40334 8.51978 9.66113 8.77734L10.2227 9.33887C10.246 9.36201 10.2776 9.37497 10.3105 9.375H13.25C14.0094 9.375 14.625 9.99061 14.625 10.75V14.25C14.625 15.0094 14.0094 15.625 13.25 15.625H6.75C5.99061 15.625 5.375 15.0094 5.375 14.25V12.625H3.5C2.05025 12.625 0.875 11.4497 0.875 10V0H2.125ZM6.75 9.625C6.68096 9.625 6.625 9.68096 6.625 9.75V14.25C6.625 14.319 6.68096 14.375 6.75 14.375H13.25C13.319 14.375 13.375 14.319 13.375 14.25V10.75C13.375 10.681 13.319 10.625 13.25 10.625H10.3105C9.94612 10.625 9.59666 10.4802 9.33887 10.2227L8.77734 9.66113C8.75397 9.63799 8.72236 9.62503 8.68945 9.625H6.75ZM6.75 1.625C6.68096 1.625 6.625 1.68096 6.625 1.75V6.25C6.625 6.31904 6.68096 6.375 6.75 6.375H13.25C13.319 6.375 13.375 6.31904 13.375 6.25V2.75C13.375 2.68096 13.319 2.625 13.25 2.625H10.3105C9.94612 2.62497 9.59666 2.48022 9.33887 2.22266L8.77734 1.66113C8.75397 1.63799 8.72236 1.62503 8.68945 1.625H6.75Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolderTree lazyIcon

// FolderUp returns the Pierre v2 Beta IconFolderBadgeArrowUp (outline-16px) icon.
func FolderUp() *core.SVG {
	return cacheFolderUp.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\" overflow=\"visible\"><path d=\"M4.33301 1C4.76575 1 5.18701 1.14075 5.5332 1.40039L6.4668 2.09961C6.76966 2.32676 7.12972 2.46272 7.50488 2.49316L7.66699 2.5H13.5C14.8807 2.5 16 3.61929 16 5V7.51562C15.6072 7.30032 15.1883 7.12763 14.75 7V5C14.75 4.30964 14.1904 3.75 13.5 3.75H7.66699C6.96379 3.75 6.27936 3.52153 5.7168 3.09961L4.7832 2.40039C4.65338 2.30302 4.49529 2.25 4.33301 2.25H2.5C1.80964 2.25 1.25 2.80964 1.25 3.5V12.5C1.25 13.1904 1.80964 13.75 2.5 13.75H6.79688C6.84854 14.1819 6.94397 14.5998 7.0791 15H2.5C1.11929 15 0 13.8807 0 12.5V3.5C0 2.11929 1.11929 1 2.5 1H4.33301ZM13 5C13.2761 5 13.5 5.22386 13.5 5.5V6.25H2.5V5.5C2.5 5.22386 2.72386 5 3 5H13Z\" fill=\"currentColor\"/><path d=\"M13 8C15.7614 8 18 10.2386 18 13C18 15.7614 15.7614 18 13 18C10.2386 18 8 15.7614 8 13C8 10.2386 10.2386 8 13 8ZM13.4424 10.0576C13.2289 9.84414 12.8988 9.81758 12.6562 9.97754L12.5576 10.0576L10.5576 12.0576C10.3135 12.3017 10.3135 12.6983 10.5576 12.9424C10.8017 13.1865 11.1983 13.1865 11.4424 12.9424L12.375 12.0098V15.5C12.375 15.8452 12.6548 16.125 13 16.125C13.3452 16.125 13.625 15.8452 13.625 15.5V12.0098L14.5576 12.9424C14.8017 13.1865 15.1983 13.1865 15.4424 12.9424C15.6865 12.6983 15.6865 12.3017 15.4424 12.0576L13.4424 10.0576Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolderUp lazyIcon

// Folders returns the Pierre v2 Beta IconFolders (outline-16px) icon.
func Folders() *core.SVG {
	return cacheFolders.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M7.08594 5C7.48371 5.00004 7.86522 5.15818 8.14648 5.43945L8.56055 5.85352C8.65428 5.94725 8.78151 5.99996 8.91406 6H14.5C15.3284 6 16 6.67157 16 7.5V13.5C16 14.3284 15.3284 15 14.5 15H5.5C4.67157 15 4 14.3284 4 13.5V6.5C4 5.67157 4.67157 5 5.5 5H7.08594Z\" fill=\"currentColor\"/><path opacity=\"0.4\" d=\"M3.08594 1C3.48371 1.00004 3.86522 1.15818 4.14648 1.43945L4.56055 1.85352C4.65428 1.94725 4.78151 1.99996 4.91406 2H10.5C11.3284 2 12 2.67157 12 3.5V4.75H9.22461L9.03027 4.55566C8.51476 4.04015 7.81539 3.75007 7.08594 3.75H5.5C3.98122 3.75 2.75 4.98122 2.75 6.5V11H1.5C0.671573 11 0 10.3284 0 9.5V2.5C0 1.67157 0.671573 1 1.5 1H3.08594Z\" fill=\"currentColor\"/></svg>")
}

var cacheFolders lazyIcon

// GalleryThumbnails returns the Pierre v1 IconDock (16px) icon.
func GalleryThumbnails() *core.SVG {
	return cacheGalleryThumbnails.get("<svg width=\"16\" height=\"16\" viewBox=\"0 0 16 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path d=\"M3 10C2.72386 10 2.5 10.2239 2.5 10.5V12C2.5 12.2761 2.72386 12.5 3 12.5H13C13.2761 12.5 13.5 12.2761 13.5 12V10.5C13.5 10.2239 13.2761 10 13 10H3Z\" fill=\"currentColor\"/><path fill-rule=\"evenodd\" clip-rule=\"evenodd\" d=\"M2.25 1C1.00736 1 0 2.00736 0 3.25V12.75C0 13.9926 1.00736 15 2.25 15H13.75C14.9926 15 16 13.9926 16 12.75V3.25C16 2.00736 14.9926 1 13.75 1H2.25ZM1.5 3.25C1.5 2.83579 1.83579 2.5 2.25 2.5H13.75C14.1642 2.5 14.5 2.83579 14.5 3.25V12.75C14.5 13.1642 14.1642 13.5 13.75 13.5H2.25C1.83579 13.5 1.5 13.1642 1.5 12.75V3.25Z\" fill=\"currentColor\"/></svg>")
}

var cacheGalleryThumbnails lazyIcon

// Histogram returns a Pierre-matched 16px histogram distribution (1.25px stroke) icon.
func Histogram() *core.SVG {
	return cacheHistogram.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M1.75 12.75C3.2 12.75 3.9 9.2 5.2 9.2C6.4 9.2 7.0 11.1 8.1 11.1C9.5 11.1 10.1 3.75 11.6 3.75C13.0 3.75 13.3 12.75 14.25 12.75\" fill=\"currentColor\" fill-opacity=\"0.22\"/><path d=\"M1.75 12.75C3.2 12.75 3.9 9.2 5.2 9.2C6.4 9.2 7.0 11.1 8.1 11.1C9.5 11.1 10.1 3.75 11.6 3.75C13.0 3.75 13.3 12.75 14.25 12.75M1.75 12.75H14.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/></svg>")
}

var cacheHistogram lazyIcon

// Image returns the Pierre v2 Beta IconImage (outline-16px) icon.
func Image() *core.SVG {
	return cacheImage.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13 1.375C14.4497 1.375 15.625 2.55025 15.625 4V12C15.625 13.4497 14.4497 14.625 13 14.625H3C1.55025 14.625 0.375 13.4497 0.375 12V4C0.375 2.55025 1.55025 1.375 3 1.375H13ZM3 2.625C2.24061 2.625 1.625 3.24061 1.625 4V11.4639L4.14844 9.30176C4.34672 9.1318 4.64239 9.14265 4.82715 9.32715L6.12207 10.6221C6.32655 10.8266 6.66109 10.8152 6.85156 10.5977L9.64844 7.40234C9.83891 7.18478 10.1734 7.17345 10.3779 7.37793L14.375 11.375V4C14.375 3.24061 13.7594 2.625 13 2.625H3ZM5.5 4C6.32843 4 7 4.67157 7 5.5C7 6.32843 6.32843 7 5.5 7C4.67157 7 4 6.32843 4 5.5C4 4.67157 4.67157 4 5.5 4Z\" fill=\"currentColor\"/></svg>")
}

var cacheImage lazyIcon

// ImageOff returns the Pierre v2 Beta IconImage with IconEyeSlash diagonal slash icon.
func ImageOff() *core.SVG {
	return cacheImageOff.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><g opacity=\"0.45\"><path d=\"M13 1.375C14.4497 1.375 15.625 2.55025 15.625 4V12C15.625 13.4497 14.4497 14.625 13 14.625H3C1.55025 14.625 0.375 13.4497 0.375 12V4C0.375 2.55025 1.55025 1.375 3 1.375H13ZM3 2.625C2.24061 2.625 1.625 3.24061 1.625 4V11.4639L4.14844 9.30176C4.34672 9.1318 4.64239 9.14265 4.82715 9.32715L6.12207 10.6221C6.32655 10.8266 6.66109 10.8152 6.85156 10.5977L9.64844 7.40234C9.83891 7.18478 10.1734 7.17345 10.3779 7.37793L14.375 11.375V4C14.375 3.24061 13.7594 2.625 13 2.625H3ZM5.5 4C6.32843 4 7 4.67157 7 5.5C7 6.32843 6.32843 7 5.5 7C4.67157 7 4 6.32843 4 5.5C4 4.67157 4.67157 4 5.5 4Z\" fill=\"currentColor\"/></g><path d=\"M1.55781 1.55757C1.80189 1.31349 2.1985 1.31349 2.44258 1.55757L14.4426 13.5576C14.6867 13.8016 14.6867 14.1983 14.4426 14.4423C14.1985 14.6864 13.8019 14.6864 13.5578 14.4423L1.55781 2.44234C1.31374 2.19826 1.31374 1.80165 1.55781 1.55757Z\" fill=\"currentColor\"/></svg>")
}

var cacheImageOff lazyIcon

// Info returns the Pierre v2 Beta IconCircleInfo (outline-16px) icon.
func Info() *core.SVG {
	return cacheInfo.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M14.75 8C14.75 4.27208 11.7279 1.25 8 1.25C4.27208 1.25 1.25 4.27208 1.25 8C1.25 11.7279 4.27208 14.75 8 14.75V16C3.58172 16 0 12.4183 0 8C0 3.58172 3.58172 0 8 0C12.4183 0 16 3.58172 16 8C16 12.4183 12.4183 16 8 16V14.75C11.7279 14.75 14.75 11.7279 14.75 8Z\" fill=\"currentColor\"/><path d=\"M8.875 9.99512H10.25V11.2451H6.25V9.99512H7.625V7.24512H6.75V5.99512H8.875V9.99512Z\" fill=\"currentColor\"/><path d=\"M8.75 5H7.25V3.5H8.75V5Z\" fill=\"currentColor\"/></svg>")
}

var cacheInfo lazyIcon

// InfoFill returns the Pierre v2 Beta IconCircleInfo (fill-16px) icon.
func InfoFill() *core.SVG {
	return cacheInfoFill.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M8 0C12.4183 0 16 3.58172 16 8C16 12.4183 12.4183 16 8 16C3.58172 16 0 12.4183 0 8C0 3.58172 3.58172 0 8 0ZM6.75 5.99512V7.24512H7.625V9.99512H6.25V11.2451H10.25V9.99512H8.875V5.99512H6.75ZM7.25 3.5V5H8.75V3.5H7.25Z\" fill=\"currentColor\"/></svg>")
}

var cacheInfoFill lazyIcon

// LayoutGrid returns the Pierre-matched 16px 2x2 grid (1.25px stroke) icon.
func LayoutGrid() *core.SVG {
	return cacheLayoutGrid.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><rect x=\"1.75\" y=\"1.75\" width=\"5\" height=\"5\" rx=\"1.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><rect x=\"9.25\" y=\"1.75\" width=\"5\" height=\"5\" rx=\"1.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><rect x=\"1.75\" y=\"9.25\" width=\"5\" height=\"5\" rx=\"1.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><rect x=\"9.25\" y=\"9.25\" width=\"5\" height=\"5\" rx=\"1.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/></svg>")
}

var cacheLayoutGrid lazyIcon

// Layers returns the Pierre-matched 16px stacked layers (1.25px stroke) icon.
func Layers() *core.SVG {
	return cacheLayers.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M8 1.75L14.25 5L8 8.25L1.75 5L8 1.75Z\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/><path d=\"M1.75 8L8 11.25L14.25 8\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/><path d=\"M1.75 11L8 14.25L14.25 11\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/></svg>")
}

var cacheLayers lazyIcon

// Maximize2 returns the Pierre v1 IconFullscreen (16px) icon.
func Maximize2() *core.SVG {
	return cacheMaximize2.get("<svg width=\"18\" height=\"16\" viewBox=\"0 0 18 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path d=\"M6.96973 7.96973C7.26262 7.67683 7.73738 7.67683 8.03027 7.96973C8.32317 8.26262 8.32317 8.73738 8.03027 9.03027L5.56055 11.5H7.25C7.66421 11.5 8 11.8358 8 12.25C8 12.6642 7.66421 13 7.25 13H3.75C3.33579 13 3 12.6642 3 12.25V8.75C3 8.33579 3.33579 8 3.75 8C4.16421 8 4.5 8.33579 4.5 8.75V10.4395L6.96973 7.96973Z\" fill=\"currentColor\"/><path d=\"M14.25 3C14.6642 3 15 3.33579 15 3.75V7.25C15 7.66421 14.6642 8 14.25 8C13.8358 8 13.5 7.66421 13.5 7.25V5.56055L11.0303 8.03027C10.7374 8.32317 10.2626 8.32317 9.96973 8.03027C9.67683 7.73738 9.67683 7.26262 9.96973 6.96973L12.4395 4.5H10.75C10.3358 4.5 10 4.16421 10 3.75C10 3.33579 10.3358 3 10.75 3H14.25Z\" fill=\"currentColor\"/><path fill-rule=\"evenodd\" clip-rule=\"evenodd\" d=\"M15.25 0C16.7688 3.22133e-08 18 1.23122 18 2.75V13.25C18 14.7688 16.7688 16 15.25 16H2.75C1.23122 16 0 14.7688 0 13.25V2.75C1.12747e-07 1.23122 1.23122 3.22128e-08 2.75 0H15.25ZM2.75 1.5C2.05964 1.5 1.5 2.05964 1.5 2.75V13.25C1.5 13.9404 2.05964 14.5 2.75 14.5H15.25C15.9404 14.5 16.5 13.9404 16.5 13.25V2.75C16.5 2.05964 15.9404 1.5 15.25 1.5H2.75Z\" fill=\"currentColor\"/></svg>")
}

var cacheMaximize2 lazyIcon

// Menu returns the Pierre v2 Beta IconMenu (outline-16px) icon.
func Menu() *core.SVG {
	return cacheMenu.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M14.25 11.375C14.5952 11.375 14.875 11.6548 14.875 12C14.875 12.3452 14.5952 12.625 14.25 12.625H1.75C1.40482 12.625 1.125 12.3452 1.125 12C1.125 11.6548 1.40482 11.375 1.75 11.375H14.25ZM14.25 7.375C14.5952 7.375 14.875 7.65482 14.875 8C14.875 8.34518 14.5952 8.625 14.25 8.625H1.75C1.40482 8.625 1.125 8.34518 1.125 8C1.125 7.65482 1.40482 7.375 1.75 7.375H14.25ZM14.25 3.375C14.5952 3.375 14.875 3.65482 14.875 4C14.875 4.34518 14.5952 4.625 14.25 4.625H1.75C1.40482 4.625 1.125 4.34518 1.125 4C1.125 3.65482 1.40482 3.375 1.75 3.375H14.25Z\" fill=\"currentColor\"/></svg>")
}

var cacheMenu lazyIcon

// Minimize2 returns the Pierre v2 Beta IconArrowsContract (outline-16px) icon.
func Minimize2() *core.SVG {
	return cacheMinimize2.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M8.37505 2.5C8.37505 2.15482 8.65487 1.875 9.00005 1.875C9.34523 1.875 9.62505 2.15482 9.62505 2.5V5.49023L13.5577 1.55762C13.8017 1.31354 14.1984 1.31354 14.4424 1.55762C14.6865 1.80169 14.6865 2.19831 14.4424 2.44238L10.5098 6.375H13.5C13.8452 6.375 14.125 6.65482 14.125 7C14.125 7.34518 13.8452 7.625 13.5 7.625H9.00005C8.65487 7.625 8.37505 7.34518 8.37505 7V2.5Z\" fill=\"currentColor\"/><path d=\"M7.62495 13.5C7.62495 13.8452 7.34513 14.125 6.99995 14.125C6.65477 14.125 6.37495 13.8452 6.37495 13.5V10.5098L2.44234 14.4424C2.19826 14.6865 1.80165 14.6865 1.55757 14.4424C1.31349 14.1983 1.31349 13.8017 1.55757 13.5576L5.49019 9.625H2.49995C2.15477 9.625 1.87495 9.34518 1.87495 9C1.87495 8.65482 2.15477 8.375 2.49995 8.375H6.99995C7.34513 8.375 7.62495 8.65482 7.62495 9V13.5Z\" fill=\"currentColor\"/></svg>")
}

var cacheMinimize2 lazyIcon

// Minus returns the Pierre v2 Beta IconMinus (outline-16px) icon.
func Minus() *core.SVG {
	return cacheMinus.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13 7.375C13.3452 7.375 13.625 7.65482 13.625 8C13.625 8.34518 13.3452 8.625 13 8.625H3C2.65482 8.625 2.375 8.34518 2.375 8C2.375 7.65482 2.65482 7.375 3 7.375H13Z\" fill=\"currentColor\"/></svg>")
}

var cacheMinus lazyIcon

// Palette returns the Pierre v1 IconThemes (16px) icon.
func Palette() *core.SVG {
	return cachePalette.get("<svg width=\"16\" height=\"17\" viewBox=\"0 0 16 17\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path opacity=\"0.15\" d=\"M15.9774 15.0106C15.9774 15.5629 15.5294 16.0107 14.9771 16.0107L6.18439 16.0097L15.6173 12.1031C15.7461 12.0497 15.8658 11.9835 15.9768 11.9081L15.9774 15.0106Z\" fill=\"currentColor\"/><path opacity=\"0.3\" d=\"M15.7582 9.89481C15.9695 10.405 15.7274 10.9901 15.2172 11.2014L7.08826 14.5677L14.3138 7.34305C14.4119 7.24499 14.4973 7.13905 14.5707 7.02762L15.7582 9.89481Z\" fill=\"currentColor\"/><path opacity=\"0.45\" d=\"M13.5978 5.23846C13.9882 5.62887 13.9879 6.26198 13.5978 6.65253L7.38489 12.8644L11.2872 3.44452C11.3413 3.31401 11.3802 3.18058 11.4054 3.04706L13.5978 5.23846Z\" fill=\"currentColor\"/><path opacity=\"0.6\" d=\"M9.82028 1.76465C10.3302 1.97615 10.5726 2.56119 10.3613 3.07129L6.99997 11.1855V1C6.99997 0.854439 6.98262 0.712898 6.95309 0.576172L9.82028 1.76465Z\" fill=\"currentColor\"/><path d=\"M5 0C5.55228 6.44255e-08 6 0.447715 6 1V13C6 14.6569 4.65685 16 3 16C1.34315 16 0 14.6569 0 13V1C0 0.447715 0.447715 1.61064e-08 1 0H5ZM3 12C2.44772 12 2 12.4477 2 13C2 13.5523 2.44772 14 3 14C3.55228 14 4 13.5523 4 13C4 12.4477 3.55228 12 3 12Z\" fill=\"currentColor\"/></svg>")
}

var cachePalette lazyIcon

// PanelLeft returns the Pierre v2 Beta IconSidebarLeft (outline-16px) icon.
func PanelLeft() *core.SVG {
	return cachePanelLeft.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M6.375 1.125V14.875H2.75C1.30025 14.875 0.125 13.6997 0.125 12.25V3.75C0.125 2.30025 1.30025 1.125 2.75 1.125H6.375ZM14.625 12.25V3.75C14.625 2.99061 14.0094 2.375 13.25 2.375H7.75V1.125H13.25C14.6997 1.125 15.875 2.30025 15.875 3.75V12.25C15.875 13.6997 14.6997 14.875 13.25 14.875H7.75V13.625H13.25C14.0094 13.625 14.625 13.0094 14.625 12.25ZM1.375 12.25C1.375 13.0094 1.99061 13.625 2.75 13.625H5.125V2.375H2.75C1.99061 2.375 1.375 2.99061 1.375 3.75V12.25Z\" fill=\"currentColor\"/></svg>")
}

var cachePanelLeft lazyIcon

// PanelLeftFill returns the Pierre v2 Beta IconSidebarLeft (fill-16px) icon.
func PanelLeftFill() *core.SVG {
	return cachePanelLeftFill.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M0.75 12.25V3.75C0.75 2.64543 1.64543 1.75 2.75 1.75H5.75V14.25H2.75C1.64543 14.25 0.75 13.3546 0.75 12.25Z\" fill=\"currentColor\"/><path d=\"M6.375 1.125V14.875H2.75C1.30025 14.875 0.125 13.6997 0.125 12.25V3.75C0.125 2.30025 1.30025 1.125 2.75 1.125H6.375ZM14.625 12.25V3.75C14.625 2.99061 14.0094 2.375 13.25 2.375H7.75V1.125H13.25C14.6997 1.125 15.875 2.30025 15.875 3.75V12.25C15.875 13.6997 14.6997 14.875 13.25 14.875H7.75V13.625H13.25C14.0094 13.625 14.625 13.0094 14.625 12.25ZM1.375 12.25C1.375 13.0094 1.99061 13.625 2.75 13.625H5.125V2.375H2.75C1.99061 2.375 1.375 2.99061 1.375 3.75V12.25Z\" fill=\"currentColor\"/></svg>")
}

var cachePanelLeftFill lazyIcon

// PanelRight returns the Pierre v2 Beta IconSidebarLeft mirrored horizontally (outline-16px) icon.
func PanelRight() *core.SVG {
	return cachePanelRight.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><g transform=\"translate(16 0) scale(-1 1)\"><path d=\"M6.375 1.125V14.875H2.75C1.30025 14.875 0.125 13.6997 0.125 12.25V3.75C0.125 2.30025 1.30025 1.125 2.75 1.125H6.375ZM14.625 12.25V3.75C14.625 2.99061 14.0094 2.375 13.25 2.375H7.75V1.125H13.25C14.6997 1.125 15.875 2.30025 15.875 3.75V12.25C15.875 13.6997 14.6997 14.875 13.25 14.875H7.75V13.625H13.25C14.0094 13.625 14.625 13.0094 14.625 12.25ZM1.375 12.25C1.375 13.0094 1.99061 13.625 2.75 13.625H5.125V2.375H2.75C1.99061 2.375 1.375 2.99061 1.375 3.75V12.25Z\" fill=\"currentColor\"/></g></svg>")
}

var cachePanelRight lazyIcon

// PanelRightFill returns the Pierre v2 Beta IconSidebarLeft mirrored horizontally (fill-16px) icon.
func PanelRightFill() *core.SVG {
	return cachePanelRightFill.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><g transform=\"translate(16 0) scale(-1 1)\"><path d=\"M0.75 12.25V3.75C0.75 2.64543 1.64543 1.75 2.75 1.75H5.75V14.25H2.75C1.64543 14.25 0.75 13.3546 0.75 12.25Z\" fill=\"currentColor\"/><path d=\"M6.375 1.125V14.875H2.75C1.30025 14.875 0.125 13.6997 0.125 12.25V3.75C0.125 2.30025 1.30025 1.125 2.75 1.125H6.375ZM14.625 12.25V3.75C14.625 2.99061 14.0094 2.375 13.25 2.375H7.75V1.125H13.25C14.6997 1.125 15.875 2.30025 15.875 3.75V12.25C15.875 13.6997 14.6997 14.875 13.25 14.875H7.75V13.625H13.25C14.0094 13.625 14.625 13.0094 14.625 12.25ZM1.375 12.25C1.375 13.0094 1.99061 13.625 2.75 13.625H5.125V2.375H2.75C1.99061 2.375 1.375 2.99061 1.375 3.75V12.25Z\" fill=\"currentColor\"/></g></svg>")
}

var cachePanelRightFill lazyIcon

// Pin returns the Pierre v1 IconPin (16px) icon.
func Pin() *core.SVG {
	return cachePin.get("<svg width=\"16\" height=\"16\" viewBox=\"0 0 16 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path fill-rule=\"evenodd\" clip-rule=\"evenodd\" d=\"M9.85355 0.353539C10.0488 0.158277 10.3654 0.158277 10.5607 0.353539L15.5104 5.30329C15.7057 5.49855 15.7057 5.81513 15.5104 6.01039L15.2315 6.28931C14.8825 6.63831 14.438 6.8762 13.954 6.97299L13.3738 7.08903C13.0834 7.14711 12.8167 7.28984 12.6073 7.49924L10.6441 9.46246C10.5135 9.59306 10.4469 9.8128 10.4913 10.0554C10.561 10.4357 10.6198 10.9586 10.5591 11.4947C10.4985 12.0301 10.313 12.622 9.85355 13.0815C9.65829 13.2767 9.34171 13.2767 9.14645 13.0815L6.31802 10.253L3.72183 12.8492C3.52657 13.0445 1.20998 15.0445 1.01472 14.8492C0.819459 14.654 2.81946 12.3374 3.01472 12.1421L5.61091 9.54593L2.78249 6.7175C2.58722 6.52224 2.58722 6.20566 2.78249 6.01039C3.24195 5.55093 3.83385 5.36548 4.36924 5.30483C4.90533 5.2441 5.42826 5.30295 5.80854 5.37264C6.05114 5.41709 6.27089 5.35042 6.40148 5.21982L8.3647 3.2566C8.57411 3.0472 8.71684 2.7805 8.77492 2.49012L8.89095 1.90993C8.98775 1.42595 9.22564 0.981458 9.57464 0.632456L9.85355 0.353539Z\" fill=\"currentColor\"/></svg>")
}

var cachePin lazyIcon

// Play returns a Pierre-matched 16px filled play triangle icon: a clip's mark.
func Play() *core.SVG {
	return cachePlay.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M4.5 2.9C4.5 2.32 5.13 1.96 5.63 2.26L13.13 7.36C13.6 7.67 13.6 8.33 13.13 8.64L5.63 13.74C5.13 14.04 4.5 13.68 4.5 13.1V2.9Z\" fill=\"currentColor\"/></svg>")
}

var cachePlay lazyIcon

// Pause returns a Pierre-matched 16px filled pause bars icon, the Play icon's pair.
func Pause() *core.SVG {
	return cachePause.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><rect x=\"3.75\" y=\"2.5\" width=\"3\" height=\"11\" rx=\"0.9\" fill=\"currentColor\"/><rect x=\"9.25\" y=\"2.5\" width=\"3\" height=\"11\" rx=\"0.9\" fill=\"currentColor\"/></svg>")
}

var cachePause lazyIcon

// Plus returns the Pierre v2 Beta IconPlus (outline-16px) icon.
func Plus() *core.SVG {
	return cachePlus.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M7.375 13V8.625H3C2.65482 8.625 2.375 8.34518 2.375 8C2.375 7.65482 2.65482 7.375 3 7.375H7.375V3C7.375 2.65482 7.65482 2.375 8 2.375C8.34518 2.375 8.625 2.65482 8.625 3V7.375H13C13.3452 7.375 13.625 7.65482 13.625 8C13.625 8.34518 13.3452 8.625 13 8.625H8.625V13C8.625 13.3452 8.34518 13.625 8 13.625C7.65482 13.625 7.375 13.3452 7.375 13Z\" fill=\"currentColor\"/></svg>")
}

var cachePlus lazyIcon

// RotateCcw returns the Pierre v1 IconReload mirrored horizontally icon.
func RotateCcw() *core.SVG {
	return cacheRotateCcw.get("<svg width=\"16\" height=\"16\" viewBox=\"0 0 16 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><g transform=\"translate(16 0) scale(-1 1)\"><path d=\"M7.93965 3.00031L7.34836 2.40902C7.05546 2.11613 7.05547 1.64126 7.34836 1.34836C7.64125 1.05547 8.11613 1.05547 8.40902 1.34836L10.5303 3.46968C10.671 3.61033 10.75 3.8011 10.75 4.00001C10.75 4.19893 10.671 4.38969 10.5303 4.53034L8.40902 6.65166C8.11613 6.94456 7.64125 6.94456 7.34836 6.65166C7.05547 6.35877 7.05547 5.8839 7.34836 5.591L8.42005 4.51931C8.28186 4.50654 8.14175 4.50001 8 4.50001C5.51472 4.50001 3.5 6.51473 3.5 9.00001C3.5 11.4853 5.51472 13.5 8 13.5C10.4853 13.5 12.5 11.4853 12.5 9.00001C12.5 8.5858 12.8358 8.25001 13.25 8.25001C13.6642 8.25001 14 8.5858 14 9.00001C14 12.3137 11.3137 15 8 15C4.68629 15 2 12.3137 2 9.00001C2 5.70645 4.65373 3.03269 7.93965 3.00031Z\" fill=\"currentColor\"/></g></svg>")
}

var cacheRotateCcw lazyIcon

// RotateCw returns the Pierre v1 IconReload (16px) icon.
func RotateCw() *core.SVG {
	return cacheRotateCw.get("<svg width=\"16\" height=\"16\" viewBox=\"0 0 16 16\" fill=\"none\" xmlns=\"http://www.w3.org/2000/svg\"><path d=\"M7.93965 3.00031L7.34836 2.40902C7.05546 2.11613 7.05547 1.64126 7.34836 1.34836C7.64125 1.05547 8.11613 1.05547 8.40902 1.34836L10.5303 3.46968C10.671 3.61033 10.75 3.8011 10.75 4.00001C10.75 4.19893 10.671 4.38969 10.5303 4.53034L8.40902 6.65166C8.11613 6.94456 7.64125 6.94456 7.34836 6.65166C7.05547 6.35877 7.05547 5.8839 7.34836 5.591L8.42005 4.51931C8.28186 4.50654 8.14175 4.50001 8 4.50001C5.51472 4.50001 3.5 6.51473 3.5 9.00001C3.5 11.4853 5.51472 13.5 8 13.5C10.4853 13.5 12.5 11.4853 12.5 9.00001C12.5 8.5858 12.8358 8.25001 13.25 8.25001C13.6642 8.25001 14 8.5858 14 9.00001C14 12.3137 11.3137 15 8 15C4.68629 15 2 12.3137 2 9.00001C2 5.70645 4.65373 3.03269 7.93965 3.00031Z\" fill=\"currentColor\"/></svg>")
}

var cacheRotateCw lazyIcon

// SDCard returns a Pierre-matched 16px memory card (1.25px stroke) icon: a
// card with a clipped corner and three contacts.
func SDCard() *core.SVG {
	return cacheSDCard.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M5.88 1.63H11.25C12.22 1.63 13 2.41 13 3.38V12.63C13 13.59 12.22 14.38 11.25 14.38H4.75C3.78 14.38 3 13.59 3 12.63V4.5L5.88 1.63Z\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><path d=\"M6.75 4.5V6.25M8.75 4.5V6.25M10.75 4.5V6.25\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\"/></svg>")
}

var cacheSDCard lazyIcon

// ScrollText returns the Pierre v2 Beta IconLogs (outline-16px) icon.
func ScrollText() *core.SVG {
	return cacheScrollText.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M13 1.375C14.4497 1.375 15.625 2.55025 15.625 4V12C15.625 13.4497 14.4497 14.625 13 14.625H3C1.55025 14.625 0.375 13.4497 0.375 12V4C0.375 2.55025 1.55025 1.375 3 1.375H13ZM3 2.625C2.24061 2.625 1.625 3.24061 1.625 4V12C1.625 12.7594 2.24061 13.375 3 13.375H13C13.7594 13.375 14.375 12.7594 14.375 12V4C14.375 3.24061 13.7594 2.625 13 2.625H3ZM4 10.5C4.27614 10.5 4.5 10.7239 4.5 11C4.5 11.2761 4.27614 11.5 4 11.5H3.5C3.22386 11.5 3 11.2761 3 11C3 10.7239 3.22386 10.5 3.5 10.5H4ZM9 10.5C9.27614 10.5 9.5 10.7239 9.5 11C9.5 11.2761 9.27614 11.5 9 11.5H6C5.72386 11.5 5.5 11.2761 5.5 11C5.5 10.7239 5.72386 10.5 6 10.5H9ZM12.5 10.5C12.7761 10.5 13 10.7239 13 11C13 11.2761 12.7761 11.5 12.5 11.5H12C11.7239 11.5 11.5 11.2761 11.5 11C11.5 10.7239 11.7239 10.5 12 10.5H12.5ZM4 8.5C4.27614 8.5 4.5 8.72386 4.5 9C4.5 9.27614 4.27614 9.5 4 9.5H3.5C3.22386 9.5 3 9.27614 3 9C3 8.72386 3.22386 8.5 3.5 8.5H4ZM10 8.5C10.2761 8.5 10.5 8.72386 10.5 9C10.5 9.27614 10.2761 9.5 10 9.5H6C5.72386 9.5 5.5 9.27614 5.5 9C5.5 8.72386 5.72386 8.5 6 8.5H10ZM12.5 8.5C12.7761 8.5 13 8.72386 13 9C13 9.27614 12.7761 9.5 12.5 9.5H12C11.7239 9.5 11.5 9.27614 11.5 9C11.5 8.72386 11.7239 8.5 12 8.5H12.5ZM4 6.5C4.27614 6.5 4.5 6.72386 4.5 7C4.5 7.27614 4.27614 7.5 4 7.5H3.5C3.22386 7.5 3 7.27614 3 7C3 6.72386 3.22386 6.5 3.5 6.5H4ZM10 6.5C10.2761 6.5 10.5 6.72386 10.5 7C10.5 7.27614 10.2761 7.5 10 7.5H6C5.72386 7.5 5.5 7.27614 5.5 7C5.5 6.72386 5.72386 6.5 6 6.5H10ZM12.5 6.5C12.7761 6.5 13 6.72386 13 7C13 7.27614 12.7761 7.5 12.5 7.5H12C11.7239 7.5 11.5 7.27614 11.5 7C11.5 6.72386 11.7239 6.5 12 6.5H12.5ZM12.5 4C12.7761 4 13 4.22386 13 4.5V5.5H3V4.5C3 4.22386 3.22386 4 3.5 4H12.5Z\" fill=\"currentColor\"/></svg>")
}

var cacheScrollText lazyIcon

// Server returns a Pierre-matched 16px server (1.25px stroke) icon: two
// stacked units with a light each, for a folder on a network share.
func Server() *core.SVG {
	return cacheServer.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M3.38 2.13H12.63C13.32 2.13 13.88 2.68 13.88 3.38V5.88C13.88 6.57 13.32 7.13 12.63 7.13H3.38C2.68 7.13 2.13 6.57 2.13 5.88V3.38C2.13 2.68 2.68 2.13 3.38 2.13Z\" stroke=\"currentColor\" stroke-width=\"1.25\"/><path d=\"M3.38 8.88H12.63C13.32 8.88 13.88 9.43 13.88 10.13V12.63C13.88 13.32 13.32 13.88 12.63 13.88H3.38C2.68 13.88 2.13 13.32 2.13 12.63V10.13C2.13 9.43 2.68 8.88 3.38 8.88Z\" stroke=\"currentColor\" stroke-width=\"1.25\"/><path d=\"M4.75 4.63H4.76M4.75 11.38H4.76\" stroke=\"currentColor\" stroke-width=\"1.5\" stroke-linecap=\"round\"/></svg>")
}

var cacheServer lazyIcon

// Settings returns the Pierre v2 Beta IconGear (outline-16px) icon.
func Settings() *core.SVG {
	return cacheSettings.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M9 0.375C9.28679 0.375 9.53689 0.570403 9.60645 0.848633L10.0293 2.54297L10.4229 2.70508L11.9209 1.80762L12.0166 1.76074C12.2443 1.67225 12.5072 1.724 12.6846 1.90137L14.0986 3.31543C14.3014 3.51822 14.3399 3.83318 14.1924 4.0791L13.2939 5.57617L13.4561 5.96973L15.1514 6.39355C15.4296 6.46311 15.625 6.71321 15.625 7V9C15.625 9.28679 15.4296 9.53689 15.1514 9.60645L13.4561 10.0293L13.2939 10.4229L14.1924 11.9209C14.3399 12.1668 14.3014 12.4818 14.0986 12.6846L12.6846 14.0986C12.4818 14.3014 12.1668 14.3399 11.9209 14.1924L10.4229 13.2939L10.0293 13.4561L9.60645 15.1514C9.53689 15.4296 9.28679 15.625 9 15.625H7C6.71321 15.625 6.46311 15.4296 6.39355 15.1514L5.96973 13.4561L5.57617 13.2939L4.0791 14.1924C3.83318 14.3399 3.51822 14.3014 3.31543 14.0986L1.90137 12.6846C1.69857 12.4818 1.66006 12.1668 1.80762 11.9209L2.70508 10.4229L2.54297 10.0293L0.848633 9.60645C0.570404 9.53689 0.375 9.28679 0.375 9V7C0.375 6.71321 0.570403 6.46311 0.848633 6.39355L2.54297 5.96973L2.70508 5.57617L1.80762 4.0791C1.66006 3.83318 1.69857 3.51822 1.90137 3.31543L3.31543 1.90137L3.39648 1.83301C3.59595 1.69177 3.86393 1.67851 4.0791 1.80762L5.57617 2.70508L5.96973 2.54297L6.39355 0.848633C6.46311 0.570403 6.71321 0.375 7 0.375H9ZM7.10645 3.15137C7.05844 3.3434 6.92211 3.50135 6.73926 3.57715L5.76465 3.98145C5.58172 4.05722 5.37291 4.04133 5.20312 3.93945L3.85352 3.12988L3.12988 3.85352L3.93945 5.20312C4.04132 5.37291 4.05722 5.58172 3.98145 5.76465L3.57715 6.73926C3.50135 6.92211 3.3434 7.05844 3.15137 7.10645L1.625 7.4873V8.51172L3.15137 8.89355C3.3434 8.94156 3.50135 9.07789 3.57715 9.26074L3.98145 10.2354C4.05722 10.4183 4.04133 10.6271 3.93945 10.7969L3.12988 12.1455L3.85352 12.8691L5.20312 12.0605L5.26855 12.0264C5.42471 11.956 5.60445 11.9522 5.76465 12.0186L6.73926 12.4229L6.80566 12.4551C6.95481 12.5387 7.06445 12.6806 7.10645 12.8486L7.48828 14.375H8.51172L8.89355 12.8486L8.91602 12.7783C8.97672 12.6184 9.10072 12.4892 9.26074 12.4229L10.2354 12.0186C10.4183 11.9428 10.6271 11.9587 10.7969 12.0605L12.1455 12.8691L12.8691 12.1455L12.0605 10.7969C11.9587 10.6271 11.9428 10.4183 12.0186 10.2354L12.4229 9.26074L12.4551 9.19434C12.5387 9.04519 12.6806 8.93555 12.8486 8.89355L14.375 8.51172V7.4873L12.8486 7.10645C12.6566 7.05844 12.4987 6.92211 12.4229 6.73926L12.0186 5.76465C11.9428 5.58172 11.9587 5.37291 12.0605 5.20312L12.8691 3.85352L12.1455 3.12988L10.7969 3.93945C10.6271 4.04132 10.4183 4.05722 10.2354 3.98145L9.26074 3.57715C9.07789 3.50135 8.94156 3.3434 8.89355 3.15137L8.51172 1.625H7.48828L7.10645 3.15137Z\" fill=\"currentColor\"/><path d=\"M9.375 8C9.375 7.24061 8.75939 6.625 8 6.625C7.24061 6.625 6.625 7.24061 6.625 8C6.625 8.75939 7.24061 9.375 8 9.375C8.75939 9.375 9.375 8.75939 9.375 8ZM10.625 8C10.625 9.44975 9.44975 10.625 8 10.625C6.55025 10.625 5.375 9.44975 5.375 8C5.375 6.55025 6.55025 5.375 8 5.375C9.44975 5.375 10.625 6.55025 10.625 8Z\" fill=\"currentColor\"/></svg>")
}

var cacheSettings lazyIcon

// Trash returns the Pierre v2 Beta IconTrash (outline-16px) icon.
func Trash() *core.SVG {
	return cacheTrash.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M10 0.125C10.1967 0.125 10.382 0.217621 10.5 0.375L11.8125 2.125H14.25C14.5952 2.125 14.875 2.40482 14.875 2.75C14.875 3.09518 14.5952 3.375 14.25 3.375H13.875V10C13.875 12.1707 13.5743 13.7312 12.5557 14.6992C11.5455 15.6591 9.99287 15.875 8 15.875C6.00713 15.875 4.45449 15.6591 3.44434 14.6992C2.42572 13.7312 2.125 12.1707 2.125 10V3.375H1.75C1.40482 3.375 1.125 3.09518 1.125 2.75C1.125 2.40482 1.40482 2.125 1.75 2.125H4.1875L5.5 0.375C5.61803 0.217621 5.80328 0.125 6 0.125H10ZM3.375 10C3.375 12.1525 3.69941 13.2168 4.30566 13.793C4.92051 14.3772 5.99287 14.625 8 14.625C10.0071 14.625 11.0795 14.3772 11.6943 13.793C12.3006 13.2168 12.625 12.1525 12.625 10V3.375H3.375V10ZM5.5 4.875C5.84518 4.875 6.125 5.15482 6.125 5.5V11.5C6.125 11.8452 5.84518 12.125 5.5 12.125C5.15482 12.125 4.875 11.8452 4.875 11.5V5.5C4.875 5.15482 5.15482 4.875 5.5 4.875ZM8 4.875C8.34518 4.875 8.625 5.15482 8.625 5.5V11.5C8.625 11.8452 8.34518 12.125 8 12.125C7.65482 12.125 7.375 11.8452 7.375 11.5V5.5C7.375 5.15482 7.65482 4.875 8 4.875ZM10.5 4.875C10.8452 4.875 11.125 5.15482 11.125 5.5V11.5C11.125 11.8452 10.8452 12.125 10.5 12.125C10.1548 12.125 9.875 11.8452 9.875 11.5V5.5C9.875 5.15482 10.1548 4.875 10.5 4.875ZM5.75 2.125H10.25L9.6875 1.375H6.3125L5.75 2.125Z\" fill=\"currentColor\"/></svg>")
}

var cacheTrash lazyIcon

// X returns the Pierre v2 Beta IconX (outline-16px) icon.
func X() *core.SVG {
	return cacheX.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M11.5576 3.55757C11.8016 3.31349 12.1983 3.31349 12.4423 3.55757C12.6864 3.80165 12.6864 4.19826 12.4423 4.44234L8.88472 7.99995L12.4423 11.5576C12.6864 11.8016 12.6864 12.1983 12.4423 12.4423C12.1983 12.6864 11.8016 12.6864 11.5576 12.4423L7.99995 8.88472L4.44234 12.4423C4.19826 12.6864 3.80165 12.6864 3.55757 12.4423C3.31349 12.1983 3.31349 11.8016 3.55757 11.5576L7.11519 7.99995L3.55757 4.44234C3.31349 4.19826 3.31349 3.80165 3.55757 3.55757C3.80165 3.31349 4.19826 3.31349 4.44234 3.55757L7.99995 7.11519L11.5576 3.55757Z\" fill=\"currentColor\"/></svg>")
}

var cacheX lazyIcon

// Volume returns a Pierre-matched 16px speaker with sound waves (1.25px stroke) icon: sound on.
func Volume() *core.SVG {
	return cacheVolume.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M2.25 6.1C2.25 5.71 2.56 5.4 2.95 5.4H4.9L7.83 2.92C8.16 2.64 8.66 2.88 8.66 3.31V12.69C8.66 13.12 8.16 13.36 7.83 13.08L4.9 10.6H2.95C2.56 10.6 2.25 10.29 2.25 9.9V6.1Z\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><path d=\"M10.9 5.9C11.43 6.46 11.75 7.2 11.75 8C11.75 8.8 11.43 9.54 10.9 10.1\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\"/><path d=\"M12.6 3.95C13.6 5.02 14.2 6.44 14.2 8C14.2 9.56 13.6 10.98 12.6 12.05\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\"/></svg>")
}

var cacheVolume lazyIcon

// VolumeOff returns a Pierre-matched 16px speaker crossed out (1.25px stroke) icon: muted.
func VolumeOff() *core.SVG {
	return cacheVolumeOff.get("<svg xmlns=\"http://www.w3.org/2000/svg\" fill=\"none\" viewBox=\"0 0 16 16\"><path d=\"M2.25 6.1C2.25 5.71 2.56 5.4 2.95 5.4H4.9L7.83 2.92C8.16 2.64 8.66 2.88 8.66 3.31V12.69C8.66 13.12 8.16 13.36 7.83 13.08L4.9 10.6H2.95C2.56 10.6 2.25 10.29 2.25 9.9V6.1Z\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linejoin=\"round\"/><path d=\"M10.75 6.1L14.05 9.9M14.05 6.1L10.75 9.9\" stroke=\"currentColor\" stroke-width=\"1.25\" stroke-linecap=\"round\"/></svg>")
}

var cacheVolumeOff lazyIcon
