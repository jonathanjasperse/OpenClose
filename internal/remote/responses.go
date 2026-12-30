package remote

// OpenAI's Responses. Its newest models use tools and think only there. Nothing
// is stored at OpenAI (store is false), so the model's thoughts come back
// encrypted, and go along with what the tools answered.

import (
	"encoding/json"
	"errors"
	"strings"

	"openclose/internal/llama"
)

type responses struct {
	w   *writer
	say func(llama.Delta)

	res       llama.Result
	content   strings.Builder
	reasoning strings.Builder
	items     []json.RawMessage
	ended     bool
}

func (c *responses) body(r llama.Request) (map[string]any, string) {
	w := c.w
	var system []string
	input := []any{}
	for _, m := range r.Messages {
		switch m.Role {
		case "system":
			system = append(system, words(m.Content))
		case "tool":
			var output any = words(m.Content)
			if seen := inputs(m.Content); len(seen) > 1 { // with a picture
				output = seen
			}
			input = append(input, map[string]any{"type": "function_call_output", "call_id": m.ToolCallID, "output": output})
		case "assistant":
			if own := c.again(m); own != nil {
				input = append(input, own...)
				continue
			}
			if text := words(m.Content); text != "" {
				input = append(input, map[string]any{"role": "assistant", "content": text})
			}
			for _, call := range m.ToolCalls {
				input = append(input, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Function.Name, "arguments": arguments(call)})
			}
		default:
			if seen := inputs(m.Content); len(seen) > 0 {
				input = append(input, map[string]any{"role": "user", "content": seen})
			}
		}
	}
	body := map[string]any{
		"model": w.model.ID, "input": input, "stream": true, "store": false,
		"include": []string{"reasoning.encrypted_content"},
	}
	if len(system) > 0 {
		body["instructions"] = strings.Join(system, "\n\n")
	}
	if r.MaxTokens > 0 {
		body["max_output_tokens"] = w.output(r)
	}
	on, level := thinks(r)
	reason := map[string]any{}
	if !on {
		reason["effort"] = w.level("none")
	} else {
		reason["summary"] = "auto"
		if level != "" {
			reason["effort"] = w.level(level)
		}
	}
	body["reasoning"] = reason
	if len(r.Tools) > 0 {
		var tools []any
		for _, t := range r.Tools {
			tools = append(tools, map[string]any{"type": "function", "name": t.Function.Name, "description": t.Function.Description,
				"parameters": schema(t), "strict": false})
		}
		body["tools"], body["tool_choice"] = tools, "auto"
		if r.NoTools {
			body["tool_choice"] = "none"
		}
		if r.SerialTools {
			body["parallel_tool_calls"] = false
		}
	}
	return body, "/responses"
}

// schema is what a tool takes. One without anything still needs an object.
func schema(t llama.Tool) map[string]any {
	if t.Function.Parameters == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return t.Function.Parameters
}

func inputs(content any) []any {
	var out []any
	for _, p := range parts(content) {
		if p.ImageURL != nil {
			out = append(out, map[string]any{"type": "input_image", "image_url": p.ImageURL.URL})
		} else {
			out = append(out, map[string]any{"type": "input_text", "text": p.Text})
		}
	}
	return out
}

// again gives back what the model itself wrote, with its thoughts. The app may
// have given the calls other names meanwhile.
func (c *responses) again(m llama.Message) []any {
	if !c.w.mine(m) || len(m.Thought.Data) == 0 {
		return nil
	}
	var items []map[string]any
	if json.Unmarshal(m.Thought.Data, &items) != nil {
		return nil
	}
	var out []any
	calls := 0
	for _, item := range items {
		if item["type"] == "function_call" {
			if calls >= len(m.ToolCalls) {
				return nil
			}
			call := m.ToolCalls[calls]
			calls++
			item = map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Function.Name, "arguments": arguments(call)}
		}
		delete(item, "status")
		out = append(out, item)
	}
	if calls != len(m.ToolCalls) {
		return nil
	}
	return out
}

func (c *responses) hear(_ string, data []byte) error {
	var e struct {
		Type     string          `json:"type"`
		Delta    string          `json:"delta"`
		Item     json.RawMessage `json:"item"`
		Index    int             `json:"summary_index"`
		Message  string          `json:"message"`
		Response struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Incomplete *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Usage *struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &e) != nil {
		return nil
	}
	if u := e.Response.Usage; u != nil {
		c.res.PromptTokens, c.res.CompletionTokens = u.Input, u.Output
	}
	switch e.Type {
	case "response.output_text.delta", "response.refusal.delta":
		c.content.WriteString(e.Delta)
		c.say(llama.Delta{Content: e.Delta})
	case "response.reasoning_summary_part.added":
		if c.reasoning.Len() > 0 {
			c.think("\n\n")
		}
	case "response.reasoning_summary_text.delta":
		c.think(e.Delta)
	case "response.output_item.done":
		var item struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}
		if json.Unmarshal(e.Item, &item) != nil {
			return nil
		}
		c.items = append(c.items, e.Item)
		if item.Type == "function_call" && item.Name != "" {
			c.res.ToolCalls = append(c.res.ToolCalls, llama.ToolCall{ID: item.CallID, Type: "function",
				Function: llama.ToolCallFunction{Name: item.Name, Arguments: item.Arguments}})
		}
	case "response.completed":
		c.ended = true
		return errEnd
	case "response.incomplete":
		c.ended = true
		if d := e.Response.Incomplete; d != nil && d.Reason == "content_filter" {
			c.res.FinishReason, c.res.Note = refused, c.w.declined()
		} else {
			c.res.FinishReason = "length"
		}
		return errEnd
	case "response.failed", "error":
		said := e.Message
		if e.Response.Error != nil {
			said = e.Response.Error.Message
		}
		if noCredit(said) {
			return c.w.explain(402, nil)
		}
		return errors.New(c.w.conn.Name + " reported a problem: " + c.w.clean(said))
	}
	return nil
}

func (c *responses) think(text string) {
	c.reasoning.WriteString(text)
	c.say(llama.Delta{Reasoning: text})
}

func (c *responses) result() (llama.Result, bool) {
	res := c.res
	res.Content, res.Reasoning = c.content.String(), c.reasoning.String()
	if len(res.ToolCalls) > 0 {
		data, _ := json.Marshal(c.items)
		res.Thought = &llama.Thought{Model: c.w.id, Text: res.Reasoning, Data: data}
	}
	return res, c.ended
}
