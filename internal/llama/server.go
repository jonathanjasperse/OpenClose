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

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/strata"
)

// Launch describes which model to load and how. Plan makes one. A setting left
// at zero is up to the engine.
type Launch struct {
	ModelID    string
	ModelPath  string
	VisionPath string
	DraftPath  string
	Tuning
	// Engine is strata.Name, or "" for llama.cpp. StrataContext is the length
	// of a conversation there and StrataChats how many replies it writes at the
	// same time; Tuning is what llama.cpp gets if it takes over.
	Engine        string
	StrataContext int
	StrataChats   int
	Fixed         Choices // what the user chose, which fallbacks leave alone
}

type State struct {
	Status  string `json:"status"` // stopped, loading, ready, error
	ModelID string `json:"modelId"`
	Message string `json:"message,omitempty"`
	// Hint explains a failure in plain words when its cause is known.
	Hint   string `json:"hint,omitempty"`
	NCtx   int    `json:"nCtx"`
	Vision bool   `json:"vision"`
	// Next is the model that loads once the replies being written are done.
	Next string `json:"next,omitempty"`
	// Engine is what runs the model once it is ready: strata.Name, or "" for
	// llama.cpp.
	Engine string `json:"engine,omitempty"`
}

type Server struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	kill    func()
	exited  chan struct{}
	port    int
	running *Launch
	state   State
	nCtx    int
	vision  bool
	tools   bool // the model's chat format supports calling tools
	slots   int  // how many requests the engine answers at the same time
	writing int  // how many it has
	logs    *ring
	good    map[Launch]worked // what a model started with, if not as planned
	http    *http.Client

	// Whose turn it is (turns.go).
	loading *load         // what is being loaded or stopped now
	users   int           // replies being written with the loaded model
	needed  int           // replies waiting for a model
	choice  int           // counts the models the user chose
	changed chan struct{} // closed when any of these change

	OnState func(State)
}

func NewServer() *Server {
	// Stop an engine left running by a crash of a previous session.
	procutil.SweepStale("engine", BinaryPath())
	return &Server{
		logs:    newRing(80),
		good:    map[Launch]worked{},
		state:   State{Status: "stopped"},
		changed: make(chan struct{}),
		http:    &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4, DisableCompression: true}},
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
	st.Next = s.state.Next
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

// worked is how a model could be started: the fallback, and the files beside it
// that the engine couldn't use.
type worked struct {
	level             int
	noVision, noDraft bool
}

