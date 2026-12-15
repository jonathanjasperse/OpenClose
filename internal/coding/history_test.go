package coding

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/store"
)

// reply runs tool calls as one reply of the AI and returns the reply's ID.
func reply(t *testing.T, project string, calls ...string) string {
	t.Helper()
	s := Session{Folders: []string{project}, Permission: "yolo", Chat: "chat", Reply: store.NewID()}
	for i := 0; i+1 < len(calls); i += 2 {
		a := s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: calls[i], Arguments: calls[i+1]}})
		if a.Change == nil {
			t.Fatalf("%s %s: %s", calls[i], calls[i+1], a.Result)
		}
	}
	return s.Reply
}

// files lists what is in a folder, path → content, folders ending in /.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func undo(t *testing.T, id string, redo, all bool) Outcome {
	t.Helper()
	out, err := Undo(id, redo, all)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An empty folder, a project built in it by one reply and changed by the
// next, then everything taken back step by step and put back again.
func TestUndoAndRedoReplies(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := link(t, dir)
	first := reply(t, f.ID,
		"create_file", `{"path":"src/app/main.go","content":"package main\n"}`,
		"edit_file", `{"path":"src/app/main.go","old_text":"package main","new_text":"package app"}`,
		"create_file", `{"path":"README.md","content":"# App\n"}`,
		"edit_file", `{"path":"notes.txt","old_text":"mine","new_text":"mine, tidied"}`)
	built := map[string]string{"src/": "", "src/app/": "", "src/app/main.go": "package app\n", "README.md": "# App\n", "notes.txt": "mine, tidied\n"}
	same(t, files(t, dir), built)
	second := reply(t, f.ID, "edit_file", `{"path":"README.md","old_text":"# App","new_text":"# My app"}`)

	h := History()
	if len(h) != 2 || h[0].ID != second || h[1].ID != first || h[1].State != "done" || len(h[1].Files) != 3 ||
		h[1].Files[0].Path != "src/app/main.go" || h[1].Files[0].Kind != "create" || h[1].Files[2].Kind != "edit" {
		t.Fatalf("%+v", h)
	}

	// The second reply changed README.md on top of the first, so undoing the
	// first alone is refused until both are agreed to.
	if out := undo(t, first, false, false); out.Done || out.Also != 1 {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), map[string]string{"src/": "", "src/app/": "", "src/app/main.go": "package app\n", "README.md": "# My app\n", "notes.txt": "mine, tidied\n"})

	if out := undo(t, second, false, false); !out.Done || len(out.Kept) != 0 {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), built)
	if out := undo(t, first, false, false); !out.Done || out.Also != 0 {
		t.Fatalf("%+v", out)
	}
	// Back to the folder as it was, without the folders made for main.go.
	same(t, files(t, dir), map[string]string{"notes.txt": "mine\n"})
	if h := History(); h[0].State != "undone" || h[1].State != "undone" {
		t.Fatalf("%+v", h)
	}

	// Redoing the second needs the first back too.
	if out := undo(t, second, true, false); out.Done || out.Also != 1 {
		t.Fatalf("%+v", out)
	}
	if out := undo(t, second, true, true); !out.Done || len(out.Kept) != 0 {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), map[string]string{"src/": "", "src/app/": "", "src/app/main.go": "package app\n", "README.md": "# My app\n", "notes.txt": "mine, tidied\n"})

	// Undoing the first with everything after it, in one go.
	if out := undo(t, first, false, true); !out.Done {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), map[string]string{"notes.txt": "mine\n"})
	if _, err := Undo("0123456789abcdef01", false, false); err == nil {
		t.Fatal("unknown reply")
	}
}

// A file someone changed after the AI is never overwritten. The rest of the
// reply is still undone.
func TestUndoLeavesFilesChangedSince(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := link(t, dir)
	id := reply(t, f.ID,
		"create_file", `{"path":"a.txt","content":"new"}`,
		"edit_file", `{"path":"b.txt","old_text":"one","new_text":"two"}`,
		"delete_file", `{"path":"a.txt"}`,
		"create_file", `{"path":"c.txt","content":"three"}`)
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("my own edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := undo(t, id, false, false)
	if !out.Done || len(out.Kept) != 1 || out.Kept[0] != "b.txt" {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), map[string]string{"b.txt": "my own edit"})
	if h := History(); h[0].State != "partly" || h[0].Files[1].Path != "b.txt" || h[0].Files[1].Undone {
		t.Fatalf("%+v", h)
	}
	// Redo puts back what was undone and still leaves b.txt alone.
	if out := undo(t, id, true, false); !out.Done || len(out.Kept) != 0 {
		t.Fatalf("%+v", out)
	}
	same(t, files(t, dir), map[string]string{"b.txt": "my own edit", "c.txt": "three"})
}

// Without a reply to file it under, nothing is changed: every change must be
// undoable.
func TestChangesNeedAnUndoRecord(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	s := Session{Folders: []string{link(t, dir).ID}, Permission: "yolo"}
	a := s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: "create_file", Arguments: `{"path":"a.txt","content":"x"}`}})
	if a.Change != nil || len(files(t, dir)) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestHistoryKeepsTheNewestReplies(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	defer func(n int) { keep = n }(keep)
	keep = 2
	f := link(t, t.TempDir())
	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		ids = append(ids, reply(t, f.ID, "create_file", `{"path":"`+name+`.txt","content":"x"}`))
	}
	if h := History(); len(h) != 2 || h[0].ID != ids[2] || h[1].ID != ids[1] {
		t.Fatalf("%+v", h)
	}
}

func TestLinkTakesOnlyProjectFolders(t *testing.T) {
	top := t.TempDir()
	data := filepath.Join(top, "data")
	t.Setenv("OPENCLOSE_DATA_DIR", data)
	paths.DataDir()
	refused := []string{data, filepath.Join(data, "files"), top, filepath.Join(top, "missing")}
	if home, err := os.UserHomeDir(); err == nil {
		refused = append(refused, home)
	}
	if runtime.GOOS == "windows" {
		refused = append(refused, filepath.VolumeName(top)+`\`)
	} else {
		refused = append(refused, "/")
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	refused = append(refused, file)
	for _, dir := range refused {
		if _, err := Link(dir); err == nil {
			t.Errorf("linked %s", dir)
		}
	}
	dir := t.TempDir()
	a, b := link(t, dir), link(t, dir+string(filepath.Separator))
	if a.ID != b.ID || len(List()) != 1 {
		t.Fatal("the same folder was added twice")
	}
}

// A test run gets a copy without secrets, dependencies or links.
func TestRunCopyLeavesOutWhatTheAICannotSee(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{"main.go": "package main", ".env": "SECRET=1", "node_modules/x/index.js": "x", "sub/.git/HEAD": "ref"} {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(t.TempDir(), filepath.Join(src, "elsewhere"))
	if err := snapshot(src, dst); err != nil {
		t.Fatal(err)
	}
	same(t, files(t, dst), map[string]string{"main.go": "package main", "sub/": ""})
}
