package app

// 黄页 — a store's entries (docs/YELLOW_PAGES_DESIGN.md §11, HY37, HY41,
// HY44–HY49). Each brand of a store that opened has one of its own (auto)
// that ypStoreSync keeps from the shop: its name, address, hours, number,
// logo and cover, its page in the mall (在线点单) and whether it is paused
// (暂停营业); folded while the store is closed, suspended or the brand
// switched off. The store fills in what the shop does not say (a line, its
// languages, a price note, pictures, an intro, its accounts, a website),
// may switch it off (paused), list up to three more of the same shop under
// other categories (宴会外烩, 批发: the same address, hours and number,
// a name and words of their own), and claim an entry someone else listed
// of it: the two become one (HY41). An entry's post is the brand's
// (author 'brand', out of the store's feed and the plaza): the store
// answers its talk with the posts' own routes. In the back office:
// 市场营销 → 黄页 (post.write). No money here (§16.7).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// ypStoreExtras: entries a brand lists beside its own (HY25).
const ypStoreExtras = 3

// ypStoreLiveSQL: a store (b, of the merchant m) whose brands are in the
// directory: opened (or one that only hires, which never opens, HY48; or a
// real estate agency's, which lists homes and never opens, §23.7 of
// docs/HOMES_DESIGN.md),
// on the map, not suspended, its licences checked where its trade needs
// them (as the mall and the plaza).
const ypStoreLiveSQL = `b.deleted_at IS NULL AND b.lat IS NOT NULL AND b.lng IS NOT NULL AND m.deleted_at IS NULL AND m.status = 'active'
	AND (b.opened_at IS NOT NULL OR 'hire' = ANY (b.service_modes) OR 'homes' = ANY (b.service_modes)) AND ` + licensedSQL

// ypStoreFrom joins a brand (br) to its store (b) and merchant (m).
const ypStoreFrom = ` FROM brands br JOIN branches b ON b.id = br.branch_id JOIN merchants m ON m.id = b.merchant_id`

// ypStoreColsSQL are what an entry takes from its brand (br) and store (b):
// the name (an outlet of a head office's brand with the store's name, the
// store's main brand by the store's, any other by its own), the address,
// where, the area, country and clock, the hours (the brand's own when it
// has them, open == close round the clock), the number (one in E.164),
// the logo and cover, the brand's page, paused, only hiring, only listing homes.
const ypStoreColsSQL = `left(CASE WHEN br.chain_brand_id IS NOT NULL THEN br.name || ' ' || b.name WHEN br.is_main THEN b.name ELSE br.name END, 40),
	left(b.address, 200), b.lat, b.lng, left(coalesce(nullif(b.district, ''), b.city), 80), upper(b.country_code), b.timezone,
	(SELECT CASE WHEN h.o = h.c THEN '{"mode": "24h"}'::jsonb ELSE jsonb_build_object('mode', 'week', 'days',
		jsonb_build_array(h.d, h.d, h.d, h.d, h.d, h.d, h.d)) END
	 FROM (SELECT o, c, jsonb_build_array(jsonb_build_array(o, c)) d FROM (SELECT CASE WHEN br.open_time <> '' AND br.open_time <> br.close_time THEN br.open_time ELSE b.open_time END o,
		CASE WHEN br.open_time <> '' AND br.open_time <> br.close_time THEN br.close_time ELSE b.close_time END c) oc) h),
	CASE WHEN b.phone ~ '^\+[1-9][0-9]{6,14}$' THEN jsonb_build_array(jsonb_build_object('n', b.phone, 'ok', NULL)) ELSE '[]'::jsonb END,
	CASE WHEN b.phone ~ '^\+[1-9][0-9]{6,14}$' THEN ARRAY[b.phone] ELSE '{}'::text[] END,
	CASE WHEN br.logo_url <> '' THEN br.logo_url ELSE b.logo_url END, CASE WHEN br.cover_url <> '' THEN br.cover_url ELSE b.cover_url END,
	br.slug, (b.paused OR br.paused OR fee_locked(m.id) IS NOT NULL), 'hire' = ANY (b.service_modes), 'homes' = ANY (b.service_modes)`

// ypStoreCols are the columns of yp_entries ypStoreColsSQL fills, in its order.
const ypStoreCols = `name, address, lat, lng, area, country_code, tz, hours, phones, phone_keys, logo, cover, store_slug, store_paused, store_hire, store_homes`

// ypStoreSync keeps the stores' entries from their shops (HY37, HY45):
// makes the entry of each brand of a store that opened and has none, copies
// what the shop says when it changed (an extra entry keeps its own name),
// folds those of a store that closed and opens them again after. branchID
// 0: every store (the worker, every few minutes); else that one's (its
// back office's page). Says how many entries it made or changed.
func (a *App) ypStoreSync(ctx context.Context, branchID int64) (int, error) {
	n := 0
	// the new ones: a few hundred a run, the rest on the next
	rows, err := a.DB.Query(ctx, `SELECT br.id, b.id`+ypStoreFrom+`
		WHERE br.status = 'active' AND `+ypStoreLiveSQL+` AND ($1::bigint = 0 OR b.id = $1)
			AND char_length(CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END) >= 2
			AND NOT EXISTS (SELECT 1 FROM yp_entries e WHERE e.brand_id = br.id AND e.auto AND e.status <> 'deleted')
		ORDER BY br.id LIMIT 300`, branchID)
	if err != nil {
		return 0, err
	}
	type pair struct{ brand, branch int64 }
	news, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var p pair
		return p, r.Scan(&p.brand, &p.branch)
	})
	if err != nil {
		return 0, err
	}
	if len(news) > 0 {
		if err := a.syncPlazas(ctx); err != nil {
			return 0, err
		}
	}
	for _, p := range news {
		made, err := a.ypStoreMake(ctx, p.branch, p.brand)
		if err != nil {
			return n, err
		}
		if made {
			n++
		}
	}
	changed, err := a.ypStoreCopy(ctx, branchID)
	if err != nil {
		return n, err
	}
	n += changed
	// a store closed, suspended, its brand off: folded (HY37); open again: back
	tag, err := a.DB.Exec(ctx, `UPDATE yp_entries e SET status = 'folded', fold_why = 'store', updated_at = now()
		WHERE e.branch_id IS NOT NULL AND e.status = 'live' AND ($1::bigint = 0 OR e.branch_id = $1)
			AND NOT EXISTS (SELECT 1`+ypStoreFrom+` WHERE br.id = e.brand_id AND br.status = 'active' AND `+ypStoreLiveSQL+`)`, branchID)
	if err != nil {
		return n, err
	}
	n += int(tag.RowsAffected())
	tag, err = a.DB.Exec(ctx, `UPDATE yp_entries e SET status = 'live', fold_why = '', updated_at = now()
		WHERE e.branch_id IS NOT NULL AND e.status = 'folded' AND e.fold_why = 'store' AND ($1::bigint = 0 OR e.branch_id = $1)
			AND EXISTS (SELECT 1`+ypStoreFrom+` WHERE br.id = e.brand_id AND br.status = 'active' AND `+ypStoreLiveSQL+`)`, branchID)
	if err != nil {
		return n, err
	}
	return n + int(tag.RowsAffected()), nil
}

