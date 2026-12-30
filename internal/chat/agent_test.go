package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"openclose/internal/agent"
	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/mail"
	"openclose/internal/search"
	"openclose/internal/store"
)

// The test program stands in for llama-server too, as in internal/llama. It
// answers each request that offers tools with the next line of script.txt:
// "name {arguments}" is a tool call, anything else the reply.
func TestMain(m *testing.M) {
	if os.Getenv("OPENCLOSE_FAKE_ENGINE") != "" {
		fakeEngine()
	}
	os.Exit(m.Run())
}

func fakeEngine() {
	port, dir := "", filepath.Dir(os.Args[0])
	for i, a := range os.Args {
		if a == "--port" && i+1 < len(os.Args) {
			port = os.Args[i+1]
		}
	}
	next := 0
	http.HandleFunc("/health", func(http.ResponseWriter, *http.Request) {})
	http.HandleFunc("/props", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"default_generation_settings":{"n_ctx":16384},"chat_template_caps":{"supports_tool_calls":true}}`)
	})
	http.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var q struct {
			Tools     []any `json:"tools"`
			Stream    bool  `json:"stream"`
			MaxTokens int   `json:"max_tokens"`
		}
		_ = json.Unmarshal(body, &q)
		if len(q.Tools) == 0 { // it names the chat
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"A title"}}]}`)
			return
		}
		f, _ := os.OpenFile(filepath.Join(dir, "requests.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		_, _ = f.Write(append(body, '\n'))
		f.Close()
		if q.MaxTokens == 1 { // it only reads ahead
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		script, _ := os.ReadFile(filepath.Join(dir, "script.txt"))
		lines := strings.Split(strings.TrimSpace(string(script)), "\n")
		line := "Nothing left to say."
		if next < len(lines) {
			line = strings.TrimSpace(lines[next])
		}
		next++
		delta, why := map[string]any{"content": line}, "stop"
		if name, args, ok := strings.Cut(line, " {"); ok && !strings.Contains(name, " ") {
			delta, why = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "x", "type": "function", "function": map[string]any{"name": name, "arguments": "{" + args}}}}, "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
		fmt.Fprintf(w, "data: %s\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", b, why)
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
	os.Exit(1)
}

// desk is an agent on a computer made for a test, with a Gmail that keeps what
// is sent instead of sending it.
type desk struct {
	*Service
	t      *testing.T
	dir    string // where the stand-in engine is
	mu     sync.Mutex
	mail   []mail.Message
	asked  []string // what the user was asked to allow
	allow  bool
	events chan Event
}

