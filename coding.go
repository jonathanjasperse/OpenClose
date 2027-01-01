package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"

	"openclose/internal/coding"
	"openclose/internal/procutil"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

var projectDialog = wr.OpenDialogOptions{Title: "Choose a project folder", CanCreateDirectories: true}

// AddProject asks for a project folder. The AI works in it directly; an
// empty folder is where it builds something new.
func (a *App) AddProject() (*coding.Folder, error) {
	path, err := wr.OpenDirectoryDialog(a.ctx, projectDialog)
	if err != nil || path == "" {
		return nil, err
	}
	return a.linkProject(path)
}

// linkProject adds a folder the user picked in the folder picker.
func (a *App) linkProject(path string) (*coding.Folder, error) {
	f, err := coding.Link(path)
	if err != nil {
		return nil, err
	}
	a.emit("projects", nil)
	return &f, nil
}

func (a *App) Projects() []coding.Folder { return coding.List() }

// RemoveProject forgets a project folder. The folder and its files stay where
// they are; only OpenClose's link to it and its undo history are removed.
func (a *App) RemoveProject(id string) error {
	defer a.emit("projects", nil)
	a.chats.StopProjectApps(id)
	a.endPhoneRuns("", id)
	return coding.Forget(id)
}

// OpenEditor opens the code editor window for a project, or brings it
// forward if it is open already. It is a second copy of the app (see
// editor.go). It isn't tied to this window, so closing OpenClose never throws
// away changes the user hasn't saved in the editor.
func (a *App) OpenEditor(id string) error {
	if _, err := coding.Directory(id); err != nil {
		return err
	}
	failed := errors.New("The code editor couldn't open. Close OpenClose, open it again and try once more.")
	exe, err := os.Executable()
	if err != nil {
		return failed
	}
	// Not procutil.Prepare: on Windows it would start the window hidden.
	cmd := exec.Command(exe, editorFlag, id)
	cmd.Env = a.windowEnv()
	if err := cmd.Start(); err != nil {
		return failed
	}
	go cmd.Wait()
	return nil
}

// editorEnv is the editor's environment. While developing with wails dev,
// each copy of the app serves the page on a port of its own, so the editor
// is given a free one.
func editorEnv() []string {
	env := os.Environ()
	if os.Getenv("devserver") == "" {
		return env
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return env
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return append(env, "devserver=localhost:"+strconv.Itoa(port))
}

func (a *App) OpenProject(id string) error {
	dir, err := coding.Directory(id)
	if err != nil {
		return err
	}
	return procutil.OpenPath(dir)
}

func (a *App) ResolveAction(id string, allow bool) bool { return a.chats.ResolveAction(id, allow) }

// ChangeHistory lists the replies whose file changes can be undone or redone,
// newest first, with their chats' titles.
func (a *App) ChangeHistory() []coding.Entry {
	entries := coding.History()
	titles := map[string]string{}
	for _, c := range a.store.ListChats() {
		titles[c.ID] = c.Title
	}
	for i := range entries {
		entries[i].Title = titles[entries[i].Chat]
		if entries[i].Chat == coding.PhoneChat {
			entries[i].Title = "Changed by you on the phone"
		}
	}
	return entries
}

// UndoChanges undoes a reply's file changes, or redoes them. When other
// replies changed the same files it does nothing until all is true, and says
// how many more there are.
func (a *App) UndoChanges(id string, redo, all bool) (coding.Outcome, error) {
	defer a.emit("projects", nil) // another window may list the same changes
	return coding.Undo(id, redo, all)
}
