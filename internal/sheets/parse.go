package sheets

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Op is one instruction from the model's sheet block.
type Op struct {
	Kind    string // table, set, deleteRows, deleteSheet, rename, format, bold, width
	Sheet   string
	Table   *Table
	Cell    string
	Value   string
	From    int
	To      int
	Range   string
	Format  string
	NewName string
	Width   float64
}

// Block is one ```sheet fenced block.
type Block struct {
	FileName string
	Ops      []Op
}

// Table is a markdown table as written by the model.
type Table struct {
	Cols []int // 1-based column numbers for each table column
	Rows []TRow
}

type TRow struct {
	Num   int // explicit row number, or 0
	Cells []string
}

var (
	fenceOpen   = regexp.MustCompile("(?m)^\\s*```+\\s*(sheet|xlsx|excel|spreadsheet|workbook)\\b[^\\n]*$")
	fenceClose  = regexp.MustCompile("(?m)^\\s*```+\\s*$")
	sheetHead   = regexp.MustCompile(`(?i)^#{0,4}\s*(?:new\s+|update\s+)?(?:sheet|tab|worksheet)\s*[:\-]?\s*["“']?([^"”']+?)["”']?\s*(?:\(.*\))?\s*$`)
	plainHead   = regexp.MustCompile(`^#{2,4}\s+["“']?([^"”']+?)["”']?\s*$`)
	fileLine    = regexp.MustCompile(`(?i)^(?:file(?:\s*name)?|workbook)\s*:\s*(.+?)\s*(?:\((?:edit|new)\))?\s*$`)
	setLine     = regexp.MustCompile(`(?i)^(?:[-*]\s*)?set\s+(?:cell\s+)?(?:["“']?([^"”'!]+)["”']?!)?\$?([A-Z]{1,3})\$?(\d{1,7})\s*(?:=|:|\bto\b)\s?(.*)$`)
	deleteRows  = regexp.MustCompile(`(?i)^(?:#{0,4}\s*)?(?:delete|remove)\s+rows?\s*(?:["“']([^"”']+)["”']\s*)?(?:from\s+["“']?([^"”']+?)["”']?\s+)?(\d+)\s*(?:-|–|to|through)?\s*(\d+)?`)
	deleteSheet = regexp.MustCompile(`(?i)^(?:#{0,4}\s*)?(?:delete|remove)\s+(?:sheet|tab)\s*["“']?([^"”']+?)["”']?\s*$`)
	renameSheet = regexp.MustCompile(`(?i)^(?:#{0,4}\s*)?rename\s+(?:sheet|tab)\s*["“']?([^"”']+?)["”']?\s+to\s+["“']?([^"”']+?)["”']?\s*$`)
	formatLine  = regexp.MustCompile(`(?i)^(?:[-*]\s*)?format\s+([A-Z]{1,3}\d*(?::[A-Z]{1,3}\d*)?)\s+(?:as\s+)?(currency|money|dollars?|euros?|pounds?|percent(?:age)?|date|time|number|whole number|integer|text|decimal)\s*$`)
	boldLine    = regexp.MustCompile(`(?i)^(?:[-*]\s*)?bold\s+([A-Z]{1,3}\d+(?::[A-Z]{1,3}\d+)?)\s*$`)
	widthLine   = regexp.MustCompile(`(?i)^(?:[-*]\s*)?(?:width|column width)\s+([A-Z]{1,3})\s*(?:=|:|to)?\s*(\d+(?:\.\d+)?)\s*$`)
	colLetters  = regexp.MustCompile(`^[A-Z]{1,3}$`)
	sepCell     = regexp.MustCompile(`^:?-{2,}:?$`)
	intRe       = regexp.MustCompile(`^\d{1,7}$`)
)

// FindBlocks extracts all sheet blocks from a model reply.
func FindBlocks(reply string) []Block {
	var blocks []Block
	rest := reply
	for {
		loc := fenceOpen.FindStringIndex(rest)
		if loc == nil {
			break
		}
		body := rest[loc[1]:]
		end := fenceClose.FindStringIndex(body)
		if end == nil {
			blocks = append(blocks, ParseBlock(body)) // unterminated: take the rest
			break
		}
		blocks = append(blocks, ParseBlock(body[:end[0]]))
		rest = body[end[1]:]
	}
	return blocks
}

