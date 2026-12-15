package coding

// check_file: finds syntax errors without running anything. Go and XML use
// Go's own parsers, JSON is read strictly (with comments allowed in the files
// whose tools allow them), JavaScript, TypeScript and CSS go through esbuild,
// and Python and TOML through the app's own Python, which only parses them.

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/evanw/esbuild/pkg/api"

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/search"
)

// problem is one error or warning, at a line and column counted from 1. Line
// 0 means the whole file.
type problem struct {
	line, col int
	msg       string
}

const maxProblems = 10

// checkFile checks one file and reports what it found.
func checkFile(root *os.Root, index int, rel string) (string, error) {
	text, _, err := read(root, rel)
	if err != nil {
		return "", err
	}
	text = strings.TrimPrefix(text, "\uFEFF")
	name := modelPath(index, rel)
	kind, errs, warns, err := checkText(rel, text)
	if err != nil {
		return "", err
	}
	errs = firstPerLine(errs) // one mistake often makes several errors on its line
	if kind == "" {
		return fmt.Sprintf("There is no syntax check for %s files. Read the lines you changed again to check them.", strings.ToLower(path.Ext(rel))), nil
	}
	return report(name, kind, fileLines(text), errs, warns), nil
}

// checkText checks a file's text by its name. kind is "" when there is no
// check for that kind of file.
func checkText(rel, text string) (kind string, errs, warns []problem, err error) {
	base := strings.ToLower(path.Base(rel))
	switch ext := strings.ToLower(path.Ext(rel)); ext {
	case ".go":
		return "Go", goCheck(text), nil, nil
	case ".json", ".jsonc", ".code-workspace", ".babelrc", ".swcrc":
		if comments(rel) {
			return "JSON with comments", jsonCheck(text, true), nil, nil
		}
		return "JSON", jsonCheck(text, false), nil, nil
	case ".js", ".mjs", ".cjs":
		errs, warns := esCheck(text, api.LoaderJS)
		if len(errs) > 0 {
			// Many React projects put JSX in .js files.
			if jsxErrs, jsxWarns := esCheck(text, api.LoaderJSX); len(jsxErrs) == 0 {
				return "JavaScript with JSX", nil, jsxWarns, nil
			}
		}
		return "JavaScript", errs, warns, nil
	case ".jsx":
		errs, warns := esCheck(text, api.LoaderJSX)
		return "JavaScript with JSX", errs, warns, nil
	case ".ts", ".mts", ".cts":
		errs, warns := esCheck(text, api.LoaderTS)
		return "TypeScript", errs, warns, nil
	case ".tsx":
		errs, warns := esCheck(text, api.LoaderTSX)
		return "TypeScript with JSX", errs, warns, nil
	case ".css":
		errs, warns := esCheck(text, api.LoaderCSS)
		return "CSS", errs, warns, nil
	case ".html", ".htm":
		errs, warns := htmlCheck(text)
		return "HTML", errs, warns, nil
	case ".xml", ".svg", ".xhtml", ".plist", ".xaml", ".csproj", ".vbproj", ".fsproj", ".props", ".targets", ".resx", ".xsd", ".xsl", ".xslt", ".rss", ".atom", ".storyboard", ".xib", ".kml", ".gpx", ".drawio":
		return "XML", xmlCheck(text), nil, nil
	case ".py", ".pyw", ".pyi":
		errs, err := pythonCheck("python", base, text)
		return "Python", errs, nil, err
	case ".toml":
		errs, err := pythonCheck("toml", base, text)
		return "TOML", errs, nil, err
	}
	return "", nil, nil, nil
}

// firstPerLine keeps the first problem on each line.
func firstPerLine(list []problem) []problem {
	var out []problem
	seen := map[int]bool{}
	for _, p := range list {
		if p.line > 0 && seen[p.line] {
			continue
		}
		seen[p.line] = true
		out = append(out, p)
	}
	return out
}

