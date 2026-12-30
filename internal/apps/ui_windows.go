//go:build windows

package apps

// UI Automation, which Windows has for screen readers: it tells what is in a
// window and can press a button or fill in a field without moving the user's
// mouse. It is called straight through its interfaces, whose layout comes from
// UIAutomationClient.h.

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	win "golang.org/x/sys/windows"
)

var (
	ole32                = win.NewLazySystemDLL("ole32.dll")
	oleaut32             = win.NewLazySystemDLL("oleaut32.dll")
	shell32              = win.NewLazySystemDLL("shell32.dll")
	user32               = win.NewLazySystemDLL("user32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procSysAllocString   = oleaut32.NewProc("SysAllocString")
	procSysFreeString    = oleaut32.NewProc("SysFreeString")
	procVariantClear     = oleaut32.NewProc("VariantClear")
	procSetThreadDPI     = user32.NewProc("SetThreadDpiAwarenessContext")
)

func guid(s string) *win.GUID {
	g, err := win.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return &g
}

var (
	clsidAutomation = guid("e22ad333-b25f-460c-83d0-0581107395c9") // CUIAutomation8
	iidAutomation   = guid("34723aff-0c9d-49d0-9896-7ab52df8cd8a") // IUIAutomation2
)

// The ways an item can be worked, by their numbers and interfaces.
type pattern struct {
	id  uintptr
	iid *win.GUID
}

var (
	invoke     = pattern{10000, guid("fb377fbe-8ea6-46d5-9c73-6499642d3059")}
	setValue   = pattern{10002, guid("a94cd8b1-0844-4cd6-9d2d-640537ab39e9")}
	expand     = pattern{10005, guid("619be086-1f4e-4ee4-bafa-210128738730")}
	selectItem = pattern{10010, guid("a8efa66a-0fda-421a-9194-38021f3578ea")}
	toggle     = pattern{10015, guid("94cf8058-9b8d-4ab9-8bfd-4cd0a33c8c70")}
	scrollTo   = pattern{10017, guid("b488300f-d015-4f19-9c29-bb595e3645ef")}
	legacy     = pattern{10018, guid("828055ad-355b-4435-86d5-3b51c14a9b1b")}
)

const (
	propKind, propName, propEnabled, propPassword, propOffscreen                        = 30003, 30005, 30010, 30019, 30022
	propCanInvoke, propValue, propReadOnly, propExpand                                  = 30031, 30045, 30046, 30070
	propSelected, propToggled, propBox, propCanValue, propWindow, propFramework, propID = 30079, 30086, 30001, 30043, 30020, 30024, 30011
)

// com is any COM object: a pointer to its table of functions.
type com struct{ table *[96]uintptr }

// call runs one of its functions. Pointers come as numbers, so the compiler is
// told to keep what they point to in place.
//
//go:uintptrescapes
func (c *com) call(slot int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(c.table[slot], append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)...)
	runtime.KeepAlive(c)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

func (c *com) release() {
	if c != nil {
		syscall.SyscallN(c.table[2], uintptr(unsafe.Pointer(c)))
	}
}

type variant struct {
	kind uint16
	_    [3]uint16
	data [2]uintptr
}

func (v *variant) clear() { procVariantClear.Call(uintptr(unsafe.Pointer(v))) }

func (v *variant) text() string {
	if v.kind != 8 || v.data[0] == 0 {
		return ""
	}
	s := win.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.data[0])))
	return s
}

func (v *variant) number() int {
	switch v.kind {
	case 3: // VT_I4
		return int(int32(v.data[0]))
	case 11: // VT_BOOL
		if int16(v.data[0]) != 0 {
			return 1
		}
	}
	return 0
}

// auto is the thread that talks to UI Automation. An app that hangs can hold a
// call up for good, so each job has a time limit, and a thread that misses it
// is left behind and replaced.
type auto struct {
	mu   sync.Mutex
	jobs chan func(*com, *com)
}

var errSlow = errors.New("the app isn't answering. It may be busy: wait a moment, or tell the user")

