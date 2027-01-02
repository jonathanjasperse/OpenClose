package coding

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const readLines = 200 // lines shown by one read

// fileLines splits a file into lines without their endings. A final newline
// does not start another line.
func fileLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// readRange shows lines start to end of a file, each after its number (the
// way `cat -n` shows them, which models know), up to readLines lines and the
// budget. It ends by saying where to read on.
func readRange(root *os.Root, index int, rel string, start, end, budget int) (string, error) {
	text, _, err := read(root, rel)
	if err != nil {
		return "", err
	}
	name := modelPath(index, rel)
	lines := fileLines(text)
	if len(lines) == 0 {
		return name + " is empty.", nil
	}
	n := len(lines)
	start = max(start, 1)
	if start > n {
		return "", fmt.Errorf("%s has only %s", name, count(n, "line", "lines"))
	}
	last := min(start+readLines-1, n)
	if end >= start {
		last = min(last, end)
	}
	var body strings.Builder
	for i := start; i <= last; i++ {
		line := lines[i-1]
		if len(line) > 2000 {
			line = strings.ToValidUTF8(line[:2000], "") + " …[line cut short]"
		}
		row := fmt.Sprintf("%6d\t%s\n", i, line)
		if i > start && body.Len()+len(row) > budget-300 {
			last = i - 1
			break
		}
		body.WriteString(row)
	}
	head := fmt.Sprintf("%s, lines %d-%d of %d", name, start, last, n)
	if start == 1 && last == n {
		head = fmt.Sprintf("%s, all %s", name, count(n, "line", "lines"))
	}
	if strings.Contains(text, "\r\n") {
		head += " (Windows line endings)"
	}
	out := head + ":\n" + body.String()
	if last < n {
		out += fmt.Sprintf("… %s more. Read on with start %d.", count(n-last, "line", "lines"), last+1)
	}
	return out, nil
}

// A line range after a path: 1/a.css:10-20, 1/a.css#L10-L20 or 1/a.css lines 10-20.
var rangeSuffix = regexp.MustCompile(`(?:#L|:|\s+lines?\s+)(\d+)(?:\s*-\s*L?(\d+))?\s*$`)

func splitRange(p string) (string, int, int) {
	m := rangeSuffix.FindStringSubmatch(p)
	if m == nil {
		return p, 0, 0
	}
	start, _ := strconv.Atoi(m[1])
	end, _ := strconv.Atoi(m[2])
	return strings.TrimSpace(p[:len(p)-len(m[0])]), start, end
}

// readMany reads up to six files in one step, sharing the budget. A file
// that can't be read says why without stopping the others.
func (s Session) readMany(a arguments) (string, error) {
	if len(a.Paths) == 0 {
		return "", errors.New(`give paths, e.g. ["1/README.md", "1/src/app.css:900-960"]`)
	}
	paths, extra := a.Paths, 0
	if len(paths) > 6 {
		paths, extra = paths[:6], len(paths)-6
	}
	each := max(s.budget()/len(paths), 1500)
	var b strings.Builder
	for i, p := range paths {
		file, start, end := splitRange(p)
		out, err := s.readOne(file, start, end, each)
		if err != nil {
			out = file + ": " + err.Error()
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(out)
	}
	if extra > 0 {
		fmt.Fprintf(&b, "\n\n%s not read: read_files takes 6 at a time.", count(extra, "more file was", "more files were"))
	}
	return b.String(), nil
}

func (s Session) readOne(p string, start, end, budget int) (string, error) {
	dir, rel, index, err := s.resolve(p)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", missing
	}
	defer root.Close()
	v := s.view(index)
	defer v.close()
	return s.readEither(root, v, index, rel, start, end, budget)
}

// readEither reads a file of the project, or one that only its copy has. v is
// nil when there is no copy.
func (s Session) readEither(root *os.Root, v *view, index int, rel string, start, end, budget int) (string, error) {
	if v.made(rel) {
		out, err := readRange(v.copy, index, rel, start, end, budget-len(madeNote))
		return noted(madeNote, out, err)
	}
	note := ""
	if v.changed(rel) {
		note = changedNote
	}
	out, err := s.readKnown(root, index, rel, start, end, budget-len(note))
	return noted(note, out, err)
}

// readKnown is readRange that remembers what the file held, so that the AI
// doesn't write over what someone else changed in it since.
func (s Session) readKnown(root *os.Root, index int, rel string, start, end, budget int) (string, error) {
	hash, ok := current(root, filepath.FromSlash(rel)) // before reading, to err on the safe side
	out, err := readRange(root, index, rel, start, end, budget)
	if ok && err == nil {
		s.Live.saw(s.Folders[index-1], rel, hash)
	}
	return out, err
}
