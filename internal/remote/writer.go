package remote

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"openclose/internal/llama"
)

const (
	// mostContext is how much of a conversation goes to an online service.
	// Many take a million tokens, but all of it is sent and paid for again with
	// every step, and most charge more for a long one. 200K is plenty for
	// coding, where Auto aims for 128K on this computer.
	mostContext = 200_000
	// unknownContext is for a model whose length nobody says.
	unknownContext = 32_768

	llamaCpp = "llama.cpp"

	// silence is how long a server may say nothing in the middle of a reply. A
	// model that thinks hard without showing it can be quiet for minutes.
	silence = 10 * time.Minute
)

// writer is one model of a connection, for one reply. It is a llama.Writer.
type writer struct {
	set   *Set
	maker maker
	conn  Connection
	model Model
	key   string
	id    string // ModelID

	// What the last request held.
	replayed bool   // thoughts of the model's own
	beta     string // the trial feature of Claude's service it needs, if any
	dropped  bool   // it was cut off, rather than never getting through
}

func (w *writer) NCtx() int {
	n := w.model.Context
	if n <= 0 {
		n = unknownContext
	}
	if w.maker.Kind != Server {
		n = min(n, mostContext)
	}
	return n
}

func (w *writer) Vision() bool    { return w.model.Vision }
func (w *writer) ToolCalls() bool { return !w.model.NoTools }

// CountTokens is an estimate. Asking would send the whole conversation once
// more before each step, and most services can't be asked. Three characters to
// a token is on the safe side for code.
func (w *writer) CountTokens(_ context.Context, text string) (int, error) {
	return len(text)/3 + 1, nil
}

// Complete runs a short helper request, such as a title for the chat.
func (w *writer) Complete(ctx context.Context, r llama.Request) (string, error) {
	r.NoThinking = true
	// Some models can't be kept from thinking, and it counts towards the limit.
	r.MaxTokens += 3000
	res, err := w.Stream(ctx, r, nil)
	if err == nil && res.FinishReason == refused {
		err = errors.New(res.Note)
	}
	return strings.TrimSpace(res.Content), err
}

// refused is the FinishReason of a reply the service didn't want to write.
const refused = "refused"

// talk is what one way of speaking to a service has to be able to do.
type talk interface {
	// body is the request, and path where it goes.
	body(r llama.Request) (body map[string]any, path string)
	// hear takes in one event of the answer.
	hear(event string, data []byte) error
	// result is what was heard. done says whether the answer came to an end.
	result() (res llama.Result, done bool)
}

func (w *writer) talk(onDelta func(llama.Delta)) talk {
	if onDelta == nil {
		onDelta = func(llama.Delta) {}
	}
	switch w.maker.api {
	case responsesAPI:
		return &responses{w: w, say: onDelta}
	case messagesAPI:
		return &messages{w: w, say: onDelta}
	}
	return &chats{w: w, say: onDelta}
}

// Stream writes a reply, and calls onDelta for every new piece of text.
func (w *writer) Stream(ctx context.Context, r llama.Request, onDelta func(llama.Delta)) (llama.Result, error) {
	waits := []time.Duration{2 * time.Second, 6 * time.Second, 15 * time.Second}
	again := true
	for left := 6; ; left-- {
		var first time.Time // when the first of the reply arrived
		t := w.talk(func(d llama.Delta) {
			if first.IsZero() && (d.Content != "" || d.Reasoning != "") {
				first = time.Now()
			}
			if onDelta != nil {
				onDelta(d)
			}
		})
		body, path := t.body(r)
		w.leaveOut(body)
		status, header, refusal, err := w.send(ctx, path, body, t.hear)
		if ctx.Err() != nil {
			res, _ := t.result()
			return res, ctx.Err()
		}
		if status == 0 || status == http.StatusOK {
			res, done := t.result()
			switch {
			case err == nil && done:
				if took := time.Since(first).Seconds(); res.TokensPerSec == 0 && !first.IsZero() && took > 0.05 {
					res.TokensPerSec = float64(res.CompletionTokens) / took
				}
				return res, nil
			case !first.IsZero():
				// Keep what is there. A tool call may be only half of one.
				res.ToolCalls, res.Thought, res.FinishReason = nil, nil, "cut"
				res.Note = "The connection to " + w.conn.Name + " broke off, so this reply may not be complete. Ask me to continue."
				return res, nil
			case w.dropped && again:
				again = false // a connection left open from before may have gone stale
				continue
			case err == nil:
				err = errors.New(w.conn.Name + " ended the reply before it began. Try again in a moment.")
			}
			return res, err
		}
		if left > 0 && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) && w.learn(body, refusal) {
			continue // it doesn't take one of the settings, so go on without it
		}
		if len(waits) > 0 && passes(status, refusal) {
			pause := waits[0]
			waits = waits[1:]
			if n, err := strconv.Atoi(header.Get("Retry-After")); err == nil && n > 0 {
				pause = time.Duration(n) * time.Second
			}
			if pause <= 40*time.Second {
				select {
				case <-time.After(pause):
					continue
				case <-ctx.Done():
					return llama.Result{}, ctx.Err()
				}
			}
		}
		return llama.Result{}, w.explain(status, refusal)
	}
}

