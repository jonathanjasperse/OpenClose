package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openclose/internal/coding"
)

// The phone's editor reads, searches, adds and saves project files, and what
// it saves can be undone.
func TestPhoneEditor(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	t.Setenv("OPENCLOSE_RESOURCES_DIR", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("KEY=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	defer a.search.Close()
	p, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	api := a.phoneAPI()
	post := func(route string, body map[string]any, code int, into any) string {
		t.Helper()
		body["id"] = p.ID
		data, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(string(data))))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", route, data, w.Code, w.Body.String())
		}
		text := w.Body.String()
		if into != nil {
			if err := json.Unmarshal([]byte(text), into); err != nil {
				t.Fatal(err)
			}
		}
		return text
	}
	var view coding.FileView
	post("/read", map[string]any{"path": "main.go"}, 200, &view)
	if out := post("/findin", map[string]any{"text": "package"}, 200, nil); !strings.Contains(out, "main.go") {
		t.Errorf("searching found %s", out)
	}
	var saved coding.Saved
	post("/savefile", map[string]any{"path": "main.go", "text": "package phone\n", "version": view.Version}, 200, &saved)
	if saved.Changed {
		t.Fatal("nobody else changed it")
	}
	var version string
	post("/version", map[string]any{"path": "main.go"}, 200, &version)
	if version != saved.Version {
		t.Errorf("the version is %q, not %q", version, saved.Version)
	}
	// Someone at the computer changes it. The phone's text waits for an answer.
	if err := os.WriteFile(file, []byte("package desk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	post("/savefile", map[string]any{"path": "main.go", "text": "package lost\n", "version": saved.Version}, 200, &saved)
	if b, _ := os.ReadFile(file); !saved.Changed || string(b) != "package desk\n" {
		t.Fatalf("%+v, and the file holds %q", saved, b)
	}
	post("/create", map[string]any{"path": "web", "dir": true}, 200, nil)
	post("/create", map[string]any{"path": "web/app.js"}, 200, nil)
	post("/create", map[string]any{"path": "main.go"}, 400, nil)
	for _, path := range []string{".env", "../out.txt", "web/../../out.txt", ""} {
		post("/savefile", map[string]any{"path": path, "text": "x", "force": true}, 400, nil)
		post("/create", map[string]any{"path": path}, 400, nil)
	}
	post("/savefile", map[string]any{"path": "main.go", "text": strings.Repeat("x", 9<<20)}, 400, nil)
	history := a.ChangeHistory()
	if len(history) != 1 || history[0].Title != "Changed by you on the phone" {
		t.Errorf("the history holds %+v", history)
	}
}

// The Android app passes on only the requests it lists in Remote.java. One
// missing there fails on the phone alone, looking like a lost connection.
func TestPhoneAppPassesOn(t *testing.T) {
	java, err := os.ReadFile(filepath.Join("android", "app", "src", "main", "java", "io", "openclose", "remote", "Remote.java"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`route\.matches\("([^"]+)"\)`).FindSubmatch(java)
	if list == nil {
		t.Fatal("the list of requests in Remote.java wasn't found")
	}
	passes := regexp.MustCompile("^(?:" + string(list[1]) + ")$")
	files, _ := filepath.Glob("phone*.go")
	route := regexp.MustCompile(`"POST /([a-z]+(?:/[a-z]+)?)"`)
	seen := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllSubmatch(code, -1) {
			name := string(m[1])
			if name == "upload" || name == "drive/upload" {
				continue // sent as files, not through request
			}
			seen++
			if !passes.MatchString(name) {
				t.Errorf("the Android app refuses %q: add it to the list in Remote.java", name)
			}
		}
	}
	if seen < 25 {
		t.Fatalf("only %d routes found in %v", seen, files)
	}
}
