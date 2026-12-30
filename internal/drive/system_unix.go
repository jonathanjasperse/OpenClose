//go:build !windows

package drive

import (
	"io/fs"
	"syscall"

	"golang.org/x/sys/unix"
)

func setHidden(string) {} // the dot in its name is enough

func space(dir string) (free, total uint64) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize)
}

func created(fs.FileInfo) int64 { return 0 }

func busy(e syscall.Errno) bool { return e == syscall.EBUSY || e == syscall.ETXTBSY }

func full(e syscall.Errno) bool { return e == syscall.ENOSPC || e == syscall.EDQUOT }
