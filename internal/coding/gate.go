package coding

// When the user lets commands download packages, a run's web requests go to
// a gatekeeper in OpenClose instead of to a proxy that leads nowhere. It
// passes on requests to packageHosts, the official homes of code libraries
// and build tools, and refuses every other site, noting which so the AI can
// be told. It sees which sites are asked for, not what is sent: secure
// connections pass through it unread.
//
// Programs find the gatekeeper through their proxy settings. On macOS the
// sandbox also refuses any connection that leaves the computer, so it is the
// only way out; on Windows and Linux a program that ignores the settings
// could go around it, as it could go around the proxy that leads nowhere.

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"
)

// packageHosts are the sites commands may download from when the user allows
// it. A name starting with a dot covers every site under it.
var packageHosts = []string{
	// JavaScript: npm and Yarn, and Node.js itself for the files native
	// packages are built with
	"registry.npmjs.org", "registry.yarnpkg.com", "repo.yarnpkg.com", "nodejs.org",
	// Python
	"pypi.org", "files.pythonhosted.org",
	// Go modules, their checksums and newer Go versions
	"proxy.golang.org", "sum.golang.org",
	// GitHub and GitLab, home of JUCE, pluginval, CMake, Ninja and most C and
	// C++ libraries, and of many tools' releases
	"github.com", "codeload.github.com", "api.github.com", ".githubusercontent.com", "gitlab.com",
	// C and C++ packages from Conan Center, and CMake
	"center2.conan.io", "center.conan.io", "cmake.org",
	// .NET packages, including the WiX installer tools, and NuGet itself
	"api.nuget.org", "www.nuget.org", "globalcdn.nuget.org", "dist.nuget.org",
	// Java, Kotlin and Android: Maven Central, Google's Maven site and Android
	// tools, and Gradle with its plugins
	"repo.maven.apache.org", "repo1.maven.org", "maven.google.com", "dl.google.com",
	"services.gradle.org", "downloads.gradle.org", "plugins.gradle.org", "plugins-artifacts.gradle.org",
	// Installer tools: NSIS from SourceForge, and Inno Setup
	"sourceforge.net", ".sourceforge.net", "jrsoftware.org", ".jrsoftware.org",
}

// packageSiteNames names packageHosts for the AI.
const packageSiteNames = "npm, PyPI, Go's module proxy, GitHub, GitLab, Conan Center, NuGet, Maven Central, Google's Maven site, Gradle, cmake.org, SourceForge and jrsoftware.org"

// packageSite says whether host is one of packageHosts. Addresses are never
// package sites: only names can be checked.
func packageSite(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return false
	}
	for _, h := range packageHosts {
		if host == h || strings.HasPrefix(h, ".") && strings.HasSuffix(host, h) {
			return true
		}
	}
	return false
}

// gate is the gatekeeper for one run. It lives as long as the run's copy.
type gate struct {
	ln  net.Listener
	srv *http.Server
	// allow and dial are packageSite and dialPublic, except in tests.
	allow func(host string) bool
	dial  func(ctx context.Context, network, addr string) (net.Conn, error)

	plain     *http.Transport // for plain web requests, made when first needed
	plainOnce sync.Once

	mu      sync.Mutex
	conns   map[net.Conn]bool // open connections through the gate
	refused []string          // sites asked for that it refused, in order
	closed  bool
}

func openGate() (*gate, error) { return startGate(packageSite, dialPublic) }

func startGate(allow func(string) bool, dial func(context.Context, string, string) (net.Conn, error)) (*gate, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("could not prepare the downloads for this command")
	}
	g := &gate{ln: ln, allow: allow, dial: dial, conns: map[net.Conn]bool{}}
	g.srv = &http.Server{Handler: g, ReadHeaderTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go func() { _ = g.srv.Serve(ln) }()
	return g, nil
}

// url is where programs find the gate, as their proxy.
func (g *gate) url() string { return "http://" + g.ln.Addr().String() }

