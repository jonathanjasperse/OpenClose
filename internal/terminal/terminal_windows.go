//go:build windows

package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// winConsole is a shell in a Windows pseudo console, the same thing Windows
// Terminal uses.
type winConsole struct {
	in, out *os.File
	proc    windows.Handle
	pid     uint32

	mu   sync.Mutex
	pcon windows.Handle // 0 once closed
}

// shell prefers the newer PowerShell when the user has installed it.
func shell() string {
	if p, err := exec.LookPath("pwsh.exe"); err == nil && filepath.IsAbs(p) {
		return p
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = `C:\Windows\System32`
	}
	if p := filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"); fileExists(p) {
		return p
	}
	return filepath.Join(dir, "cmd.exe")
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func start(exe, dir string, cols, rows int) (_ console, err error) {
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return nil, err
	}
	c := &winConsole{in: os.NewFile(uintptr(inWrite), "terminal-in"), out: os.NewFile(uintptr(outRead), "terminal-out")}
	err = windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inRead, outWrite, 0, &c.pcon)
	if err == nil {
		err = c.launch(exe, dir)
	}
	// The console has its own copies of these ends. Ours must go, or reading
	// would never end.
	windows.CloseHandle(inRead)
	windows.CloseHandle(outWrite)
	if err != nil {
		if c.pcon != 0 {
			windows.ClosePseudoConsole(c.pcon)
		}
		c.in.Close()
		c.out.Close()
		return nil, err
	}
	return c, nil
}

func (c *winConsole) launch(exe, dir string) error {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrs.Delete()
	// The handle itself is the value here, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&c.pcon)), unsafe.Sizeof(c.pcon)); err != nil {
		return err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	// With no handles given here, the shell uses the console's, even when the
	// app's own output goes to a file.
	si.Flags = windows.STARTF_USESTDHANDLES
	si.ProcThreadAttributeList = attrs.List()

	args := []string{exe}
	if kindOf(exe) != commandPrompt {
		args = append(args, "-NoLogo")
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return err
	}
	work, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	env, err := envBlock(environment())
	if err != nil {
		return err
	}
	heedCtrlC()
	var pi windows.ProcessInformation
	err = windows.CreateProcess(nil, line, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &env[0], work, &si.StartupInfo, &pi)
	if err != nil {
		return err
	}
	windows.CloseHandle(pi.Thread)
	c.proc, c.pid = pi.Process, pi.ProcessId
	// Closing the console once the shell ends is what ends the reading.
	go func() {
		_, _ = windows.WaitForSingleObject(c.proc, windows.INFINITE)
		c.close()
	}()
	return nil
}

var setConsoleCtrlHandler = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")

// heedCtrlC makes Ctrl+C work in the shells started from here on. A program
// can be told to ignore it, and passes that on to all it starts. The app gets
// that from some launchers, and would leave the user unable to stop anything.
func heedCtrlC() { _, _, _ = setConsoleCtrlHandler.Call(0, 0) }

// envBlock is the environment the way Windows takes it: sorted, each entry
// ending in a zero, and one more zero at the end.
func envBlock(env []string) ([]uint16, error) {
	slices.SortFunc(env, func(a, b string) int { return strings.Compare(strings.ToUpper(a), strings.ToUpper(b)) })
	var block []uint16
	for _, v := range env {
		u, err := windows.UTF16FromString(v)
		if err != nil {
			return nil, err
		}
		block = append(block, u...)
	}
	return append(block, 0), nil
}

func (c *winConsole) Read(b []byte) (int, error)  { return c.out.Read(b) }
func (c *winConsole) Write(b []byte) (int, error) { return c.in.Write(b) }

func (c *winConsole) resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pcon == 0 {
		return nil
	}
	return windows.ResizePseudoConsole(c.pcon, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// busy looks for a program the shell started. A program with a window of its
// own counts too while it is open, though it doesn't read what is typed: the
// command then runs in another terminal, which does no harm.
func (c *winConsole) busy() bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		if p.ParentProcessID == c.pid && !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), "conhost.exe") {
			return true
		}
	}
	return false
}

func (c *winConsole) wait() int {
	if e, err := windows.WaitForSingleObject(c.proc, 2000); err != nil || e != windows.WAIT_OBJECT_0 {
		return 0
	}
	var code uint32
	_ = windows.GetExitCodeProcess(c.proc, &code)
	return int(int32(code))
}

// close shuts the console, which ends the programs in it the way closing a
// terminal window does. Programs with windows of their own, such as an editor
// the user started from here, stay open.
func (c *winConsole) close() {
	c.mu.Lock()
	pcon := c.pcon
	c.pcon = 0
	c.mu.Unlock()
	if pcon == 0 {
		return
	}
	go func() {
		// Waits until the last output is read, so it can't be done here.
		windows.ClosePseudoConsole(pcon)
		c.in.Close()
		if e, err := windows.WaitForSingleObject(c.proc, uint32((3 * time.Second).Milliseconds())); err == nil && e == uint32(windows.WAIT_TIMEOUT) {
			_ = windows.TerminateProcess(c.proc, 1)
		}
	}()
}
