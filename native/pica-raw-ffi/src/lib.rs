use rawmakase_core::{
    CacheLimits, Cancel, Context, Decode, Defaults, Frame, Image, Photo, Preset, Profile,
    RawDefaults, Recipe, Renderer, View,
};
use rawmakase_decode::photo::LensProfiles;
use rawmakase_model::lens::choice::LensProfileChoice;
use rawmakase_model::lens::lensfun;
use rawmakase_model::optics::LensCorrection;
use std::cell::RefCell;
use std::collections::HashSet;
use std::ffi::CStr;
use std::os::raw::c_char;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::path::{Path, PathBuf};
use std::ptr;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering};

#[cfg(target_os = "macos")]
mod alloc;
mod file_facts;

#[cfg(target_os = "macos")]
#[global_allocator]
static ALLOCATOR: alloc::ReturnsLargeBlocks = alloc::ReturnsLargeBlocks;

/// Renderers alive. Large blocks freed while one works are kept for reuse
/// (macOS, see `alloc`), and given back to the system once none is left.
static RENDERERS: AtomicUsize = AtomicUsize::new(0);

/// Gives the large blocks freed so far back to the system.
fn release_freed() {
    #[cfg(target_os = "macos")]
    alloc::release();
}

/// Gives the large blocks freed so far back to the system unless a renderer
/// is at work, which will reuse them.
fn release_freed_when_idle() {
    if RENDERERS.load(Ordering::Acquire) == 0 {
        release_freed();
    }
}

const ABI_VERSION: u32 = 5;

const GROUP_BUILTIN: u8 = 0;
const GROUP_ADOBE: u8 = 1;
const GROUP_CAMERA: u8 = 2;
const GROUP_CUSTOM: u8 = 3;

const LENS_SOURCE_NONE: u8 = 0;
const LENS_SOURCE_ADOBE: u8 = 1;
const LENS_SOURCE_BUILTIN: u8 = 2;
const LENS_SOURCE_LENSFUN: u8 = 3;

const LENS_ALIGN_LIGHTROOM: u8 = 0;
const LENS_ALIGN_CAMERA: u8 = 1;

/// Sony's in-camera ISP applies stronger distortion correction than rawmakase's
/// `1 + d / 16384` decoding of SubIFD `0x7037` (which matches Adobe Camera Raw /
/// Lightroom). Empirical fits across Sony A7 V + FE 20-70mm F4 G (20–70mm, both
/// barrel and pincushion) converge on an effective divisor of ~14800
/// (`16384 / 14800 ≈ 1.1070x`), applied via `LensProfileDistortionScale` when
/// the user selects Camera distortion alignment on interchangeable-lens Sony
/// ARWs using `0x7037` stand-in distortion (directly or via an Adobe LCP with
/// `PreferMetadataDistort="True"`).
const SONY_0X7037_LENS_CORRECTION_ON_XMP: &str = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
   xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/"
   xmlns:rawmakase="https://rawmakase.com/ns/xmp/1.0/"
   crs:LensProfileEnable="1"
   crs:LensProfileSetup="LensDefaults"
   crs:LensProfileDistortionScale="110.7027"
   crs:LensProfileVignettingScale="100"
   rawmakase:FileLensCorrection="1"/>
 </rdf:RDF>
</x:xmpmeta>"#;

const LENS_CORRECTION_ON_XMP: &str = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
   xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/"
   xmlns:rawmakase="https://rawmakase.com/ns/xmp/1.0/"
   crs:LensProfileEnable="1"
   crs:LensProfileSetup="LensDefaults"
   crs:LensProfileDistortionScale="100"
   crs:LensProfileVignettingScale="100"
   rawmakase:FileLensCorrection="1"/>
 </rdf:RDF>
</x:xmpmeta>"#;

const LENS_CORRECTION_OFF_XMP: &str = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
   xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/"
   xmlns:rawmakase="https://rawmakase.com/ns/xmp/1.0/"
   crs:LensProfileEnable="0"
   rawmakase:FileLensCorrection="0"/>
 </rdf:RDF>
</x:xmpmeta>"#;

thread_local! {
    static LAST_ERR: RefCell<String> = const { RefCell::new(String::new()) };
}

fn set_err(msg: impl Into<String>) {
    LAST_ERR.with(|e| *e.borrow_mut() = msg.into());
}

fn clear_err() {
    LAST_ERR.with(|e| e.borrow_mut().clear());
}

fn guard_ptr<T>(f: impl FnOnce() -> *mut T) -> *mut T {
    match catch_unwind(AssertUnwindSafe(f)) {
        Ok(p) => p,
        Err(_) => {
            set_err("rawengine: unexpected panic");
            ptr::null_mut()
        }
    }
}

fn guard_rc(f: impl FnOnce() -> i32) -> i32 {
    match catch_unwind(AssertUnwindSafe(f)) {
        Ok(rc) => rc,
        Err(_) => {
            set_err("rawengine: unexpected panic");
            -2
        }
    }
}

unsafe fn cstr_opt<'a>(p: *const c_char) -> Option<&'a str> {
    if p.is_null() {
        return None;
    }
    unsafe { CStr::from_ptr(p) }
        .to_str()
        .ok()
        .filter(|s| !s.is_empty())
}

fn copy_str_to_buf(s: &str, buf: *mut u8, cap: usize) -> usize {
    let bytes = s.as_bytes();
    if buf.is_null() || cap == 0 {
        return bytes.len();
    }
    let n = bytes.len().min(cap - 1);
    unsafe {
        ptr::copy_nonoverlapping(bytes.as_ptr(), buf, n);
        *buf.add(n) = 0;
    }
    n
}

fn cancel_of<'a>(p: *const AtomicBool) -> Cancel<'a> {
    if p.is_null() {
        Cancel::NEVER
    } else {
        Cancel::new(unsafe { &*p })
    }
}

struct AdobeLcpEntry {
    maker_dir: String,
    camera_prefix: String,
    lens_part: String,
    is_raw: bool,
    path: PathBuf,
}

pub struct PicaCtx {
    ctx: Context,
    defaults: Defaults,
    lenses: LensProfiles,
    lensfun: lensfun::installed::Handle,
    xmp_dir: PathBuf,
    xmp_seq: AtomicU64,
    adobe_base_profiles_dir: Option<PathBuf>,
    adobe_base_lenses_dir: Option<PathBuf>,
    adobe_lcp_index: OnceLock<Vec<AdobeLcpEntry>>,
    lens_on_preset: Option<Preset>,
    sony_lens_on_preset: Option<Preset>,
    lens_off_preset: Option<Preset>,
}

struct ProfileEntry {
    profile: Profile,
    group: u8,
}

pub struct PicaPhoto {
    photo: Photo,
    recipe: Recipe,
    default_recipe: Recipe,
    active_profile_name: String,
    default_profile_name: String,
    camera_name: String,
    profiles: Vec<ProfileEntry>,
    rendered: bool,
    lens_profile_name: String,
    lens_source: u8,
    lens_correction_enabled: bool,
    lens_alignment: u8,
    lens_on_preset: Option<Preset>,
    lens_camera_on_preset: Option<Preset>,
    lens_off_preset: Option<Preset>,
}

impl PicaPhoto {
    fn active_lens_on_preset(&self) -> Option<&Preset> {
        if self.lens_alignment == LENS_ALIGN_CAMERA {
            self.lens_camera_on_preset
                .as_ref()
                .or(self.lens_on_preset.as_ref())
        } else {
            self.lens_on_preset.as_ref()
        }
    }
}

pub struct PicaImage {
    image: Image,
}

pub struct PicaRenderer {
    renderer: Renderer,
}

#[repr(C)]
pub struct PicaPhotoInfo {
    pub raw_width: u32,
    pub raw_height: u32,
    pub profile_count: u32,
    pub is_rendered: u32,
}

#[repr(C)]
pub struct PicaFrame {
    pub ptr: *mut u8,
    pub len: usize,
    pub cap: usize,
    pub width: u32,
    pub height: u32,
    pub full_width: u32,
    pub full_height: u32,
    pub on_gpu: u8,
    pub _pad: [u8; 3],
}

fn camera_display_name(make: &str, model: &str) -> String {
    let make = make.trim();
    let model = model.trim();
    if model.is_empty() {
        return make.to_string();
    }
    if make.is_empty() {
        return model.to_string();
    }
    if model
        .to_ascii_lowercase()
        .starts_with(&make.to_ascii_lowercase())
    {
        model.to_string()
    } else {
        format!("{make} {model}")
    }
}

fn norm_camera_key(s: &str) -> String {
    s.chars()
        .filter(|c| c.is_ascii_alphanumeric())
        .map(|c| c.to_ascii_lowercase())
        .collect()
}

fn camera_name_matches(candidate: &str, make: &str, model: &str) -> bool {
    let cand = norm_camera_key(candidate);
    if cand.is_empty() {
        return false;
    }
    let full = norm_camera_key(&camera_display_name(make, model));
    if !full.is_empty() && cand == full {
        return true;
    }
    let m = norm_camera_key(model);
    if !m.is_empty() && cand == m {
        return true;
    }
    false
}

fn adobe_camera_raw_root() -> Option<PathBuf> {
    #[cfg(target_os = "macos")]
    {
        let p = PathBuf::from("/Library/Application Support/Adobe/CameraRaw");
        return p.is_dir().then_some(p);
    }
    #[cfg(target_os = "windows")]
    {
        let p = PathBuf::from(r"C:\ProgramData\Adobe\CameraRaw");
        return p.is_dir().then_some(p);
    }
    #[cfg(not(any(target_os = "macos", target_os = "windows")))]
    {
        None
    }
}

fn stage_adobe_base_file(src: &Path, dst_dir: &Path) -> bool {
    let Some(file_name) = src.file_name() else {
        return false;
    };
    let dst = dst_dir.join(file_name);
    // rawmakase's ProfileLibrary::collect checks DirEntry::file_type().is_file(),
    // which ignores symlinks; stage a regular copy of the ~50 KB profile file.
    if dst
        .symlink_metadata()
        .is_ok_and(|m| m.file_type().is_file())
    {
        return false;
    }
    let _ = std::fs::remove_file(&dst);
    let _ = std::fs::create_dir_all(dst_dir);
    std::fs::copy(src, &dst).is_ok()
}

fn adobe_lens_profiles_root() -> Option<PathBuf> {
    let p = adobe_camera_raw_root()?.join("LensProfiles").join("1.0");
    p.is_dir().then_some(p)
}

fn first_word_lower(s: &str) -> String {
    s.split(|c: char| !c.is_ascii_alphanumeric())
        .find(|w| !w.is_empty())
        .map(str::to_ascii_lowercase)
        .unwrap_or_default()
}

