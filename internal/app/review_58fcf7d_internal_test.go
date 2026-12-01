package app

import "testing"

// L8: at least four digits of a number are hidden on the jobs page.
func TestMaskPhoneHidesFour(t *testing.T) {
	for in, want := range map[string]string{
		"+639171234589": "+63917•••••89",
		"+6591234567":   "+6591••••67",
		"+65912345":     "+65••••45",
		"0917":          "••••",
	} {
		if got := maskPhone(in); got != want {
			t.Errorf("maskPhone(%q) = %q, want %q", in, got, want)
		}
	}
}
