package drive

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"openclose/internal/docs"
	"openclose/internal/sheets"
)

// Page is a document as the phone shows it. Shape says which part is filled:
// text, word, sheet, or none when there is nothing to show.
type Page struct {
	Item     Item         `json:"item"`
	Shape    string       `json:"shape"`
	Rev      string       `json:"rev"` // changes whenever the file does
	ReadOnly bool         `json:"readOnly,omitempty"`
	Why      string       `json:"why,omitempty"` // it can't be edited or shown
	Convert  bool         `json:"convert,omitempty"`
	Text     string       `json:"text,omitempty"`
	Blocks   []Block      `json:"blocks,omitempty"`
	Sheet    *sheets.Part `json:"sheet,omitempty"`
}

const (
	mostText  = 2 << 20
	mostSheet = 40 << 20
	mostWord  = 80 << 20
	sheetRows = 200
	sheetCols = 60
)

func revision(info fs.FileInfo) string {
	return fmt.Sprintf("%x-%x", info.ModTime().UnixNano(), info.Size())
}

// Page reads a document. sheet and from pick the part of a spreadsheet.
func (d *Drive) Page(p, sheet string, from int) (Page, error) {
	root, err := d.root()
	if err != nil {
		return Page{}, err
	}
	defer root.Close()
	f, info, err := read(root, p)
	if err != nil {
		return Page{}, err
	}
	defer f.Close()
	out := Page{Item: item(p, info), Rev: revision(info)}
	out.Item.Star = readStars(root)[p]
	nothing := func(why string) (Page, error) {
		out.Shape, out.ReadOnly, out.Why = "none", true, why
		return out, nil
	}
	// The path is safe to use as it is now: read opened a file through it that
	// is inside the folder.
	full := filepath.Join(d.Folder(), filepath.FromSlash(p))
	ext := strings.ToLower(path.Ext(p))
	switch {
	case ext == ".docx" || ext == ".docm":
		if info.Size() > mostWord {
			return nothing("This document is too large to show here.")
		}
		w, err := readWord(f, info.Size())
		if err == nil {
			out.Shape, out.Blocks = "word", w.blocks
			if len(w.blocks) > mostBlock {
				out.ReadOnly, out.Why = true, errWordLong.Error()
				out.Blocks = w.blocks[:mostBlock]
			}
			return out, nil
		}
		return out.words(full)
	case sheets.IsSheetFile(p):
		if info.Size() > mostSheet {
			return nothing("This spreadsheet is too large to show here.")
		}
		part, err := sheets.Rows(full, sheet, max(from, 0), sheetRows, sheetCols)
		if err != nil {
			return nothing("This spreadsheet can't be read. It may be damaged or locked with a password.")
		}
		out.Shape, out.Sheet = "sheet", &part
		if ext == ".xltx" {
			out.ReadOnly = true
		}
		return out, nil
	case ext == ".pptx" || ext == ".odt" || ext == ".rtf":
		return out.words(full)
	}
	raw, err := io.ReadAll(io.LimitReader(f, mostText+1))
	if err != nil {
		return Page{}, plain(err)
	}
	long := len(raw) > mostText
	if long {
		raw = raw[:mostText]
		for i := 0; i < 3 && !utf8.Valid(raw); i++ { // cut inside a letter
			raw = raw[:len(raw)-1]
		}
	}
	text, _, ok := decode(raw)
	if !ok {
		return nothing("")
	}
	out.Shape, out.Text = "text", text
	if long {
		out.ReadOnly, out.Why = true, "This file is too long to edit on a phone. Its first part is shown."
	}
	return out, nil
}

// words shows the text of formats that are only read here.
func (out Page) words(full string) (Page, error) {
	text, err := docs.ExtractText(full)
	out.ReadOnly = true
	if err != nil {
		out.Shape, out.Why = "none", "This document can't be read. It may be damaged or locked with a password."
		return out, nil
	}
	out.Shape, out.Text, out.Convert = "text", text, true
	out.Why = "Only the text is shown. To edit it, make a Word copy."
	return out, nil
}

func readWord(f *os.File, size int64) (*word, error) {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return nil, errWord
	}
	return openWord(z)
}

