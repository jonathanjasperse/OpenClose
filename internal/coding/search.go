package coding

// Finding things: list_files, find_files and search_files. Small models guess
// at names and wording, so these forgive case and punctuation, and when they
// find nothing they show what is closest instead of a bare "no matches".

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxShownHits = 60  // matching lines shown in one search
	maxFileHits  = 12  // matching lines shown per file
	maxFound     = 150 // names shown by one find
	maxKeptHits  = 600 // matching lines whose surroundings one search keeps
)

// scope is one place to look: a project's folder and where in it to start.
type scope struct {
	index int
	root  *os.Root
	start string // slash path inside the project, "." for all of it
	// view is set when root is the reply's copy, to visit only what the
	// project doesn't have.
	view *view
}

// scopes opens the places a find or search covers: the given path, or every
// active project when there is none, and after them the copies of those
// projects. Close them with closeAll.
func (s Session) scopes(path string) ([]scope, error) {
	if path == "" {
		var out []scope
		for i, id := range s.Folders {
			dir, err := Directory(id)
			if err != nil {
				continue
			}
			if root, err := os.OpenRoot(dir); err == nil {
				out = append(out, scope{index: i + 1, root: root, start: "."})
			}
		}
		if len(out) == 0 {
			return nil, missing
		}
		for _, sc := range out {
			if v := s.view(sc.index); v != nil {
				out = append(out, scope{sc.index, v.copy, ".", v})
			}
		}
		return out, nil
	}
	dir, rel, index, err := s.resolve(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, missing
	}
	var out []scope
	if _, err := root.Lstat(filepath.FromSlash(rel)); err == nil {
		out = append(out, scope{index: index, root: root, start: rel})
	} else {
		root.Close()
	}
	if v := s.view(index); v != nil {
		if _, err := v.copy.Lstat(filepath.FromSlash(rel)); err == nil && (len(out) > 0 || v.made(rel)) {
			out = append(out, scope{index, v.copy, rel, v})
		} else {
			v.close()
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("there is nothing at %s. Use find_files or list_files to see what is there", path)
	}
	return out, nil
}

func closeAll(ss []scope) {
	for _, s := range ss {
		if s.view != nil {
			s.view.close()
		} else {
			s.root.Close()
		}
	}
}

// Built or downloaded folders and files, not written by hand. Finds and
// searches skip them unless asked to look inside one.
func noisyDir(name string) bool {
	switch strings.ToLower(name) {
	case "dist", "coverage", ".cache", ".parcel-cache", ".turbo", ".gradle", ".idea", ".vs", "__snapshots__":
		return true
	}
	return false
}

func noisyFile(name string) bool {
	n := strings.ToLower(name)
	switch n {
	case "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "go.sum", "cargo.lock", "poetry.lock", "composer.lock", "gemfile.lock":
		return true
	}
	return strings.Contains(n, ".min.") || strings.HasSuffix(n, ".map")
}

// walk visits what the AI may see under a scope, in name order. visit gets
// the slash path inside the project.
func walk(ctx context.Context, sc scope, visit func(rel string, e fs.DirEntry) error) error {
	return fs.WalkDir(sc.root.FS(), sc.start, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if p == sc.start {
				return err
			}
			return nil // skip what can't be read
		}
		if p != sc.start {
			if excluded(e.Name()) || e.Type()&fs.ModeSymlink != 0 {
				if e.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if e.IsDir() && noisyDir(e.Name()) {
				return fs.SkipDir
			}
			if !e.IsDir() && noisyFile(e.Name()) {
				return nil
			}
			if sc.view != nil && e.IsDir() && sc.view.noise(p) {
				return fs.SkipDir
			}
		}
		// A folder that is in the project too can hold something made.
		if sc.view != nil && !sc.view.made(p) {
			return nil
		}
		return visit(p, e)
	})
}

