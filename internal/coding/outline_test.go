package coding

import (
	"fmt"
	"strings"
	"testing"
)

func TestOutlines(t *testing.T) {
	s, _ := project(t, map[string]string{
		"app.css":   "/* Chat list\n   and more */\n.chat-row,\n.chat-row:hover {\n  color: white;\n}\n@media (max-width: 600px) {\n  .chat-row { display: none; }\n}\n.a::after { content: \"{\"; }\n",
		"main.go":   "package main\n\nimport \"fmt\"\n\ntype Server struct{}\n\nconst limit = 3\n\nfunc (s *Server) Start() {}\n\nfunc main() { fmt.Println() }\n",
		"App.tsx":   "import React from \"react\";\n\nexport interface Props {\n  name: string;\n}\n\nexport function App({ name }: Props) {\n  const pick = (x: string) => x;\n  if (name) {\n  }\n  return <div />;\n}\n\nexport const Small = () => <span />;\n\nclass Store {\n  load(id: string): void {\n  }\n}\n",
		"README.md": "# Title\n\n```\n# not a heading\n```\n\n## Install\n\n### Windows\n",
		"conf.json": "{\n  \"name\": \"x\",\n  \"scripts\": {\n    \"build\": \"go build\",\n    \"deep\": {\n      \"hidden\": 1\n    }\n  }\n}\n",
		"page.html": "<html>\n<body>\n  <header class=\"top bar\">\n    <h1>Hello <b>you</b></h1>\n  </header>\n  <div id=\"app\"></div>\n</body>\n</html>\n",
		"tool.py":   "import os\n\nLIMIT = 3\n\nclass Tool:\n    def run(self):\n        pass\n\nasync def main():\n    pass\n",
		"notes.txt": "plain",
	})
	cases := map[string][]string{
		"app.css":   {"     1  /* Chat list */", "     3  .chat-row, .chat-row:hover", "     7  @media (max-width: 600px)", "     8    .chat-row", "    10  .a::after"},
		"main.go":   {"     5  type Server struct", "     7  const limit", "     9  func (*Server) Start", "    11  func main"},
		"App.tsx":   {"     3  interface Props", "     7  function App", "     8    const pick", "    14  const Small", "    16  class Store", "    17    load"},
		"README.md": {"     1  # Title", "     7    ## Install", "     9      ### Windows"},
		"conf.json": {`     2  "name"`, `     3  "scripts"`, `     4    "build"`},
		"page.html": {"     3    header.top.bar", "     4      h1 Hello you", "     6    div#app"},
		"tool.py":   {"     3  LIMIT", "     5  class Tool", "     6    def run", "     9  async def main"},
	}
	for file, wants := range cases {
		out := callTool(t, s, "outline_file", `{"path":"1/`+file+`"}`)
		for _, want := range wants {
			if !strings.Contains(out, want+"\n") {
				t.Fatalf("%s: missing %q in\n%s", file, want, out)
			}
		}
		if strings.Contains(out, "not a heading") || strings.Contains(out, `"hidden"`) || strings.Contains(out, "  if") {
			t.Fatalf("%s: listed too much:\n%s", file, out)
		}
	}
	if out := callTool(t, s, "outline_file", `{"path":"1/notes.txt"}`); !strings.Contains(out, "no outline for this kind of file") {
		t.Fatal(out)
	}
}

func TestLongOutlinesShareLines(t *testing.T) {
	var css strings.Builder
	for i := range 900 {
		fmt.Fprintf(&css, ".rule-number-%d { color: red; }\n", i)
	}
	s, _ := project(t, map[string]string{"big.css": css.String()})
	s.Budget = 6000
	out := callTool(t, s, "outline_file", `{"path":"1/big.css"}`)
	if len(out) > 6000 || !strings.Contains(out, "1 .rule-number-0 · 2 .rule-number-1") || !strings.Contains(out, "outline cut short") {
		t.Fatal(len(out), out[:min(len(out), 400)])
	}
}

func TestCSSOutlineSkipsCommentsInsideRules(t *testing.T) {
	parts := cssOutline("/* ==========\n   Buttons\n   ========== */\n:root {\n  --bg: #000; /* canvas */\n}\n@media (x) {\n  /* Small screens */\n  .a { b: c; }\n}\n")
	var got []string
	for _, p := range parts {
		got = append(got, fmt.Sprintf("%d %s", p.line, p.text))
	}
	if strings.Join(got, "|") != "2 /* Buttons */|4 :root|7 @media (x)|8 /* Small screens */|9 .a" {
		t.Fatal(got)
	}
}
