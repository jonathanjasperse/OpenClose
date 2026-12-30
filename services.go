package main

// AI models that run elsewhere, for the page and the phone: on a server of the
// user's own or at an online service (internal/remote). What is added, changed
// or removed here is only ever changed from the page: neither the AI nor the
// phone has a way to it. The phone may choose one of the models, and never
// learns an address or a key.

import (
	"context"
	"errors"
	"time"

	"openclose/internal/catalog"
	"openclose/internal/remote"
	"openclose/internal/store"
)

// AIServices is what Settings shows.
type AIServices struct {
	Kinds []remote.Service    `json:"kinds"`
	List  []remote.Connection `json:"list"`
}

func (a *App) AIServices() AIServices {
	return AIServices{Kinds: remote.Services(), List: a.remote.List()}
}

// RemoteModels are the models elsewhere that can be chosen now.
func (a *App) RemoteModels() []remote.Choice { return a.remote.Choices() }

// SaveAIService checks a server or service and keeps it if it answers.
func (a *App) SaveAIService(d remote.Draft) (remote.Connection, error) {
	if !a.store.Settings().RemoteModels {
		return remote.Connection{}, errors.New("Turn on AI models elsewhere first.")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c, err := a.remote.Save(ctx, d)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = errors.New("It didn't answer in time. Check the address, and that the server is switched on and has finished loading its model.")
	}
	return c, err
}

// ShowAIModels says which models of a service are in the model menu.
func (a *App) ShowAIModels(id string, models []string) error { return a.remote.Show(id, models) }

func (a *App) RemoveAIService(id string) error { return a.remote.Remove(id) }

// servicesChanged tells every window and the phone, and goes back to a model on
// this computer if the one in use can't be chosen any more.
func (a *App) servicesChanged() {
	if id := a.store.Settings().DefaultModel; remote.Is(id) && !a.remote.Has(id) {
		a.SetDefaultModel(bestHere())
	}
	a.emit("remote", a.remote.Choices())
	a.phoneRefresh()
}

// bestHere is the best model installed on this computer, or "".
func bestHere() string {
	if m, ok := catalog.BestInstalled(); ok {
		return m.ID
	}
	return ""
}

// available reports whether a model can write a reply now.
func (a *App) available(id string) error {
	if remote.Is(id) {
		if !a.remote.Has(id) {
			return errors.New("This model isn't available any more. Choose another one.")
		}
		return nil
	}
	return installedModel(id)
}

// phoneModels are the models the phone can choose, on this computer first.
func (a *App) phoneModels(s store.Settings) []map[string]any {
	models := []map[string]any{}
	for _, m := range a.ListModels() {
		if m.Installed {
			models = append(models, map[string]any{"id": m.Model.ID, "name": m.Model.Title, "context": s.Models[m.Model.ID].Context})
		}
	}
	for _, m := range a.remote.Choices() {
		models = append(models, map[string]any{"id": m.ID, "name": m.Name, "where": m.Where, "own": m.Own, "context": m.Context})
	}
	return models
}
