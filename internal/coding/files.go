package coding

// Files for the test browser: what the model chooses in a file picker, and
// what it learns about files a page downloads.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // pictures a page may download
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// maxPick is the largest file a file picker is given, and the largest
// download that is looked inside.
const maxPick = 50 << 20

// testFileList names the test files OpenClose provides, for projects with no
// files of their own to try a file picker with.
const testFileList = "sample.pdf (5 pages, each saying its number), sample.png and sample.jpg (a small picture), sample.txt, sample.csv and sample.json"

// sampleFile makes the test file with this name.
func sampleFile(name string) ([]byte, bool) {
	switch strings.ToLower(name) {
	case "sample.pdf":
		return samplePDF(5), true
	case "sample.png":
		var b bytes.Buffer
		_ = png.Encode(&b, samplePicture())
		return b.Bytes(), true
	case "sample.jpg", "sample.jpeg":
		var b bytes.Buffer
		_ = jpeg.Encode(&b, samplePicture(), &jpeg.Options{Quality: 85})
		return b.Bytes(), true
	case "sample.txt":
		return []byte("This is a sample text file.\nIt has three lines.\nThe last line ends here.\n"), true
	case "sample.csv":
		return []byte("name,city,age\nAda,London,36\nGrace,New York,45\nAlan,Manchester,41\nKatherine,Hampton,52\n"), true
	case "sample.json":
		return []byte(`{"title": "Sample", "items": [{"id": 1, "name": "First"}, {"id": 2, "name": "Second"}, {"id": 3, "name": "Third"}]}` + "\n"), true
	}
	return nil, false
}

// samplePDF is a PDF of letter-size pages that say "Page 1 of 5" and so on,
// so the model can tell which pages a page kept or moved.
func samplePDF(pages int) []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n")
	// 1 is the catalog, 2 the page list, 3 the font, then each page is
	// followed by its content.
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 1; i <= pages; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 3+2*i))
		text := fmt.Sprintf("BT /F1 48 Tf 150 400 Td (Page %d of %d) Tj ET", i, pages)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

// samplePicture is a small picture: a dark square and a round red sun on a
// light background.
func samplePicture() image.Image {
	const w, h = 640, 400
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{0xe8, 0xee, 0xf5, 0xff}
			if x >= 80 && x < 280 && y >= 100 && y < 300 {
				c = color.RGBA{0x22, 0x33, 0x55, 0xff}
			}
			if dx, dy := x-460, y-200; dx*dx+dy*dy < 90*90 {
				c = color.RGBA{0xd9, 0x48, 0x3b, 0xff}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

// pickFiles copies the files the model asked to choose into the browser's
// folder: files in the projects, or test files. It gives their paths there
// and their names.
func (s Session) pickFiles(br *browser, asked []string) (paths, names []string, err error) {
	for _, a := range asked {
		p, name, err := s.pickFile(br, a)
		if err != nil {
			return nil, nil, err
		}
		paths, names = append(paths, p), append(names, name)
	}
	return paths, names, nil
}

func (s Session) pickFile(br *browser, asked string) (string, string, error) {
	dir, rel, index, err := s.resolve(asked)
	if err == nil && rel != "." {
		root, rerr := os.OpenRoot(dir)
		if rerr != nil {
			return "", "", missing
		}
		defer root.Close()
		v := s.view(index)
		defer v.close()
		if v.made(rel) {
			root = v.copy
		}
		if info, lerr := root.Lstat(filepath.FromSlash(rel)); lerr == nil {
			switch {
			case info.IsDir():
				return "", "", fmt.Errorf("%s is a folder. Give a file in it", asked)
			case !info.Mode().IsRegular():
				return "", "", errors.New("choose an ordinary file, not a link")
			case info.Size() > maxPick:
				return "", "", errors.New("choose a file under 50 MB")
			}
			f, oerr := root.Open(filepath.FromSlash(rel))
			if oerr != nil {
				return "", "", errors.New("could not open that file")
			}
			defer f.Close()
			name := path.Base(rel)
			p, serr := br.stage(name, f)
			return p, name, serr
		}
	}
	// A test file, asked for by its name even with a project in front.
	name := path.Base(asked)
	if data, ok := sampleFile(name); ok {
		p, serr := br.stage(strings.ToLower(name), bytes.NewReader(data))
		return p, strings.ToLower(name), serr
	}
	if err != nil && strings.Contains(asked, "/") {
		return "", "", err
	}
	return "", "", fmt.Errorf("there is no file at %s. Give a file in the projects, e.g. 1/docs/report.pdf, or a test file such as sample.pdf", asked)
}

// glimpse says what is in a file a page downloaded, so the model can check
// it came out right: a PDF's pages, a picture's size, or how a text starts.
func glimpse(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	head := make([]byte, 8192)
	n, _ := io.ReadFull(f, head)
	f.Close()
	longer := n == len(head) // the file may go on past what was read
	head = head[:n]
	if n == 0 {
		return ": it is empty"
	}
	if bytes.HasPrefix(head, []byte("%PDF")) {
		return pdfGlimpse(file)
	}
	if c, format, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
		return fmt.Sprintf(": a %d×%d %s picture", c.Width, c.Height, strings.ToUpper(format))
	}
	// A text cut off in the middle of a letter is still text.
	text := head
	for i := 0; i < 3 && len(text) > 0 && !utf8.Valid(text); i++ {
		text = text[:len(text)-1]
	}
	if !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(text), "\r\n"), "\n")
	more := len(lines) > 8 || longer
	if len(lines) > 8 {
		lines = lines[:8]
	}
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		if utf8.RuneCountInString(l) > 160 {
			l = string([]rune(l)[:159]) + "…"
		}
		lines[i] = "    " + l
	}
	s := ", starting:\n" + strings.Join(lines, "\n")
	if more {
		s += "\n    …"
	}
	return s
}

// pdfGlimpse gives a PDF's number of pages and the start of each page's
// text, for the first few pages.
func pdfGlimpse(file string) (s string) {
	const damaged = ": a PDF that can't be read, so it may be damaged"
	defer func() {
		if recover() != nil {
			s = damaged
		}
	}()
	f, r, err := pdf.Open(file)
	if err != nil {
		return damaged
	}
	defer f.Close()
	n := r.NumPage()
	s = ": a PDF with " + count(n, "page", "pages")
	var pages []string
	for i := 1; i <= min(n, 8); i++ {
		text, _ := r.Page(i).GetPlainText(nil)
		if text = strings.Join(strings.Fields(text), " "); text == "" {
			pages = append(pages, fmt.Sprintf("page %d has no text", i))
			continue
		}
		if utf8.RuneCountInString(text) > 50 {
			text = string([]rune(text)[:49]) + "…"
		}
		pages = append(pages, fmt.Sprintf("page %d says %q", i, text))
	}
	if len(pages) > 0 {
		s += ": " + strings.Join(pages, ", ")
		if n > 8 {
			s += ", …"
		}
	}
	return s
}
