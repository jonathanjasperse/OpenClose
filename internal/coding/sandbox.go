package coding

// Commands the AI runs, and apps it starts, run on this computer in a copy of
// the project made for the chat (see copies.go), never in the folder itself. Each
// platform's sandbox file keeps them from changing anything outside that copy
// and a cache folder: a low-integrity process in a job on Windows, a sandbox
// profile on macOS and bubblewrap on Linux. Their tools are set not to
// report usage, and to work offline unless the user lets commands download
// packages, which then come only from package sites (see gate.go).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openclose/internal/paths"
)

// commandLimit is how long run_command may take unless the AI asks for
// more, up to longestCommand, for a big build or a first download.
const commandLimit, longestCommand = 3 * time.Minute, 30 * time.Minute

// runsDir holds the copies, which are deleted when OpenClose closes at the
// latest, and the caches that tools keep between runs.
func runsDir() string { return paths.RunsDir() }

// box is one copy of a project, with a home and temporary folder of its own.
type box struct {
	root  string   // removed with everything in it afterwards
	work  string   // the copy of the project
	links []string // links to the project's dependency folders
	name  string   // the project's, as the user knows it
	log   *CommandLog
	gate  *gate // where its downloads go, when it may download packages
	// android is what builds need for Android, when the user turned that on.
	android *androidKit
	// have is the project's files as the copy has them, by slash path, and
	// synced when they were last brought up to date.
	have   map[string]fileStamp
	synced time.Time
	git    string // the state of the project's repository that its .git is from
	// packages is what packagesIn said when the copy was made. rested says
	// that a reply ended since something last ran in it, unwanted that it goes
	// as soon as the app in it has stopped, and remade that it took the place
	// of an earlier one, which the AI hasn't been told yet.
	packages                 []string
	rested, unwanted, remade bool
}

var sweep sync.Once

// newBox copies a project for a run. With packages, the run may download
// from package sites.
func newBox(project string, packages bool) (*box, error) {
	sweep.Do(sweepRuns)
	root, err := scratchDir("run-")
	if err != nil {
		return nil, err
	}
	b := &box{root: root, work: filepath.Join(root, "project"), have: map[string]fileStamp{}, synced: time.Now()}
	if packages {
		if b.gate, err = openGate(); err != nil {
			b.remove()
			return nil, err
		}
	}
	for _, d := range []string{b.work, b.home(), b.temp(), filepath.Join(b.home(), "AppData", "Roaming"), filepath.Join(b.home(), "AppData", "Local")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			b.remove()
			return nil, errors.New("could not prepare a copy of the project. The computer may be out of space")
		}
	}
	if err := copyProject(project, b.work, &b.links, &b.packages, func(rel string, info fs.FileInfo) { b.have[rel] = stampOf(info) }); err != nil {
		b.remove()
		if errors.Is(err, errTooBig) {
			return nil, errCopy
		}
		return nil, errors.New("could not copy the project to run it. The computer may be out of space, or another program may be using one of its files")
	}
	b.giveGit(project)
	// Only now, with the copy complete, may sandboxed programs change it, so
	// none can slip a link into it while it is being filled.
	if err := makeTreeWritable(root); err != nil {
		b.remove()
		return nil, errors.New("could not prepare a safe place to run the project")
	}
	return b, nil
}

// scratchDir makes a new, empty folder for a run. Sandboxed programs can't
// change it until it is made writable.
func scratchDir(prefix string) (string, error) {
	if err := os.MkdirAll(runsDir(), 0o700); err != nil {
		return "", errors.New("could not prepare a copy of the project. The computer may be out of space")
	}
	dir, err := os.MkdirTemp(runsDir(), prefix)
	if err != nil {
		return "", errors.New("could not prepare a copy of the project. The computer may be out of space")
	}
	return dir, nil
}

func (b *box) home() string { return filepath.Join(b.root, "home") }
func (b *box) temp() string { return filepath.Join(b.root, "tmp") }

// writable is where programs in this box may make changes.
func (b *box) writable() []string { return []string{b.root, cacheDir()} }

