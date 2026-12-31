package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func answer(t *testing.T, status int, body string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agent := r.Header.Get("User-Agent"); agent != "OpenClose" {
			t.Errorf("the request says more than it needs to: %q", agent)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	old := latest
	latest = srv.URL
	t.Cleanup(func() { latest = old; srv.Close() })
}

func TestLatest(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	answer(t, 200, `{"tag_name":"v2.10.0","assets":[
		{"name":"OpenClose-Android-2.10.0.apk","state":"uploaded","size":5,"digest":"sha256:`+sum+`"},
		{"name":"OpenClose-2.10.0-macOS-arm64.dmg","state":"starter","size":5,"digest":"sha256:`+sum+`"},
		{"name":"OpenClose-2.10.0-macOS-x64.dmg","state":"uploaded","size":5,"digest":null},
		{"name":"OpenClose-Setup-2.10.0.exe","state":"uploaded","size":7,"digest":"sha256:`+sum+`","browser_download_url":"https://example.com/x.exe"}]}`)
	r, err := Latest(context.Background(), "windows", "amd64")
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	if r.URL() != "https://github.com/jonathanjasperse/OpenClose/releases/download/v2.10.0/OpenClose-Setup-2.10.0.exe" || r.Size != 7 || r.SHA256 != sum {
		t.Errorf("got %+v", r)
	}
	// Not uploaded whole, without a checksum, and not made at all.
	for _, c := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}} {
		if r, err := Latest(context.Background(), c[0], c[1]); r != nil || err != nil {
			t.Errorf("%v got %+v, %v", c, r, err)
		}
	}
}

func TestLatestRefuses(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
	}{{403, `{}`}, {200, `<html>`}, {200, `{"tag_name":"v1.2.3/../../x"}`}, {200, `{"tag_name":"nightly"}`}} {
		answer(t, c.status, c.body)
		if r, err := Latest(context.Background(), "windows", "amd64"); r != nil || err == nil {
			t.Errorf("%v got %+v, %v", c, r, err)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.3.2", "1.3.1", true}, {"1.10.0", "1.9.9", true}, {"2.0.0", "1.9.9", true}, {"1.3.1", "1.3.1", false}, {"1.3.0", "1.3.1", false},
		{"1.4", "1.3.1", false}, {"", "1.3.1", false}, {"-1.0.0", "0.0.0", false}} {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%q, %q) isn't %v", c.a, c.b, c.want)
		}
	}
}

func TestCheckAndTidy(t *testing.T) {
	dir := t.TempDir()
	sum := sha256.Sum256([]byte("good"))
	r := Release{Version: "1.4.0", Name: "OpenClose-Setup-1.4.0.exe", Size: 4, SHA256: hex.EncodeToString(sum[:])}
	write := func(r Release, text string) {
		if err := os.MkdirAll(filepath.Dir(r.Path(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.Path(dir), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r.Downloaded(dir) || r.Check(dir) == nil {
		t.Error("nothing was downloaded yet")
	}
	write(r, "good")
	if !r.Downloaded(dir) || r.Check(dir) != nil {
		t.Error("the right file was refused")
	}
	Tidy(dir, "1.3.1")
	if !r.Downloaded(dir) {
		t.Error("an update still to be installed was deleted")
	}
	write(r, "evil")
	if r.Check(dir) == nil || r.Downloaded(dir) {
		t.Error("a changed file has to be refused and deleted")
	}
	write(r, "good")
	Tidy(dir, "1.4.0")
	if r.Downloaded(dir) {
		t.Error("an installer that was used is still there")
	}
}
