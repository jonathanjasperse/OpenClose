package chat

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"openclose/internal/store"
)

// visuals teaches the part of Mermaid the app draws (frontend/src/lib/diagram.ts).
// Small models copy an example better than they follow a description.
const visuals = "- When a picture explains something better than words, draw it in a ```mermaid block. Use a flowchart for steps, choices and how parts of a system fit together, a sequenceDiagram for messages back and forth, a stateDiagram-v2 for states, and a mindmap only for a topic and its ideas. Keep simple things simple, and use groups, labels and details when they help. The app picks the layout and colors. A flowchart looks like this:\n" +
	"```mermaid\nflowchart TD\nsubgraph shop[Shop]\nA[Website] -->|new order| B{In stock?}\nend\nB -->|yes| C[(Orders<br/>kept for a year)]\nB -.->|no| D[Email the customer]\n```\n" +
	"- For a bar chart, use a ```chart block with one Label | number per line.\n" +
	"- When a result depends on numbers the user may want to change, such as a cost, a loan or a size, add a ```calculator block. Each line is a one-word name | label | value | unit, with a range for a slider or a list of choices before the unit where they help. A result has a formula as its value, which uses only the names above it. The app does the math. For example:\n" +
	"```calculator\nCar loan\nloan | Loan | 20000 | 1000 to 50000 | $\nrate | Yearly interest | 6 | 0 to 15 | %\nyears | Years | 5\ntimes | Paid | Monthly | Monthly=12, Weekly=52\npay | Each payment | loan * (rate/100/times) / (1 - (1 + rate/100/times)^(-years*times)) | $\ntotal | Paid in total | pay * years * times | $\nnote | Leaves out fees.\n```\n"

func systemPrompt(st store.Settings, mem store.Recall, chat *store.Chat, sheetMode bool) string {
	if chat.Agent {
		return agentPrompt(st, mem, chat)
	}
	// "Turn off the system prompt" applies to normal questions only: spreadsheet
	// mode still needs the instructions that let it build real Excel files.
	if st.SystemPromptOff && !sheetMode && !chat.Coding {
		return ""
	}
	// Only what the model can't know or wouldn't do by itself: the date, who
	// the user is, what they asked it to remember, and the few rules this
	// app's users need. No "You are an assistant", and nothing models already
	// do, such as writing Markdown. Coding mode adds its own introduction
	// (coding.Session.Instructions).
	var b strings.Builder
	fmt.Fprintf(&b, "Today is %s.\n", dateOf(chat.Day))
	if n := strings.TrimSpace(st.Name); n != "" {
		fmt.Fprintf(&b, "The user's name is %s.\n", n)
	}
	if a := strings.TrimSpace(st.AboutMe); a != "" {
		fmt.Fprintf(&b, "About the user (use this to tailor answers): %s\n", a)
	}
	// How long and how deep answers go is steered by the thinking level the
	// user picks in the composer, so there is no separate length setting.
	b.WriteString("\nHow to answer:\n")
	b.WriteString("- Use plain, clear language. Explain jargon when you must use it.\n")
	b.WriteString("- Be brief for simple questions and structured for complex ones.\n")
	b.WriteString("- Be honest when you are unsure.\n")
	if !chat.Coding && !sheetMode {
		b.WriteString(visuals)
	}
	writeMemory(&b, mem)
	writeSummary(&b, chat)
	if sheetMode {
		b.WriteString(sheetInstructions)
	}
	return b.String()
}

const (
	dayFormat  = "2006-01-02"
	longFormat = "Monday, January 2, 2006"
)

// dateOf writes out a chat's day, or today's date for a chat without one.
func dateOf(day string) string {
	t, err := time.ParseInLocation(dayFormat, day, time.Local)
	if err != nil {
		t = time.Now()
	}
	return t.Format(longFormat)
}

// newDay keeps the date a chat began with at the start of its prompt, so that
// the engine can reuse what it has read. With today's date there, a chat went
// on the next day only after the engine had read all of it again, which takes
// a processor minutes. So a new day is told with the message it comes with.
func newDay(chat *store.Chat, userIdx int, now time.Time) string {
	today := now.Format(dayFormat)
	if userIdx == 0 || chat.Day == "" {
		chat.Day = today
	}
	told := chat.Day
	if slices.ContainsFunc(chat.Messages[:userIdx], func(m store.Message) bool { return m.ID == chat.DayAt && !m.Compacted }) {
		told = chat.DayTold
	}
	if told == today {
		return ""
	}
	chat.DayAt, chat.DayTold = chat.Messages[userIdx].ID, today
	return "\n\n[Note from the app: today is now " + now.Format(longFormat) + ".]"
}

// writeMemory comes after the app's own rules, so the model can tell the two
// apart.
func writeMemory(b *strings.Builder, mem store.Recall) {
	if len(mem.Notes) > 0 {
		b.WriteString("\nSaved preferences (follow unless the current request says otherwise):\n")
		for _, v := range mem.Notes {
			fmt.Fprintf(b, "- %s\n", v)
		}
	}
	if len(mem.Learned) > 0 {
		b.WriteString("\nWhat you remember about the user from earlier chats (use it only where it helps, and don't list it back; the current message comes first if they disagree):\n")
		for _, v := range mem.Learned {
			fmt.Fprintf(b, "- %s\n", v)
		}
	}
}

func writeSummary(b *strings.Builder, chat *store.Chat) {
	if s := strings.TrimSpace(chat.Summary); s != "" {
		b.WriteString("\nSummary of the earlier part of this conversation (older messages were condensed to save memory):\n")
		b.WriteString(s)
		b.WriteString("\n")
	}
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
