package coding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The panel gets a picture of the page, a new one when the page changes, and
// none that it already has.
func TestWatchTheBrowser(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(counterPage))
	}))
	defer srv.Close()
	l := NewLive()
	defer l.Close()
	if s := l.Watch(0); s.Open {
		t.Fatal("open before the AI opened anything")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := l.openPage(ctx, srv.URL+"/", "", 4000, false); err != nil {
		t.Fatal(err)
	}
	next := func(after int) Screen {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s := l.Watch(after); s.Image != "" {
				return s
			}
		}
		t.Fatal("no new picture")
		return Screen{}
	}
	first := next(0)
	if !first.Open || !strings.HasPrefix(first.URL, srv.URL) || !strings.HasPrefix(first.Image, "data:image/jpeg;base64,") {
		t.Fatalf("got %v %q", first.Open, first.URL)
	}
	if s := l.Watch(first.N); s.N == first.N && s.Image != "" {
		t.Fatal("sent the same picture twice")
	}
	if _, err := l.act(ctx, 4000, true, func(b *browser) (string, error) { return b.click(ctx, "Add one") }); err != nil {
		t.Fatal(err)
	}
	if s := next(first.N); s.N <= first.N {
		t.Fatal("the picture didn't change with the page")
	}
}
