// Package catalog lists the AI models OpenClose can download and picks the best
// ones for the user's computer.
package catalog

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"openclose/internal/hardware"
	"openclose/internal/paths"
)

type File struct {
	Role string `json:"role"` // "model", "vision" or "draft"; a split model has several "model" shards
	Repo string `json:"repo"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// revisions fixes the version of a repo that files are downloaded from. These
// makers put new files under the same names now and then, and a file of another
// size than the catalog says could never finish downloading.
var revisions = map[string]string{
	"unsloth/Qwen4-35B-A3B-GGUF":                  "e1bd2361e113c6445bcacb4f1f9c8b99e46a2dda",
	"unsloth/Muse-Glimmer-1.5-30B-GGUF":           "3fd47b689ebdc2e160b537717cae869a85e1811a",
	"unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF": "230bd63684ec5070de38c6feecec8ce2767de429",
}

func (f File) URL() string {
	revision := revisions[f.Repo]
	if revision == "" {
		revision = "main"
	}
	return "https://huggingface.co/" + f.Repo + "/resolve/" + revision + "/" + f.Path + "?download=true"
}

type Model struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`    // name shown big: the model's real name, or a file's name
	RealName    string  `json:"realName"` // the model's actual name
	Maker       string  `json:"maker"`
	Description string  `json:"description"`
	Tier        int     `json:"tier"` // 1 = lightest … 8 = most capable
	ActiveFrac  float64 `json:"-"`    // share of weights read per word (MoE models read few)
	OnDisk      int64   `json:"-"`    // bytes of word tables the engine leaves on the disk until a word needs them
	Vision      bool    `json:"vision"`
	Thinks      bool    `json:"thinks"`
	License     string  `json:"license"`
	Terms       string  `json:"terms,omitempty"` // what to know before using it, if its license isn't free for everyone
	Files       []File  `json:"files"`
	// An extra model is there for whoever wants it, but it isn't one of the
	// steps the everyday recommendation is picked from.
	extra bool
	// older is what this model used to be downloaded as. Those files still
	// work, so whoever has them keeps them: see here.
	older []File
	// needsNewEngine keeps a model off Macs with an Intel processor, whose
	// engine is an older one that can't run it (scripts/deps.json).
	needsNewEngine bool
	// Custom models are files the user added from their own computer. They are
	// used where they are (Path) and never downloaded, copied or deleted.
	Custom bool   `json:"custom"`
	Path   string `json:"path,omitempty"`
	// For a custom model without them, the picture reader and the MTP
	// file made for the built-in model it is a version of.
	PictureReader *HelperOffer `json:"pictureReader,omitempty"`
	SpeedUp       *HelperOffer `json:"speedUp,omitempty"`
}

// HelperOffer is a file that helps a model, which a model file the user added
// can download: the one OpenClose downloads for the built-in version of that
// model.
type HelperOffer struct {
	File File   `json:"file"`
	From string `json:"from"` // the built-in model's real name, e.g. Qwen 3.8 27B
}

// Offer is the helper file of a role ("vision" or "draft") this custom model
// can download, or nil.
func (m Model) Offer(role string) *HelperOffer {
	switch role {
	case "vision":
		return m.PictureReader
	case "draft":
		return m.SpeedUp
	}
	return nil
}

// TotalSize is the download size in bytes.
func (m Model) TotalSize() int64 {
	var t int64
	for _, f := range m.Files {
		t += f.Size
	}
	return t
}

func (m Model) File(role string) *File {
	for i := range m.Files {
		if m.Files[i].Role == role {
			return &m.Files[i]
		}
	}
	return nil
}

// Dir is where this model's files live on disk. A custom model lives wherever
// the user keeps it, so it has no folder of its own ("" — never delete it).
func (m Model) Dir() string {
	if m.Custom {
		return ""
	}
	return filepath.Join(paths.ModelsDir(), m.ID)
}

// FilesWithRole lists every file of a role. Big models are published in
// several shards, which all share the "model" role.
func (m Model) FilesWithRole(role string) []File {
	var out []File
	for _, f := range m.Files {
		if f.Role == role {
			out = append(out, f)
		}
	}
	return out
}

// ModelSize is the size of the main model, adding up its shards.
func (m Model) ModelSize() int64 {
	var t int64
	for _, f := range m.FilesWithRole("model") {
		t += f.Size
	}
	return t
}

