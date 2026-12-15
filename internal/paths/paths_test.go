package paths

import (
	"path/filepath"
	"runtime"
	"testing"
)

// A user's data goes in an OpenClose folder in the system's place for app
// data, made when it isn't there yet.
func TestDataFolder(t *testing.T) {
	base := t.TempDir()
	t.Setenv("OPENCLOSE_DATA_DIR", "")
	t.Setenv("LOCALAPPDATA", base)
	t.Setenv("XDG_DATA_HOME", base)
	t.Setenv("HOME", base)
	want := filepath.Join(base, "OpenClose")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(base, "Library", "Application Support", "OpenClose")
	}
	if got := DataDir(); got != want || !exists(got) {
		t.Fatalf("data folder is %q, want %q made", got, want)
	}
}
