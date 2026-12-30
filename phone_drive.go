package main

// Drive on the paired phone: the files in the folder the user picked, over the
// same private connection as everything else. internal/drive does the work and
// keeps the phone inside that folder.

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/docs"
	"openclose/internal/drive"
	"openclose/internal/procutil"
)

// ---------------------------------------------------------------- settings on the computer

// DriveStatus is what Settings shows about the Drive folder.
type DriveStatus struct {
	Folder string `json:"folder"`
	Free   uint64 `json:"free"`
	Total  uint64 `json:"total"`
	// Missing says the folder can't be opened now, such as when its disk isn't
	// connected.
	Missing bool `json:"missing"`
}

func (a *App) DriveStatus() DriveStatus {
	s := DriveStatus{Folder: a.drive.Folder()}
	if s.Folder != "" {
		s.Free, s.Total = a.drive.Space()
		_, err := a.drive.List("")
		s.Missing = err != nil
	}
	return s
}

// ChooseDriveFolder lets the user pick where Drive keeps its files. Closing the
// dialog changes nothing.
func (a *App) ChooseDriveFolder() (DriveStatus, error) {
	dir, err := wr.OpenDirectoryDialog(a.ctx, wr.OpenDialogOptions{Title: "Choose a folder for Drive", CanCreateDirectories: true})
	if err != nil || dir == "" {
		return a.DriveStatus(), err
	}
	err = a.drive.SetFolder(dir)
	a.driveChanged("")
	return a.DriveStatus(), err
}

// ForgetDriveFolder turns Drive off. The folder and its files stay.
func (a *App) ForgetDriveFolder() (DriveStatus, error) {
	err := a.drive.Forget()
	a.driveChanged("")
	return a.DriveStatus(), err
}

func (a *App) OpenDriveFolder() error {
	if a.drive.Folder() == "" {
		return drive.ErrNoFolder
	}
	return procutil.OpenPath(a.drive.Folder())
}

// ---------------------------------------------------------------- the phone

// driveChanged tells the phone to look again. problem is what went wrong in
// work it stopped waiting for.
func (a *App) driveChanged(problem string) {
	a.events.Publish(chat.Event{Type: "drive", Text: problem})
}

type driveRequest struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
	To    string   `json:"to"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`
	Query string   `json:"query"`
	ID    string   `json:"id"`
	IDs   []string `json:"ids"`
	All   bool     `json:"all"`
	On    bool     `json:"on"`
	Sheet string   `json:"sheet"`
	From  int      `json:"from"`
}

// driveWait is how long the phone is kept waiting for work on many files. It
// gives up on an answer after 45 seconds, so longer work goes on without it.
const driveWait = 25 * time.Second

// longDrive answers when the work is done, or says that it goes on.
func (a *App) longDrive(work func() error) (any, error) {
	done := make(chan error, 1)
	go func() { done <- work() }()
	select {
	case err := <-done:
		return map[string]bool{"later": false}, err
	case <-time.After(driveWait):
		go func() {
			problem := ""
			if err := <-done; err != nil {
				problem = err.Error()
			}
			a.driveChanged(problem)
		}()
		return map[string]bool{"later": true}, nil
	}
}

func (a *App) driveRoutes(mux *http.ServeMux) {
	route := func(name string, fn func(driveRequest) (any, error)) {
		mux.HandleFunc("POST /drive/"+name, endpoint(fn))
	}
	route("status", func(driveRequest) (any, error) { return a.DriveStatus(), nil })
	route("choose", func(q driveRequest) (any, error) {
		// The same folders the phone may browse to pick a project.
		if err := coding.Choosable(q.Path); err != nil {
			return nil, err
		}
		err := a.drive.SetFolder(q.Path)
		return a.DriveStatus(), err
	})
	route("list", func(q driveRequest) (any, error) { return a.drive.List(q.Path) })
	route("find", func(q driveRequest) (any, error) { return a.drive.Find(q.Paths) })
	route("search", func(q driveRequest) (any, error) { return a.drive.Search(q.Query, q.Kind, q.Path) })
	route("recent", func(driveRequest) (any, error) { return a.drive.Recent() })
	route("starred", func(driveRequest) (any, error) { return a.drive.Starred() })
	route("storage", func(driveRequest) (any, error) { return a.drive.Storage() })
	route("details", func(q driveRequest) (any, error) { return a.drive.Details(q.Path) })
	route("folder", func(q driveRequest) (any, error) { return a.drive.NewFolder(q.Path, q.Name) })
	route("new", func(q driveRequest) (any, error) { return a.drive.NewFile(q.Path, q.Name, q.Kind) })
	route("rename", func(q driveRequest) (any, error) { return a.drive.Rename(q.Path, q.Name) })
	route("star", func(q driveRequest) (any, error) { return true, a.drive.Star(q.Paths, q.On) })
	route("move", func(q driveRequest) (any, error) {
		return a.longDrive(func() error { return a.drive.Move(q.Paths, q.To) })
	})
	route("copy", func(q driveRequest) (any, error) {
		return a.longDrive(func() error { return a.drive.Copy(q.Paths, q.To) })
	})
	route("trash", func(q driveRequest) (any, error) {
		return a.longDrive(func() error { return a.drive.Trash(q.Paths) })
	})
	route("trashed", func(driveRequest) (any, error) { return a.drive.Trashed() })
	route("restore", func(q driveRequest) (any, error) {
		return a.longDrive(func() error { return a.drive.Restore(q.IDs) })
	})
	route("erase", func(q driveRequest) (any, error) {
		return a.longDrive(func() error { return a.drive.Erase(q.IDs, q.All) })
	})
	route("page", func(q driveRequest) (any, error) { return a.drive.Page(q.Path, q.Sheet, q.From) })
	route("convert", func(q driveRequest) (any, error) { return a.drive.Convert(q.Path) })
	route("revert", func(q driveRequest) (any, error) { return a.drive.Revert(q.Path, q.ID) })
	route("arrived", func(q driveRequest) (any, error) { return a.drive.Arrived(q.ID) })
	route("cancel", func(q driveRequest) (any, error) { return true, a.drive.Cancel(q.ID) })
	mux.HandleFunc("POST /drive/save", a.driveSave)
	mux.HandleFunc("POST /drive/upload", a.driveUpload)
	mux.HandleFunc("GET /drive/file", a.driveFile)
	mux.HandleFunc("GET /drive/small", a.driveSmall)
	mux.HandleFunc("GET /drive/picture", a.drivePicture)
	mux.HandleFunc("GET /drive/zip", a.driveZip)
}