// ypStoreCopy copies what the shops say now to their entries, and finds the
// city of each that changed again: all at once, or a shop that moved kept
// its old city when the second half failed (review bea0966 B52b-14). A name
// of one character is no entry's (HY19): it keeps the one it had, for one
// such shop stopped the whole directory's upkeep (B52b-2). Says how many it
// changed.
func (a *App) ypStoreCopy(ctx context.Context, branchID int64) (int, error) {
	const (
		name = `CASE WHEN e.auto AND char_length(x.name) >= 2 THEN x.name ELSE e.name END`
		// the shop's area, or the one found; moved, found again (B52b-21)
		area = `CASE WHEN x.area <> '' THEN x.area WHEN x.lat = e.lat AND x.lng = e.lng THEN e.area ELSE '' END`
		vals = `x.address, x.lat, x.lng, ` + area + `, x.country_code, x.tz, x.hours, x.phones, x.phone_keys, x.logo, x.cover, x.store_slug,
				x.store_paused, x.store_hire, x.store_homes`
		diff = ` FROM x WHERE e.brand_id = x.brand AND e.branch_id IS NOT NULL AND e.status <> 'deleted'
			AND (` + name + `, ` + vals + `) IS DISTINCT FROM (e.name, e.address, e.lat, e.lng, e.area, e.country_code, e.tz, e.hours, e.phones,
				e.phone_keys, e.logo, e.cover, e.store_slug, e.store_paused, e.store_hire, e.store_homes)`
	)
	with := `WITH x (brand, ` + ypStoreCols + `) AS (SELECT br.id, ` + ypStoreColsSQL + ypStoreFrom + `
		WHERE ($1::bigint = 0 OR b.id = $1) AND b.lat IS NOT NULL AND b.lng IS NOT NULL) `
	var any bool
	if err := a.DB.QueryRow(ctx, with+`SELECT EXISTS (SELECT 1 FROM yp_entries e JOIN x ON true`+
		strings.TrimPrefix(diff, ` FROM x`)+`)`, branchID).Scan(&any); err != nil || !any {
		return 0, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return 0, err
	}
	type moved struct {
		id, post int64
		at       LatLng
		area     string
	}
	var changed []moved
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, with+`UPDATE yp_entries e SET (`+ypStoreCols+`, updated_at) = (`+name+`, `+vals+`, now())`+diff+`
			RETURNING e.id, e.lat, e.lng, coalesce(e.post_id, 0), e.area`, branchID)
		if err != nil {
			return err
		}
		changed, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (moved, error) {
			var m moved
			return m, r.Scan(&m.id, &m.at[0], &m.at[1], &m.post, &m.area)
		})
		if err != nil {
			return err
		}
		for _, m := range changed {
			pl, area, err := a.plazaAt(ctx, tx, rules, m.at)
			if err != nil {
				return err
			}
			var plazaID int64
			if pl != nil {
				plazaID = pl.ID
			}
			if m.area == "" {
				m.area = area
			}
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET plaza_id = nullif($2, 0), area = left($3, 80) WHERE id=$1`, m.id, plazaID, m.area); err != nil {
				return err
			}
			if m.post != 0 {
				if _, err := tx.Exec(ctx, `UPDATE posts SET plaza_id = nullif($2, 0), lat=$3, lng=$4, area = left($5, 80) WHERE id=$1`,
					m.post, plazaID, m.at[0], m.at[1], m.area); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(changed), nil
}

// ypStoreMake makes a brand's own entry (HY45): its category from the
// shop's kind (yp_store_map), its post the brand's, out at once (what it
// says is the shop's). false when another run made it first.
func (a *App) ypStoreMake(ctx context.Context, branchID, brandID int64) (bool, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return false, err
	}
	var at LatLng
	var bt, cat string
	if err := a.DB.QueryRow(ctx, `SELECT b.lat, b.lng, b.business_type, coalesce((SELECT c.code FROM branch_categories bc
			JOIN store_categories c ON c.id = bc.category_id WHERE bc.branch_id = b.id ORDER BY c.sort, c.id LIMIT 1), '')
		FROM branches b WHERE b.id=$1`, branchID).Scan(&at[0], &at[1], &bt, &cat); err != nil {
		return false, err
	}
	pl, area, err := a.plazaAt(ctx, a.DB, rules, at)
	if err != nil {
		return false, err
	}
	var plazaID int64
	if pl != nil {
		plazaID = pl.ID
	}
	made := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ypstore:' || $1::bigint::text))`, brandID); err != nil {
			return err
		}
		var have bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries WHERE brand_id=$1 AND auto AND status <> 'deleted')`, brandID).Scan(&have); err != nil || have {
			return err
		}
		catID, err := ypStoreCategory(ctx, tx, bt, cat)
		if err != nil {
			return err
		}
		code, err := newYpCode(ctx, tx)
		if err != nil {
			return err
		}
		var id int64
		var name, areaOf string
		if err := tx.QueryRow(ctx, `INSERT INTO yp_entries (code, kind, branch_id, brand_id, auto, category_id, place_mode, plaza_id, `+ypStoreCols+`)
			SELECT $1, 'business', b.id, br.id, true, $3::bigint, 'shop', nullif($4::bigint, 0), `+ypStoreColsSQL+ypStoreFrom+` WHERE br.id = $2
			RETURNING id, name, area`, code, brandID, catID, plazaID).Scan(&id, &name, &areaOf); err != nil {
			return err
		}
		if areaOf == "" && area != "" {
			areaOf = clipRunes(area, 80)
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET area=$2 WHERE id=$1`, id, areaOf); err != nil {
				return err
			}
		}
		var postID int64
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, body, lang, media, status, plaza_id, plaza, topic,
				cards, lat, lng, area, yp_id)
			VALUES ('brand',$1,$2,$3,'','[]','published',nullif($4,0),'','yp',$5,$6,$7,left($8, 80),$9) RETURNING id`,
			branchID, brandID, ypPostBody(name, "", "", ""), plazaID, cardsBody([]CardRef{{K: "yp", ID: id, N: code}}),
			at[0], at[1], areaOf, id).Scan(&postID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET post_id=$2 WHERE id=$1`, id, postID); err != nil {
			return err
		}
		made = true
		return nil
	})
	return made, err
}

