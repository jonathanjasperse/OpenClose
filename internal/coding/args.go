package coding

import (
	"encoding/json"
	"strconv"
	"strings"
)

// arguments are what the model sends with a tool call.
type arguments struct {
	Path, NewPath     string
	Query, Include    string
	Pattern, Command  string
	Tasks             string
	Paths             []string
	Start, End        int
	Old, New, Content *string // nil when not given: an empty text means something
	URL, LookFor      string
	Element, Text     string
	Enter             bool
	Minutes           int  // how long run_command may take; 0 when not given
	Whole             bool // send_screenshot shows the whole page, not just the screen
	// For the window tools: which window, where to click or type, where to
	// drag to and which keys to press.
	Window, At, DragTo, Keys string
	// For test_plugin and reaper_script: which plugin, the sounds to play,
	// parameters to set, and the AI's own Lua code.
	Plugin, Code     string
	Sounds, Settings []string
	// For the emulator tools: which APK, a long press, where to scroll and
	// words to find in the app's log. At, Text and Keys are used too.
	App, Scroll, Log string
	Hold             bool
	// For use_skill and save_skill.
	Name, When, Instructions string
}

// decodeArgs reads a tool call's arguments forgivingly. Qwen writes calls in
// an XML style that the engine turns into JSON, so a number or a list can
// arrive as text, and models sometimes use another common name for a field
// (file_path, old_string). Each tool only looks at the names it understands.
func decodeArgs(tool, raw string) (arguments, error) {
	var m map[string]json.RawMessage
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return arguments{}, err
	}
	fields := map[string]json.RawMessage{}
	for k, v := range m {
		fields[strings.ToLower(strings.TrimSpace(k))] = v
	}
	pick := func(names ...string) json.RawMessage {
		for _, n := range names {
			if v, ok := fields[n]; ok {
				return v
			}
		}
		return nil
	}
	var a arguments
	a.Path = cleanPath(text(pick("path", "file_path", "absolute_path", "filepath", "file", "directory", "dir", "folder")))
	switch tool {
	case "search_files":
		a.Query = strings.TrimSpace(text(pick("query", "pattern", "regex", "search", "text")))
		a.Include = strings.TrimSpace(text(pick("include", "file_pattern", "glob", "files", "filter")))
	case "find_files":
		a.Pattern = strings.TrimSpace(text(pick("pattern", "glob", "name", "query")))
	case "read_file":
		a.Start = number(pick("start", "start_line", "offset", "from", "line"))
		a.End = number(pick("end", "end_line", "to"))
	case "read_files":
		for _, p := range list(pick("paths", "files", "file_paths", "path")) {
			if p = cleanPath(p); p != "" {
				a.Paths = append(a.Paths, p)
			}
		}
	case "write_file", "create_file":
		a.Content = optional(pick("content", "contents", "text", "file_text"))
	case "edit_file":
		a.Old = optional(pick("old_text", "old_string", "old_str", "old"))
		a.New = optional(pick("new_text", "new_string", "new_str", "new"))
	case "move_file":
		a.NewPath = cleanPath(text(pick("new_path", "destination", "to", "target", "new_file_path")))
	case "run_command", "start_app":
		a.Command = strings.TrimSpace(text(pick("command", "cmd", "script")))
		a.Minutes = number(pick("minutes", "timeout_minutes", "time_limit", "max_minutes"))
		if a.Minutes == 0 {
			// Some models give a timeout in seconds or milliseconds instead.
			switch t := number(pick("timeout", "timeout_seconds", "timeout_ms")); {
			case t >= 10000:
				a.Minutes = (t + 59999) / 60000
			case t >= 60:
				a.Minutes = (t + 59) / 60
			default:
				a.Minutes = t
			}
		}
	case "open_page":
		a.URL = strings.TrimSpace(text(pick("url", "page", "address", "link", "href", "path")))
		a.LookFor = strings.TrimSpace(text(pick("look_for", "inspect", "selector", "find", "check")))
	case "send_screenshot":
		a.URL = strings.TrimSpace(text(pick("url", "page", "address", "link", "href", "path")))
		a.Window = strings.TrimSpace(text(pick("window", "window_title", "app_window")))
		a.Whole = truthy(pick("whole_page", "full_page", "whole", "full", "entire_page", "fullpage"))
	case "click_page":
		a.Element = strings.TrimSpace(text(pick("element", "target", "ref", "number", "index", "selector", "text", "button", "link", "label")))
	case "type_page":
		a.Element = strings.TrimSpace(text(pick("element", "target", "ref", "number", "index", "selector", "field", "label")))
		a.Text = text(pick("text", "value", "input", "content", "keys"))
		a.Enter = truthy(pick("enter", "press_enter", "submit"))
	case "choose_file":
		a.Element = strings.TrimSpace(text(pick("element", "target", "ref", "number", "index", "selector", "button", "field", "input", "label")))
		for _, p := range list(pick("path", "paths", "file", "files", "file_path", "filepath", "filename")) {
			if p = cleanPath(p); p != "" {
				a.Paths = append(a.Paths, p)
			}
		}
	case "save_to_project":
		for _, p := range list(pick("paths", "files", "file_paths", "path", "file")) {
			if p = cleanPath(p); p != "" {
				a.Paths = append(a.Paths, p)
			}
		}
	case "update_tasks":
		a.Tasks = taskText(pick("tasks", "todos", "items", "plan", "list"))
	case "look_at_window":
		a.Window = strings.TrimSpace(text(pick("window", "title", "number", "name", "target")))
	case "click_window", "type_window":
		a.Window = strings.TrimSpace(text(pick("window", "window_title", "window_number")))
		a.At = point2(pick("at", "element", "control", "target", "number", "index", "button", "field", "position", "point", "label"))
		if a.At == "" {
			if x, y := pick("x"), pick("y"); x != nil && y != nil {
				a.At = strings.TrimSpace(text(x)) + "," + strings.TrimSpace(text(y))
			}
		}
		a.DragTo = point2(pick("drag_to", "to", "end", "drag", "drop_at", "until"))
		a.Text = text(pick("text", "value", "input", "content", "type"))
		a.Keys = strings.TrimSpace(text(pick("keys", "key", "press", "shortcut", "hotkey")))
		if tool == "type_window" && a.Keys == "" && truthy(pick("enter", "press_enter", "submit")) {
			a.Keys = "Enter"
		}
	case "test_plugin":
		a.Command = strings.TrimSpace(text(pick("build", "build_command", "command", "cmd")))
		a.Plugin = cleanPath(text(pick("plugin", "plugin_file", "file", "name")))
		a.Sounds = list(pick("sounds", "sound", "signals", "signal", "audio", "input"))
		a.Settings = list(pick("settings", "parameters", "params", "set"))
		a.Minutes = number(pick("minutes", "timeout_minutes", "time_limit", "max_minutes"))
	case "run_in_emulator":
		a.Command = strings.TrimSpace(text(pick("build", "build_command", "command", "cmd")))
		a.App = cleanPath(text(pick("apk", "apk_path", "app", "file", "name")))
		a.Minutes = number(pick("minutes", "timeout_minutes", "time_limit", "max_minutes"))
	case "look_at_emulator":
		a.Log = strings.TrimSpace(text(pick("log", "logcat", "filter", "find", "query")))
		if a.Log == "false" {
			a.Log = ""
		}
	case "use_emulator":
		a.At = point2(pick("tap", "click", "at", "element", "target", "number", "button", "field", "point"))
		if a.At == "" {
			if x, y := pick("x"), pick("y"); x != nil && y != nil {
				a.At = strings.TrimSpace(text(x)) + "," + strings.TrimSpace(text(y))
			}
		}
		a.Text = text(pick("text", "type", "value", "input"))
		a.Keys = strings.TrimSpace(text(pick("keys", "key", "press")))
		a.Scroll = strings.TrimSpace(text(pick("scroll", "swipe", "direction")))
		a.Hold = truthy(pick("hold", "long_press", "long"))
	case "reaper_script":
		a.Code = text(pick("code", "script", "lua", "source"))
	case "web_search":
		a.Query = strings.Join(strings.Fields(text(pick("query", "q", "search", "search_query", "text", "input"))), " ")
	case "use_skill", "save_skill":
		a.Name = strings.TrimSpace(text(pick("name", "skill", "skill_name", "title")))
		a.When = strings.TrimSpace(text(pick("when", "when_to_use", "description", "use_when")))
		a.Instructions = strings.TrimSpace(text(pick("instructions", "text", "content", "how", "steps", "body")))
	}
	return a, nil
}

