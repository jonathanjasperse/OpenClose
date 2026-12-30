package drive

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// index is a list of everything in the folder, for searching, recent files and
// storage. Files also change on the computer, so it is only trusted for a
// moment. Looking through a slow disk can take longer than a phone waits, so it
// happens on the side and those who ask meanwhile share one look.
type index struct {
	mu    sync.Mutex
	items []Item
	at    time.Time
	turn  int // goes up with every change, so a look that began before it isn't kept
	look  *look
}

type look struct {
	done  chan struct{}
	items []Item
	err   error
}

const (
	indexAge  = 20 * time.Second
	indexWait = 25 * time.Second // the phone gives up after 45
)

var errLooking = errors.New("Your computer is still looking through Drive. Try again in a moment.")

func (x *index) drop() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.turn++
	x.items, x.look = nil, nil
}

func (d *Drive) all() ([]Item, error) {
	x := &d.index
	x.mu.Lock()
	if x.items != nil && time.Since(x.at) < indexAge {
		defer x.mu.Unlock()
		return x.items, nil
	}
	l := x.look
	if l == nil {
		l = &look{done: make(chan struct{})}
		x.look = l
		turn := x.turn
		go func() {
			l.items, l.err = d.walk()
			x.mu.Lock()
			if x.turn == turn && l.err == nil {
				x.items, x.at = l.items, time.Now()
			}
			if x.look == l {
				x.look = nil
			}
			x.mu.Unlock()
			close(l.done)
		}()
	}
	x.mu.Unlock()
	select {
	case <-l.done:
		return l.items, l.err
	case <-time.After(indexWait):
		return nil, errLooking
	}
}

func (d *Drive) walk() ([]Item, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := []Item{}
	err = fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p != "." && e != nil && e.IsDir() {
				return fs.SkipDir // a folder this user can't open
			}
			return err
		}
		if p == "." {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return nil // deleted meanwhile
		}
		if !shown(e.Name(), info) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		out = append(out, item(p, info))
		return nil
	})
	return out, plain(err)
}

func (d *Drive) starred(list []Item) []Item {
	root, err := d.root()
	if err != nil {
		return list
	}
	defer root.Close()
	stars := readStars(root)
	for i := range list {
		list[i].Star = stars[list[i].Path]
	}
	return list
}

const mostFound = 200

// Found is what a search gave. More says there were too many to send.
type Found struct {
	Items []Item `json:"items"`
	More  bool   `json:"more"`
}

// Search finds items whose names have every word of the query. kind narrows it
// to one kind of file, and in to one folder.
func (d *Drive) Search(query, kind, in string) (Found, error) {
	all, err := d.all()
	if err != nil {
		return Found{}, err
	}
	words := strings.Fields(strings.ToLower(query))
	out := []Item{}
	for _, it := range all {
		if in != "" && !inside(it.Path, in) || kind != "" && !sameKind(it.Kind, kind) {
			continue
		}
		name := strings.ToLower(it.Name)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
			out = append(out, it)
		}
	}
	// Names that start with what was typed come first, then the newest.
	start := strings.Join(words, " ")
	rank := func(it Item) int {
		name := strings.ToLower(it.Name)
		switch {
		case start == "":
			return 0
		case name == start || strings.TrimSuffix(name, path.Ext(name)) == start:
			return 0
		case strings.HasPrefix(name, start):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Modified, a.Modified))
	})
	f := Found{Items: out}
	if len(out) > mostFound {
		f = Found{Items: slices.Clone(out[:mostFound]), More: true}
	}
	f.Items = d.starred(f.Items)
	return f, nil
}

// sameKind lets the phone offer a few filters for all the kinds there are.
func sameKind(kind, filter string) bool {
	if filter == "document" {
		return kind == "document" || kind == "text" || kind == "slides" || kind == "code"
	}
	return kind == filter
}

// Recent gives the files changed or added last.
func (d *Drive) Recent() ([]Item, error) {
	all, err := d.all()
	if err != nil {
		return nil, err
	}
	out := []Item{}
	for _, it := range all {
		if !it.Dir {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b Item) int { return cmp.Compare(b.Modified, a.Modified) })
	return d.starred(slices.Clone(out[:min(len(out), 100)])), nil
}

// Storage is how the room is used.
type Storage struct {
	Folder  string           `json:"folder"`
	Free    uint64           `json:"free"`  // on the disk
	Total   uint64           `json:"total"` // on the disk
	Used    int64            `json:"used"`  // by Drive, with its trash and earlier versions
	Files   int              `json:"files"`
	Kinds   map[string]int64 `json:"kinds"`
	Trash   int64            `json:"trash"`
	Earlier int64            `json:"earlier"`
	Largest []Item           `json:"largest"`
}

func (d *Drive) Storage() (Storage, error) {
	all, err := d.all()
	if err != nil {
		return Storage{}, err
	}
	s := Storage{Folder: d.Folder(), Kinds: map[string]int64{}}
	s.Free, s.Total = space(s.Folder)
	files := []Item{}
	for _, it := range all {
		if !it.Dir {
			files = append(files, it)
			s.Kinds[it.Kind] += it.Size
			s.Used += it.Size
		}
	}
	s.Files = len(files)
	slices.SortFunc(files, func(a, b Item) int { return cmp.Compare(b.Size, a.Size) })
	s.Largest = d.starred(slices.Clone(files[:min(len(files), 25)]))
	root, err := d.root()
	if err != nil {
		return Storage{}, err
	}
	defer root.Close()
	for _, dir := range []string{trashDir, versionsDir} {
		if _, err := root.Lstat(dir); err != nil {
			continue
		}
		n, _, _ := weigh(root, dir)
		if dir == trashDir {
			s.Trash = n
		} else {
			s.Earlier = n
		}
		s.Used += n
	}
	return s, nil
}

// Space is the quick part of Storage, for the menu.
func (d *Drive) Space() (free, total uint64) { return space(filepath.Clean(d.Folder())) }
