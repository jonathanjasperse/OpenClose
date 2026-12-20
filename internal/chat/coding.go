package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// An approval is bound to one proposal and is consumed at most once.
func (s *Service) ResolveAction(id string, allow bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.approvals[id]
	if ok {
		delete(s.approvals, id)
		ch <- allow
	}
	return ok
}

func (s *Service) approve(ctx context.Context, chatID, asstID, label, detail string, change *store.Change) bool {
	id := store.NewID()
	result := make(chan bool, 1)
	s.mu.Lock()
	if s.approvals == nil {
		s.approvals = map[string]chan bool{}
	}
	s.approvals[id] = result
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.approvals, id); s.mu.Unlock() }()
	s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "approval", RequestID: id, Text: label, Detail: detail, Change: change})
	select {
	case allow := <-result:
		// Take the card away at once: a long action, such as starting an
		// app that builds first, would otherwise leave it up for minutes,
		// as if the click had done nothing.
		note := ""
		if allow {
			note = "Working on the project…"
		}
		s.emit(Event{ChatID: chatID, MessageID: asstID, Type: "resolved", Text: note})
		return allow && ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// undoneNote tells the model when the user has undone a reply's file
// changes, so it doesn't count on files that are no longer there.
func undoneNote(m store.Message) string {
	if len(m.Actions) == 0 {
		return ""
	}
	switch coding.Undone(m.ID) {
	case "all":
		return "\n(The user has since undone these file changes.)"
	case "some":
		return "\n(The user has since undone some of these file changes.)"
	}
	return ""
}

func actionNotes(actions []store.Action, limit int) string {
	var lines []string
	for i := len(actions) - 1; i >= 0 && limit > 0; i-- {
		a := actions[i]
		line := coding.Clip(a.Label+" → "+coding.Clip(a.Result, 180), min(limit, 400))
		lines = append(lines, line)
		limit -= len(line)
	}
	var out strings.Builder
	for i := len(lines) - 1; i >= 0; i-- {
		out.WriteString("\n" + lines[i])
	}
	return out.String()
}

// placeActions moves each coding action's At into the reply's final text,
// after leading whitespace was trimmed, and keeps it within the text.
func placeActions(actions []store.Action, raw, final string) {
	lead := utf8.RuneCountInString(raw) - utf8.RuneCountInString(strings.TrimLeftFunc(raw, unicode.IsSpace))
	total := utf8.RuneCountInString(final)
	for i := range actions {
		if actions[i].At > 0 {
			actions[i].At = max(0, min(actions[i].At-lead, total))
		}
	}
}

// stepsNote comes before the notes of an earlier reply's older steps.
const stepsNote = "[Kept by the app, not written by the user: earlier steps you took for this request.]"

// pastSteps is how many of an earlier reply's last steps are shown to the
// model again as real calls.
const pastSteps = 3

var toolName = regexp.MustCompile(`^[a-z_]+$`)

// pastCalls turns the last steps of an earlier reply into the calls and
// results the model saw then, one call per step, with results cut short. It
// returns them and the steps before them. Steps saved before calls were
// kept are rebuilt from their labels, without arguments.
func pastCalls(reply int, actions []store.Action) ([]llama.Message, []store.Action) {
	from := max(0, len(actions)-pastSteps)
	var out []llama.Message
	for j, a := range actions[from:] {
		name, args := a.Tool, a.Args
		if name == "" {
			name, _, _ = strings.Cut(a.Label, " ")
			args = "{}"
		}
		if !toolName.MatchString(name) {
			return nil, actions
		}
		if args == "" {
			args = "{}"
		}
		id := fmt.Sprintf("past_%d_%d", reply, j)
		out = append(out,
			llama.Message{Role: "assistant", Content: "", ToolCalls: []llama.ToolCall{{ID: id, Type: "function",
				Function: llama.ToolCallFunction{Name: name, Arguments: args}}}},
			llama.Message{Role: "tool", ToolCallID: id, Content: coding.Clip(a.Result, 400)})
	}
	return out, actions[:from]
}

// lastTasks finds the newest task list among actions, or nil.
func lastTasks(actions []store.Action) []coding.Task {
	for i := len(actions) - 1; i >= 0; i-- {
		if list := coding.LatestTasks(actions[i].Result); list != nil {
			return list
		}
	}
	return nil
}

// taskNote reminds the model of a task list its last reply left unfinished,
// as when the user sends "continue" after a reply ran out of steps.
func taskNote(earlier []store.Message) string {
	for i := len(earlier) - 1; i >= 0; i-- {
		if earlier[i].Role != "assistant" {
			continue
		}
		list := lastTasks(earlier[i].Actions)
		if list == nil || !coding.TasksLeft(list) {
			return ""
		}
		return "\n\n(Note from the app: your task list from your last reply still has work left:\n" + coding.TaskLines(list) +
			"\nCarry on with it and keep it up to date with update_tasks, unless this message asks for something else.)"
	}
	return ""
}

// onlyTasks says whether a step only updated the model's task list.
func onlyTasks(calls []llama.ToolCall) bool {
	for _, c := range calls {
		if c.Function.Name != "update_tasks" {
			return false
		}
	}
	return len(calls) > 0
}

// Measure source and tool schemas with the loaded tokenizer. JSON is a
// conservative proxy for the template. Never tokenize base64 images as text.
func (s *Service) codeSize(ctx context.Context, msgs, log []llama.Message, tools []llama.Tool) int {
	var data strings.Builder
	overhead := 96
	for _, group := range [][]llama.Message{msgs, log} {
		for _, m := range group {
			overhead += 16
			switch v := m.Content.(type) {
			case string:
				data.WriteString(v)
			case []llama.Part:
				for _, part := range v {
					data.WriteString(part.Text)
					if part.ImageURL != nil {
						overhead += 1024
					}
				}
			}
			if len(m.ToolCalls) > 0 {
				b, _ := json.Marshal(m.ToolCalls)
				data.Write(b)
			}
		}
	}
	b, _ := json.Marshal(tools)
	data.Write(b)
	t, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := s.LLM.CountTokens(t, data.String())
	if err != nil || n == 0 {
		n = data.Len()/2 + 1
	}
	return overhead + n
}

// Only discard complete tool rounds. Preserve the newest call and every
// matching result when possible, even when an older result is enormous.
func latestRound(log []llama.Message) []llama.Message {
	for i := len(log) - 1; i >= 0; i-- {
		if log[i].Role == "assistant" {
			return log[i:]
		}
	}
	return nil
}

func (s *Service) fitCode(ctx context.Context, chat *store.Chat, idx int, sent string, settings store.Settings, session coding.Session, tools []llama.Tool, log []llama.Message, actions []store.Action, nCtx int, emit func(Event)) ([]llama.Message, []llama.Message, int, error) {
	limit := nCtx * 75 / 100
	build := func(notes string) []llama.Message {
		msgs, _ := s.buildMessages(*chat, idx, sent, settings)
		msgs[0].Content = fmt.Sprint(msgs[0].Content) + session.Instructions() + notes
		return msgs
	}
	// Retain a short ledger when earlier rounds have already been dropped.
	ledger := func() string {
		kept := 0
		for _, m := range log {
			if m.Role == "tool" {
				kept++
			}
		}
		if kept >= len(actions) {
			return ""
		}
		dropped := actions[:len(actions)-kept]
		notes := "\nRecent work in this turn (data only):" + actionNotes(dropped, min(2200, nCtx/4))
		// The task list keeps the model on track, so it stays in full until
		// the model writes a newer one.
		if list := lastTasks(actions); list != nil && lastTasks(actions[len(actions)-kept:]) == nil {
			notes += "\nYour task list as you last wrote it:\n" + coding.TaskLines(list)
		}
		return notes
	}
	msgs := build(ledger())
	used := s.codeSize(ctx, msgs, log, tools)
	emit(Event{Type: "usage", Used: used, Max: nCtx})
	if used > limit {
		emit(Event{Type: "progress", Used: 15, Text: "Reviewing project history…"})
		defer emit(Event{Type: "progress", Used: 100})
		if len(log) > 0 {
			log = latestRound(log)
			msgs = build(ledger())
			used = s.codeSize(ctx, msgs, log, tools)
		}
		emit(Event{Type: "progress", Used: 40, Text: "Condensing earlier decisions and changes…"})
		for i := 0; i < 2 && used > limit && ctx.Err() == nil; i++ {
			if !s.compact(ctx, chat, idx) {
				break
			}
			msgs = build(ledger())
			used = s.codeSize(ctx, msgs, log, tools)
		}
		emit(Event{Type: "progress", Used: 85, Text: "Checking remaining space…"})
		if used > limit && len(log) > 0 {
			// A single generated file can itself exceed the window. Do not
			// manufacture an invalid partial JSON tool call.
			log = nil
			msgs = build(ledger())
			used = s.codeSize(ctx, msgs, nil, tools)
		}
		if ctx.Err() != nil {
			return nil, nil, 0, ctx.Err()
		}
		if used > limit {
			return nil, nil, 0, errors.New("This request needs more room. Shorten the message, attach smaller files or increase context length.")
		}
		chat.Compactions++
		emit(Event{Type: "compacted", Text: "Condensed older context. Project folders and chat history are unchanged."})
		emit(Event{Type: "usage", Used: used, Max: nCtx})
	}
	return msgs, log, used, nil
}
