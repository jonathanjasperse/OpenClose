package chat

import (
	"strings"
	"testing"
)

// stream feeds text in pieces of n bytes, as the engine sends it, and
// returns what was shown and whether a call was cut.
func stream(text string, n int) (string, bool) {
	c := &callCut{}
	var out strings.Builder
	for i := 0; i < len(text); i += n {
		out.WriteString(c.feed(text[i:min(i+n, len(text))]))
	}
	out.WriteString(c.flush())
	return out.String(), c.cut
}

func TestCallsWrittenAsTextAreHidden(t *testing.T) {
	// What a reply that had used all its steps saved, word for word.
	said := "Not yet — I was still locating the exact rule. Let me read it now and make the change.\n\n"
	call := "<tool_call>\n<function=search_files>\n<parameter=path>\n1/frontend/src/styles/app.css\n</parameter>\n<parameter=query>\n.thread\n</parameter>\n</function>\n</tool_call>"
	cases := []struct {
		text, shown string
		cut         bool
	}{
		{said + call, said, true},
		{said + "  <function=read_file>\n<parameter=path>\na.go\n</parameter>\n</function>", said, true},
		{"Done.\n[TOOL_CALLS][{\"name\":\"read_file\"}]", "Done.\n", true},
		{call, "", true},
		// Talking about the tags is not a call.
		{"The model wrote `<tool_call>` as text.\nIt also wrote <function=x> mid-line.", "", false},
		{"Like this:\n```\n<tool_call>\n{}\n</tool_call>\n```\nThat's all.", "", false},
		{"<div>Markup</div>\n<tool_\n<tool", "", false},
		{"Plain answer with no calls.", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		want := c.shown
		if !c.cut {
			want = c.text
		}
		for _, n := range []int{1, 2, 3, 7, 64, len(c.text) + 1} {
			got, cut := stream(c.text, n)
			if got != want || cut != c.cut {
				t.Fatalf("pieces of %d: %q\ngot  %q %v\nwant %q %v", n, c.text, got, cut, want, c.cut)
			}
		}
	}
}

func TestOldRepliesLoseTheirCalls(t *testing.T) {
	saved := "Let me check.\n\n<tool_call>\n<function=search_files>\n</function>\n</tool_call>"
	if got := withoutCalls(saved); got != "Let me check." {
		t.Fatalf("%q", got)
	}
	plain := "Changed the colour.\n"
	if got := withoutCalls(plain); got != plain {
		t.Fatalf("%q", got)
	}
}

func TestLoopingText(t *testing.T) {
	a := "Let me look at the note-drawing code to check the y-coordinate calculation:"
	b := "Now I understand the problem. The SVG is 120 tall, so notes above it are cut off."
	text := a + "\n\n" + b + "\n\n" + a + "\n\n" + b + "\n\n" + a + "\n\n" + "Now I"
	loop, cut := looping(text)
	if !loop || text[:cut] != a+"\n\n"+b+"\n\n" {
		t.Fatalf("loop %v, kept %q", loop, text[:cut])
	}
	// Twice is not yet a loop, nor are short lines such as headings.
	if loop, _ := looping(a + "\n\n" + b + "\n\n" + a + "\n\n"); loop {
		t.Fatal("two repeats called a loop")
	}
	if loop, _ := looping("Done.\n\nDone.\n\nDone.\n\nDone.\n\n"); loop {
		t.Fatal("short lines called a loop")
	}
}