// ypStoreCategory is the category a shop of the kind goes in (HY45): its
// business type's, else its first mall category's, else the default. One
// the platform took from businesses since (only it lists there) is passed
// by: the store could not have changed its entry (review bea0966 B52b-24).
func ypStoreCategory(ctx context.Context, q Querier, businessType, mallCat string) (int64, error) {
	var keys []string
	if businessType != "" && businessType != "other" {
		keys = append(keys, "type:"+businessType)
	}
	if mallCat != "" {
		keys = append(keys, "cat:"+mallCat)
	}
	keys = append(keys, "default")
	var id int64
	err := q.QueryRow(ctx, `SELECT m.category_id FROM yp_store_map m JOIN yp_categories c ON c.id = m.category_id
		WHERE m.source = ANY($1) AND c.mode IN ('open', 'held') AND 'business' = ANY (c.kinds) ORDER BY array_position($1, m.source) LIMIT 1`, keys).Scan(&id)
	if isNoRows(err) {
		// no map at all: the first business category there is
		err = q.QueryRow(ctx, `SELECT id FROM yp_categories WHERE parent_id IS NOT NULL AND mode IN ('open', 'held')
			AND 'business' = ANY (kinds) ORDER BY sort, id LIMIT 1`).Scan(&id)
	}
	return id, err
}

// ---- the back office: 市场营销 → 黄页 (HY44) ----

// YpStats are what an entry brought in some days (HY47): who opened it,
// was shown its numbers, asked the way, asked the store, went to the store
// from it (在线点单), and the orders finished within a day of that.
type YpStats struct {
	Views   int `json:"views"`
	Reveals int `json:"reveals"`
	Navs    int `json:"navs"`
	Asks    int `json:"asks"`
	Enters  int `json:"enters"`
	Orders  int `json:"orders"`
}

// StoreYp is one of a store's entries as its back office shows it.
type StoreYp struct {
	ID        int64             `json:"id"`
	Code      string            `json:"code"`
	BrandID   int64             `json:"brand_id"`
	Auto      bool              `json:"auto"`
	Name      string            `json:"name"`
	Tagline   string            `json:"tagline"`
	Intro     string            `json:"intro"`
	PriceNote string            `json:"price_note"`
	Category  string            `json:"category"`
	Extra     []string          `json:"extra"`
	Langs     []string          `json:"langs"`
	Photos    []PostMedia       `json:"photos"`
	Messenger map[string]string `json:"messengers"`
	Website   string            `json:"website"`
	Logo      string            `json:"logo,omitempty"`
	Cover     string            `json:"cover,omitempty"`
	Address   string            `json:"address"`
	Phones    []string          `json:"phones"`
	Hours     YpHours           `json:"hours"`
	// State: live, paused (switched off), folded (the store closed),
	// review, removed; Paused: the store pauses its orders (暂停营业)
	State    string   `json:"state"`
	Paused   bool     `json:"store_paused,omitempty"`
	Marks    []string `json:"marks"`
	Recs     int      `json:"recs"`
	Comments int      `json:"comments"`
	PostID   int64    `json:"post_id"`
	Week     YpStats  `json:"week"`
	Month    YpStats  `json:"month"`
	// Flags: the yellow bar and what people said is wrong (HY49)
	Flags *YpFlags `json:"flags,omitempty"`
	// Feed: its post in the plaza's feed ('' never sent, in, held, out: HY26)
	Feed string `json:"feed"`
}

// StoreYpBrand is a brand of the store and its entries.
type StoreYpBrand struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Extras int    `json:"extras"`
}

// StoreYpPage is the store's 黄页 page.
type StoreYpPage struct {
	Entries []*StoreYp     `json:"entries"`
	Brands  []StoreYpBrand `json:"brands"`
	// ExtrasMax a brand lists beside its own; Mode: the directory in the
	// store's country (open, view, off); Open: the store opened (an entry
	// of its own comes once it did)
	ExtrasMax int    `json:"extras_max"`
	Mode      string `json:"mode"`
	Open      bool   `json:"open"`
}

// StoreYps is the store's entries, kept from the shop first.
func (a *App) StoreYps(ctx context.Context, branchID int64) (*StoreYpPage, error) {
	if _, err := a.ypStoreSync(ctx, branchID); err != nil {
		return nil, err
	}
	out := &StoreYpPage{Entries: []*StoreYp{}, Brands: []StoreYpBrand{}, ExtrasMax: ypStoreExtras}
	var cc string
	if err := a.DB.QueryRow(ctx, `SELECT upper(b.country_code), `+ypStoreLiveSQL+` FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.id=$1`, branchID).Scan(&cc, &out.Open); err != nil {
		return nil, err
	}
	mode, err := ypMode(ctx, a.DB, cc)
	if err != nil {
		return nil, err
	}
	out.Mode = mode
	rows, err := a.DB.Query(ctx, `SELECT id, CASE WHEN is_main AND chain_brand_id IS NULL THEN (SELECT name FROM branches WHERE id=$1) ELSE name END
		FROM brands WHERE branch_id=$1 AND status='active' ORDER BY is_main DESC, sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	if out.Brands, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoreYpBrand, error) {
		var b StoreYpBrand
		return b, r.Scan(&b.ID, &b.Name)
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE e.branch_id=$1 AND e.status <> 'deleted' ORDER BY e.brand_id, NOT e.auto, e.id`, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYp)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, e := range list {
		s := e.storeYp(cats)
		if s.Flags, err = ypFlagsOf(ctx, a.DB, e, yr); err != nil {
			return nil, err
		}
		if s.Flags.Bar == "" && len(s.Flags.Open) == 0 {
			s.Flags = nil
		}
		out.Entries = append(out.Entries, s)
		ids = append(ids, e.ID)
		if !e.Auto {
			for i := range out.Brands {
				if out.Brands[i].ID == e.BrandID {
					out.Brands[i].Extras++
				}
			}
		}
	}
	for _, days := range []int{7, 30} {
		stats, err := a.ypStatsOf(ctx, ids, days)
		if err != nil {
			return nil, err
		}
		for _, s := range out.Entries {
			if days == 7 {
				s.Week = stats[s.ID]
			} else {
				s.Month = stats[s.ID]
			}
		}
	}
	return out, nil
}

func (e *ypRow) storeYp(cats map[int64]*YpCategory) *StoreYp {
	s := &StoreYp{ID: e.ID, Code: e.Code, BrandID: e.BrandID, Auto: e.Auto, Name: e.Name, Tagline: e.Tagline, Intro: e.Intro,
		PriceNote: e.PriceNote, Extra: []string{}, Langs: e.Langs, Photos: e.Photos, Messenger: e.Messengers, Website: e.Website,
		Logo: e.Logo, Cover: e.Cover, Address: e.Address, Phones: phoneKeys(e.Phones), Hours: e.Hours, State: e.state(),
		Paused: e.StorePaused, Marks: e.marks(), Recs: e.Likes, Comments: e.Comments, PostID: e.PostID, Feed: e.PostPlaza}
	if s.Langs == nil {
		s.Langs = []string{}
	}
	if c := cats[e.CategoryID]; c != nil {
		s.Category = c.Slug
	}
	for _, id := range e.ExtraCats {
		if c := cats[id]; c != nil {
			s.Extra = append(s.Extra, c.Slug)
		}
	}
	return s
}

