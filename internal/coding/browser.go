package coding

// browser drives a headless Edge or Chrome over the DevTools protocol, to
// look at the pages of apps the AI started. It runs in the same sandbox as
// the apps, can reach only this computer and, unless the user turns it off,
// the sites in libraryHosts, and has a profile of its own that is deleted
// afterwards. On Windows the sandbox also keeps Edge from signing
// in with the user's Microsoft account.

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed page.js
var pageJS string

// browserPath finds an installed Edge, Chrome or Chromium-based browser.
var browserPath = sync.OnceValue(func() string {
	var tries []string
	switch runtime.GOOS {
	case "windows":
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base != "" {
				tries = append(tries, filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
					filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
					filepath.Join(base, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
					filepath.Join(base, "Chromium", "Application", "chrome.exe"))
			}
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		for _, base := range []string{"/Applications", filepath.Join(home, "Applications")} {
			tries = append(tries, base+"/Google Chrome.app/Contents/MacOS/Google Chrome",
				base+"/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
				base+"/Chromium.app/Contents/MacOS/Chromium",
				base+"/Brave Browser.app/Contents/MacOS/Brave Browser")
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				tries = append(tries, p)
			}
		}
	}
	for _, p := range tries {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
})

// libraryHosts are the sites pages may load code libraries from, as many web
// projects do, unless the user turns that off in Settings. Nothing else on
// the internet can be reached.
var libraryHosts = []string{"cdnjs.cloudflare.com", "cdn.jsdelivr.net", "unpkg.com"}

// netArgs keeps the browser to this computer: other names don't resolve,
// and everything else goes to a proxy that leads nowhere. With libraries,
// the library sites resolve and are reached directly.
func netArgs(libraries bool) []string {
	rules := "MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE *.localhost, EXCLUDE 127.0.0.1, EXCLUDE ::1, EXCLUDE [::1]"
	args := []string{"--proxy-server=" + deadProxy}
	if libraries {
		for _, h := range libraryHosts {
			rules += ", EXCLUDE " + h
		}
		args = append(args, "--proxy-bypass-list="+strings.Join(libraryHosts, ";"))
	}
	return append(args, "--host-resolver-rules="+rules)
}

// The page is shown at a common laptop size; screenshots are scaled down
// to keep them small for the model.
const pageWidth, pageHeight, shotScale = 1280, 800, 0.8

type browser struct {
	dir       string
	shortTmp  string // on a Mac, the browser's short temporary folder
	libraries bool   // pages may load code libraries from libraryHosts
	proc      *process
	conn      *websocket.Conn
	wmu       sync.Mutex // one write at a time

	mu        sync.Mutex
	next      int64
	waiting   map[int64]chan cdpReply
	listeners map[string][]chan json.RawMessage
	problems  []string
	console   []string
	opened    bool
	picker    bool                 // a click opened a file picker
	downloads map[string]*download // by the browser's name for each
	finished  []*download          // downloads done since the model last looked
	staged    int                  // files copied in for file pickers
	cast      screencast           // pictures for the side panel, see watch.go
	closed    chan struct{}
}

// download is a file a page saved, into the browser's own folder.
type download struct {
	id, name string
	began    time.Time
	size     int64
	done     bool
	stopped  bool
	path     string // where the browser says it saved it, if it says
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

func startBrowser(ctx context.Context, libraries bool) (*browser, error) {
	exe := browserPath()
	if exe == "" {
		return nil, errors.New("there is no Edge or Chrome on this computer to look at pages with")
	}
	sweep.Do(sweepRuns)
	dir, err := scratchDir("page-")
	if err != nil {
		return nil, err
	}
	if err := makeWritable(dir); err != nil {
		_ = os.RemoveAll(dir)
		return nil, errors.New("could not prepare a safe place for the browser")
	}
	profile := filepath.Join(dir, "profile")
	for _, d := range []string{profile, filepath.Join(dir, "tmp")} {
		_ = os.MkdirAll(d, 0o700)
	}
	args := []string{
		"--headless", "--remote-debugging-port=0", "--user-data-dir=" + profile, "--disk-cache-dir=" + filepath.Join(dir, "cache"),
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync",
		"--disable-background-networking", "--disable-component-update", "--disable-default-apps",
		"--disable-domain-reliability", "--disable-client-side-phishing-detection", "--disable-breakpad",
		"--no-pings", "--metrics-recording-only", "--mute-audio", "--hide-scrollbars",
		"--window-size=" + strconv.Itoa(pageWidth) + "," + strconv.Itoa(pageHeight),
		// Edge otherwise tries to sign a new profile in with the Windows
		// account by itself. The sandbox refuses that, but it shouldn't try
		// at all. Chrome ignores the name.
		"--disable-features=msImplicitSignin",
		// Before it loads a page, the browser fetches the key it keeps
		// cookies with from the Mac's keychain or Linux's keyring. With its
		// own home folder there is none, and it waits for a prompt no one
		// sees. A throwaway profile needs no protected key.
		"--use-mock-keychain", "--password-store=basic",
	}
	args = append(args, netArgs(libraries)...)
	// The browser is already inside the app's sandbox, where its own can't
	// start.
	args = append(args, "--no-sandbox", "about:blank")
	cmd := exec.Command(exe, args...)
	env := newEnv()
	// Windows hands an app's compatibility settings down to what it starts.
	// Edge then starts itself again without them and the first copy quits,
	// which looks like a browser that closed as it started.
	env.unset("__COMPAT_LAYER")
	tmp, writable := filepath.Join(dir, "tmp"), []string{dir}
	shortTmp := ""
	if runtime.GOOS == "darwin" {
		// On a Mac, Chrome keeps the socket that tells it whether it is
		// already running in MAC_CHROMIUM_TMPDIR, or else in the Mac's own
		// temporary folder, which the sandbox won't let it change. A socket's
		// path must also be short, so the folder goes in /tmp, not in the
		// data folder.
		if shortTmp, err = os.MkdirTemp("/tmp", "openclose-"); err != nil {
			removeLater(dir)
			return nil, errors.New("could not prepare a safe place for the browser")
		}
		tmp, writable = shortTmp, append(writable, shortTmp)
		env.set("MAC_CHROMIUM_TMPDIR", tmp)
	}
	for _, k := range []string{"TEMP", "TMP", "TMPDIR"} {
		env.set(k, tmp)
	}
	if runtime.GOOS != "windows" {
		env.set("HOME", dir)
	}
	cmd.Env = env.list()
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	p, err := startConfined(cmd, writable, out, libraries)
	if err != nil {
		removeLater(dir)
		if shortTmp != "" {
			_ = os.RemoveAll(shortTmp)
		}
		return nil, err
	}
	b := &browser{dir: dir, shortTmp: shortTmp, libraries: libraries, proc: p, waiting: map[int64]chan cdpReply{}, listeners: map[string][]chan json.RawMessage{},
		downloads: map[string]*download{}, closed: make(chan struct{})}
	if err := b.connect(ctx, profile); err != nil {
		b.close()
		return nil, err
	}
	for _, m := range []string{"Page.enable", "Runtime.enable", "Log.enable"} {
		if err := b.call(ctx, m, nil, nil); err != nil {
			b.close()
			return nil, errors.New("the browser didn't respond")
		}
	}
	_ = b.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": pageWidth, "height": pageHeight, "deviceScaleFactor": 1, "mobile": false}, nil)
	// Simple servers let a browser keep files for hours, so after a change the
	// AI would go on testing the version from before it. This only counts
	// once Network is on.
	_ = b.call(ctx, "Network.enable", nil, nil)
	_ = b.call(ctx, "Network.setCacheDisabled", map[string]any{"cacheDisabled": true}, nil)
	// File pickers are answered by choose_file rather than shown, and
	// downloads are saved in the browser's own folder, to be looked at.
	_ = b.call(ctx, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true}, nil)
	saved := filepath.Join(dir, "downloads")
	_ = os.MkdirAll(saved, 0o700)
	if b.call(ctx, "Browser.setDownloadBehavior", map[string]any{"behavior": "allowAndName", "downloadPath": saved, "eventsEnabled": true}, nil) != nil {
		_ = b.call(ctx, "Page.setDownloadBehavior", map[string]any{"behavior": "allow", "downloadPath": saved}, nil)
	}
	return b, nil
}

// connect reaches the browser's first tab over the DevTools protocol. The
// browser writes the port it chose into its profile.
func (b *browser) connect(ctx context.Context, profile string) error {
	var port string
	for deadline := time.Now().Add(20 * time.Second); port == ""; {
		if data, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			if lines := strings.Fields(string(data)); len(lines) == 2 {
				port = lines[0]
				break
			}
		}
		if time.Now().After(deadline) {
			return errors.New("the browser didn't start")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.proc.done:
			// What the browser printed says why, for whoever reads the log.
			if said := lastLines(b.proc.out.String(), 6); said != "" {
				return errors.New("the browser closed as it started. It said:\n" + said)
			}
			return errors.New("the browser closed as it started")
		case <-time.After(100 * time.Millisecond):
		}
	}
	direct := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 5 * time.Second}
	res, err := direct.Get("http://127.0.0.1:" + port + "/json/list")
	if err != nil {
		return errors.New("the browser didn't respond")
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	var targets []struct {
		Type, WebSocketDebuggerURL string
	}
	_ = json.Unmarshal(data, &targets)
	ws := ""
	for _, t := range targets {
		if t.Type == "page" && strings.HasPrefix(t.WebSocketDebuggerURL, "ws://127.0.0.1:") {
			ws = t.WebSocketDebuggerURL
			break
		}
	}
	if ws == "" {
		return errors.New("the browser has no page open")
	}
	dialer := websocket.Dialer{Proxy: nil, HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, ws, nil)
	if err != nil {
		return errors.New("the browser didn't respond")
	}
	b.conn = conn
	go b.read()
	return nil
}

