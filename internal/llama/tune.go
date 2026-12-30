package llama

import (
	"os"

	"openclose/internal/catalog"
	"openclose/internal/hardware"
	"openclose/internal/strata"
)

// Choices are the settings someone fixed for a model under Advanced model
// settings. Whatever is left at its zero value is Auto, and Tune decides it.
type Choices struct {
	Engine       string // "llama" or "strata"
	Context      int
	KeyBits      int
	ValueBits    int
	Threads      int
	BatchThreads int
	Batch        int
	CacheMB      int    // -1 = keep none
	GPU          string // "on" or "off"
	MTP          string // "off" writes one word at a time
	IdleMinutes  int    // -1 = never unload
}

// Tuning is how the engine is started for a model: what was chosen for it,
// and the best this computer can do for everything else.
type Tuning struct {
	Context      int  `json:"context"`      // conversation length, in tokens
	KeyBits      int  `json:"keyBits"`      // precision of the conversation memory's keys
	ValueBits    int  `json:"valueBits"`    // and of its values
	Threads      int  `json:"threads"`      // processor threads while writing
	BatchThreads int  `json:"batchThreads"` // and while reading
	Batch        int  `json:"batch"`        // tokens read at a time
	CacheMB      int  `json:"cacheMB"`      // memory for conversations read earlier; -1 = none
	GPU          bool `json:"gpu"`          // use the graphics card
	MTP          bool `json:"mtp"`          // guess the next words with the model's MTP or draft
	IdleMinutes  int  `json:"idleMinutes"`  // unload after this long without use; -1 = never
	Checkpoints  int  `json:"-"`            // places in a conversation the engine can go back to

	Memory int64 `json:"memory"` // about how many bytes all this takes, without CacheMB
	Tight  bool  `json:"tight"`  // more than this computer can spare
}

// Model is what Tune needs to know about a model.
type Model struct {
	catalog.Design
	Draft  int64 // size of its MTP or draft file, 0 without one
	Vision int64 // size of its picture reader, 0 without one
}

// Describe gathers what Tune needs to know from an installed model's files.
func Describe(m catalog.Model) Model {
	size := func(role string) int64 {
		if info, err := os.Stat(m.LocalPath(role)); err == nil {
			return info.Size()
		}
		return 0
	}
	return Model{Design: m.Design(), Draft: size("draft"), Vision: size("vision")}
}

// Plan is how a model is started on this computer with the settings chosen
// for it.
func Plan(hw hardware.Info, m catalog.Model, want Choices) Launch {
	d := Describe(m)
	l := Launch{ModelID: m.ID, ModelPath: m.LocalPath("model"), Tuning: Tune(hw, d, want), Fixed: want, Engine: EngineFor(hw, m, want)}
	if l.Engine == strata.Name {
		l.StrataContext, l.StrataChats = d.StrataContext(want), strata.Chats(hw, m)
	}
	if d.Vision > 0 {
		l.VisionPath = m.LocalPath("vision")
	}
	if l.MTP {
		l.DraftPath = m.LocalPath("draft")
	}
	return l
}

// WithStrata is what a model runs with there: its own length of conversation, in
// the 8 bits Strata keeps it in.
func WithStrata(hw hardware.Info, m Model, want Choices) Tuning {
	t := Tune(hw, m, Choices{Context: m.StrataContext(want), KeyBits: 8, ValueBits: 8, MTP: want.MTP, IdleMinutes: want.IdleMinutes})
	t.GPU, t.MTP, t.Tight = true, want.MTP != "off", false
	return t
}

// StrataContext is how long a conversation is with Strata. It keeps the older
// part in memory, so a long one costs the card next to nothing.
func (m Model) StrataContext(want Choices) int {
	length := longContext
	if want.Context > 0 {
		length = want.Context
	}
	if m.Context > 0 {
		length = min(length, m.Context)
	}
	return length
}

