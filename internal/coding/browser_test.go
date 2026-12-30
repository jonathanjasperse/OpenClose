package coding

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func needBrowser(t *testing.T) {
	t.Helper()
	needSandbox(t)
	if browserPath() == "" {
		t.Skip("no browser to look at pages with")
	}
}

const counterPage = `<!doctype html><html><head><title>Counter</title>
<style>body{background:#111;color:#eee;font-family:sans-serif}.card{background:#222222;color:#ffffff;padding:12px;border-radius:8px}</style></head>
<body>
<h1>Counter</h1>
<div class="card"><p id="count">Count: 0</p>
<button onclick="document.getElementById('count').textContent='Count: '+(++window.n)">Add one</button>
<button onclick="null.boom()">Break</button>
</div>
<form onsubmit="event.preventDefault(); document.getElementById('hello').textContent='Hello, '+this.who.value">
<label>Name <input name="who"></label>
</form>
<p id="hello"></p>
<label>Colour <select id="colour" onchange="document.getElementById('picked').textContent='Picked '+this.value"><option>Red</option><option>Blue</option></select></label>
<p id="picked"></p>
<a href="/second">Second page</a>
<script>window.n = 0; console.error("loaded with %d problems", 1); console.log("%cstyled", "color: red")</script>
</body></html>`

