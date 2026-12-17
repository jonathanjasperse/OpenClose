package coding

// save_to_project hands files from the reply's copy of a project to the
// user's project, such as a built program or an updated lockfile. Each goes
// into the undo history, with the versions before and after, like any other
// change the AI makes.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"openclose/internal/store"
)

// One save can hold up to maxUndo (256 MB) in this many files.
const maxSaveFiles = 200

// handback is one file to save from a project's copy.
type handback struct {
	project string // project ID
	dir     string // the project's folder
	copy    *box
	rel     string // slash path inside the project
	model   string // the path as the model writes it
	size    int64
	mode    fs.FileMode
	before  string // hash of the project's file, "" when there is none
	change  store.Change
}

// saveToProject saves files, or everything new in folders, from the copy. It
// returns what to tell the model and the changes it made.
func (s Session) saveToProject(ctx context.Context, a arguments) (string, []store.Change, error) {
	if s.Permission != "ask" && s.Permission != "yolo" {
		return "", nil, errors.New("changes and commands are switched off in this chat: it can only read")
	}
	if len(a.Paths) == 0 {
		return "", nil, errors.New(`give paths, the files or folders to save, e.g. ["1/dist/app.exe"]`)
	}
	files, same, err := s.toSave(a.Paths)
	if err != nil {
		return "", nil, err
	}
	if len(files) == 0 {
		return "Nothing to save: the user's project already has " + someOf(same, 5) + " as in your copy.", nil, nil
	}
	var list []string
	for _, f := range files {
		list = append(list, describeSave(f.change.Path, f))
	}
	var review *store.Change
	if len(files) == 1 && files[0].change.Diff != "" {
		review = &files[0].change
	}
	if !s.allowed(ctx, "Save into your project?", "From the copy the commands ran in:\n"+strings.Join(list, "\n"), review) {
		return "", nil, errors.New("saving declined. Do not retry")
	}
	changeMu.Lock()
	defer changeMu.Unlock()
	var saved, failed []string
	var changes []store.Change
	for _, f := range files {
		if ctx.Err() != nil {
			failed = append(failed, f.model+": the reply was stopped")
			continue
		}
		if err := s.saveOne(f); err != nil {
			failed = append(failed, f.model+": "+err.Error())
			continue
		}
		saved = append(saved, describeSave(f.model, f))
		changes = append(changes, f.change)
	}
	prune(s.Reply)
	if len(saved) == 0 {
		return "", nil, errors.New("nothing was saved.\n" + strings.Join(failed, "\n"))
	}
	out := "Saved into the user's project:\n" + strings.Join(limited(saved, 20), "\n")
	if len(same) > 0 {
		out += "\nAlready the same there: " + someOf(same, 5) + "."
	}
	if len(failed) > 0 {
		out += "\nNot saved:\n" + strings.Join(limited(failed, 10), "\n")
	}
	return out, changes, nil
}

// limited is at most n lines of a list, and how many more there are.
func limited(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return append(lines[:n:n], fmt.Sprintf("and %d more", len(lines)-n))
}

func describeSave(path string, f handback) string {
	what := "new, " + sizeText(f.size)
	if f.change.Kind == "edit" {
		what = "replaced, " + sizeText(f.size)
		if f.change.Added+f.change.Removed > 0 {
			what = fmt.Sprintf("changed, +%d −%d", f.change.Added, f.change.Removed)
		}
	}
	return "- " + path + " (" + what + ")"
}

