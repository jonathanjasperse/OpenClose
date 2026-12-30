package remote

// Chat completions, the way of speaking OpenAI came up with first. Servers for
// models of one's own and nearly every service take it, each with something of
// its own on top.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"openclose/internal/llama"
)

type chats struct {
	w   *writer
	say func(llama.Delta)

	res       llama.Result
	content   strings.Builder
	reasoning strings.Builder
	calls     []*llama.ToolCall
	slots     []int             // the index each call came with
	extras    []json.RawMessage // Gemini's signature of each call
	details   []json.RawMessage // OpenRouter's thoughts, as they came
	thought   bool              // inside Gemini's <thought>
	ended     bool
}

func (c *chats) body(r llama.Request) (map[string]any, string) {
	w := c.w
	kind := w.maker.Kind
	on, level := thinks(r)
	body := map[string]any{
		"model": w.model.ID, "stream": true, "stream_options": map[string]any{"include_usage": true},
		"messages": c.messages(r.Messages, on),
	}
	if len(r.Stop) > 0 {
		body["stop"] = r.Stop
	}
	if r.MaxTokens > 0 {
		body["max_tokens"] = w.output(r)
	}
	temp := r.Temperature
	if temp == 0 {
		temp = 0.7
	}

	switch kind {
	case Server, Other:
		body["temperature"], body["top_p"] = temp, 0.95
		if kind == Server {
			body["top_k"], body["min_p"] = 40, 0.05
			body["chat_template_kwargs"] = map[string]any{"enable_thinking": on}
		}
		if on && level != "" {
			body["reasoning_effort"] = level
		}
		if w.model.Engine == llamaCpp {
			body["cache_prompt"], body["return_progress"] = true, true
			if !on {
				body["thinking_budget_tokens"] = 0 // for templates without that switch
			}
		}
	case "gemini":
		// Google advises against another temperature than its own.
		think := map[string]any{"thinking_level": "low"}
		if on {
			think = map[string]any{"include_thoughts": true}
			if level != "" {
				think["thinking_level"] = level
			}
		}
		body["extra_body"] = map[string]any{"google": map[string]any{"thinking_config": think}}
	case "deepseek":
		body["thinking"] = map[string]any{"type": map[bool]string{true: "enabled", false: "disabled"}[on]}
		if !on {
			body["temperature"] = temp
		}
		if on && level != "" {
			body["reasoning_effort"] = w.level(level)
		}
	case "zai":
		body["temperature"], body["tool_stream"] = temp, true
		if !on && len(w.model.Efforts) == 0 {
			body["thinking"] = map[string]any{"type": "disabled"}
			break
		}
		// The thoughts of earlier replies aren't kept, so it is told not to
		// expect them. Its newest models always think.
		body["thinking"] = map[string]any{"type": "enabled", "clear_thinking": true}
		if !on {
			level = "low"
		}
		if level != "" && len(w.model.Efforts) > 0 {
			body["reasoning_effort"] = w.level(level)
		}
	case "kimi":
		if r.MaxTokens > 0 {
			delete(body, "max_tokens")
			body["max_completion_tokens"] = w.output(r)
		}
		if !on {
			level = "low"
		}
		if level != "" {
			body["reasoning_effort"] = w.level(level)
		}
	case "openrouter":
		body["temperature"] = temp
		if slices.Contains(w.model.Thinking, "enabled") {
			reason := map[string]any{"enabled": on}
			if level != "" {
				reason = map[string]any{"effort": level}
			}
			body["reasoning"] = reason
		}
	default:
		body["temperature"] = temp
		if on && level != "" && (kind != "mistral" || len(w.model.Efforts) > 0) {
			body["reasoning_effort"] = w.level(level)
		}
	}

	if len(r.Tools) == 0 || r.NoTools && kind == "zai" { // it can't be told to use none
		return body, "/chat/completions"
	}
	body["tools"] = r.Tools
	if r.NoTools {
		body["tool_choice"] = "none"
		if w.model.Engine == llamaCpp {
			body["prompt_hints"] = false
		}
	}
	if r.SerialTools && kind != "gemini" && kind != "zai" && kind != "kimi" {
		body["parallel_tool_calls"] = false
	}
	return body, "/chat/completions"
}

// lost stands in for thoughts that weren't kept, at services that refuse to go
// on when there are none.
const lost = "(My earlier reasoning wasn't kept.)"

