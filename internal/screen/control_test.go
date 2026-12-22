package screen

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestOnlySaneActs(t *testing.T) {
	var did []string
	h := Hands{Do: func(a Act) error { did = append(did, a.Do); return nil }}
	for _, a := range []Act{
		{}, {Do: "release"}, {Do: "run"}, {Do: "click", X: 1.1}, {Do: "click", Y: -0.1}, {Do: "down", X: math.NaN()},
		{Do: "scroll", DY: 101}, {Do: "scroll", DX: math.MinInt}, {Do: "type", Text: strings.Repeat("a", 4001)}, {Do: "type", Text: "\xff"},
		{Do: "key"}, {Do: "key", Key: "a", Mods: make([]string, 5)},
	} {
		// One that is wrong stops the ones beside it too.
		if err := h.Use([]Act{{Do: "click"}, a}); err != errAct {
			t.Error(a, err)
		}
	}
	if len(did) != 0 {
		t.Fatal(did)
	}
}

func TestTheButtonIsAlwaysLetGo(t *testing.T) {
	var did []string
	var fail error
	h := Hands{Do: func(a Act) error {
		did = append(did, a.Do)
		if a.Do == "move" {
			return fail
		}
		return nil
	}}
	expect := func(want string) {
		t.Helper()
		if got := strings.Join(did, " "); got != want {
			t.Fatalf("did %q, want %q", got, want)
		}
		did = nil
	}
	_ = h.Use([]Act{{Do: "down"}, {Do: "move"}, {Do: "up"}})
	h.LetGo()
	expect("down move up")
	// The phone vanished in the middle of a drag, then came back.
	_ = h.Use([]Act{{Do: "down"}, {Do: "move"}})
	h.LetGo()
	_ = h.Use([]Act{{Do: "move"}, {Do: "up"}, {Do: "click"}})
	expect("down move release click")
	fail = errors.New("locked")
	if err := h.Use([]Act{{Do: "down"}, {Do: "move"}, {Do: "click"}}); err != fail {
		t.Fatal(err)
	}
	expect("down move release")
}
