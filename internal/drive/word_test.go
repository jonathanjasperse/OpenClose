package drive

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openclose/internal/docs"
	"openclose/internal/sheets"
)

func cell(at, text string) sheets.Edit { return sheets.Edit{Cell: at, Text: text} }

// sample is a document with the things that are easy to lose.
const sampleBody = `<w:p w14:paraId="1"><w:pPr><w:pStyle w:val="berschrift1"/></w:pPr><w:bookmarkStart w:id="0" w:name="_Toc1"/><w:r w:rsidR="1"><w:t>Trip </w:t></w:r><w:r w:rsidR="2"><w:t>plan</w:t></w:r><w:bookmarkEnd w:id="0"/></w:p>
<w:p><w:pPr><w:spacing w:after="0"/><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="Georgia"/><w:color w:val="FF0000"/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve">Red &amp; big </w:t></w:r><w:r><w:rPr><w:b/><w:sz w:val="28"/></w:rPr><w:t>bold</w:t></w:r><w:hyperlink r:id="rId5"><w:r><w:t>site</w:t></w:r></w:hyperlink></w:p>
<w:p><w:r><w:drawing><a:blip r:embed="rId4"/></w:drawing></w:r></w:p>
<w:p><w:pPr><w:pStyle w:val="Listenabsatz"/><w:numPr><w:ilvl w:val="1"/><w:numId w:val="7"/></w:numPr></w:pPr><w:r><w:t>Tent</w:t><w:tab/><w:t>1</w:t></w:r></w:p>
<w:tbl><w:tblPr><w:tblW w:w="5000"/></w:tblPr><w:tr><w:tc><w:tcPr><w:shd w:fill="EEEEEE"/></w:tcPr><w:p><w:r><w:t>Day</w:t></w:r></w:p></w:tc><w:tc><w:p><w:pPr><w:jc w:val="right"/></w:pPr><w:r><w:rPr><w:i/></w:rPr><w:t>1</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:t>Note</w:t></w:r><w:r><w:footnoteReference w:id="2"/></w:r></w:p>
<w:sdt><w:sdtContent><w:p><w:r><w:t>Contents</w:t></w:r></w:p></w:sdtContent></w:sdt>
<w:p><w:pPr><w:sectPr><w:pgSz w:w="1"/></w:sectPr></w:pPr><w:r><w:t>End of part</w:t></w:r></w:p>`

