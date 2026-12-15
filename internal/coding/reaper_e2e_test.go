//go:build windows && e2e

package coding

// A real plugin in a real REAPER. It needs REAPER installed and a VST3
// plugin to test: OPENCLOSE_TEST_PLUGIN, or 67Limit in the shared VST3
// folder. Run it with go test -tags e2e -run E2EReaper -v ./internal/coding/

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	win "golang.org/x/sys/windows"
)

func TestE2EReaperPlugin(t *testing.T) {
	needSandbox(t)
	if reaperPath() == "" {
		t.Skip("REAPER isn't installed")
	}
	plugin := os.Getenv("OPENCLOSE_TEST_PLUGIN")
	if plugin == "" {
		common, _ := win.KnownFolderPath(win.FOLDERID_ProgramFilesCommon, 0)
		plugin = filepath.Join(common, "VST3", "67Limit.vst3")
	}
	if !exists(plugin) {
		t.Skip("no plugin to test: set OPENCLOSE_TEST_PLUGIN to a .vst3")
	}
	s, dir := lowProject(t, map[string]string{"README.md": "A plugin."})
	// A copy of the plugin, where a build would put it.
	to := filepath.Join(dir, "build", "Release", "VST3", filepath.Base(plugin))
	err := filepath.WalkDir(plugin, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(plugin, p)
		if e.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		return copyFile(p, filepath.Join(to, rel))
	})
	if err != nil {
		t.Fatal(err)
	}
	var shots int
	s.Plugins, s.Vision = true, true
	s.SendShot = func(data []byte, mime, caption string) (string, error) {
		shots++
		// OPENCLOSE_SHOT_DIR keeps the screenshots, to look at them.
		if keep := os.Getenv("OPENCLOSE_SHOT_DIR"); keep != "" {
			os.WriteFile(filepath.Join(keep, "plugin-window.png"), data, 0o644)
		}
		return "shot", nil
	}
	s.Live = NewLive()
	defer s.Live.Close()

	out := callTool(t, s, "test_plugin", `{"path":"1"}`)
	t.Log(out)
	for _, want := range []string{"Testing 1/build/Release/VST3/", "REAPER loaded it as", "Parameters (", "Its window opens"} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q in the report", want)
		}
	}
	if strings.Contains(out, "crashed") || strings.Contains(out, "test script failed") {
		t.Fatal("the test itself went wrong")
	}
	if s.Live.TakeShot() == "" {
		t.Fatal("no picture of the plugin's window for the AI")
	}

	out = callTool(t, s, "reaper_script", `{"code":"local tr = reaper.GetTrack(0, 0)\nlocal _, name = reaper.TrackFX_GetFXName(tr, 0)\nprint(name, reaper.TrackFX_GetNumParams(tr, 0))"}`)
	t.Log(out)
	if !strings.Contains(out, "VST3") {
		t.Fatal("the script didn't print the plugin's name")
	}
	out = callTool(t, s, "reaper_script", `{"code":"error('on purpose')"}`)
	t.Log(out)
	if !strings.Contains(out, "on purpose") {
		t.Fatal("the script's error wasn't shown")
	}
	// The example the tool gives works, and wrong names are put right.
	code, _ := json.Marshal(map[string]string{"code": reaperExample})
	out = callTool(t, s, "reaper_script", string(code))
	t.Log(out)
	if !strings.Contains(out, "\tWet\t") || strings.Count(out, "\n") < 4 {
		t.Fatal("the example didn't list the parameters")
	}
	out = callTool(t, s, "reaper_script", `{"code":"local tr = reaper.GetTrack(0, 0)\nprint(reaper.TrackFX_GetParamFormatted(tr, 0, 0))"}`)
	t.Log(out)
	if !strings.Contains(out, "REAPER has no reaper.TrackFX_GetParamFormatted") || !strings.Contains(out, "reaper.TrackFX_GetFormattedParamValue") {
		t.Fatal("a wrong name wasn't put right")
	}
	out = callTool(t, s, "reaper_script", `{"code":"print(GetTrack(0, 0))"}`)
	t.Log(out)
	if !strings.Contains(out, "It is reaper.GetTrack.") {
		t.Fatal("a missing reaper. wasn't pointed out")
	}

	out = callTool(t, s, "look_at_window", `{}`)
	t.Log(out)
	if !strings.Contains(out, "Open windows:") || strings.Contains(out, "About REAPER") {
		t.Fatal("the windows weren't listed, or REAPER's reminder was")
	}
	// Dragging REAPER's wet knob down turns it down.
	knob := regexp.MustCompile(`\[(\d+)\] knob at (\d+),(\d+)`).FindStringSubmatch(out)
	if knob == nil {
		t.Fatal("REAPER's wet knob wasn't listed")
	}
	y, _ := strconv.Atoi(knob[3])
	out = callTool(t, s, "click_window", `{"at":"`+knob[1]+`","drag_to":"`+knob[2]+`,`+strconv.Itoa(y+40)+`"}`)
	t.Log(out)
	if !strings.Contains(out, "Dragged from [") {
		t.Fatal("the drag wasn't made")
	}
	if !strings.Contains(out, "The plugin's parameters changed: Wet 100 → ") {
		t.Fatal("what the drag changed wasn't said")
	}
	out = callTool(t, s, "reaper_script", `{"code":"local tr = reaper.GetTrack(0, 0)\nprint(reaper.TrackFX_GetParam(tr, 0, reaper.TrackFX_GetParamFromIdent(tr, 0, ':wet')))"}`)
	t.Log(out)
	printed := strings.Fields(strings.TrimPrefix(out, "It printed:"))
	if len(printed) == 0 {
		t.Fatal(out)
	}
	if wet, err := strconv.ParseFloat(printed[0], 64); err != nil || wet > 0.95 {
		t.Fatalf("the knob didn't turn: %s", out)
	}
	// In 67Limit's own window, made with JUCE, a drag down its threshold
	// fader lowers the threshold, as the AI dragged it in a real chat.
	if strings.EqualFold(filepath.Base(plugin), "67Limit.vst3") {
		out = callTool(t, s, "click_window", `{"window":"VST3","at":"115,212","drag_to":"115,268"}`)
		t.Log(out)
		if !strings.Contains(out, "The plugin's parameters changed: Threshold 0.0 → -") {
			t.Fatal("dragging the threshold fader didn't lower it")
		}
	}
	out = callTool(t, s, "send_screenshot", `{"window":"VST3","caption":"The plugin"}`)
	t.Log(out)
	if shots != 1 {
		t.Fatal("no screenshot was sent")
	}
	s.Live.Close()
	if out := callTool(t, s, "reaper_script", `{"code":"print(1)"}`); !strings.HasPrefix(out, "Failed") {
		t.Fatalf("REAPER answered after the reply ended:\n%s", out)
	}
}
