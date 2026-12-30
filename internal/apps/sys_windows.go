//go:build windows

package apps

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	win "golang.org/x/sys/windows"

	"openclose/internal/coding"
	"openclose/internal/procutil"
	"openclose/internal/screen"
)

var (
	kernel32 = win.NewLazySystemDLL("kernel32.dll")
	dwmapi   = win.NewLazySystemDLL("dwmapi.dll")

	procEnumWindows     = user32.NewProc("EnumWindows")
	procEnumChild       = user32.NewProc("EnumChildWindows")
	procGetWindowText   = user32.NewProc("GetWindowTextW")
	procGetWindowRect   = user32.NewProc("GetWindowRect")
	procGetWindowLong   = user32.NewProc("GetWindowLongPtrW")
	procGetAncestor     = user32.NewProc("GetAncestor")
	procGetParent       = user32.NewProc("GetParent")
	procGetGUIThread    = user32.NewProc("GetGUIThreadInfo")
	procIsIconic        = user32.NewProc("IsIconic")
	procShowWindow      = user32.NewProc("ShowWindow")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procBringToTop      = user32.NewProc("BringWindowToTop")
	procAttachInput     = user32.NewProc("AttachThreadInput")
	procPostMessage     = user32.NewProc("PostMessageW")
	procWindowFromPoint = user32.NewProc("WindowFromPoint")
	procDwmGetAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	procPackageFamily   = kernel32.NewProc("GetPackageFamilyName")
	procCoTaskMemFree   = ole32.NewProc("CoTaskMemFree")
	procParsingName     = shell32.NewProc("SHCreateItemFromParsingName")
)

// Ready says whether apps can be worked on this computer.
func Ready() bool { return true }

type desktop struct {
	ui     auto
	mu     sync.Mutex
	names  map[string]string // of programs, by their file
	menu   []installed
	readAt time.Time // when the Start menu was read
}

var theDesktop = &desktop{names: map[string]string{}}

func platform() system { return theDesktop }

// ---- Windows and the apps they belong to

// Go can make only so many callbacks, so there is one, which hands each window
// to whoever is listing them.
var (
	enumMu sync.Mutex
	enumTo func(win.HWND)
	enumCB = syscall.NewCallback(func(h win.HWND, _ uintptr) uintptr { enumTo(h); return 1 })
)

func every(parent win.HWND) (out []win.HWND) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumTo = func(h win.HWND) { out = append(out, h) }
	if parent == 0 {
		procEnumWindows.Call(enumCB, 0)
	} else {
		procEnumChild.Call(uintptr(parent), enumCB, 0)
	}
	return out
}

func title(h win.HWND) string {
	buf := make([]uint16, 512)
	n, _, _ := procGetWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(win.UTF16ToString(buf[:n]))
}

func class(h win.HWND) string {
	buf := make([]uint16, 256)
	n, err := win.GetClassName(h, &buf[0], int32(len(buf)))
	if err != nil {
		return ""
	}
	return win.UTF16ToString(buf[:n])
}

func (s *desktop) windows(ctx context.Context) ([]window, error) {
	return do(ctx, &s.ui, 10*time.Second, func(_, _ *com) ([]window, error) {
		var out []window
		for _, h := range every(0) {
			if !win.IsWindowVisible(h) {
				continue
			}
			var cloaked uint32 // on another desktop, or an app that is asleep
			procDwmGetAttribute.Call(uintptr(h), 14, uintptr(unsafe.Pointer(&cloaked)), 4)
			var r win.Rect
			procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
			if cloaked != 0 || r.Right <= r.Left || r.Bottom <= r.Top {
				continue
			}
			w := window{handle: uintptr(h), title: title(h), class: class(h)}
			style, _, _ := procGetWindowLong.Call(uintptr(h), ^uintptr(15)) // GWL_STYLE
			more, _, _ := procGetWindowLong.Call(uintptr(h), ^uintptr(19))  // GWL_EXSTYLE
			menu := w.class == "#32768" || strings.HasPrefix(w.class, "Xaml_WindowedPopup") || strings.Contains(w.class, "DropDown") || w.class == "ComboLBox"
			w.popup = menu || w.title == "" && style&0x80000000 != 0 // WS_POPUP
			// Tooltips, shadows and the like are nobody's to use.
			if !menu && (w.title == "" && more&(0x80|0x20|0x08000000) != 0 || strings.Contains(strings.ToLower(w.class), "tooltip")) {
				continue
			}
			if w.app, w.exe = s.appOf(h); w.app.Key == "" {
				continue
			}
			w.elevated = screen.Elevated(uintptr(h))
			out = append(out, w)
		}
		return out, nil
	})
}

