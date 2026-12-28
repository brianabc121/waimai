package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 推一推's ads (docs/LISTING_ADS_DESIGN.md §7.2–§7.6, §8.2; TG88–TG91,
// W81, W82): the bidders a person's 推一推 brings to a page's auction, a
// click on their card (out of the day's most, the whole's and the
// 推广金's available, there and then), the cards seen, the hour's
// tgc_charge, a click given back (the platform's, or an appeal let
// through), the clicks as the person and the platform read them.

// tgcBidders are the 推一推 of the people's listings in an auction (TG88,
// TG89): on, of the channel and kind, its day not stopped, room in its day
// and in its whole for a click at the floor, its bid at the floor; the
// person not barred, nothing of their 推广金 asked back, their account in
// good standing (TG75); what their 推广金 may spend holding a click at the
// bid (TG-S24: none, no ad and no charge). Each comes with its item.
func (a *App) tgcBidders(ctx context.Context, in tgListingIn, currency string, floor int64) (map[int64]tgBidder, error) {
	var ids []int64
	whose := map[int64]int64{}
	for _, it := range in.items {
		if it.customer != 0 {
			ids = append(ids, it.id)
			whose[it.id] = it.customer
		}
	}
	out := map[int64]tgBidder{} // by the item's id
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, a.DB, `SELECT b.id, b.customer_id, b.target_id, b.bid, b.daily, b.days, COALESCE(d.spent, 0), COALESCE(d.stopped, false),
			COALESCE((SELECT sum(x.spent) FROM tgc_day_spend x WHERE x.boost_id = b.id), 0)::bigint
		FROM tg_boosts b JOIN customers c ON c.id = b.customer_id AND c.closed_at IS NULL
			LEFT JOIN tgc_day_spend d ON d.boost_id = b.id AND d.day = (now() AT TIME ZONE b.tz)::date
		WHERE b.status = 'on' AND b.ends_at > now() AND b.channel = $1 AND b.kind = $2 AND b.currency = $3 AND b.target_kind = $4
			AND b.target_id = ANY($5) AND NOT tgc_blocked(b.customer_id) AND c.created_at <= now() - interval '7 days'
			AND NOT EXISTS (SELECT 1 FROM community_profiles p WHERE p.customer_id = b.customer_id
				AND (p.struck_at > now() - interval '30 days' OR p.muted_until > now()))
			AND NOT EXISTS (SELECT 1 FROM tgc_refunds r WHERE r.customer_id = b.customer_id AND r.currency = b.currency AND r.status = 'asked')`,
		[]any{in.channel, in.kind, currency, in.items[0].target, ids}, func(r pgx.Rows) error {
			var t tgBidder
			var target, daily, spent, total int64
			var days int
			var stopped bool
			if err := r.Scan(&t.boost, &t.customer, &target, &t.bid, &daily, &days, &spent, &stopped, &total); err != nil {
				return err
			}
			// room for a click at the floor (TG89), the bid at the floor
			if whose[target] != t.customer || stopped || pricing.TgBoostRoom(spent, total, floor, daily, days) != "" || t.bid < floor {
				return nil
			}
			t.merchant, t.currency = -t.customer, currency
			out[target] = t
			return nil
		})
	if err != nil || len(out) == 0 {
		return out, err
	}
	// what each person's 推广金 may spend (TG93): the balance less the
	// clicks paid and not booked
	var people []int64
	for _, t := range out {
		people = append(people, t.customer)
	}
	avail := map[int64]int64{}
	err = rowsEach(ctx, a.DB, `SELECT w.customer_id, w.balance - COALESCE((SELECT sum(c.price) FROM tgc_clicks c WHERE c.customer_id = w.customer_id
			AND c.currency = w.currency AND c.charged AND c.journal_id IS NULL AND c.backed_at IS NULL), 0)
		FROM wallet_accounts w WHERE w.kind = 'tgc_balance' AND w.customer_id = ANY($1) AND w.currency = $2`, []any{people, currency},
		func(r pgx.Rows) error {
			var c, v int64
			if err := r.Scan(&c, &v); err != nil {
				return err
			}
			avail[c] = v
			return nil
		})
	if err != nil {
		return nil, err
	}
	for id, t := range out {
		if avail[t.customer] < t.bid {
			delete(out, id)
		}
	}
	return out, nil
}

