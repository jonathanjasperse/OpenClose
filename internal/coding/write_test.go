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

func TestWriteFileCreatesAndReplaces(t *testing.T) {
	s, dir := project(t, map[string]string{"win.txt": "a\r\nb\r\n", "keep.js": "function a() {}\nfunction b() {}\n"})
	if out := callTool(t, s, "write_file", `{"path":"1/new/deep/file.txt","content":"one\ntwo\n"}`); out != "Saved: created the file, 2 lines." {
		t.Fatal(out)
	}
	// Replacing keeps the file's Windows line endings.
	if out := callTool(t, s, "write_file", `{"path":"1/win.txt","content":"x\ny\nz\n"}`); out != "Saved: changed lines 1-3 of 3." {
		t.Fatal(out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "win.txt")); string(b) != "x\r\ny\r\nz\r\n" {
		t.Fatalf("%q", b)
	}
	if out := callTool(t, s, "write_file", `{"path":"1/win.txt","content":"x\ny\nz\n"}`); !strings.HasPrefix(out, "Nothing to change") {
		t.Fatal(out)
	}
	// A stand-in for code left out would delete that code.
	out := callTool(t, s, "write_file", `{"path":"1/keep.js","content":"function a() { return 1; }\n// ... rest of the file unchanged ...\n"}`)
	if !strings.Contains(out, "stands in for code left out") {
		t.Fatal(out)
	}
	out = callTool(t, s, "edit_file", `{"path":"1/keep.js","old_text":"function a() {}","new_text":"function a() {\n  // ...existing code...\n}"}`)
	if !strings.Contains(out, "stands in for code left out") {
		t.Fatal(out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "keep.js")); string(b) != "function a() {}\nfunction b() {}\n" {
		t.Fatalf("changed: %q", b)
	}
	// create_file, the old name, still never replaces a file.
	if out := callTool(t, s, "create_file", `{"path":"1/keep.js","content":"x"}`); !strings.Contains(out, "a file is already there") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "write_file", `{"path":"1/new","content":"x"}`); !strings.Contains(out, "folder") {
		t.Fatal(out)
	}
	// Undo takes the new file and the folders made for it away again.
	if _, err := Undo(s.Reply, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); !os.IsNotExist(err) {
		t.Fatal("folders left behind")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "win.txt")); string(b) != "a\r\nb\r\n" {
		t.Fatalf("%q", b)
	}
}

func TestMoveFileCanBeUndone(t *testing.T) {
	s, dir := project(t, map[string]string{"src/old.ts": "export const a = 1;\n", "src/taken.ts": "x"})
	s.Permission = "ask"
	var asked *store.Change
	s.Approve = func(label, detail string, c *store.Change) bool { asked = c; return true }
	act := s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: "move_file", Arguments: `{"path":"1/src/old.ts","new_path":"1/lib/util/new.ts"}`}})
	if act.Result != "Moved" || act.Label != "move_file 1/src/old.ts → 1/lib/util/new.ts" {
		t.Fatalf("%+v", act)
	}
	if c := act.Change; c == nil || c != asked || c.Kind != "move" || c.Path != "lib/util/new.ts" || c.From != "src/old.ts" {
		t.Fatalf("%+v", act.Change)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "old.ts")); !os.IsNotExist(err) {
		t.Fatal("old file still there")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "lib", "util", "new.ts")); string(b) != "export const a = 1;\n" {
		t.Fatalf("%q", b)
	}
	h := History()
	if len(h) != 1 || len(h[0].Files) != 1 || h[0].Files[0].Kind != "move" || h[0].Files[0].From != "src/old.ts" || h[0].Files[0].Path != "lib/util/new.ts" {
		t.Fatalf("%+v", h)
	}
	for _, args := range []string{
		`{"path":"1/src/taken.ts","new_path":"1/lib/util/new.ts"}`, // something is there
		`{"path":"1/src/missing.ts","new_path":"1/x.ts"}`,
		`{"path":"1/src/taken.ts","new_path":"1/.env"}`,
		`{"path":"1/src/taken.ts","new_path":"1/../outside.ts"}`,
		`{"path":"1/src/taken.ts"}`,
	} {
		if out := callTool(t, s, "move_file", args); !strings.HasPrefix(out, "Failed:") {
			t.Fatalf("%s: %s", args, out)
		}
	}
	if _, err := Undo(s.Reply, false, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src", "old.ts")); string(b) != "export const a = 1;\n" {
		t.Fatalf("not put back: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib")); !os.IsNotExist(err) {
		t.Fatal("new folders left behind")
	}
	if _, err := Undo(s.Reply, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", "util", "new.ts")); err != nil {
		t.Fatal("redo didn't move it again")
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "old.ts")); !os.IsNotExist(err) {
		t.Fatal("redo left the old file")
	}
}