func TestPagesCanBeReadAndUsed(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/second" {
			w.Write([]byte(`<title>Second</title><h2>The second page</h2>`))
			return
		}
		w.Write([]byte(counterPage))
	}))
	defer srv.Close()
	l := NewLive()
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	out, err := l.openPage(ctx, srv.URL+"/", "", 8000, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Page "Counter"`, "Console error: loaded with 1 problems", "# Counter", `"Add one"`, "Count: 0", "styled"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if shot := l.TakeShot(); !strings.HasPrefix(shot, "data:image/jpeg;base64,") || len(shot) < 1000 {
		t.Errorf("no screenshot: %.60q", shot)
	}
	if l.TakeShot() != "" {
		t.Error("a screenshot was handed out twice")
	}
	act := func(do func(*browser) (string, error)) string {
		t.Helper()
		out, err := l.act(ctx, 8000, false, do)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := act(func(b *browser) (string, error) { return b.click(ctx, "Add one") }); !strings.Contains(out, "Count: 1") {
		t.Fatalf("clicking by text:\n%s", out)
	}
	n := regexp.MustCompile(`\[(\d+)\] button "Add one"`).FindStringSubmatch(out)
	if n == nil {
		t.Fatalf("no number for the button in:\n%s", out)
	}
	if out := act(func(b *browser) (string, error) { return b.click(ctx, n[1]) }); !strings.Contains(out, "Count: 2") {
		t.Fatalf("clicking by number:\n%s", out)
	}
	if out := act(func(b *browser) (string, error) { return b.typeInto(ctx, "Name", "Ada", true) }); !strings.Contains(out, "Hello, Ada") {
		t.Fatalf("typing and pressing Enter:\n%s", out)
	}
	if out := act(func(b *browser) (string, error) { return b.typeInto(ctx, "Colour", "Blue", false) }); !strings.Contains(out, "Picked Blue") {
		t.Fatalf("choosing from a list:\n%s", out)
	}
	if out := act(func(b *browser) (string, error) { return b.click(ctx, "Break") }); !strings.Contains(out, "Problems on the page:") || !strings.Contains(out, "boom") {
		t.Fatalf("an error on the page isn't reported:\n%s", out)
	}
	if _, err := l.act(ctx, 8000, false, func(b *browser) (string, error) { return b.click(ctx, "No such button") }); err == nil {
		t.Fatal("clicking something that isn't there succeeded")
	}
	out, err = l.openPage(ctx, "", ".card", 8000, false)
	if err != nil || !strings.Contains(out, "#222222") || !strings.Contains(out, "8px") {
		t.Fatalf("looking closely at .card (%v):\n%s", err, out)
	}
	if out := act(func(b *browser) (string, error) { return b.click(ctx, "Second page") }); !strings.Contains(out, `Page "Second"`) || !strings.Contains(out, "## The second page") {
		t.Fatalf("following a link:\n%s", out)
	}
	if text := l.browser.proc.out.String(); strings.Contains(text, "EDGE_IDENTITY") {
		t.Errorf("the browser tried to sign in:\n%s", text)
	}
}

// filesPage has an Upload button that opens a hidden file picker, a plain
// file field that takes one file, and a button that downloads a file.
const filesPage = `<!doctype html><title>Files</title>
<h1>Files</h1>
<button id="pick">Upload a file</button>
<input type="file" id="many" hidden multiple>
<label>Photo <input type="file" id="one"></label>
<p id="got">Nothing yet</p>
<button id="save">Save a copy</button>
<script>
const many = document.getElementById('many'), one = document.getElementById('one'), got = document.getElementById('got');
document.getElementById('pick').onclick = () => many.click();
many.onchange = async () => {
  const parts = [];
  for (const f of many.files) parts.push(f.name + ' ' + f.size + ' bytes ' + JSON.stringify((await f.text()).slice(0, 8)));
  got.textContent = 'Got ' + parts.join('; ');
};
one.onchange = () => { got.textContent = 'Photo ' + one.files[0].name; };
document.getElementById('save').onclick = () => {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob(['name,count\nfirst,1\nsecond,2\n'], {type: 'text/csv'}));
  a.download = 'result.csv';
  document.body.appendChild(a); a.click(); a.remove();
};
</script>`

func TestFilesCanBeChosenAndDownloadsSeen(t *testing.T) {
	needBrowser(t)
	s, _ := project(t, map[string]string{"notes.txt": "hello from the project", ".env": "SECRET=1"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(filesPage))
	}))
	defer srv.Close()
	s.Live = NewLive()
	defer s.Live.Close()
	if out := callTool(t, s, "choose_file", `{"path":"sample.pdf"}`); !strings.Contains(out, "no page is open") {
		t.Errorf("before a page is open:\n%s", out)
	}
	if out := callTool(t, s, "open_page", `{"url":"`+srv.URL+`/"}`); !strings.Contains(out, "Upload a file") {
		t.Fatal(out)
	}
	expect := func(args string, want ...string) {
		t.Helper()
		out := callTool(t, s, "choose_file", args)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: want %q in:\n%s", args, w, out)
			}
		}
	}
	// Through the button that opens the hidden picker, as a person would.
	expect(`{"element":"Upload a file","path":"sample.pdf"}`, `Chose "sample.pdf"`, `Got sample.pdf`, `bytes "%PDF-1.4"`)
	// The page's only picker that takes several files, with one of the project's own.
	expect(`{"path":"1/notes.txt, sample.csv"}`, "the page has 2 file pickers")
	expect(`{"element":"Upload a file","path":"1/notes.txt, sample.csv"}`, `Got notes.txt 22 bytes "hello fr"; sample.csv`)
	expect(`{"element":"Photo","path":"sample.png, sample.jpg"}`, "takes one file at a time")
	expect(`{"element":"Photo","path":"sample.png"}`, "Photo sample.png")
	expect(`{"element":"Upload a file","path":"1/missing.pdf"}`, "there is no file at 1/missing.pdf")
	expect(`{"element":"Upload a file","path":"1/.env"}`, "excluded")
	before := pickerWait
	pickerWait = time.Second
	expect(`{"element":"Files","path":"sample.txt"}`, "didn't open a file picker")
	pickerWait = before
	if out := callTool(t, s, "type_page", `{"element":"Photo","text":"C:\\photo.png"}`); !strings.Contains(out, "choose_file") {
		t.Errorf("typing into a file picker:\n%s", out)
	}
	if out := callTool(t, s, "click_page", `{"element":"Upload a file"}`); !strings.Contains(out, "opened a file picker") {
		t.Errorf("a click that opens a picker isn't explained:\n%s", out)
	}
	out := callTool(t, s, "click_page", `{"element":"Save a copy"}`)
	if !strings.Contains(out, "Downloaded:\n- result.csv (28 bytes), starting:\n    name,count\n    first,1") {
		t.Errorf("the download isn't reported:\n%s", out)
	}
	if out := callTool(t, s, "open_page", `{}`); strings.Contains(out, "Downloaded") {
		t.Errorf("the download is reported twice:\n%s", out)
	}
}

// On a busy computer the browser's first read of a file is slow. The page must
// be looked at after it, or the upload seems to have done nothing.
func TestSlowFilesAreWaitedFor(t *testing.T) {
	needBrowser(t)
	s, _ := project(t, map[string]string{"notes.txt": "hello from the project"})
	// Every read in this page waits for a disk that needs two seconds.
	slow := `<script>
