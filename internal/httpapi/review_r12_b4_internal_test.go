package httpapi

import "testing"

// Review d70f746 (R12) B34-16: a caller that refuses gzip by q=0 gets the
// plain file.
func TestReviewR12B4TakesGzip(t *testing.T) {
	for accept, want := range map[string]bool{
		"":                        false,
		"identity":                false,
		"gzip":                    true,
		"deflate, gzip;q=0.5, br": true,
		"GZIP ; Q=1":              true,
		"gzip;q=0":                false,
		"gzip;q=0.000, identity":  false,
		"*":                       true,
		"*;q=0":                   false,
		"*, gzip;q=0":             false,
		"gzip, *;q=0":             true,
		"br, x-gzip":              true,
		"notgzip":                 false,
	} {
		if got := takesGzip(accept); got != want {
			t.Errorf("Accept-Encoding %q takes gzip: %v, want %v", accept, got, want)
		}
	}
}
