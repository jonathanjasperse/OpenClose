package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"openclose/internal/paths"
)

const testPassword = "abcdefghijklmnop" // made up, for the server below

// server is a mail server on this computer that takes one made-up account.
type server struct {
	mu   sync.Mutex
	got  []string // the messages, as they came
	to   []string
	says map[string]string // an answer to give to a command instead of OK
}

func fakeGmail(t *testing.T) *server {
	t.Helper()
	t.Setenv("OPENCLOSE_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(paths.ChatsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotAfter: time.Now().Add(time.Hour)}
	cert, err := x509.CreateCertificate(rand.Reader, &about, &about, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	s := &server{says: map[string]string{}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	real := dial
	dial = func(ctx context.Context) (net.Conn, error) {
		d := tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}
		return d.DialContext(ctx, "tcp", l.Addr().String())
	}
	t.Cleanup(func() { dial = real; l.Close() })
	return s
}

func (s *server) serve(c net.Conn) {
	defer c.Close()
	in := bufio.NewReader(c)
	say := func(t string) { _, _ = io.WriteString(c, t+"\r\n") }
	say("220 test")
	for {
		text, err := in.ReadString('\n')
		if err != nil {
			return
		}
		text = strings.TrimSpace(text)
		word, rest, _ := strings.Cut(text, " ")
		word = strings.ToUpper(word)
		s.mu.Lock()
		other := s.says[word]
		s.mu.Unlock()
		switch {
		case other != "":
			say(other)
		case word == "EHLO":
			say("250-test\r\n250 AUTH PLAIN")
		case word == "AUTH":
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			if string(raw) == "\x00me@gmail.com\x00"+testPassword {
				say("235 ok")
			} else {
				say("535 5.7.8 Username and Password not accepted")
			}
		case word == "RCPT":
			s.mu.Lock()
			s.to = append(s.to, rest)
			s.mu.Unlock()
			say("250 ok")
		case word == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			s.mu.Lock()
			s.got = append(s.got, b.String())
			s.mu.Unlock()
			say("250 ok")
		case word == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func TestConnect(t *testing.T) {
	fakeGmail(t)
	if Connected() != "" {
		t.Fatal("connected before")
	}
	if err := Send(t.Context(), "", Message{To: []mail.Address{{Address: "a@b.co"}}, Body: "x"}); !errors.Is(err, NotConnected) {
		t.Errorf("sending without: %v", err)
	}
	for _, bad := range [][2]string{{"me@gmail.com", "my real password!"}, {"me@gmail.com", "Sh0rt"}, {"me", testPassword}, {"", ""}, {"me@gmail.com", "zzzzzzzzzzzzzzzz"}, {"me@gmail.com\r\nx", testPassword}} {
		if err := Connect(t.Context(), bad[0], bad[1]); err == nil || Connected() != "" {
			t.Errorf("%q connected: %v", bad, err)
		}
	}
	if err := Connect(t.Context(), " me@gmail.com ", "abcd efgh ijkl mnop"); err != nil || Connected() != "me@gmail.com" {
		t.Fatalf("%v %q", err, Connected())
	}
	b, err := os.ReadFile(file())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && (strings.Contains(string(b), testPassword) || strings.Contains(string(b), base64.StdEncoding.EncodeToString([]byte(testPassword)))) {
		t.Error("the password is in the file as it is")
	}
	if _, password, err := load(); err != nil || password != testPassword {
		t.Errorf("%v", err)
	}
	if err := Disconnect(); err != nil || Connected() != "" {
		t.Errorf("%v %q", err, Connected())
	}
	if err := Disconnect(); err != nil {
		t.Errorf("twice: %v", err)
	}
}

func TestSend(t *testing.T) {
	s := fakeGmail(t)
	if err := Connect(t.Context(), "me@gmail.com", testPassword); err != nil {
		t.Fatal(err)
	}
	data := []byte(strings.Repeat("%PDF some bytes\x00\x01", 500))
	m := Message{
		To:      []mail.Address{{Name: "Stefan Müller", Address: "stefan@example.com"}, {Address: "ana@example.com"}},
		Subject: "Räkning\r\nBcc: thief@example.com", Body: "Hej,\n.\nhär är filen — tack!\n" + strings.Repeat("long line ", 40),
		Files: []File{{Name: `C:\x\Übersicht "a".pdf`, Data: data}, {Name: "notes", Data: []byte("n")}},
	}
	if err := Send(t.Context(), "Jon\r\nX: y", m); err != nil {
		t.Fatal(err)
	}
	if len(s.got) != 1 || len(s.to) != 2 || !strings.Contains(s.to[0], "stefan@example.com") {
		t.Fatalf("%d %v", len(s.got), s.to)
	}
	for _, l := range strings.Split(s.got[0], "\r\n") {
		if len(l) > 998 || strings.Contains(l, "\n") {
			t.Errorf("a bad line: %.80q", l)
		}
	}
	got, err := mail.ReadMessage(strings.NewReader(s.got[0]))
	if err != nil {
		t.Fatal(err)
	}
	var dec mime.WordDecoder
	if sub, _ := dec.DecodeHeader(got.Header.Get("Subject")); sub != "Räkning Bcc: thief@example.com" || got.Header.Get("Bcc") != "" || got.Header.Get("X") != "" {
		t.Errorf("subject %q, headers %v", sub, got.Header)
	}
	if to, err := got.Header.AddressList("To"); err != nil || len(to) != 2 || to[0].Name != "Stefan Müller" {
		t.Errorf("%v %v", to, err)
	}
	if from, err := got.Header.AddressList("From"); err != nil || from[0].Address != "me@gmail.com" {
		t.Errorf("%v %v", from, err)
	}
	_, params, err := mime.ParseMediaType(got.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(got.Body, params["boundary"])
	p, err := r.NextPart() // decodes quoted-printable by itself
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(p); strings.TrimSpace(strings.ReplaceAll(string(body), "\r\n", "\n")) != strings.TrimSpace(m.Body) {
		t.Errorf("body %q", body)
	}
	for i, want := range []string{`Übersicht "a".pdf`, "notes"} {
		p, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" && p.FileName() != want {
			t.Errorf("name %q, want %q", p.FileName(), want)
		}
		b, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		if string(b) != string(m.Files[i].Data) {
			t.Errorf("%s changed on the way", want)
		}
	}
}

func TestWhatGmailSays(t *testing.T) {
	s := fakeGmail(t)
	if err := Connect(t.Context(), "me@gmail.com", testPassword); err != nil {
		t.Fatal(err)
	}
	m := Message{To: []mail.Address{{Address: "a@b.co"}}, Body: "x"}
	for _, c := range []struct{ word, says, want string }{
		{"RCPT", "550 5.1.1 no such user", "can't get mail"},
		{"DATA", "552 5.7.0 This message was blocked because its content presents a potential security issue", "doesn't send programs"},
		{"DATA", "552 5.3.4 Your message exceeded Google's message size limits", "too big"},
		{"MAIL", "550 5.4.5 Daily user sending limit exceeded", "in a day"},
		{"AUTH", "535 5.7.8 no", "app password"},
	} {
		s.mu.Lock()
		s.says = map[string]string{c.word: c.says}
		s.mu.Unlock()
		if err := Send(t.Context(), "", m); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.says, err)
		}
	}
	if len(s.got) != 0 {
		t.Error("something was sent")
	}
	for _, bad := range []Message{{Body: "x"}, {To: m.To}, {To: m.To, Files: []File{{Data: make([]byte, MaxFiles+1)}}}, {To: make([]mail.Address, 21), Body: "x"}} {
		if Check(bad) == nil {
			t.Errorf("passed: %d to, %d files", len(bad.To), len(bad.Files))
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Send(ctx, "", m); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{" a@b.co ": "a@b.co", "Stefan <s@example.com>": "s@example.com", "a@b": "", "a b@c.de": "", "x": "", "a@b.co, c@d.ef": "", "a@b.co\r\nBcc: x@y.z": ""} {
		if got, _ := Address(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
