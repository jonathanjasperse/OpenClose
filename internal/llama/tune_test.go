package llama

import (
	"strings"
	"testing"

	"openclose/internal/hardware"
)

func TestTune(t *testing.T) {
	gb := uint64(1 << 30)
	cases := []struct {
		name string
		hw   hardware.Info
		size int64
		read int64 // bytes read for each word
		want Tuning
	}{
		{"this PC: 12c/24t, 64 GB, 2 GB card, 9B model",
			hardware.Info{Cores: 12, Threads: 24, RAM: 64 * gb, GPUs: []hardware.GPU{{Name: "GTX 960", VRAM: 2 * gb, Discrete: true}}}, 6_600_000_000, 6_600_000_000,
			Tuning{CtxSize: 32768, UseGPU: false, KVQuant: false, Threads: 6, BatchThreads: 24}},
		{"this PC, 35B mixture of experts: reads little per word",
			hardware.Info{Cores: 12, Threads: 24, RAM: 64 * gb}, 22_000_000_000, 2_400_000_000,
			Tuning{CtxSize: 32768, UseGPU: false, KVQuant: false, Threads: 6, BatchThreads: 24}},
		{"this PC, dense 27B at Q3 with its MTP and picture files: every core writes",
			hardware.Info{Cores: 12, Threads: 24, RAM: 64 * gb}, 15_150_000_000, 13_150_000_000,
			Tuning{CtxSize: 32768, UseGPU: false, KVQuant: false, Threads: 12, BatchThreads: 24}},
		{"laptop: 4c/8t, 16 GB, 4B model",
			hardware.Info{Cores: 4, Threads: 8, RAM: 16 * gb}, 3_800_000_000, 3_800_000_000,
			Tuning{CtxSize: 16384, UseGPU: false, KVQuant: true, Threads: 4, BatchThreads: 8}},
		{"gaming PC: 8c/16t, 32 GB, 12 GB card",
			hardware.Info{Cores: 8, Threads: 16, RAM: 32 * gb, GPUs: []hardware.GPU{{Name: "RTX 3060", VRAM: 12 * gb, Discrete: true}}}, 7_400_000_000, 7_400_000_000,
			Tuning{CtxSize: 32768, UseGPU: true, KVQuant: true, Threads: 4, BatchThreads: 16}},
		{"Mac M2 16 GB: 8 cores",
			hardware.Info{Cores: 8, Threads: 8, RAM: 16 * gb, UnifiedMemory: true}, 6_600_000_000, 6_600_000_000,
			Tuning{CtxSize: 16384, UseGPU: true, KVQuant: true, Threads: 4, BatchThreads: 8}},
	}
	for _, c := range cases {
		if got := Tune(c.hw, c.size, c.read); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestExplicitOptionsSurviveFallbacks(t *testing.T) {
	seen := map[string]bool{}
	for _, bits := range [][2]int{{0, 0}, {4, 4}, {8, 8}, {16, 16}, {32, 32}, {8, 4}, {4, 8}, {16, 0}} {
		l := Launch{ModelID: "test", CtxSize: 65536, FixedContext: true, KeyBits: bits[0], ValueBits: bits[1], DraftPath: "draft", VisionPath: "vision", UseGPU: true}
		if seen[l.key()] {
			t.Fatal("cache change would reuse the server")
		}
		seen[l.key()] = true
		for _, a := range fallbacks(l) {
			if a.CtxSize != 65536 || a.KeyBits != bits[0] || a.ValueBits != bits[1] {
				t.Fatal("overrode explicit settings", a)
			}
		}
	}
}

func TestCacheArgsSetKeysAndValuesSeparately(t *testing.T) {
	cases := []struct {
		l    Launch
		want string
	}{
		{Launch{}, ""},
		{Launch{KVQuant: true}, "-ctk q8_0 -ctv q8_0"},
		{Launch{KeyBits: 8, ValueBits: 4}, "-ctk q8_0 -ctv q4_0"},
		{Launch{KeyBits: 16, ValueBits: 32, KVQuant: true}, "-ctk f16 -ctv f32"},
		// A half left on Auto follows the automatic choice.
		{Launch{KeyBits: 4}, "-ctk q4_0"},
		{Launch{ValueBits: 4, KVQuant: true}, "-ctk q8_0 -ctv q4_0"},
	}
	for _, c := range cases {
		args, err := cacheArgs(c.l)
		if got := strings.Join(args, " "); err != nil || got != c.want {
			t.Errorf("%+v: got %q, %v; want %q", c.l, got, err, c.want)
		}
	}
	if _, err := cacheArgs(Launch{ValueBits: 5}); err == nil {
		t.Error("expected an error for an unsupported size")
	}
}
