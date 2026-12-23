package app

import (
	"errors"
	"testing"
)

// Customers log in with a mobile number of any country; one written without
// its calling code is read as a Philippine one. A number to reach someone may
// be a landline (Q6). docs/PHONE_CHECK_DESIGN.md
func TestNormalizePhones(t *testing.T) {
	good := map[string]string{
		// the home country, every way people write it
		"+63 917 555 0123": "+639175550123", "0917 555 0123": "+639175550123", "917-555-0123": "+639175550123",
		"639175550123": "+639175550123", "0063 917 555 0123": "+639175550123", "+63 0917 555 0123": "+639175550123",
		"+6309175550123": "+639175550123", "０９１７５５５０１２３": "+639175550123",
		// DITO's 0895: a mobile number the old rule (9 first) refused
		"0895 123 4567": "+638951234567",
		// other countries, with their code
		"+86 138 0013 8000": "+8613800138000", "0086 138 0013 8000": "+8613800138000",
		"+65 8123 4567": "+6581234567", "+852 9123 4567": "+85291234567", "+886 0912 345 678": "+886912345678",
		"+60 12-345 6789": "+60123456789", "+61 0412 345 678": "+61412345678",
		"+44 07400 123456": "+447400123456",
		// a range not known yet is let through (Q3)
		"+1 (415) 555-0123": "+14155550123",
	}
	for in, want := range good {
		got, err := normalizeCustomerPhone(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for bad, code := range map[string]string{
		"": "PHONE_EMPTY", "12345": "PHONE_TOO_SHORT", "0917 555 012": "PHONE_TOO_SHORT", "+63917555012345": "PHONE_TOO_LONG",
		"+63 2 8123 4567": "PHONE_NOT_MOBILE", "+86 21 1234 5678": "PHONE_NOT_MOBILE", // landlines get no code
		"+86 138 0013 800": "PHONE_TOO_SHORT",
		"+999 1234 5678":   "PHONE_NO_COUNTRY",
		"+65 1234":         "PHONE_TOO_SHORT",
		"+44 7911 12345a":  "PHONE_NOT_NUMBER",
	} {
		got, err := normalizeCustomerPhone(bad)
		var e *Error
		if err == nil || !errors.As(err, &e) || e.Code != code {
			t.Errorf("%q: got %q, %v; want %s", bad, got, err, code)
		}
	}
	// a number to call may be a landline, at home too
	for in, want := range map[string]string{"+86 21 1234 5678": "+862112345678", "(02) 8123 4567": "+63281234567"} {
		if got, err := normalizeContactPhone(in); err != nil || got != want {
			t.Errorf("a landline %q: %q, %v", in, got, err)
		}
	}
	// how short, for the page to say so
	_, err := normalizeContactPhone("0917 555 012")
	var e *Error
	if !errors.As(err, &e) || e.Details.(map[string]any)["need"] != 1 || e.Details.(map[string]any)["country"] != "PH" {
		t.Errorf("one digit short: %#v", err)
	}
}

// A search box (docs/PHONE_CHECK_DESIGN.md §10): what a number is looked for
// by, whatever the store's country; a name finds no number.
func TestPhoneSearch(t *testing.T) {
	for in, want := range map[string]string{
		"0917 123 4567":     "9171234567",   // at home, with the 0
		"(0917) 123-4567":   "9171234567",   // brackets, dashes
		"+63 917 123 4567":  "639171234567", // with its code
		"+63 0917 123 4567": "639171234567", // the 0 after the code
		"0063 917 123 4567": "639171234567", // 00 for +
		"＋６３ ９１７ １２３ ４５６７": "639171234567", // full-width
		"๐๘๑ ๒๓๔ ๕๖๗๘":     "812345678",    // Thai digits, at home in Thailand
		"+63 917":          "63917",        // part of one with its code
		"4567":             "4567",         // its end
		"0031":             "0031",         // its end, which starts with zeros: as typed
		"0542":             "542",          // one 0 in front may be the 0 dialled at home
		"007":              "007",          // three digits are enough
		"00":               "",             // too few
		"081 234 5678":     "812345678",    // a Thai number at home: not read as one of the Philippines
		"12":               "",             // too few
		"Lisa":             "",             // a name
		"A1203":            "",             // an order number
		"":                 "",
	} {
		if got := phoneSearch(in); got != want {
			t.Errorf("phoneSearch(%q) = %q, want %q", in, got, want)
		}
	}
}
