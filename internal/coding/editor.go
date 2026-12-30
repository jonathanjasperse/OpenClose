package coding

// The code editor window shows the files of one project and lets the user
// change them by hand. It follows the same rules as the AI: it stays inside
// the folder, and never lists or opens version history, secrets, dependency
// folders or links.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"openclose/internal/store"
)

const (
	// maxTreeItems is how many files and folders the editor lists.
	maxTreeItems = 20000
	// maxEditable is the largest file the editor shows as text.
	maxEditable = 5 << 20
	// maxPicture is the largest picture the editor shows.
	maxPicture = 10 << 20
)

// TreeItem is a file or folder in a project, for the editor's file list.
type TreeItem struct {
	Path string `json:"path"` // inside the project, with / between folders
	Dir  bool   `json:"dir,omitempty"`
}

// Tree is everything the editor lists for a project.
type Tree struct {
	Items []TreeItem `json:"items"`
	More  bool       `json:"more"` // the project holds more than the list does
}

// SearchHit is one line in a file that holds the editor's search text.
type SearchHit struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`   // starts at 1
	Column int    `json:"column"` // starts at 1, in characters
	Text   string `json:"text"`   // the line around the match
}

// SearchResults are the matches of one search in a project.
type SearchResults struct {
	Hits []SearchHit `json:"hits"`
	More bool        `json:"more"` // the project holds more matches than are listed
}

const (
	// maxSearchHits is how many matching lines one search lists.
	maxSearchHits = 200
	// maxSearchBytes is how much text one search reads before it stops.
	maxSearchBytes = 64 << 20
	// maxSearchLine is how much of a matching line is shown.
	maxSearchLine = 240
)

// SearchProject looks through the project's text files for lines holding
// query, ignoring letter case, and lists them in name order. It searches
// what the editor shows, leaving out what ListTree leaves out.
func SearchProject(id, query string) (SearchResults, error) {
	out := SearchResults{Hits: []SearchHit{}}
	query = strings.TrimSpace(query)
	if query == "" {
		return out, nil
	}
	dir, err := Directory(id)
	if err != nil {
		return SearchResults{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return SearchResults{}, missing
	}
	defer root.Close()
	low := strings.ToLower(query)
	var scanned int64
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if path == "." || err != nil {
			return nil // a folder that can't be read holds nothing to find
		}
		name := entry.Name()
		hidden := excluded(name) || strings.HasPrefix(name, ".openclose-") // half-saved files
		if entry.IsDir() {
			if hidden || dependencyDir(root, path, name) {
				return fs.SkipDir
			}
			return nil
		}
		// Links, and things that are neither files nor folders, stay out.
		if hidden || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() > maxEditable {
			return nil
		}
		if scanned+info.Size() > maxSearchBytes {
			out.More = true
			return fs.SkipAll
		}
		file, err := root.Open(filepath.FromSlash(path))
		if err != nil {
			return nil
		}
		// Peek at the start first: binaries (builds, images, archives) hold
		// NUL bytes early, and reading them whole made a search crawl.
		head := make([]byte, 8192)
		n, _ := io.ReadFull(file, head)
		head = head[:n]
		if bytes.IndexByte(head, 0) >= 0 {
			file.Close()
			return nil
		}
		rest, err := io.ReadAll(io.LimitReader(file, maxEditable+1))
		file.Close()
		data := append(head, rest...)
		if err != nil || len(data) > maxEditable {
			return nil
		}
		text, ok := asText(data)
		if !ok {
			return nil // not text, so it can't match
		}
		scanned += info.Size()
		for i, line := range strings.Split(text, "\n") {
			at := strings.Index(strings.ToLower(line), low)
			if at < 0 {
				continue
			}
			if len(out.Hits) >= maxSearchHits {
				out.More = true
				return fs.SkipAll
			}
			col := min(at, len(line))
			out.Hits = append(out.Hits, SearchHit{
				Path:   path,
				Line:   i + 1,
				Column: utf8.RuneCountInString(line[:col]) + 1,
				Text:   strings.TrimSpace(shorten(line, col, maxSearchLine)),
			})
		}
		return nil
	})
	if err != nil {
		return SearchResults{}, missing
	}
	return out, nil
}

// FileView is a file as the editor shows it.
type FileView struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`              // text, picture, binary or large
	Text    string `json:"text,omitempty"`    // lines end in \n whatever the file uses
	Picture string `json:"picture,omitempty"` // a data URL
	Size    int64  `json:"size"`
	Version string `json:"version,omitempty"` // changes whenever the file does
}