// ypStatsOf reads what the entries brought in the last days (HY47): its
// post's opens and ways into the store (post_stats_daily), the numbers
// shown (yp_reveals), the ways asked and the store asked (yp_hits), the
// orders its post brought (post_orders).
func (a *App) ypStatsOf(ctx context.Context, ids []int64, days int) (map[int64]YpStats, error) {
	out := map[int64]YpStats{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT e.id,
			coalesce((SELECT sum(s.opens) FROM post_stats_daily s WHERE s.post_id = e.post_id AND s.day > current_date - $2::int), 0)::int,
			(SELECT count(*) FROM yp_reveals r WHERE r.entry_id = e.id AND r.day > current_date - $2::int)::int,
			(SELECT count(*) FROM yp_hits h WHERE h.entry_id = e.id AND h.kind = 'nav' AND h.day > current_date - $2::int)::int,
			(SELECT count(*) FROM yp_hits h WHERE h.entry_id = e.id AND h.kind = 'ask' AND h.day > current_date - $2::int)::int,
			coalesce((SELECT sum(s.enters) FROM post_stats_daily s WHERE s.post_id = e.post_id AND s.day > current_date - $2::int), 0)::int,
			(SELECT count(*) FROM post_orders o WHERE o.post_id = e.post_id AND o.completed_at > now() - make_interval(days => $2::int))::int
		FROM yp_entries e WHERE e.id = ANY($1)`, ids, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var s YpStats
		if err := rows.Scan(&id, &s.Views, &s.Reveals, &s.Navs, &s.Asks, &s.Enters, &s.Orders); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

// StoreYpIn is what a store says of one of its entries: what the shop does
// not. Name and BrandID are a new one's (an extra entry, HY25); the
// brand's own goes by the shop's name.
type StoreYpIn struct {
	BrandID    int64             `json:"brand_id"`
	Name       string            `json:"name"`
	Category   string            `json:"category"`
	Extra      []string          `json:"extra"`
	Tagline    string            `json:"tagline"`
	Intro      string            `json:"intro"`
	PriceNote  string            `json:"price_note"`
	Langs      []string          `json:"langs"`
	Photos     []PostMedia       `json:"photos"`
	Messengers map[string]string `json:"messengers"`
	Website    string            `json:"website"`
	Lang       string            `json:"lang"`
	// ToFeed: 同时发到动态 (HY26), only as it is listed: the store's plaza post of the day
	ToFeed bool `json:"to_feed"`
}

func (in *StoreYpIn) clean() error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.Tagline = strings.Join(strings.Fields(in.Tagline), " ")
	in.Intro = strings.TrimSpace(in.Intro)
	in.PriceNote = strings.TrimSpace(in.PriceNote)
	in.Website = strings.TrimSpace(in.Website)
	in.Category = strings.TrimSpace(in.Category)
	n := utf8.RuneCountInString
	switch {
	case n(in.Tagline) > ypTaglineMax:
		return ErrValidation(fmt.Sprintf("the line is %d characters at most", ypTaglineMax))
	case n(in.Intro) > ypIntroMax:
		return ErrValidation(fmt.Sprintf("the intro is %d characters at most", ypIntroMax))
	case n(in.PriceNote) > ypPriceMax:
		return ErrValidation(fmt.Sprintf("the price note is %d characters at most", ypPriceMax))
	case len(in.Photos) > ypPhotosMax:
		return ErrValidation(fmt.Sprintf("%d pictures at most", ypPhotosMax))
	case len(in.Extra) > ypExtraMax:
		return ErrValidation(fmt.Sprintf("%d more categories at most", ypExtraMax))
	}
	for _, m := range in.Photos {
		if m.T != "image" {
			return ErrValidation("an entry holds pictures")
		}
	}
	if err := ypWebsiteOK(in.Website); err != nil {
		return err
	}
	m, err := ypCleanMessengers(in.Messengers)
	if err != nil {
		return err
	}
	in.Messengers = m
	if in.Langs, err = ypCleanLangs(in.Langs); err != nil {
		return err
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return nil
}

// the checks of what a store says (ypChecks): its name is the shop's own
// when it is the brand's entry; was: the name it has, "" for a new one
func (a *App) storeYpChecks(ctx context.Context, q Querier, yr YpRules, name, was string, in *StoreYpIn) (*YpCategory, []int64, *TextCheck, string, error) {
	yin := &YpIn{Kind: "business", Own: true, Category: in.Category, Extra: in.Extra, Name: name, Tagline: in.Tagline,
		Intro: in.Intro, PriceNote: in.PriceNote, Website: in.Website, was: was}
	cat, extra, err := ypCats(ctx, q, yin)
	if err != nil {
		return nil, nil, nil, "", err
	}
	chk, held, err := a.ypChecks(ctx, yr, yin, cat)
	return cat, extra, chk, held, err
}

// storeYp is one of the store's entries, locked for a change.
func storeYp(ctx context.Context, tx pgx.Tx, branchID int64, code string) (*ypRow, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	e, err := loadYp(ctx, tx, `e.code = $1`, code, true)
	if err != nil {
		return nil, err
	}
	if e.BranchID != branchID || e.Status == "deleted" {
		return nil, errYpNotFound
	}
	return e, nil
}

// ypStoreOpen: the store may list (not 筹备中, the directory open in its country).
func ypStoreOpen(ctx context.Context, q Querier, branchID int64) error {
	var live bool
	var cc string
	if err := q.QueryRow(ctx, `SELECT upper(b.country_code), `+ypStoreLiveSQL+` FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.id=$1`, branchID).Scan(&cc, &live); err != nil {
		return err
	}
	if !live {
		return Err(http.StatusConflict, "YP_STORE_NOT_OPEN", "the store is in the directory once it opened")
	}
	mode, err := ypMode(ctx, q, cc)
	if err != nil {
		return err
	}
	if mode != "open" {
		return errYpOff
	}
	return nil
}

// SetStoreYp changes what a store says of one of its entries: looked at
// first as an entry is (a held category, the words); never moves it up
// (HY38).
func (a *App) SetStoreYp(ctx context.Context, branchID, userID int64, code string, in StoreYpIn) error {
	if err := in.clean(); err != nil {
		return err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		if e.PostStatus == "removed" {
			return errYpNotFound
		}
		name := e.Name
		if !e.Auto && in.Name != "" {
			if n := utf8.RuneCountInString(in.Name); n < ypNameMin || n > ypNameMax {
				return ErrValidation(fmt.Sprintf("a name is %d–%d characters", ypNameMin, ypNameMax))
			}
			name = in.Name
		}
		checkName := name
		if e.Auto {
			// the shop's own name is not the store's words
			checkName = ""
		}
		cat, extra, chk, held, err := a.storeYpChecks(ctx, tx, yr, checkName, e.Name, &in)
		if err != nil {
			return err
		}
		if cat.ID != e.CategoryID {
			// the brand's own too, one at a time with those being listed: an
			// extra one of that category was never saved again (review bea0966
			// B52b-10)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ypstore:' || $1::bigint::text))`, e.BrandID); err != nil {
				return err
			}
			if err := storeYpCatFree(ctx, tx, e.BrandID, e.ID, cat.ID); err != nil {
				return err
			}
		}
		// the pictures it has stay: some came with an entry it claimed (B52b-3)
		media, err := a.readPostMediaOr(ctx, tx, branchID, in.Photos, e.Photos)
		if err != nil {
			return err
		}
		photos, _ := json.Marshal(media)
		msgs, err := ypMessengersOf(in.Messengers, e.Country)
		if err != nil {
			return err
		}
		msgJSON, _ := json.Marshal(msgs)
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET name=$2, category_id=$3, extra_cats=$4, tagline=$5, intro=$6, price_note=$7,
				langs=$8, photos=$9, messengers=$10, website=$11, updated_at=now() WHERE id=$1`,
			e.ID, name, cat.ID, extra, in.Tagline, in.Intro, in.PriceNote, in.Langs, photos, msgJSON, in.Website); err != nil {
			return err
		}
		if e.PostID == 0 {
			return nil
		}
		body := ypPostBody(name, in.Tagline, in.PriceNote, in.Intro)
		media2, _ := json.Marshal(media)
		if held != "" {
			// looked at first, as an entry is: it is out again once kept
			if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, lang=$3, media=$4, tr='{}', edited_at=now(), status='pending', held=true WHERE id=$1`,
				e.PostID, body, in.Lang, media2); err != nil {
				return err
			}
			if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: e.PostID, BranchID: branchID, Source: "prereview", Priority: 2,
				Words: ypHeldWords(chk)}); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, lang=$3, media=$4, tr='{}', edited_at=now() WHERE id=$1`,
			e.PostID, body, in.Lang, media2); err != nil {
			return err
		}
		if err := a.afterStorePost(ctx, tx, rules, e.PostID, branchID, chk); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.edit", map[string]any{"code": e.Code, "held": held})
	})
}

func ypHeldWords(chk *TextCheck) []string {
	if chk == nil {
		return nil
	}
	return chk.Hits
}

// storeYpCatFree: a brand's extra entries are each of another category
// than its own and one another (HY25).
func storeYpCatFree(ctx context.Context, q Querier, brandID, except, catID int64) error {
	var taken bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries WHERE brand_id=$1 AND id <> $2 AND category_id=$3 AND status <> 'deleted')`,
		brandID, except, catID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return Err(http.StatusConflict, "YP_STORE_SAME_CATEGORY", "the brand has an entry of this category: choose another")
	}
	return nil
}

