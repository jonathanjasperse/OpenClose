package coding

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"openclose/internal/llama"
	"openclose/internal/store"
)

// project makes a folder holding files, adds it as a project and returns a
// session that may change it without asking.
func project(t *testing.T, files map[string]string) (Session, string) {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return Session{Folders: []string{link(t, dir).ID}, Permission: "yolo", Chat: "c", Reply: store.NewID()}, dir
}

// callTool calls a tool the way the model does, with JSON arguments.
func callTool(t *testing.T, s Session, name, args string) string {
	t.Helper()
	return s.Call(context.Background(), llama.ToolCall{Function: llama.ToolCallFunction{Name: name, Arguments: args}}).Result
}

func TestArgumentsAreReadForgivingly(t *testing.T) {
	a, err := decodeArgs("edit_file", `{"file_path":" ./1\\src\\a.go ","old_string":"x","new_string":""}`)
	if err != nil || a.Path != "1/src/a.go" || a.Old == nil || *a.Old != "x" || a.New == nil || *a.New != "" {
		t.Fatalf("%+v %v", a, err)
	}
	if a, _ := decodeArgs("read_file", `{"path":"1/a.go","start":"10","end":"L20"}`); a.Start != 10 || a.End != 20 {
		t.Fatalf("%+v", a)
	}
	if a, _ := decodeArgs("read_file", `{"path":"1/a.go","start":12.0}`); a.Start != 12 {
		t.Fatalf("%+v", a)
	}
	want := []string{"1/a.go", "1/b.go:5-9"}
	for _, args := range []string{
		`{"paths":["1/a.go","1/b.go:5-9"]}`,
		`{"paths":"[\"1/a.go\", \"1/b.go:5-9\"]"}`,
		`{"paths":"1/a.go\n1/b.go:5-9"}`,
		`{"files":"1/a.go, 1/b.go:5-9"}`,
		`{"paths":"- 1/a.go\n- 1/b.go:5-9\n"}`,
	} {
		if a, _ := decodeArgs("read_files", args); !reflect.DeepEqual(a.Paths, want) {
			t.Fatalf("%s: %q", args, a.Paths)
		}
	}
	a, _ = decodeArgs("update_tasks", `{"todos":[{"content":"Find it","status":"completed"},{"task":"Fix it","status":"in_progress"},{"title":"Check it"}]}`)
	if a.Tasks != "[x] Find it\n[>] Fix it\n[ ] Check it" {
		t.Fatalf("%q", a.Tasks)
	}
	if a, _ := decodeArgs("update_tasks", `{"tasks":"[x] One\n[ ] Two"}`); a.Tasks != "[x] One\n[ ] Two" {
		t.Fatalf("%q", a.Tasks)
	}
	// Missing and empty content are told apart.
	if a, _ := decodeArgs("write_file", `{"path":"1/a"}`); a.Content != nil {
		t.Fatal("content given")
	}
	if a, _ := decodeArgs("write_file", `{"path":"1/a","content":""}`); a.Content == nil || *a.Content != "" {
		t.Fatal("empty content lost")
	}
	if _, err := decodeArgs("read_file", `not json`); err == nil {
		t.Fatal("bad arguments accepted")
	}
}

// The window and plugin tools read where to click, keys and test settings
// in the shapes models send them.
func TestWindowAndPluginArgumentsAreRead(t *testing.T) {
	for args, want := range map[string]string{
		`{"at":3}`:                  "3",
		`{"at":"Say hello"}`:        "Say hello",
		`{"button":"OK"}`:           "OK",
		`{"at":[120,45]}`:           "120,45",
		`{"at":{"x":120,"y":45.5}}`: "120,45.5",
		`{"x":"120","y":45}`:        "120,45",
	} {
		if a, _ := decodeArgs("click_window", args); a.At != want {
			t.Errorf("%s: %q", args, a.At)
		}
	}
	a, _ := decodeArgs("click_window", `{"window":2,"at":"200,300","drag_to":[200,340]}`)
	if a.Window != "2" || a.At != "200,300" || a.DragTo != "200,340" {
		t.Fatalf("%+v", a)
	}
	if a, _ := decodeArgs("type_window", `{"at":1,"text":"Ada","enter":true}`); a.At != "1" || a.Text != "Ada" || a.Keys != "Enter" {
		t.Fatalf("%+v", a)
	}
	if a, _ := decodeArgs("type_window", `{"shortcut":"ctrl+s"}`); a.Keys != "ctrl+s" || a.Text != "" {
		t.Fatalf("%+v", a)
	}
	a, _ = decodeArgs("test_plugin", `{"build":"cmake --build build","plugin":"build/Gain.vst3","sounds":"sine, drums","settings":["Gain=0.5"],"minutes":"10"}`)
	if a.Command != "cmake --build build" || a.Plugin != "build/Gain.vst3" || !reflect.DeepEqual(a.Sounds, []string{"sine", "drums"}) ||
		!reflect.DeepEqual(a.Settings, []string{"Gain=0.5"}) || a.Minutes != 10 {
		t.Fatalf("%+v", a)
	}
	if a, _ := decodeArgs("reaper_script", `{"lua":"print(1)"}`); a.Code != "print(1)" {
		t.Fatalf("%+v", a)
	}
}

func TestToolsDescribeTheirArguments(t *testing.T) {
	s := Session{Permission: "ask"}
	names := map[string]bool{}
	for _, tool := range s.Tools() {
		names[tool.Function.Name] = true
		props, ok := tool.Function.Parameters["properties"].(params)
		if !ok || len(props) == 0 {
			t.Fatalf("%s has no arguments", tool.Function.Name)
		}
		for _, p := range props {
			if p.desc == "" || p.kind == "" {
				t.Fatalf("%s.%s is not described", tool.Function.Name, p.name)
			}
		}
	}
	for _, want := range []string{"find_files", "list_files", "search_files", "outline_file", "read_file", "read_files", "check_file", "update_tasks", "edit_file", "write_file", "move_file", "delete_file"} {
		if !names[want] {
			t.Fatalf("%s is missing", want)
		}
	}
	// The order of arguments is kept, so path comes before old_text.
	b, err := params{need("path", "string", "p"), need("old_text", "string", "o"), may("paths", "array", "x")}.MarshalJSON()
	if err != nil || !strings.HasPrefix(string(b), `{"path":`) || !strings.Contains(string(b), `"items":{"type":"string"}`) || strings.Index(string(b), "old_text") > strings.Index(string(b), `"paths"`) {
		t.Fatal(string(b), err)
	}
	read := Session{Permission: "read"}
	for _, tool := range read.Tools() {
		switch tool.Function.Name {
		case "edit_file", "write_file", "move_file", "delete_file":
			t.Fatalf("%s offered when changes are off", tool.Function.Name)
		}
	}
	if !strings.Contains(read.Instructions(), "You can only read now") {
		t.Fatal("read-only not said")
	}
}
