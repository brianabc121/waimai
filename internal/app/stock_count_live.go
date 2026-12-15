package app

// 营业中盘点 (docs/INVENTORY_DESIGN.md §10, 27.18; brian chose Q1–Q7 A on
// 2026-12-13): a store counts while it sells, so each line keeps what the
// book was at the moment it was written down, and what there should have
// been on the shelf then is
//
//	应有 = 账面 + 已下单没出餐 − 待批报损
//
// (KC9): orders not made yet took from the book what is still on the shelf;
// a waste waiting to be approved is off the shelf and still on the book (G1).
// A line written with no network keeps the moment it was written on the
// phone and its book is the book of that moment, rebuilt from the moves
// (G3); a stock item kept in several places is counted in each and added up
// (G4); a count shows what to look at before counting (截点, G2) and how much
// of what orders hold is being made (G6); a sheet may count a part of its
// items each day (轮着盘, G5).

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// a line written longer ago than this is written offline: its book is
	// the book of when it was written (G3)
	countLiveWithin = time.Minute
	// … up to a day; older, the book of when it came in (and it says so)
	countOfflineMax = 24 * time.Hour
	// what orders made after a moment hold of it, from orders of so long
	// before it (an order still not made now is always looked at)
	countPendingBack = "3 days"
)

// countSnap is a book at a moment: what was on it (less what transfers on
// the way held), what orders not made yet held of it (and of that, what was
// being made), what wastes waiting to be approved held, and how often
// counts had changed it (KC9).
type countSnap struct {
	book, pending, making, waiting, seq int64
}

// expected is what there should have been on the shelf (KC9, Q1).
func (s countSnap) expected() int64 { return s.book + s.pending - s.waiting }

// pend is what orders not made yet hold of a stock item, and of that, what
// is being made (G6).
type pend struct{ qty, making int64 }

// pendingAt is what orders not made yet (taken, not refused or cancelled)
// held of stock items at a moment (nil: now): taken from the book, still on
// the shelf (§10). An item's own lines while they wait or are being made;
// what a takeout order takes besides its items (a bag, §5.4) while any of
// its lines does (27.17: it is packed when its items are made). At a moment
// gone by: the lines not made then, by when they were made (出餐时间), or
// sent back (G3); being made, from when they were begun.
func pendingAt(ctx context.Context, q Querier, branchID int64, itemIDs []int64, at *time.Time) (map[int64]pend, error) {
	out := map[int64]pend{}
	scan := func(r pgx.Rows) error {
		var item int64
		var p pend
		if err := r.Scan(&item, &p.qty, &p.making); err != nil {
			return err
		}
		out[item] = p
		return nil
	}
	if at == nil {
		err := rowsEach(ctx, q, `SELECT stock_item_id, COALESCE(-sum(qty), 0), COALESCE(-sum(qty) FILTER (WHERE making), 0) FROM (
				SELECT m.stock_item_id, m.qty, oi.prep_status = 'preparing' AS making FROM order_items oi JOIN orders o ON o.id = oi.order_id
				JOIN stock_moves m ON m.order_item_id = oi.id AND m.stock_item_id = ANY($2) AND m.kind IN ('sale', 'sale_back')
				WHERE oi.branch_id = $1 AND oi.prep_status IN ('pending', 'preparing') AND o.acceptance_status NOT IN ('rejected', 'cancelled')
				UNION ALL
				SELECT m.stock_item_id, m.qty, false FROM orders o
				JOIN stock_moves m ON m.order_id = o.id AND m.order_item_id IS NULL AND m.stock_item_id = ANY($2) AND m.kind IN ('sale', 'sale_back')
				WHERE o.id IN (SELECT oi.order_id FROM order_items oi WHERE oi.branch_id = $1 AND oi.prep_status IN ('pending', 'preparing'))
					AND o.acceptance_status NOT IN ('rejected', 'cancelled')
			) x GROUP BY stock_item_id`, []any{branchID, itemIDs}, scan)
		return out, err
	}
	err := rowsEach(ctx, q, `WITH c AS (
			SELECT oi.id, oi.order_id, COALESCE(oi.prep_started_at <= $3, false) AS making
			FROM order_items oi JOIN orders o ON o.id = oi.order_id
			WHERE oi.branch_id = $1 AND oi.prep_status IN ('pending', 'preparing') AND o.acceptance_status NOT IN ('rejected', 'cancelled')
			UNION
			SELECT oi.id, oi.order_id, COALESCE(oi.prep_started_at <= $3, false)
			FROM orders o JOIN order_items oi ON oi.order_id = o.id
			WHERE o.branch_id = $1 AND o.created_at > $3::timestamptz - $4::interval AND o.created_at <= $3 AND (
				oi.ready_at > $3
				OR oi.prep_status = 'ready' AND oi.ready_at IS NULL AND o.accepted_at > $3
				OR oi.ready_at IS NULL AND EXISTS (SELECT 1 FROM stock_moves b WHERE b.order_item_id = oi.id AND b.kind = 'sale_back'
					AND b.created_at > $3)))
		SELECT stock_item_id, COALESCE(-sum(qty), 0), COALESCE(-sum(qty) FILTER (WHERE making), 0) FROM (
			SELECT m.stock_item_id, m.qty, c.making FROM c
			JOIN stock_moves m ON m.order_item_id = c.id AND m.stock_item_id = ANY($2) AND m.kind IN ('sale', 'sale_back') AND m.created_at <= $3
			UNION ALL
			SELECT m.stock_item_id, m.qty, false FROM stock_moves m
			WHERE m.order_id IN (SELECT order_id FROM c) AND m.order_item_id IS NULL AND m.stock_item_id = ANY($2)
				AND m.kind IN ('sale', 'sale_back') AND m.created_at <= $3
		) x GROUP BY stock_item_id`, []any{branchID, itemIDs, *at, countPendingBack}, scan)
	return out, err
}