fn camera_make_matches_lcp(camera_make: &str, lcp_prefix: &str, maker_dir: &str) -> u8 {
    const SHARED_MOUNTS: [&[&str]; 2] = [
        &["sigma", "panasonic", "leica"],
        &["olympus", "om", "panasonic"],
    ];
    let cam = first_word_lower(camera_make);
    if cam.is_empty() {
        return 1;
    }
    let cam = if cam == "ricoh" {
        "pentax"
    } else {
        cam.as_str()
    };
    let pref = first_word_lower(lcp_prefix);
    let dir = first_word_lower(maker_dir);
    let pref = if pref == "ricoh" {
        "pentax"
    } else {
        pref.as_str()
    };
    let dir = if dir == "ricoh" {
        "pentax"
    } else {
        dir.as_str()
    };
    if pref == cam || (!pref.is_empty() && lcp_prefix.contains(cam)) {
        return 3;
    }
    if dir == cam {
        return 2;
    }
    if SHARED_MOUNTS
        .iter()
        .any(|group| group.contains(&cam) && (group.contains(&pref) || group.contains(&dir)))
    {
        return 1;
    }
    0
}

fn split_lens_tokens(s: &str) -> Vec<String> {
    let mut raw_tokens: Vec<String> = Vec::new();
    let mut cur = String::new();
    let mut cur_kind: u8 = 0; // 1 = alpha, 2 = numeric (digits + '.')
    let chars: Vec<char> = s.chars().collect();
    for (i, &c) in chars.iter().enumerate() {
        let is_dot_num =
            c == '.' && cur_kind == 2 && chars.get(i + 1).is_some_and(char::is_ascii_digit);
        let kind = if c.is_ascii_alphabetic() {
            1
        } else if c.is_ascii_digit() || is_dot_num {
            2
        } else {
            0
        };
        if kind == 0 {
            if !cur.is_empty() {
                raw_tokens.push(std::mem::take(&mut cur));
                cur_kind = 0;
            }
            continue;
        }
        if kind != cur_kind && !cur.is_empty() {
            raw_tokens.push(std::mem::take(&mut cur));
        }
        cur.push(c.to_ascii_lowercase());
        cur_kind = kind;
    }
    if !cur.is_empty() {
        raw_tokens.push(cur);
    }
    raw_tokens
        .into_iter()
        .filter_map(|mut t| {
            if t.chars().next().is_some_and(|c| c.is_ascii_digit()) {
                if let Some(stripped) = t.strip_suffix(".0") {
                    t = stripped.to_string();
                }
            }
            if t.is_empty() || t == "mm" || t == "f" || t == "raw" {
                None
            } else {
                Some(t)
            }
        })
        .collect()
}

fn collect_lcp_entries_in(root: &Path, depth: usize, top_dir: &str, out: &mut Vec<AdobeLcpEntry>) {
    if depth > 3 {
        return;
    }
    let Ok(entries) = std::fs::read_dir(root) else {
        return;
    };
    for entry in entries.flatten() {
        let p = entry.path();
        if p.is_dir() {
            let dir_name = if depth == 0 {
                p.file_name()
                    .and_then(|s| s.to_str())
                    .unwrap_or("")
                    .to_ascii_lowercase()
            } else {
                top_dir.to_string()
            };
            collect_lcp_entries_in(&p, depth + 1, &dir_name, out);
        } else if p.extension().is_some_and(|e| e.eq_ignore_ascii_case("lcp"))
            && let Some(stem) = p.file_stem().and_then(|s| s.to_str())
        {
            let lower = stem.to_ascii_lowercase();
            let is_raw = lower.ends_with("- raw") || lower.contains(" - raw");
            let (camera_prefix, lens_part) = if let Some(open) = lower.find('(')
                && let Some(close) = lower[open + 1..].rfind(')')
            {
                (
                    lower[..open].trim().to_string(),
                    lower[open + 1..open + 1 + close].trim().to_string(),
                )
            } else {
                (String::new(), lower)
            };
            out.push(AdobeLcpEntry {
                maker_dir: top_dir.to_string(),
                camera_prefix,
                lens_part,
                is_raw,
                path: p,
            });
        }
    }
}

fn build_adobe_lcp_index(root: &Path) -> Vec<AdobeLcpEntry> {
    let mut out = Vec::new();
    collect_lcp_entries_in(root, 0, "", &mut out);
    out
}

fn find_matching_adobe_lcps<'a>(
    index: &'a [AdobeLcpEntry],
    camera_make: &str,
    lens_name: &str,
) -> Vec<&'a Path> {
    let lens_tokens = split_lens_tokens(lens_name);
    if lens_tokens.is_empty() {
        return Vec::new();
    }
    let numeric_tokens: Vec<&str> = lens_tokens
        .iter()
        .filter(|t| t.chars().next().is_some_and(|c| c.is_ascii_digit()))
        .map(String::as_str)
        .collect();
    if numeric_tokens.is_empty() {
        return Vec::new();
    }
    let lens_set: HashSet<&str> = lens_tokens.iter().map(String::as_str).collect();

    let mut scored: Vec<(i32, &'a Path)> = Vec::new();
    for entry in index {
        let make_score =
            camera_make_matches_lcp(camera_make, &entry.camera_prefix, &entry.maker_dir);
        let cand_tokens = split_lens_tokens(&entry.lens_part);
        if cand_tokens.is_empty() {
            continue;
        }
        let cand_set: HashSet<&str> = cand_tokens.iter().map(String::as_str).collect();

        // Require the primary focal-length number(s) to appear in the LCP lens name.
        let matched_nums = numeric_tokens
            .iter()
            .filter(|n| cand_set.contains(**n))
            .count();
        if matched_nums == 0 {
            continue;
        }
        if numeric_tokens.len() >= 2 && matched_nums < 2 {
            continue;
        }

        let matched_total = lens_set.iter().filter(|t| cand_set.contains(**t)).count();
        if matched_total < 2 && lens_set.len() >= 2 {
            continue;
        }

        // Higher score for exact camera make, RAW profile, high token overlap,
        // and few extra unmatched tokens.
        let extra = cand_set.len().saturating_sub(matched_total) as i32;
        let missing = lens_set.len().saturating_sub(matched_total) as i32;
        let score = i32::from(make_score) * 40
            + (matched_nums as i32) * 25
            + (matched_total as i32) * 14
            + if entry.is_raw { 12 } else { 0 }
            - extra * 3
            - missing * 5;
        if score > 30 {
            scored.push((score, entry.path.as_path()));
        }
    }

    scored.sort_by(|a, b| b.0.cmp(&a.0).then_with(|| a.1.cmp(b.1)));
    scored.truncate(8);
    scored.into_iter().map(|(_, p)| p).collect()
}

fn stage_matching_adobe_lcps(
    index: &[AdobeLcpEntry],
    camera_make: &str,
    lens_name: &str,
    stage_dir: &Path,
) -> bool {
    let mut staged_any = false;
    for path in find_matching_adobe_lcps(index, camera_make, lens_name) {
        if stage_adobe_base_file(path, stage_dir) {
            staged_any = true;
        }
    }
    staged_any
}

fn format_builtin_lens_source(source: &str) -> String {
    if source == LensCorrection::DNG_OPCODES {
        "Built-in (DNG)".to_string()
    } else if source.is_empty() {
        "Camera built-in".to_string()
    } else {
        source.to_string()
    }
}

struct DetectedLens {
    name: String,
    source: u8,
    lensfun_xmp: Option<String>,
    sony_0x7037_scale: bool,
}

/// Returns true when `active` uses an interchangeable-lens Sony body's SubIFD
/// `0x7037` stand-in distortion table (either directly or via an Adobe LCP with
/// `PreferMetadataDistort="True"`, which may append an extrapolated knot past
/// `r = 1.0`). Fixed-lens Sony compacts (RX100 / ZV-1 / etc., where `m.lens`
/// already carries distortion) and Adobe LCPs with their own polynomial models
/// are excluded.
fn uses_sony_0x7037_stand_in_distortion(
    m: &rawmakase_model::camera_data::Metadata,
    active: &LensCorrection,
) -> bool {
    if m.lens
        .as_ref()
        .and_then(|l| l.distortion.as_ref())
        .is_some()
    {
        return false;
    }
    let Some(stand_in) = m.lens_stand_in.as_ref() else {
        return false;
    };
    if stand_in.source != LensCorrection::SONY_BUILTIN {
        return false;
    }
    let (Some(stand_in_dist), Some(active_dist)) =
        (stand_in.distortion.as_ref(), active.distortion.as_ref())
    else {
        return false;
    };
    active_dist.knots.starts_with(&stand_in_dist.knots)
        && active_dist.values.starts_with(&stand_in_dist.values)
}

fn xml_escape_attr(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&apos;"),
            _ => out.push(c),
        }
    }
    out
}

fn lensfun_xmp_preset(lens: &lensfun::Lens, db_timestamp: i64) -> String {
    let id = lens.identity();
    let label = lens.label();
    let mounts = id.mounts.join(";");
    let mut attrs = format!(
        r#"   crs:LensProfileEnable="1"
   crs:LensProfileSetup="Auto"
   crs:LensProfileDistortionScale="100"
   crs:LensProfileVignettingScale="100"
   rawmakase:FileLensCorrection="1"
   rawmakase:LensfunMaker="{}"
   rawmakase:LensfunModel="{}"
   rawmakase:LensfunCrop="{}"
   rawmakase:LensfunAspect="{}""#,
        xml_escape_attr(&id.maker),
        xml_escape_attr(&id.model),
        id.crop,
        id.aspect,
    );
    if !mounts.is_empty() {
        attrs.push_str(&format!(
            "\n   rawmakase:LensfunMounts=\"{}\"",
            xml_escape_attr(&mounts)
        ));
    }
    if !label.is_empty() {
        attrs.push_str(&format!(
            "\n   rawmakase:LensfunName=\"{}\"",
            xml_escape_attr(&label)
        ));
    }
    if db_timestamp > 0 {
        attrs.push_str(&format!(
            "\n   rawmakase:LensfunDatabase=\"{db_timestamp}\""
        ));
    }
    format!(
        r#"<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
   xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/"
   xmlns:rawmakase="https://rawmakase.com/ns/xmp/1.0/"
{attrs}/>
 </rdf:RDF>
</x:xmpmeta>"#
    )
}

