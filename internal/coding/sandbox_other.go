//go:build !windows && !darwin && !linux

package coding

// Elsewhere there is no sandbox, so commands are switched off.

import (
	"errors"
	"os"
	"os/exec"
)

const shellName = "sh"

func shell(line string) *exec.Cmd { return exec.Command("/bin/sh", "-c", line) }

type confinement struct{}

func confine(*exec.Cmd, []string, bool) (*confinement, error) { return nil, errors.New("no sandbox") }

func (c *confinement) started(*exec.Cmd) error { return nil }
func (c *confinement) kill(*exec.Cmd)          {}
func (c *confinement) close()                  {}

func makeWritable(string) error { return nil }

func makeTreeWritable(string) error { return nil }

func linkDir(target, link string) error { return os.Symlink(target, link) }

func sandboxReady() bool { return false }

// sandboxCanWrite is false: the sandbox can only write where it is told to.
func sandboxCanWrite(string) bool { return false }
