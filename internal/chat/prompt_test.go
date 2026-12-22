package chat

import (
	"strings"
	"testing"
	"time"

	"openclose/internal/store"
)

// The system prompt says only what the model can't know or wouldn't do by
// itself, and keeps the user's saved preferences apart from the app's rules.
func TestSystemPromptKeepsWhatMatters(t *testing.T) {
	st := store.Settings{Name: "Sam", AboutMe: "Teaches music"}
	mem := store.Recall{Notes: []string{"Answer in British English"}, Learned: []string{"The user plays the cello"}}
	for _, chat := range []store.Chat{{}, {Coding: true}} {
		p := systemPrompt(st, mem, &chat, false)
		for _, want := range []string{time.Now().Format("January 2, 2006"), "The user's name is Sam.", "Teaches music", "- Answer in British English", "- The user plays the cello", "plain, clear language"} {
			if !strings.Contains(p, want) {
				t.Errorf("coding %v: the prompt is missing %q:\n%s", chat.Coding, want, p)
			}
		}
		for _, waste := range []string{"You are", "Markdown", "page or section"} {
			if strings.Contains(p, waste) {
				t.Errorf("coding %v: the prompt still says %q:\n%s", chat.Coding, waste, p)
			}
		}
		if strings.Index(p, "Saved preferences") < strings.Index(p, "Be honest") {
			t.Errorf("coding %v: saved preferences come before the app's own rules:\n%s", chat.Coding, p)
		}
	}
}