// EngineFor is the engine a model runs with: strata.Name where that helps and
// it is installed, or "" for llama.cpp, which runs everything else. Strata
// decides more by itself, so when the user fixed something it has no say in,
// Auto takes the engine that does as they asked.
func EngineFor(hw hardware.Info, m catalog.Model, want Choices) string {
	fixed := want.GPU == "off" || want.KeyBits != 0 || want.ValueBits != 0 || want.Threads != 0 ||
		want.BatchThreads != 0 || want.Batch != 0 || want.CacheMB != 0
	switch want.Engine {
	case "":
		if !fixed && strata.Ready(hw, m) {
			return strata.Name
		}
	case strata.Name:
		if _, fits := strata.Fit(hw, m); fits && strata.Installed() {
			return strata.Name
		}
	}
	return ""
}

const (
	kib = int64(1 << 10)
	mib = int64(1 << 20)
	gib = int64(1 << 30)

	// longContext is how long a conversation Auto aims for: 128K tokens, enough
	// for a coding session with many files in it.
	longContext = 131072
)

// Tune picks the engine settings from the hardware and the model's design,
// around whatever was chosen for them already. The same input always gives the
// same answer, so a model is only loaded again when something changed.
//
// Coding needs long conversations and quick replies, so Tune aims for 128K
// tokens and gives up length only for one of two reasons. The first is memory:
// a longer conversation, or one kept more precisely, takes memory that Tune
// then saves elsewhere, so Auto turns to 8-bit, and earlier conversations get
// less room. The second is speed: on a graphics card the conversation takes the
// place of a part of the model, which then runs on the processor. See quick.
//
// These were measured on a Ryzen 9 7900X (12 cores, 24 threads) without a
// graphics card, on engine b13435:
//   - Writing wants every core. Without an MTP file, 6 and 12 threads wrote
//     17.4 and 19.2 tokens a second with Gemma 4 E4B, 14.8 and 15.2 with Qwen 4
//     35B at Q4, and 14.1 and 15.4 with it at Q6.
//   - Reading wants every hardware thread: 12 read 89 tokens a second and 24
//     read 116 (Qwen 4 35B at Q6).
//   - An MTP file is worth having: 23.2 tokens a second instead of 15.4. The
//     engine checks its guesses on the reading threads, so with one the writing
//     threads hardly matter: 22.8 on 6 and 23.2 on 12. On 6 reading threads it
//     fell to 18.
//   - An MTP layer in the model's own file is as good as a separate one. On
//     engine b13673 Qwen 4 35B at Q5 wrote code at 15.7 tokens a second without
//     one, 21.0 with its own and 20.4 with a separate file, and prose at 16.2,
//     18.5 and 18.1.
//   - A DFlash draft helps even more, as it guesses a whole block at once. Muse
//     Glimmer 1.5 30B at Q4 wrote code at 4.3 tokens a second without one, 11.4
//     with 3 guesses at a time and 15.8 with 7. Prose is harder to guess: 4.2,
//     7.5 and 6.9.
//   - The batch hardly matters: reading 512, 1024 and 2048 tokens at a time
//     gave 124, 127 and 129 tokens a second with Qwen 4 35B at Q6, and no
//     difference with Gemma 4 E4B. Each doubling takes more memory, about 200
//     MB and then 400 MB with a conversation of 178,000 tokens.
//   - 8-bit conversations read as fast as 16-bit ones: 125 and 127 tokens a
//     second with Qwen 4 35B at Q6, over 2,200 tokens. Earlier engines were a
//     quarter slower with them.
//
// A processor that mixes fast and slow cores writes on the fast ones, because
// each step waits for the slowest core. With only two of those it also uses
// slow ones, since two can't keep up with the memory. That is not measured.
//
// Nor is this, for want of a card to measure on. When part of a model stays
// beside the card, it is copied to the card once for every batch that is read,
// and Qwen 4 also sets its work up again each time, which took about a second
// (llama.cpp issue 35182). So batches are twice as big then. Someone who
// measured it with a 35B mixture-of-experts model on an Arc Pro B60 read 25 to
// 30% more at 2048 tokens than at 512, and much less at 4096.
func Tune(hw hardware.Info, m Model, want Choices) Tuning {
	t := Tuning{
		Threads:      max(hw.FastCores, min(4, hw.Cores)),
		BatchThreads: hw.Threads,
		Batch:        1024,
		Checkpoints:  8,
		IdleMinutes:  15,
		MTP:          (m.Draft > 0 || m.MTP) && want.MTP != "off",
	}
	if t.Threads == 0 {
		t.Threads = max(1, hw.Threads/2)
	}
	t.BatchThreads = max(t.BatchThreads, t.Threads)
	if want.Threads > 0 {
		t.Threads = min(want.Threads, t.BatchThreads)
	}
	if want.BatchThreads > 0 {
		t.BatchThreads = min(want.BatchThreads, t.BatchThreads)
	}
	if want.Batch > 0 {
		t.Batch = want.Batch
	}

	// A small graphics card would only hold a sliver of the model, and passing
	// work back and forth costs more than that saves.
	card := hw.BestGPU()
	t.GPU = want.GPU == "on" || want.GPU == "" && (hw.UnifiedMemory || card != nil && int64(card.VRAM) >= 4*gib)

	// Leave room for the user's other apps.
	room := int64(hw.RAM) * 60 / 100
	onCard := int64(0)
	switch {
	case !t.GPU:
	case hw.UnifiedMemory:
		room = int64(hw.RAM) * 70 / 100
	case card != nil:
		onCard = int64(card.VRAM) * 90 / 100
	}

	lengths := []int{longContext, 98304, 65536, 49152, 32768, 16384, 8192}
	if want.Context > 0 {
		lengths = []int{want.Context}
	}
	set := func(length, bits int) {
		if m.Context > 0 { // never longer than the model was made for
			length = min(length, m.Context)
		}
		t.Context, t.KeyBits, t.ValueBits = length, bits, bits
		if want.KeyBits > 0 {
			t.KeyBits = want.KeyBits
		}
		if want.ValueBits > 0 {
			t.ValueBits = want.ValueBits
		}
		t.Memory = m.memory(t)
	}
	// quick tells whether what goes beside the card leaves replies fast enough:
	// at 15 tokens a second or more, which the Models page calls fast, or
	// nearly as fast as with 32K. Anything shorter is little use for coding.
	set(32768, 8)
	usual := m.speed(hw, onCard, t.Memory)
	quick := func() bool {
		speed := m.speed(hw, onCard, t.Memory)
		return t.Context <= 32768 || want.Context > 0 || speed >= 15 || speed >= usual*0.85
	}
	// try settles on the longest conversation that fits, as precisely as it
	// can be kept. 8-bit takes half the memory but is a little less exact, so
	// it comes second. If only a part of the model goes on the card, it comes
	// first, because it makes that part bigger.
	fits := false
	batch := t.Batch
	try := func(room int64, lengths []int) {
		for _, length := range lengths {
			if onCard > 0 {
				t.Batch = batch
				for _, bits := range []int{16, 8} {
					if set(length, bits); t.Memory <= onCard {
						fits = true
						return
					}
				}
				if want.Batch == 0 && batch >= 1024 {
					t.Batch = 2048
				}
			}
			for _, bits := range []int{16, 8} {
				if onCard > 0 && bits == 16 {
					continue
				}
				if set(length, bits); t.Memory <= room && quick() {
					fits = true
					return
				}
			}
		}
	}
	try(onCard+room, lengths)
	if !fits {
		// The model itself is too big to leave much room. Cutting the
		// conversation short only helps if that saves a fair bit of memory,
		// and for many models it doesn't.
		if want.Batch == 0 {
			t.Batch, batch = 512, 512
		}
		try(m.memory(t)+int64(hw.RAM)/32, lengths)
	}

	// Reading a long conversation again takes minutes on a processor, so keep
	// earlier ones, with room for at least one whole conversation while there
	// is memory for that. It is never switched off to save memory: the
	// computer can move what is kept to the disk, and getting it back from
	// there is still far quicker than reading it again.
	spare := int64(hw.RAM)*80/100 - max(t.Memory-onCard, 0)
	keep := max(min(int64(hw.RAM)/8, 8*gib), min(m.conversation(t)+m.checkpoints(t), int64(hw.RAM)/4))
	t.CacheMB = max(int(min(keep, spare)/(512*mib))*512, 512)
	if want.CacheMB != 0 {
		t.CacheMB = max(want.CacheMB, -1)
	}

	// Some models can't take back what they read, so the engine puts
	// checkpoints in the conversation and returns to the last one that still
	// holds. A new message needs one of the newest. Older ones help when an
	// earlier message is changed, but all 32 can take gigabytes.
	more := t
	more.Checkpoints = 32
	if extra := m.memory(more) - t.Memory; spare-int64(max(t.CacheMB, 0))*mib >= extra {
		t.Checkpoints = more.Checkpoints
		t.Memory += extra
	}

	// Unloading forgets what was read. That is cheap for a short conversation
	// and not for a long one, so give those longer if the memory isn't needed.
	// Computers with 16 GB or less soon need it for something else.
	if t.Context > 32768 && spare >= keep && int64(hw.RAM) > 20*gib {
		t.IdleMinutes = 60
	}
	if want.IdleMinutes != 0 {
		t.IdleMinutes = max(want.IdleMinutes, -1)
	}
	t.Tight = hw.RAM > 0 && t.Memory-onCard > int64(hw.RAM)*90/100
	return t
}

