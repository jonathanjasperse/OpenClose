package coding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What commands made in the copy is found and read like the project's own
// files, and the model is told that only the copy has it.
func TestFileToolsSeeTheCopy(t *testing.T) {
	s, dir, b := copied(t, map[string]string{
		"src/game.ts": "let score = 1\nlet onlyTyped = 2\n", "src/gone.ts": "x", "readme.md": "hello\n"})
	put(t, b.work, "src/game.js", "var score = 1\nvar compiledOnly = 2\n")
	put(t, b.work, "out/web/index.html", "<p>built</p>\n")
	put(t, b.work, "out/web/.env", "SECRET=1")
	put(t, b.work, "node_modules/x/index.js", "compiledOnly")
	put(t, b.work, "app/build/intermediates/junk.txt", "compiledOnly")
	put(t, b.work, "app/build/outputs/notes.txt", "compiled app")
	put(t, b.work, "readme.md", "hello, changed by a command\n")
	if err := os.Remove(filepath.Join(dir, "src", "gone.ts")); err != nil { // by the user
		t.Fatal(err)
	}
	check := func(tool, args string, has []string, not ...string) {
		t.Helper()
		out := callTool(t, s, tool, args)
		for _, text := range has {
			if !strings.Contains(out, text) {
				t.Errorf("%s %s: missing %q in\n%s", tool, args, text, out)
			}
		}
		for _, text := range not {
			if strings.Contains(out, text) {
				t.Errorf("%s %s: %q shouldn't be in\n%s", tool, args, text, out)
			}
		}
	}
	check("list_files", `{"path":"1/src"}`, []string{madeNote, "game.js (2 lines, only in your copy)", "game.ts (2 lines)"}, "gone.ts")
	check("list_files", `{"path":"1"}`, []string{"out/ (only in your copy)", "app/ (only in your copy)", "src/"}, "src/ (", "node_modules")
	check("list_files", `{"path":"1/out/web"}`, []string{"index.html ("}, ".env")
	check("find_files", `{"query":"game"}`, []string{madeNote, "1/src/game.ts (2 lines)", "1/src/game.js (2 lines, only in your copy)"})
	check("find_files", `{"query":"*.txt"}`, []string{"1/app/build/outputs/notes.txt"}, "junk.txt")
	check("find_files", `{"query":"index"}`, []string{"1/out/web/index.html"}, "node_modules")
	check("read_file", `{"path":"1/src/game.js"}`, []string{madeNote, "compiledOnly"})
	check("read_files", `{"paths":["1/src/game.ts","1/src/game.js"]}`, []string{"onlyTyped", "compiledOnly", madeNote})
	check("read_file", `{"path":"1/src/game.ts"}`, []string{"onlyTyped"}, "your copy")
	check("read_file", `{"path":"1/readme.md"}`, []string{changedNote, "hello"}, "changed by a command")
	check("read_file", `{"path":"1/src/gone.ts"}`, []string{"no file at that path"})
	check("read_file", `{"path":"1/out/web/.env"}`, nil, "SECRET")
	check("search_files", `{"query":"compiledOnly"}`, []string{madeNote, "1/src/game.js (only in your copy)"}, "junk", "node_modules")
	check("search_files", `{"query":"score"}`, []string{"1/src/game.ts"}, "game.js")
	check("outline_file", `{"path":"1/src/game.js"}`, nil, "no file at that path")
	check("check_file", `{"path":"1/src/game.js"}`, nil, "no file at that path")

	// Only the project's files can be changed.
	s.Permission = "yolo"
	check("edit_file", `{"path":"1/src/game.js","old_string":"var score","new_string":"let score"}`, []string{"only in your copy", "save_to_project"})
	check("delete_file", `{"path":"1/src/game.js"}`, []string{"only in your copy"})
	want(t, b.work, "src/game.js", "var score = 1\nvar compiledOnly = 2\n")
	want(t, dir, "src/game.js", "")

	// Once it is saved it is a file like any other.
	save1(s, `["1/src/game.js"]`)
	check("read_file", `{"path":"1/src/game.js"}`, []string{"compiledOnly"}, "your copy")

	// An AI that may only read can't save anything, so it sees the project.
	s.Permission = "read"
	check("list_files", `{"path":"1"}`, []string{"src/"}, "out/")
}

// A program in the copy can't use a link there to show the AI other files.
func TestTheCopysLinksAreNotFollowed(t *testing.T) {
	s, _, b := copied(t, map[string]string{"a.txt": "a"})
	other := t.TempDir()
	put(t, other, "secret.txt", "private words")
	if err := os.Symlink(other, filepath.Join(b.work, "way")); err != nil {
		if err = linkDir(other, filepath.Join(b.work, "way")); err != nil {
			t.Skip("can't make links here")
		}
	}
	for tool, args := range map[string]string{
		"read_file":    `{"path":"1/way/secret.txt"}`,
		"list_files":   `{"path":"1/way"}`,
		"find_files":   `{"query":"secret"}`,
		"search_files": `{"query":"private words"}`,
	} {
		if out := callTool(t, s, tool, args); strings.Contains(out, "secret.txt (") || strings.Contains(out, "1| private") || strings.Contains(out, "1/way/secret") {
			t.Errorf("%s followed the link: %s", tool, out)
		}
	}
}

// With several projects, each one's copy is looked in.
func TestEveryCopyIsSearched(t *testing.T) {
	s, _, one := copied(t, map[string]string{"a.txt": "a"})
	dir := t.TempDir()
	put(t, dir, "b.txt", "b")
	s.Folders = append(s.Folders, link(t, dir).ID)
	two, err := s.Live.copyFor(s.Folders[1], dir, false)
	if err != nil {
		t.Fatal(err)
	}
	put(t, one.work, "made1.txt", "fresh words\n")
	put(t, two.work, "made2.txt", "fresh words\n")
	for _, tool := range []string{"find_files", "search_files"} {
		query := `{"query":"made"}`
		if tool == "search_files" {
			query = `{"query":"fresh words"}`
		}
		out := callTool(t, s, tool, query)
		if !strings.Contains(out, "1/made1.txt") || !strings.Contains(out, "2/made2.txt") {
			t.Errorf("%s: %s", tool, out)
		}
	}
}