// report writes the problems out, each with the line it is on.
func report(name, kind string, lines []string, errs, warns []problem) string {
	var b strings.Builder
	write := func(list []problem) {
		for i, p := range list {
			if i == maxProblems {
				fmt.Fprintf(&b, "…and %d more.\n", len(list)-maxProblems)
				break
			}
			if p.line < 1 {
				b.WriteString(p.msg + "\n")
				continue
			}
			fmt.Fprintf(&b, "Line %d", p.line)
			if p.col > 0 {
				fmt.Fprintf(&b, ", column %d", p.col)
			}
			b.WriteString(": " + p.msg + "\n")
			if p.line <= len(lines) {
				if t := strings.TrimRight(lines[p.line-1], " \t"); strings.TrimSpace(t) != "" {
					fmt.Fprintf(&b, "%6d\t%s\n", p.line, shorten(t, max(p.col-1, 0), 160))
				}
			}
		}
	}
	switch {
	case len(errs) > 0:
		fmt.Fprintf(&b, "%s has %s (%s):\n", name, count(len(errs), "syntax error", "syntax errors"), kind)
		write(errs)
		b.WriteString("Fix the first one first: later errors often come from it.\n")
	case len(warns) > 0:
		fmt.Fprintf(&b, "%s has no syntax errors (%s), but look at these:\n", name, kind)
	default:
		fmt.Fprintf(&b, "%s has no syntax errors (%s). This checks syntax only: it doesn't run the code or check types and names.", name, kind)
		return b.String()
	}
	if len(warns) > 0 {
		if len(errs) > 0 {
			b.WriteString("Also look at these:\n")
		}
		write(warns)
	}
	return strings.TrimRight(b.String(), "\n")
}

func goCheck(text string) []problem {
	_, err := parser.ParseFile(token.NewFileSet(), "file.go", text, parser.AllErrors|parser.SkipObjectResolution)
	var list scanner.ErrorList
	if !errors.As(err, &list) {
		if err != nil {
			return []problem{{msg: err.Error()}}
		}
		return nil
	}
	var out []problem
	for _, e := range list {
		out = append(out, problem{e.Pos.Line, e.Pos.Column, e.Msg})
	}
	return out
}

// comments says whether a JSON file is one whose tools allow comments and
// commas after the last item, as tsconfig.json and VS Code's settings do.
func comments(rel string) bool {
	low := strings.ToLower(rel)
	base := path.Base(low)
	return strings.HasSuffix(low, ".jsonc") || strings.HasSuffix(low, ".code-workspace") ||
		strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "jsconfig") ||
		strings.Contains("/"+low, "/.vscode/") || strings.Contains("/"+low, "/.devcontainer") ||
		base == "devcontainer.json" || base == ".eslintrc.json" || base == ".babelrc" || base == ".swcrc" || base == "deno.json"
}

func jsonCheck(text string, loose bool) []problem {
	b := []byte(text)
	if loose {
		b = blankComments(b)
	}
	if strings.TrimSpace(text) == "" {
		return []problem{{msg: "The file is empty, which isn't valid JSON. It needs at least {} or []."}}
	}
	var v any
	err := json.Unmarshal(b, &v)
	var syn *json.SyntaxError
	if !errors.As(err, &syn) {
		if err != nil {
			return []problem{{msg: err.Error()}}
		}
		return nil
	}
	at := int(syn.Offset) - 1 // the offset is just past the bad character
	msg := syn.Error()
	if at >= len(b) || strings.Contains(msg, "unexpected end") {
		at = len(bytes.TrimRight(b, " \t\r\n")) - 1
		msg = "the file ends too soon: a closing }, ] or quote may be missing"
	} else {
		switch c := b[at]; {
		case c == '/':
			msg += ". Plain JSON files can't have comments"
		case (c == '}' || c == ']') && strings.Contains(msg, "looking for beginning"):
			msg += `. Remove the comma before it: JSON allows no comma after the last item`
		case c == '\'':
			msg += `. JSON needs "double quotes", not 'single quotes'`
		case strings.Contains(msg, "after object key:value pair") || strings.Contains(msg, "after array element"):
			msg += ". A comma may be missing before it"
		}
	}
	at = max(at, 0)
	line := bytes.Count(b[:at], []byte("\n")) + 1
	col := at - bytes.LastIndexByte(b[:at], '\n')
	return []problem{{line, col, msg}}
}

