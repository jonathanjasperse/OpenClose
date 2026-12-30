package strata

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"openclose/internal/catalog"
	"openclose/internal/hardware"
)

const gb = uint64(1 << 30)

// setup gives a test a data folder of its own, on a processor that will do.
func setup(t *testing.T) {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	was := processor
	processor = func() bool { return true }
	t.Cleanup(func() { processor = was })
}

func pc(ram uint64, cards ...hardware.GPU) hardware.Info {
	return hardware.Info{OS: "windows", Arch: "amd64", RAM: ram, GPUs: cards}
}

func nvidia(name string, vram uint64, driver string) hardware.GPU {
	return hardware.GPU{Name: "NVIDIA GeForce " + name, Vendor: "NVIDIA", VRAM: vram * gb, Discrete: true, Driver: driver}
}

func radeonCard(name string, vram uint64) hardware.GPU {
	return hardware.GPU{Name: "AMD Radeon " + name, Vendor: "AMD", VRAM: vram * gb, Discrete: true}
}

func TestFit(t *testing.T) {
	setup(t)
	if runtime.GOOS == "darwin" && runtime.GOARCH == "amd64" {
		t.Skip("Intel Macs aren't offered every model used here")
	}
	model := func(id string) catalog.Model {
		m, ok := catalog.Get(id)
		if !ok {
			t.Fatal("no model " + id)
		}
		return m
	}
	qwen, chonk, glimmer := model(catalog.CodingPick), model("nemochonk-nano-95b-a7b"), model("muse-glimmer-1.5-30b-q4")
	const cuda13, cuda12, amd = 698015380, 1196967881, 861749099
	program, draft := int64(64410025), int64(1717249536)
	mac := hardware.Info{OS: "darwin", Arch: "arm64", RAM: 64 * gb, UnifiedMemory: true}

	for _, c := range []struct {
		name string
		hw   hardware.Info
		m    catalog.Model
		want int64 // its download, or 0 if it doesn't fit
	}{
		{"i5 of the 14th generation, RTX 3060 Ti and 32 GB", pc(34110000000, nvidia("RTX 3060 Ti", 8, "591.44")), qwen, program + cuda13 + draft},
		{"a card that calls itself a little less than 8 GB", pc(32*gb, hardware.GPU{Name: "NVIDIA GeForce RTX 4060", Vendor: "NVIDIA", VRAM: 8188 << 20, Discrete: true, Driver: "580.65"}), qwen, program + cuda13 + draft},
		{"an older driver", pc(32*gb, nvidia("RTX 3060", 12, "576.02")), qwen, program + cuda12 + draft},
		{"one that is too old", pc(32*gb, nvidia("RTX 3060", 12, "560.94")), qwen, 0},
		{"a driver nobody knows", pc(32*gb, nvidia("RTX 3060", 12, "")), qwen, 0},
		{"too little memory", pc(16*gb, nvidia("RTX 3060 Ti", 8, "591.44")), qwen, 0},
		{"too small a card", pc(64*gb, nvidia("RTX 3050", 6, "591.44")), qwen, 0},
		{"the maker's computer", pc(63*gb, nvidia("GTX 960", 2, "560.94")), qwen, 0},
		{"no card", pc(64 * gb), qwen, 0},
		{"Radeon RX 7800 XT", pc(32*gb, radeonCard("RX 7800 XT", 16)), qwen, program + amd + draft},
		{"Radeon RX 5700 XT", pc(32*gb, radeonCard("RX 5700 XT", 8)), qwen, 0},
		{"a mixture of experts whose files it refuses", pc(128*gb, nvidia("RTX 3090", 24, "591.44")), chonk, 0},
		{"a model that isn't a mixture of experts", pc(64*gb, nvidia("RTX 3090", 24, "591.44")), glimmer, 0},
		{"Mac", mac, qwen, 0},
	} {
		got, ok := Fit(c.hw, c.m)
		if ok != (c.want > 0) || got != c.want {
			t.Errorf("%s: %d, %v; want %d", c.name, got, ok, c.want)
		}
	}

	processor = func() bool { return false }
	if _, ok := Fit(pc(32*gb, nvidia("RTX 3060", 12, "591.44")), qwen); ok {
		t.Error("its engines can't run on this processor")
	}
}