func (a *auto) thread() (chan func(*com, *com), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jobs != nil {
		return a.jobs, nil
	}
	jobs, ready := make(chan func(*com, *com)), make(chan error, 1)
	go func() {
		runtime.LockOSThread() // and never unlocked: the thread goes with it
		if err := win.CoInitializeEx(0, win.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
			ready <- err
			return
		}
		if procSetThreadDPI.Find() == nil {
			procSetThreadDPI.Call(^uintptr(3)) // places in real pixels
		}
		var ui, want *com
		hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsidAutomation)), 0, 1, uintptr(unsafe.Pointer(iidAutomation)), uintptr(unsafe.Pointer(&ui)))
		if int32(hr) < 0 || ui == nil {
			ready <- errors.New("no automation")
			return
		}
		_ = ui.call(59, 0)    // don't bring windows forward by itself
		_ = ui.call(61, 3000) // milliseconds to reach an app
		_ = ui.call(63, 8000) // and for its answer
		if err := ui.call(20, uintptr(unsafe.Pointer(&want))); err != nil {
			ready <- err
			return
		}
		for _, p := range []uintptr{propKind, propName, propEnabled, propPassword, propOffscreen, propCanInvoke, propValue, propReadOnly, propExpand, propSelected, propToggled, propCanValue, propWindow, propID} {
			_ = want.call(3, p)
		}
		ready <- nil
		for job := range jobs {
			job(ui, want)
		}
	}()
	if err := <-ready; err != nil {
		return nil, errors.New("Windows' accessibility service, which apps are worked through, isn't available on this computer")
	}
	a.jobs = jobs
	return jobs, nil
}

