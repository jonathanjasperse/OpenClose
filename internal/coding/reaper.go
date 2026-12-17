package coding

// test_plugin and reaper_script. An audio plugin the AI builds is loaded in
// a private copy of REAPER that runs out of sight, confined like any app the
// AI starts. OpenClose plays test sounds (or, for an instrument, notes)
// through it, measures what comes out, checks its parameters, saved
// settings and window, and reports what it found in plain words. REAPER then
// keeps running until the reply ends, for the AI's own ReaScript checks and
// the window tools. Each run starts from a fresh profile, so REAPER never
// sees the user's own settings or plugins.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// reaperRun is REAPER running for this reply.
type reaperRun struct {
	mu   sync.Mutex // one script at a time
	dir  string     // its profile: settings, the plugin, test sounds and renders
	proc *process
	desk *desktop // where it runs
	next int      // the number of the next script
	// checked is when unblock last looked for windows waiting on an answer.
	checked time.Time
	// notes are things that happened on the way that the AI should know,
	// such as a plugin that hung while REAPER first looked at it.
	notes []string
}

func (r *reaperRun) alive() bool {
	select {
	case <-r.proc.done:
		return false
	default:
		return true
	}
}

func (r *reaperRun) stop() {
	r.proc.stop()
	removeLater(r.dir)
}

var errReaperBusy = errors.New("busy")

// ask runs Lua code in REAPER and gives what it printed. A script that
// doesn't finish in time leaves REAPER stuck, so the caller stops it.
func (r *reaperRun) ask(ctx context.Context, code string, wait time.Duration) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.alive() {
		return "", r.closed()
	}
	r.next++
	id := strconv.Itoa(r.next)
	tmp, req := filepath.Join(r.dir, "request.tmp"), filepath.Join(r.dir, "request.lua")
	if err := os.WriteFile(tmp, []byte("--@"+id+"\n"+code), 0o600); err != nil {
		return "", errors.New("could not hand the script to REAPER")
	}
	if err := os.Rename(tmp, req); err != nil {
		return "", errors.New("could not hand the script to REAPER")
	}
	reply := filepath.Join(r.dir, "reply.txt")
	deadline := time.Now().Add(wait)
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		if data, err := os.ReadFile(reply); err == nil {
			_ = os.Remove(reply)
			if head, body, _ := strings.Cut(string(data), "\n"); head == id {
				return body, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-r.proc.done:
			return "", r.closed()
		case <-tick.C:
		}
		if time.Now().After(deadline) {
			return "", errReaperBusy
		}
		if note := r.unblock(); note != "" {
			r.notes = append(r.notes, note)
		}
	}
}

// closed says REAPER has closed, and how.
func (r *reaperRun) closed() error {
	return errors.New("REAPER closed" + crashNote(r.proc.exitCode()))
}

// crashNote explains how a program ended when it didn't end normally.
func crashNote(code int) string {
	switch uint32(code) {
	case 0:
		return ""
	case 0xC0000005:
		return " because of a crash: something read or wrote memory it shouldn't (an access violation, 0xC0000005)"
	case 0xC00000FD:
		return " because of a crash: a stack overflow (0xC00000FD), often from endless recursion"
	case 0xC0000409:
		return " because it was stopped on purpose (0xC0000409), as by a failed check, abort() or an unhandled C++ exception"
	case 0x80000003:
		return " at a breakpoint or failed assertion (0x80000003), as a debug build's jassert does"
	case 0xC0000094:
		return " because of a whole-number division by zero (0xC0000094)"
	case 0xE06D7363:
		return " because of an unhandled C++ exception (0xE06D7363)"
	case 0xC000001D:
		return " because of an instruction this processor doesn't have (0xC000001D)"
	case 0xC0000135, 0xC000007B:
		return fmt.Sprintf(" because a file it needs is missing or is the wrong kind (0x%X), such as a DLL next to the plugin", uint32(code))
	}
	return fmt.Sprintf(" (exit code %d)", code)
}

// luaText quotes text for Lua as a long string, which takes it as written.
func luaText(s string) string {
	eq := ""
	for strings.Contains(s, "]"+eq+"]") {
		eq += "="
	}
	return "[" + eq + "[" + s + "]" + eq + "]"
}

// paramValues lists every parameter of the plugin on track 1 with its
// value, one a line, so an action in a window can be told by what it changed.
const paramValues = `local tr = reaper.GetTrack(0, 0)
for p = 0, reaper.TrackFX_GetNumParams(tr, 0) - 1 do
  local _, name = reaper.TrackFX_GetParamName(tr, 0, p)
  local _, value = reaper.TrackFX_GetFormattedParamValue(tr, 0, p)
  print(name .. "\t" .. value)
end`

// pluginValues reads the parameters of the plugin under test, or gives nil
// when REAPER isn't running or doesn't answer at once.
func (l *Live) pluginValues() []string {
	l.mu.Lock()
	r := l.reaper
	l.mu.Unlock()
	if r == nil {
		return nil
	}
	text, err := r.ask(context.Background(), paramValues, 3*time.Second)
	if err != nil || strings.Contains(text, "error: ") || strings.TrimSpace(text) == "" {
		return nil
	}
	return strings.Split(strings.TrimSpace(text), "\n")
}

// changedValues says which parameters differ between two readings of
// pluginValues, and nothing when either reading is missing.
func changedValues(before, after []string) string {
	if len(before) == 0 || len(before) != len(after) {
		return ""
	}
	var changes []string
	for i := range before {
		if before[i] != after[i] {
			name, was, _ := strings.Cut(before[i], "\t")
			_, now, _ := strings.Cut(after[i], "\t")
			changes = append(changes, fmt.Sprintf("%s %s → %s", name, was, now))
		}
	}
	const most = 8
	switch {
	case len(changes) == 0:
		return " None of the plugin's parameters changed."
	case len(changes) > most:
		return fmt.Sprintf(" The plugin's parameters changed: %s, and %d more.", strings.Join(changes[:most], ", "), len(changes)-most)
	}
	return " The plugin's parameters changed: " + strings.Join(changes, ", ") + "."
}