func (c *chats) messages(all []llama.Message, thinking bool) []map[string]any {
	w := c.w
	var out []map[string]any
	var pictures []llama.Part // from the tools, still to be shown
	show := func() {
		if len(pictures) > 0 {
			out = append(out, map[string]any{"role": "user", "content": append([]llama.Part{{Type: "text", Text: "(The picture that came with the tool's answer.)"}}, pictures...)})
			pictures = nil
		}
	}
	for _, m := range all {
		one := map[string]any{"role": m.Role, "content": m.Content}
		if m.Role != "tool" {
			show()
		}
		switch m.Role {
		case "tool":
			one["tool_call_id"] = m.ToolCallID
			if w.model.Engine != llamaCpp {
				// Most take only words from a tool.
				one["content"] = words(m.Content)
				for _, p := range parts(m.Content) {
					if p.ImageURL != nil {
						pictures = append(pictures, p)
					}
				}
			}
		case "assistant":
			calls := []map[string]any{}
			var extras []json.RawMessage
			if w.mine(m) && w.maker.Kind == "gemini" {
				_ = json.Unmarshal(m.Thought.Data, &extras)
			}
			for i, call := range m.ToolCalls {
				entry := map[string]any{"id": call.ID, "type": "function", "function": map[string]any{"name": call.Function.Name, "arguments": arguments(call)}}
				if i < len(extras) && len(extras[i]) > 0 && string(extras[i]) != "null" {
					entry["extra_content"] = extras[i]
				}
				calls = append(calls, entry)
			}
			if len(calls) > 0 {
				one["tool_calls"] = calls
				if text, ok := m.Content.(string); ok && text == "" && w.maker.Kind != Server {
					one["content"] = nil
				}
			}
			if !thinking {
				break
			}
			if w.mine(m) && w.maker.Kind == "openrouter" && len(m.Thought.Data) > 0 {
				one["reasoning_details"] = m.Thought.Data
				break
			}
			thought := ""
			if w.mine(m) && w.maker.Kind != "gemini" && w.maker.Kind != "mistral" {
				thought = m.Thought.Text
			}
			if thought == "" && (w.maker.echo == "all" || w.maker.echo == "calls" && len(calls) > 0) {
				thought = lost
			}
			if thought != "" {
				one["reasoning_content"] = thought
			}
		}
		out = append(out, one)
	}
	show()
	return out
}

// chatChunk is a piece of the answer.
type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content   json.RawMessage   `json:"content"`
			Thinking  *string           `json:"reasoning_content"`
			Reasoning *string           `json:"reasoning"`
			Details   []json.RawMessage `json:"reasoning_details"`
			Refusal   *string           `json:"refusal"`
			Extra     *struct {
				Google struct {
					Thought bool `json:"thought"`
				} `json:"google"`
			} `json:"extra_content"`
			ToolCalls []struct {
				Index    int             `json:"index"`
				ID       string          `json:"id"`
				Extra    json.RawMessage `json:"extra_content"`
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Timings *struct {
		PredictedPerSecond float64 `json:"predicted_per_second"`
		PromptPerSecond    float64 `json:"prompt_per_second"`
		PromptN            int     `json:"prompt_n"`
	} `json:"timings"`
	PromptProgress *struct {
		Total     int `json:"total"`
		Cache     int `json:"cache"`
		Processed int `json:"processed"`
	} `json:"prompt_progress"`
	Error json.RawMessage `json:"error"`
}