fn detect_lens_correction(
    path: &Path,
    lenses: &LensProfiles,
    lf_handle: &lensfun::installed::Handle,
) -> DetectedLens {
    let meta = rawmakase_decode::photo::header_metadata(path, lenses)
        .or_else(|_| rawmakase_decode::photo::open(path, lenses).map(|r| r.metadata));
    let Ok(m) = meta else {
        return DetectedLens {
            name: String::new(),
            source: LENS_SOURCE_NONE,
            lensfun_xmp: None,
            sony_0x7037_scale: false,
        };
    };
    // 1. Prefer Adobe LCP profile when matched.
    let choice = LensProfileChoice::default();
    let resolved = choice.resolve(&m.lens_profiles, &m);
    if let Some(cand) = resolved.used
        && let Some(active) = cand.correction(&m)
    {
        let name = if cand.profile.name.is_empty() {
            cand.profile.filename.clone()
        } else {
            cand.profile.name.clone()
        };
        return DetectedLens {
            name,
            source: LENS_SOURCE_ADOBE,
            lensfun_xmp: None,
            sony_0x7037_scale: uses_sony_0x7037_stand_in_distortion(&m, active),
        };
    }
    // 2. Otherwise use camera/file built-in lens correction when present.
    if let Some(c) = m.lens_stand_in.as_ref().or(m.lens.as_ref()) {
        return DetectedLens {
            name: format_builtin_lens_source(&c.source),
            source: LENS_SOURCE_BUILTIN,
            lensfun_xmp: None,
            sony_0x7037_scale: uses_sony_0x7037_stand_in_distortion(&m, c),
        };
    }
    // 3. Fall back to the installed Lensfun database only when neither Adobe LCP
    //    nor a camera/file built-in correction exists for this photo.
    if let Some(installed) = lf_handle.get() {
        let frame = lensfun::choice::frame_size(&m);
        let lf_photo = lensfun::choice::photo_of(&m, frame);
        let matched = lensfun::matching::find(&installed.db, &lf_photo);
        if let lensfun::matching::Outcome::Unique(idx) = matched.outcome
            && let Some(lens) = installed.db.lenses.get(idx)
            && lens.refusal().is_none()
        {
            let cam = lensfun::choice::camera_for(&installed.db, &m);
            let lf_choice = lensfun::choice::LensfunChoice::of(lens, &installed.db, cam);
            if lf_choice.apply(&m).correction.is_some() {
                let name = if lens.label().is_empty() {
                    lens.model.shown.clone()
                } else {
                    lens.label()
                };
                return DetectedLens {
                    name,
                    source: LENS_SOURCE_LENSFUN,
                    lensfun_xmp: Some(lensfun_xmp_preset(lens, installed.manifest.version)),
                    sony_0x7037_scale: false,
                };
            }
        }
    }
    DetectedLens {
        name: String::new(),
        source: LENS_SOURCE_NONE,
        lensfun_xmp: None,
        sony_0x7037_scale: false,
    }
}

fn load_ephemeral_xmp_preset(ctx: &Context, dir: &Path, seq: u64, body: &str) -> Option<Preset> {
    let _ = std::fs::create_dir_all(dir);
    let path = dir.join(format!("lensfun-{}-{seq}.xmp", std::process::id()));
    std::fs::write(&path, body).ok()?;
    let loaded = ctx.load_preset(&path).ok();
    let _ = std::fs::remove_file(&path);
    loaded
}

fn load_inline_xmp_preset(ctx: &Context, dir: &Path, name: &str, body: &str) -> Option<Preset> {
    let _ = std::fs::create_dir_all(dir);
    let path = dir.join(name);
    let needs_write = std::fs::read_to_string(&path).ok().as_deref() != Some(body);
    if needs_write {
        let _ = std::fs::write(&path, body);
    }
    ctx.load_preset(&path).ok()
}

fn apply_lens_preset(
    photo: &Photo,
    recipe: &mut Recipe,
    rendered: bool,
    enabled: bool,
    on_preset: Option<&Preset>,
    off_preset: Option<&Preset>,
) {
    if rendered {
        return;
    }
    let preset = if enabled { on_preset } else { off_preset };
    if let Some(preset) = preset
        && let Ok(updated) = photo.apply_settings(recipe, preset, None)
    {
        *recipe = updated.recipe;
    }
}

fn classify_profile(name: &str, from_builtin_list: bool) -> u8 {
    let lower = name.to_ascii_lowercase();
    if lower.starts_with("rawmakase ")
        || lower == "embedded"
        || lower.starts_with("camera look")
        || lower.starts_with("apple proraw")
    {
        return GROUP_BUILTIN;
    }
    if lower.starts_with("adobe ") {
        return GROUP_ADOBE;
    }
    if lower.starts_with("camera ") {
        return GROUP_CAMERA;
    }
    if from_builtin_list {
        GROUP_BUILTIN
    } else {
        GROUP_CUSTOM
    }
}

fn profile_sort_key(group: u8, name: &str) -> (u8, u8, String) {
    let lower = name.to_ascii_lowercase();
    let priority = match group {
        GROUP_BUILTIN => match lower.as_str() {
            "rawmakase color" => 0,
            "rawmakase standard" => 1,
            "apple proraw" => 2,
            "apple proraw v2" => 3,
            "apple proraw monochrome" => 4,
            _ => 10,
        },
        GROUP_ADOBE => match lower.as_str() {
            "adobe color" => 0,
            "adobe vivid" => 1,
            "adobe landscape" => 2,
            "adobe portrait" => 3,
            "adobe neutral" => 4,
            "adobe monochrome" => 5,
            "adobe standard" => 9,
            _ => 6,
        },
        _ => 0,
    };
    (group, priority, lower)
}

