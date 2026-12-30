// Package drive is the user's own cloud drive: one folder on this computer,
// picked by the user, that the paired phone can browse, add to and edit from
// anywhere. Everything goes through os.Root, so nothing outside the folder can
// be reached, not even through a link inside it.
//
// The folder is the user's and holds plain files. The one thing Drive adds is a
// hidden .openclose folder with what makes changes safe to undo: the trash, the
// versions that edits replaced, and uploads that haven't finished. It is there
// and not in the app's data folder so that moving a large file to the trash is
// instant and never copies it to another disk.
package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"openclose/internal/paths"
	"openclose/internal/store"
)

const own = ".openclose"

// Paths inside the hidden folder, as os.Root wants them.
var (
	trashDir    = filepath.Join(own, "trash")
	versionsDir = filepath.Join(own, "versions")
	uploadsDir  = filepath.Join(own, "uploads")
	starsFile   = filepath.Join(own, "starred.json")
)

var (
	ErrNoFolder = errors.New("Choose a folder for Drive first.")
	errPath     = errors.New("This item can't be opened from the phone.")
	errGone     = errors.New("This item isn't there anymore. It may have been moved or deleted on the computer.")
)

// Item is a file or folder. Its path starts at the Drive folder and uses
// forward slashes on every system.
type Item struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Dir      bool   `json:"dir,omitempty"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // in milliseconds, as JavaScript counts
	Star     bool   `json:"star,omitempty"`
}

type Drive struct {
	mu      sync.Mutex // held while something changes, so two changes never mix
	cfg     sync.RWMutex
	folder  string
	index   index
	uploads uploads
	thumbs  chan struct{} // how many pictures are being made smaller at once
}

type config struct {
	Folder string `json:"folder"`
}

func configFile() string { return filepath.Join(paths.FilesDir(), "drive.json") }

// Open finds the folder the user picked before, if any.
func Open() *Drive {
	d := &Drive{thumbs: make(chan struct{}, 3)}
	var c config
	if b, err := os.ReadFile(configFile()); err == nil && json.Unmarshal(b, &c) == nil && filepath.IsAbs(c.Folder) {
		d.folder = filepath.Clean(c.Folder)
	}
	return d
}

// Folder is where Drive keeps its files, or nothing if none was picked.
func (d *Drive) Folder() string {
	d.cfg.RLock()
	defer d.cfg.RUnlock()
	return d.folder
}

// SetFolder makes dir the Drive folder. Nothing in it is changed.
func (d *Drive) SetFolder(dir string) error {
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
		return errors.New("Choose a folder you can open.")
	}
	home, _ := os.UserHomeDir()
	if filepath.Dir(dir) == dir || (home != "" && paths.Within(home, dir)) {
		return errors.New("Choose a folder for your files, not a whole disk or your home folder.")
	}
	// The phone must never reach chats, settings or its own pairing this way.
	for _, o := range []string{paths.DataDir(), paths.ResourcesDir(), paths.RunsDir()} {
		if paths.Within(dir, o) || paths.Within(o, dir) {
			return errors.New("This folder holds OpenClose's own files. Choose another one for Drive.")
		}
	}
	return d.save(dir)
}

// Forget stops using the folder. The folder and everything in it stay.
func (d *Drive) Forget() error { return d.save("") }

func (d *Drive) save(dir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cfg.Lock()
	defer d.cfg.Unlock()
	var err error
	if dir == "" {
		if err = os.Remove(configFile()); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	} else {
		err = writeJSON(configFile(), config{dir})
	}
	if err != nil {
		return errors.New("Couldn't remember this choice. Check your computer's free space and try again.")
	}
	d.folder = dir
	d.index.drop()
	return nil
}

func writeJSON(file string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}

func (d *Drive) root() (*os.Root, error) {
	dir := d.Folder()
	if dir == "" {
		return nil, ErrNoFolder
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("Your computer can't open the Drive folder %s. Connect the disk it is on, or choose another folder.", dir)
	}
	return root, nil
}

// place turns a path from the phone into one for os.Root, which does the
// confining. This keeps the hidden folder out of reach as well, however it is
// written: Windows also knows it by a short name such as OPENCL~1.
func place(root *os.Root, p string) (string, error) {
	if p == "" {
		return ".", nil
	}
	if !fs.ValidPath(p) || strings.ContainsAny(p, "\\\x00") || runtime.GOOS == "windows" && strings.ContainsAny(p, `:*?"<>|`) {
		return "", errPath
	}
	local := filepath.FromSlash(p)
	first, _, _ := strings.Cut(p, "/")
	if !filepath.IsLocal(local) || strings.EqualFold(strings.TrimRight(first, ". "), own) {
		return "", errPath
	}
	if strings.Contains(first, "~") {
		a, err := root.Stat(first)
		b, err2 := root.Stat(own)
		if err == nil && err2 == nil && os.SameFile(a, b) {
			return "", errPath
		}
	}
	return local, nil
}

