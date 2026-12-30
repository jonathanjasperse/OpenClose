// Package phone serves the personal Android companion on the desktop's
// Tailscale IPv4 address. It never starts a wildcard or LAN listener.
package phone

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/seal"
)

var tail = netip.MustParsePrefix("100.64.0.0/10")

func address() string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tailscale", "ip", "-4")
	procutil.Prepare(cmd)
	if b, err := cmd.Output(); err == nil {
		ip, err := netip.ParseAddr(strings.TrimSpace(string(b)))
		if err == nil && tail.Contains(ip) {
			return ip.String()
		}
	}
	// The Windows GUI installer may not have added its CLI to PATH yet.
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if !strings.HasPrefix(strings.ToLower(i.Name), "tailscale") || i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok {
				v, _ := netip.ParseAddr(ip.IP.String())
				if tail.Contains(v) {
					return v.String()
				}
			}
		}
	}
	return ""
}

type Status struct {
	Address string `json:"address"`
	Peer    string `json:"peer"`
	Code    string `json:"code"`
	Online  bool   `json:"online"`
	Problem string `json:"problem"`
}

// credentials are kept in phone.json, all but the connection's private key:
// Windows encrypts that for this user, and on a Mac it is in the Keychain.
// Whoever has the key could pass for this computer.
type credentials struct {
	Address, Peer string
	Cert          []byte
	Key           []byte `json:",omitempty"` // only in files from older versions
	Sealed        []byte `json:",omitempty"`
	TokenHash     [32]byte
}

var errSeal = errors.New("The key of your phone's connection couldn't be stored safely on this computer. Try pairing again.")
var errUnseal = errors.New("The key of your phone's connection can't be read on this computer any more. Turn off phone access and pair again.")

// save writes the pairing with its key sealed.
func (c credentials) save() error {
	sealed, err := seal.Seal(seal.Phone, c.Address, base64.StdEncoding.EncodeToString(c.Key))
	if err != nil {
		return errSeal
	}
	c.Key, c.Sealed = nil, sealed
	b, err := json.Marshal(c)
	if err == nil {
		err = os.WriteFile(file(), b, 0o600)
	}
	if err != nil {
		return errSeal
	}
	return nil
}

// unseal gets the key back.
func (c *credentials) unseal() error {
	if len(c.Key) > 0 {
		return nil
	}
	text, err := seal.Open(seal.Phone, c.Address, c.Sealed)
	if err != nil {
		return errUnseal
	}
	if c.Key, err = base64.StdEncoding.DecodeString(text); err != nil || len(c.Key) == 0 {
		c.Key = nil
		return errUnseal
	}
	return nil
}

func create(ip string) (credentials, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return credentials{}, err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1), IPAddresses: []net.IP{net.ParseIP(ip)},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		return credentials{}, err
	}
	key, err := x509.MarshalECPrivateKey(k)
	return credentials{Address: ip, Cert: cert, Key: key}, err
}

func file() string { return filepath.Join(paths.FilesDir(), "phone.json") }

type Server struct {
	mu            sync.Mutex
	server        *http.Server
	auth          credentials
	code, problem string
	expires       time.Time
	attempts      int
	// Wait for uploads and sends to finish before wiping the data folder.
	work sync.RWMutex
}

func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Address: s.auth.Address, Peer: s.auth.Peer, Online: s.server != nil, Problem: s.problem}
	if s.code != "" && time.Now().Before(s.expires) && s.attempts < 5 {
		sum := sha256.Sum256(s.auth.Cert)
		st.Code = hex.EncodeToString(sum[:12]) + s.code
	} else if st.Online && st.Peer == "" {
		st.Problem = "This code expired. Turn off phone access and pair again."
	}
	return st
}