// Saved is what came of saving a file from the editor.
type Saved struct {
	Version string `json:"version"`
	// Changed means the file changed on disk since the editor loaded it, so
	// nothing was written.
	Changed bool `json:"changed"`
}

var (
	cantOpen = errors.New("This file can't be opened here.")
	gone     = errors.New("This file is no longer there. It may have been moved, renamed or deleted.")
)

// ListTree lists a project's files and folders, in the order a walk finds
// them. What the AI may not see is left out, and so are links.
func ListTree(id string) (Tree, error) {
	dir, err := Directory(id)
	if err != nil {
		return Tree{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Tree{}, missing
	}
	defer root.Close()
	t := Tree{Items: []TreeItem{}}
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if path == "." {
			return err
		}
		if err != nil {
			return nil // a folder that can't be read is listed empty
		}
		name := entry.Name()
		hidden := excluded(name) || strings.HasPrefix(name, ".openclose-") // half-saved files
		if entry.IsDir() && (hidden || dependencyDir(root, path, name)) {
			return fs.SkipDir
		}
		// Links, and things that are neither files nor folders, stay out.
		if hidden || (!entry.IsDir() && !entry.Type().IsRegular()) {
			return nil
		}
		if len(t.Items) >= maxTreeItems {
			t.More = true
			return fs.SkipAll
		}
		t.Items = append(t.Items, TreeItem{Path: path, Dir: entry.IsDir()})
		return nil
	})
	if err != nil {
		return Tree{}, missing
	}
	return t, nil
}

// editorPath checks a path the editor asks for and gives it in the system's
// form. It must lie inside the project and pass through nothing the file
// list leaves out.
func editorPath(rel string) (string, error) {
	bad := "\x00\r\n"
	if runtime.GOOS == "windows" {
		bad += ":" // a colon names a hidden stream of a file
	}
	if rel == "" || rel == "." || !fs.ValidPath(rel) || strings.ContainsAny(rel, bad) || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", cantOpen
	}
	for _, part := range strings.Split(rel, "/") {
		if excluded(part) {
			return "", cantOpen
		}
	}
	return filepath.FromSlash(rel), nil
}

// openProject opens a project for the editor and checks the path in it.
func openProject(id, rel string) (*os.Root, string, error) {
	p, err := editorPath(rel)
	if err != nil {
		return nil, "", err
	}
	dir, err := Directory(id)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", missing
	}
	return root, p, nil
}

