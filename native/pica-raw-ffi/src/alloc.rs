//! The library's allocator on macOS: large blocks are mapped from the kernel on
//! their own, kept for reuse while a renderer works, and unmapped once none is
//! left ([`release`]).
//!
//! macOS's malloc keeps freed blocks of a megabyte and more for reuse, still
//! dirty, and they count toward the app's physical footprint (the memory
//! Activity Monitor shows) until the kernel takes them back, which it did not
//! while Pica ran: after developing 33-megapixel photos at full size, 0.8–1.5
//! GB of them stayed, and closing the engine gave none back. Nothing asks
//! malloc to let go of them, and unmapping every block as it is freed made
//! each development 12% slower (a development maps about 1.3 GB, and fresh
//! pages fault in as they are first written). So freed blocks wait here, where
//! the next development reuses them, until [`release`]. Smaller blocks are the
//! system allocator's.
use std::alloc::{GlobalAlloc, Layout, System};
use std::cell::UnsafeCell;
use std::ptr;
use std::sync::atomic::{AtomicBool, Ordering};

/// The smallest block mapped on its own.
const LARGE: usize = 4 << 20;

/// The alignment a block always has: the smallest page size of a Mac.
const PAGE: usize = 4096;

/// The page before each block, which holds the length of its mapping, so a
/// block reused for a smaller request is still unmapped whole. A Mac's largest
/// page.
const HEADER: usize = 16 << 10;

/// Freed blocks kept, at most, and their mappings' bytes.
const KEPT: usize = 32;
const KEPT_BYTES: usize = 2 << 30;

pub struct ReturnsLargeBlocks;

fn large(layout: Layout) -> bool {
    layout.size() >= LARGE && layout.align() <= PAGE
}

/// The length of the mapping that holds `size` bytes after its header.
fn mapping_len(size: usize) -> usize {
    (size + HEADER).next_multiple_of(HEADER)
}

/// Freed mappings (their start and length), behind a spin lock: the lock is
/// held for a scan of a few entries, and must not allocate.
struct Kept {
    locked: AtomicBool,
    blocks: UnsafeCell<[(usize, usize); KEPT]>,
}

// SAFETY: `blocks` is only touched while `locked` is held.
unsafe impl Sync for Kept {}

static FREED: Kept = Kept {
    locked: AtomicBool::new(false),
    blocks: UnsafeCell::new([(0, 0); KEPT]),
};

impl Kept {
    fn with<T>(&self, f: impl FnOnce(&mut [(usize, usize); KEPT]) -> T) -> T {
        while self
            .locked
            .compare_exchange_weak(false, true, Ordering::Acquire, Ordering::Relaxed)
            .is_err()
        {
            std::hint::spin_loop();
        }
        // SAFETY: the lock is held.
        let out = f(unsafe { &mut *self.blocks.get() });
        self.locked.store(false, Ordering::Release);
        out
    }

    /// Takes the smallest kept mapping of at least `len` bytes and at most a
    /// quarter more.
    fn take(&self, len: usize) -> Option<(usize, usize)> {
        let most = len + len / 4;
        self.with(|blocks| {
            let i = (0..KEPT)
                .filter(|&i| blocks[i].1 >= len && blocks[i].1 <= most)
                .min_by_key(|&i| blocks[i].1)?;
            Some(std::mem::replace(&mut blocks[i], (0, 0)))
        })
    }

    /// Keeps a freed mapping, or says it didn't fit.
    fn keep(&self, start: usize, len: usize) -> bool {
        self.with(|blocks| {
            let bytes: usize = blocks.iter().map(|b| b.1).sum();
            if bytes + len > KEPT_BYTES {
                return false;
            }
            let Some(free) = blocks.iter_mut().find(|b| b.1 == 0) else {
                return false;
            };
            *free = (start, len);
            true
        })
    }
}

/// Unmaps every freed block kept for reuse.
pub fn release() {
    let blocks = FREED.with(|blocks| std::mem::replace(blocks, [(0, 0); KEPT]));
    for (start, len) in blocks {
        if len != 0 {
            unsafe { libc::munmap(start as *mut libc::c_void, len) };
        }
    }
}

/// A block of `size` bytes, kept or newly mapped, and whether it is new (and
/// so reads as zeros).
unsafe fn block(size: usize) -> (*mut u8, bool) {
    let len = mapping_len(size);
    if let Some((start, _)) = FREED.take(len) {
        return ((start + HEADER) as *mut u8, false);
    }
    let start = unsafe {
        libc::mmap(
            ptr::null_mut(),
            len,
            libc::PROT_READ | libc::PROT_WRITE,
            libc::MAP_PRIVATE | libc::MAP_ANON,
            -1,
            0,
        )
    };
    if start == libc::MAP_FAILED {
        return (ptr::null_mut(), true);
    }
    unsafe { start.cast::<usize>().write(len) };
    (unsafe { start.cast::<u8>().add(HEADER) }, true)
}

