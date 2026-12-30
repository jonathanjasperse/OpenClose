package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/chat"
	"openclose/internal/store"
)

// A chat keeps the thinking level it was given, whoever set it and whatever is
// being written meanwhile. The engine is held at the start of every reply.
func TestChatKeepsItsThinkingLevel(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.chats.StopAll()
	hold := make(chan struct{})
	a.chats.EnsureModel = func(ctx context.Context, _ string, _ func()) (string, func(), error) {
		select {
		case <-hold:
		case <-ctx.Done():
		}
		return "", nil, context.Canceled
	}
	done := make(chan struct{}, 4)
	a.chats.Emit = func(e chat.Event) {
		if e.Type == "done" {
			done <- struct{}{}
		}
	}
	api := a.phoneAPI()
	post := func(route, body string, code int, into any) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", route, body, w.Code, w.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}
	var sent struct{ ID string }
	post("/send", `{"text":"first","effort":"high"}`, 200, &sent)
	level := func(want string) {
		t.Helper()
		var c store.Chat
		post("/chat", `{"id":"`+sent.ID+`"}`, 200, &c)
		if c.Effort != want || a.store.Effort(sent.ID) != want {
			t.Fatalf("the chat is at %q and %q, want %q", c.Effort, a.store.Effort(sent.ID), want)
		}
	}
	level("high")

	// Changed on the phone while the reply is on its way, which then saves the
	// chat, and next to a message that waited since before the change.
	stale, _ := a.store.GetChat(sent.ID)
	post("/send", `{"text":"second","effort":"high","chatId":"`+sent.ID+`"}`, 200, nil)
	post("/effort", `{"id":"`+sent.ID+`","effort":"low"}`, 200, nil)
	if err := a.store.SaveChat(stale); err != nil {
		t.Fatal(err)
	}
	level("low")
	close(hold)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the reply didn't end")
	}
	level("low")

	// On the computer.
	if err := a.SetChatEffort(sent.ID, "off"); err != nil {
		t.Fatal(err)
	}
	level("off")
	if a.SetChatEffort(sent.ID, "extreme") == nil {
		t.Error("took a level there isn't")
	}
	post("/effort", `{"id":"../settings","effort":"low"}`, 400, nil)
	if kept := store.Open().Effort(sent.ID); kept != "off" {
		t.Errorf("after a restart it is %q", kept)
	}
}

// Icons are kept with a chat. Those here are already, so nothing goes online.
func TestPhoneGetsTheIconsOfSources(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	const id = "0123456789abcdef01"
	if err := a.store.SaveChat(store.Chat{ID: id}); err != nil {
		t.Fatal(err)
	}
	icons := filepath.Join(store.ContextDir(id), "icons")
	if err := os.MkdirAll(icons, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"a.com": append([]byte{0, 0, 1, 0, 1, 0}, make([]byte, 40)...), "none.com": nil} {
		if err := os.WriteFile(filepath.Join(icons, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.phoneAPI().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/icon/" + id + "/a.com"); w.Code != 200 || w.Header().Get("Content-Type") != "image/x-icon" {
		t.Error("its icon:", w.Code, w.Header())
	}
	for _, path := range []string{"/icon/" + id + "/none.com", "/icon/" + id + "/127.0.0.1", "/icon/" + id + "/localhost", "/icon/ffffffffffffffffff/a.com", "/icon/" + id + "/..%2F..%2Findex.json"} {
		if w := get(path); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if err := a.DeleteChat(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(icons); err == nil {
		t.Error("deleting the chat left its icons")
	}
}