// driveSave takes larger requests than the other routes, for long documents.
func (a *App) driveSave(w http.ResponseWriter, r *http.Request) {
	var q drive.Save
	if err := readJSON(w, r, 24<<20, &q); err != nil {
		http.Error(w, "This document is too long to save from a phone.", http.StatusBadRequest)
		return
	}
	v, err := a.drive.Save(q)
	phoneJSON(w, v, err)
}

// patience is how long a transfer may stand still. The server's own limit is for
// a whole request, which a large file on a slow connection would pass.
const patience = 40 * time.Second

type steady struct {
	body io.Reader
	conn *http.ResponseController
}

func (s steady) Read(p []byte) (int, error) {
	_ = s.conn.SetReadDeadline(time.Now().Add(patience))
	return s.body.Read(p)
}

type steadyWriter struct {
	http.ResponseWriter
	conn *http.ResponseController
}

func (s steadyWriter) Write(p []byte) (int, error) {
	_ = s.conn.SetWriteDeadline(time.Now().Add(patience))
	return s.ResponseWriter.Write(p)
}

func (a *App) driveUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	size, err := strconv.ParseInt(q.Get("size"), 10, 64)
	at, err2 := strconv.ParseInt(q.Get("at"), 10, 64)
	modified, err3 := strconv.ParseInt(q.Get("modified"), 10, 64)
	if errors.Join(err, err2, err3) != nil || size < -1 {
		http.Error(w, "This upload couldn't be read. Update OpenClose on your phone.", http.StatusBadRequest)
		return
	}
	conn := http.NewResponseController(w)
	got, err := a.drive.Receive(drive.Upload{
		ID: q.Get("id"), Folder: q.Get("path"), Name: q.Get("name"), Size: size, At: at, Modified: time.UnixMilli(modified),
	}, steady{r.Body, conn}, func() { _ = conn.SetReadDeadline(time.Now()) })
	phoneJSON(w, got, err)
}

func (a *App) driveFile(w http.ResponseWriter, r *http.Request) {
	f, info, err := a.drive.Read(r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", drive.Type(info.Name()))
	// ServeContent answers requests for a part of the file, which is how a
	// video is moved through and a download goes on after a dropped connection.
	http.ServeContent(steadyWriter{w, http.NewResponseController(w)}, r, "", info.ModTime(), f)
}

func (a *App) driveSmall(w http.ResponseWriter, r *http.Request) {
	file, err := a.drive.Small(r.URL.Query().Get("path"), 400)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = io.Copy(w, f)
}

// drivePicture gives a picture that is in a Word document.
func (a *App) drivePicture(w http.ResponseWriter, r *http.Request) {
	b, err := a.drive.Picture(r.URL.Query().Get("path"), r.URL.Query().Get("part"))
	if err == nil {
		b, err = docs.Smaller(b, 1600)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(b)
}

func (a *App) driveZip(w http.ResponseWriter, r *http.Request) {
	list := r.URL.Query()["path"]
	if found, err := a.drive.Find(list); err != nil || len(found) == 0 || len(found) != len(list) {
		http.Error(w, "Some of these items aren't there anymore. Go back and try again.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "Drive.zip"}))
	if err := a.drive.Zip(steadyWriter{w, http.NewResponseController(w)}, list); err != nil {
		// It has begun, so the only way to say it failed is to break it off.
		panic(http.ErrAbortHandler)
	}
}
