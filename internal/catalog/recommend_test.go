package catalog

import (
	"testing"

	"openclose/internal/hardware"
)

const gb = uint64(1 << 30)

var profiles = []struct {
	name string
	hw   hardware.Info
}{
	{"laptop, 8 GB, no graphics card", hardware.Info{RAM: 8 * gb, MemBandwidth: 40}},
	{"desktop, 16 GB, no graphics card", hardware.Info{RAM: 16 * gb, MemBandwidth: 55}},
	{"desktop, 32 GB DDR5, no graphics card", hardware.Info{RAM: 32 * gb, MemBandwidth: 80}},
	{"16 GB + RTX 3060 8 GB", hardware.Info{RAM: 16 * gb, MemBandwidth: 50,
		GPUs: []hardware.GPU{{Name: "NVIDIA GeForce RTX 3060", Vendor: "NVIDIA", VRAM: 8 * gb, Discrete: true}}}},
	{"32 GB + RTX 4070 12 GB", hardware.Info{RAM: 32 * gb, MemBandwidth: 60,
		GPUs: []hardware.GPU{{Name: "NVIDIA GeForce RTX 4070", Vendor: "NVIDIA", VRAM: 12 * gb, Discrete: true}}}},
	{"64 GB + RTX 4090 24 GB", hardware.Info{RAM: 64 * gb, MemBandwidth: 80,
		GPUs: []hardware.GPU{{Name: "NVIDIA GeForce RTX 4090", Vendor: "NVIDIA", VRAM: 24 * gb, Discrete: true}}}},
	{"MacBook Air, 16 GB", hardware.Info{RAM: 16 * gb, MemBandwidth: 100, UnifiedMemory: true}},
	{"MacBook Pro, 64 GB", hardware.Info{RAM: 64 * gb, MemBandwidth: 400, UnifiedMemory: true}},
}

// The pick sits one tier below the most capable model that runs
// comfortably, so replies (and reading web pages and files) stay quick —
// but never on a model that would be slower than that one.
func TestRecommendOneTierBelowSafest(t *testing.T) {
	for _, p := range profiles {
		safest := 0
		for i, m := range All {
			if safeChoice(m, Evaluate(m, p.hw), p.hw) {
				safest = i
			}
		}
		top := Evaluate(All[safest], p.hw)
		want := safest
		if safest > 0 && Evaluate(All[safest-1], p.hw).Speed > top.Speed {
			want = safest - 1
		}

		rec := Recommend(p.hw)
		var got *Fit
		names := ""
		for i, o := range rec.Options {
			names += " " + o.Model.ID
			if o.Recommended {
				got = &rec.Options[i]
			}
		}
		if got == nil {
			t.Fatalf("%s: no recommended option among%s", p.name, names)
		}
		t.Logf("%-38s pick %-16s %5.0f/s (was %s %.0f/s) options:%s", p.name, got.Model.ID, got.Speed, All[safest].ID, top.Speed, names)
		if len(rec.Options) != 3 {
			t.Errorf("%s: want 3 options, got %d", p.name, len(rec.Options))
		}
		if got.Model.ID != All[want].ID {
			t.Errorf("%s: recommended %q, want %q", p.name, got.Model.ID, All[want].ID)
		}
		if got.Speed < top.Speed {
			t.Errorf("%s: the pick is slower than the model it replaced", p.name)
		}
	}
}

func TestRecommendThisComputer(t *testing.T) {
	hw := hardware.Detect()
	for _, o := range Recommend(hw).Options {
		mark := ""
		if o.Recommended {
			mark = "  <- pick"
		}
		t.Logf("%-16s %-10s %5.1f tokens/s%s", o.Model.ID, o.SpeedLabel, o.Speed, mark)
	}
	t.Logf("hardware: %s", hw.Summary)
}
