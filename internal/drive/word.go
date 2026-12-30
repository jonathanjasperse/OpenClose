package drive

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Word documents, shown and edited as plain blocks: paragraphs, headings, lists
// and tables. A document holds far more than a phone can show, so nothing is
// ever rebuilt from the blocks. Each one remembers which piece of the file it
// came from, a save replaces only the pieces that were edited, and everything
// else is copied over byte for byte. What can't be edited safely, such as a
// paragraph with a picture or a footnote in it, is marked as fixed.

// Block is a paragraph or a table.
type Block struct {
	ID       int         `json:"id"`              // its place in the file, from 1. 0 is new
	Kind     string      `json:"kind"`            // p, title, h1, h2, h3, li, ol or table
	Level    int         `json:"level,omitempty"` // how deep in a list
	List     string      `json:"list,omitempty"`  // which numbered list it counts on
	Align    string      `json:"align,omitempty"`
	Runs     []Run       `json:"runs,omitempty"`
	Rows     [][][]Block `json:"rows,omitempty"` // a table's rows, cells and paragraphs
	Fixed    bool        `json:"fixed,omitempty"`
	Pictures []string    `json:"pictures,omitempty"`

	// From the phone.
	Same  bool    `json:"same,omitempty"`  // not edited
	Like  int     `json:"like,omitempty"`  // a new paragraph continues the look of this one
	Cells []Block `json:"cells,omitempty"` // the edited paragraphs of a table
}

// Run is text in one look. Font says which of the file's looks it has, and the
// rest is what the phone can switch.
type Run struct {
	Text string `json:"text"`
	Font int    `json:"font,omitempty"`
	B    bool   `json:"b,omitempty"`
	I    bool   `json:"i,omitempty"`
	U    bool   `json:"u,omitempty"`
	S    bool   `json:"s,omitempty"`
	Link string `json:"link,omitempty"` // where the file keeps the address
}

const (
	wordMain  = "word/document.xml"
	mostXML   = 24 << 20
	mostBlock = 6000
)

var (
	errWord     = errors.New("This Word document is damaged or uses a format that can't be shown here. Try opening it with another app.")
	errEdit     = errors.New("This edit doesn't fit the document. Open it again.")
	errWordLong = errors.New("This document is too long to edit on a phone.")
)

// node is a piece of XML that knows where it is in the file.
type node struct {
	name             string // as written, such as w:p
	attr             []xml.Attr
	from, inside, to int // where it starts, where its content starts, where it ends
	kids             []*node
	text             string
}

