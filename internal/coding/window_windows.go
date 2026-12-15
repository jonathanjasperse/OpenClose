//go:build windows

package coding

// look_at_window, click_window and type_window on Windows. They work on the
// windows of the apps the AI started and of REAPER, which all run on the
// reply's hidden desktop. Clicks and keys are posted to the windows
// themselves, so the user's own mouse and keyboard never move.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	win "golang.org/x/sys/windows"
)

// desktopApps says whether apps with windows can be looked at and worked.
func desktopApps() bool { return sandboxReady() }

var (
	procGetWindowDpiAwarenessContext           = user32.NewProc("GetWindowDpiAwarenessContext")
	procPhysicalToLogicalPointForPerMonitorDPI = user32.NewProc("PhysicalToLogicalPointForPerMonitorDPI")
	procAttachThreadInput                      = user32.NewProc("AttachThreadInput")
	procGetKeyboardState                       = user32.NewProc("GetKeyboardState")
	procSetKeyboardState                       = user32.NewProc("SetKeyboardState")
	procMapVirtualKeyW                         = user32.NewProc("MapVirtualKeyW")
	procGetWindowLongW                         = user32.NewProc("GetWindowLongW")
	procIsWindow                               = user32.NewProc("IsWindow")
	procSuspendThread                          = win.NewLazySystemDLL("kernel32.dll").NewProc("SuspendThread")
	procGetThreadContext                       = win.NewLazySystemDLL("kernel32.dll").NewProc("GetThreadContext")
)

const (
	wmSetText     = 0x000C
	wmGetText     = 0x000D
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmChar        = 0x0102
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	bmGetCheck    = 0x00F0
	bmClick       = 0x00F5
	tbmGetPos     = 0x0400
	tbmGetRangeMn = 0x0401
	tbmGetRangeMx = 0x0402
	cbGetCurSel   = 0x0147
	mkLButton     = 0x0001
)

// windowState is what the window tools remember during a reply: a number
// for each window seen, and the last window looked at with its controls.
type windowState struct {
	numbers  map[win.HWND]int
	next     int
	seen     int // the highest number the AI has been shown
	last     win.HWND
	scale    float64 // the last picture's size over the window's
	controls []control
}

// control is a button, field or other part of a window.
type control struct {
	hwnd  win.HWND
	kind  string
	text  string
	value string
	box   rect // on screen
}

// listedWindow is a window the AI can look at.
type listedWindow struct {
	n int
	appWindow
	app    *app // the app it belongs to, or nil for REAPER
	reaper bool
}

// appWindows lists the windows of everything started in this reply,
// numbered in the order they were first seen.
func (l *Live) appWindows() []listedWindow {
	type source struct {
		job    win.Handle
		app    *app
		reaper bool
	}
	l.mu.Lock()
	d := l.desk
	var sources []source
	for _, a := range l.apps {
		if a.proc != nil && a.proc.conf != nil {
			sources = append(sources, source{job: a.proc.conf.job, app: a})
		}
	}
	if l.reaper != nil && l.reaper.proc.conf != nil {
		sources = append(sources, source{job: l.reaper.proc.conf.job, reaper: true})
	}
	l.mu.Unlock()
	if d == nil {
		return nil
	}
	var out []listedWindow
	for _, src := range sources {
		for _, w := range d.windows(jobPIDs(src.job)) {
			if worthShowing(w) {
				out = append(out, listedWindow{appWindow: w, app: src.app, reaper: src.reaper})
			}
		}
	}
	l.mu.Lock()
	if l.screen.numbers == nil {
		l.screen.numbers = map[win.HWND]int{}
	}
	for i := range out {
		n, ok := l.screen.numbers[out[i].hwnd]
		if !ok {
			l.screen.next++
			n = l.screen.next
			l.screen.numbers[out[i].hwnd] = n
		}
		out[i].n = n
	}
	l.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out
}

// worthShowing leaves out windows nobody would look at, and REAPER's
// reminder that it is being evaluated, which only the user may answer.
func worthShowing(w appWindow) bool {
	if !w.visible || w.box.w() < 24 || w.box.h() < 16 {
		return false
	}
	switch w.class {
	case "tooltips_class32", "IME", "MSCTFIME UI", "#32768", "SysShadow", "Shell_TrayWnd":
		return false
	}
	return !strings.HasPrefix(w.title, "About REAPER")
}

