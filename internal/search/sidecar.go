package search

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"sync"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
)

// Sidecar manages the private SearXNG instance shipped with OpenClose
// (portable Python + SearXNG in resources/searxng). It starts on demand and
// stops after a quiet period to save memory.
type Sidecar struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	exited   chan struct{}
	base     string
	lastUsed time.Time
	starting chan struct{}
	startErr error
}

func NewSidecar() *Sidecar {
	// Stop a search service left running by a crash of a previous session.
	procutil.SweepStale("search", pythonPath())
	s := &Sidecar{}
	go s.idleLoop()
	return s
}

func root() string { return filepath.Join(paths.ResourcesDir(), "searxng") }

func pythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(root(), "python", "python.exe")
	}
	return filepath.Join(root(), "python", "bin", "python3")
}

// Available reports whether the bundled search service is installed.
func (s *Sidecar) Available() bool {
	return paths.Exists(pythonPath()) && paths.Exists(filepath.Join(root(), "app", "searx", "webapp.py"))
}

// Start launches SearXNG if needed and returns its base URL.
func (s *Sidecar) Start(ctx context.Context) (string, error) {
	s.mu.Lock()
	s.lastUsed = time.Now()
	if s.cmd != nil && s.base != "" && s.starting == nil {
		b := s.base
		s.mu.Unlock()
		return b, nil
	}
	if s.starting != nil {
		ch := s.starting
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.base, s.startErr
	}
	if !s.Available() {
		s.mu.Unlock()
		return "", errors.New("search service not installed")
	}
	ch := make(chan struct{})
	s.starting = ch
	s.mu.Unlock()

	base, cmd, exited, err := launch()

	s.mu.Lock()
	s.starting = nil
	s.startErr = err
	if err == nil {
		s.cmd, s.base, s.exited = cmd, base, exited
		go func() {
			<-exited
			s.mu.Lock()
			if s.cmd == cmd {
				s.cmd, s.base = nil, ""
			}
			s.mu.Unlock()
		}()
	}
	s.mu.Unlock()
	close(ch)
	return base, err
}

func launch() (string, *exec.Cmd, chan struct{}, error) {
	port := 0
	if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
		port = l.Addr().(*net.TCPAddr).Port
		l.Close()
	}
	dir := paths.SearchDir()
	settings := filepath.Join(dir, "settings.yml")
	secret := make([]byte, 24)
	_, _ = rand.Read(secret)
	conf := fmt.Sprintf(`use_default_settings: true
general:
  instance_name: "OpenClose Search"
  enable_metrics: false
search:
  safe_search: 1
  autocomplete: ""
  formats: [html, json]
server:
  port: %d
  bind_address: "127.0.0.1"
  secret_key: "%s"
  limiter: false
  public_instance: false
  image_proxy: false
  method: "GET"
valkey:
  url: false
outgoing:
  request_timeout: 4.0
  max_request_timeout: 8.0
`, port, hex.EncodeToString(secret))
	if err := os.WriteFile(settings, []byte(conf), 0o600); err != nil {
		return "", nil, nil, err
	}
	app := filepath.Join(root(), "app")
	shim := filepath.Join(root(), "shim")
	sep := string(os.PathListSeparator)
	cmd := exec.Command(pythonPath(), "-m", "searx.webapp")
	cmd.Dir = app
	cmd.Env = append(os.Environ(),
		"SEARXNG_SETTINGS_PATH="+settings,
		"PYTHONPATH="+shim+sep+app,
		"PYTHONDONTWRITEBYTECODE=1", // pre-compiled at build time; install folder is read-only
		"PYTHONIOENCODING=utf-8",
		"PYTHONNOUSERSITE=1",
		"SEARXNG_DEBUG=0",
	)
	procutil.Prepare(cmd)
	logFile, _ := os.Create(filepath.Join(paths.LogsDir(), "search.log"))
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return "", nil, nil, err
	}
	procutil.Adopt(cmd)
	procutil.Track("search", cmd)
	go func() {
		if logFile == nil {
			io.Copy(io.Discard, out)
			return
		}
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			logFile.WriteString(sc.Text() + "\n")
		}
		logFile.Close()
	}()
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return "", nil, nil, errors.New("search service stopped while starting")
		case <-time.After(250 * time.Millisecond):
		}
		resp, err := client.Get(base + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return base, cmd, exited, nil
			}
		}
	}
	procutil.Kill(cmd)
	return "", nil, nil, errors.New("search service took too long to start")
}

func (s *Sidecar) idleLoop() {
	for range time.Tick(time.Minute) {
		s.mu.Lock()
		idle := s.cmd != nil && time.Since(s.lastUsed) > 20*time.Minute
		s.mu.Unlock()
		if idle {
			s.Stop()
		}
	}
}

func (s *Sidecar) Stop() {
	s.mu.Lock()
	cmd, exited := s.cmd, s.exited
	s.cmd, s.base = nil, ""
	s.mu.Unlock()
	if cmd != nil {
		procutil.Kill(cmd)
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
		}
		procutil.Untrack("search")
	}
}

// PythonPath is the bundled portable Python (also used to read PDFs).
func PythonPath() string { return pythonPath() }
