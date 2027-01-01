package app

import (
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 竞价推广 in the mall's 附近的店 (docs/MALL_ADS_DESIGN.md §5–§8, §12, the
// second batch). The owner of a delivery brand opens a plan: what it bids
// for a click near the customer, its day's budget, its hours. Each list of
// the stores around a customer, in the order 综合, holds an auction for its
// places for ads (2, 6, 11, 17, then every 10th): the plans whose stores
// are in the list, deliver there, take orders now, score 3.5 or more and
// have the money, by bid × quality; a store already at the place or ahead
// of it stays where it is, unpaid (TG6). The price of a click is set when
// the card is shown (the next one's score over one's own quality, a cent
// more, between the floor and the bid) and signed into the card's token; a
// click on the card pays it out of the merchant's 推广金, unless it does
// not count (the same person again within 24 hours, the store's own
// people, too fast, past the day's budget, ...). The clicks of an hour are
// booked as one journal at its end (tg_charge, W74).

const (
	tgNearby = "nearby"
	// tgTokenLife is how long after a card was shown a click on it counts (TG27)
	tgTokenLife = 30 * time.Minute
	// a person's paid clicks in a day, all stores together (TG37)
	tgViewerDay = 10
	// more clicks than this from one person in a minute, or from one network
	// in ten minutes, do not count (TG36)
	tgViewerMinute = 5
	tgNetTen       = 20
	// the place an ad's card reports itself seen (cards a call)
	tgShowsMax = 100
)

// tgSlots are the places for ads in a list of n cards (TG3, §5.1): the 2nd,
// 6th, 11th and 17th, then every 10th; the k-th place only when the list
// has 5k cards or more, so that ads are never more than a fifth of it.
func tgSlots(n int) []int {
	var out []int
	for k := 1; ; k++ {
		p := 0
		switch k {
		case 1:
			p = 2
		case 2:
			p = 6
		case 3:
			p = 11
		case 4:
			p = 17
		default:
			p = 17 + 10*(k-4)
		}
		if n < 5*k || p > n {
			return out
		}
		out = append(out, p)
	}
}

// ---- the platform's switch and floors ----

// TgFloor is a country's floor for a kind of place, and the least a day's
// budget may be, from when it stands.
type TgFloor struct {
	ID          int64     `json:"id"`
	CountryCode string    `json:"country_code"`
	Kind        string    `json:"kind"`
	Currency    string    `json:"currency"`
	Floor       int64     `json:"floor"`
	MinDaily    int64     `json:"min_daily"`
	StartsAt    time.Time `json:"starts_at"`
	Note        string    `json:"note"`
	By          string    `json:"by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// TgCountry is a country the platform set ads up in.
type TgCountry struct {
	CountryCode string `json:"country_code"`
	Currency    string `json:"currency"`
	Enabled     bool   `json:"enabled"`
	// Floors are the ones in force, a kind each; Coming the ones set to
	// begin later.
	Floors []TgFloor `json:"floors"`
	Coming []TgFloor `json:"coming"`
	// Channels: the plaza's channels (homes, yp, jobs, market) on there
	// (docs/LISTING_ADS_DESIGN.md TG73)
	Channels map[string]bool `json:"channels"`
}

// TgSetup is the platform's page of switches and floors.
type TgSetup struct {
	Enabled   bool        `json:"enabled"`
	Countries []TgCountry `json:"countries"`
}

const tgFloorCols = `f.id, f.country_code, f.kind, f.currency, f.floor, f.min_daily, f.starts_at, f.note, COALESCE(u.display_name, ''), f.created_at`

func scanTgFloor(r pgx.Row, platform bool) (TgFloor, error) {
	var f TgFloor
	err := r.Scan(&f.ID, &f.CountryCode, &f.Kind, &f.Currency, &f.Floor, &f.MinDaily, &f.StartsAt, &f.Note, &f.By, &f.CreatedAt)
	if !platform {
		f.By = ""
	}
	return f, err
}

// tgFloorNow is the floor in force of a country and kind; nil when the
// platform set none (no ads there).
func tgFloorNow(ctx context.Context, q Querier, country, kind string) (*TgFloor, error) {
	return tgFloorAt(ctx, q, country, kind, nil)
}

// tgFloorAt is the floor in force at a time (nil: now, the database's), as
// the floors set so far have it.
func tgFloorAt(ctx context.Context, q Querier, country, kind string, at *time.Time) (*TgFloor, error) {
	f, err := scanTgFloor(q.QueryRow(ctx, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.country_code = $1 AND f.kind = $2 AND f.starts_at <= COALESCE($3, now()) ORDER BY f.starts_at DESC, f.id DESC LIMIT 1`,
		country, kind, at), false)
	if isNoRows(err) {
		return nil, nil
	}
	return &f, err
}

// tgOn says whether ads show in a country: on for the platform and there.
func tgOn(ctx context.Context, q Querier, country string) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT s.enabled AND COALESCE((SELECT c.enabled FROM tg_countries c WHERE c.country_code = $1), false)
		FROM tg_setup s`, country).Scan(&on)
	return on, err
}

// AdminTgSetup is the platform's switches and floors: every country with a
// floor or a switch, and the Philippines.
func (a *App) AdminTgSetup(ctx context.Context) (*TgSetup, error) {
	out := &TgSetup{Countries: []TgCountry{}}
	// the time is the database's, which says below what is in force
	var now time.Time
	if err := a.DB.QueryRow(ctx, `SELECT enabled, now() FROM tg_setup`).Scan(&out.Enabled, &now); err != nil {
		return nil, err
	}
	byCode := map[string]*TgCountry{}
	var codes []string
	add := func(code string) *TgCountry {
		if c, ok := byCode[code]; ok {
			return c
		}
		c := &TgCountry{CountryCode: code, Currency: CurrencyOf(code), Floors: []TgFloor{}, Coming: []TgFloor{}, Channels: map[string]bool{}}
		for _, ch := range tgChannels {
			c.Channels[ch] = false
		}
		byCode[code] = c
		codes = append(codes, code)
		return c
	}
	add("PH")
	err := rowsEach(ctx, a.DB, `SELECT country_code, enabled FROM tg_countries ORDER BY 1`, nil, func(r pgx.Rows) error {
		var code string
		var on bool
		if err := r.Scan(&code, &on); err != nil {
			return err
		}
		add(code).Enabled = on
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT country_code, channel, enabled FROM tg_channels ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var code, ch string
		var on bool
		if err := r.Scan(&code, &ch, &on); err != nil {
			return err
		}
		add(code).Channels[ch] = on
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the one in force of each kind, and those still to come
	err = rowsEach(ctx, a.DB, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.starts_at > $1 OR f.id = (SELECT g.id FROM tg_floors g WHERE g.country_code = f.country_code AND g.kind = f.kind
			AND g.starts_at <= $1 ORDER BY g.starts_at DESC, g.id DESC LIMIT 1)
		ORDER BY f.country_code, f.kind, f.starts_at`, []any{now}, func(r pgx.Rows) error {
		f, err := scanTgFloor(r, true)
		if err != nil {
			return err
		}
		c := add(f.CountryCode)
		if f.StartsAt.After(now) {
			c.Coming = append(c.Coming, f)
		} else {
			c.Floors = append(c.Floors, f)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(codes)
	for _, code := range codes {
		out.Countries = append(out.Countries, *byCode[code])
	}
	return out, nil
}

// SetTgEnabled turns ads on or off for the whole platform (TG11); off, they
// show nowhere and the 推广金 stays as it is.
func (a *App) SetTgEnabled(ctx context.Context, actor AdminActor, on bool) (*TgSetup, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tg_setup SET enabled = $1, updated_by = $2, updated_at = now()`, on, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.switch", "tg_setup", 0, map[string]any{"enabled": on})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgSetup(ctx)
}

var tgCountryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// SetTgCountry turns ads on or off in a country.
func (a *App) SetTgCountry(ctx context.Context, actor AdminActor, country string, on bool) (*TgSetup, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if !tgCountryRe.MatchString(country) || CurrencyOf(country) == "" {
		return nil, ErrValidation("unknown country")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tg_countries (country_code, enabled, updated_by) VALUES ($1, $2, $3)
			ON CONFLICT (country_code) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			country, on, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.country", "tg_country", 0, map[string]any{"country": country, "enabled": on})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgSetup(ctx)
}

// TgFloorInput sets a country's floor of a kind of place.
type TgFloorInput struct {
	CountryCode string     `json:"country_code"`
	Kind        string     `json:"kind"`
	Floor       int64      `json:"floor"`
	MinDaily    int64      `json:"min_daily"`
	StartsAt    *time.Time `json:"starts_at"`
	Note        string     `json:"note"`
}

// tgRaiseNotice is how long before a higher floor may begin (TG28).
const tgRaiseNotice = 7 * 24 * time.Hour

// SetTgFloor adds a floor: in the country's currency; higher than the one
// in force when it begins (the floor or the least budget; one set to begin
// before it counts, so that a floor lowered and raised again is raised),
// it begins 7 days after now at the soonest (FLOOR_NOTICE), and on the 7th
// day when no time is given; otherwise at once or when given. The floor in
// force stays in the rows.
func (a *App) SetTgFloor(ctx context.Context, actor AdminActor, in TgFloorInput) (*TgSetup, error) {
	in.CountryCode = strings.ToUpper(strings.TrimSpace(in.CountryCode))
	in.Note = strings.TrimSpace(in.Note)
	cur := CurrencyOf(in.CountryCode)
	switch {
	case !tgCountryRe.MatchString(in.CountryCode) || cur == "":
		return nil, ErrValidation("unknown country")
	case in.Kind != tgNearby && in.Kind != "search" && in.Kind != "services" && !slices.Contains(tgChannels, in.Kind):
		return nil, ErrValidation("kind is nearby, search, services or a channel of the plaza (homes, yp, jobs, market)")
	case in.Floor <= 0 || in.Floor > 100000 || in.MinDaily <= 0 || in.MinDaily > moneyMax:
		return nil, ErrValidation("say the floor and the least a day's budget may be")
	case in.MinDaily < in.Floor:
		return nil, ErrValidation("the least a day's budget may be is at least one click at the floor")
	case len([]rune(in.Note)) > 200:
		return nil, ErrValidation("the note is at most 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one change at a time: what is in force decides how soon this begins
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('tg_floors'))`); err != nil {
			return err
		}
		// (the database's clock, which says what is in force)
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return err
		}
		at := now
		if in.StartsAt != nil {
			if in.StartsAt.Before(now.Add(-time.Minute)) {
				return ErrValidation("a floor begins now or later")
			}
			if in.StartsAt.After(now) {
				at = *in.StartsAt
			}
		}
		was, err := tgFloorAt(ctx, tx, in.CountryCode, in.Kind, &at)
		if err != nil {
			return err
		}
		raise := was != nil && (in.Floor > was.Floor || in.MinDaily > was.MinDaily)
		if raise && in.StartsAt == nil {
			at = now.Add(tgRaiseNotice)
			// what is in force that day tells the stores what it was, and
			// whether it is higher at all: under one set to begin before it,
			// they were told of a raise (review 1184f67 B50a-8)
			then, err := tgFloorAt(ctx, tx, in.CountryCode, in.Kind, &at)
			if err != nil {
				return err
			}
			if then != nil {
				was, raise = then, in.Floor > then.Floor || in.MinDaily > then.MinDaily
			}
		}
		if raise && at.Before(now.Add(tgRaiseNotice-time.Minute)) {
			return ErrD(http.StatusConflict, "FLOOR_NOTICE", "a higher floor begins 7 days after it is set at the soonest",
				map[string]any{"soonest": now.Add(tgRaiseNotice)})
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, in.CountryCode, in.Kind, cur, in.Floor, in.MinDaily, at, in.Note, actor.ID).Scan(&id); err != nil {
			return err
		}
		// a higher floor: the stores with a plan there hear of it now (TG28)
		if raise {
			if err := tgTellRaise(ctx, tx, was, in.Kind, in.Floor, in.MinDaily, at); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "tg.floor", "tg_floor", id, map[string]any{"country": in.CountryCode, "kind": in.Kind,
			"floor": in.Floor, "min_daily": in.MinDaily, "starts_at": at, "note": in.Note})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgSetup(ctx)
}

// ---- plans ----

