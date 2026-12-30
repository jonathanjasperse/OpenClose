package coding

// Reading what Android says about an app: what is on the screen, and which app
// an APK holds.

import (
	"archive/zip"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// phoneItem is something on the screen.
type phoneItem struct {
	number  int    // for what can be tapped, from 1
	kind    string // button, field, switch, …
	name    string // the text on it, or what it says it is
	value   string // what is in a field
	id      string // its name in the code
	state   string // on, off, selected, …
	box     image.Rectangle
	scrolls bool
	// unsure is for a field on Android 15 and older, which don't say whether
	// its text was typed or is only a hint.
	unsure bool
}

func (it *phoneItem) describe() string {
	s := fmt.Sprintf("[%d] %s", it.number, it.kind)
	if it.name != "" {
		s += fmt.Sprintf(" %q", Clip(oneLine(it.name), 120))
	} else if it.id != "" {
		s += " " + it.id
	}
	if it.kind == "field" {
		switch {
		case it.unsure:
			if it.value != "" {
				s += fmt.Sprintf(" showing %q", Clip(oneLine(it.value), 120))
			}
		case it.value == "":
			s += " (empty)"
		case it.value != it.name:
			s += fmt.Sprintf(" with %q in it", Clip(oneLine(it.value), 120))
		}
	}
	if it.state != "" {
		s += " (" + it.state + ")"
	}
	return s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// phoneView is the whole screen: its items, and the lines that say so.
type phoneView struct {
	items         []phoneItem
	lines         []string
	width, height int
}

// screenNode is an element as uiautomator writes it.
type screenNode struct {
	Text      string       `xml:"text,attr"`
	Desc      string       `xml:"content-desc,attr"`
	Hint      *string      `xml:"hint,attr"`
	ID        string       `xml:"resource-id,attr"`
	Class     string       `xml:"class,attr"`
	Bounds    string       `xml:"bounds,attr"`
	Checkable bool         `xml:"checkable,attr"`
	Checked   bool         `xml:"checked,attr"`
	Clickable bool         `xml:"clickable,attr"`
	Long      bool         `xml:"long-clickable,attr"`
	Enabled   bool         `xml:"enabled,attr"`
	Focused   bool         `xml:"focused,attr"`
	Scrolls   bool         `xml:"scrollable,attr"`
	Selected  bool         `xml:"selected,attr"`
	Password  bool         `xml:"password,attr"`
	Children  []screenNode `xml:"node"`
	box       image.Rectangle
}

var bounds = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

func (n *screenNode) measure() {
	if m := bounds.FindStringSubmatch(n.Bounds); m != nil {
		v := [4]int{}
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		n.box = image.Rect(v[0], v[1], v[2], v[3])
	}
}

func (n *screenNode) class() string { return n.Class[strings.LastIndexByte(n.Class, '.')+1:] }

func (n *screenNode) field() bool {
	return strings.HasSuffix(n.class(), "EditText") || n.class() == "AutoCompleteTextView"
}

// tappable says whether a node does something when it is touched.
func (n *screenNode) tappable() bool {
	return n.Clickable || n.Checkable || n.field() || n.Long && !n.Scrolls || n.class() == "SeekBar"
}

// words are the texts in a node, without those of other things to tap in it.
func (n *screenNode) words() []string {
	var out []string
	switch {
	case n.Text != "":
		out = append(out, n.Text)
	case n.Desc != "":
		out = append(out, n.Desc)
	}
	for i := range n.Children {
		if c := &n.Children[i]; !c.tappable() {
			out = append(out, c.words()...)
		}
	}
	return out
}

func (n *screenNode) kind() string {
	class := n.class()
	switch {
	case n.field():
		return "field"
	case strings.Contains(class, "Switch") || class == "ToggleButton":
		return "switch"
	case strings.Contains(class, "CheckBox"):
		return "checkbox"
	case strings.Contains(class, "RadioButton"):
		return "choice"
	case class == "SeekBar":
		return "slider"
	case class == "Spinner":
		return "dropdown"
	case strings.Contains(class, "Button") || n.Checkable:
		return "button"
	case strings.Contains(class, "Image"):
		return "picture"
	}
	return "item"
}

// readScreen turns uiautomator's description of the screen into lines for the
// AI, in the order things are on it. What can be tapped is numbered.
func readScreen(text string) phoneView {
	var v phoneView
	var tree struct {
		Nodes []screenNode `xml:"node"`
	}
	if text == "" || xml.Unmarshal([]byte(text), &tree) != nil {
		return v
	}
	screen := image.Rectangle{}
	for i := range tree.Nodes {
		tree.Nodes[i].measure()
		screen = screen.Union(tree.Nodes[i].box)
	}
	v.width, v.height = screen.Max.X, screen.Max.Y
	number := 0
	var walk func(n *screenNode, inside bool)
	walk = func(n *screenNode, inside bool) {
		n.measure()
		box := n.box.Intersect(screen)
		it := phoneItem{box: box, id: n.ID[strings.LastIndexByte(n.ID, '/')+1:], scrolls: n.Scrolls}
		switch {
		case box.Empty():
		case n.tappable():
			number++
			it.number, it.kind = number, n.kind()
			it.name = strings.Join(n.words(), " · ")
			if it.kind == "field" {
				it.name, it.value, it.unsure = n.Desc, n.Text, n.Hint == nil
				if n.Hint != nil && *n.Hint != "" {
					it.name = *n.Hint
					if n.Text == it.name {
						it.value = ""
					}
				}
				if n.Password && it.value != "" {
					it.value = strings.Repeat("•", len([]rune(it.value)))
				}
			}
			var state []string
			if n.Checkable {
				state = append(state, map[bool]string{true: "on", false: "off"}[n.Checked])
			}
			if n.Selected {
				state = append(state, "selected")
			}
			if !n.Enabled {
				state = append(state, "disabled")
			}
			if n.field() && n.Focused {
				state = append(state, "typing here")
			}
			it.state = strings.Join(state, ", ")
			v.items = append(v.items, it)
			v.lines = append(v.lines, it.describe())
			inside = true
		default:
			it.name = n.Text
			if it.name == "" {
				it.name = n.Desc
			}
			if it.name != "" && !inside {
				v.lines = append(v.lines, Clip(oneLine(it.name), 400))
			}
			if it.name != "" || n.Scrolls {
				v.items = append(v.items, it)
			}
			if n.Scrolls {
				v.lines = append(v.lines, "(This part scrolls.)")
			}
		}
		for i := range n.Children {
			walk(&n.Children[i], inside)
		}
	}
	for i := range tree.Nodes {
		walk(&tree.Nodes[i], false)
	}
	return v
}

// packageIn is the name of the app in an APK, such as com.example.notes.
func packageIn(root *os.Root, rel string) (string, error) {
	problem := errors.New("that APK can't be read. Build it again")
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return "", problem
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", problem
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return "", problem
	}
	m, err := z.Open("AndroidManifest.xml")
	if err != nil {
		return "", problem
	}
	defer m.Close()
	data, err := io.ReadAll(io.LimitReader(m, 8<<20))
	if err != nil {
		return "", problem
	}
	if name := manifestPackage(data); packageName.MatchString(name) {
		return name, nil
	}
	return "", problem
}

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// manifestPackage reads the package from a manifest as it is in an APK, in
// Android's own binary form of XML: a list of texts, then the elements, which
// name them by number.
func manifestPackage(data []byte) string {
	u16 := func(at int) int {
		if at < 0 || at+2 > len(data) {
			return 0
		}
		return int(binary.LittleEndian.Uint16(data[at:]))
	}
	u32 := func(at int) int {
		if at < 0 || at+4 > len(data) {
			return 0
		}
		return int(int32(binary.LittleEndian.Uint32(data[at:])))
	}
	var texts []string
	for at := 8; at+8 <= len(data); {
		kind, size := u16(at), u32(at+4)
		if size < 8 || size > len(data)-at {
			return ""
		}
		switch kind {
		case 0x0001: // the texts
			count, utf8, start := u32(at+8), u32(at+16)&0x100 != 0, at+u32(at+20)
			if count < 0 || count > size/4 {
				return ""
			}
			for i := 0; i < count; i++ {
				p, s := start+u32(at+u16(at+2)+4*i), ""
				if utf8 {
					// Its length in characters, then in bytes, each in one byte or two.
					for range 2 {
						if p < 0 || p >= len(data) {
							return ""
						}
						if data[p]&0x80 != 0 {
							p++
						}
						p++
					}
					n := 0
					if p-1 < len(data) {
						n = int(data[p-1])
						if p >= 2 && data[p-2]&0x80 != 0 && p-2 > start+u32(at+u16(at+2)+4*i) {
							n |= int(data[p-2]&0x7f) << 8
						}
					}
					if p+n <= len(data) {
						s = string(data[p : p+n])
					}
				} else {
					n := u16(p)
					p += 2
					if n&0x8000 != 0 {
						n = (n&0x7fff)<<16 | u16(p)
						p += 2
					}
					if n >= 0 && n < size && p+2*n <= len(data) {
						u := make([]uint16, n)
						for j := range u {
							u[j] = uint16(u16(p + 2*j))
						}
						s = string(utf16.Decode(u))
					}
				}
				texts = append(texts, s)
			}
		case 0x0102: // the start of an element, the first of which is manifest
			body := at + u16(at+2)
			first, each, count := body+u16(body+8), u16(body+10), u16(body+12)
			for i := 0; i < count; i++ {
				a := first + i*each
				name, value := u32(a+4), u32(a+8)
				if name >= 0 && name < len(texts) && texts[name] == "package" && value >= 0 && value < len(texts) {
					return texts[value]
				}
			}
			return ""
		}
		at += size
	}
	return ""
}