// read hands replies to their callers and events to the page's notes.
func (b *browser) read() {
	defer close(b.closed)
	for {
		_, data, err := b.conn.ReadMessage()
		if err != nil {
			b.mu.Lock()
			for id, ch := range b.waiting {
				ch <- cdpReply{err: errors.New("the browser closed")}
				delete(b.waiting, id)
			}
			b.mu.Unlock()
			return
		}
		var m struct {
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.ID != 0 {
			b.mu.Lock()
			ch := b.waiting[m.ID]
			delete(b.waiting, m.ID)
			b.mu.Unlock()
			if ch != nil {
				r := cdpReply{result: m.Result}
				if m.Error != nil {
					r.err = errors.New(m.Error.Message)
				}
				ch <- r
			}
			continue
		}
		b.event(m.Method, m.Params)
	}
}

// call sends one DevTools command and waits for its reply.
func (b *browser) call(ctx context.Context, method string, params any, out any) error {
	b.mu.Lock()
	b.next++
	id := b.next
	ch := make(chan cdpReply, 1)
	b.waiting[id] = ch
	b.mu.Unlock()
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	data, _ := json.Marshal(msg)
	b.wmu.Lock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := b.conn.WriteMessage(websocket.TextMessage, data)
	b.wmu.Unlock()
	if err != nil {
		b.mu.Lock()
		delete(b.waiting, id)
		b.mu.Unlock()
		return errors.New("the browser closed")
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if out != nil {
			return json.Unmarshal(r.result, out)
		}
		return nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.waiting, id)
		b.mu.Unlock()
		return ctx.Err()
	case <-b.closed:
		return errors.New("the browser closed")
	}
}

