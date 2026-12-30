// Package paths resolves where OpenClose keeps user data and where the bundled
// runtime dependencies (llama.cpp, SearXNG) were installed.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

const AppName = "OpenClose"

// DataDir is the per-user folder for chats, models, files and settings.
// Override with OPENCLOSE_DATA_DIR (useful for testing).
func DataDir() string {
	if d := os.Getenv("OPENCLOSE_DATA_DIR"); d != "" {
		return ensure(d)
	}
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
		if base == "" {
			base, _ = os.UserConfigDir()
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, _ := os.UserHomeDir()
			base = filepath.Join(home, ".local", "share")
		}
	}
	return ensure(filepath.Join(base, AppName))
}

func Sub(parts ...string) string {
	return ensure(filepath.Join(append([]string{DataDir()}, parts...)...))
}

// RunsDir is where coding mode runs projects: copies of them, the browser it
// looks at them with, and the caches their tools keep between runs. It is in
// the data folder, except on Windows, where runsBase says why it can't be.
func RunsDir() string {
	if os.Getenv("OPENCLOSE_DATA_DIR") == "" {
		if dir := runsBase(); dir != "" {
			return ensure(dir)
		}
	}
	return Sub("runs")
}

// AndroidDir holds the Android tools coding mode uses, beside RunsDir because
// programs in its sandbox have to read them.
func AndroidDir() string { return filepath.Join(filepath.Dir(RunsDir()), "android") }

func ModelsDir() string { return Sub("models") }
func ChatsDir() string  { return Sub("chats") }
func FilesDir() string  { return Sub("files") }
func LogsDir() string   { return Sub("logs") }
func SearchDir() string { return Sub("search") }
func SettingsFile() string {
	return filepath.Join(DataDir(), "settings.json")
}

func ensure(p string) string {
	_ = os.MkdirAll(p, 0o755)
	return p
}

// ResourcesDir finds the folder holding bundled dependencies:
//
//	Windows installer:  <install dir>\resources
//	macOS app bundle:   OpenClose.app/Contents/Resources
//	Development:        <repo>/build/deps/<os>-<arch>
func ResourcesDir() string {
	if d := os.Getenv("OPENCLOSE_RESOURCES_DIR"); d != "" {
		return d
	}
	exe, err := os.Executable()
	if err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		dir := filepath.Dir(exe)
		candidates := []string{
			filepath.Join(dir, "resources"),
			filepath.Join(dir, "..", "Resources"),
		}
		for _, c := range candidates {
			if exists(filepath.Join(c, "llama")) || exists(filepath.Join(c, "searxng")) {
				return c
			}
		}
		// Dev builds live in build/bin; walk up to find build/deps.
		for d := dir; ; {
			c := filepath.Join(d, "build", "deps", runtime.GOOS+"-"+runtime.GOARCH)
			if exists(c) {
				return c
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	if wd, err := os.Getwd(); err == nil {
		c := filepath.Join(wd, "build", "deps", runtime.GOOS+"-"+runtime.GOARCH)
		if exists(c) {
			return c
		}
	}
	return filepath.Join(filepath.Dir(exe), "resources")
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Exists reports whether a path exists.
func Exists(p string) bool { return exists(p) }

// Within reports whether inner is outer or inside it. It compares folders as
// the system sees them, so letter case and links don't matter.
func Within(inner, outer string) bool {
	o, err := os.Stat(outer)
	if err != nil {
		return false
	}
	for d := inner; ; {
		if info, err := os.Stat(d); err == nil && os.SameFile(info, o) {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}