// clickTgcAd counts a click on a person's ad (TG90, TG91) in the click's
// transaction, its nonce not seen: paid at the card's price out of the
// 推一推's day (stopped for the day once a click would pass its most) and
// its whole (TG89), and the 推广金's available, unless it does not count:
// the person's own click, the same person on the same listing within 24
// hours, too fast, too many of the network, the person's 10 paid clicks of
// the day (the stores' and the people's together), the 推一推 or the
// channel off since, the person barred or asking the 推广金 back.
func (a *App) clickTgcAd(ctx context.Context, tx pgx.Tx, c *tgCard, viewer, net string, in TgClickInput, out *TgClickResult) error {
	var customer, daily int64
	var days int
	var tz, country string
	var on bool
	err := tx.QueryRow(ctx, `SELECT b.customer_id, b.daily, b.days, b.tz, b.country_code,
			b.status = 'on' AND b.ends_at > now() AND b.currency = $2 AND b.target_kind = $3 AND b.target_id = $4 AND NOT tgc_blocked(b.customer_id)
			AND NOT EXISTS (SELECT 1 FROM customers x WHERE x.id = b.customer_id AND x.closed_at IS NOT NULL)
			AND NOT EXISTS (SELECT 1 FROM tgc_refunds r WHERE r.customer_id = b.customer_id AND r.currency = b.currency AND r.status = 'asked')
		FROM tg_boosts b WHERE b.id = $1 AND b.customer_id = $5 FOR UPDATE`, c.Boost, c.Currency, c.Tk, c.Ti, c.Person).
		Scan(&customer, &daily, &days, &tz, &country, &on)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if on {
		if on, err = tgChannelOn(ctx, tx, country, c.Ch); err != nil {
			return err
		}
	}
	reason := ""
	switch {
	case !on:
		reason = "off"
	case in.CustomerID == customer:
		reason = "self"
	}
	if reason == "" {
		var again bool
		var minute, day, netTen int
		// the stores' clicks and the people's together (TG91)
		err := tx.QueryRow(ctx, `SELECT
				EXISTS (SELECT 1 FROM tgc_clicks WHERE viewer = $1 AND target_kind = $3 AND target_id = $4 AND created_at > now() - interval '24 hours'),
				(SELECT count(*) FROM tg_clicks WHERE viewer = $1 AND created_at > now() - interval '1 minute')
					+ (SELECT count(*) FROM tgc_clicks WHERE viewer = $1 AND created_at > now() - interval '1 minute'),
				(SELECT count(*) FROM tg_clicks WHERE viewer = $1 AND charged AND created_at > now() - interval '24 hours')
					+ (SELECT count(*) FROM tgc_clicks WHERE viewer = $1 AND charged AND created_at > now() - interval '24 hours'),
				(SELECT count(*) FROM tg_clicks WHERE $2 <> '' AND net = $2 AND created_at > now() - interval '10 minutes')
					+ (SELECT count(*) FROM tgc_clicks WHERE $2 <> '' AND net = $2 AND created_at > now() - interval '10 minutes')`,
			viewer, net, c.Tk, c.Ti).Scan(&again, &minute, &day, &netTen)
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
	var dayStr string
	if err := tx.QueryRow(ctx, `SELECT (now() AT TIME ZONE $1)::date::text`, tz).Scan(&dayStr); err != nil {
		return err
	}
	total := daily * int64(days)
	var spent, spentAll int64
	if reason == "" {
		// the day's most and the whole's, held (TG89): the 推一推's row is
		// held already, its days with it
		if _, err := tx.Exec(ctx, `INSERT INTO tgc_day_spend (boost_id, day) VALUES ($1, $2::date) ON CONFLICT DO NOTHING`, c.Boost, dayStr); err != nil {
			return err
		}
		var stopped bool
		if err := tx.QueryRow(ctx, `SELECT spent, stopped, (SELECT COALESCE(sum(x.spent), 0) FROM tgc_day_spend x WHERE x.boost_id = $1)::bigint
			FROM tgc_day_spend WHERE boost_id = $1 AND day = $2::date FOR UPDATE`, c.Boost, dayStr).Scan(&spent, &stopped, &spentAll); err != nil {
			return err
		}
		room := pricing.TgBoostRoom(spent, spentAll, c.Price, daily, days)
		switch {
		case stopped || room == "budget":
			reason = "budget"
			if !stopped {
				if _, err := tx.Exec(ctx, `UPDATE tgc_day_spend SET stopped = true WHERE boost_id = $1 AND day = $2::date`, c.Boost, dayStr); err != nil {
					return err
				}
			}
		case room != "":
			reason = room
		}
	}
	if reason == "" {
		// the 推广金, held as when anything else takes from it
		bal, err := bookAccount(ctx, tx, acctTgcBalance, 0, 0, customer, c.Currency)
		if err != nil {
			return err
		}
		avail, err := tgcAvailable(ctx, tx, bal, customer, c.Currency)
		if err != nil {
			return err
		}
		if avail < c.Price {
			reason = "short"
		}
	}
	charged := reason == ""
	var next *int64
	if c.Next > 0 {
		next = &c.Next
	}
	var budgetAt, before, totalAt, totalBefore *int64
	if charged {
		budgetAt, before, totalAt, totalBefore = &daily, &spent, &total, &spentAll
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO tgc_clicks (boost_id, customer_id, currency, channel, target_kind, target_id, kind, term, slot, bid, q_e, q_c,
			q_r, quality, next_score, floor, price, charged, reason, budget, spent_before, total, total_before, day, viewer, net, nonce, shown_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24::date,$25,$26,$27,$28)
		ON CONFLICT (nonce) DO NOTHING RETURNING id`, c.Boost, customer, c.Currency, c.Ch, c.Tk, c.Ti, c.Kind, c.Term, c.Slot, c.Bid, c.E, c.C, c.R,
		c.Q, next, c.Floor, c.Price, charged, reason, budgetAt, before, totalAt, totalBefore, dayStr, viewer, net, c.Nonce, time.Unix(c.Shown, 0)).
		Scan(&id)
	if isNoRows(err) {
		return errTgAgain
	} else if err != nil {
		return err
	}
	if charged {
		if _, err := tx.Exec(ctx, `UPDATE tgc_day_spend SET spent = spent + $3, clicks = clicks + 1 WHERE boost_id = $1 AND day = $2::date`,
			c.Boost, dayStr, c.Price); err != nil {
			return err
		}
	}
	out.Counted, out.Charged = true, charged
	return nil
}

// seeTgcAd counts a person's card seen: its 推一推's day (the person's
// clock) and its listing's, for C (TG85).
func seeTgcAd(ctx context.Context, tx pgx.Tx, c *tgCard) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO tgc_shows (boost_id, day, shows)
		SELECT b.id, (now() AT TIME ZONE b.tz)::date, 1 FROM tg_boosts b WHERE b.id = $1 AND b.customer_id = $2
		ON CONFLICT (boost_id, day) DO UPDATE SET shows = tgc_shows.shows + 1`, c.Boost, c.Person)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO tg_item_shows (target_kind, target_id, day, shows)
		SELECT $2, $3, (now() AT TIME ZONE b.tz)::date, 1 FROM tg_boosts b WHERE b.id = $1
		ON CONFLICT (target_kind, target_id, day) DO UPDATE SET shows = tg_item_shows.shows + 1`, c.Boost, c.Tk, c.Ti)
	return err == nil, err
}

// ---- the hour's journal (W81) ----

// tgcChargeUntil books the people's paid clicks of every hour that ended,
// a person and currency a journal (tgc_charge:<customer>:<currency>:<hour>,
// the hour in UTC), each click hung on it, as tgChargeUntil the stores'.
func (a *App) tgcChargeUntil(ctx context.Context, until time.Time) (int, error) {
	type hour struct {
		customer int64
		currency string
		at       time.Time
	}
	var todo []hour
	err := rowsEach(ctx, a.DB, `SELECT customer_id, currency, date_trunc('hour', created_at) FROM tgc_clicks
		WHERE charged AND journal_id IS NULL AND backed_at IS NULL AND created_at < $1 GROUP BY 1, 2, 3 ORDER BY 3, 1, 2`, []any{until},
		func(r pgx.Rows) error {
			var h hour
			if err := r.Scan(&h.customer, &h.currency, &h.at); err != nil {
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
			// the 推广金 held first, as a click holds it
			bal, spent, err := tgcPair(ctx, tx, acctTgcSpent, h.customer, h.currency)
			if err != nil {
				return err
			}
			var ids []int64
			var sum int64
			err = rowsEach(ctx, tx, `SELECT id, price FROM tgc_clicks WHERE customer_id = $1 AND currency = $2 AND charged AND journal_id IS NULL
				AND backed_at IS NULL AND created_at >= $3 AND created_at < $3 + interval '1 hour' AND created_at < $4 ORDER BY id FOR UPDATE`,
				[]any{h.customer, h.currency, h.at, until}, func(r pgx.Rows) error {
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
			key, err := tgChargeKey(ctx, tx, fmt.Sprintf("tgc_charge:%d:%s:%s", h.customer, h.currency, h.at.UTC().Format("2006-01-02T15")))
			if err != nil {
				return err
			}
			jid, fresh, err := postJournal(ctx, tx, journal{Kind: "tgc_charge", Idem: key, Currency: h.currency, Actor: Actor{Type: "system"}, Note: fmt.Sprintf("%d 次点击", len(ids))},
				posting{bal.ID, -sum}, posting{spent.ID, sum})
			if err != nil {
				return err
			}
			if !fresh {
				return fmt.Errorf("tgc_charge: customer %d's hour %s (%s) was booked already, %d clicks of %d more", h.customer,
					h.at.UTC().Format(time.RFC3339), h.currency, len(ids), sum)
			}
			if _, err := tx.Exec(ctx, `UPDATE tgc_clicks SET journal_id = $2 WHERE id = ANY($1)`, ids, jid); err != nil {
				return err
			}
			n++
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("tgc_charge: customer %d's hour %s (%s): %w", h.customer, h.at.UTC().Format(time.RFC3339), h.currency, err))
		}
	}
	// the 推一推 whose days are over end; the people whose 推广金 cannot pay
	// a click are told (TG-S24)
	errs = append(errs, tgEndBoosts(ctx, a.DB, 0), a.tgcTells(ctx))
	return n, errors.Join(errs...)
}

// tgcTells tells a person once (TG-S24): their 推广金 cannot pay one more
// click at the bid of their 推一推 that are on, which stopped showing. Once
// it can again, the mark goes, to tell the next time. It moves no money.
func (a *App) tgcTells(ctx context.Context) error {
	type book struct {
		customer   int64
		currency   string
		least      int64
		bal, owing int64
	}
	var books []book
	err := rowsEach(ctx, a.DB, `SELECT b.customer_id, b.currency, min(b.bid)::bigint,
			COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.customer_id = b.customer_id AND w.kind = 'tgc_balance' AND w.currency = b.currency), 0),
			COALESCE((SELECT sum(c.price) FROM tgc_clicks c WHERE c.customer_id = b.customer_id AND c.currency = b.currency AND c.charged
				AND c.journal_id IS NULL AND c.backed_at IS NULL), 0)::bigint
		FROM tg_boosts b WHERE b.status = 'on' AND b.ends_at > now() GROUP BY 1, 2 ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var b book
		if err := r.Scan(&b.customer, &b.currency, &b.least, &b.bal, &b.owing); err != nil {
			return err
		}
		books = append(books, b)
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM tgc_tells t WHERE NOT EXISTS (SELECT 1 FROM tg_boosts b WHERE b.customer_id = t.customer_id
		AND b.currency = t.currency AND b.status = 'on' AND b.ends_at > now())`); err != nil {
		return err
	}
	for _, b := range books {
		avail := b.bal - b.owing
		if avail >= b.least {
			if _, err := a.DB.Exec(ctx, `DELETE FROM tgc_tells WHERE customer_id = $1 AND currency = $2`, b.customer, b.currency); err != nil {
				return err
			}
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO tgc_tells (customer_id, currency, kind, available) VALUES ($1, $2, 'out', $3) ON CONFLICT DO NOTHING`,
				b.customer, b.currency, avail)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			left, least := fmtMoney(max(avail, 0), b.currency), fmtMoney(b.least, b.currency)
			return tell(ctx, tx, b.customer, Message{Kind: "wallet", Title: "推一推", TitleEn: "Promote",
				Body:   fmt.Sprintf("个人推广金只剩 %s，不够付一次点击（出价 %s），推一推先不出广告，不会欠钱。充值以后接着推。", left, least),
				BodyEn: fmt.Sprintf("Your promotion credit is down to %s, not enough for one click at %s: your promotions stopped showing, and nothing is owed. Top up to go on.", left, least),
				Link:   "/me/promote", Key: fmt.Sprintf("tgc_out:%d:%s:%d", b.customer, b.currency, time.Now().Unix())})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ---- a click given back (TG38) ----