// count says "1 file" or "3 files".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func sizeText(n int64) string {
	switch {
	case n < 1024:
		return count(int(n), "byte", "bytes")
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// about describes a file for listings: how many lines it has, or its size
// when it isn't text.
func about(root *os.Root, rel string, size int64) string {
	if size > maxText {
		return sizeText(size)
	}
	b, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		return sizeText(size)
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return sizeText(size) + ", not text"
	}
	n := bytes.Count(b, []byte("\n"))
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return count(n, "line", "lines")
}

// listFolder lists one folder: subfolders first, then files with their sizes.
// What only the reply's copy has is marked. v is nil when there is no copy.
func listFolder(root *os.Root, v *view, index int, rel string, budget int) (string, error) {
	type file struct {
		name string
		size int64
		from *os.Root
		mark string
	}
	var dirs, files []file
	add := func(from *os.Root, items []fs.DirEntry, mark string) {
		for _, e := range items {
			if excluded(e.Name()) || e.Type()&fs.ModeSymlink != 0 {
				continue
			}
			if mark != "" && (toolFolders[strings.ToLower(e.Name())] || !v.made(path.Join(rel, e.Name()))) {
				continue
			}
			if e.IsDir() {
				dirs = append(dirs, file{name: e.Name(), mark: mark})
			} else if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
				files = append(files, file{e.Name(), info.Size(), from, mark})
			}
		}
	}
	items, err := fs.ReadDir(root.FS(), rel)
	add(root, items, "")
	known := len(dirs) + len(files)
	if v != nil {
		made, _ := fs.ReadDir(v.copy.FS(), rel)
		add(v.copy, made, madeMark)
	}
	fromCopy := len(dirs)+len(files) > known
	if err != nil && !fromCopy {
		if info, e := root.Lstat(filepath.FromSlash(rel)); e == nil && !info.IsDir() || v.made(rel) {
			return "", errors.New("that is a file. Use read_file to read it")
		}
		return "", errors.New("there is no folder at that path. Use find_files to look for it")
	}
	byName := func(a, b file) int { return strings.Compare(a.name, b.name) }
	slices.SortStableFunc(dirs, byName)
	slices.SortStableFunc(files, byName)
	where := modelPath(index, rel)
	if len(dirs)+len(files) == 0 {
		return where + " is empty.", nil
	}
	var b strings.Builder
	if fromCopy {
		b.WriteString(madeNote + "\n")
	}
	fmt.Fprintf(&b, "%s holds %s and %s:\n", where, count(len(dirs), "folder", "folders"), count(len(files), "file", "files"))
	full := func(line string) bool {
		if b.Len()+len(line) > budget-100 {
			b.WriteString("[list cut short: use find_files to look for something specific]\n")
			return true
		}
		b.WriteString(line + "\n")
		return false
	}
	for _, d := range dirs {
		line := d.name + "/"
		if d.mark != "" {
			line += " (" + d.mark + ")"
		}
		if full(line) {
			return b.String(), nil
		}
	}
	for _, f := range files {
		// Lines are counted only for the files shown.
		what := about(f.from, path.Join(rel, f.name), f.size)
		if f.mark != "" {
			what += ", " + f.mark
		}
		if full(fmt.Sprintf("%s (%s)", f.name, what)) {
			break
		}
	}
	return b.String(), nil
}

// namePattern matches file names, or paths when it holds a slash.
type namePattern struct {
	re   *regexp.Regexp // for patterns with * ? or [
	word string         // for plain text, matched anywhere in the name
	full bool           // match the whole path, not just the name
}

type namePatterns []namePattern

var projectPrefix = regexp.MustCompile(`^\d+/`)

// parseNames reads patterns such as "*.css, app" or "src/**/*.{ts,tsx}".
func parseNames(s string) namePatterns {
	var out namePatterns
	depth := 0 // commas inside {} belong to the pattern
	for _, p := range strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '{':
			depth++
		case '}':
			depth = max(0, depth-1)
		}
		return depth == 0 && (r == ',' || r == ';' || unicode.IsSpace(r))
	}) {
		p = strings.ToLower(strings.Trim(p, "`'\""))
		p = projectPrefix.ReplaceAllString(strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./"), "")
		for _, q := range braces(p) {
			if q == "" {
				continue
			}
			full := strings.Contains(q, "/")
			if strings.ContainsAny(q, "*?[") {
				if re := globRegexp(q, full); re != nil {
					out = append(out, namePattern{re: re, full: full})
				}
			} else {
				out = append(out, namePattern{word: q, full: full})
			}
		}
	}
	return out
}

