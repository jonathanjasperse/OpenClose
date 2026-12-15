package coding

// outline_file: the parts of a file and the lines they start on, so a model
// can go straight to the lines it needs in a long file. Go is read with Go's
// own parser and CSS by following its braces; other languages are recognized
// line by line, which is good enough to find one's way around.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// part is one entry of an outline.
type part struct {
	line, indent int // indent is in columns; depth is worked out from it
	text         string
}

// A rule finds parts line by line. Group 1 is the indentation, group 2 what
// to show.
type rule struct {
	re   *regexp.Regexp
	skip map[string]bool // names that look like parts but aren't (if, for…)
}

func rules(patterns ...string) []rule {
	out := make([]rule, len(patterns))
	for i, p := range patterns {
		out[i] = rule{re: regexp.MustCompile(p)}
	}
	return out
}

var keywords = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true, "else": true, "function": true, "do": true, "try": true, "with": true, "new": true, "typeof": true, "sizeof": true, "foreach": true, "using": true, "lock": true}

var (
	jsRules = append(rules(
		`^(\s*)(?:export\s+)?(?:default\s+)?((?:async\s+)?function\s*\*?\s*[A-Za-z_$][\w$]*)`,
		`^(\s*)(?:export\s+)?(?:default\s+)?((?:abstract\s+)?class\s+[A-Za-z_$][\w$]*)`,
		`^(\s*)(?:export\s+)?(?:declare\s+)?((?:interface|type|enum|namespace|module)\s+[A-Za-z_$][\w$.]*)`,
		`^()(?:export\s+)?((?:const|let|var)\s+[A-Za-z_$][\w$]*)`,
		`^(\s+)((?:const|let)\s+[A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::\s*[^=]+)?=>`,
		`^(\s*)(?:export\s+default\s+|module\.exports\s*=\s*)()`,
	), rule{re: regexp.MustCompile(`^(\s+)(?:(?:public|private|protected|static|async|readonly|override|get|set)\s+)*([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*\([^)]*\)\s*(?::\s*[^{=]+)?\{\s*$`), skip: keywords})
	pyRules = rules(
		`^(\s*)((?:async\s+)?def\s+\w+)`,
		`^(\s*)(class\s+\w+)`,
		`^()([A-Z][A-Z0-9_]{2,})\s*(?::[^=]+)?=`,
	)
	rustRules = rules(`^(\s*)((?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(?:fn|struct|enum|trait|impl|mod|type|const|static|macro_rules!)\s*[^{;(=]*)`)
	cRules    = append(rules(
		`^(\s*)((?:template\s*<[^>]*>\s*)?(?:class|struct|namespace|enum(?:\s+class)?|union)\s+[A-Za-z_]\w*)`,
		`^()(#define\s+[A-Za-z_]\w*)`,
	), rule{re: regexp.MustCompile(`^(\s*)(?:[\w:*&<>,~]+\s+)+\**&?([A-Za-z_~][\w:~]*)\s*\([^;]*\)\s*(?:const)?\s*(?:override|noexcept)?\s*\{?\s*$`), skip: keywords})
	classRules = append(rules(
		`^(\s*)((?:(?:public|private|protected|internal|static|final|abstract|sealed|open|data|override|partial|async|virtual|readonly|export|inline)\s+)*(?:class|interface|enum|record|struct|object|trait|protocol|extension|fun|func|def|namespace|impl)\s+[A-Za-z_][\w<>.,?]*)`,
	), rule{re: regexp.MustCompile(`^(\s+)(?:(?:public|private|protected|internal|static|final|abstract|override|async|virtual|sealed|synchronized|suspend)\s+)+[\w<>\[\],.?]+\s+([A-Za-z_]\w*)\s*\(`), skip: keywords})
	scriptRules = rules(
		`^(\s*)((?:(?:public|private|protected|static|abstract|final|local|export)\s+)*(?:function|def|class|module|interface|trait|sub|proc|defmodule|defp|defn|fn)\s+[A-Za-z_][\w.:!?-]*)`,
		`^(\s*)([A-Za-z_][\w-]*)\s*\(\)\s*\{`,
		`^(\s*)([\w.]+)\s*<-\s*function`,
	)
	sqlRules  = rules(`(?i)^(\s*)(create\s+(?:or\s+replace\s+)?(?:table|view|function|procedure|index|trigger|type)\s+[^\s(]+)`)
	mdRule    = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	htmlRules = rules(
		`^(\s*)<(h[1-6])[^>]*>(.*?)</h[1-6]>`,
		`^(\s*)<((?:section|header|footer|nav|main|form|article|aside|template|script|style|dialog|table)\b[^>]*)>`,
		`^(\s*)<(\w+[^>]*\sid=["'][^"']+["'][^>]*)>`,
	)
	jsonRule  = regexp.MustCompile(`^(\s*)"([^"]+)"\s*:`)
	yamlRule  = regexp.MustCompile(`^(\s*)([\w.\-/"' ]+?):(?:\s|$)`)
	tomlRule  = regexp.MustCompile(`^\s*\[\[?([^\]]+)\]\]?`)
	tomlKey   = regexp.MustCompile(`^([\w.\-]+)\s*=`)
	htmlAttrs = regexp.MustCompile(`\s(id|class)=["']([^"']*)["']`)
)

