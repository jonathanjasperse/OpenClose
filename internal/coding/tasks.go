package coding

// update_tasks: a task list the model keeps for itself during a long job.
// Small models lose track of a plan after many steps, and once old steps are
// condensed away. The chat shows the model its latest list again whenever
// that happens, and at the start of the next reply if work was left.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	maxTasks    = 20
	maxTaskText = 200
)

// Task is one line of the list.
type Task struct {
	Text  string
	State string // done, doing or todo
}

var (
	listMark = regexp.MustCompile(`^(?:[-*•+]|\d+[.)])\s+`)
	taskBox  = regexp.MustCompile(`^(?:\[\s*([xX✓✔>~/*-]?)\s*\]|(✅|✔️|✔|✓|☑|☐|⬜|→|▶))\s*`)
)

// ParseTasks reads a task list: one task per line, each led by [x] when done,
// [>] when being worked on, or [ ] (or nothing) when still to do.
func ParseTasks(text string) []Task {
	var out []Task
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(listMark.ReplaceAllString(strings.TrimSpace(line), ""))
		state := "todo"
		if m := taskBox.FindStringSubmatch(line); m != nil {
			switch mark := m[1] + m[2]; mark {
			case "x", "X", "✓", "✔", "*", "✅", "✔️", "☑":
				state = "done"
			case ">", "~", "/", "-", "→", "▶":
				state = "doing"
			}
			line = strings.TrimSpace(line[len(m[0]):])
		}
		if line == "" {
			continue
		}
		if len(out) == maxTasks {
			break
		}
		out = append(out, Task{Text: Clip(line, maxTaskText), State: state})
	}
	return out
}

// TaskLines writes a list back out the way the model writes it.
func TaskLines(list []Task) string {
	var b strings.Builder
	for _, t := range list {
		box := "[ ]"
		switch t.State {
		case "done":
			box = "[x]"
		case "doing":
			box = "[>]"
		}
		b.WriteString(box + " " + t.Text + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func doneCount(list []Task) int {
	n := 0
	for _, t := range list {
		if t.State == "done" {
			n++
		}
	}
	return n
}

// TasksLeft says whether a list has work left.
func TasksLeft(list []Task) bool { return doneCount(list) < len(list) }

// tasksLabel is how an update shows in the chat's list of steps.
func tasksLabel(text string) string {
	list := ParseTasks(text)
	if len(list) == 0 {
		return "update_tasks"
	}
	return fmt.Sprintf("update_tasks · %d of %d done", doneCount(list), len(list))
}

// TaskListHead starts the result of update_tasks. The chat looks for it to
// find the model's latest list.
const TaskListHead = "Task list, "

// tasks saves the model's task list and answers with it, and what is next.
func tasks(text string) (string, error) {
	list := ParseTasks(text)
	if len(list) == 0 {
		return "", errors.New("give the tasks, one per line, e.g.\n[>] Find where the card is styled\n[ ] Make its background black")
	}
	done := doneCount(list)
	var b strings.Builder
	fmt.Fprintf(&b, "%s%d of %d done:\n%s\n", TaskListHead, done, len(list), TaskLines(list))
	if done == len(list) {
		b.WriteString("Every task is done. Check your work if you haven't, then give your answer.")
		return b.String(), nil
	}
	for _, t := range list {
		if t.State == "doing" {
			fmt.Fprintf(&b, "Now: %s", t.Text)
			return b.String(), nil
		}
	}
	for _, t := range list {
		if t.State == "todo" {
			fmt.Fprintf(&b, "Next: %s", t.Text)
			break
		}
	}
	return b.String(), nil
}

// LatestTasks finds the list in the result of an update_tasks step, or nil.
func LatestTasks(result string) []Task {
	if !strings.HasPrefix(result, TaskListHead) {
		return nil
	}
	_, body, ok := strings.Cut(result, ":\n")
	if !ok {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "[x] ") || strings.HasPrefix(line, "[>] ") || strings.HasPrefix(line, "[ ] ") {
			lines = append(lines, line)
		}
	}
	return ParseTasks(strings.Join(lines, "\n"))
}
