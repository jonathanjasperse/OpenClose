package coding

import (
	"fmt"
	"strings"
	"testing"
)

func TestSearchFindsAlternativesAnyCaseWithContext(t *testing.T) {
	css := ".busy-dot { color: blue; }\n\n.code-log {\n  border: 1px solid;\n}\n.review pre { background: #191919; }\n"
	s, _ := project(t, map[string]string{
		"src/app.css":       css,
		"src/App.tsx":       "export function App() {\n  return <div className=\"busy-dot\" />;\n}\n",
		"dist/bundle.js":    "var a = 'busy-dot';\n",
		"package-lock.json": "{\"busy-dot\": 1}\n",
		"src/app.min.css":   ".busy-dot{}\n",
	})
	out := callTool(t, s, "search_files", `{"query":"BUSY-DOT"}`)
	if !strings.HasPrefix(out, "2 matches in 2 files.") || !strings.Contains(out, "1/src/app.css\n1: .busy-dot") || !strings.Contains(out, "1/src/App.tsx\n1- export function App() {\n2: ") {
		t.Fatal(out)
	}
	if strings.Contains(out, "dist") || strings.Contains(out, "lock") || strings.Contains(out, "min.css") {
		t.Fatal("searched built files: " + out)
	}
	out = callTool(t, s, "search_files", `{"query":"code-log|review pre","include":"*.css"}`)
	if !strings.HasPrefix(out, "2 matches in 1 file.") || !strings.Contains(out, "3: .code-log {") || !strings.Contains(out, "6: .review pre") {
		t.Fatal(out)
	}
	// A built folder is searched when asked for by name.
	if out := callTool(t, s, "search_files", `{"query":"busy","path":"1/dist"}`); !strings.Contains(out, "1/dist/bundle.js") {
		t.Fatal(out)
	}
	// One file.
	if out := callTool(t, s, "search_files", `{"query":"border","path":"1/src/app.css"}`); !strings.Contains(out, "4: ") {
		t.Fatal(out)
	}
	// An invalid pattern is still searched for as text.
	if out := callTool(t, s, "search_files", `{"query":"color: blue; }"}`); !strings.Contains(out, "1 match") {
		t.Fatal(out)
	}
}

// A short word like "ide" sits inside sidebar, inside and wide. When it is
// also a word of its own, those lines are counted and their words named
// rather than shown.
func TestSearchPrefersWholeWords(t *testing.T) {
	var css strings.Builder
	css.WriteString("/* The IDE button keeps one grey. */\n.tb-btn.tb-ide { background: #565656; }\n")
	for i := range 30 {
		fmt.Fprintf(&css, ".sidebar-%d { width: var(--sidebar-w); }\n", i)
	}
	css.WriteString(".wide { overflow: auto; }\n")
	s, _ := project(t, map[string]string{"app.css": css.String(), "notes.txt": "the sidebar\n"})
	out := callTool(t, s, "search_files", `{"query":"IDE"}`)
	if !strings.HasPrefix(out, "2 matches in 1 file where IDE is a whole word.") || !strings.Contains(out, "1: /* The IDE button") || !strings.Contains(out, "2: .tb-btn.tb-ide") {
		t.Fatal(out)
	}
	if strings.Contains(out, "sidebar-3 {") || strings.Contains(out, "notes.txt") {
		t.Fatal("showed lines where ide is part of a longer word: " + out)
	}
	if !strings.Contains(out, "Not shown: 32 lines where IDE is only part of a longer word: sidebar (61), wide (1).") {
		t.Fatal(out)
	}
	// With no whole word anywhere, every match is shown as before.
	if out := callTool(t, s, "search_files", `{"query":"idebar"}`); !strings.HasPrefix(out, "31 matches in 2 files.") || strings.Contains(out, "Not shown") {
		t.Fatal(out)
	}
	// One file shows more than one file's share of a long search.
	out = callTool(t, s, "search_files", `{"query":"width","path":"1/app.css"}`)
	if !strings.Contains(out, "32: .sidebar-29") || strings.Contains(out, "more in this file") {
		t.Fatal(out)
	}
}

func TestSearchShowsClosestLinesInsteadOfNothing(t *testing.T) {
	s, _ := project(t, map[string]string{
		"app.css": "details > summary { cursor: pointer; }\n.code-log pre { background: #191919; }\n",
	})
	out := callTool(t, s, "search_files", `{"query":"code-log, background"}`)
	if !strings.Contains(out, "No exact matches") || !strings.Contains(out, "have all the words code-log, background") || !strings.Contains(out, "1/app.css:2: .code-log pre") {
		t.Fatal(out)
	}
	out = callTool(t, s, "search_files", `{"query":"codelog"}`)
	if !strings.Contains(out, "spaces and punctuation are left out") || !strings.Contains(out, "1/app.css:2:") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "search_files", `{"query":"nothing like this"}`); !strings.Contains(out, "(1 file searched)") || !strings.Contains(out, "Try fewer") {
		t.Fatal(out)
	}
}

func TestSearchCapsLongResults(t *testing.T) {
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "item %d\n", i)
	}
	files := map[string]string{"a.txt": many.String()}
	for i := range 70 {
		files[fmt.Sprintf("more/f%02d.txt", i)] = "item\n"
	}
	s, _ := project(t, files)
	out := callTool(t, s, "search_files", `{"query":"item"}`)
	if !strings.HasPrefix(out, "100 matches in 71 files.") || !strings.Contains(out, "…and 18 more in this file") || !strings.Contains(out, "Also in: 1/more/f48.txt (1)") ||
		!strings.Contains(out, "and 2 more files") || !strings.Contains(out, "Showing 60 of 100") {
		t.Fatal(out)
	}
	if strings.Contains(out, "- ") {
		t.Fatal("context shown for many matches: " + out)
	}
}

func TestFindAndListFiles(t *testing.T) {
	s, _ := project(t, map[string]string{
		"src/app.css":          "a\nb\n",
		"src/App.tsx":          "x",
		"src/parts/Button.tsx": "x\n",
		"node_modules/x/a.css": "x",
		".env":                 "SECRET=1",
		"image.png":            "\x89PNG\x00\x00",
	})
	if out := callTool(t, s, "find_files", `{"pattern":"*.css"}`); out != "1 match:\n1/src/app.css (2 lines)" {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"app"}`); !strings.Contains(out, "1/src/App.tsx (1 line)") || !strings.Contains(out, "1/src/app.css") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"src/**/*.tsx"}`); !strings.Contains(out, "2 matches") || !strings.Contains(out, "1/src/parts/Button.tsx") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"*.{css,png}","path":"1"}`); !strings.Contains(out, "1/image.png (6 bytes, not text)") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"parts"}`); !strings.Contains(out, "1/src/parts/") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"nope"}`); !strings.Contains(out, "Nothing is named like") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "find_files", `{"pattern":"*"}`); strings.Contains(out, ".env") || strings.Contains(out, "node_modules") {
		t.Fatal("found hidden files: " + out)
	}
	out := callTool(t, s, "list_files", `{"path":"1"}`)
	if !strings.Contains(out, "1 holds 1 folder and 1 file:\nsrc/\nimage.png") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "list_files", `{"path":"1/src"}`); !strings.Contains(out, "app.css (2 lines)") || !strings.Contains(out, "parts/") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "list_files", `{"path":"1/src/app.css"}`); !strings.Contains(out, "that is a file") {
		t.Fatal(out)
	}
}
