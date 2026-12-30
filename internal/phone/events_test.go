package phone

import (
	"strings"
	"testing"

	"openclose/internal/chat"
)

// A chat that gets its own window in the middle of a reply shows all of it:
// what was written before, then the rest, with nothing missing or twice.
func TestWatchPicksUpAReply(t *testing.T) {
	var h Events
	say := func(chatID, text string) {
		h.Publish(chat.Event{ChatID: chatID, MessageID: "m-" + chatID, Type: "content", Text: text})
	}
	say("a", "one ")
	say("b", "other ")
	say("a", "two ")

	var got strings.Builder
	stop := h.Watch("a", func(l *Live) {
		if l == nil {
			t.Fatal("no reply to pick up")
		}
		got.WriteString(l.Content)
	}, func(e chat.Event) { got.WriteString(e.Text) })
	say("a", "three ")
	say("b", "other ")
	say("a", "four")
	if got.String() != "one two three four" {
		t.Fatalf("got %q", got.String())
	}
	stop()
	say("a", " five")
	if got.String() != "one two three four" {
		t.Fatalf("still following: %q", got.String())
	}

	h.Publish(chat.Event{ChatID: "a", MessageID: "m-a", Type: "done"})
	idle := false
	h.Watch("a", func(l *Live) { idle = l == nil }, func(chat.Event) {})()
	if !idle {
		t.Fatal("a finished reply was picked up")
	}
}
