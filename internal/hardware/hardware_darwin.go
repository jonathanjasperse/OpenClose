//go:build darwin

package hardware

import (
	"runtime"
	"strings"

	"golang.org/x/sys/unix"

	"openclose/internal/paths"
)

func detectPlatform(info *Info) {
	if v, err := unix.SysctlUint64("hw.memsize"); err == nil {
		info.RAM = v
		info.FreeRAM = v / 2
	}
	if s, err := unix.Sysctl("machdep.cpu.brand_string"); err == nil {
		info.CPUName = strings.TrimSpace(s)
	}
	var st unix.Statfs_t
	if unix.Statfs(paths.ModelsDir(), &st) == nil {
		info.DiskFree = uint64(st.Bavail) * uint64(st.Bsize)
	}
	if n, err := unix.SysctlUint32("hw.physicalcpu"); err == nil {
		info.Cores = int(n)
	}
	// Apple Silicon mixes fast cores with slower ones that save power.
	if n, err := unix.SysctlUint32("hw.perflevel0.physicalcpu"); err == nil {
		info.FastCores = int(n)
	}
	if runtime.GOARCH == "arm64" {
		info.UnifiedMemory = true
		info.MemType = "Unified"
		info.MemBandwidth = appleBandwidth(info.CPUName)
		info.GPUs = []GPU{{Name: info.CPUName + " GPU", Vendor: "Apple", VRAM: info.RAM * 70 / 100, Discrete: false}}
		return
	}
	info.MemBandwidth = 35
}

// appleBandwidth maps an Apple Silicon chip to its memory bandwidth (GB/s).
func appleBandwidth(chip string) float64 {
	c := strings.ToLower(chip)
	table := []struct {
		key string
		bw  float64
	}{
		{"ultra", 800}, {"m5 max", 600}, {"m4 max", 546}, {"m3 max", 400}, {"m2 max", 400}, {"m1 max", 400},
		{"m5 pro", 300}, {"m4 pro", 273}, {"m3 pro", 150}, {"m2 pro", 200}, {"m1 pro", 200},
		{"m5", 150}, {"m4", 120}, {"m3", 100}, {"m2", 100}, {"m1", 68},
	}
	for _, t := range table {
		if strings.Contains(c, t.key) {
			return t.bw
		}
	}
	return 100
}
