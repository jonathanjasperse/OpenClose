// Package llama runs llama.cpp's llama-server in the background and talks
// to it. All speed tuning happens here so users never have to think about it.
package llama

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"openclose/internal/hardware"
	"openclose/internal/paths"
	"openclose/internal/procutil"
)

// Launch describes which model to load and how.
type Launch struct {
	ModelID    string
	ModelPath  string
	VisionPath string
	DraftPath  string
	CtxSize    int
	UseGPU     bool
	KVQuant    bool
	// KeyBits and ValueBits are chosen by the user (0 = Auto, which follows
	// KVQuant). Each half of the conversation memory is set on its own.
	KeyBits      int
	ValueBits    int
	FixedContext bool
	// Threads for writing and for reading (0 = llama.cpp default).
	Threads      int
	BatchThreads int
}

func (l Launch) key() string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%v|%v|%d|%d|%d|%d|%t", l.ModelID, l.ModelPath, l.VisionPath, l.DraftPath, l.CtxSize, l.UseGPU, l.KVQuant, l.Threads, l.BatchThreads, l.KeyBits, l.ValueBits, l.FixedContext)
}

type State struct {
	Status  string `json:"status"` // stopped, loading, ready, error
	ModelID string `json:"modelId"`
	Message string `json:"message,omitempty"`
	// Hint explains a failure in plain words when its cause is known.
	Hint   string `json:"hint,omitempty"`
	NCtx   int    `json:"nCtx"`
	Vision bool   `json:"vision"`
}

type Server struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	exited  chan struct{}
	port    int
	running *Launch
	want    string
	state   State
	nCtx    int
	vision  bool
	tools   bool // the model's chat format supports calling tools
	logs    *ring
	good    map[string]int // model -> fallback level that worked
	http    *http.Client
	loadMu  sync.Mutex

	OnState func(State)
}

func NewServer() *Server {
	// Stop an engine left running by a crash of a previous session.
	procutil.SweepStale("engine", BinaryPath())
	return &Server{
		logs:  newRing(80),
		good:  map[string]int{},
		state: State{Status: "stopped"},
		http:  &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4, DisableCompression: true}},
	}
}

// BinaryPath locates the bundled llama-server executable.
func BinaryPath() string {
	name := "llama-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(paths.ResourcesDir(), "llama", name)
	if paths.Exists(p) {
		return p
	}
	if lp, err := exec.LookPath(name); err == nil {
		return lp
	}
	return p
}

func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Server) setState(st State) {
	s.mu.Lock()
	s.state = st
	cb := s.OnState
	s.mu.Unlock()
	if cb != nil {
		cb(st)
	}
}

func (s *Server) BaseURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return "http://127.0.0.1:" + strconv.Itoa(s.port)
}

// NCtx is the conversation memory size of the loaded model (per request).
func (s *Server) NCtx() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nCtx
}

func (s *Server) Vision() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vision
}

// ToolCalls reports whether the loaded model can call tools (like web search).
func (s *Server) ToolCalls() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tools
}

// Ensure makes sure the requested model is loaded and ready.
func (s *Server) Ensure(ctx context.Context, l Launch) error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()

	s.mu.Lock()
	if s.running != nil && s.running.key() == l.key() && s.cmd != nil && s.state.Status == "ready" {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	s.stopLocked()

	attempts := fallbacks(l)
	start := s.good[l.key()]
	if start >= len(attempts) {
		start = 0
	}
	var lastErr error
	for i := start; i < len(attempts); i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.setState(State{Status: "loading", ModelID: l.ModelID})
		err := s.start(ctx, attempts[i])
		if err == nil {
			s.good[l.key()] = i
			s.mu.Lock()
			s.running = &l
			st := State{Status: "ready", ModelID: l.ModelID, NCtx: s.nCtx, Vision: s.vision}
			s.mu.Unlock()
			s.setState(st)
			return nil
		}
		lastErr = err
		s.stopLocked()
		var known plainError
		if errors.Is(err, context.Canceled) || (errors.As(err, &known) && known.final) {
			break // retrying in a safer way cannot help
		}
	}
	msg := "The AI model could not start."
	if lastErr != nil {
		msg += " " + lastErr.Error()
	}
	st := State{Status: "error", ModelID: l.ModelID, Message: msg}
	var known plainError
	if errors.As(lastErr, &known) {
		st.Hint = known.msg
	}
	s.setState(st)
	return errors.New(msg)
}

