package store

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"openclose/internal/paths"
)

// Skill is a set of instructions for one kind of task, such as how the user
// wants their meeting notes written up. The AI reads one when a message calls
// for it. The user writes, changes and removes them; the AI can add and
// improve them too (see internal/chat/skills.go).
type Skill struct {
	ID string `json:"id"`
	SkillText
	// For is "chat" or "coding" when it is used in only one of them.
	For     string    `json:"for,omitempty"`
	Off     bool      `json:"off,omitempty"`
	Created time.Time `json:"created"`
	Uses    int       `json:"uses,omitempty"`
	// New is a skill the AI suggests. It isn't used until the user accepts it.
	New bool `json:"new,omitempty"`
	// Draft is a change the AI suggests to a skill that is in use.
	Draft *SkillText `json:"draft,omitempty"`
	// Earlier are the versions before this one, newest first.
	Earlier []SkillText `json:"earlier,omitempty"`
}

// SkillText is what a skill says.
type SkillText struct {
	Name string `json:"name"`
	When string `json:"when"` // the kind of request it is for
	Text string `json:"text"` // the instructions
	// Auto says that the AI wrote this, and the user hasn't changed it.
	Auto  bool      `json:"auto,omitempty"`
	Saved time.Time `json:"saved"`
}

// skillFile is what is saved.
type skillFile struct {
	Skills []Skill `json:"skills"`
	// Declined are names of skills the user turned down or deleted after the
	// AI had written them, so it doesn't bring them up again.
	Declined []string `json:"declined,omitempty"`
	// Read is the last message of each chat the AI has looked at for skills.
	Read map[string]string `json:"read,omitempty"`
}

const (
	maxSkills       = 40
	maxSkillName    = 60 // characters
	maxSkillWhen    = 240
	maxSkillText    = 8000
	earlierVersions = 10
	maxDeclined     = 60
)

var errSkillGone = errors.New("This skill is already gone.")

// In the chats folder, so Delete my data removes it with the chats.
func skillsPath() string { return filepath.Join(paths.ChatsDir(), "skills.json") }

func (s *Store) loadSkills() {
	if b, err := os.ReadFile(skillsPath()); err == nil {
		_ = json.Unmarshal(b, &s.skills)
	}
}

func (s *Store) skillsLocked() []Skill {
	list := slices.Clone(s.skills.Skills)
	for i := range list {
		list[i].Earlier = slices.Clone(list[i].Earlier)
		if d := list[i].Draft; d != nil {
			draft := *d
			list[i].Draft = &draft
		}
	}
	if list == nil {
		list = []Skill{} // never null in JSON
	}
	return list
}

// Skills gives every skill, in the order they were made.
func (s *Store) Skills() []Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skillsLocked()
}

// ActiveSkills are the ones that may be used in chats or in coding.
func (s *Store) ActiveSkills(coding bool) []Skill {
	not := "coding"
	if coding {
		not = "chat"
	}
	return slices.DeleteFunc(s.Skills(), func(k Skill) bool { return k.Off || k.New || k.For == not })
}

// SkillKey is a skill's name as it is compared: letters and digits only.
func SkillKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// tidySkill checks what a skill says and trims it.
func tidySkill(t SkillText) (SkillText, error) {
	t.Name = strings.Join(strings.Fields(t.Name), " ")
	t.When = strings.Join(strings.Fields(t.When), " ")
	t.Text = strings.TrimSpace(strings.ReplaceAll(t.Text, "\r\n", "\n"))
	switch {
	case SkillKey(t.Name) == "":
		return t, errors.New("Give the skill a name.")
	case len([]rune(t.Name)) > maxSkillName:
		return t, errors.New("Shorten the skill's name to 60 characters.")
	case t.When == "":
		return t, errors.New("Say when the skill should be used, so the AI knows when to pick it.")
	case len([]rune(t.When)) > maxSkillWhen:
		return t, errors.New("Shorten when to use the skill to 240 characters.")
	case t.Text == "":
		return t, errors.New("Write what the AI should do.")
	case len([]rune(t.Text)) > maxSkillText:
		return t, errors.New("Shorten the instructions to 8,000 characters.")
	}
	return t, nil
}

func (s *Store) skillAt(match func(Skill) bool) *Skill {
	if i := slices.IndexFunc(s.skills.Skills, match); i >= 0 {
		return &s.skills.Skills[i]
	}
	return nil
}

func withID(id string) func(Skill) bool { return func(k Skill) bool { return k.ID == id } }
func named(name string) func(Skill) bool {
	key := SkillKey(name)
	return func(k Skill) bool { return SkillKey(k.Name) == key }
}

// changeSkills runs f on the skills and saves them, or leaves them as they
// were when f or saving fails.
func (s *Store) changeSkills(f func() error) ([]Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := skillFile{Skills: s.skillsLocked(), Declined: slices.Clone(s.skills.Declined), Read: maps.Clone(s.skills.Read)}
	err := f()
	if err == nil {
		if err = writeJSON(skillsPath(), s.skills); err != nil {
			err = errors.New("Your change couldn't be saved. Check that your computer has free space and try again.")
		}
	}
	if err != nil {
		s.skills = before
	}
	return s.skillsLocked(), err
}

// rewrite gives a skill new text and keeps what it said before.
func (k *Skill) rewrite(t SkillText) {
	t.Saved = time.Now()
	if t.Name == k.Name && t.When == k.When && t.Text == k.Text {
		k.Auto = t.Auto
		return
	}
	k.Earlier = append([]SkillText{k.SkillText}, k.Earlier...)
	k.Earlier = k.Earlier[:min(len(k.Earlier), earlierVersions)]
	k.SkillText = t
}

