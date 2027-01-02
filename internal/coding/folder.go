// Package coding lets the AI work in project folders the user picks. It
// edits them in place, and history.go records every change so it can be
// undone. Only the desktop and paired phone pickers supply paths: the interface and the
// model refer to folders by ID.
package coding

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"openclose/internal/paths"
	"openclose/internal/store"
)

// Folder is a project folder the user gave the app.
type Folder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// base holds one small folder per project: its name and where it is.
func base() string { return paths.Sub("files", "projects") }

var validID = regexp.MustCompile("^[0-9a-f]{18}$")
var missing = errors.New("This project folder can't be found. It may have been moved, renamed or deleted. Add it again.")

// Directory is where the project with this ID lives.
func Directory(id string) (string, error) {
	if !validID.MatchString(id) {
		return "", missing
	}
	link := filepath.Join(base(), id)
	if data, err := os.ReadFile(filepath.Join(link, "path")); err == nil {
		dir := string(data)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
			return "", missing
		}
		return dir, nil
	}
	// Earlier versions copied projects into the app's folder. Those copies
	// keep working where they are.
	dir := filepath.Join(link, "work")
	for _, d := range []string{link, dir} {
		info, err := os.Lstat(d)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", missing
		}
	}
	return dir, nil
}

// List gives the projects whose folders can be found.
func List() []Folder {
	var out []Folder
	items, _ := os.ReadDir(base())
	for _, item := range items {
		dir, err := Directory(item.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(base(), item.Name(), "name"))
		if err == nil {
			out = append(out, Folder{ID: item.Name(), Name: string(data), Path: dir})
		}
	}
	return out
}

// excluded names are never shown to the AI: version history, secrets,
// dependency and build folders, and the trash and earlier versions of Drive.
func excluded(s string) bool {
	s = strings.ToLower(s)
	switch s {
	case ".openclose", ".git", ".hg", ".svn", "node_modules", ".venv", "__pycache__", ".ssh", ".aws", ".npmrc", ".netrc", "id_rsa", "id_ed25519", "target", ".next":
		return true
	}
	return strings.HasPrefix(s, ".env") || strings.HasSuffix(s, ".pem") || strings.HasSuffix(s, ".key") || strings.HasSuffix(s, ".pfx")
}

// within reports whether inner is outer or inside it.
func within(inner, outer string) bool { return paths.Within(inner, outer) }

// Link adds a folder the user picked as a project, or finds it if it was
// added before. Nothing in the folder is read or changed.
func Link(dir string) (Folder, error) {
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
		return Folder{}, errors.New("Choose a folder you can open.")
	}
	home, _ := os.UserHomeDir()
	if filepath.Dir(dir) == dir || (home != "" && within(home, dir)) {
		return Folder{}, errors.New("Choose a folder for one project, not a whole drive or your home folder.")
	}
	// The AI must never reach the app's own data (chats, settings, this undo
	// history) or its bundled engines.
	for _, own := range []string{paths.DataDir(), paths.ResourcesDir()} {
		if within(dir, own) || within(own, dir) {
			return Folder{}, errors.New("This folder holds OpenClose's own files. Choose a folder for your project instead.")
		}
	}
	for _, f := range List() {
		if within(dir, f.Path) && within(f.Path, dir) {
			return f, nil
		}
	}
	f := Folder{ID: store.NewID(), Name: filepath.Base(dir), Path: dir}
	link := filepath.Join(base(), f.ID)
	if err := os.Mkdir(link, 0o700); err != nil {
		return Folder{}, errors.New("Could not add the folder. Check your free space.")
	}
	err = errors.Join(os.WriteFile(filepath.Join(link, "name"), []byte(f.Name), 0o600),
		os.WriteFile(filepath.Join(link, "path"), []byte(dir), 0o600))
	if err != nil {
		_ = os.RemoveAll(link)
		return Folder{}, errors.New("Could not add the folder. Check your free space.")
	}
	return f, nil
}

// Forget drops a project from the list of folders. The user's folder and the
// files in it are left exactly as they are: only OpenClose's own record of
// where it is, and the undo history for it, are removed. That history can't be
// used without the record, so it goes too rather than pointing at nothing.
func Forget(id string) error {
	if !validID.MatchString(id) {
		return missing
	}
	if err := os.RemoveAll(filepath.Join(base(), id)); err != nil {
		return errors.New("Could not remove the folder from the list. Close any program that has files in OpenClose's folder and try again.")
	}
	forgetHistory(id)
	return nil
}

// snapshot copies a project into dst for a test run, leaving out what the AI
// may not see, links, and files over 8 MB. The run never sees the real folder.
func snapshot(source, dst string) error { return snapshotWith(source, dst, nil, nil) }

// snapshotWith is snapshot that hands each dependency folder it leaves out,
// such as node_modules or a Python virtual environment, to deps, and each file
// it copies to copied.
func snapshotWith(source, dst string, deps func(rel string), copied func(rel string, info fs.FileInfo)) error {
	return walkProject(source, deps, func(root *os.Root, rel string, info fs.FileInfo) error {
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if info.IsDir() {
			return os.Mkdir(target, 0o700)
		}
		src, err := root.Open(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		defer src.Close()
		file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600|info.Mode().Perm()&0o100)
		if err != nil {
			return err
		}
		_, err = io.CopyN(file, src, info.Size())
		if err = errors.Join(err, file.Close()); err == nil && copied != nil {
			copied(rel, info)
		}
		return err
	})
}

// gradleOutput says whether a folder is what Gradle made when it built an
// Android app. That can be tens of thousands of files, and a build in the copy
// makes its own.
func gradleOutput(root *os.Root, rel, name string) bool {
	switch name {
	case ".gradle", ".cxx":
		return true
	case "build":
		_, err := root.Stat(filepath.Join(filepath.FromSlash(rel), "intermediates"))
		return err == nil
	}
	return false
}

var errTooBig = errors.New("the project is too big to copy")

// walkProject visits each folder and file that a copy of the project holds:
// not what the AI may not see, links, special files, files over 8 MB
// or what Gradle made.
// Dependency folders go to deps instead, when given. It stops with an error
// over 30,000 entries or 512 MB.
func walkProject(source string, deps func(rel string), visit func(root *os.Root, rel string, info fs.FileInfo) error) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return missing
	}
	defer root.Close()
	var bytes int64
	count := 0
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		link := info.Mode()&os.ModeSymlink != 0
		if entry.IsDir() && !link && deps != nil && dependencyDir(root, path, entry.Name()) {
			deps(path)
			return fs.SkipDir
		}
		if excluded(entry.Name()) || link || entry.IsDir() && gradleOutput(root, path, entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		count++
		if count > 30000 {
			return errTooBig
		}
		if !entry.IsDir() {
			if !info.Mode().IsRegular() || info.Size() > 8<<20 {
				return nil
			}
			if bytes += info.Size(); bytes > 512<<20 {
				return errTooBig
			}
		}
		return visit(root, path, info)
	})
}
