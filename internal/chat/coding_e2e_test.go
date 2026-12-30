//go:build e2e

package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// Use a separate data directory even when testing a model installed by the app.
func TestE2ECoding(t *testing.T) {
	model := os.Getenv("OPENCLOSE_TEST_MODEL")
	if model == "" {
		t.Skip("set OPENCLOSE_TEST_MODEL to a local tool-capable model")
	}
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	llm := llama.NewServer()
	t.Cleanup(llm.Stop)
	svc := New(store.Open(), llm, nil)
	svc.EnsureModel = func(ctx context.Context, id string, waiting func()) (string, func(), error) {
		done, err := llm.Use(ctx, llama.Launch{ModelID: "test", ModelPath: model,
			Tuning: llama.Tuning{Context: 8192, KeyBits: 16, ValueBits: 16, GPU: true}, Fixed: llama.Choices{Context: 8192}}, waiting)
		return "test", done, err
	}
	events := make(chan Event, 10000)
	svc.Emit = func(e Event) { events <- e }
	project := t.TempDir()
	f, err := coding.Link(project)
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.Send(SendRequest{Coding: true, Folders: []string{f.ID}, Permission: "yolo", Effort: "low", Text: "Use write_file to create 1/sample.json containing exactly {} and then verify it using check_file. Give a one sentence report."})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := waitDone(t, events, r.ChatID)
	t.Log(m.Error, m.Content, m.Actions)
	data, err := os.ReadFile(filepath.Join(project, "sample.json"))
	if m.Error != "" || err != nil || strings.TrimSpace(string(data)) != "{}" || len(m.Actions) < 2 {
		t.Fatal("project creation failed", err)
	}
	// The reply's changes are in the history under its ID, and undoing them
	// empties the folder again.
	if h := coding.History(); len(h) != 1 || h[0].ID != m.ID {
		t.Fatalf("%+v", h)
	}
	if out, err := coding.Undo(m.ID, false, false); err != nil || !out.Done {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(filepath.Join(project, "sample.json")); !os.IsNotExist(err) {
		t.Fatal("undo left the file", err)
	}
	if out, err := coding.Undo(m.ID, true, false); err != nil || !out.Done {
		t.Fatal(out, err)
	}
	// Exercise compaction with an oversized earlier exchange and tool output.
	saved, err := svc.Store.GetChat(r.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	saved.Messages[1].Content += strings.Repeat(" extra code", 5000)
	if err := svc.Store.SaveChat(saved); err != nil {
		t.Fatal(err)
	}
	next, err := svc.Send(SendRequest{ChatID: r.ChatID, Coding: true, Folders: []string{f.ID}, Permission: "read", Effort: "off", Text: "Check sample.json using check_file and briefly report if it is valid."})
	if err != nil {
		t.Fatal(err)
	}
	reply, kinds := waitDone(t, events, next.ChatID)
	saved, err = svc.Store.GetChat(next.ChatID)
	if err != nil || reply.Error != "" || saved.Compactions == 0 || !saved.Messages[0].Compacted || saved.Messages[2].Compacted || saved.Summary == "" {
		t.Fatalf("history not compacted: %v %s %v", err, reply.Error, kinds)
	}
	t.Log("after compaction", saved.LastTokens, saved.LastLimit, reply.Content, reply.Actions)
}
