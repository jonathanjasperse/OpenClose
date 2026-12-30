// Package agent has what agent mode can do that other chats can't: find any
// file on this computer, and the tools for that, for email and for contacts.
//
// Files are only ever looked at where they are. Nothing here changes, moves or
// deletes one, and no list of them is kept: every search looks afresh.
package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"openclose/internal/drive"
	"openclose/internal/paths"
)

// File is one that a search found.
type File struct {
	Path    string
	Size    int64
	Changed time.Time
	score   int
}

// Finder looks for files. The zero value looks everywhere it may.
type Finder struct {
	// Off are more folders to stay out of, such as the one Drive uses.
	Off func() []string
	// Home and Drives are where to look. Tests set them.
	Home   string
	Drives []string
}

// Found is what a search gave, best match first.
type Found struct {
	Files []File
	// Close says no name had every word, and these are the nearest.
	Close bool
	// Elsewhere says the folder that was named had none, and these are from
	// other places.
	Elsewhere bool
	// Cut says there wasn't time to look everywhere.
	Cut bool
	// Recent are the newest documents, for when no name fits at all: what was
	// asked about may be in one that is called something else. Those in a
	// folder with one of the words in its name come first.
	Recent []File
}

const (
	mostFiles   = 8
	lookFor     = 20 * time.Second
	lookWorkers = 8
)

var errNoFile = errors.New("no such file")

func (f *Finder) home() string {
	if f.Home != "" {
		return f.Home
	}
	home, _ := os.UserHomeDir()
	return home
}

func (f *Finder) drives() []string {
	if f.Home != "" {
		return f.Drives
	}
	return otherDrives()
}

// places are the folders people keep files in, by the names they call them.
func (f *Finder) places() map[string]string {
	home := f.home()
	out := map[string]string{}
	for name, dir := range map[string]string{"downloads": "Downloads", "desktop": "Desktop", "documents": "Documents", "pictures": "Pictures", "music": "Music", "videos": videoFolder} {
		out[name] = filepath.Join(home, dir)
		if f.Home == "" {
			if moved := knownFolder(name); moved != "" {
				out[name] = moved
			}
		}
	}
	for also, name := range map[string]string{"download": "downloads", "document": "documents", "photos": "pictures", "images": "pictures", "movies": "videos", "songs": "music"} {
		out[also] = out[name]
	}
	out["home"] = home
	return out
}

// off says whether a file or folder by this name is one to stay out of: hidden
// ones, programs' own, and those that hold keys. top is true for what is
// directly on a drive or in the home folder.
func off(name string, dir, top bool) bool {
	low := strings.ToLower(name)
	if strings.HasPrefix(low, ".") || strings.HasPrefix(low, "$") || strings.HasPrefix(low, "~$") {
		return true
	}
	if !dir {
		switch low {
		case "id_rsa", "id_ed25519", "id_ecdsa", "wallet.dat", "logins.json", "key4.db", "desktop.ini", "thumbs.db":
			return true
		}
		switch filepath.Ext(low) {
		case ".pem", ".key", ".pfx", ".p12", ".ppk", ".jks", ".keystore", ".kdb", ".kdbx", ".gpg":
			return true
		}
		return strings.HasPrefix(low, "ntuser.")
	}
	switch low {
	case "appdata", "node_modules", "__pycache__", "site-packages", "venv":
		return true
	}
	return top && systemFolders[low]
}

// own are the app's folders and any others that are never looked in.
func (f *Finder) own() []string {
	dirs := []string{paths.DataDir(), paths.ResourcesDir(), paths.RunsDir()}
	if f.Off != nil {
		dirs = append(dirs, f.Off()...)
	}
	var out []string
	for _, d := range dirs {
		if d != "" {
			out = append(out, clean(d))
		}
	}
	return out
}

// clean is a path in one spelling, to compare with others.
func clean(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return fold(filepath.Clean(p))
}

func inside(p string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool {
		return p == d || strings.HasPrefix(p, strings.TrimSuffix(d, string(filepath.Separator))+string(filepath.Separator))
	})
}

// roots are the tops of what may be looked through.
func (f *Finder) roots() []string { return append([]string{f.home()}, f.drives()...) }

// allowed checks a path however it was come by: it has to be a plain file in a
// place the search looks in too, after any links in it are followed.
func (f *Finder) allowed(p string) (File, error) {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return File{}, errNoFile
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return File{}, errNoFile
	}
	if inside(fold(real), f.own()) {
		return File{}, errNoFile
	}
	for _, root := range f.roots() {
		r, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(r, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		for i, part := range parts {
			if off(part, i < len(parts)-1, i == 0) {
				return File{}, errNoFile
			}
		}
		if hidden(info) {
			return File{}, errNoFile
		}
		return File{Path: real, Size: info.Size(), Changed: info.ModTime()}, nil
	}
	return File{}, errNoFile
}

