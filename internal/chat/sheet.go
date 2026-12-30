package chat

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"openclose/internal/llama"
	"openclose/internal/paths"
	"openclose/internal/sheets"
	"openclose/internal/store"
)

var createWords = regexp.MustCompile(`(?i)\b(make|create|build|generate|turn|convert|put|export|give me|draft|set up|design)\b`)

// buildSheet turns the sheet block(s) in a reply into a real workbook,
// checks every formula, and lets the model fix mistakes once.
func (s *Service) buildSheet(ctx context.Context, ai *brain, chat *store.Chat, reply, userText string, status func(string)) ([]store.File, string) {
	blocks := sheets.FindBlocks(reply)
	if len(blocks) == 0 {
		// Small models sometimes forget the fence: accept plain tables when
		// the user clearly asked for a spreadsheet.
		if sheets.HasTables(reply) && createWords.MatchString(userText) && wantsSheet(userText) {
			blocks = []sheets.Block{sheets.ParseBlock(reply)}
		} else {
			return nil, ""
		}
	}
	status("Building your spreadsheet…")
	base := ""
	if chat.ActiveSheet != "" {
		if f, ok := s.Store.GetFile(chat.ActiveSheet); ok {
			base = f.Path
		}
	}
	outDir := paths.Sub("files", "created", chat.ID)
	defaultName := chat.Title
	if defaultName == "" {
		defaultName = "Spreadsheet"
	}
	res, err := sheets.Apply(blocks, base, outDir, defaultName)
	if err != nil {
		return nil, "I couldn't build the spreadsheet: " + err.Error()
	}

	// One automatic repair round for broken formulas.
	if len(res.Issues) > 0 {
		status("Double-checking the formulas…")
		if fixed := s.repairSheet(ctx, ai, res); fixed != nil {
			res.Issues = fixed.Issues
		}
	}
	note := ""
	if len(res.Issues) > 0 {
		cells := []string{}
		for _, is := range res.Issues {
			cells = append(cells, is.Cell)
			if len(cells) == 4 {
				break
			}
		}
		note = fmt.Sprintf("Please double-check %s in the spreadsheet — the formula may not be right.", strings.Join(cells, ", "))
	}

	st, _ := os.Stat(res.Path)
	f := store.File{
		ID: store.NewID(), Name: res.Name, Path: res.Path, Kind: "sheet",
		Mime:    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		Created: time.Now(), ChatID: chat.ID, Origin: "created", Sheets: len(res.Sheets),
	}
	if st != nil {
		f.Size = st.Size()
	}
	for _, sh := range res.Sheets {
		f.Rows += sh.Rows
	}
	if !res.Created && chat.ActiveSheet != "" {
		f.SourceID = chat.ActiveSheet
	}
	s.Store.AddFile(f)
	chat.ActiveSheet = f.ID
	return []store.File{f}, note
}

func (s *Service) repairSheet(ctx context.Context, ai *brain, res *sheets.Result) *sheets.Result {
	var b strings.Builder
	b.WriteString("These formulas in the spreadsheet have problems:\n")
	for _, is := range res.Issues {
		fmt.Fprintf(&b, "- Sheet %q, cell %s: %s → %s\n", is.Sheet, is.Cell, is.Formula, is.Problem)
	}
	if md, _, err := sheets.ToMarkdown(res.Path, 1500); err == nil {
		b.WriteString("\nThe spreadsheet:\n" + md + "\n")
	}
	b.WriteString("\nFix each problem. Reply ONLY with one line per fix, like:\nSet C5 = =SUM(C2:C4)\n" +
		"If there are several sheets, write ### Sheet \"Name\" before its lines.")
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := ai.Complete(cctx, llama.Request{MaxTokens: 400, Temperature: 0.2, Messages: []llama.Message{
		{Role: "system", Content: "You fix Excel formulas. Use only real Excel functions and cell addresses that exist."},
		{Role: "user", Content: b.String()},
	}})
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	blocks := sheets.FindBlocks(out)
	if len(blocks) == 0 {
		blocks = []sheets.Block{sheets.ParseBlock(out)}
	}
	fixed, err := sheets.ApplyTo(res.Path, blocks)
	if err != nil {
		return nil
	}
	return fixed
}
