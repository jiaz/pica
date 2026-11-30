use rawmakase_core::{
    CacheLimits, Cancel, Context, Decode, Defaults, Frame, Image, Photo, RawDefaults, Recipe,
    Renderer, View,
};
use std::cell::RefCell;
use std::ffi::CStr;
use std::os::raw::c_char;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::ptr;
use std::sync::atomic::{AtomicBool, Ordering};

const ABI_VERSION: u32 = 1;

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
}

pub struct PicaPhoto {
    photo: Photo,
    recipe: Recipe,
    profile_name: String,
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

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_abi_version() -> u32 {
    ABI_VERSION
}

#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_last_error(buf: *mut u8, cap: usize) -> usize {
    LAST_ERR.with(|e| {
        let s = e.borrow();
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
    })
}

/// Creates a shared rendering context.
///
/// `data_dirs` may hold one or more directory paths separated by `\n`; each
/// directory's `camera-profiles` and `lens-profiles` subdirectories are scanned
/// for installed `.dcp` / lens profiles.
///
/// Full RAW decode disk caching is intentionally disabled (`keep_decodes(false)`)
/// so browsing large folders of 40–60 MP RAW files never fills the user's disk
/// with multi-hundred-megabyte uncompressed float buffers; `cache_dir`, when set,
/// is used only for lightweight metadata / Camera Look fit caches.
#[unsafe(no_mangle)]
pub extern "C" fn pica_raw_ctx_new(
    cache_dir: *const c_char,
    data_dirs: *const c_char,
    build_id: *const c_char,
) -> *mut PicaCtx {
    guard_ptr(|| {
        clear_err();
        let mut b = Context::builder().keep_decodes(false);
        if let Some(raw_dirs) = unsafe { cstr_opt(data_dirs) } {
            let dirs: Vec<&str> = raw_dirs
                .split('\n')
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .collect();
            if !dirs.is_empty() {
                b = b.data_dirs(dirs);
            }
        }
        if let Some(c) = unsafe { cstr_opt(cache_dir) } {
            let id = unsafe { cstr_opt(build_id) }.unwrap_or("pica-raw-1");
            b = b.cache(c, CacheLimits::default(), id);
        }
        match b.build() {
            Ok(ctx) => {
                let defaults = ctx.raw_defaults(&RawDefaults::default());
                Box::into_raw(Box::new(PicaCtx { ctx, defaults }))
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
        let profiles = photo.profiles();
        let profile_name = profiles
            .first()
            .map(|p| p.name().to_string())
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
            recipe: started.recipe,
            profile_name,
        }))
    })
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
    let bytes = p.profile_name.as_bytes();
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
