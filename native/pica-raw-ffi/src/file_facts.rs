//! What a photo's file says about it without developing it: the camera's EXIF
//! and, in a RAW, the previews the camera embedded. Both read only the parts
//! of the file they need, so the viewer can read many files at once (the
//! info panel, the importer's dates, the grid's thumbnails).
use crate::{clear_err, guard_rc, release_freed_when_idle, set_err};
use rawmakase_interop::exif::{CameraExif, Field, tag};
use rawmakase_model::metadata::Location;
use std::ffi::CStr;
use std::fs::File;
use std::os::raw::c_char;
use std::path::Path;
use std::ptr;

const EXPOSURE_BIAS: u16 = 0x9204;
const FLASH: u16 = 0x9209;

/// A photo's EXIF, as `pica_raw_photo_exif` reads it. Numbers the file
/// doesn't have are 0; texts it doesn't have are empty. Texts are UTF-8,
/// NUL-terminated, cut short at a character's boundary when longer.
#[repr(C)]
pub struct PicaExif {
    /// Millimeters, and its 35 mm equivalent.
    pub focal_length: f64,
    pub focal_length_35: f64,
    /// The f-number (FNumber, else from the APEX ApertureValue).
    pub aperture: f64,
    /// Seconds (ExposureTime, else from the APEX ShutterSpeedValue).
    pub exposure_time: f64,
    /// Degrees, when `located`.
    pub latitude: f64,
    pub longitude: f64,
    pub iso: u32,
    /// The exposure compensation in EV as the camera wrote it, a fraction.
    pub bias_num: i32,
    pub bias_den: i32,
    /// The Flash tag's value, when `has_flash`.
    pub flash: u16,
    pub has_flash: u8,
    pub located: u8,
    /// The maker as RAWmakase spells it ("SONY" is "Sony", "NIKON
    /// CORPORATION" "Nikon"), and the model as the file names it.
    pub make: [u8; 64],
    pub model: [u8; 64],
    pub lens: [u8; 128],
    /// DateTimeOriginal with SubSecTimeOriginal's fraction of a second,
    /// when it has one ("2024:05:01 14:03:22.517"), and OffsetTimeOriginal
    /// ("+09:00").
    pub taken: [u8; 32],
    pub offset: [u8; 16],
}

/// An embedded preview, as `pica_raw_embedded_preview` reads it; freed with
/// `pica_raw_preview_free`.
#[repr(C)]
pub struct PicaPreview {
    pub ptr: *mut u8,
    pub len: usize,
    pub cap: usize,
    /// The RAW's orientation as an EXIF orientation (1 to 8); 0 when unknown.
    /// A camera stores its previews as the sensor saw them.
    pub orientation: u16,
    /// Whether it is the largest preview in the file.
    pub largest: u8,
    pub _pad: [u8; 5],
}

unsafe fn path_arg<'a>(p: *const c_char) -> Option<&'a Path> {
    if p.is_null() {
        return None;
    }
    let s = unsafe { CStr::from_ptr(p) }.to_str().ok()?;
    (!s.is_empty()).then(|| Path::new(s))
}

/// Copies `s` into `buf` NUL-terminated, cut at a character's boundary.
fn put_text(buf: &mut [u8], s: &str) {
    let mut n = s.len().min(buf.len() - 1);
    while !s.is_char_boundary(n) {
        n -= 1;
    }
    buf[..n].copy_from_slice(&s.as_bytes()[..n]);
    buf[n] = 0;
}

fn text(ex: &CameraExif, t: u16) -> String {
    ex.get(t).and_then(Field::text).unwrap_or_default()
}

/// The EXIF orientation of RAWmakase's flip code: bit 0 mirrors columns,
/// bit 1 mirrors rows, bit 2 swaps rows and columns (applied last).
pub(crate) fn exif_orientation(flip: i32) -> u16 {
    match flip {
        0 => 1,
        1 => 2,
        3 => 3,
        2 => 4,
        4 => 5,
        6 => 6,
        7 => 7,
        5 => 8,
        _ => 0,
    }
}

