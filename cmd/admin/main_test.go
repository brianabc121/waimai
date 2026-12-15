package main

import "testing"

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
