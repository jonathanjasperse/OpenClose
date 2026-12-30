package drive

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Trashed is an item in the trash. It stays there until the user deletes it for
// good: nothing is ever cleared by itself.
type Trashed struct {
	ID   string `json:"id"`
	Path string `json:"path"` // where it was
	When int64  `json:"when"`
	Star bool   `json:"star,omitempty"`
	Item Item   `json:"item"`
}

var validID = regexp.MustCompile("^[0-9a-f]{18}$")

// Each item has a folder of its own in the trash, with a note beside it that
// says where it came from.
func trashNote(id string) string { return filepath.Join(trashDir, id+".json") }

// Trash moves items to the trash.
func (d *Drive) Trash(list []string) error {
	return d.change(func(root *os.Root) error {
		stars := readStars(root)
		for _, p := range list {
			local, err := place(root, p)
			if err != nil || p == "" {
				return errors.Join(err, errPath)
			}
			info, err := root.Lstat(local)
			if err != nil {
				return err
			}
			if !shown(info.Name(), info) {
				return errPath
			}
			t := Trashed{ID: newID(), Path: p, When: time.Now().UnixMilli(), Star: stars[p], Item: item(p, info)}
			box := filepath.Join(trashDir, t.ID)
			if err := root.Mkdir(box, 0o700); err != nil {
				return err
			}
			if err := replace(root, trashNote(t.ID), t); err != nil {
				_ = root.Remove(box)
				return err
			}
			if err := root.Rename(local, filepath.Join(box, info.Name())); err != nil {
				_ = root.Remove(box)
				_ = root.Remove(trashNote(t.ID))
				return err
			}
			moveVersions(root, filepath.Join(versionsDir, local), filepath.Join(trashDir, t.ID+".versions"))
			_ = changeStars(root, func(stars map[string]bool) {
				for s := range stars {
					if s == p || strings.HasPrefix(s, p+"/") {
						delete(stars, s)
					}
				}
			})
		}
		return nil
	})
}

// Trashed lists the trash, newest first.
func (d *Drive) Trashed() ([]Trashed, error) {
	root, err := d.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return trashed(root), nil
}

func trashed(root *os.Root) []Trashed {
	out := []Trashed{}
	entries, _ := fs.ReadDir(root.FS(), filepath.ToSlash(trashDir))
	for _, e := range entries {
		id, isNote := strings.CutSuffix(e.Name(), ".json")
		if !isNote || !validID.MatchString(id) {
			continue
		}
		var t Trashed
		b, err := root.ReadFile(trashNote(id))
		if err != nil || json.Unmarshal(b, &t) != nil || t.ID != id {
			continue
		}
		local := filepath.Join(trashDir, id, path.Base(t.Path))
		info, err := root.Lstat(local)
		if err != nil {
			continue
		}
		t.Item.Path = "" // it can't be opened from here
		if info.IsDir() {
			t.Item.Size, _, _ = weigh(root, local)
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].When > out[j].When })
	return out
}

// Restore puts items back where they were.
func (d *Drive) Restore(ids []string) error {
	return d.change(func(root *os.Root) error {
		all := trashed(root)
		for _, id := range ids {
			i := slices.IndexFunc(all, func(t Trashed) bool { return t.ID == id })
			if i < 0 {
				return errGone
			}
			t := all[i]
			dir, err := place(root, parent(t.Path))
			if err != nil {
				return err
			}
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			name := path.Base(t.Path)
			free, err := spare(root, dir, name, t.Item.Dir)
			if err != nil {
				return err
			}
			to := path.Join(parent(t.Path), free)
			if err := root.Rename(filepath.Join(trashDir, id, name), filepath.FromSlash(to)); err != nil {
				return err
			}
			moveVersions(root, filepath.Join(trashDir, id+".versions"), filepath.Join(versionsDir, filepath.FromSlash(to)))
			if t.Star {
				_ = changeStars(root, func(stars map[string]bool) { stars[to] = true })
			}
			_ = root.Remove(filepath.Join(trashDir, id))
			_ = root.Remove(trashNote(id))
		}
		return nil
	})
}

