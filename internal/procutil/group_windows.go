//go:build windows

package procutil

import (
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Group holds a started process and everything it starts, for helpers that
// leave their real work to a process of their own.
type Group struct{ job windows.Handle }

// NewGroup puts a started process in a group that ends with OpenClose, even if
// the app crashes. It returns nil if Windows won't have it.
func NewGroup(cmd *exec.Cmd) *Group {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err == nil {
		var p windows.Handle
		if p, err = windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
			err = windows.AssignProcessToJobObject(job, p)
			windows.CloseHandle(p)
		}
	}
	if err != nil {
		windows.CloseHandle(job)
		return nil
	}
	return &Group{job}
}

// Kill ends every process in the group.
func (g *Group) Kill() { _ = windows.TerminateJobObject(g.job, 1) }

// Wait returns once no process in the group is left. It is called once.
func (g *Group) Wait() {
	var info struct {
		UserTime, KernelTime, PeriodUserTime, PeriodKernelTime int64
		PageFaults, Total, Active, Terminated                  uint32
	}
	for {
		err := windows.QueryInformationJobObject(g.job, windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
		if err != nil || info.Active == 0 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	windows.CloseHandle(g.job)
}
