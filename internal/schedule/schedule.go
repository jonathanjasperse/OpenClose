// Package schedule runs prompts at a chosen time: once, every day, on
// weekdays or every week. If OpenClose was closed when a prompt was due, it runs
// as soon as the app opens again.
package schedule

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"openclose/internal/paths"
	"openclose/internal/store"
)

type Task struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Prompt     string    `json:"prompt"`
	ChatID     string    `json:"chatId,omitempty"` // post into this chat; empty = a new chat each time
	WebSearch  bool      `json:"webSearch"`
	SheetMode  bool      `json:"sheetMode"`
	Agent      bool      `json:"agent,omitempty"` // for a chat in agent mode
	ModelID    string    `json:"modelId,omitempty"`
	Repeat     string    `json:"repeat"` // once, daily, weekdays, weekly
	Next       time.Time `json:"next"`
	Enabled    bool      `json:"enabled"`
	Created    time.Time `json:"created"`
	LastRun    time.Time `json:"lastRun,omitempty"`
	LastChatID string    `json:"lastChatId,omitempty"`
	LastError  string    `json:"lastError,omitempty"`
}

// Runner sends the prompt; it returns the chat it was posted in.
type Runner func(t Task) (chatID string, err error)

type Scheduler struct {
	mu       sync.Mutex
	tasks    []Task
	run      Runner
	OnChange func([]Task)
	OnRun    func(t Task, chatID string, err error)
	stop     chan struct{}
}

func file() string { return filepath.Join(paths.DataDir(), "schedules.json") }

func New(run Runner) *Scheduler {
	s := &Scheduler{run: run, stop: make(chan struct{})}
	if b, err := os.ReadFile(file()); err == nil {
		_ = json.Unmarshal(b, &s.tasks)
	}
	return s
}

// Start checks for due prompts every 20 seconds (and right away, to catch up
// on anything that came due while the app was closed).
func (s *Scheduler) Start() {
	go func() {
		time.Sleep(4 * time.Second) // let the app finish starting
		s.tick()
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.tick()
			case <-s.stop:
				return
			}
		}
	}()
}

func (s *Scheduler) Stop() { close(s.stop) }

func (s *Scheduler) List() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Task(nil), s.tasks...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled
		}
		return out[i].Next.Before(out[j].Next)
	})
	return out
}

// Save creates or updates a task.
func (s *Scheduler) Save(t Task) (Task, error) {
	t.Prompt = strings.TrimSpace(t.Prompt)
	if t.Prompt == "" {
		return t, errors.New("write the message you want to send")
	}
	switch t.Repeat {
	case "once", "daily", "weekdays", "weekly":
	default:
		t.Repeat = "once"
	}
	if t.Next.IsZero() {
		return t, errors.New("choose when to send it")
	}
	t.Next = t.Next.In(time.Local) // repeats keep the same local time of day
	if t.Repeat == "once" && t.Next.Before(time.Now().Add(-time.Minute)) {
		return t, errors.New("that time has already passed")
	}
	if t.Repeat != "once" {
		t.Next = advance(t.Next, t.Repeat, time.Now().Add(-time.Minute))
	}
	if t.Title == "" {
		t.Title = titleFrom(t.Prompt)
	}
	s.mu.Lock()
	if t.ID == "" {
		t.ID = store.NewID()
		t.Created = time.Now()
		t.Enabled = true
		s.tasks = append(s.tasks, t)
	} else {
		found := false
		for i := range s.tasks {
			if s.tasks[i].ID == t.ID {
				t.Created = s.tasks[i].Created
				t.LastRun, t.LastChatID = s.tasks[i].LastRun, s.tasks[i].LastChatID
				s.tasks[i] = t
				found = true
			}
		}
		if !found {
			s.mu.Unlock()
			return t, errors.New("scheduled prompt not found")
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	s.changed()
	return t, nil
}

func (s *Scheduler) Delete(id string) {
	s.mu.Lock()
	for i := range s.tasks {
		if s.tasks[i].ID == id {
			s.tasks = append(s.tasks[:i], s.tasks[i+1:]...)
			break
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	s.changed()
}

// Clear removes every scheduled prompt.
func (s *Scheduler) Clear() {
	s.mu.Lock()
	s.tasks = nil
	_ = os.Remove(file())
	s.mu.Unlock()
	s.changed()
}

func (s *Scheduler) SetEnabled(id string, on bool) {
	s.mu.Lock()
	for i := range s.tasks {
		if s.tasks[i].ID == id {
			s.tasks[i].Enabled = on
			if on && s.tasks[i].Repeat != "once" {
				s.tasks[i].Next = advance(s.tasks[i].Next, s.tasks[i].Repeat, time.Now())
			}
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	s.changed()
}

// RunNow sends a scheduled prompt immediately (its schedule is unchanged).
func (s *Scheduler) RunNow(id string) error {
	s.mu.Lock()
	var t *Task
	for i := range s.tasks {
		if s.tasks[i].ID == id {
			c := s.tasks[i]
			t = &c
		}
	}
	s.mu.Unlock()
	if t == nil {
		return errors.New("scheduled prompt not found")
	}
	s.fire(*t, false)
	return nil
}

func (s *Scheduler) tick() {
	now := time.Now()
	s.mu.Lock()
	var due []Task
	for _, t := range s.tasks {
		if t.Enabled && !t.Next.After(now) {
			due = append(due, t)
		}
	}
	s.mu.Unlock()
	for _, t := range due {
		s.fire(t, true)
	}
}

func (s *Scheduler) fire(t Task, scheduled bool) {
	chatID, err := s.run(t)
	if err != nil && strings.Contains(err.Error(), "still answering") && scheduled {
		return // that chat is busy: try again on the next tick
	}
	s.mu.Lock()
	for i := range s.tasks {
		if s.tasks[i].ID != t.ID {
			continue
		}
		s.tasks[i].LastRun = time.Now()
		s.tasks[i].LastError = ""
		if err != nil {
			s.tasks[i].LastError = err.Error()
		} else {
			s.tasks[i].LastChatID = chatID
		}
		if scheduled {
			if s.tasks[i].Repeat == "once" {
				s.tasks[i].Enabled = false
			} else {
				s.tasks[i].Next = advance(s.tasks[i].Next, s.tasks[i].Repeat, time.Now())
			}
		}
	}
	s.saveLocked()
	s.mu.Unlock()
	if s.OnRun != nil {
		s.OnRun(t, chatID, err)
	}
	s.changed()
}

// advance moves next forward by the repeat rule until it is after `after`,
// keeping the same time of day.
func advance(next time.Time, repeat string, after time.Time) time.Time {
	for i := 0; !next.After(after) && i < 4000; i++ {
		switch repeat {
		case "weekly":
			next = next.AddDate(0, 0, 7)
		default:
			next = next.AddDate(0, 0, 1)
		}
	}
	if repeat == "weekdays" {
		for next.Weekday() == time.Saturday || next.Weekday() == time.Sunday {
			next = next.AddDate(0, 0, 1)
		}
	}
	return next
}

func (s *Scheduler) saveLocked() {
	b, err := json.MarshalIndent(s.tasks, "", " ")
	if err != nil {
		return
	}
	tmp := file() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, file())
	}
}

func (s *Scheduler) changed() {
	if s.OnChange != nil {
		s.OnChange(s.List())
	}
}

func titleFrom(p string) string {
	t := strings.Join(strings.Fields(p), " ")
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60]) + "…"
	}
	return t
}
