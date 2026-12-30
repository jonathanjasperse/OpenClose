package llama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type ImageURL struct {
	URL string `json:"url"`
}

type Part struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// MarshalJSON keeps "text" on a text part even when it is empty, as for a
// picture sent without words. The engine refuses the whole request if it is
// left out ("key 'text' not found"), and because earlier messages are sent
// again each time, the chat would stay stuck.
func (p Part) MarshalJSON() ([]byte, error) {
	if p.Type == "text" {
		return json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{p.Type, p.Text})
	}
	type plain Part // without this method, so it doesn't call itself
	return json.Marshal(plain(p))
}

// Message content is either a string or a list of parts (text + images).
// Assistant messages that call tools carry ToolCalls; the answers to those
// calls are "tool" messages that name the call they answer.
type Message struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Thought    *Thought   `json:"-"` // only for a model that runs somewhere else
}

// Tool is a function the model may choose to call (OpenAI format).
type Tool struct {
	Type     string       `json:"type"` // always "function"
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// ToolCall is the model asking the app to run a tool.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON text
}

type Request struct {
	Messages    []Message
	Tools       []Tool
	Temperature float64
	MaxTokens   int
	NoThinking  bool
	Effort      string
	SerialTools bool
	// NoTools keeps Tools in the prompt but lets the model call none. The
	// template writes the tools near the top of the prompt, so leaving them
	// out would change it from there on and make the engine read the whole
	// conversation again.
	NoTools bool
	Stop    []string
	// Waiting is called when the engine is busy with as many other requests as
	// it takes at once, so that this one is answered later.
	Waiting func()
}

type Delta struct {
	Content   string
	Reasoning string
	// Progress (0..1) while the engine is still reading the prompt; 0 otherwise.
	Progress float64
	// ToRead is how many tokens the engine has to read for this request.
	ToRead int
}

type Result struct {
	Content          string
	Reasoning        string
	PromptTokens     int
	CompletionTokens int
	TokensPerSec     float64
	PromptPerSec     float64 // how fast the engine reads (tokens/s)
	FinishReason     string     // "refused" when an online service declined to go on
	ToolCalls        []ToolCall // tools the model asked to run, in order
	Thought          *Thought   // to send back with what the tools answer
	Note             string     // something the user should know about this reply
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          *string `json:"content"`
			ReasoningContent *string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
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
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream sends a chat request and calls onDelta for every new piece of text.
func (s *Server) Stream(ctx context.Context, r Request, onDelta func(Delta)) (Result, error) {
	s.mu.Lock()
	busy := s.slots > 0 && s.writing >= s.slots
	s.writing++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.writing--
		s.mu.Unlock()
	}()
	if busy && r.Waiting != nil {
		r.Waiting()
	}
	return s.stream(ctx, r, onDelta)
}

