// Package docs turns attached files into text (or images) a model can use.
package docs

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"golang.org/x/net/html"

	"openclose/internal/search"
	"openclose/internal/sheets"
)

// Kind classifies a file by name.
func Kind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return "image"
	case ".heic", ".heif":
		return "image-unsupported"
	}
	if sheets.IsSheetFile(name) {
		return "sheet"
	}
	switch ext {
	case ".pdf", ".docx", ".pptx", ".txt", ".md", ".markdown", ".rtf", ".html", ".htm", ".json", ".xml",
		".log", ".yaml", ".yml", ".ini", ".cfg", ".srt", ".vtt", ".eml", ".odt":
		return "document"
	}
	if isCode(ext) {
		return "document"
	}
	return "other"
}

func isCode(ext string) bool {
	switch ext {
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".java", ".c", ".h", ".cpp", ".cs", ".rb", ".php",
		".swift", ".kt", ".rs", ".sql", ".sh", ".ps1", ".bat", ".css", ".scss", ".r", ".m", ".toml":
		return true
	}
	return false
}

// ExtractText returns the readable text of a document.
func ExtractText(path string) (text string, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("this file seems damaged or uses a format I can't read")
		}
	}()
	switch ext {
	case ".pdf":
		if t, err, ok := pypdfText(path); ok {
			return t, err
		}
		return pdfText(path)
	case ".docx":
		return docxText(path)
	case ".pptx":
		return pptxText(path)
	case ".odt":
		return odtText(path)
	case ".html", ".htm":
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		doc, err := html.Parse(f)
		if err != nil {
			return "", err
		}
		return search.Readable(doc), nil
	case ".rtf":
		b, err := readLimited(path)
		if err != nil {
			return "", err
		}
		return rtfToText(string(b)), nil
	}
	b, err := readLimited(path)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return "", errors.New("this looks like a binary file, not text")
	}
	s := string(b)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return s, nil
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 8<<20))
}

func pdfText(path string) (string, error) {
	f, r, err := pdf.Open(path)
	if err != nil {
		return "", errors.New("this PDF seems damaged, password-protected, or not really a PDF")
	}
	defer f.Close()
	var b strings.Builder
	fonts := make(map[string]*pdf.Font)
	for i := 1; i <= r.NumPage(); i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		for _, name := range p.Fonts() {
			if _, ok := fonts[name]; !ok {
				fnt := p.Font(name)
				fonts[name] = &fnt
			}
		}
		t, err := p.GetPlainText(fonts)
		if err != nil {
			continue
		}
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		fmt.Fprintf(&b, "\n--- Page %d ---\n%s\n", i, t)
		if b.Len() > 4<<20 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) < 20 {
		return "", errors.New("this PDF seems to contain only scanned images, so there's no text to read. Try attaching photos of the pages instead")
	}
	return out, nil
}

// docxText walks word/document.xml keeping paragraphs, headings and tables.
func docxText(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("couldn't open the document: %w", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()
			return wordXML(rc), nil
		}
	}
	return "", errors.New("this Word file has no readable text")
}

func wordXML(r io.Reader) string {
	dec := xml.NewDecoder(r)
	var b strings.Builder
	var para strings.Builder
	heading := ""
	inText := false
	cellOpen := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				para.WriteString("\t")
			case "br", "cr":
				para.WriteString("\n")
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" {
						v := strings.ToLower(a.Value)
						if strings.HasPrefix(v, "heading") || v == "title" {
							lvl := strings.TrimPrefix(v, "heading")
							n, _ := strconv.Atoi(lvl)
							if n < 1 || n > 4 {
								n = 1
							}
							heading = strings.Repeat("#", n) + " "
						}
					}
				}
			case "tc":
				cellOpen = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				line := para.String()
				if cellOpen {
					b.WriteString(strings.TrimSpace(line) + " ")
				} else if strings.TrimSpace(line) != "" {
					b.WriteString(heading + line + "\n\n")
				}
				para.Reset()
				heading = ""
			case "tc":
				b.WriteString("| ")
				cellOpen = false
			case "tr":
				b.WriteString("\n")
			case "tbl":
				b.WriteString("\n")
			}
		case xml.CharData:
			if inText {
				para.Write(t)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func pptxText(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("couldn't open the presentation: %w", err)
	}
	defer zr.Close()
	re := regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)
	type slide struct {
		n int
		f *zip.File
	}
	var slides []slide
	for _, f := range zr.File {
		if m := re.FindStringSubmatch(f.Name); m != nil {
			n, _ := strconv.Atoi(m[1])
			slides = append(slides, slide{n, f})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })
	var b strings.Builder
	for _, s := range slides {
		rc, err := s.f.Open()
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "\n--- Slide %d ---\n", s.n)
		b.WriteString(drawingText(rc))
		rc.Close()
	}
	return strings.TrimSpace(b.String()), nil
}

func drawingText(r io.Reader) string {
	dec := xml.NewDecoder(r)
	var b strings.Builder
	in := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				in = true
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				in = false
			}
			if t.Name.Local == "p" {
				b.WriteString("\n")
			}
		case xml.CharData:
			if in {
				b.Write(t)
			}
		}
	}
	return b.String()
}

func odtText(path string) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()
			return drawingText(rc), nil
		}
	}
	return "", errors.New("no text found")
}

var rtfCtl = regexp.MustCompile(`\\[a-z]+-?\d* ?|[{}]|\\'[0-9a-f]{2}`)

func rtfToText(s string) string {
	s = strings.ReplaceAll(s, `\par`, "\n")
	return strings.TrimSpace(rtfCtl.ReplaceAllString(s, ""))
}
