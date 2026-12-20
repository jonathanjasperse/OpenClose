package phone

import (
	"encoding/json"
	"net/http"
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

type Events struct {
	mu      sync.Mutex
	active  map[string]Live
	readers map[chan chat.Event]bool
}

func (h *Events) Publish(e chat.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == nil {
		h.active = make(map[string]Live)
	}
	if e.Type == "done" {
		if h.active[e.ChatID].ID == e.MessageID {
			delete(h.active, e.ChatID)
		}
		e.Message = nil // fetch the canonical saved chat on completion
	} else if e.Type != "title" && e.Type != "error" && e.Type != "refresh" {
		m := h.active[e.ChatID]
		if m.ID != e.MessageID {
			m = Live{Message: store.Message{ID: e.MessageID, Role: "assistant"}}
		}
		switch e.Type {
		case "content":
			m.Content += e.Text
			m.Status = ""
		case "thinking":
			m.Thinking += e.Text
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
		snapshot[k] = v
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