// CreateStoreYp lists another entry of the same shop for one of its brands
// (宴会外烩, 批发, HY25): its own name, category and words; the address,
// hours and number the shop's.
func (a *App) CreateStoreYp(ctx context.Context, branchID, userID int64, in StoreYpIn, idemKey string) (*SavedYp, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if n := utf8.RuneCountInString(in.Name); n < ypNameMin || n > ypNameMax {
		return nil, ErrValidation(fmt.Sprintf("a name is %d–%d characters", ypNameMin, ypNameMax))
	}
	if _, err := a.ypStoreSync(ctx, branchID); err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SavedYp{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("yps:%d", branchID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		if err := ypStoreOpen(ctx, tx, branchID); err != nil {
			return err
		}
		br, err := loadBrand(ctx, tx, branchID, in.BrandID)
		if err == ErrNotFound || err == nil && br.Status != "active" {
			return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ypstore:' || $1::bigint::text))`, br.ID); err != nil {
			return err
		}
		var extras int
		var own *int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT auto), max(id) FILTER (WHERE auto) FROM yp_entries
			WHERE brand_id=$1 AND status <> 'deleted'`, br.ID).Scan(&extras, &own); err != nil {
			return err
		}
		if own == nil {
			return Err(http.StatusConflict, "YP_STORE_NOT_OPEN", "the store is in the directory once it opened")
		}
		if extras >= ypStoreExtras {
			return ErrD(http.StatusConflict, "YP_STORE_EXTRAS", fmt.Sprintf("%d more entries a brand", ypStoreExtras), map[string]any{"max": ypStoreExtras})
		}
		var today int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM yp_entries WHERE branch_id=$1 AND NOT auto AND created_at > now() - interval '1 day'`,
			branchID).Scan(&today); err != nil {
			return err
		}
		if today >= yr.NewDay {
			return errDailyLimit("yp", yr.NewDay)
		}
		cat, extra, chk, held, err := a.storeYpChecks(ctx, tx, yr, in.Name, "", &in)
		if err != nil {
			return err
		}
		if err := storeYpCatFree(ctx, tx, br.ID, 0, cat.ID); err != nil {
			return err
		}
		media, err := a.readPostMedia(ctx, tx, branchID, in.Photos)
		if err != nil {
			return err
		}
		var cc string
		if err := tx.QueryRow(ctx, `SELECT upper(country_code) FROM branches WHERE id=$1`, branchID).Scan(&cc); err != nil {
			return err
		}
		msgs, err := ypMessengersOf(in.Messengers, cc)
		if err != nil {
			return err
		}
		code, err := newYpCode(ctx, tx)
		if err != nil {
			return err
		}
		photos, _ := json.Marshal(media)
		msgJSON, _ := json.Marshal(msgs)
		// the shop's place and city as its own entry has them
		var at LatLng
		var plazaID int64
		var area string
		if err := tx.QueryRow(ctx, `INSERT INTO yp_entries (code, kind, branch_id, brand_id, auto, category_id, extra_cats, tagline, intro, photos,
				messengers, website, langs, price_note, place_mode, plaza_id, `+ypStoreCols+`)
			SELECT $1, 'business', b.id, br.id, false, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'shop',
				(SELECT plaza_id FROM yp_entries WHERE id = $12), `+ypStoreColsSQL+ypStoreFrom+` WHERE br.id = $2
			RETURNING id, lat, lng, coalesce(plaza_id, 0), area`,
			code, br.ID, cat.ID, extra, in.Tagline, in.Intro, photos, msgJSON, in.Website, in.Langs, in.PriceNote, *own).
			Scan(&out.ID, &at[0], &at[1], &plazaID, &area); err != nil {
			return err
		}
		// its area too, where the shop says none
		if err := tx.QueryRow(ctx, `UPDATE yp_entries SET name=$2, area = CASE WHEN area = '' THEN (SELECT o.area FROM yp_entries o WHERE o.id=$3) ELSE area END
			WHERE id=$1 RETURNING area`, out.ID, in.Name, *own).Scan(&area); err != nil {
			return err
		}
		out.Code = code
		status := "published"
		switch {
		case held != "":
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		media2, _ := json.Marshal(media)
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, by_user_id, body, lang, media, status, held, plaza_id, plaza,
				topic, cards, lat, lng, area, yp_id)
			VALUES ('brand',$1,$2,nullif($3,0),$4,$5,$6,$7,$8,nullif($9,0),'','yp',$10,$11,$12,left($13, 80),$14) RETURNING id`,
			branchID, br.ID, userID, ypPostBody(in.Name, in.Tagline, in.PriceNote, in.Intro), in.Lang, media2, status, held != "", plazaID,
			cardsBody([]CardRef{{K: "yp", ID: out.ID, N: code}}), at[0], at[1], area, out.ID).Scan(&out.PostID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET post_id=$2 WHERE id=$1`, out.ID, out.PostID); err != nil {
			return err
		}
		if held != "" {
			if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: out.PostID, BranchID: branchID, Source: "prereview", Priority: 2,
				Words: ypHeldWords(chk)}); err != nil {
				return err
			}
		}
		if err := a.afterStorePost(ctx, tx, rules, out.PostID, branchID, chk); err != nil {
			return err
		}
		// to the feed too, when the store's post of the day is not out yet (HY26)
		if in.ToFeed {
			if out.Feed, err = a.ypStoreFeed(ctx, tx, rules, out.PostID, branchID); err != nil {
				return err
			}
		}
		out.Status = "live"
		if status == "pending" {
			out.Status = "review"
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.create", map[string]any{"code": code, "brand": br.ID, "feed": out.Feed}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// StoreYpBadge is the number on the menu: the store's entries people said
// are wrong, not yet answered (HY49), as its page shows them (ypFlagsOf):
// one said to have closed by fewer than hang the yellow bar has nothing to
// answer there, and the number never went (review bea0966 B52b-8).
func (a *App) StoreYpBadge(ctx context.Context, branchID int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM yp_entries e WHERE e.branch_id = $1 AND e.status <> 'deleted'
		AND (e.flag_until > now() AND e.flag_reason <> '' OR e.fold_why = 'flags'
			OR EXISTS (SELECT 1 FROM yp_flags f WHERE f.entry_id = e.id AND f.status = 'open' AND NOT (f.reason = ANY($2))))`,
		branchID, ypBarReasons).Scan(&n)
	return n, err
}

// ConfirmStoreYp is the store saying its entry is still there (HY49): the
// yellow bar comes down; it never folds for half a year (HY37).
func (a *App) ConfirmStoreYp(ctx context.Context, branchID, userID int64, code string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		if err := ypConfirm(ctx, tx, e); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.confirm", map[string]any{"code": e.Code})
	})
}

// SettleStoreYpFlag sets aside what someone said is wrong with a store's
// entry: its address and hours are its shop's, changed in its settings.
func (a *App) SettleStoreYpFlag(ctx context.Context, branchID int64, code string, flagID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		return ypSettleFlag(ctx, tx, e, flagID, false)
	})
}

// PauseStoreYp switches one of the store's entries off (关掉: folded away,
// its recommendations and talk kept) or on again (HY45).
func (a *App) PauseStoreYp(ctx context.Context, branchID, userID int64, code string, off bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		switch {
		case off && e.Status == "live":
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET status='paused', updated_at=now() WHERE id=$1`, e.ID); err != nil {
				return err
			}
		case !off && e.Status == "paused":
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET status='live', updated_at=now() WHERE id=$1`, e.ID); err != nil {
				return err
			}
		default:
			return nil
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.pause", map[string]any{"code": e.Code, "off": off})
	})
}

// DeleteStoreYp deletes an extra entry; the brand's own is only switched off.
func (a *App) DeleteStoreYp(ctx context.Context, branchID, userID int64, code string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		if e.Auto {
			return Err(http.StatusConflict, "YP_STORE_OWN", "the brand's own entry is switched off, not deleted")
		}
		if err := a.ypGone(ctx, tx, e, "店铺已删除"); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.delete", map[string]any{"code": e.Code})
	})
}

// ---- a store claims one someone else listed (HY41) ----

// StoreYpClaimable is an entry the store may claim as one of its brands':
// someone else listed it of the shop (the same number, or near with a
// name alike), or one of its own people listed it as a customer.
type StoreYpClaimable struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	Recs    int    `json:"recs"`
	// Why: phone (the shop's number), near (near, a name alike), staff
	// (one of the store's people listed it)
	Why string `json:"why"`
}

// ypClaimableSQL are the entries ($1 the brand) a store may claim: not a
// store's, a person's or the platform's, out or folded but not deleted,
// listed by someone else (unclaimed) or by one of the merchant's own
// people as a customer; of the shop: its number, or within 100 m with a
// name alike, or by its own people.
const ypClaimableSQL = `e.branch_id IS NULL AND e.by_admin IS NULL AND e.kind <> 'person' AND e.status <> 'deleted'
	AND coalesce(p.status, 'deleted') NOT IN ('removed', 'deleted') AND e.country_code = upper(b.country_code)
	AND (e.customer_id IS NULL OR EXISTS (SELECT 1 FROM customers c JOIN users u ON u.phone = c.phone AND u.phone <> '' AND u.deleted_at IS NULL
		JOIN user_branch_roles ur ON ur.user_id = u.id JOIN branches ub ON ub.id = ur.branch_id
		WHERE c.id = e.customer_id AND ub.merchant_id = b.merchant_id))`

func ypClaimWhySQL() string {
	return `CASE WHEN b.phone <> '' AND b.phone = ANY (e.phone_keys) THEN 'phone'
		WHEN e.place_mode = 'shop' AND abs(e.lat - b.lat) < 0.0009 AND abs(e.lng - b.lng) < 0.0009 / ` + ypCosSQL("b.lat") + `
			AND similarity(lower(e.name), lower(` + ypStoreNameOnlySQL + `)) >= 0.45 THEN 'near'
		WHEN e.customer_id IS NOT NULL THEN 'staff' END`
}

// ypStoreNameOnlySQL is the brand's (br) name of the store (b), as its entry's.
const ypStoreNameOnlySQL = `CASE WHEN br.chain_brand_id IS NOT NULL THEN br.name || ' ' || b.name WHEN br.is_main THEN b.name ELSE br.name END`

func ypCosSQL(lat string) string {
	return `greatest(0.1, cos(radians(` + lat + `)))`
}

// StoreYpClaimables lists what the brand may claim.
func (a *App) StoreYpClaimables(ctx context.Context, branchID, brandID int64) ([]StoreYpClaimable, error) {
	if _, err := loadBrand(ctx, a.DB, branchID, brandID); err == ErrNotFound {
		return nil, Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
	} else if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT e.code, e.name, CASE WHEN e.place_mode = 'shop' THEN e.address ELSE '' END, coalesce(p.likes, 0), x.why
		FROM brands br JOIN branches b ON b.id = br.branch_id
		JOIN yp_entries e ON true LEFT JOIN posts p ON p.id = e.post_id
		CROSS JOIN LATERAL (SELECT `+ypClaimWhySQL()+` why) x
		WHERE br.id = $1 AND b.id = $2 AND b.lat IS NOT NULL AND `+ypClaimableSQL+` AND x.why IS NOT NULL
		ORDER BY x.why = 'phone' DESC, coalesce(p.likes, 0) DESC, e.id LIMIT 20`, brandID, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoreYpClaimable, error) {
		var c StoreYpClaimable
		return c, r.Scan(&c.Code, &c.Name, &c.Address, &c.Recs, &c.Why)
	})
	if list == nil {
		list = []StoreYpClaimable{}
	}
	return list, err
}

