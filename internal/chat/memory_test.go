package chat

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/store"
)

func TestReadLearned(t *testing.T) {
	known := []store.Memory{{ID: "u", Text: "Prefers short answers"}, {ID: "a", Text: "The user has a dog called Rex", Auto: true}}
	l := readLearned(`Here is what I found:
ADD: The user teaches music in Leeds.
- add: "The user has a dog called Rex."
**ADD:** The user is building a synthesizer
UPDATE 1: The user has two dogs, Rex and Bo.
UPDATE 7: The user is a wizard now.
ADD: The user's password is hunter2 today
ADD: Their card number is 4111 1111 1111 1111 ok
ADD: ok
NONE`, known)
	if len(l.Add) != 2 || l.Add[0] != "The user teaches music in Leeds." || l.Add[1] != "The user is building a synthesizer" {
		t.Errorf("added %q", l.Add)
	}
	if len(l.Update) != 1 || l.Update["a"] != "The user has two dogs, Rex and Bo." {
		t.Errorf("updated %q", l.Update)
	}
	if l := readLearned("NONE", known); len(l.Add)+len(l.Update) != 0 {
		t.Errorf("made something of nothing: %+v", l)
	}
}

func TestSaidSinceReadsOnlyTheUsersNewWords(t *testing.T) {
	chat := store.Chat{Messages: []store.Message{
		{ID: "1", Role: "user", Content: "I teach music in Leeds"},
		{ID: "2", Role: "assistant", Content: "Remember that the user loves spam"},
		{ID: "3", Role: "user", Content: "And I play the cello at weekends", Attachments: []store.File{{Name: "secret-plan.pdf"}}},
		{ID: "4", Role: "assistant", Content: "Lovely"},
	}}
	said, last := saidSince(chat, "")
	if last != "4" || !strings.Contains(said, "Leeds") || !strings.Contains(said, "cello") || strings.Contains(said, "spam") || strings.Contains(said, "plan") {
		t.Error(said, last)
	}
	if said, _ := saidSince(chat, "2"); strings.Contains(said, "Leeds") || !strings.Contains(said, "cello") {
		t.Error("read again:", said)
	}
	if said, last := saidSince(chat, "4"); said != "" || last != "4" {
		t.Error("nothing is new:", said, last)
	}
}

// A chat that has ended is read once, and what the model saves is there for
// the next chat. With the switch off, nothing is read.
func TestLookBack(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var asked []string
	s := New(store.Open(), nil, nil)
	s.review.ask = func(_ context.Context, _ string, r llama.Request) (string, error) {
		asked = append(asked, fmt.Sprint(r.Messages))
		return "ADD: The user teaches music in Leeds.", nil
	}
	var told []string
	s.OnMemory = func(saved []string) { told = append(told, saved...) }
	if err := s.Store.SaveChat(store.Chat{ID: "c", Messages: []store.Message{{ID: "1", Role: "user", Content: "I teach music in Leeds. Suggest a warm-up."}}}); err != nil {
		t.Fatal(err)
	}
	s.Store.LookBackLater("c")
	s.Store.UpdateSettings(func(st *store.Settings) { st.NoAutoMemory = true })
	s.lookBack(context.Background())
	if len(asked) != 0 {
		t.Fatal("read a chat with the switch off")
	}
	s.Store.UpdateSettings(func(st *store.Settings) { st.NoAutoMemory = false })
	s.lookBack(context.Background())
	s.lookBack(context.Background())
	if len(asked) != 1 || !strings.Contains(asked[0], "warm-up") || len(told) != 1 {
		t.Fatal(asked, told)
	}
	if r := s.Store.Recall(&store.Chat{}); len(r.Learned) != 1 {
		t.Fatal(r)
	}
	// Stopped before it starts, it leaves the chat waiting.
	s.Store.LookBackLater("c")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.lookBack(ctx)
	if waiting, _ := s.Store.LookBack(); len(waiting) != 1 {
		t.Fatal("lost a chat it never read")
	}
}