// braces expands one {a,b} group: *.{ts,tsx} gives *.ts and *.tsx.
func braces(p string) []string {
	open := strings.IndexByte(p, '{')
	shut := strings.IndexByte(p, '}')
	if open < 0 || shut < open {
		return []string{p}
	}
	var out []string
	for _, part := range strings.Split(p[open+1:shut], ",") {
		out = append(out, braces(p[:open]+part+p[shut+1:])...)
	}
	return out
}

// globRegexp turns a glob into a regular expression. ** crosses folders. A
// pattern with a folder in it may start at any depth.
func globRegexp(glob string, full bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	if full {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			if j := strings.IndexByte(glob[i:], ']'); j > 0 {
				b.WriteString(glob[i : i+j+1])
				i += j
			} else {
				b.WriteString(`\[`)
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func (ps namePatterns) match(rel, name string) bool {
	rel, name = strings.ToLower(rel), strings.ToLower(name)
	for _, p := range ps {
		target := name
		if p.full {
			target = rel
		}
		if p.re != nil && p.re.MatchString(target) || p.re == nil && strings.Contains(target, p.word) {
			return true
		}
	}
	return false
}

// find lists files and folders whose names match.
func (s Session) find(ctx context.Context, a arguments) (string, error) {
	pats := parseNames(a.Pattern)
	if len(pats) == 0 {
		return "", errors.New("give a pattern, e.g. *.css or app")
	}
	scs, err := s.scopes(a.Path)
	if err != nil {
		return "", err
	}
	defer closeAll(scs)
	var found []string
	total, note := 0, ""
	for _, sc := range scs {
		err := walk(ctx, sc, func(rel string, e fs.DirEntry) error {
			if rel == "." || !pats.match(rel, e.Name()) {
				return nil
			}
			total++
			if len(found) >= maxFound {
				return nil
			}
			folder, file := "", ""
			if sc.view != nil {
				folder, file, note = " ("+madeMark+")", ", "+madeMark, madeNote
			}
			if e.IsDir() {
				found = append(found, modelPath(sc.index, rel)+"/"+folder)
			} else if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
				found = append(found, fmt.Sprintf("%s (%s%s)", modelPath(sc.index, rel), about(sc.root, rel, info.Size()), file))
			}
			return nil
		})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "", errors.New("cannot look in that folder")
		}
	}
	if total == 0 {
		return fmt.Sprintf("Nothing is named like %q. Try a shorter part of the name, or a pattern such as *.css. Use search_files to look inside files instead.", a.Pattern), nil
	}
	head := count(total, "match:", "matches:")
	if total > len(found) {
		head = fmt.Sprintf("%d matches; the first %d are shown. Use path or a longer pattern to narrow it:", total, len(found))
	}
	return noted(note, head+"\n"+strings.Join(found, "\n"), nil)
}

// matcher decides whether a line matches a search.
type matcher struct {
	re    *regexp.Regexp // the query as a pattern, nil when it isn't a useful one
	low   string         // the query as plain text, in lower case
	fold  string         // the query's letters and digits only
	words []string       // the query's words, in lower case
	// For plain text: the query as a whole word, and the query with the rest
	// of the word around it. Small models search for short words like "ide"
	// or "tab", which hide inside sidebar and table; the whole word is what
	// they mean.
	word, part *regexp.Regexp
}

func newMatcher(q string) matcher {
	m := matcher{low: strings.ToLower(q), fold: folded(q), words: words(q)}
	// A pattern that matches an empty line (like "a||b") would match every
	// line; then only the plain text counts.
	if re, err := regexp.Compile("(?i)" + q); err == nil && !re.MatchString("") {
		m.re = re
	}
	m.word, m.part = wordPatterns(q)
	return m
}

// wordPatterns are the patterns for q as a whole word and as part of a
// longer one, when q is plain text or plain alternatives (code-log|review).
// A word here is letters, digits and underscores, so tb-ide holds the word
// ide but sidebar doesn't.
func wordPatterns(q string) (word, part *regexp.Regexp) {
	isWord := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	var whole, inside []string
	for _, p := range strings.Split(q, "|") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.ContainsAny(p, `\^$*+?()[]{}`) {
			return nil, nil
		}
		lit := regexp.QuoteMeta(p)
		w := lit
		if isWord(p[0]) {
			w = `\b` + w
		}
		if isWord(p[len(p)-1]) {
			w += `\b`
		}
		whole, inside = append(whole, w), append(inside, `\w*`+lit+`\w*`)
	}
	if len(whole) == 0 {
		return nil, nil
	}
	word, err1 := regexp.Compile("(?i)" + strings.Join(whole, "|"))
	part, err2 := regexp.Compile("(?i)" + strings.Join(inside, "|"))
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	return word, part
}