// speed is about how many tokens a second a model writes that takes this much
// memory, with room for onCard of it on the graphics card. What doesn't fit
// there runs on the processor. It reckons like the Models page does
// (catalog.Evaluate), without MTP, so it is on the low side.
func (m Model) speed(hw hardware.Info, onCard, memory int64) float64 {
	bandwidth := hw.MemBandwidth
	if bandwidth <= 0 {
		bandwidth = 40
	}
	beside := 1.0
	if onCard > 0 {
		beside = min(1, float64(max(memory-onCard, 0))/float64(max(m.Weights, 1)))
	}
	each := beside / (bandwidth * 0.55e9)
	if beside < 1 {
		each += (1 - beside) / (hardware.GPUBandwidth(hw.BestGPU()) * 0.7e9)
	}
	return 1 / (float64(max(m.Active, 1)) * each)
}

// memory is about how many bytes a model takes with these settings: its
// weights, the files that help it, the conversation, the engine's working
// space, and about 1 GB for the engine itself.
func (m Model) memory(t Tuning) int64 {
	n := m.Weights + m.Vision + m.conversation(t) + m.checkpoints(t) + gib
	if t.MTP {
		n += m.Draft
	}
	return n + int64(t.Batch)*(224*kib+2*int64(t.Context))
}

