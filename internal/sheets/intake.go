// Package sheets lets small AI models work with Excel files without ever
// touching the file format. The pipeline is:
//
//  1. Intake:   .xlsx / .csv  ->  "sheet markdown" (a grid with column letters
//     and row numbers that a model can read and reference)
//  2. Model:    writes a ```sheet block (markdown tables + a few plain-English
//     commands such as "Set B4 = 300" or "Delete rows 5-7")
//  3. Rebuild:  Go parses the block and recreates/edits the workbook with
//     excelize, auto-formats it, and checks every formula. Problems are fed back
//     to the model for one automatic repair round.
package sheets

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Grid is a lightweight, model-friendly view of one worksheet.
type Grid struct {
	Name     string     `json:"name"`
	Rows     [][]string `json:"rows"`     // display values (formulas computed)
	Formulas [][]string `json:"formulas"` // formula text where present
	NumRows  int        `json:"numRows"`
	NumCols  int        `json:"numCols"`
}

// IsSheetFile reports whether a file name looks like a spreadsheet we handle.
func IsSheetFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".xlsx", ".xlsm", ".xltx", ".csv", ".tsv":
		return true
	}
	return false
}

// Load reads a workbook (or CSV) into grids. maxRows limits rows per sheet
// that are read for display (0 = no limit).
func Load(path string, maxRows int) ([]Grid, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".csv" || ext == ".tsv" {
		g, err := loadCSV(path, maxRows)
		if err != nil {
			return nil, err
		}
		return []Grid{g}, nil
	}
	if ext == ".xls" {
		return nil, fmt.Errorf("old .xls files aren't supported — please save it as .xlsx in Excel first")
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("couldn't open the spreadsheet: %w", err)
	}
	defer f.Close()
	var grids []Grid
	for _, name := range f.GetSheetList() {
		grids = append(grids, loadSheet(f, name, maxRows))
	}
	return grids, nil
}

func loadSheet(f *excelize.File, name string, maxRows int) Grid {
	g := Grid{Name: name}
	rows, err := f.GetRows(name)
	if err != nil {
		return g
	}
	g.NumRows = len(rows)
	for _, r := range rows {
		if len(r) > g.NumCols {
			g.NumCols = len(r)
		}
	}
	limit := len(rows)
	if maxRows > 0 && limit > maxRows {
		limit = maxRows
	}
	g.Rows = make([][]string, limit)
	g.Formulas = make([][]string, limit)
	for i := 0; i < limit; i++ {
		g.Rows[i] = make([]string, g.NumCols)
		g.Formulas[i] = make([]string, g.NumCols)
		copy(g.Rows[i], rows[i])
		for c := 0; c < g.NumCols; c++ {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+1)
			if fm, err := f.GetCellFormula(name, cell); err == nil && fm != "" {
				g.Formulas[i][c] = "=" + strings.TrimPrefix(fm, "=")
				if v, err := f.CalcCellValue(name, cell); err == nil {
					g.Rows[i][c] = v
				}
			}
		}
	}
	return g
}

func loadCSV(path string, maxRows int) (Grid, error) {
	fh, err := os.Open(path)
	if err != nil {
		return Grid{}, err
	}
	defer fh.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(fh, head)
	head = head[:n]
	fh.Seek(0, io.SeekStart)
	r := csv.NewReader(fh)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.Comma = sniffDelimiter(string(head), filepath.Ext(path))
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if len(name) > 31 {
		name = name[:31]
	}
	g := Grid{Name: name}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		g.NumRows++
		if len(rec) > g.NumCols {
			g.NumCols = len(rec)
		}
		if maxRows == 0 || len(g.Rows) < maxRows {
			for i := range rec {
				if !utf8.ValidString(rec[i]) {
					rec[i] = strings.ToValidUTF8(rec[i], "")
				}
			}
			g.Rows = append(g.Rows, rec)
		}
	}
	for i := range g.Rows {
		for len(g.Rows[i]) < g.NumCols {
			g.Rows[i] = append(g.Rows[i], "")
		}
	}
	g.Formulas = make([][]string, len(g.Rows))
	for i := range g.Formulas {
		g.Formulas[i] = make([]string, g.NumCols)
	}
	return g, nil
}