// point2 reads where to click: a number, a text, or a point sent as "x,y",
// [x, y] or {"x": x, "y": y}.
func point2(v json.RawMessage) string {
	var xy struct{ X, Y *float64 }
	if json.Unmarshal(v, &xy) == nil && xy.X != nil && xy.Y != nil {
		return strconv.FormatFloat(*xy.X, 'f', -1, 64) + "," + strconv.FormatFloat(*xy.Y, 'f', -1, 64)
	}
	var pair []float64
	if json.Unmarshal(v, &pair) == nil && len(pair) == 2 {
		return strconv.FormatFloat(pair[0], 'f', -1, 64) + "," + strconv.FormatFloat(pair[1], 'f', -1, 64)
	}
	return strings.TrimSpace(text(v))
}

// truthy reads a yes-or-no value, sent as true or as text such as "yes".
func truthy(v json.RawMessage) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(string(v)), `"`)) {
	case "true", "yes", "y", "1", "on":
		return true
	}
	return false
}

// text reads a value as text whatever its JSON type. A list becomes lines.
func text(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var items []json.RawMessage
	if json.Unmarshal(v, &items) == nil {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, text(item))
		}
		return strings.Join(parts, "\n")
	}
	if string(v) == "null" {
		return ""
	}
	return string(v) // a number or true/false, as written
}