// backTgcClick gives a person's paid click back, with why: not booked yet,
// it is only marked (the hour does not book it); booked, a tgc_click_back
// puts its price back in the 推广金 (W81). The day's most stays spent. An
// appeal of it waiting is answered by it.
func backTgcClick(ctx context.Context, tx pgx.Tx, actor AdminActor, id int64, note string) error {
	var customer, price int64
	var cur string
	var charged bool
	var booked *int64
	var backed *time.Time
	err := tx.QueryRow(ctx, `SELECT customer_id, currency, price, charged, journal_id, backed_at FROM tgc_clicks WHERE id = $1 FOR UPDATE`, id).
		Scan(&customer, &cur, &price, &charged, &booked, &backed)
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
		bal, spent, err := tgcPair(ctx, tx, acctTgcSpent, customer, cur)
		if err != nil {
			return err
		}
		jid, fresh, err := postJournal(ctx, tx, journal{Kind: "tgc_click_back", Idem: fmt.Sprintf("tgc_click_back:%d", id), Currency: cur,
			Actor: Actor{Type: "admin", ID: actor.ID}, Note: note}, posting{bal.ID, price}, posting{spent.ID, -price})
		if err != nil {
			return err
		}
		if !fresh {
			return Err(http.StatusConflict, "WALLET_DUPLICATE", "this click was given back already: look again")
		}
		back = &jid
		// an account closed since: asked back for them (TG95)
		if err := tgcClosedBack(ctx, tx, customer, cur); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE tgc_clicks SET backed_at = now(), backed_by = $2, back_note = $3, back_journal_id = $4 WHERE id = $1`,
		id, actor.ID, note, back); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tgc_appeals SET status = 'backed', answer = $2, decided_by = $3, decided_at = now()
		WHERE click_id = $1 AND status = 'asked'`, id, note, actor.ID); err != nil {
		return err
	}
	return adminAudit(ctx, tx, actor, "tgc.click_back", "tgc_click", id, map[string]any{"customer": customer, "currency": cur, "price": price,
		"booked": booked != nil, "note": note})
}

