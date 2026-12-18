package app

import "testing"

// The phone works the same hash out for what the rider types without signal
// (docs/HANDOFF_CHECK_DESIGN.md Q9): web/tests/handoffcheck.test.mjs checks
// web/src/handoffCheck.ts against these same three.
func TestHandoffCheckHash(t *testing.T) {
	for _, c := range [][3]string{
		{"a1b2c3d4", "919", "c5bca79a"},
		{"0f3e9a77", "000", "b5babfa5"},
		{"5c2d1b90", "583", "be5ee865"},
	} {
		if got := checkHash(c[0], c[1]); got != c[2] {
			t.Errorf("checkHash(%q, %q) = %s, want %s", c[0], c[1], got, c[2])
		}
	}
	a := &App{Secret: []byte("test-secret")}
	p := a.checkPrint(42, "919")
	if len(p) != 17 || p[8] != '.' || p[9:] != checkHash(p[:8], "919") {
		t.Fatalf("print %q", p)
	}
	if a.checkPrint(43, "919")[:8] == p[:8] {
		t.Fatal("every order has its own salt")
	}
	for _, c := range []struct{ in, want string }{{"919", "919"}, {" 9 1 9 ", "919"}, {"９１９", "919"}, {"٩١٩", "919"},
		{"91", ""}, {"9190", ""}, {"9a9", ""}, {"", ""}} {
		if got := checkTail(c.in); got != c.want {
			t.Errorf("checkTail(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
