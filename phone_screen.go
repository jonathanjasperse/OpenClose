package main

// The computer's screen on the paired phone. It is off until the user turns it
// on in Settings on the computer, and the title bar says so while the phone
// looks. Using the mouse and keyboard is a second switch, also off at first.

import (
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"openclose/internal/screen"
	"openclose/internal/store"
)

var errScreenOff = errors.New("To see your computer's screen here, open Settings in OpenClose on the computer and turn on “Show this screen on your phone” under Android phone.")

var errControlOff = errors.New("To click and type from here, open Settings in OpenClose on the computer and turn on “Control this computer from your phone” under Android phone.")

var errSwitched = errors.New("control was switched on or off")

func (a *App) screenAllowed() error {
	if !screen.Supported {
		return screen.ErrUnsupported
	}
	if !a.store.Settings().PhoneScreen {
		return errScreenOff
	}
	return nil
}

// phoneScreens lists the displays the phone can look at.
func (a *App) phoneScreens(struct{}) (any, error) {
	if err := a.screenAllowed(); err != nil {
		return nil, err
	}
	return screen.Displays()
}

// phoneControl does what the phone asks with the mouse and keyboard. It only
// works while the phone is also looking, so the note in the title bar is always
// up when it does.
func (a *App) phoneControl(q struct {
	Acts []screen.Act `json:"acts"`
}) (any, error) {
	if err := a.screenAllowed(); err != nil {
		return nil, err
	}
	if !a.store.Settings().PhoneControl {
		return nil, errControlOff
	}
	if !a.watching.active() {
		return nil, errors.New("Wait for the picture of your computer's screen, then try again.")
	}
	if len(q.Acts) > 64 {
		return nil, errors.New("That was too much at once. Try again.")
	}
	return true, a.hands.Use(q.Acts)
}

// phoneScreen gives the next picture of a display that differs from the one
// the phone has.
func (a *App) phoneScreen(w http.ResponseWriter, r *http.Request) {
	display, err := strconv.Atoi(r.PathValue("display"))
	width, err2 := strconv.Atoi(r.URL.Query().Get("w"))
	after, err3 := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	if errors.Join(err, err2, err3) != nil {
		http.Error(w, "Choose a display.", http.StatusBadRequest)
		return
	}
	if err := a.screenAllowed(); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if !a.watching.start(a.tellWatched) {
		http.Error(w, "The screen is already being shown.", http.StatusTooManyRequests)
		return
	}
	defer a.watching.stop(a.tellWatched)
	control := a.store.Settings().PhoneControl
	data, n, err := screen.Next(r.Context(), display, width, after, func() error {
		// The phone hears about the other switch right away, not with the next
		// change on the screen.
		if a.store.Settings().PhoneControl != control {
			return errSwitched
		}
		return a.screenAllowed()
	})
	if errors.Is(err, errSwitched) {
		control = !control
		data, n, err = screen.Next(r.Context(), display, width, 0, a.screenAllowed)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Picture", strconv.FormatUint(n, 10))
	if control {
		w.Header().Set("X-Control", "1")
	}
	_, _ = w.Write(data)
}

// tellWatched shows or takes away the note in the title bar.
func (a *App) tellWatched(on bool) {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, "phone-screen", on)
	}
}

// watching keeps count of the phone's requests for pictures. It asks for them
// one after another, so a short gap doesn't mean it stopped looking.
type watching struct {
	mu    sync.Mutex
	now   int
	on    bool
	timer *time.Timer
}

const watchGap = 4 * time.Second

func (v *watching) active() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

func (v *watching) start(tell func(bool)) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.now >= 3 { // turning the phone or switching display overlaps a little
		return false
	}
	v.now++
	if v.timer != nil {
		v.timer.Stop()
		v.timer = nil
	}
	if !v.on {
		v.on = true
		tell(true)
	}
	return true
}

func (v *watching) stop(tell func(bool)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.now--; v.now > 0 {
		return
	}
	var t *time.Timer
	t = time.AfterFunc(watchGap, func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.timer == t && v.on {
			v.timer, v.on = nil, false
			tell(false)
		}
	})
	v.timer = t
}

// screenOff forgets the choices with the phone they were made for.
func (a *App) screenOff() {
	a.store.UpdateSettings(func(s *store.Settings) { s.PhoneScreen, s.PhoneControl = false, false })
	a.hands.LetGo()
}
