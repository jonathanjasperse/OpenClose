package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// computer makes a home folder and a second disk with these files on them.
func computer(t *testing.T, files ...string) *Finder {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	base := t.TempDir()
	f := &Finder{Home: filepath.Join(base, "home"), Drives: []string{filepath.Join(base, "disk")}}
	for i, name := range append(files, "home/Desktop/.keep", "home/Documents/.keep", "home/Downloads/.keep", "disk/.keep") {
		p := filepath.Join(base, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		// Each is a day older than the one before it.
		at := time.Now().Add(-time.Duration(i+1) * 24 * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func names(f *Finder, found Found) string {
	var out []string
	for _, x := range found.Files {
		out = append(out, f.Name(x.Path))
	}
	return strings.Join(out, "|")
}

func TestFindFiles(t *testing.T) {
	f := computer(t,
		"home/Downloads/Invoice March 2026.pdf", "home/Downloads/invoice_april-2026.pdf", "home/Downloads/beach.jpg",
		"home/Documents/Taxes/2025/return.pdf", "home/Documents/Lease agreement.docx", "home/Pictures/Greece/IMG_1.jpg",
		"home/projects/site/plan.txt", "disk/Backups/old cv.docx", "home/projects/node_modules/x/plan.txt")
	for _, c := range []struct{ query, in, want string }{
		{"invoice march", "", "Downloads/Invoice March 2026.pdf"},
		{"the invoice for april", "downloads", "Downloads/invoice_april-2026.pdf"},
		{"invoice", "my Downloads folder", "Downloads/Invoice March 2026.pdf|Downloads/invoice_april-2026.pdf"}, // newest first
		{"lease", "", "Documents/Lease agreement.docx"},
		{"lease document", "", "Documents/Lease agreement.docx"},
		{"return", "Documents/Taxes", "Documents/Taxes/2025/return.pdf"},
		{"taxes return", "", ""}, // Taxes is two folders up, 2025 one
		{"photo", "downloads", "Downloads/beach.jpg"},
		{"greece photos", "", "Pictures/Greece/IMG_1.jpg"},
		{"plan", "", "projects/site/plan.txt"},
	} {
		got := names(f, f.Find(t.Context(), c.query, c.in))
		if c.query == "taxes return" {
			if !strings.HasPrefix(got, "Documents/Taxes/2025/return.pdf") {
				t.Errorf("%q in %q: %s", c.query, c.in, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%q in %q: got %s, want %s", c.query, c.in, got, c.want)
		}
	}
	// On another disk, and not in the folder that was named.
	if found := f.Find(t.Context(), "cv", "downloads"); !found.Elsewhere || len(found.Files) != 1 || !strings.HasSuffix(f.Name(found.Files[0].Path), "disk/Backups/old cv.docx") {
		t.Errorf("%+v", found)
	}
	if found := f.Find(t.Context(), "invoice june", ""); !found.Close || len(found.Files) != 2 {
		t.Errorf("nearest: %+v", found)
	}
	if found := f.Find(t.Context(), "zebra", ""); len(found.Files) != 0 || !strings.Contains(f.Tell(found, "zebra", ""), "ask the user") {
		t.Errorf("%+v", found)
	}
	// With no name that fits, the newest documents may have what was asked.
	if found := f.Find(t.Context(), "zebra", ""); names(f, Found{Files: found.Recent}) != "Downloads/Invoice March 2026.pdf|Downloads/invoice_april-2026.pdf|Documents/Taxes/2025/return.pdf|Documents/Lease agreement.docx" ||
		!strings.Contains(f.Tell(found, "zebra", ""), "Documents/Lease agreement.docx") {
		t.Errorf("newest documents: %s", names(f, Found{Files: found.Recent}))
	}
	if found := f.Find(t.Context(), "2025 zebra", ""); len(found.Files) != 0 || !strings.HasPrefix(names(f, Found{Files: found.Recent}), "Documents/Taxes/2025/return.pdf|Downloads/") {
		t.Errorf("a folder's name: %s, %s", names(f, found), names(f, Found{Files: found.Recent}))
	}
	// "The file I just downloaded" has no name to look for.
	if got := names(f, f.Find(t.Context(), "the latest file", "downloads")); !strings.HasPrefix(got, "Downloads/Invoice March 2026.pdf|") {
		t.Errorf("newest: %s", got)
	}
}

func TestStaysOut(t *testing.T) {
	f := computer(t, "home/.ssh/secret plan.txt", "home/AppData/Local/secret plan.txt", "home/Documents/secret plan.kdbx", "home/Documents/secret.key",
		"home/Drive/secret plan.txt", "home/.config/secret plan.txt", "disk/$RECYCLE.BIN/secret plan.txt")
	own := filepath.Join(os.Getenv("OPENCLOSE_DATA_DIR"), "chats", "secret plan.json")
	_ = os.MkdirAll(filepath.Dir(own), 0o755)
	if err := os.WriteFile(own, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.Drives = append(f.Drives, os.Getenv("OPENCLOSE_DATA_DIR"))
	f.Off = func() []string { return []string{filepath.Join(f.Home, "Drive")} }
	if found := f.Find(t.Context(), "secret", ""); len(found.Files) != 0 {
		t.Errorf("found %s", names(f, found))
	}
	for _, ref := range []string{own, "Drive/secret plan.txt", filepath.Join(f.Home, "Drive", "secret plan.txt"), ".ssh/secret plan.txt", "Documents/secret.key", "Documents/../Drive/secret plan.txt",
		"AppData/Local/secret plan.txt", "../disk/$RECYCLE.BIN/secret plan.txt", "", "/", "Documents", `\\server\share\x.txt`} {
		if got, err := f.Resolve(t.Context(), ref, nil); err == nil {
			t.Errorf("%q gave %s", ref, got.Path)
		}
	}
	for _, dir := range []string{"Drive", ".ssh", "AppData", "../", filepath.Join(f.Home, ".."), os.Getenv("OPENCLOSE_DATA_DIR")} {
		if got := f.folder(dir); got != "" {
			t.Errorf("looks in %q: %s", dir, got)
		}
	}
	// A link doesn't lead there either.
	link := filepath.Join(f.Home, "Documents", "way in.txt")
	if os.Symlink(filepath.Join(f.Home, "Drive", "secret plan.txt"), link) == nil {
		if got, err := f.Resolve(t.Context(), "Documents/way in.txt", nil); err == nil {
			t.Errorf("a link gave %s", got.Path)
		}
	}
}

func TestResolve(t *testing.T) {
	f := computer(t, "home/Downloads/report.pdf", "home/Documents/report.pdf", "home/Documents/Notes & plans.txt", "home/Desktop/cv.pdf")
	at := func(p string) string { return filepath.Join(f.Home, filepath.FromSlash(p)) }
	for ref, want := range map[string]string{
		"Downloads/report.pdf": "Downloads/report.pdf", "~/Downloads/report.pdf": "Downloads/report.pdf", `Downloads\report.pdf`: "Downloads/report.pdf",
		at("Documents/report.pdf"): "Documents/report.pdf", "\"Documents/Notes & plans.txt\"": "Documents/Notes & plans.txt",
		"cv.pdf": "Desktop/cv.pdf", "notes & plans.txt": "Documents/Notes & plans.txt", "Downloads/cv.pdf": "Desktop/cv.pdf", // the folder was a guess
	} {
		got, err := f.Resolve(t.Context(), ref, nil)
		if err != nil || !strings.EqualFold(f.Name(got.Path), want) {
			t.Errorf("%s: %s %v", ref, f.Name(got.Path), err)
		}
	}
	var several *Several
	if _, err := f.Resolve(t.Context(), "report.pdf", nil); !errors.As(err, &several) || len(several.Files) != 2 {
		t.Errorf("two reports: %v", err)
	}
	if got, err := f.Resolve(t.Context(), "report.pdf", []string{at("Documents/report.pdf")}); err != nil || f.Name(got.Path) != "Documents/report.pdf" {
		t.Errorf("the one spoken of: %v %v", got, err)
	}
	if _, err := f.Resolve(t.Context(), "nothing.pdf", nil); err == nil || errors.As(err, &several) {
		t.Errorf("nothing: %v", err)
	}
}
