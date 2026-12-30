package main

// A chat, a terminal or the browser can have a window of its own. Wails gives
// each process one window, so each is a second copy of the app, started with
// --window. It loads no models, chats or settings: its page calls the same
// methods as the main window's, and they are passed on to this copy over a
// private pipe (internal/popout). Closing one gives what it showed back to the
// main window, and closing the main window closes them all.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/chat"
	"openclose/internal/phone"
	"openclose/internal/popout"
	"openclose/internal/store"
)

const windowFlag = "--window"

// WindowRequest is what a window of its own shows.
type WindowRequest struct {
	Kind  string `json:"kind"` // chat, terminal, browser or commands
	Chat  string `json:"chat"` // the chat it shows, if it shows one
	Title string `json:"title"`
	// State is the page's own note of what was on screen, such as a message
	// being written. The window starts from it and gives a newer one back.
	State string `json:"state"`
	// Dropped says it was dragged out, to X and Y on the screen.
	Dropped bool `json:"dropped"`
	X       int  `json:"x"`
	Y       int  `json:"y"`
}

// WindowClosed tells the main window that one of the others is gone.
type WindowClosed struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Chat  string `json:"chat"`
	State string `json:"state"` // empty when there is nothing to take back
}

// ---------------------------------------------------------------- in the main window

type openWindow struct {
	WindowRequest
	id     string
	conn   *popout.Conn
	stop   func() // following its chat
	silent bool   // what it shows is gone, so nothing comes back
}

type windowSet struct {
	mu   sync.Mutex
	open map[string]*openWindow
	done bool // the app is closing
}

// windowEvents are the events of the app a chat's own window follows.
var windowEvents = []string{"engine", "models", "settings", "projects", "phone-change", "notice", "skills", "gmail", "remote"}

// emit tells the main window's page something, and the other windows' if it
// concerns them.
func (a *App) emit(name string, data any) {
	if a.ctx == nil {
		return
	}
	wr.EventsEmit(a.ctx, name, data)
	if slices.Contains(windowEvents, name) {
		for _, w := range a.windows.list() {
			if w.Kind == "chat" || name == "settings" { // which say if the look is light
				w.conn.Emit(name, data)
			}
		}
	}
}

func (s *windowSet) list() []*openWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []*openWindow
	for _, w := range s.open {
		all = append(all, w)
	}
	return all
}

func (s *windowSet) get(id string) *openWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open[id]
}

// closeChats closes the window of a chat that is being deleted, or of every
// chat when id is empty.
func (s *windowSet) closeChats(id string) {
	for _, w := range s.list() {
		if w.Kind == "chat" && (id == "" || w.Chat == id) {
			s.mu.Lock()
			w.silent = true
			s.mu.Unlock()
			w.conn.Close()
		}
	}
}

func (s *windowSet) closeAll() {
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
	for _, w := range s.list() {
		w.conn.Close()
	}
}

// OpenWindow gives a chat, a terminal or the browser a window of its own, and
// returns the window's ID. A chat that has one already is brought forward.
func (a *App) OpenWindow(req WindowRequest) (string, error) {
	if req.Kind == "chat" {
		for _, w := range a.windows.list() {
			if w.Kind == "chat" && w.Chat == req.Chat {
				w.conn.Emit("front", nil)
				return w.id, nil
			}
		}
	}
	if req.Dropped {
		req.X, req.Y = dropPoint(req.X, req.Y)
	}
	failed := errors.New("The new window couldn't open. Try again, or restart OpenClose.")
	exe, err := os.Executable()
	if err != nil {
		return "", failed
	}
	// Not procutil.Prepare: on Windows it would start the window hidden.
	cmd := exec.Command(exe, windowFlag)
	cmd.Env = a.windowEnv()
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", failed
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", failed
	}
	w := &openWindow{WindowRequest: req, id: store.NewID()}
	w.conn = &popout.Conn{Answer: func(name string, args []json.RawMessage) (any, error) { return a.answerWindow(w, name, args) }}
	a.windows.mu.Lock()
	if a.windows.done {
		a.windows.mu.Unlock()
		return "", failed
	}
	if a.windows.open == nil {
		a.windows.open = map[string]*openWindow{}
	}
	a.windows.open[w.id] = w
	a.windows.mu.Unlock()
	if err := cmd.Start(); err != nil {
		a.windows.mu.Lock()
		delete(a.windows.open, w.id)
		a.windows.mu.Unlock()
		return "", failed
	}
	go func() {
		w.conn.Run(out, in)
		// The window closes when the pipe does. One that hangs is ended.
		late := time.AfterFunc(5*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		late.Stop()
		a.windowGone(w)
	}()
	return w.id, nil
}

