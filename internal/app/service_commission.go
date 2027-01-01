package app

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Performance and commission (业绩提成; docs/BOOKING_DESIGN.md §12, rule BK5):
// a report, not a payment. Nothing here goes into a balance or the
// reconciliation; the store pays its people itself.
//
// A service line earns its person the rate of its category, one rate when
// the guest asked for them (指定 / 点钟) and one when not (不指定 / 轮钟); an
// extension (加钟) counts as asked for unless the store says otherwise. A
// product sold in a service order earns whoever sold it the goods rate;
// cards and stored value sold earn the seller the sales rate on the money
// taken. The base of a line is what it really brought in (BK5): its net
// (after promotions, coupons and the percentage off at checkout), less its
// tax when prices include tax, less its share of the round-off or the typed
// amount at checkout (pricing.Share over the lines' nets). The commission
// is the base times the rate, rounded half up, line by line. Tips and fees
// earn nothing. A refund takes back, on its day, what the lines it gave back
// had earned.

// CommissionRule is the rates of one service category.
type CommissionRule struct {
	CategoryID int64  `json:"category_id"`
	Name       string `json:"name"`
	ChosenBP   int    `json:"chosen_bp"`
	AnyBP      int    `json:"any_bp"`
	// Set says the store gave rates for the category; one without earns nothing.
	Set bool `json:"set"`
}

// CommissionSettings is the store's rates.
type CommissionSettings struct {
	Rules     []CommissionRule `json:"rules"`
	GoodsBP   int              `json:"goods_bp"`
	SalesBP   int              `json:"sales_bp"`
	ExtendAny bool             `json:"extend_any"`
}

// CommissionSettingsOf is the store's rates, with every service category.
func (a *App) CommissionSettingsOf(ctx context.Context, branchID int64) (*CommissionSettings, error) {
	return commissionSettings(ctx, a.DB, branchID)
}

func commissionSettings(ctx context.Context, q Querier, branchID int64) (*CommissionSettings, error) {
	out := &CommissionSettings{Rules: []CommissionRule{}}
	if err := q.QueryRow(ctx, `SELECT goods_bp, sales_bp, extend_any FROM commission_settings WHERE branch_id=$1`, branchID).
		Scan(&out.GoodsBP, &out.SalesBP, &out.ExtendAny); err != nil && !isNoRows(err) {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT c.id, c.name, COALESCE(r.chosen_bp, 0), COALESCE(r.any_bp, 0), r.branch_id IS NOT NULL
		FROM menu_categories c LEFT JOIN commission_rules r ON r.branch_id = c.branch_id AND r.category_id = c.id
		WHERE c.branch_id=$1 AND (r.branch_id IS NOT NULL OR EXISTS (SELECT 1 FROM menu_items i WHERE i.category_id = c.id
			AND i.kind = 'service'))
		ORDER BY c.sort, c.id`, branchID)
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CommissionRule, error) {
		var c CommissionRule
		return c, r.Scan(&c.CategoryID, &c.Name, &c.ChosenBP, &c.AnyBP, &c.Set)
	})
	if err != nil {
		return nil, err
	}
	if rules != nil {
		out.Rules = rules
	}
	return out, nil
}

// SaveCommissionSettings sets the store's rates. A category left out, or
// sent without Set, earns nothing.
func (a *App) SaveCommissionSettings(ctx context.Context, branchID int64, in CommissionSettings, actor Actor) error {
	ok := func(bp int) bool { return bp >= 0 && bp <= 10000 }
	if !ok(in.GoodsBP) || !ok(in.SalesBP) {
		return ErrValidation("a rate is 0 to 100%")
	}
	for _, r := range in.Rules {
		if !ok(r.ChosenBP) || !ok(r.AnyBP) {
			return ErrValidation("a rate is 0 to 100%")
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO commission_settings (branch_id, goods_bp, sales_bp, extend_any) VALUES ($1,$2,$3,$4)
			ON CONFLICT (branch_id) DO UPDATE SET goods_bp=$2, sales_bp=$3, extend_any=$4, updated_at=now()`,
			branchID, in.GoodsBP, in.SalesBP, in.ExtendAny); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM commission_rules WHERE branch_id=$1`, branchID); err != nil {
			return err
		}
		for _, r := range in.Rules {
			if !r.Set {
				continue
			}
			tag, err := tx.Exec(ctx, `INSERT INTO commission_rules (branch_id, category_id, chosen_bp, any_bp)
				SELECT $1, id, $3, $4 FROM menu_categories WHERE id=$2 AND branch_id=$1`, branchID, r.CategoryID, r.ChosenBP, r.AnyBP)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrValidation("a category of another store")
			}
		}
		return audit(ctx, tx, branchID, 0, actor, "commission.rules", in)
	})
}

// CommissionLine is one line of a person's commission, worked out.
type CommissionLine struct {
	// Kind is service, goods, pack (a card sold), stored (stored value
	// sold) or refund / pack_back / stored_back (taken back).
	Kind     string    `json:"kind"`
	OrderID  int64     `json:"order_id"`
	PublicNo string    `json:"public_no"`
	At       time.Time `json:"at"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	Chosen   bool      `json:"chosen"`
	Extend   bool      `json:"extend"`
	// the order's amount and what it was set to at checkout, for "how"
	OrderTotal int64 `json:"order_total"`
	// Net − Tax − RoundShare = Base (BK5)
	Net        int64 `json:"net"`
	Tax        int64 `json:"tax"`
	RoundShare int64 `json:"round_share"`
	Base       int64 `json:"base"`
	RateBP     int   `json:"rate_bp"`
	Amount     int64 `json:"amount"`
}

