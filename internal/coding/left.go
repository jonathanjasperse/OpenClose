package coding

// What a command made or changed in its copy of the project, which its result
// says. The user's project has none of it. Told nothing, a small model built
// an app, didn't find it in the project, and told the user the build had
// failed.

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type fileStamp struct {
	size int64
	mod  time.Time
}

// toolFolders hold what tools keep for their own use, which nobody asked for.
var toolFolders = map[string]bool{
	"node_modules": true, ".venv": true, ".git": true, "__pycache__": true, ".pytest_cache": true,
	".mypy_cache": true, ".ruff_cache": true, ".cache": true, ".vite": true, ".vite-temp": true, ".gradle": true,
}

// programExt are the kinds of file a build is usually for.
var programExt = map[string]bool{
	".exe": true, ".msi": true, ".dmg": true, ".apk": true, ".aab": true, ".appimage": true, ".deb": true,
	".rpm": true, ".zip": true, ".jar": true, ".whl": true, ".vsix": true, ".vst3": true, ".clap": true,
}

func isProgram(name string) bool { return programExt[strings.ToLower(path.Ext(name))] }

// stamps records the files in a copy of a project, by their path in it.
func stamps(dir string) map[string]fileStamp {
	out := map[string]fileStamp{}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out
	}
	defer root.Close()
	_ = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
		case entry.IsDir():
			if name != "." && toolFolders[strings.ToLower(entry.Name())] {
				return fs.SkipDir
			}
		case entry.Type().IsRegular():
			if info, err := entry.Info(); err == nil {
				out[name] = fileStamp{info.Size(), info.ModTime()}
			}
		}
		return nil
	})
	return out
}

// leftStart begins what leftBehind says.
const leftStart = "[In your copy of the project,"

// LeftInCopy says whether a tool's result told the model of files that are
// only in its copy.
func LeftInCopy(result string) bool { return strings.Contains(result, leftStart) }

// leftBehind says what a run made or changed in its copy, work, that the
// project doesn't have, or "" if there is nothing. before is stamps(work)
// from before the run.
func leftBehind(work, project string, before map[string]fileStamp) string {
	after := stamps(work)
	var made, changed []string
	for _, name := range slices.Sorted(maps.Keys(after)) {
		old, was := before[name]
		now := after[name]
		switch {
		case !was:
			made = append(made, name)
		case now.size != old.size:
			changed = append(changed, name)
		case !now.mod.Equal(old.mod) && !sameFile(work, project, name):
			changed = append(changed, name)
		}
	}
	if len(made) == 0 && len(changed) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(leftStart)
	if len(made) > 0 {
		b.WriteString(" this made " + describeMade(made, after) + ".")
		if len(changed) > 0 {
			b.WriteString(" It also")
		}
	} else {
		b.WriteString(" this")
	}
	if len(changed) > 0 {
		b.WriteString(" changed " + someOf(changed, 5) + ".")
	}
	b.WriteString(" Your next commands and the file tools find it there. The user's project doesn't have it:" +
		" if they need these files, or it can't be built or run without them, save them with save_to_project.]")
	return b.String()
}

// sameFile says whether a file in the copy still holds what the project's
// does, as when a tool writes it again unchanged.
func sameFile(work, project, name string) bool {
	read := func(dir string) ([]byte, error) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		return root.ReadFile(filepath.FromSlash(name))
	}
	a, errA := read(work)
	b, errB := read(project)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// describeMade lists new files by the folder at the top of the copy they are
// in, naming the one most likely wanted in each.
func describeMade(made []string, files map[string]fileStamp) string {
	type group struct {
		folder, best string
		count        int
	}
	// better says whether a is more likely than b to be what was wanted: a
	// program before other files, then one higher up, then the larger.
	better := func(a, b string) bool {
		if p, q := isProgram(a), isProgram(b); p != q {
			return p
		}
		if d, e := strings.Count(a, "/"), strings.Count(b, "/"); d != e {
			return d < e
		}
		return files[a].size > files[b].size
	}
	var groups []*group
	byFolder := map[string]*group{}
	for _, name := range made {
		folder, _, nested := strings.Cut(name, "/")
		if nested {
			folder += "/"
		}
		g := byFolder[folder]
		if g == nil {
			g = &group{folder: folder, best: name}
			byFolder[folder], groups = g, append(groups, g)
		}
		g.count++
		if better(name, g.best) {
			g.best = name
		}
	}
	slices.SortStableFunc(groups, func(a, b *group) int {
		if p, q := isProgram(a.best), isProgram(b.best); p != q {
			if p {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.count, a.count)
	})
	var parts []string
	for i, g := range groups {
		if i == 4 {
			parts = append(parts, fmt.Sprintf("files in %d more places", len(groups)-i))
			break
		}
		text := g.best
		if size := files[g.best].size; size >= 1<<20 {
			text += fmt.Sprintf(" (%d MB)", size>>20)
		}
		if g.count > 1 {
			text += fmt.Sprintf(" and %d more in %s", g.count-1, g.folder)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "; ")
}

// someOf names the first n files and says how many more there are.
func someOf(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more files", strings.Join(names[:n], ", "), len(names)-n)
}