let disk;
for (const name of ['text', 'arrayBuffer']) {
  const real = Blob.prototype[name];
  Blob.prototype[name] = async function() {
    await (disk ??= new Promise((ok) => setTimeout(ok, 2000)));
    return real.call(this);
  };
}
</script>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(filesPage + slow))
	}))
	defer srv.Close()
	s.Live = NewLive()
	defer s.Live.Close()
	if out := callTool(t, s, "open_page", `{"url":"`+srv.URL+`/"}`); !strings.Contains(out, "Upload a file") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "choose_file", `{"element":"Upload a file","path":"1/notes.txt"}`); !strings.Contains(out, "Got notes.txt 22 bytes") {
		t.Errorf("the page was looked at before it could read the file:\n%s", out)
	}
}

// Simple servers let a browser keep files for hours. After a change the AI has
// to see the new ones, not those it loaded before.
func TestPagesAreNeverOldCopies(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var version atomic.Value
	version.Store("first")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		if r.URL.Path == "/game.js" {
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprintf(w, "document.body.append('script %s')", version.Load())
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>Game</title><body><p>page %s</p><script src=game.js></script>", version.Load())
	}))
	defer srv.Close()
	l := NewLive()
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, v := range []string{"first", "second"} {
		version.Store(v)
		out, err := l.openPage(ctx, srv.URL+"/", "", 8000, false)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "page "+v) || !strings.Contains(out, "script "+v) {
			t.Errorf("wanted the %s version, got:\n%s", v, out)
		}
	}
}

func TestOnlyPagesOnThisComputerOpen(t *testing.T) {
	l := NewLive()
	defer l.Close()
	for _, raw := range []string{"https://example.com/", "http://192.168.1.10:3000/", "file:///C:/Windows/win.ini", "ftp://localhost/"} {
		if _, err := l.pageURL(raw); err == nil {
			t.Errorf("%s was allowed", raw)
		}
	}
	if _, err := l.pageURL("/settings"); err == nil || !strings.Contains(err.Error(), "start_app") {
		t.Errorf("a path with no app running: %v", err)
	}
	for raw, want := range map[string]string{
		"localhost:5173":               "http://localhost:5173",
		"http://127.0.0.1:8080/a?b=1":  "http://127.0.0.1:8080/a?b=1",
		"http://app.localhost:3000/":   "http://app.localhost:3000/",
		" `http://localhost:3000/x` ":  "http://localhost:3000/x",
		"http://[::1]:4000/":           "http://[::1]:4000/",
		"https://localhost:8443/login": "https://localhost:8443/login",
	} {
		if got, err := l.pageURL(raw); err != nil || got != want {
			t.Errorf("%q: %q %v", raw, got, err)
		}
	}
	l.last = &app{url: "http://localhost:5173/"}
	if got, _ := l.pageURL("/settings?tab=2"); got != "http://localhost:5173/settings?tab=2" {
		t.Errorf("a path on the last app: %q", got)
	}
}

