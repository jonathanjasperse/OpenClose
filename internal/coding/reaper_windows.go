//go:build windows

package coding

// Starting REAPER on Windows, for test_plugin and reaper_script.
//
// REAPER runs from a slim copy of its own files in the app's folder, with
// none of the plugins people keep in its folder, and with a fresh profile
// each time: dummy audio, no update check, and only the plugin under test
// in its plugin folders. REAPER also looks in the shared VST3 folders, so
// the profile starts with a note that it already tried each plugin there,
// which keeps it from loading the user's plugins. It runs on the reply's
// hidden desktop, confined like any app the AI starts. REAPER's licence
// terms apply as usual; its evaluation reminder is left for the user, and
// the count it keeps carries over from run to run.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	win "golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// reaperPath is where REAPER is installed, or "" when it isn't.
func reaperPath() string {
	var dirs []string
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\REAPER`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		if v, _, err := k.GetStringValue(""); err == nil && v != "" {
			dirs = append(dirs, v)
		}
		k.Close()
	}
	for _, env := range []string{"ProgramW6432", "ProgramFiles"} {
		if p := os.Getenv(env); p != "" {
			dirs = append(dirs, filepath.Join(p, "REAPER (x64)"), filepath.Join(p, "REAPER"))
		}
	}
	for _, d := range dirs {
		exe := filepath.Join(d, "reaper.exe")
		if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() {
			return exe
		}
	}
	return ""
}

// reaPlugs are REAPER's own effects, kept in the slim copy.
var reaPlugs = strings.Fields("reacast reacomp reacontrolmidi readelay reaeq reafir reagate reainsert realimit reaninjam reapitch reasamplomatic reastream reasurround reasurround2 reasyndr reasynth reatune reaverb reaverbate reavocode reavoice reaxcomp")

var engineMu sync.Mutex

// reaperEngine is the slim copy of REAPER, made once for each version. It
// stays as the app made it: programs in the sandbox can't change it.
func reaperEngine(exe string) (string, error) {
	info, err := os.Stat(exe)
	if err != nil {
		return "", errors.New("REAPER couldn't be found")
	}
	name := fmt.Sprintf("reaper-%x-%x", info.Size(), info.ModTime().Unix())
	dir := filepath.Join(runsDir(), name)
	engineMu.Lock()
	defer engineMu.Unlock()
	if exists(filepath.Join(dir, "reaper.exe")) {
		return filepath.Join(dir, "reaper.exe"), nil
	}
	if err := os.MkdirAll(runsDir(), 0o700); err != nil {
		return "", errors.New("REAPER couldn't be prepared. The computer may be out of space")
	}
	part := dir + ".part"
	_ = os.RemoveAll(part)
	from := filepath.Dir(exe)
	plugs := map[string]bool{}
	for _, p := range reaPlugs {
		plugs[p] = true
	}
	keep := func(rel string) bool {
		rel = strings.ToLower(rel)
		folder, file := filepath.Split(rel)
		switch strings.TrimSuffix(folder, `\`) {
		case "":
			return file == "reaper.exe"
		case "plugins":
			switch {
			case strings.HasPrefix(file, "reaper_"), strings.HasSuffix(file, ".ttf"), strings.HasSuffix(file, ".otf"):
				return true
			}
			switch file {
			case "jsfx.dll", "elastique2.dll", "elastique3.dll", "rubberband.dll", "soundtouch.dll", "default_layouts.txt", "default.reaperosc":
				return true
			}
		case `plugins\fx`:
			return plugs[strings.TrimSuffix(strings.TrimSuffix(file, ".rpl"), ".dll")]
		}
		return false
	}
	err = filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(from, p)
		if e.IsDir() {
			if low := strings.ToLower(rel); rel != "." && low != "plugins" && low != `plugins\fx` {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || !keep(rel) {
			return nil
		}
		to := filepath.Join(part, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		return copyFile(p, to)
	})
	if err == nil && !exists(filepath.Join(part, "reaper.exe")) {
		err = errors.New("no reaper.exe")
	}
	if err == nil {
		err = os.Rename(part, dir)
	}
	if err != nil {
		_ = os.RemoveAll(part)
		return "", errors.New("REAPER couldn't be prepared. The computer may be out of space")
	}
	// Copies of other versions are no longer needed.
	entries, _ := os.ReadDir(runsDir())
	for _, e := range entries {
		if n := e.Name(); e.IsDir() && strings.HasPrefix(n, "reaper-") && n != name {
			_ = os.RemoveAll(filepath.Join(runsDir(), n))
		}
	}
	return filepath.Join(dir, "reaper.exe"), nil
}

// reaperSettings is the profile's reaper.ini: plugins only from the
// profile's own folder, dummy audio, no splash and no update check.
func reaperSettings(plugins string) string {
	lines := []string{"[reaper]",
		"vstpath=" + plugins, "vstpath64=" + plugins, "clap_path_win64=" + plugins, "lv2path_win64=" + plugins,
		"disabledxscan=1", "verchk=0", "splash=0", "audioclosestop=0", "audiocloseinactive=0",
		"[audioconfig]", "mode=4"}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// skipShared writes the note that REAPER already tried each plugin in the
// shared VST3 folder and none of them loaded, so it leaves them alone.
// REAPER knows a plugin by its file name with anything but letters, digits
// and dots made _, and by when its program was last written.
func skipShared(profile string) error {
	common, err := win.KnownFolderPath(win.FOLDERID_ProgramFilesCommon, 0)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("[vstcache]\r\n")
	stamp := func(p string) string {
		info, err := os.Stat(p)
		if err != nil {
			return ""
		}
		var raw [8]byte
		binary.LittleEndian.PutUint64(raw[:], uint64(info.ModTime().UnixNano()/100+116444736000000000))
		return fmt.Sprintf("%X", raw[:])
	}
	_ = filepath.WalkDir(filepath.Join(common, "VST3"), func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if e.IsDir() {
			if ext == ".vst3" {
				if s := stamp(filepath.Join(p, "Contents", "x86_64-win", e.Name())); s != "" {
					b.WriteString(reaperKey(e.Name()) + "=" + s + "\r\n")
				}
				return filepath.SkipDir
			}
			return nil
		}
		if ext == ".vst3" || ext == ".dll" {
			if s := stamp(p); s != "" {
				b.WriteString(reaperKey(e.Name()) + "=" + s + "\r\n")
			}
		}
		return nil
	})
	return os.WriteFile(filepath.Join(profile, "reaper-vstplugins64.ini"), []byte(b.String()), 0o600)
}

// reaperKey is how REAPER names a plugin file in its lists.
func reaperKey(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' {
			return r
		}
		return '_'
	}, name)
}

// licence is where REAPER's evaluation count is kept between runs.
func licence() string { return filepath.Join(runsDir(), "reaper-reginfo2.ini") }

// startReaper starts REAPER with a fresh profile, and with the plugin at rel
// in fsys in its plugin folder.
func (l *Live) startReaper(ctx context.Context, fsys fs.FS, rel string) (*reaperRun, error) {
	l.mu.Lock()
	closed := l.closed
	l.mu.Unlock()
	if closed {
		return nil, errors.New("the reply has ended")
	}
	exe := reaperPath()
	if exe == "" {
		return nil, errors.New("REAPER isn't installed on this computer. The user can install it from reaper.fm")
	}
	engine, err := reaperEngine(exe)
	if err != nil {
		return nil, err
	}
	dir, err := scratchDir("run-")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*reaperRun, error) {
		removeLater(dir)
		return nil, err
	}
	plugins := filepath.Join(dir, "plugins")
	for _, sub := range []string{"plugins", "out", "sounds", "tmp", "home", filepath.Join("home", "AppData", "Roaming"), filepath.Join("home", "AppData", "Local")} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return fail(errors.New("REAPER couldn't be prepared. The computer may be out of space"))
		}
	}
	if _, err := stagePlugin(fsys, rel, plugins); err != nil {
		return fail(err)
	}
	bridge := strings.Replace(reaperBridge, "DIR", luaText(filepath.ToSlash(dir)), 1)
	files := map[string]string{"reaper.ini": reaperSettings(plugins), "bridge.lua": bridge}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return fail(errors.New("REAPER couldn't be prepared"))
		}
	}
	if err := skipShared(dir); err != nil {
		return fail(errors.New("REAPER couldn't be prepared"))
	}
	if data, err := os.ReadFile(licence()); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "reaper-reginfo2.ini"), data, 0o600)
	}
	if err := makeTreeWritable(dir); err != nil {
		return fail(errors.New("could not prepare a safe place to run REAPER"))
	}
	d := l.desktopFor()
	if d == nil {
		return fail(errors.New("REAPER can't be started out of sight on this computer"))
	}
	env := newEnv()
	home := filepath.Join(dir, "home")
	for k, v := range map[string]string{"TEMP": filepath.Join(dir, "tmp"), "TMP": filepath.Join(dir, "tmp"), "USERPROFILE": home, "HOME": home,
		"APPDATA": filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
		"CLAP_PATH": plugins, "VST3_PATH": plugins,
		// The user's REAPER may be set to ask for administrator rights;
		// the copy runs with the rights it is given.
		"__COMPAT_LAYER": "RunAsInvoker"} {
		env.set(k, v)
	}
	line := quoteArgs(engine, "-cfgfile", filepath.Join(dir, "reaper.ini"), "-newinst", "-nosplash", "-ignoreerrors", "-noactivate", "-new", filepath.Join(dir, "bridge.lua"))
	proc, err := startOnDesktop(d, dir, engine, line, env.list(), true)
	if err != nil {
		return fail(err)
	}
	r := &reaperRun{dir: dir, proc: proc, desk: d}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		r.stop()
		return nil, errors.New("the reply has ended")
	}
	l.reaper = r
	l.mu.Unlock()
	// The bridge says ready once REAPER has started and looked at the plugin.
	reply := filepath.Join(dir, "reply.txt")
	deadline := time.Now().Add(90 * time.Second)
	for {
		if data, err := os.ReadFile(reply); err == nil && strings.HasPrefix(string(data), "0\n") {
			_ = os.Remove(reply)
			break
		}
		select {
		case <-ctx.Done():
			l.stopReaper()
			return nil, ctx.Err()
		case <-proc.done:
			l.stopReaper()
			return nil, errors.New("REAPER closed while it first loaded the plugin" + crashNote(proc.exitCode()) + ". The plugin most likely crashed as it started")
		case <-time.After(50 * time.Millisecond):
		}
		if note := r.unblock(); note != "" {
			r.notes = append(r.notes, note)
		}
		if time.Now().After(deadline) {
			l.stopReaper()
			return nil, errors.New("REAPER didn't finish starting within 90 seconds, so it was stopped")
		}
	}
	// Keep REAPER's evaluation count for next time.
	if data, err := os.ReadFile(filepath.Join(dir, "reaper-reginfo2.ini")); err == nil && len(data) > 0 {
		_ = os.WriteFile(licence(), data, 0o600)
	}
	return r, nil
}

// unblock deals with a window that would stop REAPER until someone
// answers it. Only REAPER's warning that a plugin stopped responding as it
// was first loaded is answered, by giving up on that plugin; anything else
// is left alone. It looks once a second, and says what it did, for the AI.
func (r *reaperRun) unblock() string {
	if r.proc.conf == nil || r.desk == nil || time.Since(r.checked) < time.Second {
		return ""
	}
	r.checked = time.Now()
	note := ""
	for _, w := range r.desk.windows(jobPIDs(r.proc.conf.job)) {
		if !w.visible || !strings.Contains(w.title, "Plug-in Scan") {
			continue
		}
		_ = r.desk.on(func() error {
			for _, c := range children(w.hwnd) {
				if strings.Contains(strings.ToLower(textOf(c)), "terminate") {
					post(c, bmClick, 0, 0)
					note = "the plugin stopped responding when REAPER first loaded it, so REAPER gave up on it"
				}
			}
			return nil
		})
	}
	return note
}
