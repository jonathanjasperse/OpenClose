package screen

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"testing"
	"time"
)

// fake is a display that changes on its third look.
type fake struct{ looks int }

func (f *fake) size() (int, int) { return 2, 1 }
func (f *fake) close()           {}
func (f *fake) look() ([]byte, error) {
	f.looks++
	if f.looks > 2 {
		return []byte{255, 0, 0, 0, 255, 0, 0, 0}, nil // blue
	}
	return []byte{0, 0, 255, 0, 0, 0, 255, 0}, nil // red
}

func yes() error { return nil }

func TestNextWaitsForAChange(t *testing.T) {
	f := &fake{}
	first, n, err := next(context.Background(), f, 0, yes, time.Millisecond, time.Minute)
	if err != nil || n == 0 || n > 1<<53 || f.looks != 1 {
		t.Fatal(n, f.looks, err)
	}
	if img, err := jpeg.Decode(bytes.NewReader(first)); err != nil {
		t.Fatal(err)
	} else if r, _, b, _ := img.At(0, 0).RGBA(); r < 0xc000 || b > 0x4000 {
		t.Fatal("red and blue are swapped", r, b)
	}
	if _, m, err := next(context.Background(), f, n, yes, time.Millisecond, time.Minute); err != nil || m == n || f.looks != 3 {
		t.Fatal("didn't wait for the change", m, f.looks, err)
	}
	// A display that stays the same is given again, so the phone knows the
	// connection is alive.
	_, same, _ := next(context.Background(), f, 0, yes, time.Millisecond, time.Minute)
	if _, m, err := next(context.Background(), f, same, yes, time.Millisecond, 20*time.Millisecond); err != nil || m != same {
		t.Fatal(m, same, err)
	}
}

func TestNextStopsWhenItIsTurnedOff(t *testing.T) {
	f := &fake{looks: 5}
	_, n, _ := next(context.Background(), f, 0, yes, time.Millisecond, time.Minute)
	off, asked := errors.New("off"), 0
	_, _, err := next(context.Background(), f, n, func() error {
		if asked++; asked > 3 {
			return off
		}
		return nil
	}, time.Millisecond, time.Minute)
	if !errors.Is(err, off) || asked != 4 {
		t.Fatal(asked, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := next(ctx, f, n, yes, time.Millisecond, time.Minute); err == nil {
		t.Fatal("kept looking after the phone left")
	}
}

func TestScaled(t *testing.T) {
	for _, c := range [][5]int{{3840, 2160, 1920, 1920, 1080}, {1920, 1080, 3840, 1920, 1080}, {1920, 1080, 1, 320, 180}} {
		if w, h := scaled(c[0], c[1], c[2]); w != c[3] || h != c[4] {
			t.Errorf("%v: got %dx%d", c, w, h)
		}
	}
}
