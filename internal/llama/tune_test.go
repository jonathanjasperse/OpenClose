package llama

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openclose/internal/catalog"
	"openclose/internal/hardware"
)

const gb = uint64(1 << 30)

// The computer the threads were measured on, and other kinds people have.
var (
	thisPC    = hardware.Info{Cores: 12, FastCores: 12, Threads: 24, RAM: 64 * gb, GPUs: []hardware.GPU{{Name: "GTX 960", VRAM: 2 * gb, Discrete: true}}}
	laptop    = hardware.Info{Cores: 4, FastCores: 4, Threads: 8, RAM: 16 * gb}
	small     = hardware.Info{Cores: 4, FastCores: 4, Threads: 8, RAM: 8 * gb}
	mixed     = hardware.Info{Cores: 14, FastCores: 6, Threads: 20, RAM: 32 * gb}
	gamingPC  = hardware.Info{Cores: 8, FastCores: 8, Threads: 16, RAM: 32 * gb, GPUs: []hardware.GPU{{Name: "RTX 3060", VRAM: 12 * gb, Discrete: true}}}
	smallCard = hardware.Info{Cores: 6, FastCores: 6, Threads: 12, RAM: 16 * gb, GPUs: []hardware.GPU{{Name: "RTX 4060", VRAM: 8 * gb, Discrete: true}}}
	codingPC  = hardware.Info{OS: "windows", Arch: "amd64", Cores: 14, FastCores: 6, Threads: 20, RAM: 34110000000, MemBandwidth: 80,
		GPUs: []hardware.GPU{{Name: "NVIDIA GeForce RTX 3060 Ti", Vendor: "NVIDIA", VRAM: 8 * gb, Discrete: true, Driver: "591.44"}}}
	mac = hardware.Info{Cores: 8, FastCores: 4, Threads: 8, RAM: 16 * gb, UnifiedMemory: true}
)

// Real models, as their files describe them.
var (
	qwen35B = Model{Design: catalog.Design{Context: 1048576, Layers: 40, Weights: 28977 * mib, OnDisk: 20752 * mib, Active: 3260 * mib,
		Keys: 7680, Values: 5120, KVLayers: 10, State: 60 * mib}, Draft: 1716 * mib, Vision: 586 * mib}
	// The file OpenClose downloads, with its MTP layer inside.
	qwen35BQ4 = Model{Design: catalog.Design{Context: 1048576, Layers: 40, Weights: 20370 * mib, OnDisk: 13185 * mib, Active: 2300 * mib,
		Keys: 7680, Values: 5120, KVLayers: 10, State: 60 * mib, MTP: true}, Vision: 858 * mib}
	qwen27B = Model{Design: catalog.Design{Context: 262144, Layers: 64, Weights: 15790 * mib, Active: 15100 * mib,
		Keys: 16384, Values: 16384, KVLayers: 16, State: 144 * mib}, Draft: 1306 * mib, Vision: 600 * mib}
	gemmaE4B = Model{Design: catalog.Design{Context: 131072, Layers: 42, Weights: 4368 * mib, Active: 2840 * mib,
		Keys: 4096, Values: 4096, KVLayers: 24, Window: 512, WindowKeys: 10240, WindowValues: 10240}, Draft: 57 * mib, Vision: 534 * mib}
	// An 8B model of the usual kind, whose conversations take far more memory.
	dense8B = Model{Design: catalog.Design{Context: 131072, Layers: 32, Weights: 4700 * mib, Active: 4400 * mib,
		Keys: 32768, Values: 32768, KVLayers: 32}}
	dense9B = Model{Design: catalog.Design{Context: 131072, Layers: 32, Weights: 5200 * mib, Active: 4900 * mib,
		Keys: 32768, Values: 32768, KVLayers: 32}}
)

