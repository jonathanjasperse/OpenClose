package coding

// The window tools, look_at_window, click_window and type_window, and the
// pictures they give the AI. Each platform's window file does the work;
// for now only Windows has one.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"time"
)

// window runs look_at_window, click_window and type_window.
func (s Session) window(ctx context.Context, name string, a arguments) (string, error) {
	if !s.canStart() || !desktopApps() {
		return "", errors.New("windows can't be looked at in this chat")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch name {
	case "look_at_window":
		return s.Live.lookAt(a.Window, "", s.budget(), s.Vision)
	case "click_window":
		if a.At == "" {
			return "", errors.New("give at: what to click, as a number from look_at_window, a button's text, or a point in the picture such as 120,80")
		}
		return s.Live.clickWindow(a.Window, a.At, a.DragTo, s.budget(), s.Vision)
	default:
		if a.Text == "" && a.Keys == "" {
			return "", errors.New("give text to type, or keys to press such as Enter or Ctrl+S")
		}
		return s.Live.typeWindow(a.Window, a.At, a.Text, a.Keys, s.budget(), s.Vision)
	}
}

// noWindow is the answer when no app the AI started has a window open. A
// web app's server has none, and small models reach for look_at_window
// after start_app anyway, so when an app answers at an address it says to
// open that page instead.
func (l *Live) noWindow() error {
	l.mu.Lock()
	var address string
	if l.last != nil && l.last.url != "" {
		address = l.last.url
	} else {
		for _, a := range l.apps {
			if a.url != "" {
				address = a.url
				break
			}
		}
	}
	l.mu.Unlock()
	// open_page is offered only when a browser is installed.
	page := browserPath() != ""
	switch {
	case address != "" && page:
		return fmt.Errorf("no app you started has a window open. The app you started is a web app at %s, which opens no window of its own: look at it with open_page instead, e.g. open_page with url %s", address, address)
	case address != "":
		return fmt.Errorf("no app you started has a window open. The app you started is a web app at %s, which opens no window of its own", address)
	case page:
		return errors.New("no app you started has a window open. Start one with start_app, or a plugin with test_plugin. For a web app, use open_page instead")
	}
	return errors.New("no app you started has a window open. Start one with start_app, or a plugin with test_plugin")
}

// windowWait is how long start_app waits after a window appears, so the
// app can draw it before the AI looks.
const windowWait = 700 * time.Millisecond

// modelScale is how much a window's picture is shrunk for the AI, to about
// the size of the pages it sees.
func modelScale(w, h int) float64 {
	if w <= 0 || h <= 0 {
		return 1
	}
	return min(1, 1024/float64(w), 800/float64(h))
}

// modelPicture is a window's picture for the AI, as a JPEG data URL, and
// how much it was shrunk.
func modelPicture(img image.Image) (string, float64) {
	b := img.Bounds()
	scale := modelScale(b.Dx(), b.Dy())
	if scale < 1 {
		img = shrink(img, scale)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		return "", scale
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), scale
}

// shrink scales a picture down, averaging the pixels each new one covers.
func shrink(img image.Image, scale float64) *image.RGBA {
	b := img.Bounds()
	w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, _ := img.At(xx, yy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return out
}

// enlarge scales a picture up, blending neighbouring pixels.
func enlarge(img *image.RGBA, w, h int) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sx, sy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	at := func(v float64, n int) (int, int, float64) {
		i := int(math.Floor(v))
		t := v - float64(i)
		return min(max(i, 0), n-1), min(max(i+1, 0), n-1), t
	}
	for y := 0; y < h; y++ {
		y0, y1, ty := at((float64(y)+0.5)*sy-0.5, b.Dy())
		for x := 0; x < w; x++ {
			x0, x1, tx := at((float64(x)+0.5)*sx-0.5, b.Dx())
			for c := 0; c < 4; c++ {
				p := func(xx, yy int) float64 { return float64(img.Pix[yy*img.Stride+xx*4+c]) }
				v := (1-tx)*(1-ty)*p(x0, y0) + tx*(1-ty)*p(x1, y0) + (1-tx)*ty*p(x0, y1) + tx*ty*p(x1, y1)
				out.Pix[y*out.Stride+x*4+c] = uint8(v + 0.5)
			}
		}
	}
	return out
}

// blank says whether a picture is all one colour, as a window drawn with
// the graphics card comes out when it can't be pictured.
func blank(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	r0, g0, b0, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	odd := 0
	step := max(1, min(b.Dx(), b.Dy())/64)
	total := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, _ := img.At(x, y).RGBA()
			total++
			if diff(r, r0)+diff(g, g0)+diff(bl, b0) > 3*1024 {
				odd++
			}
		}
	}
	return odd*200 < total // under half a percent differs
}

func diff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func pngData(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, errors.New("the picture couldn't be saved")
	}
	return buf.Bytes(), nil
}
