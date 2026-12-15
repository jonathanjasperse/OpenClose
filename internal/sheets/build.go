package sheets

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Issue is a formula problem found after rebuilding the workbook.
type Issue struct {
	Sheet   string `json:"sheet"`
	Cell    string `json:"cell"`
	Formula string `json:"formula"`
	Problem string `json:"problem"`
}

type SheetInfo struct {
	Name string `json:"name"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

type Result struct {
	Path    string      `json:"path"`
	Name    string      `json:"name"`
	Created bool        `json:"created"`
	Sheets  []SheetInfo `json:"sheets"`
	Issues  []Issue     `json:"issues"`
}

// Apply rebuilds a workbook from the model's blocks.
//
// base is an existing workbook to edit (may be ""). The original is never
// changed: edits are written to a new file in outDir.
func Apply(blocks []Block, base, outDir, defaultName string) (*Result, error) {
	if len(blocks) == 0 {
		return nil, errors.New("no spreadsheet found in the reply")
	}
	var ops []Op
	fileName := ""
	for _, b := range blocks {
		ops = append(ops, b.Ops...)
		if b.FileName != "" && fileName == "" {
			fileName = b.FileName
		}
	}
	if len(ops) == 0 {
		return nil, errors.New("the spreadsheet block was empty")
	}

	var f *excelize.File
	created := true
	if base != "" && shouldEdit(ops, base, fileName) {
		var err error
		f, err = openBase(base)
		if err != nil {
			return nil, err
		}
		created = false
	} else {
		f = excelize.NewFile()
	}
	defer f.Close()

	w := newWriter(f, created)
	for _, op := range ops {
		if err := w.apply(op); err != nil {
			return nil, err
		}
	}
	w.finish()
	issues := w.check()

	// Name the output.
	name := fileName
	if name == "" && !created {
		name = strings.TrimSuffix(filepath.Base(base), filepath.Ext(base))
	}
	if name == "" {
		name = defaultName
	}
	name = sanitizeFileName(strings.TrimSuffix(name, filepath.Ext(name)))
	if name == "" {
		name = "Spreadsheet"
	}
	if !created {
		baseName := strings.TrimSuffix(filepath.Base(base), filepath.Ext(base))
		if strings.EqualFold(name, baseName) {
			if filepath.Dir(base) == outDir || strings.HasPrefix(baseName, name) {
				name = nextVersion(name)
			} else {
				name += " (edited)"
			}
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	out := uniquePath(filepath.Join(outDir, name+".xlsx"))
	if err := f.SaveAs(out); err != nil {
		return nil, fmt.Errorf("couldn't save the spreadsheet: %w", err)
	}

	res := &Result{Path: out, Name: filepath.Base(out), Created: created, Issues: issues}
	for _, s := range f.GetSheetList() {
		rows, _ := f.GetRows(s)
		cols := 0
		for _, r := range rows {
			cols = max(cols, len(r))
		}
		res.Sheets = append(res.Sheets, SheetInfo{Name: s, Rows: len(rows), Cols: cols})
	}
	return res, nil
}

// ApplyTo applies follow-up fixes to an already rebuilt workbook in place.
func ApplyTo(path string, blocks []Block) (*Result, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	w := newWriter(f, false)
	for _, b := range blocks {
		for _, op := range b.Ops {
			if err := w.apply(op); err != nil {
				f.Close()
				return nil, err
			}
		}
	}
	w.finish()
	issues := w.check()
	if err := f.Save(); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()
	return &Result{Path: path, Name: filepath.Base(path), Issues: issues}, nil
}

func shouldEdit(ops []Op, base, fileName string) bool {
	baseName := strings.ToLower(strings.TrimSuffix(filepath.Base(base), filepath.Ext(base)))
	if fileName != "" {
		fn := strings.ToLower(strings.TrimSuffix(fileName, filepath.Ext(fileName)))
		if fn == baseName || strings.HasPrefix(fn, baseName) {
			return true
		}
	}
	grids, err := Load(base, 1)
	if err != nil {
		return false
	}
	for _, op := range ops {
		if op.Kind == "set" || op.Kind == "deleteRows" {
			return true
		}
		for _, g := range grids {
			if op.Sheet != "" && strings.EqualFold(op.Sheet, g.Name) {
				return true
			}
		}
	}
	return fileName == ""
}

// openBase opens an xlsx, or converts a CSV into a new workbook.
func openBase(path string) (*excelize.File, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".csv" && ext != ".tsv" {
		return excelize.OpenFile(path)
	}
	g, err := loadCSV(path, 0)
	if err != nil {
		return nil, err
	}
	f := excelize.NewFile()
	f.SetSheetName("Sheet1", g.Name)
	w := newWriter(f, true)
	t := &Table{}
	for c := 1; c <= g.NumCols; c++ {
		t.Cols = append(t.Cols, c)
	}
	for i, r := range g.Rows {
		t.Rows = append(t.Rows, TRow{Num: i + 1, Cells: r})
	}
	if err := w.apply(Op{Kind: "table", Sheet: g.Name, Table: t}); err != nil {
		return nil, err
	}
	w.finish()
	return f, nil
}

// writer applies ops and remembers which cells it touched so formatting is
// only added where the model wrote something.
type writer struct {
	f         *excelize.File
	fresh     bool // brand-new workbook: default sheet can be renamed
	usedFirst bool
	cur       string
	styles    map[string]int
	touched   map[string]map[string]bool // sheet -> cells
	widths    map[string]map[int]int     // sheet -> col -> chars
	newSheets map[string]bool
}

func newWriter(f *excelize.File, fresh bool) *writer {
	w := &writer{f: f, fresh: fresh, styles: map[string]int{}, touched: map[string]map[string]bool{},
		widths: map[string]map[int]int{}, newSheets: map[string]bool{}}
	if list := f.GetSheetList(); len(list) > 0 {
		w.cur = list[0]
	}
	return w
}

func (w *writer) sheetFor(name string) (string, error) {
	name = cleanSheetName(name)
	if name == "" {
		if w.cur != "" {
			return w.cur, nil
		}
		name = "Sheet1"
	}
	for _, s := range w.f.GetSheetList() {
		if strings.EqualFold(s, name) {
			w.cur = s
			return s, nil
		}
	}
	// New sheet. In a fresh workbook the first sheet replaces "Sheet1".
	if w.fresh && !w.usedFirst {
		list := w.f.GetSheetList()
		if len(list) == 1 && list[0] == "Sheet1" {
			if err := w.f.SetSheetName("Sheet1", name); err != nil {
				return "", err
			}
			w.usedFirst = true
			w.cur = name
			w.newSheets[name] = true
			return name, nil
		}
	}
	if _, err := w.f.NewSheet(name); err != nil {
		return "", err
	}
	w.cur = name
	w.newSheets[name] = true
	return name, nil
}

func (w *writer) apply(op Op) error {
	switch op.Kind {
	case "table":
		s, err := w.sheetFor(op.Sheet)
		if err != nil {
			return err
		}
		if w.fresh && !w.usedFirst {
			w.usedFirst = true
		}
		return w.writeTable(s, op.Table)
	case "set":
		s, err := w.sheetFor(op.Sheet)
		if err != nil {
			return err
		}
		return w.setCell(s, op.Cell, ParseValue(op.Value), "")
	case "deleteRows":
		s, err := w.sheetFor(op.Sheet)
		if err != nil {
			return err
		}
		if op.From <= 0 || op.To < op.From || op.To-op.From > 100000 {
			return nil
		}
		for r := op.To; r >= op.From; r-- {
			if err := w.f.RemoveRow(s, r); err != nil {
				return err
			}
		}
	case "deleteSheet":
		for _, s := range w.f.GetSheetList() {
			if strings.EqualFold(s, op.Sheet) && len(w.f.GetSheetList()) > 1 {
				if err := w.f.DeleteSheet(s); err != nil {
					return err
				}
				if strings.EqualFold(w.cur, s) {
					w.cur = w.f.GetSheetList()[0]
				}
			}
		}
	case "rename":
		for _, s := range w.f.GetSheetList() {
			if strings.EqualFold(s, op.Sheet) {
				nn := cleanSheetName(op.NewName)
				if err := w.f.SetSheetName(s, nn); err != nil {
					return err
				}
				if strings.EqualFold(w.cur, s) {
					w.cur = nn
				}
			}
		}
	case "format", "bold":
		s, err := w.sheetFor(op.Sheet)
		if err != nil {
			return err
		}
		return w.formatRange(s, op)
	case "width":
		s, err := w.sheetFor(op.Sheet)
		if err != nil {
			return err
		}
		if op.Width > 0 && op.Width < 200 {
			return w.f.SetColWidth(s, op.Range, op.Range, op.Width)
		}
	}
	return nil
}

func (w *writer) writeTable(sheet string, t *Table) error {
	existing, _ := w.f.GetRows(sheet)
	hasData := len(existing) > 0 && !w.newSheets[sheet]

	// Work out which sheet row each table row goes to.
	targets := make([]int, len(t.Rows))
	explicit := true
	for _, r := range t.Rows {
		if r.Num <= 0 {
			explicit = false
			break
		}
	}
	switch {
	case explicit:
		for i, r := range t.Rows {
			targets[i] = r.Num
		}
	case !hasData:
		for i := range t.Rows {
			targets[i] = i + 1
		}
	default:
		// No row numbers on an existing sheet: align by header, then by the
		// first column as a key, and append anything new at the bottom.
		key := map[string]int{}
		for i, row := range existing {
			if len(row) > 0 && strings.TrimSpace(row[0]) != "" {
				k := strings.ToLower(strings.TrimSpace(row[0]))
				if _, dup := key[k]; !dup {
					key[k] = i + 1
				}
			}
		}
		next := len(existing) + 1
		sameHeader := len(t.Rows) > 0 && len(existing) > 0 && rowsMatch(t.Rows[0].Cells, existing[0])
		for i, r := range t.Rows {
			if sameHeader {
				targets[i] = i + 1
				continue
			}
			k := ""
			if len(r.Cells) > 0 {
				k = strings.ToLower(strings.TrimSpace(stripMarkup(r.Cells[0])))
			}
			if n, ok := key[k]; ok && k != "" {
				targets[i] = n
			} else {
				targets[i] = next
				next++
			}
		}
	}

	for i, r := range t.Rows {
		rowNum := targets[i]
		for ci, raw := range r.Cells {
			if ci >= len(t.Cols) {
				break
			}
			cell, err := excelize.CoordinatesToCellName(t.Cols[ci], rowNum)
			if err != nil {
				continue
			}
			old := ""
			if rowNum-1 < len(existing) && t.Cols[ci]-1 < len(existing[rowNum-1]) {
				old = existing[rowNum-1][t.Cols[ci]-1]
			}
			if hasData && unchanged(w.f, sheet, cell, raw, old) {
				continue
			}
			if err := w.setCell(sheet, cell, ParseValue(raw), old); err != nil {
				return err
			}
		}
	}
	return nil
}

func rowsMatch(a, b []string) bool {
	n := 0
	for i := 0; i < len(a) && i < len(b); i++ {
		if strings.EqualFold(strings.TrimSpace(stripMarkup(a[i])), strings.TrimSpace(b[i])) {
			n++
		}
	}
	return n > 0 && n >= min(len(a), len(b))-1
}

func stripMarkup(s string) string {
	return strings.Trim(strings.TrimSpace(s), "*_`")
}

