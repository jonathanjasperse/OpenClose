//go:build windows

package hardware

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"openclose/internal/paths"
	"openclose/internal/procutil"
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	kernel32                               = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx               = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetPhysicallyInstalledSystemMemory = kernel32.NewProc("GetPhysicallyInstalledSystemMemory")
	procGetLogicalProcessorInformationEx   = kernel32.NewProc("GetLogicalProcessorInformationEx")
)

func detectPlatform(info *Info) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		info.RAM = ms.TotalPhys
		info.FreeRAM = ms.AvailPhys
	}
	// Report installed memory (64 GB) rather than the slightly smaller amount
	// Windows can use (63.1 GB), matching what the user sees in Settings.
	var kb uint64
	if r, _, _ := procGetPhysicallyInstalledSystemMemory.Call(uintptr(unsafe.Pointer(&kb))); r != 0 && kb*1024 > info.RAM {
		info.RAM = kb * 1024
	}

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		if s, _, err := k.GetStringValue("ProcessorNameString"); err == nil {
			info.CPUName = strings.Join(strings.Fields(s), " ")
		}
		k.Close()
	}

	info.GPUs = registryGPUs()

	var free, total, totalFree uint64
	dir, _ := windows.UTF16PtrFromString(paths.ModelsDir())
	if windows.GetDiskFreeSpaceEx(dir, &free, &total, &totalFree) == nil {
		info.DiskFree = free
	}

	info.MemBandwidth, info.MemType = memoryBandwidth()
	if info.Cores, info.FastCores = processorCores(); info.Cores == 0 {
		info.Cores = physicalCores()
	}
}

// processorCores asks Windows for the processor's cores, and how many of them
// are the fast kind. Some processors mix fast cores with slower ones that save
// power. Both are 0 if Windows doesn't say.
func processorCores() (cores, fast int) {
	const relationProcessorCore = 0
	var size uint32
	procGetLogicalProcessorInformationEx.Call(relationProcessorCore, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 || size > 1<<20 {
		return 0, 0
	}
	buf := make([]byte, size)
	if r, _, _ := procGetLogicalProcessorInformationEx.Call(relationProcessorCore, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
		return 0, 0
	}
	return coresIn(buf[:min(int(size), len(buf))])
}

// coresIn counts the cores in Windows' list of them. Each entry starts with
// its kind and its length, and the tenth byte grades how fast the core is.
func coresIn(list []byte) (cores, fast int) {
	best := -1
	for len(list) >= 10 {
		size := int(binary.LittleEndian.Uint32(list[4:]))
		if size < 10 || size > len(list) {
			break
		}
		if grade := int(list[9]); grade > best {
			best, fast = grade, 1
		} else if grade == best {
			fast++
		}
		cores++
		list = list[size:]
	}
	return cores, fast
}

// registryGPUs reads display adapters and their 64-bit memory size from the
// driver registry keys (WMI caps this value at 4 GB).
func registryGPUs() []GPU {
	const classKey = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, classKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer root.Close()
	names, _ := root.ReadSubKeyNames(-1)
	var gpus []GPU
	seen := map[string]bool{}
	for _, n := range names {
		if len(n) != 4 {
			continue
		}
		k, err := registry.OpenKey(root, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, _ := k.GetStringValue("DriverDesc")
		var vram uint64
		if v, _, err := k.GetIntegerValue("HardwareInformation.qwMemorySize"); err == nil {
			vram = v
		} else if b, _, err := k.GetBinaryValue("HardwareInformation.MemorySize"); err == nil && len(b) >= 4 {
			if len(b) >= 8 {
				vram = binary.LittleEndian.Uint64(b)
			} else {
				vram = uint64(binary.LittleEndian.Uint32(b))
			}
		} else if v, _, err := k.GetIntegerValue("HardwareInformation.MemorySize"); err == nil {
			vram = v
		}
		k.Close()
		if desc == "" || seen[desc] {
			continue
		}
		seen[desc] = true
		gpus = append(gpus, GPU{Name: desc, Vendor: vendorOf(desc), VRAM: vram, Discrete: isDiscrete(desc, vram)})
	}
	return gpus
}

// memoryBandwidth estimates RAM bandwidth from module speed and count.
func memoryBandwidth() (float64, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		"Get-CimInstance Win32_PhysicalMemory | Select-Object ConfiguredClockSpeed,Speed,SMBIOSMemoryType | ConvertTo-Json -Compress")
	procutil.Prepare(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return 40, ""
	}
	type mod struct {
		ConfiguredClockSpeed int
		Speed                int
		SMBIOSMemoryType     int
	}
	var mods []mod
	s := strings.TrimSpace(string(out))
	if strings.HasPrefix(s, "{") {
		var m mod
		if json.Unmarshal([]byte(s), &m) == nil {
			mods = []mod{m}
		}
	} else {
		_ = json.Unmarshal([]byte(s), &mods)
	}
	if len(mods) == 0 {
		return 40, ""
	}
	speed := mods[0].ConfiguredClockSpeed
	if speed == 0 {
		speed = mods[0].Speed
	}
	memType := ""
	switch mods[0].SMBIOSMemoryType {
	case 34, 35:
		memType = "DDR5"
	case 26:
		memType = "DDR4"
	case 24:
		memType = "DDR3"
	}
	if speed == 0 {
		switch memType {
		case "DDR5":
			return 64, memType
		case "DDR4":
			return 40, memType
		}
		return 30, memType
	}
	channels := len(mods)
	if channels > 2 {
		channels = 2 // consumer desktops/laptops are dual channel
	}
	if channels < 1 {
		channels = 1
	}
	// Laptops with soldered LPDDR often report one module but run dual channel.
	if len(mods) == 1 && speed >= 4800 {
		channels = 2
	}
	return float64(speed) * 8 * float64(channels) / 1000, memType
}

// physicalCores counts CPU cores (not hyper-threads).
func physicalCores() int {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		"(Get-CimInstance Win32_Processor | Measure-Object -Property NumberOfCores -Sum).Sum")
	procutil.Prepare(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}
