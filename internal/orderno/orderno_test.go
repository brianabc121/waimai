package orderno

import "testing"

// The examples of docs/ORDER_NO_DESIGN.md §4.3, worked out by hand with the
// Damm table; web/tests/orderno.test.mjs has the same.
func TestCheckDigitExamples(t *testing.T) {
	for _, c := range []struct {
		no string
		ok bool
	}{
		{"20261215123541482912", true},  // the example of the design
		{"20261215123541720657", true},  // another one
		{"20261216011205304175", true},  // 01:12 the next morning
		{"20261215123541482913", false}, // the last digit wrong
		{"20261215123541428912", false}, // 82 written 28
		{"20261215123514482912", false}, // 41 written 14
		{"20261215123541482921", false}, // the last two swapped
		{"2026121512354148291", false},  // a digit short
		{"2026121512354148291a", false}, // a letter
	} {
		if got := Valid(c.no); got != c.ok {
			t.Errorf("Valid(%s) = %v, want %v", c.no, got, c.ok)
		}
	}
	if d := Check("2026121512354148291"); d != 2 {
		t.Errorf("check digit = %d, want 2", d)
	}
}

// Every single wrong digit and every swap of two different neighbours of a
// right number is caught (what the Damm check promises).
func TestCheckCatchesEveryTypo(t *testing.T) {
	good := "20261215123541482912"
	for i := 0; i < Len; i++ {
		for d := byte('0'); d <= '9'; d++ {
			if d == good[i] {
				continue
			}
			b := []byte(good)
			b[i] = d
			if Valid(string(b)) {
				t.Fatalf("%s (digit %d changed) passes", b, i)
			}
		}
		if i+1 < Len && good[i] != good[i+1] {
			b := []byte(good)
			b[i], b[i+1] = b[i+1], b[i]
			if Valid(string(b)) {
				t.Fatalf("%s (digits %d and %d swapped) passes", b, i, i+1)
			}
		}
	}
}

func TestFormat(t *testing.T) {
	if got := Format("20261215123541482912"); got != "20261215 123541 482912" {
		t.Errorf("Format = %q", got)
	}
	if got := Format("Hippo-5"); got != "Hippo-5" {
		t.Errorf("Format of a store number = %q", got)
	}
}

// What people type or paste: groups, dashes, full-width and the digits of
// Arabic, Thai, Khmer and Myanmar all read as the same number; a store's own
// numbers and words are not order numbers.
func TestRead(t *testing.T) {
	for _, c := range []struct {
		in   string
		kind Kind
		d    string
	}{
		{"20261215 123541 482912", Whole, "20261215123541482912"},
		{" 2026-1215-1235-4148-2912 ", Whole, "20261215123541482912"},
		{"２０２６１２１５１２３５４１４８２９１２", Whole, "20261215123541482912"},
		{"٢٠٢٦١٢١٥١٢٣٥٤١٤٨٢٩١٢", Whole, "20261215123541482912"},
		{"๒๐๒๖๑๒๑๕๑๒๓๕๔๑๔๘๒๙๑๒", Whole, "20261215123541482912"},
		{"២០២៦១២១៥១២៣៥៤១៤៨២៩១២", Whole, "20261215123541482912"},
		{"၂၀၂၆၁၂၁၅၁၂၃၅၄၁၄၈၂၉၁၂", Whole, "20261215123541482912"},
		{"20261215123541482913", Wrong, "20261215123541482913"},
		{"482912", Tail, "482912"},
		{"482 912", Tail, "482912"},
		{"#23", None, ""},
		{"Hippo-5", None, ""},
		{"0917 123 4567", None, "09171234567"},
		{"", None, ""},
	} {
		k, d := Read(c.in)
		if k != c.kind || d != c.d {
			t.Errorf("Read(%q) = %v %q, want %v %q", c.in, k, d, c.kind, c.d)
		}
	}
}