// Design is what decides how much memory a model needs and how fast it runs.
// An installed model's own file says it best. Until then, and for a file that
// can't be read, it comes from what the catalog knows.
func (m Model) Design() Design {
	d := Design{}
	if p := m.LocalPath("model"); p != "" {
		var ok bool
		if d, ok = designOf(p); ok {
			return d
		}
	}
	size := m.ModelSize()
	d.Weights, d.OnDisk, d.Active = size-m.OnDisk, m.OnDisk, int64(float64(size)*m.ActiveFrac)
	return d
}

// ContextLimit is the longest conversation the installed model supports, in
// tokens, or 0 when its file does not say.
func (m Model) ContextLimit() int { return m.Design().Context }

// HelperDir is OpenClose's own folder for files that help a model file the
// user added, such as a picture reader it downloaded. It is in the data
// folder, so the user's own folders are never written to.
func HelperDir(id string) string {
	return filepath.Join(paths.ModelsDir(), id)
}

// PathOf is where one of this model's files lives on disk. The files that
// help a custom model sit beside it, or in its HelperDir, where its path is
// kept whole.
func (m Model) PathOf(f File) string {
	if m.Custom {
		if f.Role == "model" {
			return m.Path
		}
		if filepath.IsAbs(f.Path) {
			return f.Path
		}
		return filepath.Join(filepath.Dir(m.Path), filepath.Base(f.Path))
	}
	return filepath.Join(m.Dir(), filepath.Base(f.Path))
}

// LocalPath of a file role, or "" if the role is not part of this model.
// For a split model this is the first shard, which is the file llama-server
// opens; it finds the rest in the same folder by name.
func (m Model) LocalPath(role string) string {
	f := m.File(role)
	if f == nil {
		return ""
	}
	return m.PathOf(*f)
}

// Installed reports whether every part of the main model is fully downloaded.
func (m Model) Installed() bool {
	shards := m.FilesWithRole("model")
	if len(shards) == 0 {
		return false
	}
	if m.Custom {
		return paths.Exists(m.Path)
	}
	for _, f := range shards {
		st, err := os.Stat(m.PathOf(f))
		if err != nil || (f.Size > 0 && st.Size() != f.Size) {
			return false
		}
	}
	return true
}

// here is the model with the files this computer has. That is what the
// catalog lists, unless only the older files are installed.
func (m Model) here() Model {
	if len(m.older) == 0 || m.Installed() {
		return m
	}
	old := m
	old.Files = m.older
	if !old.Installed() {
		return m
	}
	if d, ok := designOf(old.LocalPath("model")); ok {
		old.ActiveFrac, old.OnDisk = float64(d.Active)/float64(old.ModelSize()), d.OnDisk
	}
	return old
}

const apache = "Apache 2.0"

// CodingPick is the model recommended for coding and research wherever it runs
// well.
const CodingPick = "qwen4-35b-a3b"

