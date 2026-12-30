package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"openclose/internal/paths"
)

// Contact is someone the user knows: agent mode's memory for people. The user
// adds and changes them on the Contacts page, and the AI can save one too,
// with an address the user typed or a card they said yes to (see
// internal/chat/agent.go). That is why any address here may be trusted.
type Contact struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Emails []string `json:"emails"` // the first is the one that is used
	Bio    string   `json:"bio"`
	// Auto says that the AI saved it, and the user hasn't changed it.
	Auto    bool      `json:"auto,omitempty"`
	Created time.Time `json:"created"`
}

const (
	maxContacts    = 2000
	maxContactName = 80 // characters
	maxContactBio  = 600
	maxEmails      = 6
)

var errContactGone = errors.New("This contact is already gone.")

// In the chats folder, so Delete my data removes it with the chats.
func contactsPath() string { return filepath.Join(paths.ChatsDir(), "contacts.json") }

func (s *Store) loadContacts() {
	if b, err := os.ReadFile(contactsPath()); err == nil {
		_ = json.Unmarshal(b, &s.contacts)
	}
}

func (s *Store) contactsLocked() []Contact {
	list := slices.Clone(s.contacts)
	for i := range list {
		list[i].Emails = append([]string{}, list[i].Emails...)
	}
	slices.SortFunc(list, func(a, b Contact) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	if list == nil {
		list = []Contact{} // never null in JSON
	}
	return list
}

// Contacts gives everyone, by name.
func (s *Store) Contacts() []Contact {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.contactsLocked()
}

// ContactKey is a name as it is compared: letters and digits only.
func ContactKey(name string) string { return SkillKey(name) }

func tidyContact(c Contact) (Contact, error) {
	c.Name = strings.Join(strings.Fields(c.Name), " ")
	c.Bio = strings.TrimSpace(strings.ReplaceAll(c.Bio, "\r\n", "\n"))
	var emails []string
	for _, e := range c.Emails {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		a, err := mail.ParseAddress(e)
		if err != nil || strings.ContainsAny(a.Address, " \t\r\n\"") || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@")+1:], ".") {
			return c, errors.New("This isn't an email address: " + e)
		}
		if !slices.ContainsFunc(emails, func(have string) bool { return strings.EqualFold(have, a.Address) }) {
			emails = append(emails, a.Address)
		}
	}
	c.Emails = emails
	switch {
	case ContactKey(c.Name) == "":
		return c, errors.New("Give the contact a name.")
	case len([]rune(c.Name)) > maxContactName:
		return c, errors.New("Shorten the name to 80 characters.")
	case len([]rune(c.Bio)) > maxContactBio:
		return c, errors.New("Shorten the bio to 600 characters.")
	case len(c.Emails) > maxEmails:
		return c, errors.New("A contact can have up to 6 email addresses.")
	}
	return c, nil
}

func (s *Store) changeContacts(f func() error) ([]Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.contactsLocked()
	err := f()
	if err == nil {
		if err = writeJSON(contactsPath(), s.contacts); err != nil {
			err = errors.New("Your change couldn't be saved. Check that your computer has free space and try again.")
		}
	}
	if err != nil {
		s.contacts = before
	}
	return s.contactsLocked(), err
}

// SaveContact saves what the user wrote: a new contact without an ID, or a
// change to one.
func (s *Store) SaveContact(c Contact) ([]Contact, error) {
	return s.changeContacts(func() error {
		c, err := tidyContact(c)
		if err != nil {
			return err
		}
		c.Auto = false
		if c.ID == "" {
			if len(s.contacts) >= maxContacts {
				return errors.New("Your contacts are full. Delete some before adding more.")
			}
			c.ID, c.Created = NewID(), time.Now()
			s.contacts = append(s.contacts, c)
			return nil
		}
		for i := range s.contacts {
			if s.contacts[i].ID == c.ID {
				c.Created = s.contacts[i].Created
				s.contacts[i] = c
				return nil
			}
		}
		return errContactGone
	})
}

