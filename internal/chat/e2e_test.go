//go:build e2e

// End-to-end smoke test against a real model. It is skipped by default; run:
//
//	$env:OPENCLOSE_DATA_DIR = "<folder with models\<id>\*.gguf>"
//	go test -tags e2e -run E2E -v -timeout 30m ./internal/chat/
package chat

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"openclose/internal/catalog"
	"openclose/internal/hardware"
	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/search"
	"openclose/internal/store"
)

func e2eService(t *testing.T) (*Service, chan Event) {
	if os.Getenv("OPENCLOSE_DATA_DIR") == "" {
		t.Skip("set OPENCLOSE_DATA_DIR to a folder with a downloaded model")
	}
	st := store.Open()
	llm := llama.NewServer()
	se := search.New()
	svc := New(st, llm, se)
	svc.EnsureModel = func(ctx context.Context, id string) (string, error) {
		for _, m := range catalog.All {
			if !m.Installed() {
				continue
			}
			t := llama.Tune(hardware.Detect(), m.TotalSize(), m.ActiveSize())
			l := llama.Launch{ModelID: m.ID, ModelPath: m.LocalPath("model"), CtxSize: t.CtxSize, UseGPU: t.UseGPU,
				KVQuant: t.KVQuant, Threads: t.Threads, BatchThreads: t.BatchThreads}
			if p := m.LocalPath("vision"); paths.Exists(p) {
				l.VisionPath = p
			}
			if p := m.LocalPath("draft"); paths.Exists(p) {
				l.DraftPath = p
			}
			return m.ID, llm.Ensure(ctx, l)
		}
		t.Fatal("no model installed in OPENCLOSE_DATA_DIR")
		return "", nil
	}
	events := make(chan Event, 10000)
	svc.Emit = func(e Event) { events <- e }
	t.Cleanup(func() { llm.Stop(); se.Close() })
	return svc, events
}

// waitDone collects events for one reply and returns the final message.
func waitDone(t *testing.T, events chan Event, chatID string) (store.Message, []string) {
	var kinds []string
	deadline := time.After(15 * time.Minute)
	for {
		select {
		case e := <-events:
			if e.ChatID != chatID {
				continue
			}
			if len(kinds) == 0 || kinds[len(kinds)-1] != e.Type {
				kinds = append(kinds, e.Type)
			}
			if e.Type == "status" && e.Text != "" {
				t.Logf("  status: %s", e.Text)
			}
			if e.Type == "done" {
				return *e.Message, kinds
			}
		case <-deadline:
			t.Fatal("timed out waiting for a reply")
		}
	}
}

func TestE2E(t *testing.T) {
	svc, events := e2eService(t)

	// 1. Plain question (streams, possibly with thinking).
	start := time.Now()
	r, err := svc.Send(SendRequest{Text: "In two sentences, why do leaves change colour in autumn?"})
	if err != nil {
		t.Fatal(err)
	}
	m, kinds := waitDone(t, events, r.ChatID)
	t.Logf("plain: %.1fs, %d words/s, thinking %d chars, events %v\n%s", time.Since(start).Seconds(),
		int(m.Stats.TokensPerSec), len(m.Thinking), kinds, m.Content)
	if m.Error != "" || strings.TrimSpace(m.Content) == "" {
		t.Fatalf("no answer: %q", m.Error)
	}

	// 2. Web search with citations.
	start = time.Now()
	r2, err := svc.Send(SendRequest{Text: "What is the latest release of llama.cpp on GitHub?", WebSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	m2, kinds2 := waitDone(t, events, r2.ChatID)
	t.Logf("web: %.1fs, %d sources, events %v\n%s", time.Since(start).Seconds(), len(m2.Sources), kinds2, m2.Content)
	if len(m2.Sources) == 0 {
		t.Errorf("no web sources")
	} else if !strings.Contains(m2.Content, "[1]") && !strings.Contains(m2.Content, "[2]") && !strings.Contains(m2.Content, "[3]") {
		t.Errorf("answer has no citations")
	}

	// 3. Create a spreadsheet, then edit it in a follow-up.
	start = time.Now()
	r3, err := svc.Send(SendRequest{Text: "Make a spreadsheet of a weekly grocery budget: 5 items with price and quantity, a cost column using formulas, and a total row.", SheetMode: true})
	if err != nil {
		t.Fatal(err)
	}
	m3, _ := waitDone(t, events, r3.ChatID)
	t.Logf("sheet: %.1fs, files %d, notice %q\n%s", time.Since(start).Seconds(), len(m3.Files), m3.Notice, m3.Content)
	if len(m3.Files) == 0 {
		t.Fatalf("no workbook created")
	}
	r4, err := svc.Send(SendRequest{ChatID: r3.ChatID, Text: "Add a row for coffee at $12.50, quantity 1, and keep the total correct."})
	if err != nil {
		t.Fatal(err)
	}
	m4, _ := waitDone(t, events, r4.ChatID)
	t.Logf("sheet edit: files %d, notice %q\n%s", len(m4.Files), m4.Notice, m4.Content)
	if len(m4.Files) == 0 {
		t.Errorf("edit produced no workbook")
	} else {
		t.Logf("edited workbook: %s", m4.Files[0].Path)
	}
}
