package coding

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A web app stays up after the reply that started it, follows the project and
// is there for the next reply, until it is stopped.
func TestWebAppsOutliveTheReply(t *testing.T) {
	needNode(t)
	s, dir := lowProject(t, map[string]string{"server.js": serverJS, "index.html": "first"})
	s.Live = NewLive()
	defer s.Live.Close()
	s.Live.Wake()
	callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`)
	if !s.Live.Rest() || !s.Live.Rest() {
		t.Fatal("the app ended with the reply")
	}
	up := s.Live.Running()
	if len(up) != 1 || up[0].Command != "node server.js" {
		t.Fatalf("%+v", up)
	}
	page := func() string {
		r, err := http.Get(up[0].URL)
		if err != nil {
			return err.Error()
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}
	if got := page(); got != "first" {
		t.Fatal(got)
	}
	if out := callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`); !strings.Contains(out, "the reply has ended") {
		t.Fatal(out)
	}
	// What the user changes meanwhile shows.
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("second, by the user"), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(15 * time.Second); page() != "second, by the user"; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the user's change never reached the app: " + page())
		}
	}
	// The next reply finds it, and starting it again keeps its address.
	s.Live.Wake()
	if out := callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`); !strings.Contains(out, "running at "+up[0].URL) {
		t.Fatal(out)
	}
	root := s.Live.copies[s.Folders[0]].root
	if !s.Live.Rest() || !s.Live.StopAt(up[0].URL) || len(s.Live.Running()) != 0 {
		t.Fatal("it couldn't be stopped")
	}
	for end := time.Now().Add(15 * time.Second); exists(root); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the copy of a stopped app is still there")
		}
	}
	// Deleting the chat while a reply runs leaves nothing behind.
	s.Live.Wake()
	callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`)
	s.Live.End()
	if s.Live.Rest() || strings.Contains(page(), "second") {
		t.Fatal("the app outlived its chat")
	}
}

func TestAPortInUseIsExplained(t *testing.T) {
	if portTaken("Error: listen EADDRINUSE: address already in use :::3000") == "" || portTaken("SyntaxError") != "" {
		t.Fatal("wrong")
	}
}