// reaperBridge is the script REAPER starts with. It runs the scripts
// OpenClose drops in its folder, one at a time, and writes back what they
// printed. print and ShowConsoleMsg are caught rather than shown.
const reaperBridge = `local dir = DIR
local req, out = dir .. "/request.lua", dir .. "/reply.txt"
local function reply(text)
  local tmp = dir .. "/reply.tmp"
  local f = io.open(tmp, "wb")
  if f then f:write(text) f:close() os.remove(out) os.rename(tmp, out) end
end
-- similar lists the REAPER functions whose names share the most with a name
-- that doesn't exist, so a guessed name can be put right.
local function similar(name)
  local words = {}
  for w in name:gsub("(%l)(%u)", "%1 %2"):gsub("_", " "):gmatch("%S+") do words[#words + 1] = w:lower() end
  local found = {}
  for k, v in pairs(reaper) do
    if type(v) == "function" then
      local low, score = k:lower(), 0
      for _, w in ipairs(words) do
        if low:find(w, 1, true) then score = score + #w end
      end
      if score > 0 then found[#found + 1] = {k, score} end
    end
  end
  table.sort(found, function(a, b) return a[2] > b[2] or a[2] == b[2] and a[1] < b[1] end)
  local names = {}
  for i = 1, math.min(5, #found) do names[i] = "reaper." .. found[i][1] end
  return table.concat(names, ", ")
end
local function serve()
  local f = io.open(req, "rb")
  if f then
    local code = f:read("a")
    f:close()
    os.remove(req)
    local id = code:match("^%-%-@(%d+)") or "0"
    local lines, size = {}, 0
    local function add(s)
      if size < 400000 then lines[#lines + 1] = s size = size + #s end
    end
    local function say(...)
      local parts = {}
      for i = 1, select("#", ...) do parts[#parts + 1] = tostring((select(i, ...))) end
      add(table.concat(parts, "\t"))
    end
    local api = setmetatable({ShowConsoleMsg = function(s) add((tostring(s):gsub("\n$", ""))) end}, {__index = reaper})
    local env = setmetatable({print = say, reaper = api}, {__index = _G})
    local fn, err = load(code, "=script", "t", env)
    if fn then
      local ok, res = xpcall(fn, function(e)
        local keep = {}
        for line in debug.traceback(tostring(e), 2):gmatch("[^\n]+") do
          if not line:find("xpcall", 1, true) and not line:find("bridge.lua", 1, true) then keep[#keep + 1] = line end
        end
        local field = tostring(e):match("call a nil value %(field '([%w_]+)'%)")
        local global = tostring(e):match("call a nil value %(global '([%w_]+)'%)")
        if field and code:find("reaper." .. field, 1, true) and not reaper[field] then
          keep[#keep + 1] = ("REAPER has no reaper.%s. The closest names it has: %s."):format(field, similar(field))
        elseif global and reaper[global] then
          keep[#keep + 1] = ("It is reaper.%s."):format(global)
        end
        return table.concat(keep, "\n")
      end)
      if not ok then add("error: " .. tostring(res))
      elseif res ~= nil then add(tostring(res)) end
    else
      add("error: " .. tostring(err))
    end
    reply(id .. "\n" .. table.concat(lines, "\n"))
  end
  reaper.defer(serve)
end
reply("0\nready")
serve()
`

// pluginTools says whether test_plugin and reaper_script are offered: the
// user turned on audio plugin testing, and REAPER can be started here.
func (s Session) pluginTools() bool {
	return s.Plugins && s.canStart() && reaperPath() != ""
}

// foundPlugin is a plugin file in a folder.
type foundPlugin struct {
	rel  string // its path inside the folder, with slashes
	when time.Time
}

// pluginKinds are the endings of plugin files and bundles REAPER loads.
func pluginFile(name string) bool {
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".vst3") || strings.HasSuffix(low, ".clap")
}

// findPlugins lists the VST3 and CLAP plugins in a folder, newest first,
// leaving out what the AI may not see and folders that only hold sources.
func findPlugins(fsys fs.FS) []foundPlugin {
	var found []foundPlugin
	count := 0
	_ = fs.WalkDir(fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			return nil
		}
		if count++; count > 300000 {
			return fs.SkipAll
		}
		if p == "." {
			return nil
		}
		name := e.Name()
		if excluded(name) || e.Type()&fs.ModeSymlink != 0 {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			switch strings.ToLower(name) {
			case "_deps", "cmakefiles", "node_modules", ".vs":
				return fs.SkipDir
			}
			if pluginFile(name) {
				found = append(found, foundPlugin{rel: p, when: newestIn(fsys, p)})
				return fs.SkipDir
			}
			return nil
		}
		if pluginFile(name) {
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
				found = append(found, foundPlugin{rel: p, when: info.ModTime()})
			}
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool { return found[i].when.After(found[j].when) })
	return found
}

// newestIn is when the newest file in a bundle was written.
func newestIn(fsys fs.FS, dir string) time.Time {
	var newest time.Time
	_ = fs.WalkDir(fsys, dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
		return nil
	})
	return newest
}

// choosePlugin picks the plugin to test: the one named, or the newest.
func choosePlugin(found []foundPlugin, named string) (foundPlugin, error) {
	named = strings.Trim(strings.TrimSpace(strings.ReplaceAll(named, "\\", "/")), "/")
	if i := strings.IndexByte(named, '/'); i > 0 {
		if _, err := strconv.Atoi(named[:i]); err == nil {
			named = named[i+1:] // a model path: 1/build/...
		}
	}
	if len(found) == 0 {
		return foundPlugin{}, errors.New("no VST3 or CLAP plugin was found")
	}
	if named == "" {
		return found[0], nil
	}
	low := strings.ToLower(named)
	for _, f := range found {
		if strings.ToLower(f.rel) == low || strings.HasSuffix(strings.ToLower(f.rel), "/"+low) {
			return f, nil
		}
	}
	for _, f := range found {
		base := strings.ToLower(path.Base(f.rel))
		if base == low || strings.TrimSuffix(strings.TrimSuffix(base, ".vst3"), ".clap") == low {
			return f, nil
		}
	}
	var names []string
	for _, f := range found {
		names = append(names, f.rel)
	}
	return foundPlugin{}, fmt.Errorf("there is no plugin %q. Found: %s", named, strings.Join(names, ", "))
}

// stagePlugin copies a plugin into REAPER's plugin folder under a name of
// its own, Name_test.vst3, renaming the program inside a VST3 bundle to
// match. REAPER keeps track of plugins by file name, so the copy can't be
// mistaken for a plugin of the same name the user has installed. It gives
// the new file name.
func stagePlugin(fsys fs.FS, rel, into string) (string, error) {
	base := path.Base(rel)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	staged := stem + "_test" + ext
	info, err := fs.Stat(fsys, rel)
	if err != nil {
		return "", errors.New("the plugin can't be read")
	}
	var total int64
	copyOne := func(from, to string) error {
		data, err := fs.ReadFile(fsys, from)
		if err != nil {
			return err
		}
		if total += int64(len(data)); total > 1<<30 {
			return errors.New("too large")
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		return os.WriteFile(to, data, 0o700)
	}
	if !info.IsDir() {
		if err := copyOne(rel, filepath.Join(into, staged)); err != nil {
			return "", errors.New("the plugin couldn't be copied for REAPER")
		}
		return staged, nil
	}
	err = fs.WalkDir(fsys, rel, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		inner := strings.TrimPrefix(strings.TrimPrefix(p, rel), "/")
		if e.IsDir() || inner == "" {
			return nil
		}
		if strings.EqualFold(path.Base(inner), base) {
			inner = path.Join(path.Dir(inner), staged) // the program itself
		}
		return copyOne(p, filepath.Join(into, staged, filepath.FromSlash(inner)))
	})
	if err != nil {
		return "", errors.New("the plugin couldn't be copied for REAPER")
	}
	return staged, nil
}

