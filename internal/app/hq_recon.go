package app

import (
	"context"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
)

// The stores of the head office's pages, read together (docs/RECOMPUTE_DESIGN.md
// CF12). Each page showed every store's own reconciliation, worked out store
// by store with all that is on that page: a home of ten stores took a
// thousand queries. Here the same sums (recon_sums.go, the ones a store's own
// page is made of) are read for all the stores at once, and only those the
// head office shows. Nothing is stored and nothing is worked out a second
// way: CheckHQViews holds every store against its own pages (LS6).

// hqRecon is one store's reconciliation as the head office shows it.
type hqRecon struct {
	HQFinRecon
	RefundCount int
	Rows        []ReconRow
}

// sameDays is the stores, all for the same days.
func sameDays(ids []int64, from, to string) []storeDays {
	out := make([]storeDays, len(ids))
	for i, id := range ids {
		out[i] = storeDays{Branch: id, From: from, To: to}
	}
	return out
}

// hqTakings reads what the stores took and gave back, each in its own days,
// of all their orders or of some brands': Count, Total, Refunds, Net,
// RefundCount and Rows of hqRecon.
func (a *App) hqTakings(ctx context.Context, stores []storeDays, brands []int64) (map[int64]*hqRecon, error) {
	out := map[int64]*hqRecon{}
	if len(stores) == 0 {
		return out, nil
	}
	w := reconWin{many: stores}
	methods, err := methodRows(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	bal, err := balancePaid(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	packs, err := packsPaid(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	refunds, err := refundSums(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	for _, s := range stores {
		id := s.Branch
		t, back, spent := takingsOf(methods[id], bal[id], packs[id]), refunds[id], bal[id].stored
		out[id] = &hqRecon{Rows: t.Rows, RefundCount: back.Count, HQFinRecon: HQFinRecon{Count: t.Count, Total: t.Total,
			Refunds: back.Total, Net: t.Total - back.Total, StoredSpent: spent.Principal + spent.Bonus}}
	}
	return out, nil
}

// hqRecons is hqTakings with the rest of a store's line on the head office's
// finance page and sales report (HQFinRecon).
func (a *App) hqRecons(ctx context.Context, stores []storeDays, brands []int64) (map[int64]*hqRecon, error) {
	out, err := a.hqTakings(ctx, stores, brands)
	if err != nil || len(stores) == 0 {
		return out, err
	}
	w := reconWin{many: stores}
	ids := make([]int64, len(stores))
	for i, s := range stores {
		ids[i] = s.Branch
	}
	counter, err := counterSums(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	gave, err := discountSums(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	stored, err := storedIn(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	problems, err := problemCounts(ctx, a.DB, ids, brands)
	if err != nil {
		return nil, err
	}
	fees, err := commissions(ctx, a.DB, w, 0, brands)
	if err != nil {
		return nil, err
	}
	for id, x := range out {
		d := discountsOf(counter[id], gave[id])
		x.Discounts, x.HQDiscounts = d.Total, d.HQ
		x.StoredIn = stored[id].takenIn()
		x.Problems, x.Commission = problems[id], fees[id]
	}
	return out, nil
}

// hqStoreNames is the names and the currencies of the stores.
type hqStoreName struct{ Name, Currency string }

func (a *App) hqStoreNames(ctx context.Context, ids []int64) (map[int64]hqStoreName, error) {
	return sumsByStore(ctx, a.DB, `SELECT id, name, currency FROM branches WHERE id = ANY($1)`, []any{ids},
		func(x *hqStoreName) []any { return []any{&x.Name, &x.Currency} })
}

// CheckHQViews checks rule LS6 of docs/PRICING_CHECK.md §2.2h for some stores
// and period: read together for the head office, every store has what its own
// reconciliation and bill say, and so has a brand of it where a store has
// several. It returns one line per difference (nil when there is none) and
// only reads.
func (a *App) CheckHQViews(ctx context.Context, ids []int64, from, to string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil // no store took anything yet: nothing differs
	}
	var bad []string
	same := func(what string, id int64, got *hqRecon, r *Reconcile) {
		if x := finRecon(r); got.HQFinRecon != x {
			bad = append(bad, fmt.Sprintf("LS6 %s %d: the head office shows %+v, its own page %+v", what, id, got.HQFinRecon, x))
		}
		if got.RefundCount != r.Refunds.Count {
			bad = append(bad, fmt.Sprintf("LS6 %s %d: %d refunds at the head office, %d on its own page", what, id, got.RefundCount, r.Refunds.Count))
		}
		if !reflect.DeepEqual(got.Rows, r.Rows) {
			bad = append(bad, fmt.Sprintf("LS6 %s %d: the head office's methods %+v, its own page's %+v", what, id, got.Rows, r.Rows))
		}
	}
	all := sameDays(ids, from, to)
	recons, err := a.hqRecons(ctx, all, nil)
	if err != nil {
		return nil, err
	}
	bills, err := billSums(ctx, a.DB, reconWin{many: all}, 0, nil)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		r, err := a.Reconciliation(ctx, id, nil, from, to)
		if err != nil {
			return nil, err
		}
		same("store", id, recons[id], r)
		b, err := a.BillSummary(ctx, id, nil, from, to)
		if err != nil {
			return nil, err
		}
		if x, y := finBill(bills[id]), finBill(*b); x != y {
			bad = append(bad, fmt.Sprintf("LS6 store %d: the head office's bill %+v, its own %+v", id, x, y))
		}
	}
	// the main brand of the stores of several brands, as the sales report
	// reads one brand of the chain
	var brands []int64
	var several []storeDays
	if err := rowsEach(ctx, a.DB, `SELECT branch_id, (array_agg(id ORDER BY is_main DESC, id))[1] FROM brands
		WHERE branch_id = ANY($1) GROUP BY branch_id HAVING count(*) > 1 ORDER BY branch_id`, []any{ids}, func(r pgx.Rows) error {
		d := storeDays{From: from, To: to}
		var brand int64
		if err := r.Scan(&d.Branch, &brand); err != nil {
			return err
		}
		several, brands = append(several, d), append(brands, brand)
		return nil
	}); err != nil {
		return nil, err
	}
	one, err := a.hqRecons(ctx, several, brands)
	if err != nil {
		return nil, err
	}
	for i, d := range several {
		r, err := a.Reconciliation(ctx, d.Branch, []int64{brands[i]}, from, to)
		if err != nil {
			return nil, err
		}
		same("brand", brands[i], one[d.Branch], r)
	}
	return bad, nil
}
