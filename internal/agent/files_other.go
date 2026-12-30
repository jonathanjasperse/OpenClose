//go:build !windows

package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var videoFolder = func() string {
	if runtime.GOOS == "darwin" {
		return "Movies"
	}
	return "Videos"
}()

// systemFolders are programs' own: Library in a Mac's home folder, and what is
// at the top of a disk that has a system on it.
var systemFolders = map[string]bool{"library": true, "system": true, "applications": true, "private": true, "usr": true, "bin": true, "sbin": true, "etc": true, "var": true, "lost+found": true}

func fold(p string) string {
	if runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

func hidden(fs.FileInfo) bool { return false } // names that begin with a dot are left out by name

func knownFolder(string) string { return "" }

// otherDrives are the disks that are plugged in.
func otherDrives() []string {
	tops := []string{"/Volumes"}
	if runtime.GOOS != "darwin" {
		tops = []string{filepath.Join("/media", os.Getenv("USER")), filepath.Join("/run/media", os.Getenv("USER")), "/mnt"}
	}
	var out []string
	for _, top := range tops {
		items, _ := os.ReadDir(top)
		for _, e := range items {
			if e.IsDir() { // the Mac's own disk is a link here, so it is passed by
				out = append(out, filepath.Join(top, e.Name()))
			}
		}
	}
	return out
}
