package coding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Search looks inside the project's text files, ignoring case, and skips
// what the editor doesn't show: secrets, dependency folders, links and
// files that aren't text.
func TestEditorSearchFindsTextInFiles(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	write(t, filepath.Join(dir, "src", "app.tsx"), "const title = \"Hello World\";\nconst other = 1;\n  hello world again\n")
	write(t, filepath.Join(dir, "README.md"), "Nothing here\n")
	write(t, filepath.Join(dir, "notes.txt"), "say HELLO WORLD\n")
	write(t, filepath.Join(dir, "binary.bin"), "Hello World\x00\x01")
	write(t, filepath.Join(dir, ".env"), "HELLO WORLD=1\n")
	write(t, filepath.Join(dir, ".git", "config"), "HELLO WORLD\n")
	write(t, filepath.Join(dir, "node_modules", "pkg", "index.js"), "HELLO WORLD\n")
	write(t, filepath.Join(dir, ".openclose-temp"), "HELLO WORLD\n")
	write(t, filepath.Join(dir, "env", "pyvenv.cfg"), "HELLO WORLD\n")

	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "HELLO WORLD\n")
	linked := os.Symlink(outside, filepath.Join(dir, "elsewhere")) == nil
	f := link(t, dir)

	got, err := SearchProject(f.ID, "hello world")
	if err != nil {
		t.Fatal(err)
	}
	if got.More {
		t.Fatal("the search says there is more")
	}
	type hit struct {
		path, text string
		line, col  int
	}
	var want []hit
	want = append(want,
		hit{"notes.txt", "say HELLO WORLD", 1, 5},
		hit{"src/app.tsx", `const title = "Hello World";`, 1, 16},
		hit{"src/app.tsx", "hello world again", 3, 3},
	)
	if len(got.Hits) != len(want) {
		t.Fatalf("got %d hits: %+v\nwant %d: %+v", len(got.Hits), got.Hits, len(want), want)
	}
	for i, w := range want {
		h := got.Hits[i]
		if h.Path != w.path || h.Line != w.line || h.Column != w.col || h.Text != w.text {
			t.Errorf("hit %d = %+v, want %+v", i, h, w)
		}
	}

	// Nothing to ask gives nothing to show, and a missing project is an error.
	if empty, err := SearchProject(f.ID, "   "); err != nil || len(empty.Hits) != 0 {
		t.Errorf("empty search = %+v, %v", empty, err)
	}
	if _, err := SearchProject("not-a-project", "hello"); err == nil {
		t.Error("search in a project that doesn't exist worked")
	}
	if linked {
		for _, h := range got.Hits {
			if strings.Contains(h.Path, "elsewhere") {
				t.Fatalf("a file was searched through a link: %+v", h)
			}
		}
	}
}

// A search stops after the set number of matching lines and says there is more.
func TestEditorSearchStopsAtTheLimit(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < maxSearchHits+10; i++ {
		b.WriteString("match\n")
	}
	write(t, filepath.Join(dir, "many.txt"), b.String())
	f := link(t, dir)

	got, err := SearchProject(f.ID, "match")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hits) != maxSearchHits || !got.More {
		t.Fatalf("got %d hits, more %v; want %d and more", len(got.Hits), got.More, maxSearchHits)
	}
	if got.Hits[len(got.Hits)-1].Line != maxSearchHits {
		t.Errorf("last hit line = %d, want %d", got.Hits[len(got.Hits)-1].Line, maxSearchHits)
	}
}
