//go:build e2e

package chat

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

// TestE2ECodingRuns gives a real model two jobs that need it to run its
// work: failing tests to fix, and a page whose button does nothing, which it
// has to start, look at, fix and try. codingService says which model it uses.
func TestE2ECodingRuns(t *testing.T) {
	base := runnableDir(t)
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(base, "data"))
	svc, events := codingService(t)

	dir := filepath.Join(base, "project")
	files := map[string]string{
		"package.json": `{
  "name": "tally",
  "version": "1.0.0",
  "private": true,
  "scripts": {
    "start": "node server.js",
    "test": "node --test"
  }
}
`,
		"math.js": `// Small helpers for the tally page.
function add(a, b) {
  return a - b;
}

function total(items) {
  return items.reduce((sum, n) => add(sum, n), 0);
}

module.exports = { add, total };
`,
		"math.test.js": `const test = require("node:test");
const assert = require("node:assert");
const { add, total } = require("./math");

test("add puts two numbers together", () => {
  assert.strictEqual(add(2, 3), 5);
});

test("total adds up a list", () => {
  assert.strictEqual(total([1, 2, 3]), 6);
});
`,
		"server.js": `const http = require("http");
const fs = require("fs");
const path = require("path");

const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" };
const port = process.env.PORT || 3000;

http.createServer((req, res) => {
  const name = req.url === "/" ? "index.html" : req.url.slice(1).split("?")[0];
  const file = path.join(__dirname, "public", name);
  fs.readFile(file, (err, data) => {
    if (err) {
      res.writeHead(404);
      res.end("Not found");
      return;
    }
    res.writeHead(200, { "Content-Type": types[path.extname(file)] || "text/plain" });
    res.end(data);
  });
}).listen(port, () => console.log("Tally is running at http://localhost:" + port));
`,
		"public/index.html": `<!doctype html>
<html>
<head>
  <title>Tally</title>
  <link rel="stylesheet" href="style.css">
</head>
<body>
  <h1>Tally</h1>
  <img src="logo.svg" alt="" width="120" height="120">
  <p id="count">Count: 0</p>
  <button id="add-one">Add one</button>
  <script src="app.js"></script>
</body>
</html>
`,
		"public/app.js": `let count = 0;
const shown = document.getElementById("count");

document.getElementById("add_one").addEventListener("click", () => {
  count += 1;
  shown.textContent = "Count: " + count;
});
`,
		"public/logo.svg":  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><polygon points="50,5 95,95 5,95" fill="#ffd400"/></svg>`,
		"public/style.css": "body { font-family: sans-serif; background: #111; color: #eee; }\nbutton { padding: 8px 16px; }\n",
	}
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	original := snapshotDir(t, dir)
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	chatID := ""
	ask := func(text string) store.Message {
		t.Helper()
		start := time.Now()
		r, err := svc.Send(SendRequest{ChatID: chatID, Coding: true, Folders: []string{f.ID}, Permission: "yolo", Effort: "low", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		chatID = r.ChatID
		m := waitLogged(t, events, chatID, 40*time.Minute)
		t.Logf("=== %d steps in %s. Reply: %s", len(m.Actions), time.Since(start).Round(time.Second), m.Content)
		if m.Error != "" {
			t.Fatal(m.Error)
		}
		return m
	}
	results := func(m store.Message, tool string) []string {
		var out []string
		for _, a := range m.Actions {
			if strings.HasPrefix(a.Label, tool) {
				out = append(out, a.Result)
			}
		}
		return out
	}
	// 1. Failing tests: run them, fix the code, run them again.
	m := ask("The tests fail. Run them, fix the code, and run them again to check they pass.")
	got, _ := os.ReadFile(filepath.Join(dir, "math.js"))
	if !strings.Contains(string(got), "a + b") {
		t.Errorf("add isn't fixed:\n%s", got)
	}
	runs := results(m, "run_command")
	if len(runs) < 2 || !strings.HasPrefix(runs[len(runs)-1], "Passed") {
		t.Errorf("it didn't run the tests before and after: %q", runs)
	}

	// 2. A broken button: start the app, look, fix, and try it.
	m = ask("Clicking Add one on the page does nothing. Start the app, find out why, fix it, and check in the browser that clicking Add one shows Count: 1.")
	got, _ = os.ReadFile(filepath.Join(dir, "public", "app.js"))
	if !strings.Contains(string(got), `"add-one"`) && !strings.Contains(string(got), `'add-one'`) {
		t.Errorf("the button isn't fixed:\n%s", got)
	}
	for _, tool := range []string{"start_app", "open_page", "click_page"} {
		if len(results(m, tool)) == 0 {
			t.Errorf("it didn't use %s", tool)
		}
	}
	clicked := false
	for _, r := range results(m, "click_page") {
		clicked = clicked || strings.Contains(r, "Count: 1")
	}
	if !clicked {
		t.Error("it never saw Count: 1 after a click")
	}

	// 3. Something only the screenshot shows: the logo has no text at all.
	if svc.LLM.Vision() {
		m = ask("Look at the page in the browser and tell me the shape and colour of the logo above the count. Answer from what you see, without reading any files.")
		reply := strings.ToLower(m.Content)
		if !strings.Contains(reply, "triangle") || !strings.Contains(reply, "yellow") {
			t.Errorf("it didn't see the yellow triangle: %s", m.Content)
		}
		for _, a := range m.Actions {
			if strings.HasPrefix(a.Label, "read") {
				t.Errorf("it read a file instead of looking: %s", a.Label)
			}
		}
	} else {
		t.Log("The model can't see pictures, so screenshots weren't tried.")
	}

	// 4. Asked to see the result, it sends a screenshot that shows in the reply.
	m = ask("Send me a screenshot of the finished page so I can see it.")
	sent := 0
	for _, a := range m.Actions {
		if a.Shot == nil {
			continue
		}
		sent++
		f, ok := svc.Store.GetFile(a.Shot.File)
		if st, err := os.Stat(f.Path); !ok || err != nil || st.Size() < 1000 || f.Kind != "image" || f.ChatID != chatID {
			t.Errorf("the screenshot wasn't saved: %+v %v", f, err)
		}
		t.Logf("Sent a %dx%d screenshot, %q: %s", a.Shot.Width, a.Shot.Height, a.Shot.Caption, a.Result)
	}
	if sent == 0 {
		t.Errorf("it didn't send a screenshot: %q", results(m, ""))
	}

	// Undoing every reply puts the folder back as it was.
	for _, e := range coding.History() {
		if out, err := coding.Undo(e.ID, false, true); err != nil || !out.Done || len(out.Kept) > 0 {
			t.Fatal(out, err)
		}
	}
	if now := snapshotDir(t, dir); now != original {
		t.Errorf("undo left the folder changed:\n%s\nwas\n%s", now, original)
	}
}

// runnableDir is a test folder that sandboxed programs can reach. On Windows
// they may be refused AppData, where test folders usually go, and Node.js looks
// at every folder in a path, so it is in the home folder, like the app's copies.
func runnableDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return t.TempDir()
	}
	home, _ := os.UserHomeDir()
	dir, err := os.MkdirTemp(home, ".openclose-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for try := 0; try < 20 && os.RemoveAll(dir) != nil; try++ {
			time.Sleep(250 * time.Millisecond)
		}
	})
	return dir
}