// BackTgcClick is the platform giving a person's click back (TG38), with
// why, once a key.
func (a *App) BackTgcClick(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgcClick, error) {
	return a.backTgcClickFor(ctx, actor, id, 0, note, idemKey)
}

// backTgcClickFor gives a click back once a key: for an appeal, which must
// wait still (one refused by another administrator meanwhile moves nothing,
// TG38; review bea0966 F25a-18), or by the platform's own hand (0).
func (a *App) backTgcClickFor(ctx context.Context, actor AdminActor, id, appeal int64, note, idemKey string) (*TgcClick, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if err := needIdem(idemKey); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("tgc-click-back:%d", id)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{note}), &done); err != nil || replayed {
			return err
		}
		if appeal != 0 {
			var status string
			if err := tx.QueryRow(ctx, `SELECT status FROM tgc_appeals WHERE id = $1 FOR UPDATE`, appeal).Scan(&status); err != nil {
				return err
			}
			if status != "asked" {
				return errTgcAppealDecided
			}
		}
		if err := backTgcClick(ctx, tx, actor, id, note); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, true)
	})
	if err != nil {
		return nil, err
	}
	return a.tgcClick(ctx, id, true)
}

// TgcClick is a click on a person's ad as they read it (TG29): what the
// auction knew and what it cost, never who clicked; the platform reads the
// hashes too.
type TgcClick struct {
	ID        int64       `json:"id"`
	BoostID   int64       `json:"boost_id"`
	Channel   string      `json:"channel"`
	Kind      string      `json:"kind"`
	Title     string      `json:"title"`
	Currency  string      `json:"currency"`
	Slot      int         `json:"slot"`
	Bid       int64       `json:"bid"`
	E         int         `json:"e"`
	C         int         `json:"c"`
	R         int         `json:"r"`
	Quality   int         `json:"quality"`
	NextScore *int64      `json:"next_score"`
	Floor     int64       `json:"floor"`
	Price     int64       `json:"price"`
	Charged   bool        `json:"charged"`
	Reason    string      `json:"reason"`
	Booked    bool        `json:"booked"`
	BackedAt  *time.Time  `json:"backed_at,omitempty"`
	BackNote  string      `json:"back_note"`
	Day       string      `json:"day"`
	At        time.Time   `json:"at"`
	Appeal    *TgAppealOf `json:"appeal,omitempty"`
	CanAppeal bool        `json:"can_appeal"`
	// the platform's
	CustomerID int64  `json:"customer_id,omitempty"`
	Viewer     string `json:"viewer,omitempty"`
	Net        string `json:"net,omitempty"`
}