// HasTables reports whether text contains a markdown table (used when a model
// forgets the sheet fence).
func HasTables(text string) bool {
	return regexp.MustCompile(`(?m)^\s*\|.*\|\s*\n\s*\|\s*:?-{2,}`).MatchString(text)
}

// ParseBlock understands the body of one sheet block.
func ParseBlock(body string) Block {
	var b Block
	cur := ""
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "|") {
			j := i
			var tl []string
			for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				tl = append(tl, strings.TrimSpace(lines[j]))
				j++
			}
			i = j - 1
			if t := parseTable(tl); t != nil && len(t.Rows) > 0 {
				b.Ops = append(b.Ops, Op{Kind: "table", Sheet: cur, Table: t})
			}
			continue
		}
		clean := strings.Trim(line, "*_ ")
		if m := fileLine.FindStringSubmatch(clean); m != nil {
			b.FileName = strings.Trim(m[1], "\"'“” `")
			continue
		}
		if m := setLine.FindStringSubmatch(clean); m != nil {
			sheet := cur
			if m[1] != "" {
				sheet = strings.TrimSpace(m[1])
			}
			b.Ops = append(b.Ops, Op{Kind: "set", Sheet: sheet, Cell: strings.ToUpper(m[2]) + m[3], Value: strings.TrimSpace(m[4])})
			continue
		}
		if m := renameSheet.FindStringSubmatch(clean); m != nil {
			b.Ops = append(b.Ops, Op{Kind: "rename", Sheet: strings.TrimSpace(m[1]), NewName: strings.TrimSpace(m[2])})
			if strings.EqualFold(cur, strings.TrimSpace(m[1])) {
				cur = strings.TrimSpace(m[2])
			}
			continue
		}
		if m := deleteSheet.FindStringSubmatch(clean); m != nil {
			b.Ops = append(b.Ops, Op{Kind: "deleteSheet", Sheet: strings.TrimSpace(m[1])})
			continue
		}
		if m := deleteRows.FindStringSubmatch(clean); m != nil {
			from, _ := strconv.Atoi(m[3])
			to := from
			if m[4] != "" {
				to, _ = strconv.Atoi(m[4])
			}
			sheet := cur
			if m[1] != "" {
				sheet = m[1]
			} else if m[2] != "" {
				sheet = m[2]
			}
			b.Ops = append(b.Ops, Op{Kind: "deleteRows", Sheet: sheet, From: from, To: to})
			continue
		}
		if m := formatLine.FindStringSubmatch(clean); m != nil {
			b.Ops = append(b.Ops, Op{Kind: "format", Sheet: cur, Range: strings.ToUpper(m[1]), Format: normalizeFormat(m[2])})
			continue
		}
		if m := boldLine.FindStringSubmatch(clean); m != nil {
			b.Ops = append(b.Ops, Op{Kind: "bold", Sheet: cur, Range: strings.ToUpper(m[1])})
			continue
		}
		if m := widthLine.FindStringSubmatch(clean); m != nil {
			w, _ := strconv.ParseFloat(m[2], 64)
			b.Ops = append(b.Ops, Op{Kind: "width", Sheet: cur, Range: strings.ToUpper(m[1]), Width: w})
			continue
		}
		if m := sheetHead.FindStringSubmatch(line); m != nil {
			cur = cleanSheetName(m[1])
			continue
		}
		if m := plainHead.FindStringSubmatch(line); m != nil {
			cur = cleanSheetName(m[1])
			continue
		}
	}
	return b
}

func normalizeFormat(f string) string {
	f = strings.ToLower(f)
	switch {
	case strings.HasPrefix(f, "curr") || strings.HasPrefix(f, "money") || strings.HasPrefix(f, "dollar"):
		return "currency:$"
	case strings.HasPrefix(f, "euro"):
		return "currency:€"
	case strings.HasPrefix(f, "pound"):
		return "currency:£"
	case strings.HasPrefix(f, "percent"):
		return "percent"
	case f == "whole number" || f == "integer":
		return "integer"
	}
	return f
}

