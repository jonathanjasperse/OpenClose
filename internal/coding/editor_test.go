package coding

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The editor lists what the AI may see, and nothing else: no version
// history, secrets, dependency folders or links.
func TestEditorListsWhatTheAISees(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"src/app.tsx", "README.md", ".env", ".git/config", "node_modules/x/index.js", "env/pyvenv.cfg", "keys/server.pem"} {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), "x")
	}
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "x")
	linked := os.Symlink(outside, filepath.Join(dir, "elsewhere")) == nil
	f := link(t, dir)

	tree, err := ListTree(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range tree.Items {
		got = append(got, it.Path)
		if it.Dir != (it.Path == "src" || it.Path == "keys") {
			t.Errorf("%s: dir is %v", it.Path, it.Dir)
		}
	}
	want := []string{"README.md", "keys", "src", "src/app.tsx"}
	if !slices.Equal(got, want) {
		t.Fatalf("listed %v, want %v", got, want)
	}
	if tree.More {
		t.Fatal("the list says there is more")
	}
	if linked {
		if _, err := ReadFile(f.ID, "elsewhere/secret.txt"); err == nil {
			t.Fatal("a file was read through a link out of the project")
		}
	}
}

// Only paths inside the project open, and never one the list leaves out.
// What is changed on the phone can be undone, and a save never lands on top
// of what someone else wrote meanwhile.
func TestSavesFromThePhone(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	write(t, file, "one\r\ntwo\r\n")
	write(t, filepath.Join(dir, ".env"), "KEY=1\n")
	f := link(t, dir)
	v, err := ReadFile(f.ID, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	first, err := SaveFromPhone(f.ID, "a.txt", "one\n2\n", v.Version, false)
	if err != nil || first.Changed {
		t.Fatal(first, err)
	}
	second, err := SaveFromPhone(f.ID, "a.txt", "1\n2\n", first.Version, false)
	if err != nil || second.Changed {
		t.Fatal(second, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "1\r\n2\r\n" {
		t.Fatalf("saved %q", b)
	}
	// With the version from before, nothing is written.
	if s, err := SaveFromPhone(f.ID, "a.txt", "lost", v.Version, false); err != nil || !s.Changed {
		t.Fatal(s, err)
	}
	if _, err := SaveFromPhone(f.ID, ".env", "x", "", true); err == nil {
		t.Error("a hidden file was saved")
	}
	h := History()
	if len(h) != 1 || h[0].Chat != PhoneChat || len(h[0].Files) != 1 || h[0].Files[0].Path != filepath.Base(dir)+"/a.txt" {
		t.Fatalf("the history holds %+v", h)
	}
	if o, err := Undo(h[0].ID, false, false); err != nil || !o.Done || len(o.Kept) != 0 {
		t.Fatal(o, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "one\r\ntwo\r\n" {
		t.Fatalf("undone to %q", b)
	}
	// After an undo, a new save is an entry of its own.
	if _, err := SaveFromPhone(f.ID, "a.txt", "new\n", v.Version, false); err != nil {
		t.Fatal(err)
	}
	if h := History(); len(h) != 2 {
		t.Errorf("%d entries", len(h))
	}
}

func TestEditorRefusesPathsOutsideTheList(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "hello\n")
	write(t, filepath.Join(dir, ".env"), "KEY=1\n")
	write(t, filepath.Join(filepath.Dir(dir), "beside.txt"), "x")
	f := link(t, dir)

	for _, p := range []string{"", ".", "../beside.txt", "/a.txt", ".env", ".git/config", "sub/../../beside.txt", "a.txt\x00"} {
		if _, err := ReadFile(f.ID, p); err == nil {
			t.Errorf("%q opened", p)
		}
		if _, err := SaveFile(f.ID, p, "x", "", true); err == nil {
			t.Errorf("%q saved", p)
		}
		if _, err := Locate(f.ID, p); err == nil {
			t.Errorf("%q located", p)
		}
	}
	if runtime.GOOS == "windows" {
		if _, err := ReadFile(f.ID, `..\beside.txt`); err == nil {
			t.Error(`..\beside.txt opened`)
		}
	}
	if _, err := ReadFile("not-a-project", "a.txt"); err == nil {
		t.Error("a file opened in a project that doesn't exist")
	}
	if where, err := Locate(f.ID, "a.txt"); err != nil || where != filepath.Join(dir, "a.txt") {
		t.Errorf("located a.txt at %q, %v", where, err)
	}
}

// Text comes with \n line ends whatever the file uses, and saving puts the
// file's own line ends and byte order mark back.
func TestEditorKeepsLineEnds(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "win.txt")
	write(t, path, "\xEF\xBB\xBFone\r\ntwo\r\n")
	f := link(t, dir)

	v, err := ReadFile(f.ID, "win.txt")
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != "text" || v.Text != "one\ntwo\n" || v.Version == "" {
		t.Fatalf("read %+v", v)
	}
	if got := FileVersion(f.ID, "win.txt"); got != v.Version {
		t.Fatalf("the version is %q now, %q when read", got, v.Version)
	}
	saved, err := SaveFile(f.ID, "win.txt", "one\ntwo\nthree\n", v.Version, false)
	if err != nil || saved.Changed {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "\xEF\xBB\xBFone\r\ntwo\r\nthree\r\n" {
		t.Fatalf("the file holds %q", data)
	}
	if got := FileVersion(f.ID, "win.txt"); got != saved.Version {
		t.Fatalf("the version is %q, the save said %q", got, saved.Version)
	}
}

// A file that changed on disk since the editor loaded it, as when the AI
// edits it, is not overwritten unless the user says so.
func TestEditorDoesNotOverwriteOtherChanges(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	write(t, path, "package main\n")
	f := link(t, dir)

	v, err := ReadFile(f.ID, "main.go")
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "package main // the AI's change\n")
	if FileVersion(f.ID, "main.go") == v.Version {
		t.Fatal("the version didn't change with the file")
	}
	saved, err := SaveFile(f.ID, "main.go", "package main // mine\n", v.Version, false)
	if err != nil || !saved.Changed {
		t.Fatalf("saved %+v, %v; want it refused as changed", saved, err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "the AI's change") {
		t.Fatalf("the other change was overwritten: %q", data)
	}
	if saved, err = SaveFile(f.ID, "main.go", "package main // mine\n", v.Version, true); err != nil || saved.Changed {
		t.Fatalf("forced save gave %+v, %v", saved, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "package main // mine\n" {
		t.Fatalf("the file holds %q", data)
	}

	// A file deleted meanwhile is put back only when the user says so.
	os.Remove(path)
	if saved, err = SaveFile(f.ID, "main.go", "package main\n", saved.Version, false); err != nil || !saved.Changed {
		t.Fatalf("saving a deleted file gave %+v, %v", saved, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a deleted file came back without asking")
	}
	if _, err = SaveFile(f.ID, "main.go", "package main\n", saved.Version, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the file was not put back")
	}
}

// Pictures come as data URLs; other files that aren't text are not shown.
func TestEditorFileKinds(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	png, _ := sampleFile("sample.png")
	write(t, filepath.Join(dir, "p.png"), string(png))
	write(t, filepath.Join(dir, "b.bin"), "\x00\x01\x02")
	write(t, filepath.Join(dir, "latin1.txt"), "caf\xe9")
	write(t, filepath.Join(dir, "big.txt"), strings.Repeat("a", maxEditable+1))
	f := link(t, dir)

	for name, kind := range map[string]string{"p.png": "picture", "b.bin": "binary", "latin1.txt": "binary", "big.txt": "large"} {
		v, err := ReadFile(f.ID, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.Kind != kind {
			t.Errorf("%s is %s, want %s", name, v.Kind, kind)
		}
		if (v.Text != "") || (kind == "picture") != strings.HasPrefix(v.Picture, "data:image/png;base64,") {
			t.Errorf("%s: text %d bytes, picture %.30q", name, len(v.Text), v.Picture)
		}
	}
	if _, err := ReadFile(f.ID, "missing.txt"); err == nil {
		t.Error("a missing file opened")
	}
}

// New files and folders land inside the project, with any folders on the
// way, and never replace or reach anything they shouldn't.
func TestEditorCreates(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	write(t, filepath.Join(dir, "README.md"), "keep me")
	write(t, filepath.Join(dir, "env", "pyvenv.cfg"), "x")
	f := link(t, dir)

	got, err := Create(f.ID, ` src\ components /Button.tsx `, false)
	if err != nil || got != "src/components/Button.tsx" {
		t.Fatalf("Create file = %q, %v", got, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "src", "components", "Button.tsx")); err != nil || len(data) != 0 {
		t.Fatalf("the new file is %q, %v", data, err)
	}
	if got, err := Create(f.ID, "docs/notes", true); err != nil || got != "docs/notes" {
		t.Fatalf("Create folder = %q, %v", got, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "docs", "notes")); err != nil || !info.IsDir() {
		t.Fatalf("the new folder: %v", err)
	}

	for _, rel := range []string{"README.md", "docs", "", "  /  ", "../outside.txt", "a/../../outside.txt", ".env.local",
		".git/hooks/pre-commit", "node_modules/x.js", "env/new.py", "README.md/inside.txt", "what?.txt", "NUL", "con.txt", "dot."} {
		if _, err := Create(f.ID, rel, false); err == nil {
			t.Errorf("%q was made", rel)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(data) != "keep me" {
		t.Fatalf("an existing file changed to %q", data)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside.txt")); err == nil {
		t.Fatal("a file was made outside the project")
	}

	outside := t.TempDir()
	if os.Symlink(outside, filepath.Join(dir, "elsewhere")) == nil {
		if _, err := Create(f.ID, "elsewhere/x.txt", false); err == nil {
			t.Fatal("a file was made through a link")
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Fatal("a file was made outside the project through a link")
		}
	}
}
