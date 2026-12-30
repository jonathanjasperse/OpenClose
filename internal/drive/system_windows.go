//go:build windows

package drive

import (
	"io/fs"
	"syscall"

	"golang.org/x/sys/windows"
)

func setHidden(dir string) {
	if p, err := windows.UTF16PtrFromString(dir); err == nil {
		_ = windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_DIRECTORY)
	}
}

// space is how much room the disk has, for this user.
func space(dir string) (free, total uint64) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0
	}
	var all uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &all) != nil {
		return 0, 0
	}
	return free, total
}

func created(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return st.CreationTime.Nanoseconds() / 1e6
	}
	return 0
}

func busy(e syscall.Errno) bool {
	return e == windows.ERROR_SHARING_VIOLATION || e == windows.ERROR_LOCK_VIOLATION
}

func full(e syscall.Errno) bool {
	return e == windows.ERROR_DISK_FULL || e == windows.ERROR_HANDLE_DISK_FULL
}