// Restore only a completed pairing. Retry if Tailscale starts after OpenClose.
func (s *Server) Restore(ctx context.Context, api http.Handler) {
	s.mu.Lock()
	if data, err := os.ReadFile(file()); err == nil {
		var auth credentials
		if json.Unmarshal(data, &auth) == nil && auth.Peer != "" && auth.Address != "" {
			s.auth = auth
			// Older versions kept the key in the file as it is. The phone stays
			// paired, and if sealing fails now, the next start tries again.
			if len(auth.Key) > 0 {
				_ = auth.save()
			}
		}
	}
	s.mu.Unlock()
	go func() {
		for {
			s.mu.Lock()
			if s.auth.Peer != "" && s.server == nil {
				if err := s.auth.unseal(); err != nil {
					s.problem = err.Error() // a Keychain that is locked now may open later
				} else if address() != s.auth.Address || s.listen(api) != nil {
					s.problem = "Connect this computer to Tailscale. If its address changed, pair again."
				}
			}
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
}

func (s *Server) Pair(api http.Handler) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil || s.auth.Peer != "" {
		return errors.New("Turn off the current connection first.")
	}
	ip := address()
	if ip == "" {
		return errors.New("Open Tailscale on this computer, sign in and connect. Then try again.")
	}
	auth, err := create(ip)
	if err != nil {
		return errors.New("Couldn't create a private connection. Try again.")
	}
	s.auth = auth
	pin, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return err
	}
	s.code = fmt.Sprintf("%08d", pin)
	s.expires = time.Now().Add(10 * time.Minute)
	s.attempts = 0
	if err = s.listen(api); err != nil {
		s.auth = credentials{}
		s.code = ""
		return errors.New("Couldn't listen on the Tailscale address. Check Tailscale and close any other copy of OpenClose.")
	}
	return nil
}

func (s *Server) listen(api http.Handler) error {
	ip, err := netip.ParseAddr(s.auth.Address)
	if err != nil || !tail.Contains(ip) {
		return errors.New("invalid Tailscale address")
	}
	key, err := x509.ParseECPrivateKey(s.auth.Key)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(ip.String(), "43871"))
	if err != nil {
		return err
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 3 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{s.auth.Cert}, PrivateKey: key}}}}
	srv.Handler = s.handler(srv, api)
	s.server = srv
	s.problem = ""
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.mu.Lock()
			if s.server == srv {
				s.server = nil
				s.problem = "Phone access stopped. Check Tailscale and try again."
			}
			s.mu.Unlock()
		}
	}()
	return nil
}

func (s *Server) Close(forget bool) error {
	s.mu.Lock()
	srv := s.server
	s.server = nil
	at := s.auth.Address
	s.auth = credentials{}
	s.code, s.problem = "", ""
	var err error
	if forget {
		if at != "" {
			seal.Forget(seal.Phone, at)
		}
		err = os.Remove(file())
		if os.IsNotExist(err) {
			err = nil
		}
	}
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	s.work.Lock()
	s.work.Unlock()
	return err
}

func (s *Server) handler(srv *http.Server, api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !tail.Contains(peer.Addr()) || r.Header.Get("Origin") != "" {
			http.Error(w, "Private connection only.", 403)
			return
		}
		s.work.RLock()
		defer s.work.RUnlock()
		s.mu.Lock()
		valid := s.server == srv
		if valid && r.Method == "POST" && r.URL.Path == "/pair" {
			token := s.claim(peer.Addr().String(), r.Header.Get("X-Pair-Code"))
			s.mu.Unlock()
			if token == "" {
				http.Error(w, "Check the pairing code or start pairing again on your computer.", 403)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
			return
		}
		auth := r.Header.Get("Authorization")
		sum := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		ok := valid && peer.Addr().String() == s.auth.Peer && strings.HasPrefix(auth, "Bearer ") && subtle.ConstantTimeCompare(sum[:], s.auth.TokenHash[:]) == 1
		s.mu.Unlock()
		if !ok {
			http.Error(w, "Phone access was refused. Pair again in desktop Settings.", 401)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// The phone checks the certificate pin before sending the one-time digits.
// After five guesses a new code must be requested at the desktop.
func (s *Server) claim(peer, code string) string {
	if s.auth.Peer != "" || s.code == "" || time.Now().After(s.expires) || s.attempts >= 5 {
		return ""
	}
	s.attempts++
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.code)) != 1 {
		return ""
	}
	token := rand.Text()
	next := s.auth
	next.Peer = peer
	next.TokenHash = sha256.Sum256([]byte(token))
	if err := next.save(); err != nil {
		s.problem = err.Error()
		return ""
	}
	s.auth = next
	s.code = ""
	return token
}