// testRates are the sample rates a plugin is tried at besides 44100 Hz.
var testRates = []int{48000, 96000}

// render is one sound REAPER plays through the plugin and saves.
type render struct {
	label  string // also its file name
	kind   string // a test signal's name, "file", "notes", "off" or "bypass"
	in     sound  // what goes in; empty for notes
	file   string // the input's file, for REAPER
	rate   int
	took   float64 // seconds REAPER took to render it
	out    sound
	failed string
}

// pluginInfo is what REAPER says about the loaded plugin.
type pluginInfo struct {
	name       string // as REAPER names it, e.g. VST3: Comp (Maker)
	instrument bool
	ins, outs  int
	latency    int
	params     []param2
	bypass     int // its own bypass parameter, or -1
	set        []string
}

type param2 struct {
	index int
	name  string
	value float64
	shown string
}

// loadScript finds the plugin among those REAPER scanned, puts it on a
// new track and lists what it has. settings are name=value pairs to set.
func loadScript(staged string, settings [][2]string) string {
	var pairs strings.Builder
	for _, s := range settings {
		fmt.Fprintf(&pairs, "{%s, %s},", luaText(s[0]), luaText(s[1]))
	}
	return `local want = ` + luaText(strings.ToLower(staged)) + `
local settings = {` + pairs.String() + `}
local function clean(s) return (tostring(s or ""):gsub("[\t\r\n]", " ")) end
local found, count = nil, 0
for i = 0, 100000 do
  local ok, name, ident = reaper.EnumInstalledFX(i)
  if not ok then break end
  if ident:lower():find(want, 1, true) then
    count = count + 1
    found = found or name
  end
end
if not found then print("missing") return end
print("fx\t" .. clean(found) .. "\t" .. count)
reaper.InsertTrackAtIndex(0, true)
local tr = reaper.GetTrack(0, 0)
local fx = reaper.TrackFX_AddByName(tr, found, false, -1)
if fx < 0 then print("noload") return end
local _, ins, outs = reaper.TrackFX_GetIOSize(tr, fx)
print("io\t" .. ins .. "\t" .. outs)
local reapers = {}
if reaper.TrackFX_GetParamFromIdent then
  for _, id in ipairs({":bypass", ":wet", ":delta"}) do
    local p = reaper.TrackFX_GetParamFromIdent(tr, fx, id)
    if p and p >= 0 then reapers[p] = true end
  end
end
local function own(p)
  if reapers[p] then return false end
  if reaper.TrackFX_GetParamIdent then
    local ok, id = reaper.TrackFX_GetParamIdent(tr, fx, p)
    if ok and id:sub(1, 1) == ":" then return false end
  end
  local _, name = reaper.TrackFX_GetParamName(tr, fx, p)
  return not name:match("^MIDI CC %d+|%d+$")
end
local n = reaper.TrackFX_GetNumParams(tr, fx)
local listed = {}
for p = 0, n - 1 do
  if own(p) then listed[#listed + 1] = p end
end
local function find(name)
  local low = name:lower()
  for pass = 1, 3 do
    for _, p in ipairs(listed) do
      local _, pn = reaper.TrackFX_GetParamName(tr, fx, p)
      pn = pn:lower()
      if (pass == 1 and pn == low) or (pass == 2 and pn:sub(1, #low) == low) or (pass == 3 and pn:find(low, 1, true)) then return p end
    end
  end
end
local function number(s)
  s = tostring(s or ""):lower()
  if s:find("inf") then return s:find("-") and -math.huge or math.huge end
  local v, rest = s:match("([-+]?%d*%.?%d+)%s*(%a*)")
  v = tonumber(v)
  if v and rest:sub(1, 1) == "k" then v = v * 1000 end
  return v
end
local function shown(p)
  local _, s = reaper.TrackFX_GetFormattedParamValue(tr, fx, p)
  return clean(s)
end
local function try(p, v)
  reaper.TrackFX_SetParamNormalized(tr, fx, p, v)
  return shown(p)
end
for _, s in ipairs(settings) do
  local p = find(s[1])
  if not p then
    print("notset\t" .. clean(s[1]) .. "\tthere is no parameter by that name")
  else
    local _, pn = reaper.TrackFX_GetParamName(tr, fx, p)
    local was = reaper.TrackFX_GetParamNormalized(tr, fx, p)
    local goal, done = number(s[2]), false
    local lo, hi = number(try(p, 0)), number(try(p, 1))
    if goal and lo and hi and lo ~= hi then
      local a, b = 0, 1
      for i = 1, 40 do
        local mid = (a + b) / 2
        local v = number(try(p, mid))
        if not v then break end
        if (v < goal) == (hi > lo) then a = mid else b = mid end
      end
      try(p, (a + b) / 2)
      done = true
    end
    if not done then
      local low = s[2]:lower():gsub("^%s+", ""):gsub("%s+$", "")
      for i = 0, 200 do
        local t = try(p, i / 200):lower()
        if t == low or t:gsub("%s", "") == low:gsub("%s", "") then done = true break end
      end
    end
    if not done and goal and goal >= 0 and goal <= 1 then try(p, goal) done = true end
    if done then
      print("set\t" .. clean(pn) .. "\t" .. shown(p))
    else
      reaper.TrackFX_SetParamNormalized(tr, fx, p, was)
      print("notset\t" .. clean(pn) .. "\tit has no value " .. clean(s[2]) .. " (it shows values like " .. try(p, 0) .. " to " .. try(p, 1) .. ")")
      reaper.TrackFX_SetParamNormalized(tr, fx, p, was)
    end
  end
end
local _, pdc = reaper.TrackFX_GetNamedConfigParm(tr, fx, "pdc")
print("latency\t" .. (tonumber(pdc) or 0))
for _, p in ipairs(listed) do
  local _, pn = reaper.TrackFX_GetParamName(tr, fx, p)
  print(("param\t%d\t%s\t%.6f\t%s"):format(p, clean(pn), reaper.TrackFX_GetParamNormalized(tr, fx, p), shown(p)))
end
`
}