func TestEditsForgiveSmallSlips(t *testing.T) {
	text := "func a() {\n\treturn 1\n}\n\nfunc b() {   \n\treturn 2\n}\n"
	// Line numbers copied from read_file.
	out, err := locate(text, "     2\t\treturn 1\n", "     2\t\treturn 10\n")
	if err != nil || !strings.Contains(out, "\treturn 10\n") {
		t.Fatal(out, err)
	}
	// Spaces at the end of a line.
	out, err = locate(text, "func b() {\n\treturn 2", "func b() {\n\treturn 3")
	if err != nil || !strings.Contains(out, "func b() {\n\treturn 3\n}") {
		t.Fatal(out, err)
	}
	// Windows line endings in the file.
	out, err = locate("a\r\nb\r\n", "a\nb", "a\nc")
	if err != nil || out != "a\r\nc\r\n" {
		t.Fatalf("%q %v", out, err)
	}
	// Errors say where to look.
	if _, err := locate(text, "\treturn", "x"); err == nil || !strings.Contains(err.Error(), "appears 2 times (at lines 2, 6)") {
		t.Fatal(err)
	}
	if _, err := locate(text, "func c() {", "x"); err == nil || !strings.Contains(err.Error(), "The closest line is 1: func a() {") {
		t.Fatal(err)
	}
	if got := saved("edit", "a\nb\nc\n", "a\nB\nc\n"); got != "Saved: changed line 2 of 3." {
		t.Fatal(got)
	}
	if got := saved("edit", "a\nb\nc\n", "a\nc\n"); got != "Saved: lines were removed at line 2. The file has 2 lines now." {
		t.Fatal(got)
	}
	if placeholderLine("x\n// Other styles\n# rest of the setup\n", "") != "" {
		t.Fatal("a normal comment was taken for code left out")
	}
	if got := placeholderLine("a\n  /* ... */\n", ""); got != "/* ... */" {
		t.Fatal(got)
	}
	if placeholderLine("a\n// ...\n", "b\n// ...\n") != "" {
		t.Fatal("a comment the file already had was refused")
	}
}

// Two chats can work in one project. A file isn't replaced as a whole when
// someone else changed it since the AI read it.
func TestWriteFileKeepsWhatOthersChanged(t *testing.T) {
	s, dir := project(t, map[string]string{"a.txt": "one\ntwo\n"})
	s.Live = NewLive()
	callTool(t, s, "read_file", `{"path":"1/a.txt"}`)
	other := s
	other.Live, other.Reply = NewLive(), store.NewID()
	if out := callTool(t, other, "edit_file", `{"path":"1/a.txt","old_text":"two","new_text":"three"}`); !strings.HasPrefix(out, "Saved") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "write_file", `{"path":"1/a.txt","content":"zero\none\ntwo\n"}`); !strings.Contains(out, "changed since you read it") {
		t.Fatal(out)
	}
	// An edit of its own doesn't hide that there is something it hasn't seen.
	callTool(t, s, "edit_file", `{"path":"1/a.txt","old_text":"one","new_text":"1"}`)
	if out := callTool(t, s, "write_file", `{"path":"1/a.txt","content":"1\ntwo\n"}`); !strings.Contains(out, "changed since you read it") {
		t.Fatal(out)
	}
	callTool(t, s, "read_files", `{"paths":["1/a.txt"]}`)
	for _, text := range []string{`0\n1\nthree\n`, `0\n1\n3\n`} {
		if out := callTool(t, s, "write_file", `{"path":"1/a.txt","content":"`+text+`"}`); !strings.HasPrefix(out, "Saved") {
			t.Fatal(out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "0\n1\n3\n" {
		t.Fatalf("%q", b)
	}
}
