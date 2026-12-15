package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"openclose/internal/paths"
	"openclose/internal/schedule"
	"openclose/internal/store"
)

// Delete my data removes chats, files, scheduled messages and logs, and keeps
// the downloaded models and the user's original files.
func TestDeleteAllData(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()

	original := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(original, []byte("my private notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := a.importOne(original, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.SaveChat(store.Chat{ID: "c1", Title: "Private", Updated: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.sched.Save(schedule.Task{Prompt: "remind me", Repeat: "daily", Next: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.LogsDir(), "engine.log"), []byte("log"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(paths.ModelsDir(), "m", "m.gguf")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("weights"), 0o644); err != nil {
		t.Fatal(err)
	}

	if u := a.DataUsage(); u.Chats != 1 || u.Files != 1 {
		t.Fatalf("usage before = %+v", u)
	}
	if err := a.DeleteAllData(); err != nil {
		t.Fatal(err)
	}

	if len(a.store.ListChats()) != 0 || len(a.Library()) != 0 || len(a.ListSchedules()) != 0 {
		t.Error("chats, library or scheduled messages survived")
	}
	for _, p := range []string{f.Path, filepath.Join(paths.LogsDir(), "engine.log")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be gone", p)
		}
	}
	if _, err := os.Stat(model); err != nil {
		t.Error("the model must survive")
	}
	if _, err := os.Stat(original); err != nil {
		t.Error("the user's original file must survive")
	}
	if u := a.DataUsage(); u.Chats != 0 || u.Files != 0 || u.Bytes != 0 {
		t.Errorf("usage after = %+v", u)
	}
}
