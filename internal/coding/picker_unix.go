//go:build !windows

package coding

import (
	"os"
	"path/filepath"
)

func redirected(os.FileInfo) bool { return false }
func localRoot(path string) bool  { return path == string(filepath.Separator) }
func drives() []string            { return []string{string(filepath.Separator)} }
