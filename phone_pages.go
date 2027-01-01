package main

// The web pages of a project, open on the phone. The phone runs a page itself,
// as its browser would: only the page's connections come here, one by one, and
// each is passed on to the app that serves the page on this computer. A project
// that is only files needs no such app, and its files are served from here.
//
// The phone never names an address. It picks from a list made here, of the
// pages that are really running on this computer, and nothing else can be
// reached.

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openclose/internal/coding"
	"openclose/internal/terminal"
)

const maxPageConns = 200

var errPagesOff = errors.New("To open project pages here, open Settings in OpenClose on the computer and turn on “Open project pages on your phone” under Android phone.")

type phonePages struct {
	mu     sync.Mutex
	listed map[string]bool       // the ports the phone was offered
	conns  map[net.Conn]struct{} // to the phone
}

// close ends every connection of the pages open on the phone.
func (p *phonePages) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for c := range p.conns {
		_ = c.Close()
	}
	p.listed = nil
}

type phonePage struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Port   int    `json:"port"` // where the phone should show it, if it can
	Path   string `json:"path"`
	Mine   bool   `json:"mine"` // it belongs to this chat
}

func (a *App) pageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /pages", endpoint(a.phoneListPages))
	mux.HandleFunc("GET /page/{id}", a.phoneOpenPage)
}

// namedSite finds addresses on this computer, as frontend/src/lib/addresses.ts does.
var namedSite = regexp.MustCompile(`(?i)http://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\])(?::\d{1,5})?(?:/[^\s"'<>)\]` + "`" + `]*)?`)

// phoneListPages lists what the phone can open from a chat, or from projects
// picked for a new one.
func (a *App) phoneListPages(q struct {
	ID      string   `json:"id"`
	Folders []string `json:"folders"`
}) (any, error) {
	if a.store.Settings().NoPhonePages {
		return nil, errPagesOff
	}
	folders := q.Folders
	var named []string
	if phoneID.MatchString(q.ID) {
		if c, err := a.store.GetChat(q.ID); err == nil {
			folders = c.Folders
			named = a.chats.Addresses(q.ID)
			for _, m := range c.Messages[max(0, len(c.Messages)-40):] {
				if m.Role == "assistant" {
					named = append(named, namedSite.FindAllString(m.Content, 20)...)
				}
			}
			a.phoneRan.mu.Lock()
			if r := a.phoneRan.chats[q.ID]; r != nil {
				named = append(named, namedSite.FindAllString(terminal.Plain(r.out), 20)...)
			}
			a.phoneRan.mu.Unlock()
		}
	}
	mine := map[string]bool{}
	for i, raw := range named {
		if at, err := coding.LocalAddress(strings.TrimRight(raw, ".,;:*_")); err == nil {
			named[i] = at
			mine[port(at)] = true
		}
	}
	slices.Reverse(named) // what was named last is where its app is now

	out, listed := []phonePage{}, map[string]bool{}
	for _, s := range a.localSites(context.Background(), q.ID, named) {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "http" || strings.HasSuffix(u.Hostname(), ".localhost") {
			continue // these need a name or a certificate that only works here
		}
		at := cmp.Or(u.Port(), "80")
		n, _ := strconv.Atoi(at)
		listed[at] = true
		out = append(out, phonePage{ID: "p" + at, Title: s.Title, Detail: u.Host, Port: n, Path: u.RequestURI(), Mine: mine[u.Port()]})
	}
	for _, f := range coding.List() {
		if !slices.Contains(folders, f.ID) {
			continue
		}
		for _, p := range coding.Pages(f.ID) {
			id := "f" + f.ID + p.Dir
			name := strings.TrimPrefix(p.Dir+"/"+p.File, "/")
			path := "/"
			if p.File != "index.html" {
				path += url.PathEscape(p.File)
			}
			// Always the same place, so a page finds what it kept there.
			out = append(out, phonePage{ID: id, Title: p.Title, Detail: name + " in " + f.Name,
				Port: 20000 + int(crc32.ChecksumIEEE([]byte(id))%20000), Path: path, Mine: true})
		}
	}
	slices.SortStableFunc(out, func(x, y phonePage) int {
		if x.Mine == y.Mine {
			return 0
		}
		if x.Mine {
			return -1
		}
		return 1
	})
	a.pages.mu.Lock()
	a.pages.listed = listed
	a.pages.mu.Unlock()
	return out, nil
}