// outlineFile lists a file's parts with their line numbers.
func outlineFile(root *os.Root, index int, rel string, budget int) (string, error) {
	text, _, err := read(root, rel)
	if err != nil {
		return "", err
	}
	name := modelPath(index, rel)
	lines := fileLines(text)
	if len(lines) == 0 {
		return name + " is empty.", nil
	}
	kind, parts := outline(rel, text, lines)
	if kind == "" {
		return "", fmt.Errorf("there is no outline for this kind of file. Use read_file, or search_files to find a line")
	}
	size := count(len(lines), "line", "lines")
	if len(parts) == 0 {
		return fmt.Sprintf("%s (%s, %s) has no parts to list. Use read_file.", name, kind, size), nil
	}
	return renderOutline(fmt.Sprintf("Outline of %s (%s, %s). Each part is shown after its line number:\n", name, kind, size), parts, budget), nil
}

// renderOutline writes the parts one per line, indented by depth. When that
// is too long for the budget, parts of the same depth share a line.
func renderOutline(head string, parts []part, budget int) string {
	// Depth comes from indentation, counted in the file's own indent step.
	step := 0
	for _, p := range parts {
		if p.indent > 0 && (step == 0 || p.indent < step) {
			step = p.indent
		}
	}
	depth := func(p part) int {
		if step == 0 {
			return 0
		}
		return min(p.indent/step, 6)
	}
	var b strings.Builder
	b.WriteString(head)
	for _, p := range parts {
		fmt.Fprintf(&b, "%6d  %s%s\n", p.line, strings.Repeat("  ", depth(p)), p.text)
	}
	if b.Len() <= budget {
		return b.String()
	}
	b.Reset()
	b.WriteString(head)
	line, lineDepth := "", -1
	flush := func() {
		if line != "" {
			b.WriteString(line + "\n")
		}
		line = ""
	}
	for i, p := range parts {
		d := depth(p)
		item := fmt.Sprintf("%d %s", p.line, shorten(p.text, 0, 48))
		if d != lineDepth || len(line)+len(item) > 150 {
			flush()
			line, lineDepth = strings.Repeat("  ", d)+item, d
		} else {
			line += " · " + item
		}
		if b.Len()+len(line) > budget-200 {
			flush()
			fmt.Fprintf(&b, "[outline cut short; %s from line %d not shown. Use read_file from there, or search_files for a name]\n", count(len(parts)-i, "part", "parts"), p.line)
			return b.String()
		}
	}
	flush()
	return b.String()
}

