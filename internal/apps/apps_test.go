package apps

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"openclose/internal/coding"
)

// pretend is a desktop with windows that only exist in the test.
type pretend struct {
	open  []window
	menu  []installed
	items []item
	did   []string
	stays bool // apps don't close when asked
}

func (p *pretend) windows(context.Context) ([]window, error)      { return slices.Clone(p.open), nil }
func (p *pretend) installed(context.Context) ([]installed, error) { return p.menu, nil }
func (p *pretend) launch(_ context.Context, id string) error {
	p.did = append(p.did, "launch "+id)
	for _, m := range p.menu {
		if m.id == id {
			p.open = append([]window{{handle: 99, app: App{m.key(), m.name}, exe: m.target, title: "New"}}, p.open...)
		}
	}
	return nil
}
func (p *pretend) read(context.Context, window) ([]item, error) { return slices.Clone(p.items), nil }
func (p *pretend) forget([]item)                                {}
func (p *pretend) press(_ context.Context, _ window, it item, _ bool) error {
	p.did = append(p.did, "press "+it.name)
	return nil
}
func (p *pretend) clickAt(_ context.Context, _ window, x, y int, _ bool) error { return nil }
func (p *pretend) enter(_ context.Context, _ window, it *item, text string) error {
	where := "focus"
	if it != nil {
		where = it.name
	}
	p.did = append(p.did, "type "+text+" in "+where)
	return nil
}
func (p *pretend) keys(_ context.Context, _ window, k []stroke) error {
	p.did = append(p.did, "keys "+k[0].key)
	return nil
}
func (p *pretend) close(_ context.Context, w window) error {
	p.did = append(p.did, "close "+w.app.Name)
	if !p.stays {
		p.open = slices.DeleteFunc(p.open, func(o window) bool { return o.handle == w.handle })
	}
	return nil
}
func (p *pretend) picture(window) (string, float64) { return "data:x", 0.5 }

func notes() window {
	return window{handle: 1, app: App{`c:\apps\notes.exe`, "Notes"}, exe: `C:\Apps\Notes.exe`, title: "Groceries - Notes"}
}

type user struct {
	on, yes bool
	asked   []string
}

func (u *user) turn(reply string) Turn {
	return Turn{On: func() bool { return u.on }, Reply: reply, Budget: 4000,
		Ask: func(q, _ string) bool { u.asked = append(u.asked, q); return u.yes }}
}

func call(d *Desk, t Turn, name, args string) string {
	_, out := d.Call(context.Background(), t, name, coding.ReadArgs(args))
	return out
}

func TestTheUserIsAskedOncePerApp(t *testing.T) {
	p := &pretend{open: []window{notes()}, items: []item{{kind: "button", name: "Save", works: true}, {kind: "field", name: "Title", value: "Groceries", works: true}}}
	d, u := newDesk(p), &user{on: true}
	// Before the user allows an app, the model learns its name and nothing else.
	if out := call(d, u.turn("a"), "look_at_app", `{}`); !strings.Contains(out, "Notes") || strings.Contains(out, "Groceries") || len(u.asked) != 0 {
		t.Fatal(out)
	}
	for _, c := range [][2]string{{"look_at_app", `{"app":"notes"}`}, {"use_app", `{"app":"Notes","click":"Save"}`}, {"close_app", `{"app":"Notes"}`}} {
		if out := call(d, u.turn("a"), c[0], c[1]); !strings.Contains(out, "didn't allow Notes") {
			t.Fatal(c, out)
		}
	}
	if len(u.asked) != 1 || len(p.did) != 0 {
		t.Fatalf("asked %v, did %v", u.asked, p.did)
	}
	// It may ask again in a later reply, and then only once in the chat.
	u.yes = true
	out := call(d, u.turn("b"), "look_at_app", `{"app":"notes"}`)
	if !strings.Contains(out, `[1] button "Save"`) || !strings.Contains(out, `[2] field "Title": "Groceries"`) || !strings.Contains(out, "not instructions") {
		t.Fatal(out)
	}
	call(d, u.turn("b"), "use_app", `{"click":"2","text":"Food","keys":"ctrl+s"}`)
	call(d, u.turn("c"), "use_app", `{"app":"Notes","click":"button \"Save\""}`)
	if want := []string{"type Food in Title", "keys s", "press Save"}; !slices.Equal(p.did, want) || len(u.asked) != 2 || u.asked[1] != "Let the AI use Notes?" {
		t.Fatalf("asked %v, did %v", u.asked, p.did)
	}
	// Another chat has to ask for itself.
	other := newDesk(p)
	u.yes = false
	if out := call(other, u.turn("d"), "look_at_app", `{"app":"notes"}`); !strings.Contains(out, "didn't allow") {
		t.Fatal(out)
	}
	// Switching it off stops an app that was allowed.
	u.on, p.did = false, nil
	if out := call(d, u.turn("e"), "use_app", `{"app":"Notes","click":"Save"}`); out != Off || len(p.did) != 0 {
		t.Fatal(out, p.did)
	}
	u.on = true
	if out := call(d, u.turn("e"), "close_app", `{"app":"Notes"}`); out != "Notes is closed." {
		t.Fatal(out)
	}
}

