package coding

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/store"
)

// put writes a file, making its folders.
func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// want checks what a file holds, "" meaning there is none.
func want(t *testing.T, dir, name, text string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if text == "" {
		if err == nil {
			t.Fatalf("%s shouldn't be there", name)
		}
		return
	}
	if err != nil || string(b) != text {
		if len(b) > 100 {
			b = b[:100]
		}
		t.Fatalf("%s holds %q, %v", name, b, err)
	}
}

// copied is a session whose reply has a copy of the project, as if a command
// had run in it. Files written into the copy stand for what the command made.
func copied(t *testing.T, files map[string]string) (Session, string, *box) {
	t.Helper()
	s, dir := project(t, files)
	s.Live = NewLive()
	t.Cleanup(s.Live.Close)
	b, err := s.Live.copyFor(s.Folders[0], dir, false)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir, b
}

func save1(s Session, paths string) store.Action {
	return s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: "save_to_project", Arguments: `{"paths":` + paths + `}`}})
}

func TestSaveToProject(t *testing.T) {
	s, dir, b := copied(t, map[string]string{"package.json": "{\n}\n", "keep.txt": "same\n"})
	app := "MZ\x00" + strings.Repeat("\x01", 3<<20)
	put(t, b.work, "dist/app.exe", app)
	put(t, b.work, "dist/.env", "SECRET=1")
	put(t, b.work, "dist/node_modules/x.js", "x")
	put(t, b.work, "package.json", "{\n  \"x\": 1\n}\n")

	act := save1(s, `["1/dist","1/package.json","1/keep.txt"]`)
	for _, text := range []string{"Saved into the user's project:", "- 1/dist/app.exe (new, 3.0 MB)",
		"- 1/package.json (changed, +1 −0)", "Already the same there: 1/keep.txt."} {
		if !strings.Contains(act.Result, text) {
			t.Errorf("missing %q in %q", text, act.Result)
		}
	}
	if len(act.Changes) != 2 || act.Changes[0].Size != int64(len(app)) || act.Changes[0].Diff != "" || act.Changes[1].Diff == "" || act.Changes[1].Size != 0 {
		t.Fatalf("%+v", act.Changes)
	}
	want(t, dir, "dist/app.exe", app)
	want(t, dir, "package.json", "{\n  \"x\": 1\n}\n")
	want(t, dir, "dist/.env", "")
	want(t, dir, "dist/node_modules/x.js", "")

	// Like any change, it can be undone and redone.
	if out, err := Undo(s.Reply, false, false); err != nil || !out.Done || len(out.Kept) > 0 {
		t.Fatalf("%+v %v", out, err)
	}
	want(t, dir, "dist/app.exe", "")
	want(t, dir, "package.json", "{\n}\n")
	if _, err := os.Stat(filepath.Join(dir, "dist")); err == nil {
		t.Fatal("undo left the folder it made")
	}
	if out, err := Undo(s.Reply, true, false); err != nil || !out.Done || len(out.Kept) > 0 {
		t.Fatalf("%+v %v", out, err)
	}
	want(t, dir, "dist/app.exe", app)
}

func TestSaveToProjectRefuses(t *testing.T) {
	s, dir := project(t, map[string]string{"a.txt": "a\n", "package.json": "{}\n"})
	s.Live = NewLive()
	defer s.Live.Close()
	refused := func(paths, why string) {
		t.Helper()
		if out := save1(s, paths).Result; !strings.HasPrefix(out, "Failed: ") || !strings.Contains(out, why) {
			t.Errorf("%s: %q, want %q", paths, out, why)
		}
	}
	refused(`["1/a.txt"]`, "nothing has run in a copy")
	b, err := s.Live.copyFor(s.Folders[0], dir, false)
	if err != nil {
		t.Fatal(err)
	}
	put(t, b.work, "a.txt", "built\n")
	put(t, b.work, "package.json", "{\"b\":1}\n")
	refused(`[]`, "give paths")
	refused(`["1"]`, "not the whole project")
	refused(`[".env"]`, "excluded")
	refused(`["1/target/release/app.exe"]`, "copy the file out")
	refused(`["1/nope.txt"]`, "isn't in your copy")

	// What the user changed after the copy was made stays.
	put(t, dir, "a.txt", "mine!\n")
	refused(`["a.txt"]`, "changed in the project after your copy was made")
	want(t, dir, "a.txt", "mine!\n")

	s.Permission = "ask"
	var asked, shown string
	s.Approve = func(label, detail string, _ *store.Change) bool { asked, shown = label, detail; return false }
	refused(`["package.json"]`, "declined")
	if asked != "Save into your project?" || !strings.Contains(shown, "- package.json (changed") {
		t.Errorf("asked %q: %q", asked, shown)
	}
	want(t, dir, "package.json", "{}\n")
	s.Permission = "read"
	refused(`["package.json"]`, "switched off")
}

// Links in the copy, which a program there can make, aren't followed.
func TestSaveToProjectStaysInTheCopy(t *testing.T) {
	s, dir, b := copied(t, map[string]string{"a.txt": "a\n"})
	outside := t.TempDir()
	put(t, outside, "secret.txt", "secret")
	if err := linkDir(outside, filepath.Join(b.work, "out")); err != nil {
		t.Skip("can't make links here:", err)
	}
	for _, path := range []string{`["1/out"]`, `["1/out/secret.txt"]`} {
		if out := save1(s, path).Result; !strings.HasPrefix(out, "Failed: ") {
			t.Fatalf("%s: %q", path, out)
		}
	}
	put(t, b.work, "dist/b.txt", "b")
	if err := linkDir(outside, filepath.Join(b.work, "dist", "out")); err != nil {
		t.Fatal(err)
	}
	if out := save1(s, `["1/dist"]`).Result; !strings.HasPrefix(out, "Saved") {
		t.Fatal(out)
	}
	want(t, dir, "dist/b.txt", "b")
	want(t, dir, "dist/out/secret.txt", "")
	want(t, dir, "out/secret.txt", "")
}

