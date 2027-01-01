package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/docs"
	"openclose/internal/paths"
	"openclose/internal/phone"
	"openclose/internal/search"
	"openclose/internal/store"
)

// Only the local Wails window can enable, inspect or revoke pairing.
func (a *App) PhoneStatus() phone.Status { return a.phone.Status() }
func (a *App) PairPhone() (phone.Status, error) {
	if err := a.phone.Pair(a.phoneAPI()); err != nil {
		return phone.Status{}, err
	}
	return a.phone.Status(), nil
}
func (a *App) ForgetPhone() error {
	err := a.phone.Close(true)
	a.pages.close()
	a.waiting.clear()
	a.screenOff()
	return err
}

func (a *App) phoneChanged(id string) {
	if a.ctx != nil {
		a.emit("phone-change", id)
	}
}

type chatIDs struct {
	IDs []string `json:"ids"`
}

// phoneDeleteChats deletes the chats the user ticked on the phone, after it
// asked them. The page on the computer takes them off its screen.
func (a *App) phoneDeleteChats(q chatIDs) (any, error) {
	for _, id := range q.IDs {
		if !phoneID.MatchString(id) {
			return nil, errors.New("Choose the chats to delete.")
		}
	}
	gone := []string{}
	var failed error
	for _, id := range q.IDs {
		// One that was deleted on the computer meanwhile is what they wanted.
		if err := a.DeleteChat(id); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = errors.New("Some chats couldn't be deleted. Try again.")
			continue
		}
		gone = append(gone, id)
	}
	a.emit("chats-deleted", gone)
	return true, failed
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