// parseInfo reads what loadScript printed.
func parseInfo(text string) (pluginInfo, string) {
	info := pluginInfo{bypass: -1}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "missing":
			return info, "missing"
		case "noload":
			return info, "noload"
		case "fx":
			if len(f) > 1 {
				info.name = f[1]
				kind, _, _ := strings.Cut(f[1], ":")
				info.instrument = strings.HasSuffix(kind, "i")
			}
		case "io":
			if len(f) > 2 {
				info.ins, _ = strconv.Atoi(f[1])
				info.outs, _ = strconv.Atoi(f[2])
			}
		case "latency":
			if len(f) > 1 {
				info.latency, _ = strconv.Atoi(f[1])
			}
		case "param":
			if len(f) > 4 {
				p := param2{name: f[2], shown: f[4]}
				p.index, _ = strconv.Atoi(f[1])
				p.value, _ = strconv.ParseFloat(f[3], 64)
				info.params = append(info.params, p)
				if strings.EqualFold(strings.TrimSpace(p.name), "bypass") {
					info.bypass = p.index
				}
			}
		case "set":
			if len(f) > 2 {
				info.set = append(info.set, fmt.Sprintf("Set %s to %s.", f[1], f[2]))
			}
		case "notset":
			if len(f) > 2 {
				info.set = append(info.set, fmt.Sprintf("Couldn't set %s: %s.", f[1], f[2]))
			}
		default:
			if strings.HasPrefix(line, "error:") {
				return info, line
			}
		}
	}
	if info.name == "" {
		return info, "missing"
	}
	return info, ""
}

// notes is the instrument test: C4 for a second, then A4 from 1.5 s to
// 2.5 s, then nothing, to hear how it ends.
var testNotes = []struct {
	pitch      int
	start, end float64
}{{60, 0, 1}, {69, 1.5, 2.5}}

const notesLength = 3.5

// rendersScript plays each sound through the plugin on track 1 and saves
// what comes out, as 32-bit WAV files in out.
func rendersScript(out string, renders []*render, bypass int, bypassWas float64) string {
	var list strings.Builder
	for _, r := range renders {
		fmt.Fprintf(&list, "{label=%s, file=%s, rate=%d, kind=%q},\n", luaText(r.label), luaText(r.file), r.rate, r.kind)
	}
	var notes strings.Builder
	for _, n := range testNotes {
		fmt.Fprintf(&notes, "{%d, %g, %g},", n.pitch, n.start, n.end)
	}
	return `local out = ` + luaText(out) + `
local sounds = {` + list.String() + `}
local notes = {` + notes.String() + `}
local tr = reaper.GetTrack(0, 0)
reaper.GetSetProjectInfo(0, "RENDER_SETTINGS", 0, true)
reaper.GetSetProjectInfo(0, "RENDER_BOUNDSFLAG", 1, true)
reaper.GetSetProjectInfo(0, "RENDER_CHANNELS", 2, true)
reaper.GetSetProjectInfo(0, "RENDER_DITHER", 0, true)
reaper.GetSetProjectInfo(0, "RENDER_TAILFLAG", 2, true)
reaper.GetSetProjectInfo(0, "RENDER_TAILMS", 1000, true)
reaper.GetSetProjectInfo_String(0, "RENDER_FILE", out, true)
reaper.GetSetProjectInfo_String(0, "RENDER_FORMAT", "ZXZhdyAAAQ==", true)
local function clear()
  for i = reaper.CountTrackMediaItems(tr) - 1, 0, -1 do
    reaper.DeleteTrackMediaItem(tr, reaper.GetTrackMediaItem(tr, i))
  end
end
for _, s in ipairs(sounds) do
  clear()
  reaper.SetOnlyTrackSelected(tr)
  reaper.SetEditCurPos(0, false, false)
  if s.kind == "notes" or s.kind == "quiet" then
    local item = reaper.CreateNewMIDIItemInProj(tr, 0, s.kind == "notes" and ` + strconv.FormatFloat(notesLength, 'g', -1, 64) + ` or 1, false)
    local take = reaper.GetActiveTake(item)
    if s.kind == "notes" then
      for _, n in ipairs(notes) do
        local a = reaper.MIDI_GetPPQPosFromProjTime(take, n[2])
        local b = reaper.MIDI_GetPPQPosFromProjTime(take, n[3])
        reaper.MIDI_InsertNote(take, false, false, a, b, 0, n[1], 100, true)
      end
      reaper.MIDI_Sort(take)
    end
  else
    reaper.InsertMedia(s.file, 0)
  end
  if s.kind == "off" then reaper.TrackFX_SetEnabled(tr, 0, false) end
  if s.kind == "bypass" then reaper.TrackFX_SetParamNormalized(tr, 0, ` + strconv.Itoa(bypass) + `, 1) end
  reaper.GetSetProjectInfo(0, "RENDER_SRATE", s.rate, true)
  reaper.GetSetProjectInfo_String(0, "RENDER_PATTERN", s.label, true)
  os.remove(out .. "/" .. s.label .. ".wav")
  local t0 = reaper.time_precise()
  reaper.Main_OnCommand(42230, 0)
  print(("render\t%s\t%.5f"):format(s.label, reaper.time_precise() - t0))
  if s.kind == "off" then reaper.TrackFX_SetEnabled(tr, 0, true) end
  if s.kind == "bypass" then reaper.TrackFX_SetParamNormalized(tr, 0, ` + strconv.Itoa(bypass) + `, ` + strconv.FormatFloat(bypassWas, 'g', -1, 64) + `) end
end
clear()
reaper.GetSetMediaTrackInfo_String(tr, "P_NAME", "", true)
`
}

// stateScript checks the plugin's settings survive being saved and loaded,
// as when a project is closed and opened again: it moves every parameter,
// copies the track into a new one and compares the copy's parameters.
func stateScript(params []param2) string {
	var list strings.Builder
	for _, p := range params {
		if !strings.EqualFold(strings.TrimSpace(p.name), "bypass") {
			fmt.Fprintf(&list, "%d,", p.index)
		}
	}
	return `local list = {` + list.String() + `}
-- A second copy of the plugin on a new track takes the test, so the one on
-- track 1 keeps its settings: REAPER putting a track back as it was doesn't
-- always reach a plugin's own copy of its values straight away.
reaper.InsertTrackAtIndex(1, true)
local tr = reaper.GetTrack(0, 1)
reaper.TrackFX_CopyToTrack(reaper.GetTrack(0, 0), 0, tr, 0, false)
if reaper.TrackFX_GetCount(tr) < 1 then
  print("statelost")
  reaper.DeleteTrack(tr)
  return
end
local was, moved = {}, {}
for i, p in ipairs(list) do
  was[p] = reaper.TrackFX_GetParamNormalized(tr, 0, p)
  reaper.TrackFX_SetParamNormalized(tr, 0, p, (0.31 + 0.137 * i) % 1)
end
local want = {}
for _, p in ipairs(list) do
  want[p] = reaper.TrackFX_GetParamNormalized(tr, 0, p)
  moved[p] = math.abs(want[p] - was[p]) > 1e-6
end
local _, saved = reaper.GetTrackStateChunk(tr, "", false)
reaper.InsertTrackAtIndex(2, true)
local copy = reaper.GetTrack(0, 2)
reaper.SetTrackStateChunk(copy, saved, false)
local same, diff = 0, 0
if reaper.TrackFX_GetCount(copy) < 1 then
  print("statelost")
else
  for _, p in ipairs(list) do
    if moved[p] then
      local got = reaper.TrackFX_GetParamNormalized(copy, 0, p)
      local _, a = reaper.TrackFX_GetFormattedParamValue(tr, 0, p)
      local _, b = reaper.TrackFX_GetFormattedParamValue(copy, 0, p)
      if math.abs(got - want[p]) > 0.002 and a ~= b then
        local _, pn = reaper.TrackFX_GetParamName(tr, 0, p)
        print(("statediff\t%s\t%s\t%s"):format(pn, a, b))
        diff = diff + 1
      else
        same = same + 1
      end
    end
  end
end
print(("state\t%d\t%d"):format(same, diff))
reaper.DeleteTrack(copy)
reaper.DeleteTrack(tr)
`
}