// A file much bigger than anything the AI writes itself can be undone too.
func TestSaveToProjectUndoesBigFiles(t *testing.T) {
	s, dir, b := copied(t, map[string]string{"app.bin": "old"})
	big := strings.Repeat("\x00", 65<<20)
	put(t, b.work, "app.bin", big)
	if out := save1(s, `["app.bin"]`).Result; !strings.HasPrefix(out, "Saved") {
		t.Fatal(out)
	}
	// Too big to copy into a new copy, but this one keeps it.
	if _, err := s.Live.copyFor(s.Folders[0], dir, false); err != nil {
		t.Fatal(err)
	}
	want(t, b.work, "app.bin", big)
	for _, redo := range []bool{false, true, false} {
		if out, err := Undo(s.Reply, redo, false); err != nil || len(out.Kept) > 0 {
			t.Fatalf("redo %v: %+v %v", redo, out, err)
		}
		text := "old"
		if redo {
			text = big
		}
		want(t, dir, "app.bin", text)
	}
}

// When saved files make the history big, the oldest replies holding big ones
// are forgotten, not the small ones.
func TestHistoryForgetsOldBigRepliesFirst(t *testing.T) {
	limit, big := historyLimit, bigReply
	t.Cleanup(func() { historyLimit, bigReply = limit, big })
	historyLimit, bigReply = 5000, 1000
	s, _, b := copied(t, nil)
	first := s.Reply
	if out := callTool(t, s, "write_file", `{"path":"a.txt","content":"small"}`); !strings.HasPrefix(out, "Saved") {
		t.Fatal(out)
	}
	var replies []string
	for _, name := range []string{"one.bin", "two.bin", "three.bin"} {
		s.Reply = store.NewID()
		replies = append(replies, s.Reply)
		put(t, b.work, name, strings.Repeat("x", 3000))
		if out := save1(s, `["`+name+`"]`).Result; !strings.HasPrefix(out, "Saved") {
			t.Fatal(out)
		}
	}
	var kept []string
	for _, e := range History() {
		kept = append(kept, e.ID)
	}
	if !slices.Equal(kept, []string{replies[2], first}) {
		t.Fatalf("kept %v, want %v", kept, []string{replies[2], first})
	}
}

// One reply has one copy: what a command made is there for the next one, and
// the project's changes reach it.
func TestCopyLastsForTheReply(t *testing.T) {
	needSandbox(t)
	s, dir := project(t, map[string]string{"a.txt": "one\n", "gone.txt": "x\n"})
	s.Live = NewLive()
	defer s.Live.Close()
	run := func(windows, other string) string {
		t.Helper()
		command := other
		if runtime.GOOS == "windows" {
			command = windows
		}
		out := callTool(t, s, "run_command", `{"path":"1","command":`+q(command)+`}`)
		if !strings.HasPrefix(out, "Passed") {
			t.Fatal(out)
		}
		return out
	}
	show := func() string { return run("type a.txt && dir /b", "cat a.txt && ls") }

	if out := run("echo built> made.txt", "echo built > made.txt"); !strings.Contains(out, "this made made.txt.") {
		t.Fatal(out)
	}
	put(t, dir, "a.txt", "two\n")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if out := show(); !strings.Contains(out, "two") || !strings.Contains(out, "made.txt") || strings.Contains(out, "gone.txt") {
		t.Fatal(out)
	}
	// What a command changed stays, until the project's file changes.
	run("echo local> a.txt", "echo local > a.txt")
	if out := show(); !strings.Contains(out, "local") {
		t.Fatal(out)
	}
	put(t, dir, "a.txt", "three\n")
	if out := show(); !strings.Contains(out, "three") {
		t.Fatal(out)
	}
	// A file added since the copy was made can be changed like the others.
	put(t, dir, "new.txt", "new\n")
	run("echo mine> new.txt", "echo mine > new.txt")
	if out := run("type new.txt", "cat new.txt"); !strings.Contains(out, "mine") {
		t.Fatal(out)
	}
	// So do the file tools' changes.
	callTool(t, s, "write_file", `{"path":"1/b.txt","content":"from the AI\n"}`)
	if out := run("type b.txt", "cat b.txt"); !strings.Contains(out, "from the AI") {
		t.Fatal(out)
	}
	copy := s.Live.madeCopy(s.Folders[0])
	s.Live.Close()
	if _, err := os.Stat(copy.work); err == nil {
		t.Fatal("the copy was left behind")
	}
}

// A program can swap part of its copy for a link. Bringing the copy up to
// date doesn't write through it.
func TestRefreshStaysInTheCopy(t *testing.T) {
	s, dir, b := copied(t, map[string]string{"sub/a.txt": "one\n"})
	outside := t.TempDir()
	if err := os.RemoveAll(filepath.Join(b.work, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := linkDir(outside, filepath.Join(b.work, "sub")); err != nil {
		t.Skip("can't make links here:", err)
	}
	put(t, dir, "sub/a.txt", "changed\n")
	if _, err := s.Live.copyFor(s.Folders[0], dir, false); err != nil {
		t.Fatal(err)
	}
	want(t, outside, "a.txt", "")
}
