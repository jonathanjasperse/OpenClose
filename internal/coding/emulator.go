package coding

// run_in_emulator, look_at_emulator and use_emulator: an Android phone the AI
// tries the apps it builds on. It is Google's emulator, confined like any
// program a reply starts, without a window. It runs from a picture of a phone
// that has just started, so it is there in seconds, and each reply gets a clean
// one. Nothing done on it is kept.
//
// The AI reaches it through an adb of the reply's own, which is told to leave
// USB alone and looks for no other emulators, so a phone of the user's that is
// plugged in never shows up there. Apps in the emulator can use the internet,
// and this computer at 10.0.2.2, as on any emulator.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openclose/internal/android"
)

// The phone's screen. It is small, because every pixel is drawn without the
// graphics card, and is still what layouts are made for: 360 by 640 dp.
const phoneWidth, phoneHeight, phoneDensity = 720, 1280, 320

// emulator is the phone while it runs, and what the AI last saw on it.
type emulator struct {
	tools  android.Tools
	box    *box // its home and temporary folder
	proc   *process
	serial string
	port   int // adb's

	mu     sync.Mutex // one tool works it at a time
	pkg    string     // the app under test
	items  []phoneItem
	scale  float64 // of the picture the AI saw
	width  int
	height int
}

// letGoPhone takes the emulator and adb from the reply, which holds l.mu, and
// gives what stops them.
func (l *Live) letGoPhone() func() {
	e, adb, b := l.emulator, l.adb, l.adbBox
	l.emulator, l.adb, l.adbBox = nil, nil, nil
	return func() {
		if e != nil {
			e.stop()
		}
		if adb != nil {
			adb.stop()
		}
		if b != nil {
			b.remove()
		}
	}
}

func (e *emulator) stop() {
	e.proc.stop()
	e.box.remove()
}

func (p *process) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// toolBox is a box for the emulator or adb: a home and a temporary folder, and
// no project.
func toolBox(k *androidKit) (*box, error) {
	sweep.Do(sweepRuns)
	root, err := scratchDir("run-")
	if err != nil {
		return nil, err
	}
	b := &box{root: root, work: filepath.Join(root, "project"), have: map[string]fileStamp{}, android: k}
	for _, d := range []string{b.work, filepath.Join(b.home(), ".android"), b.temp()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			b.remove()
			return nil, errPhone
		}
	}
	if makeTreeWritable(root) != nil {
		b.remove()
		return nil, errPhone
	}
	return b, nil
}

var errPhone = errors.New("the emulator couldn't be prepared. The computer may be out of space")

// startTool starts adb or the emulator itself, confined.
func startTool(b *box, env []string, exe string, args ...string) (*process, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir, cmd.Env = b.work, env
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	return startConfined(cmd, b.writable(), out, false)
}

