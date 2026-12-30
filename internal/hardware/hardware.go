// Package hardware inspects the computer so OpenClose can pick the right model
// and the fastest settings automatically.
package hardware

import (
	"bytes"
	"context"
	"encoding/csv"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"openclose/internal/procutil"
)

type GPU struct {
	Name     string `json:"name"`
	Vendor   string `json:"vendor"`
	VRAM     uint64 `json:"vram"`
	Discrete bool   `json:"discrete"`
	Driver   string `json:"-"` // version of an NVIDIA card's driver, if known
}

type Info struct {
	OS            string  `json:"os"`
	Arch          string  `json:"arch"`
	CPUName       string  `json:"cpuName"`
	Threads       int     `json:"threads"` // logical processors
	Cores         int     `json:"cores"`   // physical cores
	FastCores     int     `json:"-"`       // cores of the fastest kind (all of them, unless the processor mixes two kinds)
	RAM           uint64  `json:"ram"`
	FreeRAM       uint64  `json:"freeRam"`
	GPUs          []GPU   `json:"gpus"`
	UnifiedMemory bool    `json:"unifiedMemory"`
	MemBandwidth  float64 `json:"memBandwidth"` // GB/s, system RAM (or unified memory)
	MemType       string  `json:"memType"`
	DiskFree      uint64  `json:"diskFree"`
	Summary       string  `json:"summary"` // plain-language description for the UI
}

// BestGPU returns the discrete GPU with the most memory, if any.
func (i Info) BestGPU() *GPU {
	var best *GPU
	for k := range i.GPUs {
		g := &i.GPUs[k]
		if !g.Discrete {
			continue
		}
		if best == nil || g.VRAM > best.VRAM {
			best = g
		}
	}
	return best
}

// GPUBandwidth estimates the memory bandwidth (GB/s) of a graphics card.
func GPUBandwidth(g *GPU) float64 {
	if g == nil {
		return 0
	}
	n := strings.ToUpper(g.Name)
	table := []struct {
		key string
		bw  float64
	}{
		{"RTX 5090", 1790}, {"RTX 5080", 960}, {"RTX 5070", 670}, {"RTX 5060", 450},
		{"RTX 4090", 1000}, {"RTX 4080", 720}, {"RTX 4070", 500}, {"RTX 4060", 280},
		{"RTX 3090", 930}, {"RTX 3080", 760}, {"RTX 3070", 450}, {"RTX 3060 TI", 448}, {"RTX 3060", 360},
		{"RTX 20", 400}, {"GTX 16", 260}, {"GTX 10", 220}, {"GTX 9", 140},
		{"RX 9070", 640}, {"RX 7900", 900}, {"RX 7800", 620}, {"RX 7700", 430}, {"RX 7600", 280},
		{"RX 6", 420}, {"ARC B", 450}, {"ARC A7", 500}, {"ARC A", 300},
	}
	for _, t := range table {
		if strings.Contains(n, t.key) {
			return t.bw
		}
	}
	gb := float64(g.VRAM) / (1 << 30)
	switch {
	case gb >= 16:
		return 600
	case gb >= 8:
		return 380
	case gb >= 6:
		return 300
	default:
		return 150
	}
}

var (
	cacheMu sync.Mutex
	cached  *Info
)

// Detect gathers hardware info. The result is cached after the first call.
func Detect() Info {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cached != nil {
		return *cached
	}
	info := Info{OS: runtime.GOOS, Arch: runtime.GOARCH, Threads: runtime.NumCPU()}
	detectPlatform(&info)
	mergeNvidiaSMI(&info)
	sort.SliceStable(info.GPUs, func(a, b int) bool { return info.GPUs[a].VRAM > info.GPUs[b].VRAM })
	if info.Cores <= 0 || info.Cores > info.Threads {
		info.Cores = max(1, info.Threads/2) // typical with hyper-threading
	}
	if info.FastCores <= 0 || info.FastCores > info.Cores {
		info.FastCores = info.Cores
	}
	if info.MemBandwidth <= 0 {
		info.MemBandwidth = 40
	}
	info.Summary = summarize(info)
	cached = &info
	return info
}