// passes reports whether a refusal is one that is likely over in a moment.
func passes(status int, body []byte) bool {
	if status == http.StatusTooManyRequests {
		return !noCredit(string(body))
	}
	return status >= 500
}

// send makes one request and hands on the events of the answer. status is 0
// when nothing answered; refusal is what was said instead of an answer.
func (w *writer) send(ctx context.Context, path string, body map[string]any, hear func(string, []byte) error) (status int, header http.Header, refusal []byte, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := errors.New(w.conn.Name + " hasn't said anything for ten minutes, so the reply was stopped. Try again.")
	watch := time.AfterFunc(silence, func() { cancel(quiet) })
	defer watch.Stop()

	b, err := json.Marshal(body)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.conn.Address+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, nil, err
	}
	w.sign(req)
	req.Header.Set("Accept", "text/event-stream")
	if w.beta != "" {
		req.Header.Set("anthropic-beta", w.beta)
	}
	w.dropped = false
	resp, err := w.set.http.Do(req)
	if err != nil {
		if errors.Is(context.Cause(ctx), quiet) {
			return 0, nil, nil, quiet
		}
		var op *net.OpError
		w.dropped = !(errors.As(err, &op) && op.Op == "dial") && !errors.Is(err, errPlain)
		return 0, nil, nil, w.unreachable(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		refusal, _ = io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return resp.StatusCode, resp.Header, refusal, nil
	}
	err = events(resp.Body, func(event string, data []byte) error {
		watch.Reset(silence)
		return hear(event, data)
	})
	if errors.Is(context.Cause(ctx), quiet) {
		err = quiet
	}
	return resp.StatusCode, resp.Header, nil, err
}

// errEnd ends the reading of an answer that is complete.
var errEnd = errors.New("end")

