package chat

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/search"
	"openclose/internal/store"
)

type asked struct {
	Messages []struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	} `json:"messages"`
	Tools     json.RawMessage `json:"tools"`
	MaxTokens int             `json:"max_tokens"`
}

// sentWhole are the engine's requests, read.
func (d *desk) sentWhole() []asked {
	d.t.Helper()
	var all []asked
	for _, line := range d.requests() {
		var q asked
		if err := json.Unmarshal([]byte(line), &q); err != nil {
			d.t.Fatal(err)
		}
		all = append(all, q)
	}
	return all
}

func (d *desk) load() {
	d.t.Helper()
	_, done, err := d.EnsureModel(context.Background(), "", nil)
	if err != nil {
		d.t.Fatal(err)
	}
	done()
}

func (d *desk) waitAhead() {
	d.t.Helper()
	d.ahead.mu.Lock()
	done := d.ahead.done
	d.ahead.mu.Unlock()
	if done == nil {
		d.t.Fatal("nothing was read ahead")
	}
	<-done
}

// What is read while the user types is, to the letter, how the message they
// then send begins. Anything else would be read twice.
func TestReadsAheadWhatTheReplySends(t *testing.T) {
	d := newDesk(t, "Done.", "Done again.")
	d.Search = search.New()
	defer d.Search.Close()
	project := t.TempDir()
	f, err := coding.Link(project)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Store.SaveSkill("", store.SkillText{Name: "Release notes", When: "The user asks for release notes.", Text: "Keep them short."}, ""); err != nil {
		t.Fatal(err)
	}
	req := SendRequest{Coding: true, Folders: []string{f.ID}, Permission: "yolo", Effort: "low"}
	d.ReadAhead(req)
	if d.ahead.done != nil {
		t.Fatal("read ahead without a loaded model")
	}
	d.load()
	for turn, text := range []string{"Add a button", "Now make it blue"} {
		d.ReadAhead(req)
		d.waitAhead()
		req.Text = text
		r, err := d.Send(req)
		if err != nil {
			t.Fatal(err)
		}
		d.until("the reply", func(e Event) bool { return e.Type == "done" && e.ChatID == r.ChatID })
		req.ChatID, req.Text = r.ChatID, ""
		all := d.sentWhole()
		if len(all) != 2*(turn+1) {
			t.Fatalf("%d requests after turn %d", len(all), turn)
		}
		early, real := all[len(all)-2], all[len(all)-1]
		n := len(real.Messages)
		if early.MaxTokens != 1 || real.MaxTokens < 100 || len(early.Messages) != n ||
			!reflect.DeepEqual(early.Messages[:n-1], real.Messages[:n-1]) || string(early.Tools) != string(real.Tools) {
			t.Errorf("turn %d: read ahead\n%+v\nbut sent\n%+v", turn, early.Messages[:len(early.Messages)-1], real.Messages[:n-1])
		}
		if !strings.Contains(real.Messages[n-1].Content.(string), text) {
			t.Errorf("turn %d: the message is missing: %v", turn, real.Messages[n-1])
		}
	}
	if c, _ := d.Store.GetChat(req.ChatID); len(c.Messages) != 4 {
		t.Errorf("reading ahead left something in the chat: %d messages", len(c.Messages))
	}
}

func TestReplyWaitsOnlyForItsOwnReading(t *testing.T) {
	start := func(key byte) (*ahead, chan struct{}, context.Context) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		done := make(chan struct{})
		return &ahead{key: [32]byte{key}, cancel: cancel, done: done, pct: 40}, done, ctx
	}
	(&ahead{}).join(context.Background(), [32]byte{1}, nil) // nothing was read

	a, done, reading := start(1)
	seen := make(chan int, 100)
	go func() { <-seen; close(done) }()
	a.join(context.Background(), [32]byte{1}, func(pct int) { seen <- pct })
	if reading.Err() != nil {
		t.Error("gave up what it was waiting for")
	}

	a, _, reading = start(1)
	a.join(context.Background(), [32]byte{2}, func(int) { t.Error("waited for another chat's reading") })
	if reading.Err() == nil {
		t.Error("another chat's reading went on")
	}

	a, _, reading = start(1)
	ctx, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	a.join(ctx, [32]byte{1}, func(int) {})
	if reading.Err() == nil {
		t.Error("Stop didn't stop the reading")
	}
}

// Switching web search off in a chat that has it leaves the tools alone, so
// the engine doesn't read the chat again, and a chat begun without it has no
// such tool.
func TestCodingSearchSwitch(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := New(store.Open(), llama.NewServer(), search.New())
	defer s.Search.Close()
	has := func(chat *store.Chat, off bool) (coding.Session, bool) {
		session := s.codingSession(s.here(""), chat, SendRequest{Permission: "read"}, store.Settings{NoCodingSearch: off}, false, 32768, nil)
		for _, tool := range session.Tools() {
			if tool.Function.Name == "web_search" {
				return session, true
			}
		}
		return session, false
	}
	old, fresh := &store.Chat{Coding: true}, &store.Chat{Coding: true}
	if _, ok := has(old, false); !ok || !old.CanSearch {
		t.Error("coding can't search the web")
	}
	session, ok := has(old, true)
	if !ok {
		t.Error("switching it off changed the tools of a chat that had it")
	} else if out := session.Search(context.Background(), "x"); !strings.Contains(out, "switched web search off") {
		t.Error(out)
	}
	if _, ok := has(fresh, true); ok || fresh.CanSearch {
		t.Error("offered though it is off")
	}
	if _, ok := has(fresh, false); !ok {
		t.Error("switching it on did nothing")
	}
}

func TestNewDayComesWithTheMessage(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 9, 0, 0, 0, time.Local) }
	chat := &store.Chat{Messages: []store.Message{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "5"}}}
	start := func() string { return systemPrompt(store.Settings{}, store.Recall{}, chat, false) }
	if got := newDay(chat, 0, day(28)); got != "" {
		t.Error("a new chat doesn't need telling:", got)
	}
	first := start()
	if !strings.HasPrefix(first, "Today is Monday, December 28, 2026.") {
		t.Error(first)
	}
	if got := newDay(chat, 1, day(28)); got != "" {
		t.Error("the same day told again:", got)
	}
	if got := newDay(chat, 2, day(29)); !strings.Contains(got, "today is now Tuesday, December 29, 2026") {
		t.Error("the new day wasn't told:", got)
	}
	if got := newDay(chat, 3, day(29)); got != "" {
		t.Error("the new day told twice:", got)
	}
	if start() != first {
		t.Error("the start of the prompt changed overnight")
	}
	chat.Messages[2].Compacted = true
	if got := newDay(chat, 4, day(29)); !strings.Contains(got, "December 29") {
		t.Error("condensing lost the day:", got)
	}
}
