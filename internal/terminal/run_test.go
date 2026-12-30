package terminal

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestChain(t *testing.T) {
	for _, c := range []struct {
		kind string
		in   []string
		want string
	}{
		{"zsh", []string{"npm test"}, "npm test"},
		{"bash", []string{"cd app", "npm install", "npm start"}, "cd app && npm install && npm start"},
		{"cmd", []string{"cd app", "npm start"}, "cd app && npm start"},
		{"pwsh", []string{"cd app", "npm start"}, "cd app && npm start"},
		{"pwsh", []string{"$env:PORT = 3000", "npm start"}, "$env:PORT = 3000; if ($?) { npm start }"},
		{"powershell", []string{"npm start"}, "npm start"},
		{"powershell", []string{"cd app", "npm install", "npm start"}, "cd app; if ($?) { npm install; if ($?) { npm start } }"},
		{"zsh", []string{`git commit -m "Grüße 👋"`}, `git commit -m "Grüße 👋"`},
	} {
		if got, err := chain(c.kind, c.in); err != nil || got != c.want {
			t.Errorf("%s %q: %q, %v; want %q", c.kind, c.in, got, err, c.want)
		}
	}
	// Anything that could do something other than what the user read.
	for _, bad := range [][]string{nil, {""}, {"  "}, {"dir\rdel x"}, {"dir\ndel x"}, {"dir\x1b[A"}, {"a\tb"}, {"dir \u202Ex led"}, {"dir\u200b"}, {"dir\u2028x"}, {"dir", ""}} {
		if got, err := chain("pwsh", bad); err == nil {
			t.Errorf("%q became %q", bad, got)
		}
	}
}

// shells are the ones this computer has.
func shells(t *testing.T) []string {
	names := []string{"bash", "zsh", "fish", "sh"}
	if runtime.GOOS == "windows" {
		names = []string{"pwsh.exe", "powershell.exe", "cmd.exe"}
	}
	var found []string
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		t.Skip("no shell here")
	}
	return found
}

// A prompt stays on its line, and what programs print ends theirs.
func TestAtPrompt(t *testing.T) {
	for printed, want := range map[string]bool{
		"": false, "Control-C\r\n": false, "Control-C\r\nPS C:\\x> ": true, "^C\r\nC:\\x>": true, "\r\n$ ": true,
		"Control-C\x1b[12;1H": false, "Control-C\x1b[12H": false, "Control-C\x1b[H": false, "Control-C\r\n\x1b[?25h": false, "Control-C\r\n   ": false,
		"\r\nPS C:\\x> \x1b[?25h": true, "\r\n\x1b[32mme\x1b[0m $ \x1b[12;40H": true, "\r\n> \x1b]0;title\x07": true,
	} {
		if atPrompt([]byte(printed)) != want {
			t.Errorf("%q", printed)
		}
	}
}

// Every shell runs a chain in order, stops it where a command fails, and
// refuses a command while a program runs in it.
func TestRunInEachShell(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(kindOf(sh), func(t *testing.T) {
			t.Parallel()
			var s Set
			if err := s.openWith(sh, "a", t.TempDir(), 200, 30); err != nil {
				t.Fatal(err)
			}
			con := s.get("a").con
			t.Cleanup(func() { s.CloseAll(); con.wait() }) // it holds on to the folder
			// What the shell shows of the typed line can't pass for what the
			// command prints, as each word is put together by the shell.
			word := func(a, b string) string {
				switch kindOf(sh) {
				case commandPrompt:
					return "echo " + a + "^" + b
				case newPowerShell, oldPowerShell:
					return "echo ('" + a + "' + '" + b + "')"
				}
				return "echo " + a + "''" + b
			}
			run := func(commands ...string) bool {
				t.Helper()
				ok, err := s.Run("a", commands)
				if err != nil {
					t.Fatal(err)
				}
				return ok
			}
			if !run("mkdir inner", "cd inner", word("first", "word")) {
				t.Fatal("a new shell is busy")
			}
			until(t, &s, "a", "firstword")
			if !run("cd nowhere-at-all", word("never", "seen")) || !run(word("second", "word")) {
				t.Fatal("busy after a command ended")
			}
			if text, _ := until(t, &s, "a", "secondword"); strings.Contains(text, "neverseen") {
				t.Fatalf("carried on after a failed command: %q", text)
			}

			wait := "sleep 30"
			if runtime.GOOS == "windows" {
				wait = "ping -n 30 127.0.0.1"
			}
			if !run(wait) {
				t.Fatal("busy before anything ran")
			}
			become := func(busy bool) {
				t.Helper()
				for end := time.Now().Add(10 * time.Second); con.busy() != busy; time.Sleep(50 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("busy stayed %v", !busy)
					}
				}
			}
			become(true)
			if run(word("not", "now")) {
				t.Fatal("typed into a running program")
			}
			// A program that is still starting can miss Ctrl+C, so press it again.
			for i := 0; i < 40 && con.busy(); i++ {
				if i%20 == 0 {
					_ = s.Write("a", "\x03")
				}
				time.Sleep(100 * time.Millisecond)
			}
			become(false)
			if !run(word("third", "word")) {
				t.Fatal("still busy")
			}
			if text, _ := until(t, &s, "a", "thirdword"); strings.Contains(text, "notnow") {
				t.Fatalf("ran what it refused: %q", text)
			}
		})
	}
	if _, err := new(Set).Run("gone", []string{"dir"}); err == nil {
		t.Fatal("ran in a closed terminal")
	}
}
