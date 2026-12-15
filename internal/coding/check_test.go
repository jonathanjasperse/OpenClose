package coding

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestChecksFindSyntaxErrors(t *testing.T) {
	s, _ := project(t, map[string]string{
		"ok.go":                 "package main\n\nfunc main() {}\n",
		"bad.go":                "package main\n\nfunc main() {\n\tx := \n}\n",
		"bad.json":              "{\n  \"a\": 1,\n}\n",
		"short.json":            "{\n  \"a\": [1, 2\n",
		"package.json":          "{\n  // comment\n  \"a\": 1\n}\n",
		"tsconfig.json":         "{\n  // comments are fine here\n  \"compilerOptions\": { \"strict\": true, },\n}\n",
		"bom.json":              "\uFEFF{\"a\": 1}",
		"ok.ts":                 "export const a: number = 1;\n",
		"bad.ts":                "const a: number = ;\n",
		"bad.tsx":               "export function A() {\n  return <div>{a</div>;\n}\n",
		"react.js":              "export const A = () => <div>hi</div>;\n",
		"bad.js":                "function f() {\n  return 1;\n",
		"bad.jsx":               "const a = <div>hi</span>;\n",
		"bad.css":               ".a { color: red;\n.b { color: blue; }\n",
		"typo.css":              ".a { colr: red; }\n",
		"page.html":             "<html>\n<body>\n<div class=\"a\">\n  <section>\n</div>\n<script>\nlet x = ;\n</script>\n<style>.a { color: red; }</style>\n</body>\n</html>\n",
		"fine.html":             "<!doctype html>\n<p>One\n<p>Two\n<ul><li>a<li>b</ul>\n<img src=\"x.png\">\n<script type=\"text/template\">{{ x }</script>\n",
		"icon.svg":              "<svg xmlns=\"http://www.w3.org/2000/svg\">\n  <path d=\"M0 0\">\n</svg>\n",
		"ok.svg":                "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\"><path d=\"M0 0\"/></svg>\n",
		"notes.md":              "# Notes\n",
		".vscode/settings.json": "{\n  \"a\": 1, // why\n}\n",
	})
	cases := map[string][]string{
		"ok.go":                 {"1/ok.go has no syntax errors (Go)"},
		"bad.go":                {"1 syntax error", "Line 5, column 1: expected operand"},
		"bad.json":              {"Line 3, column 1", "Remove the comma before it"},
		"short.json":            {"ends too soon"},
		"package.json":          {"Line 2, column 3", "can't have comments"},
		"tsconfig.json":         {"no syntax errors (JSON with comments)"},
		".vscode/settings.json": {"no syntax errors (JSON with comments)"},
		"bom.json":              {"no syntax errors (JSON)"},
		"ok.ts":                 {"no syntax errors (TypeScript)"},
		"bad.ts":                {"Line 1, column 19: Unexpected \";\"", "     1\tconst a: number = ;"},
		"bad.tsx":               {"(TypeScript with JSX)", "Line 2"},
		"react.js":              {"no syntax errors (JavaScript with JSX)"},
		"bad.js":                {"Line 3", "Unexpected end of file"},
		"bad.jsx":               {"does not match opening \"div\" tag"},
		"bad.css":               {"(CSS)", "Expected \"}\" to go with \"{\""},
		"typo.css":              {"no syntax errors (CSS), but look at these", "\"colr\" is not a known CSS property"},
		"page.html":             {"1 syntax error (HTML)", "Line 7, column 9: Unexpected \";\"", "</div> closes the <div> from line 3, but the <section> from line 4 inside it isn't closed first"},
		"fine.html":             {"no syntax errors (HTML)."},
		"icon.svg":              {"(XML)", "Line 3: element <path> closed by </svg>"},
		"ok.svg":                {"no syntax errors (XML)"},
		"notes.md":              {"There is no syntax check for .md files"},
	}
	for file, wants := range cases {
		out := callTool(t, s, "check_file", `{"path":"1/`+file+`"}`)
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Fatalf("%s: missing %q in\n%s", file, want, out)
			}
		}
	}
}

// Python and TOML are checked by the app's own Python, which tests find in
// build/deps once the bundled engines are fetched.
func TestPythonAndTOMLChecks(t *testing.T) {
	deps, _ := filepath.Abs(filepath.Join("..", "..", "build", "deps", runtime.GOOS+"-"+runtime.GOARCH))
	if _, err := os.Stat(filepath.Join(deps, "searxng")); err != nil {
		t.Skip("the bundled Python isn't fetched")
	}
	t.Setenv("OPENCLOSE_RESOURCES_DIR", deps)
	s, _ := project(t, map[string]string{
		"ok.py":      "import os\n\ndef main():\n    print(os.getcwd())\n",
		"bad.py":     "def main(:\n    pass\n",
		"run.py":     "open('ran.txt', 'w').write('x')\nraise SystemExit(3)\n",
		"ok.toml":    "[server]\nport = 80\n",
		"bad.toml":   "[server]\nport = \n",
		"tabs.py":    "if True:\n\tx = 1\n        y = 2\n",
		"unicode.py": "name = \"Zoë\" # ünïcödé\n",
	})
	cases := map[string]string{
		"ok.py":      "no syntax errors (Python)",
		"bad.py":     "Line 1, column 10",
		"run.py":     "no syntax errors (Python)",
		"ok.toml":    "no syntax errors (TOML)",
		"bad.toml":   "Line 2, column 8",
		"tabs.py":    "Line 3",
		"unicode.py": "no syntax errors (Python)",
	}
	for file, want := range cases {
		if out := callTool(t, s, "check_file", `{"path":"1/`+file+`"}`); !strings.Contains(out, want) {
			t.Fatalf("%s: missing %q in\n%s", file, want, out)
		}
	}
	// Checking never runs the code.
	if _, err := os.Stat("ran.txt"); err == nil {
		t.Fatal("the checked file was run")
	}
}
