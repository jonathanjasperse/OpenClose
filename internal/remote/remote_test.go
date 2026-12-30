package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"openclose/internal/llama"
	"openclose/internal/paths"
)

const testKey = "made-up-key-0123456789" // for the servers below

// service is a server on this computer that answers like one of the makers.
type service struct {
	*httptest.Server
	mu    sync.Mutex
	asked []map[string]any // the bodies of the requests for replies
	heads []http.Header
}

func (s *service) last(t *testing.T) map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.asked) == 0 {
		t.Fatal("nothing was asked")
	}
	return s.asked[len(s.asked)-1]
}

// start runs a server. get answers a GET by its path, and reply a POST; the
// number is how many came before.
func start(t *testing.T, get map[string]string, reply func(w http.ResponseWriter, n int, body map[string]any)) *service {
	t.Helper()
	s := &service{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			answer, ok := get[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, answer)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		n := len(s.asked)
		s.asked, s.heads = append(s.asked, body), append(s.heads, r.Header.Clone())
		s.mu.Unlock()
		reply(w, n, body)
	}))
	t.Cleanup(s.Close)
	return s
}

func sse(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, l := range lines {
		fmt.Fprintf(w, "data: %s\n\n", l)
	}
}

func open(t *testing.T) *Set {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(paths.ChatsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	s := Open()
	s.On = func() bool { return true }
	return s
}

// at has a maker answer at a server of the test's own.
func at(t *testing.T, kind string, s *service) maker {
	t.Helper()
	before := makers[kind]
	m := before
	m.Address = s.URL
	makers[kind] = m
	t.Cleanup(func() { makers[kind] = before })
	return m
}

func talkTo(t *testing.T, s *service, kind string, m Model) *writer {
	t.Helper()
	set := open(t)
	mk := at(t, kind, s)
	return &writer{set: set, maker: mk, conn: Connection{Kind: kind, Name: mk.Name, Address: s.URL}, model: m, key: testKey, id: ModelID("c", m.ID)}
}

func keysWork(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a key can only be sealed on Windows, or in a real Keychain on a Mac")
	}
}

const llamaProps = `{"total_slots":2,"default_generation_settings":{"n_ctx":65536},"modalities":{"vision":true},"chat_template_caps":{"supports_tool_calls":true}}`

