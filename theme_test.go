package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"openclose/internal/store"
)

// A window's first paint is already light when that look is chosen. Only the
// start page is changed, and the real one has what the change looks for.
func TestStartPageIsLight(t *testing.T) {
	index, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	files := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1")
		_, _ = io.WriteString(w, string(index))
	})
	for _, light := range []bool{false, true} {
		h := page(func() look { return look(light) })(files)
		for _, path := range []string{"/", "/index.html", "/other.html"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			want := light && path != "/other.html"
			if got := strings.Contains(w.Body.String(), `data-theme="light"`); got != want {
				t.Errorf("light %v, %s: marked %v", light, path, got)
			}
			if w.Code != 200 || want && w.Header().Get("Content-Length") == "1" {
				t.Errorf("light %v, %s: %d %v", light, path, w.Code, w.Header())
			}
		}
	}
}

func TestOtherWindowsStartInTheSameLook(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	a := &App{store: store.Open()}
	last := func() string { env := a.windowEnv(); return env[len(env)-1] }
	if a.look() || last() != "OPENCLOSE_THEME=dark" {
		t.Error("the dark look is the one to start with")
	}
	a.store.UpdateSettings(func(s *store.Settings) { s.Theme = "light" })
	if !a.look() || last() != "OPENCLOSE_THEME=light" || !savedLook() {
		t.Error("not light", last(), savedLook())
	}
}
