package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/brianabc121/waimai/internal/stock"

	"github.com/jackc/pgx/v5"
)

// The KC rules of docs/PRICING_CHECK.md §2.2g (docs/INVENTORY_DESIGN.md
// §20.2), checked on the stored books. They only read.

type checkMove struct {
	id, item    int64
	kind        string
	qty, amt    int64
	idem        string
	line        int64
	portions    int
	lineQty     int
	lineGone    bool
	orderClosed bool
}

// CheckStock checks one store's books (KC1–KC5): every book is the sum of
// its moves; an empty book is worth 0, one above zero at least 0, one below
// zero its quantity at the last purchase price; the last price is the last
// receipt; and replaying the moves from the first, every amount taken out
// is the average cost of the moment (the last of it taking all), every cost
// adjustment is the one the arithmetic gives, and the end is what is stored.
func (a *App) CheckStock(ctx context.Context, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var frozen bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname='stock_moves_frozen')`).Scan(&frozen); err != nil {
		return nil, err
	}
	if !frozen {
		fail("KC1 stock moves can be changed: the trigger is gone")
	}
	rows, err := a.DB.Query(ctx, `SELECT l.stock_item_id, l.qty, l.amount, l.last_amt, l.last_qty,
		COALESCE((SELECT sum(m.qty) FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id), 0),
		COALESCE((SELECT sum(m.amount) FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id), 0),
		COALESCE((SELECT m.amount FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id
			AND m.kind = 'receive' AND m.qty > 0 ORDER BY m.id DESC LIMIT 1), 0),
		COALESCE((SELECT m.qty FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id
			AND m.kind = 'receive' AND m.qty > 0 ORDER BY m.id DESC LIMIT 1), 0)
		FROM stock_levels l WHERE l.branch_id = $1 ORDER BY l.stock_item_id`, branchID)
	if err != nil {
		return nil, err
	}
	stored := map[int64]stock.Level{}
	for rows.Next() {
		var id, sq, sa, la, lq int64
		var l stock.Level
		if err := rows.Scan(&id, &l.Qty, &l.Amount, &l.LastAmt, &l.LastQty, &sq, &sa, &la, &lq); err != nil {
			rows.Close()
			return nil, err
		}
		stored[id] = l
		if l.Qty != sq || l.Amount != sa {
			fail("KC2 stock item %d: the book says %d / %d, its moves add up to %d / %d", id, l.Qty, l.Amount, sq, sa)
		}
		if l.LastAmt != la || l.LastQty != lq {
			fail("KC3 stock item %d: the last price %d for %d, the last receipt %d for %d", id, l.LastAmt, l.LastQty, la, lq)
		}
		switch {
		case l.Qty == 0 && l.Amount != 0:
			fail("KC3 stock item %d: an empty book worth %d", id, l.Amount)
		case l.Qty > 0 && l.Amount < 0:
			fail("KC3 stock item %d: %d worth %d", id, l.Qty, l.Amount)
		case l.Qty < 0 && l.Amount != l.AtLast(l.Qty):
			fail("KC3 stock item %d: %d below zero worth %d, want %d", id, l.Qty, l.Amount, l.AtLast(l.Qty))
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mrows, err := a.DB.Query(ctx, `SELECT id, stock_item_id, kind, qty, amount, COALESCE(idem, '') FROM stock_moves
		WHERE branch_id=$1 ORDER BY stock_item_id, id`, branchID)
	if err != nil {
		return nil, err
	}
	byItem := map[int64][]checkMove{}
	for mrows.Next() {
		var m checkMove
		if err := mrows.Scan(&m.id, &m.item, &m.kind, &m.qty, &m.amt, &m.idem); err != nil {
			mrows.Close()
			return nil, err
		}
		byItem[m.item] = append(byItem[m.item], m)
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return nil, err
	}
	for item, ms := range byItem {
		l, ok := stored[item]
		if !ok {
			fail("KC2 stock item %d has moves but no book", item)
			continue
		}
		end, msg := replayStock(ms)
		for _, s := range msg {
			fail("KC5 stock item %d: %s", item, s)
		}
		if end.Qty != l.Qty || end.Amount != l.Amount {
			fail("KC5 stock item %d: replayed %d / %d, stored %d / %d", item, end.Qty, end.Amount, l.Qty, l.Amount)
		}
	}
	return bad, nil
}

// replayStock runs a book's moves through the arithmetic of package stock.
func replayStock(ms []checkMove) (stock.Level, []string) {
	var l stock.Level
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var adj int64
	expect := false
	for i := 0; i < len(ms); i++ {
		m := ms[i]
		if expect {
			expect = false
			if m.kind == "cost_adjust" && m.qty == 0 {
				if m.amt != adj {
					fail("move %d: a cost adjustment of %d, the arithmetic gives %d", m.id, m.amt, adj)
					l.Amount += m.amt - adj
				}
				continue
			}
			fail("move %d: a cost adjustment of %d was due before it", m.id, adj)
			l.Amount -= adj // what is stored lacks it
		}
		switch {
		case m.kind == "receive" && m.qty > 0:
			l, adj = stock.In(l, m.qty, m.amt, true)
			expect = adj != 0
		case (m.kind == "sale" || m.kind == "adjust" || m.kind == "count_loss") && m.qty < 0:
			var want int64
			l, want = stock.Out(l, -m.qty)
			if -m.amt != want {
				fail("KC4 move %d took %d out at %d, the average cost gives %d", m.id, -m.qty, -m.amt, want)
				l.Amount += want + m.amt
			}
		case (m.kind == "adjust" || m.kind == "count_gain") && m.qty > 0:
			if want := l.Worth(m.qty); m.amt != want {
				fail("KC4 move %d put %d in at %d, it is worth %d", m.id, m.qty, m.amt, want)
			}
			l, adj = stock.In(l, m.qty, m.amt, false)
			expect = adj != 0
		case m.kind == "refill" && m.qty > 0:
			// 今日备货: filled up at the last purchase price, or at nothing
			// when it was never bought (§6.4)
			if want := l.AtLast(m.qty); m.amt != want {
				fail("KC4 move %d filled %d up at %d, the last price gives %d", m.id, m.qty, m.amt, want)
			}
			l, adj = stock.In(l, m.qty, m.amt, false)
			expect = adj != 0
		case m.kind == "sale_back":
			// a portion that was made: back and out again as 退货损耗, the
			// same quantity and amount (KC6)
			if i+1 < len(ms) && ms[i+1].kind == "void_waste" {
				w := ms[i+1]
				if w.qty != -m.qty || w.amt != -m.amt || strings.TrimPrefix(w.idem, "waste:") != strings.TrimPrefix(m.idem, "back:") {
					fail("KC6 move %d: the waste %d / %d is not what came back %d / %d", w.id, w.qty, w.amt, m.qty, m.amt)
				}
				i++
				continue
			}
			l, adj = stock.In(l, m.qty, m.amt, false)
			expect = adj != 0
		default:
			fail("move %d: a %s of %d / %d out of place", m.id, m.kind, m.qty, m.amt)
			l.Qty += m.qty
			l.Amount += m.amt
		}
	}
	if expect {
		fail("the last move wanted a cost adjustment of %d", adj)
		l.Amount -= adj
	}
	return l, bad
}

// checkOrderStock checks what an order took from stock (KC6): no line takes
// a stock item twice; a rejected or cancelled order holds nothing out; a
// voided line holds nothing; a line holds out what it took for the
// portions it still has (to the rounding of each giving back); every waste
// is what came back with it.
func checkOrderStock(ctx context.Context, q Querier, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	rows, err := q.Query(ctx, `SELECT m.order_item_id, m.stock_item_id, m.kind, m.qty, m.amount, COALESCE(m.portions, 0), COALESCE(m.idem, ''),
		oi.qty, oi.prep_status = 'cancelled', o.acceptance_status IN ('rejected', 'cancelled')
		FROM stock_moves m JOIN order_items oi ON oi.id = m.order_item_id JOIN orders o ON o.id = m.order_id
		WHERE m.order_id=$1 ORDER BY m.id`, orderID)
	if err != nil {
		return nil, err
	}
	type key struct{ line, item int64 }
	type held struct {
		sold, soldAmt, back, backAmt int64
		portions, lineQty, backs     int
		gone, closed                 bool
	}
	h := map[key]*held{}
	backs := map[string][2]int64{}
	var wastes []checkMove
	for rows.Next() {
		var m checkMove
		if err := rows.Scan(&m.line, &m.item, &m.kind, &m.qty, &m.amt, &m.portions, &m.idem, &m.lineQty, &m.lineGone,
			&m.orderClosed); err != nil {
			rows.Close()
			return nil, err
		}
		k := key{m.line, m.item}
		x := h[k]
		if x == nil {
			x = &held{lineQty: m.lineQty, gone: m.lineGone, closed: m.orderClosed}
			h[k] = x
		}
		switch m.kind {
		case "sale":
			if x.portions != 0 {
				fail("KC6 line %d took stock item %d twice", m.line, m.item)
			}
			x.sold, x.soldAmt, x.portions = -m.qty, -m.amt, m.portions
		case "sale_back":
			x.back += m.qty
			x.backAmt += m.amt
			x.backs++
			backs[strings.TrimPrefix(m.idem, "back:")] = [2]int64{m.qty, m.amt}
		case "void_waste":
			wastes = append(wastes, m)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for k, x := range h {
		netQ, netA := x.sold-x.back, x.soldAmt-x.backAmt
		switch {
		case x.closed || x.gone:
			if netQ != 0 || netA != 0 {
				fail("KC6 line %d still holds %d / %d of stock item %d", k.line, netQ, netA, k.item)
			}
		case x.portions > 0:
			want := stock.MulDiv(x.sold, int64(x.lineQty), int64(x.portions))
			if d := netQ - want; d > int64(x.backs) || d < -int64(x.backs) {
				fail("KC6 line %d holds %d of stock item %d for %d of %d portions, want about %d", k.line, netQ, k.item,
					x.lineQty, x.portions, want)
			}
		}
	}
	for _, w := range wastes {
		b, ok := backs[strings.TrimPrefix(w.idem, "waste:")]
		if !ok || b[0] != -w.qty || b[1] != -w.amt {
			fail("KC6 the waste of line %d (%d / %d) is not what came back", w.line, w.qty, w.amt)
		}
	}
	// what the order itself took (每张外卖单另扣的东西): once for each stock
	// item, on a takeout order; all of it back when the order closed, none
	// of it back while it stands
	type extra struct {
		sales, backs   int
		sold, back     int64
		soldAmt, bAmt  int64
		closed, onSite bool
	}
	ex := map[int64]*extra{}
	if err := rowsEach(ctx, q, `SELECT m.stock_item_id, m.kind, m.qty, m.amount, o.acceptance_status IN ('rejected', 'cancelled'),
		o.service_type NOT IN ('delivery', 'pickup')
		FROM stock_moves m JOIN orders o ON o.id = m.order_id
		WHERE m.order_id=$1 AND m.order_item_id IS NULL AND m.kind IN ('sale', 'sale_back') ORDER BY m.id`, []any{orderID},
		func(r pgx.Rows) error {
			var item, qty, amt int64
			var kind string
			var closed, onSite bool
			if err := r.Scan(&item, &kind, &qty, &amt, &closed, &onSite); err != nil {
				return err
			}
			x := ex[item]
			if x == nil {
				x = &extra{closed: closed, onSite: onSite}
				ex[item] = x
			}
			if kind == "sale" {
				x.sales++
				x.sold, x.soldAmt = -qty, -amt
			} else {
				x.backs++
				x.back, x.bAmt = x.back+qty, x.bAmt+amt
			}
			return nil
		}); err != nil {
		return nil, err
	}
	for item, x := range ex {
		switch {
		case x.onSite:
			fail("KC6 order %d is not takeout but took stock item %d for itself", orderID, item)
		case x.sales != 1:
			fail("KC6 order %d took stock item %d for itself %d times", orderID, item, x.sales)
		case x.closed && (x.sold != x.back || x.soldAmt != x.bAmt):
			fail("KC6 order %d still holds %d / %d of stock item %d for itself", orderID, x.sold-x.back, x.soldAmt-x.bAmt, item)
		case !x.closed && x.backs > 0:
			fail("KC6 order %d gave back stock item %d it took for itself, but stands", orderID, item)
		}
	}
	return bad, nil
}

// CheckAllStock checks the books of every store with moves since since.
func (a *App) CheckAllStock(ctx context.Context, branches []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	for _, b := range branches {
		bad, err := a.CheckStock(ctx, b)
		if err != nil {
			return nil, fmt.Errorf("store %d: %w", b, err)
		}
		if len(bad) > 0 {
			out[b] = bad
		}
	}
	return out, nil
}
