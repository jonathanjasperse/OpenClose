//go:build e2e

package chat

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"openclose/internal/coding"
	"openclose/internal/store"
)

// TestE2ECodingDesktop gives a real model two jobs on Windows: a small app
// with windows whose button greets the wrong name, which it has to start,
// try, fix and try again, and an audio plugin to test in REAPER and adjust
// in its window. The plugin is OPENCLOSE_TEST_PLUGIN, or 67Limit from the
// shared VST3 folder; that part is skipped without REAPER or a plugin.
func TestE2ECodingDesktop(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("apps with windows can be looked at only on Windows for now")
	}
	base := runnableDir(t)
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(base, "data"))
	svc, events := codingService(t)
	st := svc.Store.Settings()
	st.PluginTesting = true
	if err := svc.Store.SaveSettings(st); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(base, "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	greeter := `Add-Type -AssemblyName System.Windows.Forms
$form = New-Object Windows.Forms.Form
$form.Text = "Greeter"
$form.Width = 360; $form.Height = 200
$name = New-Object Windows.Forms.TextBox
$name.Left = 10; $name.Top = 10; $name.Width = 200
$hello = New-Object Windows.Forms.Button
$hello.Left = 220; $hello.Top = 8; $hello.Width = 100; $hello.Text = "Say hello"
$answer = New-Object Windows.Forms.Label
$answer.Left = 10; $answer.Top = 50; $answer.Width = 300; $answer.Text = "Type a name"
$hello.Add_Click({ $answer.Text = "Hello, " + $answer.Text })
$form.Controls.AddRange(@($name, $hello, $answer))
[void][Windows.Forms.Application]::Run($form)
`
	if err := os.WriteFile(filepath.Join(dir, "greeter.ps1"), []byte(greeter), 0o644); err != nil {
		t.Fatal(err)
	}
	plugin := os.Getenv("OPENCLOSE_TEST_PLUGIN")
	if plugin == "" {
		plugin = filepath.Join(os.Getenv("CommonProgramFiles"), "VST3", "67Limit.vst3")
	}
	hasPlugin := false
	if _, err := os.Stat(plugin); err == nil {
		to := filepath.Join(dir, "build", "Release", "VST3", filepath.Base(plugin))
		err := filepath.WalkDir(plugin, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(plugin, p)
			if e.IsDir() {
				return os.MkdirAll(filepath.Join(to, rel), 0o755)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(to, rel), data, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
		hasPlugin = true
	}
	f, err := coding.Link(dir)
	if err != nil {
		t.Fatal(err)
	}
	chatID := ""
	ask := func(text string) store.Message {
		t.Helper()
		start := time.Now()
		r, err := svc.Send(SendRequest{ChatID: chatID, Coding: true, Folders: []string{f.ID}, Permission: "yolo", Effort: "low", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		chatID = r.ChatID
		m := waitLogged(t, events, chatID, 40*time.Minute)
		t.Logf("=== %d steps in %s. Reply: %s", len(m.Actions), time.Since(start).Round(time.Second), m.Content)
		if m.Error != "" {
			t.Fatal(m.Error)
		}
		return m
	}
	results := func(m store.Message, tool string) []string {
		var out []string
		for _, a := range m.Actions {
			if strings.HasPrefix(a.Label, tool) {
				out = append(out, a.Result)
			}
		}
		return out
	}

	// 1. An app with windows: start it, try it, fix it, try it again.
	m := ask("greeter.ps1 is a small Windows app. Typing a name and clicking Say hello should show Hello and that name, but it doesn't. Start it with powershell -NoProfile -ExecutionPolicy Bypass -File greeter.ps1, try it, fix it, and try it again to check it works.")
	got, _ := os.ReadFile(filepath.Join(dir, "greeter.ps1"))
	if !strings.Contains(string(got), "$name.Text") {
		t.Errorf("the greeting isn't fixed:\n%s", got)
	}
	for _, tool := range []string{"start_app", "look_at_window"} {
		if len(results(m, tool)) == 0 {
			t.Errorf("it didn't use %s", tool)
		}
	}
	greeted := false
	for _, r := range append(results(m, "click_window"), results(m, "type_window")...) {
		greeted = greeted || strings.Contains(r, `label "Hello, `) && !strings.Contains(r, `label "Hello, Type a name"`)
	}
	if !greeted {
		t.Error("it never saw the fixed greeting after a click")
	}

	if !hasPlugin || !strings.Contains(strings.Join(toolNames(svc, chatID, f.ID), " "), "test_plugin") {
		t.Log("REAPER or a plugin to test isn't here, so plugins weren't tried.")
		return
	}

	// 2. A plugin: test it in REAPER, then change a setting in its window.
	m = ask("Test the plugin in this project in REAPER and tell me in a few sentences what it does to sound and whether anything is wrong.")
	if len(results(m, "test_plugin")) == 0 {
		t.Fatal("it didn't test the plugin")
	}
	m = ask("Open the plugin again, turn its threshold down to about -12 dB in its window, and send me a screenshot of the window.")
	if len(results(m, "click_window")) == 0 {
		t.Error("it didn't use the plugin's window")
	}
	sent := 0
	for _, a := range m.Actions {
		if a.Shot != nil {
			sent++
			t.Logf("Sent a %dx%d screenshot: %s", a.Shot.Width, a.Shot.Height, a.Result)
		}
	}
	if sent == 0 && svc.LLM.Vision() {
		t.Error("it didn't send a screenshot")
	}
}

// toolNames lists the tools a coding chat in the folder is offered.
func toolNames(svc *Service, chatID, folder string) []string {
	s := coding.Session{Folders: []string{folder}, Permission: "yolo", Live: coding.NewLive(), Plugins: svc.Store.Settings().PluginTesting}
	defer s.Live.Close()
	var names []string
	for _, tl := range s.Tools() {
		names = append(names, tl.Function.Name)
	}
	return names
}
