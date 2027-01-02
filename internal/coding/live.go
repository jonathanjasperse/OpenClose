package coding

// Live is what lasts while one reply is written: the copies of projects that
// commands run in, apps the AI started with start_app from them, and the
// browser it looks at them with. When the reply ends they are stopped, except
// for web apps, which stay up for the user, and the copies wait for the chat's
// next reply (keep.go).

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Live struct {
	mu      sync.Mutex
	copies  map[string]*box // by project ID, see copies.go
	apps    map[string]*app // by project ID
	last    *app            // the one started most recently
	browser *browser
	shot    string // the newest screenshot, until the chat takes it
	closed  bool   // no reply is using it
	leave   bool   // nothing may stay when the reply ends
	// resting and rested end what looks after kept apps between replies.
	resting, rested chan struct{}
	// stale says files changed, or an app restarted, since the open page
	// was loaded, so it still runs the old code until it is loaded again.
	stale bool

	// desk is the hidden desktop apps with windows run on, and screen what
	// the window tools remember about their windows.
	desk   *desktop
	screen windowState
	// reaper is REAPER, when test_plugin or reaper_script started it, and
	// pluginFile the plugin test_plugin loaded in it.
	reaper     *reaperRun
	pluginFile string
	// adb and emulator are the reply's own, on adbPort, once it needed them.
	adb      *process
	adbBox   *box
	adbPort  int
	emulator *emulator
	// phoneApp is the app opened on the emulator last. It outlasts the
	// emulator, so that a later reply can send a picture of it.
	phoneApp *phoneApp

	// Libraries lets pages load code libraries from libraryHosts. Set it
	// before the first page is opened.
	Libraries bool
	// Android gives commands the Android tools, and the AI an emulator to try
	// apps in. Set it before the first command runs.
	Android bool
	// Commands is where the commands it runs are kept for the user to see.
	// Set it before the first one runs.
	Commands *CommandLog
	// known is the content the AI last saw of each file, as a hash, by project
	// and path. Another chat, or the user, may change a file meanwhile.
	known map[string]string
}

// saw remembers what a file held when the AI read it.
func (l *Live) saw(project, rel, hash string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.known == nil {
		l.known = map[string]string{}
	}
	l.known[project+"\x00"+rel] = hash
}

// outdated says that a file changed since the AI read it in this reply.
func (l *Live) outdated(project, rel, content string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	was, ok := l.known[project+"\x00"+rel]
	return ok && was != hashOf(content)
}

func NewLive() *Live { return &Live{copies: map[string]*box{}, apps: map[string]*app{}} }

type app struct {
	project string
	box     *box
	proc    *process
	command string
	url     string
	seen    int64 // how much of its output the model has seen
	shown   *shownCommand
	stopped sync.Once
}

// Close stops every app, REAPER and the browser, and deletes the copies.
func (l *Live) Close() {
	if l == nil {
		return
	}
	l.wait()
	l.setIdle(false)
	l.mu.Lock()
	copies, apps, br, rp, d := l.copies, l.apps, l.browser, l.reaper, l.desk
	closePhone := l.letGoPhone()
	l.copies, l.apps, l.browser, l.last, l.reaper, l.desk, l.closed = map[string]*box{}, map[string]*app{}, nil, nil, nil, nil, true
	l.phoneApp = nil
	l.mu.Unlock()
	if br != nil {
		br.close()
	}
	if rp != nil {
		rp.stop()
	}
	closePhone()
	for _, a := range apps {
		a.stop()
	}
	d.close()
	for _, b := range copies {
		b.remove()
	}
}

// stop ends the app's programs. Its copy stays for the reply.
func (a *app) stop() {
	a.stopped.Do(func() {
		if a.exited() {
			a.shown.end("done", a.proc.exitCode())
		} else {
			a.shown.end("closed", 0)
		}
		a.proc.stop()
	})
}

// TakeShot gives the newest screenshot as a data URL, once.
func (l *Live) TakeShot() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.shot
	l.shot = ""
	return s
}

