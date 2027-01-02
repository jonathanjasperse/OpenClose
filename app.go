package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/catalog"
	"openclose/internal/chat"
	"openclose/internal/dictation"
	"openclose/internal/docs"
	"openclose/internal/download"
	"openclose/internal/drive"
	"openclose/internal/hardware"
	"openclose/internal/llama"
	"openclose/internal/mail"
	"openclose/internal/paths"
	"openclose/internal/phone"
	"openclose/internal/procutil"
	"openclose/internal/remote"
	"openclose/internal/schedule"
	"openclose/internal/screen"
	"openclose/internal/search"
	"openclose/internal/sheets"
	"openclose/internal/store"
	"openclose/internal/strata"
	"openclose/internal/terminal"
)

// Version is stamped at build time from wails.json (see scripts/build-windows.ps1).
var Version = "1.4.6"

// App is the bridge between the interface and the Go services. Every
// exported method can be called from the TypeScript frontend.
type App struct {
	ctx       context.Context
	store     *store.Store
	llm       *llama.Server
	search    *search.Engine
	chats     *chat.Service
	downloads *download.Manager
	sched     *schedule.Scheduler
	voice     dictation.Transcriber
	phone     phone.Server
	events    phone.Events
	waiting   phoneQueue
	watching  watching     // the phone is looking at this screen
	hands     screen.Hands // and using its mouse and keyboard
	terminals terminal.Set // the user's own, in the side panel (panel.go)
	phoneRan  phoneRuns    // commands the user ran from the phone (phone_run.go)
	pages     phonePages   // web pages open on the phone (phone_pages.go)
	drive     *drive.Drive // the user's files for the phone (phone_drive.go)
	windows   windowSet    // chats, terminals and the browser in windows of their own (popout.go)
	remote    *remote.Set  // AI models that run elsewhere (services.go)
	updates   updates      // newer versions of OpenClose (update.go)
}

