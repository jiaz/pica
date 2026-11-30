use rawmakase_core::{
    CacheLimits, Cancel, Context, Decode, Defaults, Frame, Image, Photo, Profile, RawDefaults,
    Recipe, Renderer, View,
};
use std::cell::RefCell;
use std::collections::HashSet;
use std::ffi::CStr;
use std::os::raw::c_char;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::path::{Path, PathBuf};
use std::ptr;
use std::sync::atomic::{AtomicBool, Ordering};

const ABI_VERSION: u32 = 2;

const GROUP_BUILTIN: u8 = 0;
const GROUP_ADOBE: u8 = 1;
const GROUP_CAMERA: u8 = 2;
const GROUP_CUSTOM: u8 = 3;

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

pub struct PicaCtx {
    ctx: Context,
    defaults: Defaults,
    adobe_base_profiles_dir: Option<PathBuf>,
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
    if model.to_ascii_lowercase().starts_with(&make.to_ascii_lowercase()) {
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

fn stage_adobe_base_dcp(src: &Path, dst_dir: &Path) {
    let Some(file_name) = src.file_name() else {
        return;
    };
    let dst = dst_dir.join(file_name);
    // rawmakase's ProfileLibrary::collect checks DirEntry::file_type().is_file(),
    // which ignores symlinks; stage a regular copy of the ~50 KB base DCP.
    if dst.symlink_metadata().is_ok_and(|m| m.file_type().is_file()) {
        return;
    }
    let _ = std::fs::remove_file(&dst);
    let _ = std::fs::create_dir_all(dst_dir);
    let _ = std::fs::copy(src, &dst);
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
            if !p.is_file()
                || !p
                    .extension()
                    .is_some_and(|e| e.eq_ignore_ascii_case("dcp"))
            {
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
                    stage_adobe_base_dcp(&p, stage_dir);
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
            for s in raw_dirs.split('\n').map(str::trim).filter(|s| !s.is_empty()) {
                dirs.push(PathBuf::from(s));
            }
        }
        let mut adobe_base_profiles_dir = None;
        if let Some(c) = unsafe { cstr_opt(cache_dir) } {
            let id = unsafe { cstr_opt(build_id) }.unwrap_or("pica-raw-2");
            b = b.cache(c, CacheLimits::default(), id);
            let adobe_base = PathBuf::from(c).join("adobe-base");
            adobe_base_profiles_dir = Some(adobe_base.join("camera-profiles"));
            dirs.push(adobe_base);
        }
        if !dirs.is_empty() {
            b = b.data_dirs(dirs);
        }
        match b.build() {
            Ok(ctx) => {
                let defaults = ctx.raw_defaults(&RawDefaults::default());
                Box::into_raw(Box::new(PicaCtx {
                    ctx,
                    defaults,
                    adobe_base_profiles_dir,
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
        let photo = match ctx.ctx.open(path, cancel_of(cancel)) {
            Ok(p) => p,
            Err(e) => {
                set_err(format!("{e:#}"));
                return ptr::null_mut();
            }
        };
        let started = match photo.starting_recipe(&ctx.defaults) {
            Ok(s) => s,
            Err(e) => {
                set_err(format!("{e:#}"));
                return ptr::null_mut();
            }
        };
        let meta = photo.metadata();
        let camera_name = camera_display_name(&meta.make, &meta.model);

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
        if !meta.rendered {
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
        if !meta.rendered {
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

        if !out_info.is_null() {
            unsafe {
                (*out_info) = PicaPhotoInfo {
                    raw_width: meta.width,
                    raw_height: meta.height,
                    profile_count: profiles.len() as u32,
                    is_rendered: u32::from(meta.rendered),
                };
            }
        }
        Box::into_raw(Box::new(PicaPhoto {
            photo,
            default_recipe: recipe.clone(),
            recipe,
            active_profile_name: default_profile_name.clone(),
            default_profile_name,
            camera_name,
            profiles,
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
pub extern "C" fn pica_raw_photo_set_profile(
    photo: *mut PicaPhoto,
    name: *const c_char,
) -> i32 {
    guard_rc(|| {
        clear_err();
        if photo.is_null() {
            set_err("null photo");
            return -1;
        }
        let p = unsafe { &mut *photo };
        let Some(target) = (unsafe { cstr_opt(name) }) else {
            p.recipe = p.default_recipe.clone();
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
        p.active_profile_name = next_recipe
            .profile()
            .map(str::to_string)
            .unwrap_or_else(|| entry.profile.name().to_string());
        p.recipe = next_recipe;
        0
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_photo_free(photo: *mut PicaPhoto) {
    if !photo.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(photo));
        }));
    }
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
        Box::into_raw(Box::new(PicaRenderer {
            renderer: ctx.ctx.renderer(),
        }))
    })
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_renderer_free(r: *mut PicaRenderer) {
    if !r.is_null() {
        let _ = catch_unwind(AssertUnwindSafe(|| unsafe {
            drop(Box::from_raw(r));
        }));
    }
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
        match r.renderer.render(&i.image, &p.recipe, view, cancel_of(cancel)) {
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
        match r.renderer.render(&i.image, &p.recipe, view, cancel_of(cancel)) {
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
