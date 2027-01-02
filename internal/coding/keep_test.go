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
	// The copy of a stopped app stays for the next reply, like any other.
	s.Live.Wake()
	callTool(t, s, "start_app", `{"path":"1","command":"node server.js"}`)
	if got := s.Live.copies[s.Folders[0]].root; got != root {
		t.Fatal("the next reply didn't go on in the same copy")
	}
	// Deleting the chat while a reply runs leaves nothing behind.
	s.Live.End()
	if s.Live.Rest() || strings.Contains(page(), "second") {
		t.Fatal("the app outlived its chat")
	}
	waitGone(t, root)
}

// waitGone waits for a copy to be deleted, which takes a moment after a program in
// it was stopped.
func waitGone(t *testing.T, root string) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); exists(root); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the copy is still there")
		}
	}
}

// The next reply goes on in the copy the last one left, with what its commands
// made there, until the chat or the project goes.
func TestCopiesOutliveTheReply(t *testing.T) {
	s, dir, b := copied(t, map[string]string{"game.ts": "let a"})
	put(t, b.work, "game.js", "var a")
	if !s.Live.Rest() || !s.Live.Rest() || !s.Live.HasCopy() {
		t.Fatal("the copy went with the reply")
	}
	put(t, dir, "game.ts", "let changed")
	s.Live.Wake()
	again, err := s.Live.copyFor(s.Folders[0], dir, false)
	if err != nil || again != b {
		t.Fatal("the next reply got another copy", err)
	}
	want(t, b.work, "game.js", "var a")
	want(t, b.work, "game.ts", "let changed")

	// Packages the user installed meanwhile are only linked into a new copy.
	s.Live.Rest()
	put(t, dir, "node_modules/greet/index.js", "x")
	s.Live.Wake()
	next, err := s.Live.copyFor(s.Folders[0], dir, false)
	if err != nil || next == b || !next.remade || !exists(filepath.Join(next.work, "node_modules", "greet")) {
		t.Fatal("the new packages aren't there", err)
	}
	waitGone(t, b.root)

	// Removing the project deletes the copy, but not under a reply.
	s.Live.StopProject(s.Folders[0])
	if !exists(next.root) {
		t.Fatal("the copy went while a reply was using it")
	}
	s.Live.Rest()
	s.Live.StopProject(s.Folders[0])
	waitGone(t, next.root)
	if s.Live.HasCopy() {
		t.Fatal("the copy is still known")
	}
	want(t, dir, "node_modules/greet/index.js", "x")
}

// Copies can be big, so only the chats used last keep theirs.
func TestOnlyTheLastChatsKeepCopies(t *testing.T) {
	s, dir := project(t, map[string]string{"a.txt": "a"})
	var lives []*Live
	var roots []string
	for range maxIdle + 1 {
		l := NewLive()
		t.Cleanup(l.Close)
		b, err := l.copyFor(s.Folders[0], dir, false)
		if err != nil {
			t.Fatal(err)
		}
		lives, roots = append(lives, l), append(roots, b.root)
	}
	for _, l := range lives[:maxIdle] {
		l.Rest()
	}
	lives[0].Wake() // the first is used again, so the second is the oldest
	lives[0].Rest()
	if !exists(roots[1]) {
		t.Fatal("a copy went too early")
	}
	lives[maxIdle].Rest()
	waitGone(t, roots[1])
	for i, root := range roots {
		if i != 1 && !exists(root) {
			t.Error("a copy went that should have stayed:", i)
		}
	}
	// What a reply is using isn't touched when space is short.
	lives[0].Wake()
	if !dropAllIdle() || !exists(roots[0]) || lives[2].HasCopy() {
		t.Fatal("the wrong copies went")
	}
}

func TestAPortInUseIsExplained(t *testing.T) {
	if portTaken("Error: listen EADDRINUSE: address already in use :::3000") == "" || portTaken("SyntaxError") != "" {
		t.Fatal("wrong")
	}
}
