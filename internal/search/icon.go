package search

// The small pictures websites have for themselves, which the phone shows for
// the sources of a reply. They come from the website itself, never from a
// service that hands out icons and would learn which sites were read.

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// maxIconBytes is plenty for a picture of a few hundred pixels.
const maxIconBytes = 512 << 10

// ErrNoIcon says that a website answered and has no icon that can be shown.
var ErrNoIcon = errors.New("this website has no icon")

// siteName matches a website's name, such as en.wikipedia.org, and no address
// made of numbers.
var siteName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// ValidSite reports whether s is the name of a website.
func ValidSite(s string) bool { return len(s) <= 253 && siteName.MatchString(s) }

// iconClient follows more redirects than pictures need: some websites first
// send every visitor past their sign-in page.
var iconClient = &http.Client{
	Transport: pictureClient.Transport,
	CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) >= 8 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

// SiteIcon downloads the icon of a website.
func SiteIcon(ctx context.Context, site string) ([]byte, error) {
	if !ValidSite(site) {
		return nil, ErrNoIcon
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return siteIcon(ctx, iconClient, "https://"+site+"/")
}

func siteIcon(ctx context.Context, client *http.Client, home string) ([]byte, error) {
	answered := false
	get := func(u, accept string, most int64) ([]byte, *url.URL) {
		// One that takes long leaves time for the others.
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, nil
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", browserName)
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil
		}
		defer resp.Body.Close()
		answered = true
		if resp.StatusCode != http.StatusOK {
			return nil, nil
		}
		// Of a page only the start matters, where its icons are named.
		data, err := io.ReadAll(io.LimitReader(resp.Body, most))
		if err != nil {
			return nil, nil
		}
		return data, resp.Request.URL
	}
	var tries []string
	if page, at := get(home, "text/html", 1<<20); page != nil {
		tries = iconLinks(page, at)
	}
	tries = append(tries[:min(len(tries), 2)], strings.TrimSuffix(home, "/")+"/favicon.ico")
	for _, u := range tries {
		if data, _ := get(u, "image/*", maxIconBytes+1); len(data) <= maxIconBytes && IconType(data) != "" {
			return data, nil
		}
	}
	if !answered || ctx.Err() != nil {
		return nil, errors.New("this website didn't answer")
	}
	return nil, ErrNoIcon
}

// iconLinks lists the icons a page names, the best one first: the smallest
// that is still sharp on a phone, or else the biggest. Drawings (SVG) are left
// out, because they are little programs rather than pictures.
func iconLinks(page []byte, at *url.URL) []string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil
	}
	const sharp = 64
	type icon struct {
		url  string
		size int
	}
	var icons []icon
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "link" {
			rel := strings.Fields(strings.ToLower(attr(n, "rel")))
			touch := slices.Contains(rel, "apple-touch-icon") || slices.Contains(rel, "apple-touch-icon-precomposed")
			u, err := at.Parse(strings.TrimSpace(attr(n, "href")))
			if (touch || slices.Contains(rel, "icon")) && err == nil && u.Scheme == at.Scheme && attr(n, "href") != "" &&
				!strings.Contains(attr(n, "type"), "svg") && !strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
				size := 32
				if touch {
					size = 180
				}
				if w, _, ok := strings.Cut(strings.ToLower(attr(n, "sizes")), "x"); ok {
					if px, err := strconv.Atoi(strings.TrimSpace(w)); err == nil {
						size = px
					}
				}
				icons = append(icons, icon{u.String(), size})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	slices.SortStableFunc(icons, func(a, b icon) int {
		switch {
		case a.size >= sharp && b.size >= sharp:
			return a.size - b.size
		default:
			return b.size - a.size
		}
	})
	var urls []string
	for _, i := range icons {
		if !slices.Contains(urls, i.url) {
			urls = append(urls, i.url)
		}
	}
	return urls
}

// IconType says what kind of picture an icon is, or "" if it is none.
func IconType(data []byte) string {
	// An .ico file: its mark, and how many pictures it holds.
	if len(data) > 22 && bytes.HasPrefix(data, []byte{0, 0, 1, 0}) && data[4] > 0 && data[5] == 0 {
		return "image/x-icon"
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 8 || cfg.Height < 8 || cfg.Width > 2048 || cfg.Height > 2048 {
		return ""
	}
	return map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}[format]
}
