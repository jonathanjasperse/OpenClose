package terminal

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// until reads a terminal until it has printed want, or ended.
func until(t *testing.T, s *Set, id, want string) (string, bool) {
	t.Helper()
	type result struct {
		text  string
		ended bool
	}
	done := make(chan result, 1)
	go func() {
		var b strings.Builder
		for {
			out, err := s.Read(id, "")
			b.WriteString(out.Text)
			if err != nil || out.Ended || (want != "" && strings.Contains(b.String(), want)) {
				done <- result{b.String(), out.Ended}
				return
			}
		}
	}()
	select {
	case r := <-done:
		return r.text, r.ended
	case <-time.After(15 * time.Second):
		t.Fatalf("never saw %q", want)
		return "", false
	}
}

// A real shell starts in the folder, runs what is typed and ends.
func TestShell(t *testing.T) {
	t.Setenv("OPENCLOSE_SECRET", "hidden")
	var s Set
	defer s.CloseAll()
	dir := t.TempDir()
	if err := s.Open("a", dir, 100, 30); err != nil {
		t.Fatal(err)
	}
	env, exit := "echo \"<$OPENCLOSE_SECRET>\" done-$((40+2))\r", "exit 3\r"
	if runtime.GOOS == "windows" {
		env = "echo \"<$env:OPENCLOSE_SECRET> done-$(40+2)\"\r"
	}
	if err := s.Write("a", env); err != nil {
		t.Fatal(err)
	}
	if text, _ := until(t, &s, "a", "done-42"); !strings.Contains(text, "<>") || strings.Contains(text, "hidden") {
		t.Fatalf("printed %q", text)
	}
	if err := s.Resize("a", 60, 20); err != nil {
		t.Fatal(err)
	}
	if err := s.Write("a", exit); err != nil {
		t.Fatal(err)
	}
	if _, ended := until(t, &s, "a", ""); !ended {
		t.Fatal("didn't end")
	}
	if out, _ := s.Read("a", ""); !out.Ended || out.Code != 3 {
		t.Fatalf("ended with %+v", out)
	}
	s.Close("a")
	if _, err := s.Read("a", ""); err == nil {
		t.Fatal("read a closed terminal")
	}
}

// A terminal that moves to another window tells the old one, and what it
// prints from then on, or while nobody shows it, all goes to the new one.
func TestAttachMovesATerminal(t *testing.T) {
	var s Set
	defer s.CloseAll()
	if err := s.Open("a", t.TempDir(), 100, 30); err != nil {
		t.Fatal(err)
	}
	say := func(n string) {
		t.Helper()
		cmd := "echo said-$((" + n + "))\r"
		if runtime.GOOS == "windows" {
			cmd = "echo \"said-$(" + n + ")\"\r"
		}
		if err := s.Write("a", cmd); err != nil {
			t.Fatal(err)
		}
	}
	say("40+1")
	until(t, &s, "a", "said-41")
	moved := make(chan bool, 1)
	go func() {
		for {
			out, err := s.Read("a", "")
			if err != nil || out.Moved || out.Ended {
				moved <- out.Moved
				return
			}
		}
	}()
	if err := s.Attach("a", "between"); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-moved:
		if !ok {
			t.Fatal("the old window wasn't told")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the old window is still reading")
	}
	say("40+2")
	time.Sleep(time.Second) // printed while no window shows it
	if out, _ := s.Read("a", ""); !out.Moved || out.Text != "" {
		t.Fatalf("the old window was given %+v", out)
	}
	if err := s.Attach("a", ""); err != nil {
		t.Fatal(err)
	}
	until(t, &s, "a", "said-42")
}

// Closing a terminal ends a reader that is waiting for it.
func TestCloseEndsReading(t *testing.T) {
	var s Set
	if err := s.Open("a", t.TempDir(), 0, 0); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, s.CloseAll)
	if _, ended := until(t, &s, "a", "\x00never"); !ended && s.get("a") != nil {
		t.Fatal("still open")
	}
}

func TestWholeKeepsCharactersTogether(t *testing.T) {
	for _, c := range []struct {
		b string
		n int
	}{{"", 0}, {"abc", 3}, {"é", 2}, {"a\xc3", 1}, {"a\xf0\x9f\x98", 1}, {"😀", 4}, {"a\xff", 2}} {
		if n := whole([]byte(c.b)); n != c.n {
			t.Errorf("%q: %d, want %d", c.b, n, c.n)
		}
	}
}

// Ctrl+C stops the program that is running and leaves the shell.
func TestCtrlC(t *testing.T) {
	var s Set
	defer s.CloseAll()
	if err := s.Open("a", t.TempDir(), 100, 30); err != nil {
		t.Fatal(err)
	}
	run, after := "sleep 60\r", "echo back-$((40+2))\r"
	if runtime.GOOS == "windows" {
		run, after = "ping -n 60 127.0.0.1\r", "echo \"back-$(40+2)\"\r"
	}
	_ = s.Write("a", "echo ready-$(40+1)\r")
	until(t, &s, "a", "ready-")
	_ = s.Write("a", run)
	time.Sleep(1500 * time.Millisecond)
	_ = s.Write("a", "\x03")
	time.Sleep(300 * time.Millisecond)
	_ = s.Write("a", after)
	began := time.Now()
	until(t, &s, "a", "back-42")
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("the program ran on for %v", took)
	}
}
