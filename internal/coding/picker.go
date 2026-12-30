package coding

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"openclose/internal/paths"
)

// The paired user's picker lists directories only. It never reads files or
// follows links. A project still has to pass Link before tools can use it.
type Choices struct {
	Path   string   `json:"path"`
	Parent string   `json:"parent"`
	Dirs   []string `json:"dirs"`
}

var unavailable = errors.New("Choose an accessible local folder. Private folders and links are hidden.")

func checkChoice(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || strings.HasPrefix(filepath.VolumeName(dir), `\\`) {
		return unavailable
	}
	root := dir
	for filepath.Dir(root) != root {
		if excluded(filepath.Base(root)) || strings.HasPrefix(strings.ToLower(filepath.Base(root)), ".openclose") {
			return unavailable
		}
		root = filepath.Dir(root)
	}
	if !localRoot(root) {
		return unavailable
	}
	// Check every ancestor, starting at the drive. Never resolve a path
	// through a junction (including one pointing to a network share).
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return unavailable
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part != "." && !filepath.IsLocal(part) {
			return unavailable
		}
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || redirected(info) {
			return unavailable
		}
	}
	for _, own := range []string{paths.DataDir(), paths.ResourcesDir(), paths.RunsDir()} {
		if within(dir, own) {
			return unavailable
		}
	}
	return nil
}

func Browse(dir string) (Choices, error) {
	c := Choices{Path: dir, Dirs: []string{}}
	if dir == "" {
		c.Dirs = drives()
		return c, nil
	}
	if err := checkChoice(dir); err != nil {
		return Choices{}, err
	}
	if p := filepath.Dir(dir); p != dir {
		c.Parent = p
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return Choices{}, unavailable
	}
	for _, e := range items {
		if !e.IsDir() || excluded(e.Name()) || strings.HasPrefix(strings.ToLower(e.Name()), ".openclose") {
			continue
		}
		info, err := e.Info()
		if err != nil || redirected(info) || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if strings.EqualFold(path, paths.DataDir()) || strings.EqualFold(path, paths.ResourcesDir()) {
			continue
		}
		c.Dirs = append(c.Dirs, path)
	}
	return c, nil
}

// Choosable says whether the paired user's picker may offer this folder.
func Choosable(dir string) error { return checkChoice(dir) }

func Pick(dir string) (Folder, error) {
	if err := checkChoice(dir); err != nil {
		return Folder{}, err
	}
	return Link(dir)
}
