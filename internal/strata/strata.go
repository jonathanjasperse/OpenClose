// Package strata adds Strata, a second engine for running AI models beside
// llama.cpp (github.com/Niko1221/Strata, MIT License).
//
// Strata is made for mixture-of-experts models on a computer with a graphics
// card: it keeps the experts a model uses most on the card and the rest in
// memory. It also moves the older part of a long conversation there, so a long
// one doesn't push the model off the card. None of these numbers are ours,
// because we have no such card to measure on:
//   - Strata's own, Qwen 3.6 35B A3B: 64.0 tokens a second against 41.1 with
//     llama.cpp on an RTX 3060 with 12 GB, and 83.9 against 73.8 on a Radeon AI
//     PRO R9700 with 32 GB.
//   - Strata's own, Qwen 4 35B A3B on an RTX 3060 with a conversation of 128K:
//     58 to 64 tokens a second.
//   - A user's, Qwen 4 35B A3B in 3 bits on an RTX 5070 Laptop with 8 GB and 32
//     GB of memory: 79 to 94 tokens a second over 20 coding tasks (its issue
//     12141).
//
// So Fit only trusts it with that kind of model, on the cards it is made for,
// and llama.cpp takes over whenever it can't start.
//
// Strata is only downloaded on computers it can help. It never sees or changes
// a Strata the user installed themselves: everything it keeps is in the strata
// folder of OpenClose's data folder.
package strata

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/cpu"

	"openclose/internal/catalog"
	"openclose/internal/download"
	"openclose/internal/hardware"
	"openclose/internal/paths"
)

// Name is what this engine is called in settings and on screen.
const Name = "strata"

// OpenClose uses one release of Strata, so that what was tested is what runs.
// The checksum covers the program and the key it checks its engines with. To
// move to a newer one, change these together.
const (
	release = "https://github.com/Niko1221/Strata/releases/download/v0.2.46"
	control = "0.1.98"
)

// programs are the packages of that release by system, without an engine.
var programs = map[string]download.Item{
	"windows/amd64": {
		URL:    release + "/strata-control-" + control + "-windows-x86_64.zip",
		Size:   64410025,
		SHA256: "2e791a93431cc63b0ec6ae7f0000eda752fc2c90f51806f9952f215c674469d8",
	},
}

// family is a kind of model Strata runs, with the size of its engine download
// for each kind of card.
type family struct {
	files               []int64 // sizes of the model files it knows, the first shard of each
	cuda13, cuda12, amd int64
	draft               int64 // its MTP layer, which Strata fetches in a form of its own
}

// These are the mixture-of-experts models in the catalog that Strata runs. It
// refuses a file it doesn't know, and it knows them by their exact size. For
// Qwen 4 those are Unsloth's, from 1 bit to 8. NemoChonk isn't here: Strata only
// takes other makers' files of it, not Unsloth's ("Unsupported community
// NemoChonk GGUF file"), so llama.cpp runs it.
var families = []family{
	{[]int64{
		10373881952, 11463876704, 12396617824, 12999819360, 14020075616, 15092736096, 16161538144,
		17301864544, 18365120608, 19360743520, 20516282464, 21581766752, 22655508576, 23664328800,
		25096552544, 25898205792, 27017822816, 27838636640, 29186981984, 30450999392, 40530169952,
	}, 698015380, 1196967881, 861749099, 1717249536},
}

const gib = int64(1 << 30)

// radeon matches the Radeon cards Strata has an engine for: RX 6600 and up,
// RX 7000 and RX 9000, and the AI PRO cards.
var radeon = regexp.MustCompile(`(?i)\bRX ?(6[6-9]|7\d|9\d)\d\d|radeon ai pro`)