// Erase deletes items in the trash for good, or all of it when ids is empty and
// all is true.
func (d *Drive) Erase(ids []string, all bool) error {
	return d.change(func(root *os.Root) error {
		if all {
			ids = nil
			for _, t := range trashed(root) {
				ids = append(ids, t.ID)
			}
		}
		for _, id := range ids {
			if !validID.MatchString(id) {
				return errGone
			}
			// The note goes last, so what couldn't be deleted is still listed.
			if err := errors.Join(root.RemoveAll(filepath.Join(trashDir, id)), root.RemoveAll(filepath.Join(trashDir, id+".versions"))); err != nil {
				return err
			}
			if err := root.Remove(trashNote(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------- versions

// Version is what a file held before an edit from the phone replaced it. The
// versions of Notes/plan.txt are in versions/Notes/plan.txt/, so moving or
// renaming a folder moves the versions of everything in it at once.
type Version struct {
	ID   string `json:"id"`
	When int64  `json:"when"`
	Size int64  `json:"size"`
}

const keepVersions = 30

var versionName = regexp.MustCompile(`^(\d{8}-\d{6}\.\d{3})(\.[^.]*)?$`)

const versionTime = "20060102-150405.000"

func versions(root *os.Root, p string) []Version {
	out := []Version{}
	entries, _ := fs.ReadDir(root.FS(), path.Join(filepath.ToSlash(versionsDir), p))
	for _, e := range entries {
		m := versionName.FindStringSubmatch(e.Name())
		info, err := e.Info()
		if m == nil || err != nil || !info.Mode().IsRegular() {
			continue
		}
		when, err := time.Parse(versionTime, m[1])
		if err != nil {
			continue
		}
		out = append(out, Version{ID: e.Name(), When: when.UnixMilli(), Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

// moveVersions keeps earlier versions with their file. Older ones left at that
// name by a file that was deleted on the computer are put aside, not lost.
func moveVersions(root *os.Root, from, to string) {
	if _, err := root.Lstat(from); err != nil {
		return
	}
	if err := root.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return
	}
	if a, err := root.Lstat(to); err == nil {
		if b, err := root.Lstat(from); err == nil && !os.SameFile(a, b) {
			_ = root.Rename(to, to+" "+newID())
		}
	}
	_ = root.Rename(from, to)
}

// swap puts the finished file fresh in the place of p and keeps what was there
// as an earlier version. If anything fails, p is as it was.
func swap(root *os.Root, fresh, p string) error {
	local := filepath.FromSlash(p)
	dir := filepath.Join(versionsDir, local)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	at := time.Now().UTC()
	var old string
	for { // two saves in the same millisecond
		old = filepath.Join(dir, at.Format(versionTime)+filepath.Ext(local))
		if _, err := root.Lstat(old); errors.Is(err, fs.ErrNotExist) {
			break
		}
		at = at.Add(time.Millisecond)
	}
	if err := root.Rename(local, old); err != nil {
		return err
	}
	if err := root.Rename(fresh, local); err != nil {
		return errors.Join(err, root.Rename(old, local))
	}
	if list := versions(root, p); len(list) > keepVersions {
		for _, v := range list[keepVersions:] {
			_ = root.Remove(filepath.Join(dir, v.ID))
		}
	}
	return nil
}

// Revert brings an earlier version back. What the file holds now becomes an
// earlier version in turn, so this can be undone as well.
func (d *Drive) Revert(p, id string) (it Item, err error) {
	if !versionName.MatchString(id) {
		return it, errGone
	}
	err = d.change(func(root *os.Root) error {
		local, err := place(root, p)
		if err != nil || p == "" {
			return errors.Join(err, errPath)
		}
		fresh := filepath.Join(uploadsDir, "save-"+newID()+filepath.Ext(local))
		defer root.Remove(fresh)
		if err := copyFile(root, filepath.Join(versionsDir, local, id), fresh, time.Now()); err != nil {
			return err
		}
		if err := swap(root, fresh, p); err != nil {
			return err
		}
		it, err = one(root, p)
		return err
	})
	return it, err
}
