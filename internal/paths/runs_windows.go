//go:build windows

package paths

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// runsBase is a hidden .openclose folder in the user's home. Coding mode runs
// projects at low integrity on Windows, and some tools, such as the esbuild
// in Vite, look in every folder above the one they work in. Programs at low
// integrity may be refused AppData, so the usual data folder won't do.
func runsBase() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	dir := filepath.Join(home, ".openclose")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	if p, err := windows.UTF16PtrFromString(dir); err == nil {
		if attrs, err := windows.GetFileAttributes(p); err == nil && attrs&windows.FILE_ATTRIBUTE_HIDDEN == 0 {
			_ = windows.SetFileAttributes(p, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
		}
	}
	return filepath.Join(dir, "runs")
}