func (s *Server) stream(ctx context.Context, r Request, onDelta func(Delta)) (Result, error) {
	body := map[string]any{
		"messages":        r.Messages,
		"stream":          true,
		"stream_options":  map[string]any{"include_usage": true},
		"cache_prompt":    true,
		"return_progress": true, // lets the app show "Reading… 45%" on long prompts
		"top_p":           0.95,
		"top_k":           40,
		"min_p":           0.05,
	}
	temp := r.Temperature
	if temp == 0 {
		temp = 0.7
	}
	body["temperature"] = temp
	if r.MaxTokens > 0 {
		body["max_tokens"] = r.MaxTokens
	}
	if r.SerialTools && len(r.Tools) > 0 {
		body["parallel_tool_calls"] = false
	}
	// An omitted effort (including scheduled prompts) is off. Only explicit Auto uses the model default.
	if r.NoThinking || r.Effort == "" || r.Effort == "off" {
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		// Some models' templates have no such switch and think hard unless told
		// otherwise, so the engine also ends any thinking before it starts.
		body["thinking_budget_tokens"] = 0
	}
	if !r.NoThinking && (r.Effort == "low" || r.Effort == "medium" || r.Effort == "high") {
		body["reasoning_effort"] = r.Effort
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": true}
	}
	if len(r.Stop) > 0 {
		body["stop"] = r.Stop
	}
	if len(r.Tools) > 0 {
		body["tools"] = r.Tools
		if r.NoTools {
			body["tool_choice"] = "none"
			// The engine would add a note about this to the last user message,
			// and then has to read everything after it again.
			body["prompt_hints"] = false
		}
	}
	buf, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL()+"/v1/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("could not reach the AI engine: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		// Templates may explicitly reject a level. Retry only this pre-stream
		// failure with the model's default, before any tools have been run.
		if resp.StatusCode == 400 && body["reasoning_effort"] != nil && strings.Contains(strings.ToLower(string(b)), "reasoning_effort") {
			r.Effort = "auto"
			return s.stream(ctx, r, onDelta)
		}
		var e chunk
		if json.Unmarshal(b, &e) == nil && e.Error != nil {
			return Result{}, errors.New(friendlyEngineError(e.Error.Message))
		}
		return Result{}, errors.New(friendlyEngineError(string(b)))
	}

	var res Result
	var content, reasoning strings.Builder
	calls := map[int]*ToolCall{} // tool calls arrive in pieces, keyed by index
	var callOrder []int
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 256*1024), 8*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data: ")) {
			continue
		}
		data := line[6:]
		if bytes.Equal(data, []byte("[DONE]")) {
			break
		}
		var c chunk
		if err := json.Unmarshal(data, &c); err != nil {
			continue
		}
		if c.Error != nil {
			return res, errors.New(friendlyEngineError(c.Error.Message))
		}
		if p := c.PromptProgress; p != nil && onDelta != nil {
			if todo := p.Total - p.Cache; todo > 0 {
				onDelta(Delta{Progress: float64(p.Processed-p.Cache) / float64(todo), ToRead: todo})
			}
		}
		for _, ch := range c.Choices {
			d := Delta{}
			if ch.Delta.ReasoningContent != nil {
				d.Reasoning = *ch.Delta.ReasoningContent
				reasoning.WriteString(d.Reasoning)
			}
			if ch.Delta.Content != nil {
				d.Content = *ch.Delta.Content
				content.WriteString(d.Content)
			}
			for _, tc := range ch.Delta.ToolCalls {
				c, ok := calls[tc.Index]
				if !ok {
					c = &ToolCall{Type: "function"}
					calls[tc.Index] = c
					callOrder = append(callOrder, tc.Index)
				}
				if tc.ID != "" {
					c.ID = tc.ID
				}
				c.Function.Name += tc.Function.Name
				c.Function.Arguments += tc.Function.Arguments
			}
			if ch.FinishReason != nil {
				res.FinishReason = *ch.FinishReason
			}
			if (d.Content != "" || d.Reasoning != "") && onDelta != nil {
				onDelta(d)
			}
		}
		if c.Usage != nil {
			res.PromptTokens = c.Usage.PromptTokens
			res.CompletionTokens = c.Usage.CompletionTokens
		}
		if c.Timings != nil {
			res.TokensPerSec = c.Timings.PredictedPerSecond
			if c.Timings.PromptN >= 256 { // only meaningful for longer prompts
				res.PromptPerSec = c.Timings.PromptPerSecond
			}
		}
	}
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	for i, idx := range callOrder {
		c := *calls[idx]
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d", i+1)
		}
		if c.Function.Name != "" {
			res.ToolCalls = append(res.ToolCalls, c)
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return res, err
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
}

// Complete runs a short helper request (titles, search queries, summaries).
func (s *Server) Complete(ctx context.Context, r Request) (string, error) {
	r.NoThinking = true
	res, err := s.Stream(ctx, r, nil)
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(res.Content)
	if out == "" {
		out = strings.TrimSpace(res.Reasoning)
	}
	return out, nil
}

// CountTokens asks the engine how many tokens a piece of text uses.
func (s *Server) CountTokens(ctx context.Context, text string) (int, error) {
	buf, _ := json.Marshal(map[string]any{"content": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL()+"/tokenize", bytes.NewReader(buf))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var out struct {
		Tokens []json.RawMessage `json:"tokens"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	return len(out.Tokens), nil
}

func friendlyEngineError(msg string) string {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "exceed") && strings.Contains(low, "context"):
		return "This conversation is too long for the model's memory. Try starting a new chat."
	case strings.Contains(low, "image") && (strings.Contains(low, "not supported") || strings.Contains(low, "multimodal")):
		return "This model can't look at pictures. Choose a model that supports images."
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return "The AI engine reported a problem: " + msg
}
