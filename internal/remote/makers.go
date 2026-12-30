package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Server is the user's own server. Other is an online service that isn't in
// the list but speaks the same language as most do.
const (
	Server = "server"
	Other  = "other"
)

// How a service is spoken to.
const (
	chatAPI      = "chat"      // chat completions, which nearly everyone offers (chatapi.go)
	responsesAPI = "responses" // OpenAI's own (responses.go)
	messagesAPI  = "messages"  // Claude's own (messages.go)
)

// maker is a kind of server or service, and what is particular about it.
type maker struct {
	Kind     string
	Name     string
	Address  string // "" when the user types it
	KeyPage  string // where the user makes a key
	NeedsKey bool
	api      string

	// known says what the service's own list of models leaves out, and whether
	// a model is one for chats at all.
	known func(m *Model) bool
	// first are models to show in the menu to begin with. When none of them is
	// offered any more, the first few of the list are shown.
	first []string
	// list stands in when the service has no list of its models.
	list []string
	// echo is which earlier messages the model wants its thoughts back with, or
	// refuses to go on: "all" or "calls", the ones that called a tool. With ""
	// they go back where there are any.
	echo string
}

// The services, in the order the page lists them. What is particular about each
// was looked up in its documentation in December 2026.
var order = []maker{
	{Kind: Server, Name: "My server", api: chatAPI},
	{Kind: "openai", Name: "OpenAI (GPT)", Address: "https://api.openai.com/v1", KeyPage: "https://platform.openai.com/api-keys", NeedsKey: true, api: responsesAPI,
		first: []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-6-luna"}, known: func(m *Model) bool {
			// Its list also has models for pictures, sound and search, and each
			// model again under the day it came out.
			if !gptChat.MatchString(m.ID) || notForChats.MatchString(m.ID) || dated.MatchString(m.ID) {
				return false
			}
			m.Vision, m.Context, m.Output = true, 400_000, 128_000
			m.Efforts = []string{"low", "medium", "high"}
			if m.ID == "gpt-6-luna" {
				m.Efforts = []string{"none", "low", "medium", "high"}
			}
			return true
		}},
	{Kind: "claude", Name: "Claude", Address: "https://api.anthropic.com/v1", KeyPage: "https://platform.claude.com/settings/keys", NeedsKey: true, api: messagesAPI},
	{Kind: "gemini", Name: "Google Gemini", Address: "https://generativelanguage.googleapis.com/v1beta/openai", KeyPage: "https://aistudio.google.com/apikey", NeedsKey: true, api: chatAPI,
		first: []string{"gemini-4-neon", "gemini-4-carbon", "gemini-4-hydrogen", "gemini-3.8-flash"}, known: func(m *Model) bool {
			m.ID = strings.TrimPrefix(m.ID, "models/")
			m.Name = strings.TrimPrefix(m.Name, "models/")
			if !strings.HasPrefix(m.ID, "gemini-") || notForChats.MatchString(m.ID) {
				return false
			}
			m.Vision, m.Context, m.Output = true, 1<<20, 65_536
			return true
		}},
	{Kind: "deepseek", Name: "DeepSeek", Address: "https://api.deepseek.com", KeyPage: "https://platform.deepseek.com/api_keys", NeedsKey: true, api: chatAPI, echo: "all",
		first: []string{"deepseek-flash", "deepseek-v4-pro"}, known: func(m *Model) bool {
			m.Vision, m.Context, m.Output = m.ID == "deepseek-flash", 1_000_000, 65_536
			m.Efforts = []string{"low", "high", "max"}
			return true
		}},
	{Kind: "zai", Name: "Z.ai (GLM)", Address: "https://api.z.ai/api/paas/v4", KeyPage: "https://z.ai/manage-apikey/apikey-list", NeedsKey: true, api: chatAPI,
		first: []string{"glm-5.4", "glm-5.3", "glm-5.3-flash"},
		list:  []string{"glm-5.3-flash", "glm-5.4", "glm-5.3", "glm-5.3-flashx", "glm-5.2", "glm-5.1", "glm-5", "glm-4.7", "glm-4.6"}, known: func(m *Model) bool {
			if !strings.HasPrefix(m.ID, "glm-") || notForChats.MatchString(m.ID) {
				return false
			}
			m.Vision, m.Context, m.Output = strings.HasPrefix(m.ID, "glm-5.4") || strings.HasPrefix(m.ID, "glm-5.3-flash"), 200_000, 65_536
			if strings.HasPrefix(m.ID, "glm-5.4") || strings.HasPrefix(m.ID, "glm-5.3") {
				m.Efforts = []string{"low", "high", "max"}
			}
			return true
		}},
	{Kind: "kimi", Name: "Kimi (Moonshot)", Address: "https://api.moonshot.ai/v1", KeyPage: "https://platform.moonshot.ai/console/api-keys", NeedsKey: true, api: chatAPI, echo: "calls",
		first: []string{"kimi-k3.2-flash", "kimi-k3.1-pro", "kimi-k3"}, known: func(m *Model) bool {
			m.Efforts, m.Output = []string{"low", "high", "max"}, 65_536
			if strings.HasPrefix(m.ID, "kimi-k3.2-flash") {
				m.Efforts = []string{"low", "medium", "high", "max"}
			}
			return strings.HasPrefix(m.ID, "kimi-")
		}},
	{Kind: "mistral", Name: "Mistral", Address: "https://api.mistral.ai/v1", KeyPage: "https://console.mistral.ai/api-keys", NeedsKey: true, api: chatAPI,
		first: []string{"mistral-large-latest", "mistral-medium-latest", "mistral-small-latest"}},
	{Kind: "grok", Name: "xAI (Grok)", Address: "https://api.x.ai/v1", KeyPage: "https://console.x.ai", NeedsKey: true, api: chatAPI, known: func(m *Model) bool {
		m.Vision, m.Context = true, 200_000
		return strings.HasPrefix(m.ID, "grok-") && !notForChats.MatchString(m.ID)
	}},
	{Kind: "openrouter", Name: "OpenRouter", Address: "https://openrouter.ai/api/v1", KeyPage: "https://openrouter.ai/settings/keys", NeedsKey: true, api: chatAPI},
	{Kind: Other, Name: "Another service", NeedsKey: true, api: chatAPI},
}

