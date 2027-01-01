package coding

// Pages on this computer for the side panel's browser: finding the web apps
// that are running, and checking one before it is shown.

import (
	"context"
	"crypto/tls"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Site is a page on this computer.
type Site struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	AI    bool   `json:"ai"` // the AI is running it
	// Refuses says the page can't be shown inside another window: it says so
	// itself, or its address ends in .localhost, which the panel leaves out
	// because the app's own page has one.
	Refuses bool `json:"refuses"`
}

// devPorts are where common tools serve what is being worked on.
var devPorts = []int{
	1234, 1313, 3000, 3001, 3002, 3333, 4000, 4173, 4200, 4321, 5000, 5001, 5173, 5174, 5175, 5500, 5501,
	6006, 7000, 7860, 8000, 8001, 8008, 8080, 8081, 8082, 8088, 8501, 8787, 8888, 9000, 9090, 9292, 24678,
}

var errOnlyLocal = errors.New("Only pages on this computer can be shown here, like localhost:3000. Open other sites in your web browser.")

// LocalAddress turns what someone typed, such as 3000, localhost:3000/about or
// 127.0.0.1:8080, into the address of a page on this computer.
func LocalAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return "", errors.New("Type an address on this computer, like localhost:3000.")
	case !strings.Contains(raw, "://"):
		head, rest := raw, ""
		if i := strings.IndexAny(raw, "/?#"); i >= 0 {
			head, rest = raw[:i], raw[i:]
		}
		if head = strings.TrimPrefix(head, ":"); isPort(head) {
			head = "localhost:" + head
		}
		if rest != "" && rest[0] != '/' {
			rest = "/" + rest
		}
		raw = "http://" + head + rest
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errOnlyLocal
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "0.0.0.0" || host == "::" || host == "::1":
		host = "localhost" // the same place, by a name every browser takes
	case host == "localhost" || host == "127.0.0.1" || strings.HasSuffix(host, ".localhost"):
	default:
		return "", errOnlyLocal
	}
	if p := u.Port(); p != "" {
		if !isPort(p) {
			return "", errors.New("The number after the colon must be between 1 and 65535, like localhost:3000.")
		}
		u.Host = host + ":" + p
	} else {
		u.Host = host
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

func isPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0 && n < 65536
}

// DialSite connects to a port on this computer, and never to another one.
func DialSite(ctx context.Context, port string) (net.Conn, error) {
	var d net.Dialer
	var last error
	for _, ip := range []string{"127.0.0.1", "::1"} {
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// localOnly fetches from this computer and follows no link away from it.
var localOnly = &http.Client{
	Timeout: 8 * time.Second,
	Transport: &http.Transport{
		Proxy: nil, DisableKeepAlives: true, TLSClientConfig: &tls.Config{},
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return DialSite(ctx, port)
		},
	},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if _, err := LocalAddress(r.URL.String()); err != nil || len(via) > 8 {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

var titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func fetchSite(ctx context.Context, address string) (Site, *http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Site{}, nil, err
	}
	r.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	res, err := localOnly.Do(r)
	if err != nil {
		return Site{}, nil, err
	}
	defer res.Body.Close()
	s := Site{URL: address, Refuses: refusesFrame(res.Header) || strings.HasSuffix(r.URL.Hostname(), ".localhost")}
	if strings.Contains(res.Header.Get("Content-Type"), "html") {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if m := titleTag.FindSubmatch(body); m != nil {
			title := []rune(strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " "))
			s.Title = string(title[:min(len(title), 80)])
		}
	}
	return s, res, nil
}

// refusesFrame reads the two headers a page uses to say it may not be shown
// inside another one.
func refusesFrame(h http.Header) bool {
	for _, policy := range h.Values("Content-Security-Policy") {
		for _, part := range strings.Split(policy, ";") {
			f := strings.Fields(strings.ToLower(part))
			if len(f) == 0 || f[0] != "frame-ancestors" {
				continue
			}
			for _, from := range f[1:] {
				if from == "*" || from == "http:" {
					return false
				}
			}
			return true // this one overrides the older header
		}
	}
	x := strings.ToUpper(strings.TrimSpace(h.Get("X-Frame-Options")))
	return x == "DENY" || x == "SAMEORIGIN"
}

// CheckSite looks at a page on this computer before it is shown, so a page
// that isn't there gets an explanation rather than a blank panel.
func CheckSite(ctx context.Context, raw string) (Site, error) {
	address, err := LocalAddress(raw)
	if err != nil {
		return Site{}, err
	}
	s, _, err := fetchSite(ctx, address)
	if err == nil {
		return s, nil
	}
	u, _ := url.Parse(address)
	var cert *tls.CertificateVerificationError
	var slow net.Error
	switch {
	case errors.As(err, &cert):
		return Site{}, errors.New("This page uses a security certificate made on this computer, which can't be shown here. Open it in your web browser instead.")
	case errors.As(err, &slow) && slow.Timeout():
		return Site{URL: address}, nil // slow to start, but something is there
	}
	return Site{}, errors.New("Nothing is answering at " + u.Host + ". Start your app first, for example in a terminal here, then try again.")
}

// Sites finds the web apps running on this computer: those at the addresses
// given, and at the ports development tools commonly use. skip are the app's
// own.
func Sites(ctx context.Context, known []string, skip map[string]bool) []Site {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	seen, addresses := map[string]bool{}, []string{}
	add := func(raw string) {
		address, err := LocalAddress(raw)
		if err != nil {
			return
		}
		u, _ := url.Parse(address)
		if p := u.Port(); !seen[p] && !skip[p] && len(addresses) < 80 {
			seen[p] = true
			addresses = append(addresses, address)
		}
	}
	for _, k := range known {
		add(k)
	}
	for _, p := range devPorts {
		add(strconv.Itoa(p))
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		found = []Site{}
	)
	for _, address := range addresses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !answers(address) {
				return
			}
			s, res, err := fetchSite(ctx, address)
			if err != nil {
				return
			}
			// Other programs use these ports too. One that has neither a page
			// nor an answer for a plain request isn't something to look at.
			if s.Title == "" && res.StatusCode >= 400 && !strings.Contains(res.Header.Get("Content-Type"), "html") {
				return
			}
			mu.Lock()
			found = append(found, s)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].URL < found[j].URL })
	return found
}
