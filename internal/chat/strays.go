package chat

import (
	"strings"

	"openclose/internal/coding"
	"openclose/internal/store"
)

// callStarts are how the models' own formats begin a tool call. The engine
// turns these into real calls when tools are offered. When they aren't (the
// reply has used all its steps) or the engine can't read one, the call comes
// through as plain text, and that must never be shown as the answer.
var callStarts = []string{"<tool_call>", "<tool_calls>", "<function=", "<|tool_call", "[TOOL_CALLS]", "<|python_tag|>"}

// callCut lets a reply's text through as it streams, until a line starts with
// a tool call. From there on nothing more is shown. A call is only recognized
// at the start of a line and outside a ``` code block, so an answer that
// talks about these tags still shows in full.
//
// With steps, as in coding mode, it also stops at a line copied from the app's
// notes of earlier steps, such as "open_page → Page …": a small model that has
// read them may write them instead of answering, or after its answer.
type callCut struct {
	text    string // this round's text so far
	shown   int    // how much of it has been let through
	midLine bool   // part of the current line was let through
	fence   bool   // inside a ``` code block
	cut     bool   // a call started: nothing more is shown
	steps   bool   // stop at copied step notes too
	copied  bool   // what was cut is a copied note, not a call
}

// toolLines are how a line of the app's step notes begins.
var toolLines = func() []string {
	var out []string
	for _, name := range coding.ToolNames() {
		out = append(out, name+" ")
	}
	return out
}()

// startsStep reports whether line is a copy of a step note: a tool's name,
// what it was used on, and an arrow before the result.
func startsStep(line string) bool {
	for _, m := range toolLines {
		if strings.HasPrefix(line, m) {
			return strings.Contains(line[len(m)-1:], " → ")
		}
	}
	return false
}

// mayStartStep reports whether more text could still make line a step note.
func mayStartStep(line string) bool {
	for _, m := range toolLines {
		if strings.HasPrefix(line, m) || strings.HasPrefix(m, line) {
			return true
		}
	}
	return false
}

func startsCall(line string) bool {
	for _, m := range callStarts {
		if strings.HasPrefix(line, m) {
			return true
		}
	}
	return false
}

// mayStartCall reports whether more text could still make line a call.
func mayStartCall(line string) bool {
	for _, m := range callStarts {
		if len(line) < len(m) && strings.HasPrefix(m, line) {
			return true
		}
	}
	return false
}

// feed takes the next piece of text and returns what can be shown now. A
// line that might be the start of a call is held back until it is clear.
func (c *callCut) feed(t string) string {
	if c.cut {
		return ""
	}
	c.text += t
	from := c.shown
	for c.shown < len(c.text) {
		rest := c.text[c.shown:]
		nl := strings.IndexByte(rest, '\n')
		line := rest
		if nl >= 0 {
			line = rest[:nl+1]
		}
		if !c.midLine {
			lead := strings.TrimLeft(line, " \t")
			if !c.fence && startsCall(lead) {
				c.cut = true
				break
			}
			if c.steps && !c.fence && startsStep(lead) {
				c.cut, c.copied = true, true
				break
			}
			// Wait for the rest of a line that may still turn into a call, a
			// step note or a code block's fence.
			if nl < 0 && ((!c.fence && (mayStartCall(lead) || c.steps && mayStartStep(lead))) || strings.HasPrefix("```", lead)) {
				break
			}
			if strings.HasPrefix(lead, "```") {
				c.fence = !c.fence
			}
		}
		c.shown += len(line)
		c.midLine = nl < 0
	}
	return c.text[from:c.shown]
}

// flush returns what was held back when the text ends without a call.
func (c *callCut) flush() string {
	if c.cut {
		return ""
	}
	out := c.text[c.shown:]
	c.shown = len(c.text)
	return out
}

// finishNote is the last message a coding reply gets once it has used all its
// steps. Tools are off by then.
const finishNote = "You have used all the steps this reply can take, so you can't use tools now. Don't write any tool calls. In plain words, tell me what you did, what you found and what is still left to do."

// overranNotes explain under a reply why it stopped before it was done.
var overranNotes = map[string]string{
	"limit":  "This reply used all the steps one reply can take before it finished. Send “continue” to let it keep going.",
	"steps":  "This reply reached your step limit before it finished. Send “continue” to let it keep going. You can change the limit under Settings, Coding, on your computer.",
	"stuck":  "The AI kept repeating the same step, so this reply stopped there. Send “continue”, or say what it should do next.",
	"unread": "The AI tried to take a step the app couldn't read, so this reply stopped there. Send “continue” to let it try again.",
	"looped": "The AI started writing the same thing over and over, so this reply stopped there. Send “continue”, or say what it should do next.",
}

// withoutCalls is text with any tool call written into it, and everything
// after, taken out.
func withoutCalls(text string) string { return cutText(&callCut{}, text) }

// withoutSteps is withoutCalls for a coding reply: copied step notes go too.
func withoutSteps(text string) string { return cutText(&callCut{steps: true}, text) }

func cutText(c *callCut, text string) string {
	shown := c.feed(text) + c.flush()
	if c.cut {
		return strings.TrimSpace(shown)
	}
	return text
}

// attachmentNote follows files attached to a message, said only then
// rather than in every system prompt.
const attachmentNote = "[When you use these files, mention page or section numbers where it helps.]"

// A coding reply goes on for as long as it gets somewhere: cut off halfway, it
// can leave a project that doesn't run. maxCodingSteps is only there for a
// model that never comes to an end, which at an online service costs money. The
// user can set another limit, or none.
const maxCodingSteps = 500

// codingSteps is the limit the user's settings ask for.
func codingSteps(st store.Settings) int {
	switch {
	case st.CodingSteps < 0:
		return 1 << 30 // none
	case st.CodingSteps == 0:
		return maxCodingSteps
	}
	return st.CodingSteps
}

// maxOldNews is how many steps in a row may bring nothing but what earlier
// ones in the reply did, before it counts as going round in circles.
const maxOldNews = 12

// circles notices a reply that goes round in circles.
type circles struct {
	seen map[string]bool
	old  int // steps in a row that were all seen before
}

// round takes note of a step and says whether the reply should stop.
func (c *circles) round(a store.Action) bool {
	key := a.Label + "\x00" + a.Result
	if !c.seen[key] {
		if c.seen == nil {
			c.seen = map[string]bool{}
		}
		c.seen[key], c.old = true, 0
		return false
	}
	c.old++
	return c.old >= maxOldNews
}

// looping reports whether text the model wrote in one go has fallen into a
// loop: the same paragraph, of a sentence or more, finished three times. A
// small model with nothing new to say can repeat itself like this until it
// runs out of room. It also returns where the first repeat begins, so the
// text can be cut back to one pass through the loop.
func looping(text string) (bool, int) {
	seen := map[string][]int{}
	at := 0
	paras := strings.Split(text, "\n\n")
	for i, p := range paras {
		start := at
		at += len(p) + 2
		if i == len(paras)-1 {
			break // still being written
		}
		key := strings.TrimSpace(p)
		if len(key) < 30 {
			continue
		}
		starts := append(seen[key], start)
		seen[key] = starts
		if len(starts) >= 3 {
			return true, starts[1]
		}
	}
	return false, 0
}
