package popout

import (
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

type thing struct{}

type ask struct {
	Text string `json:"text"`
}

func (thing) Echo(a ask, n int) (string, error) {
	if n < 0 {
		return "", errors.New("That can't be done.")
	}
	return a.Text, nil
}
func (thing) Nothing()    {}
func (thing) hidden() int { return 1 }

func pair(t *testing.T, a, b *Conn) {
	ar, bw := io.Pipe()
	br, aw := io.Pipe()
	go a.Run(ar, aw)
	go b.Run(br, bw)
	t.Cleanup(func() { a.Close(); b.Close() })
}

func TestCallsAreAnswered(t *testing.T) {
	release := make(chan struct{})
	app := &Conn{Answer: func(name string, args []json.RawMessage) (any, error) {
		if name == "wait" {
			<-release
			return "late", nil
		}
		return Do(thing{}, name, args)
	}}
	window := &Conn{}
	pair(t, app, window)
	late := make(chan string, 1)
	go func() {
		r, _ := window.Call("wait")
		late <- string(r)
	}()
	if r, err := window.Call("Echo", ask{"line\none"}, 1); err != nil || string(r) != `"line\none"` {
		t.Fatalf("got %s, %v", r, err)
	}
	if _, err := window.Call("Echo", ask{}, -1); err == nil || err.Error() != "That can't be done." {
		t.Fatalf("the error got lost: %v", err)
	}
	if _, err := window.Call("Nothing"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"hidden", "Missing", "Echo"} {
		if _, err := window.Call(name); err == nil {
			t.Errorf("%s was answered", name)
		}
	}
	close(release)
	if got := <-late; got != `"late"` {
		t.Fatalf("got %s", got)
	}
}

func TestEventsKeepTheirOrder(t *testing.T) {
	got := make(chan int, 1000)
	app, window := &Conn{}, &Conn{Event: func(_ string, data json.RawMessage) {
		var n int
		_ = json.Unmarshal(data, &n)
		got <- n
	}}
	app.Emit("n", 0) // before the window is there
	pair(t, app, window)
	for i := 1; i < 1000; i++ {
		app.Emit("n", i)
	}
	for i := range 1000 {
		if n := <-got; n != i {
			t.Fatalf("%d came as %d", i, n)
		}
	}
}

func TestClosingEndsWaitingCalls(t *testing.T) {
	app := &Conn{Answer: func(string, []json.RawMessage) (any, error) { select {} }}
	window := &Conn{}
	pair(t, app, window)
	done := make(chan error, 1)
	go func() { _, err := window.Call("wait"); done <- err }()
	time.Sleep(20 * time.Millisecond)
	app.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("no error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still waiting")
	}
	if _, err := window.Call("wait"); err == nil {
		t.Fatal("a closed link took a call")
	}
}
