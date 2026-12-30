//go:build !windows

package procutil

import (
	"os/exec"
	"syscall"
	"time"
)

// Group holds a started process and everything it starts, for helpers that
// leave their real work to a process of their own.
type Group struct{ id int }

// NewGroup is the process group that Prepare gave a started process.
func NewGroup(cmd *exec.Cmd) *Group { return &Group{cmd.Process.Pid} }

// Kill ends every process in the group.
func (g *Group) Kill() { _ = syscall.Kill(-g.id, syscall.SIGKILL) }

// Wait returns once no process in the group is left.
func (g *Group) Wait() {
	for syscall.Kill(-g.id, 0) == nil {
		time.Sleep(250 * time.Millisecond)
	}
}
