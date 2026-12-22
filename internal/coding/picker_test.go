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
