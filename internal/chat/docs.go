package chat

// What the Docs section in Settings shows of the prompts: the real text, as
// it reads with the user's settings now.

import (
	"strings"

	"openclose/internal/llama"
	"openclose/internal/store"
)

// PromptParts are the pieces of instructions the app writes for the model.
type PromptParts struct {
	// Chat is the system prompt for a normal question, even while the user
	// has turned it off, so they can see what they turned off.
	Chat string `json:"chat"`
	// Agent is the system prompt of agent mode.
	Agent string `json:"agent"`
	// Sheets is added when a message asks for a spreadsheet.
	Sheets string `json:"sheets"`
	// Finish is said to a coding reply that has used all its steps.
	Finish string `json:"finish"`
	// Attachments is added after files attached to a message.
	Attachments string `json:"attachments"`
}

// Prompts gives the prompt pieces for these settings.
func Prompts(st store.Settings, mem store.Recall) PromptParts {
	st.SystemPromptOff = false
	return PromptParts{
		Chat:        strings.TrimSpace(systemPrompt(st, mem, &store.Chat{}, false)),
		Agent:       strings.TrimSpace(agentPrompt(st, mem, &store.Chat{Agent: true})),
		Sheets:      strings.TrimSpace(sheetInstructions),
		Finish:      finishNote,
		Attachments: attachmentNote,
	}
}

// WebSearchTool is the tool a chat gets when web search is on.
func WebSearchTool() llama.Tool { return webSearchTool }

// ImageSearchTool finds pictures while web search is on.
func ImageSearchTool() llama.Tool { return findImageTool }

// Limits on a reply's tool use, for the Docs section.
const (
	MaxSearches   = maxSearches
	MaxCodingStep = maxCodingSteps
	MaxAgentStep  = maxAgentSteps
)