// plainError is a start failure whose cause is known and explained in plain
// words. A final one cannot be fixed by retrying with safer settings.
type plainError struct {
	msg   string
	final bool
}

func (e plainError) Error() string { return e.msg }

// fallbacks lists progressively safer ways to start a model. The fastest
// configuration is tried first; if a graphics driver or feature misbehaves we
// quietly fall back.
func fallbacks(l Launch) []Launch {
	out := []Launch{l}
	add := func(m func(*Launch)) {
		c := out[len(out)-1]
		m(&c)
		if c.key() != out[len(out)-1].key() {
			out = append(out, c)
		}
	}
	add(func(c *Launch) { c.DraftPath = "" })
	add(func(c *Launch) { c.UseGPU = false })
	add(func(c *Launch) { c.KVQuant = false })
	add(func(c *Launch) {
		c.VisionPath = ""
		if !c.FixedContext {
			c.CtxSize = min(c.CtxSize, 8192)
		}
	})
	return out
}

// cacheArgs sets the precision of the conversation memory's keys and values.
// A half left on Auto uses 8-bit when tuning asked for it (KVQuant) and the
// engine's 16-bit default otherwise.
func cacheArgs(l Launch) ([]string, error) {
	kinds := map[int]string{4: "q4_0", 8: "q8_0", 16: "f16", 32: "f32"}
	var args []string
	for _, half := range []struct {
		flag string
		bits int
	}{{"-ctk", l.KeyBits}, {"-ctv", l.ValueBits}} {
		kind := ""
		switch {
		case half.bits != 0:
			if kind = kinds[half.bits]; kind == "" {
				return nil, errors.New("Choose a supported cache size or use Auto.")
			}
		case l.KVQuant:
			kind = "q8_0"
		}
		if kind != "" {
			args = append(args, half.flag, kind)
		}
	}
	return args, nil
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 39231
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (s *Server) start(ctx context.Context, l Launch) error {
	bin := BinaryPath()
	if !paths.Exists(bin) {
		return errors.New("the AI engine is missing — please reinstall OpenClose")
	}
	port := freePort()
	hw := hardware.Detect()
	cacheRAM := int(hw.RAM / (1 << 20) / 8)
	if cacheRAM > 8192 {
		cacheRAM = 8192
	}
	if cacheRAM < 512 {
		cacheRAM = 512
	}
	args := []string{
		"-m", l.ModelPath,
		"--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"-c", strconv.Itoa(l.CtxSize),
		"-np", "2", "-kvu", // one slot for the chat, one for quick helper tasks
		"--no-webui",
		"--jinja",
		"--reasoning-format", "deepseek",
		"-fa", "auto",
		"--cache-ram", strconv.Itoa(cacheRAM),
		"--sleep-idle-seconds", "900", // free memory when the app sits idle
		"--timeout", "3600",
	}
	cache, err := cacheArgs(l)
	if err != nil {
		return err
	}
	args = append(args, cache...)
	if l.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(l.Threads))
	}
	if l.BatchThreads > 0 {
		args = append(args, "-tb", strconv.Itoa(l.BatchThreads))
	}
	args = append(args, "-ub", "1024") // slightly faster reading than 512
	if l.VisionPath != "" && paths.Exists(l.VisionPath) {
		args = append(args, "--mmproj", l.VisionPath)
	} else {
		args = append(args, "--no-mmproj")
	}
	if l.DraftPath != "" && paths.Exists(l.DraftPath) {
		args = append(args, "--spec-type", "draft-mtp", "--spec-draft-model", l.DraftPath)
	}
	if !l.UseGPU {
		args = append(args, "-dev", "none")
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = filepath.Dir(bin)
	procutil.Prepare(cmd)
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	logFile, _ := os.Create(filepath.Join(paths.LogsDir(), "engine.log"))
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return fmt.Errorf("could not launch the AI engine: %w", err)
	}
	procutil.Adopt(cmd)
	procutil.Track("engine", cmd)
	exited := make(chan struct{})
	s.logs.reset()
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			s.logs.add(line)
			if logFile != nil {
				logFile.WriteString(line + "\n")
			}
		}
		if logFile != nil {
			logFile.Close()
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	s.mu.Lock()
	s.cmd = cmd
	s.exited = exited
	s.port = port
	s.mu.Unlock()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(15 * time.Minute)
	for {
		select {
		case <-exited:
			return exitReason(cmd, s.logs)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errors.New("the model took too long to load")
		}
		resp, err := s.http.Get(base + "/health")
		if err != nil {
			continue
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode == 200 {
			break
		}
	}
	s.readProps(base)
	// If the engine ever exits on its own, forget it so the next message
	// restarts it transparently.
	go func() {
		<-exited
		s.mu.Lock()
		crashed := s.cmd == cmd
		if crashed {
			s.cmd = nil
			s.running = nil
			s.state = State{Status: "stopped"}
		}
		s.mu.Unlock()
	}()
	return nil
}

func (s *Server) readProps(base string) {
	resp, err := s.http.Get(base + "/props")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var p struct {
		Default struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		Modalities struct {
			Vision bool `json:"vision"`
		} `json:"modalities"`
		Caps struct {
			ToolCalls bool `json:"supports_tool_calls"`
		} `json:"chat_template_caps"`
	}
	if json.NewDecoder(resp.Body).Decode(&p) == nil {
		s.mu.Lock()
		s.nCtx = p.Default.NCtx
		s.vision = p.Modalities.Vision
		s.tools = p.Caps.ToolCalls
		s.mu.Unlock()
	}
}

// Stop unloads the model and frees its memory.
func (s *Server) Stop() {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	s.stopLocked()
	s.setState(State{Status: "stopped"})
}

func (s *Server) stopLocked() {
	s.mu.Lock()
	cmd, exited := s.cmd, s.exited
	s.cmd = nil
	s.running = nil
	s.nCtx = 0
	s.tools = false
	s.vision = false
	s.mu.Unlock()
	if cmd == nil {
		return
	}
	procutil.Kill(cmd)
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
	}
	procutil.Untrack("engine")
}

