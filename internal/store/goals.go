package store

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"time"

	"openclose/internal/paths"
)

// Goal is what an agent chat keeps working on by itself until it is done (see
// internal/chat/goals.go).
type Goal struct {
	Text  string `json:"text"`
	State string `json:"state"`
	// Next is when it looks again, while it waits.
	Next time.Time `json:"next"`
	// Note says in a few words why it stopped, for the user.
	Note string `json:"note,omitempty"`
	// Turns are the replies it has written in a row without the user.
	Turns  int    `json:"turns"`
	Effort string `json:"effort,omitempty"`
	// Changed is when the state last changed.
	Changed time.Time `json:"changed"`
}

const (
	GoalWorking = "working"
	GoalWaiting = "waiting" // until Next
	GoalAsking  = "asking"  // for the user's answer
	GoalPaused  = "paused"  // by the user, or by the app
	GoalDone    = "done"
)

// Active says whether the goal goes on by itself.
func (g Goal) Active() bool { return g.State == GoalWorking || g.State == GoalWaiting }

// Like the folders, goals are kept apart from the chats, so changing one never
// races with a reply that is being saved.
func goalsPath() string { return filepath.Join(paths.ChatsDir(), "goals.json") }

func (s *Store) loadGoals() {
	if b, err := os.ReadFile(goalsPath()); err == nil {
		_ = json.Unmarshal(b, &s.goals)
	}
}

// Goals gives the goal of every chat that has one.
func (s *Store) Goals() map[string]Goal {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]Goal{} // never null in JSON
	maps.Copy(out, s.goals)
	return out
}

func (s *Store) Goal(chatID string) (Goal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.goals[chatID]
	return g, ok
}

// ChangeGoal runs f on a chat's goal, or on an empty one, and saves it.
// Nothing is saved for a chat that is gone.
func (s *Store) ChangeGoal(chatID string, f func(*Goal)) (Goal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.index[chatID]; !ok {
		return Goal{}, os.ErrNotExist
	}
	g := s.goals[chatID]
	state := g.State
	f(&g)
	if g.State != state {
		g.Changed = time.Now()
	}
	if s.goals == nil {
		s.goals = map[string]Goal{}
	}
	s.goals[chatID] = g
	return g, writeJSON(goalsPath(), s.goals)
}

func (s *Store) DropGoal(chatID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropGoalLocked(chatID)
}

func (s *Store) dropGoalLocked(chatID string) {
	if _, ok := s.goals[chatID]; ok {
		delete(s.goals, chatID)
		_ = writeJSON(goalsPath(), s.goals)
	}
}
