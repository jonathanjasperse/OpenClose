package chat

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openclose/internal/coding"
	"openclose/internal/store"
)

// A coding reply isn't cut off while it gets somewhere, and is stopped when it
// goes round in circles.
func TestCodingStepsGoOnWhileTheyHelp(t *testing.T) {
	for name, c := range map[string]struct {
		file   func(n int) string
		limit  int
		steps  int
		notice string
	}{
		"long work": {func(n int) string { return fmt.Sprintf("part%d.txt", n) }, 0, 90, ""},
		"no limit":  {func(n int) string { return fmt.Sprintf("part%d.txt", n) }, -1, 90, ""},
		"own limit": {func(n int) string { return fmt.Sprintf("part%d.txt", n) }, 25, 25, overranNotes["steps"]},
		"circles":   {func(n int) string { return fmt.Sprintf("part%d.txt", n%3) }, -1, 3 + maxOldNews, overranNotes["stuck"]},
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := far(t, func(w http.ResponseWriter, n int, body string) {
				if strings.Contains(body, "You have used all the steps") || n >= 90 {
					say(w, `{"content":"All done."}`)
					// A model that wants to go on asks for another step.
					if n < 90 {
						say(w, `{"tool_calls":[{"index":0,"id":"y","function":{"name":"read_file","arguments":"{}"}}]}`)
					}
					end(w, "stop")
					return
				}
				say(w, fmt.Sprintf(`{"tool_calls":[{"index":0,"id":"x","function":{"name":"read_file","arguments":"{\"path\":\"1/%s\"}"}}]}`, c.file(n)))
				end(w, "tool_calls")
			})
			d.Store.UpdateSettings(func(s *store.Settings) { s.CodingSteps = c.limit })
			f, err := coding.Link(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			r, err := d.Send(SendRequest{Coding: true, Folders: []string{f.ID}, Permission: "yolo", Text: "Do all of it"})
			if err != nil {
				t.Fatal(err)
			}
			m := *d.until("the reply", func(e Event) bool { return e.Type == "done" && e.ChatID == r.ChatID }).Message
			if len(m.Actions) != c.steps || m.Notice != c.notice || m.Content != "All done." || m.Error != "" {
				t.Errorf("%d steps, notice %q, said %q, error %q", len(m.Actions), m.Notice, m.Content, m.Error)
			}
		})
	}
}

func TestCirclesStartOverWithSomethingNew(t *testing.T) {
	var c circles
	same, fresh := store.Action{Label: "Read a.txt", Result: "1"}, store.Action{Label: "Read a.txt", Result: "2"}
	c.round(same)
	for range maxOldNews - 1 {
		if c.round(same) {
			t.Fatal("stopped too soon")
		}
	}
	if c.round(fresh) {
		t.Fatal("something new counts as going in circles")
	}
	if c.round(same) || c.old != 1 {
		t.Fatal("the count didn't start over")
	}
}