// All models, ordered from lightest to most capable. Every model can read
// images, and most have a way to write several words at a time: a small "draft"
// file, or the same thing inside the model's own file.
var All = []Model{
	{
		ID: "gemma-4-e2b", Title: "Gemma 4 E2B", RealName: "Gemma 4 E2B", Maker: "Google", Tier: 1, ActiveFrac: 0.55,
		Description: "Fast answers for everyday questions. Runs on almost any computer.",
		Vision:      true, License: apache,
		Files: []File{
			{"model", "ggml-org/gemma-4-E2B-it-GGUF", "gemma-4-E2B-it-Q4_0.gguf", 2841481184},
			{"vision", "ggml-org/gemma-4-E2B-it-GGUF", "mmproj-gemma-4-E2B-it-Q8_0.gguf", 557368096},
			{"draft", "ggml-org/gemma-4-E2B-it-GGUF", "mtp-gemma-4-E2B-it-Q4_0.gguf", 59235872},
		},
	},
	{
		ID: "qwen3.5-4b", Title: "Qwen 3.5 4B", RealName: "Qwen 3.5 4B", Maker: "Alibaba", Tier: 2, ActiveFrac: 1,
		Description: "Thinks problems through step by step while staying light on memory.",
		Vision:      true, Thinks: true, License: apache,
		Files: []File{
			{"model", "ggml-org/Qwen3.5-4B-GGUF", "Qwen3.5-4B-Q4_K_M.gguf", 3032091584},
			{"vision", "ggml-org/Qwen3.5-4B-GGUF", "mmproj-Qwen3.5-4B-Q8_0.gguf", 366894560},
			{"draft", "ggml-org/Qwen3.5-4B-GGUF", "mtp-Qwen3.5-4B-Q4_0.gguf", 436417984},
		},
	},
	{
		ID: "gemma-4-e4b", Title: "Gemma 4 E4B", RealName: "Gemma 4 E4B", Maker: "Google", Tier: 3, ActiveFrac: 0.6,
		Description: "A great all-rounder for writing, summaries, emails and questions.",
		Vision:      true, License: apache,
		Files: []File{
			{"model", "ggml-org/gemma-4-E4B-it-GGUF", "gemma-4-E4B-it-Q4_0.gguf", 4590807392},
			{"vision", "ggml-org/gemma-4-E4B-it-GGUF", "mmproj-gemma-4-E4B-it-Q8_0.gguf", 559874848},
			{"draft", "ggml-org/gemma-4-E4B-it-GGUF", "mtp-gemma-4-E4B-it-Q4_0.gguf", 59678240},
		},
	},
	{
		ID: "qwen3.5-9b", Title: "Qwen 3.5 9B", RealName: "Qwen 3.5 9B", Maker: "Alibaba", Tier: 4, ActiveFrac: 1,
		Description: "Stronger reasoning for detailed documents, planning and math.",
		Vision:      true, Thinks: true, License: apache,
		Files: []File{
			{"model", "unsloth/Qwen3.5-9B-GGUF", "Qwen3.5-9B-Q4_K_M.gguf", 5680522464},
			{"vision", "unsloth/Qwen3.5-9B-GGUF", "mmproj-F16.gguf", 918166080},
		},
	},
	{
		ID: "gemma-4-12b", Title: "Gemma 4 12B", RealName: "Gemma 4 12B", Maker: "Google", Tier: 5, ActiveFrac: 1,
		Description: "Clear, polished writing and careful reading of long documents.",
		Vision:      true, License: apache,
		Files: []File{
			{"model", "ggml-org/gemma-4-12B-it-GGUF", "gemma-4-12B-it-Q4_0.gguf", 7219673216},
			{"vision", "ggml-org/gemma-4-12B-it-GGUF", "mmproj-gemma-4-12B-it-Q8_0.gguf", 158987648},
			{"draft", "ggml-org/gemma-4-12B-it-GGUF", "mtp-gemma-4-12B-it-Q4_0.gguf", 253708960},
		},
	},
	{
		ID: "gemma-4-26b-a4b", Title: "Gemma 4 26B", RealName: "Gemma 4 26B", Maker: "Google", Tier: 6, ActiveFrac: 0.2,
		Description: "Expert-level answers that stay quick on computers with plenty of memory.",
		Vision:      true, License: apache,
		Files: []File{
			{"model", "ggml-org/gemma-4-26B-A4B-it-GGUF", "gemma-4-26B-A4B-it-Q4_0.gguf", 14618145824},
			{"vision", "ggml-org/gemma-4-26B-A4B-it-GGUF", "mmproj-gemma-4-26B-A4B-it-Q8_0.gguf", 806408320},
			{"draft", "ggml-org/gemma-4-26B-A4B-it-GGUF", "mtp-gemma-4-26B-A4B-it-Q4_0.gguf", 251939520},
		},
	},
	{
		// Its MTP layer, for writing several words at a time, is in the first
		// file. The second is a word table that stays on the disk.
		ID: CodingPick, Title: "Qwen 4 35B A3B", RealName: "Qwen 4 35B A3B", Maker: "Alibaba", Tier: 7, ActiveFrac: 0.0923, OnDisk: 11520258048,
		Description: "Made for coding and research. Works through long documents and spreadsheets, and still fast.",
		Vision:      true, Thinks: true, License: apache,
		Files: []File{
			{"model", "unsloth/Qwen4-35B-A3B-GGUF", "UD-Q4_K_M/Qwen4-35B-A3B-UD-Q4_K_M-00001-of-00002.gguf", 23664328800},
			{"model", "unsloth/Qwen4-35B-A3B-GGUF", "UD-Q4_K_M/Qwen4-35B-A3B-UD-Q4_K_M-00002-of-00002.gguf", 11520258240},
			{"vision", "unsloth/Qwen4-35B-A3B-GGUF", "mmproj-F16.gguf", 899283200},
		},
		older: []File{
			{"model", "ggml-org/Qwen4-35B-A3B-GGUF", "Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf", 10948032},
			{"model", "ggml-org/Qwen4-35B-A3B-GGUF", "Qwen4-35B-A3B-Q4_K_M-00002-of-00003.gguf", 27989660224},
			{"model", "ggml-org/Qwen4-35B-A3B-GGUF", "Qwen4-35B-A3B-Q4_K_M-00003-of-00003.gguf", 4897230240},
			{"vision", "ggml-org/Qwen4-35B-A3B-GGUF", "mmproj-Qwen4-35B-A3B-Q8_0.gguf", 614194208},
			{"draft", "ggml-org/Qwen4-35B-A3B-GGUF", "mtp-Qwen4-35B-A3B-Q4_0.gguf", 1087188640},
		},
	},
	{
		ID: "qwen3.8-27b", Title: "Qwen 3.8 27B", RealName: "Qwen 3.8 27B", Maker: "Alibaba", Tier: 8, ActiveFrac: 1,
		Description: "Careful, detailed answers. Best on high-end computers with a strong graphics card.",
		Vision:      true, Thinks: true, License: apache,
		Files: []File{
			{"model", "ggml-org/Qwen3.8-27B-GGUF", "Qwen3.8-27B-Q4_K_M.gguf", 19403684480},
			{"vision", "ggml-org/Qwen3.8-27B-GGUF", "mmproj-Qwen3.8-27B-Q8_0.gguf", 629247008},
			{"draft", "ggml-org/Qwen3.8-27B-GGUF", "mtp-Qwen3.8-27B-Q4_0.gguf", 1680271936},
		},
	},
	{
		ID: "muse-glimmer-1.5-30b-q4", Title: "Muse Glimmer 1.5 30B Q4", RealName: "Muse Glimmer 1.5 30B Q4", Maker: "Meta", Tier: 8, ActiveFrac: 0.951,
		Description: "Very strong at coding and at long tasks it works through by itself. Best with a 24 GB graphics card.",
		Vision:      true, Thinks: true, License: apache, extra: true,
		Files: []File{
			{"model", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "Muse-Glimmer-1.5-30B-UD-Q4_K_XL.gguf", 15686273120},
			{"vision", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "mmproj-Muse-Glimmer-1.5-30B-Q4_K_M.gguf", 1664293824},
			{"draft", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "dflash-Muse-Glimmer-1.5-30B-Q4_K_M.gguf", 1883987232},
		},
	},
	{
		ID: "muse-glimmer-1.5-30b-q6", Title: "Muse Glimmer 1.5 30B Q6", RealName: "Muse Glimmer 1.5 30B Q6", Maker: "Meta", Tier: 8, ActiveFrac: 0.945,
		Description: "Muse Glimmer kept more precisely, for answers a little closer to the original. Best with a 32 GB graphics card.",
		Vision:      true, Thinks: true, License: apache, extra: true,
		Files: []File{
			{"model", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "Muse-Glimmer-1.5-30B-UD-Q6_K_XL.gguf", 26245435936},
			{"vision", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "mmproj-Muse-Glimmer-1.5-30B-Q8_0.gguf", 2055298080},
			{"draft", "unsloth/Muse-Glimmer-1.5-30B-GGUF", "dflash-Muse-Glimmer-1.5-30B-Q4_K_M.gguf", 1883987232},
		},
	},
	{
		ID: "nemochonk-nano-95b-a7b", Title: "NemoChonk Nano 95B A7B", RealName: "NemoChonk Nano 95B A7B Preview", Maker: "Mistral", Tier: 8, ActiveFrac: 0.1036,
		Description: "The biggest model here, and quick for its size. Needs a computer with a lot of memory.",
		Vision:      true, Thinks: true, License: "Mistral 5 Ecosystem Open-Weight License", extra: true, needsNewEngine: true,
		Terms: "Free to use for people and most companies. A company that sells access to AI models, or that takes in more than 1 billion US dollars a year, needs a license from Mistral first.",
		Files: []File{
			{"model", "unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF", "UD-Q4_K_XL/NemoChonk-Nano-95B-A7B-Preview-UD-Q4_K_XL-00001-of-00002.gguf", 49524185280},
			{"model", "unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF", "UD-Q4_K_XL/NemoChonk-Nano-95B-A7B-Preview-UD-Q4_K_XL-00002-of-00002.gguf", 3858659584},
			{"vision", "unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF", "mmproj-F16.gguf", 3339516384},
			{"draft", "unsloth/NemoChonk-Nano-95B-A7B-Preview-GGUF", "mtp-NemoChonk-Nano-95B-A7B-Preview-Q8_0.gguf", 3530492736},
		},
	},
}