// tgcClickPage is a page of clicks; tgcAppealFor how long a click may be
// appealed (TG38).
const (
	tgcClickPage = 100
	tgcAppealFor = tgAppealDays * 24 * time.Hour
)

// TgcClickList is a page of a person's clicks.
type TgcClickList struct {
	Clicks []TgcClick `json:"clicks"`
	More   bool       `json:"more"`
}

const tgcClickCols = `k.id, k.boost_id, k.channel, k.kind, COALESCE(h.title, y.name, m.title, j.title, ''), k.currency, k.slot, k.bid, k.q_e, k.q_c, k.q_r,
	k.quality, k.next_score, k.floor, k.price, k.charged, k.reason, k.journal_id IS NOT NULL, k.backed_at, k.back_note, k.day::text, k.created_at,
	a.id, a.status, a.note, a.answer, a.created_at, a.decided_at, k.customer_id, COALESCE(k.viewer, ''), k.net`

const tgcClickFrom = ` FROM tgc_clicks k LEFT JOIN tgc_appeals a ON a.click_id = k.id
	LEFT JOIN house_listings h ON k.target_kind = 'house' AND h.id = k.target_id
	LEFT JOIN yp_entries y ON k.target_kind = 'yp' AND y.id = k.target_id
	LEFT JOIN market_listings m ON k.target_kind = 'market' AND m.id = k.target_id
	LEFT JOIN hire_posts j ON k.target_kind = 'job' AND j.id = k.target_id`

