package search

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// duckduckgo reads DuckDuckGo's lightweight HTML results page. Used only
// when the private SearXNG service is unavailable (e.g. during development).
func (e *Engine) duckduckgo(ctx context.Context, query string, n int) ([]Result, error) {
	form := url.Values{"q": {query}, "kl": {""}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://html.duckduckgo.com/html/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", browserName)
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	doc, err := html.Parse(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var res []Result
	var cur *Result
	var walk func(*html.Node)
	walk = func(nd *html.Node) {
		if nd.Type == html.ElementNode {
			cls := attr(nd, "class")
			switch {
			case nd.Data == "a" && strings.Contains(cls, "result__a"):
				href := attr(nd, "href")
				if u, err := url.Parse(href); err == nil {
					if real := u.Query().Get("uddg"); real != "" {
						href = real
					}
				}
				if strings.HasPrefix(href, "//") {
					href = "https:" + href
				}
				if strings.Contains(href, "duckduckgo.com/y.js") { // ads
					cur = nil
					break
				}
				res = append(res, Result{Title: clean(textOf(nd)), URL: href, Engine: "duckduckgo"})
				cur = &res[len(res)-1]
			case strings.Contains(cls, "result__snippet") && cur != nil:
				cur.Snippet = clean(textOf(nd))
			}
		}
		for c := nd.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(res) > n {
		res = res[:n]
	}
	return res, nil
}

// Enrich downloads the top pages and adds their readable text, in parallel.
func (e *Engine) Enrich(ctx context.Context, results []Result, pages int, maxChars int) {
	var wg sync.WaitGroup
	for i := range results {
		if i >= pages {
			break
		}
		wg.Add(1)
		go func(r *Result) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 7*time.Second)
			defer cancel()
			if txt, err := e.pageText(cctx, r.URL); err == nil {
				if len(txt) > maxChars {
					txt = cutAtSentence(txt, maxChars)
				}
				r.Content = txt
			}
		}(&results[i])
	}
	wg.Wait()
}

// browserName is what the app calls itself to websites. Many turn away what
// doesn't look like a browser.
const browserName = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36"

func (e *Engine) pageText(ctx context.Context, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserName)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := e.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode != 200 || (ct != "" && !strings.Contains(ct, "html")) {
		return "", io.EOF
	}
	r, err := charset.NewReader(io.LimitReader(resp.Body, 3<<20), ct)
	if err != nil {
		return "", err
	}
	doc, err := html.Parse(r)
	if err != nil {
		return "", err
	}
	return Readable(doc), nil
}

var skipTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "nav": true, "header": true, "footer": true,
	"aside": true, "form": true, "button": true, "svg": true, "iframe": true, "select": true, "template": true,
}

var blockTags = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "li": true, "tr": true, "blockquote": true,
	"pre": true, "dd": true, "dt": true, "figcaption": true, "td": true, "th": true,
}

// Readable extracts the main text of a page: it prefers <article>/<main>,
// skips menus, ads and scripts, and keeps paragraph breaks.
func Readable(doc *html.Node) string {
	root := find(doc, "article")
	if root == nil {
		root = find(doc, "main")
	}
	if root == nil {
		root = find(doc, "body")
	}
	if root == nil {
		root = doc
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(nd *html.Node) {
		if nd.Type == html.ElementNode {
			if skipTags[nd.Data] {
				return
			}
			cls := strings.ToLower(attr(nd, "class") + " " + attr(nd, "id"))
			if strings.Contains(cls, "cookie") || strings.Contains(cls, "advert") || strings.Contains(cls, "newsletter") ||
				strings.Contains(cls, "sidebar") || strings.Contains(cls, "comment") || strings.Contains(cls, "share") {
				return
			}
			if blockTags[nd.Data] {
				t := clean(textOf(nd))
				if len(t) > 25 || strings.HasPrefix(nd.Data, "h") {
					if strings.HasPrefix(nd.Data, "h") && len(nd.Data) == 2 {
						b.WriteString("\n## ")
					}
					b.WriteString(t)
					b.WriteString("\n")
				}
				return
			}
		}
		for c := nd.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return strings.TrimSpace(b.String())
}

func find(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := find(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(nd *html.Node) {
		if nd.Type == html.TextNode {
			b.WriteString(nd.Data)
			b.WriteString(" ")
		}
		if nd.Type == html.ElementNode && skipTags[nd.Data] {
			return
		}
		for c := nd.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func cutAtSentence(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	if i := strings.LastIndexAny(cut, ".!?\n"); i > n/2 {
		cut = cut[:i+1]
	}
	return cut + " …"
}
