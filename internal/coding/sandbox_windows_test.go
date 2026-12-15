//go:build windows

package coding

import (
	"path/filepath"
	"testing"

	win "golang.org/x/sys/windows"
)

// markMedium gives dir medium integrity, as ordinary folders have, so a
// test project in AppData\LocalLow is protected like a real one.
func markMedium(t *testing.T, dir string) {
	t.Helper()
	sd, err := win.SecurityDescriptorFromString("S:(ML;OICI;NW;;;ME)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.SACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := win.SetNamedSecurityInfo(dir, win.SE_FILE_OBJECT, win.LABEL_SECURITY_INFORMATION, nil, nil, nil, acl); err != nil {
		t.Fatal(err)
	}
}

func TestLowFoldersAreNotLinked(t *testing.T) {
	dir := t.TempDir()
	if sandboxCanWrite(dir) {
		t.Fatal("an ordinary folder counts as writable by the sandbox")
	}
	if err := makeWritable(dir); err != nil {
		t.Fatal(err)
	}
	if !sandboxCanWrite(dir) {
		t.Fatal("a low integrity folder counts as safe to link")
	}
	markMedium(t, dir)
	if sandboxCanWrite(dir) {
		t.Fatal("a medium integrity folder counts as writable by the sandbox")
	}
}

// Marking a link would mark the folder it leads to, so it is refused.
func TestLinksAreNeverMarked(t *testing.T) {
	target, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := linkDir(target, link); err != nil {
		t.Fatal(err)
	}
	if makeWritable(link) == nil {
		t.Fatal("a link was marked")
	}
	if makeTreeWritable(filepath.Dir(link)) != nil {
		t.Fatal("a folder holding a link couldn't be marked")
	}
	if sandboxCanWrite(target) {
		t.Fatal("the folder behind a link was marked")
	}
	if !sandboxCanWrite(filepath.Dir(link)) {
		t.Fatal("the folder holding the link wasn't marked")
	}
}
