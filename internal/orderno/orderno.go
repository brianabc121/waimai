// Package orderno is the platform-wide order number (docs/ORDER_NO_DESIGN.md
// §4): 20 digits, the store's local time to the second, 5 random digits and a
// Damm check digit, shown as three groups "20261215 123541 482912".
//
// The database gives every order its number (migration 00297, new_order_no);
// this package checks, shows and reads them. web/src/orderNo.ts is the same
// for the pages, with the same examples in its tests.
package orderno

import (
	"strings"
	"unicode"
)

// Len is how many digits an order number has.
const Len = 20

// TailLen is how many last digits staff and support may give instead of the
// whole number (§4.6).
const TailLen = 6

// The Damm table (a totally antisymmetric quasigroup of order 10): a number
// whose digits walk it back to 0 is right.
var damm = [10][10]byte{
	{0, 3, 1, 7, 5, 9, 8, 6, 4, 2},
	{7, 0, 9, 2, 1, 5, 4, 8, 6, 3},
	{4, 2, 0, 6, 8, 7, 1, 3, 5, 9},
	{1, 7, 5, 0, 9, 8, 3, 4, 2, 6},
	{6, 1, 2, 3, 0, 4, 5, 9, 7, 8},
	{3, 6, 7, 4, 2, 0, 9, 5, 8, 1},
	{5, 8, 6, 9, 7, 2, 0, 1, 3, 4},
	{8, 9, 4, 5, 3, 6, 2, 0, 1, 7},
	{9, 4, 3, 8, 6, 1, 7, 2, 0, 5},
	{2, 5, 8, 1, 4, 3, 6, 7, 9, 0},
}

// Check is the Damm check digit of a string of ASCII digits; a number that
// ends in its right check digit has Check 0.
func Check(digits string) int {
	i := byte(0)
	for _, r := range digits {
		i = damm[i][r-'0']
	}
	return int(i)
}

// Valid says whether s is a whole order number: 20 ASCII digits whose check
// digit is right.
func Valid(s string) bool {
	if len(s) != Len {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return Check(s) == 0
}

// Format shows an order number in its three groups: date, time and tail.
// Anything that is not a whole number is given back as it is.
func Format(s string) string {
	if len(s) != Len {
		return s
	}
	return s[:8] + " " + s[8:14] + " " + s[14:]
}

// zeros are the digit zeros of the scripts our customers and staff type in:
// ASCII, full-width, Arabic-Indic, Persian, Thai, Lao, Khmer, Myanmar,
// Myanmar Shan and Devanagari.
var zeros = []rune{'0', '０', '٠', '۰', '๐', '໐', '០', '၀', '႐', '०'}

func digit(r rune) (rune, bool) {
	for _, z := range zeros {
		if r >= z && r <= z+9 {
			return '0' + (r - z), true
		}
	}
	return 0, false
}

// Digits reads what someone typed or pasted as an order number: every kind
// of digit becomes 0–9 and spaces, dashes, dots and the like are dropped. It
// is "" when the input has anything else in it (a letter, "#23", "Hippo-5"),
// so a store's own numbers are never taken for an order number.
func Digits(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if d, ok := digit(r); ok {
			b.WriteRune(d)
			continue
		}
		switch {
		case unicode.IsSpace(r), r == '-', r == '.', r == '·', r == '_', r == '—', r == '–', r == '/':
			continue
		}
		return ""
	}
	return b.String()
}

// Kind of what someone typed into a search box (§4.6).
type Kind int

const (
	// None: not an order number or its tail; search the other ways.
	None Kind = iota
	// Whole: a whole order number with the right check digit.
	Whole
	// Wrong: 20 digits whose check digit is wrong: "the number is wrong, please check it".
	Wrong
	// Tail: the last 6 digits.
	Tail
)

// Read tells what an input is and gives its digits.
func Read(s string) (Kind, string) {
	d := Digits(s)
	switch {
	case len(d) == Len && Check(d) == 0:
		return Whole, d
	case len(d) == Len:
		return Wrong, d
	case len(d) == TailLen:
		return Tail, d
	}
	return None, d
}