// ReadFile gives a file for the editor: its text, or a picture, or why it
// can't be shown.
func ReadFile(id, rel string) (FileView, error) {
	root, p, err := openProject(id, rel)
	if err != nil {
		return FileView{}, err
	}
	defer root.Close()
	info, err := root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return FileView{}, gone
	}
	if err != nil || !info.Mode().IsRegular() {
		return FileView{}, cantOpen
	}
	v := FileView{Path: rel, Size: info.Size(), Kind: "large"}
	if info.Size() > max(maxEditable, maxPicture) {
		return v, nil
	}
	file, err := root.Open(p)
	if err != nil {
		return FileView{}, errors.New("This file couldn't be read. Another program may be using it.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, max(maxEditable, maxPicture)+1))
	if err != nil {
		return FileView{}, errors.New("This file couldn't be read. Another program may be using it.")
	}
	sum := sha256.Sum256(data)
	v.Size, v.Version = int64(len(data)), hex.EncodeToString(sum[:])
	if text, ok := asText(data); ok {
		if len(data) > maxEditable {
			v.Version = ""
			return v, nil
		}
		v.Kind, v.Text = "text", text
		return v, nil
	}
	kind := http.DetectContentType(data)
	if strings.HasPrefix(kind, "image/") && len(data) <= maxPicture {
		v.Kind, v.Picture = "picture", "data:"+kind+";base64,"+base64.StdEncoding.EncodeToString(data)
		return v, nil
	}
	v.Kind, v.Version = "binary", ""
	return v, nil
}

// asText gives a file's text with its lines ending in \n, when the file is
// text: UTF-8 with no zero bytes. A byte order mark is left out.
func asText(data []byte) (string, bool) {
	data = bytes.TrimPrefix(data, bom)
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", false
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n"), true
}

var bom = []byte{0xEF, 0xBB, 0xBF}

// FileVersion is the version of a file as it is now, "" when it is gone or
// can't be read. The editor compares it with the version it loaded to see
// whether the file changed on disk, as it does when the AI edits it.
func FileVersion(id, rel string) string {
	root, p, err := openProject(id, rel)
	if err != nil {
		return ""
	}
	defer root.Close()
	v, _ := current(root, p)
	return v
}

// SaveFile writes what the user typed in the editor over a file. version is
// the file's version when the editor loaded it. When the file has changed
// since, perhaps because the AI edited it, nothing is written unless force
// is true, so no one's work is lost by accident. Lines end the way the file
// on disk ends them, and a byte order mark is kept.
func SaveFile(id, rel, text, version string, force bool) (Saved, error) {
	return saveByHand(id, rel, text, version, force, false)
}

// SaveFromPhone is SaveFile for the phone's editor. A slip is easy on a small
// screen, so what it replaces goes into the undo history first, and nothing
// is saved when that fails.
func SaveFromPhone(id, rel, text, version string, force bool) (Saved, error) {
	return saveByHand(id, rel, text, version, force, true)
}

func saveByHand(id, rel, text, version string, force, keep bool) (Saved, error) {
	root, p, err := openProject(id, rel)
	if err != nil {
		return Saved{}, err
	}
	defer root.Close()
	changeMu.Lock() // so that no change of the AI's gets in between
	defer changeMu.Unlock()
	mode := fs.FileMode(0o644)
	info, err := root.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !force {
			return Saved{Changed: true}, nil
		}
	case err != nil || !info.Mode().IsRegular():
		return Saved{}, cantOpen
	default:
		mode = info.Mode()
	}
	now, ok := current(root, p)
	if !ok {
		return Saved{}, errors.New("This file couldn't be read. Another program may be using it.")
	}
	if now != version && !force {
		return Saved{Changed: true}, nil
	}
	if keep && (len(text) > maxText || info != nil && info.Size() > maxText) {
		return Saved{}, errors.New("This file is too big to change from the phone. Open it on the computer.")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var before *string
	if old, err := root.ReadFile(p); err == nil {
		whole := string(old)
		before = &whole
		if bytes.Contains(old, []byte("\r\n")) {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		if bytes.HasPrefix(old, bom) {
			text = string(bom) + text
		}
	}
	if len(text) > 4*maxEditable {
		return Saved{}, errors.New("This file is too big to save from here.")
	}
	drop := func() {}
	if keep && (before == nil || *before != text) {
		step := Step{Project: id, Path: rel, Shown: filepath.Base(root.Name()) + "/" + rel, Kind: "edit", Mode: uint32(mode.Perm())}
		if before == nil {
			step.Kind, step.Dirs = "create", missingDirs(root, rel)
		}
		if drop, err = record(phoneEdits(id), PhoneChat, step, before, &text); err != nil {
			return Saved{}, errors.New("OpenClose couldn't keep a copy for undo, so nothing was saved. Your computer may be out of space.")
		}
	}
	if err := save(root, p, text, mode); err != nil {
		drop()
		return Saved{}, errors.New("The file couldn't be saved. Check that it isn't open in another program and that there is free space, then try again.")
	}
	sum := sha256.Sum256([]byte(text))
	return Saved{Version: hex.EncodeToString(sum[:])}, nil
}

// PhoneChat stands for the chat in the undo history of what the user changed
// by hand on the phone.
const PhoneChat = "phone"

// byPhone is the entry in the undo history that saves from the phone go into:
// one for a while of working on a project, not one for each save.
var byPhone struct {
	project, id string
	last        time.Time
}

// phoneEdits gives that entry's ID. Call with changeMu held.
func phoneEdits(project string) string {
	b, err := loadBatch(byPhone.id)
	undone := err == nil && slices.ContainsFunc(b.Steps, func(st Step) bool { return st.Undone })
	if err != nil || undone || byPhone.project != project || time.Since(byPhone.last) > 20*time.Minute {
		byPhone.project, byPhone.id = project, store.NewID()
	}
	byPhone.last = time.Now()
	return byPhone.id
}

// Locate gives where a file or folder in a project is on disk, so it can be
// shown in the system's file manager.
func Locate(id, rel string) (string, error) {
	root, p, err := openProject(id, rel)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", gone
	}
	if err != nil || info.Mode()&fs.ModeSymlink != 0 {
		return "", cantOpen
	}
	return filepath.Join(root.Name(), p), nil
}

// Create makes a new empty file, or a folder when folder is true, in a
// project, with any missing folders on the way, as the editor's New file
// and New folder buttons do. rel may use / or \ between folders. It never
// replaces anything already there, and it refuses names the file list
// hides, so a new file can't land somewhere the AI and the editor keep out
// of. It gives the new item's path with / between folders.
func Create(id, rel string, folder bool) (string, error) {
	var parts []string
	for _, part := range strings.Split(strings.ReplaceAll(rel, `\`, "/"), "/") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return "", errors.New("Type a name first.")
	}
	for _, part := range parts {
		if excluded(part) || strings.HasPrefix(part, ".openclose-") {
			return "", errors.New("OpenClose keeps names like “" + part + "” hidden from the editor and the AI, so it can't make one here.")
		}
		if err := nameOK(part); err != nil {
			return "", err
		}
	}
	rel = strings.Join(parts, "/")
	root, p, err := openProject(id, rel)
	if err != nil {
		return "", errors.New("That name can't be used here. Try a different one.")
	}
	defer root.Close()
	// The folders on the way must be real folders the list shows: not a
	// file, a link or a dependency folder.
	for i := 1; i < len(parts); i++ {
		sub := filepath.Join(parts[:i]...)
		info, err := root.Lstat(sub)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil || !info.IsDir() {
			return "", errors.New("“" + parts[i-1] + "” isn't a folder, so nothing can be made inside it.")
		}
		if dependencyDir(root, strings.Join(parts[:i], "/"), parts[i-1]) {
			return "", errors.New("“" + parts[i-1] + "” holds downloaded packages, which the editor keeps out of. Choose another folder.")
		}
	}
	exists := errors.New("There's already something called “" + parts[len(parts)-1] + "” there. Choose another name.")
	if _, err := root.Lstat(p); err == nil {
		return "", exists
	}
	failed := errors.New("It couldn't be made. Check that the project folder is still there and that there is free space, then try again.")
	if parent := filepath.Dir(p); parent != "." {
		if err := root.MkdirAll(parent, 0o777); err != nil {
			return "", failed
		}
	}
	if folder {
		err = root.Mkdir(p, 0o777)
	} else {
		var file *os.File
		if file, err = root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666); err == nil {
			err = file.Close()
		}
	}
	switch {
	case errors.Is(err, fs.ErrExist):
		return "", exists
	case err != nil:
		return "", failed
	}
	return rel, nil
}

// nameOK refuses a file or folder name that can't be used on Windows, so a
// project stays usable wherever it is opened.
func nameOK(name string) error {
	if name == "." || name == ".." {
		return errors.New("That name can't be used. Choose another one.")
	}
	if strings.ContainsAny(name, `<>:"|?*`) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return errors.New(`A name can't contain any of these: < > : " | ? *`)
	}
	if strings.HasSuffix(name, ".") {
		return errors.New("A name can't end with a dot.")
	}
	base := strings.ToUpper(name)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return errors.New("“" + name + "” is a name Windows keeps for itself. Choose another one.")
	}
	return nil
}