// TgPlan is a brand's plan, with its day so far.
type TgPlan struct {
	ID           int64  `json:"id"`
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name,omitempty"`
	BranchID     int64  `json:"branch_id"`
	BranchName   string `json:"branch_name,omitempty"`
	BrandID      int64  `json:"brand_id"`
	BrandName    string `json:"brand_name"`
	// ChainBrandID: a head office brand's plan (§18.7), no brand of a
	// store's own (BrandID 0 but on the head office's page, where it is the
	// head office brand's); BranchID is then its store, whose day it keeps
	ChainBrandID int64 `json:"chain_brand_id,omitempty"`
	// Channel: mall (附近的店, the search, 到店服务), or a channel of the
	// plaza (homes, yp: docs/LISTING_ADS_DESIGN.md TG78), whose plan
	// promotes all its listings that may be or those picked (ItemsMode)
	Channel     string     `json:"channel"`
	ItemsMode   string     `json:"items_mode"`
	Currency    string     `json:"currency"`
	DailyBudget int64      `json:"daily_budget"`
	Hours       [][]string `json:"hours"`
	Active      bool       `json:"active"`
	Paused      bool       `json:"paused"`
	PauseNote   string     `json:"pause_note"`
	PausedAt    *time.Time `json:"paused_at,omitempty"`
	NearbyBid   int64      `json:"nearby_bid"`
	ServicesBid int64      `json:"services_bid"`
	Words       []TgWord   `json:"words"`
	// a plan of a channel of the plaza: its bid at each kind (homes_rent
	// …), the codes of the listings it picked
	Bids   map[string]int64 `json:"bids,omitempty"`
	Picked []string         `json:"picked,omitempty"`
	// Away: those of them not in the store's table now
	Away []TgAway `json:"away,omitempty"`
	// C at each kind of place it was shown at in the last 14 days (TG22);
	// none: 1.00
	C         map[string]int `json:"c,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	// the store's day so far
	Day     string `json:"day"`
	Spent   int64  `json:"spent"`
	Clicks  int    `json:"clicks"`
	Paid    int    `json:"paid"`
	Shows   int    `json:"shows"`
	Stopped bool   `json:"stopped"`
}

const tgPlanCols = `p.id, p.merchant_id, m.name, p.branch_id, b.name, COALESCE(p.brand_id, 0), COALESCE(cb.name, br.name), p.currency, p.daily_budget, p.hours, p.active,
	p.paused_at IS NOT NULL, p.pause_note, p.paused_at,
	COALESCE((SELECT x.bid FROM tg_bids x WHERE x.plan_id = p.id AND x.kind = 'nearby' AND x.term = ''), 0),
	COALESCE((SELECT x.bid FROM tg_bids x WHERE x.plan_id = p.id AND x.kind = 'services' AND x.term = ''), 0), p.created_at, p.updated_at,
	(now() AT TIME ZONE b.timezone)::date::text,
	COALESCE(d.spent, 0), COALESCE(d.stopped, false),
	(SELECT count(*) FROM tg_clicks c WHERE c.plan_id = p.id AND c.day = (now() AT TIME ZONE b.timezone)::date),
	(SELECT count(*) FROM tg_clicks c WHERE c.plan_id = p.id AND c.day = (now() AT TIME ZONE b.timezone)::date AND c.charged AND c.backed_at IS NULL),
	COALESCE((SELECT sum(s.shows) FROM tg_shows s WHERE s.plan_id = p.id AND s.day = (now() AT TIME ZONE b.timezone)::date), 0),
	COALESCE(p.chain_brand_id, 0), p.channel, p.items_mode`

const tgPlanFrom = ` FROM tg_plans p JOIN merchants m ON m.id = p.merchant_id JOIN branches b ON b.id = p.branch_id
	LEFT JOIN brands br ON br.id = p.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id
	LEFT JOIN tg_day_spend d ON d.plan_id = p.id AND d.day = (now() AT TIME ZONE b.timezone)::date`

func scanTgPlan(r pgx.Row, platform bool) (*TgPlan, error) {
	var p TgPlan
	var hours []byte
	err := r.Scan(&p.ID, &p.MerchantID, &p.MerchantName, &p.BranchID, &p.BranchName, &p.BrandID, &p.BrandName, &p.Currency, &p.DailyBudget,
		&hours, &p.Active, &p.Paused, &p.PauseNote, &p.PausedAt, &p.NearbyBid, &p.ServicesBid, &p.CreatedAt, &p.UpdatedAt, &p.Day, &p.Spent, &p.Stopped,
		&p.Clicks, &p.Paid, &p.Shows, &p.ChainBrandID, &p.Channel, &p.ItemsMode)
	if err != nil {
		return nil, err
	}
	p.Hours, p.Words = [][]string{}, []TgWord{}
	if err := json.Unmarshal(hours, &p.Hours); err != nil {
		return nil, wrap("the plan's hours", err)
	}
	if !platform {
		p.MerchantName = ""
	}
	return &p, nil
}

// TgBrandPlan is a delivery brand of the store and its plan, if it has one.
type TgBrandPlan struct {
	BrandID   int64    `json:"brand_id"`
	BrandName string   `json:"brand_name"`
	Rating    *float64 `json:"rating"`
	// RatingMade: the score is made up (too few reviews), E 1.0
	RatingMade bool `json:"rating_made"`
	// E is the brand's part of the quality (TG21); 0 below 3.5, when it
	// cannot show
	E int `json:"e"`
	// Chain: an outlet of a head office brand, whose plan is the head
	// office's (§18.7): not on the store's page
	Chain bool `json:"chain"`
	// Outlets: on the head office's page, how many outlets of the brand
	// deliver
	Outlets int     `json:"outlets,omitempty"`
	Plan    *TgPlan `json:"plan"`
}

// TgPlansPage is the store's 推广计划 page.
type TgPlansPage struct {
	Currency  string `json:"currency"`
	Timezone  string `json:"timezone"`
	Country   string `json:"country"`
	On        bool   `json:"on"`
	Available int64  `json:"available"`
	// the floor near the customer in force, and one set to begin later
	Floor  *TgFloor `json:"floor"`
	Coming *TgFloor `json:"coming"`
	// Floors: at each kind of place (nearby, search, services, and the
	// channels' homes, yp, jobs), nil where the platform has set none
	Floors map[string]*TgFloor `json:"floors"`
	Brands []TgBrandPlan       `json:"brands"`
	// Channels: the store's plans of the plaza's channels (房屋, 黄页,
	// 招聘), with what today cost: they spend the same 推广金
	Channels []*TgPlan `json:"channels"`
	// Advertised: every brand with a plan of any channel, on or not, the
	// clicks and the numbers may be read of
	Advertised []TgBrandRef `json:"advertised"`
	// Budgets a day and the Least bid of every plan of the merchant that
	// spends this 推广金, the stores' and the head office's (tgSpending): how
	// long it lasts, as the reminders say it (tgTell)
	Budgets int64 `json:"budgets"`
	Least   int64 `json:"least"`
	// Blocked: the platform keeps the merchant off the ads now, why and
	// until when (TG52)
	Blocked *TgBlock `json:"blocked"`
	// Refunding: a pay-back of this 推广金 waits for the platform, and no
	// plan that spends it shows until it is paid, refused or taken back
	// (TG47)
	Refunding bool `json:"refunding"`
	// Some: a head office person who looks after some of the stores: today's
	// clicks and spend are those stores', the shows are not given
	Some bool `json:"some,omitempty"`
}

// TgBrandRef is a brand by its id and name (a head office brand's, on the
// head office's page).
type TgBrandRef struct {
	BrandID   int64  `json:"brand_id"`
	BrandName string `json:"brand_name"`
}

// MerchantTgPlans is the store's delivery brands with their plans.
func (a *App) MerchantTgPlans(ctx context.Context, branchID int64) (*TgPlansPage, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return a.tgPlansPage(ctx, b, nil)
}

// tgPlansPage is a store's 推广计划 page (b's delivery brands of its own),
// or its head office's (hq: the merchant's head office brands, each with
// its one plan, served through the store b, §18.7). On the head office's
// page a brand's brand_id, and its plan's, is the head office brand's.
func (a *App) tgPlansPage(ctx context.Context, b *Branch, office *tgScope) (*TgPlansPage, error) {
	var err error
	hq := office != nil
	out := &TgPlansPage{Currency: b.Currency, Timezone: b.Timezone, Country: b.CountryCode, Brands: []TgBrandPlan{}, Channels: []*TgPlan{},
		Advertised: []TgBrandRef{}}
	if out.On, err = tgOn(ctx, a.DB, b.CountryCode); err != nil {
		return nil, err
	}
	if out.Floor, err = tgFloorNow(ctx, a.DB, b.CountryCode, tgNearby); err != nil {
		return nil, err
	}
	coming, err := scanTgFloor(a.DB.QueryRow(ctx, `SELECT `+tgFloorCols+` FROM tg_floors f LEFT JOIN users u ON u.id = f.created_by
		WHERE f.country_code = $1 AND f.kind = 'nearby' AND f.starts_at > now() ORDER BY f.starts_at, f.id LIMIT 1`, b.CountryCode), false)
	if err == nil {
		out.Coming = &coming
	} else if !isNoRows(err) {
		return nil, err
	}
	var bal int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0)::bigint FROM wallet_accounts WHERE merchant_id = $1 AND kind = 'tg_balance'
		AND currency = $2`, b.MerchantID, b.Currency).Scan(&bal); err != nil {
		return nil, err
	}
	pending, err := tgPending(ctx, a.DB, b.MerchantID, b.Currency)
	if err != nil {
		return nil, err
	}
	out.Available = bal - pending
	if out.Blocked, err = tgBlockOf(ctx, a.DB, b.MerchantID); err != nil {
		return nil, err
	}
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	// a store's brands of its own; a head office's brands, scored by the
	// reviews of all their outlets (each card is scored by its own, §7.3)
	brandsSQL, args := `SELECT br.id, br.name, br.chain_brand_id IS NOT NULL,
			(SELECT count(*) FROM reviews r WHERE r.brand_id = br.id AND r.created_at >= $2),
			coalesce((SELECT round(avg(r.rating), 1) FROM reviews r WHERE r.brand_id = br.id AND r.created_at >= $2), 0)::float8, 0
		FROM brands br WHERE br.branch_id = $1 AND br.status = 'active' AND br.delivery ORDER BY br.is_main DESC, br.sort, br.id`,
		[]any{b.ID, rules.since(time.Now())}
	if hq {
		brandsSQL, args = `WITH o AS (SELECT br.id, br.chain_brand_id FROM brands br JOIN branches b ON b.id = br.branch_id
				WHERE br.status = 'active' AND br.delivery AND b.deleted_at IS NULL AND b.merchant_id = $1 AND br.chain_brand_id IS NOT NULL)
			SELECT c.id, c.name, false,
				(SELECT count(*) FROM reviews r JOIN o ON o.id = r.brand_id WHERE o.chain_brand_id = c.id AND r.created_at >= $2),
				coalesce((SELECT round(avg(r.rating), 1) FROM reviews r JOIN o ON o.id = r.brand_id WHERE o.chain_brand_id = c.id
					AND r.created_at >= $2), 0)::float8,
				(SELECT count(*) FROM o WHERE o.chain_brand_id = c.id)::int
			FROM chain_brands c WHERE c.merchant_id = $1 AND c.status = 'active' ORDER BY c.sort, c.id`,
			[]any{b.MerchantID, rules.since(time.Now())}
	}
	err = rowsEach(ctx, a.DB, brandsSQL, args, func(r pgx.Rows) error {
		var x TgBrandPlan
		var n int
		var avg float64
		if err := r.Scan(&x.BrandID, &x.BrandName, &x.Chain, &n, &avg, &x.Outlets); err != nil {
			return err
		}
		score, made := rules.score(avg, n)
		x.Rating, x.RatingMade = &score, made
		x.E, _ = pricing.TgExperience(score, made)
		out.Brands = append(out.Brands, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var plans []*TgPlan
	plansSQL, of := ` WHERE p.branch_id = $1 AND p.chain_brand_id IS NULL AND p.channel = 'mall'`, b.ID
	named := `SELECT DISTINCT br.id, br.name FROM tg_plans p JOIN brands br ON br.id = p.brand_id
		WHERE p.branch_id = $1 AND p.chain_brand_id IS NULL ORDER BY br.id`
	if hq {
		plansSQL, of = ` WHERE p.merchant_id = $1 AND p.chain_brand_id IS NOT NULL AND p.channel = 'mall'`, b.MerchantID
		named = `SELECT DISTINCT c.id, c.name FROM tg_plans p JOIN chain_brands c ON c.id = p.chain_brand_id WHERE p.merchant_id = $1 ORDER BY c.id`
	}
	err = rowsEach(ctx, a.DB, named, []any{of}, func(r pgx.Rows) error {
		var x TgBrandRef
		if err := r.Scan(&x.BrandID, &x.BrandName); err != nil {
			return err
		}
		out.Advertised = append(out.Advertised, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT `+tgPlanCols+tgPlanFrom+plansSQL, []any{of}, func(r pgx.Rows) error {
		p, err := scanTgPlan(r, false)
		if err != nil {
			return err
		}
		if hq {
			p.BrandID = p.ChainBrandID
			if office.some { // what follows counts their stores' alone
				p.Spent, p.Clicks, p.Paid, p.Shows = 0, 0, 0, 0
			}
		}
		plans = append(plans, p)
		for i := range out.Brands {
			if out.Brands[i].BrandID == p.BrandID {
				out.Brands[i].Plan = p
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if hq && office.some {
		// of their stores, as their clicks and numbers are (HQTgData); how
		// often a card was seen is not told apart by store (review 1184f67
		// B50a-5)
		out.Some = true
		err := rowsEach(ctx, a.DB, `SELECT c.plan_id, count(*)::int, (count(*) FILTER (WHERE c.charged AND c.backed_at IS NULL))::int,
				COALESCE(sum(c.price) FILTER (WHERE c.charged AND c.backed_at IS NULL), 0)::bigint
			FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id JOIN branches b ON b.id = p.branch_id
			WHERE `+office.clicks(1)+` AND c.day = (now() AT TIME ZONE b.timezone)::date GROUP BY 1`, []any{office.id()}, func(r pgx.Rows) error {
			var id, spent int64
			var clicks, paid int
			if err := r.Scan(&id, &clicks, &paid, &spent); err != nil {
				return err
			}
			for _, p := range plans {
				if p.ID == id {
					p.Clicks, p.Paid, p.Spent = clicks, paid, spent
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if !hq {
		if err := rowsEach(ctx, a.DB, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE p.branch_id = $1 AND p.chain_brand_id IS NULL AND p.channel <> 'mall'
			ORDER BY p.channel, p.id`, []any{b.ID}, func(r pgx.Rows) error {
			p, err := scanTgPlan(r, false)
			out.Channels = append(out.Channels, p)
			return err
		}); err != nil {
			return nil, err
		}
		// the overview says which bid is under the floor (review 1184f67 F25a-4)
		if err := withTgBids(ctx, a.DB, out.Channels); err != nil {
			return nil, err
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(p.daily_budget), 0)::bigint, COALESCE(min(`+tgLeastBid+`), 0)::bigint
		FROM tg_plans p WHERE p.merchant_id = $1 AND p.currency = $2 AND `+tgSpending, b.MerchantID, b.Currency).Scan(&out.Budgets, &out.Least); err != nil {
		return nil, err
	}
	// the floors of the search and of 到店服务, and C at each (the third batch)
	out.Floors = map[string]*TgFloor{tgNearby: out.Floor}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_refunds WHERE merchant_id = $1 AND currency = $2 AND status = 'asked')`,
		b.MerchantID, b.Currency).Scan(&out.Refunding); err != nil {
		return nil, err
	}
	for _, k := range []string{tgSearch, tgServices, tgChHomes, tgChYp, tgChJobs} {
		if out.Floors[k], err = tgFloorNow(ctx, a.DB, b.CountryCode, k); err != nil {
			return nil, err
		}
	}
	ids := make([]int64, len(plans))
	for i, p := range plans {
		ids[i] = p.ID
	}
	if err := rowsEach(ctx, a.DB, `SELECT r.plan_id, r.kind, r.c FROM tg_rates r WHERE r.plan_id = ANY($1)`,
		[]any{ids}, func(r pgx.Rows) error {
			var plan int64
			var kind string
			var c int
			if err := r.Scan(&plan, &kind, &c); err != nil {
				return err
			}
			for _, p := range plans {
				if p.ID == plan {
					if p.C == nil {
						p.C = map[string]int{}
					}
					p.C[kind] = c
				}
			}
			return nil
		}); err != nil {
		return nil, err
	}
	return out, withTgWords(ctx, a.DB, plans)
}

// TgPlanInput is what the owner sets of a brand's plan.
type TgPlanInput struct {
	Active      bool  `json:"active"`
	DailyBudget int64 `json:"daily_budget"`
	// a bid at each kind of place, 0 for none; the words of the search,
	// each with its own (§7.1, TG16)
	NearbyBid   int64         `json:"nearby_bid"`
	ServicesBid int64         `json:"services_bid"`
	Words       []TgWordInput `json:"words"`
	Hours       [][]string    `json:"hours"`
}

var tgClockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// SaveTgPlan opens or changes a brand's plan (the owner's, TG14): a bid at
// the floor or more, a budget at the country's least or more and at least
// one bid, up to three spans of hours (from before to, in the store's
// time; none: whenever it takes orders). The currency is the store's.
func (a *App) SaveTgPlan(ctx context.Context, user *User, branchID, brandID int64, in TgPlanInput) (*TgPlansPage, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if err := a.saveTgPlan(ctx, user, b, tgPlanOf{brand: brandID}, in); err != nil {
		return nil, err
	}
	return a.MerchantTgPlans(ctx, branchID)
}

// tgPlanOf is whose plan: a brand of a store's own, or a head office
// brand (§18.7).
type tgPlanOf struct{ brand, chain int64 }

// saveTgPlan opens or changes the plan of a brand of the store b's own, or
// of one of its merchant's head office brands, b then the store the head
// office's page is served through: a new plan's store, whose day and
// currency it keeps (the store again when the plan's was closed).
func (a *App) saveTgPlan(ctx context.Context, user *User, b *Branch, of tgPlanOf, in TgPlanInput) error {
	// 竞价推广 off: no plan of the store's own is set going; stopping and
	// the 推广金 stay (F25, GJ7). A head office brand's is the head office's.
	if in.Active && of.chain == 0 {
		if err := needFeature(ctx, a.DB, b.ID, "tg"); err != nil {
			return err
		}
	}
	if in.Hours == nil {
		in.Hours = [][]string{}
	}
	if len(in.Hours) > 3 {
		return ErrValidation("at most three spans of hours")
	}
	for _, h := range in.Hours {
		if len(h) != 2 || !tgClockRe.MatchString(h[0]) || !tgClockRe.MatchString(h[1]) || h[0] >= h[1] {
			return ErrValidation("hours are like 11:00–14:00, the end after the start")
		}
	}
	if in.DailyBudget <= 0 || in.DailyBudget > moneyMax || in.NearbyBid < 0 || in.ServicesBid < 0 {
		return ErrValidation("say a day's budget")
	}
	if len(in.Words) > tgWordsMax {
		return ErrValidation(fmt.Sprintf("at most %d search words", tgWordsMax))
	}
	seen := map[string]bool{}
	for i, w := range in.Words {
		t, ok := tgTerm(w.Term)
		if !ok || w.Bid <= 0 {
			return ErrValidation("a search word is 1 to 40 characters, with a bid")
		}
		if seen[t] {
			return ErrD(http.StatusUnprocessableEntity, "TG_WORD_TWICE", "a search word is there twice", map[string]any{"term": t})
		}
		seen[t] = true
		in.Words[i].Term = t
	}
	if in.NearbyBid == 0 && in.ServicesBid == 0 && len(in.Words) == 0 {
		return ErrValidation("bid at one place at least")
	}
	// each bid at its kind of place's floor, none more than the day's
	// budget; the budget at the most any of them asks for (TG17, TG39). Only
	// the places it bids at need a floor (review bea0966 F25b-18)
	least := int64(0)
	check := func(kind, term string, bid int64) error {
		if bid == 0 {
			return nil
		}
		f, err := tgFloorNow(ctx, a.DB, b.CountryCode, kind)
		if err != nil {
			return err
		}
		if f == nil || f.Currency != b.Currency {
			return ErrD(http.StatusConflict, "TG_NOT_HERE", "the platform has not set this kind of place up in the store's country yet",
				map[string]any{"kind": kind})
		}
		if bid < f.Floor {
			return ErrD(http.StatusUnprocessableEntity, "TG_BID_LOW", "the bid is below the floor",
				map[string]any{"floor": f.Floor, "kind": kind, "term": term})
		}
		if bid > in.DailyBudget {
			return ErrD(http.StatusUnprocessableEntity, "TG_BID_OVER", "a bid is more than the day's budget", map[string]any{"kind": kind, "term": term})
		}
		least = max(least, f.MinDaily)
		return nil
	}
	if err := check(tgNearby, "", in.NearbyBid); err != nil {
		return err
	}
	if err := check(tgServices, "", in.ServicesBid); err != nil {
		return err
	}
	for _, w := range in.Words {
		if err := check(tgSearch, w.Term, w.Bid); err != nil {
			return err
		}
	}
	if in.DailyBudget < least {
		return ErrD(http.StatusUnprocessableEntity, "TG_BUDGET_LOW", "the day's budget is below the least", map[string]any{"least": least})
	}
	hours, _ := json.Marshal(in.Hours)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var was *TgPlan
		if of.chain == 0 {
			var chain bool
			// held, so that two saves of the first plan at once are one after
			// the other: the second changes what the first opened
			err := tx.QueryRow(ctx, `SELECT chain_brand_id IS NOT NULL FROM brands WHERE id = $1 AND branch_id = $2 AND status = 'active' AND delivery
				FOR NO KEY UPDATE`, of.brand, b.ID).Scan(&chain)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if chain {
				return Err(http.StatusConflict, "TG_CHAIN_HQ", "a head office brand's plan is the head office's")
			}
			err = tx.QueryRow(ctx, `SELECT id FROM tg_plans WHERE brand_id = $1 AND channel = 'mall' FOR UPDATE`, of.brand).Scan(&id)
			if err != nil && !isNoRows(err) {
				return err
			}
		} else {
			var mine bool
			err := tx.QueryRow(ctx, `SELECT merchant_id = $2 AND status = 'active' FROM chain_brands WHERE id = $1 FOR NO KEY UPDATE`, of.chain, b.MerchantID).
				Scan(&mine)
			if isNoRows(err) || err == nil && !mine {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `SELECT id FROM tg_plans WHERE chain_brand_id = $1 AND channel = 'mall' FOR UPDATE`, of.chain).Scan(&id)
			if err != nil && !isNoRows(err) {
				return err
			}
		}
		switch {
		case id == 0:
			if err := tx.QueryRow(ctx, `INSERT INTO tg_plans (merchant_id, branch_id, brand_id, chain_brand_id, currency, daily_budget, hours, active,
					created_by, updated_by) VALUES ($1,$2,NULLIF($3, 0),NULLIF($4, 0),$5,$6,$7,$8,$9,$9) RETURNING id`, b.MerchantID, b.ID,
				of.brand, of.chain, b.Currency, in.DailyBudget, hours, in.Active, user.ID).Scan(&id); err != nil {
				return err
			}
		default:
			var err error
			if was, err = scanTgPlan(tx.QueryRow(ctx, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE p.id = $1`, id), false); err != nil {
				return err
			}
			if was.Currency != b.Currency {
				return Err(http.StatusConflict, "TG_CURRENCY", "the store's currency changed: the plan's day was in another")
			}
			// a head office brand's plan whose store was closed keeps the
			// day of the store the head office's page is served through now
			if _, err := tx.Exec(ctx, `UPDATE tg_plans p SET daily_budget = $2, hours = $3, active = $4, updated_by = $5, updated_at = now(),
					branch_id = CASE WHEN p.chain_brand_id IS NOT NULL AND (SELECT deleted_at IS NOT NULL FROM branches WHERE id = p.branch_id)
						THEN $6 ELSE p.branch_id END
				WHERE id = $1`, id, in.DailyBudget, hours, in.Active, user.ID, b.ID); err != nil {
				return err
			}
		}
		for _, x := range []struct {
			kind string
			bid  int64
		}{{tgNearby, in.NearbyBid}, {tgServices, in.ServicesBid}} {
			if x.bid == 0 {
				if _, err := tx.Exec(ctx, `DELETE FROM tg_bids WHERE plan_id = $1 AND kind = $2`, id, x.kind); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO tg_bids (plan_id, kind, term, bid) VALUES ($1, $2, '', $3)
				ON CONFLICT (plan_id, kind, term) DO UPDATE SET bid = EXCLUDED.bid`, id, x.kind, x.bid); err != nil {
				return err
			}
		}
		if err := saveTgWords(ctx, tx, b, id, in.Words); err != nil {
			return err
		}
		if was != nil {
			if err := tgDayGoesOn(ctx, tx, id, was.DailyBudget, in.DailyBudget); err != nil {
				return err
			}
		}
		detail := map[string]any{"brand": of.brand, "active": in.Active, "daily_budget": in.DailyBudget, "nearby_bid": in.NearbyBid,
			"services_bid": in.ServicesBid, "words": in.Words, "hours": in.Hours}
		if was != nil {
			detail["was"] = map[string]any{"active": was.Active, "daily_budget": was.DailyBudget, "nearby_bid": was.NearbyBid,
				"services_bid": was.ServicesBid, "hours": was.Hours}
		}
		if of.chain != 0 {
			delete(detail, "brand")
			detail["chain_brand"] = of.chain
			return hqLog(ctx, tx, b.MerchantID, user.ID, "tg.plan_saved", detail)
		}
		return audit(ctx, tx, b.ID, 0, Actor{Type: "staff", ID: user.ID}, "tg.plan_saved", detail)
	})
}

// tgDayGoesOn lets a plan's day that stopped at its budget go on once the
// budget is higher and what is left of it pays one click at the plan's
// highest bid of those it is shown at (not a word refused or not looked at
// yet: review 1184f67 B50a-4) (TG40, review bea0966 B50a-1): saved again as it was, or
// raised by less than a click, the day stays stopped, or each save would
// put the ad back at its place for one more click nobody pays. The plan's
// bids are saved already.
func tgDayGoesOn(ctx context.Context, tx pgx.Tx, planID, was, budget int64) error {
	if budget <= was {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE tg_day_spend d SET stopped = false FROM tg_plans p JOIN branches b ON b.id = p.branch_id
		WHERE d.plan_id = $1 AND p.id = $1 AND d.day = (now() AT TIME ZONE b.timezone)::date AND d.stopped
			AND d.spent + (SELECT max(x.bid) FROM tg_bids x WHERE x.plan_id = $1 AND x.status = 'ok') <= $2`, planID, budget)
	return err
}

// StopTgPlan turns a brand's plan off: anyone who reads the store's
// 推广 may (a manager stops it, only the owner changes it, TG14).
func (a *App) StopTgPlan(ctx context.Context, user *User, branchID, brandID int64) (*TgPlansPage, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tg_plans SET active = false, updated_by = $3, updated_at = now() WHERE brand_id = $1 AND branch_id = $2
			AND channel = 'mall'`,
			brandID, branchID, user.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: user.ID}, "tg.plan_stopped", map[string]any{"brand": brandID})
	})
	if err != nil {
		return nil, err
	}
	return a.MerchantTgPlans(ctx, branchID)
}