// unchanged is true when the model copied a cell back as it was, so the
// original value, formula and formatting are kept exactly.
func unchanged(f *excelize.File, sheet, cell, raw, old string) bool {
	nv := strings.TrimSpace(stripMarkup(raw))
	if i := strings.Index(nv, " → "); i > 0 {
		nv = strings.TrimSpace(nv[:i])
	}
	if strings.HasPrefix(nv, "=") {
		fm, _ := f.GetCellFormula(sheet, cell)
		return fm != "" && strings.EqualFold(strings.ReplaceAll("="+strings.TrimPrefix(fm, "="), " ", ""), strings.ReplaceAll(nv, " ", ""))
	}
	if nv == strings.TrimSpace(old) {
		return true
	}
	// Same number written differently (1200 vs 1,200.00).
	a, aok := parseNumberLoose(nv)
	b, bok := parseNumberLoose(old)
	return aok && bok && a == b
}

func (w *writer) setCell(sheet, cell string, v Value, old string) error {
	if w.touched[sheet] == nil {
		w.touched[sheet] = map[string]bool{}
	}
	w.touched[sheet][cell] = true
	col, row, _ := excelize.CellNameToCoordinates(cell)

	// In edited workbooks, new cells inherit the formatting of the cell above
	// (keeps the user's spreadsheet looking consistent).
	editing := !w.fresh && !w.newSheets[sheet]
	if style, _ := w.f.GetCellStyle(sheet, cell); editing && style == 0 && row > 2 {
		above, _ := excelize.CoordinatesToCellName(col, row-1)
		if s, _ := w.f.GetCellStyle(sheet, above); s != 0 {
			_ = w.f.SetCellStyle(sheet, cell, cell, s)
		}
	}

	switch v.Kind {
	case "empty":
		_ = w.f.SetCellFormula(sheet, cell, "")
		if err := w.f.SetCellValue(sheet, cell, nil); err != nil {
			return err
		}
	case "formula":
		if err := w.f.SetCellFormula(sheet, cell, strings.TrimPrefix(v.Formula, "=")); err != nil {
			return err
		}
	case "number":
		_ = w.f.SetCellFormula(sheet, cell, "")
		if err := w.f.SetCellFloat(sheet, cell, v.Number, -1, 64); err != nil {
			return err
		}
	case "bool":
		_ = w.f.SetCellFormula(sheet, cell, "")
		if err := w.f.SetCellBool(sheet, cell, v.Bool); err != nil {
			return err
		}
	case "date":
		_ = w.f.SetCellFormula(sheet, cell, "")
		if err := w.f.SetCellValue(sheet, cell, v.Time); err != nil {
			return err
		}
	default:
		_ = w.f.SetCellFormula(sheet, cell, "")
		if err := w.f.SetCellStr(sheet, cell, v.Text); err != nil {
			return err
		}
	}
	if v.NumFmt != "" || v.Bold {
		w.applyStyle(sheet, cell, v.NumFmt, v.Bold)
	}
	disp := v.Text
	switch v.Kind {
	case "number":
		disp = fmt.Sprintf("%.2f", v.Number)
	case "formula":
		disp = "0000000000"
	case "date":
		disp = "2026-01-01"
	}
	if w.widths[sheet] == nil {
		w.widths[sheet] = map[int]int{}
	}
	longest := 0
	for _, part := range strings.Split(disp, "\n") {
		longest = max(longest, utf8.RuneCountInString(part))
	}
	w.widths[sheet][col] = max(w.widths[sheet][col], longest)
	return nil
}