func init() {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "amd64" {
		All = slices.DeleteFunc(All, func(m Model) bool { return m.needsNewEngine })
	}
}

// ladder is the models the everyday recommendation is picked from, each a step
// up from the one before.
func ladder() []Model {
	var out []Model
	for _, m := range All {
		if !m.extra {
			out = append(out, m.here())
		}
	}
	return out
}

func Get(id string) (Model, bool) {
	for _, m := range All {
		if m.ID == id {
			return m.here(), true
		}
	}
	for _, m := range Customs() {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// BestInstalled is the model to fall back on when the chosen one is gone: the
// most capable installed built-in model, else a model file the user added.
func BestInstalled() (Model, bool) {
	for i := len(All) - 1; i >= 0; i-- {
		if m := All[i].here(); m.Installed() {
			return m, true
		}
	}
	for _, m := range Customs() {
		if m.Installed() {
			return m, true
		}
	}
	return Model{}, false
}

// Fit describes how well a model suits this computer.
type Fit struct {
	Model       Model   `json:"model"`
	Size        int64   `json:"size"`
	Installed   bool    `json:"installed"`
	Fits        bool    `json:"fits"`
	Speed       float64 `json:"speed"`       // estimated words-ish per second
	SpeedLabel  string  `json:"speedLabel"`  // "Very fast", "Fast", ...
	Note        string  `json:"note"`        // plain-language caution, if any
	Recommended bool    `json:"recommended"` // the pick for everyday chats
	ForCoding   bool    `json:"forCoding"`   // the pick for coding and research
	UsesGPU     bool    `json:"usesGpu"`
	EnoughDisk  bool    `json:"enoughDisk"`
}

const comfortableSpeed = 9.0 // tokens per second that feel responsive

// Evaluate estimates memory fit and speed of one model on this hardware.
func Evaluate(m Model, hw hardware.Info) Fit {
	const gib = float64(1 << 30)
	size := float64(m.TotalSize())
	need := (size-float64(m.OnDisk))*1.08 + 0.8*gib // working memory for the conversation
	active := float64(m.ModelSize()) * m.ActiveFrac

	ramBudget := float64(hw.RAM) * 0.6 // leave room for the user's other apps
	cpuBW := hw.MemBandwidth * 0.55 * 1e9

	f := Fit{Model: m, Size: m.TotalSize(), Installed: m.Installed()}
	f.EnoughDisk = hw.DiskFree == 0 || hw.DiskFree > uint64(size)+1<<30 || f.Installed

	var secsPerToken float64
	switch {
	case hw.UnifiedMemory:
		budget := float64(hw.RAM) * 0.70
		f.Fits = need <= budget
		f.UsesGPU = true
		secsPerToken = active / (hw.MemBandwidth * 0.65 * 1e9)
	default:
		g := hw.BestGPU()
		vram := 0.0
		if g != nil && g.VRAM >= 4<<30 {
			vram = float64(g.VRAM)*0.9 - 0.5*gib
		}
		if vram > 0 {
			f.UsesGPU = true
			gpuBW := hardware.GPUBandwidth(g) * 0.7 * 1e9
			if need <= vram {
				f.Fits = true
				secsPerToken = active / gpuBW
			} else {
				onCPU := math.Min(1, (need-vram)/need)
				f.Fits = need-vram <= ramBudget
				secsPerToken = active*onCPU/cpuBW + active*(1-onCPU)/gpuBW
			}
		} else {
			f.Fits = need <= ramBudget
			secsPerToken = active / cpuBW
		}
	}
	if secsPerToken > 0 {
		f.Speed = 1 / secsPerToken
	}
	switch {
	case f.Speed >= 30:
		f.SpeedLabel = "Very fast"
	case f.Speed >= 15:
		f.SpeedLabel = "Fast"
	case f.Speed >= 6:
		f.SpeedLabel = "Good"
	case f.Speed >= 3:
		f.SpeedLabel = "Slower"
	default:
		f.SpeedLabel = "Very slow"
	}
	switch {
	case !f.Fits:
		f.Note = "Needs more memory than this computer has free."
	case !f.EnoughDisk:
		f.Note = "Not enough free disk space."
	case f.Speed < 6:
		f.Note = "Smarter, but replies will come slowly on this computer."
	}
	return f
}

// Recommendation is what the welcome screen shows: three options from
// least to most powerful, with the picks for everyday chats and for coding and
// research marked. One model can be both.
type Recommendation struct {
	Options  []Fit         `json:"options"`
	Hardware hardware.Info `json:"hardware"`
}

// Recommend picks the model one tier below the most capable one that runs
// comfortably here, so replies (and reading web pages and files) stay quick.
// The stronger model is still offered as the "more capable" option. Tiers
// rank capability, not speed: some stronger models use only part of
// themselves per word, so the step down is skipped when it wouldn't be faster.
//
// Coding and research are worth a bigger download and a longer wait, so they
// have a pick of their own: see codingPick.
func Recommend(hw hardware.Info) Recommendation {
	models := ladder()
	fits := make([]Fit, len(models))
	best := 0
	for i, m := range models {
		fits[i] = Evaluate(m, hw)
		if safeChoice(m, fits[i], hw) {
			best = i
		}
	}
	if best > 0 && fits[best-1].Speed > fits[best].Speed {
		best--
	}
	fits[best].Recommended = true
	coding := codingPick(fits, best)
	fits[coding].ForCoding = true
	start := best - 1
	if start < 0 {
		start = 0
	}
	if start+3 > len(fits) {
		start = len(fits) - 3
	}
	// Don't offer a "more powerful" option that cannot run at all.
	if best == start+1 && start+2 < len(fits) && !fits[start+2].Fits && start > 0 {
		start--
	}
	// Both picks are always among the three. The rest are the nearest others.
	show := []int{best}
	for _, i := range []int{coding, start, start + 1, start + 2} {
		if len(show) < 3 && !slices.Contains(show, i) {
			show = append(show, i)
		}
	}
	slices.Sort(show)
	rec := Recommendation{Hardware: hw}
	for _, i := range show {
		rec.Options = append(rec.Options, fits[i])
	}
	return rec
}

// codingPick is the model for coding and research: Qwen 4 35B A3B wherever it
// fits and replies at a good speed. On a smaller computer it is the most
// capable model that thinks step by step and does the same, or else the
// everyday pick.
func codingPick(fits []Fit, everyday int) int {
	runs := func(f Fit) bool { return f.Fits && f.EnoughDisk && f.Speed >= 6 }
	pick := everyday
	for i, f := range fits {
		if !runs(f) {
			continue
		}
		if f.Model.ID == CodingPick {
			return i
		}
		if f.Model.Thinks {
			pick = i
		}
	}
	return pick
}

// safeChoice is deliberately conservative: everyday users keep other apps
// open, and big models also read documents and web pages slowly.
//   - graphics card with 6 GB+: the whole model must fit on the card
//   - Apple Silicon: at most half of the memory
//   - otherwise (processor only): at most 8 GB and a quarter of the memory
func safeChoice(m Model, f Fit, hw hardware.Info) bool {
	const gib = 1 << 30
	size := float64(m.TotalSize())
	need := size*1.08 + 0.8*gib
	switch {
	case hw.UnifiedMemory:
		return need <= float64(hw.RAM)*0.5 && f.Speed >= comfortableSpeed
	case hw.BestGPU() != nil && hw.BestGPU().VRAM >= 6*gib:
		if need <= float64(hw.BestGPU().VRAM)*0.85 && f.Speed >= comfortableSpeed {
			return true
		}
	}
	limit := math.Min(float64(hw.RAM)*0.25, 8*gib)
	return size <= limit && f.Speed >= 6
}

// EvaluateAll returns every model with its fit, for the Models page.
func EvaluateAll(hw hardware.Info) []Fit {
	picks := map[string]Fit{}
	for _, o := range Recommend(hw).Options {
		picks[o.Model.ID] = o
	}
	var out []Fit
	for _, m := range All {
		f := Evaluate(m.here(), hw)
		f.Recommended, f.ForCoding = picks[m.ID].Recommended, picks[m.ID].ForCoding
		out = append(out, f)
	}
	// Model files the user added come last.
	for _, m := range Customs() {
		out = append(out, Evaluate(m, hw))
	}
	return out
}
