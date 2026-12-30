// Package mail sends email from the user's own Gmail. It only sends: it never
// reads the mailbox. It signs in with an app password, which Google gives out
// for one app at a time and the user can take back without changing their real
// password. Signing in with Google instead would need OpenClose to be
// registered with, and checked by, Google.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"openclose/internal/store"
)

const (
	host = "smtp.gmail.com"
	// Gmail takes 25 MB of attachments. What it counts is a little more than
	// the files themselves, so this stays below that.
	MaxFiles = 24 << 20
	MostTo   = 20
)

// dial connects to Gmail. Tests connect to a server of their own.
var dial = func(ctx context.Context) (net.Conn, error) {
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 20 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(host, "465"))
}

// File is an attachment. Its bytes are read before the user approves the
// email, so what is sent is what they saw.
type File struct {
	Name string
	Data []byte
}

type Message struct {
	To      []mail.Address
	Subject string
	Body    string
	Files   []File
}

var (
	errOffline  = errors.New("Couldn't reach Gmail. Check your internet connection and try again.")
	errPassword = errors.New("An app password has 16 letters. It isn't the password you sign in to Google with: Google makes one for OpenClose when you ask for it.")
	errRefused  = errors.New("Gmail didn't accept this address and app password. Check the address, make a new app password and try again. Changing your Google password also ends the old ones.")
)

// NotConnected is the error when there is no Gmail to send from.
var NotConnected = errors.New("Gmail isn't connected. Connect it in Settings, under Agent.")

// Address reads one email address, without a name.
func Address(s string) (string, error) {
	a, err := mail.ParseAddress(strings.TrimSpace(s))
	if err != nil || len(a.Address) > 254 || strings.ContainsAny(a.Address, " \r\n\t\"") || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@")+1:], ".") {
		return "", errors.New("This isn't an email address: " + strings.TrimSpace(s))
	}
	return a.Address, nil
}

var appPassword = regexp.MustCompile(`^[a-z]{16}$`)

// Connect checks an address and an app password with Gmail and keeps them.
func Connect(ctx context.Context, address, password string) error {
	address, err := Address(address)
	if err != nil {
		return errors.New("Enter your Gmail address, such as name@gmail.com.")
	}
	// Google shows it in four groups. Anything else is most likely the user's
	// real password, which must not be kept or sent anywhere.
	password = strings.ToLower(strings.Join(strings.Fields(password), ""))
	if !appPassword.MatchString(password) {
		return errPassword
	}
	c, end, err := signIn(ctx, address, password)
	if err != nil {
		return err
	}
	_ = c.Quit()
	end()
	return save(address, password)
}

// signIn opens a connection that is ready to send. end closes it.
func signIn(ctx context.Context, address, password string) (*smtp.Client, func(), error) {
	conn, err := dial(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, errOffline
	}
	// Slow lines take minutes over big attachments, but never forever.
	_ = conn.SetDeadline(time.Now().Add(15 * time.Minute))
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	end := func() { stop(); conn.Close() }
	c, err := smtp.NewClient(conn, host)
	if err == nil {
		err = c.Auth(smtp.PlainAuth("", address, password, host))
	}
	if err != nil {
		end()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, plain(err)
	}
	return c, end, nil
}

// plain says what went wrong in words the user can act on.
func plain(err error) error {
	var code *textproto.Error
	if !errors.As(err, &code) {
		return errOffline
	}
	low := strings.ToLower(code.Msg)
	switch {
	case code.Code == 535 || code.Code == 534 || code.Code == 530:
		return errRefused
	case strings.Contains(low, "5.7.0") && strings.Contains(low, "blocked"), strings.Contains(low, "security issue"):
		return errors.New("Gmail refused one of the attached files, because it doesn't send programs and some archives. Share it another way.")
	case code.Code == 552 || strings.Contains(low, "size"):
		return errors.New("Gmail refused this email because it is too big. Attach fewer or smaller files.")
	case strings.Contains(low, "limit") || strings.Contains(low, "too many") || code.Code == 421 || code.Code == 454:
		return errors.New("Gmail won't take more emails right now. It limits how many can be sent in a day. Try again later.")
	case code.Code == 550 || code.Code == 553 || code.Code == 501 || code.Code == 555:
		return errors.New("Gmail says this address can't get mail. Check it for a typing mistake.")
	}
	return fmt.Errorf("Gmail refused this email. It said: %s", clip(line(code.Msg), 200))
}