func (a *App) windowGone(w *openWindow) {
	a.windows.mu.Lock()
	delete(a.windows.open, w.id)
	stop, state, quiet := w.stop, w.State, a.windows.done
	if w.silent {
		state = ""
	}
	a.windows.mu.Unlock()
	if stop != nil {
		stop()
	}
	if !quiet {
		a.emit("window-closed", WindowClosed{ID: w.id, Kind: w.Kind, Chat: w.Chat, State: state})
	}
}

// FrontWindow brings a window forward.
func (a *App) FrontWindow(id string) {
	if w := a.windows.get(id); w != nil {
		w.conn.Emit("front", nil)
	}
}

// TellWindow gives a window's page something from the main window's.
func (a *App) TellWindow(id, message string) {
	if w := a.windows.get(id); w != nil {
		w.conn.Emit("told", message)
	}
}

// answerWindow does what a window asks for. Names in small letters are the
// window's own, which its page can't call by itself. The others are the
// methods the main window's page has.
func (a *App) answerWindow(w *openWindow, name string, args []json.RawMessage) (any, error) {
	text := ""
	if len(args) > 0 {
		_ = json.Unmarshal(args[0], &text)
	}
	switch name {
	case "open": // before it is on screen
		return w.WindowRequest, nil
	case "ready": // its page listens now
		if w.Kind == "chat" {
			stop := a.events.Watch(w.Chat,
				func(now *phone.Live) { w.conn.Emit("live", now) },
				func(e chat.Event) { w.conn.Emit("chat", e) })
			a.windows.mu.Lock()
			w.stop = stop
			a.windows.mu.Unlock()
		}
		return nil, nil
	case "leave":
		a.windows.mu.Lock()
		w.State = text
		a.windows.mu.Unlock()
		return nil, nil
	case "tell":
		bringForward(a.ctx)
		a.emit("window-said", text)
		return nil, nil
	case "file":
		f, ok := a.store.GetFile(text)
		if !ok {
			return nil, errors.New("file not found")
		}
		return f, nil
	case "project":
		return a.linkProject(text)
	}
	return popout.Do(a, name, args)
}

// ---------------------------------------------------------------- in the other windows

// Window is the bridge between the page in a window of its own and the main
// window's copy of the app. In the main window it does nothing.
type Window struct {
	ctx  context.Context
	conn *popout.Conn
	req  WindowRequest

	mu      sync.Mutex
	ready   bool
	held    []func() // events from before the page listened
	leaving bool
}

var noWindow = errors.New("This window has lost touch with OpenClose. Close it and open it again.")

// WindowInfo is what the window shows.
type WindowInfo struct {
	WindowRequest
	Platform string `json:"platform"`
}

func (w *Window) WindowInfo() WindowInfo { return WindowInfo{w.req, runtime.GOOS} }

// WindowReady starts the events, once the page listens.
func (w *Window) WindowReady() error {
	if w.conn == nil {
		return noWindow
	}
	w.mu.Lock()
	for _, tell := range w.held {
		tell()
	}
	w.held, w.ready = nil, true
	w.mu.Unlock()
	_, err := w.conn.Call("ready")
	return err
}

