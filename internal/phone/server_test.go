package phone

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"openclose/internal/chat"
)

func TestPairOnceAndForget(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	auth, err := create("100.70.1.1")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{}
	s := &Server{server: srv, auth: auth, code: "00001234", expires: time.Now().Add(time.Minute)}
	pin := sha256.Sum256(auth.Cert)
	if got := s.Status().Code; got != hex.EncodeToString(pin[:12])+"00001234" {
		t.Fatal("wrong certificate pin")
	}
	handler := s.handler(srv, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	req := func(ip, path, code, token, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.RemoteAddr = ip + ":12345"
		r.Header.Set("X-Pair-Code", code)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	peer := "100.83.2.3"
	for _, ip := range []string{"192.168.2.4", "127.0.0.1", "100.128.0.1"} {
		if req(ip, "/pair", s.code, "", "").Code != 403 {
			t.Fatal("accepted non-tailnet peer")
		}
	}
	if req(peer, "/pair", s.code, "", "https://example.com").Code != 403 ||
		req(peer, "/pair", "00001111", "", "").Code != 403 || req(peer, "/chat", "", "", "").Code != 401 {
		t.Fatal("failed closed checks")
	}
	w := req(peer, "/pair", s.code, "", "")
	var result struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Token) < 20 {
		t.Fatal("pair failed")
	}
	data, err := os.ReadFile(file())
	if err != nil || strings.Contains(string(data), result.Token) {
		t.Fatal("stored raw credential or missing file")
	}
	if key := base64.StdEncoding.EncodeToString(auth.Key); runtime.GOOS != "linux" && strings.Contains(string(data), key[:40]) {
		t.Fatal("the private key can be read in the file")
	}
	if req(peer, "/pair", "00001234", "", "").Code != 403 || s.Status().Code != "" {
		t.Fatal("pairing reused")
	}
	if req(peer, "/chat", "", result.Token, "").Code != 204 ||
		req(peer, "/chat", "", "other", "").Code != 401 ||
		req("100.83.2.4", "/chat", "", result.Token, "").Code != 401 {
		t.Fatal("peer and bearer check")
	}
	if err := s.Close(true); err != nil {
		t.Fatal(err)
	}
	if req(peer, "/chat", "", result.Token, "").Code != 401 {
		t.Fatal("forgotten session still accepted")
	}
	if _, err := os.Stat(file()); !os.IsNotExist(err) {
		t.Fatal("credential not removed")
	}
}

// A phone paired before the key was sealed stays paired, and the file loses
// the key it held.
func TestSealsAnOlderKey(t *testing.T) {
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	auth, err := create("100.70.1.2")
	if err != nil {
		t.Fatal(err)
	}
	key := auth.Key
	auth.Peer = "100.83.2.3"
	auth.TokenHash = sha256.Sum256([]byte("made-up token"))
	old, _ := json.Marshal(auth)
	if err := os.WriteFile(file(), old, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // only the first look, with no Tailscale needed
	s := &Server{}
	s.Restore(ctx, http.NotFoundHandler())
	s.mu.Lock()
	now := s.auth
	s.mu.Unlock()
	if now.Peer != auth.Peer || now.TokenHash != auth.TokenHash || !bytes.Equal(now.Key, key) {
		t.Fatal("the pairing was lost")
	}
	data, err := os.ReadFile(file())
	var kept credentials
	if err != nil || json.Unmarshal(data, &kept) != nil || len(kept.Key) != 0 {
		t.Fatal("the key is still in the file")
	}
	if err := kept.unseal(); err != nil || !bytes.Equal(kept.Key, key) || !bytes.Equal(kept.Cert, auth.Cert) {
		t.Fatal("the sealed key can't be used", err)
	}
	if err := s.Close(true); err != nil {
		t.Fatal(err)
	}
	if err := (&credentials{Address: auth.Address, Peer: auth.Peer}).unseal(); err == nil {
		t.Fatal("the key outlived the pairing")
	}
}

func TestPairExpires(t *testing.T) {
	s := Server{code: "11112222", expires: time.Now().Add(-time.Minute)}
	if s.claim("100.80.1.2", s.code) != "" {
		t.Fatal("expired code accepted")
	}
	s.expires = time.Now().Add(time.Minute)
	for i := 0; i < 5; i++ {
		s.claim("100.80.1.2", "wrong")
	}
	if s.claim("100.80.1.2", s.code) != "" {
		t.Fatal("too many attempts allowed")
	}
}

func TestStreamResumesAtApproval(t *testing.T) {
	h := &Events{}
	publish := func(kind, text string) {
		h.Publish(chat.Event{Type: kind, Text: text, ChatID: "chat", MessageID: "m", RequestID: "approve"})
	}
	publish("content", "one ")
	publish("content", "two")
	publish("approval", "review")
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	var initial struct{ Active map[string]Live }
	line, err := reader.ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &initial) != nil || initial.Active["chat"].Content != "one two" || initial.Active["chat"].Approval == nil {
		t.Fatal("missed in-progress reply")
	}
	for _, k := range []string{"resolved", "content", "done"} {
		publish(k, "ok")
		line, err = reader.ReadBytes('\n')
		var e chat.Event
		if err != nil || json.Unmarshal(line, &e) != nil || e.Type != k {
			t.Fatal("lost event", k)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.active) != 0 {
		t.Fatal("retained finished reply")
	}
}
