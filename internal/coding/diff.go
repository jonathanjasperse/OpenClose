package coding

import (
	"fmt"
	"strings"

	"openclose/internal/store"
)

// Limits for what the chat keeps of each change. The line counts always
// cover the whole change; only the displayed diff is shortened.
const (
	diffContext  = 3         // unchanged lines shown around each change
	diffMaxLines = 600       // diff lines kept for display
	diffMaxWidth = 400       // characters kept per line
	diffMaxCells = 1_000_000 // larger differing regions are shown as replaced outright
)

// op is one line of a diff: kept (' '), removed ('-') or added ('+').
type op struct {
	kind byte
	text string
}

// describe summarizes a change to one file for the chat.
func describe(path, kind, before, after string) *store.Change {
	ops := diffOps(splitLines(before), splitLines(after))
	c := &store.Change{Path: path, Kind: kind}
	for _, p := range ops {
		switch p.kind {
		case '+':
			c.Added++
		case '-':
			c.Removed++
		}
	}
	c.Diff, c.Clipped = unified(ops)
	return c
}

// splitLines splits text into lines without their endings. A final newline
// does not start another line, and Windows line endings count as one.
func splitLines(text string) []string {
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// diffOps lists the lines of a and b in order, marking each kept, removed or
// added. Edits usually touch a small region, so the shared start and end are
// matched first and only the middle is compared line by line.
func diffOps(a, b []string) []op {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ops := make([]op, 0, len(a)+len(b)-pre-suf)
	for _, l := range a[:pre] {
		ops = append(ops, op{' ', l})
	}
	ops = append(ops, middle(a[pre:len(a)-suf], b[pre:len(b)-suf])...)
	for _, l := range a[len(a)-suf:] {
		ops = append(ops, op{' ', l})
	}
	return ops
}

// middle compares the differing region using a longest-common-subsequence
// table, or shows it as removed then added when the table would be too big.
func middle(a, b []string) []op {
	n, m := len(a), len(b)
	ops := make([]op, 0, n+m)
	if n == 0 || m == 0 || n*m > diffMaxCells {
		for _, l := range a {
			ops = append(ops, op{'-', l})
		}
		for _, l := range b {
			ops = append(ops, op{'+', l})
		}
		return ops
	}
	// lcs[i*w+j] is the longest common run of a[i:] and b[j:].
	w := m + 1
	lcs := make([]int32, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
			} else {
				lcs[i*w+j] = max(lcs[(i+1)*w+j], lcs[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, op{' ', a[i]})
			i++
			j++
		case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
			ops = append(ops, op{'-', a[i]})
			i++
		default:
			ops = append(ops, op{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, op{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, op{'+', b[j]})
	}
	return ops
}

// unified renders ops as unified-diff hunks with a few unchanged lines around
// each change. It stops after diffMaxLines lines and reports whether it did.
func unified(ops []op) (string, bool) {
	// Line numbers in the old and new file just before each op.
	oldAt, newAt := make([]int, len(ops)+1), make([]int, len(ops)+1)
	o, n := 1, 1
	for i, p := range ops {
		oldAt[i], newAt[i] = o, n
		if p.kind != '+' {
			o++
		}
		if p.kind != '-' {
			n++
		}
	}
	oldAt[len(ops)], newAt[len(ops)] = o, n

	var b strings.Builder
	shown := 0
	for i := 0; i < len(ops); {
		for i < len(ops) && ops[i].kind == ' ' {
			i++
		}
		if i == len(ops) {
			break
		}
		start, end := max(0, i-diffContext), i
		// Grow the hunk while the next change is close enough to share context.
		for {
			for end < len(ops) && ops[end].kind != ' ' {
				end++
			}
			next := end
			for next < len(ops) && ops[next].kind == ' ' {
				next++
			}
			if next == len(ops) || next-end > 2*diffContext {
				end = min(len(ops), end+diffContext)
				break
			}
			end = next
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldAt[start], oldAt[end]-oldAt[start], newAt[start], newAt[end]-newAt[start])
		for _, p := range ops[start:end] {
			if shown == diffMaxLines {
				return b.String(), true
			}
			b.WriteByte(p.kind)
			b.WriteString(clipLine(p.text))
			b.WriteByte('\n')
			shown++
		}
		i = end
	}
	return b.String(), false
}

func clipLine(t string) string {
	if len(t) <= diffMaxWidth {
		return t
	}
	return strings.ToValidUTF8(t[:diffMaxWidth], "") + "…"
}
