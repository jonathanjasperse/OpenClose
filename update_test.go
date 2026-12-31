package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"openclose/internal/update"
)

// What the page is told about a newer version, and that a damaged installer is
// never started.
func TestUpdate(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("OPENCLOSE_RESOURCES_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	if u := a.Update(); u != (UpdateInfo{}) {
		t.Errorf("nothing was found yet: %+v", u)
	}
	if a.DownloadUpdate() == nil || a.InstallUpdate() == nil {
		t.Error("there is nothing to download or install")
	}

	sum := sha256.Sum256([]byte("installer"))
	r := &update.Release{Version: "99.0.0", Name: "setup.exe", Size: 9, SHA256: hex.EncodeToString(sum[:])}
	a.updates.found = r
	if u := a.Update(); u.State != "available" || u.Version != "99.0.0" || u.Size != 9 {
		t.Errorf("a newer version: %+v", u)
	}

	file := r.Path(updatesDir())
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("something"), 0o644); err != nil {
		t.Fatal(err)
	}
	if u := a.Update(); u.State != "ready" {
		t.Errorf("a downloaded one: %+v", u)
	}
	if a.InstallUpdate() == nil {
		t.Error("a damaged installer was started")
	}
	if u := a.Update(); u.State != "available" {
		t.Errorf("a damaged one can be downloaded again: %+v", u)
	}
}
