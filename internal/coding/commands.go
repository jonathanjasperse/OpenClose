package coding

// The commands the AI ran in a chat, for the side panel to show: what it ran,
// what that prints while it runs, and how it ended. They are kept in memory
// only. The panel shows them and nothing more: it can't type in them.

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	keepCommands = 40       // how many a chat keeps
	showOutput   = 16 << 10 // how much of what each printed, the newest part
)

// CommandLog is one chat's commands. A nil one keeps nothing.
type CommandLog struct {
	mu   sync.Mutex
	n    int // goes up with every change
	last int // the newest command's ID
	list []*shownCommand
}

// Command is a command of the AI's as the panel shows it.
type Command struct {
	ID     int    `json:"id"`
	Where  string `json:"where"` // the project and the folder in it, e.g. shop/frontend
	Text   string `json:"text"`
	Output string `json:"output"`
	// State is running, done, stopped with the reply, slow for one that ran
	// out of time, or closed for an app the AI was finished with.
	State   string  `json:"state"`
	Code    int     `json:"code"` // the exit code, once done
	Seconds float64 `json:"seconds"`
}

// Commands is what changed since the panel last asked.
type Commands struct {
	N    int       `json:"n"`
	List []Command `json:"list"`
}

type shownCommand struct {
	Command
	log     *CommandLog
	n       int     // the change that touched it last
	out     *output // while it runs
	seen    int64   // how much of out is in Output
	started time.Time
}

// begin adds a command that has just started, printing to out.
func (l *CommandLog) begin(where, text string, out *output) *shownCommand {
	if l == nil {
		l = &CommandLog{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last++
	l.n++
	c := &shownCommand{Command: Command{ID: l.last, Where: where, Text: text, State: "running"}, log: l, n: l.n, out: out, started: time.Now()}
	l.list = append(l.list, c)
	if extra := len(l.list) - keepCommands; extra > 0 {
		l.list = append([]*shownCommand(nil), l.list[extra:]...)
	}
	return c
}

// end says how the command ended. Only the first time counts.
func (c *shownCommand) end(state string, code int) {
	c.log.mu.Lock()
	defer c.log.mu.Unlock()
	if c.State != "running" {
		return
	}
	c.look()
	c.State, c.Code, c.Seconds, c.out = state, code, time.Since(c.started).Seconds(), nil
	c.log.n++
	c.n = c.log.n
}

// look takes over what the command printed since the last look.
func (c *shownCommand) look() {
	if c.out == nil {
		return
	}
	text, total := c.out.newest(showOutput)
	if total != c.seen {
		c.Output, c.seen = cleanOutput(text), total
		c.log.n++
		c.n = c.log.n
	}
}

// Since gives the commands that changed after change number after, whole.
func (l *CommandLog) Since(after int) Commands {
	out := Commands{List: []Command{}}
	if l == nil {
		return out
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.list {
		if c.look(); c.n > after {
			out.List = append(out.List, c.Command)
		}
	}
	out.N = l.n
	return out
}

// where names a folder of the copy the way the user knows it.
func (b *box) where(dir string) string {
	rel, err := filepath.Rel(b.work, dir)
	if err != nil || rel == "." {
		return b.name
	}
	return b.name + "/" + strings.ReplaceAll(rel, string(filepath.Separator), "/")
}
