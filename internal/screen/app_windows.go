//go:build windows

package screen

// The mouse and keyboard for app control (internal/apps), which has made sure
// the right window is in front.

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	getCursorPos = user32.NewProc("GetCursorPos")
	setCursorPos = user32.NewProc("SetCursorPos")
)

// Elevated says whether a window belongs to a program with more rights than
// this one, which Windows lets no input through to.
func Elevated(win uintptr) bool { return above(windows.HWND(win)) }

// Type types text, whatever the keyboard's language.
func Type(text string) error { return give(typed(text)) }

// Press presses a key, by its name in a web page, with others held down.
func Press(key string, held []string) error {
	in, err := pressed(key, held)
	if err != nil {
		return err
	}
	return give(in)
}

// Click clicks at a place on the screen, in pixels, and puts the pointer back.
func Click(x, y int, double bool) error {
	defer aware()()
	down, up := uint32(leftDown), uint32(leftUp)
	if metric(23) != 0 { // a left-handed mouse: Windows swaps these back
		down, up = rightDown, rightUp
	}
	left, top := metric(76), metric(77)
	whole := func(p, from, size int32) int32 { return int32((int64(p-from)<<16 + int64(size) - 1) / int64(size)) }
	in := []input{mouse(whole(int32(x), left, metric(78)), whole(int32(y), top, metric(79)), 0, mouseMove|anywhere),
		mouse(0, 0, 0, down), mouse(0, 0, 0, up)}
	if double {
		in = append(in, mouse(0, 0, 0, down), mouse(0, 0, 0, up))
	}
	var was struct{ X, Y int32 }
	ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&was)))
	if err := give(in); err != nil {
		return err
	}
	if ok != 0 {
		time.Sleep(80 * time.Millisecond) // the app looks where the pointer is
		setCursorPos.Call(uintptr(was.X), uintptr(was.Y))
	}
	return nil
}
