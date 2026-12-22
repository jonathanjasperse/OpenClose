package coding

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCommandLog(t *testing.T) {
	log := &CommandLog{}
	if got := log.Since(0); got.N != 0 || len(got.List) != 0 {
		t.Fatalf("a new log has %+v", got)
	}
	out := &output{}
	c := log.begin("shop/web", "npm test", out)
	first := log.Since(0)
	if len(first.List) != 1 || first.List[0].State != "running" || first.List[0].Where != "shop/web" || first.List[0].Text != "npm test" {
		t.Fatalf("%+v", first)
	}
	if again := log.Since(first.N); len(again.List) != 0 || again.N != first.N {
		t.Fatalf("nothing changed, but got %+v", again)
	}
	// Colours go, and a progress bar shows only its last state.
	fmt.Fprint(out, "\x1b[32mok\x1b[0m\r\n10%\r50%")
	next := log.Since(first.N)
	if len(next.List) != 1 || next.List[0].Output != "ok\n50%" || next.N == first.N {
		t.Fatalf("%+v", next)
	}
	other := log.begin("shop", "npm run dev", &output{})
	fmt.Fprint(out, "\r100%\nfailed\n")
	c.end("done", 2)
	c.end("closed", 0) // too late to count
	last := log.Since(next.N)
	if len(last.List) != 2 || last.List[0].State != "done" || last.List[0].Code != 2 || last.List[0].Output != "ok\n100%\nfailed" {
		t.Fatalf("%+v", last)
	}
	other.end("closed", 0)
	if got := log.Since(last.N); len(got.List) != 1 || got.List[0].State != "closed" {
		t.Fatalf("only the app changed, but got %+v", got)
	}

	for i := range keepCommands + 5 {
		log.begin("shop", fmt.Sprint(i), &output{}).end("done", 0)
	}
	if got := log.Since(0).List; len(got) != keepCommands || got[len(got)-1].Text != fmt.Sprint(keepCommands+4) {
		t.Fatalf("kept %d, the last %+v", len(got), got[len(got)-1])
	}
	var none *CommandLog
	none.begin("shop", "dir", out).end("done", 0)
	if got := none.Since(0); len(got.List) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestNewestOutput(t *testing.T) {
	o := &output{}
	fmt.Fprint(o, "one\ntwo\n")
	if text, n := o.newest(100); text != "one\ntwo\n" || n != 8 {
		t.Fatalf("%q %d", text, n)
	}
	if text, _ := o.newest(6); text != "[… earlier output left out …]\ntwo\n" {
		t.Fatalf("%q", text)
	}
	for i := range 60000 {
		fmt.Fprintf(o, "line %d\n", i)
	}
	text, n := o.newest(40)
	if n != o.total || !strings.HasPrefix(text, "[… earlier output left out …]\nline 599") || !strings.HasSuffix(text, "line 59999\n") {
		t.Fatalf("%q", text)
	}
}

// What the AI runs shows while it runs, and says how it ended.
func TestCommandsAreShown(t *testing.T) {
	needSandbox(t)
	s, _ := project(t, map[string]string{"sub/a.txt": "a\n"})
	s.Live = NewLive()
	s.Live.Commands = &CommandLog{}
	defer s.Live.Close()
	slow := "echo started; sleep 30"
	if runtime.GOOS == "windows" {
		slow = "echo started& ping -n 30 127.0.0.1 >nul"
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		dir, _ := Directory(s.Folders[0])
		_, _ = runHere(ctx, s.Live, s.Folders[0], dir, "sub", slow, 12000, 0, false)
	}()
	var now Command
	for end := time.Now().Add(20 * time.Second); now.Output == ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("its output never showed")
		}
		if l := s.Live.Commands.Since(0).List; len(l) == 1 {
			now = l[0]
		}
	}
	if now.State != "running" || now.Output != "started" || now.Text != slow || now.Where != nameOf(s.Folders[0])+"/sub" {
		t.Fatalf("%+v", now)
	}
	cancel()
	<-done
	if got := s.Live.Commands.Since(0).List[0]; got.State != "stopped" || got.Output != "started" {
		t.Fatalf("%+v", got)
	}
	callTool(t, s, "run_command", `{"path":"1","command":"exit 3"}`)
	if l := s.Live.Commands.Since(0).List; len(l) != 2 || l[1].State != "done" || l[1].Code != 3 || l[1].Where != nameOf(s.Folders[0]) {
		t.Fatalf("%+v", l)
	}
}

// An app shows as running until the AI is finished with it.
func TestAppsAreShown(t *testing.T) {
	needNode(t)
	s, _ := lowProject(t, map[string]string{"app.js": `require("http").createServer((q, r) => { console.log("asked for " + q.url); r.end("hi") })
		.listen(process.env.PORT, () => console.log("at http://localhost:" + process.env.PORT))`})
	s.Live = NewLive()
	s.Live.Commands = &CommandLog{}
	defer s.Live.Close()
	if out := callTool(t, s, "start_app", `{"path":"1","command":"node app.js"}`); !strings.Contains(out, "It is running at") {
		t.Fatal(out)
	}
	if l := s.Live.Commands.Since(0).List; len(l) != 1 || l[0].State != "running" || !strings.Contains(l[0].Output, "at http://localhost:") {
		t.Fatalf("%+v", l)
	}
	s.Live.Close()
	if l := s.Live.Commands.Since(0).List; len(l) != 1 || l[0].State != "closed" || l[0].Seconds <= 0 {
		t.Fatalf("%+v", l)
	}
}
