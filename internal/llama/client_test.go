package llama

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A picture sent without words has an empty text part, which the engine only
// accepts if "text" is still there.
func TestEmptyTextPartKeepsText(t *testing.T) {
	b, err := json.Marshal(Message{Role: "user", Content: []Part{
		{Type: "image_url", ImageURL: &ImageURL{URL: "data:x"}},
		{Type: "text"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:x"}},{"type":"text","text":""}]}`
	if string(b) != want {
		t.Fatalf("message encodes as\n%s\nwant\n%s", b, want)
	}
}

func TestThinkingIsOptIn(t *testing.T) {
	for _, effort := range []string{"", "off", "auto", "low", "medium", "high"} {
		t.Run("effort="+effort, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				template, _ := body["chat_template_kwargs"].(map[string]any)
				on, level := template["enable_thinking"], body["reasoning_effort"]
				budget, limited := body["thinking_budget_tokens"]
				if off := effort == "" || effort == "off"; limited != off || off && budget != 0.0 {
					t.Errorf("only Off should limit thinking, and to nothing: got %v", budget)
				}
				switch effort {
				case "", "off":
					if on != false || level != nil {
						t.Error("expected thinking to be explicitly disabled")
					}
				case "auto":
					if on != nil || level != nil {
						t.Error("Auto should leave thinking up to the model")
					}
				default:
					if on != true || level != effort {
						t.Error("explicit thinking level was lost")
					}
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer ts.Close()
			_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
			s := &Server{http: ts.Client()}
			fmt.Sscan(port, &s.port)
			if _, err := s.Stream(context.Background(), Request{Effort: effort}, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The engine streams a tool call in pieces; Stream must put it back together
// and send the offered tools along with the request.
func TestStreamToolCalls(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		for _, c := range []string{
			`{"choices":[{"delta":{"reasoning_content":"I should look this up."}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"abc","type":"function","function":{"name":"web_search","arguments":"{"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"query\":\"artemis"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":" news\"}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer ts.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(ts.URL, "http://"))
	s := &Server{http: ts.Client()}
	fmt.Sscan(port, &s.port)

	tool := Tool{Type: "function", Function: ToolFunction{Name: "web_search", Parameters: map[string]any{"type": "object"}}}
	res, err := s.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "news?"}}, Tools: []Tool{tool}, Effort: "high", SerialTools: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["reasoning_effort"] != "high" || got["parallel_tool_calls"] != false {
		t.Fatalf("wrong coding parameters %v", got)
	}
	if tools, _ := got["tools"].([]any); len(tools) != 1 {
		t.Fatalf("tools not sent: %v", got["tools"])
	}
	if _, ok := got["tool_choice"]; ok {
		t.Fatalf("tool_choice sent when tools may be called: %v", got["tool_choice"])
	}
	if len(res.ToolCalls) != 1 {
		t.Fatalf("want 1 tool call, got %+v", res.ToolCalls)
	}
	c := res.ToolCalls[0]
	if c.ID != "abc" || c.Function.Name != "web_search" || c.Function.Arguments != `{"query":"artemis news"}` {
		t.Fatalf("tool call put together wrong: %+v", c)
	}
	if res.FinishReason != "tool_calls" || res.Reasoning != "I should look this up." {
		t.Fatalf("finish %q reasoning %q", res.FinishReason, res.Reasoning)
	}

	// Tool messages go back to the engine in the OpenAI shape.
	b, _ := json.Marshal([]Message{
		{Role: "assistant", Content: "", ToolCalls: res.ToolCalls},
		{Role: "tool", ToolCallID: "abc", Content: "results"},
	})
	want := `[{"role":"assistant","content":"","tool_calls":[{"id":"abc","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"artemis news\"}"}}]},{"role":"tool","content":"results","tool_call_id":"abc"}]`
	if string(b) != want {
		t.Fatalf("messages encode as\n%s\nwant\n%s", b, want)
	}

	// When it must answer, the tools stay in the prompt, so the engine can
	// reuse what it read, but none can be called.
	got = nil
	if _, err := s.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Content: "news?"}}, Tools: []Tool{tool}, NoTools: true}, nil); err != nil {
		t.Fatal(err)
	}
	if tools, _ := got["tools"].([]any); len(tools) != 1 || got["tool_choice"] != "none" || got["prompt_hints"] != false {
		t.Fatalf("want the tools sent with tool_choice none and no hints, got tools %v, tool_choice %v, prompt_hints %v", got["tools"], got["tool_choice"], got["prompt_hints"])
	}
}

// Only a request that has to wait in the engine says so.
func TestStreamSaysWhenItWaits(t *testing.T) {
	var got sync.WaitGroup
	got.Add(2)
	end := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Done()
		<-end
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer ts.Close()
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	s := &Server{http: ts.Client(), slots: 2}
	fmt.Sscan(port, &s.port)
	var all sync.WaitGroup
	ask := func(waiting func()) {
		defer all.Done()
		if _, err := s.Stream(context.Background(), Request{Waiting: waiting}, nil); err != nil {
			t.Error(err)
		}
	}
	all.Add(3)
	for range 2 {
		go ask(func() { t.Error("there was room for it") })
	}
	got.Wait()
	got.Add(1)
	waits := make(chan bool, 1)
	go ask(func() { waits <- true })
	select {
	case <-waits:
	case <-time.After(5 * time.Second):
		t.Error("the third didn't say that it waits")
	}
	close(end)
	all.Wait()
	if s.writing != 0 {
		t.Errorf("%d are still counted", s.writing)
	}
}
