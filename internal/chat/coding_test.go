package chat

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"openclose/internal/llama"
	"openclose/internal/store"
)

func TestSingleUseApproval(t *testing.T) {
	svc := &Service{}
	var id string
	var resolved []string
	svc.Emit = func(e Event) {
		if e.Type == "resolved" {
			resolved = append(resolved, e.Text)
			return
		}
		if e.ChatID != "chat1" || e.MessageID != "answer1" || e.Type != "approval" || e.Change == nil || e.Change.Path != "a.go" {
			t.Fatal(e)
		}
		id = e.RequestID
		if svc.ResolveAction("unknown", true) || !svc.ResolveAction(id, true) || svc.ResolveAction(id, true) {
			t.Fatal("approval reused")
		}
	}
	if !svc.approve(context.Background(), "chat1", "answer1", "edit", "change", "Working…", &store.Change{Path: "a.go"}) {
		t.Fatal("approved action rejected")
	}
	// The card is taken away as soon as the user answers.
	if len(resolved) != 1 || resolved[0] == "" {
		t.Fatal("answer not reported", resolved)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc.Emit = func(e Event) { id = e.RequestID; cancel() }
	if svc.approve(ctx, "chat1", "answer1", "edit", "change", "", nil) || svc.ResolveAction(id, true) {
		t.Fatal("cancelled action accepted")
	}
}

func TestLatestRoundKeepsMatchingResults(t *testing.T) {
	log := []llama.Message{
		{Role: "assistant", ToolCalls: []llama.ToolCall{{ID: "0"}}}, {Role: "tool", ToolCallID: "0"},
		{Role: "assistant", ToolCalls: []llama.ToolCall{{ID: "1"}, {ID: "2"}}}, {Role: "tool", ToolCallID: "1"}, {Role: "tool", ToolCallID: "2"},
	}
	tail := latestRound(log)
	if len(tail) != 3 || tail[0].ToolCalls[0].ID != tail[1].ToolCallID || tail[0].ToolCalls[1].ID != tail[2].ToolCallID {
		t.Fatal(tail)
	}
}

func TestCodingNotesAndPreferences(t *testing.T) {
	actions := []store.Action{{Label: "read_file a", Result: strings.Repeat("x", 9000)}, {Label: "edit_file a", Result: "Saved"}}
	notes := actionNotes(actions, 300)
	if len(notes) > 330 || !strings.Contains(notes, "edit_file a → Saved") {
		t.Fatal(notes)
	}
	settings, mem := store.Settings{SystemPromptOff: true}, store.Recall{Notes: []string{"Use tabs"}}
	if systemPrompt(settings, mem, &store.Chat{}, false) != "" {
		t.Fatal("normal prompt is off")
	}
	prompt := systemPrompt(settings, mem, &store.Chat{Coding: true, Summary: "Keep tests"}, false)
	if !strings.Contains(prompt, "Use tabs") || !strings.Contains(prompt, "Keep tests") {
		t.Fatal(prompt)
	}
}

func TestCodingModeGuards(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	svc := New(store.Open(), nil, nil)
	if _, err := svc.Send(SendRequest{Coding: true, Text: "edit", Permission: "yolo"}); err == nil {
		t.Fatal("accepted missing workspace")
	}
	if err := svc.Store.SaveChat(store.Chat{ID: "old", Coding: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(SendRequest{ChatID: "old", Text: "edit"}); err == nil {
		t.Fatal("accepted ordinary send into coding session")
	}
}

// A screenshot sent while working keeps its place in the reply after the
// leading whitespace is trimmed, counting whole characters, not bytes.
func TestScreenshotsKeepTheirPlace(t *testing.T) {
	raw := "\n  Hi 😀\n\nRest   "
	final := strings.TrimSpace(raw)
	before := "Hi 😀\n"
	lead := utf8.RuneCountInString(raw) - utf8.RuneCountInString(strings.TrimLeftFunc(raw, unicode.IsSpace))
	actions := []store.Action{
		{Shot: &store.Shot{File: "old"}},
		{At: lead + utf8.RuneCountInString(before), Shot: &store.Shot{File: "a"}},
		{At: 1, Shot: &store.Shot{File: "b"}},
		{At: 999, Shot: &store.Shot{File: "end"}},
	}
	placeActions(actions, raw, final)
	if actions[0].At != 0 || actions[1].At != utf8.RuneCountInString(before) {
		t.Fatalf("places before and at screenshot: %+v", actions)
	}
	if actions[2].At != 0 || actions[3].At != utf8.RuneCountInString(final) {
		t.Fatalf("clamped positions: %+v", actions)
	}
}

// The model's task list carries over to the next reply while work is left.
func TestTaskListCarriesOver(t *testing.T) {
	list := "Task list, 1 of 2 done:\n[x] Find the card\n[>] Make it black\nNow: Make it black"
	earlier := []store.Message{
		{Role: "user", Content: "Make the card black"},
		{Role: "assistant", Actions: []store.Action{{Label: "update_tasks · 1 of 2 done", Result: list}, {Label: "read_file 1/a.css", Result: "x"}}},
		{Role: "user", Content: "continue"},
	}
	note := taskNote(earlier)
	if !strings.Contains(note, "still has work left:\n[x] Find the card\n[>] Make it black\n") {
		t.Fatal(note)
	}
	// Only the last reply counts, and a finished list needs no note.
	done := append(earlier[:2:2], store.Message{Role: "assistant", Actions: []store.Action{{Result: "Task list, 2 of 2 done:\n[x] a\n[x] b"}}})
	if taskNote(done) != "" || taskNote(append(earlier[:2:2], store.Message{Role: "assistant"})) != "" {
		t.Fatal("note for a finished or missing list")
	}
	if !onlyTasks([]llama.ToolCall{{Function: llama.ToolCallFunction{Name: "update_tasks"}}}) ||
		onlyTasks([]llama.ToolCall{{Function: llama.ToolCallFunction{Name: "update_tasks"}}, {Function: llama.ToolCallFunction{Name: "read_file"}}}) || onlyTasks(nil) {
		t.Fatal("wrong planning step")
	}
	if got := lastTasks(earlier[1].Actions); len(got) != 2 || got[1].State != "doing" {
		t.Fatal(got)
	}
}

// An earlier coding reply's last steps go back to the model as real calls
// and results. Shown only as prose, the model went on to narrate steps
// without calling a tool, and looped.
func TestPastStepsAreRealCalls(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	svc := New(store.Open(), llama.NewServer(), nil)
	acts := []store.Action{
		{Label: "list_files 1", Result: "index.html"},
		{Label: "read_file 1/index.html", Result: "<svg>"},
		{Label: "edit_file 1/index.html", Result: "Saved", Tool: "edit_file", Args: `{"path":"1/index.html"}`},
		{Label: "check_file 1/index.html", Result: "No problems", Tool: "check_file", Args: `{"path":"1/index.html"}`},
		{Label: "click_page 9", Result: strings.Repeat("page ", 400), Tool: "click_page", Args: `{"element":"9"}`},
	}
	chat := store.Chat{ID: "c", Coding: true, Messages: []store.Message{
		{ID: "u1", Role: "user", Content: "Fix the notes"},
		{ID: "a1", Role: "assistant", Content: "Fixed it.", Actions: acts},
		{ID: "u2", Role: "user", Content: "Now give it more room"},
	}}
	msgs, _ := svc.buildMessages(svc.here(""), chat, 2, "Now give it more room", store.Settings{})
	var roles []string
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	want := "user assistant tool assistant tool assistant tool assistant user"
	if got := strings.Join(roles[len(roles)-9:], " "); got != want {
		t.Fatalf("roles %q, want %q", got, want)
	}
	first := msgs[len(msgs)-8]
	if c := first.ToolCalls; len(c) != 1 || c[0].Function.Name != "edit_file" || c[0].Function.Arguments != `{"path":"1/index.html"}` {
		t.Fatalf("first call %+v", first.ToolCalls)
	}
	if r := fmt.Sprint(msgs[len(msgs)-3].Content); len(r) > 420 {
		t.Fatalf("result not cut short: %d", len(r))
	}
	// The older steps are noted in the user's turn, so the reply holds only
	// the model's own words.
	asked := fmt.Sprint(msgs[len(msgs)-9].Content)
	if !strings.HasPrefix(asked, "Fix the notes") || !strings.Contains(asked, stepsNote) ||
		!strings.Contains(asked, "read_file 1/index.html → <svg>") || strings.Contains(asked, "edit_file") {
		t.Fatalf("user's turn %q", asked)
	}
	if text := fmt.Sprint(msgs[len(msgs)-2].Content); text != "Fixed it." {
		t.Fatalf("reply text %q", text)
	}

	// Steps saved before calls were kept are rebuilt from their labels.
	calls, older := pastCalls(1, acts[:2])
	if len(older) != 0 || len(calls) != 4 || calls[0].ToolCalls[0].Function.Name != "list_files" || calls[0].ToolCalls[0].Function.Arguments != "{}" {
		t.Fatalf("old steps %+v", calls)
	}
}

// The side panel sees what the AI ran in one chat, until it is deleted.
func TestCommandsAreKeptPerChat(t *testing.T) {
	svc := New(nil, nil, nil)
	if got := svc.Commands("chat1", 0); got.List == nil || len(got.List) != 0 {
		t.Fatalf("a chat where nothing ran has %+v", got)
	}
	log := svc.commandLog("chat1")
	if svc.commandLog("chat1") != log || svc.commandLog("chat2") == log {
		t.Fatal("each chat needs one log of its own")
	}
	svc.ForgetCommands("chat2")
	if svc.commands["chat1"] != log || svc.commands["chat2"] != nil {
		t.Fatal("forgot the wrong chat")
	}
	svc.ForgetCommands("")
	if len(svc.commands) != 0 {
		t.Fatal("something is left")
	}
}
