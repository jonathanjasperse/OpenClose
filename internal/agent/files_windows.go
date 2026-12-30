//go:build windows

package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const videoFolder = "Videos"

// systemFolders are the ones Windows and programs use at the top of a drive.
var systemFolders = map[string]bool{
	"windows": true, "program files": true, "program files (x86)": true, "programdata": true, "system volume information": true,
	"recovery": true, "perflogs": true, "msocache": true, "windows.old": true, "windowsapps": true, "config.msi": true,
}

func fold(p string) string { return strings.ToLower(p) }

func hidden(info fs.FileInfo) bool {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}

// knownFolder is where Windows says a folder is, as it may be in OneDrive or
// on another disk.
func knownFolder(name string) string {
	id := map[string]*windows.KNOWNFOLDERID{
		"downloads": windows.FOLDERID_Downloads, "desktop": windows.FOLDERID_Desktop, "documents": windows.FOLDERID_Documents,
		"pictures": windows.FOLDERID_Pictures, "music": windows.FOLDERID_Music, "videos": windows.FOLDERID_Videos,
	}[name]
	if id == nil {
		return ""
	}
	dir, err := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY)
	if err != nil {
		return ""
	}
	return dir
}

// otherDrives are this computer's own disks and what is plugged into it, but
// no network drives, which may be slow or someone else's.
func otherDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []string
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		if t := windows.GetDriveType(p); t != windows.DRIVE_FIXED && t != windows.DRIVE_REMOVABLE {
			continue
		}
		if _, err := os.Stat(root); err == nil {
			out = append(out, filepath.Clean(root))
		}
	}
	return out
}