var numFmts = map[string]string{
	"currency:$": `"$"#,##0.00`, "currency:€": `#,##0.00 "€"`, "currency:£": `"£"#,##0.00`,
	"currency:¥": `"¥"#,##0`, "currency:₹": `"₹"#,##0.00`,
	"percent": "0%", "percent1": "0.0%", "date": "yyyy-mm-dd", "datetime": "yyyy-mm-dd hh:mm",
	"time": "h:mm AM/PM", "month": "mmm yyyy", "thousands": "#,##0.##", "integer": "#,##0",
	"number": "#,##0.##", "decimal": "#,##0.00", "text": "@",
}

// applyStyle merges a number format and/or bold into a cell's existing style.
func (w *writer) applyStyle(sheet, cell, numFmt string, bold bool) {
	baseID, _ := w.f.GetCellStyle(sheet, cell)
	key := fmt.Sprintf("%d|%s|%v", baseID, numFmt, bold)
	if id, ok := w.styles[key]; ok {
		_ = w.f.SetCellStyle(sheet, cell, cell, id)
		return
	}
	st, err := w.f.GetStyle(baseID)
	if err != nil || st == nil {
		st = &excelize.Style{}
	}
	if numFmt != "" {
		if code, ok := numFmts[numFmt]; ok {
			st.CustomNumFmt = &code
			st.NumFmt = 0
		}
	}
	if bold {
		if st.Font == nil {
			st.Font = &excelize.Font{}
		}
		st.Font.Bold = true
	}
	id, err := w.f.NewStyle(st)
	if err != nil {
		return
	}
	w.styles[key] = id
	_ = w.f.SetCellStyle(sheet, cell, cell, id)
}

