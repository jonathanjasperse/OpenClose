package apps

// Reading what a model asks for, forgivingly, and telling it what a window
// shows in few words.

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func or(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func short(s string) string { return cut(strings.Join(strings.Fields(s), " "), 60) }

func quote(s string, n int) string {
	return `"` + cut(strings.Join(strings.Fields(s), " "), n) + `"`
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// match gives the names that fit best: the same name, then those that start
// with it, then those that hold all of its words, then those it is a part of.
func match(query string, names []string) []int {
	q := words(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(query)), ".exe"))
	if len(q) == 0 {
		return nil
	}
	flat := strings.Join(q, "")
	tests := []func(w []string) bool{
		func(w []string) bool { return strings.Join(w, "") == flat },
		func(w []string) bool { return len(w) >= len(q) && slices.Equal(w[:len(q)], q) },
		func(w []string) bool {
			return !slices.ContainsFunc(q, func(s string) bool { return !slices.Contains(w, s) })
		},
		func(w []string) bool { return len(flat) >= 3 && strings.Contains(strings.Join(w, ""), flat) },
	}
	for _, fits := range tests {
		var hits []int
		for i, n := range names {
			if w := words(n); len(w) > 0 && fits(w) && !slices.ContainsFunc(hits, func(h int) bool { return names[h] == n }) {
				hits = append(hits, i)
			}
		}
		if len(hits) > 0 {
			return hits
		}
	}
	return nil
}

func (p installed) key() string {
	if family, _, ok := strings.Cut(p.id, "!"); ok {
		return "package:" + strings.ToLower(family)
	}
	return strings.ToLower(or(p.target, p.id))
}

// ---- Items

func (it item) field() bool { return it.kind == "field" || it.kind == "text area" }

func (it item) what() string {
	if it.name == "" {
		return "the " + it.kind
	}
	return "the " + it.kind + " " + quote(it.name, 60)
}

func (it item) line(n int) string {
	var b strings.Builder
	if it.works {
		fmt.Fprintf(&b, "[%d] ", n)
	}
	if it.kind != "" {
		b.WriteString(it.kind)
	}
	if it.name != "" {
		b.WriteString(" " + quote(it.name, 200))
	}
	switch {
	case it.password:
		b.WriteString(" (a password, for the user only)")
	case it.value != "" && it.value != it.name:
		limit := 200
		if it.kind == "text area" {
			limit = 2500
		}
		b.WriteString(": " + quote(it.value, limit))
	case it.field():
		b.WriteString(": empty")
	}
	if it.state != "" {
		b.WriteString(", " + it.state)
	}
	if it.off {
		b.WriteString(", greyed out")
	}
	return strings.TrimSpace(b.String())
}

// list gives a window's items, one to a line. With find, only those holding
// its words, scrolled out of sight or not.
func list(items []item, find string, budget int) string {
	q := words(find)
	var b strings.Builder
	left, last := 0, ""
	for i, it := range items {
		if len(q) > 0 {
			all := strings.Join(words(it.kind+" "+it.name+" "+it.value), " ")
			if slices.ContainsFunc(q, func(w string) bool { return !strings.Contains(all, w) }) {
				continue
			}
		} else if it.hidden {
			left++
			continue
		}
		if !it.works && (it.name == "" || strings.Contains(last, it.name)) {
			continue // what the button beside it already says
		}
		line := it.line(i + 1)
		if b.Len()+len(line) > budget {
			left += len(items) - i
			break
		}
		last = line
		b.WriteString(line + "\n")
	}
	switch {
	case b.Len() == 0 && find != "":
		return "Nothing here fits " + quote(find, 60) + ". Leave out find to see the window."
	case b.Len() == 0:
		return "The window shows nothing that can be read."
	case left > 0 && find == "":
		fmt.Fprintf(&b, "(%d more out of sight or left out: give find with a word to look for, or press PageDown.)", left)
	}
	return strings.TrimSpace(b.String())
}

func number(s string) (int, bool) {
	n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(s), "[]#. "))
	return n, err == nil
}

var aPoint = regexp.MustCompile(`^\W*(\d{1,5})\s*[,;x ]\s*(\d{1,5})\W*$`)

// point reads a place in the picture, such as 120,80.
func point(s string) []int {
	m := aPoint.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	x, _ := strconv.Atoi(m[1])
	y, _ := strconv.Atoi(m[2])
	return []int{x, y}
}

