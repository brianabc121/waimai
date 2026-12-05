package safeurl

import (
	"net"
	"testing"
)

func TestLocal(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "::1": true, "[::1]": true, "minio": true, "postgres": true,
		"10.0.0.5": true, "172.18.0.3": true, "192.168.1.20": true, "app.localhost": true,
		"relay.example.com": false, "8.8.8.8": false, "100.100.100.200": false, "": false, "example.com.": false,
	} {
		if got := Local(h); got != want {
			t.Errorf("Local(%q) = %v, want %v", h, got, want)
		}
	}
	if !LocalHostPort("postgres:5432") || LocalHostPort("db.example.com:5432") {
		t.Error("LocalHostPort")
	}
}

func TestCheck(t *testing.T) {
	ok := []string{"https://sms.example.com/send", "http://127.0.0.1:9000", "http://minio:9000", "http://10.0.0.5:3000/v1", " https://a.example "}
	for _, u := range ok {
		if err := HTTPS(u); err != nil {
			t.Errorf("HTTPS(%q) = %v", u, err)
		}
	}
	bad := []string{"", "http://sms.example.com/send", "ftp://a.example", "https://", "https://user:pw@a.example", "sms.example.com", "javascript:alert(1)"}
	for _, u := range bad {
		if err := HTTPS(u); err == nil {
			t.Errorf("HTTPS(%q) took it", u)
		}
	}
	if Check("wss://call.example.com", "wss", "ws") != nil || Check("ws://127.0.0.1:7880", "wss", "ws") != nil {
		t.Error("wss and local ws are fine")
	}
	if Check("ws://call.example.com", "wss", "ws") == nil || Check("https://call.example.com", "wss", "ws") == nil {
		t.Error("ws on the internet and https are not LiveKit addresses")
	}
}

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true, "100.63.255.255": true, "100.128.0.1": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.100.100.200": false, // Alibaba Cloud metadata
		"100.64.0.1":      false, "198.18.0.1": false, "198.19.255.255": false, "0.0.0.0": false, "0.1.2.3": false,
		"192.0.2.1": false, "203.0.113.5": false, "240.0.0.1": false, "255.255.255.255": false, "224.0.0.1": false,
		"::1": false, "::": false, "fd00::1": false, "fe80::1": false, "::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true,
		"64:ff9b::a00:1": false, "64:ff9b:1::1": false, "2002:a00:1::1": false, "2001::1": false, "2001:db8::1": false,
	} {
		if got := Public(net.ParseIP(ip)); got != want {
			t.Errorf("Public(%s) = %v, want %v", ip, got, want)
		}
	}
	if DialGuard("tcp", "100.100.100.200:80", nil) != ErrNotPublic || DialGuard("tcp", "8.8.8.8:443", nil) != nil {
		t.Fatal("DialGuard")
	}
}