// remove deletes the copy. The links to dependency folders go first, so
// nothing can reach through them.
func (b *box) remove() {
	if b.gate != nil {
		b.gate.close()
	}
	for _, l := range b.links {
		_ = os.Remove(l)
	}
	removeLater(b.root)
}

// removeLater deletes a folder, retrying for a while: on Windows a program
// that was just stopped can hold its files open for a moment. What is left
// is cleared by sweepRuns on a later start.
func removeLater(dir string) {
	if os.RemoveAll(dir) == nil {
		return
	}
	go func() {
		for i := 0; i < 20; i++ {
			time.Sleep(250 * time.Millisecond)
			if os.RemoveAll(dir) == nil {
				return
			}
		}
	}()
}

// sweepRuns clears copies left behind when the app last closed suddenly.
func sweepRuns() {
	entries, _ := os.ReadDir(runsDir())
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "run-") && !strings.HasPrefix(name, "page-") && !strings.HasSuffix(name, ".part") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 6*time.Hour {
			_ = os.RemoveAll(filepath.Join(runsDir(), name))
		}
	}
}

var cacheOnce sync.Once

// cacheDir keeps tools' caches, such as Go's build cache, between runs so a
// second run is quick. Only sandboxed runs use it.
func cacheDir() string {
	dir := filepath.Join(runsDir(), "cache")
	cacheOnce.Do(func() {
		mark := filepath.Join(dir, ".ready")
		if _, err := os.Stat(mark); err == nil {
			return
		}
		if os.MkdirAll(dir, 0o700) == nil && makeWritable(dir) == nil {
			_ = os.WriteFile(mark, nil, 0o600)
		}
	})
	return dir
}

// copyProject copies a project for a run. Dependency folders such as
// node_modules are linked rather than copied: they are often huge, and the
// sandbox only lets the run read them.
func copyProject(source, dst string, links, packages *[]string, copied func(rel string, info fs.FileInfo)) error {
	return snapshotWith(source, dst, func(rel string) {
		*packages = append(*packages, packageNames(source, rel)...)
		real := filepath.Join(source, filepath.FromSlash(rel))
		into := filepath.Join(dst, filepath.FromSlash(rel))
		if sandboxCanWrite(real) {
			return // a run could change it through a link
		}
		switch strings.ToLower(filepath.Base(rel)) {
		case "node_modules":
			linkModules(real, into, links)
		default: // a Python virtual environment
			if linkDir(real, into) == nil {
				*links = append(*links, into)
			}
		}
	}, copied)
}

// dependencyDir says whether a folder the copy leaves out should be linked
// into it instead.
func dependencyDir(root *os.Root, rel, name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", ".venv":
		return true
	}
	_, err := root.Stat(filepath.Join(filepath.FromSlash(rel), "pyvenv.cfg"))
	return err == nil
}

// linkModules gives the copy a node_modules folder of its own whose entries
// link to the project's. Tools can then write their caches there (Vite keeps
// one in node_modules/.vite) while every package stays read-only.
func linkModules(real, into string, links *[]string) {
	entries, err := os.ReadDir(real)
	if err != nil || os.Mkdir(into, 0o700) != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if moduleCache(name) {
			continue // caches start empty
		}
		from, to := filepath.Join(real, name), filepath.Join(into, name)
		info, err := os.Stat(from)
		switch {
		case err != nil:
		case info.IsDir():
			// A package linked from elsewhere, as workspaces do, is checked
			// where it really is.
			if e.Type()&fs.ModeType != fs.ModeDir {
				if target, err := filepath.EvalSymlinks(from); err != nil || sandboxCanWrite(target) {
					continue
				}
			}
			if linkDir(from, to) == nil {
				*links = append(*links, to)
			}
		case info.Mode().IsRegular() && info.Size() <= 8<<20:
			_ = copyFile(from, to)
		}
	}
}