// checkName says whether a new file or folder may have this name. The rules are
// those of Windows everywhere, so a Drive folder can be moved between systems.
func checkName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("Type a name.")
	case strings.ContainsAny(name, `\/:*?"<>|`) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }):
		return errors.New(`Names can't contain \ / : * ? " < > or |.`)
	case name != tidyName(name):
		return errors.New("Choose a different name. This one is too long, ends in a dot or a space, or is used by Windows itself.")
	}
	return nil
}

// tidyName makes a name from another device fit for a file here.
func tidyName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == utf8.RuneError || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimLeft(name, " "), ". ")
	ext := path.Ext(name)
	if len(ext) > 20 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	// 255 is the most a name can take, and copies get a number added.
	for len(stem)+len(ext) > 200 {
		_, n := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-n]
	}
	name = strings.TrimRight(stem, " ") + ext
	if name == "" || strings.EqualFold(name, own) {
		return "Untitled"
	}
	if !filepath.IsLocal(name) || reserved(stem) {
		return "_" + name
	}
	return name
}

// reserved names are devices on Windows, with or without an ending.
func reserved(stem string) bool {
	stem, _, _ = strings.Cut(strings.ToUpper(stem), ".")
	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(stem) == 4 && (stem[:3] == "COM" || stem[:3] == "LPT") && stem[3] >= '0' && stem[3] <= '9'
}

// hidden files are the system's own and only clutter a phone.
func hidden(name string) bool {
	switch strings.ToLower(name) {
	case own, "desktop.ini", "thumbs.db", ".ds_store", "$recycle.bin", "system volume information":
		return true
	}
	return strings.HasPrefix(name, "~$") || strings.HasPrefix(name, "._")
}

func item(p string, info fs.FileInfo) Item {
	it := Item{Name: path.Base(p), Path: p, Dir: info.IsDir(), Modified: info.ModTime().UnixMilli()}
	if it.Dir {
		it.Kind = "folder"
	} else {
		it.Kind, it.Size = Kind(it.Name), info.Size()
	}
	return it
}

// shown leaves out links and special files, which could lead anywhere.
func shown(name string, info fs.FileInfo) bool {
	return !hidden(name) && (info.IsDir() || info.Mode().IsRegular())
}

// List gives what is in a folder.
func (d *Drive) List(p string) ([]Item, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	local, err := place(root, p)
	if err != nil {
		return nil, err
	}
	dir, err := root.Open(local)
	if err != nil {
		return nil, plain(err)
	}
	defer dir.Close()
	infos, err := dir.Readdir(-1)
	if err != nil && len(infos) == 0 {
		return nil, plain(err)
	}
	stars := readStars(root)
	out := []Item{}
	for _, info := range infos {
		if !shown(info.Name(), info) {
			continue
		}
		it := item(path.Join(p, info.Name()), info)
		it.Star = stars[it.Path]
		out = append(out, it)
	}
	return out, nil
}

// Find gives the items at these paths. Those that are gone are left out.
func (d *Drive) Find(list []string) ([]Item, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return find(root, list), nil
}

func find(root *os.Root, list []string) []Item {
	stars := readStars(root)
	out := []Item{}
	for _, p := range list {
		local, err := place(root, p)
		if err != nil || p == "" {
			continue
		}
		if info, err := root.Lstat(local); err == nil && shown(info.Name(), info) {
			it := item(p, info)
			it.Star = stars[p]
			out = append(out, it)
		}
	}
	return out
}

// Read opens a file for the phone to download or show. The caller closes it.
func (d *Drive) Read(p string) (*os.File, fs.FileInfo, error) {
	root, err := d.root()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return read(root, p)
}