// cleanSheetName applies Excel's sheet naming rules.
func cleanSheetName(s string) string {
	s = strings.TrimSpace(strings.Trim(s, "\"'“”`*"))
	s = strings.NewReplacer(":", " ", "\\", " ", "/", " ", "?", "", "*", "", "[", "(", "]", ")").Replace(s)
	if len([]rune(s)) > 31 {
		s = string([]rune(s)[:31])
	}
	return strings.TrimSpace(s)
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	if strings.HasSuffix(line, "|") && !strings.HasSuffix(line, `\|`) {
		line = line[:len(line)-1]
	}
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) && line[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if line[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(line[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	for i := range cells {
		cells[i] = strings.ReplaceAll(cells[i], "<br>", "\n")
		cells[i] = strings.ReplaceAll(cells[i], "<br/>", "\n")
	}
	return cells
}

func parseTable(lines []string) *Table {
	var rows [][]string
	for _, l := range lines {
		cells := splitRow(l)
		isSep := true
		for _, c := range cells {
			if c != "" && !sepCell.MatchString(c) {
				isSep = false
				break
			}
		}
		if isSep {
			continue
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return nil
	}
	t := &Table{}
	rowNumCol := false
	start := 0

	// Column letter header, e.g. "|   | A | B | C |"
	first := rows[0]
	lettersFrom := -1
	if len(first) >= 2 && (first[0] == "" || first[0] == "#" || strings.EqualFold(first[0], "row")) && allLetters(first[1:]) {
		lettersFrom = 1
		rowNumCol = true
	} else if allLetters(first) && len(first) > 1 {
		lettersFrom = 0
	}
	if lettersFrom >= 0 {
		for _, l := range first[lettersFrom:] {
			n, err := excelize.ColumnNameToNumber(strings.ToUpper(strings.TrimSpace(l)))
			if err != nil {
				n = len(t.Cols) + 1
			}
			t.Cols = append(t.Cols, n)
		}
		start = 1
	}

	// Row numbers in the first column (without a letter header).
	if !rowNumCol && len(rows)-start >= 1 {
		ok, prev := true, 0
		for _, r := range rows[start:] {
			if len(r) < 2 || !intRe.MatchString(r[0]) {
				ok = false
				break
			}
			n, _ := strconv.Atoi(r[0])
			if n <= prev {
				ok = false
				break
			}
			prev = n
		}
		// A lone column of increasing numbers that starts at 1 is row numbering.
		if ok {
			n0, _ := strconv.Atoi(rows[start][0])
			rowNumCol = n0 <= 2
		}
	}

	for _, r := range rows[start:] {
		tr := TRow{}
		cells := r
		if rowNumCol && len(cells) > 0 {
			if n, err := strconv.Atoi(strings.Trim(cells[0], "* ")); err == nil {
				tr.Num = n
			} else if strings.Contains(cells[0], "…") || cells[0] == "..." {
				continue // "rows not shown" marker copied back by the model
			}
			cells = cells[1:]
		}
		if isEllipsisRow(cells) {
			continue
		}
		tr.Cells = cells
		t.Rows = append(t.Rows, tr)
	}
	if len(t.Cols) == 0 {
		w := 0
		for _, r := range t.Rows {
			if len(r.Cells) > w {
				w = len(r.Cells)
			}
		}
		for i := 1; i <= w; i++ {
			t.Cols = append(t.Cols, i)
		}
	}
	return t
}

func allLetters(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	expect := 0
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if !colLetters.MatchString(c) {
			return false
		}
		n, err := excelize.ColumnNameToNumber(c)
		if err != nil || (expect > 0 && n <= expect) {
			return false
		}
		expect = n
	}
	return true
}

func isEllipsisRow(cells []string) bool {
	nonEmpty := 0
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		nonEmpty++
		if c != "..." && c != "…" && !strings.HasPrefix(c, "(rows ") && !strings.Contains(c, "not shown") {
			return false
		}
	}
	return nonEmpty > 0
}