fn collect_adobe_profiles(
    photo: &Photo,
    make: &str,
    model: &str,
    adobe_base_dir: Option<&Path>,
    seen: &mut HashSet<String>,
    out: &mut Vec<ProfileEntry>,
) {
    let Some(root) = adobe_camera_raw_root() else {
        return;
    };

    let mut try_load = |path: &Path| {
        if let Ok(prof) = photo.load_profile(path) {
            let name = prof.name().to_string();
            if !name.is_empty() && seen.insert(name.to_ascii_lowercase()) {
                let group = classify_profile(&name, false);
                out.push(ProfileEntry {
                    profile: prof,
                    group,
                });
            }
        }
    };

    // 1. Adobe Standard DCP for this camera (also staged as the base profile so
    //    Adobe Raw and Camera Matching XMP looks can compose cleanly over it).
    let std_dir = root.join("CameraProfiles").join("Adobe Standard");
    if let Ok(entries) = std::fs::read_dir(&std_dir) {
        for entry in entries.flatten() {
            let p = entry.path();
            if !p.is_file() || !p.extension().is_some_and(|e| e.eq_ignore_ascii_case("dcp")) {
                continue;
            }
            let Some(stem) = p.file_stem().and_then(|s| s.to_str()) else {
                continue;
            };
            let lower = stem.to_ascii_lowercase();
            let Some(end) = lower
                .rfind(" adobe standard")
                .or_else(|| lower.rfind(" adobe_standard"))
            else {
                continue;
            };
            let cam_part = &stem[..end];
            if camera_name_matches(cam_part, make, model) {
                if let Some(stage_dir) = adobe_base_dir {
                    stage_adobe_base_file(&p, stage_dir);
                }
                try_load(&p);
            }
        }
    }

    // 2. Camera Matching DCPs (Sony Creative Looks, Canon Picture Styles, etc.).
    let cam_dcp_dir = root.join("CameraProfiles").join("Camera");
    if let Ok(entries) = std::fs::read_dir(&cam_dcp_dir) {
        for entry in entries.flatten() {
            let dir = entry.path();
            if !dir.is_dir() {
                continue;
            }
            let Some(dir_name) = dir.file_name().and_then(|s| s.to_str()) else {
                continue;
            };
            if !camera_name_matches(dir_name, make, model) {
                continue;
            }
            if let Ok(files) = std::fs::read_dir(&dir) {
                for f in files.flatten() {
                    let fp = f.path();
                    if fp.is_file()
                        && fp
                            .extension()
                            .is_some_and(|e| e.eq_ignore_ascii_case("dcp"))
                    {
                        try_load(&fp);
                    }
                }
            }
        }
    }

    // 3. Universal Adobe Raw XMP looks (Adobe Color, Vivid, Portrait, Landscape,
    //    Neutral, Monochrome) — compose over the staged Adobe Standard DCP.
    let adobe_raw_xmp = root
        .join("Settings")
        .join("Adobe")
        .join("Profiles")
        .join("Adobe Raw");
    if let Ok(entries) = std::fs::read_dir(&adobe_raw_xmp) {
        for entry in entries.flatten() {
            let fp = entry.path();
            if fp.is_file()
                && fp
                    .extension()
                    .is_some_and(|e| e.eq_ignore_ascii_case("xmp"))
            {
                try_load(&fp);
            }
        }
    }

    // 4. Camera-specific XMP looks (e.g. Fujifilm X100VI CLASSIC Neg / NOSTALGIC Neg
    //    / BLEACH BYPASS / Sepia).
    let cam_xmp_root = root
        .join("Settings")
        .join("Adobe")
        .join("Profiles")
        .join("Camera");
    if let Ok(makes) = std::fs::read_dir(&cam_xmp_root) {
        let make_norm = norm_camera_key(make);
        for make_entry in makes.flatten() {
            let make_dir = make_entry.path();
            if !make_dir.is_dir() {
                continue;
            }
            let Some(mname) = make_dir.file_name().and_then(|s| s.to_str()) else {
                continue;
            };
            if !make_norm.is_empty() && norm_camera_key(mname) != make_norm {
                continue;
            }
            if let Ok(children) = std::fs::read_dir(&make_dir) {
                for child in children.flatten() {
                    let cp = child.path();
                    if cp.is_dir() {
                        if let Some(cname) = cp.file_name().and_then(|s| s.to_str())
                            && camera_name_matches(cname, make, model)
                            && let Ok(files) = std::fs::read_dir(&cp)
                        {
                            for f in files.flatten() {
                                let fp = f.path();
                                if fp.is_file()
                                    && fp
                                        .extension()
                                        .is_some_and(|e| e.eq_ignore_ascii_case("xmp"))
                                {
                                    try_load(&fp);
                                }
                            }
                        }
                    } else if cp.is_file()
                        && cp
                            .extension()
                            .is_some_and(|e| e.eq_ignore_ascii_case("xmp"))
                        && let Some(stem) = cp.file_stem().and_then(|s| s.to_str())
                    {
                        let lower = stem.to_ascii_lowercase();
                        if let Some(idx) = lower.find(" camera ") {
                            if camera_name_matches(&stem[..idx], make, model) {
                                try_load(&cp);
                            }
                        }
                    }
                }
            }
        }
    }

    // 5. Apple ProRAW XMP looks for Apple DNGs.
    if norm_camera_key(make) == "apple" {
        let apple_dir = root.join("Settings").join("Apple");
        if let Ok(entries) = std::fs::read_dir(&apple_dir) {
            for entry in entries.flatten() {
                let fp = entry.path();
                if fp.is_file()
                    && fp
                        .extension()
                        .is_some_and(|e| e.eq_ignore_ascii_case("xmp"))
                {
                    try_load(&fp);
                }
            }
        }
    }
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_abi_version() -> u32 {
    ABI_VERSION
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_last_error(buf: *mut u8, cap: usize) -> usize {
    LAST_ERR.with(|e| copy_str_to_buf(&e.borrow(), buf, cap))
}

/// Creates a shared rendering context.
///
/// `data_dirs` may hold one or more directory paths separated by `\n`; each
/// directory's `camera-profiles` and `lens-profiles` subdirectories are scanned
/// for installed `.dcp` / `.xmp` / lens profiles.
///
/// Full RAW decode disk caching is intentionally disabled (`keep_decodes(false)`)
/// so browsing large folders of 40–60 MP RAW files never fills the user's disk
/// with multi-hundred-megabyte uncompressed float buffers; `cache_dir`, when set,
/// is used only for lightweight metadata, Camera Look fit caches, and per-camera
/// symlinks to locally installed Adobe Standard base profiles.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_ctx_new(
    cache_dir: *const c_char,
    data_dirs: *const c_char,
    build_id: *const c_char,
) -> *mut PicaCtx {
    guard_ptr(|| {
        clear_err();
        let mut b = Context::builder().keep_decodes(false);
        let mut dirs: Vec<PathBuf> = Vec::new();
        if let Some(raw_dirs) = unsafe { cstr_opt(data_dirs) } {
            for s in raw_dirs
                .split('\n')
                .map(str::trim)
                .filter(|s| !s.is_empty())
            {
                dirs.push(PathBuf::from(s));
            }
        }
        let mut adobe_base_profiles_dir = None;
        let mut adobe_base_lenses_dir = None;
        let xmp_dir: PathBuf;
        if let Some(c) = unsafe { cstr_opt(cache_dir) } {
            let id = unsafe { cstr_opt(build_id) }.unwrap_or("pica-raw-3");
            b = b.cache(c, CacheLimits::default(), id);
            let adobe_base = PathBuf::from(c).join("adobe-base");
            adobe_base_profiles_dir = Some(adobe_base.join("camera-profiles"));
            adobe_base_lenses_dir = Some(adobe_base.join("lens-profiles"));
            dirs.push(adobe_base);
            xmp_dir = PathBuf::from(c).join("xmp");
        } else {
            xmp_dir = std::env::temp_dir().join("pica-raw-xmp");
        }
        let lenses = LensProfiles::in_data_dirs(&dirs);
        let lensfun = dirs
            .first()
            .map_or_else(lensfun::installed::Handle::none, |data| {
                lensfun::installed::Handle::installed_in(lensfun::installed::dir_in(data))
            });
        if !dirs.is_empty() {
            b = b.data_dirs(dirs);
        }
        match b.build() {
            Ok(ctx) => {
                let defaults = ctx.raw_defaults(&RawDefaults::default());
                let lens_on_preset = load_inline_xmp_preset(
                    &ctx,
                    &xmp_dir,
                    "lens-correction-on.xmp",
                    LENS_CORRECTION_ON_XMP,
                );
                let sony_lens_on_preset = load_inline_xmp_preset(
                    &ctx,
                    &xmp_dir,
                    "lens-correction-on-sony-0x7037.xmp",
                    SONY_0X7037_LENS_CORRECTION_ON_XMP,
                );
                let lens_off_preset = load_inline_xmp_preset(
                    &ctx,
                    &xmp_dir,
                    "lens-correction-off.xmp",
                    LENS_CORRECTION_OFF_XMP,
                );
                Box::into_raw(Box::new(PicaCtx {
                    ctx,
                    defaults,
                    lenses,
                    lensfun,
                    xmp_dir,
                    xmp_seq: AtomicU64::new(0),
                    adobe_base_profiles_dir,
                    adobe_base_lenses_dir,
                    adobe_lcp_index: OnceLock::new(),
                    lens_on_preset,
                    sony_lens_on_preset,
                    lens_off_preset,
                }))
            }
            Err(e) => {
                set_err(format!("{e:#}"));
                ptr::null_mut()
            }
        }
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_ctx_free(ctx: *mut PicaCtx) {
    if !ctx.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(ctx));
        }));
    }
    release_freed();
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_cancel_new() -> *mut AtomicBool {
    Box::into_raw(Box::new(AtomicBool::new(false)))
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_cancel_trigger(cancel: *mut AtomicBool) {
    if !cancel.is_null() {
        unsafe { (*cancel).store(true, Ordering::Release) };
    }
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_cancel_free(cancel: *mut AtomicBool) {
    if !cancel.is_null() {
        unsafe { drop(Box::from_raw(cancel)) };
    }
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_open(
    ctx: *mut PicaCtx,
    path: *const c_char,
    cancel: *const AtomicBool,
    out_info: *mut PicaPhotoInfo,
) -> *mut PicaPhoto {
    guard_ptr(|| {
        clear_err();
        if ctx.is_null() {
            set_err("null ctx");
            return ptr::null_mut();
        }
        let Some(path) = (unsafe { cstr_opt(path) }) else {
            set_err("invalid path");
            return ptr::null_mut();
        };
        let ctx = unsafe { &*ctx };
        let mut photo = match ctx.ctx.open(path, cancel_of(cancel)) {
            Ok(p) => p,
            Err(e) => {
                set_err(format!("{e:#}"));
                return ptr::null_mut();
            }
        };
        if !photo.metadata().rendered
            && let Some(stage_dir) = ctx.adobe_base_lenses_dir.as_deref()
        {
            let index = ctx.adobe_lcp_index.get_or_init(|| {
                adobe_lens_profiles_root()
                    .map(|root| build_adobe_lcp_index(&root))
                    .unwrap_or_default()
            });
            let meta = photo.metadata();
            if stage_matching_adobe_lcps(index, &meta.make, &meta.lens, stage_dir)
                && let Ok(reopened) = ctx.ctx.open(path, cancel_of(cancel))
            {
                photo = reopened;
            }
        }
        let started = match photo.starting_recipe(&ctx.defaults) {
            Ok(s) => s,
            Err(e) => {
                set_err(format!("{e:#}"));
                return ptr::null_mut();
            }
        };
        let meta = photo.metadata();
        let rendered = meta.rendered;
        let camera_name = camera_display_name(&meta.make, &meta.model);

        let detected_lens = if !rendered {
            detect_lens_correction(Path::new(path), &ctx.lenses, &ctx.lensfun)
        } else {
            DetectedLens {
                name: String::new(),
                source: LENS_SOURCE_NONE,
                lensfun_xmp: None,
                sony_0x7037_scale: false,
            }
        };
        let lens_profile_name = detected_lens.name;
        let lens_source = detected_lens.source;
        let photo_lens_on_preset = detected_lens
            .lensfun_xmp
            .as_deref()
            .and_then(|xmp| {
                let seq = ctx.xmp_seq.fetch_add(1, Ordering::Relaxed);
                load_ephemeral_xmp_preset(&ctx.ctx, &ctx.xmp_dir, seq, xmp)
            })
            .or_else(|| ctx.lens_on_preset.clone());
        let photo_lens_camera_on_preset = if detected_lens.sony_0x7037_scale {
            ctx.sony_lens_on_preset.clone()
        } else {
            None
        };

        let mut seen = HashSet::new();
        let mut profiles: Vec<ProfileEntry> = Vec::new();
        for p in photo.profiles() {
            let name = p.name().to_string();
            if !name.is_empty() && seen.insert(name.to_ascii_lowercase()) {
                let group = classify_profile(&name, true);
                profiles.push(ProfileEntry {
                    profile: p.clone(),
                    group,
                });
            }
        }
        if !rendered {
            collect_adobe_profiles(
                &photo,
                &meta.make,
                &meta.model,
                ctx.adobe_base_profiles_dir.as_deref(),
                &mut seen,
                &mut profiles,
            );
        }
        profiles.sort_by(|a, b| {
            profile_sort_key(a.group, a.profile.name())
                .cmp(&profile_sort_key(b.group, b.profile.name()))
        });

        // Deterministic starting profile matching Lightroom's Adobe Default
        // order across both first and subsequent opens: Adobe Color (when local
        // Adobe profiles are present), else Apple ProRAW / embedded DNG profile,
        // else RAWmakase Color, else the recipe's own starting profile.
        let mut recipe = started.recipe;
        if !rendered {
            let preferred = ["Adobe Color", "Apple ProRAW", "RAWmakase Color"];
            for want in preferred {
                if let Some(entry) = profiles
                    .iter()
                    .find(|e| e.profile.name().eq_ignore_ascii_case(want))
                {
                    if photo.set_profile(&mut recipe, &entry.profile).is_ok() {
                        break;
                    }
                }
            }
        }

        let default_profile_name = recipe
            .profile()
            .map(str::to_string)
            .or_else(|| profiles.first().map(|p| p.profile.name().to_string()))
            .unwrap_or_default();

        let default_recipe = recipe.clone();
        let lens_correction_enabled = true;
        apply_lens_preset(
            &photo,
            &mut recipe,
            rendered,
            lens_correction_enabled,
            photo_lens_on_preset.as_ref(),
            ctx.lens_off_preset.as_ref(),
        );

        if !out_info.is_null() {
            unsafe {
                (*out_info) = PicaPhotoInfo {
                    raw_width: meta.width,
                    raw_height: meta.height,
                    profile_count: profiles.len() as u32,
                    is_rendered: u32::from(rendered),
                };
            }
        }
        Box::into_raw(Box::new(PicaPhoto {
            photo,
            default_recipe,
            recipe,
            active_profile_name: default_profile_name.clone(),
            default_profile_name,
            camera_name,
            profiles,
            rendered,
            lens_profile_name,
            lens_source,
            lens_correction_enabled,
            lens_alignment: LENS_ALIGN_LIGHTROOM,
            lens_on_preset: photo_lens_on_preset,
            lens_camera_on_preset: photo_lens_camera_on_preset,
            lens_off_preset: ctx.lens_off_preset.clone(),
        }))
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_camera(
    photo: *const PicaPhoto,
    buf: *mut u8,
    cap: usize,
) -> usize {
    if photo.is_null() {
        return 0;
    }
    let p = unsafe { &*photo };
    copy_str_to_buf(&p.camera_name, buf, cap)
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_profile(
    photo: *const PicaPhoto,
    buf: *mut u8,
    cap: usize,
) -> usize {
    if photo.is_null() {
        return 0;
    }
    let p = unsafe { &*photo };
    copy_str_to_buf(&p.active_profile_name, buf, cap)
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_profile_count(photo: *const PicaPhoto) -> u32 {
    if photo.is_null() {
        return 0;
    }
    let p = unsafe { &*photo };
    p.profiles.len() as u32
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_profile_name(
    photo: *const PicaPhoto,
    idx: u32,
    buf: *mut u8,
    cap: usize,
) -> usize {
    if photo.is_null() {
        return 0;
    }
    let p = unsafe { &*photo };
    let Some(entry) = p.profiles.get(idx as usize) else {
        return 0;
    };
    copy_str_to_buf(entry.profile.name(), buf, cap)
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_profile_group(photo: *const PicaPhoto, idx: u32) -> u8 {
    if photo.is_null() {
        return GROUP_CUSTOM;
    }
    let p = unsafe { &*photo };
    p.profiles
        .get(idx as usize)
        .map_or(GROUP_CUSTOM, |e| e.group)
}

/// Switches `photo`'s active rendering profile to `name` (or resets to the
/// photo's starting default when `name` is null or empty). Returns 0 on success.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_set_profile(photo: *mut PicaPhoto, name: *const c_char) -> i32 {
    guard_rc(|| {
        clear_err();
        if photo.is_null() {
            set_err("null photo");
            return -1;
        }
        let p = unsafe { &mut *photo };
        let Some(target) = (unsafe { cstr_opt(name) }) else {
            let mut next_recipe = p.default_recipe.clone();
            let on_preset = p.active_lens_on_preset().cloned();
            apply_lens_preset(
                &p.photo,
                &mut next_recipe,
                p.rendered,
                p.lens_correction_enabled,
                on_preset.as_ref(),
                p.lens_off_preset.as_ref(),
            );
            p.recipe = next_recipe;
            p.active_profile_name = p.default_profile_name.clone();
            return 0;
        };
        let found = p
            .profiles
            .iter()
            .find(|e| e.profile.name() == target)
            .or_else(|| {
                p.profiles
                    .iter()
                    .find(|e| e.profile.name().eq_ignore_ascii_case(target))
            });
        let Some(entry) = found else {
            set_err(format!("profile not found: {target}"));
            return -1;
        };
        let mut next_recipe = p.default_recipe.clone();
        if let Err(e) = p.photo.set_profile(&mut next_recipe, &entry.profile) {
            set_err(format!("{e:#}"));
            return -1;
        }
        let on_preset = p.active_lens_on_preset().cloned();
        apply_lens_preset(
            &p.photo,
            &mut next_recipe,
            p.rendered,
            p.lens_correction_enabled,
            on_preset.as_ref(),
            p.lens_off_preset.as_ref(),
        );
        p.active_profile_name = next_recipe
            .profile()
            .map(str::to_string)
            .unwrap_or_else(|| entry.profile.name().to_string());
        p.recipe = next_recipe;
        0
    })
}

/// Enables or disables automatic lens distortion and vignetting correction on
/// `photo` while keeping the active camera color profile intact. Returns 0 on
/// success.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_set_lens_correction(photo: *mut PicaPhoto, enabled: u8) -> i32 {
    guard_rc(|| {
        clear_err();
        if photo.is_null() {
            set_err("null photo");
            return -1;
        }
        let p = unsafe { &mut *photo };
        let on = enabled != 0;
        p.lens_correction_enabled = on;
        let on_preset = p.active_lens_on_preset().cloned();
        apply_lens_preset(
            &p.photo,
            &mut p.recipe,
            p.rendered,
            on,
            on_preset.as_ref(),
            p.lens_off_preset.as_ref(),
        );
        0
    })
}

/// Switches how lens distortion correction is aligned on `photo` without
/// re-decoding the RAW sensor data:
/// - `0` (`LENS_ALIGN_LIGHTROOM`): match Adobe Camera Raw / Lightroom Classic (`100%`)
/// - `1` (`LENS_ALIGN_CAMERA`): match the camera's in-camera JPEG (`110.7%` for
///   Sony interchangeable-lens SubIFD `0x7037` stand-in distortion)
/// Returns 0 on success.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_set_lens_alignment(photo: *mut PicaPhoto, align: u8) -> i32 {
    guard_rc(|| {
        clear_err();
        if photo.is_null() {
            set_err("null photo");
            return -1;
        }
        let p = unsafe { &mut *photo };
        let next = if align == LENS_ALIGN_CAMERA {
            LENS_ALIGN_CAMERA
        } else {
            LENS_ALIGN_LIGHTROOM
        };
        p.lens_alignment = next;
        if p.lens_correction_enabled {
            let on_preset = p.active_lens_on_preset().cloned();
            apply_lens_preset(
                &p.photo,
                &mut p.recipe,
                p.rendered,
                true,
                on_preset.as_ref(),
                p.lens_off_preset.as_ref(),
            );
        }
        0
    })
}

/// Copies the matched lens correction profile name (e.g.
/// "Adobe (Sony FE 24-70mm F2.8 GM)", "Sony built-in", "Fujifilm built-in",
/// "Built-in (DNG)", or "" when none applies) into `buf`.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_lens_profile(
    photo: *const PicaPhoto,
    buf: *mut u8,
    cap: usize,
) -> usize {
    if photo.is_null() {
        return 0;
    }
    let p = unsafe { &*photo };
    copy_str_to_buf(&p.lens_profile_name, buf, cap)
}

/// Reports the source of `photo`'s matched lens correction:
/// 0 = none, 1 = Adobe LCP profile, 2 = camera/file built-in correction,
/// 3 = Lensfun fallback database.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_lens_source(photo: *const PicaPhoto) -> u8 {
    if photo.is_null() {
        return LENS_SOURCE_NONE;
    }
    let p = unsafe { &*photo };
    p.lens_source
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_free(photo: *mut PicaPhoto) {
    if !photo.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(photo));
        }));
    }
    release_freed_when_idle();
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_decode(
    photo: *const PicaPhoto,
    full: u8,
    cancel: *const AtomicBool,
) -> *mut PicaImage {
    guard_ptr(|| {
        clear_err();
        if photo.is_null() {
            set_err("null photo");
            return ptr::null_mut();
        }
        let p = unsafe { &*photo };
        let mode = if full != 0 {
            Decode::Full
        } else {
            Decode::Half
        };
        match p.photo.decode(mode, cancel_of(cancel)) {
            Ok(image) => Box::into_raw(Box::new(PicaImage { image })),
            Err(e) => {
                set_err(format!("{e:#}"));
                ptr::null_mut()
            }
        }
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_image_free(img: *mut PicaImage) {
    if !img.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(img));
        }));
    }
    release_freed_when_idle();
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_renderer_new(ctx: *mut PicaCtx) -> *mut PicaRenderer {
    guard_ptr(|| {
        clear_err();
        if ctx.is_null() {
            set_err("null ctx");
            return ptr::null_mut();
        }
        let ctx = unsafe { &*ctx };
        let r = Box::into_raw(Box::new(PicaRenderer {
            renderer: ctx.ctx.renderer(),
        }));
        RENDERERS.fetch_add(1, Ordering::AcqRel);
        r
    })
}

/// Frees `r`, with what it kept of the last photo it rendered, and gives the
/// large blocks freed so far back to the system once no renderer is left.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_renderer_free(r: *mut PicaRenderer) {
    if !r.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(r));
        }));
        RENDERERS.fetch_sub(1, Ordering::AcqRel);
    }
    release_freed_when_idle();
}

