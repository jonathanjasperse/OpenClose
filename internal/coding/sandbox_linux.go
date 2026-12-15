//go:build linux

package coding

// On Linux a run goes through bubblewrap, when it is installed: the whole
// system is mounted read-only except the copy and the cache folder, and the
// run gets its own process namespace, so everything it starts ends with it.

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
)

const shellName = "sh"

func shell(line string) *exec.Cmd { return exec.Command("/bin/sh", "-c", line) }

type confinement struct{}

func bwrapArgs(writable []string, dir string) []string {
	args := []string{"--die-with-parent", "--unshare-pid", "--new-session",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp"}
	for _, w := range writable {
		args = append(args, "--bind", w, w)
	}
	if dir != "" {
		args = append(args, "--chdir", dir)
	}
	return append(args, "--")
}

// confine runs cmd in bubblewrap. The network is shared with this
// computer, so web changes nothing here: programs are kept off the internet
// by their settings (see newEnv and netArgs).
func confine(cmd *exec.Cmd, writable []string, web bool) (*confinement, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, err
	}
	args := append([]string{bwrap}, bwrapArgs(writable, cmd.Dir)...)
	cmd.Args = append(append(args, cmd.Path), cmd.Args[1:]...)
	cmd.Path = bwrap
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	return &confinement{}, nil
}

func (c *confinement) started(*exec.Cmd) error { return nil }

func (c *confinement) kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

func (c *confinement) close() {}

func makeWritable(string) error { return nil }

func makeTreeWritable(string) error { return nil }

// linkDir links to a folder, which stays read-only in the sandbox.
func linkDir(target, link string) error { return os.Symlink(target, link) }

// sandboxReady says whether sandboxed runs work here. It tries one.
var sandboxReady = sync.OnceValue(func() bool {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return false
	}
	dir, err := os.MkdirTemp("", "openclose-check-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	return exec.Command(bwrap, append(bwrapArgs([]string{dir}, dir), "/bin/true")...).Run() == nil
})

// sandboxCanWrite is false: the sandbox can only write where it is told to.
func sandboxCanWrite(string) bool { return false }