// Running returns the id of the loaded model, if any.
func (s *Server) Running() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		return ""
	}
	return s.running.ModelID
}

// exitReason explains why the engine stopped while starting.
func exitReason(cmd *exec.Cmd, logs *ring) error {
	if cmd.ProcessState != nil && runtime.GOOS == "windows" {
		switch uint32(cmd.ProcessState.ExitCode()) {
		case 0xC0000135, 0xC0000139: // a DLL is missing / too old
			return plainError{final: true, msg: "A Microsoft component the AI engine needs (the Visual C++ Runtime) is missing or out of date. " +
				"Run the OpenClose installer again, or install it from https://aka.ms/vc14/vc_redist.x64.exe"}
		}
	}
	return logs.lastError()
}

// ring keeps the last lines of engine output for error messages.
type ring struct {
	mu    sync.Mutex
	lines []string
	max   int
}

func newRing(n int) *ring { return &ring{max: n} }
func (r *ring) reset()    { r.mu.Lock(); r.lines = nil; r.mu.Unlock() }
func (r *ring) add(l string) {
	r.mu.Lock()
	r.lines = append(r.lines, l)
	if len(r.lines) > r.max {
		r.lines = r.lines[len(r.lines)-r.max:]
	}
	r.mu.Unlock()
}

// The engine says these when a model file uses a design it does not know yet.
var tooNew = []string{"unknown pre-tokenizer type", "unknown model architecture", "unknown tokenizer"}

func (r *ring) lastError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		for _, t := range tooNew {
			if strings.Contains(l, t) {
				return plainError{final: true, msg: "This model is newer than the AI engine in this version of OpenClose. " +
					"Update OpenClose to use it, or choose another model."}
			}
		}
	}
	for i := len(r.lines) - 1; i >= 0; i-- {
		l := r.lines[i]
		low := strings.ToLower(l)
		if strings.Contains(low, "out of memory") || strings.Contains(low, "failed to allocate") {
			return plainError{msg: "There isn't enough memory to load this model. Close other apps or choose a smaller model. " +
				"If you changed its Advanced model settings, choose Reset to Auto there."}
		}
		if strings.Contains(l, " E ") || strings.Contains(low, "error") {
			if len(l) > 200 {
				l = l[:200]
			}
			return errors.New("Engine stopped: " + strings.TrimSpace(l))
		}
	}
	return errors.New("The AI engine stopped unexpectedly.")
}