/// The facts of `ex`, with what a RAW's header knows filling those its EXIF
/// lacks: older cameras name their lens only in their maker notes (a Canon
/// EOS 450D's CR2), and a Panasonic RW2 keeps its ISO in its own tag.
fn fill(out: &mut PicaExif, ex: &CameraExif, path: &Path) {
    let info = ex.photo_info().unwrap_or_default();
    let number = |t: u16| {
        ex.get(t)
            .and_then(Field::number)
            .filter(|n| n.is_finite() && *n > 0.)
    };
    out.focal_length = info.focal.unwrap_or(0.);
    out.focal_length_35 = number(tag::FOCAL_LENGTH_IN_35MM).unwrap_or(0.);
    out.aperture = info.aperture.unwrap_or(0.);
    out.exposure_time = info.exposure.unwrap_or(0.);
    out.iso = info
        .iso
        .map_or(0, |iso| iso.round().min(u32::MAX as f64) as u32);
    if let Some(f) = ex.get(EXPOSURE_BIAS)
        && let Some(word) = f.bytes.get(..8)
    {
        out.bias_num = i32::from_le_bytes(word[..4].try_into().unwrap_or_default());
        out.bias_den = i32::from_le_bytes(word[4..].try_into().unwrap_or_default());
    }
    if let Some(flash) = ex.get(FLASH).and_then(Field::number) {
        out.flash = flash as u16;
        out.has_flash = 1;
    }
    if let Some(Location::At { lat, lon, .. }) = ex.location() {
        out.latitude = lat;
        out.longitude = lon;
        out.located = 1;
    }
    let mut lens = text(ex, tag::LENS_MODEL);
    let rw2 = out.focal_length_35 == 0. && is_rw2(path);
    if (lens.is_empty() || out.iso == 0 || rw2)
        && rawmakase_decode::photo::source(path) == rawmakase_model::camera_data::Source::Raw
        && let Ok(mut file) = File::open(path)
        && let Some(h) = if rw2 {
            // An RW2's EXIF has the 35 mm equivalent only in the JPEG it
            // embeds, read with the header in the same pieces.
            rawmakase_raw::largest_preview_from_file(&mut file).map(|p| {
                if let Some(f35) = jpeg_exif(&p.preview)
                    .and_then(|tiff| rawmakase_interop::exif::read_tiffs(Some(tiff), None, None))
                    .and_then(|e| e.get(tag::FOCAL_LENGTH_IN_35MM).and_then(Field::number))
                    .filter(|n| n.is_finite() && *n > 0.)
                {
                    out.focal_length_35 = f35;
                }
                p.info
            })
        } else {
            rawmakase_raw::header_from_file(&mut file).map(|h| h.info)
        }
    {
        if lens.is_empty() {
            lens = h.lens.trim().to_string();
        }
        if out.iso == 0 && h.iso.is_finite() && h.iso > 0. {
            out.iso = h.iso.round() as u32;
        }
        if out.focal_length_35 == 0. && h.focal_35mm.is_finite() && h.focal_35mm > 0. {
            out.focal_length_35 = f64::from(h.focal_35mm);
        }
    }
    put_text(
        &mut out.make,
        &rawmakase_raw::maker_name(&text(ex, tag::MAKE)),
    );
    put_text(&mut out.model, &text(ex, tag::MODEL));
    put_text(&mut out.lens, &lens);
    put_text(&mut out.taken, &taken(ex));
    put_text(&mut out.offset, &text(ex, tag::OFFSET_TIME_ORIGINAL));
}

/// DateTimeOriginal, with SubSecTimeOriginal's digits (up to nanoseconds)
/// after it as the fraction of a second: "2024:05:01 14:03:22.517".
fn taken(ex: &CameraExif) -> String {
    let mut at = text(ex, tag::DATE_TIME_ORIGINAL);
    let sub = text(ex, tag::SUBSEC_TIME_ORIGINAL);
    let digits: String = sub
        .trim()
        .chars()
        .take_while(char::is_ascii_digit)
        .take(9)
        .collect();
    if !at.is_empty() && !digits.is_empty() {
        at.push('.');
        at.push_str(&digits);
    }
    at
}

/// Whether the file at `path` is a Panasonic RW2 or a Leica RWL, which keep
/// the 35 mm equivalent focal length only in the EXIF of the JPEG they embed.
fn is_rw2(path: &Path) -> bool {
    let mut head = [0u8; 4];
    File::open(path).is_ok_and(|mut f| std::io::Read::read_exact(&mut f, &mut head).is_ok())
        && head == *b"IIU\0"
}

