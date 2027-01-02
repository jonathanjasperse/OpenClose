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

	"openclose/internal/apps"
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

// then is what the status says once the user has allowed it.
func (s *Service) approve(ctx context.Context, chatID, asstID, label, detail, then string, change *store.Change) bool {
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
			note = then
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

// appNote tells the model which of the web apps it started are still up. It
// can't know: the user may have stopped one, or closed OpenClose since.
func appNote(earlier []store.Message, running []coding.Running) string {
	if len(running) > 0 {
		var list []string
		for _, r := range running {
			list = append(list, fmt.Sprintf("%s (%s, in %s)", r.URL, r.Command, r.Where))
		}
		return "\n\n(Note from the app: still running from your earlier replies: " + strings.Join(list, "; ") + ".)"
	}
	for i := len(earlier) - 1; i >= 0; i-- {
		for _, a := range earlier[i].Actions {
			if a.Tool == "start_app" && strings.HasPrefix(a.Result, "It is running at") {
				return "\n\n(Note from the app: the web app you started earlier has stopped, so its address doesn't open any more.)"
			}
		}
	}
	return ""
}

// copyNote tells the model that the copy its earlier commands left files in is
// gone, when it is: OpenClose was closed since, or other chats needed the room.
// Their results, which it still sees, say that the files are there.
func copyNote(earlier []store.Message, kept bool) string {
	if kept {
		return ""
	}
	for i := len(earlier) - 1; i >= 0; i-- {
		for _, a := range earlier[i].Actions {
			if coding.LeftInCopy(a.Result) {
				return "\n\n(Note from the app: the copy of the project that your earlier commands ran in is gone, with the files that only it had. Your next command starts with a new one, so build or install again what you need there.)"
			}
		}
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
func (s *Service) codeSize(ctx context.Context, ai *brain, msgs, log []llama.Message, tools []llama.Tool) int {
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
	n, err := ai.CountTokens(t, data.String())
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

// codeLimit is how much of what the model can hold a coding request may fill
// before earlier work is condensed. The rest is for what it writes.
func codeLimit(nCtx int) int { return nCtx * 75 / 100 }

// codeMessages is the conversation as a coding model gets it.
func (s *Service) codeMessages(ai *brain, chat *store.Chat, idx int, sent string, settings store.Settings, session coding.Session, notes string) []llama.Message {
	msgs, _ := s.buildMessages(ai, *chat, idx, sent, settings)
	msgs[0].Content = fmt.Sprint(msgs[0].Content) + session.Instructions() + notes
	return msgs
}

// codingSession is what a coding reply is given to work with. The start of the
// prompt follows from it, so that reading ahead reads the same one. What needs
// the reply itself is filled in by run.
func (s *Service) codingSession(ai *brain, chat *store.Chat, req SendRequest, settings store.Settings, skills bool, nCtx int, live *coding.Live) coding.Session {
	none := func(string) string { return "" }
	// One tool result may fill about an eighth of what the model can hold.
	session := coding.Session{Folders: req.Folders, Permission: req.Permission, Image: settings.SandboxImage, Chat: chat.ID,
		Budget: max(6000, min(24000, nCtx*42/100)), Live: live, Vision: ai.Vision(), Packages: !settings.NoPackageDownloads,
		Plugins: settings.PluginTesting, SendShot: s.shotSaver(chat.ID), Shell: s.Shell}
	if skills {
		session.UseSkill, session.Skills = none, chat.SkillList
	}
	if !settings.NoAutoSkills {
		session.SaveSkill = func(string, string, string) string { return "" }
	}
	// Taking a tool away changes the start of the prompt, and the engine would
	// read the whole chat again. So once a chat has web search, it stays
	// listed, and says that it is off when it is.
	if chat.Coding && s.Search != nil && (!settings.NoCodingSearch || chat.CanSearch) {
		chat.CanSearch = true
		session.Search = func(context.Context, string) string { return searchOff }
	}
	if appsOn(settings) {
		session.UseApp = func(context.Context, llama.ToolCall) (string, string) { return "", apps.Off }
	}
	return session
}

const searchOff = "The user has switched web search off, so nothing was looked up. Go on without it, and don't try again. If your answer depends on it, tell the user that web search is off and what you couldn't check."

func (s *Service) fitCode(ctx context.Context, ai *brain, chat *store.Chat, idx int, sent string, settings store.Settings, session coding.Session, tools []llama.Tool, log []llama.Message, actions []store.Action, nCtx int, emit func(Event)) ([]llama.Message, []llama.Message, int, error) {
	limit := codeLimit(nCtx)
	build := func(notes string) []llama.Message { return s.codeMessages(ai, chat, idx, sent, settings, session, notes) }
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
	used := s.codeSize(ctx, ai, msgs, log, tools)
	emit(Event{Type: "usage", Used: used, Max: nCtx})
	if used > limit {
		emit(Event{Type: "progress", Used: 15, Text: "Reviewing project history…"})
		defer emit(Event{Type: "progress", Used: 100})
		if len(log) > 0 {
			log = latestRound(log)
			msgs = build(ledger())
			used = s.codeSize(ctx, ai, msgs, log, tools)
		}
		emit(Event{Type: "progress", Used: 40, Text: "Condensing earlier decisions and changes…"})
		for i := 0; i < 2 && used > limit && ctx.Err() == nil; i++ {
			if !s.compact(ctx, ai, chat, idx) {
				break
			}
			msgs = build(ledger())
			used = s.codeSize(ctx, ai, msgs, log, tools)
		}
		emit(Event{Type: "progress", Used: 85, Text: "Checking remaining space…"})
		if used > limit && len(log) > 0 {
			// A single generated file can itself exceed the window. Do not
			// manufacture an invalid partial JSON tool call.
			log = nil
			msgs = build(ledger())
			used = s.codeSize(ctx, ai, msgs, nil, tools)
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
