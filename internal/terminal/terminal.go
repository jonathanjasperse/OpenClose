// Package terminal runs the user's own terminal in the side panel of coding
// mode. It is an ordinary shell with the user's full rights, exactly like one
// opened outside the app. Only the interface reaches it: the user types in it,
// or clicks Run on a command in a reply. The AI's commands run in the sandbox
// in internal/coding. The phone can only have such a command run in a terminal of
// its own, once the user allows that (phone_run.go in the root).
package terminal

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxOpen   = 12
	maxHeld   = 1 << 20 // output kept while the interface catches up
	maxOutput = 1 << 16 // output given at a time
)

var (
	errGone = errors.New("This terminal has closed. Open a new one.")
	errMany = errors.New("Too many terminals are open. Close one first.")
	errOpen = errors.New("The terminal couldn't be started. Try again, or restart OpenClose.")
)

// console is one shell and the pseudo terminal it runs in.
type console interface {
	io.Reader // ends when the shell does
	io.Writer
	resize(cols, rows int) error
	// busy says whether the shell is running a program, which would get
	// what is typed.
	busy() bool
	// wait gives the shell's exit code once it has ended.
	wait() int
	// close ends the shell. Read ends soon after.
	close()
}

// Set is the terminals that are open.
type Set struct {
	mu   sync.Mutex
	open map[string]*session
}

type session struct {
	con  console
	kind string // the shell, see Kind

	mu     sync.Mutex
	more   *sync.Cond // held changed, or the session ended
	held   []byte
	ended  bool // no more output will come
	code   int
	closed bool   // the user closed it
	reader string // who shows it now, see Attach

	// Since the user pressed Ctrl+C, see settle.
	stopped bool
	after   []byte    // the end of what was printed since
	printed time.Time // and when
}

// Output is what a terminal printed since the last time it was asked.
type Output struct {
	Text  string `json:"text"`
	Ended bool   `json:"ended"` // the shell has ended, and this is the last of it
	Code  int    `json:"code"`
	Moved bool   `json:"moved"` // another window shows the terminal now
}

// Open starts a shell in dir. id is the caller's name for it.
func (s *Set) Open(id, dir string, cols, rows int) error {
	return s.openWith(shell(), id, dir, cols, rows)
}

func (s *Set) openWith(sh, id, dir string, cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[string]*session{}
	}
	if s.open[id] != nil {
		return nil
	}
	if len(s.open) >= maxOpen {
		return errMany
	}
	cols, rows = fit(cols, rows)
	con, err := start(sh, dir, cols, rows)
	if err != nil {
		return errOpen
	}
	t := &session{con: con, kind: kindOf(sh)}
	t.more = sync.NewCond(&t.mu)
	s.open[id] = t
	go t.pump()
	return nil
}

// fit keeps the size to one a terminal can have, even before the panel has
// been laid out.
func fit(cols, rows int) (int, int) {
	return min(max(cols, 20), 500), min(max(rows, 5), 300)
}

// pump keeps what the shell prints until the interface takes it. When the
// interface falls behind, the shell waits, as in any terminal.
func (t *session) pump() {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.con.Read(buf)
		t.mu.Lock()
		for len(t.held) >= maxHeld && !t.closed {
			t.more.Wait()
		}
		if !t.closed {
			t.held = append(t.held, buf[:n]...)
		}
		if t.stopped && n > 0 {
			t.after = append(t.after, buf[:n]...)
			t.after = t.after[max(0, len(t.after)-1024):]
			t.printed = time.Now()
		}
		t.more.Broadcast()
		t.mu.Unlock()
		if err != nil {
			break
		}
	}
	code := t.con.wait()
	t.con.close()
	t.mu.Lock()
	t.ended, t.code = true, code
	t.more.Broadcast()
	t.mu.Unlock()
}

func (s *Set) get(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open[id]
}

// Attach makes reader the one that gets what the terminal prints. A Read that
// waits for another reader ends with Moved, and nothing printed is lost when
// a terminal moves to another window.
func (s *Set) Attach(id, reader string) error {
	t := s.get(id)
	if t == nil {
		return errGone
	}
	t.mu.Lock()
	t.reader = reader
	t.more.Broadcast()
	t.mu.Unlock()
	return nil
}

// Read waits until the terminal prints something or ends, and gives it.
func (s *Set) Read(id, reader string) (Output, error) {
	t := s.get(id)
	if t == nil {
		return Output{}, errGone
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for whole(t.held) == 0 && !t.ended && !t.closed && t.reader == reader {
		t.more.Wait()
	}
	if t.reader != reader && !t.closed {
		return Output{Moved: true}, nil
	}
	n := whole(t.held)
	if t.ended || t.closed {
		n = min(len(t.held), maxOutput)
	}
	out := Output{Text: strings.ToValidUTF8(string(t.held[:n]), "\uFFFD")}
	t.held = append(t.held[:0:0], t.held[n:]...)
	out.Ended = (t.ended || t.closed) && len(t.held) == 0
	out.Code = t.code
	t.more.Broadcast()
	return out, nil
}

// whole is how much of b can be given now without cutting a character in two.
func whole(b []byte) int {
	n := min(len(b), maxOutput)
	for i := 1; i <= min(n, utf8.UTFMax-1); i++ {
		if c := b[n-i]; utf8.RuneStart(c) {
			if !utf8.FullRune(b[n-i : n]) {
				return n - i
			}
			break
		}
	}
	return n
}

// Write types text into the terminal.
func (s *Set) Write(id, text string) error {
	t := s.get(id)
	if t == nil {
		return errGone
	}
	if strings.Contains(text, "\x03") {
		t.mu.Lock()
		t.stopped, t.after = true, nil
		t.mu.Unlock()
	}
	if _, err := io.WriteString(t.con, text); err != nil {
		return errGone
	}
	return nil
}

// Resize tells the shell how many columns and rows are on screen.
func (s *Set) Resize(id string, cols, rows int) error {
	t := s.get(id)
	if t == nil {
		return nil
	}
	cols, rows = fit(cols, rows)
	return t.con.resize(cols, rows)
}

// Close ends a terminal and what is running in it.
func (s *Set) Close(id string) {
	s.mu.Lock()
	t := s.open[id]
	delete(s.open, id)
	s.mu.Unlock()
	if t != nil {
		t.end()
	}
}

func (t *session) end() {
	t.mu.Lock()
	t.closed = true
	t.held = nil
	t.more.Broadcast()
	t.mu.Unlock()
	t.con.close()
}

// CloseAll ends every terminal, when the app closes.
func (s *Set) CloseAll() {
	s.mu.Lock()
	open := s.open
	s.open = nil
	s.mu.Unlock()
	for _, t := range open {
		t.end()
	}
}

// environment is the user's own, without what the app set for itself.
func environment(extra ...string) []string {
	var env []string
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		if name = strings.ToUpper(name); strings.HasPrefix(name, "OPENCLOSE_") || strings.HasPrefix(name, "WEBVIEW2_") {
			continue
		}
		env = append(env, v)
	}
	return append(env, extra...)
}
