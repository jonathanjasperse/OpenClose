package coding

import (
	"strings"
	"testing"
)

// A web app's server opens no window, so look_at_window after start_app
// should send the AI to the page at the app's address instead.
func TestNoWindowPointsAWebAppToItsPage(t *testing.T) {
	l := NewLive()
	l.last = &app{url: "http://localhost:8080/"}
	msg := l.noWindow().Error()
	if !strings.Contains(msg, "http://localhost:8080/") || !strings.Contains(msg, "web app") {
		t.Fatalf("doesn't name the web app's address: %s", msg)
	}
	if browserPath() != "" && !strings.Contains(msg, "open_page") {
		t.Fatalf("doesn't point to open_page: %s", msg)
	}
	if browserPath() == "" && strings.Contains(msg, "open_page") {
		t.Fatalf("points to open_page with no browser to run it: %s", msg)
	}

	// With nothing running, it says how to start an app.
	msg = NewLive().noWindow().Error()
	if !strings.Contains(msg, "start_app") || strings.Contains(msg, "localhost") {
		t.Fatalf("unexpected answer with nothing running: %s", msg)
	}
}
