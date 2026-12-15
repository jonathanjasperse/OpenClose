package procutil

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestSweepStale(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("uses ping.exe")
	}
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	exe, err := exec.LookPath("ping")
	if err != nil {
		t.Skip("ping not found")
	}
	start := func() *exec.Cmd {
		c := exec.Command(exe, "-n", "60", "127.0.0.1")
		Prepare(c)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	alive := func(c *exec.Cmd) bool { return imagePath(c.Process.Pid) != "" }

	// A recorded process whose executable doesn't match must be left alone.
	c := start()
	defer c.Process.Kill()
	Track("engine", c)
	SweepStale("engine", `C:\Some\Other\llama-server.exe`)
	time.Sleep(300 * time.Millisecond)
	if !alive(c) {
		t.Fatal("killed a process that wasn't ours")
	}

	// A leftover of ours is stopped.
	Track("engine", c)
	SweepStale("engine", exe)
	c.Wait()
	if alive(c) {
		t.Fatal("leftover helper still running")
	}
}