// appOf says which app a window belongs to, and the app's file.
func (s *desktop) appOf(h win.HWND) (App, string) {
	var pid uint32
	if _, err := win.GetWindowThreadProcessId(h, &pid); err != nil {
		return App{}, ""
	}
	key, exe := program(pid)
	if base(exe) == "applicationframehost" { // apps from the Store live inside its window
		found := false
		for _, c := range every(h) {
			var inner uint32
			if _, err := win.GetWindowThreadProcessId(c, &inner); err == nil && inner != pid {
				key, exe = program(inner)
				found = true
				break
			}
		}
		if !found {
			return App{}, ""
		}
	}
	if exe == "" {
		return App{}, ""
	}
	return App{Key: key, Name: s.nameOf(exe)}, exe
}

func program(pid uint32) (key, exe string) {
	p, err := win.OpenProcess(win.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", ""
	}
	defer win.CloseHandle(p)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if win.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return "", ""
	}
	exe = win.UTF16ToString(buf[:n])
	key = strings.ToLower(exe)
	size := uint32(len(buf))
	if r, _, _ := procPackageFamily.Call(uintptr(p), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buf[0]))); r == 0 && size > 1 {
		key = "package:" + strings.ToLower(win.UTF16ToString(buf[:size]))
	}
	return key, exe
}