// waitingFor is what wastes waiting to be approved hold of stock items now
// (G1): written and off the shelf, not off the book until approved.
func waitingFor(ctx context.Context, q Querier, branchID int64, itemIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	err := rowsEach(ctx, q, `SELECT l.stock_item_id, sum(l.qty) FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		WHERE d.branch_id = $1 AND d.kind = 'waste' AND d.status = 'waiting' AND l.stock_item_id = ANY($2) GROUP BY 1`,
		[]any{branchID, itemIDs}, func(r pgx.Rows) error {
			var item, n int64
			if err := r.Scan(&item, &n); err != nil {
				return err
			}
			out[item] = n
			return nil
		})
	return out, err
}

// countSnapshot is the book of a stock item at a moment (nil: now). Gone
// by (G3): the book of now less the moves since; less what transfers on
// the way held then (sent by then, not taken in or called back by then);
// what wastes waiting held then (written by then, not approved, refused or
// dropped by then); how often counts had changed it then (less the counts
// taken since that changed it: each a 盘盈 or 盘亏 move).
//
// Written in a transaction, the book is locked first: a sale or a waste
// approved takes the same lock before it writes, so what is read below of
// orders not served, of the book and of wastes waiting is of one moment,
// not of three with an order come in between (review 5b80f72 B08-3).
func countSnapshot(ctx context.Context, q Querier, branchID, itemID int64, at *time.Time) (countSnap, error) {
	var s countSnap
	if tx, ok := q.(pgx.Tx); ok {
		if _, err := lockLevels(ctx, tx, branchID, []int64{itemID}); err != nil {
			return s, err
		}
	}
	ps, err := pendingAt(ctx, q, branchID, []int64{itemID}, at)
	if err != nil {
		return s, err
	}
	s.pending, s.making = ps[itemID].qty, ps[itemID].making
	if at == nil {
		// the book less what transfers on the way hold: they are not on the
		// shelf (待扣减); with it, how often counts changed it (one row,
		// one moment: a count taken later shows, KC9)
		if err := q.QueryRow(ctx, `SELECT COALESCE(max(qty - held), 0), COALESCE(max(count_seq), 0) FROM stock_levels
			WHERE branch_id=$1 AND stock_item_id=$2`, branchID, itemID).Scan(&s.book, &s.seq); err != nil {
			return s, err
		}
		w, err := waitingFor(ctx, q, branchID, []int64{itemID})
		s.waiting = w[itemID]
		return s, err
	}
	err = q.QueryRow(ctx, `SELECT
			COALESCE((SELECT qty FROM stock_levels WHERE branch_id = $1 AND stock_item_id = $2), 0)
			- COALESCE((SELECT sum(qty) FROM stock_moves WHERE branch_id = $1 AND stock_item_id = $2 AND created_at > $3), 0)
			- COALESCE((SELECT sum(l.qty) FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
				WHERE d.branch_id = $1 AND d.kind = 'transfer' AND l.stock_item_id = $2 AND d.created_at <= $3
					AND (d.status = 'sent' OR d.status = 'done' AND d.received_at > $3 OR d.status = 'voided' AND d.voided_at > $3)), 0),
			COALESCE((SELECT sum(l.qty) FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
				WHERE d.branch_id = $1 AND d.kind = 'waste' AND l.stock_item_id = $2 AND d.created_at <= $3
					AND (d.status = 'waiting' OR d.posted_at > $3 OR d.posted_at IS NULL AND d.voided_at > $3)), 0),
			COALESCE((SELECT count_seq FROM stock_levels WHERE branch_id = $1 AND stock_item_id = $2), 0)
			- (SELECT count(DISTINCT doc_id) FROM stock_moves WHERE branch_id = $1 AND stock_item_id = $2
				AND kind IN ('count_gain', 'count_loss') AND created_at > $3)`,
		branchID, itemID, *at).Scan(&s.book, &s.waiting, &s.seq)
	return s, err
}

