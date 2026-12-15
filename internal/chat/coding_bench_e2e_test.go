//go:build e2e

package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

// TestE2ECodingBenchPDF times one whole job, from the moment the request is
// sent until the reply is finished: building a web page that trims pages from
// PDF files, in an empty folder, in YOLO mode. Thinking is left on Auto unless
// OPENCLOSE_BENCH_EFFORT names a level (off, low, medium or high), as the
// Thinking menu would. Every step is logged with the time it finished. The
// folder and the engine's log are copied to OPENCLOSE_BENCH_OUT, to look at
// the result afterwards.
//
// To time a follow-up instead, such as a bug report, OPENCLOSE_BENCH_FROM
// names a folder to start the project from and OPENCLOSE_BENCH_TEXT the
// message to send, in a new chat.
func TestE2ECodingBenchPDF(t *testing.T) {
	out := os.Getenv("OPENCLOSE_BENCH_OUT")
	if out == "" {
		t.Skip("set OPENCLOSE_BENCH_OUT to a folder to keep the result in")
	}
	base := runnableDir(t)
	data := filepath.Join(base, "data")
	t.Setenv("OPENCLOSE_DATA_DIR", data)
	svc, events := codingService(t)
	dir := filepath.Join(base, "project")
	if from := os.Getenv("OPENCLOSE_BENCH_FROM"); from != "" {
		if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := os.Getenv("OPENCLOSE_BENCH_TEXT")
	if text == "" {
		text = "Make an HTML site that can trim pages from PDFs."
	}
	// Runs before the folder is removed.
	t.Cleanup(func() {
		_ = os.CopyFS(filepath.Join(out, "project"), os.DirFS(dir))
		if b, err := os.ReadFile(filepath.Join(data, "logs", "engine.log")); err == nil {
			_ = os.WriteFile(filepath.Join(out, "engine.log"), b, 0o644)
		}
	})
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	r, err := svc.Send(SendRequest{Coding: true, Folders: []string{f.ID}, Permission: "yolo",
		Effort: os.Getenv("OPENCLOSE_BENCH_EFFORT"), Text: text})
	if err != nil {
		t.Fatal(err)
	}
	m := waitTimed(t, events, r.ChatID, start, 4*time.Hour)
	took := time.Since(start)
	t.Logf("=== Finished in %s after %d steps.\nReply: %s", took.Round(time.Second), len(m.Actions), m.Content)
	if m.Error != "" {
		t.Error(m.Error)
	}
	_ = os.MkdirAll(out, 0o755)
	_ = os.WriteFile(filepath.Join(out, "reply.md"), []byte(m.Content), 0o644)
}

// waitTimed waits for a reply, logging each step with the time since start.
func waitTimed(t *testing.T, events chan Event, chatID string, start time.Time, limit time.Duration) store.Message {
	deadline := time.After(limit)
	stamp := func() string {
		d := time.Since(start).Round(time.Second)
		return d.String()
	}
	for {
		select {
		case e := <-events:
			if e.ChatID != chatID {
				continue
			}
			switch e.Type {
			case "action":
				result := strings.ReplaceAll(coding.Clip(e.Action.Result, 300), "\n", " ⏎ ")
				t.Logf("[%s] %s\n      → %s", stamp(), e.Action.Label, result)
			case "compacted":
				t.Logf("[%s] (condensed: %s)", stamp(), e.Text)
			case "done":
				return *e.Message
			}
		case <-deadline:
			t.Fatal("timed out waiting for a reply")
		}
	}
}
