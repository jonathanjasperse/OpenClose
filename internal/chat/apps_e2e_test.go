//go:build windows && e2e

package chat

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
)

// A real model works real windows: one made for this test, and Windows'
// Calculator unless it is open already. Both show on the screen.
func TestE2EApps(t *testing.T) {
	csc := filepath.Join(os.Getenv("WINDIR"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`)
	if _, err := os.Stat(csc); err != nil {
		t.Skip("no C# compiler to make the test window with")
	}
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	svc, events := codingService(t)
	st := svc.Store.Settings()
	st.AppControl = true
	if err := svc.Store.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	asked := 0
	emit := svc.Emit
	svc.Emit = func(e Event) {
		if e.Type == "approval" {
			asked++
			t.Logf("  asked: %s %s", e.Text, e.Detail)
			go svc.ResolveAction(e.RequestID, true)
		}
		emit(e)
	}
	exe := filepath.Join(t.TempDir(), "AppsTest.exe")
	if out, err := exec.Command(csc, "/nologo", "/target:winexe", "/out:"+exe, filepath.Join("..", "apps", "testdata", "window.cs")).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	cmd := exec.Command(exe)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	time.Sleep(2 * time.Second)

	ask := func(chatID, text string) (string, string, string) {
		t.Helper()
		r, err := svc.Send(SendRequest{ChatID: chatID, Agent: true, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := waitDone(t, events, r.ChatID)
		all := ""
		for _, a := range m.Actions {
			all += a.Result + "\n"
			t.Logf("    %s %s: %s", a.Tool, a.Args, short(a.Result, 160))
		}
		t.Logf("%s\n  steps: %s (%.0f s)\n  %s\n  %s%s", text, labels(m), m.Stats.Seconds, m.Content, m.Notice, m.Error)
		return r.ChatID, all, m.Content
	}
	chat, did, _ := ask("", "In the Apps Test Window app, fill in Ana Lind as the customer, tick gift wrap and press Order.")
	if !strings.Contains(did, "Ordered for Ana Lind as a gift") {
		t.Error("the order wasn't made")
	}
	if _, did, _ = ask(chat, "Thanks, now close it."); !strings.Contains(did, "is closed") {
		t.Error("it wasn't closed")
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	if out, _ := exec.Command("tasklist").Output(); !strings.Contains(string(out), "CalculatorApp") {
		if _, _, says := ask("", "Open the calculator, work out 48 times 27 in it, tell me the result and close it again."); !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(says, ",", ""), ".", ""), "1296") {
			t.Error("the sum is missing")
		}
	}
}

// A web app the model starts is still up after its reply, and the next reply
// knows about it.
func TestE2EServersStay(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(runnableDir(t), "data"))
	svc, events := codingService(t)
	dir := filepath.Join(runnableDir(t), "shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"index.html": "<title>Shop</title><h1>Welcome</h1>", "package.json": `{"name":"shop","scripts":{"start":"node server.js"}}`,
		"server.js": `const http=require("http"),fs=require("fs");const port=process.env.PORT||4173;http.createServer((q,r)=>{r.setHeader("Content-Type","text/html");r.end(fs.readFileSync("index.html"))}).listen(port,()=>console.log("Listening on http://localhost:"+port))`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	folder, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.StopAll()
	ask := func(chatID, text string) (string, string) {
		r, err := svc.Send(SendRequest{ChatID: chatID, Coding: true, Folders: []string{folder.ID}, Permission: "yolo", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		m, _ := waitDone(t, events, r.ChatID)
		t.Logf("%s\n  steps: %s\n  %s\n  %s%s", text, labels(m), m.Content, m.Notice, m.Error)
		return r.ChatID, m.Content
	}
	chat, says := ask("", "Start project 1 with npm start, and give me the address so I can open it in my own browser.")
	up := svc.AIAddresses(chat)
	if len(up) != 1 || !strings.Contains(says, strings.TrimSuffix(up[0], "/")) {
		t.Fatalf("up: %v", up)
	}
	if r, err := http.Get(up[0]); err != nil {
		t.Fatal("the address it gave doesn't open: ", err)
	} else {
		r.Body.Close()
	}
	if !svc.StopApp(up[0]) {
		t.Fatal("it couldn't be stopped")
	}
	ask(chat, "Is it still running? Just tell me, don't start anything.")
}
