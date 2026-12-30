package main

// The Skills page, and the same list on the phone.

import (
	"context"
	"errors"

	"openclose/internal/store"
)

// Skills lists them all, with what the AI suggests.
func (a *App) Skills() []store.Skill { return a.store.Skills() }

// skillsChanged tells every window and the phone. change is what the AI did,
// or nil when the user made the change.
func (a *App) skillsChanged(change *store.SkillChange) {
	a.emit("skills", change)
	a.phoneRefresh()
}

func (a *App) changedSkills(list []store.Skill, err error) ([]store.Skill, error) {
	if err == nil {
		a.skillsChanged(nil)
	}
	return list, err
}

// SaveSkill saves a skill the user wrote or changed. A new one has no id. use
// is "chat" or "coding" to keep it to one of them.
func (a *App) SaveSkill(id, name, when, text, use string) ([]store.Skill, error) {
	return a.changedSkills(a.store.SaveSkill(id, store.SkillText{Name: name, When: when, Text: text}, use))
}

func (a *App) SwitchSkill(id string, on bool) ([]store.Skill, error) {
	return a.changedSkills(a.store.SwitchSkill(id, on))
}

func (a *App) DeleteSkill(id string) ([]store.Skill, error) {
	return a.changedSkills(a.store.DeleteSkill(id))
}

// AnswerSkill accepts what the AI suggested, or turns it down.
func (a *App) AnswerSkill(id string, accept bool) ([]store.Skill, error) {
	return a.changedSkills(a.store.AnswerSkill(id, accept))
}

// DraftSkill has the AI write a skill, or change this one, as the user asks.
// Nothing is saved: the Skills page shows it to the user first.
func (a *App) DraftSkill(name, when, text, wish string) (store.SkillText, error) {
	now := store.SkillText{Name: name, When: when, Text: text}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	_, done, err := a.useModel(ctx, "", nil)
	if err != nil {
		return now, err
	}
	defer done()
	return a.chats.DraftSkill(ctx, now, wish)
}

// phoneSkill is a change to a skill made on the phone.
type phoneSkill struct {
	ID   string `json:"id"`
	Do   string `json:"do"` // save, on, off, delete, accept or decline
	Name string `json:"name"`
	When string `json:"when"`
	Text string `json:"text"`
	For  string `json:"for"`
}

func (a *App) phoneChangeSkill(q phoneSkill) (any, error) {
	if q.ID != "" && !phoneID.MatchString(q.ID) || q.ID == "" && q.Do != "save" {
		return nil, errors.New("Choose a skill.")
	}
	switch q.Do {
	case "save":
		return a.SaveSkill(q.ID, q.Name, q.When, q.Text, q.For)
	case "on", "off":
		return a.SwitchSkill(q.ID, q.Do == "on")
	case "delete":
		return a.DeleteSkill(q.ID)
	case "accept", "decline":
		return a.AnswerSkill(q.ID, q.Do == "accept")
	}
	return nil, errors.New("Update OpenClose on your computer to change skills from here.")
}
