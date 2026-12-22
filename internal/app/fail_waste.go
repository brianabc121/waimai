package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// 送失败带回走报损 (docs/FAIL_WASTE_STATS_DESIGN.md §3, rule SB5): a failed
// delivery closed writes a waste (报损单) of what came back with it, of the
// built-in reason 送失败带回 (failed_delivery), tied to the order. Each line
// is wasted unless some of its portions go back into stock (an unopened
// drink): those come back as a cancelled order's do, at what they were
// taken at (KC4). The wasted portions come back and go out again as 送失败
// 损耗 (fail_waste) at the same quantity and amount, so the book does not
// change (KC6); what the order itself took (the bag) is wasted with them.
// The waste takes effect at once: the close is the decision (Q2).

// FailBackLine is how many portions of a line of the order go back into
// stock; the rest of it is wasted.
type FailBackLine struct {
	ItemID  int64 `json:"order_item_id"`
	PutBack int   `json:"put_back"`
}

// FailGoodsLine is a line of the order as the close dialog lists it: the
// portions it still has, whether it took anything from stock, and what it
// still holds of the stock (for who may see costs).
type FailGoodsLine struct {
	ItemID int64  `json:"order_item_id"`
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Stock  bool   `json:"stock"`
	Cost   *int64 `json:"cost,omitempty"`
}

// FailGood is a line of the order on its waste: the portions wasted and put
// back (the waste's goods).
type FailGood struct {
	Name string `json:"name"`
	Qty  int    `json:"qty"`
	Back int    `json:"back,omitempty"`
}

// failGoods are the lines of a failed delivery the close dialog lists,
// whether the order itself still holds some of the stock (a bag) and, for
// who may see costs, what.
func failGoods(ctx context.Context, q Querier, orderID int64, costs bool) ([]FailGoodsLine, bool, *int64, error) {
	lines := []FailGoodsLine{}
	var extra int64
	err := rowsEach(ctx, q, `SELECT oi.id, oi.name, oi.qty, x.n IS NOT NULL, COALESCE(x.amt, 0)
		FROM order_items oi LEFT JOIN (SELECT order_item_id, count(*) AS n, -sum(amount) AS amt FROM stock_moves
			WHERE order_id=$1 AND kind IN ('sale', 'sale_back') GROUP BY 1) x ON x.order_item_id = oi.id
		WHERE oi.order_id=$1 AND oi.prep_status <> 'cancelled' ORDER BY oi.id`, []any{orderID}, func(r pgx.Rows) error {
		var l FailGoodsLine
		var amt int64
		if err := r.Scan(&l.ItemID, &l.Name, &l.Qty, &l.Stock, &amt); err != nil {
			return err
		}
		if costs && l.Stock {
			l.Cost = &amt
		}
		lines = append(lines, l)
		return nil
	})
	if err != nil {
		return nil, false, nil, err
	}
	var extras bool
	if err := q.QueryRow(ctx, `SELECT COALESCE(-sum(amount), 0), COALESCE(sum(qty) <> 0 OR sum(amount) <> 0, false) FROM stock_moves
		WHERE order_id=$1 AND order_item_id IS NULL AND kind IN ('sale', 'sale_back')`, orderID).Scan(&extra, &extras); err != nil {
		return nil, false, nil, err
	}
	if !costs {
		return lines, extras, nil, nil
	}
	return lines, extras, &extra, nil
}

// failLine is a line of a failed delivery that came back: stock says it took
// from stock, so that it can be wasted or put back.
type failLine struct {
	id    int64
	name  string
	qty   int
	stock bool
}

func failLines(ctx context.Context, q Querier, orderID int64) ([]failLine, error) {
	var lines []failLine
	err := rowsEach(ctx, q, `SELECT oi.id, oi.name, oi.qty, EXISTS (SELECT 1 FROM stock_moves m WHERE m.order_item_id = oi.id
			AND m.kind IN ('sale', 'sale_back'))
		FROM order_items oi WHERE oi.order_id=$1 AND oi.prep_status <> 'cancelled' ORDER BY oi.id`, []any{orderID}, func(r pgx.Rows) error {
		var l failLine
		err := r.Scan(&l.id, &l.name, &l.qty, &l.stock)
		lines = append(lines, l)
		return err
	})
	return lines, err
}