// Check says what is wrong with a message before anyone is asked about it.
func Check(m Message) error {
	switch size := 0; {
	case len(m.To) == 0:
		return errors.New("Say who the email is for.")
	case len(m.To) > MostTo:
		return fmt.Errorf("An email can go to at most %d people at once.", MostTo)
	case strings.TrimSpace(m.Body) == "" && len(m.Files) == 0:
		return errors.New("The email is empty.")
	default:
		for _, f := range m.Files {
			size += len(f.Data)
		}
		if size > MaxFiles {
			return errors.New("The attached files are more than Gmail takes in one email, which is 25 MB.")
		}
	}
	return nil
}

// Send sends a message from the connected Gmail, with name as the sender's.
// Gmail keeps a copy in the user's Sent folder.
func Send(ctx context.Context, name string, m Message) error {
	if err := Check(m); err != nil {
		return err
	}
	address, password, err := load()
	if err != nil {
		return err
	}
	raw, err := build(mail.Address{Name: line(name), Address: address}, m, time.Now())
	if err != nil {
		return errors.New("The email couldn't be put together. Try again.")
	}
	c, end, err := signIn(ctx, address, password)
	if err != nil {
		return err
	}
	defer end()
	send := func() error {
		if err := c.Mail(address); err != nil {
			return err
		}
		for _, to := range m.To {
			if err := c.Rcpt(to.Address); err != nil {
				return err
			}
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write(raw); err != nil {
			return err
		}
		return w.Close() // Gmail has it once this gives no error
	}
	if err := send(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return plain(err)
	}
	_ = c.Quit()
	return nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// line keeps a header to one line, so nothing can add headers of its own.
func line(s string) string { return strings.Join(strings.Fields(s), " ") }

func build(from mail.Address, m Message, now time.Time) ([]byte, error) {
	var b bytes.Buffer
	var to []string
	for _, a := range m.To {
		a.Name = line(a.Name)
		to = append(to, a.String())
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\n",
		from.String(), strings.Join(to, ",\r\n "), mime.QEncoding.Encode("utf-8", line(m.Subject)), now.Format(time.RFC1123Z), store.NewID()+store.NewID(), domain)
	text := func(w io.Writer) error {
		q := quotedprintable.NewWriter(w)
		body := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(m.Body), "\r\n", "\n"), "\n", "\r\n")
		if _, err := io.WriteString(q, body+"\r\n"); err != nil {
			return err
		}
		return q.Close()
	}
	const kind = "text/plain; charset=utf-8"
	if len(m.Files) == 0 {
		fmt.Fprintf(&b, "Content-Type: %s\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", kind)
		err := text(&b)
		return b.Bytes(), err
	}
	parts := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n", parts.Boundary())
	w, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {kind}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err == nil {
		err = text(w)
	}
	if err != nil {
		return nil, err
	}
	for _, f := range m.Files {
		name := line(filepath.Base(f.Name))
		t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if t == "" {
			t = "application/octet-stream"
		}
		w, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {t}, "Content-Transfer-Encoding": {"base64"},
			"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})}})
		if err != nil {
			return nil, err
		}
		// Lines in a mail may not be long.
		enc := base64.StdEncoding.EncodeToString(f.Data)
		for len(enc) > 76 {
			_, _ = io.WriteString(w, enc[:76]+"\r\n")
			enc = enc[76:]
		}
		_, _ = io.WriteString(w, enc+"\r\n")
	}
	err = parts.Close()
	return b.Bytes(), err
}
