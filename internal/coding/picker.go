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

// NewProject makes an empty folder in dir, which the paired user's picker may
// offer, and adds it as a project.
func NewProject(dir, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return Folder{}, errors.New("Type a name first.")
	case strings.ContainsAny(name, `/\`):
		return Folder{}, errors.New(`A name can't contain / or \.`)
	case len(name) > 200:
		return Folder{}, errors.New("That name is too long. Choose a shorter one.")
	case excluded(name) || strings.HasPrefix(strings.ToLower(name), ".openclose"):
		return Folder{}, errors.New("OpenClose keeps folders called “" + name + "” hidden from the AI. Choose another name.")
	}
	if err := nameOK(name); err != nil {
		return Folder{}, err
	}
	if err := checkChoice(dir); err != nil {
		return Folder{}, err
	}
	path := filepath.Join(dir, name)
	if err := os.Mkdir(path, 0o755); errors.Is(err, os.ErrExist) {
		return Folder{}, errors.New("There's already something called “" + name + "” there. Choose another name.")
	} else if err != nil {
		return Folder{}, errors.New("The folder couldn't be made there. Choose another place, or check that the disk has free space.")
	}
	f, err := Pick(path)
	if err != nil {
		_ = os.Remove(path) // still empty
	}
	return f, err
}

// NewProjectPlace is where a new project most likely belongs: the folder that
// holds most of the user's projects, or else Documents. It is "" if neither
// can be used.
func NewProjectPlace() string {
	count := map[string]int{}
	for _, f := range List() {
		count[filepath.Dir(f.Path)]++
	}
	best := ""
	for dir, n := range count {
		if (n > count[best] || n == count[best] && dir < best) && checkChoice(dir) == nil {
			best = dir
		}
	}
	if best != "" {
		return best
	}
	if home, err := os.UserHomeDir(); err == nil {
		if dir := filepath.Join(home, "Documents"); checkChoice(dir) == nil {
			return dir
		}
	}
	return ""
}
