package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The checks of a home (docs/HOMES_DESIGN.md FY23, FY26, FY28, FY31,
// FY32, FY66): what turns it back at once, with the reason, and what holds
// it for the platform before it goes out.

// houseSamePhotoDays: a picture on another account's home of these days
// holds a home (FY31).
const houseSamePhotoDays = 90

// houseCheck is what the checks found: why it waits (flags), the words,
// and its pictures as kept.
type houseCheck struct {
	flags   []string
	words   *TextCheck
	photos  []PostPhoto
	plans   []PostPhoto
	renders []PostPhoto
}

// houseLister is who lists, as the checks see them: a customer (w) or a
// store (st, homes_store.go).
type houseLister struct {
	by houseBy
	w  *houseWriter
	st *houseStore
}

// pictures checks the pictures are the lister's own uploads: a customer's
// (post_photos), a store's (its images).
func (l *houseLister) pictures(ctx context.Context, q Querier, in []PostPhoto) ([]PostPhoto, []string, error) {
	if l.st != nil {
		return storeHousePhotos(ctx, q, l.by.BranchID, in)
	}
	return listingPhotos(ctx, q, l.by.CustomerID, in)
}

func (c *houseCheck) held() bool { return len(c.flags) > 0 }

func errHouseWords(code, msg string, words []string) *Error {
	return ErrD(http.StatusUnprocessableEntity, code, msg, map[string]any{"words": words})
}

// houseRepeat turns back a second listing up of the same home (FY26): the
// lister's own, other than id.
func houseRepeat(ctx context.Context, q Querier, by houseBy, id int64, key string, size float64) error {
	if key == "" {
		return nil
	}
	col, who := by.owner()
	var same string
	err := q.QueryRow(ctx, `SELECT code FROM house_listings WHERE `+col+`=$1 AND id <> $2 AND house_key=$3 AND abs(size_sqm - $4) <= 3
		AND status IN ('pending', 'published', 'folded') AND phase IN ('open', 'talking') ORDER BY id LIMIT 1`, who, id, key, size).Scan(&same)
	switch {
	case err == nil:
		return ErrD(http.StatusConflict, "HOUSE_REPEAT", "you listed this home already: change that one", map[string]any{"code": same})
	case isNoRows(err):
		return nil
	}
	return err
}

// houseWordsOK reads what is written of a home: what is turned back at once,
// and the words found of those looked at first.
func (a *App) houseWordsOK(ctx context.Context, r HouseRules, in *HouseIn) (*TextCheck, []string, error) {
	// every line a person writes and a reader sees (the tower and the note of
	// the agent's fee were left out: review bea0966 B51a-2)
	lines := []string{in.Title, in.Intro, in.Building, in.Tower, in.Street, in.Area, in.ViewTimes, in.TaxNote, in.Fees.AgentFee.Note}
	text := strings.Join(lines, "\n")
	// the number of a license to sell reads as a phone number would: its words
	// are checked, and a person at the platform looks at every presale
	list := readList(text + "\n" + in.LicenseNo)
	// what the lister says they do not take is no offer of it ("不接日租",
	// "No POGO": review bea0966 B51a-6)
	offered := readList(r.withoutRefused(text) + "\n" + in.LicenseNo)
	// what is never listed here (FY66): short stays, gambling, a name lent, a visa sold
	if words := wordsIn(offered, r.BannedWords); len(words) > 0 {
		return nil, nil, errHouseWords("HOUSE_BANNED", "this cannot be listed in homes", words)
	}
	// no nationality, people or faith (FY28); men or women only for a room or a bed
	if words := wordsIn(offered, r.DiscrimWords); len(words) > 0 {
		return nil, nil, errHouseWords("HOUSE_DISCRIM", "a home is not let by nationality, people or faith", words)
	}
	if in.Kind != "room" && in.Kind != "bed" {
		if words := wordsIn(offered, r.GenderWords); len(words) > 0 {
			return nil, nil, errHouseWords("HOUSE_GENDER", "only a room or a bed is let to women or men only", words)
		}
	}
	tc, err := a.checkText(ctx, text, true)
	if err != nil {
		return nil, nil, err
	}
	tc.Contact = houseContactIn(lines...)
	switch {
	case tc.Contact != "":
		// the number goes in its own field (FY28, FY34)
		return nil, nil, errContact(tc.Contact)
	case tc.Block:
		return nil, nil, errBlocked(tc.BlockRule)
	}
	if _, link := dealRisk(text); link {
		return nil, nil, errContact("link")
	}
	return tc, wordsIn(list, r.HeldWords), nil
}

// houseCapsOK: ahead and deposit within the country's caps (FY23).
func houseCapsOK(c *HouseCountry, in *HouseIn) error {
	if in.Deal != "rent" {
		return nil
	}
	adv, dep := c.caps(in.Price)
	if in.Advance != nil && *in.Advance > adv || in.Deposit != nil && *in.Deposit > dep {
		return ErrD(http.StatusUnprocessableEntity, "HOUSE_CAPS", "more months ahead or of deposit than the country allows",
			map[string]any{"advance_max": adv, "deposit_max": dep, "rent_line": c.RentLine})
	}
	return nil
}

// checkHouse runs the checks; place and c are the home's city and country.
func (a *App) checkHouse(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, l *houseLister, place *plazaInfo, c *HouseCountry,
	id int64, in *HouseIn) (*houseCheck, error) {
	tc, heldWords, err := a.houseWordsOK(ctx, r, in)
	if err != nil {
		return nil, err
	}
	if err := houseCapsOK(c, in); err != nil {
		return nil, err
	}
	photos, tokens, err := l.pictures(ctx, tx, in.Photos)
	if err != nil {
		return nil, err
	}
	plans, planTokens, err := l.pictures(ctx, tx, in.Plans)
	if err != nil {
		return nil, err
	}
	renders, _, err := l.pictures(ctx, tx, in.Renders)
	if err != nil {
		return nil, err
	}
	if len(photos) < r.PhotosMin && (in.Kind != "presale" || len(photos)+len(renders) < r.PhotosMin) {
		return nil, ErrD(http.StatusUnprocessableEntity, "HOUSE_PHOTOS", "more pictures of the home", map[string]any{"min": r.PhotosMin})
	}
	// one home, one listing of an account, or of a store (FY26)
	if err := houseRepeat(ctx, tx, l.by, id, houseKey(in), in.SizeSqm); err != nil {
		return nil, err
	}
	out := &houseCheck{words: tc, flags: []string{}, photos: photos, plans: plans, renders: renders}
	add := func(f string) {
		if !slices.Contains(out.flags, f) {
			out.flags = append(out.flags, f)
		}
	}
	// what a scam says (FY31)
	if len(heldWords) > 0 {
		add("words")
		tc.Hits = append(tc.Hits, heldWords...)
	}
	if tc.Held || tc.Rude {
		add("words")
	}
	if w := l.w; w != nil {
		if w.newbie(r) && w.listed < r.NewHeld {
			add("new_seller")
		}
		if w.level(cr) == "limited" {
			add("struck")
		}
	}
	if st := l.st; st != nil {
		// a new store's first ones (FY31: 新店前 2 套); one not built yet,
		// and a shop handed over for a fee, always (期房、转让)
		if st.listed < r.StoreNewHeld {
			add("new_seller")
		}
		if in.Kind == "presale" {
			add("presale")
		}
		if in.BizDeal == "transfer" {
			add("transfer")
		}
	}
	if place.State() == "strict" {
		add("strict")
	}
	if in.Deal != "biz" {
		// a shop's price is too much its own to say low by the others'
		low, err := houseLow(ctx, tx, r, place.ID, id, in, c.Currency)
		if err != nil {
			return nil, err
		}
		if low {
			add("low_price")
		}
	}
	if l.w != nil {
		// a store's pictures have no hash: the same picture is a person's check
		n, err := housePhotosElsewhere(ctx, tx, r, l.by.CustomerID, append(tokens, planTokens...))
		if err != nil {
			return nil, err
		}
		if n >= 1 {
			add("same_photo")
		}
	}
	return out, nil
}

// houseMiddle is the middle price of the same homes in a city listed in 90
// days (the same deal, kind and bedrooms; for sale a square metre's), and
// how many there are.
func houseMiddle(ctx context.Context, q Querier, plazaID, except int64, deal, kind string, beds int, currency string) (float64, int, error) {
	// of all of them, not of the 500 cheapest (review bea0966 B51a-10)
	var m float64
	var n int
	err := q.QueryRow(ctx, `SELECT coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY CASE WHEN deal = 'sale' THEN price / size_sqm ELSE price END::float8), 0),
			count(*) FROM house_listings
		WHERE plaza_id=$1 AND id <> $2 AND deal=$3 AND kind=$4 AND beds=$5 AND currency=$6 AND status='published'
			AND phase IN ('open', 'talking', 'done') AND created_at > now() - interval '90 days'`,
		plazaID, except, deal, kind, beds, currency).Scan(&m, &n)
	return m, n, err
}

// houseLow says the price is far under the middle one of the same homes
// near (FY31: "比中位数低一半以上，样本至少 5 套").
func houseLow(ctx context.Context, q Querier, r HouseRules, plazaID, id int64, in *HouseIn, currency string) (bool, error) {
	m, n, err := houseMiddle(ctx, q, plazaID, id, in.Deal, in.Kind, in.Beds, currency)
	if err != nil || n < r.LowMin || m <= 0 {
		return false, err
	}
	v := float64(in.Price)
	if in.Deal == "sale" {
		v = float64(in.Price) / in.SizeSqm
	}
	return v*100 < m*float64(r.LowPct), nil
}

// housePhotosElsewhere counts the other accounts whose homes of the last
// days show the same picture as one of these (FY31: 同图).
func housePhotosElsewhere(ctx context.Context, q Querier, r HouseRules, customerID int64, tokens []string) (int, error) {
	if len(tokens) == 0 {
		return 0, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT count(DISTINCT h.customer_id) FROM post_photos m
		JOIN post_photos o ON o.hash IS NOT NULL AND bit_count((o.hash # m.hash)::bit(64)) <= $3 AND o.customer_id <> $1
		JOIN house_listings h ON h.customer_id = o.customer_id AND h.created_at > now() - make_interval(days => $4)
			AND (h.photos @> jsonb_build_array(jsonb_build_object('url', $5 || o.token))
				OR h.plans @> jsonb_build_array(jsonb_build_object('url', $5 || o.token)))
		WHERE m.token = ANY($2) AND m.hash IS NOT NULL`, customerID, tokens, r.SameBits, houseSamePhotoDays, imagePath).Scan(&n)
	return n, err
}
