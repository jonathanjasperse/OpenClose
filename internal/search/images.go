package search

// Pictures from the web, for chats where the AI shows an image. The search
// uses the same search service as web search, in its pictures category. The
// pictures themselves are downloaded here, checked, and handed back as bytes,
// so the interface only ever shows files saved on this computer.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	_ "golang.org/x/image/webp"
)

// MaxPictureBytes is the biggest picture that is downloaded.
const MaxPictureBytes = 8 << 20

// ImageResult is one picture found by a search.
type ImageResult struct {
	Title string // what the page calls it
	Src   string // where the picture itself is
	Page  string // the page it was found on
}

// Picture is a downloaded picture.
type Picture struct {
	ImageResult
	Data          []byte
	Mime          string
	Width, Height int
}

// Images returns up to n pictures matching query.
func (e *Engine) Images(ctx context.Context, query string, n int) ([]ImageResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("empty search")
	}
	var bases []string
	if e.CustomURL != nil {
		if u := strings.TrimSpace(e.CustomURL()); u != "" {
			bases = append(bases, u)
		}
	}
	if e.Sidecar.Available() {
		sctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		base, err := e.Sidecar.Start(sctx)
		cancel()
		if err == nil {
			bases = append(bases, base)
		}
	}
	if len(bases) == 0 {
		bases = e.publicInstances(ctx)
	}
	var last error
	for _, base := range bases {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ictx, cancel := context.WithTimeout(ctx, 15*time.Second)
		r, err := e.searxImages(ictx, base, query, n)
		cancel()
		if err == nil && len(r) > 0 {
			return r, nil
		}
		if err != nil {
			last = err
		}
	}
	if last == nil {
		return nil, nil
	}
	return nil, fmt.Errorf("picture search is unavailable right now (%v)", last)
}

func (e *Engine) searxImages(ctx context.Context, base, query string, n int) ([]ImageResult, error) {
	u := strings.TrimRight(base, "/") + "/search?format=json&safesearch=1&categories=images&q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("X-Real-IP", "127.0.0.1")
	req.Header.Set("User-Agent", "Mozilla/5.0 (OpenClose)")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("search server answered %s", resp.Status)
	}
	var out struct {
		Results []struct {
			Title  string `json:"title"`
			URL    string `json:"url"`
			ImgSrc string `json:"img_src"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var res []ImageResult
	for _, r := range out.Results {
		if !strings.HasPrefix(r.ImgSrc, "https://") && !strings.HasPrefix(r.ImgSrc, "http://") || seen[r.ImgSrc] {
			continue
		}
		seen[r.ImgSrc] = true
		res = append(res, ImageResult{Title: clean(r.Title), Src: r.ImgSrc, Page: r.URL})
		if len(res) >= n {
			break
		}
	}
	return res, nil
}

// publicOnly refuses connections to this computer and to private networks, so
// a picture address can't be used to reach anything but the public internet.
func publicOnly(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	ip = ip.Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || nonPublic(ip) {
		return errors.New("not a public address")
	}
	return nil
}

// Shared address space includes Tailscale. Reject special-use networks and
// IPv6 transition prefixes too, including well-known NAT64 translations.
func nonPublic(ip netip.Addr) bool {
	for _, prefix := range []string{"100.64.0.0/10", "0.0.0.0/8", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16"} {
		if netip.MustParsePrefix(prefix).Contains(ip) {
			return true
		}
	}
	return false
}

var pictureClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		DialContext:       (&net.Dialer{Timeout: 8 * time.Second, Control: publicOnly}).DialContext,
		DisableKeepAlives: true,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

// Fetch downloads one picture. It must be a real, reasonably sized PNG, JPEG,
// GIF or WebP; anything else (a web page, a huge file) is refused.
func (r ImageResult) Fetch(ctx context.Context) (*Picture, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/*")
	req.Header.Set("User-Agent", "Mozilla/5.0 (OpenClose)")
	if r.Page != "" {
		req.Header.Set("Referer", r.Page)
	}
	resp, err := pictureClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxPictureBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxPictureBytes {
		return nil, errors.New("too big")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("not a picture")
	}
	if cfg.Width < 64 || cfg.Height < 64 || cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > 32_000_000 {
		return nil, errors.New("wrong size")
	}
	mime := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}[format]
	if mime == "" {
		return nil, errors.New("not a supported picture")
	}
	return &Picture{ImageResult: r, Data: data, Mime: mime, Width: cfg.Width, Height: cfg.Height}, nil
}
