package folder

// ImageIO reads these besides the common formats: HEIF and AVIF, TIFF
// and BMP, and the camera RAW formats macOS knows.
var extensions = set(common,
	[]string{"heic", "heif", "hif", "avif", "tif", "tiff", "bmp", "ico", "jp2", "j2k", "psd", "tga", "exr"},
	[]string{"dng", "cr2", "cr3", "crw", "nef", "nrw", "arw", "srf", "sr2", "raf", "orf", "rw2", "rwl", "pef", "srw", "3fr", "fff", "iiq", "erf", "kdc", "dcr", "mos", "mrw", "x3f"},
)

// listsClips: a folder lists its clips, which the stage plays.
const listsClips = true