/// The TIFF of the EXIF in `jpeg`'s APP1 segment, before its image data.
fn jpeg_exif(jpeg: &[u8]) -> Option<&[u8]> {
    if !jpeg.starts_with(&[0xff, 0xd8]) {
        return None;
    }
    let mut i = 2;
    while let [0xff, marker, ..] = jpeg.get(i..)? {
        match *marker {
            0xff => i += 1,
            0xd9 | 0xda => return None,
            marker => {
                let len = usize::from(u16::from_be_bytes([*jpeg.get(i + 2)?, *jpeg.get(i + 3)?]));
                let body = jpeg.get(i + 4..(i + 2 + len).max(i + 4))?;
                if marker == 0xe1
                    && let Some(tiff) = body.strip_prefix(b"Exif\0\0")
                {
                    return Some(tiff);
                }
                i += 2 + len.max(2);
            }
        }
    }
    None
}

/// Reads the camera EXIF of the photo at `path` (a RAW, JPEG, HEIF, TIFF,
/// PNG, WebP, AVIF or JPEG XL) into `out`, reading only the parts of the
/// file it is in: 0 when read, 1 when the file has none that can be read, -1
/// on a bad argument.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_exif(path: *const c_char, out: *mut PicaExif) -> i32 {
    guard_rc(|| {
        clear_err();
        let Some(path) = (unsafe { path_arg(path) }) else {
            set_err("path is not a UTF-8 path");
            return -1;
        };
        if out.is_null() {
            set_err("null argument");
            return -1;
        }
        // SAFETY: the caller passes a PicaExif to fill; all of its bit
        // patterns of zeros are valid.
        let out = unsafe {
            ptr::write_bytes(out, 0, 1);
            &mut *out
        };
        let Some(ex) = rawmakase_decode::photo::camera_exif(path) else {
            return 1;
        };
        fill(out, &ex, path);
        release_freed_when_idle();
        0
    })
}

