package coding

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/store"
)

func needNode(t *testing.T) {
	t.Helper()
	needSandbox(t)
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js isn't installed")
	}
}

// server.js serves index.html, read again for every request, so a change
// the AI makes shows on the next look.
const serverJS = `const http = require("http"), fs = require("fs");
const port = process.env.PORT || 3000;
http.createServer((req, res) => {
  res.setHeader("Content-Type", "text/html");
  res.end(fs.readFileSync("index.html"));
}).listen(port, () => console.log("Listening on http://localhost:" + port));
`

func TestAppsRunAndPickUpChanges(t *testing.T) {
	needNode(t)
	s, dir := lowProject(t, map[string]string{"server.js": serverJS, "index.html": "<title>Shop</title><h1>Welcome</h1>"})
	s.Live = NewLive()
	defer s.Live.Close()
	out := callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`)
	if !strings.Contains(out, "It is running at http://localhost:") || !strings.Contains(out, closedNote) || !strings.Contains(out, "Listening on") {
		t.Fatal(out)
	}
	if browserPath() == "" {
		return
	}
	if out := callTool(t, s, "open_page", `{"url":"/"}`); !strings.Contains(out, "# Welcome") || !strings.Contains(out, "No errors on the page.") {
		t.Fatal(out)
	}
	callTool(t, s, "write_file", `{"path":"1/index.html","content":"<title>Shop</title><h1>Welcome back</h1><script>missing()</script>"}`)
	out = callTool(t, s, "open_page", `{"url":"/"}`)
	if !strings.Contains(out, "# Welcome back") || !strings.Contains(out, "missing is not defined") {
		t.Fatalf("the change didn't reach the running app:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "index.html")); !strings.Contains(string(b), "Welcome back") {
		t.Fatal("the project itself wasn't changed")
	}
	// Starting it again restarts it rather than running two.
	if out := callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`); !strings.Contains(out, "It is running at") {
		t.Fatal(out)
	}
	if len(s.Live.apps) != 1 {
		t.Fatalf("%d apps running", len(s.Live.apps))
	}
	s.Live.Close()
	if out := callTool(t, s, "open_page", `{"url":"/"}`); !strings.HasPrefix(out, "Failed") {
		t.Fatalf("pages opened after the reply ended:\n%s", out)
	}
}

func TestAppsThatStopAreReported(t *testing.T) {
	needNode(t)
	s, _ := lowProject(t, map[string]string{"a.txt": "a"})
	s.Live = NewLive()
	defer s.Live.Close()
	out := callTool(t, s, "start_app", `{"path":"1","command":"node -e \"console.error('Cannot find module express'); process.exit(3)\""}`)
	if !strings.Contains(out, "It stopped straight away (exit code 3)") || !strings.Contains(out, "Cannot find module express") {
		t.Fatal(out)
	}
}

func TestRunningAsksFirstInAskMode(t *testing.T) {
	needSandbox(t)
	s, _ := project(t, map[string]string{"a.txt": "a"})
	s.Permission = "ask"
	s.Live = NewLive()
	defer s.Live.Close()
	var asked []string
	answer := false
	s.Approve = func(label, detail string, change *store.Change) bool {
		asked = append(asked, label+"\n"+detail)
		return answer
	}
	if out := callTool(t, s, "run_command", `{"path":"1","command":"echo hi"}`); !strings.Contains(out, "declined") {
		t.Fatal(out)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "Run this command?\nIn a copy of ") || !strings.HasSuffix(asked[0], ":\necho hi") {
		t.Fatalf("%q", asked)
	}
	answer = true
	if out := callTool(t, s, "run_command", `{"path":"1","command":"echo hi"}`); !strings.HasPrefix(out, "Passed") {
		t.Fatal(out)
	}
	s.Permission = "read"
	if out := callTool(t, s, "run_command", `{"path":"1","command":"echo hi"}`); !strings.HasPrefix(out, "Failed") {
		t.Fatalf("a command ran in read-only mode:\n%s", out)
	}
}

func TestRunToolsAreOfferedWhenTheyWork(t *testing.T) {
	needSandbox(t)
	s, _ := project(t, nil)
	names := func(s Session) string {
		var n []string
		for _, tool := range s.Tools() {
			n = append(n, tool.Function.Name)
		}
		return " " + strings.Join(n, " ") + " "
	}
	if got := names(s); !strings.Contains(got, " run_command ") || strings.Contains(got, " start_app ") {
		t.Errorf("without a reply to run in: %s", got)
	}
	s.Live = NewLive()
	defer s.Live.Close()
	got := names(s)
	if !strings.Contains(got, " start_app ") {
		t.Errorf("apps aren't offered: %s", got)
	}
	if browserPath() != "" && (!strings.Contains(got, " open_page ") || !strings.Contains(got, " choose_file ")) {
		t.Errorf("pages aren't offered: %s", got)
	}
	if !strings.Contains(s.Instructions(), "run_command") {
		t.Error("the instructions don't say to test the work")
	}
	if browserPath() != "" {
		if !strings.Contains(s.Instructions(), "Pages can't load anything from the internet") {
			t.Error("the instructions don't say pages can't reach the internet")
		}
		s.Live.Libraries = true
		if !strings.Contains(s.Instructions(), "code libraries from cdnjs.cloudflare.com, cdn.jsdelivr.net, unpkg.com") {
			t.Error("the instructions don't say where pages may load code libraries from")
		}
	}
	s.Permission = "read"
	if got := names(s); strings.Contains(got, " run_command ") || strings.Contains(got, " start_app ") {
		t.Errorf("read-only mode offers running: %s", got)
	}
}

func TestAddressesArePickedFromOutput(t *testing.T) {
	for out, want := range map[string]string{
		"  VITE v7  ready\n  ➜  Local:   http://localhost:5173/\n  ➜  Network: http://192.168.1.5:5173/": "http://localhost:5173/",
		"Server listening on http://0.0.0.0:8000":                                                        "http://localhost:8000",
		" * Running on http://127.0.0.1:5000\nPress CTRL+C to quit":                                      "http://localhost:5000",
		"started server on [::]:3000, url: http://localhost:3000":                                        "http://localhost:3000",
		"nothing here": "",
	} {
		if got := addressIn(out); got != want {
			t.Errorf("%q: %q", out, got)
		}
	}
}

// A running app can put links in its copy. Changes the AI makes reach the
// copy without going through them to somewhere else.
func TestMirrorStaysInTheCopy(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	root := t.TempDir()
	outside := t.TempDir()
	work := filepath.Join(root, "project")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := linkDir(outside, filepath.Join(work, "out")); err != nil {
		t.Skip("can't make links here:", err)
	}
	l := NewLive()
	l.copies["p"] = &box{root: root, work: work, have: map[string]fileStamp{}}
	text := "changed"
	l.mirror("p", "out/x.txt", &text)
	l.mirror("p", "src/y.txt", &text)
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); err == nil {
		t.Fatal("a change went through a link out of the copy")
	}
	if b, err := os.ReadFile(filepath.Join(work, "src", "y.txt")); err != nil || string(b) != text {
		t.Fatalf("a change didn't reach the copy: %q %v", b, err)
	}
	// The whole copy swapped for a link.
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	if err := linkDir(outside, work); err != nil {
		t.Fatal(err)
	}
	l.mirror("p", "z.txt", &text)
	if _, err := os.Stat(filepath.Join(outside, "z.txt")); err == nil {
		t.Fatal("a change went through a link that replaced the copy")
	}
}
