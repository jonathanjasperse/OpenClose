package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/chat"
	"openclose/internal/store"
)

func phoneAsk(t *testing.T, a *App) func(path, body string) *httptest.ResponseRecorder {
	t.Helper()
	api := a.phoneAPI()
	return func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w
	}
}

func TestPhoneDeletesChats(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	ask := phoneAsk(t, a)
	ids := make([]string, 3)
	for i := range ids {
		ids[i] = store.NewID()
		c := store.Chat{ID: ids[i], Title: "Chat", Coding: i == 1, Agent: i == 2}
		if err := a.store.SaveChat(c); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{`{"ids":["../settings"]}`, `{"ids":["` + ids[0] + `",""]}`} {
		if r := ask("/delete", bad); r.Code != 400 || len(a.ListChats("")) != 3 {
			t.Fatalf("%s: %d, %d chats left", bad, r.Code, len(a.ListChats("")))
		}
	}
	// One was deleted on the computer while the phone was showing it.
	gone := store.NewID()
	body, _ := json.Marshal(chatIDs{IDs: []string{ids[0], gone, ids[2]}})
	if r := ask("/delete", string(body)); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if left := a.ListChats(""); len(left) != 1 || left[0].ID != ids[1] {
		t.Fatalf("%+v", left)
	}
}

func TestPhoneKeepsContacts(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	ask := phoneAsk(t, a)
	list := func(r *httptest.ResponseRecorder) []store.Contact {
		t.Helper()
		var l []store.Contact
		if err := json.Unmarshal(r.Body.Bytes(), &l); r.Code != 200 || err != nil {
			t.Fatalf("%d %s", r.Code, r.Body.String())
		}
		return l
	}
	l := list(ask("/contact", `{"do":"save","contact":{"id":"","name":"Stefan Berg","emails":["stefan@example.com"],"bio":"My accountant"}}`))
	if len(l) != 1 || l[0].ID == "" || l[0].Created.IsZero() {
		t.Fatalf("%+v", l)
	}
	l = list(ask("/contact", `{"do":"save","contact":{"id":"`+l[0].ID+`","name":"Stefan Berg","emails":["s@example.com"],"bio":""}}`))
	if len(l) != 1 || l[0].Emails[0] != "s@example.com" || l[0].Created.IsZero() {
		t.Fatalf("%+v", l)
	}
	for _, bad := range []string{`{"do":"save","contact":{"name":"X","emails":["not an address"]}}`, `{"do":"delete","contact":{"id":"../x"}}`, `{"do":"else"}`} {
		if r := ask("/contact", bad); r.Code != 400 {
			t.Fatal("accepted", bad)
		}
	}
	if l = list(ask("/contact", `{"do":"delete","contact":{"id":"`+l[0].ID+`"}}`)); len(l) != 0 || len(list(ask("/contacts", "{}"))) != 0 {
		t.Fatal("still there")
	}
}

// The phone pauses and ends goals, and can't connect Gmail or change what the
// agent may do without asking.
func TestPhoneGoalsAndLimits(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	a.chats.Emit = func(chat.Event) {}
	ask := phoneAsk(t, a)
	id := store.NewID()
	if err := a.store.SaveChat(store.Chat{ID: id, Title: "Ferry", Agent: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.ChangeGoal(id, func(g *store.Goal) { g.Text, g.State = "Watch the ferry", store.GoalWaiting }); err != nil {
		t.Fatal(err)
	}
	if r := ask("/goal", `{"id":"`+id+`","do":"pause"}`); r.Code != 200 || a.Goals()[id].State != store.GoalPaused {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
	if r := ask("/goal", `{"id":"`+id+`","do":"end"}`); r.Code != 200 || len(a.Goals()) != 0 {
		t.Fatalf("%d %s", r.Code, r.Body.String())
	}
	for _, body := range []string{`{"id":"../x","do":"pause"}`, `{"id":"` + id + `","do":"forever"}`} {
		if r := ask("/goal", body); r.Code != 400 {
			t.Fatal("accepted", body)
		}
	}
	for _, route := range []string{"gmail", "ConnectGmail", "settings", "find", "contacts/x"} {
		if r := ask("/"+route, "{}"); r.Code != 404 {
			t.Fatal("extra route", route)
		}
	}
}

// What the agent shows from the computer is a copy, also when the file is of
// a kind that OpenClose can't read.
func TestTheAgentTakesACopy(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	dir := t.TempDir()
	for name, text := range map[string]string{"notes.txt": "hello", "clip.xyz": "\x00\x01\x02"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := a.takeFile(path, name)
		if err != nil || f.Name != name || f.Path == path {
			t.Fatalf("%s: %+v, %v", name, f, err)
		}
		if b, err := os.ReadFile(f.Path); err != nil || string(b) != text {
			t.Fatalf("%s: %q, %v", name, b, err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != text {
			t.Fatalf("the original of %s: %q, %v", name, b, err)
		}
	}
	if _, err := a.takeFile(filepath.Join(dir, "gone.txt"), "gone.txt"); err == nil {
		t.Fatal("took a file that isn't there")
	}
}
