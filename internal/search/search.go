// Package search provides free, key-less web search. It runs a private
// SearXNG instance bundled with the app and falls back to public SearXNG
// servers and a built-in DuckDuckGo reader if needed.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Content string `json:"content,omitempty"` // readable page text, when fetched
	Engine  string `json:"engine,omitempty"`
}

type Engine struct {
	Sidecar   *Sidecar
	CustomURL func() string // optional user-configured SearXNG

	mu        sync.Mutex
	public    []string
	publicAt  time.Time
	client    *http.Client
	lastWorks string
}

func New() *Engine {
	return &Engine{
		Sidecar: NewSidecar(),
		client: &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment, MaxIdleConnsPerHost: 4,
		}},
	}
}

// Warm starts the private search service early (when the user turns web
// search on) so the first search is instant.
func (e *Engine) Warm() {
	go e.Sidecar.Start(context.Background())
}

func (e *Engine) Close() { e.Sidecar.Stop() }

// Search returns up to n results for query.
func (e *Engine) Search(ctx context.Context, query string, n int) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("empty search")
	}
	var errs []string

	if e.CustomURL != nil {
		if u := strings.TrimSpace(e.CustomURL()); u != "" {
			if r, err := e.searx(ctx, u, query, n); err == nil && len(r) > 0 {
				return r, nil
			} else if err != nil {
				errs = append(errs, err.Error())
			}
		}
	}

	if e.Sidecar.Available() {
		sctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		base, err := e.Sidecar.Start(sctx)
		cancel()
		if err == nil {
			if r, err := e.searx(ctx, base, query, n); err == nil && len(r) > 0 {
				return r, nil
			} else if err != nil {
				errs = append(errs, "local: "+err.Error())
			}
		} else {
			errs = append(errs, "local: "+err.Error())
		}
	}

	if r, err := e.duckduckgo(ctx, query, n); err == nil && len(r) > 0 {
		return r, nil
	} else if err != nil {
		errs = append(errs, "ddg: "+err.Error())
	}

	for _, inst := range e.publicInstances(ctx) {
		if ctx.Err() != nil {
			break
		}
		ictx, cancel := context.WithTimeout(ctx, 6*time.Second)
		r, err := e.searx(ictx, inst, query, n)
		cancel()
		if err == nil && len(r) > 0 {
			return r, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("web search is unavailable right now (%s)", strings.Join(errs, "; "))
}

func (e *Engine) searx(ctx context.Context, base, query string, n int) ([]Result, error) {
	u := strings.TrimRight(base, "/") + "/search?format=json&safesearch=1&q=" + url.QueryEscape(query)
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
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
			Engine  string `json:"engine"`
		} `json:"results"`
		Infoboxes []struct {
			Infobox string `json:"infobox"`
			Content string `json:"content"`
			ID      string `json:"id"`
		} `json:"infoboxes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var res []Result
	for _, r := range out.Results {
		if r.URL == "" || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		res = append(res, Result{Title: clean(r.Title), URL: r.URL, Snippet: clean(r.Content), Engine: r.Engine})
		if len(res) >= n {
			break
		}
	}
	return res, nil
}

// publicInstances lists public SearXNG servers from searx.space (cached).
func (e *Engine) publicInstances(ctx context.Context) []string {
	e.mu.Lock()
	if time.Since(e.publicAt) < 6*time.Hour && len(e.public) > 0 {
		list := e.public
		e.mu.Unlock()
		return list
	}
	e.mu.Unlock()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://searx.space/data/instances.json", nil)
	resp, err := e.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var data struct {
		Instances map[string]struct {
			NetworkType string `json:"network_type"`
			HTTP        struct {
				Status int `json:"status_code"`
			} `json:"http"`
			Timing struct {
				Search struct {
					SuccessPercentage float64 `json:"success_percentage"`
				} `json:"search"`
			} `json:"timing"`
		} `json:"instances"`
	}
	if json.NewDecoder(resp.Body).Decode(&data) != nil {
		return nil
	}
	var list []string
	for u, inst := range data.Instances {
		if inst.NetworkType == "normal" && inst.HTTP.Status == 200 && inst.Timing.Search.SuccessPercentage >= 90 {
			list = append(list, u)
		}
		if len(list) >= 6 {
			break
		}
	}
	e.mu.Lock()
	e.public, e.publicAt = list, time.Now()
	e.mu.Unlock()
	return list
}

func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Site returns a friendly host name for a URL ("nytimes.com").
func Site(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return strings.TrimPrefix(p.Hostname(), "www.")
}