func NewApp() *App {
	st := store.Open()
	llm := llama.NewServer()
	se := search.New()
	a := &App{store: st, llm: llm, search: se, downloads: download.NewManager(), drive: drive.Open(), remote: remote.Open()}
	se.CustomURL = func() string { return st.Settings().SearchURL }
	a.chats = chat.New(st, llm, se)
	a.chats.EnsureModel = a.useModel
	a.chats.Remote = a.remote
	a.remote.On = func() bool { return st.Settings().RemoteModels }
	a.remote.OnChange = a.servicesChanged
	a.chats.Shell = userShell()
	a.sched = schedule.New(a.runScheduled)
	a.agentReady()
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.chats.Emit = func(e chat.Event) {
		a.events.Publish(e)
		a.emit("chat", e)
		if e.Type == "done" {
			a.phoneFinished(e)
		}
	}
	a.chats.OnMemory = func(saved []string) { a.emit("memory", saved) }
	a.chats.OnSkill = func(c store.SkillChange) { a.skillsChanged(&c) }
	a.chats.LookBackSoon() // chats that ended just before the app was closed
	a.phone.Restore(ctx, a.phoneAPI())
	a.llm.OnState = func(s llama.State) {
		a.emit("engine", s)
		a.phoneRefresh()
	}
	a.downloads.OnEvent = func(p download.Progress) { a.emit("download", p) }
	a.sched.OnChange = func(t []schedule.Task) { a.emit("schedules", t) }
	a.sched.OnRun = func(t schedule.Task, chatID string, err error) {
		ev := map[string]any{"title": t.Title, "chatId": chatID}
		if err != nil {
			ev["error"] = err.Error()
		}
		a.emit("schedule-run", ev)
	}
	a.sched.Start()
	a.chats.StartGoals()
	go hardware.Detect() // warm the cache for the welcome screen
	go func() { a.drive.Tidy(); drive.TidySmall() }()
	go a.watchUpdates()
	if a.store.Settings().WebSearch {
		a.search.Warm()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.windows.closeAll()
	_ = a.phone.Close(false)
	a.hands.LetGo()
	a.waiting.clear()
	a.terminals.CloseAll()
	a.voice.Stop("")
	a.sched.Stop()
	a.chats.StopAll()
	a.llm.Stop()
	a.search.Close()
}

// ---------------------------------------------------------------- startup

type Bootstrap struct {
	Version         string              `json:"version"`
	Platform        string              `json:"platform"`
	Settings        store.Settings      `json:"settings"`
	Chats           []store.ChatSummary `json:"chats"`
	Models          []ModelInfo         `json:"models"`
	Recommendation  []ModelInfo         `json:"recommendation"`
	Hardware        hardware.Info       `json:"hardware"`
	Engine          llama.State         `json:"engine"`
	SearchAvailable bool                `json:"searchAvailable"`
	DataDir         string              `json:"dataDir"`
	Remote          []remote.Choice     `json:"remote"`
}

type ModelInfo struct {
	catalog.Fit
	Downloading bool `json:"downloading"`
	IsDefault   bool `json:"isDefault"`
	// Strata is how much there is to download for the faster engine, if it
	// helps with this model on this computer and isn't installed yet.
	Strata int64 `json:"strata,omitempty"`
}

func (a *App) Bootstrap() Bootstrap {
	hw := hardware.Detect()
	return Bootstrap{
		Version:         Version,
		Platform:        runtime.GOOS,
		Settings:        a.store.Settings(),
		Chats:           a.store.ListChats(),
		Models:          a.ListModels(),
		Recommendation:  a.Recommendation(),
		Hardware:        hw,
		Engine:          a.llm.State(),
		SearchAvailable: a.search.Sidecar.Available(),
		DataDir:         paths.DataDir(),
		Remote:          a.remote.Choices(),
	}
}

func (a *App) wrap(f catalog.Fit) ModelInfo {
	return ModelInfo{Fit: f, Downloading: a.downloads.Active(f.Model.ID), IsDefault: a.store.Settings().DefaultModel == f.Model.ID,
		Strata: strataSize(f.Model)}
}

// strataSize is how much there is to download for Strata, or 0 if it wouldn't
// help with this model here or is installed already.
func strataSize(m catalog.Model) int64 {
	if strata.Installed() {
		return 0
	}
	size, _ := strata.Fit(hardware.Detect(), m)
	return size
}

// ListModels returns every model with how well it suits this computer.
func (a *App) ListModels() []ModelInfo {
	var out []ModelInfo
	for _, f := range catalog.EvaluateAll(hardware.Detect()) {
		out = append(out, a.wrap(f))
	}
	return out
}

// Recommendation returns the three suggested models (lightest first).
func (a *App) Recommendation() []ModelInfo {
	var out []ModelInfo
	for _, f := range catalog.Recommend(hardware.Detect()).Options {
		out = append(out, a.wrap(f))
	}
	return out
}

// ---------------------------------------------------------------- models

func (a *App) DownloadModel(id string) error {
	m, ok := catalog.Get(id)
	if !ok || m.Custom {
		return errors.New("unknown model")
	}
	if err := enoughDisk(m.TotalSize()); err != nil {
		return err
	}
	var items []download.Item
	for _, f := range m.Files {
		items = append(items, download.Item{URL: f.URL(), Dest: m.PathOf(f), Size: f.Size})
	}
	// Where Strata helps it comes along, if there is room for it as well.
	if size := strataSize(m); size > 0 && enoughDisk(m.TotalSize()+size) == nil {
		items = append(items, strata.Package(id))
	}
	return a.downloads.Start(id, items, func(err error) {
		if err == nil {
			// Without Strata the model runs with llama.cpp, so a failure here
			// is nothing to report. The Models page offers it again.
			if strata.Downloaded(id) {
				_ = strata.Install(id)
			}
			hardware.Refresh()
			a.store.UpdateSettings(func(s *store.Settings) {
				if s.DefaultModel == "" {
					s.DefaultModel = id
				}
			})
		}
		a.emit("models", a.ListModels())
	})
}

func enoughDisk(size int64) error {
	if hw := hardware.Detect(); hw.DiskFree > 0 && hw.DiskFree < uint64(size)+512<<20 {
		return fmt.Errorf("there isn't enough free disk space (this needs %.1f GB)", float64(size)/1e9)
	}
	return nil
}

func (a *App) CancelDownload(id string) { a.downloads.Cancel(id) }

// DownloadStrata adds the faster engine for a model that is here already. It
// downloads Strata itself; Strata then fetches the part made for this
// computer's graphics card when the model first starts with it.
func (a *App) DownloadStrata(id string) error {
	m, ok := catalog.Get(id)
	size := strataSize(m)
	if !ok || !m.Installed() || size == 0 {
		return errors.New("there's nothing to download for this model")
	}
	if err := enoughDisk(size); err != nil {
		return err
	}
	it := strata.Package(id)
	it.Extra = false // it is all that was asked for
	return a.downloads.Start(id, []download.Item{it}, func(err error) {
		if err == nil {
			if err = strata.Install(id); err != nil {
				a.downloads.OnEvent(download.Progress{ID: id, State: "error", Error: err.Error()})
			} else {
				a.loadAgain(id)
			}
		}
		a.emit("models", a.ListModels())
	})
}

// loadAgain starts a model that is loaded again, because something was added
// for it, as soon as no reply is being written, so none is cut off.
func (a *App) loadAgain(id string) {
	go func() {
		for a.chats.Writing() {
			time.Sleep(2 * time.Second)
		}
		if a.llm.Running() == id {
			a.PrepareModel(id)
		}
	}()
}

// DownloadHelper downloads a file that helps a model file the user added:
// the picture reader ("vision") that lets it see pictures, or the MTP
// file ("draft") that lets it write faster, as made for the built-in version
// of that model. It goes into OpenClose's own models folder; the user's file
// and its folder are left alone. Progress is reported under the model's id,
// like any download.
func (a *App) DownloadHelper(id, role string) error {
	m, ok := catalog.Get(id)
	if !ok || !m.Custom || m.Offer(role) == nil {
		return errors.New("there's nothing to download for this model file")
	}
	f := m.Offer(role).File
	if err := enoughDisk(f.Size); err != nil {
		return err
	}
	items := []download.Item{{URL: f.URL(), Dest: filepath.Join(catalog.HelperDir(id), filepath.Base(f.Path)), Size: f.Size}}
	return a.downloads.Start(id, items, func(err error) {
		if err == nil {
			hardware.Refresh()
			a.loadAgain(id)
		}
		a.emit("models", a.ListModels())
	})
}

func (a *App) DeleteModel(id string) error {
	m, ok := catalog.Get(id)
	if !ok {
		return errors.New("unknown model")
	}
	if a.llm.Running() == id {
		a.llm.Stop()
	}
	if m.Custom {
		// A file the user added: only forget it. The file itself is theirs.
		// A picture reader still downloading for it is no longer wanted.
		a.downloads.Cancel(id)
		if err := catalog.RemoveCustom(id); err != nil {
			return err
		}
	} else if err := os.RemoveAll(m.Dir()); err != nil {
		return err
	}
	if err := tidyStrata(id); err != nil {
		return err
	}
	a.store.UpdateSettings(func(s *store.Settings) {
		if s.DefaultModel == id {
			s.DefaultModel = ""
			if best, ok := catalog.BestInstalled(); ok {
				s.DefaultModel = best.ID
			}
		}
	})
	hardware.Refresh()
	a.emit("models", a.ListModels())
	return nil
}

// tidyStrata deletes what Strata made for a model that was removed, and Strata
// itself once no model is left that it helps with.
func tidyStrata(id string) error {
	for _, m := range append(catalog.Customs(), catalog.All...) {
		if _, fits := strata.Fit(hardware.Detect(), m); fits && m.Installed() {
			return strata.RemoveModel(id)
		}
	}
	return strata.Remove()
}

// AddCustomModel lets the user pick a model file they already have on their
// computer. It is used where it is (nothing is copied) and becomes the model
// in use. Returns nil if the user closed the dialog without choosing.
func (a *App) AddCustomModel() (*catalog.Model, error) {
	sel, err := wr.OpenFileDialog(a.ctx, wr.OpenDialogOptions{
		Title:   "Choose an AI model file",
		Filters: []wr.FileFilter{{DisplayName: "AI model files (*.gguf)", Pattern: "*.gguf"}},
	})
	if err != nil || sel == "" {
		return nil, err
	}
	m, err := catalog.AddCustom(sel)
	if err != nil {
		return nil, err
	}
	a.store.UpdateSettings(func(s *store.Settings) { s.DefaultModel = m.ID })
	a.emit("models", a.ListModels())
	a.PrepareModel(m.ID)
	return &m, nil
}

func (a *App) SetDefaultModel(id string) store.Settings {
	s := a.store.UpdateSettings(func(s *store.Settings) { s.DefaultModel = id })
	a.emit("settings", s)
	a.phoneRefresh()
	return s
}

// PrepareModel loads the model the user chose in the background, so the next
// reply is quick. Replies being written with another model finish first. One
// that runs elsewhere needs nothing here.
func (a *App) PrepareModel(id string) {
	if id == "" {
		id = a.store.Settings().DefaultModel
	}
	if remote.Is(id) {
		return
	}
	if _, launch, err := a.launchFor(id); err == nil {
		go func() { _ = a.llm.Prepare(context.Background(), launch) }()
	}
}

func (a *App) UnloadModel() { a.llm.Stop() }

func (a *App) EngineState() llama.State { return a.llm.State() }

// useModel loads the chosen (or default) model for a reply, and keeps it
// loaded until done is called.
func (a *App) useModel(ctx context.Context, id string, waiting func()) (string, func(), error) {
	id, launch, err := a.launchFor(id)
	if err != nil {
		return "", nil, err
	}
	done, err := a.llm.Use(ctx, launch, waiting)
	return id, done, err
}

// launchFor tunes the chosen (or default) model for this computer.
func (a *App) launchFor(id string) (string, llama.Launch, error) {
	if id == "" {
		id = a.store.Settings().DefaultModel
	}
	m, ok := catalog.Get(id)
	if !ok || !m.Installed() {
		if m, ok = catalog.BestInstalled(); !ok {
			return "", llama.Launch{}, errors.New("No AI model is installed yet. Choose one on the Models page to get started.")
		}
	}
	opts := a.store.Settings().Models[m.ID]
	if err := validateOptions(opts); err != nil {
		return "", llama.Launch{}, err
	}
	return m.ID, llama.Plan(hardware.Detect(), m, choices(opts)), nil
}

// ---------------------------------------------------------------- chats

func (a *App) ListChats(query string) []store.ChatSummary { return a.store.SearchChats(query) }

func (a *App) GetChat(id string) (store.Chat, error) { return a.store.GetChat(id) }

func (a *App) DeleteChat(id string) error {
	a.waiting.mu.Lock()
	defer a.waiting.mu.Unlock()
	delete(a.waiting.chats, id)
	a.chats.Stop(id)
	a.chats.EndApps(id)
	a.endPhoneRuns(id, "")
	a.chats.ForgetCommands(id)
	a.windows.closeChats(id)
	return a.store.DeleteChat(id)
}

func (a *App) RenameChat(id, title string) error {
	c, err := a.store.GetChat(id)
	if err != nil {
		return err
	}
	c.Title = strings.TrimSpace(title)
	if err := a.store.SaveChat(c); err != nil {
		return err
	}
	// Its own window, if it has one, shows the name too.
	a.events.Publish(chat.Event{ChatID: id, Type: "title", Title: c.Title})
	return nil
}

func (a *App) PinChat(id string, pinned bool) error {
	c, err := a.store.GetChat(id)
	if err != nil {
		return err
	}
	c.Pinned = pinned
	return a.store.SaveChat(c)
}

// SetChatEffort changes how hard the AI thinks in a chat. The chat keeps it,
// on the computer and on the phone, until the user chooses another.
func (a *App) SetChatEffort(id, effort string) error {
	if !validEffort(effort) {
		return errors.New("Choose a thinking level.")
	}
	if err := a.store.SetEffort(id, effort); err != nil {
		return errors.New("The thinking level couldn't be saved. Open the chat again and try once more.")
	}
	a.events.Publish(chat.Event{ChatID: id, Type: "refresh"}) // for the phone
	return nil
}

func validEffort(effort string) bool {
	return slices.Contains([]string{"auto", "off", "low", "medium", "high"}, effort)
}

// ChatFolders lists the folders chats can be filed in.
func (a *App) ChatFolders() []store.ChatFolder { return a.store.ChatFolders() }

// CreateChatFolder makes a folder for the chats of a mode: chat, coding or
// agent. Each mode shows only its own folders.
func (a *App) CreateChatFolder(name, mode string) (store.ChatFolder, error) {
	return a.store.CreateChatFolder(name, mode)
}

func (a *App) RenameChatFolder(id, name string) error { return a.store.RenameChatFolder(id, name) }

// DeleteChatFolder removes a folder but keeps the chats in it.
func (a *App) DeleteChatFolder(id string) error { return a.store.DeleteChatFolder(id) }

// MoveChatToFolder files a chat in a folder, or takes it out when folderID
// is empty.
func (a *App) MoveChatToFolder(chatID, folderID string) error {
	return a.store.FileChat(chatID, folderID)
}

func (a *App) Send(req chat.SendRequest) (chat.SendResult, error) { return a.chats.Send(req) }

// ReadAhead has the engine read a coding chat while the user is typing in it,
// so that the reply starts sooner.
func (a *App) ReadAhead(req chat.SendRequest) { a.chats.ReadAhead(req) }

func (a *App) Stop(chatID string) { a.chats.Stop(chatID) }

// Dictation returns editable draft text. It never sends a chat message.
func (a *App) TranscribePrompt(id, samples string) (string, error) {
	return a.voice.Run(a.ctx, id, samples)
}

func (a *App) CancelDictation(id string) { a.voice.Stop(id) }

func (a *App) Busy(chatID string) bool { return a.chats.Busy(chatID) }

// ---------------------------------------------------------------- scheduled prompts

func (a *App) ListSchedules() []schedule.Task { return a.sched.List() }

func (a *App) SaveSchedule(t schedule.Task) (schedule.Task, error) { return a.sched.Save(t) }

func (a *App) DeleteSchedule(id string) { a.sched.Delete(id) }

func (a *App) SetScheduleEnabled(id string, on bool) { a.sched.SetEnabled(id, on) }

func (a *App) RunScheduleNow(id string) error { return a.sched.RunNow(id) }

// runScheduled sends a scheduled prompt, into its chat if that still exists.
func (a *App) runScheduled(t schedule.Task) (string, error) {
	chatID := t.ChatID
	if chatID != "" {
		if _, err := a.store.GetChat(chatID); err != nil {
			chatID = ""
		}
	}
	q := chat.SendRequest{ChatID: chatID, Text: t.Prompt, WebSearch: t.WebSearch, SheetMode: t.SheetMode, ModelID: t.ModelID, Agent: t.Agent}
	if g, ok := a.store.Goal(chatID); ok && q.Agent {
		q.Goal, q.Effort = g.State != store.GoalDone, g.Effort // the goal it is on goes on
	}
	q.Effort = cmp.Or(a.store.Effort(chatID), q.Effort)
	res, err := a.chats.Send(q)
	if err != nil {
		return "", err
	}
	return res.ChatID, nil
}

// ---------------------------------------------------------------- files

var filesDialog = wr.OpenDialogOptions{
	Title: "Add photos & files",
	Filters: []wr.FileFilter{
		{DisplayName: "Photos, documents & spreadsheets", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif;*.bmp;*.pdf;*.docx;*.pptx;*.odt;*.txt;*.md;*.rtf;*.html;*.htm;*.csv;*.tsv;*.xlsx;*.xlsm;*.json;*.xml"},
		{DisplayName: "All files", Pattern: "*.*"},
	},
}

// PickFiles opens the system file picker and imports the chosen files.
func (a *App) PickFiles() ([]store.File, error) {
	sel, err := wr.OpenMultipleFilesDialog(a.ctx, filesDialog)
	if err != nil || len(sel) == 0 {
		return nil, err
	}
	return a.ImportFiles(sel)
}

// ImportFiles copies files (from the picker or drag & drop) into the library.
func (a *App) ImportFiles(list []string) ([]store.File, error) {
	var out []store.File
	var problems []string
	for _, p := range list {
		f, err := a.importOne(p, filepath.Base(p))
		if err != nil {
			problems = append(problems, filepath.Base(p)+": "+err.Error())
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 && len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	if len(problems) > 0 {
		// Some files worked: attach those, and still tell the user about the rest.
		a.emit("notice", "Couldn't add:\n"+strings.Join(problems, "\n"))
	}
	return out, nil
}

// ImportData saves pasted content (e.g. a screenshot) as a file.
func (a *App) ImportData(name, dataURL string) (store.File, error) {
	i := strings.Index(dataURL, ",")
	if i < 0 {
		return store.File{}, errors.New("unreadable data")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+1:])
	if err != nil {
		return store.File{}, err
	}
	tmp := filepath.Join(os.TempDir(), "openclose-paste-"+store.NewID()+filepath.Ext(name))
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return store.File{}, err
	}
	defer os.Remove(tmp)
	return a.importOne(tmp, name)
}

func (a *App) importOne(src, name string) (store.File, error) {
	st, err := os.Stat(src)
	if err != nil {
		return store.File{}, err
	}
	if st.IsDir() {
		return store.File{}, errors.New("folders can't be attached")
	}
	kind := docs.Kind(name)
	if limit, what := sizeLimit(kind); st.Size() > limit {
		return store.File{}, fmt.Errorf("this %s is too large (%s). The limit is %s", what, humanSize(st.Size()), humanSize(limit))
	}
	if st.Size() == 0 {
		return store.File{}, errors.New("this file is empty")
	}
	switch kind {
	case "image-unsupported":
		return store.File{}, errors.New("iPhone HEIC photos aren't supported yet — please share it as a JPG")
	case "other":
		if strings.EqualFold(filepath.Ext(name), ".xls") || strings.EqualFold(filepath.Ext(name), ".doc") {
			return store.File{}, errors.New("this older Office format isn't supported — please save it as .xlsx or .docx")
		}
		kind = "document"
	}
	id := store.NewID()
	dir := paths.Sub("files", "uploads", id)
	dst := filepath.Join(dir, name)
	if err := sheets.CopyFile(src, dst); err != nil {
		os.RemoveAll(dir)
		return store.File{}, friendlyCopyError(err)
	}
	// Read documents right away, so a problem (scanned PDF, damaged file) is
	// reported now rather than silently later — and replies start faster.
	if kind == "document" {
		text, err := docs.ExtractText(dst)
		if err != nil {
			os.RemoveAll(dir)
			return store.File{}, err
		}
		if strings.TrimSpace(text) == "" {
			os.RemoveAll(dir)
			return store.File{}, errors.New("there's no readable text in this file")
		}
		_ = os.WriteFile(docs.TextCachePath(id), []byte(text), 0o644)
	}
	f := store.File{ID: id, Name: name, Path: dst, Kind: kind, Size: st.Size(), Created: time.Now(), Origin: "uploaded"}
	switch kind {
	case "image":
		thumb := filepath.Join(paths.Sub("files", "thumbs"), id+".jpg")
		if docs.Thumbnail(dst, thumb, 480) == nil {
			f.Preview = "/thumbs/" + id
		}
	case "sheet":
		if grids, err := sheets.Load(dst, 1); err == nil {
			f.Sheets = len(grids)
			for _, g := range grids {
				f.Rows += g.NumRows
			}
		} else {
			os.RemoveAll(dir)
			return store.File{}, err
		}
	}
	a.store.AddFile(f)
	return f, nil
}

// sizeLimit is the largest file of each kind OpenClose accepts.
func sizeLimit(kind string) (int64, string) {
	switch kind {
	case "image":
		return 40 << 20, "picture"
	case "sheet":
		return 60 << 20, "spreadsheet"
	default:
		return 150 << 20, "document"
	}
}

func humanSize(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n/1024)
}

// friendlyCopyError explains the usual reasons a file can't be copied.
func friendlyCopyError(err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case 32, 33: // sharing / lock violation (Windows)
			return errors.New("this file is open in another program (like Word or Acrobat). Close it there and try again")
		case 5: // access denied
			return errors.New("OpenClose isn't allowed to read this file. Try copying it to your Documents folder first")
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("the file couldn't be found — it may have been moved or deleted")
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("OpenClose isn't allowed to read this file. Try copying it to your Documents folder first")
	}
	return fmt.Errorf("the file couldn't be copied (%v)", err)
}

