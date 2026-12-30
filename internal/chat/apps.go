package chat

// The user's own apps, for agent mode and coding mode. What the AI may do with
// them is decided in internal/apps. Here each chat gets its own permissions,
// and the card that asks for them.

import (
	"context"
	"strings"

	"openclose/internal/apps"
	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// maxAppSteps is how many tool rounds an agent's reply may take when it can use
// apps, where each click is a step.
const maxAppSteps = 30

// appsOn says whether the AI may be given apps at all.
func appsOn(st store.Settings) bool { return st.AppControl && apps.Ready() }

func (s *Service) desk(chatID string) *apps.Desk {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desks == nil {
		s.desks = map[string]*apps.Desk{}
	}
	if s.desks[chatID] == nil {
		s.desks[chatID] = apps.NewDesk()
	}
	return s.desks[chatID]
}

// useApp runs one of the app tools for a reply. The user is asked about each
// new app in every mode, also when the AI may change projects without asking.
func (s *Service) useApp(ctx context.Context, chatID, asstID string, c llama.ToolCall, live *coding.Live, budget int, vision bool, then string) (label, out string) {
	t := apps.Turn{Reply: asstID, Budget: budget,
		On:  func() bool { return appsOn(s.Store.Settings()) },
		Ask: func(q, detail string) bool { return s.approve(ctx, chatID, asstID, q, detail, then, nil) }}
	if vision {
		t.Shot = live.Attach
	}
	return s.desk(chatID).Call(ctx, t, c.Function.Name, coding.ReadArgs(c.Function.Arguments))
}

// forgetLooks cuts what earlier steps saw in apps down to its first line, when
// the model is running out of room. Only the newest look still matters.
func forgetLooks(log []llama.Message) (tokens int) {
	names := map[string]string{}
	last := -1
	for i, m := range log {
		for _, c := range m.ToolCalls {
			names[c.ID] = c.Function.Name
		}
		if m.Role == "tool" && coding.IsAppTool(names[m.ToolCallID]) {
			last = i
		}
	}
	for i := range log {
		m := &log[i]
		if i != last && m.Role == "tool" && coding.IsAppTool(names[m.ToolCallID]) {
			text, _ := m.Content.(string)
			if parts, ok := m.Content.([]llama.Part); ok && len(parts) > 0 {
				text = parts[0].Text
			}
			first, _, more := strings.Cut(text, "\n")
			if more {
				first += "\n(What it showed then is left out.)"
			}
			m.Content = first
		}
		tokens += toolMsgTokens(*m)
	}
	return tokens
}
