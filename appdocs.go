package main

// The Docs section in Settings: the tools the models get and the
// instructions the app writes for them, read from the code that uses them.

import (
	"openclose/internal/agent"
	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/llama"
	"openclose/internal/store"
)

// AppDocs is what the Docs section shows.
type AppDocs struct {
	ChatTools    []coding.ToolDoc `json:"chatTools"`
	AgentTools   []coding.ToolDoc `json:"agentTools"`
	CodingTools  []coding.ToolDoc `json:"codingTools"`
	Prompts      chat.PromptParts `json:"prompts"`
	CodingPrompt string           `json:"codingPrompt"`
	PromptOff    bool             `json:"promptOff"`
	MaxSearches  int              `json:"maxSearches"`
	MaxSteps     int              `json:"maxSteps"`
	MaxAgent     int              `json:"maxAgentSteps"`
}

// GetDocs explains the tools and the prompts as they are on this computer
// with the current settings.
func (a *App) GetDocs() AppDocs {
	st := a.store.Settings()
	search := chat.WebSearchTool()
	image := chat.ImageSearchTool()
	useSkill, saveSkill := coding.UseSkillTool(""), coding.SaveSkillTool()
	return AppDocs{
		ChatTools: []coding.ToolDoc{{
			Name: search.Function.Name, Group: "Chat",
			What:  "Searches the web through the search service built into OpenClose. The model decides whether a question needs the web and writes its own short search query. The results are numbered, so the model can cite them, and each source is listed under the reply.",
			When:  "In chats, when the web search button in the message box is on. Coding mode has its own, below.",
			Model: search.Function.Description, Args: coding.ArgsOf(search.Function.Parameters),
		}, {
			Name: image.Function.Name, Group: "Chat",
			What:  "Finds pictures online and saves up to three results per search in your Library. The model gets titles and sites. The pictures appear in the reply.",
			When:  "In Chat when Web search is on.",
			Model: image.Function.Description, Args: coding.ArgsOf(image.Function.Parameters),
		}, {
			Name: useSkill.Function.Name, Group: "Chat",
			What:  "Reads one of your skills. The model sees the names of your skills and what each is for, and calls this when one fits your message.",
			When:  "In chats, when you have skills for chats. A model that can't call tools gets the skill that fits best with your message instead.",
			Model: useSkill.Function.Description, Args: coding.ArgsOf(useSkill.Function.Parameters),
		}, {
			Name: saveSkill.Function.Name, Group: "Chat",
			What:  "Saves a new skill, or changes one, when you ask for it. If the chat has files or web pages in it, the skill is only suggested, and you read it on the Skills page before it is used.",
			When:  "In chats where you mention skills, while Let the AI write skills is on, on the Skills page.",
			Model: saveSkill.Function.Description, Args: coding.ArgsOf(saveSkill.Function.Parameters),
		}},
		AgentTools:   agentDocs(),
		CodingTools:  coding.ToolDocs(),
		Prompts:      chat.Prompts(st, a.store.Recall(&store.Chat{})),
		CodingPrompt: coding.CodingPrompt(userShell()),
		PromptOff:    st.SystemPromptOff,
		MaxSearches:  chat.MaxSearches,
		MaxSteps:     chat.MaxCodingStep,
		MaxAgent:     chat.MaxAgentStep,
	}
}

func agentDocs() []coding.ToolDoc {
	always := "In every agent chat."
	web := "In agent chats, unless Let the agent search the web is off under Agent."
	var out []coding.ToolDoc
	for _, d := range []struct {
		tool       llama.Tool
		what, when string
	}{
		{agent.FindFiles, "Looks for files on this computer by the words in their names. It searches afresh each time and keeps no list. Hidden folders, programs' own folders, keys and password files are left out.", always},
		{agent.OpenFile, "Reads a file it found, so it can answer questions about it, and shows it in the reply. OpenClose copies the file and works on the copy.", always},
		{agent.SendEmail, "Writes an email, with files if you asked for them. You see all of it and choose Send or Don't send. It is sent from your own Gmail.", always + " Without Gmail connected, it says how to connect it."},
		{agent.FindContact, "Looks people up in your contacts, by name or by what is written about them.", always},
		{agent.SaveContact, "Adds someone to your contacts. You are asked first, unless you wrote their details in the chat yourself.", always},
		{agent.WebSearch, "Searches the web, and gives the model the parts of the best pages that fit.", web},
		{agent.FindImage, "Finds pictures online and shows them in the reply, with the site each came from.", web},
		{agent.Goal, "Says how far a goal is: reached, waiting until a later time, or waiting for you.", "While you have it work on a goal."},
	} {
		out = append(out, coding.ToolDoc{Name: d.tool.Function.Name, Group: "Agent", What: d.what, When: d.when,
			Model: d.tool.Function.Description, Args: coding.ArgsOf(d.tool.Function.Parameters)})
	}
	for _, d := range coding.ToolDocs() {
		if coding.IsAppTool(d.Name) {
			out = append(out, d)
		}
	}
	return out
}
