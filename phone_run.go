package main

// Commands from a coding reply that the user runs from the paired phone. It is
// off until the user turns it on in Settings on the computer. The phone can't
// write a command of its own: it only names one that a saved reply of that chat
// shows, which is looked up here again. Each runs in a terminal of its own in
// the project folder, with the user's rights, like the Run button here. The AI
// has no way to any of this, and never sees what a command prints.

import (
	"errors"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

var (
	errRunOff  = errors.New("To run commands from here, open Settings in OpenClose on the computer and turn on “Run commands from your phone” under Android phone.")
	errRunGone = errors.New("This command's output is no longer there. Run it again.")
)

const (
	maxPhoneRuns   = 4       // at once, in all chats
	maxPhoneOutput = 1 << 18 // what is kept of what a command printed
)

type phoneRuns struct {
	mu    sync.Mutex
	chats map[string]*phoneRun // the last one of each chat
}

type phoneRun struct {
	terminal, project string
	command           string // as the phone shows it
	cols, rows        int

	state           string // "starting", "running", "done" or "stopped"
	problem         string
	stopping, ended bool
	out             string
	cut             int // how much of the start was let go of
	printed         time.Time
	gone            chan struct{} // closed when nobody wants it any more
}

func (r *phoneRun) active() bool { return r.state == "starting" || r.state == "running" }

// phoneRunView is what the phone's list of chats says about a run.
type phoneRunView struct {
	Command string `json:"command"`
	State   string `json:"state"`
}

// phoneRunState tells the phone whether it may run commands, which shell reads
// them, and what it ran.
func (a *App) phoneRunState() map[string]any {
	p := &a.phoneRan
	p.mu.Lock()
	defer p.mu.Unlock()
	chats := map[string]phoneRunView{}
	for id, r := range p.chats {
		chats[id] = phoneRunView{r.command, r.state}
	}
	return map[string]any{"on": a.store.Settings().PhoneCommands, "windows": runtime.GOOS == "windows", "chats": chats}
}

func (a *App) runRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /run", endpoint(a.phoneRunCommand))
	mux.HandleFunc("POST /output", endpoint(a.phoneRunOutput))
	mux.HandleFunc("POST /endrun", endpoint(a.phoneEndRun))
}

type runRequest struct {
	ID       string   `json:"id"`      // the chat
	Message  string   `json:"message"` // the reply the command is in
	Commands []string `json:"commands"`
	Project  string   `json:"project"`
	Cols     int      `json:"cols"`
	Rows     int      `json:"rows"`
	Replace  bool     `json:"replace"` // stop the one that is running
}

func (a *App) phoneRunCommand(q runRequest) (any, error) {
	if !a.store.Settings().PhoneCommands {
		return nil, errRunOff
	}
	if !phoneID.MatchString(q.ID) {
		return nil, errors.New("Choose a chat.")
	}
	c, err := a.store.GetChat(q.ID)
	if err != nil || !c.Coding {
		return nil, errors.New("Commands can only be run from a coding chat. Reopen the chat and try again.")
	}
	i := slices.IndexFunc(c.Messages, func(m store.Message) bool { return m.ID == q.Message && m.Role == "assistant" })
	if i < 0 || !suggested(c.Messages[i].Content, q.Commands, runtime.GOOS == "windows") {
		return nil, errors.New("This command isn't in the reply on your computer. Reopen the chat and try again.")
	}
	if !slices.Contains(c.Folders, q.Project) {
		return nil, errors.New("Choose a project folder this chat works in, so the command runs in the right place.")
	}
	dir, err := coding.Directory(q.Project)
	if err != nil {
		return nil, err
	}

	p := &a.phoneRan
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.chats[q.ID]; old != nil {
		if old.active() && !q.Replace {
			return nil, errors.New("Another command from this chat is still running. Stop it first.")
		}
		a.dropRunLocked(q.ID)
	}
	if len(p.chats) >= maxPhoneRuns {
		// One that is finished makes room. Its output goes with it.
		for id, r := range p.chats {
			if !r.active() {
				a.dropRunLocked(id)
				break
			}
		}
		if len(p.chats) >= maxPhoneRuns {
			return nil, errors.New("Four commands from your phone are running. Stop one first.")
		}
	}
	r := &phoneRun{terminal: "phone-" + store.NewID(), project: q.Project, command: strings.Join(q.Commands, "\n"),
		cols: min(max(q.Cols, 20), 200), rows: min(max(q.Rows, 5), 100), state: "starting", gone: make(chan struct{})}
	if err := a.terminals.Open(r.terminal, dir, r.cols, r.rows); err != nil {
		return nil, err
	}
	if p.chats == nil {
		p.chats = map[string]*phoneRun{}
	}
	p.chats[q.ID] = r
	go a.hearRun(r)
	go a.tendRun(q.ID, r, q.Commands)
	return true, nil
}

