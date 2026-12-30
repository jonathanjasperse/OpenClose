package main

// Agent mode on the page and on the phone: the contacts, the connection to
// Gmail and the goals agents are left on with. What an agent may do is decided
// in internal/chat/agent.go.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"openclose/internal/docs"
	"openclose/internal/mail"
	"openclose/internal/paths"
	"openclose/internal/sheets"
	"openclose/internal/store"
)

// agentReady connects the chats to what agent mode needs from the app.
func (a *App) agentReady() {
	a.chats.TakeFile = a.takeFile
	// The AI has no way into Drive, and that includes looking for files.
	a.chats.Files.Off = func() []string { return []string{a.drive.Folder()} }
	a.chats.OnContacts = a.contactsChanged
	a.chats.OnGoalReply = a.phoneChanged // the page picks up a reply it didn't ask for
}

// ---- Contacts

func (a *App) Contacts() []store.Contact { return a.store.Contacts() }

// contactsChanged tells every window and the phone.
func (a *App) contactsChanged() {
	a.emit("contacts", nil)
	a.phoneRefresh()
}

func (a *App) SaveContact(c store.Contact) ([]store.Contact, error) {
	list, err := a.store.SaveContact(c)
	if err == nil {
		a.contactsChanged()
	}
	return list, err
}

func (a *App) DeleteContact(id string) ([]store.Contact, error) {
	list, err := a.store.DeleteContact(id)
	if err == nil {
		a.contactsChanged()
	}
	return list, err
}

// phoneContact is a change to a contact made on the phone.
type phoneContact struct {
	Do      string        `json:"do"` // save or delete
	Contact store.Contact `json:"contact"`
}

func (a *App) phoneChangeContact(q phoneContact) (any, error) {
	if q.Contact.ID != "" && !phoneID.MatchString(q.Contact.ID) {
		return nil, errors.New("Choose a contact.")
	}
	switch q.Do {
	case "save":
		return a.SaveContact(q.Contact)
	case "delete":
		return a.DeleteContact(q.Contact.ID)
	}
	return nil, errors.New("Update OpenClose on this phone.")
}

// ---- Gmail

// Gmail is the address emails are sent from, or "".
func (a *App) Gmail() string { return mail.Connected() }

// ConnectGmail checks an address and an app password with Gmail and keeps
// them. It is only ever called from the page: neither the AI nor the phone
// has a way to it.
func (a *App) ConnectGmail(address, password string) (string, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := mail.Connect(ctx, address, password); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("Gmail didn't answer in time. Check your internet connection and try again.")
		}
		return mail.Connected(), err
	}
	a.emit("gmail", mail.Connected())
	a.phoneRefresh()
	return mail.Connected(), nil
}

func (a *App) DisconnectGmail() error {
	err := mail.Disconnect()
	a.emit("gmail", mail.Connected())
	a.phoneRefresh()
	return err
}

// ---- Goals

func (a *App) Goals() map[string]store.Goal { return a.store.Goals() }

func (a *App) PauseGoal(chatID string) { a.chats.PauseGoal(chatID) }

func (a *App) ResumeGoal(chatID string) { a.chats.ResumeGoal(chatID) }

func (a *App) EndGoal(chatID string) { a.chats.EndGoal(chatID) }

type phoneGoal struct {
	ID string `json:"id"`
	Do string `json:"do"` // pause, go or end
}

func (a *App) phoneChangeGoal(q phoneGoal) (any, error) {
	if !phoneID.MatchString(q.ID) {
		return nil, errors.New("Choose a chat.")
	}
	switch q.Do {
	case "pause":
		a.PauseGoal(q.ID)
	case "go":
		a.ResumeGoal(q.ID)
	case "end":
		a.EndGoal(q.ID)
	default:
		return nil, errors.New("Update OpenClose on this phone.")
	}
	return a.Goals(), nil
}

// ---- Files

// takeFile copies a file the agent found into the library, so a reply can show
// it. One that can't be read, such as a video or a zip, is copied as it is.
func (a *App) takeFile(path, name string) (store.File, error) {
	f, err := a.importOne(path, name)
	if err == nil {
		return f, nil
	}
	info, serr := os.Stat(path)
	if serr != nil {
		return f, errors.New("this file is gone")
	}
	kind := docs.Kind(name)
	if limit, _ := sizeLimit(kind); info.Size() > limit || info.Size() == 0 {
		return f, err
	}
	id := store.NewID()
	dir := paths.Sub("files", "uploads", id)
	dst := filepath.Join(dir, name)
	if err := sheets.CopyFile(path, dst); err != nil {
		os.RemoveAll(dir)
		return f, friendlyCopyError(err)
	}
	f = store.File{ID: id, Name: name, Path: dst, Kind: "other", Size: info.Size(), Created: time.Now(), Origin: "found"}
	a.store.AddFile(f)
	return f, nil
}