func (a *App) Library() []store.File { return a.store.Library() }

func (a *App) OpenFile(id string) error {
	f, ok := a.store.GetFile(id)
	if !ok {
		return errors.New("file not found")
	}
	return procutil.OpenPath(f.Path)
}

func (a *App) RevealFile(id string) error {
	f, ok := a.store.GetFile(id)
	if !ok {
		return errors.New("file not found")
	}
	return procutil.RevealPath(f.Path)
}

// SaveFileAs lets the user save a copy anywhere (e.g. their Documents).
func (a *App) SaveFileAs(id string) (string, error) {
	f, ok := a.store.GetFile(id)
	if !ok {
		return "", errors.New("file not found")
	}
	return saveCopy(a.ctx, f)
}

func saveCopy(ctx context.Context, f store.File) (string, error) {
	home, _ := os.UserHomeDir()
	dst, err := wr.SaveFileDialog(ctx, wr.SaveDialogOptions{
		Title: "Save a copy", DefaultFilename: f.Name, DefaultDirectory: filepath.Join(home, "Documents"),
	})
	if err != nil || dst == "" {
		return "", err
	}
	return dst, sheets.CopyFile(f.Path, dst)
}

func (a *App) DeleteFile(id string) error { return a.store.DeleteFile(id) }

// SheetPreview returns the first rows of each sheet with computed values.
func (a *App) SheetPreview(id string) ([]sheets.Grid, error) {
	f, ok := a.store.GetFile(id)
	if !ok {
		return nil, errors.New("file not found")
	}
	return sheets.Preview(f.Path, 60)
}

