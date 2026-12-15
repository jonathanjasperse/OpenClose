//go:build e2e

package coding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestPagesLoadLibrariesOnlyFromLibrarySites loads a real library from
// cdnjs, so it needs the internet. Any other site stays out of reach, with
// or without libraries, and the model is told why.
func TestPagesLoadLibrariesOnlyFromLibrarySites(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	page := `<!doctype html><title>Libraries</title>
<script src="https://cdnjs.cloudflare.com/ajax/libs/pdf-lib/1.17.1/pdf-lib.min.js"></script>
<img src="https://www.example.com/pixel.png" alt="">
<p id="out">waiting</p>
<script>document.getElementById("out").textContent = typeof PDFLib === "object" ? "library loaded" : "no library";</script>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page))
	}))
	defer srv.Close()
	for _, libraries := range []bool{true, false} {
		l := NewLive()
		l.Libraries = libraries
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		out, err := l.openPage(ctx, srv.URL+"/", "", 8000, false)
		cancel()
		l.Close()
		if err != nil {
			t.Fatal(err)
		}
		want := "no library"
		if libraries {
			want = "library loaded"
		}
		if !strings.Contains(out, want) {
			t.Errorf("libraries %v: want %q in:\n%s", libraries, want, out)
		}
		if !strings.Contains(out, "Couldn't load https://www.example.com/pixel.png") {
			t.Errorf("libraries %v: the blocked picture isn't explained:\n%s", libraries, out)
		}
	}
}
