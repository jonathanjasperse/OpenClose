package main

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/download"
	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/update"
)

// updateID is the download of an update among the other downloads.
const updateID = "update"

// updates is what the app knows of newer versions of itself.
type updates struct {
	mu    sync.Mutex
	found *update.Release // newer than this one
	asked time.Time       // when GitHub last answered
}

// UpdateInfo is a newer version for the interface to tell the user about.
type UpdateInfo struct {
	Version string `json:"version"` // empty if there is none
	Size    int64  `json:"size"`
	Page    string `json:"page"`  // says what is new
	State   string `json:"state"` // available, downloading or ready
}

func updatesDir() string { return filepath.Join(paths.DataDir(), "updates") }

// watchUpdates looks for a newer version soon after the start and once a day
// from then on, unless the user switched that off.
func (a *App) watchUpdates() {
	update.Tidy(updatesDir(), Version)
	for wait := 15 * time.Second; ; wait = time.Hour {
		time.Sleep(wait)
		a.updates.mu.Lock()
		// Without the monotonic clock, which stands still while a PC sleeps.
		due := time.Now().Round(0).Sub(a.updates.asked.Round(0)) >= 24*time.Hour
		a.updates.mu.Unlock()
		if due && !a.store.Settings().NoUpdateCheck {
			_, _ = a.CheckForUpdate() // tried again in an hour
		}
	}
}

// Update returns the newer version found so far.
func (a *App) Update() UpdateInfo {
	a.updates.mu.Lock()
	r := a.updates.found
	a.updates.mu.Unlock()
	if r == nil {
		return UpdateInfo{}
	}
	u := UpdateInfo{Version: r.Version, Size: r.Size, Page: r.Page(), State: "available"}
	if a.downloads.Active(updateID) {
		u.State = "downloading"
	} else if r.Downloaded(updatesDir()) {
		u.State = "ready"
	}
	return u
}

// CheckForUpdate asks GitHub now.
func (a *App) CheckForUpdate() (UpdateInfo, error) {
	if a.downloads.Active(updateID) {
		return a.Update(), nil
	}
	r, err := update.Latest(context.Background(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return a.Update(), err
	}
	if r != nil && !update.Newer(r.Version, Version) {
		r = nil
	}
	a.updates.mu.Lock()
	a.updates.found, a.updates.asked = r, time.Now()
	a.updates.mu.Unlock()
	u := a.Update()
	a.emit("update", u)
	return u, nil
}

// DownloadUpdate gets the installer of the newer version. Its progress is
// reported like that of any download.
func (a *App) DownloadUpdate() error {
	a.updates.mu.Lock()
	r := a.updates.found
	a.updates.mu.Unlock()
	if r == nil {
		return errors.New("There is no newer version.")
	}
	if err := enoughDisk(r.Size); err != nil {
		return err
	}
	err := a.downloads.Start(updateID, []download.Item{{URL: r.URL(), Dest: r.Path(updatesDir()), Size: r.Size, SHA256: r.SHA256}},
		func(error) { a.emit("update", a.Update()) })
	if err == nil {
		a.emit("update", a.Update())
	}
	return err
}

// InstallUpdate starts the installer and closes OpenClose, whose files it is
// about to replace. Only the user's click leads here.
func (a *App) InstallUpdate() error {
	a.updates.mu.Lock()
	r := a.updates.found
	a.updates.mu.Unlock()
	if r == nil {
		return errors.New("There is no newer version.")
	}
	if err := r.Check(updatesDir()); err != nil {
		a.emit("update", a.Update())
		return err
	}
	if err := procutil.OpenPath(r.Path(updatesDir())); err != nil {
		return errors.New("The installer couldn't be opened. You can get it from OpenClose's page on GitHub instead.")
	}
	go func() {
		time.Sleep(500 * time.Millisecond) // so the page gets its answer
		wr.Quit(a.ctx)
	}()
	return nil
}