// CommissionRow is one person's period.
type CommissionRow struct {
	StaffID int64  `json:"staff_id"`
	UserID  int64  `json:"user_id"`
	Name    string `json:"name"`
	Level   string `json:"level"`
	// Guests is the guests served (an order's guest once), Services the
	// service lines, Chosen of them asked for (extensions included unless
	// the store counts them as not).
	Guests   int   `json:"guests"`
	Services int   `json:"services"`
	Chosen   int   `json:"chosen"`
	Service  int64 `json:"service"` // the bases of the service lines
	Goods    int64 `json:"goods"`   // the bases of products sold
	Sales    int64 `json:"sales"`   // cards and stored value sold (money taken)
	// Back is what refunds took back from the bases in the period.
	Back       int64            `json:"back"`
	Tips       int64            `json:"tips"`
	Commission int64            `json:"commission"`
	Lines      []CommissionLine `json:"lines"`
}

// CommissionReport is a period's performance and commission.
type CommissionReport struct {
	From     string             `json:"from"`
	To       string             `json:"to"`
	Currency string             `json:"currency"`
	Timezone string             `json:"timezone"`
	Rows     []*CommissionRow   `json:"rows"`
	Total    CommissionRow      `json:"total"`
	Settings CommissionSettings `json:"settings"`
}

// commissionOrder is a service order's lines with their bases worked out.
type commissionLine struct {
	id, staff, soldBy, cat int64
	kind, name, catName    string
	chosen, extend         bool
	guest, qty             int
	net, tax, round, base  int64
}