// optional is like text, but tells a missing value from an empty one.
func optional(v json.RawMessage) *string {
	if len(v) == 0 || string(v) == "null" {
		return nil
	}
	s := text(v)
	return &s
}

// number reads a whole number given as a number or as text.
func number(v json.RawMessage) int {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text(v)), "L"))
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int(f)
	}
	return 0
}

// list reads a list sent as a JSON list, as a list written out inside text,
// or as lines (or commas) of text.
func list(v json.RawMessage) []string {
	var items []json.RawMessage
	if json.Unmarshal(v, &items) != nil {
		s := strings.TrimSpace(text(v))
		if strings.HasPrefix(s, "[") && json.Unmarshal([]byte(s), &items) == nil {
			// It wrote the list as text: read that.
		} else {
			parts := strings.Split(s, "\n")
			if len(parts) == 1 {
				parts = strings.Split(s, ",")
			}
			var out []string
			for _, p := range parts {
				p = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(p), "-*•"))
				if p != "" {
					out = append(out, p)
				}
			}
			return out
		}
	}
	var out []string
	for _, item := range items {
		if s := strings.TrimSpace(text(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cleanPath drops what models sometimes wrap a path in.
func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, "`'\"")
	p = strings.TrimSpace(p)
	return strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
}

// taskText reads a task list sent as lines of text, or as a list of texts or
// of objects such as {"content": "…", "status": "done"}.
func taskText(v json.RawMessage) string {
	var items []json.RawMessage
	if json.Unmarshal(v, &items) != nil {
		s := strings.TrimSpace(text(v))
		if !strings.HasPrefix(s, "[{") || json.Unmarshal([]byte(s), &items) != nil {
			return text(v)
		}
	}
	var lines []string
	for _, item := range items {
		var obj map[string]json.RawMessage
		if json.Unmarshal(item, &obj) != nil {
			lines = append(lines, text(item))
			continue
		}
		low := map[string]json.RawMessage{}
		for k, val := range obj {
			low[strings.ToLower(k)] = val
		}
		name := ""
		for _, k := range []string{"content", "task", "title", "text", "description", "name"} {
			if val, ok := low[k]; ok {
				name = text(val)
				break
			}
		}
		state := ""
		for _, k := range []string{"status", "state"} {
			if val, ok := low[k]; ok {
				state = strings.ToLower(text(val))
				break
			}
		}
		if val, ok := low["done"]; ok && text(val) == "true" {
			state = "done"
		}
		box := "[ ]"
		switch state {
		case "done", "completed", "complete", "finished":
			box = "[x]"
		case "in_progress", "in progress", "doing", "active", "working", "started":
			box = "[>]"
		}
		lines = append(lines, box+" "+name)
	}
	return strings.Join(lines, "\n")
}

// Args are a tool call's arguments, read as forgivingly, for tools that live
// outside this package. Each method takes the names a field may go by.
type Args struct{ fields map[string]json.RawMessage }

// ReadArgs reads what a model sent with a call. Arguments that can't be read
// come out empty, and the tool then says what it needs.
func ReadArgs(raw string) Args {
	var m map[string]json.RawMessage
	_ = json.Unmarshal([]byte(strings.TrimSpace(raw)), &m)
	a := Args{map[string]json.RawMessage{}}
	for k, v := range m {
		a.fields[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return a
}

func (a Args) pick(names []string) json.RawMessage {
	for _, n := range names {
		if v, ok := a.fields[n]; ok {
			return v
		}
	}
	return nil
}

func (a Args) Text(names ...string) string   { return strings.TrimSpace(text(a.pick(names))) }
// Raw is text as it was sent, with the spaces and lines around it.
func (a Args) Raw(names ...string) string   { return text(a.pick(names)) }
func (a Args) Number(names ...string) int    { return number(a.pick(names)) }
func (a Args) List(names ...string) []string { return list(a.pick(names)) }