func scanTgcClick(r pgx.Row, platform bool) (TgcClick, error) {
	var c TgcClick
	var aid *int64
	var ast, anote, aans *string
	var aat, adec *time.Time
	err := r.Scan(&c.ID, &c.BoostID, &c.Channel, &c.Kind, &c.Title, &c.Currency, &c.Slot, &c.Bid, &c.E, &c.C, &c.R, &c.Quality, &c.NextScore,
		&c.Floor, &c.Price, &c.Charged, &c.Reason, &c.Booked, &c.BackedAt, &c.BackNote, &c.Day, &c.At, &aid, &ast, &anote, &aans, &aat, &adec,
		&c.CustomerID, &c.Viewer, &c.Net)
	if err != nil {
		return c, err
	}
	if aid != nil {
		c.Appeal = &TgAppealOf{ID: *aid, Status: *ast, Note: *anote, Answer: *aans, At: *aat, DecidedAt: adec}
	}
	c.CanAppeal = c.Charged && c.BackedAt == nil && aid == nil && time.Since(c.At) < tgcAppealFor
	if !platform {
		c.CustomerID, c.Viewer, c.Net = 0, "", ""
	}
	return c, nil
}

func (a *App) tgcClicks(ctx context.Context, platform bool, where string, args []any) (*TgcClickList, error) {
	out := &TgcClickList{Clicks: []TgcClick{}}
	err := rowsEach(ctx, a.DB, `SELECT `+tgcClickCols+tgcClickFrom+` WHERE `+where+` ORDER BY k.id DESC LIMIT `+strconv.Itoa(tgcClickPage+1), args,
		func(r pgx.Rows) error {
			c, err := scanTgcClick(r, platform)
			if err != nil {
				return err
			}
			out.Clicks = append(out.Clicks, c)
			return nil
		})
	if len(out.Clicks) > tgcClickPage {
		out.Clicks, out.More = out.Clicks[:tgcClickPage], true
	}
	return out, err
}