func readJSON(w http.ResponseWriter, r *http.Request, most int64, v any) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, most))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func endpoint[T any](fn func(T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var q T
		if readJSON(w, r, 1<<20, &q) != nil {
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
	Text  string `json:"text"`
	Dir   bool   `json:"dir"`
}

// phoneSaveFile saves a project file the user changed in the phone's editor.
func (a *App) phoneSaveFile(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID, Path, Text, Version string
		Force                   bool
	}
	if readJSON(w, r, 8<<20, &q) != nil {
		http.Error(w, "This file is too big to change from the phone. Open it on the computer.", 400)
		return
	}
	saved, err := coding.SaveFromPhone(q.ID, q.Path, q.Text, q.Version, q.Force)
	if err == nil && !saved.Changed {
		a.phoneChanged("") // the computer lists the change for undo
	}
	phoneJSON(w, saved, err)
}

func (a *App) phoneAPI() http.Handler {
	// A narrow list, independent of Wails bindings. Never expose local path
	// imports or arbitrary settings, and no commands but those a saved reply
	// shows, while the user allows that (phone_run.go). The phone's editor
	// saves through coding.SaveFromPhone, which never writes over a file that
	// changed meanwhile unasked and lets every save be undone.
	mux := http.NewServeMux()
	a.driveRoutes(mux)
	a.runRoutes(mux)
	a.pageRoutes(mux)
	mux.Handle("GET /events", &a.events)
	mux.HandleFunc("GET /file/{id}", a.phoneFile)
	mux.HandleFunc("POST /upload", a.phoneUpload)
	mux.HandleFunc("POST /screens", endpoint(a.phoneScreens))
	mux.HandleFunc("GET /screen/{display}", a.phoneScreen)
	mux.HandleFunc("POST /control", endpoint(a.phoneControl))
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, r *http.Request) {
		s := a.store.Settings()
		phoneJSON(w, map[string]any{"chats": a.ListChats(""), "groups": a.ChatFolders(), "projects": a.Projects(), "models": a.phoneModels(s), "model": s.DefaultModel,
			"queues": a.waiting.snapshot(), "web": s.WebSearch, "codingWeb": !s.NoCodingSearch, "goals": a.Goals(), "gmail": a.Gmail() != "", "thinking": s.ShowThinking, "engine": a.EngineState(), "editor": true, "queueEdit": true, "queueNow": true, "runs": a.phoneRunState(), "pages": !s.NoPhonePages, "newProjectIn": coding.NewProjectPlace()}, nil)
	})
	mux.HandleFunc("POST /chat", endpoint(func(q selection) (any, error) {
		if !phoneID.MatchString(q.ID) {
			return nil, errors.New("Choose a chat.")
		}
		c, err := a.GetChat(q.ID)
		if err != nil {
			return nil, errors.New("This chat is no longer available. Open another chat.")
		}
		c.Summary, c.MemoryIDs = "", nil
		// Always there, which tells the phone that this version keeps it.
		c.Effort = cmp.Or(c.Effort, "off")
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
	mux.HandleFunc("POST /effort", endpoint(func(q struct{ ID, Effort string }) (any, error) {
		if !phoneID.MatchString(q.ID) {
			return nil, errors.New("Choose a chat.")
		}
		err := a.SetChatEffort(q.ID, q.Effort)
		if err == nil {
			a.phoneChanged(q.ID)
		}
		return true, err
	}))
	// Whether the AI may search the web while it codes, as the button in the
	// message box on the computer says.
	mux.HandleFunc("POST /search", endpoint(func(q struct{ On bool }) (any, error) {
		a.emit("settings", a.store.UpdateSettings(func(s *store.Settings) { s.NoCodingSearch = !q.On }))
		return true, nil
	}))
	mux.HandleFunc("POST /ahead", endpoint(func(q chat.SendRequest) (any, error) { a.chats.ReadAhead(q); return true, nil }))
	mux.HandleFunc("GET /icon/{chat}/{site}", a.phoneIcon)
	mux.HandleFunc("POST /model", endpoint(a.phonePickModel))
	mux.HandleFunc("POST /plan", endpoint(a.phonePlan))
	mux.HandleFunc("POST /context", endpoint(a.phoneSetContext))
	mux.HandleFunc("POST /skills", endpoint(func(q selection) (any, error) { return a.Skills(), nil }))
	mux.HandleFunc("POST /skill", endpoint(a.phoneChangeSkill))
	mux.HandleFunc("POST /contacts", endpoint(func(q selection) (any, error) { return a.Contacts(), nil }))
	mux.HandleFunc("POST /contact", endpoint(a.phoneChangeContact))
	mux.HandleFunc("POST /goal", endpoint(a.phoneChangeGoal))
	mux.HandleFunc("POST /delete", endpoint(a.phoneDeleteChats))
	mux.HandleFunc("POST /send", endpoint(a.phoneSend))
	mux.HandleFunc("POST /queue", endpoint(a.changeQueue))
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
	mux.HandleFunc("POST /newproject", endpoint(func(q selection) (any, error) {
		f, err := coding.NewProject(q.Path, q.Text)
		if err == nil {
			a.phoneChanged("")
		}
		return f, err
	}))
	mux.HandleFunc("POST /tree", endpoint(func(q selection) (any, error) { return coding.ListTree(q.ID) }))
	mux.HandleFunc("POST /read", endpoint(func(q selection) (any, error) { return coding.ReadFile(q.ID, q.Path) }))
	mux.HandleFunc("POST /findin", endpoint(func(q selection) (any, error) { return coding.SearchProject(q.ID, q.Text) }))
	mux.HandleFunc("POST /version", endpoint(func(q selection) (any, error) { return coding.FileVersion(q.ID, q.Path), nil }))
	mux.HandleFunc("POST /create", endpoint(func(q selection) (any, error) { return coding.Create(q.ID, q.Path, q.Dir) }))
	mux.HandleFunc("POST /savefile", a.phoneSaveFile)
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

// phoneIcon gives the phone the icon of a website that a reply in a chat took
// something from. It is kept with the chat, so the website is asked once and
// deleting the chat deletes it.
func (a *App) phoneIcon(w http.ResponseWriter, r *http.Request) {
	id, site := r.PathValue("chat"), r.PathValue("site")
	if !phoneID.MatchString(id) || !search.ValidSite(site) || !a.store.HasChat(id) {
		http.NotFound(w, r)
		return
	}
	kept := filepath.Join(store.ContextDir(id), "icons", site)
	icon, err := os.ReadFile(kept)
	if err != nil {
		icon, err = search.SiteIcon(r.Context(), site)
		// One that has none isn't asked again either. An empty file says so.
		if (err == nil || errors.Is(err, search.ErrNoIcon)) && a.store.HasChat(id) && os.MkdirAll(filepath.Dir(kept), 0o755) == nil {
			_ = os.WriteFile(kept, icon, 0o644)
		}
	}
	kind := search.IconType(icon)
	if kind == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	_, _ = w.Write(icon)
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
	if f.Kind == "image" {
		// Windows may report a WebP as application/octet-stream. Use the
		// actual bytes for both uploaded images and search results.
		var prefix [512]byte
		n, _ := fh.Read(prefix[:])
		_, _ = fh.Seek(0, io.SeekStart)
		w.Header().Set("Content-Type", http.DetectContentType(prefix[:n]))
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	http.ServeContent(w, r, f.Name, f.Created, fh)
}