// blankComments turns // and /* */ comments, and commas just before a } or ],
// into spaces, so a strict reader can check the rest. Positions don't move.
func blankComments(b []byte) []byte {
	out := append([]byte(nil), b...)
	inString := false
	for i := 0; i < len(out); i++ {
		c := out[i]
		switch {
		case inString:
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
		case c == '/' && i+1 < len(out) && out[i+1] == '/':
			for ; i < len(out) && out[i] != '\n'; i++ {
				out[i] = ' '
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '*':
			end := bytes.Index(out[i+2:], []byte("*/"))
			stop := len(out)
			if end >= 0 {
				stop = i + 2 + end + 2
			}
			for ; i < stop; i++ {
				if out[i] != '\n' {
					out[i] = ' '
				}
			}
			i--
		}
	}
	// Commas after the last item.
	for i := 0; i < len(out); i++ {
		if out[i] != ',' {
			continue
		}
		j := i + 1
		for j < len(out) && strings.IndexByte(" \t\r\n", out[j]) >= 0 {
			j++
		}
		if j < len(out) && (out[j] == '}' || out[j] == ']') && !insideString(out, i) {
			out[i] = ' '
		}
	}
	return out
}

// insideString says whether position at of JSON text is inside a string.
func insideString(b []byte, at int) bool {
	in := false
	for i := 0; i < at; i++ {
		if in && b[i] == '\\' {
			i++
		} else if b[i] == '"' {
			in = !in
		}
	}
	return in
}

// esCheck checks JavaScript, TypeScript or CSS with esbuild. It doesn't run
// anything or read other files.
func esCheck(text string, loader api.Loader) (errs, warns []problem) {
	r := api.Transform(text, api.TransformOptions{Loader: loader, Sourcefile: "file", LogLevel: api.LogLevelSilent})
	at := func(m api.Message) problem {
		p := problem{msg: m.Text}
		if m.Location != nil {
			p.line, p.col = m.Location.Line, m.Location.Column+1
		}
		for _, n := range m.Notes {
			if n.Location != nil && n.Location.Line != p.line && strings.Contains(n.Text, " here") {
				p.msg += fmt.Sprintf(" (%s line %d)", strings.TrimSuffix(strings.TrimSuffix(n.Text, ":"), " here"), n.Location.Line)
				break
			}
		}
		return p
	}
	for _, m := range r.Errors {
		errs = append(errs, at(m))
	}
	for _, m := range r.Warnings {
		switch m.ID {
		case "css-syntax-error":
			// Browsers skip broken CSS instead of stopping, but it is broken.
			errs = append(errs, at(m))
		case "this-is-undefined-in-esm", "commonjs-variable-in-esm", "unsupported-require-call", "unsupported-dynamic-import", "direct-eval", "package.json", "tsconfig.json", "empty-glob":
		default:
			warns = append(warns, at(m))
		}
	}
	return errs, warns
}

var (
	scriptBlock = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	styleBlock  = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style\s*>`)
	scriptType  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?([^"'\s>]+)`)
	htmlToken   = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][a-zA-Z0-9-]*)\b(?:[^>"']|"[^"]*"|'[^']*')*?(/?)>`)
)

// Elements that always need their closing tag. Others, such as <p> and <li>,
// may be left open, so they aren't checked.
var closed = map[string]bool{"div": true, "span": true, "section": true, "main": true, "header": true, "footer": true, "nav": true,
	"article": true, "aside": true, "form": true, "ul": true, "ol": true, "table": true, "button": true, "a": true, "label": true,
	"select": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "figure": true, "figcaption": true,
	"details": true, "summary": true, "dialog": true, "template": true, "textarea": true, "script": true, "style": true, "strong": true, "em": true}

// htmlCheck checks the scripts and styles inside a page, and that its main
// tags are closed in order. HTML forgives a lot, so tag problems are only
// pointed out, not called errors.
func htmlCheck(text string) (errs, warns []problem) {
	lineAt := func(i int) int { return strings.Count(text[:i], "\n") + 1 }
	for _, m := range scriptBlock.FindAllStringSubmatchIndex(text, -1) {
		attrs, body := text[m[2]:m[3]], text[m[4]:m[5]]
		if strings.TrimSpace(body) == "" {
			continue // empty, or it loads a file: <script src="…">
		}
		loader := api.LoaderJS
		if t := scriptType.FindStringSubmatch(attrs); t != nil {
			switch strings.ToLower(t[1]) {
			case "module", "text/javascript", "application/javascript":
			case "text/babel", "text/jsx":
				loader = api.LoaderJSX
			case "application/json", "importmap", "application/ld+json", "speculationrules":
				for _, p := range jsonCheck(body, false) {
					errs = append(errs, shift(p, lineAt(m[4])))
				}
				continue
			default:
				continue // a template or data, not a script
			}
		}
		e, w := esCheck(body, loader)
		for _, p := range e {
			errs = append(errs, shift(p, lineAt(m[4])))
		}
		for _, p := range w {
			warns = append(warns, shift(p, lineAt(m[4])))
		}
	}
	for _, m := range styleBlock.FindAllStringSubmatchIndex(text, -1) {
		e, w := esCheck(text[m[2]:m[3]], api.LoaderCSS)
		for _, p := range e {
			errs = append(errs, shift(p, lineAt(m[2])))
		}
		for _, p := range w {
			warns = append(warns, shift(p, lineAt(m[2])))
		}
	}
	// Page templates mix in their own tags, which would confuse the count.
	if !strings.Contains(text, "{%") && !strings.Contains(text, "{{") && !strings.Contains(text, "<?") {
		warns = append(warns, tagBalance(text, lineAt)...)
	}
	return errs, warns
}

// shift moves a problem found in a block of a page to its place in the page.
func shift(p problem, firstLine int) problem {
	if p.line > 0 {
		if p.line == 1 {
			p.col = 0 // the column on the page isn't known
		}
		p.line += firstLine - 1
	}
	return p
}

type openTag struct {
	name string
	line int
}

func tagBalance(text string, lineAt func(int) int) []problem {
	var out []problem
	var stack []openTag
	raw := "" // inside <script>, <style> or <textarea>, whose text isn't HTML
	for _, m := range htmlToken.FindAllStringSubmatchIndex(text, -1) {
		if m[4] < 0 {
			continue // a comment
		}
		end, name, self := text[m[2]:m[3]] == "/", strings.ToLower(text[m[4]:m[5]]), text[m[6]:m[7]] == "/"
		if raw != "" && !(end && name == raw) {
			continue
		}
		if !closed[name] || self {
			continue
		}
		line := lineAt(m[0])
		if !end {
			stack = append(stack, openTag{name, line})
			if name == "script" || name == "style" || name == "textarea" {
				raw = name
			}
			continue
		}
		raw = ""
		i := len(stack) - 1
		for i >= 0 && stack[i].name != name {
			i--
		}
		switch {
		case i < 0:
			out = append(out, problem{line, 0, fmt.Sprintf("</%s> has no <%s> before it to close", name, name)})
		case i < len(stack)-1:
			inner := stack[len(stack)-1]
			out = append(out, problem{line, 0, fmt.Sprintf("</%s> closes the <%s> from line %d, but the <%s> from line %d inside it isn't closed first", name, name, stack[i].line, inner.name, inner.line)})
			stack = stack[:i]
		default:
			stack = stack[:i]
		}
		if len(out) >= maxProblems {
			return out
		}
	}
	for _, t := range stack {
		out = append(out, problem{t.line, 0, fmt.Sprintf("<%s> is never closed with </%s>", t.name, t.name)})
	}
	return out
}

func xmlCheck(text string) []problem {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = true
	// The text is UTF-8 already, whatever its first line says.
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	elements := 0
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			var syn *xml.SyntaxError
			if errors.As(err, &syn) {
				return []problem{{syn.Line, 0, syn.Msg}}
			}
			return []problem{{msg: err.Error()}}
		}
		if _, ok := t.(xml.StartElement); ok {
			elements++
		}
	}
	if elements == 0 {
		return []problem{{msg: "There is no element in the file, so it isn't a complete XML document."}}
	}
	return nil
}

