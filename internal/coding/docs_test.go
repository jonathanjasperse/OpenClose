package coding

import (
	"strings"
	"testing"
)

// Every tool the model can be given is explained in the Docs section, and
// the explanation carries the model's own text.
func TestEveryToolIsExplained(t *testing.T) {
	explained := map[string]bool{}
	for _, d := range toolDocs {
		if explained[d.Name] {
			t.Errorf("%s is explained twice", d.Name)
		}
		explained[d.Name] = true
		if d.Group == "" || d.What == "" || d.When == "" {
			t.Errorf("%s is missing its group, explanation or when it's offered", d.Name)
		}
	}
	// Every tool this computer can offer, plus the ones that need what it
	// may not have, so none is missed on a machine that lacks them.
	s := Session{Permission: "yolo", Live: NewLive(), Vision: true, Packages: true, Plugins: true,
		SendShot: func([]byte, string, string) (string, error) { return "", nil }}
	names := []string{"run_command", "start_app", "look_at_window", "click_window", "type_window", "open_page", "click_page",
		"type_page", "choose_file", "send_screenshot", "test_plugin", "reaper_script"}
	for _, tool := range s.Tools() {
		names = append(names, tool.Function.Name)
	}
	for _, n := range names {
		if !explained[n] {
			t.Errorf("%s isn't explained in toolDocs (docs.go)", n)
		}
	}
	docs := ToolDocs()
	for _, d := range docs {
		if d.Name == "read_file" {
			if !strings.Contains(d.Model, "200 lines") || len(d.Args) != 3 || d.Args[0].Name != "path" || !d.Args[0].Required || d.Args[1].Required {
				t.Errorf("read_file's own text didn't come through: %+v", d)
			}
		}
	}
	if p := CodingPrompt(); !strings.Contains(p, "How to work:") || !strings.Contains(p, "1 = \"Your project\"\nHow to work:") {
		t.Error("the coding introduction is missing")
	}
}
