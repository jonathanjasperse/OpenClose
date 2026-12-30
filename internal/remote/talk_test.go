package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"openclose/internal/llama"
)

var lookUp = llama.Tool{Type: "function", Function: llama.ToolFunction{Name: "look_up", Description: "Looks something up", Parameters: map[string]any{"type": "object"}}}

// steps is a reply in two steps: the model calls a tool, the app names the call
// its own way and answers it, and the model goes on.
func steps(t *testing.T, w *writer, effort string) (first, second llama.Result) {
	t.Helper()
	ctx := context.Background()
	r := llama.Request{Tools: []llama.Tool{lookUp}, SerialTools: true, Effort: effort, MaxTokens: 50_000, Messages: []llama.Message{
		{Role: "system", Content: "Be kind."},
		{Role: "user", Content: "Before"},
		{Role: "assistant", Content: "", ToolCalls: []llama.ToolCall{{ID: "old", Type: "function", Function: llama.ToolCallFunction{Name: "look_up", Arguments: "{}"}}}},
		{Role: "tool", ToolCallID: "old", Content: "Nothing"},
		{Role: "assistant", Content: "I see."},
		{Role: "user", Content: []llama.Part{{Type: "image_url", ImageURL: &llama.ImageURL{URL: dot}}, {Type: "text", Text: "What is this?"}}},
	}}
	first, err := w.Stream(ctx, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.ToolCalls) != 1 || first.ToolCalls[0].Function.Name != "look_up" || first.ToolCalls[0].Function.Arguments != `{"q":"grey"}` {
		t.Fatalf("the calls are %+v", first.ToolCalls)
	}
	first.ToolCalls[0].ID = "code_0_0"
	r.Messages = append(r.Messages, llama.Message{Role: "assistant", Content: first.Content, ToolCalls: first.ToolCalls, Thought: first.Thought},
		llama.Message{Role: "tool", ToolCallID: "code_0_0", Content: []llama.Part{{Type: "text", Text: "It is grey."}, {Type: "image_url", ImageURL: &llama.ImageURL{URL: dot}}}},
		llama.Message{Role: "user", Content: "Now answer."})
	second, err = w.Stream(ctx, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Content != "Grey." {
		t.Errorf("the answer is %q", second.Content)
	}
	return first, second
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

// role lists the roles of the messages in a request.
func roles(list any) string {
	var out []string
	for _, m := range list.([]any) {
		o := m.(map[string]any)
		if r, ok := o["role"].(string); ok {
			out = append(out, r)
		} else {
			out = append(out, o["type"].(string))
		}
	}
	return strings.Join(out, " ")
}

func TestClaude(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if n == 0 {
			sse(w, `{"type":"message_start","message":{"usage":{"input_tokens":5,"cache_read_input_tokens":95,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me look."}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"c2ln"}}`, `{"type":"content_block_stop","index":0}`, `{"type":"ping"}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"One moment."}}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"look_up","input":{}}}`,
				`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
				`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"grey\"}"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`, `{"type":"message_stop"}`)
			return
		}
		sse(w, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Grey."}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`, `{"type":"message_stop"}`)
	})
	w := talkTo(t, s, "claude", Model{ID: "claude-opus-5-6", Context: 1_000_000, Output: 128_000, Vision: true, Efforts: []string{"low", "medium", "high"}, Thinking: []string{"adaptive"}})
	if w.NCtx() != mostContext {
		t.Errorf("a conversation may be %d long", w.NCtx())
	}
	first, _ := steps(t, w, "medium")
	if first.Reasoning != "Let me look." || first.Content != "One moment." || first.PromptTokens != 100 || first.CompletionTokens != 42 {
		t.Errorf("got %+v", first)
	}
	body := s.asked[0]
	if body["system"] != "Be kind." || roles(body["messages"]) != "user assistant user assistant user" {
		t.Errorf("sent %s", text(body))
	}
	for _, never := range []string{"temperature", "top_p", "top_k"} {
		if body[never] != nil {
			t.Errorf("%s was sent, which it refuses", never)
		}
	}
	if text(body["output_config"]) != `{"effort":"medium"}` || text(body["thinking"]) != `{"display":"summarized","type":"adaptive"}` || body["max_tokens"] != 50_000.0 {
		t.Errorf("sent %s", text(body))
	}
	if s.heads[0].Get("x-api-key") != testKey || s.heads[0].Get("Authorization") != "" || s.heads[0].Get("anthropic-version") != messagesVersion || s.heads[0].Get("anthropic-beta") != "" {
		t.Errorf("headers %v", s.heads[0])
	}
	// The second step has the thought and the call as they were, with the app's
	// name for the call, and one message with the tool's answer and the rest.
	body = s.asked[1]
	all := body["messages"].([]any)
	if got := text(all[len(all)-2]); got != `{"content":[{"signature":"c2ln","thinking":"Let me look.","type":"thinking"},{"text":"One moment.","type":"text"},{"id":"code_0_0","input":{"q":"grey"},"name":"look_up","type":"tool_use"}],"role":"assistant"}` {
		t.Errorf("the step went back as %s", got)
	}
	answer := text(all[len(all)-1])
	if !strings.Contains(answer, `"tool_use_id":"code_0_0"`) || !strings.Contains(answer, `"media_type":"image/png"`) || !strings.Contains(answer, "Now answer.") {
		t.Errorf("the tool answered %s", answer)
	}
	if !strings.Contains(text(body["thinking"]), "drop_block") || s.heads[1].Get("anthropic-beta") == "" {
		t.Error("a changed conversation would be refused")
	}

	// Without tools to use, those called before are still listed.
	if _, err := w.Stream(context.Background(), llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"},
		{Role: "assistant", Content: "", ToolCalls: first.ToolCalls}, {Role: "tool", ToolCallID: "code_0_0", Content: ""}}}, nil); err != nil {
		t.Fatal(err)
	}
	body = s.last(t)
	if !strings.Contains(text(body["tools"]), "look_up") || text(body["tool_choice"]) != `{"type":"none"}` || text(body["output_config"]) != `{"effort":"low"}` {
		t.Errorf("sent %s", text(body))
	}
}

