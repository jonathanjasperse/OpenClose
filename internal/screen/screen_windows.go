//go:build windows

package screen

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Supported says whether this computer's displays can be pictured.
const Supported = true

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	enumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	getMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	setThreadAwareness  = user32.NewProc("SetThreadDpiAwarenessContext")
	getDC               = user32.NewProc("GetDC")
	releaseDC           = user32.NewProc("ReleaseDC")
	getCursorInfo       = user32.NewProc("GetCursorInfo")
	getIconInfo         = user32.NewProc("GetIconInfo")
	drawIconEx          = user32.NewProc("DrawIconEx")
	openInputDesktop    = user32.NewProc("OpenInputDesktop")
	closeDesktop        = user32.NewProc("CloseDesktop")

	createCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection   = gdi32.NewProc("CreateDIBSection")
	selectObject       = gdi32.NewProc("SelectObject")
	deleteObject       = gdi32.NewProc("DeleteObject")
	deleteDC           = gdi32.NewProc("DeleteDC")
	setStretchBltMode  = gdi32.NewProc("SetStretchBltMode")
	setBrushOrgEx      = gdi32.NewProc("SetBrushOrgEx")
	stretchBlt         = gdi32.NewProc("StretchBlt")
	gdiFlush           = gdi32.NewProc("GdiFlush")
)

type rect struct{ Left, Top, Right, Bottom int32 }

// aware makes this thread see displays in real pixels, whatever their
// scaling, until the function it gives is called.
func aware() func() {
	runtime.LockOSThread()
	if setThreadAwareness.Find() != nil {
		return runtime.UnlockOSThread
	}
	old, _, _ := setThreadAwareness.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	return func() {
		if old != 0 {
			setThreadAwareness.Call(old)
		}
		runtime.UnlockOSThread()
	}
}

type monitor struct {
	box  rect
	main bool
}

var (
	listMu  sync.Mutex
	listed  []monitor
	addOnce sync.Once
	add     uintptr
)

// monitors lists the displays, the main one first. Call it on an aware thread.
func monitors() []monitor {
	listMu.Lock()
	defer listMu.Unlock()
	// Windows can only be given so many callbacks, so there is one.
	addOnce.Do(func() {
		add = windows.NewCallback(func(m, dc, r, data uintptr) uintptr {
			var info struct {
				Size          uint32
				Monitor, Work rect
				Flags         uint32
			}
			info.Size = uint32(unsafe.Sizeof(info))
			if ok, _, _ := getMonitorInfo.Call(m, uintptr(unsafe.Pointer(&info))); ok != 0 {
				listed = append(listed, monitor{info.Monitor, info.Flags&1 != 0})
			}
			return 1
		})
	})
	listed = nil
	enumDisplayMonitors.Call(0, 0, add, 0)
	out := make([]monitor, 0, len(listed))
	for _, m := range listed {
		if m.main {
			out = append(out, m)
		}
	}
	for _, m := range listed {
		if !m.main {
			out = append(out, m)
		}
	}
	return out
}

// Displays lists the computer's displays, the main one first.
func Displays() ([]Display, error) {
	defer aware()()
	out := []Display{}
	for i, m := range monitors() {
		out = append(out, Display{ID: i, Width: int(m.box.Right - m.box.Left), Height: int(m.box.Bottom - m.box.Top), Main: m.main})
	}
	return out, nil
}

type winSource struct {
	box       rect
	w, h      int
	screen    uintptr // the whole desktop's drawing surface
	dc        uintptr // ours, with bitmap bmp in it
	bmp, old  uintptr
	pix       []byte
	unlockAll func()
}

func open(display, width int) (_ source, err error) {
	s := &winSource{unlockAll: aware()}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	list := monitors()
	if display < 0 || display >= len(list) {
		return nil, errNoDisplay
	}
	s.box = list[display].box
	s.w, s.h = scaled(int(s.box.Right-s.box.Left), int(s.box.Bottom-s.box.Top), width)
	if s.screen, _, _ = getDC.Call(0); s.screen == 0 {
		return nil, errPicture
	}
	if s.dc, _, _ = createCompatibleDC.Call(s.screen); s.dc == 0 {
		return nil, errPicture
	}
	header := struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPelsPerMeter, YPelsPerMeter int32
		ClrUsed, ClrImportant        uint32
	}{Width: int32(s.w), Height: -int32(s.h), Planes: 1, BitCount: 32}
	header.Size = uint32(unsafe.Sizeof(header))
	var bits unsafe.Pointer
	s.bmp, _, _ = createDIBSection.Call(s.dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if s.bmp == 0 || bits == nil {
		return nil, errPicture
	}
	s.pix = unsafe.Slice((*byte)(bits), s.w*s.h*4)
	s.old, _, _ = selectObject.Call(s.dc, s.bmp)
	setStretchBltMode.Call(s.dc, 4) // HALFTONE, which keeps small text readable
	setBrushOrgEx.Call(s.dc, 0, 0, 0)
	return s, nil
}

func (s *winSource) size() (int, int) { return s.w, s.h }

func (s *winSource) look() ([]byte, error) {
	// The sign-in screen and security prompts are on a desktop of their own,
	// which programs may not see.
	d, _, _ := openInputDesktop.Call(0, 0, 1) // DESKTOP_READOBJECTS
	if d == 0 {
		return nil, errLocked
	}
	closeDesktop.Call(d)
	const copyPixels = 0x00CC0020 // SRCCOPY
	ok, _, _ := stretchBlt.Call(s.dc, 0, 0, uintptr(s.w), uintptr(s.h),
		s.screen, uintptr(s.box.Left), uintptr(s.box.Top), uintptr(s.box.Right-s.box.Left), uintptr(s.box.Bottom-s.box.Top), copyPixels)
	if ok == 0 {
		return nil, errPicture
	}
	s.pointer()
	gdiFlush.Call()
	return s.pix, nil
}

// pointer draws the mouse pointer, which isn't part of the display's picture.
func (s *winSource) pointer() {
	var c struct {
		Size, Flags uint32
		Cursor      uintptr
		X, Y        int32
	}
	c.Size = uint32(unsafe.Sizeof(c))
	if ok, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&c))); ok == 0 || c.Flags&1 == 0 || c.Cursor == 0 {
		return
	}
	var icon struct {
		Icon        int32
		HotX, HotY  uint32
		Mask, Color uintptr
	}
	if ok, _, _ := getIconInfo.Call(c.Cursor, uintptr(unsafe.Pointer(&icon))); ok == 0 {
		return
	}
	for _, b := range []uintptr{icon.Mask, icon.Color} {
		if b != 0 {
			deleteObject.Call(b)
		}
	}
	// The pointer keeps its own size, so it can be found on a small screen.
	x := int(c.X-s.box.Left)*s.w/int(s.box.Right-s.box.Left) - int(icon.HotX)
	y := int(c.Y-s.box.Top)*s.h/int(s.box.Bottom-s.box.Top) - int(icon.HotY)
	drawIconEx.Call(s.dc, uintptr(x), uintptr(y), c.Cursor, 0, 0, 0, 0, 3) // DI_NORMAL
}

func (s *winSource) close() {
	if s.dc != 0 {
		if s.old != 0 {
			selectObject.Call(s.dc, s.old)
		}
		deleteDC.Call(s.dc)
	}
	if s.bmp != 0 {
		deleteObject.Call(s.bmp)
	}
	if s.screen != 0 {
		releaseDC.Call(0, s.screen)
	}
	s.pix = nil
	s.unlockAll()
}