// Strata never touches a copy of it that the user installed.
func TestItHasAHomeOfItsOwn(t *testing.T) {
	setup(t)
	env := environment([]string{"PATH=x", "LocalAppData=theirs", "APPDATA=theirs", "USERPROFILE=theirs", "HOME=theirs",
		"STRATA_DATA_DIR=theirs", "PYTHONPATH=theirs", "OTHER=kept"})
	for _, kv := range env {
		if strings.HasSuffix(kv, "=theirs") {
			t.Error(kv)
		}
	}
	if !slices.Contains(env, "OTHER=kept") || !slices.Contains(env, "PATH=x") {
		t.Error("lost the rest:", env)
	}
	for _, name := range []string{"LOCALAPPDATA", "APPDATA", "USERPROFILE", "HOME", "STRATA_COMPONENTS_DIR"} {
		if !slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"="+dir()) }) {
			t.Errorf("%s isn't in the data folder", name)
		}
	}
	args := strings.Join(Command(Start{ModelID: "m", ModelPath: "model.gguf", Context: 131072, Port: 5, NoDraft: true}).Args, " ")
	for _, want := range []string{"launch --model-path model.gguf", "--context 131072", "--parallel 1", "--access local", "--port 5", "--mtp off", "--vision off", "idle-unload=off"} {
		if !strings.Contains(args, want) {
			t.Errorf("%q isn't in %s", want, args)
		}
	}
	if s := strings.Join(Command(Start{IdleSecs: 900, Chats: 2}).Args, " "); strings.Contains(s, "--mtp") || !strings.Contains(s, "--parallel 2") || !strings.Contains(s, "idle-unload=900") {
		t.Error("whether to guess words is up to Strata:", s)
	}
}

// Two replies are only written side by side where the card has room for both.
func TestChats(t *testing.T) {
	setup(t)
	m, ok := catalog.Get(catalog.CodingPick)
	if !ok {
		t.Skip("not offered here")
	}
	for _, c := range []struct {
		name string
		hw   hardware.Info
		want int
	}{
		{"RTX 3090", pc(64*gb, nvidia("RTX 3090", 24, "591.44")), 2},
		{"a card of 20 GB that says a little less", pc(64*gb, hardware.GPU{Name: "NVIDIA RTX 4000 Ada", Vendor: "NVIDIA", VRAM: 20 * gb * 98 / 100, Discrete: true, Driver: "591.44"}), 2},
		{"RTX 4080", pc(64*gb, nvidia("RTX 4080", 16, "591.44")), 1},
		{"RTX 3060 Ti", pc(64*gb, nvidia("RTX 3060 Ti", 8, "591.44")), 1},
		{"a Radeon nobody measured", pc(64*gb, radeonCard("RX 7900 XTX", 24)), 1},
		{"no card for Strata", pc(64*gb, nvidia("GTX 960", 2, "591.44")), 1},
		{"no card", pc(64 * gb), 1},
	} {
		if got := Chats(c.hw, m); got != c.want {
			t.Errorf("%s: %d", c.name, got)
		}
	}
}

func archive(t *testing.T, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Package("m").Dest)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for _, n := range names {
		w, err := z.Create(n)
		if err == nil {
			_, err = w.Write([]byte(n))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInstall(t *testing.T) {
	setup(t)
	if Installed() {
		t.Fatal("nothing is installed yet")
	}
	old := dir("control-0.0.1")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	archive(t, "strata.py", "python/python.exe")
	if err := Install("m"); err != nil || !Installed() {
		t.Fatal(err)
	}
	for _, gone := range []string{Package("m").Dest, old, programDir() + ".part"} {
		if _, err := os.Stat(gone); err == nil {
			t.Error("left behind:", gone)
		}
	}

	// Two failures in a row, and it isn't tried by itself any more.
	Tried("a", false)
	if GaveUp("a") {
		t.Error("gave up after one")
	}
	Tried("a", false)
	if !GaveUp("a") || GaveUp("b") {
		t.Error("should have given up on that model only")
	}
	Tried("a", true)
	if GaveUp("a") {
		t.Error("should start over once it worked")
	}

	// It came with a second model as well.
	archive(t, "strata.py")
	if err := Install("m"); err != nil || Downloaded("m") {
		t.Error("the second archive should be gone", err)
	}

	if err := Remove(); err != nil || Installed() {
		t.Error("still here", err)
	}
}

func TestInstallStaysInItsFolder(t *testing.T) {
	setup(t)
	archive(t, "strata.py", "../outside.txt")
	if Install("m") == nil || Installed() {
		t.Error("unpacked an archive that reaches outside")
	}
	if _, err := os.Stat(filepath.Join(dir(), "outside.txt")); err == nil {
		t.Error("wrote outside its folder")
	}
}

func TestWhatItPrints(t *testing.T) {
	for line, want := range map[string]string{
		"    Downloading the engine… 40%":                          "Downloading the Strata engine… 40%",
		"Downloading the engine for NemoChonk… 100%":               "Downloading the Strata engine…",
		"    Loading the model… 12 s":                              "Loading the model with Strata…",
		"Preparing the model's files (a few minutes, once)":        "Preparing the model for Strata, only this once…",
		"[!] A card of 8 GB holds only part of UD-Q4_K_M":          "",
		"Your choices were saved as the launch preset openclose-1": "",
	} {
		if got := Progress(line); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	if got := Reason([]string{"strata: first", "strata: The server could not start.", "more"}); got != "The server could not start." {
		t.Error(got)
	}
	if got := Reason([]string{"nothing"}); got != "" {
		t.Error(got)
	}
}