func sample(t *testing.T) string {
	t.Helper()
	const w = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`},
		{"word/document.xml", `<?xml version="1.0"?><w:document ` + w + ` xmlns:r="r" xmlns:a="a" xmlns:w14="w14"><w:body>` + sampleBody + `<w:sectPr><w:pgSz w:w="12240"/></w:sectPr></w:body></w:document>`},
		{"word/styles.xml", `<w:styles ` + w + `><w:style w:type="paragraph" w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style></w:styles>`},
		{"word/numbering.xml", `<w:numbering ` + w + `><w:abstractNum w:abstractNumId="3"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum><w:num w:numId="7"><w:abstractNumId w:val="3"/></w:num></w:numbering>`},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="p"><Relationship Id="rId4" Type="x/image" Target="media/image1.png"/><Relationship Id="rId5" Type="x/hyperlink" Target="https://example.com" TargetMode="External"/></Relationships>`},
		{"word/media/image1.png", "PNG"},
		{"word/footnotes.xml", "<notes/>"},
	} {
		if err := putPart(z, f[0], []byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func wordXML(t *testing.T, file, part string) string {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	b, err := readPart(&z.Reader, part, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWordKeepsWhatItDoesNotEdit(t *testing.T) {
	d, dir := open(t, map[string]string{"trip.docx": sample(t)})
	file := filepath.Join(dir, "trip.docx")
	page := must[Page](t)(d.Page("trip.docx", "", 0))
	b := page.Blocks
	if page.Shape != "word" || len(b) != 8 {
		t.Fatalf("%+v", page)
	}
	if b[0].Kind != "h1" || len(b[0].Runs) != 1 || b[0].Runs[0].Text != "Trip plan" || b[1].Align != "center" || len(b[1].Runs) != 3 || !b[1].Runs[1].B || b[1].Runs[2].Link != "rId5" {
		t.Fatalf("%+v", b[:2])
	}
	if !b[2].Fixed || len(b[2].Pictures) != 1 || b[2].Pictures[0] != "word/media/image1.png" || b[3].Kind != "li" || b[3].Level != 1 || b[3].Runs[0].Text != "Tent\t1" {
		t.Fatalf("%+v", b[2:4])
	}
	if b[4].Kind != "table" || b[4].Rows[0][1][0].Runs[0].Text != "1" || !b[5].Fixed || b[5].Runs[0].Text != "Note" || !b[6].Fixed || b[6].Runs[0].Text != "Contents" || b[7].Fixed {
		t.Fatalf("%+v", b[4:])
	}
	if pic, err := d.Picture("trip.docx", b[2].Pictures[0]); err != nil || string(pic) != "PNG" {
		t.Fatal(err)
	}
	if _, err := d.Picture("trip.docx", "[Content_Types].xml"); err == nil {
		t.Fatal("gave away another part")
	}

	same := func() (out []Block) {
		for _, x := range b {
			out = append(out, Block{ID: x.ID, Same: true})
		}
		return
	}
	save := func(blocks []Block) string {
		t.Helper()
		page := must[Page](t)(d.Page("trip.docx", "", 0))
		s := must[Saved](t)(d.Save(Save{Path: "trip.docx", Rev: page.Rev, Blocks: blocks}))
		if s.Changed {
			t.Fatal("changed")
		}
		return wordXML(t, file, wordMain)
	}
	before := wordXML(t, file, wordMain)
	squeeze := func(s string) string { return strings.ReplaceAll(s, ">\n<", "><") }
	if got := save(same()); squeeze(got) != squeeze(before) {
		t.Fatalf("an empty edit changed the document:\n%s", got)
	}

	edit := same()
	// One word in the middle paragraph, and bold on another.
	edit[1] = Block{ID: b[1].ID, Kind: "p", Runs: []Run{{Text: "Red & <blue> ", Font: b[1].Runs[0].Font}, {Text: "bold", Font: b[1].Runs[1].Font, B: true}, {Text: " new", Font: b[1].Runs[0].Font, B: true, U: true}, b[1].Runs[2]}}
	edit[4] = Block{ID: b[4].ID, Cells: []Block{{ID: b[4].Rows[0][1][0].ID, Runs: []Run{{Text: "2\n3", Font: b[4].Rows[0][1][0].Runs[0].Font, I: true}}}}}
	// The last paragraph is split in two, and its section stays with the first.
	edit[7] = Block{ID: b[7].ID, Kind: "p", Runs: []Run{{Text: "End of"}}}
	edit = append(edit, Block{Like: b[7].ID, Kind: "p", Runs: []Run{{Text: "part"}}}, Block{Kind: "ol", Runs: []Run{{Text: "First"}}}, Block{Kind: "ol", Runs: []Run{{Text: "Second"}}}, Block{Kind: "h2", Runs: []Run{{Text: "More"}}})
	got := save(edit)
	for _, want := range []string{
		`<w:p><w:pPr><w:spacing w:after="0"/><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="Georgia"/><w:color w:val="FF0000"/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve">Red &amp; &lt;blue&gt; </w:t></w:r><w:r><w:rPr><w:b/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve">bold</w:t></w:r><w:r><w:rPr><w:rFonts w:ascii="Georgia"/><w:b/><w:u w:val="single"/><w:color w:val="FF0000"/><w:sz w:val="28"/></w:rPr><w:t xml:space="preserve"> new</w:t></w:r><w:hyperlink r:id="rId5"><w:r><w:t xml:space="preserve">site</w:t></w:r></w:hyperlink></w:p>`,
		`<w:tcPr><w:shd w:fill="EEEEEE"/></w:tcPr><w:p><w:r><w:t>Day</w:t></w:r></w:p>`,
		`<w:pPr><w:jc w:val="right"/></w:pPr><w:r><w:rPr><w:i/></w:rPr><w:t xml:space="preserve">2</w:t><w:br/><w:t xml:space="preserve">3</w:t></w:r>`,
		`<w:drawing><a:blip r:embed="rId4"/></w:drawing>`, `<w:footnoteReference w:id="2"/>`, `w:name="_Toc1"`,
		`<w:t xml:space="preserve">End of</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">part</w:t></w:r></w:p>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s\nin %s", want, got)
		}
	}
	if strings.Count(got, `<w:pgSz w:w="1"/>`) != 1 {
		t.Error("the section was copied")
	}
	if strings.Count(got, `<w:numId w:val="8"/>`) != 2 {
		t.Error("the two numbered lines aren't in one new list", got)
	}
	if s := wordXML(t, file, wordStyles); !strings.Contains(s, `w:styleId="Heading2"`) || !strings.Contains(s, "berschrift1") {
		t.Error(s)
	}
	if wordXML(t, file, "word/footnotes.xml") != "<notes/>" || wordXML(t, file, "word/media/image1.png") != "PNG" {
		t.Error("lost another part")
	}
	again := must[Page](t)(d.Page("trip.docx", "", 0)).Blocks
	if len(again) != 12 || again[9].Kind != "ol" || again[11].Kind != "h2" || again[8].Runs[0].Text != "part" {
		t.Fatalf("%+v", again)
	}
	for _, bad := range [][]Block{{{ID: 99, Same: true}}, {{ID: b[4].Rows[0][0][0].ID, Same: true}}, {{ID: b[4].ID, Cells: []Block{{ID: 1}}}}} {
		page := must[Page](t)(d.Page("trip.docx", "", 0))
		if _, err := d.Save(Save{Path: "trip.docx", Rev: page.Rev, Blocks: bad}); err == nil {
			t.Error("accepted", bad)
		}
	}
	if v := must[Details](t)(d.Details("trip.docx")).Versions; len(v) != 2 {
		t.Fatal(v)
	}
}

func TestNewWord(t *testing.T) {
	d, dir := open(t, map[string]string{"old.rtf": `{\rtf1 Hello\par there}`})
	it := must[Item](t)(d.NewFile("", "Plan", "document"))
	page := must[Page](t)(d.Page(it.Path, "", 0))
	if page.Shape != "word" || len(page.Blocks) != 1 {
		t.Fatalf("%+v", page)
	}
	blocks := []Block{{Kind: "title", Runs: []Run{{Text: "Plan"}}}, {Kind: "li", Runs: []Run{{Text: "a", B: true}}}, {Kind: "li", Level: 1, Runs: []Run{{Text: "b"}}}, {Kind: "p", Runs: []Run{{Text: "end"}}}}
	must[Saved](t)(d.Save(Save{Path: it.Path, Rev: page.Rev, Blocks: blocks}))
	page = must[Page](t)(d.Page(it.Path, "", 0))
	got, _ := json.Marshal(page.Blocks)
	if string(got) != `[{"id":1,"kind":"title","runs":[{"text":"Plan"}]},{"id":2,"kind":"li","runs":[{"text":"a","font":1,"b":true}]},{"id":3,"kind":"li","level":1,"runs":[{"text":"b"}]},{"id":4,"kind":"p","runs":[{"text":"end"}]}]` {
		t.Fatal(string(got))
	}
	// The rest of the app reads it too.
	if text, err := docs.ExtractText(filepath.Join(dir, "Plan.docx")); err != nil || !strings.Contains(text, "end") {
		t.Fatal(text, err)
	}
	page = must[Page](t)(d.Page("old.rtf", "", 0))
	if !page.ReadOnly || !page.Convert || !strings.Contains(page.Text, "there") {
		t.Fatalf("%+v", page)
	}
	it = must[Item](t)(d.Convert("old.rtf"))
	if page = must[Page](t)(d.Page(it.Path, "", 0)); it.Path != "old.docx" || page.Shape != "word" || page.ReadOnly {
		t.Fatalf("%+v %+v", it, page)
	}
	if keep := os.Getenv("OPENCLOSE_KEEP_WORD"); keep != "" { // to open in Word by hand
		b, _ := os.ReadFile(filepath.Join(dir, "Plan.docx"))
		_ = os.WriteFile(keep, b, 0o644)
	}
}

// A paragraph with a picture or a footnote is kept even from an edit that
// tries to change it.
func TestWordRefusesToEditWhatItCannotShow(t *testing.T) {
	before := sample(t)
	d, dir := open(t, map[string]string{"a.docx": before})
	page, err := d.Page("a.docx", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	tried := 0
	for i := range page.Blocks {
		if !page.Blocks[i].Fixed {
			continue
		}
		tried++
		blocks := append([]Block{}, page.Blocks...)
		for j := range blocks {
			blocks[j].Same = j != i
		}
		if _, err := d.Save(Save{Path: "a.docx", Rev: page.Rev, Blocks: blocks}); err == nil {
			t.Error("changed", page.Blocks[i])
		}
	}
	if tried == 0 || content(t, dir, "a.docx") != before {
		t.Fatal("the file changed", tried)
	}
}