func (a *App) tgcClick(ctx context.Context, id int64, platform bool) (*TgcClick, error) {
	c, err := scanTgcClick(a.DB.QueryRow(ctx, `SELECT `+tgcClickCols+tgcClickFrom+` WHERE k.id = $1`, id), platform)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &c, err
}

// MyTgcClicks lists the clicks on a person's ads (of a 推一推; 0, all of
// theirs), the newest first.
func (a *App) MyTgcClicks(ctx context.Context, customerID, boostID, before int64) (*TgcClickList, error) {
	if before <= 0 {
		before = 1 << 62
	}
	return a.tgcClicks(ctx, false, `k.customer_id = $1 AND ($2::bigint = 0 OR k.boost_id = $2) AND k.id < $3`, []any{customerID, boostID, before})
}

// AdminTgcClicks lists the clicks on people's ads (of a person, a 推一推,
// one who clicked).
func (a *App) AdminTgcClicks(ctx context.Context, customerID, boostID int64, viewer string, before int64) (*TgcClickList, error) {
	if before <= 0 {
		before = 1 << 62
	}
	return a.tgcClicks(ctx, true, `($1::bigint = 0 OR k.customer_id = $1) AND ($2::bigint = 0 OR k.boost_id = $2) AND ($3 = '' OR k.viewer = $3)
		AND k.id < $4`, []any{customerID, boostID, viewer, before})
}

// AppealTgcClick is a person saying a click on their ad should not have
// been paid for (TG38): paid, not given back, within 30 days, once.
func (a *App) AppealTgcClick(ctx context.Context, customerID, clickID int64, note string) (*TgcClick, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("say why (2 to 200 characters)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var charged bool
		var backed *time.Time
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT charged, backed_at, created_at FROM tgc_clicks WHERE id = $1 AND customer_id = $2 FOR UPDATE`, clickID,
			customerID).Scan(&charged, &backed, &at)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !charged || backed != nil {
			return Err(http.StatusConflict, "TG_NOT_PAID", "this click was not paid for, or was given back already")
		}
		if time.Since(at) >= tgcAppealFor {
			return Err(http.StatusConflict, "TG_APPEAL_LATE", "a click is appealed within 30 days")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO tgc_appeals (click_id, customer_id, note) VALUES ($1, $2, $3) ON CONFLICT (click_id) DO NOTHING`,
			clickID, customerID, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "TG_APPEALED", "this click was appealed already")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.tgcClick(ctx, clickID, false)
}