// Picture opens a picture inside a Word document.
func (d *Drive) Picture(p, part string) ([]byte, error) {
	f, info, err := d.Read(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info.Size() > mostWord || !strings.HasPrefix(part, "word/") {
		return nil, errPath
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, errWord
	}
	b, err := readPart(z, part, 40<<20)
	if err != nil || b == nil {
		return nil, errGone
	}
	return b, nil
}

// ---------------------------------------------------------------- text

// written is how a text file is stored, so a save keeps it that way.
type written struct {
	mark  string // at the start
	kind  string // "", utf16le, utf16be or ansi
	lines string
}

// decode reads text however it was saved. ok is false for anything else.
func decode(raw []byte) (text string, how written, ok bool) {
	switch {
	case bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")):
		how.mark, raw = "\xef\xbb\xbf", raw[3:]
	case bytes.HasPrefix(raw, []byte("\xff\xfe")):
		how.kind, how.mark, raw = "utf16le", "\xff\xfe", raw[2:]
	case bytes.HasPrefix(raw, []byte("\xfe\xff")):
		how.kind, how.mark, raw = "utf16be", "\xfe\xff", raw[2:]
	}
	if how.kind != "" {
		units := make([]uint16, len(raw)/2)
		for i := range units {
			a, b := uint16(raw[2*i]), uint16(raw[2*i+1])
			if how.kind == "utf16le" {
				a, b = b, a
			}
			units[i] = a<<8 | b
		}
		text = string(utf16.Decode(units))
	} else {
		if bytes.IndexByte(raw[:min(len(raw), 8000)], 0) >= 0 {
			return "", how, false
		}
		if utf8.Valid(raw) {
			text = string(raw)
		} else {
			// Older Windows programs save text this way.
			b, err := charmap.Windows1252.NewDecoder().Bytes(raw)
			if err != nil {
				return "", how, false
			}
			how.kind, text = "ansi", string(b)
		}
	}
	how.lines = "\n"
	if n := strings.Count(text, "\r\n"); n > 0 && 2*n >= strings.Count(text, "\n") {
		how.lines = "\r\n"
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), how, true
}

func encode(text string, how written) []byte {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if how.lines == "\r\n" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	switch how.kind {
	case "ansi":
		if b, err := charmap.Windows1252.NewEncoder().Bytes([]byte(text)); err == nil {
			return b
		}
		return []byte(text) // a letter that needs more
	case "utf16le", "utf16be":
		out := []byte(how.mark)
		for _, u := range utf16.Encode([]rune(text)) {
			if how.kind == "utf16le" {
				out = append(out, byte(u), byte(u>>8))
			} else {
				out = append(out, byte(u>>8), byte(u))
			}
		}
		return out
	}
	return append([]byte(how.mark), text...)
}

// ---------------------------------------------------------------- saving

// Save is an edit from the phone. Rev is what the file was when it was opened.
type Save struct {
	Path   string        `json:"path"`
	Rev    string        `json:"rev"`
	Copy   bool          `json:"copy"` // keep the file, and save this beside it
	Text   *string       `json:"text"`
	Blocks []Block       `json:"blocks"`
	Sheet  string        `json:"sheet"`
	Cells  []sheets.Edit `json:"cells"`
}

// Saved says where the edit is now. Changed means that nothing was saved,
// because the file changed on the computer in the meantime.
type Saved struct {
	Changed bool   `json:"changed,omitempty"`
	Item    Item   `json:"item"`
	Rev     string `json:"rev"`
}

// Save writes an edit. What the file held before stays as an earlier version.
func (d *Drive) Save(s Save) (out Saved, err error) {
	err = d.change(func(root *os.Root) error {
		f, info, err := read(root, s.Path)
		if err != nil {
			return err
		}
		defer f.Close()
		if !s.Copy && revision(info) != s.Rev {
			out.Changed = true
			return nil
		}
		local := filepath.FromSlash(s.Path)
		fresh := filepath.Join(uploadsDir, "save-"+newID()+filepath.Ext(local))
		defer root.Remove(fresh)
		full := filepath.Join(d.Folder(), local)
		write := func(fn func(w io.Writer) error) error {
			w, err := root.OpenFile(fresh, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			return errors.Join(fn(w), w.Sync(), w.Close())
		}
		switch {
		case s.Text != nil:
			if len(*s.Text) > 2*mostText {
				return errors.New("This text is too long to save from a phone.")
			}
			raw, err := io.ReadAll(io.LimitReader(f, mostText+1))
			if err != nil {
				return err
			}
			_, how, ok := decode(raw)
			if !ok || !s.Copy && len(raw) > mostText {
				return errors.New("This file can't be edited here.")
			}
			err = write(func(w io.Writer) error { _, err := w.Write(encode(*s.Text, how)); return err })
			if err != nil {
				return err
			}
		case s.Blocks != nil && s.Copy:
			if err := write(func(w io.Writer) error { return newWord(w, s.Blocks) }); err != nil {
				return err
			}
		case s.Blocks != nil:
			if err := write(func(w io.Writer) error { return saveWord(f, info.Size(), w, s.Blocks) }); err != nil {
				return err
			}
		case len(s.Cells) > 0:
			if err := sheets.Type(full, filepath.Join(d.Folder(), fresh), s.Sheet, s.Cells); err != nil {
				return fmt.Errorf("This couldn't be saved: %w.", err)
			}
		default:
			return errors.New("There is nothing to save.")
		}
		f.Close() // Windows won't move a file that is open
		at := s.Path
		if s.Copy {
			ext := path.Ext(s.Path)
			name, err := spare(root, filepath.Dir(local), strings.TrimSuffix(path.Base(s.Path), ext)+" (from phone)"+ext, false)
			if err != nil {
				return err
			}
			at = path.Join(parent(s.Path), name)
			if err := root.Rename(fresh, filepath.FromSlash(at)); err != nil {
				return err
			}
		} else if err := swap(root, fresh, s.Path); err != nil {
			return err
		}
		if out.Item, err = one(root, at); err != nil {
			return err
		}
		if info, err := root.Stat(filepath.FromSlash(at)); err == nil {
			out.Rev = revision(info)
		}
		return nil
	})
	return out, err
}

// NewFile makes an empty document, spreadsheet or note.
func (d *Drive) NewFile(in, name, kind string) (Item, error) {
	ext := map[string]string{"document": ".docx", "sheet": ".xlsx", "note": ".md"}[kind]
	if ext == "" {
		return Item{}, errors.New("Choose what to make.")
	}
	if strings.ToLower(path.Ext(name)) != ext && !(kind == "note" && strings.EqualFold(path.Ext(name), ".txt")) {
		name += ext
	}
	if err := checkName(name); err != nil {
		return Item{}, err
	}
	return d.make(in, name, func(full string, w io.Writer) error {
		switch kind {
		case "document":
			return newWord(w, nil)
		case "sheet":
			return sheets.Blank(full)
		}
		return nil
	})
}

// make writes a new file out of sight and then puts it in its folder.
func (d *Drive) make(in, name string, fill func(full string, w io.Writer) error) (it Item, err error) {
	err = d.change(func(root *os.Root) error {
		dir, err := folder(root, in)
		if err != nil {
			return err
		}
		fresh := filepath.Join(uploadsDir, "save-"+newID()+filepath.Ext(name))
		defer root.Remove(fresh)
		f, err := root.OpenFile(fresh, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if err := errors.Join(fill(filepath.Join(d.Folder(), fresh), f), f.Close()); err != nil {
			return err
		}
		free, err := spare(root, dir, name, false)
		if err != nil {
			return err
		}
		now := time.Now()
		_ = root.Chtimes(fresh, now, now)
		if err := root.Rename(fresh, filepath.Join(dir, free)); err != nil {
			return err
		}
		it, err = one(root, path.Join(in, free))
		return err
	})
	return it, err
}

// Convert makes a Word document from the text of a format that is only read
// here, so it can be edited. The original stays.
func (d *Drive) Convert(p string) (Item, error) {
	page, err := d.Page(p, "", 0)
	if err != nil {
		return Item{}, err
	}
	if !page.Convert {
		return Item{}, errors.New("This file can't be made into a Word document.")
	}
	var blocks []Block
	for line := range strings.Lines(page.Text) {
		if line = strings.TrimRight(line, "\r\n"); line != "" || len(blocks) > 0 && len(blocks[len(blocks)-1].Runs) > 0 {
			b := Block{Kind: "p"}
			if line != "" {
				b.Runs = []Run{{Text: line}}
			}
			blocks = append(blocks, b)
		}
	}
	if len(blocks) > mostBlock {
		return Item{}, errWordLong
	}
	name := strings.TrimSuffix(path.Base(p), path.Ext(p)) + ".docx"
	return d.make(parent(p), name, func(_ string, w io.Writer) error { return newWord(w, blocks) })
}

// ---------------------------------------------------------------- small pictures

// Small gives a small JPEG of a picture, kept in the app's data folder so it is
// made once.
func (d *Drive) Small(p string, side int) (string, error) {
	f, info, err := d.Read(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if !slices.Contains([]string{".jpg", ".jpeg", ".jfif", ".png", ".gif", ".webp", ".bmp"}, strings.ToLower(path.Ext(p))) || info.Size() > 80<<20 {
		return "", errGone
	}
	dir := smallDir()
	file := filepath.Join(dir, smallName(d.Folder(), p, revision(info), side))
	if _, err := os.Stat(file); err == nil {
		return file, nil
	}
	// A screen of photos asks for all of them at once, and each takes a lot of
	// memory while it is made.
	d.thumbs <- struct{}{}
	defer func() { <-d.thumbs }()
	raw, err := io.ReadAll(f)
	if err != nil {
		return "", plain(err)
	}
	small, err := docs.Smaller(raw, side)
	if err != nil {
		return "", err
	}
	tmp := file + "." + newID()
	if err := os.WriteFile(tmp, small, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		if _, err := os.Stat(file); err != nil {
			return "", err
		}
	}
	return file, nil
}