// TgPlanList is the platform's list of plans.
type TgPlanList struct {
	Plans []*TgPlan `json:"plans"`
	More  bool      `json:"more"`
}

// AdminTgPlans lists the plans, the newest first: of a country, a
// merchant, or whose merchant, store or brand is named so.
func (a *App) AdminTgPlans(ctx context.Context, country string, merchantID int64, q string, before int64) (*TgPlanList, error) {
	out := &TgPlanList{Plans: []*TgPlan{}}
	where, args := []string{"true"}, []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if c := strings.ToUpper(strings.TrimSpace(country)); c != "" {
		where = append(where, "b.country_code = "+arg(c))
	}
	if merchantID > 0 {
		where = append(where, "p.merchant_id = "+arg(merchantID))
	}
	if q = strings.TrimSpace(q); q != "" {
		x := arg("%" + likeEscape(q) + "%")
		where = append(where, "(m.name ILIKE "+x+" OR b.name ILIKE "+x+" OR br.name ILIKE "+x+" OR cb.name ILIKE "+x+")")
	}
	if before > 0 {
		where = append(where, "p.id < "+arg(before))
	}
	err := rowsEach(ctx, a.DB, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE `+strings.Join(where, " AND ")+` ORDER BY p.id DESC LIMIT 51`, args,
		func(r pgx.Rows) error {
			p, err := scanTgPlan(r, true)
			if err != nil {
				return err
			}
			out.Plans = append(out.Plans, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(out.Plans) > 50 {
		out.Plans, out.More = out.Plans[:50], true
	}
	if err := withTgBids(ctx, a.DB, out.Plans); err != nil {
		return nil, err
	}
	return out, withTgWords(ctx, a.DB, out.Plans)
}

// withTgBids puts on each plan of a channel of the plaza its bids by kind.
func withTgBids(ctx context.Context, q Querier, plans []*TgPlan) error {
	ids := make([]int64, 0, len(plans))
	byID := map[int64]*TgPlan{}
	for _, p := range plans {
		if p.Channel != "mall" {
			p.Bids = map[string]int64{}
			ids, byID[p.ID] = append(ids, p.ID), p
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return rowsEach(ctx, q, `SELECT plan_id, kind, bid FROM tg_bids WHERE plan_id = ANY($1) AND term = ''`, []any{ids}, func(r pgx.Rows) error {
		var id, bid int64
		var kind string
		if err := r.Scan(&id, &kind, &bid); err != nil {
			return err
		}
		byID[id].Bids[kind] = bid
		return nil
	})
}

// withTgWords puts each plan's search words on it.
func withTgWords(ctx context.Context, q Querier, plans []*TgPlan) error {
	ids := make([]int64, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	words, err := tgWords(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, p := range plans {
		if w := words[p.ID]; w != nil {
			p.Words = w
		}
	}
	return nil
}

// PauseTgPlan pauses a plan, with why the merchant reads; the platform
// never changes a plan's bid, budget or hours (TG52). note "" resumes it.
func (a *App) PauseTgPlan(ctx context.Context, actor AdminActor, id int64, pause bool, note string) (*TgPlan, error) {
	note = strings.TrimSpace(note)
	if pause && (len([]rune(note)) < 2 || len([]rune(note)) > 200) {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	var out *TgPlan
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		if pause {
			tag, err = tx.Exec(ctx, `UPDATE tg_plans SET paused_by = $2, paused_at = now(), pause_note = $3 WHERE id = $1`, id, actor.ID, note)
		} else {
			tag, err = tx.Exec(ctx, `UPDATE tg_plans SET paused_by = NULL, paused_at = NULL, pause_note = '' WHERE id = $1`, id)
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		action := "tg.plan_paused"
		if !pause {
			action = "tg.plan_resumed"
		}
		if err := adminAudit(ctx, tx, actor, action, "tg_plan", id, map[string]any{"note": note}); err != nil {
			return err
		}
		out, err = scanTgPlan(tx.QueryRow(ctx, `SELECT `+tgPlanCols+tgPlanFrom+` WHERE p.id = $1`, id), true)
		return err
	})
	return out, err
}

// ---- the auction ----

// MallAd is what an ad's card carries besides the store's: the token a
// click and a showing come back with (TG27, TG32), and where the store
// paid to be, for "why you see this ad" (TG9): the kind of place and, in
// a search, the word it bought.
type MallAd struct {
	Token string `json:"token"`
	Kind  string `json:"kind"`
	Term  string `json:"term,omitempty"`
}

// tgCard is what the token of an ad's card says: what the auction knew
// when it was shown, sealed, so that a click pays what was set then and
// nobody who opens the mall reads what a store bids (brian 2026-12-28,
// review bea0966 B50a-5).
type tgCard struct {
	Plan     int64  `json:"p"`
	Merchant int64  `json:"m"`
	Branch   int64  `json:"s"`
	Brand    int64  `json:"b"`
	Currency string `json:"cu"`
	Kind     string `json:"k"`
	Term     string `json:"t,omitempty"`
	Slot     int    `json:"sl"`
	Bid      int64  `json:"bid"`
	E        int    `json:"e"`
	C        int    `json:"c"`
	R        int    `json:"r"`
	Q        int    `json:"q"`
	Next     int64  `json:"nx,omitempty"`
	Floor    int64  `json:"f"`
	Price    int64  `json:"pr"`
	Shown    int64  `json:"at"`
	Nonce    string `json:"n"`
	// a listing's of the plaza (docs/LISTING_ADS_DESIGN.md): its channel,
	// what it is and which; none of the mall's
	Ch string `json:"ch,omitempty"`
	Tk string `json:"tk,omitempty"`
	Ti int64  `json:"ti,omitempty"`
	// a person's 推一推 (tg_boost.go): its id and the person; no plan,
	// merchant, store or brand
	Boost  int64 `json:"bo,omitempty"`
	Person int64 `json:"pe,omitempty"`
}

func (a *App) tgSign(c tgCard) string {
	body, _ := json.Marshal(c)
	seal := a.tgSeal()
	n := make([]byte, seal.NonceSize())
	_, _ = rand.Read(n)
	return base64.RawURLEncoding.EncodeToString(seal.Seal(n, n, body, nil))
}

// tgSeal seals the cards' tokens (AES-256-GCM), with a key of their own
// made of the server's secret.
func (a *App) tgSeal() cipher.AEAD {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("tg-card-key"))
	block, err := aes.NewCipher(m.Sum(nil))
	if err != nil {
		panic(err) // the key is 32 bytes
	}
	seal, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return seal
}

// tgRead opens a card's token: sealed here, not changed.
func (a *App) tgRead(token string) (*tgCard, bool) {
	if len(token) > 2000 {
		return nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, false
	}
	seal := a.tgSeal()
	if len(b) < seal.NonceSize() {
		return nil, false
	}
	body, err := seal.Open(nil, b[:seal.NonceSize()], b[seal.NonceSize():], nil)
	if err != nil {
		return nil, false
	}
	var c tgCard
	// a store's plan's, or a person's 推一推's (docs/LISTING_ADS_DESIGN.md §9.2)
	if json.Unmarshal(body, &c) != nil || c.Plan <= 0 && (c.Boost <= 0 || c.Person <= 0) || c.Plan > 0 && c.Boost > 0 || c.Nonce == "" ||
		c.Price <= 0 {
		return nil, false
	}
	return &c, true
}

func tgNonce() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// tgBidder is a plan in an auction.
type tgBidder struct {
	plan, merchant, branch, brand int64
	currency, term                string
	bid                           int64
	e, c, r, q                    int
	score                         int64
	distance                      int
	spot                          int // its spot in the auction
	card                          int // the card's place in the natural list; -1: not in it
	// a person's 推一推: its id and the person (merchant is then minus the
	// person, a promoter of its own in the auction, TG88)
	boost, customer int64
}

// inHours says whether the time (the store's) is in one of a plan's spans
// of hours; no spans, always.
func inHours(hours [][]string, clock string) bool {
	if len(hours) == 0 {
		return true
	}
	for _, h := range hours {
		if len(h) == 2 && clock >= h[0] && clock < h[1] {
			return true
		}
	}
	return false
}

// tgSpot is a card of a list that may take a place for an ad: its brand,
// where it is in the list (card; -1: not in it, a store a search word
// brings, extra being its place among those), its score, how far it is,
// and R at this kind of place.
type tgSpot struct {
	brand int64
	// chain: the card is an outlet of this head office brand, whose plan
	// bids for it (§18.7); branch: the card's store
	chain, branch int64
	currency      string
	card          int
	extra         int
	rating        *float64
	made          bool
	distance      int
	r             int
}

// tgAuctionIn is one auction: a country and a kind of place, the words
// typed in a search (as words are kept, tgTerm), how many cards of the
// list may hold places (its first n), the places and who may bid.
type tgAuctionIn struct {
	country, kind string
	query         string
	n             int
	slots         []int
	spots         []tgSpot
}

// tgWon is a place won: the spot, its place, its card's token.
type tgWon struct {
	spot, slot int
	ad         *MallAd
}

// tgAuction holds an auction (§7.4, §7.5): the plans of the brands of the
// spots that have a bid at this kind of place (in a search, for one of
// their words the words typed hold, TG18), are on, in their hours, with
// room in the day and the money for one click at the bid, whose stores
// may show (E) and whose scores reach the floor; best first, placed by
// tgPlace, each winner's price set and signed into its card's token.
func (a *App) tgAuction(ctx context.Context, in tgAuctionIn) ([]tgWon, error) {
	if len(in.slots) == 0 || len(in.spots) == 0 {
		return nil, nil
	}
	if on, err := tgOn(ctx, a.DB, in.country); err != nil || !on {
		return nil, err
	}
	floor, err := tgFloorNow(ctx, a.DB, in.country, in.kind)
	if err != nil || floor == nil {
		return nil, err
	}
	at := map[int64]int{}      // a brand of a store's own → its spot
	chainAt := map[int64]int{} // a head office brand → its first spot (§18.7)
	var brands, chains []int64
	for i, sp := range in.spots {
		if sp.currency != floor.Currency {
			continue
		}
		if sp.chain != 0 {
			if _, ok := chainAt[sp.chain]; !ok {
				chainAt[sp.chain] = i
				chains = append(chains, sp.chain)
			}
			continue
		}
		if _, ok := at[sp.brand]; ok {
			continue
		}
		at[sp.brand] = i
		brands = append(brands, sp.brand)
	}
	if len(brands) == 0 && len(chains) == 0 {
		return nil, nil
	}
	byPlan := map[int64]int{} // a plan's place in bidders: a search's best word
	var bidders []tgBidder
	avail := map[int64]int64{} // merchant → its 推广金 available
	err = rowsEach(ctx, a.DB, `SELECT p.id, p.merchant_id, p.branch_id, COALESCE(p.brand_id, 0), COALESCE(p.chain_brand_id, 0), p.currency,
			p.daily_budget, p.hours, x.bid, x.term,
			COALESCE(d.spent, 0), COALESCE(d.stopped, false), to_char(now() AT TIME ZONE b.timezone, 'HH24:MI'), COALESCE(rt.c, 100)
		FROM tg_plans p JOIN tg_bids x ON x.plan_id = p.id AND x.kind = $3 AND x.status = 'ok'
			AND (($4 = '' AND x.term = '') OR ($4 <> '' AND x.term <> ''
				AND (strpos($4, x.term) > 0 OR EXISTS (SELECT 1 FROM unnest(x.alias) al WHERE strpos($4, al) > 0))))
		JOIN branches b ON b.id = p.branch_id
		LEFT JOIN tg_day_spend d ON d.plan_id = p.id AND d.day = (now() AT TIME ZONE b.timezone)::date
		LEFT JOIN tg_rates rt ON rt.plan_id = p.id AND rt.kind = $3
		WHERE (p.brand_id = ANY($1) OR p.chain_brand_id = ANY($5)) AND p.channel = 'mall' AND p.active AND p.paused_at IS NULL AND p.currency = $2
			AND NOT tg_blocked(p.merchant_id)
			AND NOT EXISTS (SELECT 1 FROM tg_refunds r WHERE r.merchant_id = p.merchant_id AND r.currency = p.currency AND r.status = 'asked')`,
		[]any{brands, floor.Currency, in.kind, in.query, chains},
		func(r pgx.Rows) error {
			var t tgBidder
			var chain, budget, spent int64
			var stopped bool
			var hours []byte
			var clock string
			if err := r.Scan(&t.plan, &t.merchant, &t.branch, &t.brand, &chain, &t.currency, &budget, &hours, &t.bid, &t.term, &spent, &stopped,
				&clock, &t.c); err != nil {
				return err
			}
			k := at[t.brand]
			if chain != 0 { // the outlet's card: its brand and store (TG8)
				k = chainAt[chain]
				t.brand, t.branch = in.spots[k].brand, in.spots[k].branch
			}
			var hs [][]string
			if json.Unmarshal(hours, &hs) != nil || !inHours(hs, clock) {
				return nil
			}
			// the day has room for a click at the floor at least, and the
			// bid is at the floor (TG17, TG40)
			if stopped || spent+floor.Floor > budget || t.bid < floor.Floor {
				return nil
			}
			sp := in.spots[k]
			rating, made := 0.0, true // no score at all: as a made-up one
			if sp.rating != nil {
				rating, made = *sp.rating, sp.made
			}
			e, ok := pricing.TgExperience(rating, made)
			if !ok {
				return nil
			}
			t.spot, t.card, t.distance = k, sp.card, sp.distance
			t.e, t.r = e, sp.r
			t.q = pricing.TgQuality(t.e, t.c, t.r)
			t.score = pricing.TgScore(t.bid, t.q)
			if t.score < floor.Floor*100 { // TG25
				return nil
			}
			// a search's words: the plan bids with its best one the
			// words typed hold (the highest bid, then the longest word)
			if k, ok := byPlan[t.plan]; ok {
				was := bidders[k]
				if was.bid > t.bid || (was.bid == t.bid && len([]rune(was.term)) >= len([]rune(t.term))) {
					return nil
				}
				bidders[k] = t
				return nil
			}
			byPlan[t.plan] = len(bidders)
			bidders = append(bidders, t)
			avail[t.merchant] = 0
			return nil
		})
	if err != nil || len(bidders) == 0 {
		return nil, err
	}
	// the 推广金 pays one click at the bid at least (TG42)
	ms := make([]int64, 0, len(avail))
	for m := range avail {
		ms = append(ms, m)
	}
	err = rowsEach(ctx, a.DB, `SELECT w.merchant_id, w.balance - COALESCE((SELECT sum(c.price) FROM tg_clicks c WHERE c.merchant_id = w.merchant_id
			AND c.currency = w.currency AND c.charged AND c.journal_id IS NULL AND c.backed_at IS NULL), 0)
		FROM wallet_accounts w WHERE w.kind = 'tg_balance' AND w.merchant_id = ANY($1) AND w.currency = $2`, []any{ms, floor.Currency},
		func(r pgx.Rows) error {
			var m, v int64
			if err := r.Scan(&m, &v); err != nil {
				return err
			}
			avail[m] += v
			return nil
		})
	if err != nil {
		return nil, err
	}
	bidders = slices.DeleteFunc(bidders, func(t tgBidder) bool { return avail[t.merchant] < t.bid })
	// by score; the same score: the nearer, then the plan opened first (§7.4)
	sort.SliceStable(bidders, func(i, j int) bool {
		x, y := bidders[i], bidders[j]
		if x.score != y.score {
			return x.score > y.score
		}
		if x.distance != y.distance {
			return x.distance < y.distance
		}
		return x.plan < y.plan
	})
	shownAt := time.Now().Unix()
	var out []tgWon
	for _, w := range tgPlace(bidders, in.n, in.slots) {
		t := bidders[w.bidder]
		var next int64
		if w.next >= 0 {
			next = bidders[w.next].score
		}
		price := pricing.TgPrice(next, t.q, t.bid, floor.Floor)
		out = append(out, tgWon{spot: t.spot, slot: w.slot, ad: &MallAd{Token: a.tgSign(tgCard{Plan: t.plan, Merchant: t.merchant,
			Branch: t.branch, Brand: t.brand, Currency: t.currency, Kind: in.kind, Term: t.term, Slot: w.slot, Bid: t.bid, E: t.e, C: t.c,
			R: t.r, Q: t.q, Next: next, Floor: floor.Floor, Price: price, Shown: shownAt, Nonce: tgNonce()}), Kind: in.kind, Term: t.term}})
	}
	return out, nil
}

// tgMerge puts the cards that won at their places in a list whose first n
// cards may hold them: a winner of the list leaves where it was (used), a
// store a search word brought comes in. The places are never past n, so
// the cards before each place are always there.
func tgMerge[T any](cards []T, n int, won map[int]T, used map[int]bool) []T {
	head := n - len(used) + len(won)
	out := make([]T, 0, len(cards)-len(used)+len(won))
	i := 0
	for len(out) < head {
		if c, ok := won[len(out)+1]; ok {
			out = append(out, c)
			continue
		}
		for i < n && used[i] {
			i++
		}
		if i >= n {
			break
		}
		out = append(out, cards[i])
		i++
	}
	return append(out, cards[n:]...)
}

// tgAds holds the auction of a list of the stores near a customer (in the
// order 综合) and puts the winners at the places for ads, each card once.
// cards are the list as it would be without ads: the ones that deliver
// first, those that do not after; page is how many it shows (0: all).
func (a *App) tgAds(ctx context.Context, country string, cards []MallStore, page int) ([]MallStore, error) {
	n := 0
	for n < len(cards) && !cards[n].NoDelivery {
		n++
	}
	shown := n
	if page > 0 && shown > page {
		shown = page
	}
	in := tgAuctionIn{country: country, kind: tgNearby, n: n, slots: tgSlots(shown)}
	if len(in.slots) == 0 {
		return cards, nil
	}
	for i := 0; i < n; i++ {
		if sp, ok := mallSpot(&cards[i], i); ok {
			sp.r = pricing.TgReachNearby(sp.distance)
			in.spots = append(in.spots, sp)
		}
	}
	won, err := a.tgAuction(ctx, in)
	if err != nil || len(won) == 0 {
		return cards, err
	}
	ads, used := map[int]MallStore{}, map[int]bool{}
	for _, w := range won {
		sp := in.spots[w.spot]
		card := cards[sp.card]
		card.Ad = w.ad
		ads[w.slot] = card
		used[sp.card] = true
	}
	return tgMerge(cards, n, ads, used), nil
}

// mallSpot is a store's card as a spot of an auction, when it may take a
// place: delivering there and taking orders now (TG12). An outlet of a head
// office brand is the head office's plan's spot (§18.7).
func mallSpot(s *MallStore, card int) (tgSpot, bool) {
	if s.brand == nil || s.Status != "open" || s.Delivery == nil {
		return tgSpot{}, false
	}
	sp := tgSpot{brand: s.brand.ID, branch: s.brand.BranchID, currency: s.Currency, card: card, extra: -1, rating: s.Rating, made: s.RatingDefault}
	if s.brand.ChainBrandID != nil {
		sp.chain = *s.brand.ChainBrandID
	}
	if s.DistanceM != nil {
		sp.distance = *s.DistanceM
	}
	return sp, true
}

// tgWin is a bidder put at a place, and who was next after it (-1: none).
type tgWin struct{ bidder, slot, next int }

// tgPlace puts the bidders (best first) at the places of a list of n
// cards (TG6, TG7, TG26, TG56): place by place, the best bidder left whose
// card is not already at the place or ahead of it takes it, its card
// leaving where it was; one already there or ahead is passed over and
// stays as it is. Each winner's next is the first bidder after it that was
// not passed over, of another merchant (whether or not it won a place);
// the bidders left once the last place is taken are looked at against that
// place too, so that a card already there or ahead of it raises nobody's
// price (review bea0966 B50a-3).
func tgPlace(bidders []tgBidder, n int, slots []int) []tgWin {
	passed := make([]bool, len(bidders))
	taken := map[int]bool{} // natural cards that went to a place
	var won []tgWin
	b := 0
	for k, slot := range slots {
		// the natural cards before the place, the places before it taken
		// by winners: which cards are ahead of it, and which comes at it
		ahead := map[int]bool{}
		pos, i := 0, 0
		for pos < slot-1 && i < n {
			if isPlace(slot, won, pos+1) {
				pos++
				continue
			}
			if !taken[i] {
				ahead[i] = true
				pos++
			}
			i++
		}
		for i < n && taken[i] {
			i++
		}
		head := -1
		if i < n {
			head = i
		}
		inFront := func(t tgBidder) bool { return t.card >= 0 && (ahead[t.card] || t.card == head) }
		for b < len(bidders) {
			t := bidders[b]
			if inFront(t) {
				passed[b] = true
				b++
				continue
			}
			won = append(won, tgWin{bidder: b, slot: slot, next: -1})
			if t.card >= 0 {
				taken[t.card] = true
			}
			b++
			break
		}
		if k == len(slots)-1 {
			for ; b < len(bidders); b++ {
				passed[b] = inFront(bidders[b])
			}
		}
	}
	for k := range won {
		me := bidders[won[k].bidder]
		for j := won[k].bidder + 1; j < len(bidders); j++ {
			if !passed[j] && bidders[j].merchant != me.merchant {
				won[k].next = j
				break
			}
		}
	}
	return won
}

// isPlace says whether a place before slot went to a winner.
func isPlace(slot int, won []tgWin, pos int) bool {
	for _, w := range won {
		if w.slot == pos && pos < slot {
			return true
		}
	}
	return false
}

// ---- clicks ----

// TgClickInput is a click on an ad's card: its token, and who clicked: a
// customer signed in, or the browser's own random mark (deviceID); the
// network it came from; a staff sign-in in the same browser.
type TgClickInput struct {
	Token      string `json:"token"`
	Device     string `json:"device"`
	CustomerID int64  `json:"-"`
	StaffID    int64  `json:"-"`
	IP         string `json:"-"`
}

// TgClickResult says whether the click was counted at all (a new, good
// token) and whether it was paid for.
type TgClickResult struct {
	Counted bool `json:"counted"`
	Charged bool `json:"charged"`
}

var tgDeviceRe = regexp.MustCompile(`^[0-9a-zA-Z_-]{8,64}$`)

func (a *App) tgHash(kind, v string) string {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("tg-" + kind + ":" + v))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

// tgNet is the network a click, a show or a report came from, as it is
// kept: an IPv6 one by its line (/64), or each address its holder picks
// would be another network (review bea0966 B50a-20).
func (a *App) tgNet(ip string) string {
	if ip == "" {
		return ""
	}
	return a.tgHash("net", addrLine(ip))
}

var errTgAgain = errors.New("this card's click was counted already")

// ClickTgAd counts a click on an ad's card when the store's page opened
// from it (TG31): a token of this server, not older than 30 minutes, once.
// It is paid for at the price the token says, out of the day's budget and
// the 推广金, unless it does not count: the same person on the same brand
// within 24 hours (TG34), the merchant's own people (TG35), too many clicks
// of the person in a minute or of the network in ten (TG36), the person's
// 10 paid clicks of the day spent (TG37), the plan or ads off since, the
// day's budget (TG40, which stops the plan for the day) or the 推广金
// short. Each such click is kept with why.
func (a *App) ClickTgAd(ctx context.Context, in TgClickInput) (*TgClickResult, error) {
	out := &TgClickResult{}
	c, ok := a.tgRead(in.Token)
	if !ok || time.Since(time.Unix(c.Shown, 0)) > tgTokenLife || time.Unix(c.Shown, 0).After(time.Now().Add(time.Minute)) {
		return out, nil
	}
	var viewer string
	switch {
	case in.CustomerID > 0:
		viewer = a.tgHash("viewer", fmt.Sprintf("c%d", in.CustomerID))
	case tgDeviceRe.MatchString(in.Device):
		viewer = a.tgHash("viewer", "d"+in.Device)
	default:
		return nil, ErrValidation("which browser it is (device) is needed")
	}
	net := a.tgNet(in.IP)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var seen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_clicks WHERE nonce = $1) OR EXISTS (SELECT 1 FROM tgc_clicks WHERE nonce = $1)`,
			c.Nonce).Scan(&seen); err != nil || seen {
			return err
		}
		if c.Boost > 0 {
			return a.clickTgcAd(ctx, tx, c, viewer, net, in, out) // a person's 推一推
		}
		var tz, country string
		var budget int64
		var on bool
		// on: the plan as it was, the store still in the mall as far as the
		// merchant goes (stopped for its fees: no ads, no charge, TG15), and
		// no 推广金 asked back meanwhile (its plans stop for it, TG47)
		// a head office brand's plan: the card an outlet of the brand still,
		// the outlet's store not closed (§18.7); the store the plan was
		// opened through may be closed since, its day is kept all the same
		err := tx.QueryRow(ctx, `SELECT b.timezone, b.country_code, p.daily_budget, p.active AND p.paused_at IS NULL AND p.merchant_id = $2
				AND (p.brand_id = $3 OR p.chain_brand_id = (SELECT chain_brand_id FROM brands WHERE id = $3 AND branch_id = $5))
				AND NOT EXISTS (SELECT 1 FROM branches x WHERE x.id = $5 AND x.deleted_at IS NOT NULL)
				AND p.currency = $4 AND (b.deleted_at IS NULL OR p.chain_brand_id IS NOT NULL) AND m.deleted_at IS NULL AND m.status = 'active'
				AND fee_locked(m.id) IS NULL AND NOT tg_blocked(m.id) AND NOT EXISTS (SELECT 1 FROM tg_refunds r WHERE r.merchant_id = p.merchant_id
					AND r.currency = p.currency AND r.status = 'asked')
			FROM tg_plans p JOIN branches b ON b.id = p.branch_id JOIN merchants m ON m.id = p.merchant_id WHERE p.id = $1 AND p.channel = $6`,
			c.Plan, c.Merchant, c.Brand, c.Currency, c.Branch, cmp.Or(c.Ch, "mall")).
			Scan(&tz, &country, &budget, &on)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		if on && c.Ch != "" {
			// a listing's: its channel on there (TG73)
			if on, err = tgChannelOn(ctx, tx, country, c.Ch); err != nil {
				return err
			}
		} else if on {
			if on, err = tgOn(ctx, tx, country); err != nil {
				return err
			}
		}
		reason := ""
		if !on {
			reason = "off"
		}
		var staff bool
		if reason == "" {
			// at a store of it or at its head office (its finance has no role
			// at a store)
			err := tx.QueryRow(ctx, `WITH who AS (SELECT $2::bigint AS id UNION SELECT u.id FROM users u JOIN customers cu ON cu.phone = u.phone
						WHERE cu.id = $3 AND u.phone <> '')
				SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
						WHERE b.merchant_id = $1 AND r.user_id IN (SELECT id FROM who))
					OR EXISTS (SELECT 1 FROM merchant_roles r WHERE r.merchant_id = $1 AND r.user_id IN (SELECT id FROM who))`,
				c.Merchant, in.StaffID, in.CustomerID).Scan(&staff)
			if err != nil {
				return err
			}
			if staff {
				reason = "staff"
			}
		}
		if reason == "" {
			var again bool
			var minute, day, netTen int
			// again: of the mall the same brand or plan, of a listing the
			// same listing, within 24 hours (TG34, TG90)
			err := tx.QueryRow(ctx, `SELECT
					EXISTS (SELECT 1 FROM tg_clicks WHERE viewer = $1 AND created_at > now() - interval '24 hours'
						AND (($5 = '' AND channel = 'mall' AND (brand_id = $2 OR plan_id = $4)) OR ($5 <> '' AND target_kind = $5 AND target_id = $6))),
					(SELECT count(*) FROM tg_clicks WHERE viewer = $1 AND created_at > now() - interval '1 minute')
						+ (SELECT count(*) FROM tgc_clicks WHERE viewer = $1 AND created_at > now() - interval '1 minute'),
					(SELECT count(*) FROM tg_clicks WHERE viewer = $1 AND charged AND created_at > now() - interval '24 hours')
						+ (SELECT count(*) FROM tgc_clicks WHERE viewer = $1 AND charged AND created_at > now() - interval '24 hours'),
					(SELECT count(*) FROM tg_clicks WHERE $3 <> '' AND net = $3 AND created_at > now() - interval '10 minutes')
						+ (SELECT count(*) FROM tgc_clicks WHERE $3 <> '' AND net = $3 AND created_at > now() - interval '10 minutes')`,
				viewer, c.Brand, net, c.Plan, c.Tk, c.Ti).Scan(&again, &minute, &day, &netTen)
			if err != nil {
				return err
			}
			switch {
			case again:
				reason = "again"
			case minute >= tgViewerMinute:
				reason = "fast"
			case netTen >= tgNetTen:
				reason = "net"
			case day >= tgViewerDay:
				reason = "day_cap"
			}
		}
		var spent int64
		var dayStr string
		if err := tx.QueryRow(ctx, `SELECT (now() AT TIME ZONE $1)::date::text`, tz).Scan(&dayStr); err != nil {
			return err
		}
		if reason == "" {
			// the day's budget, held (TG40)
			if _, err := tx.Exec(ctx, `INSERT INTO tg_day_spend (plan_id, day) VALUES ($1, $2::date) ON CONFLICT DO NOTHING`, c.Plan, dayStr); err != nil {
				return err
			}
			var stopped bool
			if err := tx.QueryRow(ctx, `SELECT spent, stopped FROM tg_day_spend WHERE plan_id = $1 AND day = $2::date FOR UPDATE`, c.Plan, dayStr).
				Scan(&spent, &stopped); err != nil {
				return err
			}
			if stopped || spent+c.Price > budget {
				reason = "budget"
				if !stopped {
					if _, err := tx.Exec(ctx, `UPDATE tg_day_spend SET stopped = true WHERE plan_id = $1 AND day = $2::date`, c.Plan, dayStr); err != nil {
						return err
					}
				}
			}
		}
		if reason == "" {
			// the 推广金, held as when anything else takes from it
			bal, err := bookAccount(ctx, tx, acctTgBalance, c.Branch, c.Merchant, 0, c.Currency)
			if err != nil {
				return err
			}
			// asked back while this click waited for it: what is asked stays
			// there (TG47)
			var asked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tg_refunds WHERE merchant_id = $1 AND currency = $2 AND status = 'asked')`,
				c.Merchant, c.Currency).Scan(&asked); err != nil {
				return err
			}
			avail, err := tgAvailable(ctx, tx, bal, c.Merchant, c.Currency)
			if err != nil {
				return err
			}
			if asked {
				reason = "off"
			} else if avail < c.Price {
				reason = "short"
			}
		}
		charged := reason == ""
		var next *int64
		if c.Next > 0 {
			next = &c.Next
		}
		var budgetAt, spentBefore *int64
		if charged {
			budgetAt, spentBefore = &budget, &spent
		}
		var id int64
		var target *int64
		if c.Ti != 0 {
			target = &c.Ti
		}
		err = tx.QueryRow(ctx, `INSERT INTO tg_clicks (plan_id, merchant_id, branch_id, brand_id, currency, kind, term, slot, bid, q_e, q_c, q_r,
				quality, next_score, floor, price, charged, reason, budget, spent_before, day, viewer, net, nonce, shown_at, channel, target_kind, target_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21::date,$22,$23,$24,$25,$26,$27,$28)
			ON CONFLICT (nonce) DO NOTHING RETURNING id`, c.Plan, c.Merchant, c.Branch, c.Brand, c.Currency, c.Kind, c.Term, c.Slot, c.Bid,
			c.E, c.C, c.R, c.Q, next, c.Floor, c.Price, charged, reason, budgetAt, spentBefore, dayStr, viewer, net, c.Nonce,
			time.Unix(c.Shown, 0), cmp.Or(c.Ch, "mall"), c.Tk, target).Scan(&id)
		if isNoRows(err) {
			return errTgAgain // counted by another call at the same moment: what this one did goes
		} else if err != nil {
			return err
		}
		if charged {
			if _, err := tx.Exec(ctx, `UPDATE tg_day_spend SET spent = spent + $3, clicks = clicks + 1 WHERE plan_id = $1 AND day = $2::date`,
				c.Plan, dayStr, c.Price); err != nil {
				return err
			}
		}
		out.Counted, out.Charged = true, charged
		return nil
	})
	if errors.Is(err, errTgAgain) {
		return &TgClickResult{}, nil
	}
	return out, err
}

// TgShowsInput is the ads' cards a browser saw (half of the card on the
// screen for a second, once a card).
type TgShowsInput struct {
	Tokens []string `json:"tokens"`
	IP     string   `json:"-"`
}

// Anyone may ask for the list again and again and say they saw what it
// shows: of one network, a plan's (a 推一推's) cards seen count this often
// in ten minutes and in a day, or a rival makes its click rate C as low as
// they like (review bea0966 B50a-15).
const (
	tgShowsNetTen = 20
	tgShowsNetDay = 200
)

// SeeTgAds counts the cards seen, once a card (its nonce), for the day of
// the store, up to so many a network.
func (a *App) SeeTgAds(ctx context.Context, in TgShowsInput) (int, error) {
	net := a.tgNet(in.IP)
	if len(in.Tokens) > tgShowsMax {
		in.Tokens = in.Tokens[:tgShowsMax]
	}
	n := 0
	for _, t := range in.Tokens {
		c, ok := a.tgRead(t)
		if !ok || time.Since(time.Unix(c.Shown, 0)) > tgTokenLife {
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			ad := cmp.Or(c.Plan, -c.Boost)
			tag, err := tx.Exec(ctx, `INSERT INTO tg_seen (nonce, ad, net) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, c.Nonce, ad, net)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if net != "" {
				var ten, day int
				if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE seen_at > now() - interval '10 minutes'), count(*) FROM tg_seen
					WHERE net = $1 AND ad = $2 AND seen_at > now() - interval '24 hours'`, net, ad).Scan(&ten, &day); err != nil {
					return err
				}
				if ten > tgShowsNetTen || day > tgShowsNetDay {
					return nil
				}
			}
			if c.Boost > 0 {
				// a person's 推一推
				if ok, err := seeTgcAd(ctx, tx, c); err != nil || !ok {
					return err
				}
				n++
				return nil
			}
			tag, err = tx.Exec(ctx, `INSERT INTO tg_shows (plan_id, kind, term, day, shows)
				SELECT p.id, $2, $3, (now() AT TIME ZONE b.timezone)::date, 1 FROM tg_plans p JOIN branches b ON b.id = p.branch_id WHERE p.id = $1
				ON CONFLICT (plan_id, kind, term, day) DO UPDATE SET shows = tg_shows.shows + 1`, c.Plan, c.Kind, c.Term)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			if c.Ti == 0 {
				return nil
			}
			// a listing's, for its C (TG85)
			_, err = tx.Exec(ctx, `INSERT INTO tg_item_shows (target_kind, target_id, day, shows)
				SELECT $2, $3, (now() AT TIME ZONE b.timezone)::date, 1 FROM tg_plans p JOIN branches b ON b.id = p.branch_id WHERE p.id = $1
				ON CONFLICT (target_kind, target_id, day) DO UPDATE SET shows = tg_item_shows.shows + 1`, c.Plan, c.Tk, c.Ti)
			return err
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// TgClick is a click as the merchant reads it (TG29): what the auction
// knew and what it cost, never who clicked.
type TgClick struct {
	ID        int64  `json:"id"`
	PlanID    int64  `json:"plan_id"`
	BrandID   int64  `json:"brand_id"`
	BrandName string `json:"brand_name"`
	BranchID  int64  `json:"branch_id"`
	// Store: the card's store (an outlet's, on the head office's page)
	Store    string `json:"store"`
	Merchant string `json:"merchant_name,omitempty"`
	Currency string `json:"currency"`
	Kind     string `json:"kind"`
	Term     string `json:"term"`
	// Channel: mall, homes, yp or jobs; a listing's ad (TG90), which
	// listing, its number to open it by and title (none when gone)
	Channel    string     `json:"channel"`
	TargetKind string     `json:"target_kind,omitempty"`
	TargetID   int64      `json:"target_id,omitempty"`
	Ref        string     `json:"ref,omitempty"`
	Item       string     `json:"item,omitempty"`
	Slot       int        `json:"slot"`
	Bid        int64      `json:"bid"`
	E          int        `json:"e"`
	C          int        `json:"c"`
	R          int        `json:"r"`
	Quality    int        `json:"quality"`
	NextScore  *int64     `json:"next_score"`
	Floor      int64      `json:"floor"`
	Price      int64      `json:"price"`
	Charged    bool       `json:"charged"`
	Reason     string     `json:"reason"`
	Booked     bool       `json:"booked"`
	BackedAt   *time.Time `json:"backed_at,omitempty"`
	BackNote   string     `json:"back_note"`
	Day        string     `json:"day"`
	At         time.Time  `json:"at"`
	// the platform's: the person's and the network's hashes, to look for
	// their other clicks (gone after 13 months, TG59)
	Viewer string `json:"viewer,omitempty"`
	Net    string `json:"net,omitempty"`
	// Appeal: the merchant's appeal of it (TG38); CanAppeal: paid, not
	// given back, not appealed, within 30 days
	Appeal    *TgAppealOf `json:"appeal,omitempty"`
	CanAppeal bool        `json:"can_appeal"`
}

// TgAppealOf is a click's appeal as its list shows it.
type TgAppealOf struct {
	ID        int64      `json:"id"`
	Status    string     `json:"status"`
	Note      string     `json:"note"`
	Answer    string     `json:"answer"`
	At        time.Time  `json:"at"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
}

