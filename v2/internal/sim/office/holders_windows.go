//go:build sim && windows

package office

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// holder is a real Windows handle held by this process, as a staff program would hold it.
type holder struct {
	h    windows.Handle
	kind string // journal.Lock*
	abs  string
}

// longPath adds the \\?\ prefix CreateFile needs for paths of 260 characters or more.
func longPath(p string) string {
	if len(p) >= 248 && !strings.HasPrefix(p, `\\?\`) {
		if strings.HasPrefix(p, `\\`) {
			return `\\?\UNC\` + p[2:]
		}
		return `\\?\` + p
	}
	return p
}

// openHolder opens abs with the sharing of the lock kind:
//   - exclusive: read+write, share none (Tally style); nobody else can open it;
//   - range: read+write, share read+write, then a byte-range lock over the whole file and beyond;
//   - share_read: read+write, share read (Excel style); others may read and copy.
func openHolder(abs, kind string) (*holder, error) {
	var share uint32
	switch kind {
	case "exclusive":
		share = 0
	case "range":
		share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	case "share_read":
		share = windows.FILE_SHARE_READ
	default:
		return nil, fmt.Errorf("unknown holder kind %q", kind)
	}
	p, err := windows.UTF16PtrFromString(longPath(abs))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, share, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s (%s): %w", abs, kind, err)
	}
	if kind == "range" {
		ol := new(windows.Overlapped)
		// Lock 0 .. 4 GiB: covers the file and anything appended to it.
		if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 0xFFFFFFFF, 0, ol); err != nil {
			_ = windows.CloseHandle(h)
			return nil, fmt.Errorf("lock range of %s: %w", abs, err)
		}
	}
	return &holder{h: h, kind: kind, abs: abs}, nil
}

func (h *holder) size() (int64, error) {
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h.h, &fi); err != nil {
		return 0, err
	}
	return int64(fi.FileSizeHigh)<<32 | int64(fi.FileSizeLow), nil
}

// readAll reads the whole file through the held handle.
func (h *holder) readAll() ([]byte, error) {
	n, err := h.size()
	if err != nil {
		return nil, err
	}
	b := make([]byte, n)
	var off int64
	for off < n {
		ol := overlappedAt(off)
		var got uint32
		chunk := b[off:]
		if len(chunk) > 1<<24 {
			chunk = chunk[:1<<24]
		}
		if err := windows.ReadFile(h.h, chunk, &got, ol); err != nil {
			return nil, fmt.Errorf("read %s: %w", h.abs, err)
		}
		if got == 0 {
			return nil, fmt.Errorf("read %s: short read at %d of %d", h.abs, off, n)
		}
		off += int64(got)
	}
	return b, nil
}

// writeAt writes b at off through the held handle (an in-place write).
func (h *holder) writeAt(b []byte, off int64) error {
	for len(b) > 0 {
		ol := overlappedAt(off)
		var done uint32
		if err := windows.WriteFile(h.h, b, &done, ol); err != nil {
			return fmt.Errorf("write %s: %w", h.abs, err)
		}
		if done == 0 {
			return fmt.Errorf("write %s: wrote nothing", h.abs)
		}
		b = b[done:]
		off += int64(done)
	}
	return nil
}

func overlappedAt(off int64) *windows.Overlapped {
	return &windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
}

func (h *holder) close() error {
	if h == nil || h.h == windows.InvalidHandle || h.h == 0 {
		return nil
	}
	var err error
	if h.kind == "range" {
		ol := new(windows.Overlapped)
		err = windows.UnlockFileEx(h.h, 0, 0xFFFFFFFF, 0, ol)
	}
	err = errors.Join(err, windows.CloseHandle(h.h))
	h.h = windows.InvalidHandle
	return err
}

// mmapPatch changes bytes of abs through a memory-mapped view, the way some programs write, which
// leaves the size and (as observed on Server 2016, exp A9) the modification time unchanged.
// It calls before(newContent) with the whole new file content BEFORE the bytes are written, so the
// journal can record the version first. The file must be at least off+len(patch) bytes long.
func mmapPatch(abs string, off int64, patch []byte, before func(newContent []byte) error) error {
	p, err := windows.UTF16PtrFromString(longPath(abs))
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return fmt.Errorf("open %s for mapping: %w", abs, err)
	}
	defer windows.CloseHandle(h)
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fi); err != nil {
		return err
	}
	size := int64(fi.FileSizeHigh)<<32 | int64(fi.FileSizeLow)
	if size == 0 || off < 0 || off+int64(len(patch)) > size {
		return fmt.Errorf("mmap %s: patch %d+%d outside size %d", abs, off, len(patch), size)
	}
	m, err := windows.CreateFileMapping(h, nil, windows.PAGE_READWRITE, 0, 0, nil)
	if err != nil {
		return fmt.Errorf("map %s: %w", abs, err)
	}
	defer windows.CloseHandle(m)
	addr, err := windows.MapViewOfFile(m, windows.FILE_MAP_WRITE|windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return fmt.Errorf("view %s: %w", abs, err)
	}
	// addr is memory mapped by Windows, not Go memory; reinterpret it without a uintptr conversion.
	view := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&addr))), size)
	cur := make([]byte, size)
	copy(cur, view)
	copy(cur[off:], patch)
	if err := before(cur); err != nil {
		_ = windows.UnmapViewOfFile(addr)
		return err
	}
	copy(view[off:], patch)
	ferr := windows.FlushViewOfFile(addr, uintptr(size))
	uerr := windows.UnmapViewOfFile(addr)
	return errors.Join(ferr, uerr)
}

// statSizeMtime returns size and modification time for the mmap check.
func statSizeMtime(abs string) (int64, int64, error) {
	fi, err := os.Stat(abs)
	if err != nil {
		return 0, 0, err
	}
	return fi.Size(), fi.ModTime().UnixNano(), nil
}
