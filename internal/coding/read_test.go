package coding

import (
	"fmt"
	"strings"
	"testing"
)

func TestReadShowsNumberedLinesAndWhereToGoOn(t *testing.T) {
	var long strings.Builder
	for i := 1; i <= 450; i++ {
		fmt.Fprintf(&long, "line %d\n", i)
	}
	s, _ := project(t, map[string]string{"long.txt": long.String(), "win.txt": "a\r\nb\r\n", "empty.txt": ""})
	out := callTool(t, s, "read_file", `{"path":"1/long.txt"}`)
	if !strings.HasPrefix(out, "1/long.txt, lines 1-200 of 450:\n     1\tline 1\n") || !strings.HasSuffix(out, "   200\tline 200\n… 250 lines more. Read on with start 201.") {
		t.Fatal(out)
	}
	out = callTool(t, s, "read_file", `{"path":"1/long.txt","start":440}`)
	if !strings.HasPrefix(out, "1/long.txt, lines 440-450 of 450:") || strings.Contains(out, "Read on") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "read_file", `{"path":"1/win.txt"}`); out != "1/win.txt, all 2 lines (Windows line endings):\n     1\ta\n     2\tb\n" {
		t.Fatalf("%q", out)
	}
	if out := callTool(t, s, "read_file", `{"path":"1/empty.txt"}`); out != "1/empty.txt is empty." {
		t.Fatal(out)
	}
	if out := callTool(t, s, "read_file", `{"path":"1/long.txt","start":500}`); !strings.Contains(out, "has only 450 lines") {
		t.Fatal(out)
	}
	// The budget cuts a read short, and says where to go on.
	s.Budget = 1000
	if out := callTool(t, s, "read_file", `{"path":"1/long.txt"}`); !strings.Contains(out, "Read on with start") || len(out) > 1000 {
		t.Fatal(out)
	}
}

func TestReadSeveralFiles(t *testing.T) {
	s, _ := project(t, map[string]string{"a.txt": "one\ntwo\nthree\n", "b.txt": "b1\nb2\n"})
	out := callTool(t, s, "read_files", `{"paths":["1/a.txt:2-3","1/b.txt","1/missing.txt","1/a.txt#L2"]}`)
	for _, want := range []string{"1/a.txt, lines 2-3 of 3:\n     2\ttwo\n     3\tthree\n", "1/b.txt, all 2 lines:", "1/missing.txt: there is no file", "\n\n1/a.txt, lines 2-3 of 3:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if out := callTool(t, s, "read_files", `{"paths":["a.txt","a.txt","a.txt","a.txt","a.txt","a.txt","b.txt"]}`); !strings.Contains(out, "1 more file was not read") {
		t.Fatal(out)
	}
	if file, start, end := splitRange("1/x.css lines 10-20"); file != "1/x.css" || start != 10 || end != 20 {
		t.Fatal(file, start, end)
	}
}