// staysNote and closedNote follow the news that an app is running, so that a
// model tells the user the truth about it: a web app can still be opened after
// the reply, and an app with windows is gone by then.
const staysNote = "It stays running after your reply, so you can give the user this address to open. It ends when they stop it or close OpenClose."
const closedNote = "The app is closed when your reply ends, so don't tell the user it is running or give them its address to open. Tell them how to start it themselves."

// appWait is how long start_app waits for an app to show its address.
const appWait = 60 * time.Second

// start runs command in the reply's copy of the project dir (folder sub of it),
// replacing the app already running from that project, and waits until it
// answers at a web address, stops, or a minute has passed.
func (l *Live) start(ctx context.Context, project, dir, sub, command string, budget int, packages bool) (string, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return "", errors.New("the reply has ended")
	}
	old := l.apps[project]
	delete(l.apps, project)
	if old != nil {
		l.stale = true
	}
	l.mu.Unlock()
	if old != nil {
		old.stop()
	}
	b, err := l.copyFor(project, dir, packages)
	if err != nil {
		return "", err
	}
	work := filepath.Join(b.work, filepath.FromSlash(sub))
	if info, err := os.Stat(work); err != nil || !info.IsDir() {
		return "", errors.New("that folder isn't in the project. Give the project number, e.g. 1, or a folder in it, e.g. 1/frontend")
	}
	port := portFor(old)
	p, err := l.startApp(b, work, command, commandEnv(b, false, port))
	if err != nil {
		return "", err
	}
	a := &app{project: project, box: b, proc: p, command: command, shown: l.Commands.begin(b.where(work), command, p.out)}
	go func() { // it may end by itself
		<-p.done
		a.shown.end("done", p.exitCode())
	}()
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		a.stop()
		return "", errors.New("the reply has ended")
	}
	l.apps[project], l.last = a, a
	l.mu.Unlock()

	var window string
	a.url, window = a.wait(ctx, port, func() string { return l.hasWindow(a) })
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	text, seen := a.proc.out.since(0)
	a.seen = seen
	text = fitOutput(cleanOutput(text), budget-600)
	if text == "" {
		text = "(It printed nothing.)"
	}
	select {
	case <-p.done:
		l.mu.Lock()
		if l.apps[project] == a {
			delete(l.apps, project)
		}
		l.mu.Unlock()
		missing := "If something it needs isn't installed, tell the user what to install: nothing can be installed from here."
		if packages {
			missing = "If a package it needs is missing, install it first, e.g. with run_command npm install, and start it again: what commands install stays in your copy. If a program must be installed on the computer itself, tell the user."
		}
		missing += portTaken(text)
		text += refusedNote(b)
		a.stop()
		return fmt.Sprintf("It stopped straight away (exit code %d), so it isn't running. %s\nOutput:\n%s", p.exitCode(), missing, text), nil
	default:
	}
	if window != "" {
		return fmt.Sprintf("It is running in a copy of the project until your reply ends, and opened window %s, out of the user's sight. Look at it with look_at_window. File changes you make reach the copy straight away, but the app may need starting again to use them. %s\nOutput so far:\n%s", window, closedNote, text), nil
	}
	if a.url == "" {
		if desktopApps() {
			return "It is running, but after a minute it still hasn't answered at a web address or opened a window. If it is a web app or has windows, look at the output for what went wrong; if it is neither, use run_command instead.\nOutput so far:\n" + text, nil
		}
		return "It is running, but after a minute it still hasn't answered at a web address. If it is a web app, look at the output for what went wrong; if it isn't, use run_command instead.\nOutput so far:\n" + text, nil
	}
	return fmt.Sprintf("It is running at %s in a copy of the project. File changes reach it straight away. Look at it with open_page. %s\nOutput so far:\n%s", a.url, staysNote, text), nil
}