// ---------------------------------------------------------------- settings

func (a *App) GetSettings() store.Settings { return a.store.Settings() }

func validateOptions(o store.ModelOptions) error {
	if o.Context != 0 && (o.Context < 4096 || o.Context > maxContext) {
		return errors.New("Choose a context length from 4,096 to 1,048,576 or use Auto.")
	}
	for _, bits := range []int{o.KeyBits, o.ValueBits} {
		switch bits {
		case 0, 4, 8, 16, 32:
		default:
			return errors.New("Choose a cache size from the list.")
		}
	}
	if o.GPU != "" && o.GPU != "on" && o.GPU != "off" || o.MTP != "" && o.MTP != "off" ||
		o.Engine != "" && o.Engine != "llama" && o.Engine != strata.Name {
		return errors.New("Choose On, Off or Auto from the list.")
	}
	for _, n := range []struct{ value, least, most int }{
		{o.Threads, 0, 512}, {o.BatchThreads, 0, 512}, {o.Batch, 0, 8192}, {o.CacheMB, -1, 1 << 20}, {o.IdleMinutes, -1, 60 * 24 * 7},
	} {
		if n.value < n.least || n.value > n.most {
			return errors.New("One of the model's advanced settings is out of range. Choose Reset to Auto and try again.")
		}
	}
	return nil
}

