//! The library's allocator on macOS: large blocks are mapped from the kernel on
//! their own and unmapped when freed, so they go back at once.
//!
//! macOS's malloc keeps freed blocks of a megabyte and more for reuse, still
//! dirty, and they count toward the app's physical footprint (the memory
//! Activity Monitor shows) until the kernel takes them back, which it did not
//! while Pica ran: after developing 33-megapixel photos at full size, 0.8–1.5
//! GB of them stayed, and closing the engine gave none back. A development
//! makes about a dozen blocks of 4 MB and more (up to 400 MB each), so mapping
//! them costs a few system calls, and measured no slower. Smaller blocks are
//! the system allocator's.
use std::alloc::{GlobalAlloc, Layout, System};
use std::ptr;

/// The smallest block mapped on its own.
const LARGE: usize = 4 << 20;

/// The alignment a mapping always has: the smallest page size of a Mac.
const PAGE: usize = 4096;

pub struct ReturnsLargeBlocks;

fn large(layout: Layout) -> bool {
    layout.size() >= LARGE && layout.align() <= PAGE
}

unsafe fn map(size: usize) -> *mut u8 {
    let p = unsafe {
        libc::mmap(
            ptr::null_mut(),
            size,
            libc::PROT_READ | libc::PROT_WRITE,
            libc::MAP_PRIVATE | libc::MAP_ANON,
            -1,
            0,
        )
    };
    if p == libc::MAP_FAILED {
        ptr::null_mut()
    } else {
        p.cast()
    }
}

// SAFETY: every block is freed by the path that allocated it, told apart by
// its layout, which GlobalAlloc's callers pass unchanged to `dealloc`.
unsafe impl GlobalAlloc for ReturnsLargeBlocks {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        if large(layout) {
            unsafe { map(layout.size()) }
        } else {
            unsafe { System.alloc(layout) }
        }
    }

    unsafe fn alloc_zeroed(&self, layout: Layout) -> *mut u8 {
        if large(layout) {
            // A fresh mapping reads as zeros.
            unsafe { map(layout.size()) }
        } else {
            unsafe { System.alloc_zeroed(layout) }
        }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        if large(layout) {
            unsafe { libc::munmap(ptr.cast(), layout.size()) };
        } else {
            unsafe { System.dealloc(ptr, layout) }
        }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        // SAFETY: GlobalAlloc's callers keep `new_size` valid for `layout`'s
        // alignment.
        let new_layout = unsafe { Layout::from_size_align_unchecked(new_size, layout.align()) };
        if !large(layout) && !large(new_layout) {
            return unsafe { System.realloc(ptr, layout, new_size) };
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

    #[test]
    fn a_freed_large_block_is_unmapped() {
        let mut v = vec![0u8; 64 << 20];
        v[0] = 1;
        v[(64 << 20) - 1] = 2;
        let (p, len) = (v.as_ptr(), v.len());
        assert!(mapped(p, len));
        drop(v);
        assert!(
            !mapped(p, len),
            "a 64 MB block stayed mapped after it was freed"
        );
    }

    #[test]
    fn a_large_block_starts_zeroed() {
        let v = vec![0u32; (LARGE / 4) * 3];
        assert!(v.iter().all(|&x| x == 0));
    }

    #[test]
    fn growing_and_shrinking_across_the_threshold_keeps_the_contents() {
        let mut v: Vec<u8> = (0..1000u32).map(|i| i as u8).collect();
        v.resize(LARGE * 2, 7); // small to large
        assert_eq!(v[999], (999u32) as u8);
        assert_eq!(v[LARGE * 2 - 1], 7);
        v.resize(LARGE * 5, 9); // large to large
        assert_eq!(v[999], (999u32) as u8);
        assert_eq!(v[LARGE * 2 - 1], 7);
        v.truncate(500);
        v.shrink_to_fit(); // large to small
        assert_eq!(v.len(), 500);
        assert_eq!(v[499], (499u32) as u8);
    }
}
