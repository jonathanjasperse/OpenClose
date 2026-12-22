package screen

import (
	"errors"
	"sync"
	"time"
	"unicode/utf8"
)

// Act is one thing the paired phone does with the mouse or keyboard.
type Act struct {
	Do string `json:"do"` // click, down, move, up, scroll, type or key
	// The display, and where on it, from 0 to 1 across and down.
	On int     `json:"on"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	// Right clicks with the other button.
	Right bool `json:"right"`
	// DX and DY are the notches a wheel turns, to the right and down.
	DX int `json:"dx"`
	DY int `json:"dy"`
	// Text is typed as it is, in any language. Key is a key by its name in a
	// web page, or one character, for shortcuts such as Ctrl+C. Mods are the
	// keys held during a key or click: Control, Alt, Shift and Meta.
	Text string   `json:"text"`
	Key  string   `json:"key"`
	Mods []string `json:"mods"`
}

var (
	errAct      = errors.New("The computer didn't understand that touch. Update OpenClose on both devices.")
	errKey      = errors.New("This computer's keyboard doesn't have that key.")
	errElevated = errors.New("Windows protects this window because it runs as administrator, so your phone can't click or type in it. Use the computer itself for this one.")
	errInput    = errors.New("Windows didn't take that click or key. Try again.")
)

// check refuses anything this package wouldn't have sent itself.
func (a Act) check() error {
	inside := a.X >= 0 && a.X <= 1 && a.Y >= 0 && a.Y <= 1 // false for NaN too
	switch a.Do {
	case "click", "down", "move", "up":
		if inside && len(a.Mods) <= 4 {
			return nil
		}
	case "scroll":
		if inside && min(a.DX, a.DY) >= -100 && max(a.DX, a.DY) <= 100 {
			return nil
		}
	case "type":
		if len(a.Text) <= 4000 && utf8.ValidString(a.Text) {
			return nil
		}
	case "key":
		if a.Key != "" && len(a.Key) <= 20 && len(a.Mods) <= 4 {
			return nil
		}
	}
	return errAct
}

// Hands does what the phone asks, in order, and lets go of the mouse button
// when the phone goes quiet in the middle of a drag.
type Hands struct {
	mu    sync.Mutex
	held  bool
	timer *time.Timer
	// Do carries out one act. Tests put their own here.
	Do func(Act) error
}

const grip = 5 * time.Second

// Use carries out acts until one fails.
func (h *Hands) Use(acts []Act) error {
	for _, a := range acts {
		if err := a.check(); err != nil {
			return err
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range acts {
		if (a.Do == "move" || a.Do == "up") && !h.held {
			continue // let go already
		}
		if a.Do == "down" {
			h.held = true
		}
		err := h.do(a)
		if a.Do == "up" && err == nil {
			h.held = false
		}
		if err != nil {
			h.release()
			return err
		}
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.held {
		h.timer = time.AfterFunc(grip, h.LetGo)
	}
	return nil
}

// LetGo releases the mouse button if the phone is holding it.
func (h *Hands) LetGo() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.release()
}

func (h *Hands) release() {
	if h.held {
		h.held = false
		_ = h.do(Act{Do: "release"})
	}
}

func (h *Hands) do(a Act) error {
	if h.Do != nil {
		return h.Do(a)
	}
	return perform(a)
}