// choices hands the settings saved for a model to the tuning.
func choices(o store.ModelOptions) llama.Choices {
	return llama.Choices{
		Context: o.Context, KeyBits: o.KeyBits, ValueBits: o.ValueBits,
		Threads: o.Threads, BatchThreads: o.BatchThreads, Batch: o.Batch,
		CacheMB: o.CacheMB, GPU: o.GPU, MTP: o.MTP, IdleMinutes: o.IdleMinutes, Engine: o.Engine,
	}
}

// ModelPlan tells the advanced settings dialog what a model would run with.
type ModelPlan struct {
	Max  int          `json:"max"`  // how far the context length slider goes
	Use  llama.Tuning `json:"use"`  // the settings as chosen, with the rest tuned around them
	Auto llama.Tuning `json:"auto"` // what Auto picks for each setting, with the others as they are

	Threads int    `json:"threads"` // most threads this computer has
	Card    string `json:"card"`    // its graphics card, if it has one
	VRAM    int64  `json:"vram"`    // that card's own memory
	HasMTP  bool   `json:"hasMTP"`  // the model has an MTP layer or a draft
	RAM     int64  `json:"ram"`

	// Engine is what the model runs with, "llama" or "strata", and AutoEngine
	// what Auto picks. Strata says whether there is a choice, and GaveUp that
	// Auto leaves Strata out because it couldn't start this model.
	Engine     string `json:"engine"`
	AutoEngine string `json:"autoEngine"`
	Strata     bool   `json:"strata"`
	GaveUp     bool   `json:"gaveUp"`
}

