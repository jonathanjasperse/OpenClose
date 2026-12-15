package chat

import (
	"context"
	"strings"
	"testing"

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
	if !svc.approve(context.Background(), "chat1", "answer1", "edit", "change", &store.Change{Path: "a.go"}) {
		t.Fatal("approved action rejected")
	}
	// The card is taken away as soon as the user answers.
	if len(resolved) != 1 || resolved[0] == "" {
		t.Fatal("answer not reported", resolved)
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc.Emit = func(e Event) { id = e.RequestID; cancel() }
	if svc.approve(ctx, "chat1", "answer1", "edit", "change", nil) || svc.ResolveAction(id, true) {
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
	settings := store.Settings{Memories: []string{"Use tabs"}, SystemPromptOff: true}
	if systemPrompt(settings, &store.Chat{}, false) != "" {
		t.Fatal("normal prompt is off")
	}
	prompt := systemPrompt(settings, &store.Chat{Coding: true, Summary: "Keep tests"}, false)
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
