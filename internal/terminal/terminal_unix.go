//go:build !windows

package terminal

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type unixConsole struct {
	*os.File
	cmd  *exec.Cmd
	done chan struct{}
	code int
	once sync.Once
}

// shell is the one the user chose for their account.
func shell() string {
	for _, sh := range []string{os.Getenv("SHELL"), "/bin/zsh", "/bin/bash"} {
		if sh != "" {
			if _, err := os.Stat(sh); err == nil {
				return sh
			}
		}
	}
	return "/bin/sh"
}

func start(sh, dir string, cols, rows int) (console, error) {
	// A login shell, since an app opened from the Dock doesn't have the
	// user's own PATH.
	cmd := exec.Command(sh, "-l")
	cmd.Dir = dir
	cmd.Env = environment("TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	c := &unixConsole{File: f, cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		c.code = cmd.ProcessState.ExitCode()
		close(c.done)
	}()
	return c, nil
}

func (c *unixConsole) resize(cols, rows int) error {
	return pty.Setsize(c.File, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// busy says whether the programs in front in the terminal are other than the
// shell, which leads a group of its own.
func (c *unixConsole) busy() bool {
	front, err := 0, error(nil)
	raw, rawErr := c.File.SyscallConn()
	if rawErr != nil {
		return true
	}
	if raw.Control(func(fd uintptr) { front, err = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) }) != nil || err != nil {
		return true
	}
	return front != c.cmd.Process.Pid
}

func (c *unixConsole) wait() int {
	select {
	case <-c.done:
		return c.code
	case <-time.After(2 * time.Second): // it let go of the terminal but runs on
		return 0
	}
}

func (c *unixConsole) close() {
	c.once.Do(func() {
		// The shell leads its own session, so this reaches what it runs too.
		// Closing the terminal hangs up on the rest.
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGHUP)
		_ = c.File.Close()
		go func() {
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
				_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
			}
		}()
	})
}