// Fit reports whether Strata would help a model on this computer, and how much
// it has to download for that.
func Fit(hw hardware.Info, m catalog.Model) (size int64, ok bool) {
	program, ok := programs[hw.OS+"/"+hw.Arch]
	if !ok || !processor() {
		return 0, false
	}
	first := firstShard(m)
	at := slices.IndexFunc(families, func(f family) bool { return slices.Contains(f.files, first) })
	card := hw.BestGPU()
	// A card sold as 8 GB says it has a little less.
	if at < 0 || card == nil || int64(card.VRAM) < 15*gib/2 {
		return 0, false
	}
	f, engine := families[at], int64(0)
	switch {
	case card.Vendor == "NVIDIA" && strings.Contains(strings.ToUpper(card.Name), "RTX"):
		switch {
		case !older(card.Driver, "580.65"):
			engine = f.cuda13
		case !older(card.Driver, "576.02"):
			engine = f.cuda12
		default:
			return 0, false // its engines need a newer driver
		}
	case card.Vendor == "AMD" && radeon.MatchString(card.Name):
		engine = f.amd
	default:
		return 0, false
	}
	// What isn't on the card has to be in memory. About 3 GB of the card goes to
	// the conversation and to working space, and Strata leaves 10 GB of memory
	// to Windows and other apps. The word table stays on the disk.
	//
	// On Windows this release keeps no more than about half of the memory ready
	// for the card and reads the rest from the disk (its issue 12163). With 32
	// GB and a card with 8 GB that is a small part of Qwen 4 at Q4. Once a
	// release fixes it, such a computer gets faster still.
	beside := max(m.Design().Weights-(int64(card.VRAM)-3*gib), 0)
	if beside+10*gib > int64(hw.RAM) {
		return 0, false
	}
	return program.Size + engine + f.draft, true
}

// Chats is how many replies Strata writes at the same time on this computer.
// Each more takes about 1.5 GB of the card for a conversation of 128K, which the
// experts then can't have. So there are two only on a card with room to spare,
// which for these files Strata itself puts at 20 GB, and only on NVIDIA's: it
// measured none of the others. Its own numbers for two replies side by side with
// Qwen 4 35B A3B on an RTX 4090, in tokens a second for each: 117 with all of its
// 24 GB, 95 held to 16 GB and 71 held to 12 GB. One reply after the other is what
// a smaller card, and a computer without one, does best.
func Chats(hw hardware.Info, m catalog.Model) int {
	card := hw.BestGPU()
	if _, ok := Fit(hw, m); ok && card.Vendor == "NVIDIA" && int64(card.VRAM) >= 39*gib/2 {
		return 2
	}
	return 1
}

// firstShard is the size of the file a model starts with.
func firstShard(m catalog.Model) int64 {
	if f := m.File("model"); f != nil && f.Size > 0 && !m.Custom {
		return f.Size
	}
	if st, err := os.Stat(m.LocalPath("model")); err == nil {
		return st.Size()
	}
	return 0
}

// processor reports whether this processor has the instructions Strata's
// engines are built with. A variable, so that tests don't depend on it.
var processor = func() bool { return cpu.X86.HasAVX2 && cpu.X86.HasFMA }

// older reports whether a driver version is older than another. One that isn't
// known counts as older.
func older(version, than string) bool {
	a, b := strings.Split(version, "."), strings.Split(than, ".")
	for i := range b {
		if i >= len(a) {
			return true
		}
		x, err := strconv.Atoi(strings.TrimSpace(a[i]))
		y, _ := strconv.Atoi(b[i])
		if err != nil || x != y {
			return err != nil || x < y
		}
	}
	return false
}

// Ready reports whether a model starts with Strata by itself: it helps here,
// it is installed, and it hasn't kept failing with this model.
func Ready(hw hardware.Info, m catalog.Model) bool {
	_, fits := Fit(hw, m)
	return fits && Installed() && !GaveUp(m.ID)
}

// dir is a place in the folder everything about Strata is kept in.
func dir(parts ...string) string {
	return filepath.Join(append([]string{paths.DataDir(), "strata"}, parts...)...)
}

func programDir() string { return dir("control-" + control) }

// modelDir holds what Strata prepared for one model.
func modelDir(id string) string { return dir("models", id) }

