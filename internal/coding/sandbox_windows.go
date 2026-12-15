//go:build windows

package coding

// On Windows a run gets a copy of the user's rights at low integrity.
// Windows then refuses it any change to the user's files and settings, which
// have medium integrity; only the copy and the cache folder are marked low.
// It starts suspended and is put in a job object before it runs a single
// instruction, so everything it starts stays in the job: they all stop
// together, are limited in number and memory, and can't use the clipboard.

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	win "golang.org/x/sys/windows"
)

const noWindow = 0x08000000 // CREATE_NO_WINDOW

// shellName is how run_command's description names the shell.
const shellName = "cmd (the Windows Command Prompt)"

func shell(line string) *exec.Cmd {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	}
	cmd := exec.Command(comspec)
	// With /s /c, cmd runs the line exactly as written, without Go's quoting.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
	return cmd
}

type confinement struct {
	token win.Token
	job   win.Handle
}

// confine runs cmd at low integrity in a job object. Windows has no
// sandbox rule for the network, so web changes nothing here: programs are
// kept off the internet by their settings (see newEnv and netArgs).
func confine(cmd *exec.Cmd, writable []string, web bool) (*confinement, error) {
	token, err := lowToken()
	if err != nil {
		return nil, err
	}
	job, err := newJob()
	if err != nil {
		token.Close()
		return nil, err
	}
	attr := cmd.SysProcAttr
	if attr == nil {
		attr = &syscall.SysProcAttr{}
	}
	attr.Token = syscall.Token(token)
	attr.HideWindow = true
	attr.CreationFlags |= noWindow | win.CREATE_SUSPENDED
	cmd.SysProcAttr = attr
	return &confinement{token: token, job: job}, nil
}

// started puts the new process in the job, then lets it run.
func (c *confinement) started(cmd *exec.Cmd) error {
	c.token.Close()
	c.token = 0
	pid := uint32(cmd.Process.Pid)
	h, err := win.OpenProcess(win.PROCESS_SET_QUOTA|win.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer win.CloseHandle(h)
	if err := win.AssignProcessToJobObject(c.job, h); err != nil {
		return err
	}
	return resume(pid)
}

// kill stops the process and everything it started.
func (c *confinement) kill(*exec.Cmd) {
	if c.job != 0 {
		_ = win.TerminateJobObject(c.job, 1)
	}
}

func (c *confinement) close() {
	if c.job != 0 {
		win.CloseHandle(c.job) // closing the job also ends anything left in it
		c.job = 0
	}
	if c.token != 0 {
		c.token.Close()
		c.token = 0
	}
}

// lowToken is the user's own token at low integrity.
func lowToken() (win.Token, error) {
	var own win.Token
	if err := win.OpenProcessToken(win.CurrentProcess(), win.TOKEN_DUPLICATE|win.TOKEN_QUERY|win.TOKEN_ADJUST_DEFAULT|win.TOKEN_ASSIGN_PRIMARY, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	var t win.Token
	if err := win.DuplicateTokenEx(own, win.MAXIMUM_ALLOWED, nil, win.SecurityImpersonation, win.TokenPrimary, &t); err != nil {
		return 0, err
	}
	sid, err := win.CreateWellKnownSid(win.WinLowLabelSid)
	if err != nil {
		t.Close()
		return 0, err
	}
	label := win.Tokenmandatorylabel{Label: win.SIDAndAttributes{Sid: sid, Attributes: win.SE_GROUP_INTEGRITY}}
	if err := win.SetTokenInformation(t, win.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		t.Close()
		return 0, err
	}
	return t, nil
}

func newJob() (win.Handle, error) {
	job, err := win.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := win.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = win.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | win.JOB_OBJECT_LIMIT_ACTIVE_PROCESS |
		win.JOB_OBJECT_LIMIT_JOB_MEMORY | win.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	info.BasicLimitInformation.ActiveProcessLimit = 512
	info.JobMemoryLimit = 8 << 30 // Windows builds are 64-bit only
	if _, err := win.SetInformationJobObject(job, win.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		win.CloseHandle(job)
		return 0, err
	}
	ui := win.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: win.JOB_OBJECT_UILIMIT_READCLIPBOARD | win.JOB_OBJECT_UILIMIT_WRITECLIPBOARD |
		win.JOB_OBJECT_UILIMIT_SYSTEMPARAMETERS | win.JOB_OBJECT_UILIMIT_DISPLAYSETTINGS | win.JOB_OBJECT_UILIMIT_EXITWINDOWS}
	if _, err := win.SetInformationJobObject(job, win.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui))); err != nil {
		win.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// resume starts the threads of a process that was created suspended.
func resume(pid uint32) error {
	snap, err := win.CreateToolhelp32Snapshot(win.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer win.CloseHandle(snap)
	entry := win.ThreadEntry32{Size: uint32(unsafe.Sizeof(win.ThreadEntry32{}))}
	resumed := false
	for err = win.Thread32First(snap, &entry); err == nil; err = win.Thread32Next(snap, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		h, err := win.OpenThread(win.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			continue
		}
		if _, err := win.ResumeThread(h); err == nil {
			resumed = true
		}
		win.CloseHandle(h)
	}
	if !resumed {
		return errors.New("could not start the process")
	}
	return nil
}

// lowLabel marks a folder, and everything later made in it, low integrity.
var lowLabel = sync.OnceValues(func() (*win.ACL, error) {
	sd, err := win.SecurityDescriptorFromString("S:(ML;OICI;NW;;;LW)")
	if err != nil {
		return nil, err
	}
	acl, _, err := sd.SACL()
	return acl, err
})

// makeWritable lets sandboxed programs change what is in dir, and what is
// made in it later.
func makeWritable(dir string) error { return markLow(dir, true) }

// makeTreeWritable lets sandboxed programs change every folder and file in a
// finished copy, but not the links to dependency folders, which stay
// read-only.
func makeTreeWritable(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil // a link
		}
		return markLow(p, d.IsDir())
	})
}