// ClaimYpForStore makes an entry someone else listed of the shop one with
// the brand's own (HY41): its recommendations and talk join the brand's
// entry's, what the brand's says is kept (the shop's) and what it has not
// said is taken from the other; the other's link leads to the brand's. The
// one who listed it is thanked, those waiting on the platform for it told.
func (a *App) ClaimYpForStore(ctx context.Context, branchID, userID, brandID int64, code string) (*SavedYp, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	if _, err := a.ypStoreSync(ctx, branchID); err != nil {
		return nil, err
	}
	out := &SavedYp{}
	var thank int64
	var asked []int64
	var from *ypRow
	var brandName string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := ypStoreOpen(ctx, tx, branchID); err != nil {
			return err
		}
		claimable := func() error {
			var why *string
			err := tx.QueryRow(ctx, `SELECT x.why FROM brands br JOIN branches b ON b.id = br.branch_id
				JOIN yp_entries e ON e.code = $3 LEFT JOIN posts p ON p.id = e.post_id
				CROSS JOIN LATERAL (SELECT `+ypClaimWhySQL()+` why) x
				WHERE br.id = $1 AND b.id = $2 AND br.status = 'active' AND b.lat IS NOT NULL AND `+ypClaimableSQL, brandID, branchID, code).Scan(&why)
			if isNoRows(err) || err == nil && why == nil {
				return Err(http.StatusForbidden, "YP_CLAIM_NOT_SHOP", "this entry does not look like the shop's: claim it as its owner on its page")
			}
			return err
		}
		if err := claimable(); err != nil {
			return err
		}
		own, err := loadYp(ctx, tx, `e.brand_id = $1 AND e.auto AND e.status <> 'deleted'`, brandID, true)
		if err == errYpNotFound {
			return Err(http.StatusConflict, "YP_STORE_NOT_OPEN", "the store is in the directory once it opened")
		}
		if err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.code = $1`, code, true)
		if err != nil {
			return err
		}
		// asked again once it is locked: its owner claimed it meanwhile, or
		// another store did (review bea0966 B52b-7)
		if err := claimable(); err != nil {
			return err
		}
		if asked, err = a.ypMerge(ctx, tx, e, own); err != nil {
			return err
		}
		thank, from, brandName = e.AddedBy, e, own.Name
		out.ID, out.Code, out.PostID, out.Status = own.ID, own.Code, own.PostID, own.state()
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.claim", map[string]any{"code": e.Code, "into": own.Code})
	})
	if err != nil {
		return nil, err
	}
	if thank != 0 {
		_ = tell(ctx, a.DB, thank, Message{Kind: "community", Title: fmt.Sprintf("你推荐的 %s 被老板认领了，谢谢你", from.Name),
			TitleEn: fmt.Sprintf("The owner claimed %s, which you recommended. Thank you", from.Name), Body: brandName, BodyEn: brandName,
			Link: "/directory/" + out.Code, Key: "yp.claimed", Args: map[string]string{"name": from.Name}})
	}
	for _, c := range asked {
		_ = tell(ctx, a.DB, c, Message{Kind: "community", Title: fmt.Sprintf("%s 已经由平台上的店铺认领了；如果是你的店，请联系平台客服", from.Name),
			TitleEn: fmt.Sprintf("%s was claimed by the store on the platform; if it is yours, ask the platform's support", from.Name),
			Link:    "/directory/" + out.Code, Key: "yp.claim_store", Args: map[string]string{"name": from.Name}})
	}
	return out, nil
}

// ypMerge makes from (someone else's, locked) one with into (the brand's
// own, locked): the recommendations (one each) and the comments move to
// into's post, what into has not said it takes from from, and from is
// deleted, pointing to into; what waited on the platform about it is over.
// Says who was waiting to claim it.
func (a *App) ypMerge(ctx context.Context, tx pgx.Tx, from, into *ypRow) ([]int64, error) {
	list := func(sql string, args ...any) ([]string, error) {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if from.PostID != 0 && into.PostID != 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO post_likes (post_id, customer_id, created_at)
			SELECT $2, customer_id, created_at FROM post_likes WHERE post_id=$1 ON CONFLICT DO NOTHING`, from.PostID, into.PostID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_likes WHERE post_id=$1`, from.PostID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE post_comments SET post_id=$2 WHERE post_id=$1`, from.PostID, into.PostID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET likes = (SELECT count(*) FROM post_likes WHERE post_id=$1) WHERE id=$1`, into.PostID); err != nil {
			return nil, err
		}
		if err := recountComments(ctx, tx, into.PostID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET likes=0, comments=0 WHERE id=$1`, from.PostID); err != nil {
			return nil, err
		}
		if err := ypRecount(ctx, tx, from.PostID, into.PostID); err != nil {
			return nil, err
		}
	}
	// a number said to be someone's own does not come along in its accounts
	private, err := list(`UPDATE yp_number_complaints SET status='upheld', why='这一条并进了店铺的黄页，号码不再显示', decided_at=now()
		WHERE entry_id=$1 AND status='open' RETURNING phone`, from.ID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `UPDATE yp_claims SET status='gone', decided_at=now() WHERE entry_id=$1 AND status='pending' RETURNING customer_id`, from.ID)
	if err != nil {
		return nil, err
	}
	asked, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	// what the shop does not say, from the other
	photos := into.Photos
	for _, m := range from.Photos {
		if len(photos) >= ypPhotosMax {
			break
		}
		if !slices.ContainsFunc(photos, func(x PostMedia) bool { return x.URL == m.URL }) {
			photos = append(photos, m)
		}
	}
	pj, _ := json.Marshal(photos)
	langs := into.Langs
	if len(langs) == 0 {
		langs = from.Langs
	}
	if langs == nil {
		langs = []string{}
	}
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	msgs := into.Messengers
	if len(msgs) == 0 {
		msgs = maps.Clone(from.Messengers)
		maps.DeleteFunc(msgs, func(_, v string) bool { return slices.Contains(private, v) })
	}
	mj, _ := json.Marshal(msgs)
	tagline, intro, price := pick(into.Tagline, from.Tagline), pick(into.Intro, from.Intro), pick(into.PriceNote, from.PriceNote)
	if _, err := tx.Exec(ctx, `UPDATE yp_entries SET tagline=$2, intro=$3, price_note=$4, langs=$5, photos=$6, messengers=$7, website=$8,
			claimed_at=coalesce(claimed_at, now()), updated_at=now() WHERE id=$1`,
		into.ID, tagline, intro, price, langs, pj, mj, pick(into.Website, from.Website)); err != nil {
		return nil, err
	}
	// its post says and shows what it says now (a picture no post has is
	// dropped in the end)
	if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, media=$3, tr='{}', edited_at=now() WHERE id=$1`,
		into.PostID, ypPostBody(into.Name, tagline, price, intro), pj); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE yp_entries SET merged_into=$2 WHERE id=$1`, from.ID, into.ID); err != nil {
		return nil, err
	}
	return asked, a.ypGone(ctx, tx, from, "已经并进店铺的黄页")
}