var (
	localURL  = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]|[a-zA-Z0-9-]+\.localhost)(?::\d{2,5})?(?:/[^\s"'<>)\]]*)?`)
	portWords = regexp.MustCompile(`(?i)\b(?:port|listening on|running on|started on|serving on)\D{0,24}?(\d{4,5})\b`)
)

// wait watches the app until it answers at a web address or opens a window,
// and gives the address or describes the window. Apps usually print their
// address; PORT is tried for those that don't.
func (a *app) wait(ctx context.Context, port int, window func() string) (string, string) {
	deadline := time.Now().Add(appWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ""
		case <-a.proc.done:
			return "", ""
		case <-time.After(250 * time.Millisecond):
		}
		text := cleanOutput(a.proc.out.String())
		if u := addressIn(text); u != "" && answers(u) {
			return u, ""
		}
		if m := portWords.FindStringSubmatch(text); m != nil {
			if u := "http://localhost:" + m[1] + "/"; answers(u) {
				return u, ""
			}
		}
		if port > 0 {
			if u := "http://localhost:" + strconv.Itoa(port) + "/"; answers(u) {
				return u, ""
			}
		}
		if w := window(); w != "" {
			time.Sleep(windowWait) // let it draw before it is looked at
			return "", window()
		}
	}
	return "", ""
}

// addressIn finds the address an app printed for this computer, preferring
// the line marked Local, as Vite prints it.
func addressIn(text string) string {
	best := ""
	for _, line := range strings.Split(text, "\n") {
		u := localURL.FindString(line)
		if u == "" {
			continue
		}
		u = strings.TrimRight(u, ".,;:")
		u = strings.NewReplacer("://0.0.0.0", "://localhost", "://[::]", "://localhost", "://[::1]", "://localhost", "://127.0.0.1", "://localhost").Replace(u)
		if strings.Contains(strings.ToLower(line), "local") {
			return u
		}
		if best == "" {
			best = u
		}
	}
	return best
}

// answers says whether something accepts connections at the address.
func answers(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Port() == "" {
		return false
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, u.Port()), 300*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// pageURL turns what the model asked to open into an address on this
// computer: a path is taken on the app started last.
func (l *Live) pageURL(raw string) (string, error) {
	l.mu.Lock()
	last := l.last
	l.mu.Unlock()
	raw = strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "`\"'<>"))
	if raw == "" || strings.HasPrefix(raw, "/") || !strings.Contains(raw, ":") {
		if last == nil || last.url == "" {
			return "", errors.New("no app is running yet. Start it with start_app first, or give a full address on this computer, like http://localhost:3000/")
		}
		base, _ := url.Parse(last.url)
		ref, err := url.Parse(raw)
		if err != nil {
			return "", errors.New("give a path like /settings or a full address like http://localhost:3000/settings")
		}
		return base.ResolveReference(ref).String(), nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("only pages on this computer can be opened, like http://localhost:3000/")
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && host != "127.0.0.1" && host != "::1" && !strings.HasSuffix(host, ".localhost") {
		return "", errors.New("only pages on this computer can be opened, like http://localhost:3000/. There is no internet here")
	}
	return u.String(), nil
}

// resolvePage is the address to open, and whether an app started in this
// reply answers there.
func (l *Live) resolvePage(raw string) (string, bool, error) {
	address, err := l.pageURL(raw)
	if err != nil {
		return "", false, err
	}
	return address, l.appAt(address) != nil, nil
}

// appAt is the app started in this reply that answers at address.
func (l *Live) appAt(address string) *app {
	u, err := url.Parse(address)
	if err != nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range l.apps {
		if au, err := url.Parse(a.url); err == nil && a.url != "" && au.Port() == u.Port() {
			return a
		}
	}
	return nil
}

func (a *app) exited() bool {
	select {
	case <-a.proc.done:
		return true
	default:
		return false
	}
}

