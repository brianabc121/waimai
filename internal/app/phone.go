package app

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"github.com/brianabc121/waimai/internal/phone"
)

// Phone numbers are kept as E.164 (+639668029171), whoever typed them and
// however (docs/PHONE_CHECK_DESIGN.md). internal/phone reads them; here is how
// a refused one is answered and which country a number without its code is
// of.

// homeCountry is the country of a number written without its code where
// nothing else says which: the country the system started in.
const homeCountry = "PH"

// phoneWhy is the English for a refused number; the pages say it in the
// customer's language from the code and the details.
var phoneWhy = map[string]string{
	phone.Empty:     "a phone number is required",
	phone.NotNumber: "a phone number has only digits",
	phone.NoCountry: "no country has this calling code",
	phone.TooShort:  "the phone number is too short",
	phone.TooLong:   "the phone number is too long",
	phone.BadLength: "the phone number has the wrong number of digits",
	phone.NotMobile: "this is not a mobile number: it cannot receive a text",
}

// phoneErr is the answer to a number that cannot be kept: 422 PHONE_<reason>
// (PHONE_TOO_SHORT …), with the country and, when known, how many digits are
// missing or extra and the country it looks like.
func phoneErr(r phone.Result) *Error {
	d := map[string]any{}
	if r.Country != "" {
		d["country"] = r.Country
	}
	if r.Need > 0 {
		d["need"] = r.Need
	}
	if r.SuggestCountry != "" {
		d["suggest"], d["suggest_country"] = r.Suggest, r.SuggestCountry
	}
	msg := phoneWhy[r.Error]
	if msg == "" {
		msg = "enter a valid phone number"
	}
	return ErrD(http.StatusUnprocessableEntity, "PHONE_"+r.Error, msg, d)
}

// phoneOf checks a number typed for use and gives it as kept. One without its
// code is read as a number of country (a store's), or of homeCountry.
// Warnings (a landline, a range not known yet) do not stop it.
func phoneOf(raw, country string, use phone.Use) (string, error) {
	if country == "" {
		country = homeCountry
	}
	r := phone.Check(raw, country, use)
	if r.Error != "" {
		return "", phoneErr(r)
	}
	return r.E164, nil
}

// bizPhoneNeeded is bizPhone where a number must be given: none is refused
// as phoneOf refuses it (review d70f746 B28a…B32-1).
func bizPhoneNeeded(raw, country string) (string, string, error) {
	if strings.TrimSpace(raw) == "" {
		_, err := phoneOf(raw, country, phone.Business)
		return "", "", err
	}
	return bizPhone(raw, "", country)
}

// phoneField marks a refused number with the field it was typed in, for a
// form with more than one number (the phone and WhatsApp): details.field.
func phoneField(err error, field string) error {
	var e *Error
	if errors.As(err, &e) {
		if d, ok := e.Details.(map[string]any); ok {
			d["field"] = field
		}
	}
	return err
}

// lookupPhone is a number typed to find someone by, as numbers are kept; as
// typed, without spaces and dashes, when it cannot be read as one (so a
// search for it finds nothing rather than failing).
func lookupPhone(raw, country string) string {
	if country == "" {
		country = homeCountry
	}
	if e := phone.Normalize(raw, country); e != "" {
		return e
	}
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
}

// keptPhone is raw as a number kept whole, "" when it does not read as one
// (for code where a variable is called phone).
func keptPhone(raw, country string) string {
	if country == "" {
		country = homeCountry
	}
	return phone.Normalize(raw, country)
}

