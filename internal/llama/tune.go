package llama

import "openclose/internal/hardware"

// Tuning is how the engine is launched on this computer. All of it is chosen
// automatically; benchmarks behind each choice are noted below.
type Tuning struct {
	CtxSize      int  // conversation memory (tokens)
	UseGPU       bool // offload to the graphics card
	KVQuant      bool // store conversation memory at 8-bit
	Threads      int  // threads while writing (generation)
	BatchThreads int  // threads while reading (prompt processing)
}

// Tune picks the engine settings from the hardware, the size of the model's
// files and how much of the model is read for each word it writes (all of it
// for most models; a small share for mixture-of-experts models).
//
// Measured on a Ryzen 9 7900X (12 cores / 24 threads), CPU only:
//   - Writing is limited by memory speed: for Qwen 4 35B A3B, which reads about
//     2 GB per word, ~half the cores is fastest (6 threads 32 t/s vs 12
//     threads 30 t/s); more threads only add contention.
//   - A dense model that reads much more per word needs every core to pull it
//     from memory fast enough: Qwen 3.8 27B at Q3 (13 GB) writes 2.7 t/s on
//     6 threads and 3.7 t/s on 12. With its MTP file, 12 threads is the same
//     or up to 5% faster.
//   - Reading is limited by compute: every hardware thread helps
//     (24 threads 870 t/s vs 12 threads 569 t/s).
//   - 8-bit conversation memory costs ~25-30% reading speed on CPU, so it is
//     only used when memory is tight, or on a graphics card, where the saved
//     memory lets more of the model fit.
//
// End to end (app settings, 4.8k-token document): reading 448 -> 1025 t/s,
// writing 40.8 -> 42.9 t/s.
func Tune(hw hardware.Info, modelBytes, activeBytes int64) Tuning {
	const gib = float64(1 << 30)
	model := float64(modelBytes)
	var t Tuning
	var budget float64
	switch {
	case hw.UnifiedMemory:
		t.UseGPU = true
		budget = float64(hw.RAM) * 0.70
	default:
		budget = float64(hw.RAM) * 0.6
		if g := hw.BestGPU(); g != nil && g.VRAM >= 4<<30 {
			t.UseGPU = true
			budget += float64(g.VRAM) * 0.9
		}
	}
	spare := (budget - model) / gib
	switch {
	case spare >= 12:
		t.CtxSize = 32768
	case spare >= 4:
		t.CtxSize = 16384
	default:
		t.CtxSize = 8192
	}
	// Uncompressed memory for a full 32k conversation needs a few GB on top
	// of the model; compress only when that would be tight.
	t.KVQuant = t.UseGPU || spare < 8

	cores, threads := hw.Cores, hw.Threads
	if cores <= 0 {
		cores = max(1, threads/2)
	}
	if threads <= 0 {
		threads = cores
	}
	t.Threads = min(cores, max(4, cores/2))
	if activeBytes >= 8<<30 {
		t.Threads = cores
	}
	t.BatchThreads = max(threads, t.Threads)
	return t
}