var (
	gptChat     = regexp.MustCompile(`^(gpt-[4-9]|gpt-\d\d|o\d)`)
	notForChats = regexp.MustCompile(`embed|image|imagine|audio|realtime|transcribe|tts|search|live|instruct|video|robotics|computer|moderation|ocr|voice|-asr|cogview`)
	dated       = regexp.MustCompile(`-\d{4}(-\d\d-\d\d)?$`)
)

var makers = func() map[string]maker {
	all := map[string]maker{}
	for _, m := range order {
		all[m.Kind] = m
	}
	return all
}()

func makerOf(kind string) (maker, bool) {
	m, ok := makers[kind]
	return m, ok
}

// Service is a kind of connection, for the page.
type Service struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	KeyPage string `json:"keyPage"`
	Typed   bool   `json:"typed"` // the user types its address
}

func Services() []Service {
	var out []Service
	for _, m := range order {
		out = append(out, Service{Kind: m.Kind, Name: m.Name, KeyPage: m.KeyPage, Typed: m.Address == ""})
	}
	return out
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- Asking what there is

type found struct {
	address string
	slots   int
	models  []Model
}

// listed is a model as the different services list it. Each fills in some.
type listed struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`

	ContextLength    int `json:"context_length"`     // Kimi, OpenRouter
	ContextWindow    int `json:"context_window"`     // some others
	MaxModelLen      int `json:"max_model_len"`      // vLLM, SGLang
	MaxContextLength int `json:"max_context_length"` // Mistral
	MaxInputTokens   int `json:"max_input_tokens"`   // Claude
	MaxTokens        int `json:"max_tokens"`         // Claude: the longest answer

	SeesImages   bool            `json:"supports_image_in"` // Kimi
	Efforts      []string        `json:"reasoning_efforts"` // Mistral
	Capabilities json.RawMessage `json:"capabilities"`      // Mistral, Claude
	Parameters   []string        `json:"supported_parameters"`
	Architecture struct {
		Input []string `json:"input_modalities"`
	} `json:"architecture"`
	Top struct {
		Output int `json:"max_completion_tokens"`
	} `json:"top_provider"`
}

// look asks for the list of models, which also shows whether the address and
// the key are right.
func (s *Set) look(ctx context.Context, m maker, address, key string) (found, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	w := &writer{set: s, maker: m, conn: Connection{Kind: m.Kind, Name: m.Name, Address: address}, key: key}
	tries := []string{address}
	if m.Address == "" {
		// The address of the server alone is enough: the rest is the same nearly
		// everywhere.
		if at := strings.Index(address, "://") + 3; strings.Contains(address[at:], "/") {
			tries = append(tries, address+"/v1")
		} else {
			tries = []string{address + "/v1", address}
		}
	}
	var list []listed
	var err error
	for _, try := range tries {
		w.conn.Address = try
		if list, err = w.list(ctx); err == nil || !errors.Is(err, errNoList) {
			break
		}
	}
	if errors.Is(err, errNoList) && len(m.list) > 0 {
		w.conn.Address = address
		if err = w.greet(ctx, m.list[0]); err == nil {
			for _, id := range m.list {
				list = append(list, listed{ID: id})
			}
		}
	}
	if errors.Is(err, errNoList) {
		return found{}, errors.New("Something answers at this address, but it isn't a server for AI models that OpenClose knows. Check the address and the port.")
	}
	if err != nil {
		return found{}, err
	}
	out := found{address: w.conn.Address}
	for _, l := range list {
		if model, ok := m.model(l); ok {
			out.models = append(out.models, model)
		}
	}
	if m.Kind == Server {
		if err := w.server(ctx, &out); err != nil {
			return found{}, err
		}
	}
	if len(out.models) == 0 {
		return found{}, errors.New("The connection works, but there is no model for chats. Load one on the server, or check what your key may use, and try again.")
	}
	m.choose(out.models)
	return out, nil
}

// errNoList means that something answered, but not with a list of models.
var errNoList = errors.New("no list of models")

func (w *writer) list(ctx context.Context) ([]listed, error) {
	path := "/models"
	if w.maker.api == messagesAPI {
		path += "?limit=1000"
	}
	b, status, err := w.get(ctx, w.conn.Address+path)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil, errNoList
	default:
		return nil, w.explain(status, b)
	}
	var answer struct {
		Data []listed `json:"data"`
	}
	if json.Unmarshal(b, &answer) != nil {
		// One field of an unexpected kind shouldn't hide every model.
		var ids struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &ids) != nil || len(ids.Data) == 0 {
			return nil, errNoList
		}
		answer.Data = nil
		for _, one := range ids.Data {
			answer.Data = append(answer.Data, listed{ID: one.ID})
		}
	}
	if answer.Data == nil && !bytes.Contains(b, []byte(`"data"`)) {
		return nil, errNoList
	}
	return answer.Data, nil
}

// greet sends the shortest message there is, to try a key at a service that has
// no list of its models.
func (w *writer) greet(ctx context.Context, model string) error {
	b, status, err := w.post(ctx, w.conn.Address+"/chat/completions", map[string]any{
		"model": model, "max_tokens": 1, "messages": []map[string]any{{"role": "user", "content": "Hi"}},
	})
	if err == nil && status != http.StatusOK {
		err = w.explain(status, b)
	}
	return err
}

// model makes one of the list ours. It is false for one that isn't for chats.
func (mk maker) model(l listed) (Model, bool) {
	if l.ID == "" {
		return Model{}, false
	}
	m := Model{ID: l.ID, Name: l.ID, Vision: l.SeesImages || slices.Contains(l.Architecture.Input, "image"), Efforts: l.Efforts, Output: l.Top.Output}
	for _, name := range []string{l.DisplayName, l.Name} {
		if name != "" {
			m.Name = name
			break
		}
	}
	for _, n := range []int{l.ContextLength, l.ContextWindow, l.MaxModelLen, l.MaxContextLength, l.MaxInputTokens} {
		if n > 0 {
			m.Context = n
			break
		}
	}
	if mk.known != nil {
		// What the service itself says goes before what was looked up.
		said := m
		if !mk.known(&m) {
			return Model{}, false
		}
		m.Vision = m.Vision || said.Vision
		if said.Context > 0 {
			m.Context = said.Context
		}
	}
	can := map[string]any{}
	_ = json.Unmarshal(l.Capabilities, &can)
	switch mk.Kind {
	case Server:
		m.Name = strings.TrimSuffix(path.Base(strings.ReplaceAll(l.ID, "\\", "/")), ".gguf")
	case "mistral":
		if !supported(can["completion_chat"]) || supported(can["ocr"]) {
			return Model{}, false
		}
		m.Vision, m.NoTools = supported(can["vision"]), !supported(can["function_calling"])
	case "claude":
		m.Output, m.Vision = l.MaxTokens, supported(can["image_input"])
		effort, _ := can["effort"].(map[string]any)
		for _, e := range []string{"low", "medium", "high"} {
			if supported(effort[e]) {
				m.Efforts = append(m.Efforts, e)
			}
		}
		thinking, _ := can["thinking"].(map[string]any)
		types, _ := thinking["types"].(map[string]any)
		for _, t := range []string{"adaptive", "disabled", "enabled"} {
			if supported(types[t]) {
				m.Thinking = append(m.Thinking, t)
			}
		}
	case "openrouter":
		m.NoTools = !slices.Contains(l.Parameters, "tools")
		if slices.Contains(l.Parameters, "reasoning") {
			m.Thinking = []string{"enabled"}
		}
	}
	return m, true
}

// supported reads a capability, which is a yes or no, or an object with one.
func supported(v any) bool {
	if o, ok := v.(map[string]any); ok {
		v = o["supported"]
	}
	yes, _ := v.(bool)
	return yes
}

var claudeFamily = regexp.MustCompile(`opus|sonnet|haiku|fable`)

// choose picks what the model menu shows to begin with: everything on the
// user's own server, and a few of a service's many models.
func (mk maker) choose(all []Model) {
	any := false
	seen := map[string]bool{}
	for i := range all {
		switch {
		case mk.Kind == Server:
			all[i].Shown = true
		case mk.Kind == "claude": // the newest of each, and it lists the newest first
			family := claudeFamily.FindString(all[i].ID)
			all[i].Shown = family != "" && !seen[family]
			seen[family] = true
		default:
			all[i].Shown = slices.Contains(mk.first, all[i].ID)
		}
		any = any || all[i].Shown
	}
	if !any && mk.Kind != "openrouter" { // it has hundreds, so the user picks
		for i := range min(4, len(all)) {
			all[i].Shown = true
		}
	}
}

// ---- The user's own server

// server asks a server what the list of models leaves out. Every program has
// its own way, so each question is one that only it answers.
func (w *writer) server(ctx context.Context, f *found) error {
	root := strings.TrimSuffix(w.conn.Address, "/v1")
	last := 0
	ask := func(address string, body, into any) bool {
		short, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		var b []byte
		var status int
		var err error
		if body == nil {
			b, status, err = w.get(short, address)
		} else {
			b, status, err = w.post(short, address, body)
		}
		last = status
		return err == nil && status == http.StatusOK && json.Unmarshal(b, into) == nil
	}

	// llama.cpp, and Strata, which answers the same way.
	var props struct {
		Slots   int `json:"total_slots"`
		Default struct {
			Context int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		Modalities struct {
			Vision bool `json:"vision"`
		} `json:"modalities"`
		Can *struct {
			Tools bool `json:"supports_tool_calls"`
		} `json:"chat_template_caps"`
	}
	if ask(root+"/props", nil, &props) && props.Default.Context > 0 {
		f.slots = props.Slots
		for i := range f.models {
			m := &f.models[i]
			m.Context, m.Vision, m.Engine = props.Default.Context, props.Modalities.Vision, llamaCpp
			m.NoTools = props.Can != nil && !props.Can.Tools
		}
		return nil
	}
	if last == http.StatusUnauthorized { // it lists its models without a key, too
		return w.explain(last, nil)
	}

	// LM Studio.
	var studio struct {
		Data []struct {
			ID     string   `json:"id"`
			Type   string   `json:"type"`
			Max    int      `json:"max_context_length"`
			Loaded int      `json:"loaded_context_length"`
			Can    []string `json:"capabilities"`
		} `json:"data"`
	}
	if ask(root+"/api/v0/models", nil, &studio) && len(studio.Data) > 0 {
		kept := f.models[:0]
		for _, m := range f.models {
			chats := true
			for _, s := range studio.Data {
				if s.ID == m.ID {
					chats = s.Type != "embeddings"
					m.Vision, m.Context = s.Type == "vlm", s.Loaded
					m.NoTools = s.Can != nil && !slices.Contains(s.Can, "tool_use")
				}
			}
			if chats {
				kept = append(kept, m)
			}
		}
		f.models = kept
		return nil
	}

	// Ollama. It loads a model with a length of its own choosing, and cuts off
	// what is longer without a word, so only the length it loaded one with
	// counts, never the most the model can do.
	var version struct {
		Version string `json:"version"`
	}
	if ask(root+"/api/version", nil, &version) && version.Version != "" {
		var loaded struct {
			Models []struct {
				Model   string `json:"model"`
				Context int    `json:"context_length"`
			} `json:"models"`
		}
		ask(root+"/api/ps", nil, &loaded)
		kept := f.models[:0]
		for i, m := range f.models {
			var show struct {
				Can []string `json:"capabilities"`
			}
			if i < 40 && ask(root+"/api/show", map[string]any{"model": m.ID}, &show) && len(show.Can) > 0 {
				if !slices.Contains(show.Can, "completion") {
					continue
				}
				m.Vision, m.NoTools = slices.Contains(show.Can, "vision"), !slices.Contains(show.Can, "tools")
			}
			for _, l := range loaded.Models {
				if l.Model == m.ID {
					m.Context = l.Context
				}
			}
			kept = append(kept, m)
		}
		f.models = kept
		return nil
	}

	// vLLM, SGLang, TensorRT-LLM and the rest say nothing about tools and
	// pictures, so each is tried, with a reply of one word. With several models
	// that could load each of them, so then they are taken at their best.
	if len(f.models) != 1 {
		return nil
	}
	m := &f.models[0]
	try := func(content any, more map[string]any) (int, bool) {
		body := map[string]any{"model": m.ID, "max_tokens": 1, "messages": []map[string]any{{"role": "user", "content": content}}}
		for k, v := range more {
			body[k] = v
		}
		_, status, err := w.post(ctx, w.conn.Address+"/chat/completions", body)
		return status, err == nil
	}
	if status, ok := try("Hi", map[string]any{"tools": []any{map[string]any{"type": "function", "function": map[string]any{
		"name": "look_up", "description": "Look something up", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}}, "tool_choice": "auto"}); ok {
		m.NoTools = status == http.StatusBadRequest || status == http.StatusUnprocessableEntity
	}
	if status, ok := try([]any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": dot}}, map[string]any{"type": "text", "text": "Hi"}}, nil); ok {
		m.Vision = status == http.StatusOK
	}
	return nil
}

// dot is a small grey picture, to find out whether a model takes pictures.
const dot = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAIAAAD8GO2jAAAAJklEQVR42u3NMQ0AAAwDoEqv9KrYsQQMkB6LQCAQCAQCgUAg+BIMLd4AWwUPN68AAAAASUVORK5CYII="

// ---- Single questions

func (w *writer) get(ctx context.Context, address string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	return w.ask(req)
}

func (w *writer) post(ctx context.Context, address string, body any) ([]byte, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	return w.ask(req)
}

func (w *writer) ask(req *http.Request) ([]byte, int, error) {
	w.sign(req)
	resp, err := w.set.http.Do(req)
	if err != nil {
		return nil, 0, w.unreachable(req.Context(), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, 0, w.unreachable(req.Context(), err)
	}
	return b, resp.StatusCode, nil
}
