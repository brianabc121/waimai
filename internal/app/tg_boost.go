package app

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 推一推 (docs/LISTING_ADS_DESIGN.md §6, §7.2, §9.2; TG74–TG77, TG80,
// TG81, TG89, TG95, TG98): a person promotes a listing of their own (a
// home, an entry of the directory, a thing for sale) for a few days, paid
// out of their 推广金 (tgc_wallet.go) by the click. They say the most a
// day and how many days; the bid is the one suggested when it began, or
// theirs. It bids in the same auction as the stores' plans (tg_listing.go),
// one listing a promoter; a click is taken out of the day's most, the
// whole's (a day's × the days) and what the 推广金 may spend there and
// then (tg_boost_ads.go), booked on the hour's tgc_charge (W81, W82).

const (
	// tgBoostMost: a person's 推一推 on at once (stops an agent passing as
	// a person, §7.2)
	tgBoostMost = 5
	// tgBoostJoined: an account this old at least promotes (TG75)
	tgBoostJoined = 7 * 24 * time.Hour
	// tgBoostClean: no decision of the platform held against it this long
	tgBoostClean = 30 * 24 * time.Hour
)

// tgBoostDays are how long a 推一推 runs (TG80).
var tgBoostDays = []int{1, 3, 7, 14}

// tgcChannelOf is the channel of a kind of listing a person promotes.
var tgcChannelOf = map[string]string{"house": tgChHomes, "yp": tgChYp, "market": tgChMarket, "job": tgChJobs}

// TgBoost is a 推一推 as its person (and the platform) reads it: what it
// promotes, its most a day and days, its bid, and what it did.
type TgBoost struct {
	ID         int64      `json:"id"`
	CustomerID int64      `json:"customer_id,omitempty"`
	Channel    string     `json:"channel"`
	TargetKind string     `json:"target_kind"`
	TargetID   int64      `json:"target_id"`
	Ref        string     `json:"ref"`
	Title      string     `json:"title"`
	Kind       string     `json:"kind"`
	Country    string     `json:"country"`
	Currency   string     `json:"currency"`
	Daily      int64      `json:"daily"`
	Days       int        `json:"days"`
	Bid        int64      `json:"bid"`
	Suggested  int64      `json:"suggested"`
	StartsAt   time.Time  `json:"starts_at"`
	EndsAt     time.Time  `json:"ends_at"`
	Status     string     `json:"status"` // on, stopped, ended
	StoppedAt  *time.Time `json:"stopped_at,omitempty"`
	StoppedBy  string     `json:"stopped_by,omitempty"`
	StopNote   string     `json:"stop_note,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	// what it took today (its day) and in all, its clicks paid for, how
	// many times its ad was seen
	Today  int64 `json:"today"`
	Spent  int64 `json:"spent"`
	Clicks int   `json:"clicks"`
	Shows  int   `json:"shows"`
	// Asks: the asks its clicks brought (TG99, tgAsks); PerAsk: Spent ÷
	// Asks, half up (每个咨询花了多少), none without one
	Asks   int    `json:"asks"`
	PerAsk *int64 `json:"per_ask"`
	// the platform's
	Name  string `json:"name,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// Total is the most it takes in all (TG89): a day's × the days.
func (b *TgBoost) Total() int64 { return b.Daily * int64(b.Days) }

const tgBoostCols = `b.id, b.customer_id, b.channel, b.target_kind, b.target_id, b.kind, b.country_code, b.currency, b.daily, b.days, b.bid,
	b.suggested, b.starts_at, b.ends_at, CASE WHEN b.status = 'on' AND b.ends_at <= now() THEN 'ended' ELSE b.status END, b.stopped_at,
	b.stopped_by, b.stop_note, b.created_at,
	COALESCE((SELECT d.spent FROM tgc_day_spend d WHERE d.boost_id = b.id AND d.day = (now() AT TIME ZONE b.tz)::date), 0),
	COALESCE((SELECT sum(d.spent) FROM tgc_day_spend d WHERE d.boost_id = b.id), 0)::bigint,
	COALESCE((SELECT sum(d.clicks) FROM tgc_day_spend d WHERE d.boost_id = b.id), 0)::int,
	COALESCE((SELECT sum(s.shows) FROM tgc_shows s WHERE s.boost_id = b.id), 0)::int,
	COALESCE(h.code, y.code, b.target_id::text), COALESCE(h.title, y.name, m.title, j.title, ''), c.nickname, c.phone`

const tgBoostFrom = ` FROM tg_boosts b JOIN customers c ON c.id = b.customer_id
	LEFT JOIN house_listings h ON b.target_kind = 'house' AND h.id = b.target_id
	LEFT JOIN yp_entries y ON b.target_kind = 'yp' AND y.id = b.target_id
	LEFT JOIN market_listings m ON b.target_kind = 'market' AND m.id = b.target_id
	LEFT JOIN hire_posts j ON b.target_kind = 'job' AND j.id = b.target_id`

func scanTgBoost(r pgx.Row, platform bool) (*TgBoost, error) {
	b := &TgBoost{}
	err := r.Scan(&b.ID, &b.CustomerID, &b.Channel, &b.TargetKind, &b.TargetID, &b.Kind, &b.Country, &b.Currency, &b.Daily, &b.Days, &b.Bid,
		&b.Suggested, &b.StartsAt, &b.EndsAt, &b.Status, &b.StoppedAt, &b.StoppedBy, &b.StopNote, &b.CreatedAt, &b.Today, &b.Spent, &b.Clicks,
		&b.Shows, &b.Ref, &b.Title, &b.Name, &b.Phone)
	if err != nil {
		return nil, err
	}
	if !platform {
		b.CustomerID, b.Name, b.Phone = 0, "", ""
		if b.StoppedBy == "platform" {
			b.StopNote = cmp.Or(b.StopNote, "平台暂停")
		}
	} else {
		b.Phone = maskPhone(b.Phone)
	}
	return b, nil
}

// TgBoostList is a page of 推一推.
type TgBoostList struct {
	Boosts []*TgBoost `json:"boosts"`
	More   bool       `json:"more"`
}

const tgBoostPage = 50

func (a *App) listTgBoosts(ctx context.Context, platform bool, where string, args ...any) (*TgBoostList, error) {
	out := &TgBoostList{Boosts: []*TgBoost{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgBoostCols+tgBoostFrom+` WHERE `+where+` ORDER BY b.id DESC LIMIT `+strconv.Itoa(tgBoostPage+1), args,
		func(r pgx.Rows) error {
			b, err := scanTgBoost(r, platform)
			if err != nil {
				return err
			}
			out.Boosts = append(out.Boosts, b)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(out.Boosts) > tgBoostPage {
		out.Boosts, out.More = out.Boosts[:tgBoostPage], true
	}
	return out, a.tgBoostAsks(ctx, out.Boosts)
}

// tgBoostAsks counts the asks each 推一推's clicks brought (TG99): of the
// people signed in who clicked, within 24 hours, once a person.
func (a *App) tgBoostAsks(ctx context.Context, list []*TgBoost) error {
	if len(list) == 0 {
		return nil
	}
	kinds, ids := make([]string, len(list)), make([]int64, len(list))
	at := map[int64]*TgBoost{}
	for i, b := range list {
		kinds[i], ids[i], at[b.ID] = b.TargetKind, b.TargetID, b
	}
	// every click on the listings, the other 推一推 of them too: a person's
	// asks about a listing count once, given to the last click before
	var clicks []tgAskClick
	var of []int64 // clicks[i]'s 推一推
	err := rowsEach(ctx, a.DB, `SELECT boost_id, viewer, target_kind, target_id, created_at FROM tgc_clicks WHERE viewer IS NOT NULL
			AND (target_kind, target_id) IN (SELECT * FROM unnest($1::text[], $2::bigint[]))`,
		[]any{kinds, ids}, func(r pgx.Rows) error {
			var c tgAskClick
			var boost int64
			if err := r.Scan(&boost, &c.viewer, &c.target, &c.id, &c.at); err != nil {
				return err
			}
			c.row = len(of)
			clicks = append(clicks, c)
			of = append(of, boost)
			return nil
		})
	if err != nil {
		return err
	}
	hits, err := a.tgAsks(ctx, a.DB, clicks)
	if err != nil {
		return err
	}
	for _, h := range hits {
		if b := at[of[h.row]]; b != nil {
			b.Asks++
		}
	}
	for _, b := range list {
		if b.Asks > 0 {
			v := halfUp(b.Spent, int64(b.Asks))
			b.PerAsk = &v
		}
	}
	return nil
}

func (a *App) tgBoost(ctx context.Context, id int64, platform bool) (*TgBoost, error) {
	b, err := scanTgBoost(a.DB.QueryRow(ctx, `SELECT `+tgBoostCols+tgBoostFrom+` WHERE b.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return b, a.tgBoostAsks(ctx, []*TgBoost{b})
}

// ---- what a person may promote (TG74, TG75) ----

// tgcTarget is a listing of a person's as 推一推 reads it: what it is, its
// channel and kind of bid, where it is, how complete, and what keeps it from
// being promoted (Why; none, it may be).
type tgcTarget struct {
	Kind     string      `json:"target_kind"`
	ID       int64       `json:"target_id"`
	Ref      string      `json:"ref"`
	Title    string      `json:"title"`
	Channel  string      `json:"channel"`
	BidKind  string      `json:"kind"`
	Country  string      `json:"country"`
	Currency string      `json:"currency"`
	Complete *TgComplete `json:"complete"`
	Why      []string    `json:"why"`
	plaza    int64
	tz       string
}

// tgcTargetOf finds a listing of the person's by its kind and its link
// (a home's or an entry's code, a thing's number) and says whether it may
// be promoted now (TG75): live and not gone, nothing held against it, its
// category allowed, complete 40 or more; and the person's account (seven
// days old, nothing the platform held against it in 30 days, not barred
// from ads), the channel on in its country.
func tgcTargetOf(ctx context.Context, q Querier, customerID int64, kind, ref string) (*tgcTarget, error) {
	t := &tgcTarget{Kind: kind, Ref: strings.TrimSpace(ref), Channel: tgcChannelOf[kind], Why: []string{}}
	if t.Channel == "" || t.Ref == "" {
		return nil, ErrValidation("say which listing (target_kind house, yp, market or job, and ref)")
	}
	why := func(w string) {
		if !slices.Contains(t.Why, w) {
			t.Why = append(t.Why, w)
		}
	}
	var lat, lng float64
	switch kind {
	case "house":
		var status, phase, hkind string
		var gone, reported bool
		err := q.QueryRow(ctx, `SELECT h.id, h.code, h.title, 'homes_' || h.deal, h.country_code, h.currency, COALESCE(h.plaza_id, 0), h.lat, h.lng,
				h.status, h.phase, h.kind, h.said_gone_at IS NOT NULL,
				EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'house' AND c.target_id = h.id AND c.status = 'open' AND 'report' = ANY(c.sources))
			FROM house_listings h WHERE h.code = $1 AND h.customer_id = $2 AND h.status <> 'deleted'`, t.Ref, customerID).
			Scan(&t.ID, &t.Ref, &t.Title, &t.BidKind, &t.Country, &t.Currency, &t.plaza, &lat, &lng, &status, &phase, &hkind, &gone, &reported)
		if isNoRows(err) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		switch {
		case status != "published":
			why(cmp.Or(map[string]string{"pending": "review"}[status], "not_live"))
		case phase != "open" && phase != "talking":
			why("gone")
		case gone:
			why("said_gone")
		}
		if hkind == "presale" {
			why("presale")
		}
		if reported {
			why("reported")
		}
		scores, err := houseComplete(ctx, q, []int64{t.ID})
		if err != nil {
			return nil, err
		}
		t.Complete = scores[t.ID]
	case "yp":
		rows, err := q.Query(ctx, `SELECT `+ypCols+ypFrom+` WHERE e.code = $1 AND e.customer_id = $2 AND e.status <> 'deleted'`, t.Ref, customerID)
		if err != nil {
			return nil, err
		}
		e, err := pgx.CollectOneRow(rows, scanYp)
		if isNoRows(err) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		t.ID, t.Ref, t.Title, t.BidKind, t.Country, t.plaza, lat, lng = e.ID, e.Code, e.Name, "yp", e.Country, e.PlazaID, e.Lat, e.Lng
		t.Currency = CurrencyOf(e.Country)
		now := time.Now()
		switch {
		case e.state() == "review":
			why("review")
		case e.state() != "live" || e.MergedInto != 0 || e.ByAdmin != 0:
			why("not_live")
		}
		if e.flag(now) != "" {
			why("said_gone")
		}
		if e.HeldAt != nil {
			why("held")
		}
		if !slices.ContainsFunc(e.Phones, func(p ypPhone) bool { return p.OK != nil }) {
			why("phone")
		}
		var rule string
		var passed, reported bool
		err = q.QueryRow(ctx, `SELECT CASE WHEN `+ypCatsRuled(`'no', 'none'`)+` THEN 'no' WHEN `+ypCatsRuled(`'review'`)+` THEN 'review' ELSE 'ok' END,
			`+ypLookedOK+`, `+ypReportedSQL+` FROM yp_entries e WHERE e.id = $1`, e.ID).Scan(&rule, &passed, &reported)
		if err != nil {
			return nil, err
		}
		switch {
		case rule == "no" || rule == "none":
			why("category")
		case rule == "review" && !passed:
			why("license")
		}
		if reported {
			why("reported")
		}
		t.Complete = e.complete()
	case "market":
		id, err := strconv.ParseInt(t.Ref, 10, 64)
		if err != nil || id <= 0 {
			return nil, ErrNotFound
		}
		var status, phase, cat, rule string
		var free, held, ended, reported bool
		err = q.QueryRow(ctx, `SELECT l.id, l.title, l.country_code, l.currency, COALESCE(l.plaza_id, 0), l.lat, l.lng, l.status, l.phase, l.free,
				l.held, l.expires_at <= now(), l.category, COALESCE((SELECT r.rule FROM tg_market_cats r WHERE r.category = l.category), 'ok'),
				EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'listing' AND c.target_id = l.id AND c.status = 'open')
			FROM market_listings l WHERE l.id = $1 AND l.customer_id = $2 AND l.status <> 'deleted'`, id, customerID).
			Scan(&t.ID, &t.Title, &t.Country, &t.Currency, &t.plaza, &lat, &lng, &status, &phase, &free, &held, &ended, &cat, &rule, &reported)
		if isNoRows(err) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		t.BidKind = "market"
		switch {
		case status == "pending":
			why("review")
		case status != "published" || ended:
			why("not_live")
		case phase == "reserved":
			why("reserved")
		case phase != "selling":
			why("gone")
		}
		if free {
			why("free") // given away: someone wants it anyway (TG77)
		}
		if held {
			why("held")
		}
		if rule == "no" {
			why("category")
		}
		if reported {
			why("reported")
		}
		scores, err := marketComplete(ctx, q, []int64{t.ID})
		if err != nil {
			return nil, err
		}
		t.Complete = scores[t.ID]
	case "job":
		// a job the person posted (家政、育儿、家教、司机……, OPEN_HIRING §13);
		// the point it shows (never the real one, §10)
		id, err := strconv.ParseInt(t.Ref, 10, 64)
		if err != nil || id <= 0 {
			return nil, ErrNotFound
		}
		var status, phase string
		var held, ended, reported, off bool
		var plat, plng *float64
		err = q.QueryRow(ctx, `SELECT j.id, j.title, upper(coalesce(nullif(j.country_code, ''), 'PH')), j.currency, j.pub_lat, j.pub_lng,
				j.status, j.phase, j.held, j.expires_at <= now(), COALESCE(pc.hire_off_until > now(), false),
				EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'job' AND c.target_id = j.id AND c.status = 'open'
					AND 'report' = ANY(c.sources))
			FROM hire_posts j JOIN customers pc ON pc.id = j.customer_id
			WHERE j.id = $1 AND j.customer_id = $2 AND j.poster = 'person' AND j.status <> 'deleted'`, id, customerID).
			Scan(&t.ID, &t.Title, &t.Country, &t.Currency, &plat, &plng, &status, &phase, &held, &ended, &off, &reported)
		if isNoRows(err) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		if plat != nil && plng != nil {
			lat, lng = *plat, *plng
		}
		t.BidKind = "jobs"
		switch {
		case status == "pending" || held:
			why("review")
		case status != "published" || ended:
			why("not_live")
		case phase != "open":
			why("filled") // 招满了 or no longer taking people
		}
		if off {
			why("hire_off") // the platform stopped them posting jobs
		}
		if reported {
			why("reported")
		}
		scores, err := jobComplete(ctx, q, []int64{t.ID})
		if err != nil {
			return nil, err
		}
		t.Complete = scores[t.ID]
	}
	if t.Complete == nil {
		t.Complete = &TgComplete{Missing: []TgMiss{}}
	}
	if t.Complete.Score < 40 {
		why("complete")
	}
	t.tz = TimezoneOf(t.Country, lat, lng)
	// the person (TG75): a week old, nothing held against them in 30 days,
	// not barred from ads, still here
	var joined time.Time
	var struck, muted *time.Time
	var blocked, closed bool
	err := q.QueryRow(ctx, `SELECT c.created_at, p.struck_at, p.muted_until, tgc_blocked(c.id), c.closed_at IS NOT NULL
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id = $1`, customerID).
		Scan(&joined, &struck, &muted, &blocked, &closed)
	if err != nil {
		return nil, err
	}
	switch {
	case closed:
		return nil, ErrNotFound
	case time.Since(joined) < tgBoostJoined:
		why("new_account")
	}
	if struck != nil && time.Since(*struck) < tgBoostClean || muted != nil && muted.After(time.Now()) {
		why("struck")
	}
	if blocked {
		why("blocked")
	}
	if on, err := tgChannelOn(ctx, q, t.Country, t.Channel); err != nil {
		return nil, err
	} else if !on {
		why("channel_off")
	}
	return t, nil
}

// marketComplete scores things for sale (TG84, 二手闲置):
//
//	照片 3 张以上 25（1–2 张 10）   写了成色 10          介绍 30 字以上 15
//	写了怎么交易（见面点或送上门）15  写了原价或买了多久 15  卖家收到的好评 3 个以上 20（1–2 个 10）
func marketComplete(ctx context.Context, q Querier, ids []int64) (map[int64]*TgComplete, error) {
	out := map[int64]*TgComplete{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT l.id, jsonb_array_length(l.photos), l.condition, l.body, l.deliver, l.meet_note, l.orig_price IS NOT NULL,
			l.bought_on IS NOT NULL, (SELECT count(*) FROM market_reviews r WHERE r.to_id = l.customer_id AND r.role = 'seller'
				AND r.rating = 'good' AND r.status = 'published')
		FROM market_listings l WHERE l.id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var photos, good int
		var cond, body, meet string
		var deliver, orig, bought bool
		if err := r.Scan(&id, &photos, &cond, &body, &deliver, &meet, &orig, &bought, &good); err != nil {
			return err
		}
		c := &TgComplete{Missing: []TgMiss{}}
		switch {
		case photos >= 3:
			c.add("photos", 25, 25)
		case photos >= 1:
			c.add("photos", 10, 25)
		default:
			c.add("photos", 0, 25)
		}
		c.add("condition", tgIf(cond != "", 10), 10)
		c.add("intro", tgIf(utf8.RuneCountInString(strings.TrimSpace(body)) >= 30, 15), 15)
		c.add("handover", tgIf(deliver || strings.TrimSpace(meet) != "", 15), 15)
		c.add("bought", tgIf(orig || bought, 15), 15)
		switch {
		case good >= 3:
			c.add("reviews", 20, 20)
		case good >= 1:
			c.add("reviews", 10, 20)
		default:
			c.add("reviews", 0, 20)
		}
		out[id] = c
		return nil
	})
	return out, err
}

// tgcSuggestOf is the bid suggested to a person (TG81): the median of the
// prices of the paid clicks at the channel's kind in the last 7 days, the
// stores' and the people's, in the listing's city (the country's when it is
// in none).
func tgcSuggestOf(ctx context.Context, q Querier, kind, currency, country string, plaza, floor int64) (int64, error) {
	var prices []int64
	err := rowsEach(ctx, q, `SELECT c.price FROM tg_clicks c JOIN branches cb ON cb.id = c.branch_id
			LEFT JOIN house_listings h ON c.target_kind = 'house' AND h.id = c.target_id
			LEFT JOIN yp_entries y ON c.target_kind = 'yp' AND y.id = c.target_id
		WHERE c.kind = $1 AND c.currency = $2 AND c.charged AND c.backed_at IS NULL AND c.created_at > now() - interval '7 days'
			AND (($3::bigint = 0 AND cb.country_code = $4) OR COALESCE(h.plaza_id, y.plaza_id) = $3)
		UNION ALL
		SELECT c.price FROM tgc_clicks c
			LEFT JOIN house_listings h ON c.target_kind = 'house' AND h.id = c.target_id
			LEFT JOIN yp_entries y ON c.target_kind = 'yp' AND y.id = c.target_id
			LEFT JOIN market_listings m ON c.target_kind = 'market' AND m.id = c.target_id
			LEFT JOIN hire_posts j ON c.target_kind = 'job' AND j.id = c.target_id
		WHERE c.kind = $1 AND c.currency = $2 AND c.charged AND c.backed_at IS NULL AND c.created_at > now() - interval '7 days'
			AND (($3::bigint = 0 AND COALESCE(h.country_code, y.country_code, m.country_code, upper(nullif(j.country_code, ''))) = $4)
				OR COALESCE(h.plaza_id, y.plaza_id, m.plaza_id) = $3)`,
		[]any{kind, currency, plaza, country}, func(r pgx.Rows) error {
			var p int64
			if err := r.Scan(&p); err != nil {
				return err
			}
			prices = append(prices, p)
			return nil
		})
	return pricing.TgSuggest(prices, floor), err
}

// TgBoostOffer is what the 推一推 page shows before it begins (§9.2): the
// listing and what keeps it (if anything), the floor and the bid
// suggested, the least a day, the days, and what the 推广金 may spend.
type TgBoostOffer struct {
	Target    *tgcTarget `json:"target"`
	Floor     int64      `json:"floor"`
	Suggested int64      `json:"suggested"`
	MinDaily  int64      `json:"min_daily"`
	Days      []int      `json:"days"`
	Available int64      `json:"available"`
	// On: the 推一推 of the listing on now; Count those of the person
	On    *TgBoost `json:"on,omitempty"`
	Count int      `json:"count"`
	Most  int      `json:"most"`
}

// TgBoostOfferOf is the 推一推 page of a listing of the person's.
func (a *App) TgBoostOfferOf(ctx context.Context, customerID int64, kind, ref string) (*TgBoostOffer, error) {
	t, err := tgcTargetOf(ctx, a.DB, customerID, kind, ref)
	if err != nil {
		return nil, err
	}
	out := &TgBoostOffer{Target: t, Days: tgBoostDays, Most: tgBoostMost}
	floor, err := tgFloorNow(ctx, a.DB, t.Country, t.Channel)
	if err != nil {
		return nil, err
	}
	lim, err := tgcLimitsOf(ctx, a.DB, t.Currency)
	if err != nil {
		return nil, err
	}
	if floor == nil || lim == nil || floor.Currency != t.Currency {
		if !slices.Contains(t.Why, "channel_off") {
			t.Why = append(t.Why, "channel_off")
		}
	} else {
		out.Floor, out.MinDaily = floor.Floor, lim.MinDaily
		if out.Suggested, err = tgcSuggestOf(ctx, a.DB, t.BidKind, t.Currency, t.Country, t.plaza, floor.Floor); err != nil {
			return nil, err
		}
	}
	pending, err := tgcPending(ctx, a.DB, customerID, t.Currency)
	if err != nil {
		return nil, err
	}
	holds, err := tgcHolds(ctx, a.DB, customerID, t.Currency)
	if err != nil {
		return nil, err
	}
	out.Available = holds - pending
	// those of listings gone since do not take one of the places
	if err := tgEndBoosts(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM tg_boosts WHERE customer_id = $1 AND status = 'on' AND ends_at > now()`, customerID).
		Scan(&out.Count); err != nil {
		return nil, err
	}
	var on int64
	err = a.DB.QueryRow(ctx, `SELECT id FROM tg_boosts WHERE target_kind = $1 AND target_id = $2 AND status = 'on' AND ends_at > now()`, t.Kind, t.ID).
		Scan(&on)
	if err == nil {
		if out.On, err = a.tgBoost(ctx, on, false); err != nil {
			return nil, err
		}
	} else if !isNoRows(err) {
		return nil, err
	}
	return out, nil
}

// TgBoostInput is a 推一推 asked for (TG80): the listing, the most a day,
// how many days, and the bid (0: the one suggested).
type TgBoostInput struct {
	TargetKind string `json:"target_kind"`
	Ref        string `json:"ref"`
	Daily      int64  `json:"daily"`
	Days       int    `json:"days"`
	Bid        int64  `json:"bid"`
}

// tgBoostWhy says, in a word the page turns into its words, what keeps a
// listing from 推一推.
func tgBoostWhy(why []string) *Error {
	return ErrD(http.StatusConflict, "TG_BOOST_NOT_OK", "this listing cannot be promoted now: "+strings.Join(why, ", "), map[string]any{"why": why})
}

// StartTgBoost begins a 推一推 (TG80): the listing the person's and fit to
// promote (TG75), its channel on with a floor, at most a day not below the
// least (Q9), the days one of 1, 3, 7, 14, the bid not below the floor nor
// above a day's most; one on a listing, five a person; the 推广金 holding a
// click at the bid at least, nothing asked back meanwhile (TG95). Each key
// once.
func (a *App) StartTgBoost(ctx context.Context, customerID int64, idemKey string, in TgBoostInput) (*TgBoost, error) {
	if !slices.Contains(tgBoostDays, in.Days) {
		return nil, ErrValidation("days is 1, 3, 7 or 14")
	}
	if in.Daily <= 0 || in.Daily > moneyMax || in.Bid < 0 || in.Bid > moneyMax {
		return nil, ErrValidation("say the most a day, and the bid")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	var id int64
	scope := fmt.Sprintf("tg_boost:%d", customerID)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the person's row first: their 推一推 counted, their 推广金 held
		if err := lockCustomer(ctx, tx, customerID); err != nil {
			return err
		}
		// asked again it answers with the one it started; the same key with
		// another amount is refused, not taken for the first (review bea0966
		// F25b-9)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		if err := tgEndBoosts(ctx, tx, customerID); err != nil {
			return err
		}
		t, err := tgcTargetOf(ctx, tx, customerID, in.TargetKind, in.Ref)
		if err != nil {
			return err
		}
		if len(t.Why) > 0 {
			return tgBoostWhy(t.Why)
		}
		floor, err := tgFloorNow(ctx, tx, t.Country, t.Channel)
		if err != nil {
			return err
		}
		lim, err := tgcLimitsOf(ctx, tx, t.Currency)
		if err != nil {
			return err
		}
		if floor == nil || lim == nil || floor.Currency != t.Currency {
			return tgBoostWhy([]string{"channel_off"})
		}
		suggested, err := tgcSuggestOf(ctx, tx, t.BidKind, t.Currency, t.Country, t.plaza, floor.Floor)
		if err != nil {
			return err
		}
		bid := in.Bid
		if bid == 0 {
			bid = suggested
		}
		if in.Daily < lim.MinDaily {
			return ErrD(http.StatusUnprocessableEntity, "TG_DAILY_LOW", "the most a day is "+fmtMoney(lim.MinDaily, t.Currency)+" at least",
				map[string]any{"least": lim.MinDaily, "currency": t.Currency})
		}
		if bid < floor.Floor {
			return ErrD(http.StatusUnprocessableEntity, "TG_BID_LOW", "the bid is the floor, "+fmtMoney(floor.Floor, t.Currency)+", at least",
				map[string]any{"floor": floor.Floor, "currency": t.Currency})
		}
		if bid > in.Daily {
			return ErrValidation("the bid is no more than the most a day")
		}
		var on, mine int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE target_kind = $2 AND target_id = $3), count(*) FILTER (WHERE customer_id = $1)
			FROM tg_boosts WHERE (customer_id = $1 OR (target_kind = $2 AND target_id = $3)) AND status = 'on'`, customerID, t.Kind, t.ID).
			Scan(&on, &mine); err != nil {
			return err
		}
		if on > 0 {
			return Err(http.StatusConflict, "TG_BOOST_ON", "this listing is promoted already: change that one, or stop it first")
		}
		if mine >= tgBoostMost {
			return Err(http.StatusConflict, "TG_BOOST_MOST", fmt.Sprintf("%d listings are promoted at once at most", tgBoostMost))
		}
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tgc_refunds WHERE customer_id = $1 AND currency = $2 AND status = 'asked')`,
			customerID, t.Currency).Scan(&waiting); err != nil {
			return err
		}
		if waiting {
			return Err(http.StatusConflict, "TG_REFUND_WAITING", "the 推广金 is being paid back: 推一推 begins once that is done or taken back")
		}
		bal, err := bookAccount(ctx, tx, acctTgcBalance, 0, 0, customerID, t.Currency)
		if err != nil {
			return err
		}
		avail, err := tgcAvailable(ctx, tx, bal, customerID, t.Currency)
		if err != nil {
			return err
		}
		if avail < bid {
			return errTgShort("TG_SHORT", "the 推广金 does not hold one click at the bid: top it up first", avail, t.Currency)
		}
		err = tx.QueryRow(ctx, `INSERT INTO tg_boosts (customer_id, channel, target_kind, target_id, kind, country_code, currency, tz, daily, days,
				bid, suggested, starts_at, ends_at, idem_key)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now(),now() + make_interval(days => $10),$13) RETURNING id`,
			customerID, t.Channel, t.Kind, t.ID, t.BidKind, t.Country, t.Currency, t.tz, in.Daily, in.Days, bid, suggested, idemKey).Scan(&id)
		if err != nil {
			return wrap("tg boost", err)
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.tgBoost(ctx, id, false)
}

// TgBoostChange is what the person changes of a 推一推 that is on: the most
// a day and the bid, from the next auction on (§7.2).
type TgBoostChange struct {
	Daily int64 `json:"daily"`
	Bid   int64 `json:"bid"`
}

// ChangeTgBoost changes a 推一推 of the person's that is on.
func (a *App) ChangeTgBoost(ctx context.Context, customerID, id int64, in TgBoostChange) (*TgBoost, error) {
	if in.Daily <= 0 || in.Daily > moneyMax || in.Bid <= 0 || in.Bid > moneyMax {
		return nil, ErrValidation("say the most a day, and the bid")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var cur, country, channel, tz string
		var was int64
		var on bool
		err := tx.QueryRow(ctx, `SELECT currency, country_code, channel, tz, daily, status = 'on' AND ends_at > now() FROM tg_boosts
			WHERE id = $1 AND customer_id = $2 FOR UPDATE`, id, customerID).Scan(&cur, &country, &channel, &tz, &was, &on)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !on {
			return Err(http.StatusConflict, "TG_BOOST_OFF", "this 推一推 is not on any more")
		}
		floor, err := tgFloorNow(ctx, tx, country, channel)
		if err != nil {
			return err
		}
		lim, err := tgcLimitsOf(ctx, tx, cur)
		if err != nil {
			return err
		}
		if floor == nil || lim == nil {
			return tgBoostWhy([]string{"channel_off"})
		}
		if in.Daily < lim.MinDaily {
			return ErrD(http.StatusUnprocessableEntity, "TG_DAILY_LOW", "the most a day is "+fmtMoney(lim.MinDaily, cur)+" at least",
				map[string]any{"least": lim.MinDaily, "currency": cur})
		}
		if in.Bid < floor.Floor {
			return ErrD(http.StatusUnprocessableEntity, "TG_BID_LOW", "the bid is the floor, "+fmtMoney(floor.Floor, cur)+", at least",
				map[string]any{"floor": floor.Floor, "currency": cur})
		}
		if in.Bid > in.Daily {
			return ErrValidation("the bid is no more than the most a day")
		}
		if _, err = tx.Exec(ctx, `UPDATE tg_boosts SET daily = $2, bid = $3, updated_at = now() WHERE id = $1`, id, in.Daily, in.Bid); err != nil {
			return err
		}
		// a higher most lets a day stopped at the old one go on when it has
		// room for a click at the bid, as a merchant's plan (TG40, tgDayGoesOn)
		if in.Daily > was {
			_, err = tx.Exec(ctx, `UPDATE tgc_day_spend SET stopped = false WHERE boost_id = $1 AND day = (now() AT TIME ZONE $2)::date
				AND stopped AND spent + $3 <= $4`, id, tz, in.Bid, in.Daily)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.tgBoost(ctx, id, false)
}

// StopTgBoost stops a 推一推 of the person's. What it did not spend was
// never taken (§7.2).
func (a *App) StopTgBoost(ctx context.Context, customerID, id int64) (*TgBoost, error) {
	tag, err := a.DB.Exec(ctx, `UPDATE tg_boosts SET status = 'stopped', stopped_at = now(), stopped_by = 'self', updated_at = now()
		WHERE id = $1 AND customer_id = $2 AND status = 'on' AND ends_at > now()`, id, customerID)
	if err != nil {
		return nil, err
	}
	b, err := a.tgBoost(ctx, id, false)
	if err != nil {
		return nil, err
	}
	if b.CustomerID != 0 || tag.RowsAffected() == 0 {
		var mine bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_boosts WHERE id = $1 AND customer_id = $2)`, id, customerID).Scan(&mine); err != nil {
			return nil, err
		}
		if !mine {
			return nil, ErrNotFound
		}
	}
	return b, nil
}

// MyTgBoosts lists a person's 推一推, the newest first.
func (a *App) MyTgBoosts(ctx context.Context, customerID, before int64) (*TgBoostList, error) {
	if before <= 0 {
		before = 1 << 62
		// those over, or of a listing gone, say so at once
		if err := tgEndBoosts(ctx, a.DB, customerID); err != nil {
			return nil, err
		}
	}
	return a.listTgBoosts(ctx, false, `b.customer_id = $1 AND b.id < $2`, customerID, before)
}

// tgEndBoosts marks the 推一推 whose days are over as ended, and stops
// those of a listing that is gone (of one person; 0, everyone's): deleted,
// taken off or hidden, sold, rented, filled, run out, or not the person's
// any more (TG76). It showed nothing since, and would keep one of the five
// places until its days are over. One the platform looks at, or a thing
// reserved, may come back: that 推一推 waits.
func tgEndBoosts(ctx context.Context, q Querier, customerID int64) error {
	if _, err := q.Exec(ctx, `UPDATE tg_boosts SET status = 'ended', updated_at = now() WHERE status = 'on' AND ends_at <= now()
		AND ($1::bigint = 0 OR customer_id = $1)`, customerID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE tg_boosts b SET status = 'stopped', stopped_at = now(), stopped_by = 'gone', updated_at = now()
		WHERE b.status = 'on' AND ($1::bigint = 0 OR b.customer_id = $1) AND NOT CASE b.target_kind
			WHEN 'house' THEN EXISTS (SELECT 1 FROM house_listings h WHERE h.id = b.target_id AND h.customer_id = b.customer_id
				AND h.status IN ('pending', 'published') AND h.phase IN ('open', 'talking') AND h.expires_at > now())
			WHEN 'yp' THEN EXISTS (SELECT 1 FROM yp_entries y WHERE y.id = b.target_id AND y.customer_id = b.customer_id
				AND y.status = 'live' AND y.merged_into IS NULL)
			WHEN 'market' THEN EXISTS (SELECT 1 FROM market_listings m WHERE m.id = b.target_id AND m.customer_id = b.customer_id
				AND m.status IN ('pending', 'published') AND m.phase IN ('selling', 'reserved') AND m.expires_at > now())
			WHEN 'job' THEN EXISTS (SELECT 1 FROM hire_posts j WHERE j.id = b.target_id AND j.customer_id = b.customer_id AND j.poster = 'person'
				AND j.status IN ('pending', 'published') AND j.phase = 'open' AND j.expires_at > now())
			ELSE true END`, customerID)
	return err
}

// tgcStopAll stops a person's 推一推 that are on (of a currency; "", all):
// when they ask their 推广金 back (TG95), or the platform bars them.
func tgcStopAll(ctx context.Context, tx pgx.Tx, customerID int64, currency, by, note string, user int64) error {
	var u *int64
	if user != 0 {
		u = &user
	}
	_, err := tx.Exec(ctx, `UPDATE tg_boosts SET status = 'stopped', stopped_at = now(), stopped_by = $3, stop_note = $4, stopped_user = $5,
			updated_at = now()
		WHERE customer_id = $1 AND status = 'on' AND ends_at > now() AND ($2 = '' OR currency = $2)`, customerID, currency, by, note, u)
	return err
}

// ---- the platform's (§9.4, TG98: it pauses and bars, never promotes) ----

// AdminTgBoosts lists the 推一推: all, or of a person, those on.
func (a *App) AdminTgBoosts(ctx context.Context, customerID int64, status string, before int64) (*TgBoostList, error) {
	if before <= 0 {
		before = 1 << 62
	}
	where, args := `b.id < $1`, []any{before}
	if customerID > 0 {
		args = append(args, customerID)
		where += ` AND b.customer_id = $2`
	}
	switch status {
	case "":
	case "on":
		where += ` AND b.status = 'on' AND b.ends_at > now()`
	case "stopped", "ended":
		args = append(args, status)
		where += fmt.Sprintf(` AND b.status = $%d`, len(args))
	default:
		return nil, ErrValidation("status is on, stopped or ended")
	}
	return a.listTgBoosts(ctx, true, where, args...)
}

// PauseTgBoost is the platform stopping a 推一推, with why (TG98): the
// person reads why; it does not begin again by itself.
func (a *App) PauseTgBoost(ctx context.Context, actor AdminActor, id int64, note string) (*TgBoost, error) {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var customer int64
		var on bool
		err := tx.QueryRow(ctx, `SELECT customer_id, status = 'on' AND ends_at > now() FROM tg_boosts WHERE id = $1 FOR UPDATE`, id).Scan(&customer, &on)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !on {
			return Err(http.StatusConflict, "TG_BOOST_OFF", "this 推一推 is not on any more")
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_boosts SET status = 'stopped', stopped_at = now(), stopped_by = 'platform', stop_note = $2,
			stopped_user = $3, updated_at = now() WHERE id = $1`, id, note, actor.ID); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.boost_paused", "tg_boost", id, map[string]any{"customer": customer, "note": note}); err != nil {
			return err
		}
		return tell(ctx, tx, customer, Message{Kind: "wallet", Title: "推一推", TitleEn: "Promote",
			Body: "平台暂停了你的一条推一推：" + note, BodyEn: "The platform stopped one of your promotions: " + note,
			Link: "/me/promote", Key: fmt.Sprintf("tgc_boost_paused:%d", id)})
	})
	if err != nil {
		return nil, err
	}
	return a.tgBoost(ctx, id, true)
}

// TgcBlock is a person barred from ads (禁投), as the platform reads it.
type TgcBlock struct {
	ID         int64      `json:"id"`
	CustomerID int64      `json:"customer_id"`
	Name       string     `json:"name"`
	Phone      string     `json:"phone"`
	Note       string     `json:"note"`
	Until      *time.Time `json:"until,omitempty"`
	By         string     `json:"by"`
	At         time.Time  `json:"at"`
	LiftedAt   *time.Time `json:"lifted_at,omitempty"`
	LiftNote   string     `json:"lift_note"`
	// Standing: it bars them now (not lifted, not run out).
	Standing bool `json:"standing"`
}

// AdminTgcBlocks lists the people barred, those barred now first.
func (a *App) AdminTgcBlocks(ctx context.Context) ([]TgcBlock, error) {
	out := []TgcBlock{}
	err := rowsEach(ctx, a.DB, `SELECT k.id, k.customer_id, c.nickname, c.phone, k.note, k.until, COALESCE(u.display_name, ''), k.created_at, k.lifted_at, k.lift_note,
			k.lifted_at IS NULL AND (k.until IS NULL OR k.until > now())
		FROM tgc_blocks k JOIN customers c ON c.id = k.customer_id LEFT JOIN users u ON u.id = k.created_by
		ORDER BY (k.lifted_at IS NULL AND (k.until IS NULL OR k.until > now())) DESC, k.id DESC LIMIT 200`, nil, func(r pgx.Rows) error {
		var b TgcBlock
		if err := r.Scan(&b.ID, &b.CustomerID, &b.Name, &b.Phone, &b.Note, &b.Until, &b.By, &b.At, &b.LiftedAt, &b.LiftNote, &b.Standing); err != nil {
			return err
		}
		b.Phone = maskPhone(b.Phone)
		out = append(out, b)
		return nil
	})
	return out, err
}

// TgcPerson is who a customer's number is, read back to the platform before
// it bars them: a digit typed wrong would stop somebody else's.
type TgcPerson struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	// On: how many 推一推 of theirs run now. Barred: a bar stands already.
	On     int  `json:"on"`
	Barred bool `json:"barred"`
}

// AdminTgcPerson is a person as the bar's form asks for them.
func (a *App) AdminTgcPerson(ctx context.Context, id int64) (*TgcPerson, error) {
	p := TgcPerson{ID: id}
	err := a.DB.QueryRow(ctx, `SELECT c.nickname, c.phone,
			(SELECT count(*) FROM tg_boosts b WHERE b.customer_id = c.id AND b.status = 'on' AND b.ends_at > now()),
			EXISTS (SELECT 1 FROM tgc_blocks k WHERE k.customer_id = c.id AND k.lifted_at IS NULL AND (k.until IS NULL OR k.until > now()))
		FROM customers c WHERE c.id = $1`, id).Scan(&p.Name, &p.Phone, &p.On, &p.Barred)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Phone = maskPhone(p.Phone)
	return &p, nil
}

// TgcBlockInput bars a person: why, and until when (none: until lifted).
type TgcBlockInput struct {
	CustomerID int64      `json:"customer_id"`
	Note       string     `json:"note"`
	Until      *time.Time `json:"until"`
}

// BlockTgc bars a person from ads (§9.4, B-S101): every 推一推 of theirs
// stops, none may begin, their cards shown before are not paid for. Their
// 推广金 stays as it is: what is left is theirs to ask back.
func (a *App) BlockTgc(ctx context.Context, actor AdminActor, in TgcBlockInput) (*TgcBlock, error) {
	in.Note = strings.TrimSpace(in.Note)
	if n := utf8.RuneCountInString(in.Note); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if in.Until != nil && !in.Until.After(time.Now()) {
		return nil, ErrValidation("until is later than now")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the person's row first, as StartTgBoost: one that begins at the same
		// moment is there to be stopped, or finds them barred
		if err := lockCustomer(ctx, tx, in.CustomerID); err != nil {
			return err
		}
		// one stands at a time: one that ran out is done with, one that
		// stands is not written twice (pressed twice, lifting one would leave
		// the other)
		if _, err := tx.Exec(ctx, `UPDATE tgc_blocks SET lifted_at = now(), lifted_by = $2, lift_note = 'ran out' WHERE customer_id = $1
			AND lifted_at IS NULL AND until <= now()`, in.CustomerID, actor.ID); err != nil {
			return err
		}
		var stands bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tgc_blocks WHERE customer_id = $1 AND lifted_at IS NULL)`, in.CustomerID).
			Scan(&stands); err != nil {
			return err
		}
		if stands {
			return Err(http.StatusConflict, "TG_BLOCKED", "this person is barred already: lift that one first")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO tgc_blocks (customer_id, note, until, created_by) VALUES ($1,$2,$3,$4) RETURNING id`,
			in.CustomerID, in.Note, in.Until, actor.ID).Scan(&id); err != nil {
			return err
		}
		if err := tgcStopAll(ctx, tx, in.CustomerID, "", "platform", in.Note, actor.ID); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "tgc.blocked", "customer", in.CustomerID, map[string]any{"note": in.Note, "until": in.Until}); err != nil {
			return err
		}
		return tell(ctx, tx, in.CustomerID, Message{Kind: "wallet", Title: "推一推", TitleEn: "Promote",
			Body: "平台停了你的推一推，暂时不能推：" + in.Note + "。个人推广金还在，可以申请退回。", BodyEn: "The platform stopped your promotions for now: " +
				in.Note + ". Your promotion credit stays yours to ask back.", Link: "/me/promote", Key: fmt.Sprintf("tgc_blocked:%d", id)})
	})
	if err != nil {
		return nil, err
	}
	list, err := a.AdminTgcBlocks(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// LiftTgcBlock lifts a bar, with why. The 推一推 it stopped stay stopped.
func (a *App) LiftTgcBlock(ctx context.Context, actor AdminActor, id int64, note string) error {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 2 || n > 200 {
		return ErrValidation("write why (2 to 200 characters)")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var customer int64
		err := tx.QueryRow(ctx, `UPDATE tgc_blocks SET lifted_at = now(), lifted_by = $2, lift_note = $3 WHERE id = $1 AND lifted_at IS NULL
			RETURNING customer_id`, id, actor.ID, note).Scan(&customer)
		if isNoRows(err) {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM tgc_blocks WHERE id = $1`, id).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return ErrNotFound
			}
			return Err(http.StatusConflict, "TG_LIFTED", "this was lifted already")
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tgc.block_lifted", "customer", customer, map[string]any{"block": id, "note": note})
	})
}