// testSounds turns what the AI asked to play into renders. Names are test
// signals; anything else is a WAV file in the project.
func (s Session) testSounds(dir string, asked []string, profile string, info pluginInfo) ([]*render, error) {
	var renders []*render
	add := func(kind, label string, in sound, rate int) error {
		r := &render{label: label, kind: kind, in: in, rate: rate}
		if kind != "notes" && kind != "quiet" {
			r.file = filepath.Join(profile, "sounds", label+".wav")
			if err := os.MkdirAll(filepath.Dir(r.file), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(r.file, writeWAV(in), 0o600); err != nil {
				return errors.New("could not prepare the test sounds")
			}
		}
		renders = append(renders, r)
		return nil
	}
	if info.instrument || info.ins == 0 {
		for _, rate := range []int{44100, 96000} {
			if err := add("notes", fmt.Sprintf("notes-%d", rate), sound{rate: rate}, rate); err != nil {
				return nil, err
			}
		}
		return renders, add("quiet", "silence-44100", sound{rate: 44100}, 44100)
	}
	if len(asked) == 0 {
		asked = testSignals
	}
	seen := map[string]bool{}
	files := 0
	for _, name := range asked {
		name = strings.TrimSpace(name)
		low := strings.ToLower(name)
		if seen[low] || name == "" {
			continue
		}
		seen[low] = true
		if sig, ok := makeSignal(low, 44100); ok {
			if err := add(low, low+"-44100", sig, 44100); err != nil {
				return nil, err
			}
			continue
		}
		if !strings.Contains(name, "/") && !strings.HasSuffix(low, ".wav") {
			return nil, fmt.Errorf("there is no test sound %q. Use %s, or a WAV file in the project such as 1/tests/voice.wav", name, strings.Join(testSignals, ", "))
		}
		if files++; files > 3 {
			return nil, errors.New("give at most 3 sound files at a time")
		}
		in, err := s.projectSound(name)
		if err != nil {
			return nil, err
		}
		if err := add("file", fmt.Sprintf("file%d-%d", files, in.rate), in, in.rate); err != nil {
			return nil, err
		}
		renders[len(renders)-1].label = path.Base(strings.ReplaceAll(name, "\\", "/"))
		renders[len(renders)-1].kind = "file"
	}
	// The same sound with the plugin switched off in REAPER should come out
	// unchanged, which shows the test itself is sound.
	sine, _ := makeSignal("sine", 44100)
	if err := add("off", "off-44100", sine, 44100); err != nil {
		return nil, err
	}
	if info.bypass >= 0 {
		if err := add("bypass", "bypass-44100", sine, 44100); err != nil {
			return nil, err
		}
	}
	for _, rate := range testRates {
		for _, name := range []string{"sine", "impulse"} {
			if !seen[name] {
				continue
			}
			sig, _ := makeSignal(name, rate)
			if err := add(name, fmt.Sprintf("%s-%d", name, rate), sig, rate); err != nil {
				return nil, err
			}
		}
	}
	return renders, nil
}

// projectSound reads a WAV file from a project, such as 1/tests/voice.wav.
func (s Session) projectSound(name string) (sound, error) {
	dir, rel, _, err := s.resolve(cleanPath(name))
	if err != nil {
		return sound{}, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return sound{}, missing
	}
	defer root.Close()
	info, err := root.Stat(filepath.FromSlash(rel))
	if err != nil || !info.Mode().IsRegular() {
		return sound{}, fmt.Errorf("there is no sound file at %s", name)
	}
	if info.Size() > 64<<20 {
		return sound{}, fmt.Errorf("%s is too long to test with: use a sound under 64 MB", name)
	}
	data, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		return sound{}, fmt.Errorf("%s couldn't be read", name)
	}
	snd, err := readWAV(data)
	if err != nil {
		return sound{}, fmt.Errorf("%s: %v", name, err)
	}
	if snd.seconds() > 60 {
		snd.ch = trimFrames(snd.ch, 60*snd.rate)
	}
	return snd, nil
}

func trimFrames(ch [][]float64, n int) [][]float64 {
	out := make([][]float64, len(ch))
	for i, c := range ch {
		out[i] = c[:min(len(c), n)]
	}
	return out
}

