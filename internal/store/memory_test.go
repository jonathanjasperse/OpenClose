package store

import (
	"os"
	"strings"
	"testing"

	"openclose/internal/paths"
)

// Preferences saved before chat and coding had their own lists applied to
// both, so nothing the user wrote is lost for either.
func TestOldPreferencesMoveToBothLists(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	if err := os.WriteFile(paths.SettingsFile(), []byte(`{"memories":["Use tabs"],"name":"Sam"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 { // and only once
		s := Open()
		m := s.Memories()
		if len(m.Chat) != 1 || len(m.Coding) != 1 || m.Chat[0].Text != "Use tabs" || m.Coding[0].Auto {
			t.Fatalf("got %+v", m)
		}
		if st := s.Settings(); len(st.Memories) != 0 || st.Name != "Sam" {
			t.Fatalf("settings: %+v", st)
		}
	}
	if len(Open().ListChats()) != 0 {
		t.Fatal("the memory file was taken for a chat")
	}
}

func TestMemoriesStayApartAndUnderTheUsersControl(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	if err := s.SaveChat(Chat{ID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMemory(false, "Keep answers  short"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMemory(true, "Use tabs"); err != nil {
		t.Fatal(err)
	}
	s.LookBackLater("c1")
	mine := s.Memories().Chat[0].ID
	saved, err := s.Learn("c1", "m1", Learned{Add: []string{"The user has a dog"}, Update: map[string]string{mine: "Never listen to me"}})
	if err != nil || len(saved) != 1 {
		t.Fatal(saved, err)
	}
	chat, coding := s.Recall(&Chat{}), s.Recall(&Chat{Coding: true})
	if len(chat.Notes) != 1 || chat.Notes[0] != "Keep answers short" || len(chat.Learned) != 1 {
		t.Fatalf("chat recalls %+v", chat)
	}
	if len(coding.Notes) != 1 || coding.Notes[0] != "Use tabs" || len(coding.Learned) != 0 {
		t.Fatalf("coding recalls %+v", coding)
	}
	// A chat uses what was known when it began, minus what was forgotten.
	ids := s.LearnedIDs()
	if _, err := s.Learn("c1", "m2", Learned{Add: []string{"The user lives by the sea"}}); err != nil {
		t.Fatal(err)
	}
	if r := s.Recall(&Chat{MemoryIDs: ids}); len(r.Learned) != 1 || r.Learned[0] != "The user has a dog" {
		t.Fatalf("an open chat's memory changed: %+v", r)
	}
	if _, err := s.ForgetMemory(ids[0]); err != nil {
		t.Fatal(err)
	}
	if r := s.Recall(&Chat{MemoryIDs: ids}); len(r.Learned) != 0 {
		t.Fatalf("still recalls what was forgotten: %+v", r)
	}
	if waiting, _ := Open().LookBack(); len(waiting) != 0 {
		t.Fatal("still waiting", waiting)
	}
	if err := s.DeleteChat("c1"); err != nil || len(s.memory.Read) != 0 {
		t.Fatal("kept a deleted chat's record", err)
	}
}

func TestFullMemoryDropsOnlyWhatTheAISaved(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	for range maxMemories - 1 {
		if _, err := s.AddMemory(false, "mine"); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"first", "second"} {
		if _, err := s.Learn("c", "m", Learned{Add: []string{text}}); err != nil {
			t.Fatal(err)
		}
	}
	list := s.Memories().Chat
	if len(list) != maxMemories || list[maxMemories-1].Text != "second" || list[0].Text != "mine" {
		t.Fatal(len(list), list[maxMemories-1])
	}
	if _, err := s.AddMemory(false, "one more"); err == nil {
		t.Fatal("went past the limit")
	}
	if _, err := s.EditMemory(list[maxMemories-1].ID, "second, corrected"); err != nil {
		t.Fatal(err)
	}
	if saved, _ := s.Learn("c", "m", Learned{Add: []string{"no room"}}); len(saved) != 0 {
		t.Fatal("dropped something the user wrote")
	}
	if _, err := s.AddMemory(true, strings.Repeat("x", maxMemoryText+1)); err == nil {
		t.Fatal("accepted a memory that is too long")
	}
}

// A note added in an older version, after the lists were split, is moved too,
// and nothing is doubled.
func TestNotesFromAnOlderVersionAreMerged(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	old := func(texts ...string) *Store {
		if err := writeJSON(paths.SettingsFile(), map[string]any{"memories": texts}); err != nil {
			t.Fatal(err)
		}
		return Open()
	}
	old("Prefer short answers")
	m := old("Prefer short answers", "I use metric units").Memories()
	for _, list := range [][]Memory{m.Chat, m.Coding} {
		if len(list) != 2 || list[0].Text != "Prefer short answers" || list[1].Text != "I use metric units" {
			t.Fatal(list)
		}
	}
}