// do runs f on that thread, for at most limit.
func do[T any](ctx context.Context, a *auto, limit time.Duration, f func(ui, want *com) (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	var none T
	jobs, err := a.thread()
	if err != nil {
		return none, err
	}
	out := make(chan answer, 1)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	job := func(ui, want *com) {
		if ctx.Err() != nil { // too late to start
			out <- answer{err: ctx.Err()}
			return
		}
		v, err := f(ui, want)
		out <- answer{v, err}
	}
	lost := func() {
		a.mu.Lock()
		if a.jobs == jobs {
			a.jobs = nil
		}
		a.mu.Unlock()
	}
	select {
	case jobs <- job:
	case <-ctx.Done():
		return none, ctx.Err()
	case <-timer.C:
		lost()
		return none, errSlow
	}
	select {
	case r := <-out:
		return r.v, r.err
	case <-timer.C:
		lost()
		return none, errSlow
	}
}

// ---- Elements

func (c *com) cached(prop uintptr) (text string, number int) {
	var v variant
	if c.call(12, prop, uintptr(unsafe.Pointer(&v))) != nil {
		return "", 0
	}
	defer v.clear()
	return v.text(), v.number()
}

func (c *com) current(prop uintptr) (text string, number int) {
	var v variant
	if c.call(10, prop, uintptr(unsafe.Pointer(&v))) != nil {
		return "", 0
	}
	defer v.clear()
	return v.text(), v.number()
}

// can gives a way of working an element, or nil when it doesn't have it.
func (c *com) can(p pattern) *com {
	var out *com
	if c.call(14, p.id, uintptr(unsafe.Pointer(p.iid)), uintptr(unsafe.Pointer(&out))) != nil {
		return nil
	}
	return out
}

func (c *com) box() (r win.Rect, ok bool) {
	err := c.call(43, uintptr(unsafe.Pointer(&r)))
	return r, err == nil && r.Right > r.Left && r.Bottom > r.Top
}

// kinds are what elements are called for the model, by control type. Those
// with a star can be clicked or typed in.
var kinds = map[int]string{50000: "*button", 50002: "*checkbox", 50003: "*choice", 50004: "*field", 50005: "*link", 50006: "picture", 50007: "*list item",
	50011: "*menu item", 50012: "progress", 50013: "*option", 50015: "*slider", 50016: "*number", 50019: "*tab", 50020: "", 50024: "*tree item",
	50025: "part", 50029: "*row", 50030: "*text area", 50031: "*button", 50035: "*column", 50017: "status"}

// read lists what is in a window, in order.
func read(ui, want *com, handle uintptr) ([]item, error) {
	gone := errors.New("the window can't be read. It may have closed: look again with look_at_app")
	var root, all, found *com
	if ui.call(10, handle, uintptr(unsafe.Pointer(want)), uintptr(unsafe.Pointer(&root))) != nil || root == nil {
		return nil, gone
	}
	defer root.release()
	if ui.call(18, uintptr(unsafe.Pointer(&all))) != nil || all == nil {
		return nil, gone
	}
	defer all.release()
	const below = 4 // TreeScope_Descendants
	if err := root.call(8, below, uintptr(unsafe.Pointer(all)), uintptr(unsafe.Pointer(want)), uintptr(unsafe.Pointer(&found))); err != nil {
		return nil, errSlow
	}
	if found == nil {
		return nil, nil
	}
	defer found.release()
	var n int32
	_ = found.call(3, uintptr(unsafe.Pointer(&n)))
	var out []item
	for i := int32(0); i < min(n, 6000); i++ {
		var e *com
		if found.call(4, uintptr(i), uintptr(unsafe.Pointer(&e))) != nil || e == nil {
			continue
		}
		it, keep := describe(e)
		if !keep {
			e.release()
			continue
		}
		if !it.works {
			e.release()
		} else {
			it.part = e
		}
		out = append(out, it)
	}
	return out, nil
}

func describe(e *com) (it item, keep bool) {
	_, kind := e.cached(propKind)
	word, known := kinds[kind]
	if !known {
		return it, false
	}
	it.name, _ = e.cached(propName)
	// The buttons of the title bar only cost words: close_app closes.
	switch id, _ := e.cached(propID); id {
	case "Minimize", "Maximize", "Restore", "Close", "Minimize-Restore", "Maximize-Restore":
		if kind == 50000 {
			return it, false
		}
	case "Item 1":
		if kind == 50011 && it.name == "System" {
			return it, false
		}
	}
	if word != "" && word[0] == '*' {
		it.works, it.kind = true, word[1:]
	} else {
		it.kind = word
		if _, can := e.cached(propCanInvoke); can != 0 && it.name != "" && word != "" {
			it.works = true
		}
	}
	_, enabled := e.cached(propEnabled)
	_, off := e.cached(propOffscreen)
	_, secret := e.cached(propPassword)
	it.off, it.hidden, it.password = enabled == 0, off != 0, secret != 0
	if _, has := e.cached(propCanValue); has != 0 && !it.password {
		it.value, _ = e.cached(propValue)
		if _, fixed := e.cached(propReadOnly); fixed != 0 && it.kind == "field" {
			it.state = "can't be changed"
		}
	}
	if _, h := e.cached(propWindow); kind == 50004 && h != 0 && manyLines(uintptr(uint32(h))) {
		it.kind = "text area"
	}
	switch kind {
	case 50002:
		if _, on := e.cached(propToggled); on == 1 {
			it.state = "ticked"
		} else {
			it.state = "not ticked"
		}
	case 50000:
		if _, on := e.cached(propToggled); on == 1 {
			it.state = "on"
		}
	case 50007, 50013, 50019, 50024, 50029:
		if _, on := e.cached(propSelected); on != 0 {
			it.state = "chosen"
		}
	}
	if it.name == "" && it.value == "" && !it.field() && !it.password && (kind != 50000 && kind != 50003 && kind != 50031) {
		return it, false
	}
	return it, true
}

func bstr(s string) (uintptr, func(), error) {
	p, err := win.UTF16PtrFromString(s)
	if err != nil {
		return 0, nil, errors.New("that text can't be typed")
	}
	b, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(p)))
	return b, func() { procSysFreeString.Call(b) }, nil
}
