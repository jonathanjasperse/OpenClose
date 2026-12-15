//go:build windows

package coding

// Apps with windows that the AI starts, REAPER among them, run on a desktop
// of their own that the user never sees. Nothing they open can then pop up
// in front of the user or take the keyboard, and they can't see or reach the
// user's own windows: programs at low integrity can't open the user's
// desktop, and their job can't switch desktops. OpenClose looks at their
// windows and works them from threads it moves onto that desktop.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	win "golang.org/x/sys/windows"
)

var (
	procCreateDesktopW     = user32.NewProc("CreateDesktopW")
	procCloseDesktop       = user32.NewProc("CloseDesktop")
	procEnumDesktopWindows = user32.NewProc("EnumDesktopWindows")
	procEnumChildWindows   = user32.NewProc("EnumChildWindows")
	procSetThreadDesktop   = user32.NewProc("SetThreadDesktop")
)

// desktop is a hidden desktop for one reply's windowed apps.
type desktop struct {
	handle uintptr
	name   string // as programs are started on it: WinSta0\<name>
}

// newDesktop makes a hidden desktop that sandboxed programs may use.
func newDesktop() (*desktop, error) {
	var id [6]byte
	_, _ = rand.Read(id[:])
	name := "OpenClose-" + hex.EncodeToString(id[:])
	p, _ := win.UTF16PtrFromString(name)
	const access = 0x01FF | 0x000F0000 // DESKTOP_ALL_ACCESS
	h, _, err := procCreateDesktopW.Call(uintptr(unsafe.Pointer(p)), 0, 0, 0, access, 0)
	if h == 0 {
		return nil, err
	}
	// Programs at low integrity may only use objects marked low.
	acl, err := lowLabel()
	if err == nil {
		err = win.SetSecurityInfo(win.Handle(h), win.SE_WINDOW_OBJECT, win.LABEL_SECURITY_INFORMATION, nil, nil, nil, acl)
	}
	if err != nil {
		procCloseDesktop.Call(h)
		return nil, err
	}
	return &desktop{handle: h, name: `WinSta0\` + name}, nil
}

func (d *desktop) close() {
	if d != nil && d.handle != 0 {
		procCloseDesktop.Call(d.handle)
		d.handle = 0
	}
}

// Windows calls back once for each window it lists. Go can make only so
// many callbacks, so there is one, which hands each window to the function
// registered under the number Windows passes along.
var (
	enumMu   sync.Mutex
	enumFns  = map[uintptr]func(win.HWND) bool{}
	enumNext uintptr
	enumCB   = syscall.NewCallback(func(h win.HWND, key uintptr) uintptr {
		enumMu.Lock()
		f := enumFns[key]
		enumMu.Unlock()
		if f != nil && f(h) {
			return 1
		}
		return 0
	})
)

// enumerate calls list with the callback and its number, and f for each
// window listed, until f returns false.
func enumerate(f func(win.HWND) bool, list func(cb, key uintptr)) {
	enumMu.Lock()
	enumNext++
	key := enumNext
	enumFns[key] = f
	enumMu.Unlock()
	defer func() {
		enumMu.Lock()
		delete(enumFns, key)
		enumMu.Unlock()
	}()
	list(enumCB, key)
}

// windows lists the top-level windows on the desktop that belong to the
// given processes, the one on top first.
func (d *desktop) windows(pids []uint32) []appWindow {
	if d == nil || d.handle == 0 || len(pids) == 0 {
		return nil
	}
	want := map[uint32]bool{}
	for _, p := range pids {
		want[p] = true
	}
	var found []appWindow
	enumerate(func(h win.HWND) bool {
		var pid uint32
		if _, err := win.GetWindowThreadProcessId(h, &pid); err == nil && want[pid] {
			w := describeWindow(h)
			w.pid = pid
			found = append(found, w)
		}
		return true
	}, func(cb, key uintptr) { procEnumDesktopWindows.Call(d.handle, cb, key) })
	return found
}

// children lists a window's child windows, and theirs.
func children(h win.HWND) []win.HWND {
	var out []win.HWND
	enumerate(func(c win.HWND) bool {
		out = append(out, c)
		return len(out) < 2000
	}, func(cb, key uintptr) { procEnumChildWindows.Call(uintptr(h), cb, key) })
	return out
}

// on runs f on an operating-system thread moved onto the desktop, which
// window messages need. The thread is thrown away afterwards rather than
// handed back to Go.
func (d *desktop) on(f func() error) error {
	if d == nil || d.handle == 0 {
		return errors.New("the app has closed")
	}
	result := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		// A thread that switched desktops stays locked, so Go ends it with
		// the goroutine instead of running other work on it.
		if ok, _, err := procSetThreadDesktop.Call(d.handle); ok == 0 {
			result <- err
			return
		}
		result <- f()
	}()
	return <-result
}

// startOnDesktop starts a program on the desktop, at low integrity in a job
// of its own like every program the AI starts, and collects what it prints.
// With strict, the job also can't make or switch desktops.
func startOnDesktop(d *desktop, dir, app, commandLine string, env []string, strict bool) (*process, error) {
	if !sandboxReady() {
		return nil, errNoSandbox
	}
	token, err := lowToken()
	if err != nil {
		return nil, errNoSandbox
	}
	defer token.Close()
	job, err := newJob()
	if err != nil {
		return nil, errNoSandbox
	}
	if strict {
		ui := win.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: win.JOB_OBJECT_UILIMIT_READCLIPBOARD | win.JOB_OBJECT_UILIMIT_WRITECLIPBOARD |
			win.JOB_OBJECT_UILIMIT_SYSTEMPARAMETERS | win.JOB_OBJECT_UILIMIT_DISPLAYSETTINGS | win.JOB_OBJECT_UILIMIT_EXITWINDOWS | win.JOB_OBJECT_UILIMIT_DESKTOP}
		_, _ = win.SetInformationJobObject(job, win.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui)))
	}
	conf := &confinement{job: job}
	// What it prints comes through a pipe, and it reads from nothing. Only
	// these two handles are passed on to it.
	sa := win.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	var r, w win.Handle
	if err := win.CreatePipe(&r, &w, &sa, 0); err != nil {
		conf.close()
		return nil, errNoSandbox
	}
	_ = win.SetHandleInformation(r, win.HANDLE_FLAG_INHERIT, 0)
	nul, err := win.CreateFile(win.StringToUTF16Ptr("NUL"), win.GENERIC_READ, win.FILE_SHARE_READ|win.FILE_SHARE_WRITE, &sa, win.OPEN_EXISTING, 0, 0)
	if err != nil {
		win.CloseHandle(r)
		win.CloseHandle(w)
		conf.close()
		return nil, errNoSandbox
	}
	proc, _, err := startOn(d, token, job, app, commandLine, dir, env, nul, w)
	win.CloseHandle(w)
	win.CloseHandle(nul)
	if err != nil {
		win.CloseHandle(r)
		conf.close()
		return nil, errors.New("could not start it: " + err.Error())
	}
	out := &output{}
	p := &process{conf: conf, out: out, done: make(chan struct{})}
	copied := make(chan struct{})
	go func() {
		f := os.NewFile(uintptr(r), "output")
		_, _ = io.Copy(out, f)
		f.Close()
		close(copied)
	}()
	go func() {
		_, _ = win.WaitForSingleObject(proc, win.INFINITE)
		var code uint32
		_ = win.GetExitCodeProcess(proc, &code)
		win.CloseHandle(proc)
		// What it printed last may still be on its way, unless something it
		// started holds the pipe open.
		select {
		case <-copied:
		case <-time.After(2 * time.Second):
		}
		if code != 0 {
			p.err = exitError(code)
		}
		close(p.done)
	}()
	return p, nil
}

// startOn starts a program on the desktop, at low integrity and suspended,
// puts it in the job and lets it run. It gives the process and its ID.
// stdin and stdout, when not 0, are the only handles it inherits.
func startOn(d *desktop, token win.Token, job win.Handle, app, commandLine, dir string, env []string, stdin, stdout win.Handle) (win.Handle, uint32, error) {
	var appName *uint16
	if app != "" {
		var err error
		if appName, err = win.UTF16PtrFromString(app); err != nil {
			return 0, 0, err
		}
	}
	cl, err := win.UTF16PtrFromString(commandLine)
	if err != nil {
		return 0, 0, err
	}
	wd, err := win.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, err
	}
	desk, _ := win.UTF16PtrFromString(d.name)
	block := envBlock(env)
	var si win.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = desk
	flags := uint32(win.CREATE_SUSPENDED | win.CREATE_UNICODE_ENVIRONMENT | noWindow | win.CREATE_NEW_PROCESS_GROUP | win.EXTENDED_STARTUPINFO_PRESENT)
	inherit := false
	var handles []win.Handle
	if stdout != 0 {
		si.Flags = win.STARTF_USESTDHANDLES
		si.StdInput, si.StdOutput, si.StdErr = stdin, stdout, stdout
		handles = append(handles, stdout)
		if stdin != 0 {
			handles = append(handles, stdin)
		}
		attrs, err := win.NewProcThreadAttributeList(1)
		if err != nil {
			return 0, 0, err
		}
		defer attrs.Delete()
		if err := attrs.Update(win.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
			return 0, 0, err
		}
		si.ProcThreadAttributeList = attrs.List()
		inherit = true
	}
	var pi win.ProcessInformation
	err = win.CreateProcessAsUser(token, appName, cl, nil, nil, inherit, flags, &block[0], wd, &si.StartupInfo, &pi)
	runtime.KeepAlive(handles)
	if err != nil {
		return 0, 0, err
	}
	defer win.CloseHandle(pi.Thread)
	if err := win.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = win.TerminateProcess(pi.Process, 1)
		win.CloseHandle(pi.Process)
		return 0, 0, err
	}
	if _, err := win.ResumeThread(pi.Thread); err != nil {
		_ = win.TerminateProcess(pi.Process, 1)
		win.CloseHandle(pi.Process)
		return 0, 0, err
	}
	return pi.Process, pi.ProcessId, nil
}

// envBlock is an environment as Windows takes it: each NAME=value ended by
// a zero, and one more zero at the end.
func envBlock(env []string) []uint16 {
	var b []uint16
	for _, kv := range env {
		if strings.IndexByte(kv, 0) >= 0 {
			continue
		}
		b = append(b, win.StringToUTF16(kv)...) // includes its zero
	}
	if len(b) == 0 {
		b = append(b, 0)
	}
	return append(b, 0)
}

// quoteArgs makes a command line from a program and its arguments, quoted
// the way Windows programs read them back.
func quoteArgs(args ...string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	return strings.Join(quoted, " ")
}

// desktopFor gives the reply's hidden desktop, making it the first time.
func (l *Live) desktopFor() *desktop {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.desk == nil && !l.closed {
		if d, err := newDesktop(); err == nil {
			l.desk = d
		}
	}
	return l.desk
}

// startApp starts an app for start_app on the hidden desktop, where its
// windows can be looked at and worked without disturbing the user.
func (l *Live) startApp(b *box, dir, line string, env []string) (*process, error) {
	d := l.desktopFor()
	if d == nil {
		return startProcess(b, dir, line, env)
	}
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	}
	// With /s /c, cmd runs the line exactly as written.
	return startOnDesktop(d, dir, comspec, `cmd.exe /d /s /c "`+line+`"`, env, false)
}