func (n *node) get(name string) string {
	for _, a := range n.attr {
		if a.Name.Space+":"+a.Name.Local == name || a.Name.Space == "" && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *node) kid(name string) *node {
	if n != nil {
		for _, k := range n.kids {
			if k.name == name {
				return k
			}
		}
	}
	return nil
}

func (n *node) each(fn func(*node) bool) {
	if fn(n) {
		for _, k := range n.kids {
			k.each(fn)
		}
	}
}

func parseXML(src []byte) (*node, error) {
	dec := xml.NewDecoder(bytes.NewReader(src))
	top := &node{}
	open := []*node{top}
	for {
		from := int(dec.InputOffset())
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		in := open[len(open)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			if len(open) > 200 {
				return nil, errWord
			}
			n := &node{name: t.Name.Space + ":" + t.Name.Local, attr: slices.Clone(t.Attr), from: from, inside: int(dec.InputOffset())}
			in.kids = append(in.kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) == 1 || in.name != t.Name.Space+":"+t.Name.Local {
				return nil, errWord
			}
			in.to = int(dec.InputOffset())
			open = open[:len(open)-1]
		case xml.CharData:
			if in.name == "w:t" {
				in.text += string(t)
			}
		}
	}
	if len(open) != 1 || len(top.kids) == 0 {
		return nil, errWord
	}
	return top.kids[len(top.kids)-1], nil
}

type list struct{ num, level string }

type word struct {
	fixedID map[int]bool // blocks that only stay as they are
	src     []byte
	body    *node
	blocks  []Block
	byID    map[int]*node
	before  map[int]string // marks between paragraphs that belong with the next one
	end     string         // the page setup, which stays last
	fonts   []string       // each different look, as written in the file
	fontOf  map[string]int

	parts   map[string][]byte // the other parts that are read, and changed ones
	changed map[string]bool
	links   map[string]string // pictures by their name in the document
	known   map[string]bool   // every name the document can link to
	styles  map[string]string // the kind of block each style makes
	lists   map[list]string   // li or ol
	styled  map[string]list   // styles that make lists
}

func readPart(z *zip.Reader, name string, most int64) ([]byte, error) {
	for _, f := range z.File {
		if strings.EqualFold(f.Name, name) {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			b, err := io.ReadAll(io.LimitReader(r, most+1))
			if err == nil && int64(len(b)) > most {
				err = errWordLong
			}
			return b, err
		}
	}
	return nil, nil
}

const (
	wordStyles = "word/styles.xml"
	wordLists  = "word/numbering.xml"
	wordRels   = "word/_rels/document.xml.rels"
	wordTypes  = "[Content_Types].xml"
)

func openWord(z *zip.Reader) (*word, error) {
	w := &word{byID: map[int]*node{}, before: map[int]string{}, fontOf: map[string]int{}, parts: map[string][]byte{}, changed: map[string]bool{},
		links: map[string]string{}, known: map[string]bool{}, styles: map[string]string{}, lists: map[list]string{}, styled: map[string]list{}, fixedID: map[int]bool{}}
	var err error
	if w.src, err = readPart(z, wordMain, mostXML); err != nil || w.src == nil {
		return nil, errors.Join(err, errWord)
	}
	for _, name := range []string{wordStyles, wordLists, wordRels, wordTypes} {
		if w.parts[name], err = readPart(z, name, mostXML); err != nil {
			return nil, err
		}
	}
	doc, err := parseXML(w.src)
	if err != nil {
		return nil, errWord
	}
	// The names below are only right when w: is what it always is.
	if ns := doc.get("xmlns:w"); doc.name != "w:document" || ns != "http://schemas.openxmlformats.org/wordprocessingml/2006/main" {
		return nil, errWord
	}
	if w.body = doc.kid("w:body"); w.body == nil {
		return nil, errWord
	}
	w.readRels()
	w.readStyles()
	w.readLists()
	marks := ""
	for _, n := range w.body.kids {
		switch n.name {
		case "w:sectPr":
			w.end = w.raw(n)
			continue
		case "w:bookmarkStart", "w:bookmarkEnd", "w:proofErr", "w:permStart", "w:permEnd", "w:commentRangeStart", "w:commentRangeEnd":
			marks += w.raw(n)
			continue
		}
		b := w.block(n)
		if marks != "" {
			w.before[b.ID], marks = marks, ""
		}
		w.blocks = append(w.blocks, b)
	}
	w.end = marks + w.end
	return w, nil
}

func (w *word) raw(n *node) string { return string(w.src[n.from:n.to]) }

func (w *word) number(n *node) int {
	id := len(w.byID) + 1
	w.byID[id] = n
	return id
}

func (w *word) block(n *node) Block {
	switch n.name {
	case "w:p":
		return w.paragraph(n)
	case "w:tbl":
		b := Block{ID: w.number(n), Kind: "table"}
		for _, tr := range n.kids {
			if tr.name != "w:tr" {
				continue
			}
			row := [][]Block{}
			for _, tc := range tr.kids {
				if tc.name != "w:tc" {
					continue
				}
				cell := []Block{}
				for _, k := range tc.kids {
					switch k.name {
					case "w:p":
						cell = append(cell, w.paragraph(k))
					case "w:tcPr":
					default:
						cell = append(cell, w.fixed(k))
					}
				}
				row = append(row, cell)
			}
			b.Rows = append(b.Rows, row)
		}
		return b
	}
	return w.fixed(n)
}

// fixed shows the words in something that can't be edited here, such as a
// table of contents.
func (w *word) fixed(n *node) Block {
	b := Block{ID: w.number(n), Kind: "p", Fixed: true, Pictures: w.pictures(n)}
	w.fixedID[b.ID] = true
	var text strings.Builder
	n.each(func(k *node) bool {
		switch k.name {
		case "w:t":
			text.WriteString(k.text)
		case "w:tab":
			text.WriteByte('\t')
		case "w:p":
			if text.Len() > 0 {
				text.WriteByte('\n')
			}
		case "w:pPr", "w:rPr", "mc:Fallback":
			return false
		}
		return true
	})
	if text.Len() > 0 {
		b.Runs = []Run{{Text: text.String()}}
	}
	return b
}

func (w *word) pictures(n *node) (out []string) {
	n.each(func(k *node) bool {
		id := ""
		switch k.name {
		case "a:blip":
			id = k.get("r:embed")
		case "v:imagedata":
			id = k.get("r:id")
		case "mc:Fallback":
			return false
		}
		if part := w.links[id]; id != "" && part != "" && !slices.Contains(out, part) {
			out = append(out, part)
		}
		return true
	})
	return out
}

func (w *word) paragraph(n *node) Block {
	b := Block{ID: w.number(n), Kind: "p"}
	b.Kind, b.Level, b.Align = w.looks(n.kid("w:pPr"))
	add := func(r Run) {
		if len(b.Runs) > 0 {
			last := &b.Runs[len(b.Runs)-1]
			a, c := *last, r
			if a.Text, c.Text = "", ""; a == c {
				last.Text += r.Text
				return
			}
		}
		b.Runs = append(b.Runs, r)
	}
	runs := func(n *node, link string) {
		r, fixed := w.run(n)
		b.Fixed = b.Fixed || fixed
		if r.Link = link; r.Text != "" {
			add(r)
		}
	}
	for _, k := range n.kids {
		switch k.name {
		case "w:pPr", "w:proofErr", "w:bookmarkStart", "w:bookmarkEnd":
		case "w:r":
			runs(k, "")
		case "w:hyperlink":
			id := k.get("r:id")
			if id == "" {
				b.Fixed = true
			}
			for _, in := range k.kids {
				if in.name == "w:r" {
					runs(in, id)
				} else if in.name != "w:proofErr" {
					b.Fixed = true
				}
			}
		default:
			b.Fixed = true
			for _, r := range w.fixedText(k) {
				add(r)
			}
		}
	}
	if b.Kind == "ol" {
		b.List = w.listOf(n).num
	}
	if b.Fixed {
		b.Pictures = w.pictures(n)
		w.fixedID[b.ID] = true
	}
	return b
}

// fixedText is the words in a part of a paragraph that can't be edited.
func (w *word) fixedText(n *node) (out []Run) {
	n.each(func(k *node) bool {
		if k.name == "w:t" || k.name == "m:t" {
			out = append(out, Run{Text: k.text})
		}
		return k.name != "mc:Fallback" && k.name != "w:del"
	})
	return out
}

func on(n *node) bool {
	if n == nil {
		return false
	}
	switch n.get("w:val") {
	case "0", "false", "off", "none":
		return false
	}
	return true
}

func (w *word) run(n *node) (r Run, fixed bool) {
	var text strings.Builder
	for _, k := range n.kids {
		switch k.name {
		case "w:rPr":
			raw := w.raw(k)
			if w.fontOf[raw] == 0 {
				w.fonts = append(w.fonts, raw)
				w.fontOf[raw] = len(w.fonts)
			}
			r.Font = w.fontOf[raw]
			r.B, r.I, r.U, r.S = on(k.kid("w:b")), on(k.kid("w:i")), on(k.kid("w:u")), on(k.kid("w:strike"))
		case "w:t":
			text.WriteString(k.text)
		case "w:tab":
			text.WriteByte('\t')
		case "w:br", "w:cr":
			if t := k.get("w:type"); t != "" && t != "textWrapping" {
				fixed = true
			}
			text.WriteByte('\n')
		case "w:noBreakHyphen":
			text.WriteString("\u2011")
		case "w:softHyphen":
			text.WriteString("\u00ad")
		case "w:lastRenderedPageBreak":
		default:
			fixed = true
		}
	}
	r.Text = text.String()
	return r, fixed
}

// looks reads what kind of block a paragraph is.
func (w *word) looks(p *node) (kind string, level int, align string) {
	kind = "p"
	if p == nil {
		return
	}
	var l list
	if s := p.kid("w:pStyle"); s != nil {
		if k := w.styles[s.get("w:val")]; k != "" {
			kind = k
		}
		l = w.styled[s.get("w:val")]
	}
	if n := p.kid("w:numPr"); n != nil {
		if id := n.kid("w:numId"); id != nil {
			l.num = id.get("w:val")
		}
		if v := n.kid("w:ilvl"); v != nil {
			l.level = v.get("w:val")
		}
	}
	if l.num != "" && l.num != "0" && kind == "p" {
		if l.level == "" {
			l.level = "0"
		}
		if k := w.lists[l]; k != "" {
			kind = k
			_, _ = fmt.Sscan(l.level, &level)
		}
	}
	if j := p.kid("w:jc"); j != nil {
		switch j.get("w:val") {
		case "center":
			align = "center"
		case "right", "end":
			align = "right"
		}
	}
	return
}

func (w *word) readRels() {
	top, err := parseXML(w.parts[wordRels])
	if err != nil {
		return
	}
	for _, r := range top.kids {
		id, target := r.get("Id"), r.get("Target")
		w.known[id] = true
		if strings.HasSuffix(r.get("Type"), "/image") && r.get("TargetMode") != "External" {
			if !strings.HasPrefix(target, "/") {
				target = path.Join("word", target)
			}
			w.links[id] = strings.TrimPrefix(target, "/")
		}
	}
}

func (w *word) readStyles() {
	top, err := parseXML(w.parts[wordStyles])
	if err != nil {
		return
	}
	for _, s := range top.kids {
		if s.name != "w:style" || s.get("w:type") != "paragraph" {
			continue
		}
		id := s.get("w:styleId")
		if n := s.kid("w:name"); n != nil {
			// The name is in English whatever language Word is in.
			switch name := strings.ToLower(n.get("w:val")); name {
			case "title", "heading 1", "heading 2":
				w.styles[id] = strings.Replace(name, "heading ", "h", 1)
			case "heading 3", "heading 4", "heading 5", "heading 6":
				w.styles[id] = "h3"
			}
		}
		if n := s.kid("w:pPr").kid("w:numPr"); n != nil {
			var l list
			if v := n.kid("w:numId"); v != nil {
				l.num = v.get("w:val")
			}
			if v := n.kid("w:ilvl"); v != nil {
				l.level = v.get("w:val")
			}
			w.styled[id] = l
		}
	}
}

func (w *word) readLists() {
	top, err := parseXML(w.parts[wordLists])
	if err != nil {
		return
	}
	levels := map[string]map[string]string{}
	for _, n := range top.kids {
		switch n.name {
		case "w:abstractNum":
			m := map[string]string{}
			for _, l := range n.kids {
				if f := l.kid("w:numFmt"); l.name == "w:lvl" && f != nil {
					switch f.get("w:val") {
					case "bullet":
						m[l.get("w:ilvl")] = "li"
					case "none":
					default:
						m[l.get("w:ilvl")] = "ol"
					}
				}
			}
			levels[n.get("w:abstractNumId")] = m
		case "w:num":
			if a := n.kid("w:abstractNumId"); a != nil {
				for level, kind := range levels[a.get("w:val")] {
					w.lists[list{n.get("w:numId"), level}] = kind
				}
			}
		}
	}
}

// ---------------------------------------------------------------- saving

// edit replaces the blocks of the document and gives its new text.
func (w *word) edit(blocks []Block) ([]byte, error) {
	if len(blocks) > 2*mostBlock {
		return nil, errWordLong
	}
	var out bytes.Buffer
	out.Write(w.src[:w.body.inside])
	kinds := map[int]string{}
	for _, b := range w.blocks {
		kinds[b.ID] = b.Kind
	}
	used := map[int]bool{}
	last := list{} // the list the paragraph before is in
	wrote := false
	for _, b := range blocks {
		source := w.byID[b.ID]
		if b.ID != 0 && (source == nil || kinds[b.ID] == "") {
			return nil, errEdit
		}
		if w.fixedID[b.ID] && !b.Same {
			return nil, errEdit // it would lose what the phone can't show
		}
		if b.ID != 0 && !used[b.ID] {
			used[b.ID] = true
			out.WriteString(w.before[b.ID])
			switch {
			case b.Same:
				out.WriteString(w.raw(source))
				last = w.listOf(source)
				wrote = true
				continue
			case kinds[b.ID] == "table":
				text, err := w.editCells(source, b.Cells)
				if err != nil {
					return nil, err
				}
				out.WriteString(text)
				last, wrote = list{}, true
				continue
			}
			if source.name != "w:p" {
				return nil, errWord
			}
		} else {
			// New, or a second copy of a paragraph that was split.
			if b.Same || b.Kind == "table" {
				continue
			}
			if b.ID != 0 {
				b.Like = b.ID
			}
			b.ID = 0
			source = w.byID[b.Like]
			if source != nil && source.name != "w:p" {
				source = nil
			}
		}
		text, l, err := w.write(b, source, last)
		if err != nil {
			return nil, err
		}
		out.WriteString(text)
		last, wrote = l, true
	}
	if !wrote {
		out.WriteString("<w:p/>")
	}
	out.WriteString(w.end)
	// The end of the body and of the document.
	tail := w.src[:w.body.to]
	out.Write(w.src[bytes.LastIndexByte(tail, '<'):])
	return out.Bytes(), nil
}

func (w *word) listOf(p *node) (l list) {
	if n := p.kid("w:pPr").kid("w:numPr"); n != nil {
		if id := n.kid("w:numId"); id != nil {
			l.num = id.get("w:val")
		}
	}
	return l
}

func (w *word) editCells(table *node, cells []Block) (string, error) {
	type piece struct {
		n    *node
		text string
	}
	var list_ []piece
	for _, c := range cells {
		n := w.byID[c.ID]
		if n == nil || n.name != "w:p" || n.from < table.from || n.to > table.to || w.fixedID[c.ID] {
			return "", errEdit
		}
		// A cell keeps its look, so only the words are taken from the phone.
		c.Kind, _, _ = w.looks(n.kid("w:pPr"))
		text, _, err := w.write(c, n, w.listOf(n))
		if err != nil {
			return "", err
		}
		list_ = append(list_, piece{n, text})
	}
	slices.SortFunc(list_, func(a, b piece) int { return a.n.from - b.n.from })
	var out strings.Builder
	at := table.from
	for _, p := range list_ {
		if p.n.from < at {
			continue
		}
		out.Write(w.src[at:p.n.from])
		out.WriteString(p.text)
		at = p.n.to
	}
	out.Write(w.src[at:table.to])
	return out.String(), nil
}

// write makes a paragraph. source is the one it replaces, or for a new one the
// one it should look like.
func (w *word) write(b Block, source *node, last list) (string, list, error) {
	var out strings.Builder
	start := "<w:p>"
	var props *node
	if source != nil {
		props = source.kid("w:pPr")
		if head := string(w.src[source.from:source.inside]); b.ID != 0 && !strings.HasSuffix(head, "/>") {
			start = head
		}
	}
	out.WriteString(start)
	was, level, _ := w.looks(props)
	l := list{}
	if props != nil {
		l = w.listOf(source)
	}
	if was == b.Kind && level == b.Level && b.ID != 0 {
		if props != nil {
			out.WriteString(w.raw(props))
		}
	} else {
		if was != b.Kind {
			l = list{}
		}
		text, now := w.props(b, props, was, level, l, last)
		out.WriteString(text)
		l = now
	}
	if source != nil && b.ID != 0 {
		for _, k := range source.kids {
			if k.name == "w:bookmarkStart" || k.name == "w:bookmarkEnd" {
				out.WriteString(w.raw(k))
			}
		}
	}
	link := ""
	for _, r := range b.Runs {
		if !w.known[r.Link] {
			r.Link = ""
		}
		if r.Link != link {
			if link != "" {
				out.WriteString("</w:hyperlink>")
			}
			if link = r.Link; link != "" {
				out.WriteString(`<w:hyperlink r:id="` + escapeXML(link) + `">`)
			}
		}
		text, err := w.writeRun(r)
		if err != nil {
			return "", l, err
		}
		out.WriteString(text)
	}
	if link != "" {
		out.WriteString("</w:hyperlink>")
	}
	out.WriteString("</w:p>")
	return out.String(), l, nil
}

func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (w *word) writeRun(r Run) (string, error) {
	if r.Text == "" {
		return "", nil
	}
	var out strings.Builder
	out.WriteString("<w:r>")
	look, err := w.look(r)
	if err != nil {
		return "", err
	}
	out.WriteString(look)
	text := strings.Map(func(c rune) rune {
		if c < 32 && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, strings.ReplaceAll(r.Text, "\r\n", "\n"))
	for text != "" {
		i := strings.IndexAny(text, "\n\t")
		if i < 0 {
			i = len(text)
		}
		if i > 0 {
			out.WriteString(`<w:t xml:space="preserve">` + escapeXML(text[:i]) + "</w:t>")
		}
		if i == len(text) {
			break
		}
		if text[i] == '\n' {
			out.WriteString("<w:br/>")
		} else {
			out.WriteString("<w:tab/>")
		}
		text = text[i+1:]
	}
	out.WriteString("</w:r>")
	return out.String(), nil
}

// look is the formatting of a run: the file's own, with what was switched.
func (w *word) look(r Run) (string, error) {
	base := ""
	var n *node
	if r.Font > 0 && r.Font <= len(w.fonts) {
		base = w.fonts[r.Font-1]
		var err error
		if n, err = parseXML([]byte(base)); err != nil {
			return "", err
		}
	} else {
		n = &node{}
	}
	if on(n.kid("w:b")) == r.B && on(n.kid("w:i")) == r.I && on(n.kid("w:u")) == r.U && on(n.kid("w:strike")) == r.S {
		return base, nil
	}
	var first, rest, set strings.Builder
	for _, k := range n.kids {
		switch k.name {
		case "w:b", "w:bCs", "w:i", "w:iCs", "w:u", "w:strike", "w:dstrike":
		case "w:rStyle", "w:rFonts":
			first.WriteString(base[k.from:k.to])
		default:
			rest.WriteString(base[k.from:k.to])
		}
	}
	mark := func(name string, is bool) {
		was := n.kid(name)
		if is {
			if name == "w:u" {
				val := "single"
				if on(was) && was.get("w:val") != "" {
					val = was.get("w:val")
				}
				set.WriteString(`<w:u w:val="` + escapeXML(val) + `"/>`)
				return
			}
			set.WriteString("<" + name + "/>")
		} else if was != nil && name != "w:u" {
			// Said outright, since the style of the paragraph may say otherwise.
			set.WriteString("<" + name + ` w:val="0"/>`)
		}
	}
	mark("w:b", r.B)
	mark("w:i", r.I)
	mark("w:strike", r.S)
	mark("w:u", r.U)
	return "<w:rPr>" + first.String() + set.String() + rest.String() + "</w:rPr>", nil
}

// props makes the settings of a paragraph whose kind changed, or of a new one.
// was and level are what from is, and l the list it is in if that stays.
func (w *word) props(b Block, from *node, was string, level int, l, last list) (string, list) {
	same := was == b.Kind
	style, numbers := "", ""
	switch b.Kind {
	case "title", "h1", "h2", "h3":
		style = `<w:pStyle w:val="` + escapeXML(w.styleFor(b.Kind)) + `"/>`
	case "li", "ol":
		// A list that comes with the style of the paragraph has no number.
		if !same || l.num == "" && level != b.Level {
			l.num = w.listFor(b.Kind, last)
		}
		if l.num != "" {
			numbers = fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%s"/></w:numPr>`, min(max(b.Level, 0), 8), escapeXML(l.num))
		}
	}
	var head, tail strings.Builder
	if from != nil {
		for _, k := range from.kids {
			raw := w.raw(k)
			switch k.name {
			case "w:sectPr", "w:pPrChange", "w:framePr": // belong to the first copy only
				if b.ID != 0 {
					tail.WriteString(raw)
				}
			case "w:pStyle":
				if same {
					style = raw
				}
			case "w:numPr", "w:outlineLvl":
			case "w:ind":
				if same && level == b.Level {
					tail.WriteString(raw)
				}
			case "w:rPr":
				if same || b.ID != 0 {
					tail.WriteString(raw)
				}
			// The order is fixed: these come before the list, all others after.
			case "w:keepNext", "w:keepLines", "w:pageBreakBefore", "w:widowControl":
				if same {
					head.WriteString(raw)
				}
			default:
				tail.WriteString(raw)
			}
		}
	}
	text := style + head.String() + numbers + tail.String()
	if text == "" {
		return "", l
	}
	return "<w:pPr>" + text + "</w:pPr>", l
}

// put changes one of the document's other parts.
func (w *word) put(part, before, text string) bool {
	src := string(w.parts[part])
	i := strings.LastIndex(src, before)
	if i < 0 {
		return false
	}
	w.parts[part] = []byte(src[:i] + text + src[i:])
	w.changed[part] = true
	return true
}

var headings = map[string][2]string{"title": {"Title", "Title"}, "h1": {"Heading1", "heading 1"}, "h2": {"Heading2", "heading 2"}, "h3": {"Heading3", "heading 3"}}

// styleFor finds the document's own style for a heading, or adds one.
func (w *word) styleFor(kind string) string {
	best := ""
	for id, k := range w.styles {
		// Several styles count as a small heading. The plainest name wins.
		if k == kind && (best == "" || len(id) < len(best) || len(id) == len(best) && id < best) {
			best = id
		}
	}
	if best != "" {
		return best
	}
	h := headings[kind]
	sizes := map[string]int{"title": 52, "h1": 36, "h2": 30, "h3": 26}
	outline := ""
	if kind != "title" {
		outline = fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, int(kind[1]-'1'))
	}
	w.put(wordStyles, "</w:styles>", fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="%s"><w:name w:val="%s"/><w:qFormat/>`+
		`<w:pPr><w:keepNext/><w:spacing w:before="240" w:after="80"/>%s</w:pPr><w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`,
		h[0], h[1], outline, sizes[kind]))
	w.styles[h[0]] = kind
	return h[0]
}

var numID = regexp.MustCompile(`<w:(num|abstractNum) [^>]*w:(?:numId|abstractNumId)="(\d+)"`)

// listFor finds a list to put a paragraph in. One that follows another in the
// same kind of list goes on with it. A new numbered list starts at 1.
func (w *word) listFor(kind string, last list) string {
	if last.num != "" && w.lists[list{last.num, "0"}] == kind {
		return last.num
	}
	if kind == "li" {
		best := ""
		for l, k := range w.lists {
			if k == kind && l.level == "0" && (best == "" || len(l.num) < len(best) || len(l.num) == len(best) && l.num < best) {
				best = l.num
			}
		}
		if best != "" {
			return best
		}
	}
	if w.parts[wordLists] == nil {
		w.parts[wordLists] = []byte(xmlHead + `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"></w:numbering>`)
		w.changed[wordLists] = true
		w.put(wordTypes, "</Types>", `<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>`)
		if w.parts[wordRels] == nil {
			w.parts[wordRels] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"></Relationships>`)
		}
		w.put(wordRels, "</Relationships>", `<Relationship Id="rIdOpenCloseLists" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>`)
	}
	num, abstract := 0, 0
	src := string(w.parts[wordLists])
	for _, m := range numID.FindAllStringSubmatch(src, -1) {
		n := 0
		_, _ = fmt.Sscan(m[2], &n)
		if m[1] == "num" {
			num = max(num, n)
		} else {
			abstract = max(abstract, n)
		}
	}
	num, abstract = num+1, abstract+1
	// Every description of a list comes before every list.
	at := strings.Index(src, "<w:num ")
	if at < 0 {
		at = strings.LastIndex(src, "</w:numbering>")
	}
	if at < 0 {
		return "0"
	}
	src = src[:at] + listLook(kind, abstract) + src[at:]
	after := strings.LastIndex(src, "</w:num>")
	if after >= 0 {
		after += len("</w:num>")
	} else {
		after = strings.LastIndex(src, "</w:numbering>")
	}
	src = src[:after] + fmt.Sprintf(`<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, num, abstract) + src[after:]
	w.parts[wordLists], w.changed[wordLists] = []byte(src), true
	id := fmt.Sprint(num)
	for level := range 9 {
		w.lists[list{id, fmt.Sprint(level)}] = kind
	}
	return id
}

func listLook(kind string, id int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, id)
	for level := range 9 {
		format, text := "bullet", []string{"•", "◦", "▪"}[level%3]
		if kind == "ol" {
			format, text = []string{"decimal", "lowerLetter", "lowerRoman"}[level%3], fmt.Sprintf("%%%d.", level+1)
		}
		fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/>`+
			`<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, level, format, text, 720*(level+1))
	}
	b.WriteString("</w:abstractNum>")
	return b.String()
}

// saveWord writes a copy of a document with these blocks to out.
func saveWord(in *os.File, size int64, out io.Writer, blocks []Block) error {
	z, err := zip.NewReader(in, size)
	if err != nil {
		return errWord
	}
	w, err := openWord(z)
	if err != nil {
		return err
	}
	text, err := w.edit(blocks)
	if err != nil {
		return err
	}
	// Never put a file in place that Word couldn't open.
	if _, err := parseXML(text); err != nil {
		return errors.New("This edit couldn't be saved. The document is unchanged.")
	}
	w.parts[wordMain], w.changed[wordMain] = text, true
	pack := zip.NewWriter(out)
	for _, f := range z.File {
		name := ""
		for part := range w.changed {
			if strings.EqualFold(part, f.Name) {
				name = part
			}
		}
		if name == "" {
			if err := pack.Copy(f); err != nil {
				return err
			}
			continue
		}
		if err := putPart(pack, f.Name, w.parts[name]); err != nil {
			return err
		}
		delete(w.changed, name)
	}
	for part := range w.changed { // ones the document didn't have
		if err := putPart(pack, part, w.parts[part]); err != nil {
			return err
		}
	}
	return pack.Close()
}

func putPart(z *zip.Writer, name string, data []byte) error {
	f, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// newWord writes a new document. Its pieces are the least Word asks for.
func newWord(out io.Writer, blocks []Block) error {
	const ns = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	w := &word{byID: map[int]*node{}, before: map[int]string{}, fontOf: map[string]int{}, parts: map[string][]byte{}, changed: map[string]bool{},
		known: map[string]bool{}, styles: map[string]string{}, lists: map[list]string{}, styled: map[string]list{}}
	w.src = []byte(xmlHead + `<w:document ` + ns + `><w:body></w:body></w:document>`)
	doc, err := parseXML(w.src)
	if err != nil {
		return err
	}
	w.body = doc.kid("w:body")
	w.end = `<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`
	w.parts[wordTypes] = []byte(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`)
	w.parts["_rels/.rels"] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`)
	w.parts[wordRels] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`)
	w.parts[wordStyles] = []byte(xmlHead + `<w:styles ` + ns + `><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/>` +
		`<w:sz w:val="22"/><w:szCs w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style></w:styles>`)
	for _, kind := range []string{"title", "h1", "h2", "h3"} {
		w.styleFor(kind)
	}
	for i := range blocks { // nothing to stay the same as
		blocks[i].ID, blocks[i].Like, blocks[i].Same = 0, 0, false
	}
	text, err := w.edit(blocks)
	if err != nil {
		return err
	}
	z := zip.NewWriter(out)
	w.parts[wordMain] = text
	// Word wants the list of types first.
	for _, part := range []string{wordTypes, "_rels/.rels", wordMain, wordRels, wordStyles, wordLists} {
		if w.parts[part] != nil {
			if err := putPart(z, part, w.parts[part]); err != nil {
				return err
			}
		}
	}
	return z.Close()
}
