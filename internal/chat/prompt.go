package chat

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"openclose/internal/store"
)

func systemPrompt(st store.Settings, chat *store.Chat, sheetMode bool) string {
	// "Turn off the system prompt" applies to normal questions only: spreadsheet
	// mode still needs the instructions that let it build real Excel files.
	if st.SystemPromptOff && !sheetMode && !chat.Coding {
		return ""
	}
	var b strings.Builder
	b.WriteString("You are a private assistant. ")
	b.WriteString("You run entirely on the user's own computer, so their conversations and files stay private.\n")
	fmt.Fprintf(&b, "Today is %s.\n", time.Now().Format("Monday, January 2, 2006"))
	if n := strings.TrimSpace(st.Name); n != "" {
		fmt.Fprintf(&b, "The user's name is %s.\n", n)
	}
	if a := strings.TrimSpace(st.AboutMe); a != "" {
		fmt.Fprintf(&b, "About the user (use this to tailor answers): %s\n", a)
	}
	b.WriteString("\nHow to answer:\n")
	b.WriteString("- Use plain, clear language. Explain jargon when you must use it.\n")
	if len(st.Memories) > 0 {
		b.WriteString("Saved preferences (follow unless the current request says otherwise):\n")
		for _, v := range st.Memories {
			fmt.Fprintf(&b, "- %s\n", v)
		}
	}
	// How long and how deep answers go is steered by the thinking level the
	// user picks in the composer, so there is no separate length setting.
	b.WriteString("- Match the length of your answer to the question: brief for simple questions, structured for complex ones.\n")
	b.WriteString("- Use Markdown (headings, bullet lists, tables, bold) when it makes the answer easier to read.\n")
	b.WriteString("- When the user shares a file, base your answer on its contents and mention page or section numbers when helpful.\n")
	b.WriteString("- Be honest when you are unsure.\n")
	if s := strings.TrimSpace(chat.Summary); s != "" {
		b.WriteString("\nSummary of the earlier part of this conversation (older messages were condensed to save memory):\n")
		b.WriteString(s)
		b.WriteString("\n")
	}
	if sheetMode {
		b.WriteString(sheetInstructions)
	}
	return b.String()
}

const sheetInstructions = "\nSPREADSHEETS\n" +
	"You can create and edit real Excel files. When the user wants a spreadsheet, write it inside a ```sheet block — the app turns that block into an .xlsx file automatically. Never tell the user how to build it in Excel themselves.\n" +
	"Write each sheet as a Markdown table with column letters on top and row numbers on the left. Row 1 holds the column headings.\n" +
	"Example:\n" +
	"```sheet\n" +
	"File: Monthly Budget.xlsx\n" +
	"### Sheet \"Budget\"\n" +
	"|   | A | B | C |\n" +
	"|---|---|---|---|\n" +
	"| 1 | Item | Monthly Cost | Yearly Cost |\n" +
	"| 2 | Rent | $1,200 | =B2*12 |\n" +
	"| 3 | Groceries | $450 | =B3*12 |\n" +
	"| 4 | Total | =SUM(B2:B3) | =SUM(C2:C3) |\n" +
	"```\n" +
	"Rules:\n" +
	"- Formulas start with = and use the cell addresses shown by the letters and row numbers (e.g. =SUM(B2:B3)). Prefer formulas for totals and calculations.\n" +
	"- Write values plainly: $1,200 for money, 15% for percentages, 2026-01-31 for dates.\n" +
	"- To edit an existing spreadsheet, keep its File name and sheet names, and include ONLY the rows you add or change, with their row numbers. To change single cells you can write lines like: Set B3 = 450\n" +
	"- To remove rows write: Delete rows 5-7   To add a sheet, start a new ### Sheet section.\n" +
	"- After the block, say in one or two sentences what you made or changed.\n" +
	"- If the user only asks a question about a spreadsheet, just answer it — no block needed.\n"

var sheetWords = regexp.MustCompile(`(?i)\b(spread\s?sheets?|excel|xlsx|workbook|csv|google sheets?|sheet)\b`)

// wantsSheet guesses whether a message asks for a spreadsheet.
func wantsSheet(text string) bool {
	return sheetWords.MatchString(text)
}

// queryFromMessage turns a chat message into a search query without asking
// the model (fast path for first messages).
func queryFromMessage(text string) string {
	q := strings.TrimSpace(text)
	lower := strings.ToLower(q)
	for _, p := range []string{"can you ", "could you ", "please ", "search the web for ", "search for ", "look up ", "google ",
		"find out ", "tell me ", "i want to know ", "do you know "} {
		if strings.HasPrefix(lower, p) {
			q = q[len(p):]
			lower = lower[len(p):]
		}
	}
	q = strings.TrimRight(q, "?.! ")
	if r := []rune(q); len(r) > 200 {
		q = string(r[:200])
	}
	return q
}

func estimateTokens(s string) int {
	return len(s)*10/35 + 4
}