var pageID = regexp.MustCompile(`^(?:p([0-9]{1,5})|f([0-9a-f]{18})([a-z]*))$`)

// phoneOpenPage turns the phone's request into one connection of a page.
func (a *App) phoneOpenPage(w http.ResponseWriter, r *http.Request) {
	if a.store.Settings().NoPhonePages {
		http.Error(w, errPagesOff.Error(), http.StatusForbidden)
		return
	}
	id := pageID.FindStringSubmatch(r.PathValue("id"))
	if id == nil || id[3] != "" && !coding.PageDir(id[3]) || r.Header.Get("Upgrade") != "openclose-page" {
		http.Error(w, "This page isn't available.", http.StatusBadRequest)
		return
	}
	var app net.Conn
	if id[1] != "" {
		a.pages.mu.Lock()
		ok := a.pages.listed[id[1]]
		a.pages.mu.Unlock()
		if !ok {
			http.Error(w, "Open this page again from its chat.", http.StatusForbidden)
			return
		}
		var err error
		if app, err = coding.DialSite(r.Context(), id[1]); err != nil {
			http.Error(w, "Nothing is answering there any more. Start the app again on your computer.", http.StatusBadGateway)
			return
		}
	} else if _, err := coding.Directory(id[2]); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	raw, rest, err := http.NewResponseController(w).Hijack()
	if err != nil {
		if app != nil {
			app.Close()
		}
		http.Error(w, "This page isn't available.", http.StatusInternalServerError)
		return
	}
	_ = raw.SetDeadline(time.Time{})
	phone := pageConn{raw, rest.Reader}
	if !a.pages.keep(raw) {
		raw.Close()
		if app != nil {
			app.Close()
		}
		return
	}
	// The setting may have been switched off since it was looked at.
	if a.store.Settings().NoPhonePages {
		raw.Close()
	}
	// This request is over for the server: a page can stay open for hours.
	go func() {
		defer a.pages.drop(raw)
		defer raw.Close()
		if _, err := io.WriteString(raw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: openclose-page\r\n\r\n"); err != nil {
			if app != nil {
				app.Close()
			}
			return
		}
		if app == nil {
			one := &oneConn{conn: phone, done: make(chan struct{})}
			srv := &http.Server{Handler: coding.ServePage(id[2], id[3]), ReadHeaderTimeout: time.Minute, IdleTimeout: 5 * time.Minute,
				ConnState: func(_ net.Conn, s http.ConnState) {
					if s == http.StateClosed {
						one.Close()
					}
				}}
			_ = srv.Serve(one)
			return
		}
		defer app.Close()
		go func() {
			_, _ = io.Copy(app, phone)
			if t, ok := app.(*net.TCPConn); ok {
				_ = t.CloseWrite()
			}
		}()
		_, _ = io.Copy(raw, app)
	}()
}

func (p *phonePages) keep(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.conns) >= maxPageConns {
		return false
	}
	if p.conns == nil {
		p.conns = map[net.Conn]struct{}{}
	}
	p.conns[c] = struct{}{}
	return true
}

func (p *phonePages) drop(c net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.conns, c)
}

// pageConn also gives what the server had read ahead.
type pageConn struct {
	net.Conn
	r *bufio.Reader
}

func (c pageConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// oneConn is a listener with a single connection, for http.Server.
type oneConn struct {
	conn  net.Conn
	done  chan struct{}
	given bool
	once  sync.Once
}

func (l *oneConn) Accept() (net.Conn, error) {
	if !l.given {
		l.given = true
		return l.conn, nil
	}
	<-l.done
	return nil, net.ErrClosed
}
func (l *oneConn) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *oneConn) Addr() net.Addr { return l.conn.LocalAddr() }