// toSave finds the files the paths name in their copies, and checks that each
// can be saved and undone. same lists the ones the project already has as
// they are.
func (s Session) toSave(paths []string) (files []handback, same []string, err error) {
	seen := map[string]bool{}
	var total int64
	for _, p := range paths {
		dir, rel, index, err := s.resolve(p)
		if err != nil {
			if slash := "/" + strings.ToLower(strings.ReplaceAll(p, `\`, "/")) + "/"; strings.Contains(slash, "/target/") {
				return nil, nil, errors.New("the target folder is off limits: copy the file out of it with run_command, e.g. into a dist folder, and save that")
			}
			return nil, nil, err
		}
		if rel == "." {
			return nil, nil, errors.New("give the files or folders to save, not the whole project")
		}
		project := s.Folders[index-1]
		b := s.Live.madeCopy(project)
		if b == nil {
			if s.docker() {
				return nil, nil, errors.New("there is no copy to save from: commands run in Docker here, and only files made by start_app or test_plugin can be saved")
			}
			return nil, nil, errors.New("nothing has run in a copy of this project yet, so there is nothing to save. Run the command that makes the files first")
		}
		croot, err := os.OpenRoot(b.root)
		if err != nil {
			return nil, nil, errCopy
		}
		defer croot.Close()
		proot, err := os.OpenRoot(dir)
		if err != nil {
			return nil, nil, missing
		}
		defer proot.Close()

		add := func(rel string) error {
			key := project + "/" + rel
			if seen[key] {
				return nil
			}
			seen[key] = true
			name := path.Join("project", rel)
			model := modelPath(index, rel)
			info, err := croot.Lstat(filepath.FromSlash(name))
			if err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%s isn't a file in your copy", model)
			}
			if info.Size() > maxUndo {
				return fmt.Errorf("%s is over 256 MB, too big to save. Tell the user to build it in their project folder", model)
			}
			f := handback{project: project, dir: dir, copy: b, rel: rel, model: model, size: info.Size(), mode: 0o666,
				change: store.Change{Path: s.shown(index, rel), Kind: "create"}}
			if info.Mode().Perm()&0o100 != 0 {
				f.mode = 0o777
			}
			old, err := proot.Lstat(filepath.FromSlash(rel))
			switch {
			case errors.Is(err, fs.ErrNotExist):
			case err != nil || !old.Mode().IsRegular():
				return fmt.Errorf("the project has a folder or something else at %s", model)
			case old.Size() > maxUndo:
				return fmt.Errorf("%s in the project is over 256 MB, too big to replace and still undo", model)
			default:
				// Never replace what the user changed after the copy was made.
				had, ok := b.have[rel]
				if ok && !had.same(old) || !ok && old.ModTime().After(b.synced) {
					return fmt.Errorf("%s changed in the project after your copy was made. Run the command again first, so it uses the new version", model)
				}
				f.change.Kind, f.mode = "edit", old.Mode().Perm()
				now, ok := current(proot, filepath.FromSlash(rel))
				if !ok {
					return fmt.Errorf("%s couldn't be read in the project", model)
				}
				f.before = now
				if made, ok := current(croot, filepath.FromSlash(name)); ok && made == now {
					same = append(same, model)
					return nil
				}
			}
			if total += f.size; total > maxUndo {
				return errors.New("that is over 256 MB, more than one save can hold. Save fewer files at a time")
			}
			if len(files) == maxSaveFiles {
				return fmt.Errorf("that is more than %d files. Save only the ones the user needs", maxSaveFiles)
			}
			// Text files are shown with what changed, other files by size.
			after, _, errAfter := read(croot, name)
			var before string
			var errBefore error
			if f.before != "" {
				before, _, errBefore = read(proot, rel)
			}
			if errAfter == nil && errBefore == nil {
				f.change = *describe(f.change.Path, f.change.Kind, before, after)
			}
			if f.change.Added+f.change.Removed == 0 && f.size > 0 {
				f.change.Size = f.size
			}
			files = append(files, f)
			return nil
		}

		name := path.Join("project", rel)
		info, err := croot.Lstat(filepath.FromSlash(name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, nil, fmt.Errorf("%s isn't in your copy. Run the command that makes it, or check its name with a command that lists files", modelPath(index, rel))
		case err != nil:
			return nil, nil, fmt.Errorf("%s couldn't be read from your copy", modelPath(index, rel))
		case !info.IsDir():
			if err := add(rel); err != nil {
				return nil, nil, err
			}
			continue
		}
		err = fs.WalkDir(croot.FS(), name, func(p string, e fs.DirEntry, err error) error {
			if err != nil || p == name {
				return err
			}
			if e.IsDir() {
				if excluded(e.Name()) || dependencyDir(croot, p, e.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			// Links, such as those to dependency folders, are left alone.
			if excluded(e.Name()) || !e.Type().IsRegular() {
				return nil
			}
			return add(strings.TrimPrefix(p, "project/"))
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return files, same, nil
}

// saveOne records one file in the undo history and writes it into the
// project. Call with changeMu held.
func (s Session) saveOne(f handback) error {
	proot, err := os.OpenRoot(f.dir)
	if err != nil {
		return missing
	}
	defer proot.Close()
	name := filepath.FromSlash(f.rel)
	if now, ok := current(proot, name); !ok || now != f.before {
		return errors.New("it changed in the project meanwhile, so it was left alone")
	}
	croot, err := os.OpenRoot(f.copy.root)
	if err != nil {
		return errCopy
	}
	defer croot.Close()
	made, err := croot.Open(filepath.Join("project", name))
	if err != nil {
		return errors.New("it couldn't be read from your copy")
	}
	defer made.Close()
	var old io.Reader
	if f.before != "" {
		file, err := proot.Open(name)
		if err != nil {
			return errors.New("the project's file couldn't be read, so it was left alone")
		}
		defer file.Close()
		old = file
	}
	step := Step{Project: f.project, Path: f.rel, Shown: f.change.Path, Kind: f.change.Kind, Mode: uint32(f.mode.Perm())}
	if f.before == "" {
		step.Dirs = missingDirs(proot, f.rel)
	}
	step, drop, err := recordFrom(s.Reply, s.Chat, step, old, made)
	if err != nil {
		return errors.New("couldn't keep a copy for undo, so it wasn't saved. The computer may be out of space")
	}
	if f.before == "" {
		err = createFrom(proot, name, filepath.Join(historyDir(), s.Reply, step.After), f.mode)
	} else {
		err = restore(proot, name, s.Reply, step.After, f.mode)
	}
	if err != nil {
		drop()
		return errors.New("it couldn't be written. Check it isn't open in another program")
	}
	if info, err := proot.Lstat(name); err == nil {
		f.copy.have[f.rel] = stampOf(info)
	}
	return nil
}

// createFrom makes a new file in the project from a version in the history,
// never replacing one that appeared meanwhile.
func createFrom(root *os.Root, name, blob string, mode fs.FileMode) error {
	from, err := os.Open(blob)
	if err != nil {
		return err
	}
	defer from.Close()
	if err := root.MkdirAll(filepath.Dir(name), 0o777); err != nil {
		return err
	}
	to, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(to, h), from)
	err = errors.Join(err, to.Close())
	if err == nil && hex.EncodeToString(h.Sum(nil)) != filepath.Base(blob) {
		err = errors.New("the history copy is damaged")
	}
	if err != nil {
		_ = root.Remove(name)
	}
	return err
}