// TgcAppeal is a person's appeal as the platform reads it.
type TgcAppeal struct {
	ID         int64      `json:"id"`
	ClickID    int64      `json:"click_id"`
	CustomerID int64      `json:"customer_id"`
	Name       string     `json:"name"`
	Note       string     `json:"note"`
	Status     string     `json:"status"`
	Answer     string     `json:"answer"`
	At         time.Time  `json:"at"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	Click      TgcClick   `json:"click"`
}

// AdminTgcAppeals lists the people's appeals (asked first).
func (a *App) AdminTgcAppeals(ctx context.Context, status string) ([]TgcAppeal, error) {
	if status != "" && status != "asked" && status != "backed" && status != "refused" {
		return nil, ErrValidation("status is asked, backed or refused")
	}
	out := []TgcAppeal{}
	err := rowsEach(ctx, a.DB, `SELECT p.id, p.click_id, p.customer_id, c.nickname, p.note, p.status, p.answer, p.created_at, p.decided_at
		FROM tgc_appeals p JOIN customers c ON c.id = p.customer_id WHERE $1 = '' OR p.status = $1
		ORDER BY (p.status = 'asked') DESC, p.id DESC LIMIT 200`, []any{status}, func(r pgx.Rows) error {
		var x TgcAppeal
		if err := r.Scan(&x.ID, &x.ClickID, &x.CustomerID, &x.Name, &x.Note, &x.Status, &x.Answer, &x.At, &x.DecidedAt); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		c, err := a.tgcClick(ctx, out[i].ClickID, true)
		if err != nil {
			return nil, err
		}
		out[i].Click = *c
	}
	return out, nil
}

// errTgcAppealDecided: another administrator answered it, or the click was
// given back meanwhile.
var errTgcAppealDecided = Err(http.StatusConflict, "TG_APPEAL_DECIDED", "this appeal was answered already")

// DecideTgcAppeal lets a person's appeal through (the click given back, as
// the platform gives one back, the same key) or refuses it with why.
func (a *App) DecideTgcAppeal(ctx context.Context, actor AdminActor, id int64, ok bool, answer, idemKey string) (*TgcClick, error) {
	answer = strings.TrimSpace(answer)
	if n := len([]rune(answer)); n > 200 || n < 2 && !(ok && n == 0) {
		return nil, ErrValidation("say why it is refused (2 to 200 characters)")
	}
	var click int64
	var note string
	if err := a.DB.QueryRow(ctx, `SELECT click_id, note FROM tgc_appeals WHERE id = $1`, id).Scan(&click, &note); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if ok {
		return a.backTgcClickFor(ctx, actor, click, id, cmpOrNote(answer, "申诉通过 / appeal let through: "+note), idemKey)
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tgc-appeal:%d", id), idemKey, answer, func() error {
			tag, err := tx.Exec(ctx, `UPDATE tgc_appeals SET status = 'refused', answer = $2, decided_by = $3, decided_at = now() WHERE id = $1
				AND status = 'asked'`, id, answer, actor.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errTgcAppealDecided
			}
			return adminAudit(ctx, tx, actor, "tgc.appeal_refused", "tgc_click", click, map[string]any{"appeal": id, "answer": answer})
		})
	})
	if err != nil {
		return nil, err
	}
	return a.tgcClick(ctx, click, true)
}

// cmpOrNote is the answer, else the note an appeal let through carries
// (at most 200 characters).
func cmpOrNote(answer, note string) string {
	if answer != "" {
		return answer
	}
	if r := []rune(note); len(r) > 200 {
		return string(r[:200])
	}
	return note
}