// maxContext is the longest context length the app offers for any model.
const maxContext = 1048576

// PlanModel works out what a model would run with if these settings were
// saved. Nothing is loaded or saved.
func (a *App) PlanModel(id string, o store.ModelOptions) ModelPlan {
	hw := hardware.Detect()
	m, _ := catalog.Get(id)
	d := llama.Describe(m)
	p := ModelPlan{Max: maxContext, Use: llama.Tune(hw, d, choices(o)), Threads: hw.Threads, HasMTP: d.Draft > 0 || d.MTP, RAM: int64(hw.RAM)}
	if d.Context > 0 {
		p.Max = min(max(d.Context, 4096), maxContext)
	}
	if g := hw.BestGPU(); g != nil {
		p.Card, p.VRAM = g.Name, int64(g.VRAM)
	} else if hw.UnifiedMemory && len(hw.GPUs) > 0 {
		p.Card = hw.GPUs[0].Name
	}
	engine := func(c llama.Choices) string { return cmp.Or(llama.EngineFor(hw, m, c), "llama") }
	_, fits := strata.Fit(hw, m)
	p.Strata = fits && strata.Installed()
	p.GaveUp = p.Strata && strata.GaveUp(id)
	p.Engine = engine(choices(o))
	c := choices(o)
	c.Engine = ""
	p.AutoEngine = engine(c)
	tune := llama.Tune
	if p.Engine == strata.Name {
		tune = llama.WithStrata
		p.Use, p.HasMTP = tune(hw, d, choices(o)), true
	}
	// Take back one choice at a time to see what Auto would do instead.
	auto := func(clear func(*llama.Choices)) llama.Tuning {
		c := choices(o)
		clear(&c)
		return tune(hw, d, c)
	}
	p.Auto = llama.Tuning{
		Context:      auto(func(c *llama.Choices) { c.Context = 0 }).Context,
		KeyBits:      auto(func(c *llama.Choices) { c.KeyBits = 0 }).KeyBits,
		ValueBits:    auto(func(c *llama.Choices) { c.ValueBits = 0 }).ValueBits,
		Threads:      auto(func(c *llama.Choices) { c.Threads = 0 }).Threads,
		BatchThreads: auto(func(c *llama.Choices) { c.BatchThreads = 0 }).BatchThreads,
		Batch:        auto(func(c *llama.Choices) { c.Batch = 0 }).Batch,
		CacheMB:      auto(func(c *llama.Choices) { c.CacheMB = 0 }).CacheMB,
		GPU:          auto(func(c *llama.Choices) { c.GPU = "" }).GPU,
		MTP:          auto(func(c *llama.Choices) { c.MTP = "" }).MTP,
		IdleMinutes:  auto(func(c *llama.Choices) { c.IdleMinutes = 0 }).IdleMinutes,
	}
	return p
}

