package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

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
