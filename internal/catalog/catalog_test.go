package catalog

import (
	"os"
	"path/filepath"
	"strings"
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

// Qwen 4 35B A3B is Unsloth's Q4_K_M, which has its MTP layer inside, and it is
// downloaded from a fixed version, so new files under the same names can't
// break the download.
func TestCodingPickIsQwenFour(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	m, ok := Get(CodingPick)
	if !ok {
		t.Fatal("Qwen 4 35B A3B is missing from the catalog")
	}
	if m.RealName != "Qwen 4 35B A3B" || len(m.FilesWithRole("model")) != 2 || m.File("vision") == nil {
		t.Fatalf("unexpected model: %+v", m)
	}
	for _, f := range m.Files {
		if f.Repo != "unsloth/Qwen4-35B-A3B-GGUF" || strings.Contains(f.URL(), "/main/") {
			t.Errorf("%s comes from %q", f.Path, f.URL())
		}
		if f.Role == "model" && !strings.Contains(f.Path, "UD-Q4_K_M") {
			t.Errorf("%s isn't the Q4_K_M", f.Path)
		}
	}
}

// Whoever downloaded a model before its files changed keeps what they have.
// Once the new files are there too, those are used.
func TestOlderFilesStayInUse(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	was := All
	defer func() { All = was }()
	All = []Model{{ID: "changed", Files: []File{{Role: "model", Path: "new/m-UD-Q4_K_M.gguf", Size: 9}},
		older: []File{{Role: "model", Path: "m-Q4_K_M.gguf", Size: 6}, {Role: "draft", Path: "mtp-m.gguf", Size: 4}}}}
	m, _ := Get("changed")
	if m.Installed() || m.TotalSize() != 9 {
		t.Fatalf("nothing is installed, so the new files are offered: %+v", m.Files)
	}
	if err := os.MkdirAll(m.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := writeFile(t, m.Dir(), "m-Q4_K_M.gguf", "GGUFxx")
	if m, _ = Get("changed"); !m.Installed() || m.LocalPath("model") != old || m.File("draft") == nil {
		t.Fatalf("the older files were not used: %+v", m.Files)
	}
	if best, ok := BestInstalled(); !ok || best.LocalPath("model") != old {
		t.Fatalf("BestInstalled = %+v, %v", best.Files, ok)
	}
	next := writeFile(t, m.Dir(), "m-UD-Q4_K_M.gguf", "GGUFxxxxx")
	if m, _ = Get("changed"); m.LocalPath("model") != next || m.File("draft") != nil {
		t.Fatalf("the new files were not used: %+v", m.Files)
	}
}

// A model with special terms has to say so, and every download has a home.
func TestCatalogEntriesAreComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range All {
		if seen[m.ID] || m.Title == "" || m.Description == "" || m.ActiveFrac <= 0 || m.OnDisk >= m.ModelSize() {
			t.Errorf("%s is incomplete", m.ID)
		}
		seen[m.ID] = true
		if m.License != apache && m.Terms == "" {
			t.Errorf("%s: the terms of %q are not explained", m.ID, m.License)
		}
		names := map[string]bool{}
		for _, f := range m.Files {
			if name := filepath.Base(m.PathOf(f)); f.Size <= 0 || names[name] {
				t.Errorf("%s: %s has no size, or two files share its name", m.ID, name)
			} else {
				names[name] = true
			}
		}
		for _, f := range m.older {
			if names[filepath.Base(m.PathOf(f))] {
				t.Errorf("%s: %s is both an older and a new file", m.ID, f.Path)
			}
		}
	}
}
