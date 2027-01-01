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

// A waiting message can be changed. It isn't sent while its text is open on
// the phone, but a phone that went away doesn't hold up the queue for long.
func TestPhoneEditsQueue(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.chats.StopAll()
	api := a.phoneAPI()
	post := func(route, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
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
	finish := func(id string) {
		t.Helper()
		a.Stop(id)
		select {
		case e := <-done:
			e.Interrupted = false // as if the reply had been completed
			a.phoneFinished(e)
		case <-time.After(3 * time.Second):
			t.Fatal("reply didn't stop")
		}
	}
	var sent map[string]string
	send := func(chatID, text string) string {
		t.Helper()
		code, body := post("/send", `{"chatId":"`+chatID+`","text":"`+text+`"}`)
		if code != 200 || json.Unmarshal([]byte(body), &sent) != nil {
			t.Fatal(code, body)
		}
		return sent["queued"]
	}
	send("", "first")
	id := sent["id"]
	last := func() string {
		t.Helper()
		c, err := a.GetChat(id)
		if err != nil {
			t.Fatal(err)
		}
		for i := len(c.Messages) - 1; i >= 0; i-- {
			if c.Messages[i].Role == "user" {
				return c.Messages[i].Content
			}
		}
		return ""
	}
	change := func(do, message, text string) (int, string) {
		t.Helper()
		return post("/queue", `{"id":"`+id+`","`+do+`":"`+message+`","text":"`+text+`"}`)
	}

	long := strings.Repeat("word ", 100) + "end"
	second, third, fourth := send(id, long), send(id, "third"), send(id, "fourth")
	if _, body := change("edit", second, ""); body != `{"text":"`+long+`"}` {
		t.Fatalf("the phone needs the whole text to change it: %s", body)
	}
	if code, body := change("save", second, " "); code == 200 {
		t.Fatal("an empty message was saved: ", body)
	}

	// Its turn comes while it is being changed.
	finish(id)
	if a.chats.Busy(id) || last() != "first" {
		t.Fatal("sent under the user's fingers")
	}
	if _, body := change("save", second, "second, changed"); body != "true" {
		t.Fatal(body)
	}
	if !a.chats.Busy(id) || last() != "second, changed" || len(a.waiting.snapshot()[id].Items) != 2 {
		t.Fatalf("should go on with the new text: %q", last())
	}
	if _, body := change("save", second, "too late"); body != "false" {
		t.Fatal("the phone must learn that it was sent: ", body)
	}

	// Its turn hasn't come: saving changes it and sends nothing.
	change("edit", fourth, "")
	change("save", fourth, "fourth, changed")
	if q := a.waiting.snapshot()[id]; len(q.Items) != 2 || q.Items[1].Preview != "fourth, changed" || last() != "second, changed" {
		t.Fatalf("%+v", q)
	}

	// The phone went away with the text open.
	change("edit", third, "")
	a.waiting.mu.Lock()
	a.waiting.chats[id].Items[0].held = time.Now().Add(100 * time.Millisecond)
	a.waiting.mu.Unlock()
	finish(id)
	if last() != "second, changed" {
		t.Fatal("wasn't held")
	}
	for i := 0; i < 100 && last() != "third"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if last() != "third" {
		t.Fatal("the queue got stuck")
	}

	// Removing the one being changed goes on with the queue.
	fifth := send(id, "fifth")
	change("edit", fourth, "")
	finish(id)
	change("remove", fourth, "")
	if last() != "fifth" || len(a.waiting.snapshot()) != 0 || fifth == "" {
		t.Fatalf("should go on after removing it: %q", last())
	}
	finish(id)
}

// Send now stops the reply being written and sends that message first. The
// others follow after it, in their order.
func TestPhoneSendsNow(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.chats.StopAll()
	api := a.phoneAPI()
	post := func(route, body string) (int, string) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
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
	ended := func() chat.Event {
		t.Helper()
		select {
		case e := <-done:
			return e
		case <-time.After(3 * time.Second):
			t.Fatal("the reply didn't stop")
			return chat.Event{}
		}
	}
	var sent map[string]string
	send := func(chatID, text string) string {
		t.Helper()
		code, body := post("/send", `{"chatId":"`+chatID+`","text":"`+text+`"}`)
		if code != 200 || json.Unmarshal([]byte(body), &sent) != nil {
			t.Fatal(code, body)
		}
		return sent["queued"]
	}
	send("", "first")
	id := sent["id"]
	check := func(wantSent, wantWaiting string) {
		t.Helper()
		c, err := a.GetChat(id)
		if err != nil {
			t.Fatal(err)
		}
		var users, waiting []string
		for _, m := range c.Messages {
			if m.Role == "user" {
				users = append(users, m.Content)
			}
		}
		q := a.waiting.snapshot()[id]
		for _, m := range q.Items {
			waiting = append(waiting, m.Preview)
		}
		if got := strings.Join(users, ","); got != wantSent {
			t.Fatalf("sent %s, want %s", got, wantSent)
		}
		if got := strings.Join(waiting, ","); got != wantWaiting || q.Paused != "" || !a.chats.Busy(id) {
			t.Fatalf("waiting %s, want %s (paused %q)", got, wantWaiting, q.Paused)
		}
	}
	now := func(message string) {
		t.Helper()
		if code, body := post("/queue", `{"id":"`+id+`","now":"`+message+`"}`); code != 200 || body != "true" {
			t.Fatal(code, body)
		}
	}
	second, _, fourth := send(id, "second"), send(id, "third"), send(id, "fourth")

	// The last one goes first, even when it was open to be changed.
	post("/queue", `{"id":"`+id+`","edit":"`+fourth+`"}`)
	now(fourth)
	a.phoneFinished(ended())
	check("first,fourth", "second,third")
	if code, _ := post("/queue", `{"id":"`+id+`","now":"`+fourth+`"}`); code == 200 {
		t.Fatal("it was sent already")
	}

	// A stop the user asked for still pauses the rest, and Send now goes on.
	a.Stop(id)
	a.phoneFinished(ended())
	if a.chats.Busy(id) || a.waiting.snapshot()[id].Paused == "" {
		t.Fatal("the queue didn't pause")
	}
	now(second)
	check("first,fourth,second", "third")
	a.Stop(id)
	a.phoneFinished(ended())
}
