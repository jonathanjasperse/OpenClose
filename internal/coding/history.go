package coding

// The undo history. Before the AI changes a file, the change is written down
// here with the file's content before and after, grouped by the reply that
// made it. A reply's changes can then be undone, and redone, for as long as
// the files still look the way the AI left them. A file someone changed since
// is left alone. Everything lives under files/history, so Delete my data
// clears it.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openclose/internal/paths"
	"openclose/internal/store"
)

// keep is how many replies stay undoable. Older ones are forgotten. (A
// variable so a test can lower it.)
var keep = 200

func historyDir() string { return paths.Sub("files", "history") }

// Step is one file change.
type Step struct {
	Seq     int64    `json:"seq"`
	Project string   `json:"project"`
	Path    string   `json:"path"`   // slash path inside the project
	Shown   string   `json:"shown"`  // the path as the chat shows it
	Kind    string   `json:"kind"`   // create, edit, delete, or move and move-out for the two ends of a move
	Before  string   `json:"before"` // hash of the content before, "" when there was no file
	After   string   `json:"after"`  // hash after, "" when the file was removed
	Mode    uint32   `json:"mode"`
	Dirs    []string `json:"dirs,omitempty"` // folders the change made, outermost first
	Undone  bool     `json:"undone,omitempty"`
}