// browserFor gives the browser, starting it the first time.
func (l *Live) browserFor(ctx context.Context) (*browser, error) {
	l.mu.Lock()
	br, closed := l.browser, l.closed
	l.mu.Unlock()
	if closed {
		return nil, errors.New("the reply has ended")
	}
	if br != nil {
		return br, nil
	}
	br, err := startBrowser(ctx, l.Libraries)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		br.close()
		return nil, errors.New("the reply has ended")
	}
	l.browser = br
	l.mu.Unlock()
	return br, nil
}

// hasPage says whether a page is open to look at again.
func (l *Live) hasPage() bool {
	l.mu.Lock()
	br := l.browser
	l.mu.Unlock()
	return br != nil && br.isOpen()
}

// openPage opens address, or looks at the current page again when it is
// empty, and describes the page.
func (l *Live) openPage(ctx context.Context, address, lookFor string, budget int, vision bool) (string, error) {
	if address != "" {
		var err error
		if address, err = l.pageURL(address); err != nil {
			return "", err
		}
	}
	br, err := l.browserFor(ctx)
	if err != nil {
		return "", err
	}
	did := ""
	if address != "" {
		if err := l.load(ctx, br, address); err != nil {
			if a := l.appAt(address); a != nil && a.exited() {
				return "", fmt.Errorf("%v. The app has stopped (exit code %d). Its last output:\n%s", err, a.proc.exitCode(), l.news(a, 1500))
			}
			return "", err
		}
	} else if did, err = l.freshen(ctx, br); err != nil {
		return "", err
	}
	return l.look(ctx, br, did, lookFor, budget, vision)
}

// load opens address in the browser. The page then runs the newest code.
func (l *Live) load(ctx context.Context, br *browser, address string) error {
	l.mu.Lock()
	l.stale = false
	l.mu.Unlock()
	return br.open(ctx, address)
}

// freshen loads the open page again if files changed or its app restarted
// since it was loaded, so what is looked at, clicked or shown runs the newest
// code. It says what it did, for the model.
func (l *Live) freshen(ctx context.Context, br *browser) (string, error) {
	l.mu.Lock()
	stale, last := l.stale, l.last
	l.mu.Unlock()
	if !stale || !br.isOpen() {
		return "", nil
	}
	v, err := br.view(ctx, 200)
	if err != nil {
		return "", err
	}
	address, did := v.URL, "Loaded the page again, since files changed after it was opened."
	// A restarted app answers at a new address: the same page there.
	if l.appAt(address) == nil && last != nil && last.url != "" {
		if u, err := url.Parse(address); err == nil {
			if base, err := url.Parse(last.url); err == nil && u.Host != base.Host {
				u.Scheme, u.Host = base.Scheme, base.Host
				address, did = u.String(), "The app was restarted, so the page was opened again where it now runs."
			}
		}
	}
	if err := l.load(ctx, br, address); err != nil {
		return "", err
	}
	// Number the new page's elements, so click_page and type_page find them.
	if _, err := br.view(ctx, 200); err != nil {
		return "", err
	}
	return did, nil
}

// act does something on the open page, then describes the page.
func (l *Live) act(ctx context.Context, budget int, vision bool, do func(*browser) (string, error)) (string, error) {
	l.mu.Lock()
	br := l.browser
	l.mu.Unlock()
	if br == nil || !br.isOpen() {
		return "", errors.New("no page is open. Open one with open_page first")
	}
	fresh, err := l.freshen(ctx, br)
	if err != nil {
		return "", err
	}
	did, err := do(br)
	if err != nil {
		return "", err
	}
	if fresh != "" {
		did = fresh + " " + did
	}
	return l.look(ctx, br, did, "", budget, vision)
}