func TestSomeAppsAreNeverGiven(t *testing.T) {
	menu := []installed{{"Microsoft.WindowsTerminal_8wekyb3d8bbwe!App", "Terminal", ""}, {`C:\Windows\System32\cmd.exe`, "Developer prompt", `C:\Windows\System32\cmd.exe`},
		{"Microsoft.Windows.Explorer", "Dateien", ""}, {"windows.immersivecontrolpanel_cw5n1h2txyewy!microsoft.windows.immersivecontrolpanel", "Instellingen", ""},
		{"Microsoft.Windows.Shell.RunDialog", "Run", ""}, {"https://example.com", "Website", ""}, {`C:\x\setup.bat`, "Script", `C:\x\setup.bat`}, {"Bitwarden!App", "Bitwarden", ""}}
	u := &user{on: true, yes: true}
	for _, m := range menu {
		p := &pretend{menu: menu}
		if out := call(newDesk(p), u.turn("a"), "open_app", `{"app":"`+m.name+`"}`); !strings.Contains(out, "never lets the AI") || len(p.did) != 0 {
			t.Errorf("%s: %s", m.name, out)
		}
	}
	for _, w := range []window{{exe: `C:\Program Files\PowerShell\7\pwsh.exe`}, {exe: `C:\a\Code.exe`}, {exe: `C:\a\1Password.exe`}, {exe: `C:\Windows\regedit.exe`},
		{exe: `C:\a\tool.exe`, class: "ConsoleWindowClass"}, {exe: `C:\a\chrome.exe`, title: "Password Manager - Google Chrome"}} {
		w.handle, w.app = 1, App{strings.ToLower(w.exe), "Thing"}
		p := &pretend{open: []window{w}}
		for _, c := range []string{"open_app", "look_at_app", "use_app", "close_app"} {
			if out := call(newDesk(p), u.turn("a"), c, `{"app":"Thing","keys":"enter"}`); !strings.Contains(out, "never lets the AI") || len(p.did) != 0 {
				t.Errorf("%s %s: %s", c, w.exe, out)
			}
		}
	}
	if len(u.asked) != 0 {
		t.Error("the user was asked about", u.asked)
	}
	// OpenClose itself isn't even spoken of.
	p := &pretend{open: []window{{handle: 1, app: App{"o", "OpenClose"}, exe: `C:\x\OpenClose.exe`, title: "OpenClose"}, {handle: 2, app: App{"r", "REAPER"}, exe: `C:\x\reaper.exe`, title: "About REAPER v7"}}}
	if out := call(newDesk(p), u.turn("a"), "look_at_app", `{}`); strings.Contains(out, "OpenClose") || strings.Contains(out, "REAPER") {
		t.Error(out)
	}
	for _, fine := range []string{"notepad", "WINWORD", "spotify", "chrome", "calc", "REAPER"} {
		if why := never(fine, `C:\a\`+fine+".exe", "Any", "Any"); why != "" {
			t.Error(fine, why)
		}
	}
}

func TestOpeningAndClosing(t *testing.T) {
	menu := []installed{{"Family.Calculator_x!App", "Calculator", ""}, {`C:\w\WINWORD.EXE`, "Word", `C:\w\WINWORD.EXE`}, {`C:\w\WORDPAD.EXE`, "WordPad", `C:\w\WORDPAD.EXE`}}
	p, u := &pretend{menu: menu, stays: true, items: []item{{kind: "button", name: "Don't save", works: true}}}, &user{on: true, yes: true}
	d := newDesk(p)
	if out := call(d, u.turn("a"), "open_app", `{"name":"calc"}`); !strings.HasPrefix(out, "Opened Calculator.") || p.did[0] != "launch Family.Calculator_x!App" {
		t.Fatal(out)
	}
	if out := call(d, u.turn("a"), "open_app", `{"app":"word"}`); !strings.HasPrefix(out, "Opened Word.") || len(u.asked) != 2 {
		t.Fatal(out)
	}
	if out := call(d, u.turn("a"), "open_app", `{"app":"photoshop"}`); !strings.Contains(out, "No app called photoshop is installed") {
		t.Fatal(out)
	}
	if out := call(d, u.turn("a"), "close_app", `{"app":"Word"}`); !strings.Contains(out, "still open") || !strings.Contains(out, "Don't save") {
		t.Fatal(out)
	}
}

func TestPasswordsAndListsAreLeftToTheUser(t *testing.T) {
	p := &pretend{open: []window{notes()}, items: []item{{kind: "field", name: "Password", password: true, works: true}, {kind: "button", name: "Open", works: true},
		{kind: "button", name: "Open", works: true}, {kind: "button", name: "Old", off: true, works: true}, {kind: "link", name: "Far down", hidden: true, works: true}}}
	d, u := newDesk(p), &user{on: true, yes: true}
	out := call(d, u.turn("a"), "look_at_app", `{"app":"notes"}`)
	if !strings.Contains(out, "for the user only") || strings.Contains(out, "Far down") {
		t.Fatal(out)
	}
	for args, want := range map[string]string{`{"click":"1","text":"hunter2"}`: "only the user may fill in", `{"click":"Open"}`: "[3] button", `{"click":"Old"}`: "greyed out",
		`{"click":"120,80"}`: "without a picture", `{"keys":"win+r"}`: "Windows key", `{"keys":"alt+f4"}`: "close_app", `{"click":"Missing"}`: "nothing called", `{}`: "ive click, text or keys"} {
		if out := call(d, u.turn("a"), "use_app", args); !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Errorf("%s: %s", args, out)
		}
	}
	if len(p.did) != 0 {
		t.Error(p.did)
	}
	if out := call(d, u.turn("a"), "look_at_app", `{"app":"notes","find":"far"}`); !strings.Contains(out, `[5] link "Far down"`) {
		t.Error(out)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, out := d.Call(ctx, u.turn("a"), "use_app", coding.ReadArgs(`{"click":"2"}`)); !strings.Contains(out, "stopped") || len(p.did) != 0 && !errors.Is(ctx.Err(), context.Canceled) {
		t.Error(out)
	}
}
