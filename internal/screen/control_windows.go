//go:build windows

package screen

import (
	"math"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	sendInput        = user32.NewProc("SendInput")
	getSystemMetrics = user32.NewProc("GetSystemMetrics")
	vkKeyScan        = user32.NewProc("VkKeyScanW")
	mapVirtualKey    = user32.NewProc("MapVirtualKeyW")
	windowFromPoint  = user32.NewProc("WindowFromPoint")
)

// input is Windows' INPUT, which is a mouse or a keyboard event.
type input struct {
	Kind uint32
	_    uint32
	Data [32]byte
}
type mouseInput struct {
	X, Y              int32
	Data, Flags, Time uint32
	Extra             uintptr
}
type keyInput struct {
	Key, Scan   uint16
	Flags, Time uint32
	Extra       uintptr
}

const (
	mouseMove, leftDown, leftUp, rightDown, rightUp = 0x1, 0x2, 0x4, 0x8, 0x10
	wheel, sideWheel                                = 0x800, 0x1000
	anywhere                                        = 0x8000 | 0x4000 // absolute, across all displays

	extended, keyUp, unicodeKey = 0x1, 0x2, 0x4
)

func mouse(x, y int32, data int, flags uint32) (in input) {
	*(*mouseInput)(unsafe.Pointer(&in.Data)) = mouseInput{X: x, Y: y, Data: uint32(int32(data)), Flags: flags}
	return
}
func keyboard(key, scan uint16, flags uint32) (in input) {
	in.Kind = 1
	*(*keyInput)(unsafe.Pointer(&in.Data)) = keyInput{Key: key, Scan: scan, Flags: flags}
	return
}

// keys are the virtual keys by their names in a web page. Those above 0xFF
// share a scan code with the number pad and need the extended flag.
var keys = map[string]uint16{
	"Backspace": 0x08, "Tab": 0x09, "Enter": 0x0D, "Escape": 0x1B, " ": 0x20,
	"PageUp": 0x121, "PageDown": 0x122, "End": 0x123, "Home": 0x124,
	"ArrowLeft": 0x125, "ArrowUp": 0x126, "ArrowRight": 0x127, "ArrowDown": 0x128,
	"Insert": 0x12D, "Delete": 0x12E, "Meta": 0x15B,
	"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73, "F5": 0x74, "F6": 0x75,
	"F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79, "F11": 0x7A, "F12": 0x7B,
}
var modifiers = map[string]uint16{"Control": 0x11, "Alt": 0x12, "Shift": 0x10, "Meta": 0x15B}

func press(vk uint16, flags uint32) input {
	if vk > 0xFF {
		flags |= extended
	}
	scan, _, _ := mapVirtualKey.Call(uintptr(vk&0xFF), 0)
	return keyboard(vk&0xFF, uint16(scan), flags)
}

// around holds the modifiers down during the events in the middle.
func around(mods []string, middle ...input) ([]input, error) {
	var out []input
	for _, m := range mods {
		vk, ok := modifiers[m]
		if !ok {
			return nil, errKey
		}
		out = append(out, press(vk, 0))
	}
	out = append(out, middle...)
	for i := len(mods) - 1; i >= 0; i-- {
		out = append(out, press(modifiers[mods[i]], keyUp))
	}
	return out, nil
}

// typed presses a key for every character, whatever the keyboard's language.
func typed(text string) (out []input) {
	for _, r := range text {
		switch {
		case r == '\n':
			out = append(out, press(keys["Enter"], 0), press(keys["Enter"], keyUp))
		case r == '\t':
			out = append(out, press(keys["Tab"], 0), press(keys["Tab"], keyUp))
		case r < ' ' || r == 0x7F:
		default:
			for _, u := range utf16.Encode([]rune{r}) {
				out = append(out, keyboard(0, u, unicodeKey), keyboard(0, u, unicodeKey|keyUp))
			}
		}
	}
	return out
}

func pressed(key string, mods []string) ([]input, error) {
	vk, ok := keys[key]
	if !ok {
		units := utf16.Encode([]rune(key))
		if len(units) != 1 {
			return nil, errKey
		}
		found, _, _ := vkKeyScan.Call(uintptr(units[0]))
		if int16(found) == -1 {
			return nil, errKey
		}
		vk = uint16(found) & 0xFF
		if found>>8&1 != 0 && !has(mods, "Shift") {
			mods = append([]string{"Shift"}, mods...)
		}
	}
	return around(mods, press(vk, 0), press(vk, keyUp))
}