func (w *writer) formatRange(sheet string, op Op) error {
	from, to := op.Range, op.Range
	if i := strings.Index(op.Range, ":"); i > 0 {
		from, to = op.Range[:i], op.Range[i+1:]
	}
	// Whole columns like "B" or "B:C".
	rows, _ := w.f.GetRows(sheet)
	if regexp.MustCompile(`^[A-Z]+$`).MatchString(from) {
		from += "2"
	}
	if regexp.MustCompile(`^[A-Z]+$`).MatchString(to) {
		to += fmt.Sprint(max(2, len(rows)))
	}
	c1, r1, err1 := excelize.CellNameToCoordinates(from)
	c2, r2, err2 := excelize.CellNameToCoordinates(to)
	if err1 != nil || err2 != nil {
		return nil
	}
	if (c2-c1+1)*(r2-r1+1) > 200000 {
		return nil
	}
	for c := c1; c <= c2; c++ {
		for r := r1; r <= r2; r++ {
			cell, _ := excelize.CoordinatesToCellName(c, r)
			if op.Kind == "bold" {
				w.applyStyle(sheet, cell, "", true)
			} else {
				w.applyStyle(sheet, cell, op.Format, false)
			}
		}
	}
	return nil
}

var totalRe = regexp.MustCompile(`(?i)^(grand\s+)?(sub)?totals?\b|^sum\b|^net\b|^balance\b`)

