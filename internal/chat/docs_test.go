package chat

import (
	"strings"
	"testing"

	"openclose/internal/store"
)

// The Docs section shows the prompt the user would get, even while it is off.
func TestPromptsShowWhatIsSent(t *testing.T) {
	p := Prompts(store.Settings{Name: "Sam", SystemPromptOff: true}, store.Recall{})
	if !strings.Contains(p.Chat, "Today is") || !strings.Contains(p.Chat, "Sam") {
		t.Errorf("the chat prompt is missing: %q", p.Chat)
	}
	if !strings.Contains(p.Sheets, "SPREADSHEETS") || !strings.Contains(p.Finish, "steps") || !strings.Contains(p.Attachments, "page or section") {
		t.Errorf("a prompt piece is missing: %+v", p)
	}
	if WebSearchTool().Function.Name != "web_search" {
		t.Error("the web search tool is missing")
	}
}
