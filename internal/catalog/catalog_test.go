package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

// A model published in several parts is only installed once every part is on
// disk, and llama-server is given the first shard.
func TestSplitModelNeedsEveryShard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENCLOSE_DATA_DIR", dir)

	m := Model{ID: "split-test", Files: []File{
		{Role: "model", Repo: "some/repo", Path: "m-00001-of-00002.gguf", Size: 4},
		{Role: "model", Repo: "some/repo", Path: "m-00002-of-00002.gguf", Size: 6},
		{Role: "vision", Repo: "some/repo", Path: "mmproj.gguf", Size: 2},
	}}

	if m.Installed() {
		t.Fatal("reported installed before anything was written")
	}
	if err := os.MkdirAll(m.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, m.Dir(), "m-00001-of-00002.gguf", "GGUF")
	if m.Installed() {
		t.Fatal("reported installed with only the first shard")
	}
	writeFile(t, m.Dir(), "m-00002-of-00002.gguf", "GGUFxx")
	if !m.Installed() {
		t.Fatal("not installed even though both shards are complete")
	}

	if got := filepath.Base(m.LocalPath("model")); got != "m-00001-of-00002.gguf" {
		t.Fatalf("LocalPath(model) = %q, want the first shard", got)
	}
	if got := m.ModelSize(); got != 10 {
		t.Fatalf("ModelSize() = %d, want 10", got)
	}
	if got := m.TotalSize(); got != 12 {
		t.Fatalf("TotalSize() = %d, want 12", got)
	}
	if got := filepath.Base(m.PathOf(m.Files[2])); got != "mmproj.gguf" {
		t.Fatalf("PathOf(vision) = %q", got)
	}
}

// The published Qwen 4 files must be the ones we expect, so a version bump
// cannot silently point at a missing file.
func TestPowerAssistantIsQwenFour(t *testing.T) {
	m, ok := Get("qwen4-35b-a3b")
	if !ok {
		t.Fatal("Power Assistant (Qwen 4) is missing from the catalog")
	}
	if m.RealName != "Qwen 4 35B" || len(m.FilesWithRole("model")) != 3 {
		t.Fatalf("unexpected model: %+v", m)
	}
	for _, f := range m.Files {
		if f.Repo != "ggml-org/Qwen4-35B-A3B-GGUF" {
			t.Errorf("%s comes from %q", f.Path, f.Repo)
		}
	}
}
