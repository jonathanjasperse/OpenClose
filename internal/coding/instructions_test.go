package coding

import (
	"strings"
	"testing"
)

// Models gave the user commands such as cd "1" && …, with the number that only
// the tools know, and stopped early because the prompt spoke of a step limit.
func TestInstructionsKeepTheNumberToTheTools(t *testing.T) {
	got := Session{Permission: "yolo", Shell: Shell{Name: "PowerShell", Fence: "powershell"}}.Instructions()
	for _, want := range []string{"The number is not a real folder", "opens in the project folder, so don't start with cd", "Keep going until the job is done"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from:\n%s", want, got)
		}
	}
	if strings.Contains(got, "40 steps") {
		t.Error("the old step limit is still there")
	}
}