func TestOwnServerTellsWhatItCan(t *testing.T) {
	set := open(t)
	s := start(t, map[string]string{"/v1/models": `{"object":"list","data":[{"id":"C:\\models\\Qwen4-35B-A3B-Q4_K_M.gguf","meta":null}]}`, "/props": llamaProps}, nil)
	c, err := set.Save(context.Background(), Draft{Kind: Server, Name: "Spark", Address: strings.TrimPrefix(s.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	if c.Address != s.URL+"/v1" || c.Slots != 2 || c.HasKey {
		t.Errorf("connection is %+v", c)
	}
	m := c.Models[0]
	if m.Name != "Qwen4-35B-A3B-Q4_K_M" || m.Context != 65536 || !m.Vision || m.NoTools || !m.Shown || m.Engine != llamaCpp {
		t.Errorf("model is %+v", m)
	}
	got := set.Choices()
	if len(got) != 1 || !got[0].Own || got[0].Where != "Spark" || !Is(got[0].ID) || !set.Has(got[0].ID) {
		t.Errorf("choices are %+v", got)
	}
	// It is still there after a restart.
	again := Open()
	again.On = set.On
	if !again.Has(got[0].ID) {
		t.Error("the connection was lost")
	}
	again.On = func() bool { return false }
	if again.Has(got[0].ID) || len(again.Choices()) != 0 {
		t.Error("a model can be chosen while this is switched off")
	}
	if _, _, err := again.Use(context.Background(), got[0].ID, nil); err == nil {
		t.Error("a model was used while this is switched off")
	}
}

func TestOtherProgramsAreTried(t *testing.T) {
	set := open(t)
	s := start(t, map[string]string{"/v1/models": `{"data":[{"id":"Qwen/Qwen4-35B-A3B","max_model_len":131072}]}`}, func(w http.ResponseWriter, _ int, body map[string]any) {
		if body["tools"] != nil {
			http.Error(w, `{"object":"error","message":"\"auto\" tool choice requires --enable-auto-tool-choice and --tool-call-parser to be set"}`, 400)
			return
		}
		io.WriteString(w, `{"choices":[]}`)
	})
	c, err := set.Save(context.Background(), Draft{Kind: Server, Address: s.URL + "/v1/chat/completions"})
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Models[0]; m.Name != "Qwen4-35B-A3B" || m.Context != 131072 || !m.Vision || !m.NoTools {
		t.Errorf("model is %+v", m)
	}
}

func TestOllamaSaysWhatItLoadedWith(t *testing.T) {
	set := open(t)
	s := start(t, map[string]string{
		"/v1/models":   `{"data":[{"id":"qwen4:35b"},{"id":"nomic-embed"}]}`,
		"/api/version": `{"version":"0.20.0"}`, "/api/ps": `{"models":[{"model":"qwen4:35b","context_length":32768}]}`,
	}, func(w http.ResponseWriter, _ int, body map[string]any) {
		if body["model"] == "nomic-embed" {
			io.WriteString(w, `{"capabilities":["embedding"]}`)
			return
		}
		io.WriteString(w, `{"capabilities":["completion","tools"],"model_info":{"qwen4.context_length":262144}}`)
	})
	c, err := set.Save(context.Background(), Draft{Kind: Server, Address: s.URL})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Models) != 1 || c.Models[0].Context != 32768 || c.Models[0].NoTools || c.Models[0].Vision {
		t.Errorf("models are %+v", c.Models)
	}
}

func TestAKeyIsSealedForItsAddress(t *testing.T) {
	keysWork(t)
	set := open(t)
	s := start(t, map[string]string{"/v1/models": `{"data":[{"id":"m"}]}`, "/props": llamaProps}, nil)
	c, err := set.Save(context.Background(), Draft{Kind: Server, Address: s.URL, Key: " " + testKey + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file())
	if err != nil || strings.Contains(string(b), testKey) {
		t.Fatalf("the key is readable on disk (%v)", err)
	}
	shown, _ := json.Marshal(set.List())
	if strings.Contains(string(shown), testKey) || strings.Contains(string(shown), "sealed") {
		t.Error("the page is given the key")
	}
	if key, err := set.key(*set.find(c.ID)); err != nil || key != testKey {
		t.Errorf("the key is %q, %v", key, err)
	}
	// Someone who changes the address in the file doesn't get the key sent there.
	moved := *set.find(c.ID)
	moved.Address = "https://elsewhere.example.com/v1"
	if _, err := set.key(moved); err == nil {
		t.Error("the key opened for another address")
	}
	other := start(t, map[string]string{"/v1/models": `{"data":[{"id":"m"}]}`, "/props": llamaProps}, nil)
	if _, err := set.Save(context.Background(), Draft{ID: c.ID, Kind: Server, Address: other.URL}); err == nil {
		t.Error("the key went to a new address without being entered again")
	}
	// With the same address it is kept, and so is what the menu shows.
	if err := set.Show(c.ID, nil); err != nil {
		t.Fatal(err)
	}
	c, err = set.Save(context.Background(), Draft{ID: c.ID, Kind: Server, Name: "Mine", Address: c.Address})
	if err != nil || !c.HasKey || c.Name != "Mine" || c.Models[0].Shown {
		t.Errorf("after saving again: %+v, %v", c, err)
	}
	if err := set.Clear(); err != nil || len(set.List()) != 0 {
		t.Errorf("not everything was forgotten: %v", err)
	}
	if _, err := os.Stat(file()); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}
}

func TestAWrongKeyShowsAtOnce(t *testing.T) {
	set := open(t)
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"Incorrect API key provided: `+testKey+`","type":"invalid_request_error","code":"invalid_api_key"}}`, 401)
	}))
	defer refuse.Close()
	_, err := set.Save(context.Background(), Draft{Kind: Server, Name: "Spark", Address: refuse.URL, Key: testKey})
	if err == nil || !strings.Contains(err.Error(), "didn't accept the key") || strings.Contains(err.Error(), testKey) {
		t.Errorf("the error is %v", err)
	}
	if len(set.List()) != 0 {
		t.Error("it was saved all the same")
	}
	// llama.cpp lists its models to anyone, and only then wants the key.
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		http.Error(w, `{"error":{"message":"Invalid API Key","code":401}}`, 401)
	}))
	defer open.Close()
	if _, err := set.Save(context.Background(), Draft{Kind: Server, Address: open.URL}); err == nil || !strings.Contains(err.Error(), "wants a key") {
		t.Errorf("without a key: %v", err)
	}
	if _, err := set.Save(context.Background(), Draft{Kind: Server, Address: "127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "Nothing answers") {
		t.Errorf("without a server: %v", err)
	}
	if _, err := set.Save(context.Background(), Draft{Kind: "claude", Key: ""}); err == nil {
		t.Error("a service was saved without a key")
	}
}

func TestOnlySoManyAtOnce(t *testing.T) {
	for _, slots := range []int{0, 2, 9} {
		set := open(t)
		set.list = []saved{{Connection: Connection{ID: "c", Kind: Server, Name: "Spark", Slots: slots, Models: []Model{{ID: "m"}}}}}
		most := map[int]int{0: 4, 2: 2, 9: 4}[slots]
		var ends []func()
		for range most {
			_, done, err := set.Use(context.Background(), ModelID("c", "m"), func() { t.Error("it waits too soon") })
			if err != nil {
				t.Fatal(err)
			}
			ends = append(ends, done)
		}
		told, got := make(chan bool, 1), make(chan error, 1)
		go func() {
			_, done, err := set.Use(context.Background(), ModelID("c", "m"), func() { told <- true })
			if err == nil {
				done()
			}
			got <- err
		}()
		<-told
		select {
		case <-got:
			t.Fatalf("with %d slots more than %d ran", slots, most)
		case <-time.After(50 * time.Millisecond):
		}
		ends[0]()
		ends[0]() // twice does no harm
		if err := <-got; err != nil {
			t.Error(err)
		}
		// One that is given up while it waits takes no place.
		for range 1 {
			_, done, _ := set.Use(context.Background(), ModelID("c", "m"), nil)
			ends = append(ends, done)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := set.Use(ctx, ModelID("c", "m"), nil); err == nil {
			t.Error("a reply that was stopped still got its turn")
		}
		for _, end := range ends[1:] {
			end()
		}
		if set.using["c"] != 0 {
			t.Errorf("%d are still counted", set.using["c"])
		}
	}
}

func TestAddresses(t *testing.T) {
	good := map[string]string{
		"100.101.102.103:8080":                      "http://100.101.102.103:8080",
		"spark.tail1234.ts.net:8000/v1/":            "http://spark.tail1234.ts.net:8000/v1",
		"http://192.168.1.20:11434":                 "http://192.168.1.20:11434",
		"spark:8000":                                "http://spark:8000",
		"localhost:1234":                            "http://localhost:1234",
		"[fd7a:115c:a1e0::1]:8080":                  "http://[fd7a:115c:a1e0::1]:8080",
		"ai.example.com/v1":                         "https://ai.example.com/v1",
		"https://ai.example.com/v1/models":          "https://ai.example.com/v1",
		" https://ai.example.com/chat/completions ": "https://ai.example.com",
		"8.8.8.8:8080":                              "https://8.8.8.8:8080",
	}
	for typed, want := range good {
		if got, err := cleanAddress(typed); err != nil || got != want {
			t.Errorf("%q became %q, %v", typed, got, err)
		}
	}
	for _, typed := range []string{"", "http://", "http://ai.example.com", "http://8.8.8.8:8080", "ftp://spark", "file:///c:/x", "https://me:secret@ai.example.com", "https://a.example.com/v1?key=1", "http://spa rk"} {
		if got, err := cleanAddress(typed); err == nil {
			t.Errorf("%q was taken as %q", typed, got)
		}
	}
}

// A key goes to the address the user entered and nowhere else.
func TestARedirectIsNotFollowed(t *testing.T) {
	set := open(t)
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer elsewhere.Close()
	s := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	defer s.Close()
	_, err := set.Save(context.Background(), Draft{Kind: Server, Address: s.URL, Key: testKey})
	if err == nil || reached {
		t.Errorf("reached is %v, the error is %v", reached, err)
	}
}

func TestSettingsAModelRefusesAreLeftOut(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if _, sent := body["reasoning_effort"]; sent {
			http.Error(w, `{"error":{"message":"Unsupported parameter: 'reasoning_effort'"}}`, 400)
			return
		}
		if _, sent := body["top_k"]; sent {
			http.Error(w, `{"detail":"Bad request"}`, 422)
			return
		}
		sse(w, `{"choices":[{"delta":{"content":"Hello"},"finish_reason":"stop"}]}`, `[DONE]`)
	})
	w := talkTo(t, s, Server, Model{ID: "m"})
	ask := llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}}, Effort: "high", MaxTokens: 100}
	for i := range 2 {
		res, err := w.Stream(context.Background(), ask, nil)
		if err != nil || res.Content != "Hello" {
			t.Fatalf("got %+v, %v", res, err)
		}
		// The second time it knows.
		if want := 3 + i; len(s.asked) != want {
			t.Errorf("asked %d times, not %d", len(s.asked), want)
		}
	}
}

func TestABrokenConnectionKeepsWhatCame(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":"Half a"}}]}`, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"write_file","arguments":"{\"pa"}}]}}]}`)
		w.(http.Flusher).Flush()
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
	})
	w := talkTo(t, s, Server, Model{ID: "m"})
	res, err := w.Stream(context.Background(), llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}}}, nil)
	if err != nil || res.Content != "Half a" || len(res.ToolCalls) != 0 || !strings.Contains(res.Note, "broke off") {
		t.Errorf("got %+v, %v", res, err)
	}
}

func TestStoppingStops(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		sse(w, `{"choices":[{"delta":{"content":"One"}}]}`)
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
	})
	w := talkTo(t, s, Server, Model{ID: "m"})
	ctx, cancel := context.WithCancel(context.Background())
	res, err := w.Stream(ctx, llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}}}, func(llama.Delta) { cancel() })
	if err != context.Canceled || res.Content != "One" {
		t.Errorf("got %+v, %v", res, err)
	}
}

func TestBusyServicesAreAskedAgain(t *testing.T) {
	s := start(t, nil, func(w http.ResponseWriter, n int, body map[string]any) {
		if n == 0 {
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":{"message":"Rate limit reached"}}`, 429)
			return
		}
		sse(w, `{"choices":[{"delta":{"content":"Hello"},"finish_reason":"stop"}]}`)
	})
	w := talkTo(t, s, "mistral", Model{ID: "m"})
	if res, err := w.Stream(context.Background(), llama.Request{Messages: []llama.Message{{Role: "user", Content: "Hi"}}}, nil); err != nil || res.Content != "Hello" {
		t.Errorf("got %+v, %v", res, err)
	}
}

func TestErrorsArePlain(t *testing.T) {
	w := &writer{maker: makers["openai"], conn: Connection{Name: "OpenAI"}, key: testKey}
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{401, `{"error":{"message":"bad"}}`, "didn't accept the key"},
		{429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota"}}`, "no credit left"},
		{429, `[{"error":{"message":"You exceeded your current quota, please check your plan and billing details."}}]`, "Wait a moment"},
		{402, `{"error":{"message":"Insufficient Balance"}}`, "no credit left"},
		{404, `{"error":{"message":"The model does not exist"}}`, "doesn't have this model any more"},
		{400, `{"error":{"message":"This model's maximum context length is 1000 tokens"}}`, "too long"},
		{503, `<html>`, "has a problem at the moment"},
		{400, `{"error":{"message":"Something odd about ` + testKey + `"}}`, "Something odd about …"},
	} {
		if got := w.explain(c.status, []byte(c.body)).Error(); !strings.Contains(got, c.want) || strings.Contains(got, testKey) {
			t.Errorf("%d %s: %s", c.status, c.body, got)
		}
	}
}
