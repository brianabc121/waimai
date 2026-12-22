package app

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/config"
)

// Review 21f1e0c (R11), batch 3: the parts not seen from outside the package.

// B22b…B27-2: a personal job that says "live in maid" or "stay in", written
// apart, is a live-in job as "live-in maid" is; living in a city is not.
func TestReviewR11B3LiveInWrittenApart(t *testing.T) {
	for _, text := range []string{
		"Looking for live in maid, stay in, own room",
		"We need a helper who stays in with the family",
		"Hiring a live in helper or live in nanny",
		"Looking for live-in maid",
		"live in yaya wanted", "LIVE IN CAREGIVER", "live in housekeeper for a family of four",
		"找阿姨，包吃住",
	} {
		if c := checkJobText(text); len(c.LiveIn) == 0 {
			t.Errorf("%q: not seen as a live-in job", text)
		}
	}
	for _, text := range []string{"Live in Makati is fine", "Must live in the city", "Applicants who live in Quezon City preferred"} {
		if c := checkJobText(text); len(c.LiveIn) > 0 {
			t.Errorf("%q: a live-in job by %v", text, c.LiveIn)
		}
	}
}

// plainSMTP is a mail server that offers no STARTTLS. said is every line it
// was sent.
func plainSMTP(t *testing.T, host string) (addr string, said func() []string) {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var lines []string
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
				say("220 test ESMTP")
				data := false
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					mu.Lock()
					lines = append(lines, line)
					mu.Unlock()
					up := strings.ToUpper(line)
					switch {
					case data:
						if line == "." {
							data = false
							say("250 ok")
						}
					case strings.HasPrefix(up, "EHLO"):
						say("250-test\r\n250 8BITMIME")
					case strings.HasPrefix(up, "DATA"):
						data = true
						say("354 go on")
					case strings.HasPrefix(up, "QUIT"):
						say("221 bye")
						return
					default:
						say("250 ok")
					}
				}
			}()
		}
	}()
	return l.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), lines...)
	}
}

// otherAddress is an address of this machine that is not the loopback: to a
// program it is a server like any on the network.
func otherAddress() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}

// B12b…B16-9: with smtp:// an email goes only over an encrypted line. A
// server that offers no STARTTLS gets nothing (it got the whole email in
// the clear); a relay on this machine is the one exception.
func TestReviewR11B3MailNeverInTheClear(t *testing.T) {
	for host, want := range map[string]bool{"localhost": true, "LOCALHOST": true, "127.0.0.1": true, "::1": true,
		"smtp.example.com": false, "10.0.0.5": false, "192.168.1.9": false, "": false} {
		if thisMachine(host) != want {
			t.Errorf("thisMachine(%q) = %v", host, !want)
		}
	}
	mail := func(addr string) error {
		a := &App{mu: &sync.RWMutex{}, effective: &config.Config{MailSMTPURL: "smtp://" + addr, MailFrom: "shop@example.com"}}
		return a.sendMail(context.Background(), mailJob{To: "ann@example.com", Subject: "hello", Body: "the order is ready"})
	}
	has := func(lines []string, prefix string) bool {
		for _, l := range lines {
			if strings.HasPrefix(strings.ToUpper(l), prefix) {
				return true
			}
		}
		return false
	}

	// a relay on this machine: sent as before
	addr, said := plainSMTP(t, "127.0.0.1")
	if err := mail(addr); err != nil {
		t.Fatalf("to the relay on this machine: %v", err)
	}
	if got := said(); !has(got, "RCPT TO:<ANN@EXAMPLE.COM>") || !has(got, "SUBJECT: HELLO") {
		t.Fatalf("the relay on this machine got %q", got)
	}

	// a server elsewhere that offers no STARTTLS: nothing of the email
	host := otherAddress()
	if host == "" {
		t.Skip("this machine has no address but the loopback: the refusal is not tried")
	}
	addr, said = plainSMTP(t, host)
	err := mail(addr)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("to a server with no STARTTLS: %v", err)
	}
	if got := said(); has(got, "MAIL FROM") || has(got, "RCPT TO") || has(got, "DATA") || has(got, "AUTH") {
		t.Fatalf("the server with no STARTTLS was sent %q", got)
	}
}