// launch replaces the loaded model. Only take calls it, one at a time.
func (s *Server) launch(ctx context.Context, l Launch) error {
	s.stopEngine()

	attempts := fallbacks(l)
	use := s.good[l]
	if use.level >= len(attempts) {
		use.level = 0
	}
	var lastErr error
	var tried Launch
	for use.level < len(attempts) {
		try := attempts[use.level]
		if use.noVision {
			try.VisionPath = ""
		}
		if use.noDraft {
			try.DraftPath, try.MTP = "", false
		}
		if lastErr != nil && try == tried {
			use.level++
			continue
		}
		tried = try
		if ctx.Err() != nil {
			s.setState(State{Status: "stopped"})
			return ctx.Err()
		}
		s.setState(State{Status: "loading", ModelID: l.ModelID})
		var err error
		if try.Engine == strata.Name {
			err = s.startStrata(ctx, try)
		} else {
			err = s.start(ctx, try)
		}
		if err == nil {
			s.good[l] = use
			s.mu.Lock()
			s.running = &l
			st := State{Status: "ready", ModelID: l.ModelID, NCtx: s.nCtx, Vision: s.vision, Engine: try.Engine}
			s.mu.Unlock()
			s.setState(st)
			return nil
		}
		lastErr = err
		s.stopEngine()
		if ctx.Err() != nil { // no longer wanted, which isn't a failure
			s.setState(State{Status: "stopped"})
			return ctx.Err()
		}
		// A file beside the model that the engine can't use is no reason to do
		// without the model, or to give up anything else for it.
		if vision, draft := s.logs.spoiled(); try.Engine != strata.Name && (vision && try.VisionPath != "" || draft && try.DraftPath != "") {
			use.noVision, use.noDraft = use.noVision || vision, use.noDraft || draft
			continue
		}
		var known plainError
		if errors.As(err, &known) && known.final {
			break // retrying in a safer way cannot help
		}
		use.level++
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
// quietly fall back. Only what Auto chose is given up, never a setting the user
// fixed. Strata makes its own way down, so llama.cpp follows it as it would
// have started without Strata.
func fallbacks(l Launch) []Launch {
	if l.Engine == strata.Name {
		if l.Fixed.Engine == strata.Name {
			return []Launch{l}
		}
		other := l
		other.Engine, other.StrataContext, other.StrataChats = "", 0, 0
		return append([]Launch{l}, fallbacks(other)...)
	}
	out := []Launch{l}
	add := func(m func(*Launch)) {
		c := out[len(out)-1]
		m(&c)
		if c != out[len(out)-1] {
			out = append(out, c)
		}
	}
	add(func(c *Launch) { c.MTP, c.DraftPath = false, "" })
	add(func(c *Launch) {
		if c.Fixed.GPU == "" {
			c.GPU = false
		}
	})
	add(func(c *Launch) { // some models can't compress their conversation memory
		if c.Fixed.KeyBits == 0 {
			c.KeyBits = 16
		}
		if c.Fixed.ValueBits == 0 {
			c.ValueBits = 16
		}
		if c.Fixed.Context == 0 { // which takes twice the memory
			c.Context = min(c.Context, 32768)
		}
	})
	add(func(c *Launch) {
		c.VisionPath = ""
		if c.Fixed.Context == 0 {
			c.Context = min(c.Context, 8192)
		}
	})
	return out
}

// cacheArgs sets the precision of the conversation memory's keys and values.
func cacheArgs(l Launch) ([]string, error) {
	kinds := map[int]string{4: "q4_0", 8: "q8_0", 16: "f16", 32: "f32"}
	var args []string
	for _, half := range []struct {
		flag string
		bits int
	}{{"-ctk", l.KeyBits}, {"-ctv", l.ValueBits}} {
		if half.bits == 0 {
			continue
		}
		kind := kinds[half.bits]
		if kind == "" {
			return nil, errors.New("Choose a supported cache size or use Auto.")
		}
		args = append(args, half.flag, kind)
	}
	return args, nil
}

// engineArgs is the command line that starts a model.
func engineArgs(l Launch, port int) ([]string, error) {
	args := []string{
		"-m", l.ModelPath,
		"--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"-c", strconv.Itoa(l.Context),
		"-np", "2", "-kvu", // one slot for the chat, one for quick helper tasks
		"--no-webui",
		"--jinja",
		"--reasoning-format", "deepseek",
		"-fa", "auto",
		"--timeout", "3600",
	}
	cache, err := cacheArgs(l)
	if err != nil {
		return nil, err
	}
	args = append(args, cache...)
	add := func(flag string, n int) {
		if n > 0 {
			args = append(args, flag, strconv.Itoa(n))
		}
	}
	add("-t", l.Threads)
	add("-tb", l.BatchThreads)
	add("-ub", l.Batch)
	if l.Batch > 2048 { // what the engine takes in at once, unless told to take more
		add("-b", l.Batch)
	}
	if l.CacheMB != 0 {
		args = append(args, "--cache-ram", strconv.Itoa(max(l.CacheMB, 0)))
	}
	add("--ctx-checkpoints", l.Checkpoints)
	add("--sleep-idle-seconds", l.IdleMinutes*60) // free memory when the app sits idle
	if l.VisionPath != "" && paths.Exists(l.VisionPath) {
		args = append(args, "--mmproj", l.VisionPath)
	} else {
		args = append(args, "--no-mmproj")
	}
	args = append(args, draftArgs(l)...)
	if !l.GPU {
		args = append(args, "-dev", "none")
	}
	return args, nil
}

// draftArgs lets the model write several words at a time. What guesses them is
// a file beside it, either its MTP layer or a DFlash draft, or an MTP layer in
// the model's own file.
func draftArgs(l Launch) []string {
	switch {
	case l.DraftPath != "" && paths.Exists(l.DraftPath):
		if strings.HasPrefix(strings.ToLower(filepath.Base(l.DraftPath)), "dflash") {
			// The engine sees for itself which kind of DFlash it is. Guessing 7
			// words at a time suits the coding these models are for: see Tune.
			return []string{"--spec-type", "draft-dflash", "--spec-draft-n-max", "7", "--spec-draft-model", l.DraftPath}
		}
		return []string{"--spec-type", "draft-mtp", "--spec-draft-model", l.DraftPath}
	case l.MTP && l.DraftPath == "":
		return []string{"--spec-type", "draft-mtp"}
	}
	return nil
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
	args, err := engineArgs(l, port)
	if err != nil {
		return err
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
	exited, said := make(chan struct{}), make(chan struct{})
	s.logs.reset()
	go func() {
		defer close(said)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			s.logs.add(line)
			if logFile != nil {
				logFile.WriteString(line + "\n")
			}
		}
		_, _ = io.Copy(io.Discard, stdout) // after a line too long to read
		if logFile != nil {
			logFile.Close()
		}
	}()
	go func() {
		<-said // its last words say why it stopped, and Wait would cut them off
		_ = cmd.Wait()
		close(exited)
	}()

	s.mu.Lock()
	s.cmd = cmd
	s.kill = func() { procutil.Kill(cmd) }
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
	s.watch(cmd, exited)
	return nil
}

// watch forgets the engine if it ever exits on its own, so the next message
// restarts it transparently.
func (s *Server) watch(cmd *exec.Cmd, exited chan struct{}) {
	go func() {
		<-exited
		s.mu.Lock()
		crashed := s.cmd == cmd
		if crashed {
			s.cmd = nil
			s.running = nil
			s.state = State{Status: "stopped", Next: s.state.Next}
			s.wakeLocked()
		}
		st, cb := s.state, s.OnState
		s.mu.Unlock()
		if crashed && cb != nil {
			cb(st)
		}
	}()
}

func (s *Server) readProps(base string) {
	resp, err := s.http.Get(base + "/props")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var p struct {
		Slots   int `json:"total_slots"`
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
		s.slots = p.Slots
		s.mu.Unlock()
	}
}

func (s *Server) stopEngine() {
	s.mu.Lock()
	cmd, kill, exited := s.cmd, s.kill, s.exited
	s.cmd = nil
	s.running = nil
	s.nCtx = 0
	s.tools = false
	s.vision = false
	s.slots = 0
	s.mu.Unlock()
	if cmd == nil {
		return
	}
	kill()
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

// And these when the file itself is at fault.
var damaged = []string{"corrupted or incomplete", "gguf_init_from_reader: failed to read", "gguf_init_from_reader: invalid"}

// spoiled tells which files beside the model the engine couldn't use, though
// there was memory for them: its picture reader, and its MTP or draft file.
func (r *ring) spoiled() (vision, draft bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if noMemory(l) {
			return false, false
		}
		vision = vision || strings.Contains(l, "failed to load multimodal model")
		draft = draft || strings.Contains(l, "failed to load draft model")
	}
	return vision, draft
}

func noMemory(line string) bool {
	low := strings.ToLower(line)
	return strings.Contains(low, "out of memory") || strings.Contains(low, "failed to allocate")
}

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
	for _, l := range r.lines {
		for _, t := range damaged {
			if strings.Contains(l, t) {
				return plainError{final: true, msg: "This model's file is damaged or only partly there. Remove the model, then download or add it again."}
			}
		}
		if strings.Contains(l, "failed to open GGUF file") {
			return plainError{final: true, msg: "This model's file can't be opened. It may have been moved, renamed or deleted, or its drive isn't connected."}
		}
	}
	for i := len(r.lines) - 1; i >= 0; i-- {
		l := r.lines[i]
		low := strings.ToLower(l)
		if noMemory(l) {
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
