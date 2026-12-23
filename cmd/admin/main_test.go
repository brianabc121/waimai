package main

import (
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review 5b80f72 B33-9: only no argument at all is "set the administrator's
// password"; a mistyped or unfinished subcommand is an error.
func TestCommand(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
		bad  bool
	}{
		{nil, "", false},
		{[]string{"vapid"}, "vapid", false},
		{[]string{"buckets"}, "buckets", false},
		{[]string{"two-step-off", "admin"}, "two-step-off", false},
		{[]string{"two-step-off"}, "", true},
		{[]string{"two-step-off", "a", "b"}, "", true},
		{[]string{"vapi"}, "", true},
		{[]string{"vapid", "x"}, "", true},
		{[]string{"Vapid"}, "", true},
		{[]string{""}, "", true},
		{[]string{"--help"}, "", true},
		{[]string{"admin"}, "", true},
	} {
		got, err := command(c.args)
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("command(%q) = %q, %v; want %q, error %v", c.args, got, err, c.want, c.bad)
		}
	}
}

// The open API's sandbox is wiped every week: its administrator may keep the
// authenticator key from ADMIN_TWO_STEP_KEY. A real site refuses it.
func TestSandboxKey(t *testing.T) {
	const k = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	live, sandbox := config.Config{}, config.Config{OpenSandbox: true}
	for _, c := range []struct {
		cfg  config.Config
		key  string
		want string
		bad  bool
	}{
		{live, "", "", false},
		{sandbox, "", "", false},
		{sandbox, "  " + k + " ", k, false},
		{live, k, "", true},
		{sandbox, "not a key", "", true},
		{sandbox, "JBSWY3DP", "", true},
	} {
		got, err := sandboxKey(c.cfg, c.key)
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("sandbox %v, %q: %q, %v", c.cfg.OpenSandbox, c.key, got, err)
		}
	}
}

// docs/PLATFORM_FEE_DESIGN.md §13.5: making the administrator gives a site
// the fee limits it begins with, but not the open API's sandbox, whose demo
// stores nobody pays for.
func TestFeeLimitsBegin(t *testing.T) {
	if !feeLimitsBegin(config.Config{}) || feeLimitsBegin(config.Config{OpenSandbox: true}) {
		t.Errorf("a site begins with the limits, the sandbox does not")
	}
	got := feeLimitsText([]app.FeeLimit{{Currency: "MYR", Limit: 15000}, {Currency: "PHP", Limit: 200000}, {Currency: "SGD", Limit: 5005}})
	if want := "MYR 150.00, PHP 2000.00, SGD 50.05"; got != want {
		t.Errorf("the limits in the log: %q, want %q", got, want)
	}
}