// Refresh forgets the cached result (e.g. after the models folder changes).
func Refresh() {
	cacheMu.Lock()
	cached = nil
	cacheMu.Unlock()
}

func summarize(i Info) string {
	gb := func(b uint64) string { return strconv.Itoa(int((float64(b)/(1<<30))+0.5)) + " GB" }
	parts := []string{}
	if i.CPUName != "" {
		parts = append(parts, i.CPUName)
	}
	if i.RAM > 0 {
		if i.UnifiedMemory {
			parts = append(parts, gb(i.RAM)+" unified memory")
		} else {
			parts = append(parts, gb(i.RAM)+" memory")
		}
	}
	if g := i.BestGPU(); g != nil && g.VRAM > 0 {
		parts = append(parts, g.Name+" ("+gb(g.VRAM)+")")
	}
	return strings.Join(parts, " · ")
}

// mergeNvidiaSMI uses nvidia-smi (when present) for exact NVIDIA memory sizes.
func mergeNvidiaSMI(info *Info) {
	if runtime.GOOS == "darwin" {
		return
	}
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader,nounits")
	procutil.Prepare(cmd)
	out, err := cmd.Output()
	if err != nil {
		return
	}
	r := csv.NewReader(bytes.NewReader(out))
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return
	}
	// nvidia-smi only lists cards that are really installed; drop NVIDIA
	// entries left in the registry by old, removed cards.
	present := map[string]bool{}
	for _, row := range rows {
		if len(row) > 0 {
			present[strings.ToLower(strings.TrimSpace(row[0]))] = true
		}
	}
	kept := info.GPUs[:0]
	for _, g := range info.GPUs {
		if g.Vendor != "NVIDIA" || present[strings.ToLower(g.Name)] {
			kept = append(kept, g)
		}
	}
	info.GPUs = kept
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		name := strings.TrimSpace(row[0])
		mib, _ := strconv.ParseFloat(strings.TrimSpace(row[1]), 64)
		vram := uint64(mib * 1024 * 1024)
		driver := ""
		if len(row) > 2 {
			driver = strings.TrimSpace(row[2])
		}
		found := false
		for k := range info.GPUs {
			if strings.EqualFold(info.GPUs[k].Name, name) {
				info.GPUs[k].VRAM = vram
				info.GPUs[k].Discrete = true
				info.GPUs[k].Driver = driver
				found = true
			}
		}
		if !found {
			info.GPUs = append(info.GPUs, GPU{Name: name, Vendor: "NVIDIA", VRAM: vram, Discrete: true, Driver: driver})
		}
	}
}

func vendorOf(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "nvidia") || strings.Contains(n, "geforce") || strings.Contains(n, "quadro") || strings.Contains(n, "rtx"):
		return "NVIDIA"
	case strings.Contains(n, "amd") || strings.Contains(n, "radeon"):
		return "AMD"
	case strings.Contains(n, "intel") || strings.Contains(n, "arc"):
		return "Intel"
	case strings.Contains(n, "apple"):
		return "Apple"
	}
	return ""
}

// isDiscrete guesses whether a GPU has its own memory worth using.
func isDiscrete(name string, vram uint64) bool {
	n := strings.ToLower(name)
	if strings.Contains(n, "microsoft basic") || strings.Contains(n, "remote") || strings.Contains(n, "virtual") || strings.Contains(n, "parsec") {
		return false
	}
	// Integrated Radeon/Intel graphics report a small carve-out.
	if (n == "amd radeon(tm) graphics" || strings.Contains(n, "uhd graphics") || strings.Contains(n, "iris")) && vram < 3<<30 {
		return false
	}
	return vram >= 1<<30
}