// finish adds tidy defaults to sheets the model wrote: bold header row with a
// light fill, frozen header, filter buttons, sensible column widths and bold
// total rows.
func (w *writer) finish() {
	for sheet, cells := range w.touched {
		rows, _ := w.f.GetRows(sheet)
		if len(rows) == 0 {
			continue
		}
		isNew := w.newSheets[sheet] || w.fresh
		if isNew && len(rows) >= 2 && looksLikeHeader(rows[0]) {
			last, _ := excelize.ColumnNumberToName(len(rows[0]))
			hs, err := w.f.NewStyle(&excelize.Style{
				Font:      &excelize.Font{Bold: true, Color: "1F2937"},
				Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EDEEF0"}},
				Border:    []excelize.Border{{Type: "bottom", Color: "9CA3AF", Style: 1}},
				Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
			})
			if err == nil {
				_ = w.f.SetCellStyle(sheet, "A1", last+"1", hs)
			}
			_ = w.f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
			if len(rows) >= 5 {
				_ = w.f.AutoFilter(sheet, "A1:"+last+fmt.Sprint(len(rows)), nil)
			}
		}
		// Total rows in bold with a top border.
		for i, r := range rows {
			if i == 0 || len(r) == 0 || !totalRe.MatchString(strings.TrimSpace(r[0])) {
				continue
			}
			first, _ := excelize.CoordinatesToCellName(1, i+1)
			if !cells[first] {
				continue
			}
			for c := 1; c <= len(r); c++ {
				cell, _ := excelize.CoordinatesToCellName(c, i+1)
				w.applyStyle(sheet, cell, "", true)
			}
		}
		// Column widths for the columns we wrote.
		for col, chars := range w.widths[sheet] {
			name, _ := excelize.ColumnNumberToName(col)
			cur, _ := w.f.GetColWidth(sheet, name)
			want := float64(chars)*1.1 + 3
			if want < 9 {
				want = 9
			}
			if want > 60 {
				want = 60
			}
			if isNew || want > cur {
				_ = w.f.SetColWidth(sheet, name, name, want)
			}
		}
	}
	if len(w.f.GetSheetList()) > 0 {
		w.f.SetActiveSheet(0)
	}
}

