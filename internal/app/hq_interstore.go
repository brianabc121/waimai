package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// 店间往来 (连锁店第五批中②, docs/CHAIN_DESIGN.md §9.3, §24.19; rule W50 of
// docs/BALANCE_CHECK.md).
//
// While a merchant's stores of a currency share one wallet (chain_wallet.go)
// a customer tops up at one store and spends at another: the first store's
// till has money the second store's goods were paid with. The report reads
// the shared wallet's journals by the store that did each (the journal's
// branch_id) and gives each store, for a period:
//
//	收进的 In       principal topped up there (less top-ups undone) + the cash
//	                part of refunds put into balances there + what came in
//	                from the store's own book when the wallets went together
//	                (principal and refund balance)
//	用掉的 Used     refund balance spent there (less given back) + principal
//	                spent there (less given back)
//	退出去的 Out    principal paid back in money there + refund balances
//	                paid in cash there instead
//	分给的扣回 Clawback  of the principal a payback kept for the bonus the
//	                customer had used (W14), the share of each store by the
//	                bonus used there; the cent left over goes to the store
//	                that used the most (the lowest id of a tie); with nothing
//	                used anywhere (cannot be) the store that paid back
//	往来 Net        Used + Out + Clawback − In: above 0 the other stores owe
//	                it, below 0 it holds money for them
//
// The bonus is the stores' cost and not in it, but for the clawback. Every
// store's 往来 added up with what customers came to hold more (principal and
// refund balance in the shared wallet, end less start) is 0 (W50): the books
// are double entry, so it holds as long as the report reads every kind of
// journal the shared wallet has. Nothing moves between the stores (one
// boss); the boss may mark a month settled (interstore_settled), a mark only.

// InterFlows is a store's 店间往来 of a period, or the stores' together.
type InterFlows struct {
	In       int64 `json:"in"`
	Used     int64 `json:"used"`
	Out      int64 `json:"out"`
	Clawback int64 `json:"clawback"`
	Net      int64 `json:"net"`
}

func (f *InterFlows) add(x InterFlows) {
	f.In += x.In
	f.Used += x.Used
	f.Out += x.Out
	f.Clawback += x.Clawback
	f.Net += x.Net
}

// HQInterStoreRow is one store's line.
type HQInterStoreRow struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Closed   bool   `json:"closed"`
	InterFlows
}

// HQInterCurrency is a currency whose stores share, or once shared, one wallet.
type HQInterCurrency struct {
	Currency string `json:"currency"`
	Mode     string `json:"mode"`
	Stores   int    `json:"stores"`
}

// HQInterSettled is the mark of a month settled.
type HQInterSettled struct {
	Month string    `json:"month"`
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	// Changed: the month's figures are not what they were when it was marked
	Changed bool `json:"changed"`
}

// HQInterStore is the report.
// HeldMore is how much more customers hold at the end of the period than at
// its start; NetAndHeld that and the stores' net together, which is 0 when
// the books agree (W50).
func (h *HQInterStore) HeldMore() int64   { return h.HeldTo - h.HeldFrom }
func (h *HQInterStore) NetAndHeld() int64 { return h.Sum.Net + h.HeldMore() }

type HQInterStore struct {
	Currencies []HQInterCurrency `json:"currencies"`
	Currency   string            `json:"currency"`
	From       string            `json:"from"`
	To         string            `json:"to"`
	Timezone   string            `json:"timezone"`
	// Partial: the person reaches some of the stores only; the stores added
	// up and what customers hold are then not shown
	Partial  bool              `json:"partial"`
	Stores   []HQInterStoreRow `json:"stores"`
	Sum      InterFlows        `json:"sum"`
	HeldFrom int64             `json:"held_from"`
	HeldTo   int64             `json:"held_to"`
	// Month is the period's month ("2026-12") when it lies in one, the month
	// the mark is about; Settled its mark.
	Month     string          `json:"month"`
	Settled   *HQInterSettled `json:"settled"`
	CanSettle bool            `json:"can_settle"`
}

// interKinds are the journals the report reads; any other in a shared
// wallet that moves a customer's principal or refund balance breaks W50.
var interKinds = []string{"topup", "topup_revoke", "refund", "revoke", "spend", "return", "stored_spend", "stored_return",
	"stored_refund", "stored_cashout", "merge_in", "change_in", "change_revoke"}

