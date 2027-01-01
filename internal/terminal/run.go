package terminal

// Running a command the user clicked Run on, from one of the AI's replies.
// It is typed into the user's terminal the way they would type it, so they
// see it, and it stays in the shell's history. Nothing here runs by itself.

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

var errOdd = errors.New("This command has hidden characters in it, so it can't be run from here. Copy it instead, and check it before you run it.")

// The kinds of shell that need commands joined, or explained to the AI, in
// their own way. Any other shell goes by its program's name.
const (
	newPowerShell = "pwsh"
	oldPowerShell = "powershell" // the one that comes with Windows
	commandPrompt = "cmd"
)

// Kind is the shell that terminals here run, such as pwsh, cmd or zsh.
func Kind() string { return kindOf(shell()) }

func kindOf(path string) string {
	name := strings.ToLower(filepath.Base(path))
	return strings.TrimSuffix(name, ".exe")
}

// Name is that shell as the AI is told about it, with the word that marks its
// commands in a reply.
func Name() (name, fence string) {
	switch k := Kind(); k {
	case newPowerShell:
		return "PowerShell 7", "powershell"
	case oldPowerShell:
		return "Windows PowerShell 5.1, which has no &&", "powershell"
	case commandPrompt:
		return "Command Prompt", "cmd"
	default:
		return k, "bash"
	}
}

// Run types commands into a terminal and starts them, each once the one
// before it has worked. It gives false, and types nothing, while a program is
// running there, because that program would get the text.
func (s *Set) Run(id string, commands []string) (bool, error) {
	t := s.get(id)
	if t == nil {
		return false, errGone
	}
	line, err := chain(t.kind, commands)
	if err != nil {
		return false, err
	}
	if t.con.busy() {
		return false, nil
	}
	t.settle()
	return true, s.Write(id, line+"\r")
}

// Waiting says whether a shell waits for a command, going by what it printed.
// typed says that this is what it printed since a command was typed, which has
// to have left its own line by then.
func (s *Set) Waiting(id, printed string, typed bool) bool {
	t := s.get(id)
	if t == nil || !atPrompt([]byte(printed)) || t.con.busy() {
		return false
	}
	return !typed || strings.Contains(lineStart.ReplaceAllString(printed, "\n"), "\n")
}

// Plain leaves out the signs that colour text and move the cursor.
func Plain(printed string) string { return escapes.ReplaceAllString(printed, "") }

const (
	quietFor  = 100 * time.Millisecond
	settleFor = 5 * time.Second
)

// settle waits until the shell shows its prompt again after the user pressed
// Ctrl+C. The program that ran is gone a little before that, and PowerShell
// throws away what is typed in between. With every core busy, as while a model
// answers on the processor, a command typed at once was lost 4 times out of 4.
// A prompt that ends its line can't be told from output, so the wait has an end.
func (t *session) settle() {
	for end := time.Now().Add(settleFor); ; time.Sleep(20 * time.Millisecond) {
		t.mu.Lock()
		if !t.stopped || t.ended || t.closed || time.Now().After(end) || atPrompt(t.after) && time.Since(t.printed) > quietFor {
			t.stopped, t.after = false, nil
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
	}
}

var (
	lineStart = regexp.MustCompile(`\x1b\[(?:\d*(?:;1?)?)?H`) // the cursor put at the start of a line
	escapes   = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

// atPrompt says whether the last line printed has something on it, as a prompt
// does while it waits. Programs end theirs.
func atPrompt(printed []byte) bool {
	s := escapes.ReplaceAllString(lineStart.ReplaceAllString(string(printed), "\n"), "")
	s = strings.TrimRight(s, " ")
	return s != "" && !strings.HasSuffix(s, "\n") && !strings.HasSuffix(s, "\r")
}

// chain writes commands as one line for a kind of shell. One line means the
// shell never starts half of it, and no program can swallow what follows.
func chain(kind string, commands []string) (string, error) {
	if len(commands) == 0 {
		return "", errOdd
	}
	for _, c := range commands {
		// A line break or an escape code would do something else than the
		// text the user saw, and format characters can hide or reorder text.
		if strings.TrimSpace(c) == "" || strings.ContainsFunc(c, func(r rune) bool {
			return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
		}) {
			return "", errOdd
		}
	}
	last := len(commands) - 1
	assigns := slices.ContainsFunc(commands[:last], func(c string) bool { return strings.HasPrefix(c, "$") })
	if kind != oldPowerShell && !(kind == newPowerShell && assigns) {
		return strings.Join(commands, " && "), nil
	}
	// The PowerShell that comes with Windows has no &&, and the new one
	// doesn't take a line such as $env:PORT = 3000 in front of it.
	line := commands[last]
	for i := last - 1; i >= 0; i-- {
		line = commands[i] + "; if ($?) { " + line + " }"
	}
	return line, nil
}
