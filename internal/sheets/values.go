package sheets

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Value is a parsed cell value with the formatting it implies.
type Value struct {
	Kind    string // empty, text, number, bool, date, formula
	Text    string
	Number  float64
	Bool    bool
	Time    time.Time
	Formula string
	NumFmt  string // currency:$, percent, percent1, date, datetime, time, thousands, decimal2, integer
	Bold    bool
}

var (
	reCurrencyPre  = regexp.MustCompile(`^(-)?\s*([$€£¥₹])\s*(-)?\s*([\d,]*\.?\d+)\s*$`)
	reCurrencyPost = regexp.MustCompile(`^(-)?\s*([\d.,]*\d)\s*([€£¥]|USD|EUR|GBP|dollars?)\s*$`)
	rePercent      = regexp.MustCompile(`^(-?[\d,]*\.?\d+)\s*%$`)
	reNumber       = regexp.MustCompile(`^-?(\d{1,3}(,\d{3})+|\d+)?(\.\d+)?$`)
	reAccounting   = regexp.MustCompile(`^\(\s*[$€£]?\s*([\d,]*\.?\d+)\s*\)$`)
	reFuncCall     = regexp.MustCompile(`^(SUM|AVERAGE|AVG|MIN|MAX|COUNT|COUNTA|COUNTIF|COUNTIFS|SUMIF|SUMIFS|IF|IFS|ROUND|VLOOKUP|XLOOKUP|INDEX|MATCH|TODAY|NOW|CONCAT|CONCATENATE|TEXT|AVERAGEIF|PRODUCT|ABS|IFERROR|AND|OR|NETWORKDAYS|DATEDIF|EDATE|PMT|LEN|UPPER|LOWER|PROPER|TRIM|LEFT|RIGHT|MID)\s*\(.*\)$`)
	reFuncName     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9._]*)\s*\(`)
	reLeadingZero  = regexp.MustCompile(`^0\d+$`)
)

var dateLayouts = []struct {
	layout string
	fmt    string
}{
	{"2006-01-02", "date"}, {"2006-1-2", "date"}, {"2006/01/02", "date"},
	{"1/2/2006", "date"}, {"01/02/2006", "date"}, {"1-2-2006", "date"},
	{"Jan 2, 2006", "date"}, {"January 2, 2006", "date"}, {"2 Jan 2006", "date"}, {"2 January 2006", "date"},
	{"Jan 2 2006", "date"}, {"Mon, Jan 2, 2006", "date"}, {"Monday, January 2, 2006", "date"},
	{"2006-01-02 15:04", "datetime"}, {"2006-01-02 15:04:05", "datetime"}, {"2006-01-02T15:04:05", "datetime"},
	{"1/2/2006 15:04", "datetime"}, {"1/2/2006 3:04 PM", "datetime"},
	{"3:04 PM", "time"}, {"3:04PM", "time"}, {"15:04", "time"}, {"3 PM", "time"},
	{"Jan 2006", "month"}, {"January 2006", "month"},
}

// ParseValue turns the text a model wrote in a cell into a typed value.
func ParseValue(raw string) Value {
	s := strings.TrimSpace(raw)
	v := Value{}
	// **bold**
	if strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**") && len(s) > 4 {
		v.Bold = true
		s = strings.TrimSpace(s[2 : len(s)-2])
	} else if strings.HasPrefix(s, "__") && strings.HasSuffix(s, "__") && len(s) > 4 {
		v.Bold = true
		s = strings.TrimSpace(s[2 : len(s)-2])
	}
	s = strings.Trim(s, "`")
	if len(s) > 2 && ((s[0] == '*' && s[len(s)-1] == '*') || (s[0] == '_' && s[len(s)-1] == '_')) {
		s = s[1 : len(s)-1]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		v.Kind = "empty"
		return v
	}
	// Forced text with a leading apostrophe.
	if strings.HasPrefix(s, "'") && len(s) > 1 {
		v.Kind, v.Text = "text", s[1:]
		return v
	}
	if strings.HasPrefix(s, "=") || reFuncCall.MatchString(strings.ToUpper(s)) {
		v.Kind = "formula"
		v.Formula = CleanFormula(s)
		return v
	}
	switch strings.ToUpper(s) {
	case "TRUE":
		v.Kind, v.Bool = "bool", true
		return v
	case "FALSE":
		v.Kind, v.Bool = "bool", false
		return v
	}
	if reLeadingZero.MatchString(s) { // ZIP codes, IDs: keep as typed
		v.Kind, v.Text = "text", s
		return v
	}
	if m := reCurrencyPre.FindStringSubmatch(s); m != nil {
		n, err := strconv.ParseFloat(strings.ReplaceAll(m[4], ",", ""), 64)
		if err == nil {
			if m[1] == "-" || m[3] == "-" {
				n = -n
			}
			v.Kind, v.Number, v.NumFmt = "number", n, "currency:"+m[2]
			return v
		}
	}
	if m := reCurrencyPost.FindStringSubmatch(s); m != nil {
		num := m[2]
		sym := m[3]
		if sym == "€" && strings.Count(num, ",") == 1 && !strings.Contains(num, ".") {
			num = strings.Replace(num, ",", ".", 1) // 12,50 €
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
		if err == nil {
			if m[1] == "-" {
				n = -n
			}
			switch strings.ToUpper(sym) {
			case "USD", "DOLLAR", "DOLLARS":
				sym = "$"
			case "EUR":
				sym = "€"
			case "GBP":
				sym = "£"
			}
			v.Kind, v.Number, v.NumFmt = "number", n, "currency:"+sym
			return v
		}
	}
	if m := reAccounting.FindStringSubmatch(s); m != nil {
		if n, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64); err == nil {
			v.Kind, v.Number = "number", -n
			if strings.ContainsAny(s, "$€£") {
				v.NumFmt = "currency:$"
			}
			return v
		}
	}
	if m := rePercent.FindStringSubmatch(s); m != nil {
		if n, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64); err == nil {
			v.Kind, v.Number, v.NumFmt = "number", n/100, "percent"
			if strings.Contains(m[1], ".") {
				v.NumFmt = "percent1"
			}
			return v
		}
	}
	if reNumber.MatchString(s) && s != "-" && s != "." {
		if n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64); err == nil {
			v.Kind, v.Number = "number", n
			if strings.Contains(s, ",") {
				v.NumFmt = "thousands"
			}
			return v
		}
	}
	if t, f, ok := parseDate(s); ok {
		v.Kind, v.Time, v.NumFmt = "date", t, f
		return v
	}
	v.Kind, v.Text = "text", s
	return v
}

