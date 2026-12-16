package main

import (
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/config"
)

// Review 5b80f72 B33-1: the demo data, with its public password, is not
// loaded on a real site unless the operator says so in so many words.
func TestSeedRefusesARealSite(t *testing.T) {
	for _, c := range []struct {
		base, say string
		refused   bool
	}{
		{"", "", false},
		{"http://localhost:8080", "", false},
		{"https://localhost", "", false},
		{"http://192.168.1.5:8080", "", false},
		{"https://order.example.com", "", true},
		{"https://order.example.com", "true", true},
		{"https://order.example.com", "1", true},
		{"https://order.example.com", "yes", false},
	} {
		why := refuse(config.Config{PublicBaseURL: c.base}, c.say)
		if (why != "") != c.refused {
			t.Errorf("PUBLIC_BASE_URL=%q SEED_REAL_SITE=%q: %q, want refused %v", c.base, c.say, why, c.refused)
		}
		if why != "" && (!strings.Contains(why, c.base) || !strings.Contains(why, "SEED_REAL_SITE=yes")) {
			t.Errorf("the reason does not say which site and how to go on: %q", why)
		}
	}
	// the open API's sandbox is made up: its demo stores are loaded there
	// (its administrator is not: main)
	if why := refuse(config.Config{PublicBaseURL: "https://sandbox.order.example.com", OpenSandbox: true}, ""); why != "" {
		t.Errorf("the sandbox: %q", why)
	}
}