// await returns a channel that gets the next event of this kind.
func (b *browser) await(method string) chan json.RawMessage {
	ch := make(chan json.RawMessage, 1)
	b.mu.Lock()
	b.listeners[method] = append(b.listeners[method], ch)
	b.mu.Unlock()
	return ch
}

// event notes what the page reports: errors, console messages and dialogs.
func (b *browser) event(method string, params json.RawMessage) {
	switch method {
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				LineNumber int    `json:"lineNumber"`
				URL        string `json:"url"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		_ = json.Unmarshal(params, &p)
		d := p.ExceptionDetails
		msg := d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			msg = strings.SplitN(d.Exception.Description, "\n", 2)[0]
			if !strings.HasPrefix(strings.ToLower(d.Text), "uncaught") || strings.Contains(msg, d.Text) {
				msg = "Uncaught " + msg
			}
		}
		b.note(true, "Error: "+msg+where(d.URL, d.LineNumber+1))
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
		}
		_ = json.Unmarshal(params, &p)
		var parts []string
		format := false
		for i, a := range p.Args {
			switch v := a.Value.(type) {
			case nil:
				parts = append(parts, a.Description)
			case string:
				parts = append(parts, v)
				format = format || i == 0
			default:
				j, _ := json.Marshal(v)
				parts = append(parts, string(j))
			}
		}
		text := consoleText(parts, format)
		if text == "" || chatter(text) {
			break
		}
		switch p.Type {
		case "error", "assert":
			b.note(true, "Console error: "+text)
		case "warning":
			b.note(true, "Console warning: "+text)
		default:
			b.note(false, text)
		}
	case "Log.entryAdded":
		var p struct {
			Entry struct {
				Level, Text, URL string
			} `json:"entry"`
		}
		_ = json.Unmarshal(params, &p)
		// A missing tab icon is not worth mentioning.
		if (p.Entry.Level == "error" || p.Entry.Level == "warning") && !strings.HasSuffix(p.Entry.URL, "/favicon.ico") {
			if strings.Contains(p.Entry.Text, "net::ERR_") && b.outOfReach(p.Entry.URL) {
				b.note(true, b.unreachable(p.Entry.URL))
			} else {
				b.note(true, p.Entry.Text+where(p.Entry.URL, 0))
			}
		}
	case "Page.javascriptDialogOpening":
		var p struct{ Message, Type string }
		_ = json.Unmarshal(params, &p)
		b.note(true, fmt.Sprintf("The page showed a %s dialog, which was accepted: %s", p.Type, p.Message))
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = b.call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": true}, nil)
		}()
	case "Page.frameNavigated":
		var p struct {
			Frame struct {
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Frame.ParentID != "" {
			return // only the page itself counts, not frames in it
		}
		b.mu.Lock()
		b.cast.url = p.Frame.URL
		b.mu.Unlock()
	case "Page.screencastFrame":
		b.frame(params)
	case "Page.fileChooserOpened":
		b.mu.Lock()
		b.picker = true
		b.mu.Unlock()
	// Newer browsers report downloads in Browser, older ones in Page, and
	// some in both, so each is counted once.
	case "Browser.downloadWillBegin", "Page.downloadWillBegin":
		var p struct {
			GUID              string `json:"guid"`
			SuggestedFilename string `json:"suggestedFilename"`
		}
		_ = json.Unmarshal(params, &p)
		b.mu.Lock()
		if p.GUID != "" && b.downloads[p.GUID] == nil {
			b.downloads[p.GUID] = &download{id: p.GUID, name: p.SuggestedFilename, began: time.Now()}
		}
		b.mu.Unlock()
	case "Browser.downloadProgress", "Page.downloadProgress":
		var p struct {
			GUID          string  `json:"guid"`
			State         string  `json:"state"`
			ReceivedBytes float64 `json:"receivedBytes"`
			FilePath      string  `json:"filePath"`
		}
		_ = json.Unmarshal(params, &p)
		b.mu.Lock()
		if d := b.downloads[p.GUID]; d != nil && !d.done && (p.State == "completed" || p.State == "canceled") {
			d.done, d.stopped, d.size, d.path = true, p.State == "canceled", int64(p.ReceivedBytes), p.FilePath
			b.finished = append(b.finished, d)
		}
		b.mu.Unlock()
	}
	b.mu.Lock()
	ls := b.listeners[method]
	delete(b.listeners, method)
	b.mu.Unlock()
	for _, ch := range ls {
		ch <- params
	}
}

// consoleText joins what the page logged the way the console shows it,
// filling in a first argument like "%s failed: %d" with the ones after it.
func consoleText(parts []string, format bool) string {
	if len(parts) == 0 {
		return ""
	}
	first, rest := parts[0], parts[1:]
	if format && strings.Contains(first, "%") {
		var b strings.Builder
		for i := 0; i < len(first); i++ {
			if first[i] != '%' || i+1 == len(first) {
				b.WriteByte(first[i])
				continue
			}
			switch first[i+1] {
			case 's', 'd', 'i', 'f', 'o', 'O':
				if len(rest) == 0 {
					b.WriteString(first[i : i+2])
				} else {
					b.WriteString(rest[0])
					rest = rest[1:]
				}
			case 'c': // a style, which text doesn't show
				if len(rest) > 0 {
					rest = rest[1:]
				}
			case '%':
				b.WriteByte('%')
			default:
				b.WriteString(first[i : i+2])
			}
			i++
		}
		first = b.String()
	}
	return strings.TrimSpace(strings.Join(append([]string{first}, rest...), " "))
}

// chatter is what development servers and libraries log on every page,
// which says nothing about the page itself.
func chatter(text string) bool {
	for _, p := range []string{"[vite] connecting", "[vite] connected", "Download the React DevTools", "[HMR] Waiting for update signal", "[HMR] connected", "[webpack-dev-server] Server started", "[webpack-dev-server] Hot Module Replacement enabled", "[webpack-dev-server] Live Reloading enabled", "Angular is running in development mode"} {
		if strings.HasPrefix(text, p) {
			return true
		}
	}
	return false
}

// outOfReach says whether an address is somewhere tests can't reach: on the
// internet, and not a library site pages may load from.
func (b *browser) outOfReach(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if b.libraries {
		for _, h := range libraryHosts {
			if host == h {
				return false
			}
		}
	}
	return true
}

// unreachable explains a load from the internet that tests don't allow, so
// the model doesn't take it for a bug in the project.
func (b *browser) unreachable(raw string) string {
	if b.libraries {
		msg := "Couldn't load " + raw + ": tests can only reach this computer and code libraries from " + strings.Join(libraryHosts, ", ") + "."
		// jsDelivr serves files from GitHub too, so a texture, font or data
		// file there can still be loaded while testing.
		if mirror := jsDelivrFor(raw); mirror != "" {
			msg += " jsDelivr serves the same file at " + mirror + ", which tests can reach (up to 20 MB a file)."
		}
		return msg
	}
	return "Couldn't load " + raw + ": tests can't reach the internet. The user can let pages load code libraries from " + strings.Join(libraryHosts, ", ") + " in Settings."
}

// jsDelivrFor is the jsDelivr address of a file on GitHub, given as a
// raw.githubusercontent.com address or a github.com raw or blob page, or ""
// for any other address.
func jsDelivrFor(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	var user, repo string
	var rest []string
	switch strings.ToLower(u.Hostname()) {
	case "raw.githubusercontent.com":
		if len(parts) < 4 {
			return ""
		}
		user, repo, rest = parts[0], parts[1], parts[2:]
		// Newer raw addresses name the branch or tag in full.
		if len(rest) >= 4 && rest[0] == "refs" && (rest[1] == "heads" || rest[1] == "tags") {
			rest = rest[2:]
		}
	case "github.com", "www.github.com":
		if len(parts) < 5 || (parts[2] != "raw" && parts[2] != "blob") {
			return ""
		}
		user, repo, rest = parts[0], parts[1], parts[3:]
	default:
		return ""
	}
	if user == "" || repo == "" || len(rest) < 2 || rest[0] == "" {
		return ""
	}
	return "https://cdn.jsdelivr.net/gh/" + user + "/" + repo + "@" + rest[0] + "/" + strings.Join(rest[1:], "/")
}

// where is a short place in the page's code, like app.js:12.
func where(raw string, line int) string {
	if raw == "" {
		return ""
	}
	place := raw
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		place = u.Path
	}
	if line > 0 {
		place += ":" + strconv.Itoa(line)
	}
	return " (" + place + ")"
}

// note keeps a problem or a console message until the model next looks.
// A repeat is counted rather than listed again.
func (b *browser) note(problem bool, text string) {
	text = strings.TrimSpace(text)
	if len(text) > 400 {
		text = text[:400] + "…"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	list := &b.console
	if problem {
		list = &b.problems
	}
	for i, seen := range *list {
		if base, count := repeats(seen); base == text {
			(*list)[i] = fmt.Sprintf("%s (×%d)", text, count+1)
			return
		}
	}
	if len(*list) < 30 {
		*list = append(*list, text)
	}
}

// repeats splits "message (×3)" into the message and its count.
func repeats(s string) (string, int) {
	if i := strings.LastIndex(s, " (×"); i > 0 && strings.HasSuffix(s, ")") {
		if n, err := strconv.Atoi(s[i+len(" (×") : len(s)-1]); err == nil {
			return s[:i], n
		}
	}
	return s, 1
}

// notes gives, and forgets, what the page reported since the last look.
func (b *browser) notes() (problems, console []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	problems, console = b.problems, b.console
	b.problems, b.console = nil, nil
	return
}

// eval runs page.js's helpers in the page and decodes what they return.
func (b *browser) eval(ctx context.Context, expr string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := b.call(ctx, "Runtime.evaluate", map[string]any{"expression": pageJS + ";\n" + expr, "returnByValue": true, "awaitPromise": true}, &r)
	if err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		msg := r.ExceptionDetails.Text
		if r.ExceptionDetails.Exception != nil {
			msg = r.ExceptionDetails.Exception.Description
		}
		return errors.New("the page couldn't be read: " + strings.SplitN(msg, "\n", 2)[0])
	}
	if out != nil && len(r.Result.Value) > 0 {
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// settle waits a moment for the page to finish changing.
func (b *browser) settle(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	_ = b.eval(ctx, "window.__oc.settle()", nil)
}

// open goes to an address and waits for the page to load.
func (b *browser) open(ctx context.Context, address string) error {
	load := b.await("Page.loadEventFired")
	var r struct {
		ErrorText string `json:"errorText"`
	}
	if err := b.call(ctx, "Page.navigate", map[string]any{"url": address}, &r); err != nil {
		return err
	}
	if r.ErrorText != "" {
		return fmt.Errorf("the page couldn't be opened (%s). Check that the app is running and the address is right", r.ErrorText)
	}
	b.mu.Lock()
	b.opened = true
	b.mu.Unlock()
	b.wait(ctx, load, 15*time.Second)
	b.settle(ctx)
	return nil
}

func (b *browser) wait(ctx context.Context, ch chan json.RawMessage, d time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(d):
	case <-ctx.Done():
	}
	return false
}

// pageView is what page.js's view returns.
type pageView struct {
	Title, URL, Lines string
	Cut               bool
	Count, Height     int
	View, Width       int
	X, Y              float64
}

func (b *browser) view(ctx context.Context, budget int) (pageView, error) {
	var v pageView
	err := b.eval(ctx, "window.__oc.view("+strconv.Itoa(budget)+")", &v)
	return v, err
}

// screenshot is what is on screen now, as a JPEG data URL.
func (b *browser) screenshot(ctx context.Context, v pageView) string {
	if v.Width == 0 || v.View == 0 {
		v.Width, v.View = pageWidth, pageHeight
	}
	var r struct {
		Data string `json:"data"`
	}
	clip := map[string]any{"x": v.X, "y": v.Y, "width": v.Width, "height": v.View, "scale": shotScale}
	if err := b.call(ctx, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 70, "clip": clip}, &r); err != nil || r.Data == "" {
		return ""
	}
	return "data:image/jpeg;base64," + r.Data
}

// target is what page.js's find returns.
type target struct {
	OK      bool    `json:"ok"`
	Number  bool    `json:"number"`
	N       int     `json:"n"`
	Desc    string  `json:"desc"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Covered string  `json:"covered"`
	Tag     string  `json:"tag"`
	File    bool    `json:"file"` // a file picker
}

func (b *browser) find(ctx context.Context, what string) (target, error) {
	var t target
	if err := b.eval(ctx, "window.__oc.find("+jsString(what)+")", &t); err != nil {
		return t, err
	}
	if !t.OK {
		if t.Number {
			return t, fmt.Errorf("there is no element %s on the page now. Use a number from the latest look at the page", what)
		}
		return t, fmt.Errorf("nothing on the page matches %q. Use a number from the latest look at the page", what)
	}
	return t, nil
}

// click clicks the middle of an element, as a person would, and waits for
// what it causes.
func (b *browser) click(ctx context.Context, what string) (string, error) {
	t, err := b.find(ctx, what)
	if err != nil {
		return "", err
	}
	nav, load := b.await("Page.frameNavigated"), b.await("Page.loadEventFired")
	b.mu.Lock()
	b.picker = false
	b.mu.Unlock()
	if err := b.press(ctx, t); err != nil {
		return "", err
	}
	b.after(ctx, nav, load)
	did := "Clicked " + t.Desc + "."
	if t.Covered != "" {
		did += " Something was on top of it, so the click went to " + t.Covered + "."
	}
	b.mu.Lock()
	picker := b.picker
	b.picker = false
	b.mu.Unlock()
	if picker {
		did += " That opened a file picker: choose files for it with choose_file."
	}
	return did, nil
}

// press moves the mouse to the middle of an element and clicks.
func (b *browser) press(ctx context.Context, t target) error {
	for _, kind := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		p := map[string]any{"type": kind, "x": t.X, "y": t.Y, "button": "left", "clickCount": 1}
		if kind == "mouseMoved" {
			p["button"] = "none"
		}
		if err := b.call(ctx, "Input.dispatchMouseEvent", p, nil); err != nil {
			return err
		}
	}
	return nil
}