// TgClickList is a page of clicks.
type TgClickList struct {
	Clicks []TgClick `json:"clicks"`
	More   bool      `json:"more"`
	// All and Paid: how many there are of the brand and day asked for, and
	// how many of them are charged and not given back; to a merchant
	All  int `json:"all"`
	Paid int `json:"paid"`
}

func (a *App) tgClicks(ctx context.Context, platform bool, where string, args []any) (*TgClickList, error) {
	out := &TgClickList{Clicks: []TgClick{}}
	err := rowsEach(ctx, a.DB, `SELECT c.id, c.plan_id, c.brand_id, br.name, c.branch_id, bb.name, m.name, c.currency, c.kind, c.term, c.slot, c.bid,
			c.q_e, c.q_c, c.q_r, c.quality, c.next_score, c.floor, c.price, c.charged, c.reason, c.journal_id IS NOT NULL, c.backed_at,
			c.back_note, c.day::text, c.created_at, c.viewer, c.net, c.channel, c.target_kind, COALESCE(c.target_id, 0),
			ap.id, COALESCE(ap.status, ''), COALESCE(ap.note, ''), COALESCE(ap.answer, ''), ap.created_at, ap.decided_at,
			c.charged AND c.backed_at IS NULL AND ap.id IS NULL AND c.created_at > now() - $`+fmt.Sprint(len(args)+1)+`::interval
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id JOIN brands br ON br.id = c.brand_id JOIN branches bb ON bb.id = c.branch_id
			JOIN merchants m ON m.id = c.merchant_id LEFT JOIN tg_appeals ap ON ap.click_id = c.id
		WHERE `+where+` ORDER BY c.id DESC LIMIT 101`, append(args, fmt.Sprintf("%d days", tgAppealDays)), func(r pgx.Rows) error {
		var x TgClick
		var apID *int64
		var ap TgAppealOf
		var apAt *time.Time
		if err := r.Scan(&x.ID, &x.PlanID, &x.BrandID, &x.BrandName, &x.BranchID, &x.Store, &x.Merchant, &x.Currency, &x.Kind, &x.Term, &x.Slot, &x.Bid,
			&x.E, &x.C, &x.R, &x.Quality, &x.NextScore, &x.Floor, &x.Price, &x.Charged, &x.Reason, &x.Booked, &x.BackedAt, &x.BackNote,
			&x.Day, &x.At, &x.Viewer, &x.Net, &x.Channel, &x.TargetKind, &x.TargetID, &apID, &ap.Status, &ap.Note, &ap.Answer, &apAt, &ap.DecidedAt, &x.CanAppeal); err != nil {
			return err
		}
		if apID != nil {
			ap.ID, ap.At = *apID, *apAt
			x.Appeal = &ap
		}
		if !platform {
			x.Merchant, x.Viewer, x.Net = "", "", ""
		}
		out.Clicks = append(out.Clicks, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out.Clicks) > 100 {
		out.Clicks, out.More = out.Clicks[:100], true
	}
	return out, tgClickItems(ctx, a.DB, out.Clicks)
}

// tgClickItems puts the listings' numbers and titles on the clicks.
func tgClickItems(ctx context.Context, q Querier, clicks []TgClick) error {
	var items []tgItemRef
	for _, c := range clicks {
		if c.TargetKind != "" {
			items = append(items, tgItemRef{c.TargetKind, c.TargetID})
		}
	}
	if len(items) == 0 {
		return nil
	}
	names, err := tgItemNames(ctx, q, items)
	for i := range clicks {
		c := &clicks[i]
		if n, ok := names[tgItemRef{c.TargetKind, c.TargetID}]; ok {
			c.Ref, c.Item = n.ref, n.title
		}
	}
	return err
}

// MerchantTgClicks is the store's clicks, the newest first: of a brand, of
// a day of the store; paid "1" those charged and not given back, "0" the
// others. A head office brand's clicks at the store are the head office's
// (§18.7).
func (a *App) MerchantTgClicks(ctx context.Context, branchID, brandID int64, day, paid string, before int64) (*TgClickList, error) {
	return a.tgClicksOf(ctx, tgScope{branch: branchID}, brandID, day, paid, before)
}

// tgScope is whose ads a page reads: a store's, its brands of its own, or
// a head office's, its head office brands' at all their outlets (§18.7).
//
// some: a head office person who looks after some of the stores sees their
// clicks, not the others' (B50a-14); a plan's shows are not told apart by
// store, so they see none.
type tgScope struct {
	branch, merchant int64
	some             bool
	only             []int64
}

func (s tgScope) id() int64 {
	if s.branch != 0 {
		return s.branch
	}
	return s.merchant
}

// clicks says a click c of the plan p is the scope's, the scope's id the
// argument $n.
func (s tgScope) clicks(n int) string {
	if s.branch != 0 {
		return fmt.Sprintf("c.branch_id = $%d AND p.chain_brand_id IS NULL", n)
	}
	return fmt.Sprintf("c.merchant_id = $%d AND p.chain_brand_id IS NOT NULL", n) + s.stores("c")
}

// every is the scope over every store: what an order is given to the last
// click of (only then are those of their stores kept).
func (s tgScope) every() tgScope {
	s.some, s.only = false, nil
	return s
}

// stores keeps a head office person to the clicks (c), or the orders, of
// their stores.
func (s tgScope) stores(of string) string {
	if !s.some {
		return ""
	}
	ids := make([]string, len(s.only))
	for i, id := range s.only {
		ids[i] = strconv.FormatInt(id, 10)
	}
	return " AND " + of + ".branch_id = ANY('{" + strings.Join(ids, ",") + "}'::bigint[])"
}

// plans says a plan p, whose shows are read, is the scope's.
func (s tgScope) plans(n int) string {
	if s.branch != 0 {
		return fmt.Sprintf("p.branch_id = $%d AND p.chain_brand_id IS NULL", n)
	}
	return fmt.Sprintf("p.merchant_id = $%d AND p.chain_brand_id IS NOT NULL AND %t", n, !s.some)
}

// brand says the plan p is the brand's ($n): a store's brand, a head
// office's head office brand.
func (s tgScope) brand(n int) string {
	if s.branch != 0 {
		return fmt.Sprintf("p.brand_id = $%d", n)
	}
	return fmt.Sprintf("p.chain_brand_id = $%d", n)
}

func (a *App) tgClicksOf(ctx context.Context, sc tgScope, brandID int64, day, paid string, before int64) (*TgClickList, error) {
	where, args := sc.clicks(1), []any{sc.id()}
	if brandID > 0 {
		args = append(args, brandID)
		where += " AND " + sc.brand(len(args))
	}
	if day != "" {
		if _, err := time.Parse("2006-01-02", day); err != nil {
			return nil, ErrValidation("a day is like 2026-12-25")
		}
		args = append(args, day)
		where += fmt.Sprintf(" AND c.day = $%d::date", len(args))
	}
	var all, charged int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.charged AND c.backed_at IS NULL)
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id WHERE `+where, args...).Scan(&all, &charged); err != nil {
		return nil, err
	}
	switch paid {
	case "":
	case "1":
		where += " AND c.charged AND c.backed_at IS NULL"
	case "0":
		where += " AND NOT (c.charged AND c.backed_at IS NULL)"
	default:
		return nil, ErrValidation("paid is 1 or 0")
	}
	if before > 0 {
		args = append(args, before)
		where += fmt.Sprintf(" AND c.id < $%d", len(args))
	}
	out, err := a.tgClicks(ctx, false, where, args)
	if err != nil {
		return nil, err
	}
	out.All, out.Paid = all, charged
	return out, nil
}

// AdminTgClicks is the platform's: of a merchant, a plan, a person or a
// network (their hashes).
func (a *App) AdminTgClicks(ctx context.Context, merchantID, planID int64, viewer, net string, before int64) (*TgClickList, error) {
	where, args := []string{"true"}, []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if merchantID > 0 {
		where = append(where, "c.merchant_id = "+arg(merchantID))
	}
	if planID > 0 {
		where = append(where, "c.plan_id = "+arg(planID))
	}
	if viewer != "" {
		where = append(where, "c.viewer = "+arg(viewer))
	}
	if net != "" {
		where = append(where, "c.net = "+arg(net))
	}
	if before > 0 {
		where = append(where, "c.id < "+arg(before))
	}
	return a.tgClicks(ctx, true, strings.Join(where, " AND "), args)
}

// BackTgClick gives back a paid click the platform found not to count
// (TG38: its own review; the merchant's appeals come with the third
// batch), with why: not booked yet, it never is; booked, a tg_click_back
// pays it back into the 推广金 (tg_click_back:<id>). The day's budget it
// took stays taken.
func (a *App) BackTgClick(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgClick, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tg-click-back:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{note}), &done); err != nil || replayed {
			return err
		}
		if err := backTgClick(ctx, tx, actor, id, note); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgClick(ctx, id)
}

// tgClick is one click as the platform reads it.
func (a *App) tgClick(ctx context.Context, id int64) (*TgClick, error) {
	l, err := a.tgClicks(ctx, true, "c.id = $1", []any{id})
	if err != nil {
		return nil, err
	}
	if len(l.Clicks) == 0 {
		return nil, ErrNotFound
	}
	return &l.Clicks[0], nil
}

// backTgClick gives a paid click back in tx (TG38): not booked yet, it is
// left out of the hour's journal; booked, a tg_click_back of the platform
// with why puts its price back in the 推广金. The day's budget stays spent.
// An appeal of it waiting is answered by it.
func backTgClick(ctx context.Context, tx pgx.Tx, actor AdminActor, id int64, note string) error {
	var merchant, branch, price int64
	var cur string
	var charged bool
	var booked *int64
	var backed *time.Time
	err := tx.QueryRow(ctx, `SELECT merchant_id, branch_id, currency, price, charged, journal_id, backed_at FROM tg_clicks WHERE id = $1 FOR UPDATE`,
		id).Scan(&merchant, &branch, &cur, &price, &charged, &booked, &backed)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if !charged || backed != nil {
		return Err(http.StatusConflict, "TG_NOT_PAID", "this click was not paid for, or was given back already")
	}
	var back *int64
	if booked != nil {
		bal, spent, err := tgPair(ctx, tx, acctTgSpent, merchant, branch, cur)
		if err != nil {
			return err
		}
		jid, fresh, err := postJournal(ctx, tx, journal{Kind: "tg_click_back", Idem: fmt.Sprintf("tg_click_back:%d", id), BranchID: branch,
			Currency: cur, Actor: Actor{Type: "admin", ID: actor.ID}, Note: note}, posting{bal.ID, price}, posting{spent.ID, -price})
		if err != nil {
			return err
		}
		if !fresh {
			return Err(http.StatusConflict, "WALLET_DUPLICATE", "this click was given back already: look again")
		}
		back = &jid
	}
	if _, err := tx.Exec(ctx, `UPDATE tg_clicks SET backed_at = now(), backed_by = $2, back_note = $3, back_journal_id = $4 WHERE id = $1`,
		id, actor.ID, note, back); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tg_appeals SET status = 'backed', answer = $2, decided_by = $3, decided_at = now()
			WHERE click_id = $1 AND status = 'asked'`, id, note, actor.ID); err != nil {
		return err
	}
	return adminAudit(ctx, tx, actor, "tg.click_back", "tg_click", id, map[string]any{"merchant": merchant, "currency": cur,
		"price": price, "booked": booked != nil, "note": note})
}

