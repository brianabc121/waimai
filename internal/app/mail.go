package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
)

// The platform's emails (review 5b80f72 B26-7): what a reader who
// complained about a news is told of its result (docs/NEWS_DESIGN.md §4.6,
// §6.9). They go out by a job, through the mail server of MAIL_SMTP_URL;
// with none set up, the log says one was not sent, as with texts.

// mailJob is an email to send.
type mailJob struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// enqueueMail sends an email once the transaction commits.
func enqueueMail(ctx context.Context, tx pgx.Tx, to, subject, body string) error {
	return enqueue(ctx, tx, "email", mailJob{To: to, Subject: subject, Body: body})
}

// mailServer is where the emails go out.
type mailServer struct {
	host, port string
	user, pass string
	tls        bool // smtps: TLS from the start; else STARTTLS, which the server must offer
}

// parseMailServer reads smtp://user:password@host:587 or smtps://…:465.
func parseMailServer(v string) (*mailServer, error) {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil {
		return nil, errors.New("is not an address")
	}
	m := &mailServer{host: u.Hostname(), port: u.Port()}
	switch u.Scheme {
	case "smtp":
		if m.port == "" {
			m.port = "587"
		}
	case "smtps":
		m.tls = true
		if m.port == "" {
			m.port = "465"
		}
	default:
		return nil, errors.New("must start smtp:// or smtps://")
	}
	if m.host == "" {
		return nil, errors.New("has no host")
	}
	if u.User != nil {
		m.user = u.User.Username()
		m.pass, _ = u.User.Password()
	}
	return m, nil
}

// thisMachine says the host is this machine itself (localhost, a loopback
// address): what goes there never crosses a network.
func thisMachine(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// mailServerOf is the configured server; nil when none (or a wrong one).
func mailServerOf(cfg config.Config) *mailServer {
	if strings.TrimSpace(cfg.MailSMTPURL) == "" || !validEmail(strings.TrimSpace(cfg.MailFrom)) {
		return nil
	}
	m, err := parseMailServer(cfg.MailSMTPURL)
	if err != nil {
		return nil
	}
	return m
}

// maskEmail keeps the first letter and the domain: "a•••@example.com".
func maskEmail(s string) string {
	at := strings.LastIndex(s, "@")
	if at < 1 {
		return "•••"
	}
	// the first letter, not its first byte: half a letter of an address
	// that starts with one of several bytes was noise in the log (review
	// 21f1e0c B12b…B16-16)
	_, n := utf8.DecodeRuneInString(s)
	return s[:n] + "•••" + s[at:]
}

func (a *App) sendMail(ctx context.Context, p mailJob) error {
	a.mu.RLock()
	var cfg config.Config
	if a.effective != nil {
		cfg = *a.effective
	}
	a.mu.RUnlock()
	m := mailServerOf(cfg)
	if m == nil {
		log.Printf("mail: email to %s not sent (no mail server configured)", maskEmail(p.To))
		return nil
	}
	if !validEmail(p.To) {
		log.Printf("mail: %s is not an address, not sent", maskEmail(p.To))
		return nil
	}
	from := strings.TrimSpace(cfg.MailFrom)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	addr := net.JoinHostPort(m.host, m.port)
	d := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if m.tls {
		conn, err = (&tls.Dialer{NetDialer: d, Config: &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("mail: %w", err)
	}
	defer c.Close()
	if !m.tls {
		// smtp:// goes on only once the line is encrypted: a server that
		// does not offer STARTTLS, or a box in between that strips the
		// offer, got the whole email in the clear (review 21f1e0c
		// B12b…B16-9). A relay on this machine is the one exception.
		ok, _ := c.Extension("STARTTLS")
		switch {
		case ok:
			if err := c.StartTLS(&tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("mail: %w", err)
			}
		case !thisMachine(m.host):
			return errors.New("mail: the server does not offer STARTTLS, nothing was sent (use a server that does, or smtps://)")
		}
	}
	if m.user != "" {
		if err := c.Auth(smtp.PlainAuth("", m.user, m.pass, m.host)); err != nil {
			return fmt.Errorf("mail: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if err := c.Rcpt(p.To); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if _, err := w.Write(mailMessage(from, p)); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	// the server has the email: it is sent, whatever becomes of the goodbye.
	// A server that hung up after taking it made the job fail, and the job
	// tried again sent the same email a second time (review 21f1e0c
	// B12b…B16-5)
	if err := c.Quit(); err != nil {
		log.Printf("mail: email to %s sent; the server did not say goodbye: %v", maskEmail(p.To), err)
	}
	return nil
}

// mailID is an email's Message-ID: a number of its own at the sender's
// domain. An email with none is spam to many servers, and some relays
// refuse it (review 21f1e0c B12b…B16-15).
func mailID(from string) string {
	domain := "localhost"
	if addr, err := netmail.ParseAddress(from); err == nil {
		from = addr.Address
	}
	if at := strings.LastIndex(from, "@"); at >= 0 {
		if d := strings.Trim(from[at+1:], " >"); d != "" && !strings.ContainsAny(d, " \r\n<>") {
			domain = d
		}
	}
	var n [16]byte
	_, _ = rand.Read(n[:])
	return "<" + hex.EncodeToString(n[:]) + "@" + domain + ">"
}

// mailMessage is the email as sent: UTF-8, the body in base64.
func mailMessage(from string, p mailJob) []byte {
	var b strings.Builder
	oneLine := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: %s\r\nMIME-Version: 1.0\r\n",
		oneLine(from), oneLine(p.To), mime.BEncoding.Encode("UTF-8", oneLine(p.Subject)), time.Now().Format(time.RFC1123Z),
		mailID(from))
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(p.Body))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return []byte(b.String())
}
