package main

// The Docs section in Settings: the tools the models get and the
// instructions the app writes for them, read from the code that uses them.

import (
	"openclose/internal/chat"
	"openclose/internal/coding"
	"openclose/internal/store"
)

// AppDocs is what the Docs section shows.
type AppDocs struct {
	ChatTools    []coding.ToolDoc `json:"chatTools"`
	CodingTools  []coding.ToolDoc `json:"codingTools"`
	Prompts      chat.PromptParts `json:"prompts"`
	CodingPrompt string           `json:"codingPrompt"`
	PromptOff    bool             `json:"promptOff"`
	MaxSearches  int              `json:"maxSearches"`
	MaxSteps     int              `json:"maxSteps"`
}

// GetDocs explains the tools and the prompts as they are on this computer
// with the current settings.
func (a *App) GetDocs() AppDocs {
	st := a.store.Settings()
	search := chat.WebSearchTool()
	image := chat.ImageSearchTool()
	return AppDocs{
		ChatTools: []coding.ToolDoc{{
			Name: search.Function.Name, Group: "Chat",
			What:  "Searches the web through the search service built into OpenClose. The model decides whether a question needs the web and writes its own short search query. The results are numbered, so the model can cite them, and each source is listed under the reply.",
			When:  "In chats, when the web search button in the message box is on. Not in coding mode.",
			Model: search.Function.Description, Args: coding.ArgsOf(search.Function.Parameters),
		}, {
			Name: image.Function.Name, Group: "Chat",
			What:  "Finds pictures online and saves up to three results per search in your Library. The model gets titles and sites. The pictures appear in the reply.",
			When:  "In Chat when Web search is on.",
			Model: image.Function.Description, Args: coding.ArgsOf(image.Function.Parameters),
		}},
		CodingTools:  coding.ToolDocs(),
		Prompts:      chat.Prompts(st, a.store.Recall(&store.Chat{})),
		CodingPrompt: coding.CodingPrompt(userShell()),
		PromptOff:    st.SystemPromptOff,
		MaxSearches:  chat.MaxSearches,
		MaxSteps:     chat.MaxCodingStep,
	}
}
