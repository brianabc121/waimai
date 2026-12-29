package app

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// "发布了…" on the page "关注" (docs/FOLLOW_DESIGN.md GS32, §23.8): what the
// accounts a customer follows put up in the plaza's other channels (二手闲置,
// 求职招聘, 房屋, 黄页), one line each among their posts, by time. Read with
// the page: nothing is written when a thing is put up.
//
// Whose: a store's jobs, homes and yellow pages are the store's in the open.
// A person's things in the market are on their page already ("在卖"). A
// person's jobs, homes and yellow pages are tied to their page nowhere and
// say a phone number: followers are told of those only when the person
// turned it on (community_profiles.tell_posted, off unless they say so),
// or anyone could follow an account to learn whose number it is.

// followNotesMax: the lines one page of "关注" has at most
const followNotesMax = 30

// FollowNote is one such line.
type FollowNote struct {
	// Kind: market, job, house, yp
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	// Code: a home's and a yellow page's link (/homes/<code>, /directory/<code>)
	Code  string    `json:"code,omitempty"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
	By    PostFace  `json:"by"`
	// BrandID: the brand's, for a store's: one the reader stops seeing takes
	// its lines out of the page they stand on
	BrandID int64 `json:"brand_id,omitempty"`

	person, brand int64
}

// followNotes reads what some accounts put up from a moment (in) to another
// (out), the newest first: only what is still up, in a country where its
// channel is on. The accounts are those whose posts the reader may read
// (followedOf): nobody blocked either way, no store they chose not to see.
func (a *App) followNotes(ctx context.Context, fs []*followedAccount, from, to time.Time) ([]FollowNote, error) {
	people, month, brands := followedIDs(fs)
	out := []FollowNote{}
	if len(people)+len(brands) == 0 {
		return out, nil
	}
	telling := []int64{}
	for _, f := range fs {
		if f.person != 0 && f.tells {
			telling = append(telling, f.person)
		}
	}
	read := func(kind, sql string, args ...any) error {
		return rowsEach(ctx, a.DB, sql, args, func(r pgx.Rows) error {
			n := FollowNote{Kind: kind}
			out = append(out, n)
			l := &out[len(out)-1]
			return r.Scan(&l.ID, &l.Code, &l.Title, &l.At, &l.person, &l.brand)
		})
	}
	// "at" is when a thing first went out: put up again, it says nothing
	// again. $1 is each channel's own (the countries where it is off; homes
	// and yellow pages keep theirs in a table and take a 0); $2 from, $3 to,
	// $4 the most, $5 those whose page shows 30 days.
	const window = ` WHERE at >= $2 AND at < $3 AND (NOT person = ANY($5) OR at > now() - interval '30 days')
		ORDER BY at DESC, id DESC LIMIT $4`
	if len(people) > 0 {
		off, err := a.marketOffCountries(ctx)
		if err != nil {
			return nil, err
		}
		if err := read("market", `SELECT id, '', title, at, person, 0::bigint FROM (
				SELECT l.id, l.title, l.published_at AS at, l.customer_id AS person FROM market_listings l
				WHERE l.customer_id = ANY($6) AND `+listingLiveSQL+` AND l.country_code <> ALL($1)) x`+window,
			off, from, to, followNotesMax, month, people); err != nil {
			return nil, err
		}
	}
	if len(telling)+len(brands) == 0 {
		return a.dressNotes(ctx, out)
	}
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	// what a store put up under no brand is its main brand's (the stores of
	// the followed brands)
	branches := []int64{}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT branch_id FROM brands WHERE id = ANY($1)`, []any{brands}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		branches = append(branches, id)
		return err
	}); err != nil {
		return nil, err
	}
	// $6 the people who tell their followers; $7 the brands, for a job the
	// brands' stores and $8 the brands: one a store put up under a brand the
	// reader does not follow is not theirs to read here, and takes no place
	// among the most (review bea0966 B56-14)
	if err := read("job", `SELECT id, '', title, at, person, brand FROM (
			SELECT j.id, j.title, j.published_at AS at, CASE WHEN j.poster = 'person' THEN j.customer_id ELSE 0 END AS person,
				CASE WHEN j.poster = 'store' THEN coalesce(j.brand_id, mb.id, 0) ELSE 0 END AS brand`+jobFromSQL+`
				LEFT JOIN brands mb ON mb.branch_id = j.branch_id AND mb.is_main AND j.brand_id IS NULL
			WHERE (j.poster = 'person' AND j.customer_id = ANY($6) OR j.poster = 'store' AND j.branch_id = ANY($7) AND coalesce(j.brand_id, mb.id) = ANY($8))
				AND `+jobLiveSQL+`) x`+window,
		off, from, to, followNotesMax, month, telling, branches, brands); err != nil {
		return nil, err
	}
	if err := read("house", `SELECT id, code, title, at, person, brand FROM (
			SELECT h.id, h.code, h.title, coalesce(h.first_published_at, h.published_at) AS at, coalesce(h.customer_id, 0) AS person,
				coalesce(h.brand_id, 0) AS brand
			FROM house_listings h
			WHERE (h.customer_id = ANY($6) OR h.brand_id = ANY($7)) AND h.status = 'published' AND h.phase IN ('open', 'talking') AND h.expires_at > now()
				AND NOT EXISTS (SELECT 1 FROM house_countries k WHERE k.country_code = h.country_code AND k.mode = 'off')
				AND $1::bigint = 0) x`+window,
		0, from, to, followNotesMax, month, telling, brands); err != nil {
		return nil, err
	}
	// a yellow page of one's own, or of a store's making: not the one a store
	// has by itself from its shop, nor one the platform or somebody else
	// listed. One whose post went to the plaza is among the posts already.
	if err := read("yp", `SELECT id, code, title, at, person, brand FROM (
			SELECT e.id, e.code, e.name AS title, e.created_at AS at, coalesce(e.customer_id, 0) AS person, coalesce(e.brand_id, 0) AS brand`+ypFrom+`
			WHERE (e.branch_id IS NULL AND e.customer_id = ANY($6) OR e.brand_id = ANY($7)) AND NOT e.auto AND e.by_admin IS NULL
				AND e.status = 'live' AND p.status = 'published' AND NOT (e.customer_id IS NOT NULL AND p.plaza = 'in')
				AND coalesce((SELECT y.mode FROM yp_countries y WHERE y.country_code = e.country_code), 'open') <> 'off'
				AND $1::bigint = 0) x`+window,
		0, from, to, followNotesMax, month, telling, brands); err != nil {
		return nil, err
	}
	return a.dressNotes(ctx, out)
}

// dressNotes puts the lines in order, keeps the newest, and says whose each is.
func (a *App) dressNotes(ctx context.Context, out []FollowNote) ([]FollowNote, error) {
	sort.SliceStable(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if !x.At.Equal(y.At) {
			return x.At.After(y.At)
		}
		if x.Kind != y.Kind {
			return x.Kind < y.Kind
		}
		return x.ID > y.ID
	})
	if len(out) > followNotesMax {
		out = out[:followNotesMax]
	}
	var ps, bs []int64
	for _, n := range out {
		if n.person != 0 {
			ps = append(ps, n.person)
		} else {
			bs = append(bs, n.brand)
		}
	}
	slices.Sort(ps)
	slices.Sort(bs)
	pf, err := customerFaces(ctx, a.DB, slices.Compact(ps))
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, slices.Compact(bs))
	if err != nil {
		return nil, err
	}
	for i := range out {
		if n := &out[i]; n.person != 0 {
			n.By = pf[n.person]
		} else {
			n.By, n.BrandID = bf[n.brand], n.brand
		}
	}
	return out, nil
}
