package coding

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openclose/internal/llama"
)

// The AI can send the user a screenshot of a page: of the open page as it
// is, of a page it names, and of a whole long page.
func TestScreenshotsAreSentToTheUser(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/long" {
			w.Write([]byte(`<title>Long</title><body style="margin:0"><div style="height:2400px;background:linear-gradient(#123,#456)">Tall</div></body>`))
			return
		}
		w.Write([]byte(`<title>Home</title><h1>Welcome</h1><script>null.boom()</script>`))
	}))
	defer srv.Close()

	type sent struct {
		data          []byte
		mime, caption string
	}
	var got []sent
	l := NewLive()
	defer l.Close()
	s := Session{Permission: "yolo", Live: l, Vision: true, SendShot: func(data []byte, mime, caption string) (string, error) {
		got = append(got, sent{data, mime, caption})
		return "file" + string(rune('0'+len(got))), nil
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	call := func(args map[string]any) (string, int, int, string) {
		t.Helper()
		b, _ := json.Marshal(args)
		a := s.Call(ctx, llama.ToolCall{Function: llama.ToolCallFunction{Name: "send_screenshot", Arguments: string(b)}})
		if a.Shot == nil {
			return a.Result, 0, 0, ""
		}
		img, _, err := image.Decode(bytes.NewReader(got[len(got)-1].data))
		if err != nil {
			t.Fatalf("the picture can't be read: %v", err)
		}
		if img.Bounds().Dx() != a.Shot.Width || img.Bounds().Dy() != a.Shot.Height {
			t.Errorf("size %v, but the action says %dx%d", img.Bounds().Size(), a.Shot.Width, a.Shot.Height)
		}
		return a.Result, a.Shot.Width, a.Shot.Height, a.Shot.File
	}

	// Nothing is open yet and no app was started, so it needs a page.
	if out, _, _, _ := call(map[string]any{}); !strings.Contains(out, "Failed") {
		t.Errorf("sent a screenshot of nothing: %s", out)
	}

	out, w, h, file := call(map[string]any{"url": srv.URL + "/", "caption": "A page with a large red planet"})
	if file != "file1" || !strings.Contains(out, `Sent the user a screenshot of the page "Home"`) || !strings.Contains(out, "boom") {
		t.Fatalf("first screenshot: %s (%s)", out, file)
	}
	// The caption is the page's own title, not words written before the
	// picture existed.
	if got[0].mime != "image/png" || got[0].caption != "Home" {
		t.Errorf("first screenshot: %s %q", got[0].mime, got[0].caption)
	}
	// The model is shown the picture it sent, and told to go by it.
	if seen := l.TakeShot(); !strings.HasPrefix(seen, "data:image/jpeg;base64,") || !strings.Contains(out, "look at it before you write anything about it") {
		t.Errorf("the model wasn't shown the picture: %.40q, %s", seen, out)
	}
	// What fits on screen, drawn sharper than the page's own size.
	if w != pageWidth*3/2 || h != pageHeight*3/2 {
		t.Errorf("screen shot is %dx%d", w, h)
	}

	// The open page again, as it is.
	if out, _, _, file := call(map[string]any{}); file != "file2" {
		t.Errorf("the open page: %s", out)
	}

	// The whole length of a long page.
	if out, w, h, _ := call(map[string]any{"page": srv.URL + "/long", "full_page": true}); len(got) < 3 || h < 2400 || w != pageWidth || got[2].mime != "image/jpeg" {
		t.Errorf("whole page: %dx%d: %s", w, h, out)
	}

	// The tool is offered, and the AI is told to use it when asked.
	var names []string
	for _, tl := range s.Tools() {
		names = append(names, tl.Function.Name)
	}
	if !strings.Contains(strings.Join(names, " "), "send_screenshot") || !strings.Contains(s.testing(), "send_screenshot") {
		t.Errorf("not offered: %v", names)
	}
	// A model that can't see pictures is told not to say what it shows.
	s.Vision = false
	l.TakeShot()
	if out, _, _, _ := call(map[string]any{}); l.TakeShot() != "" || !strings.Contains(out, "don't say what it shows") {
		t.Errorf("without vision: %s", out)
	}
	// Without an app to open on it again, a closed emulator is explained.
	if out, _, _, _ := call(map[string]any{"window": "emulator"}); !strings.Contains(out, "Call run_in_emulator first") {
		t.Errorf("a closed emulator: %s", out)
	}
	s.SendShot = nil
	for _, tl := range s.Tools() {
		if tl.Function.Name == "send_screenshot" {
			t.Error("offered without a way to save screenshots")
		}
	}
}
