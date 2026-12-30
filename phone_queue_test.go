package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openclose/internal/chat"
)

// Hold the engine at startup so we can submit multiple phone messages while
// the chat is busy without requiring a downloaded model or a network.
func TestPhoneFollowUps(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.chats.StopAll()
	api := a.phoneAPI()
	post := func(route, body string) map[string]string {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		var reply map[string]string
		if w.Code != 200 || (w.Body.String() != "true\n" && json.Unmarshal(w.Body.Bytes(), &reply) != nil) {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body.String())
		}
		return reply
	}
	a.chats.EnsureModel = func(ctx context.Context, _ string, _ func()) (string, func(), error) {
		<-ctx.Done()
		return "", nil, ctx.Err()
	}
	done := make(chan chat.Event, 4)
	a.chats.Emit = func(e chat.Event) {
		if e.Type == "done" {
			done <- e
		}
	}
	id := post("/send", `{"text":"first"}`)["id"]
	stop := func() chat.Event {
		t.Helper()
		a.Stop(id)
		select {
		case event := <-done:
			if !event.Interrupted {
				t.Fatal("stop did not mark the turn interrupted")
			}
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("reply didn't stop")
			return chat.Event{}
		}
	}
	f, err := a.importOne("branding/icon.png", "icon.png")
	if err != nil {
		t.Fatal(err)
	}
	prefix := `{"chatId":"` + id + `","text":"`
	second := post("/send", prefix+`second","effort":"high","webSearch":true,"attachmentIds":["`+f.ID+`"]}`)
	discard := post("/send", prefix+`remove me"}`)
	third := post("/send", prefix+`third"}`)
	if second["queued"] == "" || third["queued"] == "" {
		t.Fatal("didn't queue follow-ups")
	}
	post("/queue", `{"id":"`+id+`","remove":"`+discard["queued"]+`"}`)
	waiting := a.waiting.snapshot()[id]
	if len(waiting.Items) != 2 || waiting.Items[0].Files != 1 || waiting.Items[0].request.Effort != "high" || !waiting.Items[0].request.WebSearch {
		t.Fatalf("lost selected options: %+v", waiting)
	}
	a.phoneFinished(chat.Event{ChatID: "another", Type: "done"})
	if len(a.waiting.snapshot()[id].Items) != 2 {
		t.Fatal("unrelated completion consumed this chat's queue")
	}
	// Supply the same completion signal as a successful generation.
	e := stop()
	e.Interrupted = false
	a.phoneFinished(e)
	a.phoneFinished(e)
	saved, err := a.GetChat(id)
	if err != nil || len(saved.Messages) != 3 || saved.Messages[2].Content != "second" || len(saved.Messages[2].Attachments) != 1 {
		t.Fatalf("follow-up was lost or duplicated: %+v, %v", saved, err)
	}
	if len(a.waiting.snapshot()[id].Items) != 1 || !a.chats.Busy(id) {
		t.Fatal("should send exactly one follow-up")
	}
	a.phoneFinished(stop())
	if a.chats.Busy(id) || a.waiting.snapshot()[id].Paused == "" {
		t.Fatal("queue didn't pause on stop")
	}
	post("/queue", `{"id":"`+id+`","resume":true}`)
	saved, err = a.GetChat(id)
	if err != nil || len(saved.Messages) != 5 || saved.Messages[4].Content != "third" || len(a.waiting.snapshot()) != 0 {
		t.Fatal("incorrect order after resume")
	}
	post("/send", prefix+`don't run"}`)
	if err := a.ForgetPhone(); err != nil || len(a.waiting.snapshot()) != 0 {
		t.Fatal("revocation must clear waiting messages")
	}
	a.phoneFinished(stop())
}