// interSpan is the journals of a period: from (inclusive) to (exclusive),
// nil an open end.
const interSpan = `($3::timestamptz IS NULL OR j.created_at >= $3) AND ($4::timestamptz IS NULL OR j.created_at < $4)`

// interstore reads a merchant's shared wallet of a currency in a period by
// store, the clawback shared out; raw is the clawback the paybacks booked.
func interstore(ctx context.Context, q Querier, merchantID int64, currency string, from, to *time.Time) (map[int64]*InterFlows, int64, error) {
	out := map[int64]*InterFlows{}
	var raw int64
	err := rowsEach(ctx, q, `SELECT j.branch_id,
			COALESCE(sum(p.amount) FILTER (WHERE (j.kind IN ('topup', 'topup_revoke', 'change_in', 'change_revoke')
					AND w.kind = 'stored_principal')
				OR (j.kind = 'merge_in' AND w.kind IN ('stored_principal', 'store_credit'))), 0)
				- COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'refund' AND w.kind = 'store_refund'), 0),
			COALESCE(sum(p.amount) FILTER (WHERE j.kind IN ('spend', 'return', 'refund') AND w.kind = 'store_sales'), 0)
				- COALESCE(sum(p.amount) FILTER (WHERE j.kind IN ('stored_spend', 'stored_return', 'stored_refund')
					AND w.kind = 'stored_principal'), 0),
			COALESCE(sum(p.amount) FILTER (WHERE (j.kind = 'stored_cashout' AND w.kind = 'store_cashout')
				OR (j.kind = 'revoke' AND w.kind = 'store_refund')), 0),
			COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'stored_cashout' AND w.kind = 'store_clawback'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND j.currency = $2 AND `+interSpan+`
		GROUP BY j.branch_id`, []any{merchantID, currency, from, to}, func(r pgx.Rows) error {
		var b, claw int64
		f := &InterFlows{}
		if err := r.Scan(&b, &f.In, &f.Used, &f.Out, &claw); err != nil {
			return err
		}
		raw += claw
		out[b] = f
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	// each payback's clawback, to the stores where the bonus was used
	type payback struct{ id, branch, customer, claw int64 }
	var pbs []payback
	if err := rowsEach(ctx, q, `SELECT j.id, j.branch_id,
			(SELECT w2.customer_id FROM wallet_postings p2 JOIN wallet_accounts w2 ON w2.id = p2.account_id
				WHERE p2.journal_id = j.id AND w2.customer_id IS NOT NULL ORDER BY w2.id LIMIT 1),
			sum(p.amount)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.merchant_id = $1 AND j.currency = $2 AND j.kind = 'stored_cashout' AND w.kind = 'store_clawback' AND `+interSpan+`
		GROUP BY j.id, j.branch_id HAVING sum(p.amount) <> 0 ORDER BY j.id`, []any{merchantID, currency, from, to},
		func(r pgx.Rows) error {
			var x payback
			var cust *int64
			if err := r.Scan(&x.id, &x.branch, &cust, &x.claw); err != nil {
				return err
			}
			if cust != nil {
				x.customer = *cust
			}
			pbs = append(pbs, x)
			return nil
		}); err != nil {
		return nil, 0, err
	}
	for _, x := range pbs {
		used, err := bonusUsedBy(ctx, q, merchantID, currency, x.customer, x.id)
		if err != nil {
			return nil, 0, err
		}
		for b, v := range shareClawback(x.claw, used, x.branch) {
			if out[b] == nil {
				out[b] = &InterFlows{}
			}
			out[b].Clawback += v
		}
	}
	for _, f := range out {
		f.Net = f.Used + f.Out + f.Clawback - f.In
	}
	return out, raw, nil
}

// bonusUsedBy is the bonus a customer used at each store of the shared
// wallet before payback journal j, counted as the payback counted it
// (chainGiven, W14): since the customer's payback before it and since the
// wallets were last put together, with what each store's own book had used
// of what it gave before they were (wallet_merges).
func bonusUsedBy(ctx context.Context, q Querier, merchantID int64, currency string, customerID, j int64) (map[int64]int64, error) {
	used := map[int64]int64{}
	err := rowsEach(ctx, q, `WITH mv AS (SELECT m.id, m.after_journal FROM merchant_wallet_moves m
			WHERE m.merchant_id = $1 AND m.currency = $2 AND m.mode = 'chain' AND m.after_journal < $4
			ORDER BY m.after_journal DESC, m.id DESC LIMIT 1),
		paid AS (SELECT COALESCE(max(x.id), 0) AS id FROM wallet_journals x JOIN wallet_postings p ON p.journal_id = x.id
			JOIN wallet_accounts w ON w.id = p.account_id
			WHERE x.kind = 'stored_cashout' AND w.merchant_id = $1 AND w.currency = $2 AND w.customer_id = $3 AND x.id < $4)
		SELECT x.branch_id, -sum(p.amount) FROM wallet_journals x JOIN wallet_postings p ON p.journal_id = x.id
			JOIN wallet_accounts w ON w.id = p.account_id, paid
		WHERE x.kind IN ('stored_spend', 'stored_return', 'stored_refund') AND w.kind = 'stored_bonus'
			AND w.merchant_id = $1 AND w.currency = $2 AND w.customer_id = $3 AND x.id < $4
			AND x.id > GREATEST(COALESCE((SELECT after_journal FROM mv), 0), paid.id)
		GROUP BY x.branch_id
		UNION ALL
		SELECT g.branch_id, GREATEST(g.bonus_given - g.bonus, 0) FROM wallet_merges g, paid
		WHERE g.move_id = (SELECT id FROM mv) AND g.customer_id = $3 AND g.in_journal > paid.id`,
		[]any{merchantID, currency, customerID, j}, func(r pgx.Rows) error {
			var b, v int64
			if err := r.Scan(&b, &v); err != nil {
				return err
			}
			used[b] += v
			return nil
		})
	return used, err
}

// shareClawback shares a payback's clawback k out by the bonus each store
// used (W50): each its share rounded down, the cents left over to the store
// that used the most (the lowest id of a tie); with nothing used, all to
// the store that paid back (at).
func shareClawback(k int64, used map[int64]int64, at int64) map[int64]int64 {
	ids := make([]int64, 0, len(used))
	var total int64
	for id, v := range used {
		if v > 0 {
			ids = append(ids, id)
			total += v
		}
	}
	if total <= 0 || k <= 0 {
		return map[int64]int64{at: k}
	}
	slices.Sort(ids)
	out := map[int64]int64{}
	var given int64
	top := ids[0]
	for _, id := range ids {
		s := pricing.MulDivFloor(k, used[id], total)
		out[id] = s
		given += s
		if used[id] > used[top] {
			top = id
		}
	}
	out[top] += k - given
	return out
}

// interHeld is what customers held in principal and refund balance in a
// merchant's shared wallet before at (nil: now).
func interHeld(ctx context.Context, q Querier, merchantID int64, currency string, at *time.Time) (int64, error) {
	var held int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(p.amount), 0)::bigint FROM wallet_postings p
		JOIN wallet_accounts w ON w.id = p.account_id JOIN wallet_journals j ON j.id = p.journal_id
		WHERE w.merchant_id = $1 AND w.currency = $2 AND w.customer_id IS NOT NULL
			AND w.kind IN ('stored_principal', 'store_credit') AND ($3::timestamptz IS NULL OR j.created_at < $3)`,
		merchantID, currency, at).Scan(&held)
	return held, err
}

// interCurrencies lists the merchant's currencies whose stores share, or
// once shared, one wallet, with the time zone their days close in.
func interCurrencies(ctx context.Context, q Querier, merchantID int64) ([]HQInterCurrency, map[string]string, error) {
	out := []HQInterCurrency{}
	tz := map[string]string{}
	err := rowsEach(ctx, q, `SELECT mw.currency, mw.mode, mw.timezone,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = mw.merchant_id AND b.currency = mw.currency
				AND b.deleted_at IS NULL)::int
		FROM merchant_wallets mw WHERE mw.merchant_id = $1 AND EXISTS (SELECT 1 FROM merchant_wallet_moves m
			WHERE m.merchant_id = mw.merchant_id AND m.currency = mw.currency AND m.mode = 'chain')
		ORDER BY mw.currency`, []any{merchantID}, func(r pgx.Rows) error {
		var c HQInterCurrency
		var z string
		if err := r.Scan(&c.Currency, &c.Mode, &z, &c.Stores); err != nil {
			return err
		}
		out = append(out, c)
		tz[c.Currency] = z
		return nil
	})
	return out, tz, err
}

// dayAtZone is 00:00 of a day ("2026-12-12") in a time zone.
func dayAtZone(day, tz string) (time.Time, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return time.Time{}, ErrValidation("a date like 2026-12-12")
	}
	return t, nil
}

// HQInterStoreOf reads the report of a currency ("" the first shared one)
// for the days from–to on the shared wallet's clock.
func (a *App) HQInterStoreOf(ctx context.Context, s *HQScope, currency, from, to string) (*HQInterStore, error) {
	if !s.Can(PermHQFinance) {
		return nil, errHQForbidden
	}
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	out := &HQInterStore{From: from, To: to, Partial: !s.All, Stores: []HQInterStoreRow{}}
	curs, tzs, err := interCurrencies(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	out.Currencies = curs
	if len(curs) == 0 {
		return out, nil
	}
	if currency == "" {
		currency = curs[0].Currency
		for _, c := range curs {
			if c.Mode == "chain" {
				currency = c.Currency
				break
			}
		}
	}
	if _, ok := tzs[currency]; !ok {
		return nil, ErrValidation("none of the merchant's stores of this currency shared one wallet")
	}
	out.Currency, out.Timezone = currency, tzs[currency]
	start, err := dayAtZone(from, out.Timezone)
	if err != nil {
		return nil, err
	}
	last, err := dayAtZone(to, out.Timezone)
	if err != nil {
		return nil, err
	}
	end := last.AddDate(0, 0, 1)
	flows, _, err := interstore(ctx, a.DB, s.MerchantID, currency, &start, &end)
	if err != nil {
		return nil, err
	}
	// every store of the currency, and any closed one with something in the period
	if err := rowsEach(ctx, a.DB, `SELECT id, name, deleted_at IS NOT NULL FROM branches
		WHERE merchant_id = $1 AND currency = $2 AND (deleted_at IS NULL OR id = ANY($3)) ORDER BY id`,
		[]any{s.MerchantID, currency, mapKeys(flows)}, func(r pgx.Rows) error {
			var x HQInterStoreRow
			if err := r.Scan(&x.BranchID, &x.Name, &x.Closed); err != nil {
				return err
			}
			if f := flows[x.BranchID]; f != nil {
				x.InterFlows = *f
			}
			if s.All || s.Has(x.BranchID) {
				out.Stores = append(out.Stores, x)
			}
			out.Sum.add(x.InterFlows)
			return nil
		}); err != nil {
		return nil, err
	}
	if out.Partial {
		out.Sum = InterFlows{}
	} else {
		if out.HeldFrom, err = interHeld(ctx, a.DB, s.MerchantID, currency, &start); err != nil {
			return nil, err
		}
		if out.HeldTo, err = interHeld(ctx, a.DB, s.MerchantID, currency, &end); err != nil {
			return nil, err
		}
	}
	if from[:7] != to[:7] {
		return out, nil
	}
	out.Month = from[:7]
	monthStart, _ := dayAtZone(out.Month+"-01", out.Timezone)
	out.CanSettle = s.All && !s.ReadOnly && !monthStart.After(time.Now())
	var nets []byte
	st := &HQInterSettled{Month: out.Month}
	err = a.DB.QueryRow(ctx, `SELECT x.nets, COALESCE(u.display_name, ''), x.settled_at FROM interstore_settled x
		LEFT JOIN users u ON u.id = x.settled_by WHERE x.merchant_id = $1 AND x.currency = $2 AND x.month = $3::date`,
		s.MerchantID, currency, out.Month+"-01").Scan(&nets, &st.By, &st.At)
	if isNoRows(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	now, err := monthNets(ctx, a.DB, s.MerchantID, currency, monthStart)
	if err != nil {
		return nil, err
	}
	var then map[string]int64
	if err := json.Unmarshal(nets, &then); err != nil {
		return nil, err
	}
	st.Changed = !sameNets(then, now)
	out.Settled = st
	return out, nil
}

// monthNets is each store's 往来 of the month starting at start.
func monthNets(ctx context.Context, q Querier, merchantID int64, currency string, start time.Time) (map[string]int64, error) {
	end := start.AddDate(0, 1, 0)
	flows, _, err := interstore(ctx, q, merchantID, currency, &start, &end)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for b, f := range flows {
		if f.Net != 0 || f.In != 0 || f.Used != 0 || f.Out != 0 || f.Clawback != 0 {
			out[strconv.FormatInt(b, 10)] = f.Net
		}
	}
	return out, nil
}

func sameNets(x, y map[string]int64) bool {
	for k, v := range x {
		if v != 0 && y[k] != v {
			return false
		}
	}
	for k, v := range y {
		if v != 0 && x[k] != v {
			return false
		}
	}
	return true
}

func mapKeys[V any](m map[int64]V) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// HQSettleInterStore marks a month of a currency settled ("本月已结"), with
// the stores' figures as they are, or takes the mark off. Only a mark:
// nothing moves. A person who reaches every store and may see the head
// office's money may.
func (a *App) HQSettleInterStore(ctx context.Context, s *HQScope, by *User, currency, month string, settled bool) error {
	if !s.Can(PermHQFinance) || !s.All || s.ReadOnly {
		return errHQForbidden
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		return ErrValidation("a month like 2026-12")
	}
	_, tzs, err := interCurrencies(ctx, a.DB, s.MerchantID)
	if err != nil {
		return err
	}
	tz, ok := tzs[currency]
	if !ok {
		return ErrValidation("none of the merchant's stores of this currency shared one wallet")
	}
	start, err := dayAtZone(month+"-01", tz)
	if err != nil {
		return err
	}
	if start.After(time.Now()) {
		return ErrValidation("the month has not begun")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		detail := map[string]any{"currency": currency, "month": month}
		if !settled {
			tag, err := tx.Exec(ctx, `DELETE FROM interstore_settled WHERE merchant_id=$1 AND currency=$2 AND month=$3::date`,
				s.MerchantID, currency, month+"-01")
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return hqLog(ctx, tx, s.MerchantID, by.ID, "interstore.unsettled", detail)
		}
		nets, err := monthNets(ctx, tx, s.MerchantID, currency, start)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO interstore_settled (merchant_id, currency, month, nets, settled_by)
			VALUES ($1, $2, $3::date, $4, $5) ON CONFLICT (merchant_id, currency, month)
			DO UPDATE SET nets = EXCLUDED.nets, settled_by = EXCLUDED.settled_by, settled_at = now()`,
			s.MerchantID, currency, month+"-01", jsonOf(nets), by.ID); err != nil {
			return err
		}
		detail["nets"] = nets
		return hqLog(ctx, tx, s.MerchantID, by.ID, "interstore.settled", detail)
	})
}