// countWhen is when a line (or a part) was written (G3): ago is how long
// before it came in it was written on the phone (the phone's clock both
// times, so a phone set wrong does not matter), never before since (the
// count begun, or asked again). Within a minute it is now (at nil);
// within a day, then; longer, now, and late.
func countWhen(now time.Time, ago *int64, since time.Time) (at, written *time.Time, late bool) {
	if ago == nil || *ago <= countLiveWithin.Milliseconds() {
		return nil, nil, false
	}
	w := now.Add(-time.Duration(*ago) * time.Millisecond)
	if w.Before(since) {
		w = since
	}
	if now.Sub(w) <= countLiveWithin {
		return nil, nil, false
	}
	if now.Sub(w) > countOfflineMax {
		return nil, &w, true
	}
	return &w, &w, false
}

// CountPart is what was counted of a stock item kept in several places in
// one of them (G4).
type CountPart struct {
	PlaceID   int64      `json:"place_id"`
	Place     string     `json:"place"`
	Qty       *int64     `json:"qty"`
	Typed     string     `json:"typed"`
	CountedAt *time.Time `json:"counted_at,omitempty"`
	CountedBy string     `json:"counted_by,omitempty"`
	WrittenAt *time.Time `json:"written_at,omitempty"`
	Late      bool       `json:"late,omitempty"`
}

// countParts are the parts of a count's lines, by stock item, in the order
// the item's places are.
func countParts(ctx context.Context, q Querier, docID int64) (map[int64][]CountPart, error) {
	out := map[int64][]CountPart{}
	err := rowsEach(ctx, q, `SELECT p.stock_item_id, p.place_id, p.place, p.qty, p.typed, p.counted_at, COALESCE(NULLIF(u.display_name, ''), u.username, ''),
		p.written_at, p.late FROM stock_count_parts p LEFT JOIN users u ON u.id = p.counted_by
		WHERE p.doc_id = $1 ORDER BY p.stock_item_id, p.sort, p.place_id`, []any{docID}, func(r pgx.Rows) error {
		var item int64
		var p CountPart
		if err := r.Scan(&item, &p.PlaceID, &p.Place, &p.Qty, &p.Typed, &p.CountedAt, &p.CountedBy, &p.WrittenAt, &p.Late); err != nil {
			return err
		}
		out[item] = append(out[item], p)
		return nil
	})
	return out, err
}