// Installed reports whether Strata itself is here. Its engine for this
// computer's card comes with the first start.
func Installed() bool { return paths.Exists(filepath.Join(programDir(), "strata.py")) }

// Start is how a model is started with Strata.
type Start struct {
	ModelID   string
	ModelPath string
	Context   int
	Chats     int // at the same time; each has the whole Context
	Port      int
	Vision    bool
	NoDraft   bool // write one word at a time
	IdleSecs  int  // unload after this long without use; 0 = never
}

// Command starts a model and stays until it answers on the port. Whatever is
// still missing, such as the engine for this card, is downloaded first. Strata
// works out the rest from the card and the memory: how much of the model goes
// on the card, how the conversation is kept and how many words are guessed. Its
// longer tuning is left out, because it takes about 20 minutes. With a card of
// 6 GB or more it guesses the next words.
func Command(s Start) *exec.Cmd {
	onOff := map[bool]string{true: "on", false: "off"}
	idle := "off"
	if s.IdleSecs > 0 {
		idle = strconv.Itoa(s.IdleSecs)
	}
	args := []string{
		"-u", filepath.Join(programDir(), "strata.py"), "launch",
		"--model-path", s.ModelPath,
		"--data-dir", modelDir(s.ModelID),
		"--context", strconv.Itoa(s.Context),
		"--parallel", strconv.Itoa(max(s.Chats, 1)),
		"--vision", onOff[s.Vision],
		"--set", "idle-unload=" + idle,
		"--access", "local", "--port", strconv.Itoa(s.Port),
		"--tune", "skip",
		"--no-tui", "--yes", "--restart",
	}
	if s.NoDraft {
		args = append(args, "--mtp", "off")
	}
	python := filepath.Join(programDir(), "python", "bin", "python3")
	if runtime.GOOS == "windows" {
		python = filepath.Join(programDir(), "python", "python.exe")
	}
	cmd := exec.Command(python, args...)
	cmd.Dir = programDir()
	cmd.Env = environment(os.Environ())
	return cmd
}

// environment gives Strata a home of its own in the data folder. It looks for
// its settings, its logs and other copies of itself in the user's folders, and
// would otherwise share them with a Strata the user installed.
func environment(from []string) []string {
	home := dir("home")
	own := map[string]string{
		"HOME": home, "USERPROFILE": home,
		"LOCALAPPDATA": filepath.Join(home, "local"), "APPDATA": filepath.Join(home, "roaming"),
		"XDG_CONFIG_HOME": filepath.Join(home, "config"), "XDG_STATE_HOME": filepath.Join(home, "state"),
		"XDG_DATA_HOME": filepath.Join(home, "data"), "XDG_CACHE_HOME": filepath.Join(home, "cache"),
		"TEMP": filepath.Join(home, "temp"), "TMP": filepath.Join(home, "temp"), "TMPDIR": filepath.Join(home, "temp"),
		"STRATA_COMPONENTS_DIR":         dir("engines"),
		"STRATA_UPDATE_FEED":            release,
		"STRATA_NO_AUTO_UPDATE":         "1",
		"STRATA_UPDATE_CHECK":           "0",
		"HF_HUB_DISABLE_TELEMETRY":      "1",
		"DO_NOT_TRACK":                  "1",
		"PYTHONUTF8":                    "1",
		"PYTHONNOUSERSITE":              "1",
		"PYTHONDONTWRITEBYTECODE":       "1",
		"PIP_DISABLE_PIP_VERSION_CHECK": "1",
	}
	var env []string
	for _, kv := range from {
		name, _, _ := strings.Cut(kv, "=")
		name = strings.ToUpper(name)
		if _, ours := own[name]; ours || strings.HasPrefix(name, "STRATA_") || strings.HasPrefix(name, "PYTHON") {
			continue
		}
		env = append(env, kv)
	}
	for name, value := range own {
		if strings.HasPrefix(value, home) {
			_ = os.MkdirAll(value, 0o755)
		}
		env = append(env, name+"="+value)
	}
	slices.Sort(env)
	return env
}
