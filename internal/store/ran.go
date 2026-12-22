package store

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openclose/internal/paths"
)

// ranCommands is when the user last ran each command from a coding chat, by
// chat and then by the command as it was typed. Like the folders, it is kept
// apart from the chats, so it never races with a reply that is being saved.
type ranCommands map[string]map[string]time.Time

// In the chats folder, so Delete my data removes it with the chats.
func ranPath() string { return filepath.Join(paths.ChatsDir(), "ran.json") }

func (s *Store) loadRan() {
	if b, err := os.ReadFile(ranPath()); err == nil {
		_ = json.Unmarshal(b, &s.ran)
	}
}

// CommandRan notes that the user ran a command from a chat. commands are the
// lines that were typed together.
func (s *Store) CommandRan(chatID string, commands []string) error {
	if chatID == "" || len(commands) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ran == nil {
		s.ran = ranCommands{}
	}
	if s.ran[chatID] == nil {
		s.ran[chatID] = map[string]time.Time{}
	}
	s.ran[chatID][strings.Join(commands, "\n")] = time.Now()
	return writeJSON(ranPath(), s.ran)
}

// RanCommands gives when each command of a chat was last run.
func (s *Store) RanCommands(chatID string) map[string]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]time.Time{} // never null in JSON
	maps.Copy(out, s.ran[chatID])
	return out
}

func (s *Store) forgetRanLocked(chatID string) {
	if _, ok := s.ran[chatID]; ok {
		delete(s.ran, chatID)
		_ = writeJSON(ranPath(), s.ran)
	}
}
