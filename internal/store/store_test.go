package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"openclose/internal/paths"
)

func TestWipeKeepsModelsAndRemovesPersonalData(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()

	// A chat, a library file, a log, a model and some personal settings.
	if err := s.SaveChat(Chat{ID: "c1", Title: "Taxes", Updated: time.Now(), Messages: []Message{{ID: "m1", Role: "user", Content: "hello"}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ContextDir("c1"), 0o755); err != nil {
		t.Fatal(err)
	}
	upload := filepath.Join(paths.Sub("files", "uploads", "f1"), "notes.txt")
	if err := os.WriteFile(upload, []byte("private notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.AddFile(File{ID: "f1", Name: "notes.txt", Path: upload})
	logFile := filepath.Join(paths.LogsDir(), "engine.log")
	if err := os.WriteFile(logFile, []byte("log"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(paths.ModelsDir(), "some-model", "model.gguf")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("weights"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.UpdateSettings(func(st *Settings) {
		st.SandboxImage = "local"
		st.Name, st.AboutMe, st.DefaultModel, st.WebSearch = "Sam", "likes short answers", "some-model", true
	})

	if _, err := s.AddMemory(false, "I teach music"); err != nil {
		t.Fatal(err)
	}
	if u := s.Usage(); u.Chats != 1 || u.Files != 1 || u.Bytes == 0 {
		t.Fatalf("usage before wipe = %+v", u)
	}

	if err := s.Wipe(); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{upload, logFile, s.chatFile("c1"), ContextDir("c1"), s.libraryFile(), memoryPath()} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be gone (err=%v)", p, err)
		}
	}
	if b, err := os.ReadFile(model); err != nil || string(b) != "weights" {
		t.Errorf("model must survive a wipe: %v", err)
	}
	if got := s.ListChats(); len(got) != 0 {
		t.Errorf("chats after wipe: %v", got)
	}
	if got := s.Library(); len(got) != 0 {
		t.Errorf("library after wipe: %v", got)
	}
	st := s.Settings()
	if st.Name != "" || st.AboutMe != "" || len(s.Memories().Chat) != 0 || st.SandboxImage != "" {
		t.Errorf("personal details should be cleared: %+v", st)
	}
	if st.DefaultModel != "some-model" || !st.WebSearch {
		t.Errorf("app settings should be kept: %+v", st)
	}

	// The app keeps working afterwards, and a reopened store is empty too.
	if err := s.SaveChat(Chat{ID: "c2", Title: "New", Updated: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got := Open().ListChats(); len(got) != 1 || got[0].ID != "c2" {
		t.Errorf("after reopening: %v", got)
	}
}

func TestPinnedChatsComeFirstAndSurviveRestart(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	now := time.Now()
	for _, c := range []Chat{
		{ID: "pinned", Title: "Keep me", Updated: now.Add(-time.Hour), Pinned: true},
		{ID: "fresh", Title: "Fresh", Updated: now},
		{ID: "older", Title: "Older", Updated: now.Add(-2 * time.Hour)},
	} {
		if err := s.SaveChat(c); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(list []ChatSummary) []string {
		out := make([]string, len(list))
		for i, c := range list {
			out[i] = c.ID
		}
		return out
	}
	if got := ids(s.ListChats()); !reflect.DeepEqual(got, []string{"pinned", "fresh", "older"}) {
		t.Fatalf("pinned chat should lead the list, got %v", got)
	}

	// The pin is part of the saved index, so it survives a restart.
	if got := Open().ListChats(); got[0].ID != "pinned" || !got[0].Pinned {
		t.Fatalf("pin was lost after reopening: %+v", got[0])
	}

	// Unpinning puts the chat back in ordinary date order.
	c, err := s.GetChat("pinned")
	if err != nil {
		t.Fatal(err)
	}
	c.Pinned = false
	if err := s.SaveChat(c); err != nil {
		t.Fatal(err)
	}
	if got := ids(s.ListChats()); !reflect.DeepEqual(got, []string{"fresh", "pinned", "older"}) {
		t.Fatalf("unpinned chat should sort by date, got %v", got)
	}
}

func TestOlderCacheSettingSplitsIntoKeyAndValue(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	old := `{"modelOptions":{"a":{"context":65536,"cacheBits":8},"b":{"context":0,"keyBits":4,"valueBits":16}}}`
	if err := os.WriteFile(paths.SettingsFile(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Open().Settings().Models
	if a := got["a"]; a != (ModelOptions{Context: 65536, KeyBits: 8, ValueBits: 8}) {
		t.Fatalf("older setting: %+v", a)
	}
	if b := got["b"]; b != (ModelOptions{KeyBits: 4, ValueBits: 16}) {
		t.Fatalf("newer setting changed: %+v", b)
	}
}

func TestChatsCanBeFiledInFolders(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	for _, id := range []string{"a", "b"} {
		if err := s.SaveChat(Chat{ID: id, Title: id, Updated: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	work, _ := s.CreateChatFolder("  Work   stuff ", "chat")
	home, _ := s.CreateChatFolder("", "chat")
	if work.Name != "Work stuff" || home.Name != "New folder" {
		t.Fatalf("names: %q %q", work.Name, home.Name)
	}
	if err := s.FileChat("a", work.ID); err != nil {
		t.Fatal(err)
	}
	if s.FileChat("a", "nope") == nil || s.FileChat("gone", work.ID) == nil {
		t.Error("filed into a missing folder, or a missing chat")
	}
	folderOf := func(s *Store, id string) string {
		for _, c := range s.ListChats() {
			if c.ID == id {
				return c.Folder
			}
		}
		return "?"
	}
	// Saving the chat again, as a reply does, keeps it filed.
	s.SaveChat(Chat{ID: "a", Title: "a again", Updated: time.Now()})
	if again := Open(); folderOf(again, "a") != work.ID || folderOf(again, "b") != "" {
		t.Errorf("after reopening: a in %q, b in %q", folderOf(again, "a"), folderOf(again, "b"))
	}
	s.RenameChatFolder(work.ID, "Office")
	if f := s.ChatFolders(); len(f) != 2 || f[1].Name != "Office" {
		t.Errorf("folders: %+v", f)
	}
	// Deleting a folder keeps its chats.
	if err := s.DeleteChatFolder(work.ID); err != nil {
		t.Fatal(err)
	}
	if folderOf(s, "a") != "" || len(s.ListChats()) != 2 {
		t.Error("the folder's chat was lost or still filed")
	}
	s.FileChat("b", home.ID)
	s.Wipe()
	if len(s.ChatFolders()) != 0 {
		t.Error("Delete my data kept the folders")
	}
}

// Chat mode and Coding mode keep their folders apart: a chat goes only in a
// folder of its mode, and folders from before, which could hold both kinds,
// are sorted out without any chat losing its place.
func TestFoldersBelongToOneMode(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := Open()
	for _, c := range []Chat{{ID: "talk"}, {ID: "talk2"}, {ID: "code", Coding: true}, {ID: "code2", Coding: true}} {
		c.Title, c.Updated = c.ID, time.Now()
		if err := s.SaveChat(c); err != nil {
			t.Fatal(err)
		}
	}
	chats, _ := s.CreateChatFolder("Notes", "chat")
	projects, _ := s.CreateChatFolder("Projects", "coding")
	if chats.Coding || !projects.Coding {
		t.Fatalf("modes: %+v %+v", chats, projects)
	}
	if s.FileChat("code", chats.ID) == nil || s.FileChat("talk", projects.ID) == nil {
		t.Fatal("a chat went into a folder of the other mode")
	}
	if s.FileChat("talk", chats.ID) != nil || s.FileChat("code", projects.ID) != nil {
		t.Fatal("a chat couldn't go into a folder of its own mode")
	}

	// Folders saved before modes had their own: one with only coding
	// chats, one with both kinds, and an empty one.
	old := chatFolders{
		Folders: []ChatFolder{{ID: "f1", Name: "Apps"}, {ID: "f2", Name: "Mixed"}, {ID: "f3", Name: "Empty"}},
		Chats:   map[string]string{"code": "f1", "talk": "f2", "talk2": "f2", "code2": "f2"},
	}
	if err := writeJSON(s.foldersFile(), old); err != nil {
		t.Fatal(err)
	}
	s = Open()
	byID := map[string]ChatFolder{}
	for _, f := range s.ChatFolders() {
		byID[f.ID] = f
	}
	in := map[string]string{}
	for _, c := range s.ListChats() {
		in[c.ID] = c.Folder
	}
	if !byID["f1"].Coding || byID["f2"].Coding || byID["f3"].Coding {
		t.Errorf("modes after sorting: %+v", byID)
	}
	if in["code"] != "f1" || in["talk"] != "f2" || in["talk2"] != "f2" {
		t.Errorf("chats moved: %+v", in)
	}
	twin, ok := byID[in["code2"]]
	if !ok || !twin.Coding || twin.Name != "Mixed" || twin.ID == "f2" {
		t.Errorf("the mixed folder's coding chat is in %+v, want a Coding folder named Mixed", twin)
	}
	if len(byID) != 4 {
		t.Errorf("got %d folders, want 4", len(byID))
	}
	// Sorting out happens once: opening again changes nothing.
	if again := Open(); len(again.ChatFolders()) != 4 {
		t.Errorf("reopening made more folders: %+v", again.ChatFolders())
	}
}