func looksLikeHeader(row []string) bool {
	if len(row) == 0 {
		return false
	}
	text := 0
	for _, c := range row {
		v := ParseValue(c)
		if v.Kind == "number" || v.Kind == "date" {
			return false
		}
		if v.Kind == "text" {
			text++
		}
	}
	return text > 0
}

// check recalculates every formula the model wrote and reports failures.
func (w *writer) check() []Issue {
	var issues []Issue
	for sheet, cells := range w.touched {
		for cell := range cells {
			fm, err := w.f.GetCellFormula(sheet, cell)
			if err != nil || fm == "" {
				continue
			}
			val, cerr := w.f.CalcCellValue(sheet, cell)
			problem := ""
			switch {
			case cerr != nil:
				problem = explainCalcError(cerr.Error())
			case strings.HasPrefix(val, "#"):
				problem = explainCalcError(val)
			}
			if problem != "" {
				issues = append(issues, Issue{Sheet: sheet, Cell: cell, Formula: "=" + fm, Problem: problem})
			}
			if len(issues) >= 25 {
				return issues
			}
		}
	}
	return issues
}

func explainCalcError(e string) string {
	switch {
	case strings.Contains(e, "#NAME"):
		return "#NAME? (unknown function or misspelled name)"
	case strings.Contains(e, "#REF"):
		return "#REF! (points to a cell that doesn't exist)"
	case strings.Contains(e, "#DIV/0"):
		return "#DIV/0! (divides by zero or an empty cell)"
	case strings.Contains(e, "#VALUE"):
		return "#VALUE! (uses text where a number is needed)"
	case strings.Contains(e, "#N/A"):
		return "#N/A (lookup found nothing)"
	case strings.Contains(strings.ToLower(e), "not support"):
		// The checker knows ~530 Excel functions. Anything else is a typo,
		// unless it is one of Excel's newer functions the checker lacks.
		if m := unsupportedRe.FindStringSubmatch(e); m != nil {
			if modernExcel[strings.ToUpper(m[1])] {
				return ""
			}
			return "#NAME? (" + strings.ToUpper(m[1]) + " is not an Excel function)"
		}
		return ""
	case strings.Contains(strings.ToLower(e), "circular"):
		return "circular reference (the formula refers to itself)"
	}
	if strings.HasPrefix(e, "#") {
		return e
	}
	return ""
}

var unsupportedRe = regexp.MustCompile(`not support (\S+) function`)

var modernExcel = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`FILTER SORT SORTBY SEQUENCE LET LAMBDA RANDARRAY XMATCH TAKE DROP VSTACK HSTACK
		TEXTSPLIT TEXTBEFORE TEXTAFTER CHOOSECOLS CHOOSEROWS TOCOL TOROW WRAPROWS WRAPCOLS EXPAND MAP REDUCE SCAN
		BYROW BYCOL MAKEARRAY ISOMITTED IMAGE GROUPBY PIVOTBY PERCENTOF REGEXTEST REGEXEXTRACT REGEXREPLACE TRIMRANGE
		STOCKHISTORY WEBSERVICE FILTERXML CUBEVALUE CUBEMEMBER COPILOT PY`) {
		modernExcel[n] = true
	}
}

func sanitizeFileName(s string) string {
	s = strings.NewReplacer("<", "", ">", "", ":", " -", "\"", "", "/", "-", "\\", "-", "|", "-", "?", "", "*", "").Replace(s)
	s = strings.TrimSpace(strings.Trim(s, ". "))
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

var versionRe = regexp.MustCompile(`^(.*) \(v(\d+)\)$`)

func nextVersion(name string) string {
	if m := versionRe.FindStringSubmatch(name); m != nil {
		var n int
		fmt.Sscan(m[2], &n)
		return fmt.Sprintf("%s (v%d)", m[1], n+1)
	}
	return name + " (v2)"
}

func uniquePath(p string) string {
	if _, err := os.Stat(p); err != nil {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(c); err != nil {
			return c
		}
	}
}

// CopyFile is a small helper used when saving files elsewhere.
func CopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
