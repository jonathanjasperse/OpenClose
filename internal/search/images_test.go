package search

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchRefusesThisComputer(t *testing.T) {
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 100, 100)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(img.Bytes()) }))
	defer srv.Close()
	// The test server is on 127.0.0.1, which pictures may never be fetched from.
	if _, err := (ImageResult{Src: srv.URL}).Fetch(context.Background()); err == nil {
		t.Fatal("fetched a picture from this computer")
	}
}

func TestPublicOnly(t *testing.T) {
	for addr, ok := range map[string]bool{"8.8.8.8:443": true, "100.80.45.1:443": false, "[::ffff:100.64.0.1]:443": false, "[64:ff9b::7f00:1]:443": false, "127.0.0.1:80": false, "192.168.1.5:80": false, "10.0.0.1:80": false, "[::1]:80": false, "169.254.1.1:80": false} {
		if (publicOnly("tcp", addr, nil) == nil) != ok {
			t.Errorf("%s: want allowed=%v", addr, ok)
		}
	}
}
