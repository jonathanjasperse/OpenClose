//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/docs"

	"golang.org/x/sys/windows"
)

func TestImportErrors(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	expect := func(path, want string) {
		_, err := a.importOne(path, filepath.Base(path))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want message containing %q", filepath.Base(path), err, want)
		} else {
			t.Logf("%-12s -> %s", filepath.Base(path), err)
		}
	}

	// Open in another program with no sharing (like Word does).
	locked := write("locked.docx", []byte("x"))
	p16, _ := windows.UTF16PtrFromString(locked)
	h, err := windows.CreateFile(p16, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	expect(locked, "open in another program")
	windows.CloseHandle(h)

	big := filepath.Join(dir, "huge.png")
	f, _ := os.Create(big)
	f.Truncate(41 << 20)
	f.Close()
	expect(big, "too large")
	expect(write("broken.pdf", []byte("this is not really a pdf")), "")
	expect(write("empty.txt", nil), "empty")

	ok, err := a.importOne(write("notes.txt", []byte("Patient handover notes.")), "notes.txt")
	if err != nil {
		t.Fatalf("good file failed: %v", err)
	}
	if _, err := os.Stat(docs.TextCachePath(ok.ID)); err != nil {
		t.Error("document text was not read at import")
	}
	// No empty upload folders may be left behind by the failures.
	entries, _ := os.ReadDir(filepath.Join(os.Getenv("OPENCLOSE_DATA_DIR"), "files", "uploads"))
	if len(entries) != 1 {
		t.Errorf("expected only the good file's folder, found %d", len(entries))
	}
}
