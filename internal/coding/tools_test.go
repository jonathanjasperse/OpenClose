package coding

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/store"
)

// link adds a fresh folder as a project and returns it.
func link(t *testing.T, dir string) Folder {
	t.Helper()
	f, err := Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestEditsInPlaceWithinLimits(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	src := t.TempDir()
	for _, name := range []string{"a.go", ".env", ".npmrc"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("package main\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f := link(t, src)
	if got := List(); len(got) != 1 || got[0].Path != src || got[0].Name != filepath.Base(src) {
		t.Fatalf("%+v", got)
	}
	s := Session{Folders: []string{f.ID}, Permission: "read", Chat: "c", Reply: store.NewID()}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	old, next := "package main\n", "package demo\n"
	edit := arguments{Path: "1/a.go", Old: &old, New: &next}
	call := func(tool string, a arguments, want bool) string {
		t.Helper()
		out, _, err := s.execute(context.Background(), tool, a, tool)
		if (err == nil) != want {
			t.Fatalf("%s %v %v", tool, err, out)
		}
		return out
	}
	call("edit_file", edit, false)
	s.Permission = "ask"
	call("edit_file", edit, false)
	s.Approve = func(label, detail string, _ *store.Change) bool { return false }
	call("edit_file", edit, false)
	s.Approve = func(label, detail string, c *store.Change) bool {
		return strings.Contains(detail, "package demo") && c.Kind == "edit" && c.Added == 1 && c.Removed == 1
	}
	call("edit_file", edit, true)
	call("edit_file", edit, false)
	call("check_file", edit, true)
	if out := call("read_file", edit, true); !strings.Contains(out, "     1\tpackage demo\n") || !strings.Contains(out, "Windows line endings") {
		t.Fatal("wrong line endings: " + out)
	}
	if out := call("search_files", arguments{Path: "1", Query: "demo"}, true); !strings.Contains(out, "1/a.go\n1: package demo\n") {
		t.Fatal("missing match: " + out)
	}
	// The change is made in the folder itself.
	if b, _ := os.ReadFile(filepath.Join(src, "a.go")); string(b) != "package demo\r\n" {
		t.Fatalf("folder not changed: %q", b)
	}
	// Secrets stay out of reach, and untouched.
	call("read_file", arguments{Path: "1/.env"}, false)
	if strings.Contains(call("list_files", arguments{Path: "1"}, true), ".env") {
		t.Fatal("listed a secret")
	}
	s.Permission = "yolo"
	create := arguments{Path: "1/nested/file.go", Content: &next}
	call("create_file", create, true)
	call("create_file", create, false)
	call("delete_file", create, true)
	call("read_file", create, false)
	for _, path := range []string{"1/../name", "1/../../other", "1/C:/private", "1//etc", "1/dir\\..\\private", "1/.git/config", "2/a.go", "1/.env", "1/.env.local"} {
		call("create_file", arguments{Path: path, Content: &next}, false)
	}
	if b, _ := os.ReadFile(filepath.Join(src, ".env")); string(b) != "package main\r\n" {
		t.Fatal("secret changed")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.go"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "link")); err == nil {
		call("read_file", arguments{Path: "1/link/a.go"}, false)
		call("create_file", arguments{Path: "1/link/b.go", Content: &next}, false)
		if _, err := os.Stat(filepath.Join(outside, "b.go")); !os.IsNotExist(err) {
			t.Fatal("wrote through a link")
		}
	}
}

func TestApprovalDoesNotOverwriteNewerEdits(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	f := link(t, dir)
	path := filepath.Join(dir, "a")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	s := Session{Folders: []string{f.ID}, Permission: "ask", Reply: store.NewID(), Approve: func(string, string, *store.Change) bool { return os.WriteFile(path, []byte("other"), 0600) == nil }}
	old, next := "old", "new"
	_, _, err := s.execute(context.Background(), "edit_file", arguments{Path: "a", Old: &old, New: &next}, "edit")
	if err == nil {
		t.Fatal("stale edit was accepted")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "other" {
		t.Fatal(string(b))
	}
	if len(History()) != 0 {
		t.Fatal("a change that wasn't made is in the history")
	}
}

func TestSerialCalls(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	f := link(t, t.TempDir())
	s := Session{Folders: []string{f.ID}, Permission: "yolo", Reply: store.NewID()}
	call := func(name, args string) store.Action {
		return s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: name, Arguments: args}})
	}
	created := call("create_file", `{"path":"1/a.txt","content":"first\nsecond"}`)
	if c := created.Change; c == nil || c.Path != "a.txt" || c.Kind != "create" || c.Added != 2 || c.Removed != 0 ||
		c.Diff != "@@ -1,0 +1,2 @@\n+first\n+second\n" {
		t.Fatalf("%+v", created.Change)
	}
	got := call("read_file", `{"path":"1/a.txt","start":"2","end":2}`)
	if !strings.HasSuffix(got.Result, "\n     2\tsecond\n") || strings.Contains(got.Result, "first") {
		t.Fatal(got)
	}
	edited := call("edit_file", `{"path":"1/a.txt","old_text":"second","new_text":"last"}`)
	if c := edited.Change; c == nil || c.Kind != "edit" || c.Diff != "@@ -1,2 +1,2 @@\n first\n-second\n+last\n" {
		t.Fatalf("%+v", edited.Change)
	}
	if got.Change != nil || call("edit_file", `{"path":"1/a.txt","old_text":"gone","new_text":"x"}`).Change != nil {
		t.Fatal("only saved changes are described")
	}
	removed := call("delete_file", `{"path":"1/a.txt"}`)
	if c := removed.Change; c == nil || c.Kind != "delete" || c.Removed != 2 || c.Added != 0 {
		t.Fatalf("%+v", removed.Change)
	}
}

// With several projects open, the chat names the project in front of the path.
func TestChangePathNamesProject(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var ids []string
	for range 2 {
		ids = append(ids, link(t, t.TempDir()).ID)
	}
	s := Session{Folders: ids, Permission: "yolo", Reply: store.NewID()}
	a := s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: "create_file", Arguments: `{"path":"2/src/b.txt","content":"x"}`}})
	name := ""
	for _, f := range List() {
		if f.ID == ids[1] {
			name = f.Name
		}
	}
	if a.Change == nil || name == "" || a.Change.Path != name+"/src/b.txt" {
		t.Fatalf("%+v %q", a.Change, name)
	}
}

func TestShortArgsKeepsCallsSmall(t *testing.T) {
	got := ShortArgs(`{"path":"1/a.go","content":"` + strings.Repeat("x", 5000) + `"}`)
	if len(got) > 300 || !strings.Contains(got, `"path":"1/a.go"`) || !strings.Contains(got, "[shortened]") {
		t.Fatal(got)
	}
	if ShortArgs("not json") != "{}" || ShortArgs("") != "{}" {
		t.Fatal("bad arguments aren't an empty object")
	}
}
