package drive

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"openclose/internal/paths"
)

func open(t *testing.T, files map[string]string) (*Drive, string) {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "Drive")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(text), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	d := Open()
	if err := d.SetFolder(dir); err != nil {
		t.Fatal(err)
	}
	return d, dir
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func names(list []Item) string {
	var out []string
	for _, it := range list {
		out = append(out, it.Path)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func content(t *testing.T, dir, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFolderChoice(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	d := Open()
	if _, err := d.List(""); !errors.Is(err, ErrNoFolder) {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	for _, bad := range []string{"", "relative", filepath.VolumeName(home) + string(filepath.Separator), home, filepath.Dir(home), paths.DataDir(), paths.FilesDir(), filepath.Dir(paths.DataDir()), filepath.Join(t.TempDir(), "missing")} {
		if d.SetFolder(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	dir := t.TempDir()
	if err := d.SetFolder(dir); err != nil {
		t.Fatal(err)
	}
	if Open().Folder() != dir {
		t.Fatal("forgot the folder")
	}
	if err := d.Forget(); err != nil || Open().Folder() != "" {
		t.Fatal("still there", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("the folder is the user's", err)
	}
}

func TestNothingOutsideIsReached(t *testing.T) {
	d, dir := open(t, map[string]string{"in.txt": "in", "a/b.txt": "b"})
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.Star([]string{"in.txt"}, true); err != nil { // makes the hidden folder
		t.Fatal(err)
	}
	bad := []string{"..", "../secret.txt", "a/../../secret.txt", "/in.txt", "a//b.txt", "./in.txt", `..\secret.txt`, `a\b.txt`, outside, filepath.ToSlash(outside),
		"in.txt\x00", ".openclose", ".openclose/starred.json", ".OpenClose/trash", ".openclose./starred.json", "OPENCL~1/starred.json", "in.txt/", "NUL/x"}
	if filepath.Separator == '\\' {
		bad = append(bad, "in.txt:stream", "in.txt::$DATA", "C:in.txt")
	}
	// A link that leads out of the folder isn't followed or listed.
	if os.Symlink(filepath.Dir(dir), filepath.Join(dir, "link")) == nil {
		bad = append(bad, "link/secret.txt", "link")
	}
	for _, p := range bad {
		if f, _, err := d.Read(p); err == nil {
			f.Close()
			t.Errorf("read %q", p)
		}
		if _, err := d.Page(p, "", 0); err == nil {
			t.Errorf("showed %q", p)
		}
		if d.Trash([]string{p}) == nil {
			t.Errorf("trashed %q", p)
		}
		if _, err := d.Rename(p, "new name"); err == nil || d.Move([]string{p}, "a") == nil || d.Copy([]string{p}, "a") == nil {
			t.Errorf("renamed, moved or copied %q", p)
		}
		if p != "link" && p != "in.txt/" {
			if d.Move([]string{"in.txt"}, p) == nil || d.Copy([]string{"in.txt"}, p) == nil {
				t.Errorf("wrote to %q", p)
			}
		}
		if err := d.Zip(io.Discard, []string{p}); err == nil {
			t.Errorf("zipped %q", p)
		}
	}
	for _, p := range []string{"", "."} {
		if d.Trash([]string{p}) == nil || d.Move([]string{p}, "a") == nil {
			t.Errorf("took the whole folder with %q", p)
		}
		if _, err := d.Rename(p, "x"); err == nil {
			t.Errorf("renamed the whole folder with %q", p)
		}
	}
	if got := names(must[[]Item](t)(d.List(""))); got != "a in.txt" {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(outside); string(b) != "secret" {
		t.Fatal("changed a file outside")
	}
	for _, name := range []string{"", " ", "a/b", `a\b`, "..", ".", "a:b", "what?", "dot.", "space ", "CON", "nul.txt", "com1.log", ".openclose", "x\ny", strings.Repeat("a", 300)} {
		if _, err := d.NewFolder("", name); err == nil {
			t.Errorf("made %q", name)
		}
		if _, err := d.Rename("in.txt", name); err == nil {
			t.Errorf("renamed to %q", name)
		}
		if got := tidyName(name); checkName(got) != nil {
			t.Errorf("%q became %q: %v", name, got, checkName(got))
		}
	}
}

func TestOrganizing(t *testing.T) {
	d, dir := open(t, map[string]string{"notes.txt": "one", "Work/notes.txt": "two", "Work/Deep/plan.txt": "plan", "desktop.ini": "x"})
	it, err := d.NewFolder("Work", "New")
	if err != nil || it.Path != "Work/New" || !it.Dir {
		t.Fatal(it, err)
	}
	if _, err := d.NewFolder("Work", "New"); err == nil {
		t.Fatal("made it twice")
	}
	if err := d.Star([]string{"notes.txt", "Work/Deep/plan.txt"}, true); err != nil {
		t.Fatal(err)
	}
	// Nothing is ever replaced.
	if err := d.Move([]string{"notes.txt"}, "Work"); err != nil {
		t.Fatal(err)
	}
	if got := names(must[[]Item](t)(d.List("Work"))); got != "Work/Deep Work/New Work/notes (1).txt Work/notes.txt" {
		t.Fatal(got)
	}
	if content(t, dir, "Work/notes.txt") != "two" || content(t, dir, "Work/notes (1).txt") != "one" {
		t.Fatal("mixed up")
	}
	if d.Move([]string{"Work"}, "Work/Deep") == nil || d.Move([]string{"Work"}, "work/deep") == nil || d.Copy([]string{"Work"}, "Work/Deep") == nil {
		t.Fatal("moved a folder into itself")
	}
	if _, err := d.Rename("Work/notes.txt", "notes (1).txt"); err == nil {
		t.Fatal("replaced a file")
	}
	// Stars follow a renamed folder.
	if _, err := d.Rename("Work", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Rename("work", "Job"); err != nil {
		t.Fatal(err)
	}
	if got := names(must[[]Item](t)(d.Starred())); got != "Job/Deep/plan.txt Job/notes (1).txt" {
		t.Fatal(got)
	}
	if err := d.Copy([]string{"Job/Deep", "Job/notes.txt"}, "Job"); err != nil {
		t.Fatal(err)
	}
	if content(t, dir, "Job/Deep (1)/plan.txt") != "plan" || content(t, dir, "Job/notes (2).txt") != "two" {
		t.Fatal("bad copy")
	}
	det := must[Details](t)(d.Details("Job"))
	if det.Files != 5 || det.Folders != 3 || det.Bytes != 3+3+3+4+4 {
		t.Fatalf("%+v", det)
	}
	found := must[Found](t)(d.Search("NOTES job", "", ""))
	if len(found.Items) != 0 {
		t.Fatal("matched the folder's name")
	}
	if found = must[Found](t)(d.Search("notes", "document", "Job")); len(found.Items) != 3 || found.Items[0].Path != "Job/notes.txt" {
		t.Fatal(found)
	}
	if r := must[[]Item](t)(d.Recent()); len(r) != 5 {
		t.Fatal(names(r))
	}
	s := must[Storage](t)(d.Storage())
	if s.Files != 5 || s.Used != 17 || s.Total == 0 || s.Free == 0 || s.Kinds["text"] != 17 {
		t.Fatalf("%+v", s)
	}
}

func TestTrashAndBack(t *testing.T) {
	d, dir := open(t, map[string]string{"a/one.txt": "1", "a/two.txt": "2", "b.txt": "b"})
	text := "1, edited"
	page := must[Page](t)(d.Page("a/one.txt", "", 0))
	if s, err := d.Save(Save{Path: "a/one.txt", Rev: page.Rev, Text: &text}); err != nil || s.Changed {
		t.Fatal(s, err)
	}
	if err := d.Star([]string{"a/one.txt", "a"}, true); err != nil {
		t.Fatal(err)
	}
	if err := d.Trash([]string{"a/one.txt", "a", "b.txt"}); err != nil {
		t.Fatal(err)
	}
	if got := names(must[[]Item](t)(d.List(""))); got != "" {
		t.Fatal(got)
	}
	if s, _ := d.Starred(); len(s) != 0 {
		t.Fatal(s)
	}
	list := must[[]Trashed](t)(d.Trashed())
	if len(list) != 3 {
		t.Fatal(list)
	}
	id := map[string]string{}
	for _, x := range list {
		id[x.Path] = x.ID
	}
	// The folder it was in is made again, and a new file at its name stays.
	if err := d.Restore([]string{id["a/one.txt"]}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("newer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.Restore([]string{id["b.txt"], id["a"]}); err != nil {
		t.Fatal(err)
	}
	if got := names(must[[]Item](t)(d.List(""))); got != "a a (1) b (1).txt b.txt" {
		t.Fatal(got)
	}
	if content(t, dir, "a/one.txt") != text || content(t, dir, "a (1)/two.txt") != "2" || content(t, dir, "b.txt") != "newer" {
		t.Fatal("wrong contents")
	}
	if got := names(must[[]Item](t)(d.Starred())); got != "a (1) a/one.txt" {
		t.Fatal(got)
	}
	v := must[Details](t)(d.Details("a/one.txt")).Versions
	if len(v) != 1 {
		t.Fatal("lost the earlier version", v)
	}
	if _, err := d.Revert("a/one.txt", v[0].ID); err != nil || content(t, dir, "a/one.txt") != "1" {
		t.Fatal(err)
	}
	if v = must[Details](t)(d.Details("a/one.txt")).Versions; len(v) != 2 {
		t.Fatal("reverting can't be undone", v)
	}
	// Deleting for good only ever takes what is in the trash.
	if d.Erase([]string{"../a"}, false) == nil || d.Erase([]string{"a"}, false) == nil {
		t.Fatal("erased by path")
	}
	if err := errors.Join(d.Trash([]string{"b.txt", "a"}), d.Erase(nil, true)); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, own, "trash")); len(left) != 0 {
		t.Fatal(left)
	}
	if got := names(must[[]Item](t)(d.List(""))); got != "a (1) b (1).txt" {
		t.Fatal(got)
	}
}

func TestVersionsFollowTheirFile(t *testing.T) {
	d, dir := open(t, map[string]string{"Docs/a.txt": "0"})
	p := "Docs/a.txt"
	save := func(text string) {
		t.Helper()
		page := must[Page](t)(d.Page(p, "", 0))
		if s, err := d.Save(Save{Path: p, Rev: page.Rev, Text: &text}); err != nil || s.Changed {
			t.Fatal(s, err)
		}
	}
	for i := range keepVersions + 5 {
		save(strings.Repeat("x", i+1))
	}
	if n := len(must[Details](t)(d.Details(p)).Versions); n != keepVersions {
		t.Fatal(n)
	}
	if _, err := d.Rename("Docs", "Papers"); err != nil {
		t.Fatal(err)
	}
	p = "Papers/a.txt"
	if err := d.Move([]string{p}, ""); err != nil {
		t.Fatal(err)
	}
	p = "a.txt"
	if n := len(must[Details](t)(d.Details(p)).Versions); n != keepVersions {
		t.Fatal(n)
	}
	// An edit on the computer isn't overwritten.
	page := must[Page](t)(d.Page(p, "", 0))
	if err := os.WriteFile(filepath.Join(dir, p), []byte("typed on the computer"), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := "typed on the phone"
	if s, err := d.Save(Save{Path: p, Rev: page.Rev, Text: &mine}); err != nil || !s.Changed {
		t.Fatal(s, err)
	}
	s, err := d.Save(Save{Path: p, Rev: page.Rev, Text: &mine, Copy: true})
	if err != nil || s.Item.Path != "a (from phone).txt" {
		t.Fatal(s, err)
	}
	if content(t, dir, p) != "typed on the computer" || content(t, dir, s.Item.Path) != mine {
		t.Fatal("lost an edit")
	}
}

func TestTextStaysAsItWasSaved(t *testing.T) {
	d, dir := open(t, map[string]string{
		"crlf.txt": "a\r\nb\r\n", "mark.txt": "\xef\xbb\xbfa\n", "ansi.txt": "caf\xe9 \x80\r\nb", "wide.txt": "\xff\xfea\x00\r\x00\n\x00", "bin.txt": "a\x00b"})
	for name, want := range map[string][3]string{
		"crlf.txt": {"a\nb\n", "a\nb\nc", "a\r\nb\r\nc"},
		"mark.txt": {"a\n", "a\nc", "\xef\xbb\xbfa\nc"},
		"ansi.txt": {"café €\nb", "café €\nç", "caf\xe9 \x80\r\n\xe7"},
		"wide.txt": {"a\n", "é\n", "\xff\xfe\xe9\x00\r\x00\n\x00"},
	} {
		page := must[Page](t)(d.Page(name, "", 0))
		if page.Shape != "text" || page.Text != want[0] {
			t.Fatalf("%s: %+v", name, page)
		}
		if _, err := d.Save(Save{Path: name, Rev: page.Rev, Text: &want[1]}); err != nil {
			t.Fatal(name, err)
		}
		if got := content(t, dir, name); got != want[2] {
			t.Errorf("%s: %q", name, got)
		}
	}
	if page := must[Page](t)(d.Page("bin.txt", "", 0)); page.Shape != "none" {
		t.Fatalf("%+v", page)
	}
}

type dropped struct {
	r io.Reader
}

func (d dropped) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	if err == io.EOF {
		err = errors.New("connection reset")
	}
	return n, err
}

func TestUploads(t *testing.T) {
	d, dir := open(t, map[string]string{"Photos/cat.jpg": "old cat"})
	taken := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	u := Upload{ID: "0123456789abcdef01", Folder: "Photos", Name: "cat.jpg", Size: 10, Modified: taken}
	nothing := func() {}
	// The connection drops after four bytes. Whatever arrived is kept.
	got, err := d.Receive(u, dropped{strings.NewReader("0123")}, nothing)
	if err == nil || got.Item != nil {
		t.Fatal(got, err)
	}
	if names(must[[]Item](t)(d.List("Photos"))) != "Photos/cat.jpg" {
		t.Fatal("half a file is showing")
	}
	if at := must[Uploaded](t)(d.Arrived(u.ID)); at.At != 4 {
		t.Fatal(at)
	}
	// The phone asks for too much and is told where to go on.
	u.At = 7
	if got, err = d.Receive(u, strings.NewReader("789"), nothing); err != nil || got.At != 4 || got.Item != nil {
		t.Fatal(got, err)
	}
	u.At = 4
	if got, err = d.Receive(u, strings.NewReader("456789"), nothing); err != nil || got.Item == nil || got.Item.Path != "Photos/cat (1).jpg" {
		t.Fatal(got, err)
	}
	if content(t, dir, "Photos/cat (1).jpg") != "0123456789" || content(t, dir, "Photos/cat.jpg") != "old cat" {
		t.Fatal("wrong contents")
	}
	if got.Item.Modified != taken.UnixMilli() {
		t.Fatal("lost when it was taken")
	}
	// A size the phone doesn't know, a name Windows can't have, a folder that is gone.
	u = Upload{ID: "0123456789abcdef02", Folder: "New/Deep", Name: `a:b?.txt`, Size: -1}
	if got, err = d.Receive(u, strings.NewReader("text"), nothing); err != nil || got.Item.Path != "New/Deep/a_b_.txt" {
		t.Fatal(got, err)
	}
	for _, bad := range []Upload{{ID: "../../x", Name: "x"}, {ID: "0123456789abcdef03", Folder: "../x", Name: "x"}, {ID: "0123456789abcdef03", Folder: ".openclose", Name: "x"}} {
		if _, err := d.Receive(bad, strings.NewReader("x"), nothing); err == nil {
			t.Errorf("took %+v", bad)
		}
	}
	// A new request ends one that is stuck.
	in, out := io.Pipe()
	stuck := make(chan error)
	u = Upload{ID: "0123456789abcdef04", Name: "big.bin", Size: 6}
	go func() {
		_, err := d.Receive(u, in, func() { in.CloseWithError(errors.New("stopped")) })
		stuck <- err
	}()
	_, _ = out.Write([]byte("012"))
	for i := 0; i < 100; i++ {
		if a, _ := d.Arrived(u.ID); a.At == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	u.At = 3
	if got, err = d.Receive(u, strings.NewReader("345"), nothing); err != nil || got.Item == nil {
		t.Fatal(got, err)
	}
	if <-stuck == nil || content(t, dir, "big.bin") != "012345" {
		t.Fatal("mixed up two requests")
	}
	if _, err := d.Receive(Upload{ID: "0123456789abcdef05", Name: "x", Size: 1 << 60}, strings.NewReader("x"), nothing); err == nil {
		t.Fatal("took more than fits")
	}
	if _, err := d.Receive(Upload{ID: "0123456789abcdef06", Name: "x", Size: 5}, dropped{strings.NewReader("x")}, nothing); err == nil {
		t.Fatal("no error")
	}
	if err := d.Cancel("0123456789abcdef06"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, own, "uploads")); len(left) != 0 {
		t.Fatal(left)
	}
}

func TestZip(t *testing.T) {
	d, _ := open(t, map[string]string{"a/b/c.txt": "c", "a/d.jpg": "d", "a/desktop.ini": "x", "e.txt": "e"})
	var b bytes.Buffer
	if err := d.Zip(&b, []string{"a/b", "a", "e.txt"}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range z.File {
		got = append(got, f.Name)
	}
	if s := strings.Join(got, " "); s != "b/ b/c.txt a/ a/b/ a/b/c.txt a/d.jpg e.txt" {
		t.Fatal(s)
	}
}

func TestSmallPictures(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 900, 300))
	img.Set(1, 1, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	d, _ := open(t, map[string]string{"p.png": b.String(), "bad.jpg": "not a picture", "x.txt": "x"})
	file := must[string](t)(d.Small("p.png", 300))
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if c, kind, err := image.DecodeConfig(f); err != nil || kind != "jpeg" || c.Width != 300 || c.Height != 100 {
		t.Fatal(c, kind, err)
	}
	if again := must[string](t)(d.Small("p.png", 300)); again != file {
		t.Fatal("made twice")
	}
	for _, p := range []string{"bad.jpg", "x.txt"} {
		if _, err := d.Small(p, 300); err == nil {
			t.Error("made a picture of", p)
		}
	}
}

func TestSheets(t *testing.T) {
	d, dir := open(t, map[string]string{"list.csv": "name;price\r\nTea;3\r\n"})
	it := must[Item](t)(d.NewFile("", "Budget", "sheet"))
	if it.Path != "Budget.xlsx" || it.Kind != "sheet" {
		t.Fatal(it)
	}
	page := must[Page](t)(d.Page(it.Path, "", 0))
	if page.Shape != "sheet" || len(page.Sheet.Names) != 1 {
		t.Fatalf("%+v", page)
	}
	edit := Save{Path: it.Path, Rev: page.Rev, Sheet: page.Sheet.Names[0]}
	edit.Cells = append(edit.Cells, cell("A1", "Tea"), cell("B1", "3"), cell("A2", "*Milk*"), cell("B2", "4"), cell("B3", "=SUM(B1:B2)"))
	s := must[Saved](t)(d.Save(edit))
	page = must[Page](t)(d.Page(it.Path, "", 0))
	if page.Rev != s.Rev || page.Sheet.Grid.Rows[2][1] != "7" || page.Sheet.Grid.Formulas[2][1] != "=SUM(B1:B2)" || page.Sheet.Grid.Rows[1][0] != "*Milk*" {
		t.Fatalf("%+v", page.Sheet)
	}
	edit.Rev, edit.Cells = s.Rev, edit.Cells[:0]
	edit.Cells = append(edit.Cells, cell("B1", "10"))
	must[Saved](t)(d.Save(edit))
	if page = must[Page](t)(d.Page(it.Path, "", 0)); page.Sheet.Grid.Rows[2][1] != "14" {
		t.Fatalf("an old total stayed: %+v", page.Sheet)
	}
	page = must[Page](t)(d.Page("list.csv", "", 0))
	must[Saved](t)(d.Save(Save{Path: "list.csv", Rev: page.Rev, Cells: append(edit.Cells[:0], cell("B2", "4,5"), cell("A3", "Milk; whole"))}))
	if got := content(t, dir, "list.csv"); got != "name;price\r\nTea;4,5\r\n\"Milk; whole\"\r\n" {
		t.Fatalf("%q", got)
	}
}
