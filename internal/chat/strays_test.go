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

// A small model that has read the app's notes of earlier steps may write
// them into its reply. They are hidden, in a new reply and an old one.
func TestCopiedStepNotesAreHidden(t *testing.T) {
	answer := "I sent you the picture.\n\n"
	copied := "click_page 12 → Clicked [12] button \"Jupiter\".\nPage \"Solar\" [truncated]\nsend_screenshot → Sent."
	text := answer + copied
	for _, n := range []int{1, 2, 7, 64, len(text)} {
		c := &callCut{steps: true}
		var out strings.Builder
		for i := 0; i < len(text); i += n {
			out.WriteString(c.feed(text[i:min(i+n, len(text))]))
		}
		out.WriteString(c.flush())
		if out.String() != answer || !c.cut || !c.copied {
			t.Fatalf("pieces of %d: %q %v %v", n, out.String(), c.cut, c.copied)
		}
	}
	if got := withoutSteps(text); got != strings.TrimSpace(answer) {
		t.Fatalf("old reply: %q", got)
	}
	// Writing about a tool is not a copy, and other chats are left alone.
	for _, plain := range []string{"read_file reads a file.", "- run_command → runs a command", "```\nopen_page → x\n```\n", "Use edit_file, then → done.", "s"} {
		if got := withoutSteps(plain); got != plain {
			t.Fatalf("%q became %q", plain, got)
		}
	}
	if got := withoutCalls(text); got != text {
		t.Fatalf("outside coding: %q", got)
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