// TgMarketCat is a category of 二手 and whether it may be promoted (TG77).
type TgMarketCat struct {
	Category string `json:"category"`
	Rule     string `json:"rule"`
	Note     string `json:"note"`
}

// AdminTgMarketCats lists 二手's categories with their rules (ok when not set).
func (a *App) AdminTgMarketCats(ctx context.Context) ([]TgMarketCat, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	set := map[string]TgMarketCat{}
	err = rowsEach(ctx, a.DB, `SELECT category, rule, note FROM tg_market_cats`, nil, func(r pgx.Rows) error {
		var c TgMarketCat
		if err := r.Scan(&c.Category, &c.Rule, &c.Note); err != nil {
			return err
		}
		set[c.Category] = c
		return nil
	})
	out := []TgMarketCat{}
	for _, cat := range rules.MarketCategories {
		c, ok := set[cat]
		if !ok {
			c = TgMarketCat{Category: cat, Rule: "ok"}
		}
		out = append(out, c)
	}
	return out, err
}

// SetTgMarketCat sets whether a category of 二手 may be promoted. Turned
// off, its 推一推 stop showing (the auction reads the rule).
func (a *App) SetTgMarketCat(ctx context.Context, actor AdminActor, in TgMarketCat) ([]TgMarketCat, error) {
	in.Note = strings.TrimSpace(in.Note)
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(rules.MarketCategories, in.Category) || (in.Rule != "ok" && in.Rule != "no") || utf8.RuneCountInString(in.Note) > 200 {
		return nil, ErrValidation("a category of 二手, rule ok or no, a note of at most 200 characters")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tg_market_cats (category, rule, note, updated_by, updated_at) VALUES ($1,$2,$3,$4,now())
			ON CONFLICT (category) DO UPDATE SET rule = EXCLUDED.rule, note = EXCLUDED.note, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			in.Category, in.Rule, in.Note, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.market_cat", "tg_market_cat", 0, in)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgMarketCats(ctx)
}