// typeInto replaces what is in a field with text, or picks a dropdown's
// choice, and presses Enter if asked.
func (b *browser) typeInto(ctx context.Context, what, text string, enter bool) (string, error) {
	t, err := b.find(ctx, what)
	if err != nil {
		return "", err
	}
	if t.Tag == "select" {
		var chosen string
		if err := b.eval(ctx, "window.__oc.choose("+strconv.Itoa(t.N)+","+jsString(text)+")", &chosen); err != nil {
			return "", err
		}
		if chosen == "" {
			return "", fmt.Errorf("%s has no choice %q", t.Desc, text)
		}
		b.settle(ctx)
		return fmt.Sprintf("Chose %q in %s.", chosen, t.Desc), nil
	}
	if t.File {
		return "", fmt.Errorf("%s is a file picker. Choose files for it with choose_file", t.Desc)
	}
	if _, err := b.click(ctx, strconv.Itoa(t.N)); err != nil {
		return "", err
	}
	var kind string
	if err := b.eval(ctx, "window.__oc.prepare("+strconv.Itoa(t.N)+")", &kind); err != nil {
		return "", err
	}
	if kind != "field" {
		return "", fmt.Errorf("%s isn't something to type into. Click it with click_page instead", t.Desc)
	}
	if err := b.call(ctx, "Input.insertText", map[string]any{"text": text}, nil); err != nil {
		return "", err
	}
	nav, load := b.await("Page.frameNavigated"), b.await("Page.loadEventFired")
	if enter {
		key := map[string]any{"type": "keyDown", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "nativeVirtualKeyCode": 13, "text": "\r", "unmodifiedText": "\r"}
		if err := b.call(ctx, "Input.dispatchKeyEvent", key, nil); err != nil {
			return "", err
		}
		key = map[string]any{"type": "keyUp", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "nativeVirtualKeyCode": 13}
		_ = b.call(ctx, "Input.dispatchKeyEvent", key, nil)
	}
	b.after(ctx, nav, load)
	did := fmt.Sprintf("Typed %q into %s", text, t.Desc)
	if enter {
		did += " and pressed Enter"
	}
	return did + ".", nil
}