// ---- the hour's journal (W74) ----

// tgChargeLag is how long after an hour ends its clicks are booked: a
// click begun in its last moment has committed by then.
const tgChargeLag = 5 * time.Minute

// TgCharge books the paid clicks of every hour that ended, a merchant and
// currency a journal (tg_charge:<merchant>:<currency>:<hour>, the hour in
// UTC), and hangs each click on it. The worker runs it every few minutes.
//
// The hour is the database's, whose clock stamps the clicks; one that came
// in all the same after its hour was booked goes on a journal more of the
// hour (tgChargeKey). A merchant or a person whose hour cannot be booked
// does not keep the others' from being (review bea0966 B50d-4).
func (a *App) TgCharge(ctx context.Context) (int, error) {
	var now time.Time
	if err := a.DB.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		return 0, err
	}
	return a.tgChargeUntil(ctx, now.Add(-tgChargeLag).Truncate(time.Hour))
}

// tgChargeBase is a charge's key (of a journal j) without the number of a
// second of the hour.
const tgChargeBase = `regexp_replace(j.idem_key, '^(tgc?_charge:[^:]+:[^:]+:[^:]+):[0-9]+$', '\1')`

// tgChargeKey is the key of an hour's charge: base, or when a journal has
// it already (a click whose transaction ended after its hour was booked)
// base:2, base:3 and so on. The book is held, so no two take the same.
func tgChargeKey(ctx context.Context, tx pgx.Tx, base string) (string, error) {
	key := base
	for i := 2; ; i++ {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_journals WHERE idem_key = $1)`, key).Scan(&taken); err != nil || !taken {
			return key, err
		}
		key = fmt.Sprintf("%s:%d", base, i)
	}
}

func (a *App) tgChargeUntil(ctx context.Context, until time.Time) (int, error) {
	type hour struct {
		merchant int64
		currency string
		at       time.Time
	}
	var todo []hour
	err := rowsEach(ctx, a.DB, `SELECT merchant_id, currency, date_trunc('hour', created_at) FROM tg_clicks
		WHERE charged AND journal_id IS NULL AND backed_at IS NULL AND created_at < $1 GROUP BY 1, 2, 3 ORDER BY 3, 1, 2`, []any{until},
		func(r pgx.Rows) error {
			var h hour
			if err := r.Scan(&h.merchant, &h.currency, &h.at); err != nil {
				return err
			}
			todo = append(todo, h)
			return nil
		})
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, h := range todo {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			var branch int64
			err := tx.QueryRow(ctx, `SELECT COALESCE(min(branch_id), 0) FROM tg_clicks WHERE merchant_id = $1 AND currency = $2 AND charged
				AND journal_id IS NULL AND backed_at IS NULL AND created_at >= $3 AND created_at < $3 + interval '1 hour' AND created_at < $4`,
				h.merchant, h.currency, h.at, until).Scan(&branch)
			if err != nil {
				return err
			}
			if branch == 0 {
				return nil
			}
			// the 推广金 held first, as a click holds it
			bal, spent, err := tgPair(ctx, tx, acctTgSpent, h.merchant, branch, h.currency)
			if err != nil {
				return err
			}
			var ids []int64
			var sum int64
			err = rowsEach(ctx, tx, `SELECT id, price FROM tg_clicks WHERE merchant_id = $1 AND currency = $2 AND charged AND journal_id IS NULL
				AND backed_at IS NULL AND created_at >= $3 AND created_at < $3 + interval '1 hour' AND created_at < $4 ORDER BY id FOR UPDATE`,
				[]any{h.merchant, h.currency, h.at, until}, func(r pgx.Rows) error {
					var id, p int64
					if err := r.Scan(&id, &p); err != nil {
						return err
					}
					ids, sum = append(ids, id), sum+p
					return nil
				})
			if err != nil || sum == 0 {
				return err
			}
			key, err := tgChargeKey(ctx, tx, fmt.Sprintf("tg_charge:%d:%s:%s", h.merchant, h.currency, h.at.UTC().Format("2006-01-02T15")))
			if err != nil {
				return err
			}
			jid, fresh, err := postJournal(ctx, tx, journal{Kind: "tg_charge", Idem: key, BranchID: branch,
				Currency: h.currency, Actor: Actor{Type: "system"}, Note: fmt.Sprintf("%d 次点击", len(ids))},
				posting{bal.ID, -sum}, posting{spent.ID, sum})
			if err != nil {
				return err
			}
			if !fresh {
				return fmt.Errorf("tg_charge: merchant %d's hour %s (%s) was booked already, %d clicks of %d more", h.merchant,
					h.at.UTC().Format(time.RFC3339), h.currency, len(ids), sum)
			}
			if _, err := tx.Exec(ctx, `UPDATE tg_clicks SET journal_id = $2 WHERE id = ANY($1)`, ids, jid); err != nil {
				return err
			}
			n++
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("tg_charge: merchant %d's hour %s (%s): %w", h.merchant, h.at.UTC().Format(time.RFC3339), h.currency, err))
		}
	}
	// the people's (W81): their own journals, the same hours
	m, err := a.tgcChargeUntil(ctx, until)
	n += m
	errs = append(errs, err)
	// the nonces of cards seen go after two days: their tokens are long dead
	_, err = a.DB.Exec(ctx, `DELETE FROM tg_seen WHERE seen_at < now() - interval '2 days'`)
	errs = append(errs, err, a.tgTell(ctx),
		// who clicked, off the clicks older than 13 months (TG59)
		a.tgForget(ctx),
		// once a day, C from the last 14 days (TG22)
		a.tgRates(ctx))
	return n, errors.Join(errs...)
}

// tgSpending: a plan p that may spend the 推广金 — on, not paused, with a
// bid that may show; not one a store had of a brand that has since gone up
// to the head office (its place is the head office's plan's, §18.7: it
// never shows again, and the store has no button to turn it off).
const tgSpending = `p.active AND p.paused_at IS NULL AND EXISTS (SELECT 1 FROM tg_bids x WHERE x.plan_id = p.id AND x.status = 'ok')
	AND NOT (p.channel = 'mall' AND p.chain_brand_id IS NULL AND EXISTS (SELECT 1 FROM brands u WHERE u.id = p.brand_id AND u.chain_brand_id IS NOT NULL))`

// tgLeastBid is the least of the bids of a plan p that may show.
const tgLeastBid = `(SELECT min(x.bid) FROM tg_bids x WHERE x.plan_id = p.id AND x.status = 'ok')`

// tgTell tells the owner, once, in the store's 平台消息 (TG42): the
// 推广金 cannot pay one more click of the plans that are on (they stopped:
// the auction asks for the bid in hand), or holds less than three days of
// their budgets. Once it is back above, the mark goes, to tell again the
// next time; a merchant with no plan on is not told. It moves no money.
func (a *App) tgTell(ctx context.Context) error {
	type book struct {
		merchant         int64
		currency         string
		budgets, least   int64
		branches         []int64
		balance, pending int64
	}
	var books []book
	// a plan's budget once, however many places and words it bids at; the
	// least of the bids that may show
	err := rowsEach(ctx, a.DB, `SELECT p.merchant_id, p.currency, sum(p.daily_budget)::bigint,
			min(`+tgLeastBid+`)::bigint, array_agg(DISTINCT p.branch_id)
		FROM tg_plans p WHERE `+tgSpending+`
		GROUP BY 1, 2 ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var b book
		if err := r.Scan(&b.merchant, &b.currency, &b.budgets, &b.least, &b.branches); err != nil {
			return err
		}
		books = append(books, b)
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM tg_tells t WHERE NOT EXISTS (SELECT 1 FROM tg_plans p
		WHERE p.merchant_id = t.merchant_id AND p.currency = t.currency AND `+tgSpending+`)`); err != nil {
		return err
	}
	for _, b := range books {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0)::bigint FROM wallet_accounts WHERE merchant_id = $1
				AND kind = 'tg_balance' AND currency = $2`, b.merchant, b.currency).Scan(&b.balance); err != nil {
				return err
			}
			var err error
			if b.pending, err = tgPending(ctx, tx, b.merchant, b.currency); err != nil {
				return err
			}
			avail := b.balance - b.pending
			say := map[string]bool{"out": avail < b.least, "low": avail < 3*b.budgets}
			var zh, en string
			for _, kind := range []string{"out", "low"} {
				if !say[kind] {
					if _, err := tx.Exec(ctx, `DELETE FROM tg_tells WHERE merchant_id = $1 AND currency = $2 AND kind = $3`,
						b.merchant, b.currency, kind); err != nil {
						return err
					}
					continue
				}
				tag, err := tx.Exec(ctx, `INSERT INTO tg_tells (merchant_id, currency, kind, available) VALUES ($1, $2, $3, $4)
					ON CONFLICT DO NOTHING`, b.merchant, b.currency, kind, avail)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 || zh != "" {
					continue // told before, or told the worse one now
				}
				left := fmtMoney(max(avail, 0), b.currency)
				const where, whereEn = "请在“市场营销 → 竞价推广 → 推广金”充值。", "Top up under Marketing → Sponsored listings → Ads credit."
				if kind == "out" {
					zh = fmt.Sprintf("【竞价推广】推广金只剩 %s，不够付一次点击（最低出价 %s），推广已经停了，不会欠钱。%s", left,
						fmtMoney(b.least, b.currency), where)
					en = fmt.Sprintf("[Sponsored listings] Ads credit is down to %s, not enough for one click (lowest bid %s): your ads stopped, and nothing is owed. %s",
						left, fmtMoney(b.least, b.currency), whereEn)
				} else {
					zh = fmt.Sprintf("【竞价推广】推广金还剩 %s，不到三天的预算（每天合计 %s），用完推广就停。%s", left,
						fmtMoney(b.budgets, b.currency), where)
					en = fmt.Sprintf("[Sponsored listings] Ads credit is down to %s, less than three days of your budgets (%s a day together); the ads stop when it runs out. %s",
						left, fmtMoney(b.budgets, b.currency), whereEn)
				}
			}
			if zh == "" {
				return nil
			}
			for _, id := range b.branches {
				if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: id, Text: zh + "\n" + en}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
