package main

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/catalog"
	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/docs"
	"openclose/internal/paths"
	"openclose/internal/phone"
)

// Only the local Wails window can enable, inspect or revoke pairing.
func (a *App) PhoneStatus() phone.Status { return a.phone.Status() }
func (a *App) PairPhone() (phone.Status, error) {
	if err := a.phone.Pair(a.phoneAPI()); err != nil {
		return phone.Status{}, err
	}
	return a.phone.Status(), nil
}
func (a *App) ForgetPhone() error { return a.phone.Close(true) }

func (a *App) phoneChanged(id string) {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, "phone-change", id)
	}
}

var phoneID = regexp.MustCompile("^[0-9a-f]{18}$")

func phoneJSON(w http.ResponseWriter, v any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func endpoint[T any](fn func(T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var q T
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || json.Unmarshal(data, &q) != nil {
			http.Error(w, "This request couldn't be read. Try a shorter message.", 400)
			return
		}
		v, err := fn(q)
		phoneJSON(w, v, err)
	}
}

type selection struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Allow bool   `json:"allow"`
	Redo  bool   `json:"redo"`
	All   bool   `json:"all"`
}

func (a *App) phoneAPI() http.Handler {
	// A narrow list, independent of Wails bindings. Never expose local path
	// imports, command execution, arbitrary settings, or the editor's writes.
	mux := http.NewServeMux()
	mux.Handle("GET /events", &a.events)
	mux.HandleFunc("GET /file/{id}", a.phoneFile)
	mux.HandleFunc("POST /upload", a.phoneUpload)
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, r *http.Request) {
		models := []map[string]string{}
		for _, m := range a.ListModels() {
			if m.Installed {
				models = append(models, map[string]string{"id": m.Model.ID, "name": m.Model.Title})
			}
		}
		s := a.store.Settings()
		phoneJSON(w, map[string]any{"chats": a.ListChats(""), "groups": a.ChatFolders(), "projects": a.Projects(), "models": models, "model": s.DefaultModel,
			"web": s.WebSearch, "thinking": s.ShowThinking, "engine": a.EngineState()}, nil)
	})
	mux.HandleFunc("POST /chat", endpoint(func(q selection) (any, error) {
		if !phoneID.MatchString(q.ID) {
			return nil, errors.New("Choose a chat.")
		}
		c, err := a.GetChat(q.ID)
		if err != nil {
			return nil, errors.New("This chat is no longer available. Open another chat.")
		}
		c.Summary = ""
		for i := range c.Messages {
			for j := range c.Messages[i].Attachments {
				c.Messages[i].Attachments[j].Path = ""
			}
			for j := range c.Messages[i].Files {
				c.Messages[i].Files[j].Path = ""
			}
		}
		return c, nil
	}))
	mux.HandleFunc("POST /send", endpoint(func(q chat.SendRequest) (any, error) {
		if q.ChatID != "" && !phoneID.MatchString(q.ChatID) {
			return nil, errors.New("Choose a chat.")
		}
		if q.ModelID != "" {
			m, ok := catalog.Get(q.ModelID)
			if !ok || !m.Installed() {
				return nil, errors.New("Choose an installed model.")
			}
		}
		for _, id := range q.AttachmentIDs {
			if _, ok := a.store.GetFile(id); !ok {
				return nil, errors.New("An attachment is missing. Attach it again.")
			}
		}
		if !q.Coding {
			q.Folders = nil
			q.Permission = ""
		}
		result, err := a.Send(q)
		if err != nil {
			return nil, err
		}
		a.phoneChanged(result.ChatID)
		return map[string]string{"id": result.ChatID, "assistant": result.AssistantID}, nil
	}))
	mux.HandleFunc("POST /stop", endpoint(func(q selection) (any, error) { a.Stop(q.ID); return true, nil }))
	mux.HandleFunc("POST /resolve", endpoint(func(q selection) (any, error) { return a.ResolveAction(q.ID, q.Allow), nil }))
	mux.HandleFunc("POST /browse", endpoint(func(q selection) (any, error) { return coding.Browse(q.Path) }))
	mux.HandleFunc("POST /link", endpoint(func(q selection) (any, error) {
		f, err := coding.Pick(q.Path)
		if err == nil {
			a.phoneChanged("")
		}
		return f, err
	}))
	mux.HandleFunc("POST /tree", endpoint(func(q selection) (any, error) { return coding.ListTree(q.ID) }))
	mux.HandleFunc("POST /read", endpoint(func(q selection) (any, error) { return coding.ReadFile(q.ID, q.Path) }))
	mux.HandleFunc("POST /history", endpoint(func(q selection) (any, error) { return a.ChangeHistory(), nil }))
	mux.HandleFunc("POST /undo", endpoint(func(q selection) (any, error) {
		if a.chats.Writing() {
			return nil, errors.New("Wait for the current reply before undoing changes.")
		}
		if !phoneID.MatchString(q.ID) {
			return nil, errors.New("Choose a change.")
		}
		outcome, err := a.UndoChanges(q.ID, q.Redo, q.All)
		if err == nil {
			a.phoneChanged("")
		}
		return outcome, err
	}))
	return mux
}

func (a *App) phoneUpload(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if len(name) > 240 || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:\x00\r\n") || strings.TrimRight(name, ". ") != name {
		http.Error(w, "Rename the file and try again.", 400)
		return
	}
	limit, _ := sizeLimit(docs.Kind(name))
	f, err := os.CreateTemp(paths.FilesDir(), "phone-*.part")
	if err != nil {
		http.Error(w, "Can't save this file. Check your computer's free space.", 500)
		return
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, limit))
	if errors.Join(err, f.Close()) != nil {
		http.Error(w, "The file is too large or the transfer stopped. Try a smaller file.", 400)
		return
	}
	file, err := a.importOne(f.Name(), name)
	file.Path = ""
	phoneJSON(w, file, err)
}

func (a *App) phoneFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f, ok := a.store.GetFile(id)
	if !ok || !phoneID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	fh, err := os.Open(f.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer fh.Close()
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	http.ServeContent(w, r, f.Name, f.Created, fh)
}
