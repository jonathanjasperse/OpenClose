package schedule

import (
	"testing"
	"time"
)

func TestAdvance(t *testing.T) {
	loc := time.Local
	fri := time.Date(2026, 12, 4, 8, 0, 0, 0, loc) // a Friday
	if got := advance(fri, "weekdays", fri); got.Weekday() != time.Monday || got.Hour() != 8 {
		t.Errorf("weekdays after Friday 8am = %v, want Monday 8am", got)
	}
	if got := advance(fri, "daily", fri.Add(30*time.Hour)); !got.Equal(time.Date(2026, 12, 6, 8, 0, 0, 0, loc)) {
		t.Errorf("daily catch-up = %v", got)
	}
	if got := advance(fri, "weekly", fri); !got.Equal(fri.AddDate(0, 0, 7)) {
		t.Errorf("weekly = %v", got)
	}
}

func TestDueRunsAndRepeats(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var ran []string
	s := New(func(task Task) (string, error) { ran = append(ran, task.Prompt); return "chat1", nil })
	once, err := s.Save(Task{Prompt: "remind me", Repeat: "once", Next: time.Now().Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	daily, _ := s.Save(Task{Prompt: "daily news", Repeat: "daily", Next: time.Now().Add(time.Second)})
	time.Sleep(1100 * time.Millisecond)
	s.tick()
	if len(ran) != 2 {
		t.Fatalf("ran %v", ran)
	}
	for _, task := range s.List() {
		switch task.ID {
		case once.ID:
			if task.Enabled {
				t.Error("one-time prompt should switch off after running")
			}
		case daily.ID:
			if !task.Enabled || task.Next.Before(time.Now().Add(23*time.Hour)) {
				t.Errorf("daily prompt next = %v", task.Next)
			}
			if task.LastChatID != "chat1" {
				t.Error("last chat not recorded")
			}
		}
	}
	// Saved to disk and reloaded.
	if len(New(nil).List()) != 2 {
		t.Error("schedules not persisted")
	}
}

func TestClear(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := New(func(Task) (string, error) { return "", nil })
	if _, err := s.Save(Task{Prompt: "later", Repeat: "daily", Next: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	s.Clear()
	if n := len(s.List()); n != 0 {
		t.Fatalf("%d prompts left after Clear", n)
	}
	if n := len(New(nil).List()); n != 0 {
		t.Fatalf("%d prompts came back after reopening", n)
	}
}