// noteLonger counts the longer words a match sits inside, such as sidebar
// for ide, to list them when those lines aren't shown.
func (m matcher) noteLonger(longer map[string]int, line string) {
	for _, w := range m.part.FindAllString(line, 8) {
		if w = strings.ToLower(w); longer[w] > 0 || len(longer) < 200 {
			longer[w]++
		}
	}
}

// match is an exact match: the query's text, or its pattern.
func (m matcher) match(line string) bool {
	return strings.Contains(strings.ToLower(line), m.low) || m.re != nil && m.re.MatchString(line)
}

// loose scores a line that doesn't match exactly. A line that matches once
// spaces and punctuation are left out ("busydot" for busy-dot) scores 100;
// otherwise it is how many of the query's words the line has.
func (m matcher) loose(line string) int {
	if len(m.fold) >= 3 && strings.Contains(folded(line), m.fold) {
		return 100
	}
	if len(m.words) < 2 {
		return 0
	}
	low := strings.ToLower(line)
	n := 0
	for _, w := range m.words {
		if strings.Contains(low, w) {
			n++
		}
	}
	return n
}

// where is the match in a line, for cutting long lines around it.
func (m matcher) where(line string) int {
	if i := strings.Index(strings.ToLower(line), m.low); i >= 0 {
		return i
	}
	if m.re != nil {
		if loc := m.re.FindStringIndex(line); loc != nil {
			return loc[0]
		}
	}
	return 0
}