func (a *App) SaveSettings(s store.Settings) (store.Settings, error) {
	for _, o := range s.Models {
		if err := validateOptions(o); err != nil {
			return a.store.Settings(), err
		}
	}
	cur := a.store.Settings()
	s.OnboardingDone = s.OnboardingDone || cur.OnboardingDone
	if s.DefaultModel == "" {
		s.DefaultModel = cur.DefaultModel
	}
	if s.WebSearch && !cur.WebSearch {
		a.search.Warm()
	}
	// Control goes with the picture, so showing the screen again later never
	// brings it back unasked.
	s.PhoneControl = s.PhoneControl && s.PhoneScreen
	if !s.RemoteModels && remote.Is(s.DefaultModel) {
		s.DefaultModel = bestHere()
	}
	if err := a.store.SaveSettings(s); err != nil {
		return s, err
	}
	if !s.PhoneControl {
		a.hands.LetGo()
	}
	if !s.PhoneCommands {
		a.endPhoneRuns("", "")
	}
	if s.NoPhonePages {
		a.pages.close()
	}
	if s.PhoneCommands != cur.PhoneCommands || s.NoPhonePages != cur.NoPhonePages {
		a.phoneRefresh()
	}
	a.emit("settings", s)
	if s.RemoteModels != cur.RemoteModels {
		a.servicesChanged()
	}
	return s, nil
}