// anyWindow says whether an app started in this reply has a window open.
func (l *Live) anyWindow() bool { return len(l.appWindows()) > 0 }

// hasWindow describes the first window an app opened, if it has one.
func (l *Live) hasWindow(a *app) string {
	for _, w := range l.appWindows() {
		if w.app == a {
			return windowName(w)
		}
	}
	return ""
}

func windowName(w listedWindow) string {
	title := w.title
	if title == "" {
		title = "untitled"
	}
	return fmt.Sprintf("%d \"%s\" (%d×%d)", w.n, title, w.box.w(), w.box.h())
}

// pickWindow finds the window the AI means: its number or title. With
// neither, it is a window that opened since the AI last looked, or the one
// it looked at last, or the newest.
func (l *Live) pickWindow(list []listedWindow, which string) (listedWindow, error) {
	if len(list) == 0 {
		return listedWindow{}, errors.New("no app you started has a window open. Start one with start_app, or a plugin with test_plugin")
	}
	which = strings.TrimSpace(strings.Trim(strings.TrimSpace(which), `"'`))
	l.mu.Lock()
	last, seen := l.screen.last, l.screen.seen
	l.mu.Unlock()
	if which == "" {
		if newest := list[len(list)-1]; newest.n > seen {
			return newest, nil
		}
		for _, w := range list {
			if w.hwnd == last {
				return w, nil
			}
		}
		return list[len(list)-1], nil
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(which, "#")); err == nil {
		for _, w := range list {
			if w.n == n {
				return w, nil
			}
		}
	}
	low := strings.ToLower(which)
	for pass := 0; pass < 2; pass++ {
		for i := len(list) - 1; i >= 0; i-- {
			t := strings.ToLower(list[i].title)
			if (pass == 0 && t == low) || (pass == 1 && strings.Contains(t, low)) {
				return list[i], nil
			}
		}
	}
	var names []string
	for _, w := range list {
		names = append(names, windowName(w))
	}
	return listedWindow{}, fmt.Errorf("there is no window %q. Open windows: %s", which, strings.Join(names, ", "))
}

// lookAt describes a window for the AI: the windows open, then this one's
// controls, numbered, and with vision a picture of it.
func (l *Live) lookAt(which, did string, budget int, vision bool) (string, error) {
	list := l.appWindows()
	w, err := l.pickWindow(list, which)
	if err != nil {
		if did != "" {
			return did + "\n" + err.Error(), nil
		}
		return "", err
	}
	l.mu.Lock()
	d := l.desk
	l.mu.Unlock()
	var controls []control
	var img *image.RGBA
	var shotErr error
	err = d.on(func() error {
		if w.minimized {
			procShowWindow.Call(uintptr(w.hwnd), 9) // SW_RESTORE
			time.Sleep(300 * time.Millisecond)
			w.box = windowRect(w.hwnd)
		}
		controls = controlsOf(w.hwnd)
		img, shotErr = capture(w.hwnd)
		return nil
	})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if did != "" {
		b.WriteString(did + "\n")
	}
	var names []string
	for _, o := range list {
		names = append(names, windowName(o))
	}
	b.WriteString("Open windows: " + strings.Join(names, ", ") + ".\n")
	if w.app != nil {
		if w.app.exited() {
			fmt.Fprintf(&b, "The app has stopped (exit code %d).\n", w.app.proc.exitCode())
		}
		if news := l.news(w.app, 1500); news != "" {
			b.WriteString("New output from the app:\n" + news + "\n")
		}
	}
	scale := 1.0
	shot := ""
	if vision && img != nil && shotErr == nil {
		shot, scale = modelPicture(img)
	}
	fmt.Fprintf(&b, "Window %s:\n", windowName(w))
	at := func(r rect) string {
		x := int(float64(int(r.Left+r.Right)/2-int(w.box.Left)) * scale)
		y := int(float64(int(r.Top+r.Bottom)/2-int(w.box.Top)) * scale)
		return fmt.Sprintf("%d,%d", x, y)
	}
	shown := 0
	for i, c := range controls {
		if b.Len() > budget-600 {
			fmt.Fprintf(&b, "[%d more left out]\n", len(controls)-i)
			break
		}
		line := fmt.Sprintf("[%d] %s", i+1, c.kind)
		if c.text != "" {
			line += fmt.Sprintf(" %q", Clip(c.text, 80))
		}
		if c.value != "" {
			line += " = " + c.value
		}
		b.WriteString(line + " at " + at(c.box) + "\n")
		shown++
	}
	switch {
	case shown > 0 && shot != "":
		fmt.Fprintf(&b, "click_window and type_window take these numbers, a button's text, or a point in the picture as x,y. A picture of the window is attached (%d×%d).", int(float64(w.box.w())*scale), int(float64(w.box.h())*scale))
	case shown > 0:
		b.WriteString("click_window and type_window take these numbers or a button's text.")
	case shot != "":
		fmt.Fprintf(&b, "Its controls are drawn by the app itself, so they aren't numbered: click them by their place in the picture, as x,y. A picture of the window is attached (%d×%d).", int(float64(w.box.w())*scale), int(float64(w.box.h())*scale))
	default:
		b.WriteString("Its controls are drawn by the app itself, so they can't be listed here.")
	}
	if shotErr != nil && vision {
		b.WriteString(" No picture: " + shotErr.Error() + ".")
	} else if img != nil && vision && blank(img) {
		b.WriteString(" The picture is blank: the window may draw with the graphics card in a way that can't be pictured here.")
	}
	l.mu.Lock()
	l.screen.last, l.screen.scale, l.screen.controls = w.hwnd, scale, controls
	for _, o := range list {
		l.screen.seen = max(l.screen.seen, o.n)
	}
	if shot != "" {
		l.shot = shot
	}
	l.mu.Unlock()
	return b.String(), nil
}

