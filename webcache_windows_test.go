package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// clearWebCache reads two fields Wails keeps to itself, so a new version of
// Wails could quietly bring old pages back to the side panel.
func TestWebCacheIsReachable(t *testing.T) {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/wailsapp/wails/v2").Output()
	if err != nil {
		t.Skip("Wails' source isn't here")
	}
	root := filepath.Join(strings.TrimSpace(string(dir)), "internal")
	for file, want := range map[string]string{
		"frontend/desktop/windows/frontend.go":         `(?s)type Frontend struct \{.*?\schromium\s+\*edge\.Chromium.*?\smainWindow\s+\*Window`,
		"frontend/desktop/windows/winc/controlbase.go": `func \(cba \*ControlBase\) Invoke\(f func\(\)\) bool`,
		"app/app_production.go":                        `context\.WithValue\(ctx, "frontend", appFrontend\)`,
	} {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil || !regexp.MustCompile(want).Match(src) {
			t.Errorf("Wails changed %s, so webcache_windows.go needs a look (%v)", file, err)
		}
	}
}

func TestPrivateField(t *testing.T) {
	v := &struct{ hidden string }{"x"}
	if got := privateField(reflect.ValueOf(v).Elem(), "hidden"); got != "x" {
		t.Errorf("got %v", got)
	}
	if got := privateField(reflect.ValueOf(v).Elem(), "gone"); got != nil {
		t.Errorf("a field that isn't there gave %v", got)
	}
}
