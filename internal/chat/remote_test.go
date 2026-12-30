package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"openclose/internal/llama"
	"openclose/internal/remote"
	"openclose/internal/store"
)

// far is a desk whose model runs on a server of the user's own. answer writes
// the n-th reply. There is no model on this computer.
func far(t *testing.T, answer func(w http.ResponseWriter, n int, body string)) (d *desk, asked func() []string) {
	t.Helper()
	d = newDesk(t)
	var mu sync.Mutex
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"big"}]}`)
		case "/props":
			io.WriteString(w, `{"total_slots":4,"default_generation_settings":{"n_ctx":65536},"chat_template_caps":{"supports_tool_calls":true}}`)
		case "/v1/chat/completions":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			n := len(bodies)
			bodies = append(bodies, string(b))
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			answer(w, n, string(b))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	d.EnsureModel = func(context.Context, string, func()) (string, func(), error) {
		return "", nil, errors.New("no model on this computer")
	}
	d.Remote = remote.Open()
	d.Remote.On = func() bool { return d.Store.Settings().RemoteModels }
	d.Store.UpdateSettings(func(s *store.Settings) { s.RemoteModels = true })
	if _, err := d.Remote.Save(context.Background(), remote.Draft{Kind: remote.Server, Name: "Spark", Address: s.URL}); err != nil {
		t.Fatal(err)
	}
	id := d.Remote.Choices()[0].ID
	d.Store.UpdateSettings(func(s *store.Settings) { s.DefaultModel = id })
	return d, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, bodies...) }
}

func say(w io.Writer, delta string) {
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s}]}\n\n", delta)
}

func end(w io.Writer, why string) {
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", why)
}

// An agent works with a model elsewhere as with one here: its tools run on
// this computer, and what they find goes back to the server.
func TestAgentWithAModelElsewhere(t *testing.T) {
	d, asked := far(t, func(w http.ResponseWriter, n int, body string) {
		if n == 0 {
			say(w, `{"reasoning_content":"I should look."}`)
			say(w, `{"tool_calls":[{"index":0,"id":"x","function":{"name":"find_files","arguments":"{\"name\":\"march invoice\"}"}}]}`)
			end(w, "tool_calls")
			return
		}
		say(w, `{"content":"It is in your downloads."}`)
		end(w, "stop")
	})
	r, err := d.Send(SendRequest{Agent: true, Effort: "medium", Text: "Where is the March invoice?"})
	if err != nil {
		t.Fatal(err)
	}
	m := *d.until("the reply", func(e Event) bool { return e.Type == "done" && e.ChatID == r.ChatID }).Message
	if m.Content != "It is in your downloads." || m.Error != "" || !remote.Is(m.ModelID) || len(m.Actions) != 1 {
		t.Fatalf("got %+v", m)
	}
	all := asked()
	if len(all) < 2 || !strings.Contains(all[1], "Invoice March.txt") || !strings.Contains(all[1], `"reasoning_content":"I should look."`) {
		t.Errorf("the second step was sent as %v", all)
	}
}

// Four chats are answered at once, and a fifth waits and says so.
func TestFourChatsAtOnce(t *testing.T) {
	arrived, free := make(chan int, 8), make(chan struct{})
	d, _ := far(t, func(w http.ResponseWriter, n int, body string) {
		if !strings.Contains(body, "Hello number") || strings.Contains(body, "title") {
			say(w, `{"content":"A title"}`)
			end(w, "stop")
			return
		}
		arrived <- n
		<-free
		say(w, `{"content":"Hello."}`)
		end(w, "stop")
	})
	ids := map[string]bool{}
	for i := range 5 {
		r, err := d.Send(SendRequest{Agent: true, Text: fmt.Sprint("Hello number ", i)})
		if err != nil {
			t.Fatal(err)
		}
		ids[r.ChatID] = true
	}
	for range 4 {
		select {
		case <-arrived:
		case <-time.After(20 * time.Second):
			t.Fatal("four didn't run at once")
		}
	}
	d.until("the fifth says that it waits", func(e Event) bool { return strings.HasPrefix(e.Text, "Waiting for another chat") })
	select {
	case <-arrived:
		t.Error("five ran at once")
	case <-time.After(100 * time.Millisecond):
	}
	close(free)
	for len(ids) > 0 {
		e := d.until("every reply", func(e Event) bool { return e.Type == "done" })
		if e.Message.Content != "Hello." {
			t.Errorf("got %+v", e.Message)
		}
		delete(ids, e.ChatID)
	}
}

// What was written before a connection broke is kept, with a note.
func TestABrokenConnectionKeepsTheReply(t *testing.T) {
	d, _ := far(t, func(w http.ResponseWriter, n int, body string) {
		say(w, `{"content":"The first half"}`)
		w.(http.Flusher).Flush()
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
	})
	_, m := d.say("", "Hi", false)
	if m.Content != "The first half" || !strings.Contains(m.Notice, "Spark broke off") {
		t.Errorf("got %+v", m)
	}
	// Switched off, it says what to do instead of sending anything.
	d.Store.UpdateSettings(func(s *store.Settings) { s.RemoteModels = false })
	if _, m = d.say("", "Hi again", false); !strings.Contains(m.Error, "switched off") {
		t.Errorf("got %+v", m)
	}
}

// Looking back over a chat for the memory asks the model that wrote it. A chat
// written on this computer is never sent elsewhere for that.
func TestLookingBackStaysWhereTheChatWas(t *testing.T) {
	d, asked := far(t, func(w http.ResponseWriter, n int, body string) {
		say(w, `{"content":"- likes tea"}`)
		end(w, "stop")
	})
	there := d.Store.Settings().DefaultModel
	chat := func(models ...string) (c store.Chat) {
		for _, id := range models {
			c.Messages = append(c.Messages, store.Message{Role: "user"}, store.Message{Role: "assistant", ModelID: id})
		}
		return c
	}
	for _, c := range []struct {
		chat store.Chat
		want string
	}{{chat(), ""}, {chat("qwen"), ""}, {chat(there), there}, {chat(there, "qwen"), ""}, {chat("qwen", there), there}} {
		if got := writtenBy(c.chat); got != c.want {
			t.Errorf("written by %q, not %q", got, c.want)
		}
	}
	ask := llama.Request{Messages: []llama.Message{{Role: "user", Content: "I like tea"}}, MaxTokens: 50}
	if _, err := d.askModel(context.Background(), "", ask); err == nil || len(asked()) != 0 {
		t.Errorf("sent %v, %v", asked(), err)
	}
	if out, err := d.askModel(context.Background(), there, ask); err != nil || out != "- likes tea" {
		t.Errorf("got %q, %v", out, err)
	}
	// With the service gone it isn't sent anywhere.
	d.Store.UpdateSettings(func(s *store.Settings) { s.RemoteModels = false })
	if _, err := d.askModel(context.Background(), there, ask); err == nil || len(asked()) != 1 {
		t.Errorf("sent %v, %v", asked(), err)
	}
}