// hearRun keeps what the terminal prints.
func (a *App) hearRun(r *phoneRun) {
	_ = a.terminals.Attach(r.terminal, "phone")
	for {
		out, err := a.terminals.Read(r.terminal, "phone")
		if err != nil || out.Moved {
			return
		}
		a.phoneRan.mu.Lock()
		r.out += out.Text
		r.printed = time.Now()
		if extra := len(r.out) - maxPhoneOutput; extra > 0 {
			// From a new line on, so that no character or colour is cut in two.
			if n := strings.IndexByte(r.out[extra:], '\n'); n >= 0 {
				extra += n + 1
			}
			r.out, r.cut = strings.Clone(r.out[extra:]), r.cut+extra
		}
		if out.Ended && r.active() {
			r.state = "done"
		}
		a.phoneRan.mu.Unlock()
		if out.Ended {
			a.phoneRefresh()
			return
		}
	}
}

// tendRun types the commands once the shell is ready for them, and then keeps
// track of whether they are still running.
func (a *App) tendRun(chatID string, r *phoneRun, commands []string) {
	p := &a.phoneRan
	typed := -1 // how much had been printed when they were typed
	waiting := func() bool {
		p.mu.Lock()
		text, quiet := r.out[min(max(typed-r.cut, 0), len(r.out)):], time.Since(r.printed)
		p.mu.Unlock()
		return quiet > 400*time.Millisecond && a.terminals.Waiting(r.terminal, text, typed >= 0)
	}
	pause := func(d time.Duration) bool {
		select {
		case <-r.gone:
			return false
		case <-time.After(d):
			return true
		}
	}
	// If an unusual shell never seems ready, they are typed anyway: it reads
	// them when it gets there.
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end) && !waiting(); {
		if !pause(100 * time.Millisecond) {
			return
		}
	}
	p.mu.Lock()
	if r.state != "starting" { // stopped, or switched off
		p.mu.Unlock()
		return
	}
	typed = r.cut + len(r.out)
	p.mu.Unlock()
	ran, err := a.terminals.Run(r.terminal, commands)
	if err == nil && !ran {
		err = errors.New("The terminal on your computer was still busy starting, so the command didn't run. Try again.")
	}
	p.mu.Lock()
	if r.state == "starting" {
		r.state = "running"
	}
	if err != nil {
		r.state, r.problem = "done", err.Error()
	}
	p.mu.Unlock()
	a.phoneRefresh()
	if err != nil {
		return
	}
	_ = a.store.CommandRan(chatID, commands) // it ran, even if that can't be noted
	if a.ctx != nil {
		a.emit("phone-ran", map[string]string{"chat": chatID, "command": r.command})
	}
	for pause(700 * time.Millisecond) {
		now := "running"
		if waiting() {
			now = "done"
		}
		p.mu.Lock()
		was := r.state
		if was != "stopped" {
			if r.state = now; now == "done" && r.stopping {
				a.stopRunLocked(r)
			}
		}
		changed := r.state != was
		p.mu.Unlock()
		if changed {
			a.phoneRefresh()
		}
	}
}

func (a *App) phoneRunOutput(q struct {
	ID    string `json:"id"`
	After int    `json:"after"` // how much of it the phone has
}) (any, error) {
	if !a.store.Settings().PhoneCommands {
		return nil, errRunOff
	}
	p := &a.phoneRan
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.chats[q.ID]
	if r == nil {
		return nil, errRunGone
	}
	from := q.After
	if end := r.cut + len(r.out); from < r.cut || from > end {
		from = r.cut // it starts over
	}
	return map[string]any{"run": r.terminal, "text": r.out[from-r.cut:], "from": from, "next": r.cut + len(r.out), "state": r.state, "problem": r.problem,
		"command": r.command, "cols": r.cols, "rows": r.rows}, nil
}

// phoneEndRun stops a command, as Ctrl+C does, or forgets one and its output.
func (a *App) phoneEndRun(q struct {
	ID     string `json:"id"`
	Forget bool   `json:"forget"`
}) (any, error) {
	p := &a.phoneRan
	p.mu.Lock()
	defer p.mu.Unlock()
	defer a.phoneRefresh()
	r := p.chats[q.ID]
	switch {
	case r == nil:
	case q.Forget:
		a.dropRunLocked(q.ID)
	case r.state == "starting":
		a.stopRunLocked(r)
	case r.state == "running" && !r.stopping:
		r.stopping = true
		_ = a.terminals.Write(r.terminal, "\x03")
		// A program that doesn't listen to that ends with its terminal.
		time.AfterFunc(3*time.Second, func() {
			p.mu.Lock()
			if r.active() {
				a.stopRunLocked(r)
			}
			p.mu.Unlock()
			a.phoneRefresh()
		})
	}
	return true, nil
}