// failPut is how many portions of each line go back into stock, as the
// staff said: only of lines that took from stock, each once, 0 to all of it.
func failPut(lines []failLine, back []FailBackLine) (map[int64]int, error) {
	put := map[int64]int{}
	for _, b := range back {
		if b.PutBack == 0 {
			continue
		}
		i := slices.IndexFunc(lines, func(l failLine) bool { return l.id == b.ItemID })
		if i < 0 {
			return nil, ErrValidation("no such line on the order")
		}
		if _, twice := put[b.ItemID]; twice {
			return nil, ErrValidation("a line is given twice")
		}
		if !lines[i].stock {
			return nil, ErrValidation("only what takes from stock goes back into it")
		}
		if b.PutBack < 0 || b.PutBack > lines[i].qty {
			return nil, ErrValidation(fmt.Sprintf("put back 0 to %d of %s", lines[i].qty, lines[i].name))
		}
		put[b.ItemID] = b.PutBack
	}
	return put, nil
}

// failBag is whether the order itself still holds stock out (a bag).
func failBag(ctx context.Context, q Querier, orderID int64) (bool, error) {
	var extras bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE order_id=$1 AND order_item_id IS NULL
		AND kind IN ('sale', 'sale_back') GROUP BY stock_item_id HAVING sum(qty) <> 0 OR sum(amount) <> 0)`, orderID).Scan(&extras)
	return extras, err
}

// failWastes is the rule of what a close wastes (SB5, SB-S9), for the close
// and for its plan alike: a line of stock is wasted but what of it is put
// back; the bag goes with the goods, back only when every line of stock came
// back whole (none to put back: wasted). wasted: a waste is written.
func failWastes(lines []failLine, put map[int64]int, extras bool) (allBack, wasted bool) {
	some := false
	for _, l := range lines {
		if l.stock {
			some = true
			wasted = wasted || l.qty > put[l.id]
		}
	}
	allBack = some && !wasted
	return allBack, wasted || (extras && !allBack)
}

// FailPlanLine is one line of a close's plan: how many portions are wasted
// and put back and, for who may see costs, what the waste of it takes.
type FailPlanLine struct {
	ItemID int64  `json:"order_item_id"`
	Wasted int    `json:"wasted"`
	Back   int    `json:"back"`
	Cost   *int64 `json:"cost,omitempty"`
}

// failPlanGoods is what stockFailBack would do with back, nothing written:
// each line's share of what it took goes back stock item by stock item
// (stock.Share, KC4), as stockGiveBack does it, so the numbers are the ones
// the waste will hold. cost and costBack are nil for who may not see costs.
func failPlanGoods(ctx context.Context, q Querier, orderID int64, back []FailBackLine, costs bool) (plan []FailPlanLine, n, nBack int,
	bagBack, wastes bool, cost, costBack *int64, err error) {
	lines, err := failLines(ctx, q, orderID)
	if err != nil {
		return nil, 0, 0, false, false, nil, nil, err
	}
	put, err := failPut(lines, back)
	if err != nil {
		return nil, 0, 0, false, false, nil, nil, err
	}
	extras, err := failBag(ctx, q, orderID)
	if err != nil {
		return nil, 0, 0, false, false, nil, nil, err
	}
	// what each line holds of each stock item
	type held struct{ qty, amt int64 }
	holds := map[int64][]held{}
	var bag int64
	if err := rowsEach(ctx, q, `SELECT COALESCE(order_item_id, 0), -sum(qty), -sum(amount) FROM stock_moves
		WHERE order_id=$1 AND kind IN ('sale', 'sale_back') GROUP BY order_item_id, stock_item_id`, []any{orderID}, func(r pgx.Rows) error {
		var line int64
		var h held
		if err := r.Scan(&line, &h.qty, &h.amt); err != nil {
			return err
		}
		if line == 0 {
			bag += h.amt
		} else if h.qty != 0 || h.amt != 0 {
			holds[line] = append(holds[line], h)
		}
		return nil
	}); err != nil {
		return nil, 0, 0, false, false, nil, nil, err
	}
	allBack, wastes := failWastes(lines, put, extras)
	var out, in int64
	plan = []FailPlanLine{}
	for _, l := range lines {
		p := FailPlanLine{ItemID: l.id, Wasted: l.qty - put[l.id], Back: put[l.id]}
		if l.stock {
			n, nBack = n+p.Wasted, nBack+p.Back
			var took, goes int64
			for _, h := range holds[l.id] {
				_, amt := stock.Share(h.qty, h.amt, put[l.id], l.qty)
				took, goes = took+h.amt, goes+amt
			}
			out, in = out+took-goes, in+goes
			if costs {
				c := took - goes
				p.Cost = &c
			}
		}
		plan = append(plan, p)
	}
	if extras && allBack {
		in += bag
	} else if extras {
		out += bag
	}
	if costs {
		cost, costBack = &out, &in
	}
	return plan, n, nBack, extras && allBack, wastes, cost, costBack, nil
}

// stockFailBack puts back what is to go back and writes the waste of the
// rest (SB5); none when nothing is wasted (the store keeps no stock, or all
// of it went back). It answers the waste, its number and its total.
func stockFailBack(ctx context.Context, tx pgx.Tx, branchID, orderID int64, back []FailBackLine, photos []int64, actor Actor) (int64, string, int64, error) {
	lines, err := failLines(ctx, tx, orderID)
	if err != nil {
		return 0, "", 0, err
	}
	put, err := failPut(lines, back)
	if err != nil {
		return 0, "", 0, err
	}
	// the order itself took (a bag): wasted with the rest
	extras, err := failBag(ctx, tx, orderID)
	if err != nil {
		return 0, "", 0, err
	}
	// the bag goes with the goods: back when every line of stock came back
	// whole (SB-S9), else wasted with the rest (none to put back: wasted)
	goods := []FailGood{}
	for _, l := range lines {
		goods = append(goods, FailGood{Name: l.name, Qty: l.qty - put[l.id], Back: put[l.id]})
	}
	_, wasted := failWastes(lines, put, extras)
	// what goes back, first
	for _, l := range lines {
		if k := put[l.id]; k > 0 {
			if err := stockGiveBack(ctx, tx, l.id, k, l.qty, fmt.Sprintf("failput:%d", l.id), "", nil, actor); err != nil {
				return 0, "", 0, err
			}
		}
	}
	if !wasted {
		// all came back: the bag is all the order still holds out, back as a
		// cancelled order's
		if extras {
			if err := stockGiveBackOrder(ctx, tx, orderID, actor); err != nil {
				return 0, "", 0, err
			}
		}
		if len(put) == 0 && !extras {
			return 0, "", 0, nil
		}
		return 0, "", 0, branchChanged(ctx, tx, branchID)
	}
	mid, err := merchantOfBranch(ctx, tx, branchID)
	if err != nil {
		return 0, "", 0, err
	}
	if err := seedWasteReasons(ctx, tx, mid); err != nil {
		return 0, "", 0, err
	}
	var reason int64
	if err := tx.QueryRow(ctx, `SELECT id FROM waste_reasons WHERE merchant_id=$1 AND code='failed_delivery'`, mid).Scan(&reason); err != nil {
		return 0, "", 0, err
	}
	n, err := nextDocSeq(ctx, tx, branchID, "waste")
	if err != nil {
		return 0, "", 0, err
	}
	gs, err := json.Marshal(goods)
	if err != nil {
		return 0, "", 0, err
	}
	var doc int64
	user := moveUser(actor)
	if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, total, created_by, reason_id, fail_order_id, goods,
			posted_at, posted_by)
		VALUES ($1, 'waste', $2, 'posted', 0, $3, $4, $5, $6, now(), $3) RETURNING id`,
		branchID, n, user, reason, orderID, gs).Scan(&doc); err != nil {
		return 0, "", 0, err
	}
	// the rest of each line, then what the order itself took
	for _, l := range lines {
		if k := l.qty - put[l.id]; l.stock && k > 0 {
			if err := stockGiveBack(ctx, tx, l.id, k, k, fmt.Sprintf("fail:%d", l.id), "fail_waste", &doc, actor); err != nil {
				return 0, "", 0, err
			}
		}
	}
	if extras {
		if err := failExtras(ctx, tx, orderID, doc, actor); err != nil {
			return 0, "", 0, err
		}
	}
	// its lines: each stock item, what went out of it
	var total int64
	if err := tx.QueryRow(ctx, `WITH x AS (INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_name, unit_qty, qty, amount, sort)
			SELECT $1, m.stock_item_id, s.unit, -sum(m.qty), -sum(m.qty), -sum(m.amount), row_number() OVER (ORDER BY m.stock_item_id)
			FROM stock_moves m JOIN stock_items s ON s.id = m.stock_item_id WHERE m.doc_id=$1 AND m.kind='fail_waste'
			GROUP BY m.stock_item_id, s.unit RETURNING amount)
		SELECT COALESCE(sum(amount), 0) FROM x`, doc).Scan(&total); err != nil {
		return 0, "", 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_docs SET total=$2 WHERE id=$1`, doc, total); err != nil {
		return 0, "", 0, err
	}
	if len(photos) > 0 {
		photos = slices.Compact(slices.Sorted(slices.Values(photos)))
		if len(photos) > wastePhotosMax {
			return 0, "", 0, ErrValidation("at most 3 photos")
		}
		// the staff's own, as a waste's (createWaste)
		var by *int64
		if actor.Type == "staff" {
			by = &actor.ID
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1 WHERE id = ANY($2) AND branch_id=$3 AND doc_id IS NULL
			AND request_id IS NULL AND ($4::bigint IS NULL OR created_by=$4)`, doc, photos, branchID, by)
		if err != nil {
			return 0, "", 0, err
		}
		if tag.RowsAffected() != int64(len(photos)) {
			return 0, "", 0, ErrValidation("no such photo")
		}
	}
	return doc, docNo("waste", n), total, branchChanged(ctx, tx, branchID)
}

