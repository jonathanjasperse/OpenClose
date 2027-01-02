package coding

// What the file tools see of the reply's copy of a project. Commands make
// files there that the project doesn't have. A small model that had just
// compiled one looked for it with read_file and find_files, was told there is
// no such file, and compiled it again or wrote it out by hand. So these tools
// look in both places, and say which files only the copy has.

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// madeMark follows a file's name in a list, and madeNote explains it.
	madeMark = "only in your copy"
	madeNote = "[What is only in your copy was made by your commands. The user's project doesn't have it: save what it needs with save_to_project.]"
	// changedNote is for a file that is in both and no longer the same.
	changedNote = "[Your commands changed this file in your copy. This is the user's, without that change: save the changed one with save_to_project if it is wanted.]"
)

var errOnlyInCopy = errors.New("that file is only in your copy, where your commands made it. Change what it is made from and run the command again, or save it with save_to_project first")

// view is a project's copy beside the project itself. Close it after use.
type view struct {
	project, copy *os.Root
	have          map[string]fileStamp
}

// view opens the copy of a project, or gives nil when nothing has run in one.
// While the AI may only read, it can't save anything from there, so it isn't
// shown any of it.
func (s Session) view(index int) *view {
	b := s.Live.madeCopy(s.Folders[index-1])
	if b == nil || s.Permission == "read" {
		return nil
	}
	dir, err := Directory(s.Folders[index-1])
	if err != nil {
		return nil
	}
	project, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	// Programs that ran in the copy can have put links in it. The run's own
	// folder is out of their reach, and a root refuses a path leading out.
	run, err := os.OpenRoot(b.root)
	if err != nil {
		project.Close()
		return nil
	}
	defer run.Close()
	work, err := run.OpenRoot("project")
	if err != nil {
		project.Close()
		return nil
	}
	return &view{project, work, b.have}
}

func (v *view) close() {
	if v != nil {
		v.project.Close()
		v.copy.Close()
	}
}

// made says whether a file, or a folder with files in it, is there only
// because something in the copy made it. What the user deleted from the
// project since the copy was brought up to date isn't.
func (v *view) made(rel string) bool {
	if v == nil {
		return false
	}
	if _, err := v.project.Lstat(filepath.FromSlash(rel)); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	info, err := v.copy.Lstat(filepath.FromSlash(rel))
	if err != nil {
		return false
	}
	if !info.IsDir() {
		_, had := v.have[rel]
		return info.Mode().IsRegular() && !had
	}
	found := false
	_ = fs.WalkDir(v.copy.FS(), rel, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if _, had := v.have[p]; !had {
				found = true
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}

// changed says whether a command changed a file of the project in the copy.
func (v *view) changed(rel string) bool {
	if v == nil {
		return false
	}
	name := filepath.FromSlash(rel)
	info, err := v.project.Lstat(name)
	// A file the user changed since isn't the command's doing.
	if had, ok := v.have[rel]; !ok || err != nil || !had.same(info) || info.Size() > maxText {
		return false
	}
	if mine, err := v.copy.Lstat(name); err != nil || !mine.Mode().IsRegular() || mine.Size() > maxUndo {
		return false
	} else if mine.Size() != info.Size() {
		return true
	}
	a, errA := v.project.ReadFile(name)
	b, errB := v.copy.ReadFile(name)
	return errA == nil && errB == nil && !bytes.Equal(a, b)
}

// noise says whether a folder in the copy is a tool's own, or one of the many
// that Gradle fills on the way to an app, which is in outputs.
func (v *view) noise(rel string) bool {
	name, parent := strings.ToLower(path.Base(rel)), path.Dir(rel)
	return toolFolders[name] || path.Base(parent) == "build" && name != "outputs" && gradleOutput(v.copy, parent, "build")
}

// noted puts a note above what a tool found. There it stays when the result is
// cut short for later replies.
func noted(note, out string, err error) (string, error) {
	if err != nil || note == "" {
		return out, err
	}
	return note + "\n" + out, nil
}
