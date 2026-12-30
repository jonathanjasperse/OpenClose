//go:build windows

package main

import (
	"context"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Windows    = windows.NewLazySystemDLL("user32.dll")
	getCursorPos     = user32Windows.NewProc("GetCursorPos")
	setWindowPos     = user32Windows.NewProc("SetWindowPos")
	getWindowRect    = user32Windows.NewProc("GetWindowRect")
	getWindow        = user32Windows.NewProc("GetWindow")
	monitorFromPoint = user32Windows.NewProc("MonitorFromPoint")
	getMonitorInfo   = user32Windows.NewProc("GetMonitorInfoW")
)

type screenPoint struct{ X, Y int32 }

// dropPoint is where the mouse is. The page counts in points that differ
// between screens with different scaling, so Windows is asked instead.
func dropPoint(x, y int) (int, int) {
	var p screenPoint
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return x, y
	}
	return int(p.X), int(p.Y)
}

// placeWindow puts the window's title bar under the mouse, and all of the
// window on that screen. Wails only moves a window within the screen it is on.
func placeWindow(_ context.Context, x, y int) {
	hwnd := ownWindow()
	if hwnd == 0 {
		return
	}
	const noSize, noOrder, noActivate = 0x1, 0x4, 0x10
	move := func(x, y int32) {
		_, _, _ = setWindowPos.Call(uintptr(hwnd), 0, uintptr(x), uintptr(y), 0, 0, noSize|noOrder|noActivate)
	}
	// Go to that screen first: the window may change size with its scaling.
	move(int32(x)-150, int32(y)-20)
	var r windows.Rect
	if ok, _, _ := getWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	info := struct {
		size          uint32
		monitor, work windows.Rect
		flags         uint32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	at := screenPoint{int32(x), int32(y)}
	const nearest = 2
	screen, _, _ := monitorFromPoint.Call(*(*uintptr)(unsafe.Pointer(&at)), nearest)
	if ok, _, _ := getMonitorInfo.Call(screen, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return
	}
	w, h, area := r.Right-r.Left, r.Bottom-r.Top, info.work
	move(max(area.Left, min(int32(x)-150, area.Right-w)), max(area.Top, min(int32(y)-20, area.Bottom-h)))
}

// ownWindow finds this program's window. It may not be on screen yet.
func ownWindow() (found windows.HWND) {
	each := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var pid uint32
		_, _ = windows.GetWindowThreadProcessId(hwnd, &pid)
		const owner = 4
		owned, _, _ := getWindow.Call(uintptr(hwnd), owner)
		name := make([]uint16, 64)
		n, _ := windows.GetClassName(hwnd, &name[0], int32(len(name)))
		if pid == uint32(os.Getpid()) && owned == 0 && windows.UTF16ToString(name[:n]) == "wailsWindow" {
			found = hwnd
			return 0
		}
		return 1
	})
	_ = windows.EnumWindows(each, nil)
	return found
}