// testPlugin builds a plugin if asked, loads it in REAPER, tests it and
// reports what it found.
func (s Session) testPlugin(ctx context.Context, dir, sub string, index int, a arguments) (string, error) {
	if !s.pluginTools() {
		return "", errors.New("audio plugins can't be tested in this chat")
	}
	where := s.projectName(index)
	if sub != "." {
		where += "/" + sub
	}
	detail := "Load the newest plugin built in " + where + " in REAPER, out of sight, and play test sounds through it."
	if a.Command != "" {
		detail = "Build it in a copy of " + where + " on this computer:\n" + a.Command + "\nThen load it in REAPER, out of sight, and play test sounds through it."
		if s.Packages {
			detail += "\nThe build can download packages and tools from package sites."
		}
	}
	if !s.allowed(ctx, "Test this plugin in REAPER?", detail, nil) {
		return "", errors.New("declined. Don't test it again unless the user asks")
	}
	var report strings.Builder
	var fsys fs.FS
	var plugin foundPlugin
	var err error
	project := s.Folders[index-1]
	if a.Command != "" {
		b, err := s.Live.copyFor(project, dir, s.Packages)
		if err != nil {
			return "", err
		}
		work := filepath.Join(b.work, filepath.FromSlash(sub))
		if info, err := os.Stat(work); err != nil || !info.IsDir() {
			return "", errors.New("that folder isn't in the project. Give the project number, e.g. 1, or a folder in it, e.g. 1/plugin")
		}
		started := time.Now()
		limit := time.Duration(a.Minutes) * time.Minute
		if limit <= 0 {
			limit = 10 * time.Minute
		}
		text, ok, err := runIn(ctx, b, work, a.Command, s.budget()/2, min(max(limit, commandLimit), longestCommand))
		if err != nil {
			return "", err
		}
		if !ok {
			return "The build didn't succeed, so the plugin wasn't tested.\n" + text, nil
		}
		root, err := os.OpenRoot(b.work)
		if err != nil {
			return "", errCopy
		}
		defer root.Close()
		fsys = root.FS()
		found := findPlugins(fsys)
		if plugin, err = choosePlugin(found, a.Plugin); err != nil {
			return "The build succeeded, but " + err.Error() + " in what it made. Check where the build puts the VST3 or CLAP plugin.\nBuild output:\n" + text, nil
		}
		fmt.Fprintf(&report, "Built in %s.", seconds(time.Since(started)))
		if plugin.when.Before(started) {
			report.WriteString(" The build didn't make a new plugin, so this tests the one that was there already.")
		}
		report.WriteString("\n")
	} else {
		// What a command built earlier in this reply first, then the project.
		places := []string{dir}
		if b := s.Live.madeCopy(project); b != nil {
			places = []string{b.work, dir}
		}
		for _, place := range places {
			root, err := os.OpenRoot(place)
			if err != nil {
				return "", missing
			}
			defer root.Close()
			fsys = root.FS()
			if plugin, err = choosePlugin(findPlugins(fsys), a.Plugin); err == nil {
				break
			} else if place == dir {
				return "", fmt.Errorf("%v in the project. Give the build command as build to build it first", err)
			}
		}
	}
	modelRel := modelPath(index, plugin.rel)
	fmt.Fprintf(&report, "Testing %s.\n", modelRel)
	r, info, err := s.Live.startPlugin(ctx, fsys, plugin.rel, a.Settings)
	if err != nil {
		return report.String() + err.Error(), nil
	}
	s.Live.mu.Lock()
	s.Live.pluginFile = modelRel
	s.Live.mu.Unlock()
	report.WriteString(describePlugin(info))
	for _, line := range info.set {
		report.WriteString(line + "\n")
	}
	renders, err := s.testSounds(dir, a.Sounds, r.dir, info)
	if err != nil {
		return report.String() + "Couldn't test its sound: " + err.Error(), nil
	}
	var problems []string
	if len(renders) > 0 {
		text, err := r.ask(ctx, rendersScript(filepath.Join(r.dir, "out"), renders, info.bypass, bypassValue(info)), 3*time.Minute)
		switch {
		case errors.Is(err, errReaperBusy):
			s.Live.stopReaper()
			return report.String() + "REAPER didn't finish playing the test sounds within 3 minutes, so it was stopped: the plugin may be stuck in a loop.", nil
		case err != nil:
			return report.String() + "While playing the test sounds: " + err.Error() + ". The plugin most likely crashed while processing sound.", nil
		}
		took := map[string]float64{}
		for _, line := range strings.Split(text, "\n") {
			if f := strings.Split(line, "\t"); len(f) == 3 && f[0] == "render" {
				took[f[1]], _ = strconv.ParseFloat(f[2], 64)
			} else if strings.HasPrefix(line, "error:") {
				return report.String() + "The test script failed: " + line, nil
			}
		}
		for _, rd := range renders {
			rd.took = took[rd.label]
			data, err := os.ReadFile(filepath.Join(r.dir, "out", rd.label+".wav"))
			if err != nil {
				rd.failed = "REAPER saved nothing"
				continue
			}
			if rd.out, err = readWAV(data); err != nil {
				rd.failed = err.Error()
			}
		}
		lines, found := soundReport(info, renders)
		report.WriteString(lines)
		problems = append(problems, found...)
	}
	if len(info.params) > 0 {
		text, err := r.ask(ctx, stateScript(info.params), time.Minute)
		switch {
		case errors.Is(err, errReaperBusy):
			s.Live.stopReaper()
			return report.String() + "Saving and loading its settings didn't finish within a minute, so REAPER was stopped.", nil
		case err != nil:
			return report.String() + "While saving and loading its settings: " + err.Error() + ". The plugin most likely crashed while saving or loading its settings.", nil
		}
		line, found := stateReport(text)
		report.WriteString(line)
		problems = append(problems, found...)
	}
	line, found, err := s.Live.editorCheck(ctx, r, info.name, s.Vision)
	report.WriteString(line)
	problems = append(problems, found...)
	if err != nil {
		return report.String(), nil
	}
	for _, n := range r.notes {
		problems = append(problems, n)
	}
	if len(problems) == 0 {
		report.WriteString("No problems found.\n")
	} else {
		report.WriteString("Problems:\n")
		for _, p := range problems {
			report.WriteString("- " + p + "\n")
		}
	}
	report.WriteString("REAPER keeps running with the plugin as effect 0 on track 1 until your reply ends: check more with reaper_script, or try its window with look_at_window, click_window and type_window.")
	return report.String(), nil
}

func bypassValue(info pluginInfo) float64 {
	for _, p := range info.params {
		if p.index == info.bypass {
			return p.value
		}
	}
	return 0
}

