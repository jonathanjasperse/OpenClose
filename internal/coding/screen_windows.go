//go:build windows

package coding

// Finding, picturing and moving the windows of programs the AI started. Each
// run's programs share a job object, so their windows are the top-level
// windows whose process is in that job. Pictures are taken with PrintWindow,
// which works for windows behind others; input is posted to the window
// itself, so the user's own mouse and keyboard are never moved.

import (
	"errors"
	"image"
	"runtime"
	"strings"
	"unsafe"

	win "golang.org/x/sys/windows"
)

var (
	user32 = win.NewLazySystemDLL("user32.dll")
	gdi32  = win.NewLazySystemDLL("gdi32.dll")
	dwmapi = win.NewLazySystemDLL("dwmapi.dll")

	procGetWindowTextW               = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW         = user32.NewProc("GetWindowTextLengthW")
	procGetWindowRect                = user32.NewProc("GetWindowRect")
	procGetClientRect                = user32.NewProc("GetClientRect")
	procClientToScreen               = user32.NewProc("ClientToScreen")
	procScreenToClient               = user32.NewProc("ScreenToClient")
	procGetWindow                    = user32.NewProc("GetWindow")
	procGetAncestor                  = user32.NewProc("GetAncestor")
	procIsIconic                     = user32.NewProc("IsIconic")
	procIsWindowEnabled              = user32.NewProc("IsWindowEnabled")
	procPrintWindow                  = user32.NewProc("PrintWindow")
	procGetDC                        = user32.NewProc("GetDC")
	procReleaseDC                    = user32.NewProc("ReleaseDC")
	procShowWindow                   = user32.NewProc("ShowWindow")
	procSetWindowPos                 = user32.NewProc("SetWindowPos")
	procPostMessageW                 = user32.NewProc("PostMessageW")
	procSendMessageTimeoutW          = user32.NewProc("SendMessageTimeoutW")
	procChildWindowFromPointEx       = user32.NewProc("ChildWindowFromPointEx")
	procMapWindowPoints              = user32.NewProc("MapWindowPoints")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
	procGetSystemMetrics             = user32.NewProc("GetSystemMetrics")
	procMonitorFromWindow            = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW              = user32.NewProc("GetMonitorInfoW")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procGdiFlush           = gdi32.NewProc("GdiFlush")

	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
)

type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) w() int { return int(r.Right - r.Left) }
func (r rect) h() int { return int(r.Bottom - r.Top) }

// appWindow is one top-level window of a program the AI started.
type appWindow struct {
	hwnd      win.HWND
	pid       uint32
	title     string
	class     string
	box       rect // where it is on screen
	visible   bool
	minimized bool
	owner     win.HWND // the window it belongs to, such as a dialog's main window
}

// jobPIDs lists the processes in a job.
func jobPIDs(job win.Handle) []uint32 {
	if job == 0 {
		return nil
	}
	// JOBOBJECT_BASIC_PROCESS_ID_LIST: two counts, then the IDs.
	buf := make([]uintptr, 2+1024)
	if err := win.QueryInformationJobObject(job, win.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&buf[0])), uint32(len(buf))*uint32(unsafe.Sizeof(buf[0])), nil); err != nil {
		return nil
	}
	counts := (*[2]uint32)(unsafe.Pointer(&buf[0]))
	n := int(counts[1])
	ids := make([]uint32, 0, n)
	for i := 0; i < n && i < len(buf)-1; i++ {
		ids = append(ids, uint32(buf[1+i]))
	}
	return ids
}

func describeWindow(h win.HWND) appWindow {
	w := appWindow{hwnd: h, title: windowText(h), class: className(h), visible: win.IsWindowVisible(h)}
	w.box = windowRect(h)
	r, _, _ := procIsIconic.Call(uintptr(h))
	w.minimized = r != 0
	o, _, _ := procGetWindow.Call(uintptr(h), 4) // GW_OWNER
	w.owner = win.HWND(o)
	return w
}

func windowText(h win.HWND) string {
	n, _, _ := procGetWindowTextLengthW.Call(uintptr(h))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(win.UTF16ToString(buf))
}

func className(h win.HWND) string {
	buf := make([]uint16, 256)
	n, err := win.GetClassName(h, &buf[0], int32(len(buf)))
	if err != nil || n == 0 {
		return ""
	}
	return win.UTF16ToString(buf[:n])
}