func parseDate(s string) (time.Time, string, bool) {
	if len(s) < 3 || len(s) > 40 {
		return time.Time{}, "", false
	}
	for _, l := range dateLayouts {
		if t, err := time.Parse(l.layout, s); err == nil {
			if l.fmt == "time" {
				t = time.Date(1899, 12, 30, t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
			}
			return t, l.fmt, true
		}
	}
	// Day-first dates like 31/01/2026.
	if t, err := time.Parse("2/1/2006", s); err == nil && t.Day() > 12 {
		return t, "date", true
	}
	return time.Time{}, "", false
}

// CleanFormula fixes common small-model formula slips.
func CleanFormula(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " → "); i > 0 {
		s = s[:i] // computed value copied from the intake view
	}
	if i := strings.Index(s, "→"); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	s = strings.TrimPrefix(s, "=")
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	s = strings.NewReplacer("−", "-", "×", "*", "÷", "/", "“", `"`, "”", `"`, "‘", "'", "’", "'").Replace(s)
	s = reFuncName.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSpace(strings.TrimSuffix(m, "("))
		up := strings.ToUpper(name)
		if up == "AVG" {
			up = "AVERAGE"
		}
		return up + "("
	})
	// Cell references in upper case (b2 -> B2), outside of quoted strings.
	var out strings.Builder
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			inStr = !inStr
		}
		if !inStr && c >= 'a' && c <= 'z' && (i == 0 || !isIdent(s[i-1])) {
			j := i
			for j < len(s) && j-i < 3 && s[j] >= 'a' && s[j] <= 'z' {
				j++
			}
			if j < len(s) && s[j] >= '0' && s[j] <= '9' {
				out.WriteString(strings.ToUpper(s[i:j]))
				i = j - 1
				continue
			}
		}
		out.WriteByte(c)
	}
	s = out.String()
	// Balance parentheses.
	if d := strings.Count(s, "(") - strings.Count(s, ")"); d > 0 {
		s += strings.Repeat(")", d)
	}
	return "=" + s
}

func isIdent(c byte) bool {
	return c == '_' || c == '.' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func parseNumberLoose(s string) (float64, bool) {
	v := ParseValue(s)
	if v.Kind == "number" {
		return v.Number, true
	}
	return 0, false
}