// failExtras wastes what the order itself took (a bag) on the waste doc: it
// comes back and goes out again, the book as it was.
func failExtras(ctx context.Context, tx pgx.Tx, orderID, doc int64, actor Actor) error {
	type held struct{ branch, item, qty, amt int64 }
	var hs []held
	if err := rowsEach(ctx, tx, `SELECT branch_id, stock_item_id, -sum(qty), -sum(amount) FROM stock_moves
		WHERE order_id=$1 AND order_item_id IS NULL AND kind IN ('sale', 'sale_back') GROUP BY branch_id, stock_item_id
		HAVING sum(qty) <> 0 OR sum(amount) <> 0 ORDER BY stock_item_id`, []any{orderID}, func(r pgx.Rows) error {
		var h held
		err := r.Scan(&h.branch, &h.item, &h.qty, &h.amt)
		hs = append(hs, h)
		return err
	}); err != nil || len(hs) == 0 {
		return err
	}
	ids := make([]int64, len(hs))
	for i, h := range hs {
		ids[i] = h.item
	}
	if _, err := lockLevels(ctx, tx, hs[0].branch, ids); err != nil {
		return err
	}
	user := moveUser(actor)
	order := orderID
	for _, h := range hs {
		if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "sale_back", qty: h.qty, amount: h.amt,
			orderID: &order, userID: user, note: "takeout", idem: fmt.Sprintf("back:fail:%d:x%d", orderID, h.item)}); err != nil {
			return err
		}
		if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "fail_waste", qty: -h.qty, amount: -h.amt,
			orderID: &order, docID: &doc, userID: user, note: "takeout", idem: fmt.Sprintf("waste:fail:%d:x%d", orderID, h.item)}); err != nil {
			return err
		}
	}
	return nil
}

// recordFail keeps a failed delivery for the store's statistics (§4.3): a
// rider's (riderID) or a courier's (jobID).
func recordFail(ctx context.Context, tx pgx.Tx, branchID, orderID int64, riderID, jobID *int64, code, words string, actor Actor) error {
	var by *int64
	if actor.Type == "rider" || actor.Type == "staff" {
		by = &actor.ID
	}
	_, err := tx.Exec(ctx, `INSERT INTO delivery_fails (branch_id, order_id, rider_id, courier_job_id, code, words, by_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, branchID, orderID, riderID, jobID, code, words, by)
	return err
}

// putBack is what went back, for the record: line → portions.
func putBack(back []FailBackLine) map[string]int {
	out := map[string]int{}
	for _, b := range back {
		if b.PutBack > 0 {
			out[fmt.Sprint(b.ItemID)] = b.PutBack
		}
	}
	return out
}
