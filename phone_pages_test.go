package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

func TestPhoneOpensPages(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	srv := httptest.NewServer(a.phoneAPI())
	defer srv.Close()
	defer a.pages.close()

	dir := t.TempDir()
	for name, text := range map[string]string{
		"index.html": "<title>Star map</title><script type=module src=js/main.js></script>", "js/main.js": "export const x = 1",
		".env": "SECRET=1", ".git/config": "private", "sub/index.html": "below",
	} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}

	// An app of the project's own, which also speaks something other than HTTP
	// once it is asked to, as a page that reloads itself does.
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live" {
			c, rw, _ := http.NewResponseController(w).Hijack()
			defer c.Close()
			_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
			line, _ := rw.ReadString('\n')
			_, _ = io.WriteString(c, "heard "+line)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>My app</title>%s %s", r.Method, body)
	}))
	defer app.Close()
	hidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "not for the phone") }))
	defer hidden.Close()

	c := store.Chat{ID: store.NewID(), Coding: true, Folders: []string{f.ID}, Messages: []store.Message{
		{ID: "u", Role: "user", Content: "Also " + hidden.URL}, {ID: "a", Role: "assistant", Content: "It runs at **" + app.URL + "/**."}}}
	if err := a.store.SaveChat(c); err != nil {
		t.Fatal(err)
	}
	list := func() (pages []phonePage, problem string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"id": c.ID})
		r, err := http.Post(srv.URL+"/pages", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 {
			return nil, string(b)
		}
		if err := json.Unmarshal(b, &pages); err != nil {
			t.Fatal(err)
		}
		return pages, ""
	}
	// open gives a connection to a page, as the Android app makes one.
	open := func(id string) (net.Conn, *bufio.Reader, string) {
		t.Helper()
		conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(conn, "GET /page/%s HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: openclose-page\r\n\r\n", id)
		r := bufio.NewReader(conn)
		line, _ := r.ReadString('\n')
		if strings.Contains(line, "101") {
			for l := "x"; strings.TrimSpace(l) != ""; {
				l, _ = r.ReadString('\n')
			}
		}
		return conn, r, strings.TrimSpace(line)
	}
	ask := func(conn net.Conn, r *bufio.Reader, method, path, body string) (*http.Response, string) {
		t.Helper()
		q, _ := http.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		if err := q.Write(conn); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(r, q)
		if err != nil {
			t.Fatal(path, err)
		}
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	// Nothing is open to it before it was offered.
	appPort, hiddenPort := port(app.URL), port(hidden.URL)
	conn, _, got := open("p" + appPort)
	conn.Close()
	if !strings.Contains(got, "403") {
		t.Fatal("reached an app it wasn't offered: ", got)
	}
	pages, problem := list()
	if len(pages) < 2 || problem != "" {
		t.Fatal(pages, problem)
	}
	byID := map[string]phonePage{}
	for _, p := range pages {
		byID[p.ID] = p
	}
	if p := byID["p"+appPort]; p.Title != "My app" || !p.Mine || p.Path != "/" {
		t.Errorf("the app: %+v", p)
	}
	if p := byID["f"+f.ID]; p.Title != "Star map" || !p.Mine || p.Port < 20000 || p.Path != "/" {
		t.Errorf("the files: %+v", p)
	}

	// The app, over one connection, and with what isn't HTTP.
	conn, r, got := open("p" + appPort)
	if !strings.Contains(got, "101") {
		t.Fatal(got)
	}
	for range 2 {
		if _, b := ask(conn, r, "POST", "/", "hello"); !strings.HasSuffix(b, "POST hello") {
			t.Fatal(b)
		}
	}
	if res, _ := ask(conn, r, "GET", "/live", ""); res.StatusCode != 101 {
		t.Fatal(res.Status)
	}
	fmt.Fprint(conn, "you\n")
	if l, _ := r.ReadString('\n'); l != "heard you\n" {
		t.Fatalf("%q", l)
	}
	conn.Close()

	// The files, without what the editor leaves out, and nothing can be changed.
	conn, r, got = open("f" + f.ID)
	defer conn.Close()
	if !strings.Contains(got, "101") {
		t.Fatal(got)
	}
	if _, b := ask(conn, r, "GET", "/", ""); !strings.Contains(b, "Star map") {
		t.Fatal(b)
	}
	if res, b := ask(conn, r, "GET", "/js/main.js?v=2", ""); b != "export const x = 1" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") {
		t.Fatal(b, res.Header)
	}
	if res, _ := ask(conn, r, "GET", "/sub", ""); res.Header.Get("Location") != "/sub/" {
		t.Fatal(res.Status, res.Header)
	}
	for _, path := range []string{"/.env", "/.git/config", "/js/../.env", "/%2e%2e/secret", "/..%5csecret", "/js/%2e%2e/.env", "/nothing"} {
		if res, b := ask(conn, r, "GET", path, ""); res.StatusCode != 404 {
			t.Errorf("%s: %s %s", path, res.Status, b)
		}
	}
	if res, _ := ask(conn, r, "POST", "/index.html", "x"); res.StatusCode != 405 {
		t.Error(res.Status)
	}

	for _, id := range []string{"p" + hiddenPort, "p1", "p99999", "f" + f.ID + "js", "f000000000000000000", "x"} {
		conn, _, got := open(id)
		conn.Close()
		if strings.Contains(got, "101") {
			t.Error("opened ", id)
		}
	}

	// Switching it off ends the page that is open, and nothing opens after that.
	s := a.store.Settings()
	s.NoPhonePages = true
	a.store.UpdateSettings(func(now *store.Settings) { *now = s })
	a.pages.close()
	if _, err := r.ReadByte(); err == nil {
		t.Error("the page is still connected")
	}
	if _, problem := list(); !strings.Contains(problem, "Open project pages on your phone") {
		t.Error(problem)
	}
	conn2, _, got := open("f" + f.ID)
	conn2.Close()
	if !strings.Contains(got, "403") {
		t.Error(got)
	}
	a.pages.mu.Lock()
	defer a.pages.mu.Unlock()
	if len(a.pages.listed) != 0 {
		t.Error("the list wasn't forgotten")
	}
}

// A page that its tools have to build first would stay empty on the phone.
func TestPagesThatNeedBuilding(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := coding.Pages(f.ID); len(got) != 0 {
		t.Fatal(got)
	}
	write("index.html", `<title>App</title><script type="module" src="/src/main.tsx"></script>`)
	if got := coding.Pages(f.ID); len(got) != 0 {
		t.Fatal(got)
	}
	write("dist/index.html", `<title>App &amp; more</title><script type="module" src="/assets/index.js"></script>`)
	if got := coding.Pages(f.ID); len(got) != 1 || got[0].Dir != "dist" || got[0].Title != "App & more" {
		t.Fatal(got)
	}
	write("game.html", `<title>Game</title>`)
	if got := coding.Pages(f.ID); len(got) != 1 || got[0].File != "game.html" {
		t.Fatal(got)
	}
}
