package coding

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/store"
)

// Removing a folder from the list forgets where it is and the undo history
// for it, but never touches the user's folder, its files or other folders.
func TestForgetKeepsTheUsersFolder(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	note := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(note, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := link(t, dir)
	g := link(t, t.TempDir())

	gone := reply(t, f.ID, "edit_file", `{"path":"1/notes.txt","old_text":"mine","new_text":"theirs"}`)
	made := reply(t, g.ID, "create_file", `{"path":"1/plan.txt","content":"next\n"}`)
	if got := len(History()); got != 2 {
		t.Fatalf("got %d replies in the history, want 2", got)
	}

	if err := Forget(f.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(paths.Sub("files", "projects"), f.ID)); !os.IsNotExist(err) {
		t.Fatal("the link to the removed folder is still there")
	}
	if data, err := os.ReadFile(note); err != nil || string(data) != "theirs\n" {
		t.Fatalf("the user's file changed: %q, %v", data, err)
	}
	if got := List(); len(got) != 1 || got[0].ID != g.ID {
		t.Fatalf("the list is %+v, want only the other folder", got)
	}
	if entries := History(); len(entries) != 1 || entries[0].ID != made {
		t.Fatalf("the history is %+v, want only the other reply", entries)
	}
	if _, err := os.Stat(filepath.Join(historyDir(), gone)); !os.IsNotExist(err) {
		t.Fatal("the forgotten reply's stored files are still there")
	}
	if _, err := Undo(gone, false, false); err == nil {
		t.Fatal("the forgotten reply can still be undone")
	}
	undo(t, made, false, false)
	if _, err := os.Stat(filepath.Join(g.Path, "plan.txt")); !os.IsNotExist(err) {
		t.Fatal("undoing in the other folder stopped working")
	}
}

// A reply that changed two folders keeps the other folder's changes when one
// is forgotten, and drops the stored versions only the forgotten one used.
func TestForgetKeepsTheRestOfAReply(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := link(t, t.TempDir())
	b := link(t, t.TempDir())
	s := Session{Folders: []string{a.ID, b.ID}, Permission: "yolo", Chat: "chat", Reply: store.NewID()}
	for _, call := range []struct{ name, args string }{
		{"create_file", `{"path":"1/one.txt","content":"one\n"}`},
		{"create_file", `{"path":"2/two.txt","content":"two\n"}`},
	} {
		res := s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: call.name, Arguments: call.args}})
		if res.Change == nil {
			t.Fatalf("%s: %s", call.name, res.Result)
		}
	}

	if err := Forget(a.ID); err != nil {
		t.Fatal(err)
	}
	entries := History()
	if len(entries) != 1 || len(entries[0].Files) != 1 || entries[0].Files[0].Project != b.ID {
		t.Fatalf("the history is %+v, want only the other folder's change", entries)
	}
	items, err := os.ReadDir(filepath.Join(historyDir(), s.Reply))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Name() != "batch.json" && item.Name() != hashOf("two\n") {
			t.Fatalf("the forgotten file's copy is still stored: %s", item.Name())
		}
	}
	undo(t, s.Reply, false, false)
	if _, err := os.Stat(filepath.Join(b.Path, "two.txt")); !os.IsNotExist(err) {
		t.Fatal("undoing the rest of the reply stopped working")
	}
}
