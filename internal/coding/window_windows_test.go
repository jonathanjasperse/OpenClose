//go:build windows

package coding

import (
	"regexp"
	"strings"
	"testing"
)

// greeter.ps1 is a small app with windows: a field, buttons, a label that
// answers, and a message box.
const greeterPS1 = `Add-Type -AssemblyName System.Windows.Forms
$f = New-Object Windows.Forms.Form
$f.Text = "Greeter"
$f.Width = 360; $f.Height = 200
$t = New-Object Windows.Forms.TextBox
$t.Left = 10; $t.Top = 10; $t.Width = 200; $t.Text = "nobody"
$b = New-Object Windows.Forms.Button
$b.Left = 220; $b.Top = 8; $b.Width = 100; $b.Text = "Say hello"
$l = New-Object Windows.Forms.Label
$l.Left = 10; $l.Top = 50; $l.Width = 300; $l.Text = "Waiting"
$a = New-Object Windows.Forms.Button
$a.Left = 10; $a.Top = 90; $a.Width = 100; $a.Text = "About"
$b.Add_Click({ $l.Text = "Hello, " + $t.Text })
$a.Add_Click({ [void][Windows.Forms.MessageBox]::Show("Made for a test", "About Greeter") })
$f.AcceptButton = $b
$f.Controls.AddRange(@($t, $b, $l, $a))
Write-Output "Greeter is open"
[void][Windows.Forms.Application]::Run($f)
`

func TestWindowsCanBeLookedAtAndUsed(t *testing.T) {
	needSandbox(t)
	s, _ := lowProject(t, map[string]string{"greeter.ps1": greeterPS1})
	s.Live = NewLive()
	defer s.Live.Close()
	if !hasTool(s, "look_at_window") || !hasTool(s, "click_window") || !hasTool(s, "type_window") {
		t.Fatal("the window tools aren't offered")
	}
	out := callTool(t, s, "start_app", `{"path":"1","command":"powershell -NoProfile -ExecutionPolicy Bypass -File greeter.ps1"}`)
	t.Log(out)
	if !strings.Contains(out, `opened window 1 "Greeter"`) {
		t.Fatal(out)
	}
	out = callTool(t, s, "look_at_window", `{}`)
	t.Log(out)
	for _, want := range []string{`text field = "nobody"`, `button "Say hello"`, `label "Waiting"`, `button "About"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %s in:\n%s", want, out)
		}
	}
	// Typing into the field replaces what is there; Enter presses the
	// form's main button.
	out = callTool(t, s, "type_window", `{"at":"1","text":"Ada","keys":"Enter"}`)
	if !strings.Contains(out, `label "Hello, Ada"`) {
		t.Fatalf("typing and Enter didn't reach the app:\n%s", out)
	}
	callTool(t, s, "type_window", `{"at":"1","text":"Grace"}`)
	out = callTool(t, s, "click_window", `{"at":"Say hello"}`)
	if !strings.Contains(out, `Clicked [2] button "Say hello"`) || !strings.Contains(out, `label "Hello, Grace"`) {
		t.Fatalf("the click didn't reach the app:\n%s", out)
	}
	// A click at a place in the window reaches what is there, even though
	// this app doesn't know about display scaling.
	place := regexp.MustCompile(`button "Say hello" at (\d+,\d+)`).FindStringSubmatch(out)
	if place == nil {
		t.Fatal(out)
	}
	callTool(t, s, "type_window", `{"at":"1","text":"Linus"}`)
	out = callTool(t, s, "click_window", `{"at":"`+place[1]+`"}`)
	if !strings.Contains(out, "Clicked at "+place[1]) || !strings.Contains(out, `label "Hello, Linus"`) {
		t.Fatalf("the click at %s didn't reach the button:\n%s", place[1], out)
	}
	// A message box is a new window, looked at straight away.
	out = callTool(t, s, "click_window", `{"at":"About"}`)
	t.Log(out)
	if !strings.Contains(out, `A new window opened: 2 "About Greeter"`) || !strings.Contains(out, "Made for a test") {
		t.Fatalf("the message box wasn't shown:\n%s", out)
	}
	out = callTool(t, s, "click_window", `{"at":"OK"}`)
	if !strings.Contains(out, "The window closed.") || !strings.Contains(out, `Window 1 "Greeter"`) {
		t.Fatalf("closing the message box went wrong:\n%s", out)
	}
	// Keys that aren't keys, and points outside the window, are explained.
	if out := callTool(t, s, "type_window", `{"keys":"Hyper+Q"}`); !strings.Contains(out, "isn't a key") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "click_window", `{"at":"5000,5000"}`); !strings.Contains(out, "outside the window") {
		t.Fatal(out)
	}
	s.Live.Close()
	if out := callTool(t, s, "look_at_window", `{}`); !strings.HasPrefix(out, "Failed") {
		t.Fatalf("windows were looked at after the reply ended:\n%s", out)
	}
}

func TestKeysAreRead(t *testing.T) {
	keys, err := parseKeys("Ctrl+S, Down Down Enter F5")
	if err != nil || len(keys) != 5 || keys[0].vk != 'S' || len(keys[0].mods) != 1 || keys[0].mods[0] != 0x11 || keys[4].vk != 0x74 {
		t.Fatalf("%+v %v", keys, err)
	}
	if _, err := parseKeys("Ctrl+Banana"); err == nil {
		t.Fatal("a key that isn't one was accepted")
	}
}

func hasTool(s Session, name string) bool {
	for _, tl := range s.Tools() {
		if tl.Function.Name == name {
			return true
		}
	}
	return false
}
