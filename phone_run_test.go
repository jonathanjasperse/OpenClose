package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

func TestPhoneRunsCommands(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := NewApp()
	defer a.search.Close()
	defer a.terminals.CloseAll()
	api := a.phoneAPI()
	post := func(route string, q any) (int, string) {
		t.Helper()
		body, _ := json.Marshal(q)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("POST", route, strings.NewReader(string(body))))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	dir, err := os.MkdirTemp("", "openclose-run")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("from the project"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	fence, show, long := "bash", "cat hello.txt", "sleep 60"
	if runtime.GOOS == "windows" {
		fence, show, long = "powershell", "Get-Content hello.txt", "ping -n 60 127.0.0.1"
	}
	block := func(c string) string { return "```" + fence + "\n" + c + "\n```\n" }
	c := store.Chat{ID: store.NewID(), Coding: true, Folders: []string{f.ID}, Messages: []store.Message{
		{ID: "u", Role: "user", Content: block("echo mine")},
		{ID: "a", Role: "assistant", Content: "Look at it:\n\n" + block(show) + "\nThen wait:\n\n" + block(long)}}}
	if err := a.store.SaveChat(c); err != nil {
		t.Fatal(err)
	}
	ask := func(message string, commands ...string) runRequest {
		return runRequest{ID: c.ID, Message: message, Commands: commands, Project: f.ID, Cols: 60, Rows: 20}
	}
	type output struct{ Text, State, Problem string }
	look := func() (o output) {
		t.Helper()
		code, body := post("/output", map[string]any{"id": c.ID})
		if code != 200 || json.Unmarshal([]byte(body), &o) != nil {
			t.Fatal(code, body)
		}
		return o
	}
	until := func(what string, ok func(output) bool) {
		t.Helper()
		var o output
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if o = look(); ok(o) {
				return
			}
		}
		t.Fatalf("never %s: %+v", what, o)
	}

	// Off until the user turns it on at the computer.
	if code, body := post("/run", ask("a", show)); code == 200 || !strings.Contains(body, "Run commands from your phone") {
		t.Fatal(code, body)
	}
	a.store.UpdateSettings(func(s *store.Settings) { s.PhoneCommands = true })

	// Only what a saved reply of this chat shows, in a project of this chat.
	other := ask("a", show)
	other.Project = "somewhere"
	for name, q := range map[string]runRequest{"made up": ask("a", "echo made-up"), "more added": ask("a", show+" ; echo more"),
		"two that aren't together": ask("a", show, long), "the user's own message": ask("u", "echo mine"), "no such message": ask("x", show),
		"nothing": ask("a"), "another project": other} {
		if code, body := post("/run", q); code == 200 {
			t.Errorf("%s ran: %s", name, body)
		}
	}
	if len(a.phoneRan.chats) != 0 {
		t.Fatal("something was started")
	}

	if code, body := post("/run", ask("a", show)); code != 200 {
		t.Fatal(body)
	}
	until("showed the file", func(o output) bool { return strings.Contains(o.Text, "from the project") && o.State == "done" })
	if len(a.store.RanCommands(c.ID)) != 1 {
		t.Error("the chat doesn't show that it was run")
	}

	// One at a time in a chat. Stop ends it, and what it printed stays.
	if code, body := post("/run", ask("a", long)); code != 200 {
		t.Fatal(body)
	}
	until("started", func(o output) bool { return o.State == "running" })
	time.Sleep(1500 * time.Millisecond)
	if o := look(); o.State != "running" {
		t.Fatalf("it is still running: %+v", o)
	}
	if code, _ := post("/run", ask("a", show)); code == 200 {
		t.Fatal("ran a second one unasked")
	}
	post("/endrun", map[string]any{"id": c.ID})
	until("stopped", func(o output) bool { return o.State == "stopped" && o.Text != "" })

	// Switching it off ends what runs, and so do the next phone and the chat's end.
	for name, end := range map[string]func(){
		"switching it off": func() { s := a.store.Settings(); s.PhoneCommands = false; _, _ = a.SaveSettings(s) },
		"another phone":    func() { _ = a.ForgetPhone() },
		"deleting it":      func() { a.endPhoneRuns(c.ID, "") },
		"the project":      func() { a.endPhoneRuns("", f.ID) },
	} {
		a.store.UpdateSettings(func(s *store.Settings) { s.PhoneCommands = true })
		if code, body := post("/run", ask("a", long)); code != 200 {
			t.Fatal(name, body)
		}
		end()
		if len(a.phoneRan.chats) != 0 {
			t.Error(name, "left it running")
		}
	}
}

func TestSuggestedCommands(t *testing.T) {
	reply := "Run this:\n\n```powershell\n# first\nnpm install   # takes a while\n\ncd app\nnpm start\n```\n\n1. Or:\n\n   ```bash\n   $ docker run \\\n     -p 80:80 web\n   ```\n\n" +
		"```js\nalert(1)\n```\n\nNever run `rm -rf build`.\n\n```\nplain\n```\n\n```powershell\nGet-Date |\n  Out-File x.txt\ngit log"
	for _, c := range []struct {
		windows bool
		want    bool
		lines   []string
	}{
		{true, true, []string{"npm install"}},
		{true, true, []string{"cd app", "npm start"}},
		{true, true, []string{"docker run -p 80:80 web"}},
		{true, true, []string{"Get-Date | Out-File x.txt"}},
		{true, true, []string{"git log"}},
		{false, true, []string{"docker run -p 80:80 web"}},
		{false, false, []string{"npm install"}}, // PowerShell, on another system
		{true, false, []string{"npm"}},
		{true, false, []string{"npm start", "cd app"}},
		{true, false, []string{"alert(1)"}},
		{true, false, []string{"rm -rf build"}},
		{true, false, []string{"plain"}},
		{true, false, []string{"# first"}},
		{true, false, []string{""}},
		{true, false, nil},
	} {
		if got := suggested(reply, c.lines, c.windows); got != c.want {
			t.Errorf("%q (Windows %v): %v", c.lines, c.windows, got)
		}
	}
}
