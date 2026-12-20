//go:build windows

package coding

import (
	"os"
	"path/filepath"
	"syscall"

	win "golang.org/x/sys/windows"
)

func redirected(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || st.FileAttributes&win.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func localRoot(path string) bool {
	p, err := win.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	switch win.GetDriveType(p) {
	case win.DRIVE_REMOVABLE, win.DRIVE_FIXED, win.DRIVE_RAMDISK:
		return true
	}
	return false
}

func drives() []string {
	var list []string
	for letter := 'A'; letter <= 'Z'; letter++ {
		root := string(letter) + ":" + string(filepath.Separator)
		if localRoot(root) {
			list = append(list, root)
		}
	}
	return list
}