func folded(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var stopWords = map[string]bool{"the": true, "and": true, "for": true, "of": true, "to": true, "in": true, "a": true, "an": true, "or": true, "is": true}

// words are the distinct words of a text, in lower case. A word may hold -
// and _, as names in code do.
func words(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	}) {
		w = strings.Trim(w, "-")
		if len(w) < 2 || stopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// shorten cuts a long line to about n characters around position at.
func shorten(line string, at, n int) string {
	line = strings.TrimRight(line, " \t")
	if len(line) <= n {
		return line
	}
	start := max(0, at-n/3)
	end := min(len(line), start+n)
	start = max(0, end-n)
	out := strings.ToValidUTF8(line[start:end], "")
	if start > 0 {
		out = "…" + out
	}
	if end < len(line) {
		out += "…"
	}
	return out
}

type fileHits struct {
	path  string         // as the model writes it
	hits  []int          // indexes of the matching lines
	whole []int          // the ones where plain text is a whole word
	near  map[int]string // the lines that may be shown: the first matches and a few lines around each
	lines int            // how many lines the file has
	// How many of hits and of whole have their lines in near.
	keptHits, keptWhole int
}

// found is what one search turned up.
type found struct {
	files  []fileHits
	total  int            // matching lines
	whole  int            // of them, lines where plain text is a whole word
	longer map[string]int // the longer words the other matches are part of
}

type nearLine struct {
	path  string
	n     int
	line  string
	score int
}

// search looks for text in files and shows the matching lines.
func (s Session) search(ctx context.Context, a arguments) (string, error) {
	q := strings.TrimSpace(a.Query)
	if q == "" {
		return "", errors.New("give the text to find in query")
	}
	m := newMatcher(q)
	include := parseNames(a.Include)
	scs, err := s.scopes(a.Path)
	if err != nil {
		return "", err
	}
	defer closeAll(scs)
	res := found{longer: map[string]int{}}
	var near []nearLine
	kept, searched, scanned, limited, note := 0, 0, 0, false, ""
	for _, sc := range scs {
		// What commands made often says the same again, such as JavaScript
		// compiled from TypeScript, so it counts when nothing else does.
		if sc.view != nil && res.total > 0 && note == "" {
			break
		}
		named := func(rel string) string {
			if sc.view != nil {
				return modelPath(sc.index, rel) + " (" + madeMark + ")"
			}
			return modelPath(sc.index, rel)
		}
		err := walk(ctx, sc, func(rel string, e fs.DirEntry) error {
			if e.IsDir() || len(include) > 0 && rel != sc.start && !include.match(rel, e.Name()) {
				return nil
			}
			text, _, err := read(sc.root, rel)
			if err != nil {
				return nil
			}
			if scanned += len(text); scanned > 64<<20 {
				limited = true
				return fs.SkipAll
			}
			searched++
			lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
			var hits, whole []int
			for i, line := range lines {
				if m.match(line) {
					hits = append(hits, i)
					if m.word == nil {
						continue
					}
					if m.word.MatchString(line) {
						whole = append(whole, i)
					} else {
						m.noteLonger(res.longer, line)
					}
				} else if res.total == 0 && len(near) < 5000 {
					if score := m.loose(line); score > 0 {
						near = append(near, nearLine{named(rel), i + 1, line, score})
					}
				}
			}
			if len(hits) > 0 {
				f := fileHits{path: named(rel), hits: hits, whole: whole, lines: len(lines)}
				if sc.view != nil {
					note = madeNote
				}
				// Keep only what may be shown, not the whole file: which
				// matches are shown is decided once every file is searched.
				keep := func(list []int) int {
					n := min(len(list), maxShownHits, maxKeptHits-kept)
					if n <= 0 {
						return 0
					}
					if f.near == nil {
						f.near = map[int]string{}
					}
					for _, h := range list[:n] {
						for i := max(0, h-3); i <= min(len(lines)-1, h+3); i++ {
							f.near[i] = lines[i]
						}
					}
					kept += n
					return n
				}
				f.keptHits, f.keptWhole = keep(hits), keep(whole)
				res.files = append(res.files, f)
				res.total += len(hits)
				res.whole += len(whole)
			}
			return nil
		})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "", errors.New("cannot search that path")
		}
	}
	where := a.Path
	if where == "" {
		where = "the projects"
	}
	var b strings.Builder
	if res.total == 0 {
		m.writeNear(&b, q, where, searched, near)
	} else {
		m.writeHits(&b, q, res)
	}
	if limited {
		b.WriteString("\n(The search stopped after reading 64 MB. Use path or include to narrow it.)")
	}
	return noted(note, b.String(), nil)
}

