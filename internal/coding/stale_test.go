package coding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// After the AI changes files, or restarts its app, the open page still runs
// the old code. Looking at it, clicking it or showing it loads it again first.
func TestChangedPagesAreLoadedAgain(t *testing.T) {
	needBrowser(t)
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	var fixed atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		id := "add_one" // the bug: the button is add-one
		if fixed.Load() {
			id = "add-one"
		}
		w.Write([]byte(`<title>Tally</title><p id="count">Count: 0</p><button id="add-one">Add one</button>
<script>let n = 0; document.getElementById("` + id + `").addEventListener("click", () => { document.getElementById("count").textContent = "Count: " + (++n) })</script>`))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	l := NewLive()
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if out, err := l.openPage(ctx, srv.URL+"/", "", 8000, false); err != nil || !strings.Contains(out, "addEventListener") {
		t.Fatalf("the broken page: %v\n%s", err, out)
	}
	// Nothing changed: looking again keeps the page as it is.
	if out, _ := l.openPage(ctx, "", "", 8000, false); strings.Contains(out, "Loaded the page again") {
		t.Errorf("loaded again with nothing changed:\n%s", out)
	}

	// The fix is saved: clicking loads the page again first, so it works.
	fixed.Store(true)
	l.mu.Lock()
	l.stale = true
	l.mu.Unlock()
	click := func() string {
		out, err := l.act(ctx, 8000, false, func(b *browser) (string, error) { return b.click(ctx, "Add one") })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := click(); !strings.Contains(out, "Loaded the page again") || !strings.Contains(out, "Count: 1") {
		t.Errorf("clicked the old page:\n%s", out)
	}
	if out := click(); strings.Contains(out, "Loaded the page again") || !strings.Contains(out, "Count: 2") {
		t.Errorf("the second click:\n%s", out)
	}

	// The app restarts at a new address: the same page is opened there.
	srv2 := httptest.NewServer(handler)
	defer srv2.Close()
	l.mu.Lock()
	l.last = &app{url: srv2.URL + "/"}
	l.stale = true
	l.mu.Unlock()
	out, err := l.openPage(ctx, "", "", 8000, false)
	if err != nil || !strings.Contains(out, "The app was restarted") || !strings.Contains(out, srv2.URL) {
		t.Errorf("after a restart: %v\n%s", err, out)
	}
}
