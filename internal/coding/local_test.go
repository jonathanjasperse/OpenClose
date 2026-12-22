package coding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLocalAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"3000":                          "http://localhost:3000/",
		":3000":                         "http://localhost:3000/",
		"3000/about?x=1":                "http://localhost:3000/about?x=1",
		" localhost:5173 ":              "http://localhost:5173/",
		"127.0.0.1:8080/a#b":            "http://127.0.0.1:8080/a#b",
		"http://0.0.0.0:8000":           "http://localhost:8000/",
		"http://[::1]:8000/x":           "http://localhost:8000/x",
		"https://app.localhost:3000":    "https://app.localhost:3000/",
		"localhost":                     "http://localhost/",
		"":                              "",
		"example.com":                   "",
		"https://example.com:3000":      "",
		"localhost.example.com":         "",
		"http://localhost@example.com/": "",
		"http://me:pw@localhost:3000/":  "",
		"javascript:alert(1)":           "",
		"file:///C:/Windows/win.ini":    "",
		"192.168.1.4:3000":              "",
		"localhost:99999":               "",
		"http://127.0.0.1.nip.io:80/":   "",
	} {
		got, err := LocalAddress(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: got %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestSitesAndChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/out":
			http.Redirect(w, r, "http://example.invalid/", http.StatusFound)
		case "/deny":
			w.Header().Set("X-Frame-Options", "deny")
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<title>My &amp; Shop\n</title>"))
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	find := func(skip map[string]bool) (Site, bool) {
		for _, s := range Sites(context.Background(), []string{srv.URL}, skip) {
			if strings.Contains(s.URL, u.Port()) {
				return s, true
			}
		}
		return Site{}, false
	}
	if s, ok := find(nil); !ok || s.Title != "My & Shop" {
		t.Errorf("found %+v", s)
	}
	if _, ok := find(map[string]bool{u.Port(): true}); ok {
		t.Error("listed one of the app's own")
	}
	if s, err := CheckSite(context.Background(), srv.URL+"/deny"); err != nil || !s.Refuses {
		t.Error("missed that the page refuses", s, err)
	}
	if _, err := CheckSite(context.Background(), srv.URL+"/out"); err != nil {
		t.Error("followed a link away", err)
	}
	srv.Close()
	if _, err := CheckSite(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "Nothing is answering") {
		t.Error("no explanation for a page that isn't there:", err)
	}
}

func TestRefusesFrame(t *testing.T) {
	h := func(k, v string) http.Header { h := http.Header{}; h.Set(k, v); return h }
	for _, c := range []struct {
		h    http.Header
		want bool
	}{
		{http.Header{}, false},
		{h("X-Frame-Options", "SAMEORIGIN"), true},
		{h("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'"), true},
		{h("Content-Security-Policy", "frame-ancestors *"), false},
		{h("Content-Security-Policy", "default-src 'self'"), false},
	} {
		if refusesFrame(c.h) != c.want {
			t.Errorf("%v: want %v", c.h, c.want)
		}
	}
}