// Call passes one of App's methods on to the main copy. args is a list, as
// JSON. The few that open a dialog do that here, over this window.
func (w *Window) Call(name, args string) (any, error) {
	if w.conn == nil || name == "" || name[0] < 'A' || name[0] > 'Z' {
		return nil, noWindow
	}
	var list []any
	if err := json.Unmarshal([]byte(args), &list); err != nil {
		return nil, err
	}
	switch name {
	case "PickFiles":
		sel, err := wr.OpenMultipleFilesDialog(w.ctx, filesDialog)
		if err != nil || len(sel) == 0 {
			return nil, err
		}
		return w.conn.Call("ImportFiles", sel)
	case "AddProject":
		path, err := wr.OpenDirectoryDialog(w.ctx, projectDialog)
		if err != nil || path == "" {
			return nil, err
		}
		return w.conn.Call("project", path)
	case "SaveFileAs":
		f, err := w.file(list...)
		if err != nil {
			return "", err
		}
		return saveCopy(w.ctx, f)
	}
	return w.conn.Call(name, list...)
}

func (w *Window) file(id ...any) (f store.File, err error) {
	raw, err := w.conn.Call("file", id...)
	if err == nil {
		err = json.Unmarshal(raw, &f)
	}
	return f, err
}

// TellMain gives the main window's page something, and brings it forward.
func (w *Window) TellMain(message string) error {
	if w.conn == nil {
		return noWindow
	}
	_, err := w.conn.Call("tell", message)
	return err
}

// LeaveWindow closes the window and gives state back to the main one.
func (w *Window) LeaveWindow(state string) {
	if w.conn == nil {
		return
	}
	_, _ = w.conn.Call("leave", state)
	w.quit()
}

func (w *Window) quit() {
	w.mu.Lock()
	was := w.leaving
	w.leaving = true
	w.mu.Unlock()
	if !was && w.ctx != nil {
		wr.Quit(w.ctx)
	}
}

// beforeClose lets the page give back what it holds first.
func (w *Window) beforeClose(ctx context.Context) bool {
	w.mu.Lock()
	leaving := w.leaving
	w.mu.Unlock()
	if !leaving {
		wr.EventsEmit(ctx, "close-requested")
		time.AfterFunc(3*time.Second, w.quit) // in case the page doesn't answer
	}
	return !leaving
}

func (w *Window) event(name string, data json.RawMessage) {
	if name == "front" {
		if w.ctx != nil {
			bringForward(w.ctx)
		}
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	tell := func() { wr.EventsEmit(w.ctx, name, data) }
	if w.ready {
		tell()
	} else {
		w.held = append(w.held, tell)
	}
}

// runWindow runs one of the other windows until it closes.
func runWindow() {
	in, out := os.Stdin, os.Stdout
	os.Stdout = os.Stderr // so nothing else is written into the pipe
	w := &Window{}
	w.conn = &popout.Conn{Event: w.event}
	go func() {
		w.conn.Run(in, io.WriteCloser(out))
		w.quit() // OpenClose has closed
	}()
	raw, err := w.conn.Call("open")
	if err != nil || json.Unmarshal(raw, &w.req) != nil {
		return
	}
	width, height := 780, 760
	switch w.req.Kind {
	case "terminal", "commands":
		width, height = 860, 540
	case "browser":
		width, height = 1000, 720
	}
	title := strings.TrimSpace(w.req.Title)
	if title == "" {
		title = "OpenClose"
	}
	light := lookFromEnv()
	err = wails.Run(&options.App{
		Title:       title,
		Width:       width,
		Height:      height,
		MinWidth:    440,
		MinHeight:   320,
		StartHidden: true,                      // until it is in its place
		Frameless:   runtime.GOOS == "windows", // like the main window
		AssetServer: &assetserver.Options{
			Assets: assets,
			Handler: serveFiles(func(id string) (string, bool) {
				f, err := w.file(id)
				return filepath.Clean(f.Path), err == nil
			}),
			Middleware: page(lookFromEnv),
		},
		BackgroundColour: light.background(),
		OnStartup:        func(ctx context.Context) { w.ctx = ctx },
		OnDomReady: func(ctx context.Context) {
			if w.req.Dropped {
				placeWindow(ctx, w.req.X, w.req.Y)
			}
			bringForward(ctx)
		},
		OnBeforeClose: w.beforeClose,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		Bind:    []interface{}{w},
		Windows: &windows.Options{Theme: light.windows()},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: light.mac(),
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
	w.conn.Close()
}
