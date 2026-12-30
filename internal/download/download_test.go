package download

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A file that the rest is useful without doesn't spoil a download, but one
// that isn't what was expected is never kept.
func TestExtraFilesAndChecksums(t *testing.T) {
	model := append([]byte("GGUF"), make([]byte, 60)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(model) }))
	defer srv.Close()
	dir := t.TempDir()
	sum := sha256.Sum256(model)
	at := func(name string) string { return filepath.Join(dir, name) }
	get := func(items ...Item) error {
		done := make(chan error, 1)
		if err := NewManager().Start("m", items, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
		return <-done
	}

	good := Item{URL: srv.URL, Dest: at("model"), Size: 64}
	wrong := Item{URL: srv.URL, Dest: at("engine"), Size: 64, SHA256: "00"}
	if err := get(good, wrong); err == nil {
		t.Error("a file with another checksum was accepted")
	}
	wrong.Extra = true
	if err := get(good, wrong); err != nil {
		t.Error("an extra file spoiled the download:", err)
	}
	for _, name := range []string{"engine", "engine.part"} {
		if _, err := os.Stat(at(name)); err == nil {
			t.Error("kept the wrong file", name)
		}
	}
	right := Item{URL: srv.URL, Dest: at("right"), Size: 64, SHA256: hex.EncodeToString(sum[:])}
	if err := get(right); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(at("right")); err != nil {
		t.Error(err)
	}
}