// after waits for a page that an action sent the browser to, if any, and
// for the page to settle.
func (b *browser) after(ctx context.Context, nav, load chan json.RawMessage) {
	if b.wait(ctx, nav, 400*time.Millisecond) {
		b.wait(ctx, load, 15*time.Second)
	}
	b.settle(ctx)
}

// pickerWait is how long a page may take to open its file picker. A slow
// computer can need several seconds. Tests don't wait that long for a click
// that opens none.
var pickerWait = 10 * time.Second

// chooseFiles answers a file picker with files, as a person would: it clicks
// what opens the picker, or fills the page's only file picker when what is
// empty, and waits for the page to take them. files are paths in the
// browser's folder, names what to call them.
func (b *browser) chooseFiles(ctx context.Context, what string, files, names []string) (string, error) {
	nav, load := b.await("Page.frameNavigated"), b.await("Page.loadEventFired")
	node := map[string]any{"files": files}
	desc, multiple := "the page's file picker", false
	if what != "" {
		t, err := b.find(ctx, what)
		if err != nil {
			return "", err
		}
		desc = t.Desc
		opened := b.await("Page.fileChooserOpened")
		if err := b.press(ctx, t); err != nil {
			return "", err
		}
		select {
		case raw := <-opened:
			var p struct {
				Mode          string `json:"mode"`
				BackendNodeID int64  `json:"backendNodeId"`
			}
			_ = json.Unmarshal(raw, &p)
			node["backendNodeId"] = p.BackendNodeID
			multiple = p.Mode == "selectMultiple"
		case <-time.After(pickerWait):
			return "", fmt.Errorf("clicking %s didn't open a file picker. Give what opens one, such as an Upload button, or leave element out to use the page's only file picker", desc)
		case <-ctx.Done():
			return "", ctx.Err()
		}
	} else {
		var r struct {
			Result struct {
				ObjectID string          `json:"objectId"`
				Value    json.RawMessage `json:"value"`
			} `json:"result"`
		}
		find := `(() => { const all = document.querySelectorAll('input[type=file]'); return all.length === 1 ? all[0] : all.length; })()`
		if err := b.call(ctx, "Runtime.evaluate", map[string]any{"expression": find}, &r); err != nil {
			return "", err
		}
		if r.Result.ObjectID == "" {
			if n, _ := strconv.Atoi(string(r.Result.Value)); n > 1 {
				return "", fmt.Errorf("the page has %d file pickers. Give element: the number or text of what opens the one you want", n)
			}
			return "", errors.New("there is no file picker on the page. Open the page that has one, or give element: what opens the picker")
		}
		node["objectId"] = r.Result.ObjectID
		var m struct {
			Result struct {
				Value bool `json:"value"`
			} `json:"result"`
		}
		_ = b.call(ctx, "Runtime.callFunctionOn", map[string]any{"objectId": r.Result.ObjectID, "functionDeclaration": "function() { return this.multiple; }", "returnByValue": true}, &m)
		multiple = m.Result.Value
	}
	if len(files) > 1 && !multiple {
		return "", fmt.Errorf("%s takes one file at a time", desc)
	}
	if err := b.call(ctx, "DOM.setFileInputFiles", node, nil); err != nil {
		return "", errors.New("the files couldn't be chosen: " + err.Error())
	}
	b.mu.Lock()
	b.picker = false
	b.mu.Unlock()
	b.awaitFiles(ctx, node)
	b.after(ctx, nav, load)
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strconv.Quote(n)
	}
	return fmt.Sprintf("Chose %s in %s.", strings.Join(quoted, ", "), desc), nil
}