// outline finds a file's parts. kind names the language, "" when unknown.
func outline(rel, text string, lines []string) (string, []part) {
	switch ext := strings.ToLower(filepath.Ext(rel)); ext {
	case ".go":
		return "Go", goOutline(text)
	case ".css", ".scss", ".less":
		return "CSS", cssOutline(text)
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		return "JavaScript/TypeScript", byRules(lines, jsRules, "//")
	case ".py", ".pyw", ".pyi":
		return "Python", byRules(lines, pyRules, "#")
	case ".md", ".markdown", ".mdx":
		return "Markdown", mdOutline(lines)
	case ".html", ".htm", ".vue", ".svelte":
		return "HTML", htmlOutline(lines)
	case ".json", ".jsonc":
		return "JSON", keysOutline(lines, jsonRule, 2, `"%s"`)
	case ".yaml", ".yml":
		return "YAML", keysOutline(lines, yamlRule, 1, "%s")
	case ".toml", ".ini", ".cfg", ".conf", ".properties":
		return "settings", tomlOutline(lines)
	case ".rs":
		return "Rust", byRules(lines, rustRules, "//")
	case ".c", ".h", ".cpp", ".hpp", ".cc", ".cxx", ".hh", ".m", ".mm":
		return "C/C++", byRules(lines, cRules, "//")
	case ".java", ".kt", ".kts", ".cs", ".swift", ".scala", ".dart", ".groovy":
		return "code", byRules(lines, classRules, "//")
	case ".php", ".rb", ".lua", ".sh", ".bash", ".zsh", ".ps1", ".psm1", ".r", ".jl", ".ex", ".exs", ".pl", ".pm":
		return "script", byRules(lines, scriptRules, "#")
	case ".sql":
		return "SQL", byRules(lines, sqlRules, "--")
	}
	return "", nil
}

func goOutline(text string) []part {
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "file.go", text, parser.SkipObjectResolution)
	if f == nil {
		return nil
	}
	var out []part
	at := func(p token.Pos) int { return fset.Position(p).Line }
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := "func " + d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				name = "func (" + typeName(d.Recv.List[0].Type) + ") " + d.Name.Name
			}
			out = append(out, part{line: at(d.Pos()), text: name})
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			var names []string
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					kind := ""
					switch sp.Type.(type) {
					case *ast.StructType:
						kind = " struct"
					case *ast.InterfaceType:
						kind = " interface"
					}
					out = append(out, part{line: at(sp.Pos()), text: "type " + sp.Name.Name + kind})
				case *ast.ValueSpec:
					for _, n := range sp.Names {
						names = append(names, n.Name)
					}
				}
			}
			if len(names) > 0 {
				shown := names
				if len(shown) > 6 {
					shown = append(shown[:6:6], fmt.Sprintf("and %d more", len(names)-6))
				}
				out = append(out, part{line: at(d.Pos()), text: d.Tok.String() + " " + strings.Join(shown, ", ")})
			}
		}
	}
	return out
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return "*" + typeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	}
	return "?"
}

// cssOutline follows braces: each rule's selector, each @media or other
// block, and comments between rules, which often name a section. Comments
// inside a rule are left out.
func cssOutline(text string) []part {
	var out []part
	var blocks []bool // the open blocks: true for an @ block that holds rules
	betweenRules := func() bool {
		for _, at := range blocks {
			if !at {
				return false
			}
		}
		return true
	}
	line := 1
	var sel strings.Builder
	selLine := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\n':
			line++
			if sel.Len() > 0 {
				sel.WriteByte(' ')
			}
		case strings.HasPrefix(text[i:], "/*"):
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				end = len(text) - i - 2
			}
			body := text[i+2 : i+2+end]
			if strings.TrimSpace(sel.String()) == "" && betweenRules() {
				// The first line with words: banners like /* ===== */ have none.
				for _, l := range strings.Split(body, "\n") {
					if l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "*=-#~_/ ")); strings.IndexFunc(l, func(r rune) bool { return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }) >= 0 {
						out = append(out, part{line: line + strings.Count(body[:strings.Index(body, l)], "\n"), indent: len(blocks) * 2, text: "/* " + shorten(l, 0, 70) + " */"})
						break
					}
				}
			}
			line += strings.Count(body, "\n")
			i += 2 + end + 1
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(text) && text[j] != c && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			if sel.Len() == 0 {
				selLine = line
			}
			sel.WriteString(text[i:min(j+1, len(text))])
			i = j
		case c == '{':
			s := strings.Join(strings.Fields(sel.String()), " ")
			if s != "" && len(blocks) < 4 {
				out = append(out, part{line: selLine, indent: len(blocks) * 2, text: s})
			}
			blocks = append(blocks, strings.HasPrefix(s, "@"))
			sel.Reset()
		case c == '}':
			if len(blocks) > 0 {
				blocks = blocks[:len(blocks)-1]
			}
			sel.Reset()
		case c == ';':
			sel.Reset()
		default:
			if sel.Len() == 0 && (c == ' ' || c == '\t' || c == '\r') {
				continue
			}
			if sel.Len() == 0 {
				selLine = line
			}
			sel.WriteByte(c)
		}
	}
	return out
}

