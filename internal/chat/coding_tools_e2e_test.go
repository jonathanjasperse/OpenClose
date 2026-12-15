//go:build e2e

package chat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openclose/internal/catalog"
	"openclose/internal/coding"
	"openclose/internal/hardware"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// TestE2ECodingTools gives a real model three everyday jobs on a scratch web
// project and checks the results: a style fix in a long stylesheet, a new
// file used by another, and a rename. Each step it takes is logged, to see
// how it works. codingService says which model it uses.
func TestE2ECodingTools(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	svc, events := codingService(t)

	dir := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var css strings.Builder
	css.WriteString("/* Layout */\n:root { --bg: #0a0a0a; --text: #f2f2f2; }\nbody { margin: 0; background: var(--bg); color: var(--text); }\n\n")
	// About as long as OpenClose's own stylesheet, so reading it all costs.
	for i := range 210 {
		fmt.Fprintf(&css, ".card-%d {\n  padding: %dpx;\n  border-radius: 8px;\n}\n", i, 4+i%5)
	}
	css.WriteString("\n/* Code log */\n.code-log {\n  border: 1px solid #262626;\n  border-radius: 10px;\n}\n.code-log summary { cursor: pointer; }\n.code-log pre, .review pre {\n  background: #191919;\n  padding: 8px;\n}\n")
	for i := range 120 {
		fmt.Fprintf(&css, ".row-%d { gap: %dpx; }\n", i, i)
	}
	write("src/app.css", css.String())
	write("src/App.tsx", "import \"./app.css\";\n\nexport interface Item {\n  name: string;\n  size: number;\n}\n\nexport function App({ items }: { items: Item[] }) {\n  return <ul>\n    {items.map((item) => <li key={item.name}>{item.name}</li>)}\n  </ul>;\n}\n")
	write("README.md", "# Demo\n\nA small React page. Styles are in src/app.css.\n")
	original := snapshotDir(t, dir)
	cssLines := strings.Count(css.String(), "\n")

	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	chatID := ""
	ask := func(text string) store.Message {
		t.Helper()
		start := time.Now()
		r, err := svc.Send(SendRequest{ChatID: chatID, Coding: true, Folders: []string{f.ID}, Permission: "yolo", Effort: "low", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		chatID = r.ChatID
		m := waitLogged(t, events, chatID, 40*time.Minute)
		t.Logf("=== %d steps in %s. Reply: %s", len(m.Actions), time.Since(start).Round(time.Second), m.Content)
		if m.Error != "" {
			t.Fatal(m.Error)
		}
		return m
	}
	used := func(m store.Message, tool, about string) bool {
		for _, a := range m.Actions {
			if strings.HasPrefix(a.Label, tool) && strings.Contains(a.Label, about) {
				return true
			}
		}
		return false
	}

	// 1. A one-line style fix deep in a long stylesheet.
	m := ask("The boxes inside the code log look lighter than the rest of the page. Make the pre boxes in the code log pure black, then check the file.")
	got, _ := os.ReadFile(filepath.Join(dir, "src", "app.css"))
	block := string(got)[strings.Index(string(got), ".code-log pre"):]
	block = block[:strings.Index(block, "}")]
	if !strings.Contains(block, "#000") && !strings.Contains(block, "black") {
		t.Errorf("the code log boxes aren't black:\n%s", block)
	}
	if n := strings.Count(string(got), "\n"); n < cssLines-2 || n > cssLines+4 {
		t.Errorf("the stylesheet went from %d to %d lines", cssLines, n)
	}
	if !used(m, "check_file", "app.css") {
		t.Error("it didn't check the stylesheet")
	}

	// 2. A new file, used by another.
	m = ask("Add src/format.ts exporting formatBytes(n: number): string, which shows bytes, KB or MB with one decimal. Use it in src/App.tsx to show each item's size after its name. Check both files.")
	format, err := os.ReadFile(filepath.Join(dir, "src", "format.ts"))
	app, _ := os.ReadFile(filepath.Join(dir, "src", "App.tsx"))
	if err != nil || !strings.Contains(string(format), "formatBytes") || !strings.Contains(string(app), "formatBytes(") || !strings.Contains(string(app), "format") {
		t.Errorf("formatBytes isn't made or used:\n%s\n%s", format, app)
	}
	for _, name := range []string{"format.ts", "App.tsx"} {
		if !used(m, "check_file", name) {
			t.Errorf("it didn't check %s", name)
		}
	}

	// 3. A rename that needs the import fixed.
	ask("Rename src/format.ts to src/utils/bytes.ts and fix the import in App.tsx.")
	app, _ = os.ReadFile(filepath.Join(dir, "src", "App.tsx"))
	if _, err := os.Stat(filepath.Join(dir, "src", "utils", "bytes.ts")); err != nil || !strings.Contains(string(app), "utils/bytes") {
		t.Errorf("not renamed, or the import not fixed:\n%s", app)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "format.ts")); err == nil {
		t.Error("the old file is still there")
	}

	// Undoing every reply puts the folder back as it was.
	for _, e := range coding.History() {
		if out, err := coding.Undo(e.ID, false, true); err != nil || !out.Done || len(out.Kept) > 0 {
			t.Fatal(out, err)
		}
	}
	if now := snapshotDir(t, dir); now != original {
		t.Errorf("undo left the folder changed:\n%s\nwas\n%s", now, original)
	}
}

// codingService starts the model for a coding test. OPENCLOSE_TEST_MODEL is
// the model (the first file of a split one), OPENCLOSE_TEST_DRAFT an optional
// draft model, OPENCLOSE_TEST_VISION its optional picture reader and
// OPENCLOSE_TEST_CTX the conversation length (32768 when not set). Set the
// data folder first.
func codingService(t *testing.T) (*Service, chan Event) {
	t.Helper()
	model := os.Getenv("OPENCLOSE_TEST_MODEL")
	if model == "" {
		t.Skip("set OPENCLOSE_TEST_MODEL to a local tool-capable model")
	}
	ctxSize := 32768
	if n, err := strconv.Atoi(os.Getenv("OPENCLOSE_TEST_CTX")); err == nil && n > 0 {
		ctxSize = n
	}
	var size int64
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(model), "*.gguf"))
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil && !strings.Contains(filepath.Base(m), "mmproj") && !strings.Contains(filepath.Base(m), "mtp") {
			size += info.Size()
		}
	}
	// A built-in model is tuned as the app tunes it; any other file is
	// taken to read all of itself for each word, as the app assumes.
	active := size
	for _, m := range catalog.All {
		if f := m.File("model"); f != nil && strings.EqualFold(filepath.Base(f.Path), filepath.Base(model)) {
			active = m.ActiveSize()
		}
	}
	tune := llama.Tune(hardware.Detect(), size, active)
	launch := llama.Launch{ModelID: "test", ModelPath: model, DraftPath: os.Getenv("OPENCLOSE_TEST_DRAFT"), VisionPath: os.Getenv("OPENCLOSE_TEST_VISION"),
		CtxSize: ctxSize, FixedContext: true, UseGPU: tune.UseGPU, KVQuant: tune.KVQuant, Threads: tune.Threads, BatchThreads: tune.BatchThreads}
	llm := llama.NewServer()
	t.Cleanup(llm.Stop)
	svc := New(store.Open(), llm, nil)
	svc.EnsureModel = func(ctx context.Context, id string) (string, error) { return "test", llm.Ensure(ctx, launch) }
	events := make(chan Event, 100000)
	svc.Emit = func(e Event) { events <- e }
	return svc, events
}

// waitLogged waits for a reply, logging each step as the model takes it.
func waitLogged(t *testing.T, events chan Event, chatID string, limit time.Duration) store.Message {
	deadline := time.After(limit)
	for {
		select {
		case e := <-events:
			if e.ChatID != chatID {
				continue
			}
			switch e.Type {
			case "action":
				result := strings.ReplaceAll(coding.Clip(e.Action.Result, 300), "\n", " ⏎ ")
				t.Logf("  %s\n      → %s", e.Action.Label, result)
			case "compacted":
				t.Logf("  (condensed: %s)", e.Text)
			case "done":
				return *e.Message
			}
		case <-deadline:
			t.Fatal("timed out waiting for a reply")
		}
	}
}

// snapshotDir lists every file in a folder with its content.
func snapshotDir(t *testing.T, dir string) string {
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			b.WriteString(filepath.ToSlash(rel) + "/\n")
			return nil
		}
		data, err := os.ReadFile(p)
		b.WriteString(filepath.ToSlash(rel) + "\n" + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