// orderBases works out BK5 for the lines of one order.
func orderBases(ctx context.Context, q Querier, orderID int64) ([]commissionLine, error) {
	var round int64
	var incl bool
	if err := q.QueryRow(ctx, `SELECT round_off + cash_round, tax_inclusive FROM orders WHERE id=$1`, orderID).Scan(&round, &incl); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT i.id, i.line_kind, i.name, COALESCE(i.staff_id, 0), COALESCE(i.sold_by, 0),
			COALESCE(mi.category_id, 0), COALESCE(mc.name, ''), i.staff_chosen, i.extends_id IS NOT NULL, i.guest_no, i.qty,
			i.line_total - i.discount_share, i.tax_share
		FROM order_items i LEFT JOIN menu_items mi ON mi.id = i.item_id LEFT JOIN menu_categories mc ON mc.id = mi.category_id
		WHERE i.order_id=$1 AND i.prep_status <> 'cancelled' ORDER BY i.id`, orderID)
	if err != nil {
		return nil, err
	}
	var ls []commissionLine
	for rows.Next() {
		var l commissionLine
		if err := rows.Scan(&l.id, &l.kind, &l.name, &l.staff, &l.soldBy, &l.cat, &l.catName, &l.chosen, &l.extend, &l.guest,
			&l.qty, &l.net, &l.tax); err != nil {
			rows.Close()
			return nil, err
		}
		ls = append(ls, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	nets, taxes := make([]int64, len(ls)), make([]int64, len(ls))
	for i, l := range ls {
		nets[i], taxes[i] = l.net, l.tax
	}
	bases, shares := pricing.StaffBases(nets, taxes, round, incl)
	for i := range ls {
		ls[i].round, ls[i].base = shares[i], bases[i]
		if !incl {
			ls[i].tax = 0
		}
	}
	return ls, nil
}

// commissionAmount is a line's commission (BK5): its base times the rate,
// rounded half up; nothing on a base of 0 or less.
func commissionAmount(base int64, bp int) int64 { return pricing.Commission(base, bp) }

// Commission is the period's report (store days from..to). staffID, when
// not 0, narrows it to one person (the work app's "my performance").
func (a *App) Commission(ctx context.Context, branchID int64, from, to string, staffID int64) (*CommissionReport, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	set, err := commissionSettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	rates := map[int64]CommissionRule{}
	for _, r := range set.Rules {
		if r.Set {
			rates[r.CategoryID] = r
		}
	}
	out := &CommissionReport{From: from, To: to, Currency: b.Currency, Timezone: b.Timezone, Rows: []*CommissionRow{},
		Settings: *set}
	// the people: the store's service staff, and who sold with an account
	byStaff := map[int64]*CommissionRow{}
	byUser := map[int64]*CommissionRow{}
	staffRows, err := a.DB.Query(ctx, `SELECT s.id, COALESCE(s.user_id, 0), s.name, COALESCE(l.name, '')
		FROM service_staff s LEFT JOIN staff_levels l ON l.id = s.level_id WHERE s.branch_id=$1 ORDER BY s.sort, s.id`, branchID)
	if err != nil {
		return nil, err
	}
	for staffRows.Next() {
		r := &CommissionRow{Lines: []CommissionLine{}}
		if err := staffRows.Scan(&r.StaffID, &r.UserID, &r.Name, &r.Level); err != nil {
			staffRows.Close()
			return nil, err
		}
		byStaff[r.StaffID] = r
		if r.UserID != 0 {
			byUser[r.UserID] = r
		}
	}
	staffRows.Close()
	user := func(id int64) (*CommissionRow, error) {
		if r, ok := byUser[id]; ok {
			return r, nil
		}
		r := &CommissionRow{UserID: id, Lines: []CommissionLine{}}
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(display_name, '') FROM users WHERE id=$1`, id).Scan(&r.Name); err != nil {
			return nil, err
		}
		byUser[id] = r
		return r, nil
	}
	w := reconWin{from: from, to: to}
	type paidOrder struct {
		id       int64
		no       string
		at       time.Time
		total    int64
		refunded bool
	}
	var orders []paidOrder
	if err := rowsEach(ctx, a.DB, `SELECT o.id, o.public_no, o.paid_at, o.total FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.branch_id = $1 AND o.kind = 'service' AND o.service_status = 'done' AND o.paid_at IS NOT NULL
			AND `+w.in("o.paid_at")+` ORDER BY o.paid_at, o.id`, []any{branchID, from, to}, func(r pgx.Rows) error {
		var o paidOrder
		if err := r.Scan(&o.id, &o.no, &o.at, &o.total); err != nil {
			return err
		}
		orders = append(orders, o)
		return nil
	}); err != nil {
		return nil, err
	}
	guests := map[string]bool{}
	for _, o := range orders {
		ls, err := orderBases(ctx, a.DB, o.id)
		if err != nil {
			return nil, err
		}
		for _, l := range ls {
			line := CommissionLine{OrderID: o.id, PublicNo: o.no, At: o.at, Name: l.name, Category: l.catName, OrderTotal: o.total,
				Net: l.net, Tax: l.tax, RoundShare: l.round, Base: l.base}
			switch {
			case l.kind == ItemService && l.staff != 0:
				r := byStaff[l.staff]
				if r == nil {
					continue
				}
				line.Kind, line.Extend = "service", l.extend
				line.Chosen = l.chosen && !(l.extend && set.ExtendAny)
				if rule, ok := rates[l.cat]; ok {
					line.RateBP = rule.AnyBP
					if line.Chosen {
						line.RateBP = rule.ChosenBP
					}
				}
				line.Amount = commissionAmount(line.Base, line.RateBP)
				r.Services++
				if line.Chosen {
					r.Chosen++
				}
				if g := fmt.Sprintf("%d:%d:%d", l.staff, o.id, l.guest); !guests[g] {
					guests[g] = true
					r.Guests++
				}
				r.Service += line.Base
				r.Commission += line.Amount
				r.Lines = append(r.Lines, line)
			case l.kind == "goods" && l.soldBy != 0:
				r, err := user(l.soldBy)
				if err != nil {
					return nil, err
				}
				line.Kind, line.RateBP = "goods", set.GoodsBP
				line.Amount = commissionAmount(line.Base, line.RateBP)
				r.Goods += line.Base
				r.Commission += line.Amount
				r.Lines = append(r.Lines, line)
			}
		}
	}
	// refunds of service orders in the period take back what their lines
	// had earned, a line's share by the portions given back
	if err := a.commissionBack(ctx, branchID, w, set, rates, byStaff, user); err != nil {
		return nil, err
	}
	// cards and stored value sold, and given back, in the period
	if err := rowsEach(ctx, a.DB, `SELECT 'pack', c.sold_by, c.paid_at, c.name, c.price FROM customer_packs c
			JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND c.sold_by IS NOT NULL AND c.paid_at IS NOT NULL AND `+w.in("c.paid_at")+`
		UNION ALL
		SELECT 'pack_back', c.sold_by, c.refunded_at, c.name, -c.refund_paid FROM customer_packs c JOIN branches b ON b.id = c.branch_id
		WHERE c.branch_id = $1 AND c.sold_by IS NOT NULL AND c.refunded_at IS NOT NULL AND c.refund_paid > 0 AND `+w.in("c.refunded_at")+`
		UNION ALL
		SELECT 'stored', t.received_by, t.paid_at, '', t.pay FROM topups t JOIN branches b ON b.id = t.branch_id
		WHERE t.branch_id = $1 AND t.received_by IS NOT NULL AND t.paid_at IS NOT NULL AND `+w.in("t.paid_at")+`
		UNION ALL
		SELECT 'stored_back', t.received_by, t.revoked_at, '', -t.pay FROM topups t JOIN branches b ON b.id = t.branch_id
		WHERE t.branch_id = $1 AND t.received_by IS NOT NULL AND t.status = 'revoked' AND `+w.in("t.revoked_at")+`
		ORDER BY 3`, []any{branchID, from, to}, func(rw pgx.Rows) error {
		var line CommissionLine
		var by int64
		var amount int64
		if err := rw.Scan(&line.Kind, &by, &line.At, &line.Name, &amount); err != nil {
			return err
		}
		r, err := user(by)
		if err != nil {
			return err
		}
		line.Base, line.RateBP = amount, set.SalesBP
		line.Amount = commissionAmount(max(amount, -amount), line.RateBP)
		if amount < 0 {
			line.Amount = -line.Amount
		}
		r.Sales += amount
		r.Commission += line.Amount
		r.Lines = append(r.Lines, line)
		return nil
	}); err != nil {
		return nil, err
	}
	// tips (G8) are shown, never counted in the commission: those given in the
	// period less those given back in it, as the reconciliation counts them
	// (review 5b80f72 B13-11)
	if err := rowsEach(ctx, a.DB, `SELECT t.staff_id, COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+`), 0)
			- COALESCE(sum(t.amount) FILTER (WHERE t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+`), 0)
		FROM order_tips t JOIN branches b ON b.id = t.branch_id
		WHERE t.branch_id = $1 AND t.staff_id IS NOT NULL
			AND (`+w.in("t.created_at")+` OR t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+`)
		GROUP BY t.staff_id`, []any{branchID, from, to}, func(rw pgx.Rows) error {
		var id, amt int64
		if err := rw.Scan(&id, &amt); err != nil {
			return err
		}
		if r := byStaff[id]; r != nil {
			r.Tips += amt
		}
		return nil
	}); err != nil {
		return nil, err
	}
	seen := map[*CommissionRow]bool{}
	add := func(r *CommissionRow) {
		if seen[r] || (len(r.Lines) == 0 && r.Tips == 0) {
			return
		}
		if staffID != 0 && r.StaffID != staffID {
			return
		}
		seen[r] = true
		sort.SliceStable(r.Lines, func(i, j int) bool { return r.Lines[i].At.Before(r.Lines[j].At) })
		out.Rows = append(out.Rows, r)
		t := &out.Total
		t.Guests += r.Guests
		t.Services += r.Services
		t.Chosen += r.Chosen
		t.Service += r.Service
		t.Goods += r.Goods
		t.Sales += r.Sales
		t.Back += r.Back
		t.Tips += r.Tips
		t.Commission += r.Commission
	}
	for _, r := range byStaff {
		add(r)
	}
	for _, r := range byUser {
		add(r)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		if out.Rows[i].Commission != out.Rows[j].Commission {
			return out.Rows[i].Commission > out.Rows[j].Commission
		}
		return out.Rows[i].Name < out.Rows[j].Name
	})
	out.Total.Lines = []CommissionLine{}
	return out, nil
}

// commissionBack takes back, on the day of each refund of a service order
// in the period, what the lines it gave back had earned.
func (a *App) commissionBack(ctx context.Context, branchID int64, w reconWin, set *CommissionSettings,
	rates map[int64]CommissionRule, byStaff map[int64]*CommissionRow, user func(int64) (*CommissionRow, error)) error {
	type refund struct {
		order int64
		no    string
		at    time.Time
		lines []RefundLine
	}
	var refunds []refund
	if err := rowsEach(ctx, a.DB, `SELECT r.order_id, o.public_no, r.created_at, r.lines FROM order_refunds r
		JOIN orders o ON o.id = r.order_id JOIN branches b ON b.id = r.branch_id
		WHERE r.branch_id = $1 AND o.kind = 'service' AND `+w.in("r.created_at")+` ORDER BY r.id`,
		[]any{branchID, w.from, w.to}, func(rw pgx.Rows) error {
			var f refund
			if err := rw.Scan(&f.order, &f.no, &f.at, &f.lines); err != nil {
				return err
			}
			refunds = append(refunds, f)
			return nil
		}); err != nil {
		return err
	}
	for _, f := range refunds {
		ls, err := orderBases(ctx, a.DB, f.order)
		if err != nil {
			return err
		}
		byID := map[int64]commissionLine{}
		for _, l := range ls {
			byID[l.id] = l
		}
		for _, rl := range f.lines {
			l, ok := byID[rl.ItemID]
			if !ok || l.qty <= 0 {
				continue
			}
			line := CommissionLine{Kind: "refund", OrderID: f.order, PublicNo: f.no, At: f.at, Name: l.name, Category: l.catName,
				Net: l.net, Tax: l.tax, RoundShare: l.round}
			line.Base = -pricing.MulDivRound(max(0, l.base), int64(min(rl.Qty, l.qty)), int64(l.qty))
			var r *CommissionRow
			switch {
			case l.kind == ItemService && l.staff != 0:
				r = byStaff[l.staff]
				line.Chosen = l.chosen && !(l.extend && set.ExtendAny)
				if rule, ok := rates[l.cat]; ok {
					line.RateBP = rule.AnyBP
					if line.Chosen {
						line.RateBP = rule.ChosenBP
					}
				}
			case l.kind == "goods" && l.soldBy != 0:
				if r, err = user(l.soldBy); err != nil {
					return err
				}
				line.RateBP = set.GoodsBP
			}
			if r == nil {
				continue
			}
			line.Amount = -commissionAmount(-line.Base, line.RateBP)
			r.Back += line.Base
			r.Commission += line.Amount
			r.Lines = append(r.Lines, line)
		}
	}
	return nil
}

// myCommissionDays: the longest period the workbench shows, less one day.
const myCommissionDays = 61

// MyCommission is a person's own performance at one store they serve in.
type MyCommission struct {
	BranchID   int64             `json:"branch_id"`
	BranchName string            `json:"branch_name"`
	Report     *CommissionReport `json:"report"`
}

// MyCommissionOf is a person's own performance at each store they serve in
// (the work app, docs/BOOKING_DESIGN.md §12: only their own row). With no
// period it is the store's month so far.
func (a *App) MyCommissionOf(ctx context.Context, userID int64, from, to string) ([]MyCommission, error) {
	// two months at most: each one goes over every service order of the
	// period (docs/SECURITY_REVIEW_NEW_MODULES.md R11)
	if from != "" && to != "" {
		f, err1 := time.Parse("2006-01-02", from)
		t, err2 := time.Parse("2006-01-02", to)
		if err1 == nil && err2 == nil && t.Sub(f) > myCommissionDays*24*time.Hour {
			return nil, ErrValidation(fmt.Sprintf("look at %d days at most", myCommissionDays+1))
		}
	}
	out := []MyCommission{}
	var ids [][2]int64
	// the stores with 业绩提成 on (docs/MERCHANT_FEATURES_DESIGN.md F16)
	if err := rowsEach(ctx, a.DB, `SELECT id, branch_id FROM service_staff WHERE user_id=$1 AND active
		AND feature_on(branch_id, 'commission') ORDER BY branch_id, id`,
		[]any{userID}, func(r pgx.Rows) error {
			var x [2]int64
			if err := r.Scan(&x[0], &x[1]); err != nil {
				return err
			}
			ids = append(ids, x)
			return nil
		}); err != nil {
		return nil, err
	}
	for _, x := range ids {
		b, err := a.BranchByID(ctx, x[1])
		if err != nil {
			return nil, err
		}
		f, t := from, to
		if f == "" || t == "" {
			today := time.Now().In(b.location())
			f, t = today.Format("2006-01")+"-01", today.Format("2006-01-02")
		}
		r, err := a.Commission(ctx, x[1], f, t, x[0])
		if err != nil {
			return nil, err
		}
		if len(r.Rows) == 0 {
			r.Rows = []*CommissionRow{}
		}
		out = append(out, MyCommission{BranchID: x[1], BranchName: b.Name, Report: r})
	}
	return out, nil
}
