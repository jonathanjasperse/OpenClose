package chat

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"openclose/internal/search"
)

var (
	citeAny    = regexp.MustCompile(`[\[【]\s*(?:(?:source|ref|cite)s?\s*:?\s*)?(\d{1,2}(?:\s*[,;&]\s*\d{1,2})*)\s*[\]】]`)
	citeSingle = regexp.MustCompile(`\[(\d{1,2})\]`)
	codeFence  = regexp.MustCompile("(?s)```.*?```")
)

// fixCitations normalizes citation styles ("[1, 2]", "【1】", "[Source 3]")
// to [1][2], drops numbers that don't match a source, and — if the model
// forgot to cite at all — attaches each paragraph to the source it draws on,
// so every web answer is directly cited.
func fixCitations(content string, sources []search.Result) string {
	n := len(sources)
	if n == 0 {
		return content
	}
	content = citeAny.ReplaceAllStringFunc(content, func(m string) string {
		inner := citeAny.FindStringSubmatch(m)[1]
		var out strings.Builder
		for _, p := range regexp.MustCompile(`\d+`).FindAllString(inner, -1) {
			k, _ := strconv.Atoi(p)
			if k >= 1 && k <= n {
				out.WriteString("[" + p + "]")
			}
		}
		return out.String()
	})
	if citeSingle.MatchString(codeFence.ReplaceAllString(content, "")) {
		return content
	}
	return autoCite(content, sources)
}

func autoCite(content string, sources []search.Result) string {
	srcTerms := make([]map[string]bool, len(sources))
	df := map[string]int{}
	for i, s := range sources {
		srcTerms[i] = map[string]bool{}
		for _, t := range words(s.Title + " " + s.Snippet + " " + s.Content) {
			if !srcTerms[i][t] {
				srcTerms[i][t] = true
				df[t]++
			}
		}
	}
	paras := strings.Split(content, "\n\n")
	cited := false
	inFence := false
	bestOverall, bestOverallScore := 0, 0.0
	for pi, p := range paras {
		trim := strings.TrimSpace(p)
		if strings.Count(trim, "```")%2 == 1 {
			inFence = !inFence
		}
		if inFence || strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "|") || len(strings.Fields(trim)) < 8 {
			continue
		}
		pw := words(trim)
		best, bestScore := -1, 0.0
		for i := range sources {
			score := 0.0
			seen := map[string]bool{}
			for _, t := range pw {
				if seen[t] || !srcTerms[i][t] {
					continue
				}
				seen[t] = true
				score += 1.0 / float64(df[t]) // rarer shared words count more
			}
			if score > bestScore {
				best, bestScore = i, score
			}
		}
		if bestScore > bestOverallScore {
			bestOverall, bestOverallScore = best, bestScore
		}
		if best >= 0 && bestScore >= 2.0 {
			paras[pi] = appendCite(p, best+1)
			cited = true
		}
	}
	if !cited {
		for pi, p := range paras {
			if strings.TrimSpace(p) != "" && !strings.HasPrefix(strings.TrimSpace(p), "```") {
				paras[pi] = appendCite(p, bestOverall+1)
				break
			}
		}
	}
	return strings.Join(paras, "\n\n")
}

func appendCite(p string, n int) string {
	trimmed := strings.TrimRightFunc(p, unicode.IsSpace)
	return trimmed + " [" + strconv.Itoa(n) + "]" + p[len(trimmed):]
}

func words(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := f[:0]
	for _, w := range f {
		if len(w) > 3 && !commonWords[w] {
			out = append(out, w)
		}
	}
	return out
}

var commonWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`this that these those with from have have been were they them their there what which when where
		will would could should about into also more most some such than then very just like over only other your
		year years time many much make made does doing being here each both after before while because between`) {
		commonWords[w] = true
	}
}

// sourcesPrompt formats web results for models that can't call tools: the
// app searches first and adds the results to the user's message.
func sourcesPrompt(results []search.Result) string {
	var b strings.Builder
	b.WriteString("Web search results:\n")
	writeResults(&b, results, 1)
	b.WriteString("\nUse these results to answer. After every fact you take from them, cite the result number in square brackets, like [1] or [2][3]. Only cite numbers listed above. If the results don't answer the question, say so and answer as best you can.\n")
	return b.String()
}