func TestTunePicksEverythingForTheComputer(t *testing.T) {
	cases := []struct {
		name string
		hw   hardware.Info
		m    Model
		want Tuning
	}{
		{"this PC, 49 GB file that keeps 28 GB in memory", thisPC, qwen35B,
			Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Threads: 12, BatchThreads: 24, Batch: 1024, CacheMB: 8192, MTP: true, IdleMinutes: 60, Checkpoints: 32}},
		{"laptop, small model", laptop, gemmaE4B,
			Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Threads: 4, BatchThreads: 8, Batch: 1024, CacheMB: 2048, MTP: true, IdleMinutes: 15, Checkpoints: 32}},
		{"laptop, model with heavy conversations: compressed to stay long", laptop, dense8B,
			Tuning{Context: 49152, KeyBits: 8, ValueBits: 8, Threads: 4, BatchThreads: 8, Batch: 1024, CacheMB: 3072, IdleMinutes: 15, Checkpoints: 32}},
		{"8 GB laptop: nothing fits well, so the least of everything", small, dense8B,
			Tuning{Context: 8192, KeyBits: 8, ValueBits: 8, Threads: 4, BatchThreads: 8, Batch: 512, CacheMB: 512, IdleMinutes: 15, Checkpoints: 8}},
		{"fast and slow cores: writes on the fast ones, reads on all", mixed, gemmaE4B,
			Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Threads: 6, BatchThreads: 20, Batch: 1024, CacheMB: 4096, MTP: true, IdleMinutes: 60, Checkpoints: 32}},
		{"only two fast cores: some slow ones write too", hardware.Info{Cores: 10, FastCores: 2, Threads: 12, RAM: 16 * gb}, gemmaE4B,
			Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Threads: 4, BatchThreads: 12, Batch: 1024, CacheMB: 2048, MTP: true, IdleMinutes: 15, Checkpoints: 32}},
		{"graphics card that holds all of it", gamingPC, dense8B,
			Tuning{Context: 65536, KeyBits: 8, ValueBits: 8, Threads: 8, BatchThreads: 16, Batch: 1024, CacheMB: 4096, GPU: true, IdleMinutes: 60, Checkpoints: 32}},
		{"graphics card that holds a part: compressed, so the part is bigger", gamingPC, qwen27B,
			Tuning{Context: 65536, KeyBits: 8, ValueBits: 8, Threads: 8, BatchThreads: 16, Batch: 2048, CacheMB: 4096, GPU: true, MTP: true, IdleMinutes: 60, Checkpoints: 32}},
		{"the model is too big, but a long conversation takes little: keep it long", hardware.Info{Cores: 8, FastCores: 8, Threads: 16, RAM: 32 * gb}, qwen35B,
			Tuning{Context: 65536, KeyBits: 8, ValueBits: 8, Threads: 8, BatchThreads: 16, Batch: 512, CacheMB: 512, MTP: true, IdleMinutes: 15, Checkpoints: 8}},
		{"small card: a bit goes beside it, so the conversation is long enough for coding", smallCard, dense8B,
			Tuning{Context: 32768, KeyBits: 8, ValueBits: 8, Threads: 6, BatchThreads: 12, Batch: 2048, CacheMB: 2048, GPU: true, IdleMinutes: 15, Checkpoints: 32}},
		{"the same with a bigger model", smallCard, dense9B,
			Tuning{Context: 32768, KeyBits: 8, ValueBits: 8, Threads: 6, BatchThreads: 12, Batch: 2048, CacheMB: 2048, GPU: true, IdleMinutes: 15, Checkpoints: 32}},
		{"i5 of the 14th generation, RTX 3060 Ti and 32 GB, coding model", codingPC, qwen35BQ4,
			Tuning{Context: 131072, KeyBits: 8, ValueBits: 8, Threads: 6, BatchThreads: 20, Batch: 2048, CacheMB: 3584, GPU: true, MTP: true, IdleMinutes: 60, Checkpoints: 32}},
		{"the same computer, a model that would get slow with a long conversation", codingPC, dense8B,
			Tuning{Context: 49152, KeyBits: 8, ValueBits: 8, Threads: 6, BatchThreads: 20, Batch: 2048, CacheMB: 3584, GPU: true, IdleMinutes: 60, Checkpoints: 32}},
		{"Mac with 16 GB", mac, gemmaE4B,
			Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Threads: 4, BatchThreads: 8, Batch: 1024, CacheMB: 2048, GPU: true, MTP: true, IdleMinutes: 15, Checkpoints: 32}},
	}
	for _, c := range cases {
		got := Tune(c.hw, c.m, Choices{})
		again := Tune(c.hw, c.m, Choices{})
		if got != again {
			t.Errorf("%s: two answers to the same question: %+v and %+v", c.name, got, again)
		}
		t.Logf("%s: about %.1f GB", c.name, float64(got.Memory)/float64(gib))
		got.Memory, got.Tight = 0, false
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// The size of a conversation has to match what the engine sets aside, and
// that of a checkpoint what it makes. It reports both (llama_kv_cache,
// llama_memory_recurrent and "created context checkpoint", engine b13435).
func TestConversationMatchesTheEngine(t *testing.T) {
	cases := []struct {
		name string
		m    Model
		t    Tuning
		want float64 // MiB
	}{
		{"Qwen 4 35B at 178K, 16-bit, with its MTP file", qwen35B, Tuning{Context: 178176, KeyBits: 16, ValueBits: 16, Batch: 1024, MTP: true}, 3480 + 870 + 348 + 87 + 139.62},
		{"the same at 8-bit", qwen35B, Tuning{Context: 178176, KeyBits: 8, ValueBits: 8, Batch: 1024, MTP: true}, 1848.75 + 462.19 + 348 + 87 + 139.62},
		{"Qwen 4 35B at 32K without it", qwen35B, Tuning{Context: 32768, KeyBits: 16, ValueBits: 16, Batch: 1024}, 640 + 160 + 126.19},
		{"Qwen 3.8 27B at 32K", qwen27B, Tuning{Context: 32768, KeyBits: 16, ValueBits: 16, Batch: 1024}, 2048 + 299.25},
		{"Gemma 4 E4B at 32K", gemmaE4B, Tuning{Context: 32768, KeyBits: 16, ValueBits: 16, Batch: 1024}, 512 + 80},
		{"Gemma 4 E4B at 128K", gemmaE4B, Tuning{Context: 131072, KeyBits: 16, ValueBits: 16, Batch: 1024}, 2048 + 80},
		{"Gemma 4 E4B reading 2,048 at a time", gemmaE4B, Tuning{Context: 32768, KeyBits: 16, ValueBits: 16, Batch: 2048}, 512 + 120},
	}
	for _, c := range cases {
		if got := float64(c.m.conversation(c.t)) / float64(mib); got < c.want*0.99 || got > c.want*1.01 {
			t.Errorf("%s: %.1f MiB, but the engine takes %.1f", c.name, got, c.want)
		}
	}
	for _, c := range []struct {
		name string
		m    Model
		want float64 // MiB for one checkpoint
	}{{"Qwen 4 35B", qwen35B, 63.09}, {"Qwen 3.8 27B", qwen27B, 149.63}, {"Gemma 4 E4B", gemmaE4B, 20.01}, {"an ordinary model", dense8B, 0}} {
		got := float64(c.m.checkpoints(Tuning{Context: 32768, KeyBits: 16, ValueBits: 16, Checkpoints: 1})) / float64(mib)
		if got < c.want*0.95 || got > c.want*1.05 {
			t.Errorf("%s: a checkpoint of %.1f MiB, but the engine's take %.1f", c.name, got, c.want)
		}
	}
}

// Whatever is chosen is kept, and the rest is worked out around it.
func TestTuneWorksAroundWhatWasChosen(t *testing.T) {
	tune := func(want Choices) Tuning { return Tune(thisPC, qwen35B, want) }

	long := tune(Choices{Context: 178176})
	if long.Context != 178176 || long.KeyBits != 16 || long.CacheMB != 8192 || long.IdleMinutes != 60 || long.Tight {
		t.Errorf("a long conversation that fits: %+v", long)
	}
	longer := tune(Choices{Context: 524288})
	if longer.Context != 524288 || longer.KeyBits != 8 || longer.ValueBits != 8 {
		t.Errorf("a longer one should be compressed: %+v", longer)
	}
	if longer.CacheMB <= 0 || longer.CacheMB > 16384 {
		t.Errorf("room for one whole conversation if there is memory: %+v", longer)
	}
	precise := tune(Choices{Context: 524288, KeyBits: 16, ValueBits: 16})
	if precise.KeyBits != 16 || precise.ValueBits != 16 || precise.Memory <= longer.Memory || precise.CacheMB >= longer.CacheMB {
		t.Errorf("more precision takes memory from saved prompts:\n%+v\n%+v", precise, longer)
	}
	if half := tune(Choices{Context: 524288, KeyBits: 16}); half.KeyBits != 16 || half.ValueBits != 8 {
		t.Errorf("each half is decided on its own: %+v", half)
	}
	most := tune(Choices{Context: 1048576, KeyBits: 32, ValueBits: 32})
	if !most.Tight || most.CacheMB != 512 || most.IdleMinutes != 15 || most.Batch != 512 {
		t.Errorf("more than this computer has: %+v", most)
	}
	// Conversations of this model are light, so at 32 bits a long one fits.
	if p := tune(Choices{KeyBits: 32, ValueBits: 32}); p.Context != 98304 || p.KeyBits != 32 {
		t.Errorf("%+v", p)
	}
	// Those of an ordinary model are not: they get shorter.
	if p := Tune(laptop, dense8B, Choices{KeyBits: 32, ValueBits: 32}); p.Context != 8192 || p.KeyBits != 32 {
		t.Errorf("%+v", p)
	}

	all := Choices{Context: 50176, KeyBits: 4, ValueBits: 32, Threads: 3, BatchThreads: 5, Batch: 2048, CacheMB: 700, GPU: "on", MTP: "off", IdleMinutes: -1}
	got := tune(all)
	got.Memory, got.Tight = 0, false
	if want := (Tuning{Context: 50176, KeyBits: 4, ValueBits: 32, Threads: 3, BatchThreads: 5, Batch: 2048, CacheMB: 700, GPU: true, IdleMinutes: -1, Checkpoints: 32}); got != want {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
	// Settings that can't be: a longer conversation than the model knows,
	// and more threads than there are.
	odd := Tune(laptop, dense8B, Choices{Context: 1048576, Threads: 64, BatchThreads: 64})
	if odd.Context != 131072 || odd.Threads != 8 || odd.BatchThreads != 8 || odd.MTP {
		t.Errorf("%+v", odd)
	}
	if off := Tune(gamingPC, dense8B, Choices{GPU: "off"}); off.GPU {
		t.Errorf("%+v", off)
	}
}

// A file that says nothing about itself still gets sensible settings.
func TestTuneWithoutADesign(t *testing.T) {
	got := Tune(hardware.Info{Threads: 8, RAM: 16 * gb}, Model{Design: catalog.Design{Weights: 4700 * mib}}, Choices{})
	if got.Context < 8192 || got.Threads != 4 || got.BatchThreads != 8 || got.Memory < 5*gib {
		t.Errorf("%+v", got)
	}
}

func TestExplicitOptionsSurviveFallbacks(t *testing.T) {
	for _, bits := range [][2]int{{0, 0}, {4, 4}, {8, 8}, {16, 16}, {32, 32}, {8, 4}, {4, 8}, {16, 0}} {
		want := Choices{Context: 65536, KeyBits: bits[0], ValueBits: bits[1], Threads: 5}
		l := Launch{ModelID: "test", DraftPath: "draft", VisionPath: "vision", Fixed: want,
			Tuning: Tuning{Context: 65536, KeyBits: cmpOr(bits[0], 8), ValueBits: cmpOr(bits[1], 8), Threads: 5, GPU: true}}
		tries := fallbacks(l)
		for _, a := range tries {
			if a.Context != 65536 || a.Threads != 5 || bits[0] != 0 && a.KeyBits != bits[0] || bits[1] != 0 && a.ValueBits != bits[1] {
				t.Fatal("overrode explicit settings", a)
			}
		}
		if last := tries[len(tries)-1]; last.GPU || last.DraftPath != "" || last.VisionPath != "" || bits[0] == 0 && last.KeyBits != 16 {
			t.Fatal("the last try should be the safest", last)
		}
	}
	// What Auto chose can be given up.
	tries := fallbacks(Launch{DraftPath: "draft", Tuning: Tuning{Context: 32768, KeyBits: 8, ValueBits: 8, GPU: true, MTP: true}})
	if last := tries[len(tries)-1]; last.Context != 8192 || last.KeyBits != 16 || last.ValueBits != 16 || last.GPU || last.MTP || last.DraftPath != "" {
		t.Fatal(last)
	}
	// Not a graphics card that was turned on by hand.
	for _, a := range fallbacks(Launch{DraftPath: "draft", Tuning: Tuning{GPU: true, MTP: true}, Fixed: Choices{GPU: "on"}}) {
		if !a.GPU {
			t.Fatal(a)
		}
	}
}

// A model writes several words at a time with the file beside it, or with the
// MTP layer in its own file, unless that is switched off.
func TestDraftArgs(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mtp, dflash := file("mtp-Model-Q4_0.gguf"), file("dflash-Model-Q4_K_M.gguf")
	on := Tuning{MTP: true}
	for _, c := range []struct {
		l    Launch
		want string
	}{
		{Launch{Tuning: on, DraftPath: mtp}, "--spec-type draft-mtp --spec-draft-model " + mtp},
		{Launch{Tuning: on, DraftPath: dflash}, "--spec-type draft-dflash --spec-draft-n-max 7 --spec-draft-model " + dflash},
		{Launch{Tuning: on}, "--spec-type draft-mtp"},
		{Launch{Tuning: on, DraftPath: filepath.Join(dir, "gone.gguf")}, ""},
		{Launch{}, ""},
	} {
		if got := strings.Join(draftArgs(c.l), " "); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}

	hw := hardware.Info{Threads: 8, RAM: 64 * gb}
	inside := Model{Design: catalog.Design{Weights: 4700 * mib, MTP: true}}
	if !Tune(hw, inside, Choices{}).MTP || Tune(hw, inside, Choices{MTP: "off"}).MTP {
		t.Error("an MTP layer in the model's own file is used unless it is switched off")
	}
	if tries := fallbacks(Launch{Tuning: on}); tries[1].MTP {
		t.Error("the engine should try again without the MTP layer")
	}
}

func cmpOr(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

func TestCacheArgsSetKeysAndValuesSeparately(t *testing.T) {
	cases := []struct {
		keys, values int
		want         string
	}{
		{0, 0, ""},
		{8, 8, "-ctk q8_0 -ctv q8_0"},
		{8, 4, "-ctk q8_0 -ctv q4_0"},
		{16, 32, "-ctk f16 -ctv f32"},
		{4, 0, "-ctk q4_0"},
	}
	for _, c := range cases {
		args, err := cacheArgs(Launch{Tuning: Tuning{KeyBits: c.keys, ValueBits: c.values}})
		if got := strings.Join(args, " "); err != nil || got != c.want {
			t.Errorf("%d and %d: got %q, %v; want %q", c.keys, c.values, got, err, c.want)
		}
	}
	if _, err := cacheArgs(Launch{Tuning: Tuning{ValueBits: 5}}); err == nil {
		t.Error("expected an error for an unsupported size")
	}
}

func TestEngineArgsFollowTheTuning(t *testing.T) {
	args, err := engineArgs(Launch{ModelPath: "m.gguf", Tuning: Tuning{Context: 178176, KeyBits: 16, ValueBits: 16, Threads: 12, BatchThreads: 24, Batch: 1024, CacheMB: 8192, IdleMinutes: 60}}, 4242)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Join(args, " ") + " "
	for _, want := range []string{"-m m.gguf ", "--port 4242 ", "-c 178176 ", "-ctk f16 -ctv f16 ", "-t 12 ", "-tb 24 ", "-ub 1024 ",
		"--cache-ram 8192 ", "--sleep-idle-seconds 3600 ", "--no-mmproj ", "-dev none "} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %s", want, line)
		}
	}
	if slices.Contains(args, "-b") {
		t.Error("the engine already takes in 2,048 at once")
	}

	// Kept off, never unloaded, on the graphics card, and reading more at once.
	args, _ = engineArgs(Launch{Tuning: Tuning{Context: 8192, Batch: 4096, CacheMB: -1, IdleMinutes: -1, GPU: true}}, 1)
	line = strings.Join(args, " ") + " "
	if !strings.Contains(line, "--cache-ram 0 ") || !strings.Contains(line, "-ub 4096 -b 4096 ") ||
		strings.Contains(line, "--sleep-idle-seconds") || strings.Contains(line, "-dev") || strings.Contains(line, "-t ") {
		t.Error(line)
	}
}