// byRules finds parts line by line, skipping comment lines.
func byRules(lines []string, rs []rule, comment string) []part {
	var out []part
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, comment) || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "/*") {
			continue
		}
		for _, r := range rs {
			m := r.re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			label := strings.Join(strings.Fields(m[2]), " ")
			if label == "" {
				label = strings.TrimSpace(shorten(trimmed, 0, 60))
			}
			if r.skip[strings.Fields(label)[0]] {
				continue
			}
			out = append(out, part{line: i + 1, indent: indentOf(m[1]), text: shorten(label, 0, 90)})
			break
		}
	}
	return out
}

func indentOf(s string) int {
	n := 0
	for _, r := range s {
		if r == '\t' {
			n += 4
		} else {
			n++
		}
	}
	return n
}

func mdOutline(lines []string) []part {
	var out []part
	fenced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if m := mdRule.FindStringSubmatch(line); m != nil && !fenced {
			out = append(out, part{line: i + 1, indent: (len(m[1]) - 1) * 2, text: m[1] + " " + m[2]})
		}
	}
	return out
}

func htmlOutline(lines []string) []part {
	var out []part
	for i, line := range lines {
		for j, r := range htmlRules {
			m := r.re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			label := ""
			if j == 0 {
				label = m[2] + " " + regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[3], "")
			} else {
				tag := strings.Fields(m[2])[0]
				label = tag
				for _, a := range htmlAttrs.FindAllStringSubmatch(m[2], -1) {
					if a[1] == "id" {
						label += "#" + a[2]
					} else if fields := strings.Fields(a[2]); len(fields) > 0 {
						label += "." + strings.Join(fields, ".")
					}
				}
			}
			out = append(out, part{line: i + 1, indent: indentOf(m[1]), text: shorten(label, 0, 90)})
			break
		}
	}
	return out
}

// keysOutline lists keys down to a few levels, for JSON and YAML.
func keysOutline(lines []string, re *regexp.Regexp, levels int, format string) []part {
	var raw []part
	step := 0
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") || strings.HasPrefix(t, "-") || strings.HasPrefix(t, "//") {
			continue
		}
		if m := re.FindStringSubmatch(line); m != nil {
			w := indentOf(m[1])
			if w > 0 && (step == 0 || w < step) {
				step = w
			}
			raw = append(raw, part{line: i + 1, indent: w, text: fmt.Sprintf(format, strings.Trim(m[2], `"' `))})
		}
	}
	// The outermost keys of a JSON file are indented once; keep those and
	// the levels below them.
	base := -1
	for _, p := range raw {
		if base < 0 || p.indent < base {
			base = p.indent
		}
	}
	var out []part
	for _, p := range raw {
		if step == 0 || (p.indent-base)/step < levels {
			p.indent -= base
			out = append(out, p)
		}
	}
	return out
}

func tomlOutline(lines []string) []part {
	var sections, keys []part
	for i, line := range lines {
		if m := tomlRule.FindStringSubmatch(line); m != nil {
			sections = append(sections, part{line: i + 1, text: "[" + strings.TrimSpace(m[1]) + "]"})
		} else if m := tomlKey.FindStringSubmatch(line); m != nil {
			keys = append(keys, part{line: i + 1, text: m[1]})
		}
	}
	if len(sections) > 0 {
		return sections
	}
	return keys
}
