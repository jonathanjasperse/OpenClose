// Package screen pictures this computer's displays for the paired phone, and
// clicks and types for it when the user allows that.
package screen

import (
	"bytes"
	"context"
	"errors"
	"hash/maphash"
	"image"
	"image/jpeg"
	"time"
)

// Display is one of the computer's displays.
type Display struct {
	ID     int  `json:"id"` // its place in the list
	Width  int  `json:"width"`
	Height int  `json:"height"`
	Main   bool `json:"main"`
}

var (
	ErrUnsupported = errors.New("Seeing the computer's screen works with Windows computers for now.")
	errLocked      = errors.New("The computer is locked or showing a Windows security prompt, which can't be shown here. The picture comes back by itself afterwards.")
	errNoDisplay   = errors.New("This display isn't connected any more. Choose another one.")
	errPicture     = errors.New("The computer's screen couldn't be pictured. Trying again.")
)

const (
	pace    = 100 * time.Millisecond // between looks at the display
	patient = 12 * time.Second       // how long a display that isn't changing is watched
	quality = 72
)

// source is an open display. look draws it as it is now and gives its pixels,
// blue first, which are good until the next look.
type source interface {
	look() ([]byte, error)
	size() (w, h int)
	close()
}

var seed = maphash.MakeSeed()

// Next waits until a display looks different from picture after, and gives
// the new picture as a JPEG, at most width pixels wide, with its number. A
// display that doesn't change is given again after a while. allowed is asked
// before every look, so the picture stops the moment the answer is no.
func Next(ctx context.Context, display, width int, after uint64, allowed func() error) ([]byte, uint64, error) {
	// Everything runs on this one thread: Windows ties a display's drawing
	// to it.
	s, err := open(display, width)
	if err != nil {
		return nil, 0, err
	}
	defer s.close()
	return next(ctx, s, after, allowed, pace, patient)
}

func next(ctx context.Context, s source, after uint64, allowed func() error, pace, patient time.Duration) ([]byte, uint64, error) {
	for began := time.Now(); ; {
		if err := errors.Join(ctx.Err(), allowed()); err != nil {
			return nil, 0, err
		}
		pix, err := s.look()
		if err != nil {
			return nil, 0, err
		}
		// A number the phone's JavaScript can hold exactly, and never 0,
		// which means no picture yet.
		n := maphash.Bytes(seed, pix)>>12 | 1
		if n != after || time.Since(began) > patient {
			w, h := s.size()
			data, err := encode(pix, w, h)
			return data, n, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(pace):
		}
	}
}

func encode(pix []byte, w, h int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(pix) && i+3 < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, errPicture
	}
	return out.Bytes(), nil
}

// scaled is the size of a picture of a w by h display, at most width wide.
func scaled(w, h, width int) (int, int) {
	if width = min(max(width, 320), 3840); width >= w {
		return w, h
	}
	return width, max(1, h*width/w)
}