// nameOf is what a program calls itself, or else its file's name.
func (s *desktop) nameOf(exe string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.names[exe]; ok {
		return n
	}
	name := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	var zero win.Handle
	if size, err := win.GetFileVersionInfoSize(exe, &zero); err == nil && size > 0 {
		buf := make([]byte, size)
		if win.GetFileVersionInfo(exe, 0, size, unsafe.Pointer(&buf[0])) == nil {
			var langs *[2]uint16
			var n uint32
			if win.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&langs), &n) == nil && n >= 4 {
				var text *uint16
				at := `\StringFileInfo\` + hex4(langs[0]) + hex4(langs[1]) + `\FileDescription`
				if win.VerQueryValue(unsafe.Pointer(&buf[0]), at, unsafe.Pointer(&text), &n) == nil && n > 1 {
					if d := strings.TrimSpace(win.UTF16PtrToString(text)); d != "" && len(d) < 60 {
						name = d
					}
				}
			}
		}
	}
	s.names[exe] = name
	return name
}

func hex4(n uint16) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[n>>12], digits[n>>8&15], digits[n>>4&15], digits[n&15]})
}

// ---- The Start menu

var (
	iidShellItem  = guid("43826d1e-e718-42ee-bc55-a1e261c37bfe")
	iidShellItem2 = guid("7e9fb0d3-919f-4307-ab2e-9b1860310c93")
	iidEnumItems  = guid("70629033-e363-4a28-a567-0db78006e6d7")
	bhidEnumItems = guid("94f60519-2850-4924-aa5a-d15e84868039")
	keyTarget     = &struct {
		set win.GUID
		id  uint32
	}{*guid("b9b4b3fc-2b51-4a42-b5d8-324146afcf25"), 2} // PKEY_Link_TargetParsingPath
)

func (s *desktop) installed(ctx context.Context) ([]installed, error) {
	s.mu.Lock()
	list, fresh := s.menu, time.Since(s.readAt) < 5*time.Minute
	s.mu.Unlock()
	if fresh {
		return list, nil
	}
	list, err := do(ctx, &s.ui, 20*time.Second, func(_, _ *com) ([]installed, error) { return startMenu() })
	if err == nil {
		s.mu.Lock()
		s.menu, s.readAt = list, time.Now()
		s.mu.Unlock()
	}
	return list, err
}

func startMenu() ([]installed, error) {
	failed := errors.New("the list of installed apps couldn't be read")
	var folder, all *com
	hr, _, _ := procParsingName.Call(uintptr(unsafe.Pointer(win.StringToUTF16Ptr("shell:AppsFolder"))), 0, uintptr(unsafe.Pointer(iidShellItem)), uintptr(unsafe.Pointer(&folder)))
	if int32(hr) < 0 || folder == nil {
		return nil, failed
	}
	defer folder.release()
	if folder.call(3, 0, uintptr(unsafe.Pointer(bhidEnumItems)), uintptr(unsafe.Pointer(iidEnumItems)), uintptr(unsafe.Pointer(&all))) != nil || all == nil {
		return nil, failed
	}
	defer all.release()
	var out []installed
	for {
		var it, more *com
		var n uint32
		if all.call(3, 1, uintptr(unsafe.Pointer(&it)), uintptr(unsafe.Pointer(&n))) != nil || n == 0 || it == nil {
			break
		}
		p := installed{name: it.words(5, 0), id: it.words(5, 0x80018001)}
		if it.call(0, uintptr(unsafe.Pointer(iidShellItem2)), uintptr(unsafe.Pointer(&more))) == nil && more != nil {
			p.target = more.words(17, uintptr(unsafe.Pointer(keyTarget)))
			more.release()
		}
		it.release()
		if p.name != "" && p.id != "" {
			out = append(out, p)
		}
	}
	return out, nil
}

// words calls a function that gives text the caller frees.
//
//go:uintptrescapes
func (c *com) words(slot int, arg uintptr) string {
	var p *uint16
	if c.call(slot, arg, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return win.UTF16PtrToString(p)
}

// launch starts an app the way clicking it in the Start menu does, so it
// belongs to Windows and stays when OpenClose closes.
func (s *desktop) launch(_ context.Context, id string) error {
	failed := errors.New("the app couldn't be started")
	dir, err := win.GetWindowsDirectory()
	if err != nil {
		return failed
	}
	cmd := exec.Command(filepath.Join(dir, "explorer.exe"), `shell:AppsFolder\`+id)
	cmd.Dir, _ = os.UserHomeDir()
	procutil.Prepare(cmd)
	if cmd.Start() != nil {
		return failed
	}
	go cmd.Wait()
	return nil
}

// ---- Reading and working a window

func (s *desktop) read(ctx context.Context, w window) ([]item, error) {
	var items []item
	var err error
	// A browser, or an app made like one, builds the list only once someone
	// asks, so the first look can come out almost empty.
	for try := 0; try < 3; try++ {
		items, err = do(ctx, &s.ui, 15*time.Second, func(ui, want *com) ([]item, error) { return read(ui, want, w.handle) })
		if err != nil || w.popup || len(items) > 12 || try > 0 && !strings.HasPrefix(w.class, "Chrome_") && !strings.HasPrefix(w.class, "Mozilla") {
			break
		}
		if try < 2 {
			s.forget(items)
			if !pause(ctx, 500*time.Millisecond) {
				return nil, ctx.Err()
			}
		}
	}
	return items, err
}

func (s *desktop) forget(items []item) {
	var parts []*com
	for _, it := range items {
		if c, ok := it.part.(*com); ok && c != nil {
			parts = append(parts, c)
		}
	}
	if len(parts) == 0 {
		return
	}
	go do(context.Background(), &s.ui, 10*time.Second, func(_, _ *com) (bool, error) {
		for _, c := range parts {
			c.release()
		}
		return true, nil
	})
}

var errChanged = errors.New("what was there has changed. Look again with look_at_app")

// check makes sure an item is still what the AI saw.
func check(it item) (*com, error) {
	e, _ := it.part.(*com)
	if e == nil {
		return nil, errChanged
	}
	if name, _ := e.current(propName); name != it.name {
		return nil, errChanged
	}
	if _, secret := e.current(propPassword); secret != 0 {
		return nil, errPassword
	}
	return e, nil
}

var errPassword = errors.New("that is a password field, which only the user may fill in. Ask them to do it")

// ours says whether a window is the allowed app's, right now.
func (s *desktop) ours(h win.HWND, w window) bool {
	root, _, _ := procGetAncestor.Call(uintptr(h), 2) // GA_ROOT
	if root == 0 {
		return false
	}
	if root == w.handle {
		return true
	}
	a, exe := s.appOf(win.HWND(root))
	return a.Key == w.app.Key && never(a.Name, exe, class(win.HWND(root)), title(win.HWND(root))) == ""
}

// front brings the app's window forward, as real clicks and keys go to
// whatever is in front.
func (s *desktop) front(w window) error {
	h := win.HWND(w.handle)
	if s.ours(win.GetForegroundWindow(), w) {
		return nil
	}
	if r, _, _ := procIsIconic.Call(w.handle); r != 0 {
		procShowWindow.Call(w.handle, 9) // SW_RESTORE
	}
	for try := 0; try < 3; try++ {
		// Windows lets a program change what is in front only while it shares
		// the input of the one that is.
		var pid uint32
		on, _ := win.GetWindowThreadProcessId(win.GetForegroundWindow(), &pid)
		me := win.GetCurrentThreadId()
		if on != 0 && on != me {
			procAttachInput.Call(uintptr(me), uintptr(on), 1)
		}
		procBringToTop.Call(uintptr(h))
		procSetForeground.Call(uintptr(h))
		if on != 0 && on != me {
			procAttachInput.Call(uintptr(me), uintptr(on), 0)
		}
		time.Sleep(150 * time.Millisecond)
		if s.ours(win.GetForegroundWindow(), w) {
			return nil
		}
	}
	return errors.New("its window couldn't be brought to the front. Ask the user to click on it, then try again")
}

func (s *desktop) press(ctx context.Context, w window, it item, double bool) error {
	_, err := do(ctx, &s.ui, 20*time.Second, func(_, _ *com) (bool, error) {
		e, err := check(it)
		if err != nil {
			return false, err
		}
		if p := e.can(scrollTo); p != nil {
			_ = p.call(3)
			p.release()
			time.Sleep(100 * time.Millisecond)
		}
		if !double && work(e, it.kind) {
			return true, nil
		}
		if r, ok := e.box(); ok {
			return true, s.point(w, int(r.Left+r.Right)/2, int(r.Top+r.Bottom)/2, double)
		}
		return false, errChanged
	})
	return err
}

// work uses an item without the mouse, in the way that suits it, and says
// whether that worked.
func work(e *com, kind string) bool {
	// Older apps answer nothing more until a button that opens a dialog is
	// done, which is when the dialog closes. So their buttons are sent a click
	// that nobody waits for, and what else they have gets the mouse.
	if framework, _ := e.current(propFramework); framework == "WinForm" || framework == "Win32" {
		_, h := e.current(propWindow)
		button := h != 0 && strings.Contains(strings.ToLower(class(win.HWND(uint32(h)))), "button")
		if kind == "button" && button {
			r, _, _ := procPostMessage.Call(uintptr(uint32(h)), 0xF5, 0, 0) // BM_CLICK
			return r != 0
		}
		if kind == "button" || kind == "menu item" || kind == "link" {
			return false
		}
	}
	try := func(p pattern, slot int) bool {
		c := e.can(p)
		if c == nil {
			return false
		}
		defer c.release()
		err := c.call(slot)
		// An app that opens a dialog may answer only once that is closed.
		return err == nil || err == syscall.Errno(0x80131505) || err == syscall.Errno(0x80040201)
	}
	open := func() bool {
		if _, state := e.current(propExpand); state == 1 { // open already
			return try(expand, 4)
		}
		return try(expand, 3)
	}
	switch kind {
	case "checkbox":
		return try(toggle, 3)
	case "option", "tab", "list item", "tree item", "row":
		return try(selectItem, 3) || try(invoke, 3)
	case "menu item", "choice":
		return open() || try(invoke, 3) || try(toggle, 3) || try(legacy, 4)
	case "field", "text area", "slider", "number":
		return e.call(3) == nil // the keyboard goes there
	}
	return try(invoke, 3) || try(toggle, 3) || open() || try(legacy, 4)
}

// point clicks with the mouse, if the app itself is what is there.
func (s *desktop) point(w window, x, y int, double bool) error {
	if err := s.front(w); err != nil {
		return err
	}
	at, _, _ := procWindowFromPoint.Call(uintptr(uint32(int32(x))) | uintptr(uint32(int32(y)))<<32)
	if at == 0 || !s.ours(win.HWND(at), w) {
		return errors.New("another window is in the way there. Look again with look_at_app")
	}
	return screen.Click(x, y, double)
}

func (s *desktop) clickAt(ctx context.Context, w window, x, y int, double bool) error {
	_, err := do(ctx, &s.ui, 10*time.Second, func(_, _ *com) (bool, error) {
		var r, seen win.Rect
		procGetWindowRect.Call(w.handle, uintptr(unsafe.Pointer(&r)))
		// The picture leaves out the invisible borders around a window.
		if hr, _, _ := procDwmGetAttribute.Call(w.handle, 9, uintptr(unsafe.Pointer(&seen)), unsafe.Sizeof(seen)); hr == 0 && seen.Right > seen.Left {
			r = seen
		}
		if x < 0 || y < 0 || x >= int(r.Right-r.Left) || y >= int(r.Bottom-r.Top) {
			return false, errors.New("that point is outside the window")
		}
		return true, s.point(w, int(r.Left)+x, int(r.Top)+y, double)
	})
	return err
}

// mayType checks what the keys would go to: the allowed app, and in it neither
// a password field nor the address bar of a file dialog, where Windows runs
// what is typed as a command.
func (s *desktop) mayType(ui *com, w window) error {
	if !s.ours(win.GetForegroundWindow(), w) {
		return errors.New("another window came to the front, so typing stopped. The user may be using the computer: look again, or ask them")
	}
	var on *com
	if ui.call(8, uintptr(unsafe.Pointer(&on))) == nil && on != nil {
		defer on.release()
		if _, secret := on.current(propPassword); secret != 0 {
			return errPassword
		}
	}
	var pid uint32
	thread, _ := win.GetWindowThreadProcessId(win.GetForegroundWindow(), &pid)
	var info struct {
		Size, Flags                                        uint32
		Active, Focus, Capture, MenuOwner, MoveSize, Caret win.HWND
		CaretBox                                           win.Rect
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, _ := procGetGUIThread.Call(uintptr(thread), uintptr(unsafe.Pointer(&info))); r != 0 && addressBar(info.Focus) {
		return errAddress
	}
	return nil
}

var errAddress = errors.New("the address bar of a file dialog can't be typed in. Put the whole path in the file name field instead")

func addressBar(h win.HWND) bool {
	for i := 0; h != 0 && i < 12; i++ {
		if c := class(h); c == "Address Band Root" || c == "Breadcrumb Parent" {
			return true
		}
		up, _, _ := procGetParent.Call(uintptr(h))
		h = win.HWND(up)
	}
	return false
}

// manyLines says whether an older kind of field takes several lines.
func manyLines(h uintptr) bool {
	style, _, _ := procGetWindowLong.Call(h, ^uintptr(15))
	return style&4 != 0 && strings.Contains(strings.ToLower(class(win.HWND(h))), "edit") // ES_MULTILINE
}

// longValue is how much a field may hold and still be replaced whole. What is
// longer is more likely the user's own text, so typing adds to it.
const longValue = 200

func (s *desktop) enter(ctx context.Context, w window, it *item, text string) error {
	_, err := do(ctx, &s.ui, 60*time.Second, func(ui, _ *com) (bool, error) {
		if it != nil {
			e, err := check(*it)
			if err != nil {
				return false, err
			}
			if _, h := e.current(propWindow); h != 0 && addressBar(win.HWND(uint32(h))) {
				return false, errAddress
			}
			held, _ := e.current(propValue)
			_, fixed := e.current(propReadOnly)
			if fixed != 0 && it.kind == "field" {
				return false, errors.New("that field can't be changed")
			}
			if it.kind == "field" && len(held) <= longValue && !strings.ContainsAny(held+text, "\r\n") {
				if p := e.can(setValue); p != nil {
					b, free, err := bstr(text)
					if err != nil {
						p.release()
						return false, err
					}
					err = p.call(3, b)
					free()
					p.release()
					now, _ := e.current(propValue)
					if err == nil && now == text {
						_ = e.call(3) // so that Enter goes there
						return true, nil
					}
				}
			}
			if err := s.front(w); err != nil {
				return false, err
			}
			if e.call(3) != nil {
				if r, ok := e.box(); ok {
					if err := s.point(w, int(r.Left+r.Right)/2, int(r.Top+r.Bottom)/2, false); err != nil {
						return false, err
					}
				}
			}
			time.Sleep(120 * time.Millisecond)
			if it.kind == "field" && held != "" && len(held) <= longValue {
				if err := s.mayType(ui, w); err != nil {
					return false, err
				}
				if err := screen.Press("a", []string{"Control"}); err != nil {
					return false, err
				}
			} else if held != "" { // add to what is there
				if err := s.mayType(ui, w); err != nil {
					return false, err
				}
				if err := screen.Press("End", []string{"Control"}); err != nil {
					return false, err
				}
			}
		} else if err := s.front(w); err != nil {
			return false, err
		}
		// A few letters at a time, so it stops if the user takes over.
		for part := range slices.Chunk([]rune(strings.ReplaceAll(text, "\r\n", "\n")), 24) {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if err := s.mayType(ui, w); err != nil {
				return false, err
			}
			if err := screen.Type(string(part)); err != nil {
				return false, err
			}
			time.Sleep(25 * time.Millisecond)
		}
		return true, nil
	})
	return err
}

func (s *desktop) keys(ctx context.Context, w window, keys []stroke) error {
	_, err := do(ctx, &s.ui, 20*time.Second, func(ui, _ *com) (bool, error) {
		if err := s.front(w); err != nil {
			return false, err
		}
		for _, k := range keys {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			if err := s.mayType(ui, w); err != nil {
				return false, err
			}
			if err := screen.Press(k.key, k.held); err != nil {
				return false, err
			}
			time.Sleep(60 * time.Millisecond)
		}
		return true, nil
	})
	return err
}

// close asks a window to close, as its X does.
func (s *desktop) close(_ context.Context, w window) error {
	if r, _, _ := procPostMessage.Call(w.handle, 0x10, 0, 0); r == 0 { // WM_CLOSE
		return errors.New("Windows didn't let the app be closed. Ask the user to close it")
	}
	return nil
}

func (s *desktop) picture(w window) (string, float64) { return coding.WindowPicture(w.handle) }