func TestClaudeRefusesOldThoughts(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if strings.Contains(text(body["messages"]), "signature") {
			http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: thinking block does not match"}}`, 400)
			return
		}
		sse(w, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Fine"}}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`)
	})
	w := talkTo(t, s, "claude", Model{ID: "m", Thinking: []string{"adaptive"}})
	call := []llama.ToolCall{{ID: "a", Function: llama.ToolCallFunction{Name: "look_up", Arguments: "{}"}}}
	res, err := w.Stream(context.Background(), llama.Request{Effort: "auto", Messages: []llama.Message{{Role: "user", Content: "Hi"},
		{Role: "assistant", ToolCalls: call, Content: "", Thought: &llama.Thought{Model: w.id, Data: json.RawMessage(`[{"type":"thinking","thinking":"x","signature":"y"},{"type":"tool_use"}]`)}},
		{Role: "tool", ToolCallID: "a", Content: "ok"}}}, nil)
	if err != nil || res.Content != "Fine" {
		t.Fatalf("got %+v, %v", res, err)
	}
	if text(s.last(t)["thinking"]) != `{"display":"summarized","type":"adaptive"}` {
		t.Error("it stopped showing its thoughts for that")
	}
}

func TestOpenAI(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if n == 0 {
			sse(w, `{"type":"response.created","response":{}}`,
				`{"type":"response.reasoning_summary_text.delta","summary_index":0,"delta":"Hm."}`,
				`{"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"abc"}}`,
				`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"look_up","arguments":"{\"q\":\"grey\"}","status":"completed"}}`,
				`{"type":"response.completed","response":{"usage":{"input_tokens":100,"output_tokens":20}}}`)
			return
		}
		sse(w, `{"type":"response.output_text.delta","delta":"Grey."}`, `{"type":"response.completed","response":{}}`)
	})
	w := talkTo(t, s, "openai", Model{ID: "gpt-6.2-sol", Output: 128_000, Efforts: []string{"low", "medium", "high"}})
	first, _ := steps(t, w, "high")
	if first.Reasoning != "Hm." || first.PromptTokens != 100 {
		t.Errorf("got %+v", first)
	}
	body := s.asked[0]
	if body["store"] != false || body["instructions"] != "Be kind." || body["temperature"] != nil || text(body["reasoning"]) != `{"effort":"high","summary":"auto"}` {
		t.Errorf("sent %s", text(body))
	}
	if got := roles(body["input"]); got != "user function_call function_call_output assistant user" {
		t.Errorf("the input is %s", got)
	}
	input := s.asked[1]["input"].([]any)
	if got := roles(input[5:]); got != "reasoning function_call function_call_output user" {
		t.Errorf("the second step added %s", got)
	}
	if got := text(input[5:8]); !strings.Contains(got, `"encrypted_content":"abc"`) || strings.Count(got, `"call_id":"code_0_0"`) != 2 || strings.Contains(got, "fc_1") || !strings.Contains(got, "input_image") {
		t.Errorf("the second step added %s", got)
	}
	if _, err := w.Complete(context.Background(), llama.Request{MaxTokens: 24, Messages: []llama.Message{{Role: "user", Content: "Title"}}}); err != nil {
		t.Fatal(err)
	}
	if body := s.last(t); text(body["reasoning"]) != `{"effort":"low"}` || body["max_output_tokens"].(float64) < 1000 {
		t.Errorf("a helper asked for %s", text(body))
	}
}