// find gives the item the model means, by its number or its text.
func (d *Desk) find(at string) (*item, error) {
	items := d.seen.items
	if n, ok := number(at); ok && n >= 1 && n <= len(items) && items[n-1].works {
		return &items[n-1], nil
	}
	// It may write a whole line back: button "Save".
	name := at
	if i, j := strings.Index(at, `"`), strings.LastIndex(at, `"`); j > i {
		name = at[i+1 : j]
	}
	var at2 []int
	var names []string
	for i, it := range items {
		if it.works && it.name != "" {
			at2 = append(at2, i)
			names = append(names, it.name)
		}
	}
	hits := match(name, names)
	if len(hits) == 0 {
		return nil, fmt.Errorf("nothing called %q can be clicked in %s. Look again with look_at_app", cut(at, 60), quote(d.seen.win.title, 60))
	}
	// match gives each name once, so the same name twice is asked about here.
	same := 0
	for _, n := range names {
		if n == names[hits[0]] {
			same++
		}
	}
	if len(hits) > 1 || same > 1 {
		var fit []string
		for i, n := range names {
			if slices.ContainsFunc(hits, func(h int) bool { return names[h] == n }) && len(fit) < 8 {
				fit = append(fit, items[at2[i]].line(at2[i]+1))
			}
		}
		return nil, fmt.Errorf("several things fit %q. Give the number of one: %s", cut(at, 60), strings.Join(fit, "; "))
	}
	return &items[at2[hits[0]]], nil
}

// ---- Keys

// stroke is one key with those held down, by their names in a web page, as
// internal/screen takes them.
type stroke struct {
	key  string
	held []string
}

var keyNames = map[string]string{"enter": "Enter", "return": "Enter", "tab": "Tab", "esc": "Escape", "escape": "Escape", "space": " ", "backspace": "Backspace",
	"delete": "Delete", "del": "Delete", "insert": "Insert", "home": "Home", "end": "End", "pageup": "PageUp", "pgup": "PageUp", "pagedown": "PageDown", "pgdn": "PageDown",
	"up": "ArrowUp", "down": "ArrowDown", "left": "ArrowLeft", "right": "ArrowRight", "arrowup": "ArrowUp", "arrowdown": "ArrowDown", "arrowleft": "ArrowLeft", "arrowright": "ArrowRight",
	"plus": "+", "minus": "-"}
var heldNames = map[string]string{"ctrl": "Control", "control": "Control", "alt": "Alt", "shift": "Shift"}

// strokes reads keys such as ctrl+s, or several with spaces between them.
// Those that belong to Windows rather than the app are refused.
func strokes(keys string) ([]stroke, error) {
	var out []stroke
	for word := range strings.FieldsFuncSeq(strings.ToLower(keys), func(r rune) bool { return r == ' ' || r == ',' }) {
		parts := strings.Split(word, "+")
		var s stroke
		for i, p := range parts {
			if held := heldNames[p]; held != "" && i < len(parts)-1 {
				s.held = append(s.held, held)
				continue
			}
			switch {
			case p == "win" || p == "windows" || p == "meta" || p == "super" || p == "cmd":
				return nil, errors.New("the Windows key can't be used. Open apps with open_app")
			case i < len(parts)-1:
				return nil, fmt.Errorf("%q can't be pressed. Write keys like enter, tab, pagedown or ctrl+s, and give text to type words", cut(word, 30))
			case keyNames[p] != "":
				s.key = keyNames[p]
			case len(p) == 1 && p[0] > ' ' && p[0] < 0x7F:
				s.key = p
			case len(p) >= 2 && p[0] == 'f':
				if n, err := strconv.Atoi(p[1:]); err == nil && n >= 1 && n <= 12 {
					s.key = strings.ToUpper(p)
				}
			}
			if s.key == "" {
				return nil, fmt.Errorf("%q can't be pressed. Write keys like enter, tab, pagedown or ctrl+s, and give text to type words", cut(word, 30))
			}
		}
		ctrl, alt := slices.Contains(s.held, "Control"), slices.Contains(s.held, "Alt")
		switch {
		case alt && s.key == "F4":
			return nil, errors.New("close apps with close_app")
		case alt && (s.key == "Tab" || s.key == "Escape"), ctrl && s.key == "Escape":
			return nil, errors.New("those keys belong to Windows, not to the app. Look at another app with look_at_app")
		}
		if out = append(out, s); len(out) > 40 {
			return nil, errors.New("press at most 40 keys at a time")
		}
	}
	return out, nil
}