// describePlugin is the first lines of the report: what the plugin is.
func describePlugin(info pluginInfo) string {
	var b strings.Builder
	kind := "effect"
	if info.instrument {
		kind = "instrument"
	}
	fmt.Fprintf(&b, "REAPER loaded it as %s, an %s with %s in and %s out", info.name, kind, channels(info.ins), channels(info.outs))
	if info.latency > 0 {
		fmt.Fprintf(&b, ", reporting a delay of %d samples (%.1f ms at 44100 Hz)", info.latency, 1000*float64(info.latency)/44100)
	}
	b.WriteString(".\n")
	if len(info.params) == 0 {
		b.WriteString("It has no parameters.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Parameters (%d):", len(info.params))
	for i, p := range info.params {
		if i == 40 {
			fmt.Fprintf(&b, " and %d more", len(info.params)-i)
			break
		}
		sep := ","
		if i == 0 {
			sep = ""
		}
		shown := p.shown
		if shown == "" {
			shown = strconv.FormatFloat(p.value, 'f', 2, 64)
		}
		fmt.Fprintf(&b, "%s %s = %s", sep, p.name, shown)
	}
	b.WriteString("\n")
	return b.String()
}

func channels(n int) string {
	switch n {
	case 0:
		return "no channels"
	case 1:
		return "mono (1 channel)"
	case 2:
		return "stereo (2 channels)"
	}
	return strconv.Itoa(n) + " channels"
}

// soundReport describes what each test sound showed, and gives the problems.
func soundReport(info pluginInfo, renders []*render) (string, []string) {
	var b strings.Builder
	var problems []string
	byLabel := map[string]*render{}
	for _, r := range renders {
		byLabel[r.label] = r
	}
	var audio, took float64
	b.WriteString("At 44100 Hz:\n")
	for _, r := range renders {
		if r.rate != 44100 && r.kind != "file" && r.kind != "notes" {
			continue
		}
		if r.failed != "" {
			fmt.Fprintf(&b, "- %s: %s.\n", r.label, r.failed)
			continue
		}
		if r.kind != "off" && r.kind != "bypass" && r.took > 0 {
			audio += r.out.seconds()
			took += r.took
		}
		switch r.kind {
		case "off":
			if d := difference(r.in.mono(), r.out.mono(), 0); !math.IsNaN(d) && d > -80 {
				fmt.Fprintf(&b, "- With the plugin switched off, REAPER itself changed the sound by %.0f dB, so the numbers below include that.\n", d)
			}
		case "bypass":
			lag := delayOf(r.in.mono(), r.out.mono(), r.rate/2)
			d := difference(r.in.mono(), r.out.mono(), lag)
			if d < -60 {
				b.WriteString("- With its Bypass parameter on, the sound passes unchanged.\n")
			} else {
				fmt.Fprintf(&b, "- With its Bypass parameter on, the sound still changes (it differs from the input by %.0f dB).\n", d)
				problems = append(problems, "its Bypass parameter doesn't pass the sound through unchanged")
			}
		case "notes":
			if r.rate != 44100 {
				continue
			}
			line, found := notesReport(r.out)
			b.WriteString("- notes: " + line + "\n")
			problems = append(problems, found...)
		case "quiet":
			if l := measure(r.out); l.peak > 1e-5 {
				fmt.Fprintf(&b, "- with no notes it still makes sound (loudest %s)\n", showDB(l.peak))
				problems = append(problems, "it makes sound when no notes are played")
			} else {
				b.WriteString("- with no notes it stays silent\n")
			}
		default:
			kind := r.kind
			if kind == "file" {
				kind = "noise" // compared by frequency, like noise
			}
			rep := compareSound(kind, r.in, r.out, 0, false)
			line := rep.line
			if r.kind == "file" {
				line = r.label + strings.TrimPrefix(line, "noise")
			}
			b.WriteString("- " + line + "\n")
			problems = append(problems, rep.problems...)
			if rep.lag != 0 && rep.diff < -20 && (r.kind == "noise" || r.kind == "drums" || r.kind == "sine") {
				problems = append(problems, fmt.Sprintf("its sound comes out %d samples (%.1f ms) late even after REAPER allowed for the delay it reports (%d samples), so it should report %d samples more", rep.lag, 1000*float64(rep.lag)/float64(r.rate), info.latency, rep.lag))
			}
		}
	}
	// Other sample rates, compared with 44100 Hz.
	for _, rate := range testRates {
		var parts []string
		if r, base := byLabel[fmt.Sprintf("sine-%d", rate)], byLabel["sine-44100"]; r != nil && base != nil && r.failed == "" && base.failed == "" {
			g, g0 := dB(measure(r.out).rms), dB(measure(base.out).rms)
			if math.Abs(g-g0) > 0.5 {
				parts = append(parts, fmt.Sprintf("the sine comes out %s louder than at 44100 Hz", showGain(g-g0)))
				problems = append(problems, fmt.Sprintf("it sounds different at %d Hz: the sine comes out %s louder than at 44100 Hz", rate, showGain(g-g0)))
			}
			t, ok := distortion(r.out.mono(), rate, sineHz)
			t0, ok0 := distortion(base.out.mono(), 44100, sineHz)
			if ok && ok0 && math.Abs(dB(t)-dB(t0)) > 6 && math.Max(t, t0) > 0.001 {
				parts = append(parts, fmt.Sprintf("distortion %s (%s at 44100 Hz)", showPercent(t), showPercent(t0)))
			}
		}
		if r, base := byLabel[fmt.Sprintf("impulse-%d", rate)], byLabel["impulse-44100"]; r != nil && base != nil && r.failed == "" && base.failed == "" {
			ms := func(rd *render) float64 {
				return 1000 * float64(peakAt(rd.out.mono())-peakAt(rd.in.mono())) / float64(rd.rate)
			}
			if d, d0 := ms(r), ms(base); math.Abs(d-d0) > 0.2 {
				parts = append(parts, fmt.Sprintf("the click comes out %.1f ms after it goes in (%.1f ms at 44100 Hz)", d, d0))
			}
		}
		if r, base := byLabel[fmt.Sprintf("notes-%d", rate)], byLabel["notes-44100"]; r != nil && base != nil && r.failed == "" && base.failed == "" {
			p, p0 := pitchOf(segment(r.out.mono(), r.rate, 0.15, 0.95), r.rate), pitchOf(segment(base.out.mono(), base.rate, 0.15, 0.95), base.rate)
			if p > 0 && p0 > 0 && math.Abs(12*math.Log2(p/p0)) > 0.25 {
				parts = append(parts, fmt.Sprintf("C4 plays at %.1f Hz (%.1f Hz at 44100 Hz)", p, p0))
				problems = append(problems, fmt.Sprintf("it plays at the wrong pitch at %d Hz, so it doesn't allow for the sample rate", rate))
			} else if p > 0 {
				parts = append(parts, "it plays the same notes")
			}
		}
		if len(parts) == 0 {
			if byLabel[fmt.Sprintf("sine-%d", rate)] != nil || byLabel[fmt.Sprintf("notes-%d", rate)] != nil {
				fmt.Fprintf(&b, "At %d Hz: the same as at 44100 Hz.\n", rate)
			}
			continue
		}
		fmt.Fprintf(&b, "At %d Hz: %s.\n", rate, strings.Join(parts, ", "))
	}
	if took > 0 && audio > 0 {
		speed := audio / took
		fmt.Fprintf(&b, "Speed: it processed %.1f s of sound in %.2f s, about %.0f× faster than real time.\n", audio, took, speed)
		if speed < 3 {
			problems = append(problems, "it is slow: it may not keep up when played live with other plugins")
		}
	}
	return b.String(), problems
}

// segment is part of a sound, from a to b seconds.
func segment(x []float64, rate int, a, b float64) []float64 {
	i, j := int(a*float64(rate)), int(b*float64(rate))
	i, j = min(max(i, 0), len(x)), min(max(j, 0), len(x))
	return x[i:j]
}

// notesReport describes what an instrument played for testNotes.
func notesReport(out sound) (string, []string) {
	var problems []string
	m := out.mono()
	l := measure(out)
	if l.peak < 1e-5 {
		return "no sound came out", []string{"it makes no sound when notes are played"}
	}
	var parts []string
	for _, n := range testNotes {
		want := 440 * math.Pow(2, float64(n.pitch-69)/12)
		got := pitchOf(segment(m, out.rate, n.start+0.15, n.end-0.05), out.rate)
		name := noteName(want)
		if got <= 0 {
			parts = append(parts, name+" has no clear pitch")
			continue
		}
		cents := 1200 * math.Log2(got/want)
		parts = append(parts, fmt.Sprintf("%s came out at %.1f Hz (%s)", name, got, noteName(got)))
		if math.Abs(cents) > 30 && math.Abs(math.Mod(math.Abs(cents)+600, 1200)-600) > 30 {
			problems = append(problems, fmt.Sprintf("%s plays at %.1f Hz, which is %s, not %s", name, got, noteName(got), name))
		}
	}
	parts = append(parts, fmt.Sprintf("loudest %s", showDB(l.peak)))
	last := testNotes[len(testNotes)-1].end
	tail := rms(segment(m, out.rate, last+1.0, notesLength))
	switch {
	case tail > rms(m)*0.1:
		parts = append(parts, "still sounding a second after the last note ended")
		problems = append(problems, "a note keeps sounding after it ends (a stuck note, or a very long release)")
	case tail > 1e-5:
		parts = append(parts, "fading out after the last note")
	default:
		parts = append(parts, "silent soon after the last note")
	}
	if l.bad > 0 {
		problems = append(problems, fmt.Sprintf("it puts out %d broken samples (not a number, or infinite)", l.bad))
	}
	if l.over > 0 {
		problems = append(problems, fmt.Sprintf("it goes over full scale, up to %s, which clips when saved", showDB(l.peak)))
	}
	return strings.Join(parts, ", "), problems
}

// stateReport reads what stateScript printed.
func stateReport(text string) (string, []string) {
	var diffs []string
	same, diff := 0, 0
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, "\t")
		switch {
		case f[0] == "statelost":
			return "Saved settings: after copying the track, the plugin was missing from the copy.\n", []string{"REAPER couldn't load the plugin back from its saved settings"}
		case f[0] == "statediff" && len(f) > 3:
			diffs = append(diffs, fmt.Sprintf("%s (was %s, came back as %s)", f[1], f[2], f[3]))
		case f[0] == "state" && len(f) > 2:
			same, _ = strconv.Atoi(f[1])
			diff, _ = strconv.Atoi(f[2])
		case strings.HasPrefix(line, "error:"):
			return "Saved settings couldn't be checked: " + line + "\n", nil
		}
	}
	if diff == 0 {
		if same == 0 {
			return "", nil
		}
		return fmt.Sprintf("Saved settings: all %d parameters come back as they were when a project is saved and opened again.\n", same), nil
	}
	if len(diffs) > 8 {
		diffs = append(diffs[:8], fmt.Sprintf("and %d more", len(diffs)-8))
	}
	return fmt.Sprintf("Saved settings: %d of %d parameters came back different when the project was saved and opened again: %s.\n", diff, same+diff, strings.Join(diffs, ", ")),
		[]string{"it doesn't save and restore all its settings, so a saved project won't sound the same when opened again"}
}

