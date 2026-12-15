package coding

import (
	"bytes"
	"encoding/base64"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// trimmedPDF is what a web page made with pdf-lib saved after keeping pages
// 1, 3, 4 and 6 of a six-page PDF. pdf-lib packs its objects into compressed
// streams, which the reader has to unpack.
const trimmedPDF = "JVBERi0xLjcKJYGBgYEKCjUgMCBvYmoKPDwKL0xlbmd0aCA0Mwo+PgpzdHJlYW0KQlQgL0YxIDQ4IFRmIDE1MCA0MDAgVGQgKFBhZ2UgMSBvZiA2KSBUaiBFVAplbmRzdHJlYW0KZW5kb2JqCgo3IDAgb2JqCjw8Ci9MZW5ndGggNDMKPj4Kc3RyZWFtCkJUIC9GMSA0OCBUZiAxNTAgNDAwIFRkIChQYWdlIDMgb2YgNikgVGogRVQKZW5kc3RyZWFtCmVuZG9iagoKOSAwIG9iago8PAovTGVuZ3RoIDQzCj4+CnN0cmVhbQpCVCAvRjEgNDggVGYgMTUwIDQwMCBUZCAoUGFnZSA0IG9mIDYpIFRqIEVUCmVuZHN0cmVhbQplbmRvYmoKCjExIDAgb2JqCjw8Ci9MZW5ndGggNDMKPj4Kc3RyZWFtCkJUIC9GMSA0OCBUZiAxNTAgNDAwIFRkIChQYWdlIDYgb2YgNikgVGogRVQKZW5kc3RyZWFtCmVuZG9iagoKMTMgMCBvYmoKPDwKL0ZpbHRlciAvRmxhdGVEZWNvZGUKL1R5cGUgL09ialN0bQovTiA4Ci9GaXJzdCA0NgovTGVuZ3RoIDM0Mgo+PgpzdHJlYW0KeJzVUk1LxDAQvedXzFFPmaRp0spScLdbBBGW1ZPiIW7DUlgaabOi/95JuioLiicXPEwn8/HmTdInAEGCVpBBWYCCPKcINBoowEgEgVBkGQgJpdIwmzF+9/bsgK/s1o2MX3ftCA+EQFgTIn4JkZxM7pHxhd/3ARSrKvaFX9hgd37LpkEgYvNHx2rw7X7jBpg1y6ZBNIioFZlGlDX5BVlJJimmmizoTGbUwShnMsTskmrNZNpMmFhPvfkBvyRPvTr21FOvKqb4kzdyLacZ8rd9yorxG9/WNjg4qy8kSi2kUKgyKcr7c3qOwdng/+/l0v6d73+84dF/bnwfGL/dP4UUxqRgfG5HFyvAr9zuxYVuY49hURX0jq7t7Ny/ksKiqIgGTCmjptZu9PthQ8qJmDQqHQRJ+KCkKu5KBdeHEfKUpbEDhcdq+xtCc2rC8tSEQnzP+A7T6AhkCmVuZHN0cmVhbQplbmRvYmoKCjE0IDAgb2JqCjw8Ci9TaXplIDE1Ci9Sb290IDIgMCBSCi9JbmZvIDMgMCBSCi9GaWx0ZXIgL0ZsYXRlRGVjb2RlCi9UeXBlIC9YUmVmCi9MZW5ndGggNTgKL1cgWyAxIDIgMiBdCi9JbmRleCBbIDAgMTUgXQo+PgpzdHJlYW0KeJwlyNEJwCAQwNBErf0qOIeDOE736G7uZDnuJzwCnFN4IGKkRKqMfE3e1CU71XWmbv3AuuAH2V8E4QplbmRzdHJlYW0KZW5kb2JqCgpzdGFydHhyZWYKODM4CiUlRU9G"

func TestTestFilesAreReal(t *testing.T) {
	dir := t.TempDir()
	data, ok := sampleFile("sample.pdf")
	if !ok {
		t.Fatal("no sample.pdf")
	}
	p := filepath.Join(dir, "sample.pdf")
	_ = os.WriteFile(p, data, 0o644)
	got := glimpse(p)
	for _, want := range []string{"a PDF with 5 pages", `page 1 says "Page 1 of 5"`, `page 5 says "Page 5 of 5"`} {
		if !strings.Contains(got, want) {
			t.Errorf("sample.pdf: want %q in %q", want, got)
		}
	}
	for _, name := range []string{"sample.png", "Sample.JPG"} {
		data, ok := sampleFile(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width != 640 || c.Height != 400 {
			t.Errorf("%s: %v %+v", name, err, c)
		}
	}
	for _, name := range []string{"sample.txt", "sample.csv", "sample.json"} {
		if data, ok := sampleFile(name); !ok || len(data) == 0 {
			t.Errorf("no %s", name)
		}
	}
	if _, ok := sampleFile("secret.pdf"); ok {
		t.Error("a test file that isn't one was made")
	}
	for _, name := range []string{"sample.pdf", "sample.png", "sample.jpg", "sample.txt", "sample.csv", "sample.json"} {
		if !strings.Contains(testFileList, name) {
			t.Errorf("%s isn't offered to the model", name)
		}
	}
}

func TestDownloadsAreLookedInside(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pdf, _ := base64.StdEncoding.DecodeString(trimmedPDF)
	png, _ := sampleFile("sample.png")
	long := strings.Repeat("row,1\n", 3000)
	for _, c := range []struct {
		name string
		data []byte
		want []string
	}{
		{"trimmed.pdf", pdf, []string{"a PDF with 4 pages", `page 1 says "Page 1 of 6"`, `page 2 says "Page 3 of 6"`, `page 3 says "Page 4 of 6"`, `page 4 says "Page 6 of 6"`}},
		{"broken.pdf", []byte("%PDF-1.7\nnot really"), []string{"can't be read"}},
		{"picture.png", png, []string{"a 640×400 PNG picture"}},
		{"result.csv", []byte("name,count\r\nfirst,1\r\nsecond,2\r\n"), []string{", starting:\n    name,count\n    first,1\n    second,2"}},
		{"long.csv", []byte(long), []string{"    row,1\n    …"}},
		{"empty.txt", nil, []string{"it is empty"}},
		{"data.bin", []byte{0, 1, 2, 3, 0, 5}, nil},
	} {
		got := glimpse(write(c.name, c.data))
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: want %q in %q", c.name, w, got)
			}
		}
		if c.want == nil && got != "" {
			t.Errorf("%s: want nothing, got %q", c.name, got)
		}
		if strings.Count(got, "\n") > 9 {
			t.Errorf("%s: too long:\n%s", c.name, got)
		}
	}
}

func TestChooseFileArgumentsAreReadForgivingly(t *testing.T) {
	for raw, want := range map[string]arguments{
		`{"element":"3","path":"sample.pdf, ./1\\docs\\a.pdf"}`: {Element: "3", Paths: []string{"sample.pdf", "1/docs/a.pdf"}},
		`{"files":["a.png","b.png"]}`:                           {Paths: []string{"a.png", "b.png"}},
		`{"button":"Upload","file":"sample.csv"}`:               {Element: "Upload", Paths: []string{"sample.csv"}},
	} {
		a, err := decodeArgs("choose_file", raw)
		a.Path = "" // read for every tool, and not used by this one
		if err != nil || !reflect.DeepEqual(a, want) {
			t.Errorf("%s: %+v %v", raw, a, err)
		}
	}
	if l := label("choose_file", arguments{Element: "4", Paths: []string{"sample.pdf"}}); l != "choose_file 4 · sample.pdf" {
		t.Errorf("label %q", l)
	}
}
