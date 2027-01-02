package chat

import (
	"strings"
	"testing"

	"openclose/internal/apps"
	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

func TestAppsAreOfferedOnlyWhenSwitchedOn(t *testing.T) {
	d := newDesk(t)
	has := func(tools []llama.Tool) bool {
		for _, x := range tools {
			if coding.IsAppTool(x.Function.Name) {
				return true
			}
		}
		return false
	}
	off, on := store.Settings{SystemPromptOff: true}, store.Settings{SystemPromptOff: true, AppControl: true}
	if has(d.agentTools(off, false, nil, "")) || strings.Contains(systemPrompt(off, store.Recall{}, &store.Chat{Agent: true}, false), coding.AppNote) {
		t.Error("apps are offered while the switch is off")
	}
	if has(d.agentTools(on, false, nil, "")) != apps.Ready() || strings.Contains(systemPrompt(on, store.Recall{}, &store.Chat{Agent: true}, false), coding.AppNote) != apps.Ready() {
		t.Error("apps aren't offered where they work")
	}
	t.Logf("about %d tokens more", toolsTokens(coding.AppTools())+estimateTokens(coding.AppNote))
	s := coding.Session{Permission: "yolo", Live: coding.NewLive()}
	if has(s.Tools()) {
		t.Error("coding mode offers apps by itself")
	}
	s = coding.Session{Permission: "read", UseApp: coding.Session{}.UseApp}
	if has(s.Tools()) || strings.Contains(s.Instructions(), coding.AppNote) {
		t.Error("apps are offered in Read only")
	}
	// What an app showed was written by others.
	if !readsOther(store.Action{Tool: "look_at_app"}) {
		t.Error("what an app shows counts as the user's own words")
	}
}

func TestOlderLooksMakeRoom(t *testing.T) {
	log := []llama.Message{
		{Role: "assistant", ToolCalls: []llama.ToolCall{{ID: "a", Function: llama.ToolCallFunction{Name: "look_at_app"}}, {ID: "b", Function: llama.ToolCallFunction{Name: "find_files"}}}},
		{Role: "tool", ToolCallID: "a", Content: "Notes, window x.\n" + strings.Repeat("line\n", 200)},
		{Role: "tool", ToolCallID: "b", Content: "one\ntwo"},
		{Role: "assistant", ToolCalls: []llama.ToolCall{{ID: "c", Function: llama.ToolCallFunction{Name: "use_app"}}}},
		{Role: "tool", ToolCallID: "c", Content: "Clicked.\nNotes shows this"},
	}
	forgetLooks(log)
	if got := log[1].Content.(string); !strings.HasPrefix(got, "Notes, window x.\n(") || len(got) > 80 {
		t.Error(got)
	}
	if log[2].Content != "one\ntwo" || log[4].Content != "Clicked.\nNotes shows this" {
		t.Error("too much was forgotten")
	}
}

// The model is told what is really running, so it never gives an address that
// is gone.
func TestTheModelKnowsWhichWebAppsRun(t *testing.T) {
	was := []store.Message{{Role: "assistant", Actions: []store.Action{{Tool: "start_app", Result: "It is running at http://localhost:5000/ in a copy"}}}}
	if got := appNote(was, []coding.Running{{URL: "http://localhost:5000/", Command: "npm run dev", Where: "shop"}}); !strings.Contains(got, "http://localhost:5000/ (npm run dev, in shop)") {
		t.Error(got)
	}
	if got := appNote(was, nil); !strings.Contains(got, "has stopped") {
		t.Error(got)
	}
	if got := appNote(nil, nil); got != "" {
		t.Error(got)
	}
}

// The model is told when the files its earlier commands left in the copy are
// gone, and only then.
func TestTheModelKnowsWhenItsCopyIsGone(t *testing.T) {
	was := []store.Message{{Role: "assistant", Actions: []store.Action{{Tool: "run_command", Result: "Passed (exit code 0) in 1 s.\n[In your copy of the project, this made game.js."}}}}
	if got := copyNote(was, false); !strings.Contains(got, "is gone") {
		t.Error(got)
	}
	if got := copyNote(was, true) + copyNote(nil, false) + copyNote([]store.Message{{Actions: []store.Action{{Tool: "run_command", Result: "Passed"}}}}, false); got != "" {
		t.Error(got)
	}
}
