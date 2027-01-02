package coding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A command's result says what it left in its copy of the project.
func TestLeftBehind(t *testing.T) {
	project, work := t.TempDir(), t.TempDir()
	write := func(dir, name, text string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{project, work} {
		write(dir, "package.json", "{}")
		write(dir, "src/main.js", "let a")
	}
	before := stamps(work)
	if got := leftBehind(work, project, before); got != "" {
		t.Fatalf("nothing happened: %q", got)
	}

	// A file written again unchanged, and tools' own folders, say nothing.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(work, "package.json"), later, later); err != nil {
		t.Fatal(err)
	}
	write(work, "node_modules/x/index.js", "x")
	write(work, "__pycache__/a.pyc", "x")
	if got := leftBehind(work, project, before); got != "" {
		t.Fatalf("noise: %q", got)
	}

	write(work, "src/main.js", "let b = 2")
	write(work, "dist/index.html", "<p>")
	write(work, "dist-electron/builder.yml", "x")
	write(work, "dist-electron/win-unpacked/App.exe", strings.Repeat("x", 3<<20))
	write(work, "dist-electron/App.exe", strings.Repeat("x", 2<<20))
	got := leftBehind(work, project, before)
	for _, want := range []string{
		"[In your copy of the project, this made dist-electron/App.exe (2 MB) and 2 more in dist-electron/; dist/index.html.",
		"It also changed src/main.js.",
		"Your next commands and the file tools find it there.",
		"save them with save_to_project",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
