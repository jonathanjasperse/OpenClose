package coding

import (
	"strings"
	"testing"
)

func TestTaskList(t *testing.T) {
	list := ParseTasks("1. [x] Find the card\n- [>] Make it black\n* [ ] Check it\n✅ Read the notes\nPlain task\n\n[X] Also done")
	want := "[x] Find the card\n[>] Make it black\n[ ] Check it\n[x] Read the notes\n[ ] Plain task\n[x] Also done"
	if got := TaskLines(list); got != want {
		t.Fatalf("%q", got)
	}
	if !TasksLeft(list) || TasksLeft(ParseTasks("[x] a\n[x] b")) {
		t.Fatal("wrong count of tasks left")
	}
	s, _ := project(t, nil)
	out := callTool(t, s, "update_tasks", `{"tasks":"[x] Find the card\n[>] Make it black\n[ ] Check it"}`)
	if out != "Task list, 1 of 3 done:\n[x] Find the card\n[>] Make it black\n[ ] Check it\nNow: Make it black" {
		t.Fatalf("%q", out)
	}
	if got := TaskLines(LatestTasks(out)); got != "[x] Find the card\n[>] Make it black\n[ ] Check it" {
		t.Fatalf("%q", got)
	}
	if out := callTool(t, s, "update_tasks", `{"tasks":"[x] One\n[x] Two"}`); !strings.Contains(out, "Every task is done") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "update_tasks", `{"tasks":"[x] One\n[ ] Two"}`); !strings.HasSuffix(out, "Next: Two") {
		t.Fatal(out)
	}
	if out := callTool(t, s, "update_tasks", `{"tasks":""}`); !strings.HasPrefix(out, "Failed: give the tasks") {
		t.Fatal(out)
	}
	if LatestTasks("Saved") != nil {
		t.Fatal("found a list in another result")
	}
	long := strings.Repeat("[ ] task\n", 30)
	if n := len(ParseTasks(long)); n != maxTasks {
		t.Fatal(n)
	}
	if l := label("update_tasks", arguments{Tasks: "[x] a\n[ ] b"}); l != "update_tasks · 1 of 2 done" {
		t.Fatal(l)
	}
}
