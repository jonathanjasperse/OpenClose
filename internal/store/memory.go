package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"openclose/internal/paths"
)

// Memory is one thing kept in mind from one conversation to the next. Chat
// and coding have a list each. The user writes both; the AI adds only to the
// chat list, after a conversation has gone quiet (see internal/chat/memory.go).
type Memory struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	Auto    bool      `json:"auto,omitempty"` // the AI saved it
	Created time.Time `json:"created"`
}

// Memories are both lists, as the interface shows them.
type Memories struct {
	Chat   []Memory `json:"chat"`
	Coding []Memory `json:"coding"`
}

// memoryFile is what is saved: the lists, and how far the AI has read.
type memoryFile struct {
	Memories
	// Waiting are chats with messages the AI hasn't looked back over yet.
	Waiting []string `json:"waiting,omitempty"`
	// Read is the last message of each chat that it has looked at.
	Read map[string]string `json:"read,omitempty"`
}

const (
	maxMemories   = 50  // in each list
	maxMemoryText = 400 // characters in each
)

var (
	errMemoryFull  = errors.New("This memory list is full. Forget something before adding more.")
	errMemoryLong  = errors.New("Shorten this to 400 characters.")
	errMemoryEmpty = errors.New("Write something to remember.")
	errMemoryGone  = errors.New("This memory is already gone.")
)

// In the chats folder, so Delete my data removes it with the chats.
func memoryPath() string { return filepath.Join(paths.ChatsDir(), "memory.json") }

// loadMemory reads the lists. Preferences saved by a version that had only one
// list were used in chats and in coding, so they go into both. That can happen
// again later, if an older version is used in between.
func (s *Store) loadMemory() {
	if b, err := os.ReadFile(memoryPath()); err == nil {
		_ = json.Unmarshal(b, &s.memory)
	}
	if len(s.settings.Memories) == 0 {
		return
	}
	for _, list := range []*[]Memory{&s.memory.Chat, &s.memory.Coding} {
		for _, text := range s.settings.Memories {
			if !slices.ContainsFunc(*list, func(m Memory) bool { return m.Text == text }) {
				*list = append(*list, Memory{ID: NewID(), Text: text, Created: time.Now()})
			}
		}
	}
	if s.saveMemoryLocked() != nil {
		return // keep the old list until it can be moved
	}
	s.settings.Memories = nil
	_ = writeJSON(paths.SettingsFile(), s.settings)
}

func (s *Store) saveMemoryLocked() error { return writeJSON(memoryPath(), s.memory) }

func (s *Store) memoriesLocked() Memories {
	// Copies, and never null in JSON.
	return Memories{Chat: append([]Memory{}, s.memory.Chat...), Coding: append([]Memory{}, s.memory.Coding...)}
}

// Memories gives both lists, oldest first.
func (s *Store) Memories() Memories {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memoriesLocked()
}

func (s *Store) memoryList(coding bool) *[]Memory {
	if coding {
		return &s.memory.Coding
	}
	return &s.memory.Chat
}

// tidyMemory puts a memory on one line and checks its length.
func tidyMemory(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	switch n := len([]rune(text)); {
	case n == 0:
		return "", errMemoryEmpty
	case n > maxMemoryText:
		return "", errMemoryLong
	}
	return text, nil
}

// changeMemory runs f on the lists and saves them, or leaves them as they
// were when f or saving fails.
func (s *Store) changeMemory(f func() error) (Memories, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.memoriesLocked()
	err := f()
	if err == nil {
		if err = s.saveMemoryLocked(); err != nil {
			err = errors.New("Your change couldn't be saved. Check that your computer has free space and try again.")
		}
	}
	if err != nil {
		s.memory.Memories = before
	}
	return s.memoriesLocked(), err
}

// AddMemory saves something the user wrote.
func (s *Store) AddMemory(coding bool, text string) (Memories, error) {
	return s.changeMemory(func() error {
		text, err := tidyMemory(text)
		if err != nil {
			return err
		}
		list := s.memoryList(coding)
		if len(*list) >= maxMemories {
			return errMemoryFull
		}
		*list = append(*list, Memory{ID: NewID(), Text: text, Created: time.Now()})
		return nil
	})
}

// EditMemory changes a memory in either list. It is the user's own from then
// on, so the AI no longer rewrites or drops it.
func (s *Store) EditMemory(id, text string) (Memories, error) {
	return s.changeMemory(func() error {
		text, err := tidyMemory(text)
		if err != nil {
			return err
		}
		for _, list := range []*[]Memory{&s.memory.Chat, &s.memory.Coding} {
			for i := range *list {
				if (*list)[i].ID == id {
					(*list)[i].Text, (*list)[i].Auto = text, false
					return nil
				}
			}
		}
		return errMemoryGone
	})
}

