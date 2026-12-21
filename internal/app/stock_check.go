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
	// the order is a failed delivery closed (送失败损耗 may stand on it)
	failClosed bool
	// goods given for nothing: no purchase, the last price left alone
	gift bool
}

// CheckStock checks one store's books (KC1–KC5): every book is the sum of
// its moves; an empty book is worth 0, one above zero at least 0, one below
// zero its quantity at the last purchase price; the last price is the last
// receipt; and replaying the moves from the first, every amount taken out
// is the average cost of the moment (the last of it taking all), every cost
// adjustment is the one the arithmetic gives, and the end is what is stored.
func (a *App) CheckStock(ctx context.Context, branchID int64) ([]string, error) {
	return checkStock(ctx, a.DB, branchID)
}

// checkStock is CheckStock on any connection (a test may check inside a
// transaction it then rolls back, since stock moves can't be taken away).
func checkStock(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var frozen bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname='stock_moves_frozen')`).Scan(&frozen); err != nil {
		return nil, err
	}
	if !frozen {
		fail("KC1 stock moves can be changed: the trigger is gone")
	}
	rows, err := q.Query(ctx, `SELECT l.stock_item_id, l.qty, l.amount, l.last_amt, l.last_qty,
		COALESCE((SELECT sum(m.qty) FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id), 0),
		COALESCE((SELECT sum(m.amount) FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id), 0),
		COALESCE((SELECT m.amount FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id
			AND m.kind IN ('receive', 'make_in', 'transfer_in') AND m.qty > 0 AND NOT m.gift ORDER BY m.id DESC LIMIT 1), 0),
		COALESCE((SELECT m.qty FROM stock_moves m WHERE m.branch_id = l.branch_id AND m.stock_item_id = l.stock_item_id
			AND m.kind IN ('receive', 'make_in', 'transfer_in') AND m.qty > 0 AND NOT m.gift ORDER BY m.id DESC LIMIT 1), 0)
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
	mrows, err := q.Query(ctx, `SELECT id, stock_item_id, kind, qty, amount, COALESCE(idem, ''), gift FROM stock_moves
		WHERE branch_id=$1 ORDER BY stock_item_id, id`, branchID)
	if err != nil {
		return nil, err
	}
	byItem := map[int64][]checkMove{}
	for mrows.Next() {
		var m checkMove
		if err := mrows.Scan(&m.id, &m.item, &m.kind, &m.qty, &m.amt, &m.idem, &m.gift); err != nil {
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
	msg, err := checkWastes(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, msg...)
	if msg, err = checkPurchases(ctx, q, branchID); err != nil {
		return nil, err
	}
	bad = append(bad, msg...)
	if msg, err = checkMakes(ctx, q, branchID); err != nil {
		return nil, err
	}
	bad = append(bad, msg...)
	if msg, err = checkTransfers(ctx, q, branchID); err != nil {
		return nil, err
	}
	bad = append(bad, msg...)
	if msg, err = checkBatches(ctx, q, branchID); err != nil {
		return nil, err
	}
	return append(bad, msg...), nil
}

// checkPurchases checks the store's receipts, returns and orders (KC12, the
// goods' side; the money's side is BALANCE_CHECK.md W37–W40): a receipt's
// total is its lines', each stock item came in once at its lines' quantity
// and amount, and one corrected went back out at exactly that; a return's
// total is its lines', each went out at its lines'; an order moves nothing.
// A note's discount or tax was shared into a receipt's lines as KC17 says.
func checkPurchases(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	if err := rowsEach(ctx, q, `SELECT d.kind, d.seq, d.total, COALESCE((SELECT sum(l.amount) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)
		FROM stock_docs d WHERE d.branch_id = $1 AND d.kind IN ('receive', 'return')
			AND d.total <> COALESCE((SELECT sum(l.amount) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)`, []any{branchID},
		func(r pgx.Rows) error {
			var kind string
			var seq int
			var total, lines int64
			if err := r.Scan(&kind, &seq, &total, &lines); err != nil {
				return err
			}
			fail("KC12 %s: the total %d, its lines %d", docNo(kind, seq), total, lines)
			return nil
		}); err != nil {
		return nil, err
	}
	// per document and stock item: the lines, and the moves of each kind
	if err := rowsEach(ctx, q, `WITH l AS (SELECT d.id, d.kind, d.seq, d.status, x.stock_item_id AS item, sum(x.qty) AS qty, sum(x.amount) AS amt
			FROM stock_docs d JOIN stock_doc_lines x ON x.doc_id = d.id
			WHERE d.branch_id = $1 AND d.kind IN ('receive', 'return', 'order') GROUP BY 1, 2, 3, 4, 5),
		m AS (SELECT m.doc_id AS id, m.stock_item_id AS item,
				COALESCE(sum(m.qty) FILTER (WHERE m.kind = 'receive'), 0) AS in_q, COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'receive'), 0) AS in_a,
				COALESCE(sum(m.qty) FILTER (WHERE m.kind = 'receive_back'), 0) AS back_q,
				COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'receive_back'), 0) AS back_a,
				COALESCE(sum(m.qty) FILTER (WHERE m.kind = 'supplier_return'), 0) AS out_q,
				COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'supplier_return'), 0) AS out_a,
				count(*) FILTER (WHERE m.kind NOT IN ('receive', 'receive_back', 'supplier_return', 'cost_adjust')) AS other
			FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id
			WHERE m.branch_id = $1 AND d.kind IN ('receive', 'return', 'order') GROUP BY 1, 2)
		SELECT COALESCE(l.kind, d.kind), COALESCE(l.seq, d.seq), COALESCE(l.status, d.status), COALESCE(l.item, m.item),
			COALESCE(l.qty, 0), COALESCE(l.amt, 0), COALESCE(m.in_q, 0), COALESCE(m.in_a, 0), COALESCE(m.back_q, 0), COALESCE(m.back_a, 0),
			COALESCE(m.out_q, 0), COALESCE(m.out_a, 0), COALESCE(m.other, 0)
		FROM l FULL JOIN m ON m.id = l.id AND m.item = l.item LEFT JOIN stock_docs d ON d.id = m.id`, []any{branchID},
		func(r pgx.Rows) error {
			var kind, status string
			var seq int
			var item, q, a, inQ, inA, backQ, backA, outQ, outA, other int64
			if err := r.Scan(&kind, &seq, &status, &item, &q, &a, &inQ, &inA, &backQ, &backA, &outQ, &outA, &other); err != nil {
				return err
			}
			no := docNo(kind, seq)
			if other > 0 {
				fail("KC12 %s stock item %d: moves of another kind", no, item)
			}
			switch kind {
			case "order":
				if inQ != 0 || backQ != 0 || outQ != 0 || inA != 0 || backA != 0 || outA != 0 {
					fail("KC12 %s: an order moved stock item %d", no, item)
				}
			case "receive":
				if inQ != q || inA != a {
					fail("KC12 %s stock item %d: came in %d / %d, its lines say %d / %d", no, item, inQ, inA, q, a)
				}
				wantQ, wantA := int64(0), int64(0)
				if status == "voided" {
					wantQ, wantA = -q, -a
				}
				if backQ != wantQ || backA != wantA || outQ != 0 || outA != 0 {
					fail("KC12 %s (%s) stock item %d: went back %d / %d, want %d / %d", no, status, item, backQ, backA, wantQ, wantA)
				}
			case "return":
				if outQ != -q || outA != -a || inQ != 0 || backQ != 0 {
					fail("KC12 %s stock item %d: went out %d / %d, its lines say %d / %d", no, item, -outQ, -outA, q, a)
				}
			}
			return nil
		}); err != nil {
		return nil, err
	}
	// a note's whole-note discount or tax shared into the receipt's lines
	// (KC17): it adds up to the receipt's adjust; replayed off the lines'
	// amounts before it, each line got what it got; a line given for
	// nothing, all refused, or at 0 got none; none went below 0
	type spreadLine struct {
		amt, alloc, qty int64
		gift            bool
	}
	docs := map[int64]*struct {
		no     string
		adjust int64
		lines  []spreadLine
	}{}
	var order []int64
	if err := rowsEach(ctx, q, `SELECT d.id, d.seq, d.adjust, l.amount, l.alloc, l.qty, l.gift FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		WHERE d.branch_id = $1 AND d.kind = 'receive' AND (d.adjust <> 0 OR EXISTS (SELECT 1 FROM stock_doc_lines x WHERE x.doc_id = d.id AND x.alloc <> 0))
		ORDER BY d.id, l.sort, l.id`, []any{branchID}, func(r pgx.Rows) error {
		var id, adjust int64
		var seq int
		var l spreadLine
		if err := r.Scan(&id, &seq, &adjust, &l.amt, &l.alloc, &l.qty, &l.gift); err != nil {
			return err
		}
		d := docs[id]
		if d == nil {
			d = &struct {
				no     string
				adjust int64
				lines  []spreadLine
			}{no: docNo("receive", seq), adjust: adjust}
			docs[id] = d
			order = append(order, id)
		}
		d.lines = append(d.lines, l)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, id := range order {
		d := docs[id]
		base := make([]int64, len(d.lines))
		in := make([]bool, len(d.lines))
		var sum int64
		for i, l := range d.lines {
			base[i] = l.amt - l.alloc
			in[i] = !l.gift && l.qty > 0 && base[i] > 0
			sum += l.alloc
			if l.amt < 0 || !in[i] && l.alloc != 0 {
				fail("KC17 %s line %d: %d shared into a line of %d", d.no, i+1, l.alloc, l.amt)
			}
		}
		if sum != d.adjust {
			fail("KC17 %s: %d shared into the lines, the note's %d", d.no, sum, d.adjust)
			continue
		}
		want := stock.Spread(d.adjust, base, in)
		if want == nil {
			fail("KC17 %s: %d cannot be shared into its lines", d.no, d.adjust)
			continue
		}
		for i, l := range d.lines {
			if want[i] != l.alloc {
				fail("KC17 %s line %d: got %d, shared again %d", d.no, i+1, l.alloc, want[i])
			}
		}
	}
	return bad, nil
}

// checkWastes checks the store's wastes (KC14): one that waits, was sent
// back or taken back before it took effect moved nothing; one that took
// effect took each line out once, at the line's amount, and the total is
// the lines'; one undone brought each line back once at what it went out at.
func checkWastes(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	type doc struct {
		status         string
		posted         bool
		total, lineSum int64
	}
	docs := map[int64]*doc{}
	// a failed delivery's waste (SB5) went out as 送失败损耗, a move for each
	// line of the order that took the stock item: they add up to its line
	err := rowsEach(ctx, q, `SELECT d.id, d.status, d.posted_at IS NOT NULL, d.total, l.id, l.qty, l.amount, d.fail_order_id IS NOT NULL,
			count(m.id) FILTER (WHERE m.kind = (CASE WHEN d.fail_order_id IS NULL THEN 'waste' ELSE 'fail_waste' END)),
			COALESCE(sum(m.qty) FILTER (WHERE m.kind = (CASE WHEN d.fail_order_id IS NULL THEN 'waste' ELSE 'fail_waste' END)), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = (CASE WHEN d.fail_order_id IS NULL THEN 'waste' ELSE 'fail_waste' END)), 0),
			count(m.id) FILTER (WHERE m.kind = 'waste_back'), COALESCE(sum(m.qty) FILTER (WHERE m.kind = 'waste_back'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'waste_back'), 0),
			count(m.id) FILTER (WHERE m.kind NOT IN ((CASE WHEN d.fail_order_id IS NULL THEN 'waste' ELSE 'fail_waste' END), 'waste_back', 'cost_adjust'))
		FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		LEFT JOIN stock_moves m ON m.doc_id = d.id AND m.stock_item_id = l.stock_item_id
		WHERE d.branch_id=$1 AND d.kind='waste' GROUP BY d.id, l.id ORDER BY d.id, l.id`, []any{branchID}, func(r pgx.Rows) error {
		var id, line, qty, amt, wq, wa, bq, ba int64
		var wn, bn, other int
		var many bool
		var d doc
		if err := r.Scan(&id, &d.status, &d.posted, &d.total, &line, &qty, &amt, &many, &wn, &wq, &wa, &bn, &bq, &ba, &other); err != nil {
			return err
		}
		if many && wn > 1 {
			wn = 1
		}
		x := docs[id]
		if x == nil {
			x = &d
			docs[id] = x
		}
		x.lineSum += amt
		if other > 0 {
			fail("KC14 waste %d line %d: %d moves of another kind", id, line, other)
		}
		switch {
		case !d.posted:
			if wn+bn > 0 {
				fail("KC14 waste %d (%s) line %d moved the book", id, d.status, line)
			}
		case wn != 1 || wq != -qty || wa != -amt:
			fail("KC14 waste %d line %d: %d moves out of %d / %d, the line says %d / %d", id, line, wn, -wq, -wa, qty, amt)
		case d.status == "posted" && bn != 0:
			fail("KC14 waste %d line %d came back and the waste stands", id, line)
		case d.status == "voided" && (bn != 1 || bq != qty || ba != amt):
			fail("KC14 waste %d undone, line %d: %d moves back of %d / %d, want %d / %d", id, line, bn, bq, ba, qty, amt)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for id, d := range docs {
		if d.posted && d.total != d.lineSum {
			fail("KC14 waste %d: the total %d, its lines add up to %d", id, d.total, d.lineSum)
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
		case (m.kind == "receive" || m.kind == "make_in" || m.kind == "transfer_in") && m.qty > 0:
			// goods in, a batch made at what its parts were worth (KC11), or
			// goods taken in from another store at what was sent (KC10): all
			// set the last price, but goods given for nothing (KC16)
			if m.gift && m.amt != 0 {
				fail("KC16 move %d: goods given for nothing came in at %d", m.id, m.amt)
			}
			l, adj = stock.In(l, m.qty, m.amt, !m.gift)
			expect = adj != 0
		case (m.kind == "sale" || m.kind == "adjust" || m.kind == "count_loss" || m.kind == "waste" || m.kind == "supplier_return" ||
			m.kind == "make_out" || m.kind == "transfer_out") && m.qty < 0:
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
		case m.kind == "receive_back" && m.qty < 0:
			// a receipt corrected: back out at what it came in at, the book
			// set right as KC3 says (§9.3)
			l, adj = stock.Back(l, -m.qty, -m.amt)
			expect = adj != 0
		case m.kind == "make_in" && m.qty < 0:
			// a batch undone: the semi-finished item back out at what it came
			// in at, the book set right as KC3 says (like a receipt corrected)
			l, adj = stock.Back(l, -m.qty, -m.amt)
			expect = adj != 0
		case (m.kind == "waste_back" || m.kind == "make_out" || m.kind == "transfer_out") && m.qty > 0:
			// a waste, a batch undone or a transfer called back: back at what
			// it went out at (KC14, KC11, KC10)
			l, adj = stock.In(l, m.qty, m.amt, false)
			expect = adj != 0
		case m.kind == "sale_back":
			// a portion that was made: back and out again as 退货损耗, the
			// same quantity and amount (KC6)
			if i+1 < len(ms) && (ms[i+1].kind == "void_waste" || ms[i+1].kind == "fail_waste") {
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
		oi.qty, oi.prep_status = 'cancelled', o.acceptance_status IN ('rejected', 'cancelled'),
		o.acceptance_status = 'cancelled' AND o.fail_fault <> ''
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
			&m.orderClosed, &m.failClosed); err != nil {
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
		case "void_waste", "fail_waste":
			// 退货损耗, 送失败损耗 (docs/DELIVERY_FAIL_DESIGN.md SB5): only a
			// failed delivery closed wastes this way
			if m.kind == "fail_waste" && !m.failClosed {
				fail("KC6 line %d wasted stock item %d as a failed delivery, but the order is no failed delivery closed", m.line, m.item)
			}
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
