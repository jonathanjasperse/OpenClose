package coding

// Each reply has one copy of each project it runs something in. Its commands,
// apps and plugin builds all run there, so what one builds or installs is there
// for the next. Before each of them the copy is brought up to date with what
// changed in the project, whether the AI or the user changed it. Live deletes
// the copies when the reply ends, except one a web app still runs in (keep.go).

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

var errCopy = errors.New("could not copy the project to run it. It needs to be under 512 MB with fewer than 30,000 files, not counting dependency folders")

// copyFor gives the reply's copy of the project in folder dir: a new one the
// first time, and after that the same one, brought up to date.
func (l *Live) copyFor(project, dir string, packages bool) (*box, error) {
	ended := errors.New("the reply has ended")
	kit := l.kit()
	l.mu.Lock()
	b, closed := l.copies[project], l.closed
	l.mu.Unlock()
	if closed {
		return nil, ended
	}
	if b != nil {
		// Old copies are swept away, so a long reply keeps its one fresh.
		now := time.Now()
		_ = os.Chtimes(b.root, now, now)
		switch { // a copy kept from an earlier reply has no gate
		case packages && b.gate == nil:
			g, err := openGate()
			if err != nil {
				return nil, err
			}
			b.gate = g
		case b.gate != nil:
			b.gate.forget() // report only what this run is refused
		}
		b.android = kit
		err := b.refresh(dir)
		if err == nil {
			b.refreshGit(dir)
		}
		b.pointSDK()
		return b, err
	}
	b, err := newBox(dir, packages)
	if err != nil {
		return nil, err
	}
	b.android = kit
	b.pointSDK()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		b.remove()
		return nil, ended
	}
	b.name, b.log = nameOf(project), l.Commands
	l.copies[project] = b
	return b, nil
}

// madeCopy is the reply's copy of a project, or nil if nothing has run in one.
func (l *Live) madeCopy(project string) *box {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.copies[project]
}

// running says whether an app started from a project is still running.
func (l *Live) running(project string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.apps[project]
	return a != nil && !a.exited()
}

func stampOf(info fs.FileInfo) fileStamp { return fileStamp{info.Size(), info.ModTime()} }

func (s fileStamp) same(info fs.FileInfo) bool {
	return s.size == info.Size() && s.mod.Equal(info.ModTime())
}

// refresh brings into the copy what changed in the project since it was last
// brought up to date: files added or changed, and files removed. What commands
// made or changed in the copy otherwise stays.
func (b *box) refresh(project string) error {
	// Programs that ran in the copy can have put links in it, so changes go in
	// through a root that refuses any path leading out of it.
	dst, err := os.OpenRoot(b.root)
	if err != nil {
		return errCopy
	}
	defer dst.Close()
	synced := time.Now()
	there := map[string]bool{}
	err = walkProject(project, func(string) {}, func(src *os.Root, rel string, info fs.FileInfo) error {
		name := filepath.Join("project", filepath.FromSlash(rel))
		if info.IsDir() {
			_ = dst.MkdirAll(name, 0o700)
			return nil
		}
		there[rel] = true
		if had, ok := b.have[rel]; ok && had.same(info) {
			return nil
		}
		// A file that can't be replaced now, such as a running program, is
		// tried again next time.
		if copyInto(dst, name, src, rel, info) == nil {
			b.have[rel] = stampOf(info)
		}
		return nil
	})
	if err != nil {
		return errCopy
	}
	for rel, had := range b.have {
		if there[rel] {
			continue
		}
		// A saved build can be too big to copy, but the copy already has it.
		info, err := os.Lstat(filepath.Join(project, filepath.FromSlash(rel)))
		if err == nil && had.same(info) {
			continue
		}
		if err == nil {
			b.git = "" // now left out, which its .git has to know
		}
		_ = dst.Remove(filepath.Join("project", filepath.FromSlash(rel)))
		delete(b.have, rel)
	}
	b.synced = synced
	return nil
}

// copyInto writes the project's file rel over name in the copy.
func copyInto(dst *os.Root, name string, src *os.Root, rel string, info fs.FileInfo) error {
	if at, err := dst.Lstat(name); err == nil && !at.Mode().IsRegular() {
		if err := dst.Remove(name); err != nil {
			return err
		}
	}
	if err := dst.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	from, err := src.Open(filepath.FromSlash(rel))
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600|info.Mode().Perm()&0o100)
	if err != nil {
		return err
	}
	_, err = io.CopyN(to, from, info.Size())
	return errors.Join(err, to.Close())
}

// mirror copies a change the AI saved in a project into the reply's copy of
// it, so a running app picks it up as it would in the real folder. A nil
// content removes the file.
func (l *Live) mirror(project, rel string, content *string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	b := l.copies[project]
	if l.apps[project] != nil {
		l.stale = true
	}
	l.mu.Unlock()
	if b == nil {
		return
	}
	// The app can change its copy, links included, so the change goes in
	// through a root that refuses any path leading out of the copy. The root
	// is the run's own folder, which the app can't replace.
	root, err := os.OpenRoot(b.root)
	if err != nil {
		return
	}
	defer root.Close()
	name := filepath.Join("project", filepath.FromSlash(rel))
	if content == nil {
		_ = root.Remove(name)
		delete(b.have, rel)
		return
	}
	_ = root.MkdirAll(filepath.Dir(name), 0o700)
	if root.WriteFile(name, []byte(*content), 0o600) != nil {
		return
	}
	if dir, err := Directory(project); err == nil {
		if info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			b.have[rel] = stampOf(info)
		}
	}
}