func sniffDelimiter(sample, ext string) rune {
	if strings.EqualFold(ext, ".tsv") {
		return '\t'
	}
	best, bestN := ',', 0
	for _, d := range []rune{',', ';', '\t', '|'} {
		if n := strings.Count(sample, string(d)); n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

// ToMarkdown converts a workbook into sheet markdown for the model.
// maxCells bounds the size; big sheets show their start and end plus
// per-column totals so questions about them can still be answered.
func ToMarkdown(path string, maxCells int) (string, []Grid, error) {
	if maxCells <= 0 {
		maxCells = 3000
	}
	full, err := Load(path, 0)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Workbook: %s (%d sheet%s)\n", filepath.Base(path), len(full), plural(len(full)))
	perSheet := maxCells / max(1, len(full))
	for _, g := range full {
		b.WriteString("\n")
		writeGrid(&b, g, perSheet)
	}
	return b.String(), full, nil
}

func writeGrid(b *strings.Builder, g Grid, maxCells int) {
	if g.NumRows == 0 || g.NumCols == 0 {
		fmt.Fprintf(b, "### Sheet %q (empty)\n", g.Name)
		return
	}
	last, _ := excelize.CoordinatesToCellName(g.NumCols, g.NumRows)
	fmt.Fprintf(b, "### Sheet %q (A1:%s, %d rows)\n", g.Name, last, g.NumRows)
	b.WriteString("|   |")
	for c := 1; c <= g.NumCols; c++ {
		col, _ := excelize.ColumnNumberToName(c)
		b.WriteString(" " + col + " |")
	}
	b.WriteString("\n|---|")
	for c := 0; c < g.NumCols; c++ {
		b.WriteString("---|")
	}
	b.WriteString("\n")

	maxRows := maxCells / max(1, g.NumCols)
	if maxRows < 12 {
		maxRows = 12
	}
	show := func(i int) {
		fmt.Fprintf(b, "| %d |", i+1)
		for c := 0; c < g.NumCols; c++ {
			v := ""
			if c < len(g.Rows[i]) {
				v = g.Rows[i][c]
			}
			if c < len(g.Formulas[i]) && g.Formulas[i][c] != "" {
				v = g.Formulas[i][c] + " → " + v
			}
			b.WriteString(" " + escapeCell(v) + " |")
		}
		b.WriteString("\n")
	}
	if len(g.Rows) <= maxRows {
		for i := range g.Rows {
			show(i)
		}
		return
	}
	headN := maxRows - 8
	for i := 0; i < headN; i++ {
		show(i)
	}
	fmt.Fprintf(b, "| … | (rows %d–%d not shown) |\n", headN+1, len(g.Rows)-8)
	for i := len(g.Rows) - 8; i < len(g.Rows); i++ {
		show(i)
	}
	writeStats(b, g)
}

// writeStats summarises numeric columns of large sheets.
func writeStats(b *strings.Builder, g Grid) {
	var lines []string
	for c := 0; c < g.NumCols; c++ {
		var n int
		var sum, mn, mx float64
		mn, mx = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(g.Rows); i++ {
			if c >= len(g.Rows[i]) {
				continue
			}
			if v, ok := parseNumberLoose(g.Rows[i][c]); ok {
				n++
				sum += v
				mn = math.Min(mn, v)
				mx = math.Max(mx, v)
			}
		}
		if n < 3 {
			continue
		}
		col, _ := excelize.ColumnNumberToName(c + 1)
		head := ""
		if len(g.Rows) > 0 && c < len(g.Rows[0]) {
			head = g.Rows[0][c]
		}
		lines = append(lines, fmt.Sprintf("- %s (%s): %d numbers, total %s, average %s, min %s, max %s",
			col, head, n, fmtNum(sum), fmtNum(sum/float64(n)), fmtNum(mn), fmtNum(mx)))
	}
	if len(lines) > 0 {
		b.WriteString("Column summary (all rows):\n" + strings.Join(lines, "\n") + "\n")
	}
}

func fmtNum(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r\n", "<br>")
	s = strings.ReplaceAll(s, "\n", "<br>")
	return s
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Preview returns computed grids for showing a workbook in the app.
func Preview(path string, maxRows int) ([]Grid, error) {
	return Load(path, maxRows)
}