// ---- what people did there (HY47) ----

// YpHitIn is a mark from an entry's page: the way asked (nav), the store
// asked (ask); a device stands in for someone not signed in.
type YpHitIn struct {
	K      string `json:"k"`
	Device string `json:"device"`
}

// YpHit counts it once a person a day; one of the keeper's own, an unknown
// kind or one with nobody to count go without a word.
func (a *App) YpHit(ctx context.Context, customerID int64, code string, in YpHitIn) error {
	if !ypCodeOK(code) || (in.K != "nav" && in.K != "ask") {
		return nil
	}
	who := ""
	switch {
	case customerID > 0:
		who = fmt.Sprintf("c:%d", customerID)
	case deviceRe.MatchString(in.Device):
		who = "d:" + in.Device
	default:
		return nil
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO yp_hits (entry_id, kind, who)
		SELECT id, $2, $3 FROM yp_entries WHERE code=$1 AND status = 'live' AND ($4::bigint = 0 OR customer_id IS DISTINCT FROM $4::bigint)
		ON CONFLICT DO NOTHING`, code, in.K, who, customerID)
	return err
}

// ypForget drops what is kept of who did what past its days (§15): the
// numbers shown after 30 days, the marks after 31, a number's check after
// a day.
func (a *App) ypForget(ctx context.Context) (int, error) {
	n := 0
	for _, sql := range []string{
		`DELETE FROM yp_reveals WHERE at < now() - interval '30 days'`,
		`DELETE FROM yp_hits WHERE day < current_date - 31`,
		`DELETE FROM yp_phone_checks WHERE checked_at < now() - interval '2 days'`,
		`DELETE FROM yp_tries WHERE at < now() - interval '2 days'`,
	} {
		tag, err := a.DB.Exec(ctx, sql)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// SweepYp is the worker's yp_sweep: the stores' entries kept from their
// shops, keepers asked whether theirs are still there and those not
// answered folded (HY33, HY35, HY36), what is past its days forgotten.
func (a *App) SweepYp(ctx context.Context) (int, error) {
	// each on its own: a store that could not be copied stopped the rest
	// (review bea0966 B52b-2)
	n, err := a.ypStoreSync(ctx, 0)
	k, kerr := a.ypUpkeep(ctx)
	m, merr := a.ypForget(ctx)
	_, rerr := a.ypRecsDue(ctx)
	return n + k + m, errors.Join(err, kerr, merr, rerr)
}

// ---- the platform's map of shops to categories (HY45, HY59) ----

// YpStoreMapRow is one source of the map: a business type ('type:hair'),
// a mall category ('cat:drinks') or 'default', and the directory's
// category a shop of it goes in. Name: the mall category's, for a cat: row.
type YpStoreMapRow struct {
	Source   string `json:"source"`
	Category string `json:"category"`
	Name     string `json:"name,omitempty"`
}

// YpStoreMap is the map, with every mall category and business type a
// shop may have (those not mapped with no category: they go by the next).
func (a *App) YpStoreMap(ctx context.Context) ([]YpStoreMapRow, error) {
	rows, err := a.DB.Query(ctx, `WITH src AS (
			SELECT 'type:' || t source, '' name, 0 ord FROM unnest($1::text[]) t
			UNION ALL SELECT 'cat:' || code, name, 1 FROM store_categories WHERE code ~ '^[a-z0-9_-]{1,30}$'
			UNION ALL SELECT 'default', '', 2)
		SELECT s.source, coalesce(c.slug, ''), s.name FROM src s
			LEFT JOIN yp_store_map m ON m.source = s.source LEFT JOIN yp_categories c ON c.id = m.category_id
		ORDER BY s.ord, s.source`, ypStoreTypes())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (YpStoreMapRow, error) {
		var m YpStoreMapRow
		return m, r.Scan(&m.Source, &m.Category, &m.Name)
	})
}

// ypStoreTypes are the business types a shop may say it is (signup's).
func ypStoreTypes() []string {
	out := []string{}
	for bt := range businessTypes {
		if bt != "other" {
			out = append(out, bt)
		}
	}
	slices.Sort(out)
	return out
}

// SetYpStoreMap puts a source in a category, or takes it out of the map
// (category ""; 'default' always has one). The stores' entries already
// made keep theirs: the map is for those made after (a store moves its
// own in its back office).
func (a *App) SetYpStoreMap(ctx context.Context, actor AdminActor, source, category string) error {
	if !ypStoreSourceRe.MatchString(source) {
		return ErrValidation("no such source")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if category == "" {
			if source == "default" {
				return ErrValidation("the default needs a category")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM yp_store_map WHERE source=$1`, source); err != nil {
				return err
			}
		} else {
			var id int64
			err := tx.QueryRow(ctx, `SELECT id FROM yp_categories WHERE slug=$1 AND parent_id IS NOT NULL AND 'business' = ANY (kinds)
				AND mode IN ('open', 'held')`, category).Scan(&id)
			if isNoRows(err) {
				return errYpCategory
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO yp_store_map (source, category_id) VALUES ($1, $2)
				ON CONFLICT (source) DO UPDATE SET category_id = EXCLUDED.category_id, updated_at = now()`, source, id); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "yp.store_map", "yp_store_map", 0, map[string]string{"source": source, "category": category})
	})
}

var ypStoreSourceRe = regexp.MustCompile(`^((type|cat):[a-z0-9_-]{1,30}|default)$`)
