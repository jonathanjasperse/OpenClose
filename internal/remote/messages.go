package remote

// Claude's Messages. Its models give back their thoughts signed. They are kept
// while one reply is written and left out afterwards: the service takes them
// back only as long as nothing before them has changed, and this app shortens
// long conversations.

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"openclose/internal/llama"
)

// messagesVersion is the version of the service this was written for. From
// this one on it refuses a temperature, so none is sent.
const messagesVersion = "2026-10-21"

type messages struct {
	w   *writer
	say func(llama.Delta)

	res       llama.Result
	content   strings.Builder
	reasoning strings.Builder
	blocks    []*block
	ended     bool
}

// block is a part of the answer, as it arrives.
type block struct {
	raw   map[string]any
	text  strings.Builder // of its text, its thoughts or its input
	sign  strings.Builder
	input bool
}

func (c *messages) body(r llama.Request) (map[string]any, string) {
	w := c.w
	w.replayed, w.beta = false, ""
	var system []string
	var out []map[string]any
	add := func(role string, content ...any) {
		if len(content) == 0 {
			return
		}
		// Whatever one side says in a row is one message, and the answers of
		// all tools have to be in the first one after the calls.
		if n := len(out); n > 0 && out[n-1]["role"] == role {
			out[n-1]["content"] = append(out[n-1]["content"].([]any), content...)
			return
		}
		out = append(out, map[string]any{"role": role, "content": content})
	}
	named := map[string]bool{}
	for _, m := range r.Messages {
		switch m.Role {
		case "system":
			system = append(system, words(m.Content))
		case "tool":
			answer := map[string]any{"type": "tool_result", "tool_use_id": m.ToolCallID}
			if said := seen(m.Content); len(said) > 0 {
				answer["content"] = said
			}
			add("user", answer)
		case "assistant":
			for _, call := range m.ToolCalls {
				named[call.Function.Name] = true
			}
			if own := c.again(m); own != nil {
				w.replayed = true
				add("assistant", own...)
				continue
			}
			add("assistant", seen(m.Content)...)
			for _, call := range m.ToolCalls {
				add("assistant", use(call))
			}
		default:
			add("user", seen(m.Content)...)
		}
	}
	if len(out) > 0 && out[0]["role"] != "user" {
		out = append([]map[string]any{{"role": "user", "content": "(The conversation goes on.)"}}, out...)
	}
	body := map[string]any{
		"model": w.model.ID, "messages": out, "stream": true, "max_tokens": w.output(r),
		// What stays the same from one step to the next is read again for a
		// tenth of the price.
		"cache_control": map[string]any{"type": "ephemeral"},
	}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	if len(r.Stop) > 0 {
		body["stop_sequences"] = r.Stop
	}

	on, level := thinks(r)
	can := func(way string) bool { return slices.Contains(w.model.Thinking, way) }
	switch {
	case !on && can("disabled"):
		body["thinking"] = map[string]any{"type": "disabled"}
	case can("adaptive"):
		think := map[string]any{"type": "adaptive", "display": "summarized"}
		if w.replayed {
			// The app may have shortened what came before a thought. Then it is
			// left out, instead of the whole request being refused.
			think["block_binding"] = map[string]any{"prefix_mismatch_behavior": "drop_block"}
			w.beta = "thinking-binding-controls-2026-08-01"
		}
		body["thinking"] = think
		if !on {
			level = "low" // the newest ones always think
		}
	case on && can("enabled"):
		budget := map[string]int{"low": 2048, "high": 16_000}[level]
		if budget == 0 {
			budget = 8000
		}
		if budget = min(budget, w.output(r)/2); budget >= 1024 {
			body["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
		}
	}
	if level != "" && len(w.model.Efforts) > 0 {
		body["output_config"] = map[string]any{"effort": w.level(level)}
	}

	tools := r.Tools
	none := r.NoTools
	if len(tools) == 0 {
		// A conversation in which tools were called needs them listed, also when
		// there are none to use any more.
		for name := range named {
			tools = append(tools, llama.Tool{Function: llama.ToolFunction{Name: name}})
		}
		slices.SortFunc(tools, func(a, b llama.Tool) int { return strings.Compare(a.Function.Name, b.Function.Name) })
		none = true
	}
	if len(tools) > 0 {
		var list []any
		for _, t := range tools {
			one := map[string]any{"name": t.Function.Name, "input_schema": schema(t)}
			if t.Function.Description != "" {
				one["description"] = t.Function.Description
			}
			list = append(list, one)
		}
		body["tools"] = list
		choice := map[string]any{"type": "auto"}
		if none {
			choice["type"] = "none"
		} else if r.SerialTools {
			choice["disable_parallel_tool_use"] = true
		}
		body["tool_choice"] = choice
	}
	return body, "/messages"
}

func use(call llama.ToolCall) map[string]any {
	return map[string]any{"type": "tool_use", "id": call.ID, "name": call.Function.Name, "input": json.RawMessage(arguments(call))}
}

// seen is what a message says and shows. Empty text is refused, so it is left
// out.
func seen(content any) []any {
	var out []any
	for _, p := range parts(content) {
		if p.ImageURL == nil {
			out = append(out, map[string]any{"type": "text", "text": p.Text})
			continue
		}
		kind, data, ok := strings.Cut(strings.TrimPrefix(p.ImageURL.URL, "data:"), ";base64,")
		if ok {
			out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": kind, "data": data}})
		}
	}
	return out
}

// again gives back what the model itself wrote in this reply, thoughts and all.
func (c *messages) again(m llama.Message) []any {
	if !c.w.mine(m) || len(m.Thought.Data) == 0 || c.w.refuses(thoughts) || c.w.refuses("thinking") {
		return nil
	}
	var blocks []map[string]any
	if json.Unmarshal(m.Thought.Data, &blocks) != nil {
		return nil
	}
	var out []any
	calls := 0
	for _, b := range blocks {
		if b["type"] != "tool_use" {
			out = append(out, b)
			continue
		}
		if calls >= len(m.ToolCalls) {
			return nil
		}
		out = append(out, use(m.ToolCalls[calls]))
		calls++
	}
	if calls != len(m.ToolCalls) {
		return nil
	}
	return out
}

func (c *messages) hear(_ string, data []byte) error {
	var e struct {
		Type    string         `json:"type"`
		Index   int            `json:"index"`
		Block   map[string]any `json:"content_block"`
		Message struct {
			Usage usage `json:"usage"`
		} `json:"message"`
		Usage usage `json:"usage"`
		Delta struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
			JSON      string `json:"partial_json"`
			Stop      string `json:"stop_reason"`
		} `json:"delta"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) != nil {
		return nil
	}
	switch e.Type {
	case "message_start":
		c.count(e.Message.Usage)
	case "content_block_start":
		b := &block{raw: e.Block}
		c.blocks = append(c.blocks, b)
		switch e.Block["type"] {
		case "tool_use":
			b.input = true
		case "text":
			if text, _ := e.Block["text"].(string); text != "" {
				b.text.WriteString(text)
				c.write(text)
			}
		case "thinking":
			if c.reasoning.Len() > 0 {
				c.think("\n\n")
			}
			if text, _ := e.Block["thinking"].(string); text != "" {
				b.text.WriteString(text)
				c.think(text)
			}
		}
	case "content_block_delta":
		if len(c.blocks) == 0 {
			return nil
		}
		b := c.blocks[len(c.blocks)-1]
		b.text.WriteString(e.Delta.Text + e.Delta.Thinking + e.Delta.JSON)
		b.sign.WriteString(e.Delta.Signature)
		if e.Delta.Text != "" {
			c.write(e.Delta.Text)
		}
		if e.Delta.Thinking != "" {
			c.think(e.Delta.Thinking)
		}
	case "message_delta":
		c.count(e.Usage)
		switch e.Delta.Stop {
		case "max_tokens", "model_context_window_exceeded":
			c.res.FinishReason = "length"
		case "refusal":
			c.res.FinishReason, c.res.Note = refused, c.w.declined()
		case "":
		default:
			c.res.FinishReason = e.Delta.Stop
		}
	case "message_stop":
		c.ended = true
		return errEnd
	case "error":
		switch e.Error.Type {
		case "overloaded_error", "api_error":
			return c.w.explain(529, nil)
		case "rate_limit_error":
			return c.w.explain(429, nil)
		}
		return errors.New(c.w.conn.Name + " reported a problem: " + c.w.clean(e.Error.Message))
	}
	return nil
}

type usage struct {
	Input   int `json:"input_tokens"`
	Written int `json:"cache_creation_input_tokens"`
	Read    int `json:"cache_read_input_tokens"`
	Output  int `json:"output_tokens"`
}

func (c *messages) count(u usage) {
	if n := u.Input + u.Written + u.Read; n > 0 {
		c.res.PromptTokens = n
	}
	c.res.CompletionTokens = max(c.res.CompletionTokens, u.Output)
}

func (c *messages) write(text string) {
	c.content.WriteString(text)
	c.say(llama.Delta{Content: text})
}

func (c *messages) think(text string) {
	c.reasoning.WriteString(text)
	c.say(llama.Delta{Reasoning: text})
}

func (c *messages) result() (llama.Result, bool) {
	res := c.res
	res.Content, res.Reasoning = c.content.String(), c.reasoning.String()
	var kept []map[string]any
	for _, b := range c.blocks {
		kind, _ := b.raw["type"].(string)
		switch kind {
		case "tool_use":
			id, _ := b.raw["id"].(string)
			name, _ := b.raw["name"].(string)
			// A call is only run when the model came to its end.
			if res.FinishReason == "tool_use" && name != "" {
				res.ToolCalls = append(res.ToolCalls, llama.ToolCall{ID: id, Type: "function",
					Function: llama.ToolCallFunction{Name: name, Arguments: b.text.String()}})
				kept = append(kept, map[string]any{"type": kind})
			}
		case "text":
			if strings.TrimSpace(b.text.String()) != "" {
				kept = append(kept, map[string]any{"type": kind, "text": b.text.String()})
			}
		case "thinking":
			kept = append(kept, map[string]any{"type": kind, "thinking": b.text.String(), "signature": b.sign.String()})
		default: // thoughts it keeps to itself, which go back as they came
			kept = append(kept, b.raw)
		}
	}
	if len(res.ToolCalls) > 0 {
		data, _ := json.Marshal(kept)
		res.Thought = &llama.Thought{Model: c.w.id, Text: res.Reasoning, Data: data}
	}
	return res, c.ended
}
