package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/drive"
)

// Everything the phone does with Drive, over the same routes it uses.
func TestPhoneDrive(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	server := httptest.NewServer(a.phoneAPI())
	defer server.Close()
	ask := func(method, path string, body string, head ...string) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i+1 < len(head); i += 2 {
			r.Header.Set(head[i], head[i+1])
		}
		w, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Body.Close()
		b, _ := io.ReadAll(w.Body)
		return w.StatusCode, string(b), w.Header
	}
	post := func(route, body string, into any) {
		t.Helper()
		code, text, _ := ask("POST", "/drive/"+route, body)
		if code != 200 {
			t.Fatal(route, code, text)
		}
		if into != nil {
			if err := json.Unmarshal([]byte(text), into); err != nil {
				t.Fatal(route, text)
			}
		}
	}
	// Nothing works until a folder is chosen.
	if code, text, _ := ask("POST", "/drive/list", "{}"); code != 400 || !strings.Contains(text, "Choose a folder") {
		t.Fatal(code, text)
	}
	dir := t.TempDir()
	body, _ := json.Marshal(map[string]string{"path": filepath.Dir(dir) + string(filepath.Separator) + ".."})
	if code, _, _ := ask("POST", "/drive/choose", string(body)); code != 400 {
		t.Fatal("chose an odd folder")
	}
	if err := a.drive.SetFolder(dir); err != nil {
		t.Fatal(err)
	}
	var status DriveStatus
	if post("status", "{}", &status); status.Folder != dir || status.Total == 0 || status.Missing {
		t.Fatal(status)
	}
	post("folder", `{"path":"","name":"Photos"}`, nil)

	// An upload in two pieces.
	send := func(at, text string) (got drive.Uploaded) {
		t.Helper()
		code, out, _ := ask("POST", "/drive/upload?id=0123456789abcdef01&path=Photos&name="+url.QueryEscape("a & b.mp4")+"&size=10&modified=1700000000000&at="+at, text)
		_ = json.Unmarshal([]byte(out), &got)
		if at == "0" && code != 400 || at != "0" && code != 200 {
			t.Fatal(code, out)
		}
		return got
	}
	send("0", "0123")
	var arrived drive.Uploaded
	if post("arrived", `{"id":"0123456789abcdef01"}`, &arrived); arrived.At != 4 {
		t.Fatal(arrived)
	}
	if got := send("4", "456789"); got.Item == nil || got.Item.Path != "Photos/a & b.mp4" {
		t.Fatal(got)
	}
	// A player asks for parts of a video.
	file := "/drive/file?path=" + url.QueryEscape("Photos/a & b.mp4")
	if code, text, h := ask("GET", file, "", "Range", "bytes=3-5"); code != 206 || text != "345" || h.Get("Content-Type") != "video/mp4" || h.Get("Content-Range") != "bytes 3-5/10" {
		t.Fatal(code, text, h)
	}
	if code, text, _ := ask("GET", file, ""); code != 200 || text != "0123456789" {
		t.Fatal(code, text)
	}
	var items []drive.Item
	if post("list", `{"path":"Photos"}`, &items); len(items) != 1 || items[0].Kind != "video" || items[0].Modified != 1700000000000 {
		t.Fatal(items)
	}
	// An edit, and a page that could run something is only ever plain data.
	if err := os.WriteFile(filepath.Join(dir, "x.html"), []byte("<script>1</script>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, h := ask("GET", "/drive/file?path=x.html", ""); h.Get("Content-Type") != "application/octet-stream" {
		t.Fatal(h)
	}
	var page drive.Page
	post("page", `{"path":"x.html"}`, &page)
	var saved drive.Saved
	if post("save", `{"path":"x.html","rev":"`+page.Rev+`","text":"new"}`, &saved); saved.Changed || saved.Rev == page.Rev {
		t.Fatal(saved)
	}
	code, text, h := ask("GET", "/drive/zip?path=Photos&path=x.html", "")
	if code != 200 || !bytes.HasPrefix([]byte(text), []byte("PK")) || h.Get("Content-Type") != "application/zip" {
		t.Fatal(code, h)
	}
	for _, path := range []string{"/drive/file?path=..%2Fx", "/drive/file?path=.openclose%2Fstarred.json", "/drive/small?path=x.html", "/drive/zip?path=missing", "/drive/zip", "/drive/file?path=Photos"} {
		if code, text, _ := ask("GET", path, ""); code != 404 {
			t.Error(path, code, text)
		}
	}
	for route, body := range map[string]string{"trash": `{"paths":[""]}`, "erase": `{"ids":["../x"]}`, "rename": `{"path":"x.html","name":"../y"}`, "move": `{"paths":["x.html"],"to":"../"}`, "new": `{"name":"x","kind":"exe"}`} {
		if code, _, _ := ask("POST", "/drive/"+route, body); code != 400 {
			t.Error(route, code)
		}
	}
	// Forgetting the phone keeps the folder. Deleting the app's data forgets it
	// and leaves the files.
	if err := a.ForgetPhone(); err != nil || a.drive.Folder() == "" {
		t.Fatal(err)
	}
	if err := a.DeleteAllData(); err != nil || a.drive.Folder() != "" || drive.Open().Folder() != "" {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "x.html")); err != nil || string(b) != "new" {
		t.Fatal("touched the user's files", err)
	}
}
