package llama

// Only one model is loaded at a time, but several replies, the user's choice
// in the model menu and the phone may each want a different one. This file
// decides whose turn it is. A model stays loaded while a reply is being
// written with it, so choosing another never cuts a reply off, and a model
// that was only chosen stops loading as soon as something else is wanted.

import (
	"context"
	"errors"
)

// load is a model being started, or the engine being stopped.
type load struct {
	want Launch
	// ahead says that no reply is waiting for it: the user only chose it.
	ahead   bool
	stopped bool // by Stop
	cancel  context.CancelFunc
}

var (
	errUnloaded = errors.New("The AI model was unloaded before it was ready. Send your message again.")
	// errReplaced ends the wait of a model the user chose before another one.
	errReplaced = errors.New("another model was chosen")
)

// Use loads the model a reply is written with, and keeps it loaded until done
// is called. If other replies are still being written with another model it
// waits for them, after calling waiting once so the user can be told.
func (s *Server) Use(ctx context.Context, l Launch, waiting func()) (done func(), err error) {
	if err := s.take(ctx, l, true, 0, waiting); err != nil {
		return nil, err
	}
	ended := false
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !ended {
			ended = true
			s.users--
			s.wakeLocked()
		}
	}, nil
}

// Prepare loads the model the user chose, so that the next reply starts
// quickly. Replies being written with another model finish first; until then
// State.Next names it. Only the newest choice counts, so an earlier one that
// is waiting or still loading is given up.
func (s *Server) Prepare(ctx context.Context, l Launch) error {
	s.mu.Lock()
	s.choice++
	mine := s.choice
	if s.loading != nil && s.loading.ahead && s.loading.want != l {
		s.loading.cancel()
	}
	s.wakeLocked()
	s.mu.Unlock()
	s.setNext("")
	err := s.take(ctx, l, false, mine, nil)
	s.mu.Lock()
	newest := s.choice == mine
	s.mu.Unlock()
	if newest {
		s.setNext("")
	}
	if errors.Is(err, errReplaced) {
		return nil
	}
	return err
}

// take waits for its turn and loads the model, unless it is loaded already.
func (s *Server) take(ctx context.Context, l Launch, reply bool, choice int, waiting func()) error {
	queued := false
	defer func() {
		if queued {
			s.mu.Lock()
			s.needed--
			s.wakeLocked()
			s.mu.Unlock()
		}
	}()
	for {
		s.mu.Lock()
		if !reply && s.choice != choice {
			s.mu.Unlock()
			return errReplaced
		}
		if s.running != nil && *s.running == l && s.cmd != nil && s.loading == nil {
			if reply {
				s.users++
			}
			s.mu.Unlock()
			return nil
		}
		// An engine that stopped by itself has nothing left to protect.
		free := s.loading == nil && (s.users == 0 || s.cmd == nil)
		if free && (reply || s.needed == 0) {
			loadCtx, cancel := context.WithCancel(ctx)
			mine := &load{want: l, ahead: !reply, cancel: cancel}
			s.loading = mine
			s.mu.Unlock()
			if !reply {
				s.setNext("") // it is loading now, not next
			}
			err := s.launch(loadCtx, l)
			s.mu.Lock()
			s.loading = nil
			if err == nil && reply {
				s.users++
			}
			s.wakeLocked()
			stopped := mine.stopped
			s.mu.Unlock()
			gaveUp := loadCtx.Err() != nil && ctx.Err() == nil
			cancel()
			if err != nil && stopped {
				return errUnloaded
			}
			if err != nil && gaveUp {
				continue // something else goes first: wait for the next turn
			}
			return err
		}
		if reply && s.loading != nil {
			switch {
			case s.loading.want == l:
				s.loading.ahead = false // a reply needs it now, so it must finish
			case s.loading.ahead:
				s.loading.cancel()
			}
		}
		if reply && !queued {
			queued = true
			s.needed++
		}
		busy := s.loading == nil && s.users > 0
		same := s.loading != nil && s.loading.want == l // on its way already, not next
		changed := s.changed
		s.mu.Unlock()
		if !reply {
			if !same {
				s.setNext(l.ModelID)
			}
		} else if busy && waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// wakeLocked lets everything that waits for its turn look again.
func (s *Server) wakeLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// setNext notes which model loads once the replies being written are done.
func (s *Server) setNext(id string) {
	s.mu.Lock()
	if s.state.Next == id {
		s.mu.Unlock()
		return
	}
	s.state.Next = id
	st, cb := s.state, s.OnState
	s.mu.Unlock()
	if cb != nil {
		cb(st)
	}
}

// Stop unloads the model and frees its memory, whoever is using it.
func (s *Server) Stop() {
	s.mu.Lock()
	s.choice++ // a model waiting to load isn't wanted any more
	s.wakeLocked()
	for s.loading != nil {
		s.loading.stopped = true
		s.loading.cancel()
		changed := s.changed
		s.mu.Unlock()
		<-changed
		s.mu.Lock()
	}
	s.loading = &load{cancel: func() {}} // nothing may start meanwhile
	s.state.Next = ""
	s.mu.Unlock()
	s.stopEngine()
	s.setState(State{Status: "stopped"})
	s.mu.Lock()
	s.loading = nil
	s.wakeLocked()
	s.mu.Unlock()
}