// batch is one reply's changes, kept in files/history/<reply ID>/ with a copy
// of each version of each file, named by its hash.
type batch struct {
	ID    string    `json:"id"`
	Chat  string    `json:"chat"`
	Time  time.Time `json:"time"`
	Steps []Step    `json:"steps"`
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

var lastSeq int64

// nextSeq orders every change, across replies and chats. Call with changeMu held.
func nextSeq() int64 {
	lastSeq = max(lastSeq+1, time.Now().UnixNano())
	return lastSeq
}

func loadBatch(id string) (*batch, error) {
	data, err := os.ReadFile(filepath.Join(historyDir(), id, "batch.json"))
	if err != nil {
		return nil, err
	}
	var b batch
	if err := json.Unmarshal(data, &b); err != nil || b.ID != id {
		return nil, errors.New("unreadable history")
	}
	return &b, nil
}

func (b *batch) save() error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	dir := filepath.Join(historyDir(), b.ID)
	tmp := filepath.Join(dir, "batch.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "batch.json"))
}

// loadAll reads every reply's changes, oldest first.
func loadAll() []*batch {
	var out []*batch
	items, _ := os.ReadDir(historyDir())
	for _, item := range items {
		if !validID.MatchString(item.Name()) {
			continue
		}
		if b, err := loadBatch(item.Name()); err == nil {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// prune forgets the oldest replies beyond keep.
func prune() {
	all := loadAll()
	for i := 0; i < len(all)-keep; i++ {
		_ = os.RemoveAll(filepath.Join(historyDir(), all[i].ID))
	}
}

// forgetHistory drops the changes made in one project, after its link is gone.
func forgetHistory(project string) {
	changeMu.Lock()
	defer changeMu.Unlock()
	for _, b := range loadAll() {
		kept := make([]Step, 0, len(b.Steps))
		for _, st := range b.Steps {
			if st.Project != project {
				kept = append(kept, st)
			}
		}
		if len(kept) == len(b.Steps) {
			continue
		}
		dir := filepath.Join(historyDir(), b.ID)
		if len(kept) == 0 {
			_ = os.RemoveAll(dir)
			continue
		}
		b.Steps = kept
		if b.save() != nil {
			continue
		}
		tidy(dir, kept)
	}
}

// tidy removes the stored file versions no remaining step can use.
func tidy(dir string, steps []Step) {
	needed := map[string]bool{}
	for _, st := range steps {
		for _, h := range []string{st.Before, st.After} {
			if h != "" {
				needed[h] = true
			}
		}
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, item := range items {
		name := item.Name()
		if name == "batch.json" || strings.HasSuffix(name, ".tmp") || needed[name] {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// record writes a change down before it is made, with both versions of the
// file (nil for no file). Call with changeMu held. The returned drop takes
// the step back out if the change then fails.
func record(reply, chat string, st Step, before, after *string) (drop func(), err error) {
	if !validID.MatchString(reply) {
		return nil, errors.New("missing reply")
	}
	b, err := loadBatch(reply)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Join(historyDir(), reply), 0o700); err != nil {
			return nil, err
		}
		b = &batch{ID: reply, Chat: chat, Time: time.Now()}
		defer prune()
	} else if err != nil {
		return nil, err
	}
	for _, text := range []*string{before, after} {
		if text == nil {
			continue
		}
		blob := filepath.Join(historyDir(), reply, hashOf(*text))
		if _, err := os.Stat(blob); err == nil {
			continue
		}
		if err := os.WriteFile(blob, []byte(*text), 0o600); err != nil {
			return nil, err
		}
	}
	if before != nil {
		st.Before = hashOf(*before)
	}
	if after != nil {
		st.After = hashOf(*after)
	}
	st.Seq = nextSeq()
	b.Steps = append(b.Steps, st)
	if err := b.save(); err != nil {
		return nil, err
	}
	n := len(b.Steps)
	return func() {
		if b.Steps = b.Steps[:n-1]; len(b.Steps) == 0 {
			_ = os.RemoveAll(filepath.Join(historyDir(), reply))
		} else {
			_ = b.save()
		}
	}, nil
}

// Outcome says what an undo or redo did.
type Outcome struct {
	// Done is false when Also other replies would have to change too and
	// the caller hasn't agreed to that yet. Nothing was changed then.
	Done bool `json:"done"`
	Also int  `json:"also,omitempty"`
	// Kept lists files left as they were because they changed since.
	Kept []string `json:"kept,omitempty"`
}

func key(st Step) string { return st.Project + "\x00" + st.Path }

// together finds the replies that must change along with the target. Undoing
// a reply also undoes later changes to the same files, since they were made
// on top of it. Redoing one first redoes earlier undone changes to them.
func together(all []*batch, target *batch, redo bool) []*batch {
	in := map[*batch]bool{target: true}
	for grew := true; grew; {
		grew = false
		// For undo, the earliest change still in place per file; for redo,
		// the latest undone one.
		bound := map[string]int64{}
		for b := range in {
			for _, st := range b.Steps {
				if st.Undone != redo {
					continue
				}
				if v, ok := bound[key(st)]; !ok || (!redo && st.Seq < v) || (redo && st.Seq > v) {
					bound[key(st)] = st.Seq
				}
			}
		}
		for _, b := range all {
			if in[b] {
				continue
			}
			for _, st := range b.Steps {
				if v, ok := bound[key(st)]; ok && st.Undone == redo && ((!redo && st.Seq > v) || (redo && st.Seq < v)) {
					in[b] = true
					grew = true
					break
				}
			}
		}
	}
	var out []*batch
	for _, b := range all {
		if in[b] {
			out = append(out, b)
		}
	}
	return out
}

// Undo takes back a reply's changes to project files, or puts them back with
// redo. If later (or for redo, earlier) replies changed the same files, they
// go with it, but only when all is true: otherwise nothing changes and the
// outcome says how many more there are.
func Undo(id string, redo, all bool) (Outcome, error) {
	changeMu.Lock()
	defer changeMu.Unlock()
	batches := loadAll()
	var target *batch
	for _, b := range batches {
		if b.ID == id {
			target = b
		}
	}
	if target == nil {
		return Outcome{}, errors.New("These changes are no longer in the history, so they can't be undone.")
	}
	set := together(batches, target, redo)
	if len(set) > 1 && !all {
		return Outcome{Also: len(set) - 1}, nil
	}
	type ref struct {
		b *batch
		i int
	}
	var steps []ref
	for _, b := range set {
		for i, st := range b.Steps {
			if st.Undone != redo {
				continue
			}
			steps = append(steps, ref{b, i})
		}
	}
	// Undo newest first, redo oldest first.
	sort.Slice(steps, func(i, j int) bool {
		a, b := steps[i].b.Steps[steps[i].i].Seq, steps[j].b.Steps[steps[j].i].Seq
		return (a > b) != redo
	})
	out := Outcome{Done: true}
	seen := map[string]bool{}
	for _, r := range steps {
		st := &r.b.Steps[r.i]
		if !apply(r.b.ID, st, redo) && !seen[st.Shown] {
			seen[st.Shown] = true
			out.Kept = append(out.Kept, st.Shown)
		}
	}
	var errs []error
	for _, b := range set {
		errs = append(errs, b.save())
	}
	if err := errors.Join(errs...); err != nil {
		return out, errors.New("The files were changed, but the history couldn't be updated. Check your free space.")
	}
	return out, nil
}

// apply takes one change back (or puts it back) if the file is still as the
// change left it. A file already in the wanted state counts as done.
func apply(reply string, st *Step, redo bool) bool {
	dir, err := Directory(st.Project)
	if err != nil {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	path := filepath.FromSlash(st.Path)
	from, to := st.After, st.Before
	if redo {
		from, to = st.Before, st.After
	}
	now, ok := current(root, path)
	if !ok {
		return false
	}
	if now != to {
		if now != from {
			return false // changed since: leave it alone
		}
		if to == "" {
			if root.Remove(path) != nil {
				return false
			}
			if !redo {
				// Undoing a new file also removes the folders made for it,
				// when nothing else has been put in them.
				for i := len(st.Dirs) - 1; i >= 0; i-- {
					_ = root.Remove(filepath.FromSlash(st.Dirs[i]))
				}
			}
		} else {
			text, err := os.ReadFile(filepath.Join(historyDir(), reply, to))
			if err != nil || hashOf(string(text)) != to || save(root, path, string(text), fs.FileMode(st.Mode)) != nil {
				return false
			}
		}
	}
	st.Undone = !redo
	return true
}

// current is the hash of a file as it is now, "" when there is no file. It is
// false when the path can't be checked (a folder now, or unreadable).
func current(root *os.Root, path string) (string, bool) {
	info, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if info.Size() > 64<<20 {
		return "changed", true
	}
	file, err := root.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// save writes a whole file through a temporary file beside it, so a failure
// never leaves half a file. Missing folders are made.
func save(root *os.Root, path, text string, mode fs.FileMode) error {
	parent := filepath.Dir(path)
	if err := root.MkdirAll(parent, 0o777); err != nil {
		return err
	}
	tmp := filepath.Join(parent, ".openclose-"+store.NewID())
	file, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(tmp, path)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

// Entry is one reply's changes, for the history list and the chat.
type Entry struct {
	ID    string      `json:"id"` // the reply's message ID
	Chat  string      `json:"chat"`
	Title string      `json:"title"` // the chat's title, filled in by the app
	Time  time.Time   `json:"time"`
	State string      `json:"state"` // done, undone or partly
	Files []EntryFile `json:"files"`
}

// EntryFile is one file a reply changed, once however often it changed it.
type EntryFile struct {
	Project string `json:"project"`
	Path    string `json:"path"`           // as the chat shows it
	Kind    string `json:"kind"`           // create, edit, delete or move
	From    string `json:"from,omitempty"` // where a moved file was
	Undone  bool   `json:"undone"`
}

// History lists the replies whose changes can be undone or redone, newest first.
func History() []Entry {
	changeMu.Lock()
	batches := loadAll()
	changeMu.Unlock()
	out := []Entry{}
	for i := len(batches) - 1; i >= 0; i-- {
		b := batches[i]
		e := Entry{ID: b.ID, Chat: b.Chat, Time: b.Time}
		at := map[string]int{}
		undone := 0
		from := "" // where the file of the next move step came from
		for _, st := range b.Steps {
			if st.Undone {
				undone++
			}
			j, ok := at[st.Shown]
			if st.Kind == "move-out" {
				// A move is listed once, at the file's new place. A file this
				// reply had already changed at the old place is gone from it.
				from = st.Shown
				if ok {
					e.Files[j].Kind = "delete"
					e.Files[j].Undone = e.Files[j].Undone && st.Undone
				}
				continue
			}
			if !ok {
				j = len(e.Files)
				at[st.Shown] = j
				e.Files = append(e.Files, EntryFile{Project: st.Project, Path: st.Shown, Kind: st.Kind, Undone: true})
				if st.Kind == "move" {
					e.Files[j].From = from
				}
			}
			f := &e.Files[j]
			// As in the chat: a new file stays new through later edits, a
			// removal wins, and a removed file brought back counts as edited.
			switch {
			case st.Kind == "delete":
				f.Kind = "delete"
			case f.Kind == "delete":
				f.Kind = "edit"
			}
			f.Undone = f.Undone && st.Undone
		}
		switch undone {
		case 0:
			e.State = "done"
		case len(b.Steps):
			e.State = "undone"
		default:
			e.State = "partly"
		}
		if len(e.Files) > 0 {
			out = append(out, e)
		}
	}
	return out
}

// parentOf is the folder part of a slash path, "." at the top.
func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return "."
}

// Undone says whether the user has undone a reply's changes since: "all",
// "some", or "" when they are all still in place or there were none.
func Undone(reply string) string {
	if !validID.MatchString(reply) {
		return ""
	}
	b, err := loadBatch(reply)
	if err != nil {
		return ""
	}
	n := 0
	for _, st := range b.Steps {
		if st.Undone {
			n++
		}
	}
	switch {
	case n == 0:
		return ""
	case n == len(b.Steps):
		return "all"
	}
	return "some"
}