func TestGemini(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if n == 0 {
			sse(w, `{"choices":[{"delta":{"content":"<thought>It may","extra_content":{"google":{"thought":true}}}}]}`,
				`{"choices":[{"delta":{"content":" be grey."}}]}`,
				`{"choices":[{"delta":{"content":"</thought>A moment."}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"f1","type":"function","function":{"name":"look_up","arguments":"{\"q\":\"grey\"}"},"extra_content":{"google":{"thought_signature":"sig"}}}]},"finish_reason":"tool_calls"}]}`, `[DONE]`)
			return
		}
		sse(w, `{"choices":[{"delta":{"content":"Grey."},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`, `[DONE]`)
	})
	w := talkTo(t, s, "gemini", Model{ID: "gemini-4-neon"})
	first, _ := steps(t, w, "high")
	if first.Reasoning != "It may be grey." || first.Content != "A moment." {
		t.Errorf("thought %q, said %q", first.Reasoning, first.Content)
	}
	if got := text(s.asked[0]["extra_body"]); got != `{"google":{"thinking_config":{"include_thoughts":true,"thinking_level":"high"}}}` {
		t.Errorf("sent %s", got)
	}
	got := text(s.asked[1]["messages"])
	if !strings.Contains(got, `"thought_signature":"sig"`) || strings.Contains(got, "reasoning_content") {
		t.Errorf("sent %s", got)
	}
	if roles(s.asked[1]["messages"]) != "system user assistant tool assistant user assistant tool user user" {
		t.Errorf("the picture is in the wrong place: %s", roles(s.asked[1]["messages"]))
	}
}

// Some give the calls of one message the same index.
func TestCallsWithOneIndex(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"tool_calls":[{"id":"a","function":{"name":"look_up","arguments":"{\"q\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"1}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"id":"b","function":{"name":"look_up","arguments":"{\"q\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"2}"}}]},"finish_reason":"tool_calls"}]}`)
	})
	w := talkTo(t, s, "gemini", Model{ID: "m"})
	res, err := w.Stream(context.Background(), llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}}}, nil)
	if err != nil || len(res.ToolCalls) != 2 || res.ToolCalls[0].Function.Arguments != `{"q":1}` || res.ToolCalls[1].Function.Arguments != `{"q":2}` {
		t.Errorf("got %+v, %v", res.ToolCalls, err)
	}
}

func TestThoughtsGoBackWhereTheyMust(t *testing.T) {
	answer := func(w http.ResponseWriter, n int, body map[string]any) {
		if n == 0 {
			sse(w, `{"choices":[{"delta":{"reasoning_content":"Hm."}}]}`, `{"choices":[{"delta":{"content":"","tool_calls":[{"index":0,"id":"x","function":{"name":"look_up","arguments":"{\"q\":\"grey\"}"}}]},"finish_reason":"tool_calls"}]}`, `[DONE]`)
			return
		}
		sse(w, `{"choices":[{"delta":{"content":"Grey."},"finish_reason":"stop"}]}`, `[DONE]`)
	}
	for _, c := range []struct {
		kind, effort string
		thoughts     []string // of the three messages the model wrote
		sends        map[string]string
	}{
		{"deepseek", "medium", []string{lost, lost, "Hm."}, map[string]string{"thinking": `{"type":"enabled"}`, "reasoning_effort": `"high"`, "max_tokens": `50000`, "temperature": `null`}},
		{"deepseek", "off", []string{"", "", ""}, map[string]string{"thinking": `{"type":"disabled"}`, "reasoning_effort": `null`}},
		{"kimi", "high", []string{lost, "", "Hm."}, map[string]string{"reasoning_effort": `"high"`, "max_tokens": `null`, "max_completion_tokens": `50000`, "temperature": `null`}},
		{"kimi", "off", []string{"", "", ""}, map[string]string{"reasoning_effort": `"low"`}},
		{"zai", "auto", []string{"", "", "Hm."}, map[string]string{"thinking": `{"clear_thinking":true,"type":"enabled"}`, "reasoning_effort": `null`, "tool_stream": `true`}},
		{"zai", "off", []string{"", "", ""}, map[string]string{"reasoning_effort": `"low"`}},
		{Server, "low", []string{"", "", "Hm."}, map[string]string{"chat_template_kwargs": `{"enable_thinking":true}`, "reasoning_effort": `"low"`, "parallel_tool_calls": `false`, "return_progress": `null`}},
	} {
		s := start(t, nil, answer)
		w := talkTo(t, s, c.kind, Model{ID: "m", Output: 65_536, Context: 100_000, Efforts: []string{"low", "high", "max"}})
		steps(t, w, c.effort)
		for key, want := range c.sends {
			if got := text(s.asked[1][key]); got != want {
				t.Errorf("%s, %s: %s is %s, not %s", c.kind, c.effort, key, got, want)
			}
		}
		var got []string
		for _, m := range s.asked[1]["messages"].([]any) {
			if o := m.(map[string]any); o["role"] == "assistant" {
				thought, _ := o["reasoning_content"].(string)
				got = append(got, thought)
			}
		}
		if !slices.Equal(got, c.thoughts) {
			t.Errorf("%s, %s: the thoughts are %q", c.kind, c.effort, got)
		}
	}
}

