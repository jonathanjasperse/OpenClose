package search

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
)

func picture(size int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, size, size)))
	return b.Bytes()
}

func TestValidSite(t *testing.T) {
	for _, s := range []string{"tomshardware.com", "en.wikipedia.org", "xn--bcher-kva.example", "a.co"} {
		if !ValidSite(s) {
			t.Error("refused", s)
		}
	}
	for _, s := range []string{"", "localhost", "127.0.0.1", "[::1]", "a.com:8080", "a.com/b", "user@a.com", "../a.com", "A.com", "-a.com", "a..com"} {
		if ValidSite(s) {
			t.Error("accepted", s)
		}
	}
}

func TestIconLinks(t *testing.T) {
	at, _ := url.Parse("https://a.com/")
	got := iconLinks([]byte(`<head><link rel="stylesheet" href="/x.css">
		<link rel="icon" type="image/svg+xml" href="/i.svg"><link rel="mask-icon" href="/m.png">
		<link rel="icon" sizes="16x16" href="/16.png"><link rel="ICON" sizes="96x96" href="//cdn.a.com/96.png">
		<link rel="icon" sizes="512x512" href="512.png"><link rel="shortcut icon" href="http://a.com/plain.ico">
		<link rel="apple-touch-icon" href="/touch.png"><link rel="icon" href="data:image/png;base64,AA"></head>`), at)
	want := []string{"https://cdn.a.com/96.png", "https://a.com/touch.png", "https://a.com/512.png", "https://a.com/16.png"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestSiteIcon(t *testing.T) {
	ico := append([]byte{0, 0, 1, 0, 1, 0}, make([]byte, 40)...)
	files := map[string][]byte{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	get := func() ([]byte, error) { return siteIcon(context.Background(), s.Client(), s.URL+"/") }

	if _, err := get(); !errors.Is(err, ErrNoIcon) {
		t.Error("a website without an icon:", err)
	}
	files["/favicon.ico"] = []byte("<html>not here</html>")
	if _, err := get(); !errors.Is(err, ErrNoIcon) {
		t.Error("a page instead of an icon:", err)
	}
	files["/favicon.ico"] = ico
	if b, err := get(); err != nil || IconType(b) != "image/x-icon" {
		t.Error("the usual place:", err)
	}
	files["/"], files["/big.png"] = []byte(`<link rel=icon sizes=96x96 href=/big.png>`), picture(96)
	if b, err := get(); err != nil || IconType(b) != "image/png" {
		t.Error("the one its page names:", err)
	}
	files["/big.png"] = make([]byte, maxIconBytes+9)
	if b, err := get(); err != nil || IconType(b) != "image/x-icon" {
		t.Error("the next one when that is no good:", err)
	}
	s.Close()
	if _, err := get(); err == nil || errors.Is(err, ErrNoIcon) {
		t.Error("no answer is not the same as no icon:", err)
	}
}

// Nothing on this computer or its network can be reached for an icon.
func TestIconsArePublicOnly(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("reached this computer") }))
	defer s.Close()
	if _, err := siteIcon(context.Background(), iconClient, s.URL+"/"); err == nil {
		t.Error("no error")
	}
}