// Name is a path as the model and the user see it: from the home folder on,
// or in full, always with forward slashes.
func (f *Finder) Name(p string) string {
	for _, home := range []string{f.home(), realOf(f.home())} {
		if rel, err := filepath.Rel(home, p); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(p)
}

func realOf(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// Words that say nothing about a file's name.
var small = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an the my our your this that these file files called named name titled of for from in on with and or to about some any one it " +
		"latest newest recent last new most find") {
		small[w] = true
	}
}

// kindWords are words for a kind of file rather than a part of its name.
var kindWords = map[string]string{
	"photo": "image", "photos": "image", "picture": "image", "pictures": "image", "image": "image", "images": "image", "pic": "image", "screenshot": "image",
	"video": "video", "videos": "video", "movie": "video", "clip": "video",
	"song": "audio", "songs": "audio", "audio": "audio", "recording": "audio", "music": "audio",
	"spreadsheet": "sheet", "spreadsheets": "sheet", "excel": "sheet", "presentation": "slides", "slides": "slides", "powerpoint": "slides", "deck": "slides",
	"document": "document", "documents": "document", "doc": "document", "word": "document", "zip": "archive", "archive": "archive",
}

func split(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// wanted are the words of a search that a name has to have.
func wanted(q string) []string {
	var out []string
	for _, w := range split(q) {
		if !small[w] && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// score says how well a file fits the words: 0 when none is in it. all is
// whether every word is.
func score(p string, words []string) (points int, all bool) {
	name := filepath.Base(p)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	have := split(name)
	flat := strings.Join(have, " ")
	folders := ""
	if len(words) > 0 {
		up := filepath.Dir(p)
		folders = strings.Join(split(filepath.Base(filepath.Dir(up))+" "+filepath.Base(up)), " ")
	}
	hits := 0
	for _, w := range words {
		switch {
		case slices.Contains(have, w):
			points += 10
		case strings.Contains(flat, w):
			points += 7
		case kindWords[w] != "" && (drive.Kind(name) == kindWords[w] || w == "document" && drive.Kind(name) == "pdf"):
			points += 4
		case strings.Contains(folders, w):
			points += 3
		default:
			continue
		}
		hits++
	}
	if hits == 0 {
		return 0, len(words) == 0
	}
	if slices.Equal(split(stem), words) {
		points += 12
	}
	return points, hits == len(words)
}

// list keeps the best files a search has seen.
type list struct {
	mu    sync.Mutex
	files []File
}

func better(a, b File) int {
	return cmp.Or(cmp.Compare(b.score, a.score), b.Changed.Compare(a.Changed), cmp.Compare(a.Path, b.Path))
}

func (l *list) add(f File) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.files = append(l.files, f); len(l.files) > 400 {
		l.trim(mostFiles)
	}
}

func (l *list) trim(n int) []File {
	slices.SortFunc(l.files, better)
	l.files = slices.CompactFunc(l.files, func(a, b File) bool { return a.Path == b.Path })
	l.files = l.files[:min(n, len(l.files))]
	return l.files
}

// walk goes through folders, several at a time, and gives each file to see.
// It reports false if it was stopped before the end.
func (f *Finder) walk(ctx context.Context, dirs, skip []string, see func(path string, e fs.DirEntry)) bool {
	own := f.own()
	seen := map[string]bool{}
	for _, d := range skip {
		seen[clean(d)] = true
	}
	tops := map[string]bool{}
	for _, r := range f.roots() {
		tops[clean(r)] = true
	}
	var mu sync.Mutex
	ready := sync.NewCond(&mu)
	todo, busy := []string{}, 0
	for _, d := range dirs {
		if c := clean(d); !seen[c] && !inside(c, own) {
			todo = append(todo, realOf(d))
		}
	}
	stop := context.AfterFunc(ctx, func() { mu.Lock(); ready.Broadcast(); mu.Unlock() })
	defer stop()
	var wg sync.WaitGroup
	for range lookWorkers {
		wg.Go(func() {
			for {
				mu.Lock()
				for len(todo) == 0 && busy > 0 && ctx.Err() == nil {
					ready.Wait()
				}
				if len(todo) == 0 || ctx.Err() != nil {
					mu.Unlock()
					return
				}
				// The oldest first: what is near the top is what people name.
				dir := todo[0]
				todo = todo[1:]
				key := fold(filepath.Clean(dir))
				if seen[key] {
					mu.Unlock()
					continue
				}
				seen[key] = true
				busy++
				mu.Unlock()
				var more []string
				items, _ := os.ReadDir(dir) // one this user can't open is passed by
				for _, e := range items {
					if ctx.Err() != nil {
						break
					}
					if off(e.Name(), e.IsDir(), tops[key]) {
						continue
					}
					p := filepath.Join(dir, e.Name())
					switch {
					case e.IsDir():
						if info, err := e.Info(); err == nil && !hidden(info) && !inside(fold(p), own) {
							more = append(more, p)
						}
					case e.Type().IsRegular():
						see(p, e)
					}
				}
				mu.Lock()
				todo = append(todo, more...)
				busy--
				ready.Broadcast()
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return ctx.Err() == nil
}

// folder finds the folder a person means by a name such as downloads,
// Documents/Taxes or D:\Photos, or gives "".
func (f *Finder) folder(name string) string {
	name = strings.TrimSpace(strings.Trim(strings.TrimSpace(name), "\"'`"))
	if name == "" {
		return ""
	}
	name = strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(name), "~"), "./")
	if len(name) == 2 && name[1] == ':' {
		name += "/"
	}
	if p := filepath.FromSlash(name); filepath.IsAbs(p) {
		if info, err := os.Stat(p); err == nil && info.IsDir() && f.mayLook(p) {
			return p
		}
		return ""
	}
	places := f.places()
	first, rest, _ := strings.Cut(strings.Trim(name, "/"), "/")
	if !filepath.IsLocal(filepath.FromSlash(cmp.Or(rest, "."))) {
		return ""
	}
	key := strings.Join(wanted(strings.TrimSuffix(strings.ToLower(first), " folder")), " ")
	if key == "" && !small[strings.ToLower(first)] {
		key = strings.ToLower(first)
	}
	if dir := places[key]; dir != "" {
		if p := filepath.Join(dir, filepath.FromSlash(rest)); isDir(p) && f.mayLook(p) {
			return p
		}
	}
	for _, base := range []string{places["home"], places["documents"], places["desktop"], places["downloads"]} {
		if p := filepath.Join(base, filepath.FromSlash(strings.Trim(name, "/"))); filepath.IsLocal(filepath.FromSlash(strings.Trim(name, "/"))) && isDir(p) && f.mayLook(p) {
			return p
		}
	}
	return ""
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// mayLook says whether a folder is one the search goes into by itself.
func (f *Finder) mayLook(dir string) bool {
	real := realOf(dir)
	if inside(fold(real), f.own()) {
		return false
	}
	for _, root := range f.roots() {
		rel, err := filepath.Rel(realOf(root), real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if rel == "." {
			return true
		}
		return !slices.ContainsFunc(strings.Split(rel, string(filepath.Separator)), func(part string) bool { return off(part, true, false) }) &&
			!off(strings.Split(rel, string(filepath.Separator))[0], true, true)
	}
	return false
}

// Find looks for files whose names have the words of query, first in the
// folder that was named or the usual ones, then everywhere. Without words it
// gives the newest files.
func (f *Finder) Find(ctx context.Context, query, in string) Found {
	ctx, cancel := context.WithTimeout(ctx, lookFor)
	defer cancel()
	words := wanted(query)
	dir := f.folder(in)
	if in != "" && dir == "" {
		// Not a folder this can find: its name may still be part of the path.
		for _, w := range wanted(in) {
			if w != "folder" && !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	places := f.places()
	usual := []string{places["downloads"], places["desktop"], places["documents"], places["pictures"], places["videos"], places["music"]}
	var papers []string
	for _, d := range usual[:3] {
		papers = append(papers, clean(d))
	}
	var whole, some, recent list
	see := func(p string, e fs.DirEntry) {
		points, all := score(p, words)
		if !all && points < 7 { // a word in the name is worth 7, one in its folder's less
			if paper(p) && inside(fold(p), papers) {
				if info, err := e.Info(); err == nil && !hidden(info) {
					recent.add(File{Path: p, Size: info.Size(), Changed: info.ModTime(), score: points})
				}
			}
			return
		}
		info, err := e.Info()
		if err != nil || hidden(info) {
			return
		}
		item := File{Path: p, Size: info.Size(), Changed: info.ModTime(), score: points}
		if all {
			whole.add(item)
		} else {
			some.add(item)
		}
	}
	first := usual
	if dir != "" {
		first = []string{dir}
	} else if len(words) == 0 {
		first = usual[:4]
	}
	done := f.walk(ctx, first, nil, see)
	if got := whole.trim(mostFiles); len(got) > 0 || len(words) == 0 {
		return Found{Files: got, Cut: !done}
	}
	if done {
		done = f.walk(ctx, f.roots(), first, see)
	}
	if got := whole.trim(mostFiles); len(got) > 0 {
		return Found{Files: got, Elsewhere: dir != "", Cut: !done}
	}
	return Found{Files: some.trim(5), Close: true, Cut: !done, Recent: recent.trim(mostFiles)}
}

// paper says whether a file is one that people write or get sent, to read.
func paper(p string) bool {
	switch drive.Kind(filepath.Base(p)) {
	case "document", "pdf", "sheet", "slides":
		return true
	}
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".txt" || ext == ".md"
}

// Several is the error when a name could mean more than one file.
type Several struct{ Files []File }

func (e *Several) Error() string { return "more than one file has that name" }

// Resolve finds the one file a model means: by the path a search gave, or by
// its name. known are files that were already spoken of, which come first.
func (f *Finder) Resolve(ctx context.Context, ref string, known []string) (File, error) {
	ref = strings.TrimSpace(strings.Trim(strings.TrimSpace(ref), "\"'`<>"))
	ref = strings.TrimPrefix(strings.TrimPrefix(ref, "file:///"), "~/")
	if ref == "" {
		return File{}, errNoFile
	}
	p := filepath.FromSlash(filepath.ToSlash(ref))
	if !filepath.IsAbs(p) {
		// "Downloads" may be a folder that was moved away from home.
		first, rest, more := strings.Cut(filepath.ToSlash(p), "/")
		if dir := f.places()[strings.ToLower(first)]; more && dir != "" && filepath.IsLocal(filepath.FromSlash(rest)) {
			if file, err := f.allowed(filepath.Join(dir, filepath.FromSlash(rest))); err == nil {
				return file, nil
			}
		}
		if filepath.IsLocal(p) {
			p = filepath.Join(f.home(), p)
		}
	}
	if file, err := f.allowed(p); err == nil {
		return file, nil
	}
	name := filepath.Base(p)
	same := func(q string) bool { return strings.EqualFold(filepath.Base(q), name) }
	for _, k := range slices.Backward(known) {
		if same(k) {
			if file, err := f.allowed(k); err == nil {
				return file, nil
			}
		}
	}
	found := f.Find(ctx, name, "")
	if found.Close {
		return File{}, errNoFile
	}
	files := found.Files
	if exact := slices.DeleteFunc(slices.Clone(files), func(x File) bool { return !same(x.Path) }); len(exact) > 0 {
		files = exact
	}
	if len(files) != 1 {
		return File{}, &Several{files}
	}
	return files[0], nil
}

// Size is a file's size in words.
func Size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// Lines lists files the way the model reads them.
func (f *Finder) Lines(files []File) string {
	var b strings.Builder
	for i, x := range files {
		fmt.Fprintf(&b, "%d. %s (%s, %s)\n", i+1, f.Name(x.Path), Size(x.Size), x.Changed.Format("2 Jan 2006"))
	}
	return b.String()
}

// Tell puts what a search found in words for the model.
func (f *Finder) Tell(found Found, query, in string) string {
	what := "that name"
	if q := strings.TrimSpace(query); q != "" {
		what = fmt.Sprintf("%q", q)
	}
	where := ""
	if in = strings.TrimSpace(in); in != "" {
		where = " in " + in
	}
	cut := ""
	if found.Cut {
		cut = " There wasn't time to look everywhere: name the folder to look further."
	}
	switch {
	case len(found.Files) == 0 && len(found.Recent) > 0:
		return "No file matches " + what + where + "." + cut + " Its name may say something else. These are the user's newest documents:\n" + f.Lines(found.Recent) +
			"If one of them could be it, open it with open_file now. If not, ask the user."
	case len(found.Files) == 0:
		return "No file matches " + what + where + "." + cut + " Its name may say something else: try again with another word, such as the kind of document it is. If that finds nothing either, ask the user."
	case found.Close:
		return "No file matches " + what + where + "." + cut + " The nearest names are:\n" + f.Lines(found.Files) + "If none is it, ask the user."
	case found.Elsewhere:
		return "Nothing" + where + " matches " + what + ", but these do:\n" + f.Lines(found.Files) + thenOpen
	case wanted(query) == nil:
		return "The newest files" + where + ":\n" + f.Lines(found.Files)
	}
	return "Best match first:\n" + f.Lines(found.Files) + thenOpen + cut
}

// thenOpen is said after what was found. Without it, a small model tells the
// user about the file and asks whether to open it.
const thenOpen = "To answer a question from one of them, open it with open_file now."