// writeHits shows matching lines grouped by file. When there are only a few,
// it shows lines around each one too, so a read isn't needed. When plain text
// is a whole word on some lines, only those are shown, and the longer words
// it is part of elsewhere are listed instead of their lines.
func (m matcher) writeHits(b *strings.Builder, q string, res found) {
	byWord := m.word != nil && res.whole > 0 && res.whole < res.total
	pick := func(f fileHits) ([]int, int) {
		if byWord {
			return f.whole, f.keptWhole
		}
		return f.hits, f.keptHits
	}
	var files []fileHits
	for _, f := range res.files {
		if list, _ := pick(f); len(list) > 0 {
			files = append(files, f)
		}
	}
	total := res.total
	if byWord {
		total = res.whole
		fmt.Fprintf(b, "%s in %s where %s is a whole word.\n", count(total, "match", "matches"), count(len(files), "file", "files"), q)
	} else {
		fmt.Fprintf(b, "%s in %s.\n", count(total, "match", "matches"), count(len(files), "file", "files"))
	}
	around := 0
	switch {
	case total <= 6:
		around = 3
	case total <= 20:
		around = 1
	}
	// One file may show as many matches as the whole search.
	perFile := maxFileHits
	if len(files) == 1 {
		perFile = maxShownHits
	}
	shown, listed := 0, 0
	for _, f := range files {
		list, kept := pick(f)
		if shown >= maxShownHits || kept == 0 {
			break
		}
		listed++
		b.WriteString("\n" + f.path + "\n")
		take := min(len(list), perFile, kept, maxShownHits-shown)
		hit := map[int]bool{}
		for _, h := range list[:take] {
			hit[h] = true
		}
		last := -2
		for _, h := range list[:take] {
			from, to := max(0, h-around), min(f.lines-1, h+around)
			if from > last+1 && last >= 0 {
				b.WriteString("--\n")
			}
			for i := max(from, last+1); i <= to; i++ {
				if line := f.near[i]; hit[i] {
					fmt.Fprintf(b, "%d: %s\n", i+1, shorten(line, m.where(line), 300))
				} else {
					fmt.Fprintf(b, "%d- %s\n", i+1, shorten(line, 0, 200))
				}
			}
			last = to
		}
		shown += take
		if take < len(list) {
			fmt.Fprintf(b, "…and %d more in this file\n", len(list)-take)
		}
	}
	if rest := files[listed:]; len(rest) > 0 {
		b.WriteString("\nAlso in:")
		for i, f := range rest {
			if i == 20 {
				fmt.Fprintf(b, " and %d more files", len(rest)-20)
				break
			}
			list, _ := pick(f)
			fmt.Fprintf(b, " %s (%d)", f.path, len(list))
		}
		b.WriteString("\n")
	}
	if shown < total {
		fmt.Fprintf(b, "\nShowing %d of %d. To narrow it, add path or include, or use a longer query.\n", shown, total)
	}
	if byWord {
		type longer struct {
			word string
			n    int
		}
		var ws []longer
		for w, n := range res.longer {
			ws = append(ws, longer{w, n})
		}
		sort.Slice(ws, func(i, j int) bool { return ws[i].n > ws[j].n || ws[i].n == ws[j].n && ws[i].word < ws[j].word })
		var names []string
		for i, w := range ws {
			if i == 10 {
				names = append(names, fmt.Sprintf("and %d more", len(ws)-10))
				break
			}
			names = append(names, fmt.Sprintf("%s (%d)", w.word, w.n))
		}
		fmt.Fprintf(b, "\nNot shown: %s where %s is only part of a longer word: %s. Search for one of those words to see them.\n",
			count(res.total-res.whole, "line", "lines"), q, strings.Join(names, ", "))
	}
}

// writeNear explains that nothing matched and shows the closest lines.
func (m matcher) writeNear(b *strings.Builder, q, where string, searched int, near []nearLine) {
	fmt.Fprintf(b, "No exact matches for %q in %s (%s searched).", q, where, count(searched, "file", "files"))
	if len(near) == 0 {
		b.WriteString(" Try fewer or other words, another spelling, or find_files to look for a file by name.")
		return
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].score > near[j].score })
	best := near[0].score
	switch {
	case best == 100:
		b.WriteString(" These lines match when spaces and punctuation are left out:\n")
	case best == len(m.words):
		fmt.Fprintf(b, " These lines have all the words %s:\n", strings.Join(m.words, ", "))
	default:
		fmt.Fprintf(b, " These lines have some of the words %s:\n", strings.Join(m.words, ", "))
	}
	n := 0
	for _, c := range near {
		if c.score < best {
			break
		}
		if n == 20 {
			b.WriteString("…and more. Use a more exact query.\n")
			break
		}
		fmt.Fprintf(b, "%s:%d: %s\n", c.path, c.n, shorten(c.line, 0, 240))
		n++
	}
}
