package phone

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"openclose/internal/chat"
	"openclose/internal/store"
)

// Keep only unfinished replies. A phone returning from sleep can pick up
// mid-sentence or review an outstanding approval. Completed chats live in Store.
type Live struct {
	store.Message
	Status   string      `json:"status"`
	Approval *chat.Event `json:"approval,omitempty"`
	Used     int         `json:"used"`
	Max      int         `json:"max"`
}

type reply struct {
	Live
	content, thinking strings.Builder
}

type Events struct {
	mu      sync.Mutex
	active  map[string]*reply
	readers map[chan chat.Event]bool
	windows map[*window]bool
}

// window is a separate window that shows one chat.
type window struct {
	chat string
	each func(chat.Event)
}

// Watch follows one chat for a window of its own. now gets the reply being
// written, or nil, before each gets every event after that, so none is missed
// or comes twice. Neither may wait. stop ends it.
func (h *Events) Watch(chatID string, now func(*Live), each func(chat.Event)) (stop func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.active[chatID]; m != nil {
		live := m.Live
		live.Content, live.Thinking = m.content.String(), m.thinking.String()
		now(&live)
	} else {
		now(nil)
	}
	if h.windows == nil {
		h.windows = map[*window]bool{}
	}
	w := &window{chatID, each}
	h.windows[w] = true
	return func() {
		h.mu.Lock()
		delete(h.windows, w)
		h.mu.Unlock()
	}
}

func (h *Events) Publish(e chat.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for w := range h.windows {
		if w.chat == e.ChatID {
			w.each(e)
		}
	}
	if h.active == nil {
		h.active = make(map[string]*reply)
	}
	if e.Type == "done" {
		if m := h.active[e.ChatID]; m != nil && m.ID == e.MessageID {
			delete(h.active, e.ChatID)
		}
		e.Message = nil // fetch the canonical saved chat on completion
	} else if e.Type != "title" && e.Type != "error" && e.Type != "refresh" && e.Type != "drive" && e.Type != "goal" {
		m := h.active[e.ChatID]
		if m == nil || m.ID != e.MessageID {
			m = &reply{Live: Live{Message: store.Message{ID: e.MessageID, Role: "assistant"}}}
		}
		switch e.Type {
		case "content":
			m.content.WriteString(e.Text)
			m.Status = ""
		case "thinking":
			m.thinking.WriteString(e.Text)
		case "action":
			if e.Action != nil {
				m.Actions = append(m.Actions, *e.Action)
			}
			m.Approval = nil
			m.Status = ""
		case "sources":
			m.Sources = e.Sources
		case "approval":
			m.Approval = &e
		case "resolved":
			m.Approval = nil
			m.Status = e.Text
		case "status", "progress":
			m.Status = e.Text
		case "usage":
			m.Used = e.Used
			m.Max = e.Max
		}
		h.active[e.ChatID] = m
	}
	if e.Type == "goal" {
		e = chat.Event{Type: "refresh", ChatID: e.ChatID} // it reads goals with everything else
	}
	for ch := range h.readers {
		select {
		case ch <- e:
		default:
			// Never block the desktop on a slow phone. Reconnect with a fresh snapshot.
			close(ch)
			delete(h.readers, ch)
		}
	}
}

func (h *Events) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ch := make(chan chat.Event, 128)
	h.mu.Lock()
	if h.readers == nil {
		h.readers = make(map[chan chat.Event]bool)
	}
	h.readers[ch] = true
	snapshot := map[string]Live{}
	for k, v := range h.active {
		m := v.Live
		m.Content, m.Thinking = v.content.String(), v.thinking.String()
		snapshot[k] = m
	}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.readers, ch); h.mu.Unlock() }()
	w.Header().Set("Content-Type", "application/x-ndjson")
	rc := http.NewResponseController(w)
	send := func(v any) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(25 * time.Second))
		return json.NewEncoder(w).Encode(v) == nil && rc.Flush() == nil
	}
	if !send(map[string]any{"type": "sync", "active": snapshot}) {
		return
	}
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok || !send(e) {
				return
			}
		case <-tick.C:
			if !send(map[string]string{"type": "ping"}) {
				return
			}
		}
	}
}