// conversation is how many bytes a conversation of full length takes. The
// engine sets them aside when the model loads.
func (m Model) conversation(t Tuning) int64 {
	keys, values := m.Keys, m.Values
	if m.KVLayers == 0 {
		// The file doesn't say. This is what an 8B model has.
		keys, values = 32768, 32768
	}
	length := int64(t.Context)
	n := packed(length*keys, t.KeyBits) + packed(length*values, t.ValueBits)
	if m.Window > 0 {
		// Both of the engine's slots get a window, and what is being read.
		window := min(length, 2*m.Window+int64(t.Batch))
		n += packed(window*m.WindowKeys, t.KeyBits) + packed(window*m.WindowValues, t.ValueBits)
	}
	if t.MTP {
		// An MTP file remembers the conversation too, in one 16-bit layer.
		n += packed(length*(keys+values)/int64(max(m.KVLayers, 1)), 16)
	}
	return n + 2*m.State // one for each slot
}

// checkpoints is how many bytes the checkpoints of one conversation take. Each
// holds what the model can't work out again from the rest: its fixed-size state
// and the tokens in its window.
func (m Model) checkpoints(t Tuning) int64 {
	window := min(int64(t.Context), m.Window)
	return int64(t.Checkpoints) * (m.State + packed(window*m.WindowKeys, t.KeyBits) + packed(window*m.WindowValues, t.ValueBits))
}

// packed is how many bytes some numbers take at a precision. The compressed
// kinds come in blocks of 32 with a scale for each.
func packed(numbers int64, bits int) int64 {
	switch bits {
	case 4:
		return numbers * 18 / 32
	case 8:
		return numbers * 34 / 32
	case 32:
		return numbers * 4
	}
	return numbers * 2
}
