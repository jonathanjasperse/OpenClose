//go:build windows && e2e

package apps

// Works a real window, one made for this test. It shows on the screen for a
// few seconds, so leave the keyboard alone meanwhile. OPENCLOSE_NO_TYPING=1
// leaves out what needs the window in front.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
)

func TestE2EARealWindow(t *testing.T) {
	csc := filepath.Join(os.Getenv("WINDIR"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`)
	if _, err := os.Stat(csc); err != nil {
		t.Skip("no C# compiler to make the test window with")
	}
	dir := t.TempDir()
	src, exe := filepath.Join("testdata", "window.cs"), filepath.Join(dir, "AppsTest.exe")
	if out, err := exec.Command(csc, "/nologo", "/target:winexe", "/out:"+exe, src).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	cmd := exec.Command(exe)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()

	d, u := NewDesk(), &user{on: true, yes: true}
	turn := u.turn("a")
	do := func(name, args string, want ...string) string {
		t.Helper()
		at := time.Now()
		_, out := d.Call(context.Background(), turn, name, coding.ReadArgs(args))
		t.Logf("%s %s (%s)\n%s", name, args, time.Since(at).Round(time.Millisecond), out)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("no %q", w)
			}
		}
		return out
	}
	for i := 0; i < 40 && !strings.Contains(call(d, turn, "look_at_app", `{}`), "Apps Test Window"); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if out := do("look_at_app", `{"app":"apps test"}`, `button "Order"`, `field "Customer": empty`, `"Secret" (a password`, `"Remarks": "Keep this."`, `checkbox "Gift wrap", not ticked`); strings.Contains(out, "hush") {
		t.Error("the password was read")
	}
	do("use_app", `{"click":"Customer","text":"Ana Lind"}`, `"Customer": "Ana Lind"`)
	do("use_app", `{"click":"Gift wrap"}`, "Gift wrap\", ticked")
	do("use_app", `{"click":"Order"}`, "Ordered for Ana Lind as a gift")
	do("use_app", `{"click":"Secret","text":"x"}`, "only the user")
	do("use_app", `{"click":"Ask"}`, "Question", "OK")
	do("use_app", `{"click":"OK"}`, "Orders")
	if os.Getenv("OPENCLOSE_NO_TYPING") == "" {
		do("use_app", `{"click":"File"}`, `menu item "Reset"`)
		do("use_app", `{"click":"Reset"}`, "Reset done")
		do("use_app", `{"click":"Remarks","text":" And ünïcode ✓"}`, `text area "Remarks": "Keep this. And ünïcode ✓"`)
		do("use_app", `{"click":"Customer"}`)
		do("use_app", `{"text":"Bo","keys":"tab"}`, "Bo")
		turn.Shot = func(url string) {
			if len(url) < 2000 {
				t.Error("no picture")
			}
		}
		do("look_at_app", `{}`, "picture of the window is attached")
		do("use_app", `{"click":"400,170"}`, "Red clicked")
		turn.Shot = nil
	}
	do("close_app", `{"app":"Apps Test Window"}`, "is closed")

	list, err := platform().installed(context.Background())
	var never_, fine []string
	for _, p := range list {
		if never(p.name, p.target, "", "") != "" || neverID(p.id, p.target) != "" {
			never_ = append(never_, p.name)
		} else {
			fine = append(fine, p.name)
		}
	}
	t.Logf("%v: %d installed\nnever: %s\nfine: %d", err, len(list), strings.Join(never_, ", "), len(fine))
	t.Log(strings.Join(fine, ", "))
	if len(list) < 5 {
		t.Error("the Start menu came out empty")
	}
}
