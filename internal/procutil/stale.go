package procutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"openclose/internal/paths"
)

// Helper processes (the AI engine, the search service) are recorded by PID so
// that if OpenClose ever crashes without stopping them, the next launch cleans
// them up. On Windows the kill-on-close job object already handles crashes;
// this is the safety net for macOS and Linux (and belt-and-braces on Windows).

func pidFile(name string) string { return filepath.Join(paths.Sub("run"), name+".pid") }

// Track remembers a started helper process.
func Track(name string, cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = os.WriteFile(pidFile(name), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
}

// Untrack forgets a helper that was stopped normally.
func Untrack(name string) { _ = os.Remove(pidFile(name)) }

// SweepStale stops a helper left running by a previous crash. It only kills
// the recorded process if its executable is exactly exePath, so an unrelated
// program that happens to reuse the PID is never touched.
func SweepStale(name, exePath string) {
	b, err := os.ReadFile(pidFile(name))
	if err != nil {
		return
	}
	Untrack(name)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	img := imagePath(pid)
	if img == "" || !samePath(img, exePath) {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
