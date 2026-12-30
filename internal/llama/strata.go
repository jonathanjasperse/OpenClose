package llama

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/strata"
)

// strataSilence is how long Strata may say nothing before it counts as stuck.
// It reports on a download and on loading all the time.
const strataSilence = 10 * time.Minute

// startStrata starts a model with Strata. The program it runs downloads what is
// missing, starts a server, waits until the model answers, and ends. The server
// goes on, so what is kept here is the whole group of processes.
func (s *Server) startStrata(ctx context.Context, l Launch) error {
	port := freePort()
	cmd := strata.Command(strata.Start{
		ModelID: l.ModelID, ModelPath: l.ModelPath, Context: l.StrataContext, Chats: l.StrataChats, Port: port,
		Vision: l.VisionPath != "", NoDraft: l.Fixed.MTP == "off", IdleSecs: max(l.IdleMinutes, 0) * 60,
	})
	procutil.Prepare(cmd)

	s.logs.reset()
	logFile, _ := os.Create(filepath.Join(paths.LogsDir(), "strata.log"))
	var heard atomic.Int64 // when it last said something
	var loading atomic.Bool
	heard.Store(time.Now().UnixNano())
	out := &lineWriter{line: func(line string) {
		heard.Store(time.Now().UnixNano())
		s.logs.add(line)
		if logFile != nil {
			logFile.WriteString(line + "\n")
		}
		if strata.Loading(line) {
			loading.Store(true)
		}
		if words := strata.Progress(line); words != "" && words != s.State().Message {
			s.setState(State{Status: "loading", ModelID: l.ModelID, Message: words})
		}
	}}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second // the server may hold on to the output
	closeLog := func() {
		if logFile != nil {
			logFile.Close()
		}
	}
	if err := cmd.Start(); err != nil {
		closeLog()
		return errors.New("Strata could not be started.")
	}
	group := procutil.NewGroup(cmd)
	if group == nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		closeLog()
		return errors.New("Strata could not be started.")
	}
	exited, started := make(chan struct{}), make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if errors.Is(err, os.ErrProcessDone) || cmd.ProcessState != nil && cmd.ProcessState.Success() {
			err = nil // only the output was cut off
		}
		closeLog()
		started <- err
		group.Wait()
		close(exited)
	}()

	s.mu.Lock()
	s.cmd, s.kill, s.exited, s.port = cmd, group.Kill, exited, port
	s.mu.Unlock()

	for waiting := true; waiting; {
		select {
		case err := <-started:
			if err != nil {
				return s.strataFailed(l, loading.Load())
			}
			waiting = false
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			if time.Since(time.Unix(0, heard.Load())) > strataSilence {
				return s.strataFailed(l, loading.Load())
			}
		}
	}
	// It also ends well when it has no engine for this computer's card.
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if !s.answers(ctx, base) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return s.strataFailed(l, true)
	}
	strata.Tried(l.ModelID, true)
	s.readProps(base)
	s.watch(cmd, exited)
	return nil
}

// strataFailed explains why Strata didn't start a model. If the model was
// already loading, trying again is likely to end the same way, so that counts
// towards leaving Strata out. A download that failed doesn't.
func (s *Server) strataFailed(l Launch, counts bool) error {
	if counts {
		strata.Tried(l.ModelID, false)
	}
	s.logs.mu.Lock()
	why := strata.Reason(s.logs.lines)
	s.logs.mu.Unlock()
	if why == "" {
		return errors.New("Strata stopped unexpectedly.")
	}
	return errors.New("Strata stopped: " + strings.TrimSpace(clip(why, 200)))
}

func clip(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + "…"
	}
	return text
}

// answers waits a few seconds for a server that should be there.
func (s *Server) answers(ctx context.Context, base string) bool {
	for range 25 {
		if resp, err := s.http.Get(base + "/health"); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}

// lineWriter hands on what a program prints line by line. A progress line that
// rewrites itself counts as a new line each time.
type lineWriter struct {
	rest string
	line func(string)
}

func (w *lineWriter) Write(b []byte) (int, error) {
	w.rest += string(b)
	for {
		i := strings.IndexAny(w.rest, "\r\n")
		if i < 0 {
			return len(b), nil
		}
		if l := strings.TrimSpace(w.rest[:i]); l != "" {
			w.line(l)
		}
		w.rest = w.rest[i+1:]
	}
}