// controlsOf lists the standard controls in a window: buttons, fields,
// lists and the like, in the order the window keeps them.
func controlsOf(h win.HWND) []control {
	done := awareThread()
	defer done()
	var out []control
	for _, c := range children(h) {
		if !win.IsWindowVisible(c) {
			continue
		}
		cls := className(c)
		kind := controlKind(c, cls)
		if kind == "" {
			continue
		}
		if p, _, _ := procGetAncestor.Call(uintptr(c), 1); kind == "text field" && strings.Contains(strings.ToLower(className(win.HWND(p))), "combobox") {
			continue // the field inside a dropdown
		}
		var r rect
		procGetWindowRect.Call(uintptr(c), uintptr(unsafe.Pointer(&r)))
		if r.w() < 4 || r.h() < 4 {
			continue
		}
		o := control{hwnd: c, kind: kind, box: r}
		switch kind {
		case "password field":
		case "text field", "dropdown":
			o.value = strconv.Quote(Clip(textOf(c), 120))
		case "checkbox", "option":
			o.text = textOf(c)
			if state, _ := send(c, bmGetCheck, 0, 0); state == 1 {
				o.value = "on"
			} else {
				o.value = "off"
			}
		case "slider":
			pos, _ := send(c, tbmGetPos, 0, 0)
			lo, _ := send(c, tbmGetRangeMn, 0, 0)
			hi, _ := send(c, tbmGetRangeMx, 0, 0)
			o.value = fmt.Sprintf("%d (%d to %d)", int32(pos), int32(lo), int32(hi))
		default:
			o.text = textOf(c)
		}
		if (kind == "label" || kind == "item") && o.text == "" {
			continue
		}
		if !enabled(c) {
			o.kind += " (disabled)"
		}
		out = append(out, o)
		if len(out) >= 120 {
			break
		}
	}
	return out
}

// controlKind names a standard control by its window class, or gives ""
// for windows that aren't one.
func controlKind(h win.HWND, cls string) string {
	low := strings.ToLower(cls)
	style, _, _ := procGetWindowLongW.Call(uintptr(h), ^uintptr(15)) // GWL_STYLE = -16
	has := func(s string) bool { return low == s || strings.Contains(low, "."+s+".") }
	switch {
	case has("button"):
		switch style & 0xF {
		case 2, 3, 5, 6:
			return "checkbox"
		case 4, 9:
			return "option"
		case 7:
			return ""
		}
		return "button"
	case has("edit") || strings.HasPrefix(low, "richedit"):
		if style&0x20 != 0 { // ES_PASSWORD
			return "password field"
		}
		return "text field"
	case has("combobox") || low == "comboboxex32":
		return "dropdown"
	case has("listbox") || low == "syslistview32":
		return "list"
	case low == "systreeview32":
		return "tree"
	case low == "systabcontrol32":
		return "tabs"
	case low == "msctls_trackbar32" || strings.Contains(low, "trackbar"):
		return "slider"
	case low == "msctls_updown32":
		return "spinner"
	case low == "syslink":
		return "link"
	case has("static"):
		return "label"
	case strings.HasPrefix(low, "reaperknob"):
		return "knob"
	}
	return ""
}

