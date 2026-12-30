package drive

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Upload is one file on its way from the phone. A mobile connection drops, so
// it may arrive in pieces: each request says where it goes on from, and the
// part that arrived waits in the hidden folder.
type Upload struct {
	ID       string // chosen by the phone
	Folder   string
	Name     string
	Size     int64     // of the whole file, or -1 if the phone doesn't know
	At       int64     // where this piece starts
	Modified time.Time // on the phone
}

// Uploaded says how much has arrived, and what became of it when it is complete.
type Uploaded struct {
	At   int64 `json:"at"`
	Item *Item `json:"item,omitempty"`
}

type uploads struct {
	mu  sync.Mutex
	now map[string]*arriving
}

type arriving struct {
	stop func()
	done chan struct{}
}

// begin lets only one request write to an upload. After a dropped connection
// the old request may still be waiting for bytes that will never come, so the
// new one ends it.
func (u *uploads) begin(id string, stop func()) (func(), error) {
	for range 3 {
		u.mu.Lock()
		old := u.now[id]
		if old == nil {
			a := &arriving{stop, make(chan struct{})}
			if u.now == nil {
				u.now = map[string]*arriving{}
			}
			u.now[id] = a
			u.mu.Unlock()
			return func() {
				u.mu.Lock()
				delete(u.now, id)
				u.mu.Unlock()
				close(a.done)
			}, nil
		}
		u.mu.Unlock()
		old.stop()
		select {
		case <-old.done:
		case <-time.After(5 * time.Second):
		}
	}
	return nil, errors.New("This file is still arriving. Try again in a moment.")
}

func partFile(id string) string { return filepath.Join(uploadsDir, id+".part") }

var errStopped = errors.New("The connection stopped before the whole file arrived.")

// Arrived says how much of an upload is here already.
func (d *Drive) Arrived(id string) (Uploaded, error) {
	root, err := d.root()
	if err != nil {
		return Uploaded{}, err
	}
	defer root.Close()
	if !validID.MatchString(id) {
		return Uploaded{}, errGone
	}
	if info, err := root.Lstat(partFile(id)); err == nil {
		return Uploaded{At: info.Size()}, nil
	}
	return Uploaded{}, nil
}

// Receive adds what body holds to an upload and finishes it when everything is
// here. stop must make body's next read fail.
func (d *Drive) Receive(u Upload, body io.Reader, stop func()) (Uploaded, error) {
	if !validID.MatchString(u.ID) || u.At < 0 {
		return Uploaded{}, errGone
	}
	root, err := d.root()
	if err != nil {
		return Uploaded{}, err
	}
	defer root.Close()
	if _, err := place(root, u.Folder); err != nil {
		return Uploaded{}, err
	}
	if free, total := d.Space(); total > 0 && u.Size > 0 && uint64(u.Size-min(u.At, u.Size)) > free {
		return Uploaded{}, errors.New("There isn't enough room on your computer for this file. Free some space and try again.")
	}
	end, err := d.uploads.begin(u.ID, stop)
	if err != nil {
		return Uploaded{}, err
	}
	defer end()
	if err := hide(root); err != nil {
		return Uploaded{}, plain(err)
	}
	part := partFile(u.ID)
	f, err := root.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return Uploaded{}, plain(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Uploaded{}, plain(err)
	}
	if u.At > info.Size() {
		return Uploaded{At: info.Size()}, nil // the phone goes back to there
	}
	if err := errors.Join(f.Truncate(u.At), second(f.Seek(u.At, io.SeekStart))); err != nil {
		return Uploaded{}, plain(err)
	}
	n, err := io.Copy(f, body)
	at := u.At + n
	if u.Size >= 0 && at < u.Size && err == nil {
		err = errStopped
	}
	if err != nil {
		// Writing failed (a full disk) or reading did (the connection).
		if e := plain(err); e != err {
			return Uploaded{At: at}, e
		}
		return Uploaded{At: at}, errStopped
	}
	// The phone deletes nothing, but the user may once this says it is here.
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return Uploaded{At: at}, plain(err)
	}
	var it Item
	err = d.change(func(root *os.Root) error {
		dir, err := place(root, u.Folder)
		if err != nil {
			return err
		}
		if err := root.MkdirAll(dir, 0o755); err != nil { // moved away meanwhile
			return err
		}
		name, err := spare(root, dir, tidyName(u.Name), false)
		if err != nil {
			return err
		}
		if y := u.Modified.Year(); y >= 1980 && u.Modified.Before(time.Now().Add(24*time.Hour)) {
			_ = root.Chtimes(part, u.Modified, u.Modified)
		}
		if err := root.Rename(part, filepath.Join(dir, name)); err != nil {
			return err
		}
		it, err = one(root, path.Join(u.Folder, name))
		return err
	})
	if err != nil {
		return Uploaded{At: at}, err
	}
	return Uploaded{At: at, Item: &it}, nil
}

func second[T any](_ T, err error) error { return err }

// Cancel forgets an upload the user stopped.
func (d *Drive) Cancel(id string) error {
	if !validID.MatchString(id) {
		return errGone
	}
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	end, err := d.uploads.begin(id, func() {})
	if err != nil {
		return err
	}
	defer end()
	if err := root.Remove(partFile(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return plain(err)
	}
	return nil
}

// Tidy deletes uploads that were given up on. They are pieces of files that are
// still on the phone.
func (d *Drive) Tidy() {
	root, err := d.root()
	if err != nil {
		return
	}
	defer root.Close()
	entries, _ := fs.ReadDir(root.FS(), filepath.ToSlash(uploadsDir))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > 7*24*time.Hour {
			_ = root.Remove(filepath.Join(uploadsDir, e.Name()))
		}
	}
}

// Zip writes items, with everything in their folders, as one zip file.
func (d *Drive) Zip(w io.Writer, list []string) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	z := zip.NewWriter(w)
	for _, p := range list {
		if _, err := place(root, p); err != nil || p == "" {
			return errPath
		}
		err := fs.WalkDir(root.FS(), p, func(at string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if !shown(e.Name(), info) {
				if e.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			h, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			h.Name = strings.TrimPrefix(strings.TrimPrefix(at, parent(p)), "/")
			if e.IsDir() {
				h.Name += "/"
				_, err = z.CreateHeader(h)
				return err
			}
			switch Kind(e.Name()) { // these are packed already
			case "image", "video", "audio", "archive", "pdf", "app":
				h.Method = zip.Store
			default:
				h.Method = zip.Deflate
			}
			out, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			in, err := root.Open(filepath.FromSlash(at))
			if err != nil {
				return err
			}
			defer in.Close()
			_, err = io.Copy(out, in)
			return err
		})
		if err != nil {
			return plain(err)
		}
	}
	return z.Close()
}
