package coding

// The Docs section in Settings explains coding mode's tools. What the model
// reads comes from Tools itself, so it is always the real text; what people
// read is written here, next to the tool's name.

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"openclose/internal/llama"
)

// ToolDoc explains one tool.
type ToolDoc struct {
	Name  string `json:"name"`
	Group string `json:"group"`
	// What it does and how the model uses it, for people.
	What string `json:"what"`
	// When the model is given it.
	When string `json:"when"`
	// Model is the description the model reads, and Args what it can fill
	// in. Both are empty when this computer can't offer the tool.
	Model string   `json:"model"`
	Args  []ArgDoc `json:"args"`
}

// ArgDoc is one thing the model can fill in when it calls a tool.
type ArgDoc struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Desc     string `json:"desc"`
	Required bool   `json:"required"`
}

const always = "Always, in all three modes."
const changing = "In Ask before changes and YOLO, not in Read only."
const running = changing + " Needs the safe place for commands to work on this computer."

const withApps = "In agent mode and coding mode, while Let the AI use your apps is on, and not in Read only. Windows only."

// toolDocs is every tool, in the order the model gets them.
var toolDocs = []ToolDoc{
	{Name: "find_files", Group: "Looking around", When: always,
		What: "Finds files and folders by name across the projects you picked, like the search box in a file browser. The model uses it first to learn what a project holds, giving a name, part of one, or a pattern such as *.tsx. Each result shows the file's path and how many lines it has, so the model can tell big files from small ones."},
	{Name: "list_files", Group: "Looking around", When: always,
		What: "Lists one folder, with the number of lines in each file. The model uses it to walk a project a folder at a time."},
	{Name: "search_files", Group: "Looking around", When: always,
		What: "Searches inside files for words or code, ignoring upper and lower case. Small models often guess at names, so it shows the closest lines when nothing matches, and whole-word matches first. The model uses it to find where something is defined or used before it reads that part."},
	{Name: "outline_file", Group: "Looking around", When: always,
		What: "Shows the layout of a long file with line numbers: its functions, classes, styles, headings or keys. The model uses it to read only the lines it needs instead of a whole file."},
	{Name: "read_file", Group: "Looking around", When: always,
		What: "Reads a text file, up to 200 lines at a time, each line shown after its number. The model gives a start and end line to read part of a long file."},
	{Name: "read_files", Group: "Looking around", When: always,
		What: "Reads up to six files in one step, which saves the model steps when it needs several at once. It can add :start-end to a path to read only those lines."},
	{Name: "check_file", Group: "Looking around", When: always,
		What: "Checks one file for mistakes in how it is written, without running it, for Go, JavaScript, TypeScript, CSS, HTML, JSON, Python, XML, SVG and TOML. The model is told to check each file it changes and fix what this finds."},
	{Name: "update_tasks", Group: "Planning", When: always,
		What: "Keeps a task list for the job, shown above the reply so you can follow along. The model sends the whole list each time, marking tasks done, in progress or still to do. Steps spent only on the list don't count against the 40 a reply has."},
	{Name: "edit_file", Group: "Changing files", When: changing,
		What: "Changes part of a file: the model gives the exact text to replace and the text to put there. The text must appear only once, so the change lands in the right place. In Ask before changes you see each change and approve or decline it, and every change can be undone."},
	{Name: "write_file", Group: "Changing files", When: changing,
		What: "Creates a file, or replaces everything in one. The model uses it for new files and full rewrites, and edit_file for smaller changes. Every change can be undone."},
	{Name: "move_file", Group: "Changing files", When: changing,
		What: "Moves or renames one file. It never replaces a file that is already there."},
	{Name: "delete_file", Group: "Changing files", When: changing,
		What: "Deletes one file. Like every change, it is saved to the undo history first, so it can be brought back."},
	{Name: "run_command", Group: "Running and testing", When: running,
		What: "Runs a command such as the tests or a build, and shows the model what it prints. It runs in a temporary copy of the project, kept away from the rest of your computer, so it can't change your files. The copy is kept for the chat's next reply, also when you press Stop, so what one command builds or installs is there for the next. The tools that find and read files see it too, and tell the model what is only in the copy. OpenClose keeps the copies of the three chats you used last, and deletes them when it closes. Commands can download packages from package sites if that switch is on above, and stop after 3 minutes unless the model asks for more. With a test environment set above, commands run in that Docker image instead. In Ask before changes, you approve each command first."},
	{Name: "start_app", Group: "Running and testing", When: running,
		What: "Starts an app that keeps running, such as a website's development server or a program with windows, in the same copy of the project and out of your sight. The model sees the address it answers at or the window it opens. File changes reach the running app straight away, and a website stays up after the reply, so you can open it, until you press Stop beside it in the panel's browser, remove the project, delete the chat or close OpenClose. A program with windows closes when the reply ends. In Ask before changes, you approve it first."},
	{Name: "save_to_project", Group: "Running and testing", When: running,
		What: "Saves files that commands or apps made or changed in the copy into your project, such as a built program or an updated lockfile. Like every change, each is written to the undo history first, and in Ask before changes you approve it. A file you changed after the command ran is left alone. One save can hold up to 200 files and 256 MB."},
	{Name: "look_at_window", Group: "App windows", When: running + " Windows only.",
		What: "Looks at a window of an app the model started: a picture of it when the model can see pictures, and its buttons and fields, numbered so the model can point at them."},
	{Name: "click_window", Group: "App windows", When: running + " Windows only.",
		What: "Clicks in an app's window, by a number from look_at_window, a button's text or a point, or drags to turn a knob or move a slider, then looks at the window again."},
	{Name: "type_window", Group: "App windows", When: running + " Windows only.",
		What: "Types text or presses keys such as Enter or Ctrl+S in an app's window, then looks at it again."},
	{Name: "open_page", Group: "Web pages", When: running + " Needs Edge or Chrome installed.",
		What: "Opens a page of the running app in a hidden browser. The model sees the page's text with its buttons, links and fields numbered, a screenshot when it can see pictures, errors from the page and new output from the app. It can also look closely at one element's size, colours and font."},
	{Name: "click_page", Group: "Web pages", When: running + " Needs Edge or Chrome installed.",
		What: "Clicks a button, link or other element on the open page, by its number or text, then sees the page again."},
	{Name: "type_page", Group: "Web pages", When: running + " Needs Edge or Chrome installed.",
		What: "Types into a field on the open page, or picks from a dropdown, then sees the page again. It can press Enter to send a form."},
	{Name: "choose_file", Group: "Web pages", When: running + " Needs Edge or Chrome installed.",
		What: "Answers a file picker on the page, as you would after clicking Upload, with files from the project or test files OpenClose provides. The files are copied for the browser, so the project is never touched."},
	{Name: "send_screenshot", Group: "Showing you", When: running + " Needs Edge or Chrome, or Windows for app windows.",
		What: "Sends you a screenshot of a page or window, which appears in the reply. The model uses it when you ask to see the work, since you can't see what it opens otherwise. If the Android emulator has closed since, it starts again with the app as it was last built, and in Ask before changes you approve that first."},
	{Name: "test_plugin", Group: "Audio plugins", When: running + " Only with Audio plugin testing on and REAPER installed.",
		What: "Builds an audio plugin, loads it in a hidden copy of REAPER and tests it: its parameters, what it does to test sounds at several sample rates, whether its saved settings come back, its window and its speed. The model gets a report of what it found. In Ask before changes, you approve it first."},
	{Name: "reaper_script", Group: "Audio plugins", When: running + " Only with Audio plugin testing on and REAPER installed.",
		What: "Runs a short Lua script in the REAPER that test_plugin started, to check more about the plugin, such as reading or setting its parameters."},
	{Name: "run_in_emulator", Group: "Android apps", When: running + " Only with Android app testing on and its tools installed.",
		What: "Builds an Android app, installs it on an emulated phone, opens it and shows the model what is on the screen, or how it crashed. The phone runs out of your sight, starts empty for each reply and closes when the reply ends. It can use the internet. It doesn't use a phone of your own, even when it is plugged in. In Ask before changes, you approve it first."},
	{Name: "look_at_emulator", Group: "Android apps", When: running + " Only with Android app testing on and its tools installed.",
		What: "Looks at the emulated phone's screen again, or reads what the app wrote to its log."},
	{Name: "use_emulator", Group: "Android apps", When: running + " Only with Android app testing on and its tools installed.",
		What: "Taps, types, presses keys such as Back, scrolls or turns the emulated phone, then looks at its screen again."},
	{Name: "web_search", Group: "Looking things up", When: "In all three modes, while Web search is on in the message box. Let the AI search the web, above, is the same switch.",
		What: "Searches the web through the search service built into OpenClose and reads the best pages, up to eight times in a reply. The model uses it to look up how a library works or what an error means. The model writes the search words itself, and you see each search as a step in the reply."},
	{Name: "use_skill", Group: "Skills", When: "In all three modes, when you have skills for coding.",
		What: "Reads one of your skills. The model sees the names of your skills and what each is for, and calls this when one fits the job."},
	{Name: "save_skill", Group: "Skills", When: "In all three modes, while Let the AI write skills is on, on the Skills page.",
		What: "Suggests a new skill, or a change to one, when you tell the AI how you always want something done. In coding it is only ever a suggestion: it isn't used until you have read it and accepted it on the Skills page."},
	{Name: "open_app", Group: "Your apps", When: withApps,
		What: "Opens one of your own apps from the Start menu and shows the model what is in its window. The first time in each chat, you are asked whether it may use that app. Terminals, code editors, password managers, File Explorer, Windows' settings and OpenClose itself are never opened."},
	{Name: "look_at_app", Group: "Your apps", When: withApps,
		What: "Reads what an app you allowed shows: its text, and its buttons and fields, numbered. Models that can see pictures get one of the window too. Of apps you haven't allowed, the model learns only the names. Passwords are never read."},
	{Name: "use_app", Group: "Your apps", When: withApps,
		What: "Clicks, types or presses keys in an app you allowed. Most of the time your mouse stays where it is, but some apps have to come to the front. It stops typing if another window comes forward, and never fills in a password."},
	{Name: "close_app", Group: "Your apps", When: withApps,
		What: "Closes an app you allowed, the way its X does. If the app asks whether to save something, the model leaves that to you."},
}