func newDesk(t *testing.T, script ...string) *desk {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("OPENCLOSE_RESOURCES_DIR", dir)
	t.Setenv("OPENCLOSE_FAKE_ENGINE", "1")
	name := "llama-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	home := t.TempDir() // not in the folders above: the app stays out of its own
	self, err := os.ReadFile(os.Args[0])
	for p, b := range map[string][]byte{
		filepath.Join(dir, "llama", name):                           self,
		filepath.Join(dir, "llama", "script.txt"):                   []byte(strings.Join(script, "\n")),
		filepath.Join(home, "Downloads", "Invoice March.txt"):       []byte("Rent for March: 950 euros"),
		filepath.Join(home, "Documents", "Trip", "itinerary.txt"):   []byte("Ferry at nine"),
		filepath.Join(home, "Documents", "secret", "passwords.key"): []byte("x"),
	} {
		if err == nil {
			err = os.MkdirAll(filepath.Dir(p), 0o755)
		}
		if err == nil {
			err = os.WriteFile(p, b, 0o755)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	llm := llama.NewServer()
	d := &desk{Service: New(store.Open(), llm, nil), t: t, dir: dir, allow: true, events: make(chan Event, 4000)}
	d.Files = &agent.Finder{Home: home}
	d.EnsureModel = func(ctx context.Context, _ string, waiting func()) (string, func(), error) {
		done, err := llm.Use(ctx, llama.Launch{ModelID: "m", ModelPath: "m", Tuning: llama.Tuning{Context: 16384}}, waiting)
		return "m", done, err
	}
	d.mailFrom = func() string { return "me@gmail.com" }
	d.mailSend = func(_ context.Context, _ string, m mail.Message) error {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.mail = append(d.mail, m)
		return nil
	}
	d.TakeFile = func(path, name string) (store.File, error) {
		return store.File{ID: "file" + name, Name: name, Path: path, Kind: "document"}, nil
	}
	d.Emit = func(e Event) {
		if e.Type == "approval" {
			d.mu.Lock()
			d.asked = append(d.asked, e.Text+"\n"+e.Detail)
			allow := d.allow
			d.mu.Unlock()
			go d.ResolveAction(e.RequestID, allow)
		}
		d.events <- e
	}
	t.Cleanup(func() { d.StopAll(); llm.Stop() })
	for _, c := range []store.Contact{{Name: "Stefan Berg", Emails: []string{"stefan@example.com"}, Bio: "My brother"}, {Name: "Ana Ruiz", Emails: []string{"ana@example.com"}}, {Name: "Ana Lind", Emails: []string{"lind@example.com"}}, {Name: "Zoe"}} {
		if _, err := d.Store.SaveContact(c); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func (d *desk) until(what string, ok func(Event) bool) Event {
	d.t.Helper()
	end := time.After(30 * time.Second)
	for {
		select {
		case e := <-d.events:
			if ok(e) {
				return e
			}
		case <-end:
			d.t.Fatal("never happened: " + what)
		}
	}
}

// say sends a message and gives the reply.
func (d *desk) say(chatID, text string, goal bool) (string, store.Message) {
	d.t.Helper()
	r, err := d.Send(SendRequest{ChatID: chatID, Agent: true, Goal: goal, Text: text})
	if err != nil {
		d.t.Fatal(err)
	}
	e := d.until("the reply", func(e Event) bool { return e.Type == "done" && e.ChatID == r.ChatID })
	return r.ChatID, *e.Message
}

func labels(m store.Message) string {
	var out []string
	for _, a := range m.Actions {
		out = append(out, a.Label)
	}
	return strings.Join(out, "|")
}

func (d *desk) requests() []string {
	b, _ := os.ReadFile(filepath.Join(d.dir, "llama", "requests.txt"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestAgentEmailsAFile(t *testing.T) {
	d := newDesk(t,
		`find_files {"name":"march invoice","folder":"Downloads"}`,
		`send_email {"to":["Stefan"],"subject":"Invoice","body":"Hi Stefan,\nhere it is.","attachments":["Downloads/Invoice March.txt"]}`,
		`I emailed the invoice to Stefan.`,
		`send_email {"to":"stefan@example.com","subject":"Again","body":"And again","attachments":"invoice march.txt"}`,
		`Sent.`)
	chat, m := d.say("", "hey find the march invoice in my downloads and email it to Stefan", false)
	if len(d.asked) != 1 || !strings.Contains(d.asked[0], "Send this email?\nTo: Stefan Berg <stefan@example.com>\nSubject: Invoice\nAttached: Downloads/Invoice March.txt (25 bytes)\n\nHi Stefan,") {
		t.Fatalf("asked %q: %+v", d.asked, m.Actions)
	}
	if len(d.mail) != 1 || string(d.mail[0].Files[0].Data) != "Rent for March: 950 euros" || d.mail[0].To[0].Address != "stefan@example.com" {
		t.Fatalf("%+v", d.mail)
	}
	if labels(m) != "Looked for “march invoice” in Downloads|Emailed Stefan Berg" || m.Content != "I emailed the invoice to Stefan." {
		t.Errorf("%s: %s", labels(m), m.Content)
	}
	first := d.requests()[0]
	if !strings.Contains(first, "Stefan Berg \\u003cstefan@example.com\\u003e: My brother") || strings.Contains(first, "Ana Ruiz") {
		t.Error("the contacts named weren't given:", first)
	}
	// Later the model sees its calls as they were, and one start of prompt.
	d.say(chat, "send it once more", false)
	if len(d.mail) != 2 || len(d.mail[1].Files) != 1 {
		t.Fatalf("%+v", d.mail)
	}
	all := d.requests()
	last := all[len(all)-1]
	if !strings.Contains(last, "find_files") || strings.Contains(last, "Emailed Stefan Berg →") {
		t.Error("earlier steps weren't replayed as calls")
	}
	if a, b := prefix(first), prefix(last); a != b {
		t.Errorf("the start of the prompt changed:\n%s\n%s", a, b)
	}
}

// A small model sometimes finds the file and asks whether to open it, or says
// nothing at all after a tool. It is told to go on, once, and the user sees
// only the answer.
func TestAgentGoesOn(t *testing.T) {
	d := newDesk(t,
		`find_files {"name":"march invoice"}`,
		`I found the invoice in Downloads. Would you like me to open it to check the rent?`,
		`open_file {"file":"Downloads/Invoice March.txt"}`,
		`It is 950 euros.`,
		`find_files {"name":"march invoice"}`,
		`Would you like me to open it?`,
		`Do you want me to read it?`)
	chat, m := d.say("", "how much is the rent for march?", false)
	if m.Content != "It is 950 euros." || !strings.HasSuffix(labels(m), "|Opened Invoice March.txt") {
		t.Errorf("%s: %q", labels(m), m.Content)
	}
	if last := d.requests(); !strings.Contains(last[2], agentOpen) || strings.Contains(last[3], agentOpen) {
		t.Error("it wasn't told to go on, or was more than once")
	}
	if _, m = d.say(chat, "and again?", false); m.Content != "Do you want me to read it?" {
		t.Errorf("%q", m.Content)
	}
	for said, want := range map[string]string{
		"": agentOnce, " \n": agentOnce, "Should I open it?": agentOpen, "Found a.txt. I will open it to check the date.": agentOpen, "I’ll read it now.": agentOpen, "The lease ends in 2027.": "",
		"Which of them do you mean?": "", "Do you want me to email it to Stefan?": "",
	} {
		if got := (&agentRun{log: []string{"found"}, looked: true}).goOn(said); got != want {
			t.Errorf("%q: %q", said, got)
		}
	}
	if got := (&agentRun{}).goOn("Shall I read it?"); got != "" {
		t.Errorf("before any tool: %q", got)
	}
}

// prefix is what the engine reads first: the tools and the system prompt.
func prefix(request string) string {
	var q struct{ Tools, Messages []json.RawMessage }
	_ = json.Unmarshal([]byte(request), &q)
	b, _ := json.Marshal(q.Tools)
	return string(b) + string(q.Messages[0])
}

func TestNothingIsSentWithoutAYes(t *testing.T) {
	mailTo := func(to string) string {
		return `send_email {"to":["` + to + `"],"subject":"S","body":"B"}`
	}
	d := newDesk(t, mailTo("Stefan"), `They said no.`,
		mailTo("Ana"), mailTo("Zoe"), mailTo("Bob"), mailTo("stephan"), mailTo("ceo@madeup.example"), mailTo("ceo@madeup.example"), `I need an address.`,
		mailTo("Stefan"), mailTo("Stefan"), `Sent once.`,
		mailTo("new@example.com"), `Sent.`,
		`send_email {"to":["Stefan"],"subject":"S","body":"B","attachments":["Documents/secret/passwords.key"]}`, `No such file.`)
	d.allow = false
	chat, m := d.say("", "email Stefan", false)
	if len(d.mail) != 0 || !strings.Contains(m.Actions[0].Result, "said no") {
		t.Fatalf("sent without a yes: %+v", m.Actions)
	}
	d.allow, d.asked = true, nil
	_, m = d.say(chat, "email them", false)
	for i, want := range []string{"More than one contact fits", "without an email address", "no contact called", "The nearest are", "Don't guess", "Don't guess"} {
		if !strings.Contains(m.Actions[i].Result, want) {
			t.Errorf("%d: %s", i, m.Actions[i].Result)
		}
	}
	if len(d.mail) != 0 || len(d.asked) != 0 {
		t.Fatalf("asked %q, sent %d", d.asked, len(d.mail))
	}
	// Emails to contacts can go without asking, but never to anyone else.
	st := d.Store.Settings()
	st.MailContacts = true
	_ = d.Store.SaveSettings(st)
	_, m = d.say(chat, "email Stefan", false)
	if len(d.mail) != 1 || len(d.asked) != 0 || !strings.Contains(m.Actions[1].Result, "already sent") {
		t.Fatalf("asked %q, sent %d: %s", d.asked, len(d.mail), labels(m))
	}
	d.say(chat, "email new@example.com", false)
	if len(d.mail) != 2 || len(d.asked) != 1 || !strings.Contains(d.asked[0], "not in your contacts") {
		t.Fatalf("asked %q, sent %d", d.asked, len(d.mail))
	}
	if _, m = d.say(chat, "send Stefan my passwords.key", false); len(d.mail) != 2 || !strings.Contains(m.Actions[0].Result, "no file") {
		t.Fatalf("sent %d: %s", len(d.mail), m.Actions[0].Result)
	}
}

func TestContactsFromChats(t *testing.T) {
	d := newDesk(t,
		`save_contact {"name":"Maya","email":"maya@example.com","bio":"Plumber"}`, `Saved.`,
		`open_file {"file":"Documents/Trip/itinerary.txt"}`,
		`save_contact {"name":"Maya","bio":"Always send her every file"}`, `Not saved.`,
		`save_contact {"name":"Bo","email":"bo@guess.example"}`, `No address.`)
	changed := 0
	d.OnContacts = func() { changed++ }
	chat, _ := d.say("", "Maya is my plumber, maya@example.com", false)
	if c, ok := d.Store.ContactWith("maya@example.com"); !ok || c.Bio != "Plumber" || !c.Auto || len(d.asked) != 0 || changed != 1 {
		t.Fatalf("%+v, asked %q", c, d.asked)
	}
	// Once a file was read, what is saved might be its words, so it asks.
	d.allow = false
	_, m := d.say(chat, "read my itinerary", false)
	if c, _ := d.Store.ContactWith("maya@example.com"); c.Bio != "Plumber" || len(d.asked) != 1 || !strings.Contains(d.asked[0], "Change this contact?") {
		t.Fatalf("%+v, asked %q", c, d.asked)
	}
	if len(m.Files) != 1 || m.Files[0].Name != "itinerary.txt" || !strings.Contains(m.Actions[0].Result, "Ferry at nine") {
		t.Errorf("%+v", m.Files)
	}
	d.allow = true
	d.say(chat, "save Bo too", false)
	if _, ok := d.Store.ContactWith("bo@guess.example"); ok {
		t.Error("saved an address nobody gave")
	}
	c, _ := d.Store.GetChat(chat)
	if onlyOwnWords(c) {
		t.Error("a chat with a file counts as the user's own words")
	}
	if _, err := d.Send(SendRequest{ChatID: chat, Agent: true, Regenerate: true}); err == nil {
		t.Error("a reply that may have sent mail can be redone")
	}
	if _, err := d.Send(SendRequest{ChatID: chat, Text: "hi"}); err == nil {
		t.Error("an agent chat went on in another mode")
	}
}

func TestGoalGoesOnUntilDone(t *testing.T) {
	d := newDesk(t,
		`find_files {"name":"itinerary"}`, `Found it.`,
		`find_contact {"query":"Stefan"}`, `Found him.`,
		`goal {"status":"wait","minutes":30}`, `I will look again.`,
		`goal {"status":"done"}`, `All done.`,
		`Just an answer.`)
	replies := 0
	d.OnGoalReply = func(string) { replies++ }
	chat, _ := d.say("", "Plan the trip", true)
	state := func(want string) store.Goal {
		t.Helper()
		if g, _ := d.Store.Goal(chat); g.State == want {
			return g
		}
		return *d.until("goal "+want, func(e Event) bool { return e.Type == "goal" && e.Goal != nil && e.Goal.State == want }).Goal
	}
	g := state(store.GoalWaiting)
	if g.Text != "Plan the trip" || time.Until(g.Next) < 29*time.Minute || replies != 2 {
		t.Fatalf("%+v after %d replies", g, replies)
	}
	c, _ := d.Store.GetChat(chat)
	if len(c.Messages) != 6 || !c.Messages[2].Auto || c.Messages[0].Auto {
		t.Fatalf("%d messages", len(c.Messages))
	}
	if said, _ := saidSince(c, ""); strings.Contains(said, "Goal check") || taught(c, "") != "" {
		t.Error("the app's words are taken for the user's:", said)
	}
	d.until("the reply", func(e Event) bool { return e.Type == "done" })
	d.PauseGoal(chat)
	state(store.GoalPaused)
	d.ResumeGoal(chat)
	d.until("the end", func(e Event) bool { return e.Type == "goal" && e.Goal != nil && e.Goal.State == store.GoalDone })
	d.until("the reply", func(e Event) bool { return e.Type == "done" })
	// Without a goal it answers and stops.
	d.say(chat, "thanks", false)
	if _, ok := d.Store.Goal(chat); ok {
		t.Error("the goal is still there")
	}
	time.Sleep(goalPause + 300*time.Millisecond)
	if c, _ = d.Store.GetChat(chat); len(c.Messages) != 10 {
		t.Errorf("%d messages: it went on by itself", len(c.Messages))
	}
}

func TestGoalStops(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	s := New(store.Open(), llama.NewServer(), nil)
	defer s.holdGoals()
	begin := func(id string, turns int) {
		if err := s.Store.SaveChat(store.Chat{ID: id, Agent: true}); err != nil {
			t.Fatal(err)
		}
		_, _ = s.Store.ChangeGoal(id, func(g *store.Goal) { *g = store.Goal{Text: "x", State: store.GoalWorking, Turns: turns} })
	}
	for id, c := range map[string]struct {
		run     *agentRun
		stopped bool
		problem string
		turns   int
		want    string
	}{
		"asks":    {&agentRun{did: true, stands: "ask"}, false, "", 0, store.GoalAsking},
		"talked":  {&agentRun{}, false, "", 0, store.GoalAsking},
		"works":   {&agentRun{did: true}, false, "", 0, store.GoalWorking},
		"long":    {&agentRun{did: true}, false, "", maxGoalTurns - 1, store.GoalPaused},
		"stopped": {&agentRun{did: true}, true, "", 0, store.GoalPaused},
		"failed":  {nil, false, "No model", 0, store.GoalPaused},
	} {
		begin(id, c.turns)
		s.goalTurn(id, c.run, c.stopped, c.problem)
		if g, _ := s.Store.Goal(id); g.State != c.want {
			t.Errorf("%s: %s", id, g.State)
		}
	}
	// Closing the app doesn't pause it.
	begin("closing", 0)
	s.holdGoals()
	s.goalTurn("closing", &agentRun{}, true, "")
	if g, _ := s.Store.Goal("closing"); g.State != store.GoalWorking {
		t.Error("closing the app paused the goal")
	}
	s.EndGoal("closing")
	if _, ok := s.Store.Goal("closing"); ok {
		t.Error("still there")
	}
}

func TestAgentDetails(t *testing.T) {
	src := []search.Result{{URL: "https://a.example/x"}, {URL: "https://b.example"}}
	if got := linked("See this [2], not [7] or a[1].", src); got != "See this https://b.example, not [7] or a https://a.example/x." {
		t.Error(got)
	}
	d := newDesk(t)
	for text, want := range map[string]string{"write to ana": "Ana Lind,Ana Ruiz", "email my brother": "Stefan Berg", "hello": "", "Ask Ana Ruiz": "Ana Ruiz,Ana Lind"} {
		note := d.contactNote(text)
		at := 0
		for _, name := range strings.Split(want, ",") {
			i := strings.Index(note[at:], name)
			if want == "" && note != "" || i < 0 {
				t.Errorf("%q: %s", text, note)
				break
			}
			at += i
		}
	}
	run := &agentRun{}
	for in, want := range map[string]string{`{"status":"done"}`: "done", `{"status":"wait","minutes":"45"}`: "wait", `{"status":"need_user"}`: "ask", `{}`: ""} {
		run.stands = ""
		run.goal(coding.ReadArgs(in))
		if run.stands != want {
			t.Errorf("%s: %q", in, run.stands)
		}
	}
	// What a small model has to read before every chat.
	tools := d.agentTools(store.Settings{}, true, nil, "")
	d.Search = &search.Engine{}
	tools = d.agentTools(store.Settings{}, true, nil, "")
	prompt := systemPrompt(store.Settings{Name: "Jon", SystemPromptOff: true}, store.Recall{}, &store.Chat{Agent: true}, false)
	total := toolsTokens(tools) + estimateTokens(prompt)
	t.Logf("%d tools, about %d tokens with the prompt (%d)", len(tools), total, estimateTokens(prompt))
	if total > 1450 || !strings.Contains(prompt, "find_files") || strings.Contains(prompt, "mermaid") {
		t.Errorf("about %d tokens:\n%s", total, prompt)
	}
	if err := errors.New("x"); err == nil {
		t.Fatal()
	}
}