func (s *Store) DeleteContact(id string) ([]Contact, error) {
	return s.changeContacts(func() error {
		s.contacts = slices.DeleteFunc(s.contacts, func(c Contact) bool { return c.ID == id })
		return nil
	})
}

// PlanContact is what saving a person would make of what is there: a new
// contact, or the one of that name with more in it. The AI's words never
// replace an address, and a new one is added after those there are.
func (s *Store) PlanContact(name, email, bio string) (c Contact, isNew bool, err error) {
	c = Contact{Name: name, Bio: bio, Auto: true}
	isNew = true
	key := ContactKey(name)
	for _, have := range s.Contacts() {
		if ContactKey(have.Name) == key {
			c, isNew = have, false
			if strings.TrimSpace(bio) != "" {
				c.Bio = bio
			}
			break
		}
	}
	if strings.TrimSpace(email) != "" {
		c.Emails = append(c.Emails, email)
	}
	c, err = tidyContact(c)
	return c, isNew, err
}

// LearnContact saves what PlanContact gave.
func (s *Store) LearnContact(c Contact) (Contact, error) {
	_, err := s.changeContacts(func() error {
		var err error
		if c, err = tidyContact(c); err != nil {
			return err
		}
		for i := range s.contacts {
			if s.contacts[i].ID == c.ID {
				s.contacts[i] = c
				return nil
			}
		}
		if len(s.contacts) >= maxContacts {
			return errors.New("The contacts are full.")
		}
		c.ID, c.Created = NewID(), time.Now()
		s.contacts = append(s.contacts, c)
		return nil
	})
	return c, err
}

// ContactWith is the contact that has an address.
func (s *Store) ContactWith(email string) (Contact, bool) {
	for _, c := range s.Contacts() {
		if slices.ContainsFunc(c.Emails, func(e string) bool { return strings.EqualFold(e, email) }) {
			return c, true
		}
	}
	return Contact{}, false
}

func contactWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// oneOff says whether two words are the same but for one letter, as Stephan
// and Stefan nearly are and Jon and John are.
func oneOff(a, b string) bool {
	a, b = strings.ReplaceAll(a, "ph", "f"), strings.ReplaceAll(b, "ph", "f")
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(x) < 3 || len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) == len(y) {
		return i == len(x) || string(x[i+1:]) == string(y[i+1:])
	}
	return string(x[i:]) == string(y[i+1:])
}

// NamedContacts are those a name can mean: everyone whose name has all of its
// words. Someone called exactly that comes alone.
func (s *Store) NamedContacts(name string) []Contact {
	words := contactWords(name)
	if len(words) == 0 {
		return nil
	}
	var out []Contact
	for _, c := range s.Contacts() {
		if ContactKey(c.Name) == ContactKey(name) {
			return []Contact{c}
		}
		have := contactWords(c.Name)
		if !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(have, w) }) {
			out = append(out, c)
		}
	}
	return out
}

// SearchContacts finds people by any part of their name, address or bio, best
// first, or everyone without a query.
func (s *Store) SearchContacts(query string) []Contact {
	all := s.Contacts()
	words := contactWords(query)
	if len(words) == 0 {
		return all
	}
	type hit struct {
		Contact
		points int
	}
	var hits []hit
	for _, c := range all {
		names, bio := contactWords(c.Name), contactWords(c.Bio)
		emails := strings.ToLower(strings.Join(c.Emails, " "))
		points := 0
		for _, w := range words {
			switch {
			case slices.Contains(names, w):
				points += 10
			case strings.Contains(emails, w) && len(w) > 2:
				points += 6
			case slices.ContainsFunc(names, func(n string) bool { return len(w) > 2 && strings.HasPrefix(n, w) }):
				points += 6
			case slices.Contains(bio, w):
				points += 4
			case slices.ContainsFunc(names, func(n string) bool { return oneOff(n, w) }):
				points += 3
			}
		}
		if points > 0 {
			hits = append(hits, hit{c, points})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.points, a.points) })
	var out []Contact
	for _, h := range hits {
		out = append(out, h.Contact)
	}
	return out
}
