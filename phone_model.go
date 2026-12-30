package main

// The model in use and its context length, from the phone. Both are the same
// choices the computer's own model menu and Advanced model settings make, so
// the two always show the same thing. Nothing else in Settings is offered.

import (
	"errors"

	"openclose/internal/catalog"
	"openclose/internal/chat"
	"openclose/internal/store"
)

type phoneModelChoice struct {
	ID string `json:"id"`
	// Context is a length in tokens, or 0 for Auto.
	Context int `json:"context"`
}

// phoneModelPlan is what a context length would mean on this computer.
type phoneModelPlan struct {
	Max     int   `json:"max"`
	Auto    int   `json:"auto"`    // the length Auto picks
	Context int   `json:"context"` // the length it would load with
	Memory  int64 `json:"memory"`
	RAM     int64 `json:"ram"`
	Tight   bool  `json:"tight"` // more memory than this computer can spare
}

func installedModel(id string) error {
	if m, ok := catalog.Get(id); !ok || !m.Installed() {
		return errors.New("Choose a model that is installed on your computer.")
	}
	return nil
}

// phonePickModel makes a model the one in use and loads it.
func (a *App) phonePickModel(q phoneModelChoice) (any, error) {
	if err := installedModel(q.ID); err != nil {
		return nil, err
	}
	a.SetDefaultModel(q.ID)
	a.PrepareModel(q.ID)
	return true, nil
}

// phonePlan works out a context length without saving it.
func (a *App) phonePlan(q phoneModelChoice) (any, error) {
	if err := installedModel(q.ID); err != nil {
		return nil, err
	}
	o := a.store.Settings().Models[q.ID]
	o.Context = q.Context
	if err := validateOptions(o); err != nil {
		return nil, err
	}
	p := a.PlanModel(q.ID, o)
	return phoneModelPlan{Max: p.Max, Auto: p.Auto.Context, Context: p.Use.Context, Memory: p.Use.Memory, RAM: p.RAM, Tight: p.Use.Tight}, nil
}

// phoneSetContext saves a model's context length, leaving its other advanced
// settings alone. The model in use loads again with it, after any reply that
// is being written.
func (a *App) phoneSetContext(q phoneModelChoice) (any, error) {
	if err := installedModel(q.ID); err != nil {
		return nil, err
	}
	if err := validateOptions(store.ModelOptions{Context: q.Context}); err != nil {
		return nil, err
	}
	s := a.store.UpdateSettings(func(s *store.Settings) {
		// A new map: the old one may be in use by whoever read the settings.
		all := make(map[string]store.ModelOptions, len(s.Models)+1)
		for id, o := range s.Models {
			all[id] = o
		}
		o := all[q.ID]
		o.Context = q.Context
		all[q.ID] = o
		s.Models = all
	})
	a.emit("settings", s)
	if s.DefaultModel == q.ID || a.llm.Running() == q.ID {
		a.PrepareModel(q.ID)
	}
	a.phoneRefresh()
	return true, nil
}

// phoneRefresh has the phone fetch the models and what is loaded again.
func (a *App) phoneRefresh() { a.events.Publish(chat.Event{Type: "refresh"}) }
