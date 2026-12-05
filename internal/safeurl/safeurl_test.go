package safeurl

import "testing"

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
