package main

import (
	"errors"
	"strings"
	"sync"
	"time"

	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/store"
)

// Keep accepted follow-ups on the computer so locking the phone or losing
// Tailscale doesn't delay them. Never replay pending work after restarting.
type phoneQueue struct {
	mu    sync.Mutex
	chats map[string]*waitingChat
}

type waitingChat struct {
	Items  []waitingMessage `json:"items"`
	Paused string           `json:"paused,omitempty"`
	due    bool             // its turn came while the first message was being changed
	now    bool             // the reply was stopped to send the first message right away
}

type waitingMessage struct {
	ID      string `json:"id"`
	Preview string `json:"preview"`
	Files   int    `json:"files"`
	request chat.SendRequest
	held    time.Time // until then the user is changing it on the phone
}

// queueHold is how long a message waits for the user who is changing it. The
// phone asks again while the text is open. If it is locked or loses the
// connection, the message goes out as it was, so the queue never gets stuck.
const queueHold = time.Minute

func (m *waitingMessage) setText(text string) {
	m.request.Text = text
	preview := []rune(strings.TrimSpace(text))
	if len(preview) > 300 {
		preview = append(preview[:300], '…')
	}
	m.Preview = string(preview)
}

func (p *phoneQueue) snapshot() map[string]waitingChat {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]waitingChat, len(p.chats))
	for id, q := range p.chats {
		out[id] = waitingChat{Items: append([]waitingMessage(nil), q.Items...), Paused: q.Paused}
	}
	return out
}

func (p *phoneQueue) clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.chats = nil
}

func (a *App) validatePhoneMessage(q chat.SendRequest) error {
	if q.ChatID != "" && !phoneID.MatchString(q.ChatID) {
		return errors.New("Choose a chat.")
	}
	if !q.Regenerate && strings.TrimSpace(q.Text) == "" && len(q.AttachmentIDs) == 0 {
		return errors.New("Type a message or attach a file.")
	}
	if q.Effort != "" && !validEffort(q.Effort) {
		return errors.New("Choose a thinking level.")
	}
	if q.ModelID != "" {
		if err := a.available(q.ModelID); err != nil {
			return err
		}
	}
	for _, id := range q.AttachmentIDs {
		if _, ok := a.store.GetFile(id); !ok {
			return errors.New("An attachment is missing. Attach it again.")
		}
	}
	return nil
}

// Enqueue and completion use the same lock. If the reply finished while
// transcribing or uploading, send now instead of waiting for another event.
func (a *App) phoneSend(q chat.SendRequest) (any, error) {
	p := &a.waiting
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := a.validatePhoneMessage(q); err != nil {
		return nil, err
	}
	q.Goal = q.Goal && q.Agent
	if !q.Coding {
		q.Folders = nil
		q.Permission = ""
	}
	if q.ChatID != "" && (a.chats.Busy(q.ChatID) || p.chats[q.ChatID] != nil) {
		if q.Regenerate {
			return nil, errors.New("Wait for the queued messages before trying again.")
		}
		c, err := a.GetChat(q.ChatID)
		if err != nil || c.Coding != q.Coding || c.Agent != q.Agent {
			return nil, errors.New("Reopen the chat and try again.")
		}
		if q.Coding {
			session := coding.Session{Folders: q.Folders, Permission: q.Permission}
			if err := session.Validate(); err != nil {
				return nil, err
			}
		}
		if p.chats == nil {
			p.chats = make(map[string]*waitingChat)
		}
		w := p.chats[q.ChatID]
		if w == nil {
			w = &waitingChat{}
			p.chats[q.ChatID] = w
		}
		if len(w.Items) >= 16 {
			return nil, errors.New("This chat has 16 messages waiting. Remove one or wait for the next reply.")
		}
		item := waitingMessage{ID: store.NewID(), Files: len(q.AttachmentIDs), request: q}
		item.setText(q.Text)
		w.Items = append(w.Items, item)
		return map[string]string{"id": q.ChatID, "queued": item.ID}, nil
	}
	result, err := a.Send(q)
	if err != nil {
		return nil, err
	}
	a.phoneChanged(result.ChatID)
	return map[string]string{"id": result.ChatID, "assistant": result.AssistantID}, nil
}

