package remote

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// What a chat sends must not be readable on the way. So an address on the
// internet needs https. Plain http is fine where nobody else can listen in:
// this computer, and Tailscale, which encrypts everything itself. It is allowed
// in the home network too, because hardly any server there has a certificate.

var (
	tailscale4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscale6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// near reports whether an address is this computer, in the home network or in
// the user's Tailscale network.
func near(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || tailscale4.Contains(ip) || tailscale6.Contains(ip)
}

var errPlain = errors.New("This address is on the internet, and without https others could read your chats and your key on the way. " +
	"Use an address that starts with https://, or connect the two computers with Tailscale and use the server's Tailscale address.")

// cleanAddress turns what the user typed into the address requests go to,
// without a slash at the end. Without http or https in front it takes the one
// that suits the address.
func cleanAddress(typed string) (string, error) {
	bad := errors.New("This isn't an address OpenClose can use. It looks like 100.101.102.103:8080 or https://ai.example.com/v1.")
	typed = strings.TrimSpace(typed)
	bare := !strings.Contains(typed, "://")
	if bare {
		typed = "http://" + typed
	}
	u, err := url.Parse(typed)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(typed, "\"\\ \r\n") {
		return "", bad
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" {
		return "", bad
	}
	if u.User != nil {
		return "", errors.New("Leave the name and password out of the address, and put the key in its own field.")
	}
	ip, err := netip.ParseAddr(u.Hostname())
	public := err == nil && !near(ip) || err != nil && strings.Contains(u.Hostname(), ".") && !homeName(u.Hostname())
	if public && bare {
		u.Scheme = "https"
	}
	if public && u.Scheme == "http" {
		return "", errPlain
	}
	path := strings.TrimRight(u.Path, "/")
	// People copy the address of the whole request as often as the one before it.
	for _, end := range []string{"/chat/completions", "/models"} {
		path = strings.TrimSuffix(path, end)
	}
	return u.Scheme + "://" + u.Host + path, nil
}

// homeName reports whether a name is one that only a home network or Tailscale
// gives out. What it leads to is checked again when connecting.
func homeName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, end := range []string{".ts.net", ".local", ".lan", ".home", ".internal", ".home.arpa", ".localhost"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

// client sends the requests. It never goes on to another address by itself,
// because the key would go along, and without https it connects only to
// addresses that are near, whatever a name leads to.
func newClient() *http.Client {
	dial := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	secure := &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: dial.DialContext, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: 12 * time.Second, IdleConnTimeout: 90 * time.Second,
	}
	plain := &http.Transport{
		IdleConnTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			last := error(errPlain)
			for _, ip := range ips {
				if !near(ip) {
					continue
				}
				// The address itself, so that a second lookup can't say otherwise.
				c, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
				if err == nil {
					return c, nil
				}
				last = err
			}
			return nil, last
		},
	}
	return &http.Client{
		Transport:     byScheme{secure: secure, plain: plain},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type byScheme struct{ secure, plain http.RoundTripper }

func (b byScheme) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return b.secure.RoundTrip(r)
	}
	return b.plain.RoundTrip(r)
}