// textOf is a control's text, asked of the control itself.
func textOf(h win.HWND) string {
	buf := make([]uint16, 512)
	n, ok := send(h, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if !ok || n == 0 {
		return windowText(h)
	}
	return strings.Join(strings.Fields(win.UTF16ToString(buf[:min(int(n), len(buf))])), " ")
}

func enabled(h win.HWND) bool {
	r, _, _ := procIsWindowEnabled.Call(uintptr(h))
	return r != 0
}

// send sends a message and waits up to half a second for the answer.
func send(h win.HWND, msg uint32, wp, lp uintptr) (uintptr, bool) {
	var result uintptr
	const abortIfHung = 0x0002
	r, _, _ := procSendMessageTimeoutW.Call(uintptr(h), uintptr(msg), wp, lp, abortIfHung, 500, uintptr(unsafe.Pointer(&result)))
	return result, r != 0
}

func post(h win.HWND, msg uint32, wp, lp uintptr) {
	procPostMessageW.Call(uintptr(h), uintptr(msg), wp, lp)
}

// paused waits until a thread has really paused, which happens a moment
// after it is asked to: its registers can't be read until it has.
func paused(t win.Handle) {
	if runtime.GOARCH != "amd64" {
		return
	}
	// A CONTEXT record on x64 is 1232 bytes, aligned to 16.
	buf := make([]byte, 1232+16)
	ctx := unsafe.Add(unsafe.Pointer(&buf[0]), (16-uintptr(unsafe.Pointer(&buf[0]))%16)%16)
	*(*uint32)(unsafe.Add(ctx, 48)) = 0x00100001 // ContextFlags: CONTEXT_CONTROL
	procGetThreadContext.Call(uintptr(t), uintptr(ctx))
}

// message is a message to post to a window.
type message struct {
	msg    uint32
	wp, lp uintptr
}

// postAll posts messages to a window while its program's thread is paused,
// so they all arrive before anything the program posts itself in answer to
// the first. Programs that follow the mouse would otherwise hear at once
// that it left, since the real mouse is elsewhere, and drop the click.
func postAll(h win.HWND, msgs []message) {
	tid, _ := win.GetWindowThreadProcessId(h, nil)
	if t, err := win.OpenThread(win.THREAD_SUSPEND_RESUME|win.THREAD_GET_CONTEXT, false, tid); err == nil {
		defer win.CloseHandle(t) // after it is resumed: deferred calls run last first
		if r, _, _ := procSuspendThread.Call(uintptr(t)); r != ^uintptr(0) {
			defer win.ResumeThread(t)
			paused(t)
		}
	}
	for _, m := range msgs {
		post(h, m.msg, m.wp, m.lp)
	}
}

// point is a place on the screen.
type point struct{ X, Y int32 }

// childAt is the deepest visible child of h at a place on the screen, or h.
func childAt(h win.HWND, p point) win.HWND {
	for depth := 0; depth < 32; depth++ {
		var found win.HWND
		for c := getWindow(h, 5); c != 0; c = getWindow(c, 2) { // GW_CHILD, then GW_HWNDNEXT
			if !win.IsWindowVisible(c) {
				continue
			}
			var r rect
			procGetWindowRect.Call(uintptr(c), uintptr(unsafe.Pointer(&r)))
			if p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom {
				found = c
				break
			}
		}
		if found == 0 {
			return h
		}
		h = found
	}
	return h
}

func getWindow(h win.HWND, cmd uintptr) win.HWND {
	r, _, _ := procGetWindow.Call(uintptr(h), cmd)
	return win.HWND(r)
}

// clientPoint turns a place on the screen into a place in a window, as the
// window's own program measures it, for the messages it is posted.
func clientPoint(h win.HWND, p point) uintptr {
	if ctx, _, _ := procGetWindowDpiAwarenessContext.Call(uintptr(h)); ctx != 0 && procSetThreadDpiAwarenessContext.Find() == nil {
		old, _, _ := procSetThreadDpiAwarenessContext.Call(ctx)
		defer procSetThreadDpiAwarenessContext.Call(old)
	}
	if procPhysicalToLogicalPointForPerMonitorDPI.Find() == nil {
		procPhysicalToLogicalPointForPerMonitorDPI.Call(uintptr(h), uintptr(unsafe.Pointer(&p)))
	}
	procScreenToClient.Call(uintptr(h), uintptr(unsafe.Pointer(&p)))
	return uintptr(uint16(int16(p.X))) | uintptr(uint16(int16(p.Y)))<<16
}

// aimed is what click_window and type_window aim at: a control, or a
// place in the window.
type aimed struct {
	control *control
	at      point // on the screen
	about   string
}

// aim reads what the AI gave as at: a control's number or text, or a point
// in the window's picture as x,y.
func (l *Live) aim(w listedWindow, at string) (aimed, error) {
	at = strings.TrimSpace(strings.Trim(strings.TrimSpace(at), `"'()[]`))
	l.mu.Lock()
	controls, scale, last := l.screen.controls, l.screen.scale, l.screen.last
	l.mu.Unlock()
	if last != w.hwnd {
		controls = nil
		scale = modelScale(w.box.w(), w.box.h())
	}
	if scale <= 0 {
		scale = 1
	}
	if x, y, ok := strings.Cut(at, ","); ok {
		fx, errX := strconv.ParseFloat(strings.TrimSpace(x), 64)
		fy, errY := strconv.ParseFloat(strings.TrimSpace(y), 64)
		if errX == nil && errY == nil {
			if fx < 0 || fy < 0 || fx > float64(w.box.w())*scale+1 || fy > float64(w.box.h())*scale+1 {
				return aimed{}, fmt.Errorf("%s is outside the window, which is %d×%d in its picture", at, int(float64(w.box.w())*scale), int(float64(w.box.h())*scale))
			}
			p := point{w.box.Left + int32(fx/scale), w.box.Top + int32(fy/scale)}
			return aimed{at: p, about: "at " + at}, nil
		}
	}
	if controls == nil {
		return aimed{}, errors.New("look at the window with look_at_window first, so its controls are numbered")
	}
	center := func(c *control) point { return point{(c.box.Left + c.box.Right) / 2, (c.box.Top + c.box.Bottom) / 2} }
	if n, err := strconv.Atoi(at); err == nil {
		if n < 1 || n > len(controls) {
			return aimed{}, fmt.Errorf("there is no control %d: the window has %d", n, len(controls))
		}
		c := &controls[n-1]
		return aimed{control: c, at: center(c), about: describeControl(n, c)}, nil
	}
	low := strings.ToLower(at)
	for pass := 0; pass < 2; pass++ {
		for i := range controls {
			c := &controls[i]
			t := strings.ToLower(strings.ReplaceAll(c.text, "&", ""))
			if (pass == 0 && t == low) || (pass == 1 && t != "" && strings.Contains(t, low)) {
				return aimed{control: c, at: center(c), about: describeControl(i+1, c)}, nil
			}
		}
	}
	return aimed{}, fmt.Errorf("there is no control %q in the window. Give its number from look_at_window, or a point as x,y", at)
}

func describeControl(n int, c *control) string {
	s := fmt.Sprintf("[%d] %s", n, c.kind)
	if c.text != "" {
		s += fmt.Sprintf(" %q", Clip(c.text, 60))
	}
	return s
}

// clickWindow clicks, or drags from one place to another, in a window.
func (l *Live) clickWindow(which, at, to string, budget int, vision bool) (string, error) {
	list := l.appWindows()
	w, err := l.pickWindow(list, which)
	if err != nil {
		return "", err
	}
	t, err := l.aim(w, at)
	if err != nil {
		return "", err
	}
	var end aimed
	if to != "" {
		if end, err = l.aim(w, to); err != nil {
			return "", err
		}
	}
	var values []string
	if w.reaper {
		values = l.pluginValues()
	}
	l.mu.Lock()
	d := l.desk
	l.mu.Unlock()
	did := ""
	err = d.on(func() error {
		done := awareThread()
		defer done()
		if procIsWindowCall(w.hwnd) == 0 {
			return errors.New("the window has closed")
		}
		if to == "" && t.control != nil && (strings.HasPrefix(t.control.kind, "button") || strings.HasPrefix(t.control.kind, "checkbox") || strings.HasPrefix(t.control.kind, "option")) {
			post(t.control.hwnd, bmClick, 0, 0)
			did = "Clicked " + t.about + "."
			return nil
		}
		h := childAt(w.hwnd, t.at)
		start := clientPoint(h, t.at)
		msgs := []message{{wmMouseMove, 0, start}, {wmLButtonDown, mkLButton, start}}
		if to == "" {
			postAll(h, append(msgs, message{wmLButtonUp, 0, start}))
			did = "Clicked " + t.about + "."
			return nil
		}
		const steps = 12
		for i := 1; i <= steps; i++ {
			p := point{t.at.X + (end.at.X-t.at.X)*int32(i)/steps, t.at.Y + (end.at.Y-t.at.Y)*int32(i)/steps}
			msgs = append(msgs, message{wmMouseMove, mkLButton, clientPoint(h, p)})
		}
		postAll(h, append(msgs, message{wmLButtonUp, 0, clientPoint(h, end.at)}))
		did = "Dragged from " + strings.TrimPrefix(t.about, "at ") + " to " + strings.TrimPrefix(end.about, "at ") + "."
		return nil
	})
	if err != nil {
		return "", err
	}
	return l.afterAct(w, list, did, values, budget, vision)
}

func procIsWindowCall(h win.HWND) uintptr {
	r, _, _ := procIsWindow.Call(uintptr(h))
	return r
}

// typeWindow types text, then presses keys, in a window: into the control
// given, or wherever the app has put the keyboard.
func (l *Live) typeWindow(which, at, text, keys string, budget int, vision bool) (string, error) {
	list := l.appWindows()
	w, err := l.pickWindow(list, which)
	if err != nil {
		return "", err
	}
	var t aimed
	if at != "" {
		if t, err = l.aim(w, at); err != nil {
			return "", err
		}
	}
	presses, err := parseKeys(keys)
	if err != nil {
		return "", err
	}
	var values []string
	if w.reaper {
		values = l.pluginValues()
	}
	l.mu.Lock()
	d := l.desk
	l.mu.Unlock()
	var did []string
	err = d.on(func() error {
		done := awareThread()
		defer done()
		if procIsWindowCall(w.hwnd) == 0 {
			return errors.New("the window has closed")
		}
		h := w.hwnd
		switch {
		case t.control != nil && t.control.kind == "text field":
			h = t.control.hwnd
			if text != "" {
				p, _ := win.UTF16PtrFromString(text)
				send(h, wmSetText, 0, uintptr(unsafe.Pointer(p)))
				did = append(did, "Typed into "+t.about+", replacing what was in it.")
				text = ""
			}
		case at != "":
			// Click where the text should go, so it has the keyboard.
			h = childAt(w.hwnd, t.at)
			p := clientPoint(h, t.at)
			postAll(h, []message{{wmMouseMove, 0, p}, {wmLButtonDown, mkLButton, p}, {wmLButtonUp, 0, p}})
			time.Sleep(100 * time.Millisecond)
		default:
			tid, _ := win.GetWindowThreadProcessId(w.hwnd, nil)
			info := win.GUIThreadInfo{}
			info.Size = uint32(unsafe.Sizeof(info))
			if win.GetGUIThreadInfo(tid, &info) == nil && info.Focus != 0 {
				h = info.Focus
			}
		}
		if text != "" {
			for _, u := range utf16.Encode([]rune(strings.ReplaceAll(text, "\r\n", "\n"))) {
				if u == '\n' {
					u = '\r'
				}
				post(h, wmChar, uintptr(u), 1)
			}
			did = append(did, fmt.Sprintf("Typed %d characters.", len([]rune(text))))
		}
		for _, k := range presses {
			if !pressKey(h, k) {
				did = append(did, "Ctrl, Alt and Shift couldn't be held down for this window, so "+k.name+" went without them.")
			}
		}
		if len(presses) > 0 {
			var names []string
			for _, k := range presses {
				names = append(names, k.name)
			}
			did = append(did, "Pressed "+strings.Join(names, ", ")+".")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(did) == 0 {
		return "", errors.New("give text to type or keys to press")
	}
	return l.afterAct(w, list, strings.Join(did, " "), values, budget, vision)
}

// afterAct waits for the app to answer, then looks at the window again, or
// at a window the action opened. In REAPER it also says which of the
// plugin's parameters the action changed, given their values before it.
func (l *Live) afterAct(w listedWindow, before []listedWindow, did string, values []string, budget int, vision bool) (string, error) {
	time.Sleep(600 * time.Millisecond)
	if values != nil {
		did += changedValues(values, l.pluginValues())
	}
	top := 0
	for _, o := range before {
		top = max(top, o.n)
	}
	list := l.appWindows()
	which := ""
	open := false
	for _, o := range list {
		if o.hwnd == w.hwnd {
			open = true
		}
		if o.n > top {
			which = strconv.Itoa(o.n)
			did += fmt.Sprintf(" A new window opened: %s.", windowName(o))
		}
	}
	switch {
	case which != "":
	case open:
		which = strconv.Itoa(w.n)
	default:
		did += " The window closed."
		if len(list) == 0 {
			return did + " No windows are open now.", nil
		}
	}
	return l.lookAt(which, did, budget, vision)
}

// keyPress is one key to press, with the keys held down while it is pressed.
type keyPress struct {
	name string
	vk   uint16
	mods []uint16
}

var keyCodes = map[string]uint16{
	"enter": 0x0D, "return": 0x0D, "tab": 0x09, "escape": 0x1B, "esc": 0x1B, "backspace": 0x08, "delete": 0x2E, "del": 0x2E,
	"space": 0x20, "up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pgup": 0x21, "pagedown": 0x22, "pgdn": 0x22, "insert": 0x2D, "ins": 0x2D,
	"ctrl": 0x11, "control": 0x11, "shift": 0x10, "alt": 0x12,
}

// parseKeys reads keys such as "Enter", "Ctrl+S" or "Down Down Enter".
func parseKeys(keys string) ([]keyPress, error) {
	var out []keyPress
	for _, word := range strings.FieldsFunc(keys, func(r rune) bool { return r == ' ' || r == ',' }) {
		var k keyPress
		parts := strings.Split(word, "+")
		for i, part := range parts {
			low := strings.ToLower(strings.TrimSpace(part))
			vk, ok := keyCodes[low]
			switch {
			case ok:
			case len(low) == 1 && (low[0] >= 'a' && low[0] <= 'z' || low[0] >= '0' && low[0] <= '9'):
				vk = uint16(strings.ToUpper(low)[0])
			case len(low) >= 2 && low[0] == 'f':
				if n, err := strconv.Atoi(low[1:]); err == nil && n >= 1 && n <= 12 {
					vk = uint16(0x70 + n - 1)
					break
				}
				fallthrough
			default:
				return nil, fmt.Errorf("%q isn't a key that can be pressed. Use names such as Enter, Tab, Escape, Up, F5 or Ctrl+S, and type text with text", part)
			}
			if i < len(parts)-1 {
				k.mods = append(k.mods, vk)
			} else {
				k.vk = vk
			}
		}
		k.name = word
		out = append(out, k)
		if len(out) > 50 {
			return nil, errors.New("press at most 50 keys at a time")
		}
	}
	return out, nil
}

// pressKey posts a key to a window. Ctrl, Alt and Shift can't be posted, so
// they are held down in the keyboard state the app's thread shares with
// this one while the key goes through. It says whether that worked.
func pressKey(h win.HWND, k keyPress) bool {
	alt := false
	for _, m := range k.mods {
		alt = alt || m == 0x12
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(k.vk), 0)
	lp := uintptr(1) | scan<<16
	switch k.vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E:
		lp |= 1 << 24 // an extended key
	}
	down, up := uint32(wmKeyDown), uint32(wmKeyUp)
	if alt {
		down, up = wmSysKeyDown, wmSysKeyUp
		lp |= 1 << 29
	}
	send := func() {
		post(h, down, uintptr(k.vk), lp)
		post(h, up, uintptr(k.vk), lp|1<<30|1<<31)
	}
	if len(k.mods) == 0 {
		send()
		return true
	}
	tid, _ := win.GetWindowThreadProcessId(h, nil)
	me := win.GetCurrentThreadId()
	if ok, _, _ := procAttachThreadInput.Call(uintptr(me), uintptr(tid), 1); ok == 0 {
		send()
		return false
	}
	defer procAttachThreadInput.Call(uintptr(me), uintptr(tid), 0)
	var state, saved [256]byte
	procGetKeyboardState.Call(uintptr(unsafe.Pointer(&state[0])))
	saved = state
	for _, m := range k.mods {
		state[m] |= 0x80
		switch m {
		case 0x11:
			state[0xA2] |= 0x80
		case 0x10:
			state[0xA0] |= 0x80
		case 0x12:
			state[0xA4] |= 0x80
		}
	}
	procSetKeyboardState.Call(uintptr(unsafe.Pointer(&state[0])))
	send()
	time.Sleep(150 * time.Millisecond) // the app reads the state as it takes the key
	procSetKeyboardState.Call(uintptr(unsafe.Pointer(&saved[0])))
	return true
}

// windowShot is a full-size picture of a window for the user, and which
// window it is, for the AI.
func (l *Live) windowShot(which string) (picture, string, error) {
	list := l.appWindows()
	w, err := l.pickWindow(list, which)
	if err != nil {
		return picture{}, "", err
	}
	l.mu.Lock()
	d := l.desk
	l.mu.Unlock()
	var img *image.RGBA
	err = d.on(func() error {
		var err error
		img, err = capture(w.hwnd)
		return err
	})
	if err != nil {
		return picture{}, "", err
	}
	if blank(img) {
		return picture{}, "", errors.New("the window draws with the graphics card in a way that can't be pictured here")
	}
	data, err := pngData(img)
	if err != nil {
		return picture{}, "", err
	}
	return picture{Data: data, Mime: "image/png", Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}, "window " + windowName(w), nil
}

// editorCheck opens the plugin's window, pictures it, closes it and opens
// it again, since plugins often crash as their window closes or reopens.
// The window stays open for the window tools.
func (l *Live) editorCheck(ctx context.Context, r *reaperRun, name string, vision bool) (string, []string, error) {
	show := func(open bool) error {
		code := "reaper.TrackFX_Show(reaper.GetTrack(0, 0), 0, 2)"
		if open {
			code = "reaper.TrackFX_Show(reaper.GetTrack(0, 0), 0, 3)"
		}
		_, err := r.ask(ctx, code, 30*time.Second)
		if errors.Is(err, errReaperBusy) {
			l.stopReaper()
			return errors.New("REAPER stopped answering")
		}
		return err
	}
	find := func() (listedWindow, bool) {
		for i := 0; i < 40; i++ {
			for _, w := range l.appWindows() {
				if w.reaper && strings.HasPrefix(w.title, name) {
					return w, true
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		return listedWindow{}, false
	}
	if err := show(true); err != nil {
		return "While opening its window: " + err.Error() + ".\n", []string{"the plugin crashed as its window opened"}, err
	}
	w, ok := find()
	if !ok {
		return "Its window didn't open.\n", []string{"its window didn't open in REAPER"}, nil
	}
	time.Sleep(800 * time.Millisecond) // let it draw
	l.mu.Lock()
	d := l.desk
	l.mu.Unlock()
	var img *image.RGBA
	_ = d.on(func() error {
		var err error
		img, err = capture(w.hwnd)
		return err
	})
	opened := "Its window opens in REAPER, with REAPER's bar along the top"
	if err := show(false); err != nil {
		return opened + ", but closing it failed: " + err.Error() + ".\n", []string{"the plugin crashed as its window closed: its editor may use something that was already deleted"}, err
	}
	if err := show(true); err != nil {
		return opened + ", closes, but opening it again failed: " + err.Error() + ".\n", []string{"the plugin crashed as its window opened a second time"}, err
	}
	if w2, ok := find(); ok {
		w = w2
		time.Sleep(500 * time.Millisecond)
	}
	line := fmt.Sprintf("Its window opens in REAPER as window %s, with REAPER's bar along the top; it closes and opens again without trouble, and is left open for the window tools", windowName(w))
	switch {
	case img == nil:
		line += ". It couldn't be pictured."
	case blank(img):
		line += ". It draws with the graphics card in a way that can't be pictured here, so there is no picture; check it by its parameters instead."
	case vision:
		shot, scale := modelPicture(img)
		l.mu.Lock()
		l.shot = shot
		l.screen.last, l.screen.scale, l.screen.controls = w.hwnd, scale, nil
		l.screen.seen = max(l.screen.seen, w.n)
		l.mu.Unlock()
		line += fmt.Sprintf(". A picture of it is attached (%d×%d).", int(float64(img.Bounds().Dx())*scale), int(float64(img.Bounds().Dy())*scale))
	default:
		line += "."
	}
	return line + "\n", nil, nil
}