// events reads server-sent events. It ends without an error when the answer
// does, and when hear returns errEnd.
func events(from io.Reader, hear func(event string, data []byte) error) error {
	// Lines have no limit of their own: a service may send its thoughts, which
	// are encrypted and long, in a single one.
	lines := newLines(from)
	event := ""
	var data []byte
	for {
		line, err := lines.next()
		if len(line) > 0 {
			switch {
			case bytes.HasPrefix(line, []byte("event:")):
				event = string(bytes.TrimSpace(line[6:]))
			case bytes.HasPrefix(line, []byte("data:")):
				if len(data) > 0 {
					data = append(data, '\n')
				}
				data = append(data, bytes.TrimPrefix(line[5:], []byte(" "))...)
			}
		}
		if (len(line) == 0 || err != nil) && len(data) > 0 {
			if e := hear(event, data); e != nil {
				if errors.Is(e, errEnd) {
					return nil
				}
				return e
			}
			event, data = "", nil
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// sign adds the key.
func (w *writer) sign(req *http.Request) {
	if req.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "OpenClose")
	if w.maker.api == messagesAPI {
		req.Header.Set("x-api-key", w.key)
		req.Header.Set("anthropic-version", messagesVersion)
		return
	}
	if w.key != "" {
		req.Header.Set("Authorization", "Bearer "+w.key)
	}
}

// ---- Settings a model doesn't take

// Models differ in the settings they take, and new ones come out all the time,
// so the list of what each refuses is never complete. When a request is
// refused because of one, it is left out from then on.

// optional says which setting a word in a refusal is about. The first that is
// both in the refusal and in the request counts.
var optional = []struct{ word, setting string }{
	{"stream_options", "stream_options"}, {"parallel_tool_calls", "parallel_tool_calls"},
	{"reasoning_effort", "reasoning_effort"}, {"chat_template_kwargs", "chat_template_kwargs"}, {"enable_thinking", "chat_template_kwargs"},
	{"thinking_budget_tokens", "thinking_budget_tokens"}, {"thinking_level", "extra_body"}, {"thinking_config", "extra_body"}, {"include_thoughts", "extra_body"},
	{"extra_body", "extra_body"}, {"block_binding", "thinking"}, {"clear_thinking", "thinking"}, {"thinking", "thinking"},
	{"reasoning", "reasoning"}, {"effort", "output_config"}, {"output_config", "output_config"},
	{"top_k", "top_k"}, {"min_p", "min_p"}, {"top_p", "top_p"}, {"temperature", "temperature"},
	{"return_progress", "return_progress"}, {"prompt_hints", "prompt_hints"}, {"cache_prompt", "cache_prompt"}, {"cache_control", "cache_control"},
	{"tool_stream", "tool_stream"}, {"max_completion_tokens", "max_completion_tokens"}, {"max_tokens", "max_tokens"},
	{"tool_choice", "tool_choice"}, {"encrypted", "include"},
}

// everything stands for all of them, for a server that only says "bad request".
const everything = "*"

// thoughts stands for those of the model's own, sent back to it.
const thoughts = "thoughts"

// learn notes which setting a refusal is about. It is false when there is none
// to leave out, so that asking again would end the same way.
func (w *writer) learn(body map[string]any, refusal []byte) bool {
	said := strings.ToLower(message(refusal))
	drop := ""
	if w.replayed && strings.Contains(said, "thinking") && !w.refuses(thoughts) {
		w.note(thoughts)
		return true
	}
	for _, o := range optional {
		if _, sent := body[o.setting]; sent && strings.Contains(said, o.word) {
			drop = o.setting
			break
		}
	}
	if drop == "" {
		typed := w.maker.Kind == Server || w.maker.Kind == Other
		if !typed || tooLong(said) || aboutTools(said) || !slices.ContainsFunc(optional, func(o struct{ word, setting string }) bool { return body[o.setting] != nil }) {
			return false
		}
		drop = everything
	}
	w.note(drop)
	return true
}

func (w *writer) note(setting string) {
	w.set.mu.Lock()
	defer w.set.mu.Unlock()
	if w.set.without[w.id] == nil {
		w.set.without[w.id] = map[string]bool{}
	}
	w.set.without[w.id][setting] = true
}

func (w *writer) refuses(setting string) bool {
	w.set.mu.Lock()
	defer w.set.mu.Unlock()
	return w.set.without[w.id][setting]
}

func (w *writer) leaveOut(body map[string]any) {
	for _, o := range optional {
		if w.refuses(o.setting) || w.refuses(everything) {
			delete(body, o.setting)
		}
	}
}

// level is the thinking level to ask a model for, out of those it takes: the
// one the user chose, or the next one up.
func (w *writer) level(effort string) string {
	all := []string{"none", "low", "medium", "high", "xhigh", "max"}
	want := slices.Index(all, effort)
	if want < 0 || len(w.model.Efforts) == 0 {
		return effort
	}
	for _, e := range all[want:] {
		if slices.Contains(w.model.Efforts, e) {
			return e
		}
	}
	return w.model.Efforts[len(w.model.Efforts)-1]
}

// thinks sorts out what the user chose: off, or a level, which is "" when the
// model decides by itself.
func thinks(r llama.Request) (on bool, level string) {
	if r.NoThinking || r.Effort == "" || r.Effort == "off" {
		return false, ""
	}
	if r.Effort == "auto" {
		return true, ""
	}
	return true, r.Effort
}

// output is how much a reply may be. The model's thoughts count towards it.
func (w *writer) output(r llama.Request) int {
	most := w.model.Output
	if most <= 0 {
		most = 32_000
	}
	if w.maker.Kind == Server {
		most = w.NCtx()
	}
	return max(min(r.MaxTokens, most), 16)
}

// arguments are those of a tool call, as JSON that no service trips over.
func arguments(c llama.ToolCall) string {
	var o map[string]any
	if json.Unmarshal([]byte(c.Function.Arguments), &o) != nil || o == nil {
		return "{}"
	}
	return c.Function.Arguments
}

// parts splits what a message says into its text and its pictures.
func parts(content any) []llama.Part {
	switch c := content.(type) {
	case string:
		if strings.TrimSpace(c) != "" {
			return []llama.Part{{Type: "text", Text: c}}
		}
	case []llama.Part:
		var out []llama.Part
		for _, p := range c {
			if p.ImageURL != nil || strings.TrimSpace(p.Text) != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

// words is the text of a message, without its pictures.
func words(content any) string {
	var all []string
	for _, p := range parts(content) {
		if p.ImageURL == nil {
			all = append(all, p.Text)
		}
	}
	return strings.Join(all, "\n\n")
}

// mine reports whether a message has thoughts this very model can take back.
func (w *writer) mine(m llama.Message) bool { return m.Thought != nil && m.Thought.Model == w.id }

// ---- What went wrong, in plain words

// message finds the words in a refusal. Every service packs them differently.
func message(b []byte) string {
	var o struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(b, &o) != nil {
		var list []json.RawMessage // Gemini may wrap it in a list
		if json.Unmarshal(b, &list) == nil && len(list) > 0 {
			return message(list[0])
		}
		return string(b)
	}
	if len(o.Error) > 0 {
		var e struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
		}
		if json.Unmarshal(o.Error, &e) == nil && e.Message != "" {
			code := ""
			if s, ok := e.Code.(string); ok {
				code = s
			}
			return strings.TrimSpace(strings.Join([]string{e.Message, e.Type, code}, " "))
		}
		var s string
		if json.Unmarshal(o.Error, &s) == nil {
			return s
		}
	}
	if o.Message != "" {
		return o.Message
	}
	if len(o.Detail) > 0 {
		return string(o.Detail)
	}
	return string(b)
}

func has(text string, any ...string) bool {
	return slices.ContainsFunc(any, func(s string) bool { return strings.Contains(text, s) })
}

func noCredit(said string) bool {
	return has(strings.ToLower(said), "insufficient_quota", "insufficient balance", "insufficient_balance", "credit balance", "payment", "arrears", "recharge")
}

func tooLong(said string) bool {
	return has(said, "maximum context", "context length", "context window", "context_length", "context size", "prompt is too long", "too many tokens", "input token count")
}

func aboutTools(said string) bool {
	return has(said, "tool-call-parser", "enable-auto-tool-choice", "does not support tools", "tools are not supported", "tool use is not supported", "tool calling is not supported")
}

// explain says what a refusal means and what to do next.
func (w *writer) explain(status int, body []byte) error {
	name, own := w.conn.Name, w.maker.Kind == Server
	raw := message(body)
	said := strings.ToLower(raw)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || has(said, "invalid api key", "api key not valid", "invalid_api_key", "incorrect api key"):
		if own && w.key == "" {
			return errors.New("The server wants a key. Enter the one it was started with.")
		}
		if status == http.StatusForbidden && !own {
			return errors.New(name + " doesn't let your key do this. Check on its website what the key may use, or choose another model.")
		}
		return errors.New(name + " didn't accept the key. Check it in Settings, under AI models elsewhere, and paste it again.")
	case status == http.StatusPaymentRequired || noCredit(said):
		return errors.New("Your account at " + name + " has no credit left, or has no way to pay yet. Add some on its website, or choose a model on this computer.")
	case status >= 300 && status < 400:
		return errors.New(name + " has moved to another address. Your key only goes to the address you entered, so enter the new one in Settings.")
	case tooLong(said):
		return errors.New("This conversation is too long for the model. Start a new chat, or choose a model that takes longer ones.")
	case aboutTools(said):
		return errors.New("This model can't use tools the way the server was started. With vLLM, start it with --enable-auto-tool-choice and the --tool-call-parser for the model, then check the server again in Settings.")
	case status == http.StatusNotFound:
		return errors.New(name + " doesn't have this model any more. Check it again in Settings, under AI models elsewhere, or choose another model.")
	case status == http.StatusTooManyRequests:
		return errors.New(name + " can't take more messages right now, or your account has reached its limit. Wait a moment and try again.")
	case has(said, "image", "vision", "multimodal") && status < 500:
		return errors.New("This model can't look at pictures. Choose one that can.")
	case status >= 500:
		return errors.New(name + " has a problem at the moment. Try again in a while, or choose another model.")
	}
	return errors.New(name + " reported a problem: " + w.clean(raw))
}

// clean shortens what a service said. Some repeat the key, which must not end
// up in a chat.
func (w *writer) clean(said string) string {
	if w.key != "" {
		said = strings.ReplaceAll(said, w.key, "…")
	}
	said = strings.Join(strings.Fields(said), " ")
	if r := []rune(said); len(r) > 240 {
		said = string(r[:240]) + "…"
	}
	if said == "" {
		said = "it didn't say which."
	}
	return said
}

// unreachable says why nothing answered.
func (w *writer) unreachable(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	if errors.Is(err, errPlain) {
		return errPlain
	}
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &invalid) {
		return fmt.Errorf("%s can't prove that it is who it says: its certificate isn't valid. So nothing was sent. Fix the certificate, or use the server's Tailscale address", w.conn.Name)
	}
	if w.maker.Kind != Server {
		return errors.New("Couldn't reach " + w.conn.Name + ". Check your internet connection, or choose a model on this computer.")
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" && !op.Timeout() {
		return errors.New("Nothing answers at the address of " + w.conn.Name + ". Check that the AI program is running there, that the port is right, and that it listens to other computers (llama.cpp and vLLM: --host 0.0.0.0). Or choose a model on this computer.")
	}
	return errors.New("Couldn't reach " + w.conn.Name + ". Check that it is switched on, and that Tailscale is connected on both computers if you use it. Or choose a model on this computer.")
}
