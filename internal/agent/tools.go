package agent

import "openclose/internal/llama"

// The tools of agent mode. Every word here is read by the model at the start
// of each chat, and small models follow short descriptions best, so they say
// only what a name doesn't.

type arg struct {
	name, kind, about string
	must              bool
}

func tool(name, about string, args ...arg) llama.Tool {
	props := map[string]any{}
	must := []string{}
	for _, a := range args {
		p := map[string]any{"type": a.kind, "description": a.about}
		if a.kind == "array" {
			p["items"] = map[string]any{"type": "string"}
		}
		props[a.name] = p
		if a.must {
			must = append(must, a.name)
		}
	}
	return llama.Tool{Type: "function", Function: llama.ToolFunction{Name: name, Description: about,
		Parameters: map[string]any{"type": "object", "properties": props, "required": must}}}
}

func need(name, kind, about string) arg { return arg{name, kind, about, true} }
func may(name, kind, about string) arg  { return arg{name, kind, about, false} }

var (
	WebSearch = tool("web_search", "Search the web and read the best pages. Use it for anything current, or that you aren't sure of.",
		need("query", "string", "A short search-engine query."))
	FindImage = tool("find_image", "Find pictures on the internet and show them to the user. They appear by themselves, so don't write image links.",
		need("query", "string", "What the picture shows, in a few words."))
	FindFiles = tool("find_files", "Find files on this computer by words in their names. Use it too when the user asks about something of theirs that a file would tell, such as a lease, a bill or a trip.",
		may("name", "string", "Words from the file's name, e.g. march invoice. Leave out for the newest files."),
		may("folder", "string", "Where to look, e.g. Downloads. Leave out to look everywhere."))
	OpenFile = tool("open_file", "Read a file and show it to the user in the chat. Not needed before attaching it to an email.",
		need("file", "string", "Its path from find_files."))
	SendEmail = tool("send_email", "Send an email from the user's Gmail. Call it as soon as you know who it is for: the app shows it to the user, who approves it.",
		need("to", "array", "Names from the contacts, or email addresses."),
		need("subject", "string", "The subject."),
		need("body", "string", "The whole text in plain words, from greeting to sign-off."),
		may("attachments", "array", "Paths of files from find_files, or names of files in this chat."))
	SaveContact = tool("save_contact", "Save a person in the user's contacts, with who they are to the user, or add to what is saved.",
		need("name", "string", "Their name."),
		need("bio", "string", "Who they are, as the user told you, e.g. My dentist, in Leeds. Empty if they didn't say."),
		may("email", "string", "Their email address."))
	FindContact = tool("find_contact", "Look up people in the user's contacts: their email addresses and who they are.",
		may("query", "string", "A name, or a word about them. Leave out for everyone."))
	Goal = tool("goal", "Say how the goal stands, at the end of a reply.",
		need("status", "string", "done when it is reached, wait to look again later, ask when only the user can help."),
		may("minutes", "integer", "With wait: how many minutes until you look again."))
)
