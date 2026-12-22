package store

import (
	"os"
	"testing"
)

func TestRanCommandsAreKeptPerChat(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	for _, id := range []string{"a", "b"} {
		if err := s.SaveChat(Chat{ID: id, Coding: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CommandRan("a", []string{"cd web", "npm start"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CommandRan("b", []string{"go test ./..."}); err != nil {
		t.Fatal(err)
	}
	s = Open() // as after a restart
	if got := s.RanCommands("a"); len(got) != 1 || got["cd web\nnpm start"].IsZero() {
		t.Errorf("chat a has %v", got)
	}
	if got := s.RanCommands("new"); got == nil || len(got) != 0 {
		t.Errorf("a new chat has %v", got)
	}

	// The file isn't taken for a chat when the list is made again.
	_ = os.Remove(s.indexFile())
	if got := len(Open().ListChats()); got != 2 {
		t.Errorf("%d chats, want 2", got)
	}

	if err := s.DeleteChat("a"); err != nil {
		t.Fatal(err)
	}
	if got := Open().RanCommands("a"); len(got) != 0 {
		t.Errorf("a deleted chat still has %v", got)
	}
	if err := s.Wipe(); err != nil {
		t.Fatal(err)
	}
	if got := s.RanCommands("b"); len(got) != 0 {
		t.Errorf("after Delete my data, %v is left", got)
	}
	if _, err := os.Stat(ranPath()); err == nil {
		t.Error("ran.json is still there")
	}
}
