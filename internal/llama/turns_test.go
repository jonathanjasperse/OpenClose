package llama

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test program stands in for llama-server too: a copy of it, started by
// that name, says it is ready after a moment and then waits to be stopped.
func TestMain(m *testing.M) {
	if os.Getenv("OPENCLOSE_FAKE_ENGINE") != "" {
		if slices.Contains(os.Args, "launch") {
			fakeStrata()
		}
		fakeEngine()
	}
	os.Exit(m.Run())
}

func fakeEngine() {
	arg := func(name string) string {
		for i, a := range os.Args {
			if a == name && i+1 < len(os.Args) {
				return os.Args[i+1]
			}
		}
		return ""
	}
	// It can't use some files, as the real one says when they belong to another
	// model or are newer than it.
	for flag, kind := range map[string]string{"--mmproj": "multimodal", "--spec-draft-model": "draft"} {
		if strings.Contains(arg(flag), "wrong") {
			println("0.01 E llama_model_load: error loading model vocabulary: unknown pre-tokenizer type: 'new'")
			println("0.01 E srv    load_model: failed to load " + kind + " model, '" + arg(flag) + "'")
			os.Exit(1)
		}
	}
	began := time.Now()
	wait := 300 * time.Millisecond
	if arg("-m") == "slow" {
		wait = time.Minute
	}
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if time.Since(began) < wait {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	http.HandleFunc("/props", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "{}") })
	_ = http.ListenAndServe("127.0.0.1:"+arg("--port"), nil)
	os.Exit(1)
}

// engine starts a Server with that stand-in and records what it reports.
func engine(t *testing.T) (*Server, func() []State) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("OPENCLOSE_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("OPENCLOSE_RESOURCES_DIR", dir)
	t.Setenv("OPENCLOSE_FAKE_ENGINE", "1")
	name := "llama-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.ReadFile(os.Args[0])
	if err == nil {
		err = os.MkdirAll(filepath.Join(dir, "llama"), 0o755)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "llama", name), self, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer()
	var mu sync.Mutex
	var seen []State
	s.OnState = func(st State) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, st)
	}
	t.Cleanup(s.Stop)
	return s, func() []State {
		mu.Lock()
		defer mu.Unlock()
		return append([]State(nil), seen...)
	}
}

func model(id string) Launch {
	return Launch{ModelID: id, ModelPath: id, Tuning: Tuning{Context: 4096}}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("never happened: " + what)
}

