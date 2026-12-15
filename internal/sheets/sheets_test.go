package sheets

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const createReply = "Here is your budget.\n\n```sheet\nFile: Monthly Budget.xlsx\n### Sheet \"Budget\"\n" +
	"|   | A | B | C |\n|---|---|---|---|\n" +
	"| 1 | Item | Monthly Cost | Yearly Cost |\n" +
	"| 2 | Rent | $1,200 | =B2*12 |\n" +
	"| 3 | Food | $400.50 | =b3*12 |\n" +
	"| 4 | Phone | 15% | =sum(b4) |\n" +
	"| 5 | **Total** | =SUM(B2:B3) | =SUMM(C2:C3) |\n```\nDone."

func TestCreateEditRoundTrip(t *testing.T) {
	dir := t.TempDir()
	blocks := FindBlocks(createReply)
	if len(blocks) != 1 || blocks[0].FileName != "Monthly Budget.xlsx" {
		t.Fatalf("blocks: %+v", blocks)
	}
	res, err := Apply(blocks, "", dir, "Spreadsheet")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(res.Path) != "Monthly Budget.xlsx" {
		t.Fatalf("name %s", res.Path)
	}
	f, _ := excelize.OpenFile(res.Path)
	if got, _ := f.GetSheetList(), 0; got[0] != "Budget" {
		t.Fatalf("sheets %v", got)
	}
	v, _ := f.GetCellValue("Budget", "B2")
	if v != "$1,200.00" {
		t.Errorf("B2 formatted = %q", v)
	}
	fm, _ := f.GetCellFormula("Budget", "C3")
	if fm != "B3*12" {
		t.Errorf("C3 formula = %q", fm)
	}
	calc, _ := f.CalcCellValue("Budget", "B5")
	if !strings.Contains(calc, "1600.5") && !strings.Contains(calc, "1,600.50") {
		t.Errorf("B5 calc = %q", calc)
	}
	f.Close()

	// The misspelled SUMM must be reported for automatic repair.
	if len(res.Issues) != 1 || res.Issues[0].Cell != "C5" {
		t.Fatalf("issues = %+v", res.Issues)
	}
	fix := FindBlocks("```sheet\nSet C5 = =SUM(C2:C3)\n```")
	res2, err := ApplyTo(res.Path, fix)
	if err != nil || len(res2.Issues) != 0 {
		t.Fatalf("repair: %v %+v", err, res2.Issues)
	}

	// Intake shows column letters, row numbers and formulas with values.
	md, _, err := ToMarkdown(res.Path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "| 5 | Total | =SUM(B2:B3) → ") {
		t.Errorf("markdown:\n%s", md)
	}

	// Edit: change one row, add a row, keep the rest untouched.
	edit := "```sheet\nFile: Monthly Budget.xlsx\n### Sheet \"Budget\"\n|   | A | B | C |\n|---|---|---|---|\n" +
		"| 3 | Groceries | $450 | =B3*12 |\n| 6 | Gym | $40 | =B6*12 |\n```"
	res3, err := Apply(FindBlocks(edit), res.Path, dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	if res3.Created || filepath.Base(res3.Path) != "Monthly Budget (v2).xlsx" {
		t.Fatalf("edit result %+v", res3)
	}
	f3, _ := excelize.OpenFile(res3.Path)
	defer f3.Close()
	a3, _ := f3.GetCellValue("Budget", "A3")
	b2, _ := f3.GetCellValue("Budget", "B2")
	b6, _ := f3.GetCellValue("Budget", "B6")
	if a3 != "Groceries" || b2 != "$1,200.00" || b6 != "$40.00" {
		t.Errorf("after edit A3=%q B2=%q B6=%q", a3, b2, b6)
	}
}

func TestParseValue(t *testing.T) {
	cases := map[string]string{
		"$1,200.50": "number", "15%": "number", "02134": "text", "2026-01-15": "date",
		"=sum(a1:a3)": "formula", "SUM(A1:A3)": "formula", "hello": "text", "(1,000)": "number",
		"TRUE": "bool", "1/31/2026": "date", "555-1234": "text", "12,50 €": "number",
	}
	for in, want := range cases {
		if got := ParseValue(in).Kind; got != want {
			t.Errorf("%q => %s, want %s", in, got, want)
		}
	}
	if f := CleanFormula("=sum(b2:b3"); f != "=SUM(B2:B3)" {
		t.Errorf("clean = %s", f)
	}
}

func TestTableWithoutLetters(t *testing.T) {
	b := FindBlocks("```xlsx\n## Contacts\n| Name | Phone | Zip |\n|---|---|---|\n| Ann | 555-1234 | 02134 |\n| Bo | 555-9876 | 10001 |\n```")
	res, err := Apply(b, "", t.TempDir(), "Contacts")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := excelize.OpenFile(res.Path)
	defer f.Close()
	z, _ := f.GetCellValue("Contacts", "C2")
	if z != "02134" {
		t.Errorf("zip lost leading zero: %q", z)
	}
}