// windowRect is where a window is on screen, without the invisible borders
// Windows adds around it for resizing.
func windowRect(h win.HWND) rect {
	var r rect
	const extendedFrameBounds = 9
	if procDwmGetWindowAttribute.Find() == nil {
		if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), extendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr == 0 && r.w() > 0 {
			return r
		}
	}
	procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
	return r
}

// ownRect is a window's place as its own program sees it: smaller than on
// screen when the program doesn't know about display scaling.
func ownRect(h win.HWND) rect {
	var r rect
	if procGetWindowDpiAwarenessContext.Find() != nil || procSetThreadDpiAwarenessContext.Find() != nil {
		return r
	}
	ctx, _, _ := procGetWindowDpiAwarenessContext.Call(uintptr(h))
	if ctx == 0 {
		return r
	}
	old, _, _ := procSetThreadDpiAwarenessContext.Call(ctx)
	procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
	procSetThreadDpiAwarenessContext.Call(old)
	return r
}

// awareThread makes the calling goroutine's thread see the screen in real
// pixels, so window sizes and pictures match what is on screen at any
// display scale. It returns a function that undoes it.
func awareThread() func() {
	runtime.LockOSThread()
	if procSetThreadDpiAwarenessContext.Find() != nil {
		return runtime.UnlockOSThread
	}
	const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	old, _, _ := procSetThreadDpiAwarenessContext.Call(perMonitorV2)
	return func() {
		if old != 0 {
			procSetThreadDpiAwarenessContext.Call(old)
		}
		runtime.UnlockOSThread()
	}
}

func pictureOf(window uintptr) (image.Image, error) { return capture(win.HWND(window)) }

// capture takes a picture of a window as it is drawn, even if other windows
// cover it.
func capture(h win.HWND) (*image.RGBA, error) {
	done := awareThread()
	defer done()
	var wr rect
	procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&wr)))
	width, height := wr.w(), wr.h()
	if width <= 0 || height <= 0 || width > 8000 || height > 8000 {
		return nil, errors.New("the window has no size")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("could not take a picture of the window")
	}
	defer procReleaseDC.Call(0, screen)
	dc, _, _ := procCreateCompatibleDC.Call(screen)
	if dc == 0 {
		return nil, errors.New("could not take a picture of the window")
	}
	defer procDeleteDC.Call(dc)
	type bitmapInfoHeader struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPelsPerMeter, YPelsPerMeter int32
		ClrUsed, ClrImportant        uint32
	}
	// A program that doesn't know about display scaling draws its window at
	// a smaller size, which Windows enlarges on screen. Its picture is
	// enlarged the same way, so it matches the screen and the places of its
	// buttons.
	drawW, drawH := width, height
	if own := ownRect(h); own.w() > 0 && own.h() > 0 && own.w() < width {
		drawW, drawH = own.w(), own.h()
	}
	bi := bitmapInfoHeader{Width: int32(drawW), Height: -int32(drawH), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, errors.New("could not take a picture of the window")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(dc, bmp)
	defer procSelectObject.Call(dc, old)
	const renderFullContent = 2 // PW_RENDERFULLCONTENT: include what the graphics card draws
	if ok, _, _ := procPrintWindow.Call(uintptr(h), dc, renderFullContent); ok == 0 {
		return nil, errors.New("the window could not be pictured")
	}
	procGdiFlush.Call()
	src := unsafe.Slice((*byte)(bits), drawW*drawH*4)
	img := image.NewRGBA(image.Rect(0, 0, drawW, drawH))
	for i := 0; i < drawW*drawH; i++ {
		b, g, r := src[4*i], src[4*i+1], src[4*i+2]
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = r, g, b, 255
	}
	if drawW != width || drawH != height {
		img = enlarge(img, width, height)
	}
	// The picture is of the whole window including its invisible borders;
	// keep only the part that shows.
	inner := windowRect(h)
	crop := image.Rect(int(inner.Left-wr.Left), int(inner.Top-wr.Top), int(inner.Right-wr.Left), int(inner.Bottom-wr.Top)).Intersect(img.Bounds())
	if !crop.Empty() && crop != img.Bounds() {
		return img.SubImage(crop).(*image.RGBA), nil
	}
	return img, nil
}