func read(root *os.Root, p string) (*os.File, fs.FileInfo, error) {
	local, err := place(root, p)
	if err != nil {
		return nil, nil, err
	}
	f, err := root.Open(local)
	if err != nil {
		return nil, nil, plain(err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, errGone
	}
	return f, info, nil
}

// change opens the folder for one change at a time.
func (d *Drive) change(fn func(root *os.Root) error) error {
	root, err := d.root()
	if err != nil {
		return err
	}
	defer root.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := hide(root); err != nil {
		return plain(err)
	}
	err = fn(root)
	d.index.drop()
	return plain(err)
}

// hide makes the hidden folder.
func hide(root *os.Root) error {
	for _, dir := range []string{own, trashDir, versionsDir, uploadsDir} {
		if err := root.Mkdir(dir, 0o700); err == nil && dir == own {
			setHidden(filepath.Join(root.Name(), own))
		} else if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// spare gives a name in dir that isn't taken: photo.jpg, photo (1).jpg and so on.
func spare(root *os.Root, dir, name string, isDir bool) (string, error) {
	ext := filepath.Ext(name)
	if isDir || ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 10000; i++ {
		try := name
		if i > 0 {
			try = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if _, err := root.Lstat(filepath.Join(dir, try)); errors.Is(err, fs.ErrNotExist) {
			return try, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("There are too many items with this name here.")
}

func one(root *os.Root, p string) (Item, error) {
	if found := find(root, []string{p}); len(found) == 1 {
		return found[0], nil
	}
	return Item{}, errGone
}

// NewFolder makes a folder in another one.
func (d *Drive) NewFolder(in, name string) (it Item, err error) {
	if err := checkName(name); err != nil {
		return it, err
	}
	err = d.change(func(root *os.Root) error {
		dir, err := place(root, in)
		if err != nil {
			return err
		}
		if err := root.Mkdir(filepath.Join(dir, name), 0o755); errors.Is(err, fs.ErrExist) {
			return errors.New("There is already something with this name here.")
		} else if err != nil {
			return err
		}
		it, err = one(root, path.Join(in, name))
		return err
	})
	return it, err
}

// Rename gives a file or folder another name.
func (d *Drive) Rename(p, name string) (it Item, err error) {
	if err := checkName(name); err != nil {
		return it, err
	}
	err = d.change(func(root *os.Root) error {
		from, err := place(root, p)
		if err != nil || p == "" {
			return errors.Join(err, errPath)
		}
		to := path.Join(path.Dir(p), name)
		if p != to {
			// Only the case of a letter may change, and then it finds itself.
			a, err := root.Lstat(from)
			if err != nil {
				return err
			}
			if !shown(a.Name(), a) {
				return errPath
			}
			if b, err := root.Lstat(filepath.FromSlash(to)); err == nil && !os.SameFile(a, b) {
				return errors.New("There is already something with this name here.")
			}
			if err := relocate(root, p, to); err != nil {
				return err
			}
		}
		it, err = one(root, to)
		return err
	})
	return it, err
}

// relocate moves an item together with its star and earlier versions.
func relocate(root *os.Root, from, to string) error {
	if err := root.Rename(filepath.FromSlash(from), filepath.FromSlash(to)); err != nil {
		return err
	}
	moveVersions(root, filepath.Join(versionsDir, filepath.FromSlash(from)), filepath.Join(versionsDir, filepath.FromSlash(to)))
	changeStars(root, func(stars map[string]bool) {
		for p := range stars {
			if p == from || strings.HasPrefix(p, from+"/") {
				delete(stars, p)
				stars[to+strings.TrimPrefix(p, from)] = true
			}
		}
	})
	return nil
}

// inside reports whether p is dir or in it, whatever the case of its letters.
func inside(p, dir string) bool {
	p, dir = strings.ToLower(p), strings.ToLower(dir)
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

// Move puts items in another folder. A name that is taken there gets a number,
// so nothing is ever replaced.
func (d *Drive) Move(list []string, to string) error {
	return d.change(func(root *os.Root) error {
		dir, err := folder(root, to)
		if err != nil {
			return err
		}
		for _, p := range list {
			from, err := place(root, p)
			if err != nil || p == "" {
				return errors.Join(err, errPath)
			}
			if inside(to, p) {
				return errors.New("A folder can't be moved into itself.")
			}
			if parent(p) == to {
				continue
			}
			info, err := root.Lstat(from)
			if err != nil {
				return err
			}
			if !shown(info.Name(), info) {
				return errPath
			}
			name, err := spare(root, dir, path.Base(p), info.IsDir())
			if err != nil {
				return err
			}
			if err := relocate(root, p, path.Join(to, name)); err != nil {
				return err
			}
		}
		return nil
	})
}

func parent(p string) string {
	if dir := path.Dir(p); dir != "." {
		return dir
	}
	return ""
}

func folder(root *os.Root, p string) (string, error) {
	local, err := place(root, p)
	if err != nil {
		return "", err
	}
	if info, err := root.Stat(local); err != nil || !info.IsDir() {
		return "", errors.New("This folder isn't there anymore. Choose another one.")
	}
	return local, nil
}

// Copy puts copies of items in a folder, which may be the one they are in.
func (d *Drive) Copy(list []string, to string) error {
	return d.change(func(root *os.Root) error {
		dir, err := folder(root, to)
		if err != nil {
			return err
		}
		for _, p := range list {
			from, err := place(root, p)
			if err != nil || p == "" {
				return errors.Join(err, errPath)
			}
			info, err := root.Lstat(from)
			if err != nil {
				return err
			}
			if !shown(info.Name(), info) {
				return errPath
			}
			if info.IsDir() && inside(to, p) {
				return errors.New("A folder can't be copied into itself.")
			}
			name, err := spare(root, dir, path.Base(p), info.IsDir())
			if err != nil {
				return err
			}
			target := filepath.Join(dir, name)
			if err := copyAll(root, from, target, info); err != nil {
				_ = root.RemoveAll(target) // half a copy helps nobody
				return err
			}
		}
		return nil
	})
}

func copyAll(root *os.Root, from, to string, info fs.FileInfo) error {
	if !info.IsDir() {
		return copyFile(root, from, to, info.ModTime())
	}
	if err := root.Mkdir(to, 0o755); err != nil {
		return err
	}
	dir, err := root.Open(from)
	if err != nil {
		return err
	}
	infos, err := dir.Readdir(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, in := range infos {
		if !in.IsDir() && !in.Mode().IsRegular() {
			continue
		}
		if err := copyAll(root, filepath.Join(from, in.Name()), filepath.Join(to, in.Name()), in); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(root *os.Root, from, to string, modified time.Time) error {
	in, err := root.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := root.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return root.Chtimes(to, modified, modified)
}

// ---------------------------------------------------------------- stars

func readStars(root *os.Root) map[string]bool {
	stars := map[string]bool{}
	var list []string
	if b, err := root.ReadFile(starsFile); err == nil && json.Unmarshal(b, &list) == nil {
		for _, p := range list {
			stars[p] = true
		}
	}
	return stars
}

// changeStars is a convenience: a star that can't be saved never stops a file
// from being moved.
func changeStars(root *os.Root, fn func(map[string]bool)) error {
	stars := readStars(root)
	before := len(stars)
	fn(stars)
	if before == 0 && len(stars) == 0 {
		return nil
	}
	list := make([]string, 0, len(stars))
	for p := range stars {
		list = append(list, p)
	}
	sort.Strings(list)
	return replace(root, starsFile, list)
}

func replace(root *os.Root, file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err = root.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	return root.Rename(file+".tmp", file)
}

// Star marks items so they are easy to find, or takes the mark away.
func (d *Drive) Star(list []string, on bool) error {
	return d.change(func(root *os.Root) error {
		for _, p := range list {
			if _, err := place(root, p); err != nil || p == "" {
				return errPath
			}
		}
		return changeStars(root, func(stars map[string]bool) {
			for _, p := range list {
				if on {
					stars[p] = true
				} else {
					delete(stars, p)
				}
			}
		})
	})
}

// Starred lists the marked items that are still there.
func (d *Drive) Starred() ([]Item, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var list []string
	for p := range readStars(root) {
		list = append(list, p)
	}
	return find(root, list), nil
}

// ---------------------------------------------------------------- details

// Details is what the phone shows about one item.
type Details struct {
	Item
	Created  int64     `json:"created,omitempty"`
	Bytes    int64     `json:"bytes"` // of everything in a folder
	Files    int       `json:"files"`
	Folders  int       `json:"folders"`
	Location string    `json:"location"` // on this computer
	Versions []Version `json:"versions"`
}

func (d *Drive) Details(p string) (Details, error) {
	root, err := d.root()
	if err != nil {
		return Details{}, err
	}
	defer root.Close()
	it, err := one(root, p)
	if err != nil {
		return Details{}, err
	}
	local := filepath.FromSlash(p)
	out := Details{Item: it, Bytes: it.Size, Location: filepath.Join(d.Folder(), local), Versions: versions(root, p)}
	if info, err := root.Lstat(local); err == nil {
		out.Created = created(info)
	}
	if it.Dir {
		out.Bytes, out.Files, out.Folders = weigh(root, local)
	}
	return out, nil
}

// weigh adds up a folder.
func weigh(root *os.Root, local string) (bytes int64, files, folders int) {
	_ = fs.WalkDir(root.FS(), filepath.ToSlash(local), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if e != nil && e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := e.Info()
		if err != nil || p == filepath.ToSlash(local) {
			return nil
		}
		if info.IsDir() {
			folders++
		} else if info.Mode().IsRegular() {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return
}

// plain says what went wrong in words that help, whatever the system called it.
func plain(err error) error {
	var system syscall.Errno
	switch {
	case err == nil:
		return nil
	case errors.As(err, &system) && busy(system):
		return errors.New("This is open in another program on your computer. Close it there and try again.")
	case errors.As(err, &system) && full(system):
		return errors.New("The disk your Drive folder is on is full. Empty the trash or free some space, then try again.")
	case errors.Is(err, fs.ErrNotExist):
		return errGone
	case errors.Is(err, fs.ErrPermission):
		return errors.New("Your computer doesn't allow this change. The file may be open in another program or set to read-only.")
	case errors.As(err, &system):
		return fmt.Errorf("Your computer couldn't do this (%v). Try again.", system)
	}
	return err
}

var newID = store.NewID