fn fill_frame(frame: Frame, full_w: u32, full_h: u32, out_frame: *mut PicaFrame) -> i32 {
    let width = frame.width();
    let height = frame.height();
    let on_gpu = u8::from(frame.on_gpu());
    let mut rgba = frame.into_rgba8();
    let ptr = rgba.as_mut_ptr();
    let len = rgba.len();
    let cap = rgba.capacity();
    std::mem::forget(rgba);
    unsafe {
        (*out_frame) = PicaFrame {
            ptr,
            len,
            cap,
            width,
            height,
            full_width: full_w,
            full_height: full_h,
            on_gpu,
            _pad: [0; 3],
        };
    }
    0
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_render_fit(
    r: *mut PicaRenderer,
    photo: *const PicaPhoto,
    img: *const PicaImage,
    max_edge: u32,
    cancel: *const AtomicBool,
    out_frame: *mut PicaFrame,
) -> i32 {
    guard_rc(|| {
        clear_err();
        if r.is_null() || photo.is_null() || img.is_null() || out_frame.is_null() {
            set_err("null argument");
            return -1;
        }
        let r = unsafe { &mut *r };
        let p = unsafe { &*photo };
        let i = unsafe { &*img };
        let (full_w, full_h) = i.image.output_size(&p.recipe).unwrap_or((0, 0));
        let view = if max_edge == 0 {
            View::Full
        } else {
            View::Fit(max_edge)
        };
        match r
            .renderer
            .render(&i.image, &p.recipe, view, cancel_of(cancel))
        {
            Ok(frame) => fill_frame(frame, full_w, full_h, out_frame),
            Err(e) => {
                set_err(format!("{e:#}"));
                -1
            }
        }
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_render_region(
    r: *mut PicaRenderer,
    photo: *const PicaPhoto,
    img: *const PicaImage,
    x: u32,
    y: u32,
    w: u32,
    h: u32,
    cancel: *const AtomicBool,
    out_frame: *mut PicaFrame,
) -> i32 {
    guard_rc(|| {
        clear_err();
        if r.is_null() || photo.is_null() || img.is_null() || out_frame.is_null() {
            set_err("null argument");
            return -1;
        }
        let r = unsafe { &mut *r };
        let p = unsafe { &*photo };
        let i = unsafe { &*img };
        let (full_w, full_h) = i.image.output_size(&p.recipe).unwrap_or((0, 0));
        let view = View::Region([x, y, w, h]);
        match r
            .renderer
            .render(&i.image, &p.recipe, view, cancel_of(cancel))
        {
            Ok(frame) => fill_frame(frame, full_w, full_h, out_frame),
            Err(e) => {
                set_err(format!("{e:#}"));
                -1
            }
        }
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_frame_free(frame: *mut PicaFrame) {
    if frame.is_null() {
        return;
    }
    let _ = catch_unwind(AssertUnwindSafe(|| {
        let f = unsafe { &mut *frame };
        if !f.ptr.is_null() && f.cap > 0 {
            unsafe {
                drop(Vec::from_raw_parts(f.ptr, f.len, f.cap));
            }
            f.ptr = ptr::null_mut();
            f.len = 0;
            f.cap = 0;
        }
    }));
}

/// Held by tests that free renderers, images or photos, which can give kept
/// blocks back, while the allocator's test watches them.
#[cfg(test)]
pub(crate) static FREEING: std::sync::Mutex<()> = std::sync::Mutex::new(());

#[cfg(test)]
mod tests {
    use super::*;

    fn mk_entry(maker_dir: &str, filename: &str) -> AdobeLcpEntry {
        let stem = filename.strip_suffix(".lcp").unwrap_or(filename);
        let lower = stem.to_ascii_lowercase();
        let is_raw = lower.ends_with("- raw") || lower.contains(" - raw");
        let (camera_prefix, lens_part) = if let Some(open) = lower.find('(')
            && let Some(close) = lower[open + 1..].rfind(')')
        {
            (
                lower[..open].trim().to_string(),
                lower[open + 1..open + 1 + close].trim().to_string(),
            )
        } else {
            (String::new(), lower)
        };
        AdobeLcpEntry {
            maker_dir: maker_dir.to_ascii_lowercase(),
            camera_prefix,
            lens_part,
            is_raw,
            path: PathBuf::from(format!("/adobe/{maker_dir}/{filename}")),
        }
    }

    #[test]
    fn split_lens_tokens_handles_canon_sony_nikon_sigma() {
        assert_eq!(
            split_lens_tokens("EF24-70mm f/2.8L II USM"),
            vec!["ef", "24", "70", "2.8", "l", "ii", "usm"]
        );
        assert_eq!(
            split_lens_tokens("18.0-55.0 mm f/3.5-5.6"),
            vec!["18", "55", "3.5", "5.6"]
        );
        assert_eq!(
            split_lens_tokens("FE 24-70mm F2.8 GM II"),
            vec!["fe", "24", "70", "2.8", "gm", "ii"]
        );
    }

    #[test]
    fn find_matching_adobe_lcps_ranks_exact_raw_profiles_first() {
        let index = vec![
            mk_entry("Sony", "SONY (Sony FE 24-70mm F2.8 GM).lcp"),
            mk_entry("Sony", "SONY (Sony FE 24-70mm F2.8 GM) - RAW.lcp"),
            mk_entry("Sony", "SONY (Sony FE 24-70mm F2.8 GM II) - RAW.lcp"),
            mk_entry("Sony", "SONY (Sony FE 50mm F1.4 GM) - RAW.lcp"),
            mk_entry(
                "Canon",
                "Canon EOS 5D Mark II (Canon EF 24-70mm f2.8 L II USM) - RAW.lcp",
            ),
            mk_entry("Sigma", "SONY (SIGMA 35mm F1.4 DG DN A021) - RAW.lcp"),
            mk_entry(
                "Sigma",
                "NIKON CORPORATION (Sigma_70-300mm_F4-5.6_DG_MACRO ) - RAW.lcp",
            ),
        ];

        let sony = find_matching_adobe_lcps(&index, "Sony", "FE 24-70mm F2.8 GM II");
        assert_eq!(
            sony.first()
                .and_then(|p| p.file_name())
                .and_then(|s| s.to_str()),
            Some("SONY (Sony FE 24-70mm F2.8 GM II) - RAW.lcp")
        );

        let canon = find_matching_adobe_lcps(&index, "Canon", "EF24-70mm f/2.8L II USM");
        assert_eq!(
            canon
                .first()
                .and_then(|p| p.file_name())
                .and_then(|s| s.to_str()),
            Some("Canon EOS 5D Mark II (Canon EF 24-70mm f2.8 L II USM) - RAW.lcp")
        );

        let sigma = find_matching_adobe_lcps(&index, "SONY", "35mm F1.4 DG DN | Art 021");
        assert_eq!(
            sigma
                .first()
                .and_then(|p| p.file_name())
                .and_then(|s| s.to_str()),
            Some("SONY (SIGMA 35mm F1.4 DG DN A021) - RAW.lcp")
        );
    }

    #[test]
    fn inline_lens_xmp_presets_parse_cleanly() {
        let dir = std::env::temp_dir().join(format!("pica-raw-xmp-test-{}", std::process::id()));
        let ctx = Context::builder().build().expect("context");
        let on = load_inline_xmp_preset(&ctx, &dir, "on.xmp", LENS_CORRECTION_ON_XMP);
        let off = load_inline_xmp_preset(&ctx, &dir, "off.xmp", LENS_CORRECTION_OFF_XMP);
        let _ = std::fs::remove_dir_all(&dir);
        assert!(on.is_some(), "LENS_CORRECTION_ON_XMP failed to parse");
        assert!(off.is_some(), "LENS_CORRECTION_OFF_XMP failed to parse");
    }

    #[test]
    fn builtin_lens_source_formats_dng_opcodes_cleanly() {
        assert_eq!(
            format_builtin_lens_source(LensCorrection::DNG_OPCODES),
            "Built-in (DNG)"
        );
        assert_eq!(format_builtin_lens_source("Sony built-in"), "Sony built-in");
    }

    /// Writes a minimal valid 64x64 16-bit Bayer RGGB DNG with EXIF Make/Model,
    /// FocalLength=35mm, FNumber=f/2, and the given EXIF LensModel plus a
    /// high-contrast grid pattern so radial lens distortion visibly shifts pixels.
    fn write_test_dng(path: &Path, lens_model: &str) {
        write_test_dng_with(path, lens_model, None);
    }

    /// `write_test_dng` with Sony's distortion table (SubIFD tag `0x7037`: its count,
    /// then that many values of `(ratio - 1) * 16384` from the centre to the corner,
    /// zero-padded to 16), as an interchangeable-lens body stores it.
    fn write_test_dng_with(path: &Path, lens_model: &str, sony_distortion: Option<&[i16]>) {
        let w: u32 = 64;
        let h: u32 = 64;
        let mut pixels = Vec::with_capacity((w * h * 2) as usize);
        for y in 0..h {
            for x in 0..w {
                let on_grid = (x % 8 == 0) || (y % 8 == 0);
                let val: u16 = if on_grid { 12000 } else { 2000 };
                pixels.extend_from_slice(&val.to_le_bytes());
            }
        }

        // Build little-endian TIFF/DNG:
        // Header (8) + IFD0 (17 entries = 2 + 17*12 + 4 = 210, 18 with Sony's SubIFD)
        // + ExifIFD (4 entries = 2 + 4*12 + 4 = 54) + Sony's SubIFD (1 entry = 18)
        // + overflow values + pixel strip.
        let mut buf: Vec<u8> = Vec::new();
        buf.extend_from_slice(b"II");
        buf.extend_from_slice(&42u16.to_le_bytes());
        buf.extend_from_slice(&8u32.to_le_bytes()); // IFD0 at offset 8

        let mut extra: Vec<u8> = Vec::new();
        let ifd0_count: u16 = 17 + u16::from(sony_distortion.is_some());
        let ifd0_size = 2 + usize::from(ifd0_count) * 12 + 4;
        let exif_ifd_off = (8 + ifd0_size) as u32;
        let exif_count: u16 = 4;
        let exif_size = 2 + usize::from(exif_count) * 12 + 4;
        // Sony's SubIFD: one entry, the distortion table.
        let sub_ifd_off = exif_ifd_off + exif_size as u32;
        let sub_ifd_size = if sony_distortion.is_some() {
            2 + 12 + 4
        } else {
            0
        };
        let extra_base = sub_ifd_off + sub_ifd_size;

        let push_extra = |extra: &mut Vec<u8>, data: &[u8]| -> u32 {
            let off = extra_base + extra.len() as u32;
            extra.extend_from_slice(data);
            if extra.len() % 2 == 1 {
                extra.push(0);
            }
            off
        };

        let make_bytes = b"SONY\0";
        let model_bytes = b"ILCE-7M4\0";
        let mut lens_bytes = lens_model.as_bytes().to_vec();
        lens_bytes.push(0);
        let make_off = push_extra(&mut extra, make_bytes);
        let model_off = push_extra(&mut extra, model_bytes);
        let lens_off = push_extra(&mut extra, &lens_bytes);

        // ColorMatrix1 (9 SRATIONAL = 72 bytes): identity-ish sRGB/XYZ matrix
        let mut cm1 = Vec::with_capacity(72);
        for &(n, d) in &[
            (10000i32, 10000i32),
            (0, 10000),
            (0, 10000),
            (0, 10000),
            (10000, 10000),
            (0, 10000),
            (0, 10000),
            (0, 10000),
            (10000, 10000),
        ] {
            cm1.extend_from_slice(&n.to_le_bytes());
            cm1.extend_from_slice(&d.to_le_bytes());
        }
        let cm1_off = push_extra(&mut extra, &cm1);

        // AsShotNeutral (3 RATIONAL = 24 bytes): [1, 1, 1]
        let mut asn = Vec::with_capacity(24);
        for _ in 0..3 {
            asn.extend_from_slice(&10000u32.to_le_bytes());
            asn.extend_from_slice(&10000u32.to_le_bytes());
        }
        let asn_off = push_extra(&mut extra, &asn);

        // FocalLength = 35/1, FNumber = 20/10, ExposureTime = 1/100
        let focal_off = push_extra(
            &mut extra,
            &[35u32.to_le_bytes(), 1u32.to_le_bytes()].concat(),
        );
        let fnum_off = push_extra(
            &mut extra,
            &[20u32.to_le_bytes(), 10u32.to_le_bytes()].concat(),
        );
        let exp_off = push_extra(
            &mut extra,
            &[1u32.to_le_bytes(), 100u32.to_le_bytes()].concat(),
        );

        let strip_off = push_extra(&mut extra, &pixels);
        let sony_distortion = sony_distortion.map(|table| {
            let bytes: Vec<u8> = table.iter().flat_map(|v| v.to_le_bytes()).collect();
            (table.len() as u32, push_extra(&mut extra, &bytes))
        });

        let write_entry = |buf: &mut Vec<u8>, tag: u16, ty: u16, count: u32, val: u32| {
            buf.extend_from_slice(&tag.to_le_bytes());
            buf.extend_from_slice(&ty.to_le_bytes());
            buf.extend_from_slice(&count.to_le_bytes());
            buf.extend_from_slice(&val.to_le_bytes());
        };

        // IFD0 entries in strictly ascending tag order
        buf.extend_from_slice(&ifd0_count.to_le_bytes());
        write_entry(&mut buf, 254, 4, 1, 0); // NewSubfileType = full image
        write_entry(&mut buf, 256, 4, 1, w); // ImageWidth
        write_entry(&mut buf, 257, 4, 1, h); // ImageLength
        write_entry(&mut buf, 258, 3, 1, 16); // BitsPerSample = 16
        write_entry(&mut buf, 259, 3, 1, 1); // Compression = uncompressed
        write_entry(&mut buf, 262, 3, 1, 32803); // PhotometricInterpretation = CFA
        write_entry(&mut buf, 271, 2, make_bytes.len() as u32, make_off); // Make
        write_entry(&mut buf, 272, 2, model_bytes.len() as u32, model_off); // Model
        write_entry(&mut buf, 273, 4, 1, strip_off); // StripOffsets
        write_entry(&mut buf, 277, 3, 1, 1); // SamplesPerPixel = 1
        write_entry(&mut buf, 278, 4, 1, h); // RowsPerStrip
        write_entry(&mut buf, 279, 4, 1, pixels.len() as u32); // StripByteCounts
        if sony_distortion.is_some() {
            write_entry(&mut buf, 330, 4, 1, sub_ifd_off); // SubIFDs
        }
        write_entry(&mut buf, 33421, 3, 2, (2u32 << 16) | 2u32); // CFARepeatPatternDim = [2, 2]
        write_entry(&mut buf, 33422, 1, 4, u32::from_le_bytes([0, 1, 1, 2])); // CFAPattern = RGGB
        write_entry(&mut buf, 34665, 4, 1, exif_ifd_off); // ExifIFD
        write_entry(&mut buf, 50706, 1, 4, u32::from_le_bytes([1, 4, 0, 0])); // DNGVersion 1.4.0.0
        write_entry(&mut buf, 50721, 10, 9, cm1_off); // ColorMatrix1
        // Note: AsShotNeutral omitted to stay at 17 entries; WhiteLevel defaults cleanly,
        // or let's verify count matches exactly (17 entries above).
        let _ = asn_off;
        buf.extend_from_slice(&0u32.to_le_bytes()); // next IFD = 0

        // ExifIFD entries in ascending tag order
        assert_eq!(buf.len() as u32, exif_ifd_off);
        buf.extend_from_slice(&exif_count.to_le_bytes());
        write_entry(&mut buf, 0x829A, 5, 1, exp_off); // ExposureTime
        write_entry(&mut buf, 0x829D, 5, 1, fnum_off); // FNumber
        write_entry(&mut buf, 0x920A, 5, 1, focal_off); // FocalLength
        write_entry(&mut buf, 0xA434, 2, lens_bytes.len() as u32, lens_off); // LensModel
        buf.extend_from_slice(&0u32.to_le_bytes());

        if let Some((count, off)) = sony_distortion {
            assert_eq!(buf.len() as u32, sub_ifd_off);
            buf.extend_from_slice(&1u16.to_le_bytes());
            write_entry(&mut buf, 0x7037, 8, count, off); // SSHORT
            buf.extend_from_slice(&0u32.to_le_bytes());
        }

        assert_eq!(buf.len() as u32, extra_base);
        buf.extend_from_slice(&extra);
        std::fs::write(path, &buf).expect("write test DNG");
    }

    #[test]
    fn ffi_lens_correction_applies_and_toggles_lcp_end_to_end() {
        let _freeing = FREEING.lock().unwrap_or_else(|e| e.into_inner());
        use std::ffi::CString;

        let root = std::env::temp_dir().join(format!("pica-lens-e2e-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&root);
        let data_dir = root.join("data");
        let lcp_dir = data_dir.join("lens-profiles");
        let cache_dir = root.join("cache");
        std::fs::create_dir_all(&lcp_dir).unwrap();
        std::fs::create_dir_all(&cache_dir).unwrap();

        let lcp_xml = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:stCamera="http://ns.adobe.com/photoshop/1.0/camera-profile">
<photoshop:CameraProfiles><rdf:Seq>
<rdf:li><rdf:Description stCamera:Make="SONY" stCamera:CameraRawProfile="True" stCamera:Lens="FE 35mm F1.4 GM"
 stCamera:LensPrettyName="Sony FE 35mm F1.4 GM" stCamera:ProfileName="Adobe (Sony FE 35mm F1.4 GM)" stCamera:SensorFormatFactor="1"
 stCamera:FocalLength="35" stCamera:ApertureValue="2">
 <stCamera:PerspectiveModel><rdf:Description stCamera:RadialDistortParam1="-0.25">
  <stCamera:VignetteModel stCamera:VignetteModelParam1="-0.5"/>
 </rdf:Description></stCamera:PerspectiveModel></rdf:Description></rdf:li>
</rdf:Seq></photoshop:CameraProfiles></rdf:Description></rdf:RDF></x:xmpmeta>"#;
        std::fs::write(
            lcp_dir.join("SONY (Sony FE 35mm F1.4 GM) - RAW.lcp"),
            lcp_xml,
        )
        .unwrap();

        let dng_path = root.join("test.dng");
        write_test_dng(&dng_path, "FE 35mm F1.4 GM");

        let c_cache = CString::new(cache_dir.to_str().unwrap()).unwrap();
        let c_data = CString::new(data_dir.to_str().unwrap()).unwrap();
        let c_build = CString::new("test-build").unwrap();
        let c_dng = CString::new(dng_path.to_str().unwrap()).unwrap();

        let ctx = pica_raw_ctx_new(c_cache.as_ptr(), c_data.as_ptr(), c_build.as_ptr());
        assert!(!ctx.is_null(), "pica_raw_ctx_new failed");

        let mut info = PicaPhotoInfo {
            raw_width: 0,
            raw_height: 0,
            profile_count: 0,
            is_rendered: 0,
        };
        let photo = pica_raw_open(ctx, c_dng.as_ptr(), ptr::null(), &mut info);
        assert!(!photo.is_null(), "pica_raw_open failed");

        assert_eq!(pica_raw_photo_lens_source(photo), LENS_SOURCE_ADOBE);
        let mut name_buf = [0u8; 256];
        let n = pica_raw_photo_lens_profile(photo, name_buf.as_mut_ptr(), name_buf.len());
        let lens_name = std::str::from_utf8(&name_buf[..n]).unwrap();
        assert_eq!(lens_name, "Adobe (Sony FE 35mm F1.4 GM)");

        let img = pica_raw_decode(photo, 1, ptr::null());
        assert!(!img.is_null(), "pica_raw_decode failed");
        let renderer = pica_raw_renderer_new(ctx);
        assert!(!renderer.is_null(), "pica_raw_renderer_new failed");

        let render_pixels =
            |r: *mut PicaRenderer, p: *const PicaPhoto, i: *const PicaImage| -> Vec<u8> {
                let mut f = PicaFrame {
                    ptr: ptr::null_mut(),
                    len: 0,
                    cap: 0,
                    width: 0,
                    height: 0,
                    full_width: 0,
                    full_height: 0,
                    on_gpu: 0,
                    _pad: [0; 3],
                };
                let rc = pica_raw_render_fit(r, p, i, 0, ptr::null(), &mut f);
                assert_eq!(rc, 0, "pica_raw_render_fit failed");
                let bytes = unsafe { std::slice::from_raw_parts(f.ptr, f.len).to_vec() };
                pica_raw_frame_free(&mut f);
                bytes
            };

        let on_pixels = render_pixels(renderer, photo, img);
        assert_eq!(pica_raw_photo_set_lens_correction(photo, 0), 0);
        let off_pixels = render_pixels(renderer, photo, img);
        assert_ne!(
            on_pixels, off_pixels,
            "enabling vs disabling Adobe LCP lens correction must change rendered pixels"
        );

        assert_eq!(pica_raw_photo_set_lens_correction(photo, 1), 0);
        let reenabled_pixels = render_pixels(renderer, photo, img);
        assert_eq!(
            on_pixels, reenabled_pixels,
            "re-enabling lens correction must reproduce identical pixels"
        );

        pica_raw_renderer_free(renderer);
        pica_raw_image_free(img);
        pica_raw_photo_free(photo);
        pica_raw_ctx_free(ctx);
        let _ = std::fs::remove_dir_all(&root);
    }

    /// Sony's distortion table frames a photo alike whether it renders as the built-in
    /// stand-in (no imported profile) or through an Adobe profile that keeps the
    /// camera's distortion (`PreferMetadataDistort`), in both alignments. Rendered
    /// tighter without the profile before (jiaz/pica#79): the stand-in only zoomed
    /// in, and a profile zooms out to the default crop's edge.
    #[test]
    fn ffi_sony_stand_in_frames_as_the_profile_that_keeps_its_distortion() {
        let _freeing = FREEING.lock().unwrap_or_else(|e| e.into_inner());
        use std::ffi::CString;

        let root = std::env::temp_dir().join(format!("pica-sony-framing-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&root);
        std::fs::create_dir_all(&root).unwrap();

        // A barrel correction, 1 - 0.12 r^2 from the centre (r = 0) to the corner
        // (r = 1): the kind a wide lens stores, which a profile zooms out for.
        let mut table = vec![16i16];
        table.extend((0..16).map(|i| {
            let r = f64::from(i) / 15.;
            (-0.12 * r * r * 16384.).round() as i16
        }));
        let dng_path = root.join("test.dng");
        write_test_dng_with(&dng_path, "PicaTest 35mm F2 Wide", Some(&table));

        // The profile brings nothing of its own: no distortion, vignetting or CA
        // model. It only says to keep the camera's distortion.
        let lcp_xml = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:stCamera="http://ns.adobe.com/photoshop/1.0/camera-profile">
<photoshop:CameraProfiles><rdf:Seq>
<rdf:li><rdf:Description stCamera:Make="SONY" stCamera:CameraRawProfile="True" stCamera:Lens="PicaTest 35mm F2 Wide"
 stCamera:LensPrettyName="Sony PicaTest 35mm F2 Wide" stCamera:ProfileName="Adobe (Sony PicaTest 35mm F2 Wide)" stCamera:SensorFormatFactor="1"
 stCamera:PreferMetadataDistort="True" stCamera:FocalLength="35" stCamera:ApertureValue="2">
 <stCamera:PerspectiveModel><rdf:Description stCamera:RadialDistortParam1="0">
  <stCamera:VignetteModel stCamera:VignetteModelParam1="0"/>
 </rdf:Description></stCamera:PerspectiveModel></rdf:Description></rdf:li>
</rdf:Seq></photoshop:CameraProfiles></rdf:Description></rdf:RDF></x:xmpmeta>"#;

        // The photo's lens source, and its render in each alignment and with lens
        // correction off, with `lcp` imported or without a profile.
        let render = |label: &str, lcp: Option<&str>| -> (u8, [Vec<u8>; 3]) {
            let data_dir = root.join(label).join("data");
            let cache_dir = root.join(label).join("cache");
            let lcp_dir = data_dir.join("lens-profiles");
            std::fs::create_dir_all(&lcp_dir).unwrap();
            std::fs::create_dir_all(&cache_dir).unwrap();
            if let Some(lcp) = lcp {
                std::fs::write(
                    lcp_dir.join("SONY (Sony PicaTest 35mm F2 Wide) - RAW.lcp"),
                    lcp,
                )
                .unwrap();
            }
            let c_cache = CString::new(cache_dir.to_str().unwrap()).unwrap();
            let c_data = CString::new(data_dir.to_str().unwrap()).unwrap();
            let c_build = CString::new("test-build").unwrap();
            let c_dng = CString::new(dng_path.to_str().unwrap()).unwrap();
            let ctx = pica_raw_ctx_new(c_cache.as_ptr(), c_data.as_ptr(), c_build.as_ptr());
            assert!(!ctx.is_null(), "pica_raw_ctx_new failed");
            let mut info = PicaPhotoInfo {
                raw_width: 0,
                raw_height: 0,
                profile_count: 0,
                is_rendered: 0,
            };
            let photo = pica_raw_open(ctx, c_dng.as_ptr(), ptr::null(), &mut info);
            assert!(!photo.is_null(), "pica_raw_open failed");
            let source = pica_raw_photo_lens_source(photo);
            let img = pica_raw_decode(photo, 1, ptr::null());
            assert!(!img.is_null(), "pica_raw_decode failed");
            let renderer = pica_raw_renderer_new(ctx);
            assert!(!renderer.is_null(), "pica_raw_renderer_new failed");
            let pixels = || -> Vec<u8> {
                let mut f = PicaFrame {
                    ptr: ptr::null_mut(),
                    len: 0,
                    cap: 0,
                    width: 0,
                    height: 0,
                    full_width: 0,
                    full_height: 0,
                    on_gpu: 0,
                    _pad: [0; 3],
                };
                let rc = pica_raw_render_fit(renderer, photo, img, 0, ptr::null(), &mut f);
                assert_eq!(rc, 0, "pica_raw_render_fit failed");
                let bytes = unsafe { std::slice::from_raw_parts(f.ptr, f.len).to_vec() };
                pica_raw_frame_free(&mut f);
                bytes
            };
            assert_eq!(
                pica_raw_photo_set_lens_alignment(photo, LENS_ALIGN_LIGHTROOM),
                0
            );
            let lightroom = pixels();
            assert_eq!(
                pica_raw_photo_set_lens_alignment(photo, LENS_ALIGN_CAMERA),
                0
            );
            let camera = pixels();
            assert_eq!(pica_raw_photo_set_lens_correction(photo, 0), 0);
            let off = pixels();
            pica_raw_renderer_free(renderer);
            pica_raw_image_free(img);
            pica_raw_photo_free(photo);
            pica_raw_ctx_free(ctx);
            (source, [lightroom, camera, off])
        };
        // The largest difference of any channel of any pixel.
        let apart = |a: &[u8], b: &[u8]| -> u8 {
            assert_eq!(a.len(), b.len());
            a.iter()
                .zip(b)
                .map(|(x, y)| x.abs_diff(*y))
                .max()
                .unwrap_or(0)
        };

        let (stand_in_source, [stand_in, stand_in_camera, stand_in_off]) = render("stand-in", None);
        let (profile_source, [profile, profile_camera, profile_off]) =
            render("profile", Some(lcp_xml));
        assert_eq!(stand_in_source, LENS_SOURCE_BUILTIN);
        assert_eq!(profile_source, LENS_SOURCE_ADOBE);

        // The table bends the grid, and Camera alignment bends it further.
        assert!(
            apart(&stand_in, &stand_in_off) > 32,
            "the stand-in must correct distortion"
        );
        assert!(
            apart(&profile, &profile_off) > 32,
            "the profile must correct distortion"
        );
        assert!(
            apart(&stand_in, &stand_in_camera) > 32,
            "Camera alignment must differ"
        );
        assert_eq!(
            apart(&stand_in_off, &profile_off),
            0,
            "the same photo without correction"
        );

        // The same table, framed alike: the same picture either way.
        assert!(
            apart(&stand_in, &profile) <= 2,
            "Lightroom alignment: the stand-in and the profile differ by {}",
            apart(&stand_in, &profile)
        );
        assert!(
            apart(&stand_in_camera, &profile_camera) <= 2,
            "Camera alignment: the stand-in and the profile differ by {}",
            apart(&stand_in_camera, &profile_camera)
        );
        let _ = std::fs::remove_dir_all(&root);
    }

    #[test]
    fn rawmakase_table_holds_adobes_a7v_baseline() {
        let row = rawmakase_model::cameras::baseline_exposure("SONY", "ILCE-7M5");
        assert_eq!(row.ev, 0.35);
    }

    #[test]
    fn ffi_lensfun_fallback_applies_only_when_no_lcp_or_builtin() {
        let _freeing = FREEING.lock().unwrap_or_else(|e| e.into_inner());
        use std::ffi::CString;

        let root = std::env::temp_dir().join(format!("pica-lensfun-e2e-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&root);
        let data_dir = root.join("data");
        let lf_dir = data_dir.join("lensfun");
        let lf_ver = lf_dir.join("1700000000");
        let cache_dir = root.join("cache");
        std::fs::create_dir_all(&lf_ver).unwrap();
        std::fs::create_dir_all(&cache_dir).unwrap();

        let lf_xml = r#"<lensdatabase version="2">
  <mount><name>Sony E</name></mount>
  <camera>
    <maker>SONY</maker>
    <model>ILCE-7M4</model>
    <mount>Sony E</mount>
    <cropfactor>1.0</cropfactor>
  </camera>
  <lens>
    <maker>Sony</maker>
    <model>Sony PicaTest 35mm F1.9</model>
    <mount>Sony E</mount>
    <cropfactor>1.0</cropfactor>
    <calibration>
      <distortion model="poly3" focal="35" k1="-0.08"/>
      <vignetting model="pa" focal="35" aperture="2" distance="1000" k1="-0.4" k2="0" k3="0"/>
    </calibration>
  </lens>
</lensdatabase>"#;
        std::fs::write(lf_ver.join("sony.xml"), lf_xml).unwrap();
        let manifest = r#"{"version":1700000000,"url":"https://lensfun.github.io/db/version_2.tar.bz2","bytes":100,"sha256":"00","downloaded":"2026-12-02 00:00:00","lenses":1,"cameras":1}"#;
        std::fs::write(lf_dir.join("installed.json"), manifest).unwrap();

        let dng_path = root.join("test.dng");
        write_test_dng(&dng_path, "PicaTest 35mm F1.9");

        let c_cache = CString::new(cache_dir.to_str().unwrap()).unwrap();
        let c_data = CString::new(data_dir.to_str().unwrap()).unwrap();
        let c_build = CString::new("test-build").unwrap();
        let c_dng = CString::new(dng_path.to_str().unwrap()).unwrap();

        let ctx = pica_raw_ctx_new(c_cache.as_ptr(), c_data.as_ptr(), c_build.as_ptr());
        assert!(!ctx.is_null(), "pica_raw_ctx_new failed");

        let mut info = PicaPhotoInfo {
            raw_width: 0,
            raw_height: 0,
            profile_count: 0,
            is_rendered: 0,
        };
        let photo = pica_raw_open(ctx, c_dng.as_ptr(), ptr::null(), &mut info);
        assert!(!photo.is_null(), "pica_raw_open failed");
        assert_eq!(pica_raw_photo_lens_source(photo), LENS_SOURCE_LENSFUN);

        let mut name_buf = [0u8; 256];
        let n = pica_raw_photo_lens_profile(photo, name_buf.as_mut_ptr(), name_buf.len());
        let lens_name = std::str::from_utf8(&name_buf[..n]).unwrap();
        assert!(
            lens_name.contains("PicaTest 35mm F1.9"),
            "unexpected Lensfun lens name: {lens_name:?}"
        );

        let img = pica_raw_decode(photo, 1, ptr::null());
        assert!(!img.is_null());
        let renderer = pica_raw_renderer_new(ctx);
        assert!(!renderer.is_null());

        let render_pixels =
            |r: *mut PicaRenderer, p: *const PicaPhoto, i: *const PicaImage| -> Vec<u8> {
                let mut f = PicaFrame {
                    ptr: ptr::null_mut(),
                    len: 0,
                    cap: 0,
                    width: 0,
                    height: 0,
                    full_width: 0,
                    full_height: 0,
                    on_gpu: 0,
                    _pad: [0; 3],
                };
                assert_eq!(pica_raw_render_fit(r, p, i, 0, ptr::null(), &mut f), 0);
                let bytes = unsafe { std::slice::from_raw_parts(f.ptr, f.len).to_vec() };
                pica_raw_frame_free(&mut f);
                bytes
            };

        let on_pixels = render_pixels(renderer, photo, img);
        assert_eq!(pica_raw_photo_set_lens_correction(photo, 0), 0);
        let off_pixels = render_pixels(renderer, photo, img);
        assert_ne!(
            on_pixels, off_pixels,
            "Lensfun fallback correction must change rendered pixels when toggled"
        );
        assert_eq!(pica_raw_photo_set_lens_correction(photo, 1), 0);
        let back_on = render_pixels(renderer, photo, img);
        assert_eq!(on_pixels, back_on);

        pica_raw_renderer_free(renderer);
        pica_raw_image_free(img);
        pica_raw_photo_free(photo);

        // Now install a matching Adobe LCP and verify Adobe LCP takes priority over Lensfun.
        let lcp_dir = data_dir.join("lens-profiles");
        std::fs::create_dir_all(&lcp_dir).unwrap();
        let lcp_xml = r#"<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:stCamera="http://ns.adobe.com/photoshop/1.0/camera-profile">
<photoshop:CameraProfiles><rdf:Seq>
<rdf:li><rdf:Description stCamera:Make="SONY" stCamera:CameraRawProfile="True" stCamera:Lens="PicaTest 35mm F1.9"
 stCamera:LensPrettyName="Sony PicaTest 35mm F1.9" stCamera:ProfileName="Adobe (Sony PicaTest 35mm F1.9)" stCamera:SensorFormatFactor="1"
 stCamera:FocalLength="35" stCamera:ApertureValue="2">
 <stCamera:PerspectiveModel><rdf:Description stCamera:RadialDistortParam1="-0.20">
  <stCamera:VignetteModel stCamera:VignetteModelParam1="-0.3"/>
 </rdf:Description></stCamera:PerspectiveModel></rdf:Description></rdf:li>
</rdf:Seq></photoshop:CameraProfiles></rdf:Description></rdf:RDF></x:xmpmeta>"#;
        std::fs::write(
            lcp_dir.join("SONY (Sony PicaTest 35mm F1.9) - RAW.lcp"),
            lcp_xml,
        )
        .unwrap();

        let photo2 = pica_raw_open(ctx, c_dng.as_ptr(), ptr::null(), &mut info);
        assert!(!photo2.is_null());
        assert_eq!(
            pica_raw_photo_lens_source(photo2),
            LENS_SOURCE_ADOBE,
            "Adobe LCP must take priority over Lensfun fallback"
        );
        pica_raw_photo_free(photo2);
        pica_raw_ctx_free(ctx);
        let _ = std::fs::remove_dir_all(&root);
    }

    #[test]
    fn sony_0x7037_stand_in_detection_excludes_compacts_and_adobe_polynomials() {
        let stand_in_dist =
            rawmakase_model::optics::Radial::new(vec![0.0, 0.5, 1.0], vec![1.0, 0.96, 0.88])
                .unwrap();
        let extended_dist = rawmakase_model::optics::Radial::new(
            vec![0.0, 0.5, 1.0, 1.5],
            vec![1.0, 0.96, 0.88, 0.80],
        )
        .unwrap();
        let adobe_poly_dist =
            rawmakase_model::optics::Radial::new(vec![0.0, 0.5, 1.0], vec![1.0, 0.99, 0.97])
                .unwrap();
        let stand_in = LensCorrection {
            source: LensCorrection::SONY_BUILTIN.into(),
            distortion: Some(stand_in_dist.clone()),
            ..Default::default()
        };
        let mut m = rawmakase_model::camera_data::Metadata::default();
        m.lens_stand_in = Some(stand_in.clone());

        assert!(uses_sony_0x7037_stand_in_distortion(&m, &stand_in));

        let prefer_meta_lcp = LensCorrection {
            source: format!("{}: Sony FE 20-70mm F4 G", LensCorrection::ADOBE_PROFILE),
            distortion: Some(extended_dist),
            ..Default::default()
        };
        assert!(uses_sony_0x7037_stand_in_distortion(&m, &prefer_meta_lcp));

        let own_poly_lcp = LensCorrection {
            source: format!("{}: Sony FE 55mm F1.8 ZA", LensCorrection::ADOBE_PROFILE),
            distortion: Some(adobe_poly_dist),
            ..Default::default()
        };
        assert!(!uses_sony_0x7037_stand_in_distortion(&m, &own_poly_lcp));

        m.lens = Some(stand_in.clone());
        assert!(!uses_sony_0x7037_stand_in_distortion(&m, &stand_in));
    }
}