// The Python run by pythonCheck. It only parses the text it is given: it
// never runs or imports it.
const pythonChecker = `import sys
kind, name = sys.argv[1], sys.argv[2]
src = sys.stdin.buffer.read().decode("utf-8")
try:
    if kind == "toml":
        import tomllib
        tomllib.loads(src)
    else:
        import ast
        ast.parse(src, filename=name)
except SyntaxError as e:
    print(f"{e.lineno or 0}\t{e.offset or 0}\t{e.msg}")
except Exception as e:
    print(f"0\t0\t{e}")
`

// tomlAt finds "(at line 3, column 5)" in what Python's TOML reader says.
var tomlAt = regexp.MustCompile(`\s*\(at line (\d+), column (\d+)\)`)

// pythonCheck parses Python or TOML with the Python the app brings along.
func pythonCheck(kind, name, text string) ([]problem, error) {
	py := search.PythonPath()
	if !paths.Exists(py) {
		return nil, errors.New("Python and TOML files can't be checked right now, because the app's Python helper is missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-I", "-S", "-c", pythonChecker, kind, name)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONDONTWRITEBYTECODE=1")
	cmd.Stdin = strings.NewReader(text)
	procutil.Prepare(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("the check took too long")
	}
	if err != nil {
		return nil, errors.New("the check couldn't run")
	}
	var problems []problem
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "\t", 3)
		if len(parts) < 3 {
			continue
		}
		p := problem{msg: parts[2]}
		p.line, _ = strconv.Atoi(parts[0])
		p.col, _ = strconv.Atoi(parts[1])
		if m := tomlAt.FindStringSubmatch(p.msg); m != nil {
			p.line, _ = strconv.Atoi(m[1])
			p.col, _ = strconv.Atoi(m[2])
			p.msg = strings.Replace(p.msg, m[0], "", 1)
		}
		problems = append(problems, p)
	}
	return problems, nil
}