// SaveSkill saves what the user wrote: a new skill when id is empty, or a
// change to one. It is their own from then on.
func (s *Store) SaveSkill(id string, t SkillText, use string) ([]Skill, error) {
	return s.changeSkills(func() error {
		t, err := tidySkill(t)
		if err != nil {
			return err
		}
		if use != "chat" && use != "coding" {
			use = ""
		}
		t.Auto, t.Saved = false, time.Now()
		if other := s.skillAt(named(t.Name)); other != nil && other.ID != id {
			return errors.New("Another skill already has this name. Choose a different one.")
		}
		if id == "" {
			if len(s.skills.Skills) >= maxSkills {
				return errors.New("You have 40 skills, which is as many as fit. Delete one before adding more.")
			}
			s.skills.Skills = append(s.skills.Skills, Skill{ID: NewID(), SkillText: t, For: use, Created: time.Now()})
			return nil
		}
		k := s.skillAt(withID(id))
		if k == nil {
			return errSkillGone
		}
		k.rewrite(t)
		k.For, k.New, k.Draft = use, false, nil
		return nil
	})
}

// SwitchSkill turns a skill on or off.
func (s *Store) SwitchSkill(id string, on bool) ([]Skill, error) {
	return s.changeSkills(func() error {
		k := s.skillAt(withID(id))
		if k == nil {
			return errSkillGone
		}
		k.Off = !on
		return nil
	})
}

// DeleteSkill removes a skill with its earlier versions.
func (s *Store) DeleteSkill(id string) ([]Skill, error) {
	return s.changeSkills(func() error {
		if k := s.skillAt(withID(id)); k != nil && k.Auto {
			s.declineLocked(k.Name)
		}
		s.skills.Skills = slices.DeleteFunc(s.skills.Skills, withID(id))
		return nil
	})
}

func (s *Store) declineLocked(name string) {
	list := append(s.skills.Declined, SkillKey(name))
	s.skills.Declined = list[max(0, len(list)-maxDeclined):]
}

// AnswerSkill accepts what the AI suggested, a new skill or a change to one,
// or turns it down.
func (s *Store) AnswerSkill(id string, accept bool) ([]Skill, error) {
	return s.changeSkills(func() error {
		k := s.skillAt(withID(id))
		switch {
		case k == nil:
			return errSkillGone
		case k.New && accept:
			k.New = false
		case k.New:
			s.declineLocked(k.Name)
			s.skills.Skills = slices.DeleteFunc(s.skills.Skills, withID(id))
		case k.Draft == nil:
			return errors.New("This suggestion is already gone.")
		case accept:
			if other := s.skillAt(named(k.Draft.Name)); other != nil && other.ID != id {
				return errors.New("Another skill already has the suggested name. Rename that one first.")
			}
			k.rewrite(*k.Draft)
			k.Draft = nil
		default:
			k.Draft = nil
		}
		return nil
	})
}

// SkillChange is what the AI did to the skills.
type SkillChange struct {
	Name string `json:"name"`
	// What is "added", "changed" or "suggested", or "same" when the skill
	// said this already.
	What string `json:"what"`
}

// LearnSkill saves what the AI wrote. A skill of that name is changed, and
// otherwise a new one is made. Unless trusted, it becomes a suggestion that
// changes nothing until the user accepts it. Trusted text comes from the
// user's own words alone; text that may carry anyone else's never is.
func (s *Store) LearnSkill(t SkillText, use string, trusted bool) (SkillChange, error) {
	t, err := tidySkill(t)
	if err != nil {
		return SkillChange{}, err
	}
	t.Auto, t.Saved = true, time.Now()
	change := SkillChange{Name: t.Name, What: "suggested"}
	_, err = s.changeSkills(func() error {
		k := s.skillAt(named(t.Name))
		switch {
		case k == nil:
			if len(s.skills.Skills) >= maxSkills {
				return errors.New("There are 40 skills already, which is as many as fit. The user has to delete one first.")
			}
			s.skills.Skills = append(s.skills.Skills, Skill{ID: NewID(), SkillText: t, For: use, Created: time.Now(), New: !trusted})
			if trusted {
				change.What = "added"
			}
		case k.When == t.When && k.Text == t.Text:
			change.What = "same"
		case k.New: // still waiting for the user: suggest the newer text instead
			k.SkillText = t
			if trusted {
				k.New, change.What = false, "added"
			}
		case trusted:
			t.Auto = k.Auto // the user's own stays theirs
			k.rewrite(t)
			k.Draft, change.What = nil, "changed"
		default:
			k.Draft = &t
		}
		return nil
	})
	return change, err
}

// SkillDeclined says whether the user turned a skill of this name down.
func (s *Store) SkillDeclined(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.skills.Declined, SkillKey(name))
}

// SkillsRead is the last message of a chat the AI has looked at for skills.
func (s *Store) SkillsRead(chatID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.skills.Read[chatID]
}

// MarkSkillsRead notes how far it read, unless the chat was deleted meanwhile.
func (s *Store) MarkSkillsRead(chatID, upTo string) {
	_, _ = s.changeSkills(func() error {
		if _, ok := s.index[chatID]; ok {
			if s.skills.Read == nil {
				s.skills.Read = map[string]string{}
			}
			s.skills.Read[chatID] = upTo
		}
		return nil
	})
}

// UsedSkill counts a use, which the Skills page shows.
func (s *Store) UsedSkill(id string) {
	_, _ = s.changeSkills(func() error {
		if k := s.skillAt(withID(id)); k != nil {
			k.Uses++
		}
		return nil
	})
}