// startADB starts the reply's own adb, if it isn't running.
func (l *Live) startADB() (*androidKit, error) {
	k := l.kit()
	if k == nil {
		return nil, errors.New("the Android tools aren't ready. Tell the user to look at Android app testing in Settings, under Coding")
	}
	l.mu.Lock()
	running := l.adb != nil && !l.adb.exited()
	l.mu.Unlock()
	if running {
		return k, nil
	}
	b, err := toolBox(k)
	if err != nil {
		return nil, err
	}
	env := phoneEnv(b, k.tools, "")
	// No phone has the serial number "none", and there are no ports to search.
	p, err := startTool(b, env, filepath.Join(k.tools.ADB, "adb.exe"), "--one-device", "none", "nodaemon", "server", "start")
	if err != nil {
		b.remove()
		return nil, err
	}
	l.mu.Lock()
	if l.closed || l.adb != nil && !l.adb.exited() {
		closed := l.closed
		l.mu.Unlock()
		p.stop()
		b.remove()
		if closed {
			return nil, errors.New("the reply has ended")
		}
		return k, nil
	}
	old := l.adbBox
	l.adb, l.adbBox = p, b
	l.mu.Unlock()
	if old != nil {
		old.remove()
	}
	for try := 0; try < 100 && !p.exited(); try++ {
		if answers("http://localhost:" + strconv.Itoa(k.port)) {
			return k, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("adb didn't start: " + Clip(cleanOutput(p.out.String()), 400))
}

// phoneEnv is the environment for adb and the emulator, which finds its phone
// in avds.
func phoneEnv(b *box, t android.Tools, avds string) []string {
	env := newEnv()
	for _, kv := range commandEnv(b, false, 0) {
		name, value, _ := strings.Cut(kv, "=")
		env.set(name, value)
	}
	env.set("ADB_LOCAL_TRANSPORT_MAX_PORT", "5554")
	env.set("ADB_MDNS_AUTO_CONNECT", "none")
	env.set("ADB_MDNS", "0")
	home := filepath.Join(b.home(), ".android")
	env.set("ANDROID_EMULATOR_HOME", home)
	env.set("ANDROID_USER_HOME", home)
	if t.Emulator != "" {
		env.set("ANDROID_HOME", filepath.Dir(t.Emulator))
		env.set("ANDROID_SDK_ROOT", filepath.Dir(t.Emulator))
	}
	if avds != "" {
		env.set("ANDROID_AVD_HOME", avds)
	}
	return env.list()
}

var phoneMu sync.Mutex // one phone is made at a time

const phoneName, cleanState = "openclose", "clean"

// phoneFolder is where the phone is kept, and mark the file that says it is
// finished. That is outside the folder, where only OpenClose can make it.
func phoneFolder(t android.Tools) (folder, mark string) {
	key := t.Image
	if info, err := os.Stat(filepath.Join(t.Emulator, "emulator.exe")); err == nil {
		key += fmt.Sprintf("|%d|%d", info.Size(), info.ModTime().Unix())
	}
	folder = filepath.Join(runsDir(), fmt.Sprintf("android-phone-%08x", crc32.ChecksumIEEE([]byte(key))))
	return folder, folder + ".ready"
}

// phoneOptions are for every start of the emulator.
func phoneOptions(ports [2]int) []string {
	return []string{"-avd", phoneName, "-ports", fmt.Sprintf("%d,%d", ports[0], ports[1]), "-no-window", "-no-audio", "-no-boot-anim",
		"-no-metrics", "-skip-adb-auth", "-gpu", "swiftshader"}
}

// startPhone gives the reply's emulator, starting it if it isn't running, and
// says whether this is the first one this computer ever started.
func (l *Live) startPhone(ctx context.Context) (*emulator, bool, error) {
	l.mu.Lock()
	e := l.emulator
	l.mu.Unlock()
	if e != nil && !e.proc.exited() {
		return e, false, nil
	}
	if e != nil {
		l.mu.Lock()
		l.emulator = nil
		l.mu.Unlock()
		e.stop()
	}
	k, err := l.startADB()
	if err != nil {
		return nil, false, err
	}
	folder, mark := phoneFolder(k.tools)
	first := false
	for try := 0; ; try++ {
		phoneMu.Lock()
		if !exists(mark) {
			first = true
			err = makePhone(ctx, k, folder, mark)
		}
		phoneMu.Unlock()
		if err != nil {
			return nil, first, err
		}
		e, err = runPhone(ctx, k, folder, "-read-only", "-snapshot", cleanState, "-force-snapshot-load", "-no-snapshot-save")
		if err == nil || ctx.Err() != nil || try > 0 {
			break
		}
		// The saved phone may be damaged, so it is made afresh, once.
		phoneMu.Lock()
		_ = os.Remove(mark)
		phoneMu.Unlock()
	}
	if err != nil {
		return nil, first, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		e.stop()
		return nil, first, errors.New("the reply has ended")
	}
	l.emulator = e
	l.mu.Unlock()
	return e, first, nil
}

// makePhone starts a new phone once and saves it as it is then. It takes a
// minute or so.
func makePhone(ctx context.Context, k *androidKit, folder, mark string) error {
	// Phones made with earlier versions of the tools are no use any more.
	old, _ := filepath.Glob(filepath.Join(runsDir(), "android-phone-*"))
	for _, f := range old {
		_ = os.RemoveAll(f)
	}
	if exists(folder) {
		return errors.New("the emulator is still closing. Try again in a moment")
	}
	avd := filepath.Join(folder, phoneName+".avd")
	if os.MkdirAll(avd, 0o700) != nil {
		return errPhone
	}
	cores := min(4, max(2, runtime.NumCPU()/2))
	kind := filepath.Base(filepath.Dir(k.tools.Image)) // default or google_apis
	sdk := filepath.Dir(k.tools.Emulator)
	image, err := filepath.Rel(sdk, k.tools.Image)
	if err != nil {
		return errPhone
	}
	config := fmt.Sprintf("abi.type=x86_64\nhw.cpu.arch=x86_64\nhw.cpu.ncore=%d\nhw.ramSize=2048\nhw.lcd.width=%d\nhw.lcd.height=%d\nhw.lcd.density=%d\n"+
		"hw.keyboard=yes\nhw.mainKeys=no\nhw.camera.back=none\nhw.camera.front=none\nhw.audioInput=no\nhw.audioOutput=no\nhw.gpu.enabled=yes\nhw.gpu.mode=swiftshader\n"+
		"disk.dataPartition.size=4G\nimage.sysdir.1=%s\ntag.id=%s\nPlayStore.enabled=no\n",
		cores, phoneWidth, phoneHeight, phoneDensity, image+string(filepath.Separator), kind)
	ini := fmt.Sprintf("avd.ini.encoding=UTF-8\npath=%s\ntarget=android-%d\n", avd, k.tools.API)
	if os.WriteFile(filepath.Join(avd, "config.ini"), []byte(config), 0o600) != nil ||
		os.WriteFile(filepath.Join(folder, phoneName+".ini"), []byte(ini), 0o600) != nil || makeTreeWritable(folder) != nil {
		return errPhone
	}
	// The mobile connection comes up only from the second start on, so the
	// first one just sets the phone up.
	if err := setUpPhone(ctx, k, folder); err != nil {
		return err
	}
	e, err := runPhone(ctx, k, folder, "-no-snapshot")
	if err != nil {
		return err
	}
	defer e.stop()
	if err := e.goMobile(ctx); err != nil {
		return err
	}
	select { // what else starts with a phone goes on for a little longer
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(6 * time.Second):
	}
	if _, err := e.shell(ctx, "wm user-rotation lock 0; wm dismiss-keyguard; input keyevent 3; sleep 1"); err != nil {
		return err
	}
	out, err := e.adb(ctx, time.Minute, "emu", "avd", "snapshot", "save", cleanState)
	if err != nil || !strings.Contains(string(out), "OK") {
		return errPhone
	}
	e.turnOff(ctx)
	// The emulator also leaves the memory of its last run, which is big and never
	// used. Sandboxed programs could have changed what is here, so it goes
	// through a root.
	if root, err := os.OpenRoot(folder); err == nil {
		_ = root.RemoveAll(filepath.Join(phoneName+".avd", "snapshots", "default_boot"))
		root.Close()
	}
	return os.WriteFile(mark, nil, 0o600)
}

// setUpPhone starts a new phone for the first time and changes its settings.
func setUpPhone(ctx context.Context, k *androidKit, folder string) error {
	e, err := runPhone(ctx, k, folder, "-no-snapshot")
	if err != nil {
		return err
	}
	defer e.stop()
	// It writes its own settings first. Moving pictures would keep the screen
	// from ever being still, which reading it waits for. The keyboard on the
	// screen would hide half of it, and a swipe over it types a word.
	// Without being told which SIM carries data, it left the mobile connection
	// off on two new phones of two.
	if _, err := e.shell(ctx, "for i in 1 2 3 4 5 6 7 8 9 10; do [ \"$(settings get secure user_setup_complete)\" = 1 ] && break; sleep 1; done; "+
		"for s in window_animation_scale transition_animation_scale animator_duration_scale; do settings put global $s 0; done; "+
		"settings put secure show_ime_with_hard_keyboard 0; settings put system screen_off_timeout 2147483647; svc power stayon true; svc wifi disable; "+
		"for i in 1 2 3 4 5 6 7 8 9 10; do [ \"$(getprop gsm.sim.state)\" = LOADED ] && break; sleep 1; done; settings put global multi_sim_data_call 1; sleep 3; sync"); err != nil {
		return err
	}
	e.turnOff(ctx)
	return nil
}

// turnOff ends the emulator so that it can finish writing its files.
func (e *emulator) turnOff(ctx context.Context) {
	_, _ = e.adb(ctx, 10*time.Second, "emu", "kill")
	select {
	case <-e.proc.done:
	case <-time.After(20 * time.Second):
	}
	e.proc.stop()
}

// goMobile leaves the phone with only its mobile connection. Its Wi-Fi doesn't
// work for the first seconds after a start from what is saved, so an app's
// first request would fail. Android may turn the Wi-Fi back on while it starts,
// so this goes on until it is as it should be. A phone without the internet is
// never saved, because every reply after this would get it.
func (e *emulator) goMobile(ctx context.Context) error {
	for try := 1; try <= 40 && ctx.Err() == nil; try++ {
		line := "svc wifi disable; svc data enable; sleep 2; dumpsys connectivity"
		if try%10 == 0 { // it gave up on connecting
			line = "svc data disable; sleep 1; " + line
		}
		out, _ := e.shell(ctx, line)
		if mobileUp.MatchString(out) && !strings.Contains(out, "ni{WIFI") {
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.New("the emulator's phone couldn't connect to its network. Try again")
}

// mobileUp is how Android lists a mobile connection that works.
var mobileUp = regexp.MustCompile(`ni\{MOBILE\S* CONNECTED`)

// runPhone starts the emulator and waits until its phone is ready.
func runPhone(ctx context.Context, k *androidKit, folder string, options ...string) (*emulator, error) {
	b, err := toolBox(k)
	if err != nil {
		return nil, err
	}
	ports := [2]int{freePort(), freePort()}
	p, err := startTool(b, phoneEnv(b, k.tools, folder), filepath.Join(k.tools.Emulator, "emulator.exe"), append(phoneOptions(ports), options...)...)
	if err != nil {
		b.remove()
		return nil, err
	}
	e := &emulator{tools: k.tools, box: b, proc: p, serial: "emulator-" + strconv.Itoa(ports[0]), port: k.port,
		scale: 1, width: phoneWidth, height: phoneHeight}
	deadline := time.Now().Add(4 * time.Minute)
	for {
		if ctx.Err() != nil {
			e.stop()
			return nil, ctx.Err()
		}
		if p.exited() || time.Now().After(deadline) {
			said := cleanOutput(p.out.String())
			e.stop()
			return nil, phoneTrouble(said)
		}
		// Asked together, since the package service comes last.
		if out, err := e.shell(ctx, "getprop sys.boot_completed; pm path android"); err == nil && strings.HasPrefix(out, "1") && strings.Contains(out, "package:") {
			return e, nil
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// phoneTrouble says why the emulator didn't start, from what it printed.
func phoneTrouble(said string) error {
	low := strings.ToLower(said)
	switch {
	case strings.Contains(low, "hypervisor") && (strings.Contains(low, "not installed") || strings.Contains(low, "not operational") || strings.Contains(low, "requires hardware acceleration")),
		strings.Contains(low, "x86_64 emulation currently requires"):
		return errors.New("the emulator can't run on this computer yet: Windows Hypervisor Platform is switched off. Tell the user to open Turn Windows features on or off from the Start menu, tick Windows Hypervisor Platform, press OK and restart the computer. If that doesn't help, virtualization is off in the computer's BIOS")
	case strings.Contains(low, "disk space") || strings.Contains(low, "no space"):
		return errors.New("the emulator needs more free disk space. Tell the user to free up about 10 GB")
	case strings.Contains(low, "memory") && (strings.Contains(low, "insufficient") || strings.Contains(low, "not enough") || strings.Contains(low, "allocate")):
		return errors.New("there isn't enough free memory for the emulator, which needs about 3 GB. Tell the user to close other programs, or to use a smaller AI model or a shorter context")
	}
	var last []string
	for _, line := range strings.Split(said, "\n") {
		if strings.HasPrefix(line, "ERROR") || strings.HasPrefix(line, "FATAL") || strings.HasPrefix(line, "PANIC") {
			last = append(last, strings.Join(strings.Fields(line), " "))
		}
	}
	return errors.New("the emulator didn't start. " + Clip(strings.Join(last[max(0, len(last)-4):], "\n"), 600))
}

// adb runs one adb command on the emulator and gives what it printed.
func (e *emulator) adb(ctx context.Context, limit time.Duration, args ...string) ([]byte, error) {
	cmd := exec.Command(filepath.Join(e.tools.ADB, "adb.exe"), append([]string{"-s", e.serial}, args...)...)
	cmd.Dir, cmd.Env = e.box.work, phoneEnv(e.box, e.tools, "")
	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problems
	cmd.WaitDelay = 2 * time.Second
	p, err := startConfined(cmd, e.box.writable(), &output{}, false)
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		err = errors.New("the emulator didn't answer in time")
	}
	p.stop()
	<-p.done
	if err != nil {
		return nil, err
	}
	if p.exitCode() != 0 {
		return out.Bytes(), errors.New(Clip(strings.TrimSpace(problems.String()+"\n"+out.String()), 1500))
	}
	return out.Bytes(), nil
}

func (e *emulator) shell(ctx context.Context, line string) (string, error) {
	out, err := e.adb(ctx, 30*time.Second, "shell", line)
	return strings.ReplaceAll(string(out), "\r\n", "\n"), err
}

// foundAPK is an app that was built.
type foundAPK struct {
	rel  string
	when time.Time
}

// findAPKs lists the apps in a folder that can be installed, newest first.
// Those that only test another app, and those that aren't signed, come last.
func findAPKs(fsys fs.FS) []foundAPK {
	var found []foundAPK
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", ".gradle", "intermediates":
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(p), ".apk") && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				found = append(found, foundAPK{p, info.ModTime()})
			}
		}
		return nil
	})
	last := func(f foundAPK) int {
		low := strings.ToLower(f.rel)
		if strings.Contains(low, "androidtest") || strings.Contains(low, "unsigned") {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(found, func(a, b foundAPK) int {
		if d := last(a) - last(b); d != 0 {
			return d
		}
		return b.when.Compare(a.when)
	})
	return found
}

func chooseAPK(found []foundAPK, name string) (foundAPK, error) {
	if len(found) == 0 {
		return foundAPK{}, errors.New("there is no APK")
	}
	if name == "" {
		return found[0], nil
	}
	want := strings.ToLower(strings.TrimPrefix(name, "/"))
	var names []string
	for _, f := range found {
		if low := strings.ToLower(f.rel); low == want || path.Base(low) == path.Base(want) || strings.HasSuffix(want, "/"+low) {
			return f, nil
		}
		names = append(names, f.rel)
	}
	return foundAPK{}, fmt.Errorf("there is no APK called %s, only %s,", name, strings.Join(names[:min(len(names), 8)], ", "))
}

// runInEmulator builds an app if asked, installs it on the emulator, opens it
// and says what is on the screen.
func (s Session) runInEmulator(ctx context.Context, dir, sub string, index int, a arguments) (string, error) {
	if !s.androidTools() {
		return "", errors.New("Android apps can't be tried in this chat")
	}
	where := s.projectName(index)
	if sub != "." {
		where += "/" + sub
	}
	detail := "Install the newest app built in " + where + " on an Android emulator, out of sight, and open it. It can use the internet there."
	if a.Command != "" {
		detail = "Build it in a copy of " + where + " on this computer:\n" + a.Command + "\nThen install it on an Android emulator, out of sight, and open it. It can use the internet there."
		if s.Packages {
			detail += "\nThe build can download packages and tools from package sites."
		}
	}
	if err := s.Live.adbNote(a.Command); err != nil {
		return "", err
	}
	if !s.allowed(ctx, "Run this app in the Android emulator?", detail, nil) {
		return "", errors.New("declined. Don't run it again unless the user asks")
	}
	var report strings.Builder
	project := s.Folders[index-1]
	var root *os.Root
	var apk foundAPK
	place := dir
	if a.Command != "" {
		b, err := s.Live.copyFor(project, dir, s.Packages)
		if err != nil {
			return "", err
		}
		work := filepath.Join(b.work, filepath.FromSlash(sub))
		if info, err := os.Stat(work); err != nil || !info.IsDir() {
			return "", errors.New("that folder isn't in the project. Give the project number, e.g. 1, or a folder in it, e.g. 1/android")
		}
		limit := time.Duration(a.Minutes) * time.Minute
		if limit <= 0 {
			limit = 10 * time.Minute
		}
		started := time.Now()
		text, ok, err := runIn(ctx, b, work, a.Command, s.budget()/2, min(max(limit, commandLimit), longestCommand))
		if err != nil {
			return "", err
		}
		if !ok {
			return "The build didn't succeed, so the app wasn't run.\n" + text, nil
		}
		place = b.work
		if root, err = os.OpenRoot(place); err != nil {
			return "", errCopy
		}
		defer root.Close()
		if apk, err = chooseAPK(findAPKs(root.FS()), a.App); err != nil {
			return "The build succeeded, but " + err.Error() + " in what it made. For an app the emulator can install, build it with gradle assembleDebug.\nBuild output:\n" + text, nil
		}
		fmt.Fprintf(&report, "Built in %s.", seconds(time.Since(started)))
		if apk.when.Before(started) {
			report.WriteString(" The build had nothing new to make, so this is the app that was there already.")
		}
		report.WriteString("\n")
	} else {
		places := []string{dir}
		if b := s.Live.madeCopy(project); b != nil {
			places = []string{b.work, dir}
		}
		var err error
		for _, p := range places {
			if root, err = os.OpenRoot(p); err != nil {
				return "", missing
			}
			defer root.Close()
			place = p
			if apk, err = chooseAPK(findAPKs(root.FS()), a.App); err == nil {
				break
			}
		}
		if err != nil {
			return "", fmt.Errorf("%v in the project. Give the build command as build to build it first, e.g. gradle assembleDebug", err)
		}
	}
	name, err := packageIn(root, apk.rel)
	if err != nil {
		return "", err
	}
	said, opened, err := s.openOnPhone(ctx, index, phoneApp{project, place, apk.rel}, name, s.budget()-report.Len())
	if err != nil {
		return "", err
	}
	report.WriteString(said)
	if opened {
		report.WriteString("\nIt stays open until your reply ends: try it with use_emulator, and look at its log with look_at_emulator.")
	}
	return report.String(), nil
}

// phoneApp is an app that was opened on the emulator: the project it is from,
// and the folder its APK is in, which is the project's or that of its copy.
type phoneApp struct{ project, place, rel string }

// openOnPhone installs an app on the emulator, starting that if it isn't
// running, and opens it. It tells the model how that went and what is on the
// screen, and says whether the app opened. name is the app's package.
func (s Session) openOnPhone(ctx context.Context, index int, app phoneApp, name string, budget int) (string, bool, error) {
	e, first, err := s.Live.startPhone(ctx)
	if err != nil {
		return "", false, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var report strings.Builder
	if first {
		report.WriteString("The emulator was set up for the first time, which it needs only once.\n")
	}
	file := filepath.Join(app.place, filepath.FromSlash(app.rel))
	install := func() (string, error) {
		out, err := e.adb(ctx, 4*time.Minute, "install", "-r", "-t", "-d", file)
		if err == nil && !strings.Contains(string(out), "Success") {
			err = errors.New(strings.TrimSpace(string(out)))
		}
		return string(out), err
	}
	_, err = install()
	if err != nil && strings.Contains(err.Error(), "UPDATE_INCOMPATIBLE") {
		_, _ = e.adb(ctx, time.Minute, "uninstall", name)
		_, err = install()
	}
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	if err != nil {
		return report.String() + "The emulator couldn't install " + modelPath(index, app.rel) + ". " + installTrouble(err.Error(), e.tools.API), false, nil
	}
	e.pkg, e.items = name, nil
	_, _ = e.shell(ctx, "logcat -b crash -c; logcat -c")
	opened, err := e.open(ctx)
	if err != nil {
		return report.String() + "Installed " + name + ", but it couldn't be opened: " + err.Error(), false, nil
	}
	s.Live.mu.Lock()
	s.Live.phoneApp = &app
	s.Live.mu.Unlock()
	fmt.Fprintf(&report, "Installed %s (%s) on an Android %s phone and opened %s.\n", modelPath(index, app.rel), name, androidName(e.tools.API), opened)
	time.Sleep(time.Second)
	view, err := s.phoneScreen(ctx, e, "", budget-report.Len())
	if err != nil {
		return "", false, err
	}
	report.WriteString(view)
	return report.String(), true, nil
}

// reopen starts the emulator again with the app that was open on it last, for
// a picture of it, and tells the model what is on the screen. The emulator
// closes with each reply, but what was built is still in the copy.
func (s Session) reopen(ctx context.Context) (string, error) {
	s.Live.mu.Lock()
	app := s.Live.phoneApp
	s.Live.mu.Unlock()
	if app == nil || !s.androidTools() || !slices.Contains(s.Folders, app.project) {
		return "", errPhoneOff
	}
	root, err := os.OpenRoot(app.place)
	if err != nil {
		return "", errPhoneOff
	}
	defer root.Close()
	name, err := packageIn(root, app.rel)
	if err != nil {
		return "", errPhoneOff
	}
	index := slices.Index(s.Folders, app.project) + 1
	if !s.allowed(ctx, "Run this app in the Android emulator?", "Open "+s.shown(index, app.rel)+" again on an Android emulator, out of sight, to send you a picture of it. It can use the internet there.", nil) {
		return "", errors.New("declined. Don't run it again unless the user asks")
	}
	said, opened, err := s.openOnPhone(ctx, index, *app, name, s.budget()-1000)
	if err == nil && !opened {
		err = errors.New(said)
	}
	if err != nil {
		return "", err
	}
	return "The emulator had closed, so this is the app as it was last built, just started. If its code changed since, build it again with run_in_emulator and send another.\n" + said, nil
}

var errPhoneOff = errors.New("the emulator isn't running, as it closes when each reply ends. Call run_in_emulator first: it starts it and opens the app. Give build only if the app has to be built again")

// androidName is the version people know an API level by: 37 is Android 17.
func androidName(api int) string {
	if api < 33 {
		return "12"
	}
	return strconv.Itoa(api - 20)
}

// open starts the app from its icon, and says which screen that is.
func (e *emulator) open(ctx context.Context) (string, error) {
	out, _ := e.shell(ctx, "cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER "+e.pkg)
	lines := strings.Fields(out)
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "/") {
		return "", errors.New("it has no screen that opens from an icon. Check the manifest for an activity with the MAIN action and the LAUNCHER category, and android:exported=\"true\"")
	}
	screen := lines[len(lines)-1]
	out, err := e.shell(ctx, "am start -W -S -n "+shellQuote(screen))
	if err == nil && strings.Contains(out, "Error") {
		err = errors.New(Clip(strings.TrimSpace(out), 600))
	}
	return strings.TrimPrefix(screen, e.pkg+"/"), err
}

// installTrouble explains what adb says when an app can't be installed.
func installTrouble(said string, api int) string {
	why := ""
	switch {
	case strings.Contains(said, "NO_CERTIFICATES"):
		why = "It isn't signed. Build the debug version, e.g. with gradle assembleDebug."
	case strings.Contains(said, "OLDER_SDK"):
		why = fmt.Sprintf("Its minSdk is higher than the emulator's Android, which is API %d.", api)
	case strings.Contains(said, "NO_MATCHING_ABIS"):
		why = "Its native code isn't built for x86_64, which the emulator needs. Add x86_64 to abiFilters."
	case strings.Contains(said, "INSUFFICIENT_STORAGE"):
		why = "It is too big for the emulator."
	}
	return strings.TrimSpace(why + "\n" + Clip(said, 800))
}

// lookAtEmulator says what is on the screen now, or what the app's log says.
func (s Session) lookAtEmulator(ctx context.Context, a arguments) (string, error) {
	e, err := s.phone()
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if a.Log != "" {
		return e.appLog(ctx, a.Log, s.budget())
	}
	return s.phoneScreen(ctx, e, "", s.budget())
}

// phone is the emulator while it runs.
func (s Session) phone() (*emulator, error) {
	if !s.androidTools() {
		return nil, errors.New("Android apps can't be tried in this chat")
	}
	s.Live.mu.Lock()
	e := s.Live.emulator
	s.Live.mu.Unlock()
	if e == nil || e.proc.exited() {
		return nil, errPhoneOff
	}
	return e, nil
}

// useEmulator taps, types, presses keys and scrolls, in that order.
func (s Session) useEmulator(ctx context.Context, a arguments) (string, error) {
	e, err := s.phone()
	if err != nil {
		return "", err
	}
	if a.At == "" && a.Text == "" && a.Keys == "" && a.Scroll == "" {
		return "", errors.New("give tap, text, keys or scroll")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	keys, err := phoneKeys(a.Keys)
	if err != nil {
		return "", err
	}
	if err := typeable(a.Text); err != nil {
		return "", err
	}
	did := ""
	if a.At != "" {
		x, y, item, err := e.aim(a.At)
		if err != nil {
			return "", err
		}
		line := fmt.Sprintf("input tap %d %d", x, y)
		did = "Tapped "
		if a.Hold {
			line, did = fmt.Sprintf("input swipe %d %d %d %d 900", x, y, x, y), "Held "
		}
		if item != nil {
			did += item.describe() + ".\n"
		} else {
			did += "at " + a.At + ".\n"
		}
		if _, err := e.shell(ctx, line); err != nil {
			return "", err
		}
		// Text for a field takes the place of what is in it.
		if a.Text != "" && item != nil && item.kind == "field" && item.value != "" {
			time.Sleep(200 * time.Millisecond)
			if _, err := e.shell(ctx, "input keycombination 113 29; input keyevent 67"); err != nil {
				return "", err
			}
		}
	}
	if a.Text != "" {
		time.Sleep(200 * time.Millisecond)
		for i, line := range strings.Split(strings.ReplaceAll(a.Text, "\r\n", "\n"), "\n") {
			if i > 0 {
				_, _ = e.shell(ctx, "input keyevent 66")
			}
			if line != "" {
				if _, err := e.shell(ctx, "input text "+shellQuote(line)); err != nil {
					return "", err
				}
			}
		}
		did += "Typed the text.\n"
	}
	for _, k := range keys {
		if _, err := e.shell(ctx, k); err != nil {
			return "", err
		}
	}
	if a.Scroll != "" {
		line, err := e.swipe(a.Scroll)
		if err != nil {
			return "", err
		}
		if _, err := e.shell(ctx, line); err != nil {
			return "", err
		}
	}
	time.Sleep(400 * time.Millisecond)
	view, err := s.phoneScreen(ctx, e, did, s.budget())
	return view, err
}

// swipe is the command that scrolls the biggest list on the screen, or the
// whole screen. Down shows what is further down.
func (e *emulator) swipe(direction string) (string, error) {
	area := image.Rect(0, e.height/10, e.width, e.height*9/10)
	size := 0
	for _, it := range e.items {
		if it.scrolls && it.box.Dx()*it.box.Dy() > size {
			area, size = it.box, it.box.Dx()*it.box.Dy()
		}
	}
	x, y := (area.Min.X+area.Max.X)/2, (area.Min.Y+area.Max.Y)/2
	w, h := area.Dx()*3/10, area.Dy()*3/10
	from, to := image.Pt(x, y), image.Pt(x, y)
	switch strings.ToLower(strings.TrimSpace(direction)) {
	case "down":
		from.Y, to.Y = y+h, y-h
	case "up":
		from.Y, to.Y = y-h, y+h
	case "right":
		from.X, to.X = x+w, x-w
	case "left":
		from.X, to.X = x-w, x+w
	default:
		return "", errors.New("give scroll as down, up, left or right")
	}
	return fmt.Sprintf("input swipe %d %d %d %d 350", from.X, from.Y, to.X, to.Y), nil
}

var phoneKeyCodes = map[string]string{"enter": "66", "back": "4", "home": "3", "recents": "187", "tab": "61", "delete": "67", "backspace": "67",
	"escape": "111", "esc": "111", "space": "62", "up": "19", "down": "20", "left": "21", "right": "22", "menu": "82", "search": "84",
	"volumeup": "24", "volumedown": "25", "power": "26"}

// phoneKeys turns the names of keys into commands. Turning the phone counts as
// a key.
func phoneKeys(keys string) ([]string, error) {
	var out []string
	for _, k := range strings.FieldsFunc(keys, func(r rune) bool { return r == ' ' || r == ',' || r == '+' || r == '\n' }) {
		low := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(k))
		switch code := phoneKeyCodes[low]; {
		case code != "":
			out = append(out, "input keyevent "+code)
		case low == "landscape":
			out = append(out, "wm user-rotation lock 1; sleep 1")
		case low == "portrait":
			out = append(out, "wm user-rotation lock 0; sleep 1")
		default:
			return nil, fmt.Errorf("there is no key %q. Use back, home, enter, tab, delete, recents, up, down, left, right, landscape or portrait, and text for typing", k)
		}
	}
	return out, nil
}

// typeable refuses what the emulator's typing command can't type.
func typeable(text string) error {
	for _, r := range text {
		if r > '~' || r < ' ' && r != '\n' && r != '\r' {
			return fmt.Errorf("the emulator can type only plain English letters, digits and signs, not %q. Test with other text", string(r))
		}
	}
	return nil
}

// shellQuote makes text one word for the phone's shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// phoneScreen reads the screen for the AI: whether the app is still running,
// what is on it, and a picture when the AI can see.
func (s Session) phoneScreen(ctx context.Context, e *emulator, did string, budget int) (string, error) {
	xml, err := e.dump(ctx)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	state, _ := e.shell(ctx, "dumpsys activity activities | grep -m1 -E 'topResumedActivity|ResumedActivity'; echo @@; pidof "+shellQuote(e.pkg)+"; echo @@; logcat -d -b crash -v raw; logcat -b crash -c")
	var b strings.Builder
	b.WriteString(did)
	shown, rest, _ := strings.Cut(state, "@@")
	pid, crash, _ := strings.Cut(rest, "@@")
	if text := crashIn(crash, e.pkg); text != "" {
		b.WriteString("THE APP CRASHED:\n" + Clip(text, max(1500, budget/2)) + "\n")
	} else if strings.TrimSpace(pid) == "" {
		b.WriteString("The app isn't running any more. It may have closed itself.\n")
	}
	view := readScreen(xml)
	if view.width > 0 {
		e.width, e.height = view.width, view.height
	}
	e.items, e.scale = view.items, 1
	pictured := false
	if s.Vision {
		if img, err := e.screenshot(ctx); err == nil {
			seen, scale := modelPicture(img)
			if seen != "" {
				e.width, e.height, e.scale, pictured = img.Bounds().Dx(), img.Bounds().Dy(), scale, true
				s.Live.mu.Lock()
				s.Live.shot = seen
				s.Live.mu.Unlock()
			}
		}
	}
	if m := resumed.FindStringSubmatch(shown); m != nil {
		if m[1] == e.pkg {
			fmt.Fprintf(&b, "On the screen, %s:\n", m[2])
		} else {
			fmt.Fprintf(&b, "On the screen is %s, not the app:\n", m[1])
		}
	} else {
		b.WriteString("On the screen:\n")
	}
	switch {
	case err != nil:
		b.WriteString("(What is on it couldn't be read, because something on it keeps moving.")
		if pictured {
			b.WriteString(" Go by the picture, and tap a point in it.")
		}
		b.WriteString(")\n")
	case len(view.lines) == 0:
		b.WriteString("(Nothing that can be read: it is empty, or the app draws it itself.)\n")
	default:
		b.WriteString(Clip(strings.Join(view.lines, "\n"), max(1500, budget-b.Len()-300)) + "\n")
	}
	if pictured {
		fmt.Fprintf(&b, "A picture of it is attached, %d×%d.", int(float64(e.width)*e.scale), int(float64(e.height)*e.scale))
	}
	return strings.TrimSpace(b.String()), nil
}

var resumed = regexp.MustCompile(`ResumedActivity.*?\s([\w.]+)/([\w.$]+)`)

// dump is the screen as Android describes it to people who can't see it.
func (e *emulator) dump(ctx context.Context) (string, error) {
	for try := 0; try < 2 && ctx.Err() == nil; try++ {
		out, _ := e.adb(ctx, 25*time.Second, "exec-out", "uiautomator dump /dev/tty")
		if i, j := bytes.Index(out, []byte("<hierarchy")), bytes.LastIndex(out, []byte("</hierarchy>")); i >= 0 && j > i {
			return string(out[i : j+len("</hierarchy>")]), nil
		}
	}
	return "", errors.New("the screen couldn't be read")
}

func (e *emulator) screenshot(ctx context.Context) (image.Image, error) {
	out, err := e.adb(ctx, 20*time.Second, "exec-out", "screencap -p")
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(out))
}

// crashIn is the part of Android's list of crashes that is about the app: the
// error, where in the app it happened and what caused it.
func crashIn(log, pkg string) string {
	if pkg == "" || !strings.Contains(log, pkg) {
		return ""
	}
	var out []string
	system := 0
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		line = strings.TrimRight(line, " \r")
		if line == "" || strings.HasPrefix(line, "--------- ") {
			continue
		}
		// Android's own part of a stack trace is long and says little.
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "at ") && !strings.Contains(t, pkg) {
			if system++; system > 3 {
				continue
			}
		} else {
			system = 0
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// appLog is what the app wrote to Android's log: the lines with some words in
// them, or the newest.
func (e *emulator) appLog(ctx context.Context, words string, budget int) (string, error) {
	// By its name, so that what it wrote before it crashed is there too.
	line := "u=$(pm list packages -U " + shellQuote(e.pkg) + " | sed -n 's/^package:" + strings.ReplaceAll(e.pkg, ".", `\.`) + " uid:\\([0-9]*\\).*/\\1/p'); logcat -d -v tag ${u:+--uid=$u}"
	out, err := e.shell(ctx, line)
	if err != nil {
		return "", err
	}
	want := strings.ToLower(strings.TrimSpace(words))
	all := want == "all" || want == "*" || want == "true"
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "--------- ") {
			continue
		}
		if all || strings.Contains(strings.ToLower(l), want) {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		if all {
			return "The app has written nothing to its log.", nil
		}
		return fmt.Sprintf("Nothing in the app's log has %q in it. Give log as all to see its newest lines.", words), nil
	}
	note := ""
	if len(lines) > 120 {
		note = fmt.Sprintf("The newest 120 of %d lines:\n", len(lines))
		lines = lines[len(lines)-120:]
	}
	return note + fitOutput(strings.Join(lines, "\n"), budget-200), nil
}

// aim turns what the AI gave as tap into a place on the screen: an item's
// number or text, or a point in the picture as x,y.
func (e *emulator) aim(at string) (int, int, *phoneItem, error) {
	at = strings.TrimSpace(strings.Trim(strings.TrimSpace(at), `"'()[]`))
	if x, y, ok := strings.Cut(at, ","); ok {
		fx, errX := strconv.ParseFloat(strings.TrimSpace(x), 64)
		fy, errY := strconv.ParseFloat(strings.TrimSpace(y), 64)
		if errX == nil && errY == nil {
			px, py := int(fx/e.scale), int(fy/e.scale)
			if px < 0 || py < 0 || px >= e.width || py >= e.height {
				return 0, 0, nil, fmt.Errorf("%s is outside the screen, which is %d×%d", at, int(float64(e.width)*e.scale), int(float64(e.height)*e.scale))
			}
			return px, py, nil, nil
		}
	}
	middle := func(it *phoneItem) (int, int, *phoneItem, error) {
		return (it.box.Min.X + it.box.Max.X) / 2, (it.box.Min.Y + it.box.Max.Y) / 2, it, nil
	}
	count := 0
	for i := range e.items {
		count = max(count, e.items[i].number)
	}
	if n, err := strconv.Atoi(at); err == nil {
		for i := range e.items {
			if e.items[i].number == n && n > 0 {
				return middle(&e.items[i])
			}
		}
		if count == 0 {
			return 0, 0, nil, errors.New("look at the screen with look_at_emulator first, so what is on it is numbered")
		}
		return 0, 0, nil, fmt.Errorf("there is no number %d on the screen: it goes up to %d", n, count)
	}
	low := strings.ToLower(at)
	for pass := 0; at != "" && pass < 4; pass++ { // what can be tapped first, then whole texts
		for i := range e.items {
			it := &e.items[i]
			if (it.number > 0) != (pass < 2) {
				continue
			}
			for _, t := range []string{it.name, it.value, it.id} {
				t = strings.ToLower(t)
				if t != "" && (t == low || pass%2 == 1 && strings.Contains(t, low)) {
					return middle(it)
				}
			}
		}
	}
	return 0, 0, nil, fmt.Errorf("there is no %q on the screen. Give a number from look_at_emulator, or a point as x,y. If it may be further down, scroll first", at)
}

// phoneShot is the emulator's screen for the user, and whether there is one.
func (l *Live) phoneShot(ctx context.Context) (picture, string, error) {
	l.mu.Lock()
	e := l.emulator
	l.mu.Unlock()
	if e == nil || e.proc.exited() {
		return picture{}, "", errPhoneOff
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	img, err := e.screenshot(ctx)
	if err != nil {
		return picture{}, "", err
	}
	data, err := pngData(img)
	if err != nil {
		return picture{}, "", err
	}
	return picture{Data: data, Mime: "image/png", Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Title: e.pkg + " on Android"}, "the emulator's screen", nil
}

func (l *Live) hasPhone() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.emulator != nil && !l.emulator.proc.exited()
}

// hadPhone says whether an app on the emulator is the last thing that ran.
func (l *Live) hadPhone() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phoneApp != nil && len(l.apps) == 0
}