// markLow gives a file or folder low integrity. It works on what is at the
// path itself and refuses a link, which would mark the place it leads to.
func markLow(path string, dir bool) error {
	acl, err := lowLabel()
	if err != nil {
		return err
	}
	p, err := win.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := win.CreateFile(p, win.READ_CONTROL|win.WRITE_OWNER, win.FILE_SHARE_READ|win.FILE_SHARE_WRITE|win.FILE_SHARE_DELETE, nil,
		win.OPEN_EXISTING, win.FILE_FLAG_BACKUP_SEMANTICS|win.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer win.CloseHandle(h)
	var info win.ByHandleFileInformation
	if err := win.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&win.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&win.FILE_ATTRIBUTE_DIRECTORY != 0) != dir {
		return errors.New("not a plain file or folder")
	}
	return win.SetSecurityInfo(h, win.SE_FILE_OBJECT, win.LABEL_SECURITY_INFORMATION, nil, nil, nil, acl)
}

// sandboxCanWrite says whether sandboxed programs could change dir: it is
// marked low integrity, as everything in AppData\LocalLow is, or its mark
// lets lower levels write. Dependency folders like that are not linked into
// a copy, since a run could change them through the link.
func sandboxCanWrite(dir string) bool {
	sd, err := win.GetNamedSecurityInfo(dir, win.SE_FILE_OBJECT, win.LABEL_SECURITY_INFORMATION)
	if err != nil {
		return true // when unsure, don't link
	}
	acl, _, err := sd.SACL()
	if errors.Is(err, win.ERROR_OBJECT_NOT_FOUND) || (err == nil && acl == nil) {
		return false // no mark: medium integrity, which low can't write to
	}
	if err != nil {
		return true
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *win.ACCESS_ALLOWED_ACE
		if win.GetAce(acl, i, &ace) != nil {
			return true
		}
		if ace.Header.AceType != 0x11 { // SYSTEM_MANDATORY_LABEL_ACE_TYPE
			continue
		}
		sid := (*win.SID)(unsafe.Pointer(&ace.SidStart))
		level := sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1)
		return level <= 0x1000 || ace.Mask&0x1 == 0 // low or below, or no SYSTEM_MANDATORY_LABEL_NO_WRITE_UP
	}
	return false
}

// linkDir makes link a junction to the folder target. Junctions need no
// special rights, unlike links. The sandbox can read through it, but the
// folder it leads to keeps its medium integrity, so it can't change it.
func linkDir(target, link string) error {
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.Mkdir(link, 0o700); err != nil {
		return err
	}
	p, err := win.UTF16PtrFromString(link)
	if err != nil {
		os.Remove(link)
		return err
	}
	h, err := win.CreateFile(p, win.GENERIC_WRITE, 0, nil, win.OPEN_EXISTING, win.FILE_FLAG_OPEN_REPARSE_POINT|win.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		os.Remove(link)
		return err
	}
	// A mount point's reparse data: the target as \??\C:\... and as shown.
	sub, shown := utf16.Encode([]rune(`\??\`+target)), utf16.Encode([]rune(target))
	names := append(append(append(sub, 0), shown...), 0)
	size := 8 + 2*len(names)
	buf := make([]byte, 8+size)
	le := binary.LittleEndian
	le.PutUint32(buf[0:], 0xA0000003) // IO_REPARSE_TAG_MOUNT_POINT
	le.PutUint16(buf[4:], uint16(size))
	le.PutUint16(buf[8:], 0)
	le.PutUint16(buf[10:], uint16(2*len(sub)))
	le.PutUint16(buf[12:], uint16(2*(len(sub)+1)))
	le.PutUint16(buf[14:], uint16(2*len(shown)))
	for i, c := range names {
		le.PutUint16(buf[16+2*i:], c)
	}
	var n uint32
	err = win.DeviceIoControl(h, 0x000900A4 /* FSCTL_SET_REPARSE_POINT */, &buf[0], uint32(len(buf)), nil, 0, &n, nil)
	win.CloseHandle(h)
	if err != nil {
		os.Remove(link)
		return err
	}
	return nil
}

// sandboxReady says whether sandboxed runs work here. It tries one.
var sandboxReady = sync.OnceValue(func() bool {
	dir, err := os.MkdirTemp("", "openclose-check-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	cmd := shell("exit 0")
	cmd.Dir = dir
	conf, err := confine(cmd, nil, false)
	if err != nil {
		return false
	}
	defer conf.close()
	if cmd.Start() != nil {
		return false
	}
	if conf.started(cmd) != nil {
		conf.kill(cmd)
		_ = cmd.Wait()
		return false
	}
	return cmd.Wait() == nil
})