// stopRunLocked ends a run and its terminal. What it printed stays.
func (a *App) stopRunLocked(r *phoneRun) {
	r.state = "stopped"
	a.endRunLocked(r)
}

func (a *App) endRunLocked(r *phoneRun) {
	if !r.ended {
		r.ended = true
		close(r.gone)
		a.terminals.Close(r.terminal)
	}
}

func (a *App) dropRunLocked(chatID string) {
	if r := a.phoneRan.chats[chatID]; r != nil {
		a.endRunLocked(r)
		delete(a.phoneRan.chats, chatID)
	}
}

// endPhoneRuns ends the runs of a chat or in a project, or all of them when
// neither is given.
func (a *App) endPhoneRuns(chatID, project string) {
	p := &a.phoneRan
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, r := range p.chats {
		if chatID == "" && project == "" || id == chatID || project != "" && r.project == project {
			a.dropRunLocked(id)
		}
	}
}

var (
	anyFence     = []string{"bash", "sh", "shell", "zsh", "console", "terminal", "shellsession", "shell-session"}
	promptFence  = []string{"cmd", "bat", "batch", "dos"}
	windowsFence = append([]string{"powershell", "pwsh", "ps1", "ps", "posh"}, promptFence...)

	fenceLine   = regexp.MustCompile("^(`{3,}|~{3,})\\s*([^\\s`]*)")
	commentLine = regexp.MustCompile(`(?i)^(?:#[^!]|#$|::|rem\b)`)
	promptSign  = regexp.MustCompile(`^(?:[$>]\s+|PS(?: [^>]*)?>\s*)`)
	commentEnd  = regexp.MustCompile(`^\s+#`)
)

// suggested says whether a reply shows these commands, one after the other, in
// one block of commands. It reads a block as frontend/src/lib/commands.ts does
// to make the Run button.
func suggested(reply string, commands []string, windows bool) bool {
	if len(commands) == 0 || len(commands) > 50 || slices.Contains(commands, "") {
		return false
	}
	fence, lang := "", ""
	var found []string
	line, more := "", false
	match := func() bool {
		for i := 0; i+len(commands) <= len(found); i++ {
			if slices.EqualFunc(found[i:i+len(commands)], commands, sameCommand) {
				return true
			}
		}
		return false
	}
	for _, raw := range strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n") {
		text := strings.TrimSpace(strings.ReplaceAll(raw, "\t", "  "))
		if fence == "" {
			if m := fenceLine.FindStringSubmatch(text); m != nil && !strings.Contains(text[len(m[1]):], "`") {
				fence, lang = m[1], strings.ToLower(m[2])
				found, line, more = nil, "", false
			}
			continue
		}
		if strings.HasPrefix(text, fence) && strings.Trim(text, fence[:1]) == "" {
			if match() {
				return true
			}
			fence = ""
			continue
		}
		if !slices.Contains(anyFence, lang) && !(windows && slices.Contains(windowsFence, lang)) {
			continue
		}
		if text == "" || !more && commentLine.MatchString(text) {
			continue
		}
		if !more {
			text = promptSign.ReplaceAllString(text, "")
		}
		var rest string
		if rest, more = goesOn(text, lang); more {
			line += rest
			continue
		}
		found = append(found, strings.TrimSpace(line+text))
		line = ""
	}
	return fence != "" && match() // the reply ended inside the block
}

// goesOn gives a line as it joins the next one, if it does.
func goesOn(text, lang string) (string, bool) {
	sign := "\\"
	onWindows := slices.Contains(windowsFence, lang)
	if slices.Contains(promptFence, lang) {
		sign = "^"
	} else if onWindows {
		sign = "`"
	}
	if before, ok := strings.CutSuffix(text, sign); ok && (sign != "\\" || !strings.HasSuffix(before, "\\")) {
		return strings.TrimSpace(before) + " ", true
	}
	if before, ok := strings.CutSuffix(text, " \\"); ok {
		return strings.TrimSpace(before) + " ", true
	}
	if strings.HasSuffix(text, "|") || strings.HasSuffix(text, "&&") || onWindows && strings.HasSuffix(text, ",") {
		return text + " ", true
	}
	return "", false
}

// sameCommand compares a line of a reply with a command. The button leaves out
// a comment after the command.
func sameCommand(line, command string) bool {
	rest, ok := strings.CutPrefix(line, command)
	return ok && (rest == "" || commentEnd.MatchString(rest) && strings.Count(command, `"`)%2 == 0 && strings.Count(command, "'")%2 == 0)
}