/// Reads an embedded preview of the RAW at `path` into `out`, without its
/// sensor data: the largest when `min_side` is 0, else the smallest that
/// still reaches `min_side` pixels on its long side and has the largest's
/// shape, else the largest. 0 when read, 1 when the file can't be read this
/// way (not a RAW, a format not read in pieces, no preview found), -1 on a
/// bad argument. The preview is a JPEG or a JPEG XL.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_embedded_preview(
    path: *const c_char,
    min_side: u32,
    out: *mut PicaPreview,
) -> i32 {
    guard_rc(|| {
        clear_err();
        let Some(path) = (unsafe { path_arg(path) }) else {
            set_err("path is not a UTF-8 path");
            return -1;
        };
        if out.is_null() {
            set_err("null argument");
            return -1;
        }
        let Ok(file) = File::open(path) else {
            return 1;
        };
        let Some(mut previews) = rawmakase_raw::placeholder_previews_from_file(file) else {
            return 1;
        };
        let orientation = exif_orientation(previews.info.flip);
        let smaller = if min_side > 0 {
            previews.smaller(min_side)
        } else {
            None
        };
        let (mut data, largest) = match smaller {
            Some(data) => (data, false),
            None => match previews.largest() {
                Some(p) => (p.preview, true),
                None => return 1,
            },
        };
        let (ptr, len, cap) = (data.as_mut_ptr(), data.len(), data.capacity());
        std::mem::forget(data);
        unsafe {
            *out = PicaPreview {
                ptr,
                len,
                cap,
                orientation,
                largest: largest as u8,
                _pad: [0; 5],
            };
        }
        0
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_preview_free(preview: *mut PicaPreview) {
    if preview.is_null() {
        return;
    }
    let _ = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
        let p = unsafe { &mut *preview };
        if !p.ptr.is_null() && p.cap > 0 {
            unsafe { drop(Vec::from_raw_parts(p.ptr, p.len, p.cap)) };
        }
        p.ptr = ptr::null_mut();
        p.len = 0;
        p.cap = 0;
        release_freed_when_idle();
    }));
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ffi::CString;
    use std::io::Write;

    /// A JPEG with an EXIF segment holding `ifd0` and an EXIF directory
    /// holding `exif`, as a phone writes one (little-endian).
    fn jpeg_with_exif(
        ifd0: &[(u16, u16, u32, Vec<u8>)],
        exif: &[(u16, u16, u32, Vec<u8>)],
    ) -> Vec<u8> {
        // TIFF: header, IFD0 (its entries plus the EXIF pointer), the EXIF
        // directory, then the values that don't fit in four bytes.
        let ifd0_len = 2 + 12 * (ifd0.len() + 1) + 4;
        let exif_len = 2 + 12 * exif.len() + 4;
        let mut values = Vec::new();
        let values_at = 8 + ifd0_len + exif_len;
        let mut dir =
            |entries: &[(u16, u16, u32, Vec<u8>)], extra: Option<(u16, u32)>, out: &mut Vec<u8>| {
                let mut all: Vec<(u16, u16, u32, Vec<u8>)> = entries.to_vec();
                if let Some((t, v)) = extra {
                    all.push((t, 4, 1, v.to_le_bytes().to_vec()));
                }
                all.sort_by_key(|e| e.0);
                out.extend_from_slice(&(all.len() as u16).to_le_bytes());
                for (t, kind, count, bytes) in all {
                    out.extend_from_slice(&t.to_le_bytes());
                    out.extend_from_slice(&kind.to_le_bytes());
                    out.extend_from_slice(&count.to_le_bytes());
                    if bytes.len() <= 4 {
                        let mut word = bytes.clone();
                        word.resize(4, 0);
                        out.extend_from_slice(&word);
                    } else {
                        let at = (values_at + values.len()) as u32;
                        out.extend_from_slice(&at.to_le_bytes());
                        values.extend_from_slice(&bytes);
                        if values.len() % 2 == 1 {
                            values.push(0);
                        }
                    }
                }
                out.extend_from_slice(&0u32.to_le_bytes());
            };
        let mut tiff = b"II*\x00\x08\x00\x00\x00".to_vec();
        dir(ifd0, Some((0x8769, (8 + ifd0_len) as u32)), &mut tiff);
        dir(exif, None, &mut tiff);
        tiff.extend_from_slice(&values);
        let mut app1 = b"Exif\x00\x00".to_vec();
        app1.extend_from_slice(&tiff);
        let mut jpeg = vec![0xff, 0xd8, 0xff, 0xe1];
        jpeg.extend_from_slice(&((app1.len() + 2) as u16).to_be_bytes());
        jpeg.extend_from_slice(&app1);
        jpeg.extend_from_slice(&[0xff, 0xd9]);
        jpeg
    }

    fn ascii(t: u16, s: &str) -> (u16, u16, u32, Vec<u8>) {
        let mut b = s.as_bytes().to_vec();
        b.push(0);
        (t, 2, b.len() as u32, b)
    }

    fn rational(t: u16, kind: u16, n: i32, d: i32) -> (u16, u16, u32, Vec<u8>) {
        let mut b = n.to_le_bytes().to_vec();
        b.extend_from_slice(&d.to_le_bytes());
        (t, kind, 1, b)
    }

    fn short(t: u16, v: u16) -> (u16, u16, u32, Vec<u8>) {
        (t, 3, 1, v.to_le_bytes().to_vec())
    }

    fn cstr(b: &[u8]) -> &str {
        CStr::from_bytes_until_nul(b).unwrap().to_str().unwrap()
    }

    #[test]
    fn reads_a_phones_exif() {
        let dir = std::env::temp_dir().join(format!("pica-exif-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("IMG_0001.JPG");
        let jpeg = jpeg_with_exif(
            &[
                ascii(tag::MAKE, "Apple"),
                ascii(tag::MODEL, "iPhone 15 Pro"),
            ],
            &[
                rational(tag::EXPOSURE_TIME, 5, 1, 120),
                rational(tag::F_NUMBER, 5, 178, 100),
                short(tag::ISO, 80),
                ascii(tag::DATE_TIME_ORIGINAL, "2024:05:01 14:03:22"),
                ascii(tag::SUBSEC_TIME_ORIGINAL, "517"),
                ascii(tag::OFFSET_TIME_ORIGINAL, "+09:00"),
                rational(EXPOSURE_BIAS, 10, -2, 3),
                short(FLASH, 16),
                rational(tag::FOCAL_LENGTH, 5, 6765, 1000),
                short(tag::FOCAL_LENGTH_IN_35MM, 24),
                ascii(
                    tag::LENS_MODEL,
                    "iPhone 15 Pro back triple camera 6.765mm f/1.78",
                ),
            ],
        );
        std::fs::File::create(&path)
            .unwrap()
            .write_all(&jpeg)
            .unwrap();
        let c = CString::new(path.to_str().unwrap()).unwrap();
        let mut out = std::mem::MaybeUninit::<PicaExif>::uninit();
        assert_eq!(pica_raw_photo_exif(c.as_ptr(), out.as_mut_ptr()), 0);
        let out = unsafe { out.assume_init() };
        assert_eq!(cstr(&out.make), "Apple");
        assert_eq!(cstr(&out.model), "iPhone 15 Pro");
        assert_eq!(
            cstr(&out.lens),
            "iPhone 15 Pro back triple camera 6.765mm f/1.78"
        );
        assert_eq!(cstr(&out.taken), "2024:05:01 14:03:22.517");
        assert_eq!(cstr(&out.offset), "+09:00");
        assert!((out.exposure_time - 1. / 120.).abs() < 1e-9);
        assert!((out.aperture - 1.78).abs() < 1e-9);
        assert!((out.focal_length - 6.765).abs() < 1e-9);
        assert_eq!(out.focal_length_35, 24.);
        assert_eq!(out.iso, 80);
        assert_eq!((out.bias_num, out.bias_den), (-2, 3));
        assert_eq!((out.has_flash, out.flash), (1, 16));
        assert_eq!(out.located, 0);
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_file_without_exif_reads_as_none() {
        let dir = std::env::temp_dir().join(format!("pica-noexif-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("a.jpg");
        std::fs::write(&path, [0xff, 0xd8, 0xff, 0xd9]).unwrap();
        let c = CString::new(path.to_str().unwrap()).unwrap();
        let mut out = std::mem::MaybeUninit::<PicaExif>::uninit();
        assert_eq!(pica_raw_photo_exif(c.as_ptr(), out.as_mut_ptr()), 1);
        let mut preview = std::mem::MaybeUninit::<PicaPreview>::uninit();
        assert_eq!(
            pica_raw_embedded_preview(c.as_ptr(), 0, preview.as_mut_ptr()),
            1
        );
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn makers_are_named_as_rawmakase_spells_them() {
        let dir = std::env::temp_dir().join(format!("pica-maker-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let path = dir.join("DSC_0001.JPG");
        let jpeg = jpeg_with_exif(
            &[
                ascii(tag::MAKE, "NIKON CORPORATION"),
                ascii(tag::MODEL, "NIKON Z 8"),
            ],
            &[short(tag::ISO, 64)],
        );
        std::fs::write(&path, jpeg).unwrap();
        let c = CString::new(path.to_str().unwrap()).unwrap();
        let mut out = std::mem::MaybeUninit::<PicaExif>::uninit();
        assert_eq!(pica_raw_photo_exif(c.as_ptr(), out.as_mut_ptr()), 0);
        let out = unsafe { out.assume_init() };
        assert_eq!((cstr(&out.make), cstr(&out.model)), ("Nikon", "NIKON Z 8"));
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_jpegs_exif_is_found_before_its_image() {
        let jpeg = jpeg_with_exif(
            &[ascii(tag::MAKE, "Panasonic")],
            &[short(tag::FOCAL_LENGTH_IN_35MM, 84)],
        );
        let tiff = jpeg_exif(&jpeg).expect("the EXIF");
        let ex = rawmakase_interop::exif::read_tiffs(Some(tiff), None, None).unwrap();
        let f35 = ex.get(tag::FOCAL_LENGTH_IN_35MM).and_then(Field::number);
        assert_eq!(f35, Some(84.));
        assert_eq!(jpeg_exif(&[0xff, 0xd8, 0xff, 0xda, 0, 2]), None);
        assert_eq!(jpeg_exif(&[0xff, 0xd8, 0xff, 0xe1, 0, 40]), None);
        assert_eq!(jpeg_exif(b"not a jpeg"), None);
    }

    #[test]
    fn texts_are_cut_at_a_characters_boundary() {
        let mut buf = [0xffu8; 8];
        put_text(&mut buf, "ab日本語");
        assert_eq!(cstr(&buf), "ab日");
    }

    #[test]
    fn flips_are_exif_orientations() {
        for o in 1..=8u32 {
            let flip = match o {
                2 => 1,
                3 => 3,
                4 => 2,
                5 => 4,
                6 => 6,
                7 => 7,
                8 => 5,
                _ => 0,
            };
            assert_eq!(exif_orientation(flip), o as u16);
        }
    }
}