func (c *chats) hear(_ string, data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		c.ended = true
		return errEnd
	}
	var k chatChunk
	if json.Unmarshal(data, &k) != nil {
		return nil
	}
	if len(k.Error) > 0 && string(k.Error) != "null" {
		return errors.New(c.w.conn.Name + " reported a problem: " + c.w.clean(message(data)))
	}
	if p := k.PromptProgress; p != nil {
		if todo := p.Total - p.Cache; todo > 0 {
			c.say(llama.Delta{Progress: float64(p.Processed-p.Cache) / float64(todo), ToRead: todo})
		}
	}
	for _, ch := range k.Choices {
		text, thought := split(ch.Delta.Content)
		if t := ch.Delta.Thinking; t != nil && *t != "" {
			thought += *t
		} else if t := ch.Delta.Reasoning; t != nil {
			thought += *t
		}
		if c.w.maker.Kind == "gemini" {
			more := false
			text, more = c.unwrap(text, ch.Delta.Extra != nil && ch.Delta.Extra.Google.Thought)
			if more {
				text, thought = "", thought+text
			}
		}
		if ch.Delta.Refusal != nil {
			text += *ch.Delta.Refusal
		}
		c.details = append(c.details, ch.Delta.Details...)
		c.content.WriteString(text)
		c.reasoning.WriteString(thought)
		if text != "" || thought != "" {
			c.say(llama.Delta{Content: text, Reasoning: thought})
		}
		for _, tc := range ch.Delta.ToolCalls {
			at := slices.Index(c.slots, tc.Index)
			// Some give every call of a message the same index, so a new name
			// with another ID is another call.
			if at >= 0 && tc.ID != "" && tc.Function.Name != "" && c.calls[at].ID != "" && c.calls[at].ID != tc.ID {
				at = -1
			}
			if at < 0 {
				at = len(c.calls)
				c.calls = append(c.calls, &llama.ToolCall{Type: "function"})
				c.extras = append(c.extras, nil)
				if i := slices.Index(c.slots, tc.Index); i >= 0 {
					c.slots[i] = -1 // what comes next with this index is the new one's
				}
				c.slots = append(c.slots, tc.Index)
			}
			call := c.calls[at]
			if tc.ID != "" {
				call.ID = tc.ID
			}
			call.Function.Name += tc.Function.Name
			call.Function.Arguments += plain(tc.Function.Arguments)
			if len(tc.Extra) > 0 {
				c.extras[at] = tc.Extra
			}
		}
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			c.ended = true
			c.finish(*ch.FinishReason)
		}
	}
	if k.Usage != nil {
		c.res.PromptTokens, c.res.CompletionTokens = k.Usage.PromptTokens, k.Usage.CompletionTokens
	}
	if t := k.Timings; t != nil {
		c.res.TokensPerSec = t.PredictedPerSecond
		if t.PromptN >= 256 {
			c.res.PromptPerSec = t.PromptPerSecond
		}
	}
	return nil
}

func (c *chats) finish(why string) {
	switch strings.ToLower(why) {
	case "length", "max_tokens", "model_context_window_exceeded":
		c.res.FinishReason = "length"
	case "content_filter", "sensitive", "refusal", "safety":
		c.res.FinishReason = refused
		c.res.Note = c.w.declined()
	default:
		c.res.FinishReason = why
	}
}

func (w *writer) declined() string {
	return w.conn.Name + " didn't want to go on with this. Say it another way, or choose another model."
}

func (c *chats) result() (llama.Result, bool) {
	res := c.res
	res.Content, res.Reasoning = c.content.String(), c.reasoning.String()
	var extras []json.RawMessage
	signed := false
	for i, call := range c.calls {
		if call.Function.Name == "" {
			continue
		}
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d", i+1)
		}
		res.ToolCalls = append(res.ToolCalls, *call)
		extras = append(extras, c.extras[i])
		signed = signed || c.extras[i] != nil
	}
	if res.Reasoning != "" || signed || len(c.details) > 0 {
		res.Thought = &llama.Thought{Model: c.w.id, Text: res.Reasoning}
		switch {
		case signed:
			res.Thought.Data, _ = json.Marshal(extras)
		case len(c.details) > 0:
			res.Thought.Data, _ = json.Marshal(c.details)
		}
	}
	return res, c.ended
}

// split takes apart the content of a piece. It is text nearly everywhere;
// Mistral sends a list of parts when the model thinks.
func split(raw json.RawMessage) (text, thought string) {
	if len(raw) == 0 {
		return "", ""
	}
	if raw[0] == '"' {
		return plain(raw), ""
	}
	var list []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking []struct {
			Text string `json:"text"`
		} `json:"thinking"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return "", ""
	}
	for _, p := range list {
		text += p.Text
		for _, t := range p.Thinking {
			thought += t.Text
		}
	}
	return text, thought
}

// plain is a JSON string without its quotes. Arguments that come as an object
// stay as they are.
func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if string(raw) == "null" {
		return ""
	}
	return string(raw)
}

// unwrap tells Gemini's thoughts from its answer. It sends them as text, marked
// or between <thought> and </thought>.
func (c *chats) unwrap(text string, marked bool) (string, bool) {
	if c.content.Len() == 0 && !c.thought && strings.HasPrefix(text, "<thought>") {
		c.thought = true
	}
	inside := c.thought || marked
	text = strings.TrimPrefix(text, "<thought>")
	if before, after, ends := strings.Cut(text, "</thought>"); ends && inside {
		c.thought = false
		if before != "" {
			c.reasoning.WriteString(before)
			c.say(llama.Delta{Reasoning: before})
		}
		return strings.TrimLeft(after, "\n"), false
	}
	return text, inside
}