// SetWebSearch remembers the web toggle and warms up search when turned on.
func (a *App) SetWebSearch(on bool) {
	a.emit("settings", a.store.UpdateSettings(func(s *store.Settings) { s.WebSearch = on }))
	if on {
		a.search.Warm()
	}
}

// ---------------------------------------------------------------- memory

// Memories lists what the AI keeps in mind in chats and in coding.
func (a *App) Memories() store.Memories { return a.store.Memories() }

func (a *App) AddMemory(coding bool, text string) (store.Memories, error) {
	return a.store.AddMemory(coding, text)
}

func (a *App) EditMemory(id, text string) (store.Memories, error) {
	return a.store.EditMemory(id, text)
}

func (a *App) ForgetMemory(id string) (store.Memories, error) { return a.store.ForgetMemory(id) }

// ---------------------------------------------------------------- your data

// DataUsage says how much personal data OpenClose is holding for the user.
func (a *App) DataUsage() store.Usage { return a.store.Usage() }

// DeleteAllData permanently deletes every chat, file, scheduled message, log
// and the personal details in Settings. AI models are never touched, and
// neither are the user's own files: OpenClose works on copies of them, and
// coding mode's project folders lose only their link and undo history, and the
// Drive folder only its link.
func (a *App) DeleteAllData() error {
	if err := a.ForgetPhone(); err != nil {
		return errors.New("Couldn't forget your phone. Close any program using OpenClose's files and try again.")
	}
	if err := a.drive.Forget(); err != nil {
		return err
	}
	a.windows.closeChats("")
	a.voice.Stop("")
	a.chats.StopAll()
	a.chats.ForgetCommands("")
	a.sched.Clear()
	// The app password and the keys of AI services may be in the Mac's Keychain
	// rather than in a file.
	if err := errors.Join(mail.Disconnect(), a.remote.Clear()); err != nil {
		return err
	}
	// Stop the engine and search service so their log files can be deleted.
	a.llm.Stop()
	a.search.Close()
	if err := errors.Join(strata.Forget(), a.store.Wipe()); err != nil {
		return fmt.Errorf("some of your data couldn't be deleted (%v). Close any program that has these files open and try again", err)
	}
	a.chats.StartGoals() // for goals set from now on
	return nil
}

func (a *App) OpenDataFolder() error { return procutil.OpenPath(paths.DataDir()) }

func (a *App) OpenURL(u string) {
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		wr.BrowserOpenURL(a.ctx, u)
	}
}

// ---------------------------------------------------------------- file server

// fileHandler serves library files and thumbnails to the interface at
// /files/<id> and /thumbs/<id>.
func (a *App) fileHandler() http.Handler {
	return serveFiles(func(id string) (string, bool) {
		f, ok := a.store.GetFile(id)
		return f.Path, ok
	})
}

// serveFiles does that with where giving the path of a library file.
func serveFiles(where func(id string) (string, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Trim(r.URL.Path, "/")
		parts := strings.SplitN(p, "/", 2)
		if len(parts) != 2 || strings.ContainsAny(parts[1], `/\.`) {
			http.NotFound(w, r)
			return
		}
		var path string
		switch parts[0] {
		case "thumbs":
			path = filepath.Join(paths.FilesDir(), "thumbs", parts[1]+".jpg")
		case "files":
			var ok bool
			if path, ok = where(parts[1]); !ok {
				http.NotFound(w, r)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		fh, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer fh.Close()
		w.Header().Set("Cache-Control", "max-age=86400")
		st, _ := fh.Stat()
		http.ServeContent(w, r, filepath.Base(path), st.ModTime(), fh)
	})
}
