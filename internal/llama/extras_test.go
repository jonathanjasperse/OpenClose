package llama

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A picture reader or draft that the engine can't use is left out. The model
// starts all the same, with everything else as it was planned.
func TestStartsWithoutAFileItCannotUse(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	right, wrong := file("mmproj-right.gguf"), file("mmproj-wrong.gguf")
	mtp, badMTP := file("mtp-right.gguf"), file("mtp-wrong.gguf")
	for _, c := range []struct {
		name, vision, draft string
		without             worked
	}{
		{"both fine", right, mtp, worked{}},
		{"wrong pictures", wrong, mtp, worked{noVision: true}},
		{"wrong draft", right, badMTP, worked{noDraft: true}},
		{"both wrong", wrong, badMTP, worked{noVision: true, noDraft: true}},
	} {
		s, _ := engine(t)
		l := model(c.name)
		l.VisionPath, l.DraftPath, l.MTP = c.vision, c.draft, true
		for range 2 { // the second time it knows
			if err := s.Prepare(context.Background(), l); err != nil {
				t.Fatal(c.name, err)
			}
			if got := s.good[l]; got != c.without {
				t.Errorf("%s: started with %+v, want %+v", c.name, got, c.without)
			}
			s.Stop()
		}
	}
}

// Memory that runs out while a file loads says nothing about the file.
func TestNoMemoryIsNotTheFilesFault(t *testing.T) {
	if vision, _ := logOf("E alloc: failed to allocate Vulkan0 buffer", "E srv load_model: failed to load multimodal model, 'x'").spoiled(); vision {
		t.Error("blamed the picture reader")
	}
	if vision, draft := logOf("E srv load_model: failed to load multimodal model, 'x'").spoiled(); !vision || draft {
		t.Error("missed the picture reader")
	}
}

// The interface hears that an engine ended by itself, and doesn't go on
// showing the model as ready.
func TestAnEngineThatEndsIsReported(t *testing.T) {
	s, seen := engine(t)
	if err := s.Prepare(context.Background(), model("a")); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	kill := s.kill
	s.mu.Unlock()
	kill()
	eventually(t, "the interface hears of it", func() bool {
		all := seen()
		return strings.EqualFold(all[len(all)-1].Status, "stopped")
	})
	time.Sleep(50 * time.Millisecond)
	if s.Running() != "" {
		t.Error("still counted as running")
	}
}