// moduleCache says whether something in node_modules is a tool's cache.
func moduleCache(name string) bool {
	switch strings.ToLower(name) {
	case ".cache", ".vite", ".vite-temp", ".tmp":
		return true
	}
	return false
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

// process is a sandboxed program and what it prints.
type process struct {
	cmd  *exec.Cmd
	conf *confinement
	out  *output
	done chan struct{}
	err  error
}

// startProcess runs a shell command line in dir, inside the box's sandbox.
func startProcess(b *box, dir, line string, env []string) (*process, error) {
	cmd := shell(line)
	cmd.Dir = dir
	cmd.Env = env
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	return startConfined(cmd, b.writable(), out, false)
}

// startConfined starts cmd in the sandbox, able to change only writable.
// With web, it may also connect to the internet where the sandbox itself
// blocks that (on macOS); only the browser asks for it, and keeps itself to
// libraryHosts.
func startConfined(cmd *exec.Cmd, writable []string, out *output, web bool) (*process, error) {
	if !sandboxReady() {
		return nil, errNoSandbox
	}
	conf, err := confine(cmd, writable, web)
	if err != nil {
		return nil, errNoSandbox
	}
	if err := cmd.Start(); err != nil {
		conf.close()
		return nil, fmt.Errorf("could not start it: %v", err)
	}
	if err := conf.started(cmd); err != nil {
		conf.kill(cmd)
		_ = cmd.Wait()
		conf.close()
		return nil, errNoSandbox
	}
	p := &process{cmd: cmd, conf: conf, out: out, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

var errNoSandbox = errors.New("this computer can't run commands safely here, so they are switched off")

// stop ends the program and everything it started.
func (p *process) stop() {
	p.conf.kill(p.cmd)
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
	p.conf.close()
}

// exitCode is the code the program ended with, or -1.
func (p *process) exitCode() int {
	if p.err == nil {
		return 0
	}
	var ee interface{ ExitCode() int } // *exec.ExitError, or exitError
	if errors.As(p.err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// exitError is how a program started without exec.Cmd ended.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitError) ExitCode() int { return int(e) }

// runHere runs a command in the reply's copy of a project, in folder sub of it,
// and says how it went with what it printed. It may take limit, and with
// packages it may download from package sites.
func runHere(ctx context.Context, live *Live, project, dir, sub, command string, budget int, limit time.Duration, packages bool) (string, error) {
	limit = min(max(limit, commandLimit), longestCommand)
	if live == nil { // no reply to keep the copy for, as in tests
		live = NewLive()
		defer live.Close()
	}
	b, err := live.copyFor(project, dir, packages)
	if err != nil {
		return "", err
	}
	folder := filepath.Join(b.work, filepath.FromSlash(sub))
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return "", errors.New("that folder isn't in the project. Give the project number, e.g. 1, or a folder in it, e.g. 1/frontend")
	}
	before, refs := stamps(b.work), gitRefs(b.work)
	// The room left is for the notes about what the run leaves behind.
	text, passed, err := runIn(ctx, b, folder, command, budget-800, limit)
	if err != nil {
		return "", err
	}
	// They go right after the first line, so they are still there when the
	// result is cut short for later replies.
	note := leftBehind(b.work, dir, before)
	if !passed && live.running(project) {
		note = strings.TrimPrefix(note+"\n[The app you started from this copy is still running. If the command couldn't replace its files, start it again with the build in the same command, which stops the old one first.]", "\n")
	}
	if git := gitNote(command, passed, refs, gitRefs(b.work)); git != "" {
		note = strings.TrimPrefix(note+"\n"+git, "\n")
	}
	if b.remade {
		b.remade = false
		note = strings.TrimPrefix(note+"\n[The user installed other packages, so this ran in a new copy of the project, without what your earlier commands made.]", "\n")
	}
	if note != "" {
		head, rest, _ := strings.Cut(text, "\n")
		text = head + "\n" + note + "\n" + rest
	}
	return text, nil
}

// runIn runs a command in dir, a folder of the box's copy, and says how it
// went with what it printed, and whether it succeeded.
func runIn(ctx context.Context, b *box, dir, command string, budget int, limit time.Duration) (string, bool, error) {
	started := time.Now()
	p, err := startProcess(b, dir, command, commandEnv(b, true, 0))
	if err != nil {
		return "", false, err
	}
	shown := b.log.begin(b.where(dir), command, p.out)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	var why string
	select {
	case <-p.done:
	case <-ctx.Done():
		why = "stopped"
	case <-timer.C:
		why = "slow"
	}
	// Whatever it left running in the background stops with it.
	p.stop()
	if why != "" {
		shown.end(why, 0)
	} else {
		shown.end("done", p.exitCode())
	}
	if why == "stopped" {
		return "", false, ctx.Err()
	}
	took := time.Since(started)
	text := fitOutput(cleanOutput(p.out.String()), budget-500)
	if text == "" {
		text = "(It printed nothing.)"
	}
	text += refusedNote(b)
	switch {
	case why == "slow":
		more := fmt.Sprintf(" If it is a big build or a first download, run it again with minutes set higher, up to %d.", int(longestCommand.Minutes()))
		if limit >= longestCommand {
			more = " Split it into smaller steps."
		}
		return fmt.Sprintf("Stopped after %d minutes, before it finished. If it serves a page or keeps watching for changes, use start_app instead. For tests, run fewer at a time.%s\nOutput so far:\n%s", int(limit.Minutes()), more, text), false, nil
	case p.exitCode() == 0:
		return fmt.Sprintf("Passed (exit code 0) in %s.\n%s", seconds(took), text), true, nil
	default:
		return fmt.Sprintf("Failed (exit code %d) in %s.\n%s", p.exitCode(), seconds(took), text), false, nil
	}
}

// refusedNote names the sites a run tried to download from that aren't
// package sites, if any, so the AI knows why that failed.
func refusedNote(b *box) string {
	if b.gate == nil {
		return ""
	}
	sites := b.gate.refusedSites()
	if len(sites) == 0 {
		return ""
	}
	return "\n[OpenClose let it download only from package sites, so it couldn't reach " + strings.Join(sites, ", ") + ".]"
}

func seconds(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1f s", d.Seconds())
	}
	return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

// commandEnv is the environment for a run: the user's, without anything that
// looks like a secret, with home, temporary and cache folders inside the
// copy, and tools told to stay offline, skip colours and keep quiet about
// usage. once is for commands that should finish rather than keep watching;
// port, when not 0, is offered to apps as PORT.
func commandEnv(b *box, once bool, port int) []string {
	env := newEnv()
	realHome, _ := os.UserHomeDir()
	home, tmp, cache := b.home(), b.temp(), cacheDir()
	appData := os.Getenv("APPDATA")

	env.set("HOME", home)
	env.set("TMPDIR", tmp)
	env.set("TEMP", tmp)
	env.set("TMP", tmp)
	if runtime.GOOS == "windows" {
		env.set("USERPROFILE", home)
		env.set("APPDATA", filepath.Join(home, "AppData", "Roaming"))
		env.set("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	} else {
		env.set("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		env.set("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
		env.set("XDG_CACHE_HOME", filepath.Join(cache, "xdg"))
	}

	// What is already installed stays visible, read-only.
	modCache := os.Getenv("GOMODCACHE")
	if modCache == "" {
		gopath := filepath.SplitList(os.Getenv("GOPATH"))
		if len(gopath) == 0 || gopath[0] == "" {
			gopath = []string{filepath.Join(realHome, "go")}
		}
		env.set("GOPATH", gopath[0])
		modCache = filepath.Join(gopath[0], "pkg", "mod")
		env.set("GOMODCACHE", modCache)
	}
	userBase := filepath.Join(realHome, ".local")
	switch runtime.GOOS {
	case "windows":
		userBase = filepath.Join(appData, "Python")
		if dir := filepath.Join(appData, "npm"); appData != "" && exists(dir) {
			env.set("npm_config_prefix", dir)
		}
	case "darwin":
		userBase = filepath.Join(realHome, "Library", "Python")
	}
	if exists(userBase) && os.Getenv("PYTHONUSERBASE") == "" {
		env.set("PYTHONUSERBASE", userBase)
	}
	for name, dir := range map[string]string{"CARGO_HOME": ".cargo", "RUSTUP_HOME": ".rustup"} {
		if os.Getenv(name) == "" && exists(filepath.Join(realHome, dir)) {
			env.set(name, filepath.Join(realHome, dir))
		}
	}

	settings := map[string]string{
		// Package managers keep what they download in the cache.
		"npm_config_update_notifier": "false", "npm_config_fund": "false", "npm_config_audit": "false",
		"npm_config_cache": filepath.Join(cache, "npm"), "NO_UPDATE_NOTIFIER": "1", "COREPACK_ENABLE_DOWNLOAD_PROMPT": "0",
		"PIP_DISABLE_PIP_VERSION_CHECK": "1", "PIP_CACHE_DIR": filepath.Join(cache, "pip"), "UV_CACHE_DIR": filepath.Join(cache, "uv"),
		"CARGO_NET_OFFLINE": "true", "DENO_NO_UPDATE_CHECK": "1", "GOCACHE": filepath.Join(cache, "go-build"),
		// Addresses on this computer don't go through a proxy, so local
		// servers work.
		"NO_PROXY": "localhost,127.0.0.1,::1,.localhost", "NODE_USE_ENV_PROXY": "1",
		// No usage reports.
		"DO_NOT_TRACK": "1", "NEXT_TELEMETRY_DISABLED": "1", "NUXT_TELEMETRY_DISABLED": "1",
		"ASTRO_TELEMETRY_DISABLED": "1", "GATSBY_TELEMETRY_DISABLED": "1", "STORYBOOK_DISABLE_TELEMETRY": "1",
		"NG_CLI_ANALYTICS": "false", "TURBO_TELEMETRY_DISABLED": "1", "YARN_ENABLE_TELEMETRY": "0",
		"DOTNET_CLI_TELEMETRY_OPTOUT": "1", "HOMEBREW_NO_ANALYTICS": "1", "EXPO_NO_TELEMETRY": "1",
		"WRANGLER_SEND_METRICS": "false",
		// Plain output, no questions, no browser windows.
		"NO_COLOR": "1", "FORCE_COLOR": "0", "TERM": "dumb", "BROWSER": "none", "GIT_TERMINAL_PROMPT": "0", "GIT_EDITOR": ":",
		"PYTHONIOENCODING": "utf-8", "PYTHONUTF8": "1",
	}
	proxy := deadProxy
	if b.gate == nil {
		// Offline: package managers use only what is already on this
		// computer, and tools that would go online anyway find a proxy that
		// leads nowhere.
		maps.Copy(settings, map[string]string{"npm_config_offline": "true", "COREPACK_ENABLE_NETWORK": "0",
			"YARN_ENABLE_NETWORK": "0", "PIP_NO_INDEX": "1", "UV_OFFLINE": "1",
			"GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local"})
	} else {
		// Downloads go through the gate to package sites. Go keeps its
		// modules, their checksums and newer versions of Go in the cache, and
		// falls back on the modules already on this computer when the
		// internet can't be reached.
		proxy = b.gate.url()
		goProxy := "https://proxy.golang.org"
		if dl := filepath.Join(modCache, "cache", "download"); exists(dl) {
			goProxy += "|" + fileURL(dl)
		}
		goPath := filepath.Join(cache, "go")
		maps.Copy(settings, map[string]string{"GOPATH": goPath, "GOMODCACHE": filepath.Join(goPath, "pkg", "mod"), "GOPROXY": goProxy,
			"GOSUMDB": "sum.golang.org", "GOTOOLCHAIN": "auto", "GOFLAGS": strings.TrimSpace(os.Getenv("GOFLAGS") + " -modcacherw"),
			"COREPACK_HOME": filepath.Join(cache, "corepack"), "NUGET_PACKAGES": filepath.Join(cache, "nuget"),
			"CONAN_HOME": filepath.Join(cache, "conan"), "CPM_SOURCE_CACHE": filepath.Join(cache, "cpm"),
			"DOTNET_NOLOGO": "1", "DOTNET_SKIP_FIRST_TIME_EXPERIENCE": "1"})
		if runtime.GOOS == "windows" && os.Getenv("GIT_CONFIG_COUNT") == "" {
			// Libraries such as JUCE have paths too long for Windows' old limit.
			maps.Copy(settings, map[string]string{"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.longpaths", "GIT_CONFIG_VALUE_0": "true"})
		}
	}
	settings["HTTP_PROXY"], settings["HTTPS_PROXY"], settings["ALL_PROXY"] = proxy, proxy, proxy
	// Java reads none of those. Gradle keeps what it downloads in the cache and
	// stops when the command does, since nothing outlives a command here.
	maps.Copy(settings, map[string]string{"JAVA_TOOL_OPTIONS": javaOptions(b, proxy),
		"GRADLE_USER_HOME": filepath.Join(cache, "gradle"), "ANDROID_USER_HOME": filepath.Join(home, ".android"),
		"GRADLE_OPTS": strings.TrimSpace(os.Getenv("GRADLE_OPTS") + " -Dorg.gradle.daemon=false -Dorg.gradle.console=plain -Dorg.gradle.welcome=never")})
	for k, v := range settings {
		env.set(k, v)
		if strings.HasSuffix(k, "_PROXY") && runtime.GOOS != "windows" {
			env.set(strings.ToLower(k), v)
		}
	}
	if once {
		env.set("CI", "true") // test runners finish instead of watching
	} else {
		// An app keeps watching, even when OpenClose itself was started by a
		// build service that set CI.
		env.unset("CI")
	}
	if port > 0 {
		env.set("PORT", strconv.Itoa(port))
	}
	if b.android != nil {
		b.android.apply(env, b)
	}
	return env.list()
}

const deadProxy = "http://127.0.0.1:9"

// fileURL is a folder's file:// address, as Go takes it in GOPROXY.
func fileURL(dir string) string {
	p := filepath.ToSlash(dir)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/Users/... on Windows
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// environment is a set of variables. Windows ignores case in their names.
type environment struct {
	names []string
	vals  map[string]string
}

func newEnv() *environment {
	e := &environment{vals: map[string]string{}}
	for _, kv := range os.Environ() {
		// Skip a leading "=": Windows keeps each drive's folder as =C:=C:\...
		if len(kv) < 2 {
			continue
		}
		i := strings.Index(kv[1:], "=") + 1
		if i > 0 && !secretName(kv[:i]) {
			e.set(kv[:i], kv[i+1:])
		}
	}
	return e
}

func (e *environment) key(k string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(k)
	}
	return k
}

func (e *environment) set(k, v string) {
	key := e.key(k)
	if _, ok := e.vals[key]; !ok {
		e.names = append(e.names, k)
	}
	e.vals[key] = v
}

func (e *environment) unset(k string) {
	key := e.key(k)
	if _, ok := e.vals[key]; !ok {
		return
	}
	delete(e.vals, key)
	for i, n := range e.names {
		if e.key(n) == key {
			e.names = append(e.names[:i], e.names[i+1:]...)
			break
		}
	}
}

func (e *environment) list() []string {
	out := make([]string, 0, len(e.names))
	for _, k := range e.names {
		out = append(out, k+"="+e.vals[e.key(k)])
	}
	return out
}

// secretName says whether a variable's name suggests it holds a password,
// key or token, or a way to reach one, so runs never see it.
func secretName(k string) bool {
	u := strings.ToUpper(k)
	for _, p := range []string{"AWS_", "AZURE_", "GCP_", "GOOGLE_", "GITHUB_", "GH_", "GITLAB_", "NPM_TOKEN", "NODE_AUTH",
		"OPENAI", "ANTHROPIC", "HF_", "HUGGING", "DOCKER_", "SSH_", "GPG_", "KUBE", "VAULT_", "OPENCLOSE_"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	for _, s := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "API_KEY", "APIKEY",
		"ACCESS_KEY", "PRIVATE_KEY", "AUTH", "COOKIE", "SESSION"} {
		if strings.Contains(u, s) {
			return true
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// freePort finds a port on this computer that nothing listens on.
func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// output keeps the start and the newest part of what a program prints.
type output struct {
	mu    sync.Mutex
	head  []byte
	tail  []byte
	total int64
}

const headKeep, tailKeep = 8 << 10, 96 << 10

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := len(p)
	o.total += int64(n)
	if room := headKeep - len(o.head); room > 0 {
		k := min(room, len(p))
		o.head = append(o.head, p[:k]...)
		p = p[k:]
	}
	o.tail = append(o.tail, p...)
	if len(o.tail) > 2*tailKeep {
		o.tail = append([]byte(nil), o.tail[len(o.tail)-tailKeep:]...)
	}
	return n, nil
}

// String is everything kept, with a note where something was left out.
func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	tail := o.tail
	if len(tail) > tailKeep {
		tail = tail[len(tail)-tailKeep:]
	}
	if int64(len(o.head)+len(tail)) < o.total {
		return string(o.head) + "\n[… output left out …]\n" + string(tail)
	}
	return string(o.head) + string(tail)
}

// newest is about the last n bytes printed, from the start of a line, and how
// much was printed in all.
func (o *output) newest(n int) (string, int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	kept := append(append([]byte(nil), o.head...), o.tail...)
	if len(kept) <= n {
		return string(kept), o.total
	}
	kept = kept[len(kept)-n:]
	if i := bytes.IndexByte(kept, '\n'); i >= 0 {
		kept = kept[i+1:]
	}
	return "[… earlier output left out …]\n" + string(kept), o.total
}

// since is what was printed after the first n bytes, and the new total.
func (o *output) since(n int64) (string, int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if n >= o.total {
		return "", o.total
	}
	all := append(append([]byte(nil), o.head...), o.tail...)
	start := int64(len(all)) - (o.total - n) // where byte n is in what is kept
	if start < 0 {
		return "[… earlier output left out …]\n" + string(o.tail), o.total
	}
	return string(all[start:]), o.total
}

var (
	ansi    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	blanks  = regexp.MustCompile(`\n{4,}`)
	padding = regexp.MustCompile(`[ \t]+\n`)
	// javaNote is what Java prints each time it starts with our settings.
	javaNote = regexp.MustCompile(`(?m)^Picked up JAVA_TOOL_OPTIONS:.*\n?`)
)

// cleanOutput makes printed text plain: no colour codes, and for lines a
// progress bar rewrote, only their last state.
func cleanOutput(s string) string {
	s = ansi.ReplaceAllString(strings.ToValidUTF8(s, "?"), "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = javaNote.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if j := strings.LastIndex(strings.TrimRight(l, "\r"), "\r"); j >= 0 {
			lines[i] = l[j+1:]
		}
	}
	s = strings.Join(lines, "\n")
	s = padding.ReplaceAllString(s, "\n")
	s = blanks.ReplaceAllString(s, "\n\n\n")
	return strings.Trim(s, "\n")
}

// fitOutput shortens long output to about n characters, keeping a quarter
// from the start and the rest from the end, where results and errors
// usually are.
func fitOutput(s string, n int) string {
	n = max(n, 2000)
	if len(s) <= n {
		return s
	}
	head, tail := s[:n/4], s[len(s)-n*3/4:]
	if i := strings.LastIndexByte(head, '\n'); i > 0 {
		head = head[:i]
	}
	if i := strings.IndexByte(tail, '\n'); i >= 0 && i < len(tail)-1 {
		tail = tail[i+1:]
	}
	for !utf8.ValidString(tail) && len(tail) > 0 {
		tail = tail[1:]
	}
	left := strings.Count(s, "\n") - strings.Count(head, "\n") - strings.Count(tail, "\n")
	return fmt.Sprintf("%s\n[… %d lines left out …]\n%s", strings.ToValidUTF8(head, ""), max(left, 1), tail)
}