// The library sites are the only part of the internet the browser can
// reach, and only when they are allowed.
func TestLibrarySitesAreTheOnlyWayOut(t *testing.T) {
	off, on := strings.Join(netArgs(false), " "), strings.Join(netArgs(true), " ")
	for _, args := range []string{off, on} {
		if !strings.Contains(args, "MAP * ~NOTFOUND") || !strings.Contains(args, "--proxy-server="+deadProxy) {
			t.Errorf("the rest of the internet isn't blocked: %s", args)
		}
	}
	direct := map[string]bool{} // sites that skip the proxy that leads nowhere
	for _, a := range netArgs(true) {
		if list, ok := strings.CutPrefix(a, "--proxy-bypass-list="); ok {
			for _, h := range strings.Split(list, ";") {
				direct[h] = true
			}
		}
	}
	for _, h := range libraryHosts {
		if strings.Contains(off, h) {
			t.Errorf("%s can be reached with libraries off: %s", h, off)
		}
		if !strings.Contains(on, "EXCLUDE "+h) || !direct[h] {
			t.Errorf("%s can't be reached with libraries on: %s", h, on)
		}
	}
	if len(direct) != len(libraryHosts) {
		t.Errorf("more than the library sites skip the proxy: %v", direct)
	}
	b := &browser{libraries: true}
	for raw, want := range map[string]bool{
		"https://cdnjs.cloudflare.com/ajax/libs/pdf-lib/1.17.1/pdf-lib.min.js": false,
		"https://unpkg.com/pdf-lib":                     false,
		"http://localhost:3000/app.js":                  false,
		"https://fonts.googleapis.com/css?family=Inter": true,
		"https://cdn.jsdelivr.net.example.com/x.js":     true,
	} {
		if got := b.outOfReach(raw); got != want {
			t.Errorf("%s out of reach: %v", raw, got)
		}
	}
	if msg := b.unreachable("https://fonts.googleapis.com/css"); !strings.Contains(msg, "https://fonts.googleapis.com/css") || !strings.Contains(msg, "unpkg.com") {
		t.Errorf("with libraries on: %s", msg)
	}
	// A file on GitHub is pointed to its copy on jsDelivr.
	if msg := b.unreachable("https://raw.githubusercontent.com/user/space/main/textures/earth.jpg"); !strings.Contains(msg, "https://cdn.jsdelivr.net/gh/user/space@main/textures/earth.jpg") {
		t.Errorf("no jsDelivr address: %s", msg)
	}
	if strings.Contains(b.unreachable("https://fonts.googleapis.com/css"), "jsDelivr serves") {
		t.Error("a jsDelivr address for a file not on GitHub")
	}
	b.libraries = false
	if strings.Contains(b.unreachable("https://raw.githubusercontent.com/user/space/main/earth.jpg"), "jsdelivr.net/gh") {
		t.Error("a jsDelivr address with libraries off")
	}
	if !b.outOfReach("https://cdn.jsdelivr.net/npm/pdf-lib") {
		t.Error("a library site is in reach with libraries off")
	}
	if msg := b.unreachable("https://cdn.jsdelivr.net/npm/pdf-lib"); !strings.Contains(msg, "can't reach the internet") || !strings.Contains(msg, "Settings") {
		t.Errorf("with libraries off: %s", msg)
	}
}

func TestJsDelivrFor(t *testing.T) {
	for raw, want := range map[string]string{
		"https://raw.githubusercontent.com/a/b/main/img/earth.jpg":                 "https://cdn.jsdelivr.net/gh/a/b@main/img/earth.jpg",
		"https://raw.githubusercontent.com/a/b/refs/heads/dev/earth.jpg":           "https://cdn.jsdelivr.net/gh/a/b@dev/earth.jpg",
		"https://raw.githubusercontent.com/a/b/refs/tags/v1.2/maps/moon%20map.png": "https://cdn.jsdelivr.net/gh/a/b@v1.2/maps/moon%20map.png",
		"https://github.com/a/b/raw/main/earth.jpg":                                "https://cdn.jsdelivr.net/gh/a/b@main/earth.jpg",
		"https://github.com/a/b/blob/1f2e3d/textures/sun.jpg":                      "https://cdn.jsdelivr.net/gh/a/b@1f2e3d/textures/sun.jpg",
		"https://github.com/a/b":                                                   "",
		"https://github.com/a/b/tree/main/textures":                                "",
		"https://raw.githubusercontent.com/a/b/main":                               "",
		"https://fonts.googleapis.com/css2?family=Inter":                           "",
	} {
		if got := jsDelivrFor(raw); got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
}

func TestConsoleTextIsFormatted(t *testing.T) {
	for _, c := range []struct {
		parts  []string
		format bool
		want   string
	}{
		{[]string{"%s failed %d times", "save", "3"}, true, "save failed 3 times"},
		{[]string{"%cBig", "font-size: 20px", "extra"}, true, "Big extra"},
		{[]string{"100%", "done"}, true, "100% done"},
		{[]string{"%s"}, true, "%s"},
		{[]string{"{\"a\":1}", "%s"}, false, "{\"a\":1} %s"},
	} {
		if got := consoleText(c.parts, c.format); got != c.want {
			t.Errorf("%q: %q", c.parts, got)
		}
	}
}
