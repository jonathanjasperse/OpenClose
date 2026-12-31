package coding

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhoneFolderPicker(t *testing.T) {
	// The picker refuses links, and on a Mac the temporary folder is reached
	// through one (/var leads to /private/var), so start from the real path.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(base, "private"))
	t.Setenv("OPENCLOSE_RESOURCES_DIR", filepath.Join(base, "bundles"))
	for _, name := range []string{"demo", "private", "bundles", ".ssh", ".git", "node_modules", ".env"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(base, "private.txt"), []byte("hidden"), 0600)
	_ = os.Symlink(filepath.Join(base, "demo"), filepath.Join(base, "shortcut"))
	list, err := Browse(base)
	dir := filepath.Join(base, "demo")
	if err != nil || len(list.Dirs) != 1 || list.Dirs[0] != dir {
		t.Fatalf("unexpected choices %+v %v", list, err)
	}
	f, err := Pick(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Pick(dir)
	if err != nil || again.ID != f.ID {
		t.Fatal("didn't reuse existing project")
	}
	for _, p := range []string{".", "", base, filepath.Dir(base) + string(filepath.Separator) + "..", filepath.Join(base, ".git"), filepath.Join(base, "private"), filepath.Join(base, "shortcut"), filepath.Join(base, "bundles")} {
		if _, err := Pick(p); err == nil {
			t.Fatal("allowed", p)
		}
	}
}

func TestPhoneMakesProjects(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(base, "private"))
	t.Setenv("OPENCLOSE_RESOURCES_DIR", filepath.Join(base, "bundles"))
	home := filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	work, other := filepath.Join(base, "GitHub"), filepath.Join(base, "other")
	for _, dir := range []string{filepath.Join(work, "one"), filepath.Join(work, "two"), filepath.Join(other, "three"), filepath.Join(home, "Documents"), filepath.Join(base, "private")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(work, filepath.Join(base, "shortcut"))

	// Without projects, new ones go in Documents. After that, where most are.
	if p := NewProjectPlace(); p != filepath.Join(home, "Documents") {
		t.Errorf("first project would go in %q", p)
	}
	for _, dir := range []string{filepath.Join(other, "three"), filepath.Join(work, "one"), filepath.Join(work, "two")} {
		if _, err := Pick(dir); err != nil {
			t.Fatal(err)
		}
	}
	if p := NewProjectPlace(); p != work {
		t.Errorf("new projects would go in %q", p)
	}

	f, err := NewProject(work, " My game ")
	if err != nil || f.Name != "My game" || f.Path != filepath.Join(work, "My game") {
		t.Fatalf("%+v %v", f, err)
	}
	if dir, err := Directory(f.ID); err != nil || dir != f.Path {
		t.Fatalf("it isn't a project: %q %v", dir, err)
	}
	if _, err := NewProject(work, "one"); err == nil {
		t.Error("made a folder that was there already")
	}
	for _, name := range []string{"", " ", ".", "..", "a/b", `a\b`, "../beside", "what?", "a:b", "dot.", "CON", ".git", ".env", "node_modules", ".openclose-x"} {
		if _, err := NewProject(work, name); err == nil {
			t.Errorf("allowed the name %q", name)
		}
	}
	for _, dir := range []string{"", ".", filepath.Join(base, "private"), filepath.Join(base, "shortcut"), filepath.Join(base, "missing"), work + string(filepath.Separator) + ".."} {
		if _, err := NewProject(dir, "new"); err == nil {
			t.Errorf("made a folder in %q", dir)
		}
	}
	if items, _ := os.ReadDir(work); len(items) != 3 {
		t.Errorf("unexpected folders: %v", items)
	}
}