func has(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

// spot is a place on a display in pixels, and as SendInput wants it: out of
// 65536 across everything the displays cover.
func spot(box, all rect, x, y float64) (px, py, nx, ny int32) {
	at := func(from, to int32, f float64) int32 {
		return min(to-1, from+int32(math.Floor(f*float64(to-from))))
	}
	whole := func(p, from, to int32) int32 {
		size := int64(to - from)
		return int32((int64(p-from)<<16 + size - 1) / size)
	}
	px, py = at(box.Left, box.Right, x), at(box.Top, box.Bottom, y)
	return px, py, whole(px, all.Left, all.Right), whole(py, all.Top, all.Bottom)
}

func metric(n uintptr) int32 { v, _, _ := getSystemMetrics.Call(n); return int32(v) }

func perform(a Act) error {
	defer aware()()
	d, _, _ := openInputDesktop.Call(0, 0, 1)
	if d == 0 {
		return errLocked
	}
	closeDesktop.Call(d)
	left, leftOff, right, rightOff := uint32(leftDown), uint32(leftUp), uint32(rightDown), uint32(rightUp)
	if metric(23) != 0 { // a left-handed mouse: Windows swaps these back
		left, leftOff, right, rightOff = right, rightOff, left, leftOff
	}
	switch a.Do {
	case "release":
		return give([]input{mouse(0, 0, 0, leftOff)})
	case "type", "key":
		if win := windows.GetForegroundWindow(); above(win) {
			return errElevated
		}
		if a.Do == "type" {
			return give(typed(a.Text))
		}
		in, err := pressed(a.Key, a.Mods)
		if err != nil {
			return err
		}
		return give(in)
	}
	list := monitors()
	if a.On < 0 || a.On >= len(list) {
		return errNoDisplay
	}
	x, y := metric(76), metric(77)
	px, py, nx, ny := spot(list[a.On].box, rect{x, y, x + metric(78), y + metric(79)}, a.X, a.Y)
	if a.Do != "move" && a.Do != "up" {
		// A POINT goes in one register, x in its lower half.
		win, _, _ := windowFromPoint.Call(uintptr(uint32(px)) | uintptr(uint32(py))<<32)
		if above(windows.HWND(win)) {
			return errElevated
		}
	}
	to := mouse(nx, ny, 0, mouseMove|anywhere)
	switch a.Do {
	case "move":
		return give([]input{to})
	case "down":
		return give([]input{to, mouse(0, 0, 0, left)})
	case "up":
		return give([]input{to, mouse(0, 0, 0, leftOff)})
	case "scroll":
		in := []input{to}
		if a.DY != 0 {
			in = append(in, mouse(0, 0, -120*a.DY, wheel))
		}
		if a.DX != 0 {
			in = append(in, mouse(0, 0, 120*a.DX, sideWheel))
		}
		return give(in)
	case "click":
		if a.Right {
			left, leftOff = right, rightOff
		}
		in, err := around(a.Mods, mouse(0, 0, 0, left), mouse(0, 0, 0, leftOff))
		if err != nil {
			return err
		}
		return give(append([]input{to}, in...))
	}
	return errAct
}

func give(in []input) error {
	if len(in) == 0 {
		return nil
	}
	n, _, _ := sendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(n) != len(in) {
		return errInput
	}
	return nil
}

// above says whether a window belongs to a program with more rights than this
// one. Windows drops input for those without a word, so the phone is told.
func above(win windows.HWND) bool {
	var pid uint32
	if win == 0 {
		return false
	}
	if _, err := windows.GetWindowThreadProcessId(win, &pid); err != nil || pid == 0 {
		return false
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var t windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t); err != nil {
		return err == windows.ERROR_ACCESS_DENIED && !windows.GetCurrentProcessToken().IsElevated()
	}
	defer t.Close()
	return rights(t) > rights(windows.GetCurrentProcessToken())
}

// rights is a program's integrity level: higher for those run as administrator.
func rights(t windows.Token) uint32 {
	var buf [128]byte
	var n uint32
	if windows.GetTokenInformation(t, windows.TokenIntegrityLevel, &buf[0], uint32(len(buf)), &n) != nil {
		return 0
	}
	sid := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1)
}