// look describes the page for the model: problems first, then what the
// app printed, then what the page shows. With vision, a screenshot is kept
// for the chat to send along.
func (l *Live) look(ctx context.Context, br *browser, did, lookFor string, budget int, vision bool) (string, error) {
	v, err := br.view(ctx, max(3000, budget-3000))
	if err != nil {
		return "", err
	}
	problems, console := br.notes()
	var b strings.Builder
	if did != "" {
		b.WriteString(did + "\n")
	}
	title := v.Title
	if title == "" {
		title = "untitled"
	}
	fmt.Fprintf(&b, "Page %q at %s\n", title, v.URL)
	if len(problems) == 0 {
		b.WriteString("No errors on the page.\n")
	} else {
		b.WriteString("Problems on the page:\n")
		for _, p := range problems {
			b.WriteString("- " + p + "\n")
		}
	}
	if len(console) > 0 {
		b.WriteString("Console messages:\n")
		for _, c := range console[max(0, len(console)-12):] {
			b.WriteString("- " + c + "\n")
		}
	}
	if files := br.downloaded(ctx); len(files) > 0 {
		b.WriteString("Downloaded:\n")
		for _, f := range files {
			b.WriteString("- " + f + "\n")
		}
	}
	if a := l.appAt(v.URL); a != nil {
		if a.exited() {
			fmt.Fprintf(&b, "The app has stopped (exit code %d).\n", a.proc.exitCode())
		}
		if news := l.news(a, 1500); news != "" {
			b.WriteString("New output from the app:\n" + news + "\n")
		}
	}
	if lookFor != "" {
		b.WriteString(br.inspect(ctx, lookFor) + "\n")
	}
	b.WriteString("What the page shows (click_page, type_page and choose_file take the numbers in brackets):\n")
	if strings.TrimSpace(v.Lines) == "" {
		b.WriteString("(Nothing: the page is blank.)")
	} else {
		b.WriteString(v.Lines)
	}
	if v.Cut {
		b.WriteString("\n[The rest of the page is left out.]")
	}
	if v.View > 0 && v.Height > v.View*3/2 {
		fmt.Fprintf(&b, "\n(The page is about %d screens long.)", (v.Height+v.View-1)/v.View)
	}
	if vision {
		if shot := br.screenshot(ctx, v); shot != "" {
			l.mu.Lock()
			l.shot = shot
			l.mu.Unlock()
			b.WriteString("\nA screenshot of what is on screen is attached.")
		}
	}
	return b.String(), nil
}

// news is what the app printed since the model last looked, if anything.
func (l *Live) news(a *app, n int) string {
	if a == nil {
		return ""
	}
	text, seen := a.proc.out.since(a.seen)
	a.seen = seen
	text = cleanOutput(text)
	if text == "" {
		return ""
	}
	if len(text) > n {
		text = "[…]\n" + text[len(text)-n:]
		if i := strings.IndexByte(text[5:], '\n'); i >= 0 {
			text = "[…]" + text[5+i:]
		}
	}
	return text
}

// snap opens address, or stays on the current page when it is empty, and
// takes a picture of it for the user. It also says which page it is and any
// problems the page shows, for the model.
func (l *Live) snap(ctx context.Context, address string, whole bool) (picture, string, error) {
	if address != "" {
		var err error
		if address, err = l.pageURL(address); err != nil {
			return picture{}, "", err
		}
	} else if !l.hasPage() {
		return picture{}, "", errors.New("no page is open. Give the page to show, e.g. /")
	}
	br, err := l.browserFor(ctx)
	if err != nil {
		return picture{}, "", err
	}
	if address != "" {
		if err := l.load(ctx, br, address); err != nil {
			return picture{}, "", err
		}
	} else if _, err := l.freshen(ctx, br); err != nil {
		return picture{}, "", err
	}
	v, err := br.view(ctx, 2000)
	if err != nil {
		return picture{}, "", err
	}
	pic, err := br.picture(ctx, v, whole)
	if err != nil {
		return picture{}, "", err
	}
	pic.Title = v.Title
	title := v.Title
	if title == "" {
		title = "untitled"
	}
	about := fmt.Sprintf("page %q at %s", title, v.URL)
	if problems, _ := br.notes(); len(problems) > 0 {
		about += "\nThe page shows problems, which the user can see too:\n- " + strings.Join(problems, "\n- ")
	}
	return pic, about, nil
}