// A failed or interrupted reply may have left a project half-finished.
// Keep the queue visible until the user explicitly resumes it.
func (a *App) phoneFinished(e chat.Event) {
	p := &a.waiting
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.chats[e.ChatID]
	if w == nil || w.Paused != "" {
		return
	}
	now := w.now
	w.now = false
	if e.Interrupted && !now {
		w.Paused = "The last reply stopped. Review these messages before continuing."
	} else {
		a.sendNextLocked(e.ChatID, w)
	}
	a.events.Publish(chat.Event{Type: "refresh", ChatID: e.ChatID})
}

func (a *App) sendNextLocked(id string, w *waitingChat) {
	if a.chats.Busy(id) {
		return
	}
	if left := time.Until(w.Items[0].held); left > 0 {
		w.due = true
		time.AfterFunc(left, func() {
			a.waiting.mu.Lock()
			defer a.waiting.mu.Unlock()
			a.sendDueLocked(id)
		})
		return
	}
	q := w.Items[0].request
	err := a.validatePhoneMessage(q)
	if err == nil {
		_, err = a.Send(q)
	}
	if err != nil {
		w.Paused = err.Error()
		return
	}
	w.Items[0] = waitingMessage{}
	w.Items = w.Items[1:]
	if len(w.Items) == 0 {
		delete(a.waiting.chats, id)
	}
	a.phoneChanged(id)
}

// sendDueLocked goes on with a queue that waited for a message to be changed.
func (a *App) sendDueLocked(id string) {
	w := a.waiting.chats[id]
	if w == nil || !w.due || w.Paused != "" {
		return
	}
	w.due = false
	a.sendNextLocked(id, w)
	a.events.Publish(chat.Event{Type: "refresh", ChatID: id})
}

type queueChange struct {
	ID     string `json:"id"`
	Remove string `json:"remove"`
	Resume bool   `json:"resume"`
	Now    string `json:"now"`  // stop the reply and send this message first
	Edit   string `json:"edit"` // hold this message and answer with its text
	Save   string `json:"save"` // give this message Text and let go of it
	Text   string `json:"text"`
}

func (a *App) changeQueue(change queueChange) (any, error) {
	p := &a.waiting
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.chats[change.ID]
	if w != nil {
		if change.Resume && change.Remove == "" && w.Paused != "" {
			w.Paused = ""
			a.sendNextLocked(change.ID, w)
			return true, nil
		}
		for i := range w.Items {
			m := &w.Items[i]
			switch m.ID {
			case change.Edit:
				m.held = time.Now().Add(queueHold)
				return map[string]string{"text": m.request.Text}, nil
			case change.Save:
				if strings.TrimSpace(change.Text) == "" && m.Files == 0 {
					return nil, errors.New("Type a message, or remove it from the queue.")
				}
				m.setText(change.Text)
				m.held = time.Time{}
				a.sendDueLocked(change.ID)
				return true, nil
			case change.Now:
				first := *m
				first.held = time.Time{} // the user is done with it
				copy(w.Items[1:i+1], w.Items[:i])
				w.Items[0] = first
				w.Paused, w.due = "", false
				if w.now = a.chats.Busy(change.ID); w.now {
					a.chats.Stop(change.ID) // phoneFinished sends it
				} else {
					a.sendNextLocked(change.ID, w)
				}
				return true, nil
			case change.Remove:
				copy(w.Items[i:], w.Items[i+1:])
				w.Items[len(w.Items)-1] = waitingMessage{}
				w.Items = w.Items[:len(w.Items)-1]
				if len(w.Items) == 0 {
					delete(p.chats, change.ID)
				}
				a.sendDueLocked(change.ID)
				return true, nil
			}
		}
	}
	if change.Save != "" {
		return false, nil // sent already, so the phone keeps the new text
	}
	return nil, errors.New("This message is no longer waiting. Check the chat.")
}