// Choosing another model while a reply is being written used to stop the
// engine under it, and everything written so far was lost.
func TestChoosingAModelWaitsForTheReply(t *testing.T) {
	s, _ := engine(t)
	ctx := context.Background()
	done, err := s.Use(ctx, model("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	pid := s.cmd.Process.Pid
	chosen := make(chan error, 1)
	go func() { chosen <- s.Prepare(ctx, model("b")) }()
	eventually(t, "b is next", func() bool { return s.State().Next == "b" })
	time.Sleep(100 * time.Millisecond)
	if s.Running() != "a" || s.cmd.Process.Pid != pid {
		t.Fatalf("the engine changed under a reply: %q is loaded", s.Running())
	}
	// Another reply with the same model doesn't have to wait.
	also, err := s.Use(ctx, model("a"), func() { t.Error("waited for a model that is loaded") })
	if err != nil {
		t.Fatal(err)
	}
	done()
	done() // twice counts once
	time.Sleep(50 * time.Millisecond)
	if s.Running() != "a" {
		t.Fatal("the engine changed while the second reply was being written")
	}
	also()
	if err := <-chosen; err != nil || s.Running() != "b" || s.State().Next != "" {
		t.Fatalf("%v: %q is loaded, state %+v", err, s.Running(), s.State())
	}
}

// Going back to the model in use forgets the other choice.
func TestChoosingTheLoadedModelAgain(t *testing.T) {
	s, _ := engine(t)
	ctx := context.Background()
	done, err := s.Use(ctx, model("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	go func() { other <- s.Prepare(ctx, model("b")) }()
	eventually(t, "b is next", func() bool { return s.State().Next == "b" })
	if err := s.Prepare(ctx, model("a")); err != nil {
		t.Fatal(err)
	}
	if err := <-other; err != nil {
		t.Fatal(err)
	}
	done()
	time.Sleep(50 * time.Millisecond)
	if s.Running() != "a" || s.State().Next != "" {
		t.Fatalf("%q is loaded, state %+v", s.Running(), s.State())
	}
}

// A big model can take minutes to load. Choosing another one meanwhile, or
// sending a message to another one, must not wait for that.
func TestANewChoiceStopsTheLoad(t *testing.T) {
	s, seen := engine(t)
	ctx := context.Background()
	first := make(chan error, 1)
	go func() { first <- s.Prepare(ctx, model("slow")) }()
	eventually(t, "slow is loading", func() bool { return s.State().Status == "loading" })
	if err := s.Prepare(ctx, model("a")); err != nil || s.Running() != "a" {
		t.Fatalf("%v: %q is loaded", err, s.Running())
	}
	if err := <-first; err != nil {
		t.Fatalf("giving up a load was reported as a failure: %v", err)
	}

	go func() { first <- s.Prepare(ctx, model("slow")) }()
	eventually(t, "slow is loading again", func() bool { return s.State().Status == "loading" })
	done, err := s.Use(ctx, model("b"), nil)
	if err != nil || s.Running() != "b" {
		t.Fatalf("%v: %q is loaded", err, s.Running())
	}
	// The user still wants the slow one, so it is next.
	eventually(t, "slow is next", func() bool { return s.State().Next == "slow" })
	done()
	eventually(t, "slow loads after the reply", func() bool { return s.State().ModelID == "slow" && s.State().Status == "loading" })
	s.Stop()
	if err := <-first; err != errUnloaded {
		t.Fatalf("stopped load: %v", err)
	}
	for _, st := range seen() {
		if st.Status == "error" {
			t.Errorf("an error was shown: %+v", st)
		}
	}
}

// A load that a reply waits for is finished, whatever is chosen meanwhile.
func TestAReplyKeepsTheLoadItWaitsFor(t *testing.T) {
	s, _ := engine(t)
	ctx := context.Background()
	go func() { _ = s.Prepare(ctx, model("a")) }()
	eventually(t, "a is loading", func() bool { return s.State().Status == "loading" })
	used := make(chan func(), 1)
	go func() {
		done, err := s.Use(ctx, model("a"), nil)
		if err != nil {
			t.Error(err)
		}
		used <- done
	}()
	eventually(t, "the reply waits", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.needed == 1 || s.users == 1 })
	chosen := make(chan error, 1)
	go func() { chosen <- s.Prepare(ctx, model("b")) }()
	done := <-used
	if s.Running() != "a" {
		t.Fatalf("%q is loaded for the reply", s.Running())
	}
	done()
	if err := <-chosen; err != nil || s.Running() != "b" {
		t.Fatalf("%v: %q is loaded", err, s.Running())
	}
}

// A reply with another model waits, says so once, and can be stopped.
func TestRepliesWithDifferentModelsTakeTurns(t *testing.T) {
	s, _ := engine(t)
	ctx := context.Background()
	done, err := s.Use(ctx, model("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	stop, cancel := context.WithCancel(ctx)
	told := make(chan bool, 5)
	stopped := make(chan error, 1)
	go func() {
		_, err := s.Use(stop, model("b"), func() { told <- true })
		stopped <- err
	}()
	<-told
	cancel()
	if err := <-stopped; err != context.Canceled {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() {
		release, err := s.Use(ctx, model("b"), func() { told <- true })
		if err == nil {
			release()
		}
		second <- err
	}()
	<-told
	done()
	if err := <-second; err != nil || s.Running() != "b" || len(told) > 0 {
		t.Fatalf("%v: %q is loaded, told %d more times", err, s.Running(), len(told))
	}
	// An engine that crashed holds nobody up.
	hold, err := s.Use(ctx, model("b"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.cmd.Process.Kill()
	eventually(t, "the crash is noticed", func() bool { return s.Running() == "" })
	again, err := s.Use(ctx, model("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	hold()
	again()
}

// The page asks for the model again each time it is opened. While that one is
// still loading it isn't "next", which would tell the user it waits for a reply.
func TestChoosingAModelThatIsLoading(t *testing.T) {
	s, seen := engine(t)
	ctx := context.Background()
	first, again := make(chan error, 1), make(chan error, 1)
	go func() { first <- s.Prepare(ctx, model("a")) }()
	eventually(t, "a is loading", func() bool { return s.State().Status == "loading" })
	go func() { again <- s.Prepare(ctx, model("a")) }()
	for _, c := range []chan error{first, again} {
		if err := <-c; err != nil {
			t.Fatal(err)
		}
	}
	for _, st := range seen() {
		if st.Next != "" {
			t.Fatalf("said that %q loads next: %+v", st.Next, st)
		}
	}
	if s.Running() != "a" {
		t.Fatalf("%q is loaded", s.Running())
	}
}