// ToolNames lists every tool's name.
func ToolNames() []string {
	names := make([]string, len(toolDocs))
	for i, d := range toolDocs {
		names[i] = d.Name
	}
	return names
}

// ToolDocs explains every tool. The model's own text is read from a reply
// with every tool turned on, as far as this computer allows.
func ToolDocs() []ToolDoc {
	s := everything()
	offered := map[string]ToolDoc{}
	for _, t := range s.Tools() {
		d := ToolDoc{Model: t.Function.Description}
		d.Args = ArgsOf(t.Function.Parameters)
		offered[t.Function.Name] = d
	}
	docs := make([]ToolDoc, len(toolDocs))
	for i, d := range toolDocs {
		if o, ok := offered[d.Name]; ok {
			d.Model, d.Args = o.Model, o.Args
		}
		docs[i] = d
	}
	return docs
}

// everything is a reply with every tool turned on.
func everything() Session {
	live := NewLive()
	live.Android = true
	return Session{Permission: "yolo", Live: live, Vision: true, Packages: true, Plugins: true,
		SendShot:  func([]byte, string, string) (string, error) { return "", nil },
		Search:    func(context.Context, string) string { return "" },
		UseSkill:  func(string) string { return "" },
		SaveSkill: func(string, string, string) string { return "" },
		UseApp:    func(context.Context, llama.ToolCall) (string, string) { return "", "" }}
}

// ArgsOf reads a tool's parameters back out of its schema, in order.
func ArgsOf(schema map[string]any) []ArgDoc {
	required := map[string]bool{}
	if r, ok := schema["required"].([]string); ok {
		for _, name := range r {
			required[name] = true
		}
	}
	data, err := json.Marshal(schema["properties"])
	if err != nil {
		return nil
	}
	// Decoded token by token, because a map would lose the order.
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var args []ArgDoc
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return args
		}
		name, _ := t.(string)
		var p struct{ Type, Description string }
		if err := dec.Decode(&p); err != nil {
			return args
		}
		args = append(args, ArgDoc{Name: name, Type: p.Type, Desc: strings.TrimSpace(p.Description), Required: required[name]})
	}
	return args
}

// CodingPrompt is the introduction coding mode adds to the system prompt,
// as it would read for a reply with every tool this computer allows, one
// project and the user's shell.
func CodingPrompt(shell Shell) string {
	s := everything()
	s.Shell = shell
	// The projects of a real chat go after "Active projects:"; one is made
	// up here to show where.
	text := strings.Replace(s.Instructions(), "Active projects:\n", "Active projects:\n1 = \"Your project\"\n", 1)
	return strings.TrimSpace(text)
}
