package chat

// Goals. An agent chat can be left on with one: when a reply ends, the app has
// the AI go on by itself until it says that the goal is reached, that it has
// to wait, or that only the user can help. Without a goal it answers and stops,
// like any other chat. Everything still needs the same OK from the user, so an
// email waits for them however long they are away.

import (
	"cmp"
	"fmt"
	"sync"
	"time"

	"openclose/internal/store"
)

const (
	// goalPause lets a message the user has waiting go first.
	goalPause = 1500 * time.Millisecond
	// goalStart gives the app time to open before it goes on with goals.
	goalStart = 15 * time.Second
	// maxGoalTurns is how many replies it writes in a row before it stops for
	// the user to have a look, so it never runs for nothing.
	maxGoalTurns = 12
)

// goalClock wakes the service when a goal is due.
type goalClock struct {
	mu    sync.Mutex
	timer *time.Timer
	off   bool // the app is closing, or the user's data is being deleted
}

// StartGoals goes on with the goals that were left on when the app closed.
func (s *Service) StartGoals() {
	s.goals.mu.Lock()
	s.goals.off = false
	s.goals.mu.Unlock()
	s.wakeGoals(goalStart)
}

func (s *Service) holdGoals() {
	s.goals.mu.Lock()
	defer s.goals.mu.Unlock()
	s.goals.off = true
	if s.goals.timer != nil {
		s.goals.timer.Stop()
	}
}

func (s *Service) goalsHeld() bool {
	s.goals.mu.Lock()
	defer s.goals.mu.Unlock()
	return s.goals.off
}

func (s *Service) wakeGoals(after time.Duration) {
	s.goals.mu.Lock()
	defer s.goals.mu.Unlock()
	if s.goals.off {
		return
	}
	if s.goals.timer != nil {
		s.goals.timer.Stop()
	}
	s.goals.timer = time.AfterFunc(after, s.tendGoals)
}

// tendGoals starts the next reply of every goal that is due, and sets the
// clock for the others.
func (s *Service) tendGoals() {
	if s.goalsHeld() {
		return
	}
	now := time.Now()
	next := time.Duration(-1)
	for chatID, g := range s.Store.Goals() {
		if !g.Active() || s.Busy(chatID) {
			continue // the end of the reply being written looks again
		}
		due := g.Changed.Add(goalPause)
		if g.State == store.GoalWaiting {
			due = g.Next
		}
		if wait := due.Sub(now); wait > 0 {
			if next < 0 || wait < next {
				next = wait
			}
			continue
		}
		if _, err := s.Send(SendRequest{ChatID: chatID, Agent: true, Goal: true, Effort: cmp.Or(s.Store.Effort(chatID), g.Effort), auto: true, Text: "Goal check"}); err != nil && !s.Busy(chatID) {
			s.setGoal(chatID, func(g *store.Goal) { g.State, g.Note = store.GoalPaused, err.Error() })
		}
	}
	if next >= 0 {
		// Never long at once: a computer that slept wakes up late.
		s.wakeGoals(min(max(next, 100*time.Millisecond), time.Minute))
	}
}

// setGoal changes a chat's goal and tells the interface.
func (s *Service) setGoal(chatID string, f func(*store.Goal)) {
	if g, err := s.Store.ChangeGoal(chatID, f); err == nil {
		s.emit(Event{ChatID: chatID, Type: "goal", Goal: &g})
	}
}

// goalAsked notes what a message the user sent means for the goal: a first
// one sets it, and later ones guide it.
func (s *Service) goalAsked(chatID string, req SendRequest) {
	if !req.Goal {
		if _, ok := s.Store.Goal(chatID); ok {
			s.EndGoal(chatID)
		}
		return
	}
	s.setGoal(chatID, func(g *store.Goal) {
		if !req.auto {
			if g.Text == "" || g.State == store.GoalDone {
				g.Text = req.Text
			}
			g.Turns = 0
			g.Effort = req.Effort
		}
		g.State, g.Note, g.Next = store.GoalWorking, "", time.Time{}
	})
}

// goalTurn decides how a goal goes on after a reply. r is nil when the reply
// failed before it began, with problem saying why.
func (s *Service) goalTurn(chatID string, r *agentRun, stopped bool, problem string) {
	g, ok := s.Store.Goal(chatID)
	if !ok || g.State != store.GoalWorking {
		return // ended or paused meanwhile
	}
	if stopped && s.goalsHeld() {
		return // the app is closing: it goes on when it is opened again
	}
	s.setGoal(chatID, func(g *store.Goal) {
		g.Turns++
		switch {
		case stopped:
			g.State, g.Note = store.GoalPaused, "You stopped it."
		case problem != "":
			g.State, g.Note = store.GoalPaused, problem
		case r.stands == "done":
			g.State = store.GoalDone
		case r.stands == "wait":
			g.State, g.Next, g.Turns = store.GoalWaiting, time.Now().Add(time.Duration(r.minutes)*time.Minute), 0
		case r.stands == "ask" || !r.did:
			// It only talked, so going on by itself would lead nowhere.
			g.State = store.GoalAsking
		case g.Turns >= maxGoalTurns:
			g.State, g.Note = store.GoalPaused, fmt.Sprintf("It wrote %d replies in a row, so it stopped for you to have a look.", g.Turns)
		default:
			g.Changed = time.Now()
		}
	})
	s.wakeGoals(goalPause)
}

// PauseGoal stops the work on a goal until the user goes on with it.
func (s *Service) PauseGoal(chatID string) {
	if g, ok := s.Store.Goal(chatID); ok && g.State != store.GoalDone {
		s.setGoal(chatID, func(g *store.Goal) { g.State, g.Note = store.GoalPaused, "" })
	}
	s.Stop(chatID)
}

// ResumeGoal goes on with a goal at once.
func (s *Service) ResumeGoal(chatID string) {
	if _, ok := s.Store.Goal(chatID); ok {
		s.setGoal(chatID, func(g *store.Goal) {
			g.State, g.Note, g.Turns, g.Changed = store.GoalWorking, "", 0, time.Now().Add(-goalPause)
		})
		s.wakeGoals(50 * time.Millisecond)
	}
}

// EndGoal forgets a chat's goal. The chat stays as it is.
func (s *Service) EndGoal(chatID string) {
	s.Store.DropGoal(chatID)
	s.emit(Event{ChatID: chatID, Type: "goal"})
}

// goalNudge is what the model reads in place of a message when it goes on by
// itself.
func goalNudge(g store.Goal, now time.Time) string {
	return "[From the app: the user isn't here now. Go on with their goal: " + g.Text + "\nIt is " + now.Format("Monday, January 2, 15:04") +
		". Take the next step with your tools, without repeating what is done. When the goal is reached, call goal with done. When there is nothing to do until later, call it with wait. When only the user can help, call it with ask.]"
}

// goalNote goes with what the user writes in a chat with a goal.
func goalNote(g store.Goal, first bool) string {
	if first {
		return "\n\n[Note from the app: this is a goal to work on by yourself, over as many replies as it takes. Begin with a tool now. At the end of each reply call goal: with done once it is reached, with wait to look again later, or with ask when only the user can help.]"
	}
	return "\n\n[Note from the app: the goal is still: " + g.Text + "]"
}