// ForgetMemory removes a memory from either list.
func (s *Store) ForgetMemory(id string) (Memories, error) {
	return s.changeMemory(func() error {
		gone := func(m Memory) bool { return m.ID == id }
		s.memory.Chat = slices.DeleteFunc(s.memory.Chat, gone)
		s.memory.Coding = slices.DeleteFunc(s.memory.Coding, gone)
		return nil
	})
}

// Learned is what the AI wants to change after reading a chat: new memories,
// and new wording for ones it saved before, by ID.
type Learned struct {
	Add    []string
	Update map[string]string
}

// Learn saves what the AI took from a chat, and notes how far it read. It
// never changes what the user wrote, and when the list is full it makes room
// by dropping the oldest memory it saved itself. It returns what was saved.
func (s *Store) Learn(chatID, upTo string, l Learned) ([]string, error) {
	var saved []string
	_, err := s.changeMemory(func() error {
		for i := range s.memory.Chat {
			m := &s.memory.Chat[i]
			if text, err := tidyMemory(l.Update[m.ID]); err == nil && m.Auto && text != m.Text {
				m.Text, m.Created = text, time.Now()
				saved = append(saved, text)
			}
		}
		for _, text := range l.Add {
			text, err := tidyMemory(text)
			if err != nil {
				continue
			}
			if len(s.memory.Chat) >= maxMemories {
				oldest := -1
				for i, m := range s.memory.Chat {
					if m.Auto && (oldest < 0 || m.Created.Before(s.memory.Chat[oldest].Created)) {
						oldest = i
					}
				}
				if oldest < 0 {
					break // the user filled the list: leave it alone
				}
				s.memory.Chat = slices.Delete(s.memory.Chat, oldest, oldest+1)
			}
			s.memory.Chat = append(s.memory.Chat, Memory{ID: NewID(), Text: text, Auto: true, Created: time.Now()})
			saved = append(saved, text)
		}
		s.memory.Waiting = slices.DeleteFunc(s.memory.Waiting, func(id string) bool { return id == chatID })
		// A chat deleted while the AI was reading it leaves nothing behind.
		if _, ok := s.index[chatID]; ok {
			if s.memory.Read == nil {
				s.memory.Read = map[string]string{}
			}
			s.memory.Read[chatID] = upTo
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// LookBackLater notes that a chat has something new to look back over. It is
// saved, so closing the app straight after a conversation loses nothing.
func (s *Store) LookBackLater(chatID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.memory.Waiting, chatID) {
		s.memory.Waiting = append(s.memory.Waiting, chatID)
		_ = s.saveMemoryLocked()
	}
}

// LookBack lists the chats that are waiting, and the last message the AI
// has already looked at in each.
func (s *Store) LookBack() (waiting []string, read map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	read = map[string]string{}
	for _, id := range s.memory.Waiting {
		read[id] = s.memory.Read[id]
	}
	return slices.Clone(s.memory.Waiting), read
}

// forgetChatLocked drops what is kept about a deleted chat. Memories stay.
func (s *Store) forgetChatLocked(chatID string) {
	if _, ok := s.skills.Read[chatID]; ok {
		delete(s.skills.Read, chatID)
		_ = writeJSON(skillsPath(), s.skills)
	}
	_, read := s.memory.Read[chatID]
	if !read && !slices.Contains(s.memory.Waiting, chatID) {
		return
	}
	delete(s.memory.Read, chatID)
	s.memory.Waiting = slices.DeleteFunc(s.memory.Waiting, func(id string) bool { return id == chatID })
	_ = s.saveMemoryLocked()
}

// LearnedIDs are the memories the AI has saved so far. A new chat keeps this
// list, so one saved later doesn't change the start of its prompt, which
// would make the engine read the whole conversation again.
func (s *Store) LearnedIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := []string{}
	for _, m := range s.memory.Chat {
		if m.Auto {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// Recall is what a chat's prompt says from memory.
type Recall struct {
	Notes   []string // what the user wrote
	Learned []string // what the AI saved from earlier chats
}

// Recall gives the memories a chat uses: its own mode's list, and of those
// the AI saved, the ones that were there when the chat began.
func (s *Store) Recall(c *Chat) Recall {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r Recall
	for _, m := range *s.memoryList(c.Coding) {
		switch {
		case !m.Auto:
			r.Notes = append(r.Notes, m.Text)
		case c.MemoryIDs == nil || slices.Contains(c.MemoryIDs, m.ID):
			r.Learned = append(r.Learned, m.Text)
		}
	}
	return r
}
