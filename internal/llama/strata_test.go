package llama

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openclose/internal/catalog"
	"openclose/internal/procutil"
	"openclose/internal/strata"
)

// fakeStrata is what the test program does when it stands in for Strata: it
// starts a server that goes on without it, and ends once that answers.
func fakeStrata() {
	arg := func(name string) string { return os.Args[slices.Index(os.Args, name)+1] }
	fmt.Println("    Downloading the engine… 40%")
	switch arg("--model-path") {
	case "offline":
		fmt.Fprintln(os.Stderr, "strata: The engine could not be downloaded.")
		os.Exit(6)
	case "no engine": // it ends well then too
		os.Exit(0)
	}
	fmt.Println("    Loading the model… 1 s")
	if arg("--model-path") == "broken" {
		fmt.Fprintln(os.Stderr, "strata: The server could not start.")
		os.Exit(6)
	}
	server := exec.Command(os.Args[0], "--port", arg("--port"))
	procutil.Prepare(server)
	if server.Start() != nil {
		os.Exit(1)
	}
	for range 100 {
		if r, err := http.Get("http://127.0.0.1:" + arg("--port") + "/health"); err == nil && r.StatusCode == http.StatusOK {
			os.Exit(0)
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Exit(1)
}

func strataEngine(t *testing.T) (*Server, func() []State) {
	s, seen := engine(t)
	program := strata.Command(strata.Start{}).Path
	self, err := os.ReadFile(os.Args[0])
	if err == nil {
		err = os.MkdirAll(filepath.Dir(program), 0o755)
	}
	if err == nil {
		err = os.WriteFile(program, self, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, seen
}

func withStrata(id, path string) Launch {
	l := model(id)
	l.ModelPath, l.Engine, l.StrataContext = path, strata.Name, longContext
	return l
}

func TestStrataStartsAndStops(t *testing.T) {
	s, seen := strataEngine(t)
	if err := s.Prepare(context.Background(), withStrata("a", "a")); err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, st := range seen() {
		if st.Status == "loading" && st.Message != "" {
			said = append(said, st.Message)
		}
	}
	if want := []string{"Downloading the Strata engine… 40%", "Loading the model with Strata…"}; !slices.Equal(said, want) {
		t.Errorf("said %q", said)
	}
	health := s.BaseURL() + "/health"
	if _, err := http.Get(health); err != nil || s.Running() != "a" {
		t.Fatal("should be running:", err)
	}
	s.Stop()
	eventually(t, "the server Strata left behind is gone", func() bool { _, err := http.Get(health); return err != nil })
}

// If the server Strata started ends by itself, the next message starts it again.
func TestStrataThatEndsIsForgotten(t *testing.T) {
	s, _ := strataEngine(t)
	if err := s.Prepare(context.Background(), withStrata("a", "a")); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	kill := s.kill
	s.mu.Unlock()
	kill()
	eventually(t, "it is forgotten", func() bool { return s.Running() == "" && s.State().Status == "stopped" })
}

func TestLlamaCppTakesOverFromStrata(t *testing.T) {
	s, _ := strataEngine(t)
	for _, path := range []string{"no engine", "broken"} {
		if err := s.Prepare(context.Background(), withStrata(path, path)); err != nil || s.Running() != path {
			t.Fatalf("%s: %v", path, err)
		}
		s.Stop()
		if strata.GaveUp(path) {
			t.Error("gave up too early")
		}
	}
	// It is what worked, so it is what starts next time. The count of failures
	// goes on when OpenClose is opened again.
	s.good = map[Launch]worked{}
	if err := s.Prepare(context.Background(), withStrata("broken", "broken")); err != nil || !strata.GaveUp("broken") {
		t.Error("should have given up on it after two", err)
	}
	s.Stop()

	// A download that failed says nothing about the model.
	for range 2 {
		s.good = map[Launch]worked{}
		if err := s.Prepare(context.Background(), withStrata("offline", "offline")); err != nil {
			t.Fatal(err)
		}
		s.Stop()
	}
	if strata.GaveUp("offline") {
		t.Error("gave up because of the connection")
	}

	// Someone who chose Strata hears why it didn't work.
	l := withStrata("c", "broken")
	l.Fixed.Engine = strata.Name
	if err := s.Prepare(context.Background(), l); err == nil || err.Error() != "The AI model could not start. Strata stopped: The server could not start." {
		t.Error(err)
	}
}

// Auto leaves Strata out when the user fixed something only llama.cpp has.
func TestWhichEngine(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	m, _ := catalog.Get(catalog.CodingPick)
	if _, fits := strata.Fit(codingPC, m); !fits {
		t.Skip("this processor can't run it")
	}
	if EngineFor(codingPC, m, Choices{}) != "" || EngineFor(codingPC, m, Choices{Engine: strata.Name}) != "" {
		t.Error("it isn't installed")
	}
	program := strata.Command(strata.Start{}).Dir
	if err := os.MkdirAll(program, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(program, "strata.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		want Choices
		uses string
	}{
		{Choices{}, strata.Name},
		{Choices{Context: 65536, MTP: "off", GPU: "on", IdleMinutes: 5}, strata.Name},
		{Choices{GPU: "off"}, ""},
		{Choices{KeyBits: 16}, ""},
		{Choices{Threads: 4}, ""},
		{Choices{Threads: 4, Engine: strata.Name}, strata.Name},
		{Choices{Engine: "llama"}, ""},
	} {
		if got := EngineFor(codingPC, m, c.want); got != c.uses {
			t.Errorf("%+v: %q", c.want, got)
		}
	}
	if EngineFor(thisPC, m, Choices{Engine: strata.Name}) != "" {
		t.Error("chosen on a computer it doesn't run on")
	}
	strata.Tried(m.ID, false)
	strata.Tried(m.ID, false)
	if EngineFor(codingPC, m, Choices{}) != "" || EngineFor(codingPC, m, Choices{Engine: strata.Name}) != strata.Name {
		t.Error("after it failed twice only the user's own choice brings it back")
	}
	if l := Plan(codingPC, m, Choices{Engine: strata.Name}); l.StrataContext != longContext {
		t.Errorf("%+v", l)
	}
}
