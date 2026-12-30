package sheets

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// This file is for people who edit a spreadsheet cell by cell, as Drive on the
// phone does. Everything else here is for models.

// Part is some rows of one sheet, and the names of all the sheets.
type Part struct {
	Names []string `json:"names"`
	Grid  Grid     `json:"grid"`
	From  int      `json:"from"` // the first row in it, counted from 0
}

// Rows reads count rows of a sheet starting at from. An empty name is the
// first sheet.
func Rows(path, sheet string, from, count, cols int) (Part, error) {
	if isText(path) {
		g, err := loadCSV(path, 0)
		if err != nil {
			return Part{}, err
		}
		p := Part{Names: []string{g.Name}, Grid: g, From: from}
		end := min(len(g.Rows), from+count)
		start := min(from, end)
		p.Grid.Rows, p.Grid.Formulas = g.Rows[start:end], g.Formulas[start:end]
		p.Grid.crop(cols)
		return p, nil
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return Part{}, fmt.Errorf("couldn't open the spreadsheet: %w", err)
	}
	defer f.Close()
	p := Part{Names: f.GetSheetList(), From: from}
	if len(p.Names) == 0 {
		return p, nil
	}
	if sheet == "" {
		sheet = p.Names[0]
	}
	if i, err := f.GetSheetIndex(sheet); err != nil || i < 0 {
		return Part{}, errors.New("this sheet isn't in the file anymore")
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return Part{}, err
	}
	g := Grid{Name: sheet, NumRows: len(rows)}
	for _, r := range rows {
		g.NumCols = max(g.NumCols, len(r))
	}
	width := min(g.NumCols, cols)
	for i := from; i < min(len(rows), from+count); i++ {
		row, formulas := make([]string, width), make([]string, width)
		copy(row, rows[i])
		for c := range width {
			cell, _ := excelize.CoordinatesToCellName(c+1, i+1)
			if fm, err := f.GetCellFormula(sheet, cell); err == nil && fm != "" {
				formulas[c] = "=" + strings.TrimPrefix(fm, "=")
				if v, err := f.CalcCellValue(sheet, cell); err == nil {
					row[c] = v
				}
			}
		}
		g.Rows, g.Formulas = append(g.Rows, row), append(g.Formulas, formulas)
	}
	p.Grid = g
	return p, nil
}

func (g *Grid) crop(cols int) {
	for i := range g.Rows {
		if len(g.Rows[i]) > cols {
			g.Rows[i], g.Formulas[i] = g.Rows[i][:cols], g.Formulas[i][:cols]
		}
	}
}

func isText(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".csv" || ext == ".tsv"
}

// Edit is what a person typed in one cell.
type Edit struct {
	Cell string `json:"cell"` // such as B4
	Text string `json:"text"`
}

// Type writes a copy of the spreadsheet src to dst with these cells changed.
// Everything else in it stays as it is.
func Type(src, dst, sheet string, edits []Edit) error {
	if isText(src) {
		return typeCSV(src, dst, edits)
	}
	f, err := excelize.OpenFile(src)
	if err != nil {
		return fmt.Errorf("couldn't open the spreadsheet: %w", err)
	}
	defer f.Close()
	if i, err := f.GetSheetIndex(sheet); err != nil || i < 0 {
		return errors.New("this sheet isn't in the file anymore")
	}
	w := newWriter(f, false)
	for _, e := range edits {
		if _, _, err := excelize.CellNameToCoordinates(e.Cell); err != nil {
			return err
		}
		if err := w.setCell(sheet, e.Cell, typed(f, sheet, e), ""); err != nil {
			return err
		}
	}
	// What other cells work out from these is old now. The spreadsheet program
	// works it out again when it opens the file, and so does Rows.
	_ = f.UpdateLinkedValue()
	yes := true
	_ = f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &yes})
	return f.SaveAs(dst)
}

// typed reads a cell the way a spreadsheet program does. Unlike ParseValue it
// takes the text as it is: a person who types *this* means the stars.
func typed(f *excelize.File, sheet string, e Edit) Value {
	text := strings.TrimSpace(e.Text)
	if text == "" {
		return Value{Kind: "empty"}
	}
	if strings.HasPrefix(text, "=") && len(text) > 1 {
		return Value{Kind: "formula", Formula: text}
	}
	v := Value{Kind: "text", Text: e.Text}
	if !strings.ContainsAny(text, "*_`") {
		switch p := ParseValue(text); p.Kind {
		case "number", "bool", "date":
			v = p
		}
	}
	// A cell that shows its numbers in some way keeps doing so.
	if id, _ := f.GetCellStyle(sheet, e.Cell); id != 0 {
		if st, err := f.GetStyle(id); err == nil && st != nil && (st.NumFmt != 0 || st.CustomNumFmt != nil) {
			v.NumFmt = ""
		}
	}
	return v
}

func typeCSV(src, dst string, edits []Edit) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	text := string(raw)
	mark := ""
	if strings.HasPrefix(text, "\ufeff") {
		mark, text = "\ufeff", strings.TrimPrefix(text, "\ufeff")
	}
	if !utf8.ValidString(text) {
		return errors.New("this file isn't saved as UTF-8 text, so changing it here could damage its letters")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	r.Comma = sniffDelimiter(text[:min(len(text), 4096)], filepath.Ext(src))
	rows, err := r.ReadAll()
	if err != nil {
		return errors.New("this file is damaged, so it can't be changed here")
	}
	for _, e := range edits {
		col, row, err := excelize.CellNameToCoordinates(e.Cell)
		if err != nil {
			return err
		}
		if row > 1_000_000 {
			return errors.New("there are too many rows")
		}
		for len(rows) < row {
			rows = append(rows, []string{""})
		}
		for len(rows[row-1]) < col {
			rows[row-1] = append(rows[row-1], "")
		}
		rows[row-1][col-1] = e.Text
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, _ = io.WriteString(out, mark)
	w := csv.NewWriter(out)
	w.Comma, w.UseCRLF = r.Comma, strings.Contains(text, "\r\n")
	return errors.Join(w.WriteAll(rows), out.Close())
}

// Blank writes an empty workbook.
func Blank(dst string) error {
	f := excelize.NewFile()
	defer f.Close()
	return f.SaveAs(dst)
}
