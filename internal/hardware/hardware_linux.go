//go:build linux

package hardware

import (
	"bufio"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"openclose/internal/paths"
)

func detectPlatform(info *Info) {
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			kb, _ := strconv.ParseUint(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				info.RAM = kb * 1024
			case "MemAvailable:":
				info.FreeRAM = kb * 1024
			}
		}
		f.Close()
	}
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "model name") {
				if i := strings.Index(line, ":"); i > 0 {
					info.CPUName = strings.TrimSpace(line[i+1:])
					break
				}
			}
		}
	}
	var st unix.Statfs_t
	if unix.Statfs(paths.ModelsDir(), &st) == nil {
		info.DiskFree = uint64(st.Bavail) * uint64(st.Bsize)
	}
	info.MemBandwidth = 40
	// Physical cores = unique (physical id, core id) pairs.
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		seen := map[string]bool{}
		phys := ""
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case "physical id":
				phys = strings.TrimSpace(v)
			case "core id":
				seen[phys+"/"+strings.TrimSpace(v)] = true
			}
		}
		info.Cores = len(seen)
	}
	info.FastCores = fastCores()
}

// fastCores counts the fast cores of a processor that mixes two kinds, which
// Linux lists on their own. It is 0 for any other processor.
func fastCores() int {
	b, err := os.ReadFile("/sys/devices/cpu_core/cpus")
	if err != nil {
		return 0
	}
	seen := map[string]bool{} // the hardware threads of one core share a list
	for _, part := range strings.Split(strings.TrimSpace(string(b)), ",") {
		from, to, ranged := strings.Cut(part, "-")
		first, err := strconv.Atoi(from)
		if err != nil {
			continue
		}
		last := first
		if ranged {
			last, _ = strconv.Atoi(to)
		}
		for n := first; n <= last && n-first < 1024; n++ {
			if s, err := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(n) + "/topology/thread_siblings_list"); err == nil {
				seen[strings.TrimSpace(string(s))] = true
			}
		}
	}
	return len(seen)
}
