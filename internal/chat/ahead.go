package chat

// Reading ahead. The instructions, the tools and the conversation so far are
// the same whatever the user is about to write, and a processor needs a while
// for them: 30 seconds before the first reply of a coding chat with Qwen 4 35B
// at Q5 on a Ryzen 9 7900X, and minutes for a long chat opened again after a
// restart. So the engine reads them while the user is still typing, and the
// message goes on from there. Nothing is written or saved.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// noticeTime is how long the engine may take to see that a request was given
// up. One sent sooner would be read from the start, beside the old one.
const noticeTime = 1500 * time.Millisecond

type ahead struct {
	mu     sync.Mutex
	key    [32]byte
	pct    int
	cancel context.CancelFunc
	done   chan struct{} // closed when it ends; nil before the first one
}

// aheadKey stands for everything the engine reads before the newest message.
func aheadKey(msgs []llama.Message, tools []llama.Tool) [32]byte {
	b, _ := json.Marshal([]any{msgs[:max(len(msgs)-1, 0)], tools})
	return sha256.Sum256(b)
}

// ReadAhead has the engine read a coding chat up to the message the user is
// typing. It does nothing while a reply is being written, when the model isn't
// loaded or runs elsewhere, or when the chat has to be condensed first.
func (s *Service) ReadAhead(req SendRequest) {
	if s.LLM == nil || !req.Coding || s.Writing() || !s.LLM.ToolCalls() {
		return
	}
	if req.ModelID == "" {
		req.ModelID = s.Store.Settings().DefaultModel
	}
	if on := s.LLM.Running(); on == "" || req.ModelID != "" && on != req.ModelID {
		return
	}
	var chat store.Chat
	if req.ChatID != "" {
		c, err := s.Store.GetChat(req.ChatID)
		if err != nil || !c.Coding {
			return
		}
		chat = c
	}
	if (coding.Session{Folders: req.Folders, Permission: req.Permission}).Validate() != nil {
		return
	}
	chat.Coding, chat.Folders = true, req.Folders
	idx := len(chat.Messages)
	chat.Messages = append(slices.Clone(chat.Messages), store.Message{ID: store.NewID(), Role: "user"})

	ai := s.here(s.LLM.Running())
	settings, nCtx := s.Store.Settings(), ai.NCtx()
	skills := s.Store.ActiveSkills(true)
	if chat.SkillList == "" {
		chat.SkillList = skillList(skills, nCtx)
	}
	live := coding.NewLive()
	defer live.Close()
	live.Libraries, live.Android = !settings.NoWebLibraries, settings.AndroidTesting
	session := s.codingSession(ai, &chat, req, settings, len(skills) > 0, nCtx, live)
	tools := session.Tools()
	msgs := s.codeMessages(ai, &chat, idx, "Hi", settings, session, "")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	key := aheadKey(msgs, tools)
	a := &s.ahead
	a.mu.Lock()
	before, busy := a.done, false
	if before != nil {
		select {
		case <-before:
		default:
			busy = true
		}
	}
	if busy && a.key == key {
		a.mu.Unlock()
		cancel()
		return // it is at it already
	}
	if busy {
		a.cancel()
	}
	a.key, a.cancel, a.done, a.pct = key, cancel, done, 0
	a.mu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		if busy {
			<-before
			select {
			case <-time.After(noticeTime):
			case <-ctx.Done():
			}
		}
		// A reply that started meanwhile didn't wait for this.
		if ctx.Err() != nil || s.Writing() || s.codeSize(ctx, ai, msgs, nil, tools) > codeLimit(nCtx) {
			return
		}
		s.LookBackSoon() // the user is here, so that can wait
		res, err := ai.Stream(ctx, llama.Request{Messages: msgs, Tools: tools, SerialTools: true, MaxTokens: 1, Effort: req.Effort}, func(d llama.Delta) {
			if d.ToRead > 0 {
				a.mu.Lock()
				a.pct = int(d.Progress * 100)
				a.mu.Unlock()
			}
		})
		if err == nil {
			ai.readSpeed(res)
		}
	}()
}

// join is called by a reply before its first step. What is being read for it
// is worth waiting for, since the reply goes on from there. Anything else
// stops.
func (a *ahead) join(ctx context.Context, key [32]byte, progress func(pct int)) {
	a.mu.Lock()
	done, cancel, same := a.done, a.cancel, a.key == key
	a.mu.Unlock()
	if done == nil {
		return
	}
	if !same {
		cancel()
		return
	}
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			cancel()
			return
		case <-tick.C:
			a.mu.Lock()
			pct := a.pct
			a.mu.Unlock()
			progress(pct)
		}
	}
}

// stop gives up what is being read ahead.
func (a *ahead) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}
