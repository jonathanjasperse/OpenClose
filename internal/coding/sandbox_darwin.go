//go:build darwin

package coding

// On macOS a run is wrapped in a sandbox profile that refuses it any change
// outside the copy and the cache folder, and any connection that leaves
// this computer. Its processes share one process group, so they all stop
// together.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const shellName = "sh"

func shell(line string) *exec.Cmd { return exec.Command("/bin/sh", "-c", line) }

type confinement struct{}

const sandboxExec = "/usr/bin/sandbox-exec"

// profile is the sandbox profile for a run that may change writable. With
// web it may also open web connections anywhere; the browser, the only one
// that asks, keeps itself to libraryHosts.
func profile(writable []string, web bool) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n(allow file-write*\n")
	for _, w := range writable {
		// The sandbox compares real paths: /var is really /private/var.
		if real, err := filepath.EvalSymlinks(w); err == nil {
			w = real
		}
		fmt.Fprintf(&b, "  (subpath %q)\n", w)
	}
	b.WriteString(`  (literal "/dev/null") (literal "/dev/zero") (literal "/dev/random") (literal "/dev/urandom")
  (literal "/dev/dtracehelper") (literal "/dev/tty") (regex #"^/dev/fd/[0-9]+$") (regex #"^/dev/ttys[0-9]+$"))
(deny network-outbound)
(allow network-outbound (remote ip "localhost:*") (literal "/private/var/run/mDNSResponder"))
`)
	if web {
		b.WriteString(`(allow network-outbound (remote tcp "*:443") (remote tcp "*:80"))
`)
	}
	return b.String()
}

func confine(cmd *exec.Cmd, writable []string, web bool) (*confinement, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	// If this macOS refuses the web rule, the browser stays on this computer.
	web = web && webReady()
	cmd.Args = append([]string{sandboxExec, "-p", profile(writable, web), cmd.Path}, cmd.Args[1:]...)
	cmd.Path = sandboxExec
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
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

// linkDir links to a folder. The sandbox checks the real path, so the
// folder it leads to stays read-only.
func linkDir(target, link string) error { return os.Symlink(target, link) }

// sandboxReady says whether sandboxed runs work here. It tries one.
var sandboxReady = sync.OnceValue(func() bool {
	if _, err := os.Stat(sandboxExec); err != nil {
		return false
	}
	dir, err := os.MkdirTemp("", "openclose-check-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	return exec.Command(sandboxExec, "-p", profile([]string{dir}, false), "/usr/bin/true").Run() == nil
})

// webReady says whether this macOS accepts the profile that allows web
// connections. It tries one.
var webReady = sync.OnceValue(func() bool {
	dir, err := os.MkdirTemp("", "openclose-check-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	return exec.Command(sandboxExec, "-p", profile([]string{dir}, true), "/usr/bin/true").Run() == nil
})

// sandboxCanWrite is false: the sandbox can only write where it is told to.
func sandboxCanWrite(string) bool { return false }