// awaitFiles waits until the page can read the files chosen in a picker. The
// first read can take a second or more on a busy computer, and until then the
// page shows nothing of the file, so it would seem to have ignored it.
func (b *browser) awaitFiles(ctx context.Context, node map[string]any) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id, _ := node["objectId"].(string)
	if id == "" {
		var r struct {
			Object struct {
				ObjectID string `json:"objectId"`
			} `json:"object"`
		}
		if b.call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": node["backendNodeId"]}, &r) != nil {
			return
		}
		id = r.Object.ObjectID
	}
	read := "async function() { for (const f of [...this.files]) await f.slice(0, 1).arrayBuffer(); }"
	_ = b.call(ctx, "Runtime.callFunctionOn", map[string]any{"objectId": id, "functionDeclaration": read, "awaitPromise": true}, nil)
}

// stage copies a file into the browser's folder, where the browser can
// read it inside its sandbox, and gives its path there. Each file gets a
// folder of its own so it keeps its name.
func (b *browser) stage(name string, r io.Reader) (string, error) {
	b.mu.Lock()
	b.staged++
	n := b.staged
	b.mu.Unlock()
	dir := filepath.Join(b.dir, "files", strconv.Itoa(n))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errors.New("could not get the file ready")
	}
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", errors.New("could not get the file ready")
	}
	_, err = io.Copy(f, io.LimitReader(r, maxPick))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", errors.New("could not get the file ready")
	}
	return p, nil
}

