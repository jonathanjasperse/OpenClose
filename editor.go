package main

// The code editor window shows the files of one project folder, which the
// user can read and change by hand. Wails gives each process one window, so
// the editor runs as a second copy of the app, started with --editor and a
// project's ID. It loads nothing but that project's files: no models, chats
// or settings.

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/coding"
	"openclose/internal/procutil"
)

const editorFlag = "--editor"

// Editor is the bridge between the editor window and its project. Every
// method works on that one project only. In the main window there is no
// project, and the methods do nothing.
type Editor struct {
	ctx     context.Context
	project string

	mu      sync.Mutex
	unsaved bool // some open file has changes that aren't saved
	closing bool // the user chose to close anyway
}

// EditorInfo is what the editor window shows in its title bar.
type EditorInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

var noProject = errors.New("This window has no project folder. Close it and open the editor again from a chat.")

func (e *Editor) id() (string, error) {
	if e.project == "" {
		return "", noProject
	}
	return e.project, nil
}

// EditorInfo names the project this window shows.
func (e *Editor) EditorInfo() (EditorInfo, error) {
	id, err := e.id()
	if err != nil {
		return EditorInfo{}, err
	}
	if _, err := coding.Directory(id); err != nil {
		return EditorInfo{}, err
	}
	info := EditorInfo{ID: id, Platform: runtime.GOOS}
	for _, f := range coding.List() {
		if f.ID == id {
			info.Name = f.Name
		}
	}
	return info, nil
}

// ProjectTree lists the project's files and folders.
// LightLook reports whether the user has the light look on. The window asks
// each time it comes to the front, as it hears nothing from the main one.
func (e *Editor) LightLook() bool { return bool(savedLook()) }

func (e *Editor) ProjectTree() (coding.Tree, error) {
	id, err := e.id()
	if err != nil {
		return coding.Tree{}, err
	}
	return coding.ListTree(id)
}

// SearchProject lists lines in the project's files that hold the text.
func (e *Editor) SearchProject(query string) (coding.SearchResults, error) {
	id, err := e.id()
	if err != nil {
		return coding.SearchResults{}, err
	}
	return coding.SearchProject(id, query)
}

// ReadProjectFile gives a file's text, or its picture, or says why it can't
// be shown.
func (e *Editor) ReadProjectFile(path string) (coding.FileView, error) {
	id, err := e.id()
	if err != nil {
		return coding.FileView{}, err
	}
	return coding.ReadFile(id, path)
}

// ProjectFileVersion is how a file is now, to see if it changed on disk.
func (e *Editor) ProjectFileVersion(path string) string {
	id, err := e.id()
	if err != nil {
		return ""
	}
	return coding.FileVersion(id, path)
}

// SaveProjectFile writes a file the user changed. When the file changed on
// disk since it was loaded, it writes nothing unless force is true.
func (e *Editor) SaveProjectFile(path, text, version string, force bool) (coding.Saved, error) {
	id, err := e.id()
	if err != nil {
		return coding.Saved{}, err
	}
	return coding.SaveFile(id, path, text, version, force)
}

// CreateProjectItem makes a new empty file, or a folder, and gives its path.
func (e *Editor) CreateProjectItem(path string, folder bool) (string, error) {
	id, err := e.id()
	if err != nil {
		return "", err
	}
	return coding.Create(id, path, folder)
}

// OpenLink opens a web link from a document in the user's web browser.
func (e *Editor) OpenLink(url string) {
	if e.ctx != nil && (strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")) {
		wr.BrowserOpenURL(e.ctx, url)
	}
}

// OpenProjectFile opens a file with the program the system uses for it: an
// .exe runs, a web page opens in the browser. The user asks for this by
// choosing Open in the file's menu, so it never happens by itself.
func (e *Editor) OpenProjectFile(path string) error {
	id, err := e.id()
	if err != nil {
		return err
	}
	where, err := coding.Locate(id, path)
	if err != nil {
		return err
	}
	return procutil.OpenPath(where)
}

// RevealProjectFile shows a file or folder in Explorer, Finder or the file
// manager.
func (e *Editor) RevealProjectFile(path string) error {
	id, err := e.id()
	if err != nil {
		return err
	}
	where, err := coding.Locate(id, path)
	if err != nil {
		return err
	}
	return procutil.RevealPath(where)
}

// SetUnsaved tells the window whether some file has changes that aren't
// saved, so closing it asks first.
func (e *Editor) SetUnsaved(unsaved bool) {
	e.mu.Lock()
	e.unsaved = unsaved
	e.mu.Unlock()
}

// CloseEditor closes the window, after the user chose what to do with
// changes that weren't saved.
func (e *Editor) CloseEditor() {
	e.mu.Lock()
	e.closing = true
	e.mu.Unlock()
	if e.ctx != nil {
		wr.Quit(e.ctx)
	}
}

// beforeClose keeps the window open while files have changes that aren't
// saved, and asks the page what to do with them.
func (e *Editor) beforeClose(ctx context.Context) bool {
	e.mu.Lock()
	keep := e.unsaved && !e.closing
	e.mu.Unlock()
	if keep {
		wr.EventsEmit(ctx, "close-requested")
	}
	return keep
}

// front brings the window forward when the editor is opened again for the
// same project.
func (e *Editor) front() {
	if e.ctx != nil {
		bringForward(e.ctx)
	}
}

// bringForward puts this program's window in front of the others.
func bringForward(ctx context.Context) {
	wr.WindowUnminimise(ctx)
	wr.WindowShow(ctx)
	// Windows lets only the program in front take the focus, so lift the
	// window over the others for a moment instead.
	wr.WindowSetAlwaysOnTop(ctx, true)
	wr.WindowSetAlwaysOnTop(ctx, false)
}

// runEditor runs the editor window for a project until the user closes it.
func runEditor(id string) {
	ed := &Editor{project: id}
	title := "Code editor — OpenClose"
	for _, f := range coding.List() {
		if f.ID == id {
			title = f.Name + " — OpenClose"
		}
	}
	light := savedLook()
	err := wails.Run(&options.App{
		Title:     title,
		Width:     1200,
		Height:    800,
		MinWidth:  640,
		MinHeight: 420,
		Frameless: runtime.GOOS == "windows", // like the main window
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: page(savedLook),
		},
		BackgroundColour: light.background(),
		OnStartup:        func(ctx context.Context) { ed.ctx = ctx },
		OnBeforeClose:    ed.beforeClose,
		// One window per project: opening it again brings it forward.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "io.github.jonathanjasperse.openclose.editor." + id,
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { ed.front() },
		},
		Bind:    []interface{}{ed},
		Windows: &windows.Options{Theme: light.windows()},
		Mac: &mac.Options{
			TitleBar:   mac.TitleBarHiddenInset(),
			Appearance: light.mac(),
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