// close stops the gate and every download still going through it.
func (g *gate) close() {
	g.mu.Lock()
	g.closed = true
	conns := g.conns
	g.conns = map[net.Conn]bool{}
	g.mu.Unlock()
	_ = g.srv.Close()
	g.plainOnce.Do(func() {})
	if g.plain != nil {
		g.plain.CloseIdleConnections()
	}
	for c := range conns {
		_ = c.Close()
	}
}

// forget clears the sites refused so far, so the next run reports its own.
func (g *gate) forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refused = nil
}

// refusedSites are the sites the gate refused, each once.
func (g *gate) refusedSites() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.refused...)
}

func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		g.tunnel(w, r)
		return
	}
	// A plain web request, which a proxy is sent with the whole address.
	if !r.URL.IsAbs() || r.URL.Scheme != "http" {
		http.Error(w, "This is OpenClose's gatekeeper for downloads. Use it as a proxy.", http.StatusBadRequest)
		return
	}
	host, port := r.URL.Hostname(), r.URL.Port()
	if port != "" && port != "80" || !g.allow(host) {
		g.refuse(w, host, port, "80")
		return
	}
	g.plainOnce.Do(func() {
		g.plain = &http.Transport{DialContext: g.dial, ResponseHeaderTimeout: 2 * time.Minute, IdleConnTimeout: 30 * time.Second}
	})
	if g.plain == nil {
		http.Error(w, "The command has ended.", http.StatusServiceUnavailable)
		return
	}
	(&httputil.ReverseProxy{
		Rewrite:   func(*httputil.ProxyRequest) {}, // the address is already whole
		Transport: g.plain,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "Could not reach "+host+".", http.StatusBadGateway)
		},
	}).ServeHTTP(w, r)
}

// tunnel passes a secure connection through to a package site unread.
func (g *gate) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "443"
	}
	if port != "443" || !g.allow(host) {
		g.refuse(w, host, port, "443")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	up, err := g.dial(ctx, "tcp", net.JoinHostPort(host, port))
	cancel()
	if err != nil {
		http.Error(w, "Could not reach "+host+".", http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "Could not connect.", http.StatusInternalServerError)
		return
	}
	down, buf, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	if !g.track(down, up) {
		return
	}
	defer g.untrack(down, up)
	if _, err := io.WriteString(down, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	// Each side's end of sending is passed on, so a download isn't cut short.
	var wg sync.WaitGroup
	pipe := func(to net.Conn, from io.Reader) {
		defer wg.Done()
		_, _ = io.Copy(to, from)
		if c, ok := to.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		} else {
			_ = to.Close()
		}
	}
	wg.Add(2)
	go pipe(up, buf.Reader) // what the program already sent comes first
	go pipe(down, up)
	wg.Wait()
}

// refuse turns a request away and notes the site, so the AI can be told.
func (g *gate) refuse(w http.ResponseWriter, host, port, usual string) {
	site := host
	if port != "" && port != usual {
		site = net.JoinHostPort(host, port)
	}
	g.mu.Lock()
	known := false
	for _, s := range g.refused {
		known = known || s == site
	}
	if !known && len(g.refused) < 12 {
		g.refused = append(g.refused, site)
	}
	g.mu.Unlock()
	http.Error(w, "OpenClose lets commands download only from package sites, and "+site+" isn't one.", http.StatusForbidden)
}

// track notes a tunnel's two connections so close can end them. It says no,
// and closes them, once the gate is closed.
func (g *gate) track(cs ...net.Conn) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		for _, c := range cs {
			_ = c.Close()
		}
		return false
	}
	for _, c := range cs {
		g.conns[c] = true
	}
	return true
}

func (g *gate) untrack(cs ...net.Conn) {
	g.mu.Lock()
	for _, c := range cs {
		delete(g.conns, c)
	}
	g.mu.Unlock()
	for _, c := range cs {
		_ = c.Close()
	}
}

// dialPublic connects to a site on the internet. A name that leads to this
// computer or its local network is refused, so the gate can't be used to
// reach them.
func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if ip := ap.Addr().Unmap(); !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return errors.New("that name leads to this computer or its network, not the internet")
		}
		return nil
	}}
	return d.DialContext(ctx, network, addr)
}
