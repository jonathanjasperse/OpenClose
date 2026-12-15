package docs

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the and or but if of to in on at by for with from as is are was were be been
		this that these those it its i me my we our you your he she they them their what which who whom how why when where
		do does did can could should would will shall may might must not no yes please tell about summarize summary explain
		give show find list make write file document attached attachment page pages`) {
		stopwords[w] = true
	}
}

func terms(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := f[:0]
	for _, w := range f {
		if len(w) > 1 && !stopwords[w] {
			out = append(out, w)
		}
	}
	return out
}

// FitToBudget returns the whole text if it fits, otherwise the parts most
// relevant to the question (always including the beginning), in reading
// order. This lets small models work with long PDFs and contracts.
func FitToBudget(text, question string, budget int) (string, bool) {
	if len(text) <= budget {
		return text, false
	}
	chunks := chunk(text, 1400)
	q := terms(question)
	if len(q) == 0 || len(chunks) < 3 {
		return cut(text, budget), true
	}
	// BM25 scoring.
	df := map[string]int{}
	toks := make([][]string, len(chunks))
	avg := 0.0
	for i, c := range chunks {
		toks[i] = terms(c)
		avg += float64(len(toks[i]))
		seen := map[string]bool{}
		for _, t := range toks[i] {
			if !seen[t] {
				df[t]++
				seen[t] = true
			}
		}
	}
	avg /= float64(len(chunks))
	n := float64(len(chunks))
	type scored struct {
		i int
		s float64
	}
	var sc []scored
	for i := range chunks {
		tf := map[string]int{}
		for _, t := range toks[i] {
			tf[t]++
		}
		s := 0.0
		for _, t := range q {
			f := float64(tf[t])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[t])+0.5)/(float64(df[t])+0.5))
			s += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(len(toks[i]))/avg))
		}
		sc = append(sc, scored{i, s})
	}
	sort.Slice(sc, func(a, b int) bool { return sc[a].s > sc[b].s })
	keep := map[int]bool{0: true}
	used := len(chunks[0])
	for _, s := range sc {
		if used+len(chunks[s.i]) > budget {
			continue
		}
		if s.s <= 0 && len(keep) > 1 {
			break
		}
		keep[s.i] = true
		used += len(chunks[s.i])
	}
	var b strings.Builder
	last := -1
	for i := range chunks {
		if !keep[i] {
			continue
		}
		if last >= 0 && i != last+1 {
			b.WriteString("\n[…]\n")
		}
		b.WriteString(chunks[i])
		last = i
	}
	if last < len(chunks)-1 {
		b.WriteString("\n[…]")
	}
	return b.String(), true
}

func chunk(text string, size int) []string {
	paras := strings.Split(text, "\n")
	var out []string
	var cur strings.Builder
	for _, p := range paras {
		if cur.Len()+len(p) > size && cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
		for len(p) > size*2 { // very long paragraph
			out = append(out, p[:size])
			p = p[size:]
		}
		cur.WriteString(p)
		cur.WriteString("\n")
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n[…]"
}
