package chat

import (
	"openclose/internal/store"
	"strings"
	"testing"
)

func TestVisualsInChat(t *testing.T) {
	for text, want := range map[string]bool{"Show me a photo of the Alps": true, "find two images of Berlin": true, "describe the attached image": false, "draw a diagram": false} {
		if wantsPicture(text) != want {
			t.Errorf("picture intent %q", text)
		}
	}
	for _, coding := range []bool{true, false} {
		p := systemPrompt(store.Settings{}, store.Recall{}, &store.Chat{Coding: coding}, false)
		if strings.Contains(p, "```mermaid") == coding || strings.Contains(p, "```chart") == coding || strings.Contains(p, "```calculator") == coding {
			t.Errorf("diagram instructions for coding=%t", coding)
		}
	}
}