// checkInterstore checks rule W50 on every merchant's shared wallet from
// its start: the clawbacks are shared out whole, and the stores' 往来 added
// up with what customers hold in principal and refund balance is 0, so the
// report reads every journal that moves them.
func checkInterstore(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	type book struct {
		merchant int64
		currency string
	}
	var books []book
	// (a merchant's platform fees, what the platform owes it for its
	// coupons and its 推广金 are in its book too: no customer's money)
	if err := rowsEach(ctx, q, `SELECT DISTINCT merchant_id, currency FROM wallet_accounts WHERE merchant_id IS NOT NULL
		AND left(kind, 4) <> 'fee_' AND left(kind, 3) <> 'mb_' AND left(kind, 3) <> 'tg_' ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var b book
		if err := r.Scan(&b.merchant, &b.currency); err != nil {
			return err
		}
		books = append(books, b)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind, j.merchant_id FROM wallet_journals j WHERE j.merchant_id IS NOT NULL
		AND NOT (j.kind = ANY($1)) AND EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
			WHERE p.journal_id = j.id AND w.kind IN ('stored_principal', 'store_credit'))`, []any{interKinds}, func(r pgx.Rows) error {
		var id, m int64
		var kind string
		if err := r.Scan(&id, &kind, &m); err != nil {
			return err
		}
		bad = append(bad, fmt.Sprintf("W50 journal %d (%s) of merchant %d's wallet moves a customer's money the report does not read", id, kind, m))
		return nil
	}); err != nil {
		return nil, err
	}
	for _, b := range books {
		flows, raw, err := interstore(ctx, q, b.merchant, b.currency, nil, nil)
		if err != nil {
			return nil, err
		}
		held, err := interHeld(ctx, q, b.merchant, b.currency, nil)
		if err != nil {
			return nil, err
		}
		var sum InterFlows
		for _, f := range flows {
			sum.add(*f)
		}
		if sum.Clawback != raw {
			bad = append(bad, fmt.Sprintf("W50 merchant %d (%s): paybacks kept %d, shared out to the stores %d",
				b.merchant, b.currency, raw, sum.Clawback))
		}
		if sum.Net+held != 0 {
			bad = append(bad, fmt.Sprintf("W50 merchant %d (%s): the stores' 往来 add up to %d, customers hold %d: %d off",
				b.merchant, b.currency, sum.Net, held, sum.Net+held))
		}
	}
	return bad, nil
}