// reaperScript runs the AI's own ReaScript in REAPER.
func (s Session) reaperScript(ctx context.Context, a arguments) (string, error) {
	if !s.pluginTools() {
		return "", errors.New("REAPER can't be used in this chat")
	}
	code := a.Code
	if strings.TrimSpace(code) == "" {
		return "", errors.New("give code: the Lua script to run, e.g. print(reaper.CountTracks(0))")
	}
	// Scripts run in the REAPER test_plugin started, which has the plugin. A
	// REAPER without it would only send the AI looking for ways to load it.
	s.Live.mu.Lock()
	r := s.Live.reaper
	s.Live.mu.Unlock()
	switch {
	case r == nil:
		return "", errors.New("REAPER isn't running, as it closes when each reply ends. Call test_plugin first: it starts REAPER with the plugin on track 1 and its window open")
	case !r.alive():
		s.Live.stopReaper()
		return "", errors.New("REAPER has stopped, perhaps because the plugin crashed it. test_plugin starts it again with the plugin")
	}
	if !s.allowed(ctx, "Run this script in REAPER?", "In REAPER, out of sight:\n"+Clip(code, 2000), nil) {
		return "", errors.New("declined. Don't run it again unless the user asks")
	}
	text, err := r.ask(ctx, code, time.Minute)
	switch {
	case errors.Is(err, errReaperBusy):
		s.Live.stopReaper()
		return "", errors.New("the script didn't finish within a minute, so REAPER was stopped. test_plugin starts it again")
	case err != nil:
		s.Live.stopReaper()
		return "", fmt.Errorf("%v while the script ran", err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "It ran and printed nothing. Use print() to see results.", nil
	}
	if strings.Contains(text, "error: ") {
		return "It stopped with an error:\n" + fitOutput(text, s.budget()-200), nil
	}
	return "It printed:\n" + fitOutput(text, s.budget()-200), nil
}

// startPlugin starts REAPER with the plugin at rel in fsys and loads it on
// track 1, with the settings given as Name=value.
func (l *Live) startPlugin(ctx context.Context, fsys fs.FS, rel string, settings []string) (*reaperRun, pluginInfo, error) {
	l.stopReaper()
	r, err := l.startReaper(ctx, fsys, rel)
	if err != nil {
		return nil, pluginInfo{}, err
	}
	staged := stagedName(rel)
	var pairs [][2]string
	for _, s := range settings {
		name, value, ok := strings.Cut(s, "=")
		if !ok {
			name, value, ok = strings.Cut(s, ":")
		}
		if ok && strings.TrimSpace(name) != "" {
			pairs = append(pairs, [2]string{strings.TrimSpace(name), strings.TrimSpace(value)})
		}
	}
	text, err := r.ask(ctx, loadScript(staged, pairs), time.Minute)
	switch {
	case errors.Is(err, errReaperBusy):
		l.stopReaper()
		return nil, pluginInfo{}, errors.New("REAPER didn't finish loading the plugin within a minute, so it was stopped: the plugin may hang when it starts")
	case err != nil:
		return nil, pluginInfo{}, fmt.Errorf("%v while loading the plugin: it most likely crashed as it started", err)
	}
	info, problem := parseInfo(text)
	note := ""
	if len(r.notes) > 0 {
		note = " " + strings.Join(r.notes, " ")
	}
	switch {
	case problem == "missing":
		return nil, info, errors.New("REAPER didn't find a plugin it could load in that file. Check it is a 64-bit VST3 or CLAP plugin built for this computer, and that it starts without errors." + note)
	case problem == "noload":
		return nil, info, errors.New("REAPER found the plugin but couldn't add it to a track: it most likely fails as it starts." + note)
	case problem != "":
		return nil, info, errors.New("loading the plugin failed: " + problem)
	}
	return r, info, nil
}

// stagedName is what stagePlugin calls a plugin's copy.
func stagedName(rel string) string {
	base := path.Base(rel)
	ext := path.Ext(base)
	return strings.TrimSuffix(base, ext) + "_test" + ext
}

// stopReaper stops REAPER if it runs.
func (l *Live) stopReaper() {
	l.mu.Lock()
	r := l.reaper
	l.reaper = nil
	l.mu.Unlock()
	if r != nil {
		r.stop()
	}
}