// Another model can't use what this one thought, so it isn't given it.
func TestThoughtsOfAnotherModelStayBehind(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		sse(w, `{"type":"response.output_text.delta","delta":"Yes."}`, `{"type":"response.completed","response":{}}`)
	})
	w := talkTo(t, s, "openai", Model{ID: "m"})
	_, err := w.Stream(context.Background(), llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}, {Role: "assistant", Content: "Well.",
		Thought: &llama.Thought{Model: "remote:x:other", Text: "Secret", Data: json.RawMessage(`[{"type":"reasoning","encrypted_content":"abc"}]`)}}, {Role: "user", Content: "Go on"}}}, nil)
	if err != nil || strings.Contains(text(s.last(t)), "abc") || strings.Contains(text(s.last(t)), "Secret") {
		t.Errorf("sent %s, %v", text(s.last(t)), err)
	}
}

func TestListsOfModels(t *testing.T) {
	for _, c := range []struct{ kind, list, shown, all string }{
		{"openai", `{"data":[{"id":"gpt-6-luna"},{"id":"gpt-6-luna-2026-10-01"},{"id":"gpt-image-3"},{"id":"text-embedding-4"},{"id":"gpt-6.2-sol"},{"id":"gpt-4o-realtime"},{"id":"gpt-5"}]}`, "gpt-6-luna gpt-6.2-sol", "gpt-6-luna gpt-6.2-sol gpt-5"},
		{"gemini", `{"data":[{"id":"models/gemini-4-neon"},{"id":"models/gemini-4-neon-tts"},{"id":"models/text-embedding-004"}]}`, "gemini-4-neon", "gemini-4-neon"},
		{"claude", `{"data":[{"id":"claude-opus-5-6","display_name":"Claude Opus 5.6","max_input_tokens":1000000,"max_tokens":128000,"capabilities":{"image_input":{"supported":true},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true}},"thinking":{"types":{"adaptive":{"supported":true},"disabled":{"supported":false}}}}},{"id":"claude-opus-5-5"},{"id":"claude-haiku-5-5"}]}`, "claude-opus-5-6 claude-haiku-5-5", "claude-opus-5-6 claude-opus-5-5 claude-haiku-5-5"},
		{"kimi", `{"data":[{"id":"kimi-k9","context_length":262144,"supports_image_in":true},{"id":"moonshot-v1-8k"}]}`, "kimi-k9", "kimi-k9"},
		{"mistral", `{"data":[{"id":"mistral-large-latest","max_context_length":262144,"capabilities":{"completion_chat":true,"function_calling":true,"vision":true}},{"id":"mistral-embed","capabilities":{"completion_chat":false}}]}`, "mistral-large-latest", "mistral-large-latest"},
		{"openrouter", `{"data":[{"id":"a/b","name":"A: B","context_length":128000,"architecture":{"input_modalities":["text","image"]},"supported_parameters":["tools","reasoning"],"top_provider":{"max_completion_tokens":null}}]}`, "", "a/b"},
	} {
		s := start(t, map[string]string{"/models": c.list}, nil)
		w := talkTo(t, s, c.kind, Model{})
		f, err := w.set.look(context.Background(), w.maker, s.URL, testKey)
		if err != nil {
			t.Errorf("%s: %v", c.kind, err)
			continue
		}
		var shown, all []string
		for _, m := range f.models {
			all = append(all, m.ID)
			if m.Shown {
				shown = append(shown, m.ID)
			}
		}
		if strings.Join(shown, " ") != c.shown || strings.Join(all, " ") != c.all {
			t.Errorf("%s shows %v of %v", c.kind, shown, all)
		}
		if m := f.models[0]; m.Context == 0 && c.kind != "openai" || c.kind != "deepseek" && !m.Vision || m.NoTools {
			t.Errorf("%s: %+v", c.kind, m)
		}
	}
	// Z.ai has no list, so its key is tried with a greeting.
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) { w.Write([]byte(`{}`)) })
	w := talkTo(t, s, "zai", Model{})
	if f, err := w.set.look(context.Background(), w.maker, s.URL, testKey); err != nil || len(f.models) < 5 || s.last(t)["max_tokens"] != 1.0 {
		t.Errorf("Z.ai: %+v, %v", f, err)
	}
}