/// The start and length of the mapping that holds the block at `p`.
unsafe fn mapping_of(p: *mut u8) -> (usize, usize) {
    let start = p as usize - HEADER;
    (start, unsafe { (start as *const usize).read() })
}

// SAFETY: every block is freed by the path that allocated it, told apart by
// its layout, which GlobalAlloc's callers pass unchanged to `dealloc`.
unsafe impl GlobalAlloc for ReturnsLargeBlocks {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        if large(layout) {
            unsafe { block(layout.size()).0 }
        } else {
            unsafe { System.alloc(layout) }
        }
    }

    unsafe fn alloc_zeroed(&self, layout: Layout) -> *mut u8 {
        if !large(layout) {
            return unsafe { System.alloc_zeroed(layout) };
        }
        let (p, new) = unsafe { block(layout.size()) };
        if !p.is_null() && !new {
            unsafe { ptr::write_bytes(p, 0, layout.size()) };
        }
        p
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        if !large(layout) {
            return unsafe { System.dealloc(ptr, layout) };
        }
        let (start, len) = unsafe { mapping_of(ptr) };
        if !FREED.keep(start, len) {
            unsafe { libc::munmap(start as *mut libc::c_void, len) };
        }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        // SAFETY: GlobalAlloc's callers keep `new_size` valid for `layout`'s
        // alignment.
        let new_layout = unsafe { Layout::from_size_align_unchecked(new_size, layout.align()) };
        match (large(layout), large(new_layout)) {
            (false, false) => return unsafe { System.realloc(ptr, layout, new_size) },
            (true, true) if new_size + HEADER <= unsafe { mapping_of(ptr) }.1 => return ptr,
            _ => {}
        }
        let new = unsafe { self.alloc(new_layout) };
        if !new.is_null() {
            unsafe {
                ptr::copy_nonoverlapping(ptr, new, layout.size().min(new_size));
                self.dealloc(ptr, layout);
            }
        }
        new
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Whether the kernel still maps the `len` bytes at `p`.
    fn mapped(p: *const u8, len: usize) -> bool {
        let page = p as usize & !(PAGE - 1);
        unsafe { libc::msync(page as *mut libc::c_void, len, libc::MS_ASYNC) == 0 }
    }

    // One test, holding the lock of tests that free what could release kept
    // blocks: the kept blocks are the process's.
    #[test]
    fn large_blocks_are_kept_for_reuse_until_released() {
        let _freeing = crate::FREEING.lock().unwrap_or_else(|e| e.into_inner());
        // A freed block is kept, and reused for a request of about its size.
        let mut v = vec![1u8; 64 << 20];
        v[(64 << 20) - 1] = 2;
        let (p, len) = (v.as_ptr(), v.len());
        drop(v);
        assert!(mapped(p, len), "a freed block was not kept");
        let w = vec![0u8; (64 << 20) - 4096];
        assert_eq!(w.as_ptr(), p, "a kept block was not reused");
        assert!(w.iter().all(|&b| b == 0), "a reused block was not zeroed");
        drop(w);

        // Released, it is unmapped.
        release();
        assert!(!mapped(p, len), "a 64 MB block stayed mapped after release");

        // One much larger than the request isn't reused.
        let big = vec![0u8; 256 << 20];
        let big_p = big.as_ptr();
        drop(big);
        let small = vec![0u8; 64 << 20];
        assert_ne!(small.as_ptr(), big_p);
        drop(small);
        release();
        assert!(!mapped(big_p, 256 << 20));

        // Growing and shrinking across the threshold keeps the contents.
        let mut v: Vec<u8> = (0..1000u32).map(|i| i as u8).collect();
        v.resize(LARGE * 2, 7); // small to large
        assert_eq!(v[999], 999u32 as u8);
        assert_eq!(v[LARGE * 2 - 1], 7);
        v.resize(LARGE * 5, 9); // large to large
        assert_eq!(v[999], 999u32 as u8);
        assert_eq!(v[LARGE * 2 - 1], 7);
        assert_eq!(v[LARGE * 5 - 1], 9);
        v.truncate(500);
        v.shrink_to_fit(); // large to small
        assert_eq!(v.len(), 500);
        assert_eq!(v[499], 499u32 as u8);
        release();
    }
}
