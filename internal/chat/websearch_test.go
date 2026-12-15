package chat

import (
	"testing"

	"openclose/internal/llama"
)

func TestToolQuery(t *testing.T) {
	for args, want := range map[string]string{
		`{"query":"artemis  news"}`:   "artemis news",
		`{"q":"weather in Oslo"}`:     "weather in Oslo",
		`"bare string query"`:         "bare string query",
		`{"query":""}`:                "",
		`{}`:                          "",
		`not json at all`:             "not json at all",
		`{"query": "  spaced out  "}`: "spaced out",
	} {
		if got := toolQuery(args); got != want {
			t.Errorf("toolQuery(%s) = %q, want %q", args, got, want)
		}
	}
}

func TestToolLogRoundTrip(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	log := []llama.Message{
		{Role: "assistant", Content: "", ToolCalls: []llama.ToolCall{{ID: "a", Type: "function",
			Function: llama.ToolCallFunction{Name: "web_search", Arguments: `{"query":"x"}`}}}},
		{Role: "tool", ToolCallID: "a", Content: "results"},
	}
	saveToolLog("chat1", "msg1", log)
	got := loadToolLog("chat1", "msg1")
	if len(got) != 2 || got[0].ToolCalls[0].Function.Arguments != `{"query":"x"}` || got[1].ToolCallID != "a" {
		t.Fatalf("round trip lost data: %+v", got)
	}
	saveToolLog("chat1", "msg1", nil)
	if loadToolLog("chat1", "msg1") != nil {
		t.Errorf("empty log should remove the saved searches")
	}
}