// downloaded gives, and forgets, the downloads finished since the model
// last looked. It waits a moment for ones that have just begun.
func (b *browser) downloaded(ctx context.Context) []string {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		b.mu.Lock()
		going := false
		for _, d := range b.downloads {
			going = going || !d.done && time.Since(d.began) < 10*time.Second
		}
		b.mu.Unlock()
		if !going || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.mu.Lock()
	done := b.finished
	b.finished = nil
	b.mu.Unlock()
	var out []string
	for _, d := range done {
		out = append(out, b.aboutDownload(d))
	}
	return out
}

// aboutDownload says what a download saved, with a look inside it.
func (b *browser) aboutDownload(d *download) string {
	name := d.name
	if name == "" {
		name = "a file"
	}
	if d.stopped {
		return name + ": the download stopped before it finished"
	}
	// Only files in the browser's downloads folder are looked at: the
	// browser names the file after the download, or after its name.
	saved := filepath.Join(b.dir, "downloads")
	tries := []string{filepath.Join(saved, d.id)}
	if d.path != "" {
		tries = append([]string{d.path}, tries...)
	}
	if d.name != "" && filepath.IsLocal(d.name) {
		tries = append(tries, filepath.Join(saved, d.name))
	}
	for _, p := range tries {
		if rel, err := filepath.Rel(saved, p); err != nil || !filepath.IsLocal(rel) {
			continue
		}
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		s := name + " (" + sizeText(info.Size()) + ")"
		if info.Size() <= maxPick {
			s += glimpse(p)
		}
		return s
	}
	return name + " (" + sizeText(d.size) + ")"
}