// phoneSearch is what a search box's text is looked for by in a phone
// column kept as +E.164 (docs/PHONE_CHECK_DESIGN.md §10), whatever the
// store's country: written with its code (+63 0917…, 0063 917…, +63 63 917…)
// the digits of the number as tidied; written at home, its digits without
// the 0 dialled in front (0917 123 → 917123), so the numbers holding them
// are found; digits in any script. "" when there are fewer than 3 digits (a
// name, a word): it finds no number. A search box never says a number is
// wrong.
func phoneSearch(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.IndexFunc(s, unicode.IsLetter) >= 0 {
		return "" // a name, an order number, an address
	}
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "＋") || strings.HasPrefix(phone.Digits(s), "00") {
		// a whole number of a range that is known: as it is kept
		if r := phone.Check(s, homeCountry, phone.Contact); r.Error == "" && r.Warn != phone.UnknownRange && r.E164 != "" {
			return r.E164[1:]
		}
		// half a number has no reading as a whole one (or reads as one of
		// a range nobody knows, its 0 kept): the 0 after its code ("+63
		// 0917 12") or the code a second time ("+63 63 917 1") stayed in
		// what was looked for, and nothing was found (review 21f1e0c B40-2)
		if h := phone.Half(s); len(h) >= 3 {
			return h
		}
	}
	all := phone.Digits(s)
	d := strings.TrimLeft(all, "0")
	if len(d) < 3 {
		// the end of a number can start with zeros ("0031" of +63 912 000
		// 0031): without them too little is left to look for, so it is
		// looked for as typed; before, such a number was never found by
		// its last four digits
		if len(all) >= 3 {
			return all
		}
		return ""
	}
	return d
}

// phoneLook is phoneSearch for a list searched by a part of a number
// (phoneHas): half a number written with 00 and its code may as well be the
// end of one typed as it is ("006301" of +63 917 900 6301), so both are
// looked for then, "a|b" (review d70f746 B38…-9: only the first was).
func phoneLook(raw string) string {
	d := phoneSearch(raw)
	if all := phone.Digits(raw); d != "" && strings.HasPrefix(all, "00") && all != d && !strings.ContainsAny(raw, "+＋") {
		return d + "|" + all
	}
	return d
}

// phoneHas is the condition that the number in col holds what param (a
// phoneLook) says, either of the two when there are two: nothing when it
// is "".
func phoneHas(col, param string) string {
	return `(` + param + ` <> '' AND (` + col + ` LIKE '%' || split_part(` + param + `, '|', 1) || '%'
		OR split_part(` + param + `, '|', 2) <> '' AND ` + col + ` LIKE '%' || split_part(` + param + `, '|', 2) || '%'))`
}

// What a number is for, for code where a variable is called phone.
const (
	forSMS      = phone.SMS
	forContact  = phone.Contact
	forBusiness = phone.Business
)

// phoneAt is a number a store's staff typed for use: one written without its
// code is of the store's country.
func phoneAt(ctx context.Context, q Querier, branchID int64, raw string, use phone.Use) (string, error) {
	cc, err := storeCountry(ctx, q, branchID)
	if err != nil {
		return "", err
	}
	return phoneOf(raw, cc, use)
}

// bizPhone is a business number as kept and its extension (a store's, a
// supplier's, a warehouse's: docs/PHONE_CHECK_DESIGN.md §5), "" when none is
// given. The extension is typed in the number ("(02) 8123 4567 转 12") or
// given on its own; one written without its code is of country.
func bizPhone(raw, ext, country string) (string, string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", "", nil
	}
	if country == "" {
		country = homeCountry
	}
	r := phone.Check(raw, country, phone.Business)
	if r.Error != "" {
		return "", "", phoneErr(r)
	}
	// digits in any script, as the number itself takes them: "１２" in the
	// box of its own was refused (review 21f1e0c B40-9)
	ext = strings.Map(func(c rune) rune {
		if d := phone.Digits(string(c)); d != "" {
			return rune(d[0])
		}
		return c
	}, strings.TrimSpace(ext))
	if ext == "" {
		ext = r.Ext
	}
	if !extRe.MatchString(ext) {
		return "", "", ErrD(http.StatusUnprocessableEntity, "PHONE_EXT", "an extension is up to 8 digits", map[string]any{"country": r.Country})
	}
	return r.E164, ext, nil
}

var extRe = regexp.MustCompile(`^[0-9]{0,8}$`)

// storeCountry is the country of a store, for the numbers its staff type.
func storeCountry(ctx context.Context, q Querier, branchID int64) (string, error) {
	var cc string
	err := q.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1`, branchID).Scan(&cc)
	if isNoRows(err) {
		return homeCountry, nil
	}
	if cc == "" {
		cc = homeCountry
	}
	return strings.ToUpper(cc), err
}