// addParts gives the lines of a count begun a part for each place their
// stock item is kept in, when there are several (G4).
func addParts(ctx context.Context, tx pgx.Tx, branchID, docID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO stock_count_parts (doc_id, stock_item_id, place_id, place, sort)
		SELECT $1, v.stock_item_id, p.id, p.name, x.n FROM stock_count_lines l
		JOIN stock_levels v ON v.branch_id = $2 AND v.stock_item_id = l.stock_item_id
		CROSS JOIN LATERAL unnest(v.places) WITH ORDINALITY AS x(place_id, n)
		JOIN stock_places p ON p.id = x.place_id AND p.branch_id = $2 AND NOT p.archived
		WHERE l.doc_id = $1 AND (SELECT count(*) FROM unnest(v.places) y(id) JOIN stock_places z ON z.id = y.id AND NOT z.archived) >= 2
		ON CONFLICT DO NOTHING`, docID, branchID)
	return err
}

// writeLine writes down what was counted of a line (or of a part of it)
// with the book of its moment.
func writeLine(ctx context.Context, tx pgx.Tx, branchID, docID, itemID int64, in CountLineInput, since time.Time, actor Actor) error {
	var parts int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_count_parts WHERE doc_id=$1 AND stock_item_id=$2`, docID, itemID).Scan(&parts); err != nil {
		return err
	}
	by := moveUser(actor)
	if parts == 0 {
		if in.Qty == nil {
			_, err := tx.Exec(ctx, `UPDATE stock_count_lines SET qty=NULL, typed='', counted_at=NULL, counted_by=NULL, book=NULL, pending=0,
				count_seq=NULL, waiting=0, making=0, written_at=NULL, late=false WHERE doc_id=$1 AND stock_item_id=$2`, docID, itemID)
			return err
		}
		at, written, late := countWhen(time.Now(), in.Ago, since)
		s, err := countSnapshot(ctx, tx, branchID, itemID, at)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE stock_count_lines SET qty=$3, typed=$4, counted_at=COALESCE($5, clock_timestamp()), counted_by=$6, book=$7,
			pending=$8, making=$9, waiting=$10, count_seq=$11, written_at=$12, late=$13 WHERE doc_id=$1 AND stock_item_id=$2`,
			docID, itemID, *in.Qty, in.Typed, at, by, s.book, s.pending, s.making, s.waiting, s.seq, written, late)
		if err == nil && by != nil {
			// the first to count in a place takes it (Q10)
			_, err = tx.Exec(ctx, `INSERT INTO stock_count_claims (doc_id, place_id, user_id)
				SELECT $1, COALESCE(place_id, 0), $3 FROM stock_count_lines WHERE doc_id=$1 AND stock_item_id=$2 ON CONFLICT DO NOTHING`,
				docID, itemID, by)
		}
		return err
	}
	// kept in several places: each written by itself (G4)
	if in.PlaceID == nil {
		return Err(http.StatusUnprocessableEntity, "COUNT_PARTS", "this stock item is counted in each of its places")
	}
	var tag interface{ RowsAffected() int64 }
	var err error
	if in.Qty == nil {
		tag, err = tx.Exec(ctx, `UPDATE stock_count_parts SET qty=NULL, typed='', counted_at=NULL, counted_by=NULL, written_at=NULL, late=false
			WHERE doc_id=$1 AND stock_item_id=$2 AND place_id=$3`, docID, itemID, *in.PlaceID)
	} else {
		at, written, late := countWhen(time.Now(), in.Ago, since)
		tag, err = tx.Exec(ctx, `UPDATE stock_count_parts SET qty=$4, typed=$5, counted_at=COALESCE($6, clock_timestamp()), counted_by=$7,
			written_at=$8, late=$9 WHERE doc_id=$1 AND stock_item_id=$2 AND place_id=$3`,
			docID, itemID, *in.PlaceID, *in.Qty, in.Typed, at, by, written, late)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if in.Qty != nil && by != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_count_claims (doc_id, place_id, user_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
			docID, *in.PlaceID, by); err != nil {
			return err
		}
	}
	// the line: what the parts add up to once each is written, with the
	// book of when the last was (Q4)
	var open int
	var sum int64
	var last time.Time
	var lastBy *int64
	var written *time.Time
	var late bool
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_count_parts WHERE doc_id=$1 AND stock_item_id=$2 AND qty IS NULL),
			(SELECT COALESCE(sum(qty), 0) FROM stock_count_parts WHERE doc_id=$1 AND stock_item_id=$2),
			p.counted_at, p.counted_by, p.written_at, p.late
		FROM stock_count_parts p WHERE p.doc_id=$1 AND p.stock_item_id=$2 AND p.qty IS NOT NULL
		ORDER BY p.counted_at DESC LIMIT 1`, docID, itemID).Scan(&open, &sum, &last, &lastBy, &written, &late); err != nil && !isNoRows(err) {
		return err
	} else if isNoRows(err) {
		open = parts
	}
	if open > 0 {
		_, err := tx.Exec(ctx, `UPDATE stock_count_lines SET qty=NULL, typed='', counted_at=NULL, counted_by=NULL, book=NULL, pending=0,
			count_seq=NULL, waiting=0, making=0, written_at=NULL, late=false WHERE doc_id=$1 AND stock_item_id=$2`, docID, itemID)
		return err
	}
	var at *time.Time
	if time.Since(last) > countLiveWithin {
		at = &last
	}
	s, err := countSnapshot(ctx, tx, branchID, itemID, at)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE stock_count_lines SET qty=$3, typed='', counted_at=$4, counted_by=$5, book=$6, pending=$7, making=$8,
		waiting=$9, count_seq=$10, written_at=$11, late=$12 WHERE doc_id=$1 AND stock_item_id=$2`,
		docID, itemID, sum, last, lastBy, s.book, s.pending, s.making, s.waiting, s.seq, written, late)
	return err
}

// ---- 截点 (G2) ----

// CountHint is something to look at before counting (Q2): goods on the way
// in not taken in yet (transfer_in), goods sent away and off the book, maybe
// still in the store (transfer_out), an order due today or before and not
// received (order_due), what a member of staff bought and nobody took in
// (staff_buy), a waste waiting to be approved (waste). On a line: how much
// of its stock item; on the count: how many of its items.
type CountHint struct {
	Kind  string `json:"kind"`
	No    string `json:"no"`
	Who   string `json:"who,omitempty"`
	Qty   *int64 `json:"qty,omitempty"`
	Items int    `json:"items,omitempty"`
}

// countHints are what to look at before counting the count's stock items
// now, for the count and by stock item. Nothing in them changes a number.
func countHints(ctx context.Context, q Querier, branchID int64, itemIDs []int64) ([]CountHint, map[int64][]CountHint, error) {
	type row struct {
		kind, no, who string
		doc           int64
		item          *int64
		qty           int64
	}
	var rs []row
	today, err := storeToday(ctx, q, branchID, time.Now())
	if err != nil {
		return nil, nil, err
	}
	err = rowsEach(ctx, q, `SELECT kind, doc, seq, who, item, qty FROM (
			SELECT 'transfer_in' AS kind, d.id AS doc, d.seq, b.name AS who, l.stock_item_id AS item, l.qty, d.created_at
			FROM stock_docs d JOIN branches b ON b.id = d.branch_id JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.other_branch = $1 AND d.kind = 'transfer' AND d.status = 'sent'
			UNION ALL
			SELECT 'transfer_out', d.id, d.seq, b.name, l.stock_item_id, l.qty, d.created_at
			FROM stock_docs d JOIN branches b ON b.id = d.other_branch JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.branch_id = $1 AND d.kind = 'transfer' AND d.status = 'sent'
			UNION ALL
			SELECT 'order_due', d.id, d.seq, COALESCE(d.supplier_name, ''), l.stock_item_id,
				GREATEST(l.qty - COALESCE((SELECT sum(r.qty) FROM stock_doc_lines r JOIN stock_docs x ON x.id = r.doc_id
					WHERE r.order_line = l.id AND x.status = 'posted'), 0), 0), d.created_at
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.branch_id = $1 AND d.kind = 'order' AND d.status IN ('sent', 'partial') AND d.deliver_on <= $3
			UNION ALL
			SELECT 'waste', d.id, d.seq, '', l.stock_item_id, l.qty, d.created_at
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.branch_id = $1 AND d.kind = 'waste' AND d.status = 'waiting'
			UNION ALL
			SELECT 'staff_buy', r.id, r.no, COALESCE(NULLIF(u.display_name, ''), u.username), NULL, 0, r.submitted_at
			FROM staff_requests r JOIN users u ON u.id = r.user_id
			WHERE r.branch_id = $1 AND r.kind = 'purchase' AND r.status = 'approved' AND r.submitted_at > now() - interval '2 days'
				AND NOT EXISTS (SELECT 1 FROM stock_docs x WHERE x.staff_request_id = r.id AND x.status = 'posted')
		) h WHERE item IS NULL OR item = ANY($2) ORDER BY created_at, doc`, []any{branchID, itemIDs, today.Format(time.DateOnly)},
		func(r pgx.Rows) error {
			var x row
			var seq int
			if err := r.Scan(&x.kind, &x.doc, &seq, &x.who, &x.item, &x.qty); err != nil {
				return err
			}
			switch x.kind {
			case "transfer_in", "transfer_out":
				x.no = docNo("transfer", seq)
			case "order_due":
				x.no = docNo("order", seq)
			case "waste":
				x.no = docNo("waste", seq)
			default:
				x.no = requestNo("purchase", seq)
			}
			rs = append(rs, x)
			return nil
		})
	if err != nil {
		return nil, nil, err
	}
	all := []CountHint{}
	byItem := map[int64][]CountHint{}
	at := map[string]int{}
	for _, x := range rs {
		if x.item != nil && x.qty <= 0 {
			continue
		}
		key := fmt.Sprint(x.kind, x.doc)
		i, ok := at[key]
		if !ok {
			i = len(all)
			at[key] = i
			all = append(all, CountHint{Kind: x.kind, No: x.no, Who: x.who})
		}
		if x.item == nil {
			continue
		}
		hs := byItem[*x.item]
		if j := slices.IndexFunc(hs, func(h CountHint) bool { return h.Kind == x.kind && h.No == x.no }); j >= 0 {
			*hs[j].Qty += x.qty
			continue
		}
		all[i].Items++
		n := x.qty
		byItem[*x.item] = append(hs, CountHint{Kind: x.kind, No: x.no, Who: x.who, Qty: &n})
	}
	return all, byItem, nil
}

// ---- 轮着盘和上次盘点 (G5) ----

// lastCounted is when each stock item of the store was last counted in a
// count taken (a line another count took first not counting).
func lastCounted(ctx context.Context, q Querier, branchID int64) (map[int64]time.Time, error) {
	out := map[int64]time.Time{}
	err := rowsEach(ctx, q, `SELECT l.stock_item_id, max(l.counted_at) FROM stock_count_lines l JOIN stock_docs d ON d.id = l.doc_id
		WHERE d.branch_id = $1 AND d.kind = 'count' AND d.status = 'posted' AND l.qty IS NOT NULL AND l.overtaken_by IS NULL
		GROUP BY 1`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		var at time.Time
		if err := r.Scan(&id, &at); err != nil {
			return err
		}
		out[id] = at
		return nil
	})
	return out, err
}

// rotatePick is what a sheet counted in turn (轮着盘, Q5) counts today: its
// A items every time (§10: count them every day), and of the rest the
// longest not counted (never counted first), so many that each is counted
// once in days days; in the order one walks the store.
func rotatePick(ctx context.Context, q Querier, branchID int64, items []countItem, days int) ([]countItem, error) {
	abc, err := stockABC(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	class := map[int64]string{}
	for _, r := range abc {
		class[r.id] = r.class
	}
	last, err := lastCounted(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	take := map[int64]bool{}
	var rest []int
	for i, x := range items {
		if class[x.id] == "A" {
			take[x.id] = true
		} else {
			rest = append(rest, i)
		}
	}
	slices.SortStableFunc(rest, func(i, j int) int {
		ti, iok := last[items[i].id]
		tj, jok := last[items[j].id]
		switch {
		case !iok && !jok:
			return 0
		case !iok:
			return -1
		case !jok:
			return 1
		}
		return ti.Compare(tj)
	})
	n := (len(rest) + days - 1) / days
	for _, i := range rest[:n] {
		take[items[i].id] = true
	}
	return slices.DeleteFunc(slices.Clone(items), func(x countItem) bool { return !take[x.id] }), nil
}