func (b *browser) inspect(ctx context.Context, query string) string {
	var s string
	if err := b.eval(ctx, "window.__oc.inspect("+jsString(query)+")", &s); err != nil {
		return "Couldn't look closely: " + err.Error()
	}
	return s
}

func (b *browser) isOpen() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opened
}

func (b *browser) close() {
	if b.conn != nil {
		_ = b.conn.Close()
	}
	b.proc.stop()
	removeLater(b.dir)
	if b.shortTmp != "" {
		removeLater(b.shortTmp)
	}
}

// The longest page a whole-page screenshot shows, in pixels.
const longestShot = 8000

// picture is a screenshot to show the user, as an image file.
type picture struct {
	Data          []byte
	Mime          string
	Width, Height int
	Title         string // the page's or window's own title, shown under it
}

// picture captures the page for the user, sharper than the screenshots the
// model sees. whole takes the full length of the page, up to longestShot.
func (b *browser) picture(ctx context.Context, v pageView, whole bool) (picture, error) {
	if v.Width == 0 || v.View == 0 {
		v.Width, v.View = pageWidth, pageHeight
	}
	scale, format, mime := 1.5, "png", "image/png"
	clip := map[string]any{"x": v.X, "y": v.Y, "width": v.Width, "height": v.View}
	params := map[string]any{}
	if whole && v.Height > v.View {
		// A long page is kept to a sensible file size.
		scale, format, mime = 1, "jpeg", "image/jpeg"
		clip["x"], clip["y"], clip["height"] = 0, 0, min(v.Height, longestShot)
		params["captureBeyondViewport"] = true
		params["quality"] = 90
	}
	clip["scale"] = scale
	params["format"], params["clip"] = format, clip
	var r struct {
		Data string `json:"data"`
	}
	if err := b.call(ctx, "Page.captureScreenshot", params, &r); err != nil {
		return picture{}, err
	}
	data, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil || len(data) == 0 {
		return picture{}, errors.New("the screenshot came out empty")
	}
	h := clip["height"].(int)
	return picture{Data: data, Mime: mime, Width: int(float64(v.Width) * scale), Height: int(float64(h) * scale)}, nil
}

// lastLines is the end of text, at most n non-empty lines.
func lastLines(text string, n int) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return strings.Join(keep, "\n")
}
