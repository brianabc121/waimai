package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// What an order takes from stock and gives back (docs/INVENTORY_DESIGN.md
// §7): taken when the order is placed (and with each add-on, dine-in round
// and platform order), at the average cost; given back as it was taken when
// the order is rejected or cancelled, or a line is voided before it was
// made; a line voided after it was made stays out, as 退货损耗. Nothing
// here writes an order's amounts (KC7).

// stockMove is one move of a store's book.
type stockMove struct {
	branch, item int64
	kind         string
	qty, amount  int64
	orderID      *int64
	lineID       *int64
	portions     *int
	docID        *int64
	userID       *int64
	note         string
	idem         string
	// forced: sold past an empty book of a 卖完就停 item (仍然卖)
	forced bool
	// of a stock item kept by its expiry (§13): goods coming in expire on
	// this day (YYYY-MM-DD; nil: not known); goods going out take this
	// batch first (an expired batch written off)
	expires *string
	batch   *int64
	// goods given for nothing (送的): in at 0, the last price left as it was
	gift bool
}

// postMove writes a move; the book follows (the trigger). The batches of a
// stock item kept by its expiry follow too (syncBatches).
func postMove(ctx context.Context, tx pgx.Tx, m stockMove) error {
	var idem *string
	if m.idem != "" {
		idem = &m.idem
	}
	var expiry bool
	err := tx.QueryRow(ctx, `INSERT INTO stock_moves (branch_id, stock_item_id, kind, qty, amount, order_id, order_item_id,
		portions, doc_id, user_id, note, idem, forced, gift) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING (SELECT expiry FROM stock_items WHERE id = $2)`,
		m.branch, m.item, m.kind, m.qty, m.amount, m.orderID, m.lineID, m.portions, m.docID, m.userID, m.note, idem, m.forced, m.gift).Scan(&expiry)
	if err != nil {
		return wrap("stock move", err)
	}
	if expiry && m.qty != 0 {
		return syncBatches(ctx, tx, m)
	}
	return nil
}

// moveUser is who did it, when it is someone of the store.
func moveUser(actor Actor) *int64 {
	if actor.Type == "staff" || actor.Type == "rider" {
		return nullID(actor.ID)
	}
	return nil
}

// lockLevels makes and locks the store's books of these stock items, in
// the order of their ids (a fixed lock order).
func lockLevels(ctx context.Context, tx pgx.Tx, branchID int64, ids []int64) (map[int64]levelInfo, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if _, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id) SELECT $1, unnest($2::bigint[])
		ON CONFLICT (branch_id, stock_item_id) DO NOTHING`, branchID, ids); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.stock_item_id, l.qty, l.amount, l.last_amt, l.last_qty, COALESCE(l.stop, s.stop_default), s.name, l.held
		FROM stock_levels l JOIN stock_items s ON s.id = l.stock_item_id
		WHERE l.branch_id=$1 AND l.stock_item_id = ANY($2) ORDER BY l.stock_item_id FOR UPDATE OF l`, branchID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]levelInfo{}
	for rows.Next() {
		var id int64
		var l levelInfo
		if err := rows.Scan(&id, &l.Qty, &l.Amount, &l.LastAmt, &l.LastQty, &l.Stop, &l.Name, &l.Held); err != nil {
			return nil, err
		}
		out[id] = l
	}
	return out, rows.Err()
}

type sellLine struct {
	id, item int64
	qty      int
	need     map[int64]int64
	gift     bool
}

// lineChoices are the template choices of an order line: its priced
// options (by the option's template choice) with their portions, and its
// free tags.
func lineChoices(opts []LineOption, tags []LineNoteTag, choiceOf map[int64]int64) map[int64]int {
	out := map[int64]int{}
	for _, o := range opts {
		if c := choiceOf[o.OptionID]; c != 0 {
			out[c] += max(1, o.Qty)
		}
	}
	for _, t := range tags {
		if t.ID != 0 {
			out[t.ID]++
		}
	}
	return out
}

// stockSell takes what one batch of an order's lines takes from stock. A
// line taken already is not taken again. A stock item that stops selling
// when it runs out (卖完就停) and is short fails the whole order, as the old
// limited stock did: "刚刚卖完了" (KC8) — unless staff sell it anyway
// (force, 仍然卖, §7.3): then the book goes below zero and the moves say
// so. A delivery or pickup order also takes, once, what the store set every
// takeout order to take (a bag); that never stops an order.
func stockSell(ctx context.Context, tx pgx.Tx, batchID int64, actor Actor, force bool) error {
	var orderID, branchID int64
	var service string
	if err := tx.QueryRow(ctx, `SELECT o.id, o.branch_id, o.service_type FROM order_batches b JOIN orders o ON o.id = b.order_id
		WHERE b.id=$1`, batchID).Scan(&orderID, &branchID, &service); err != nil {
		return wrap("stock: the batch", err)
	}
	extras, err := orderExtras(ctx, tx, orderID, branchID, service)
	if err != nil {
		return err
	}
	extraIDs := make([]int64, len(extras))
	for i, x := range extras {
		extraIDs[i] = x.StockItemID
	}
	levels, err := sellLines(ctx, tx, orderID, branchID, service, `oi.batch_id=$1 AND oi.line_kind='goods'`, batchID,
		extraIDs, actor, force, false)
	if err != nil {
		return err
	}
	return sellExtras(ctx, tx, orderID, branchID, extras, levels, actor)
}

// stockServices takes what a service order's services use (耗材, §6.1,
// §7.1) when it is paid. It never stops the checkout: a book short of a
// 卖完就停 item goes below zero and the move says so. A booking cancelled or
// not turned up for never took anything.
func stockServices(ctx context.Context, tx pgx.Tx, orderID int64, actor Actor) error {
	var branchID int64
	var service string
	if err := tx.QueryRow(ctx, `SELECT branch_id, service_type FROM orders WHERE id=$1`, orderID).Scan(&branchID, &service); err != nil {
		return wrap("stock: the order", err)
	}
	_, err := sellLines(ctx, tx, orderID, branchID, service, `oi.order_id=$1 AND oi.line_kind='service'`, orderID, nil,
		actor, true, true)
	return err
}

// sellLines takes what the lines picked by where (with its one argument)
// take, a line taken already not again; also locks the books of more
// (what the order itself takes). Short of a 卖完就停 item, it fails unless
// force; quiet: forced or not, a move short of it is not marked (it was
// never asked). levels are the locked books, nil when nothing was taken.
func sellLines(ctx context.Context, tx pgx.Tx, orderID, branchID int64, service, where string, arg any, more []int64,
	actor Actor, force, quiet bool) (map[int64]levelInfo, error) {
	rows, err := tx.Query(ctx, `SELECT oi.id, oi.item_id, oi.qty, oi.options, oi.note_tags, oi.is_gift FROM order_items oi
		WHERE `+where+` AND oi.prep_status <> 'cancelled'
			AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.order_item_id = oi.id)
			AND EXISTS (SELECT 1 FROM menu_item_stock s WHERE s.item_id = oi.item_id)
		ORDER BY oi.id`, arg)
	if err != nil {
		return nil, err
	}
	type raw struct {
		sellLine
		opts []LineOption
		tags []LineNoteTag
	}
	var lines []raw
	var items, optIDs []int64
	for rows.Next() {
		var r raw
		var o, t []byte
		if err := rows.Scan(&r.id, &r.item, &r.qty, &o, &t, &r.gift); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(o, &r.opts)
		_ = json.Unmarshal(t, &r.tags)
		for _, x := range r.opts {
			if x.OptionID != 0 {
				optIDs = append(optIDs, x.OptionID)
			}
		}
		lines = append(lines, r)
		items = append(items, r.item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	m, err := loadStockModel(ctx, tx, branchID, items)
	if err != nil {
		return nil, err
	}
	choiceOf, err := optionChoices(ctx, tx, optIDs)
	if err != nil {
		return nil, err
	}
	total := map[int64]int64{}
	var sell []sellLine
	for _, r := range lines {
		per := m.need(r.item, lineChoices(r.opts, r.tags, choiceOf), takeout(service))
		if len(per) == 0 {
			continue
		}
		r.need = map[int64]int64{}
		for id, q := range per {
			r.need[id] = q * int64(r.qty)
			total[id] += r.need[id]
		}
		sell = append(sell, r.sellLine)
	}
	if len(sell) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(total)+len(more))
	for id := range total {
		ids = append(ids, id)
	}
	ids = append(ids, more...)
	// one lock, in one order, for all the order takes
	levels, err := lockLevels(ctx, tx, branchID, ids)
	if err != nil {
		return nil, err
	}
	if !force {
		var err error
		if sell, err = dropShortGifts(ctx, tx, sell, total, levels); err != nil {
			return nil, err
		}
	}
	var gone []int64
	var why []string
	for id, q := range total {
		if l := levels[id]; l.Stop && q > l.Avail() && !force {
			why = append(why, l.Name)
			for _, s := range sell {
				if s.need[id] > 0 && !slices.Contains(gone, s.item) {
					gone = append(gone, s.item)
				}
			}
		}
	}
	if len(gone) > 0 {
		slices.Sort(gone)
		slices.Sort(why)
		return nil, errStockShort(gone, why)
	}
	user := moveUser(actor)
	for _, s := range sell {
		ids := make([]int64, 0, len(s.need))
		for id := range s.need {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			l := levels[id]
			forced := force && !quiet && l.Stop && s.need[id] > l.Avail()
			var amt int64
			l.Level, amt = stock.Out(l.Level, s.need[id])
			levels[id] = l
			line, portions := s.id, s.qty
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: id, kind: "sale", qty: -s.need[id], amount: -amt,
				orderID: &orderID, lineID: &line, portions: &portions, userID: user, forced: forced,
				idem: fmt.Sprintf("sale:%d:%d", s.id, id)}); err != nil {
				return nil, err
			}
		}
	}
	return levels, nil
}

// dropShortGifts leaves out the gifts the books cannot give besides what is
// bought: a gift line that needs a 卖完就停 stock item short of the batch's
// total goes, the last first, until nothing is short or no such gift is left
// (D16, KC8: the order goes on without the gift; codex review 08d6ec0 M02).
// The lines are new and free (0 in every amount), so taking them off the
// order changes no money. total is brought down by what they needed.
func dropShortGifts(ctx context.Context, tx pgx.Tx, sell []sellLine, total map[int64]int64, levels map[int64]levelInfo) ([]sellLine, error) {
	short := func(s sellLine) bool {
		for id, q := range s.need {
			if l := levels[id]; q > 0 && l.Stop && total[id] > l.Avail() {
				return true
			}
		}
		return false
	}
	var gone []int64
	for i := len(sell) - 1; i >= 0; i-- {
		if s := sell[i]; s.gift && short(s) {
			for id, q := range s.need {
				total[id] -= q
			}
			gone = append(gone, s.id)
			sell = slices.Delete(sell, i, i+1)
		}
	}
	if len(gone) == 0 {
		return sell, nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM order_items WHERE id = ANY($1) AND is_gift AND unit_price = 0 AND line_total = 0`, gone)
	return sell, err
}

// orderExtras is what a takeout order takes besides its items (§5.4,
// 每张外卖单另扣的东西), when it has not taken it yet; nothing for a store
// without inventory, an order eaten in, or one that took it already.
func orderExtras(ctx context.Context, tx pgx.Tx, orderID, branchID int64, service string) ([]StockPart, error) {
	if !takeout(service) {
		return nil, nil
	}
	var ex []byte
	err := tx.QueryRow(ctx, `SELECT s.takeout_extras FROM inventory_settings s WHERE s.branch_id=$1 AND s.enabled
		AND jsonb_array_length(s.takeout_extras) > 0
		AND NOT EXISTS (SELECT 1 FROM stock_moves m WHERE m.order_id=$2 AND m.order_item_id IS NULL)`, branchID, orderID).Scan(&ex)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var parts []StockPart
	_ = json.Unmarshal(ex, &parts)
	ids := make([]int64, len(parts))
	for i, p := range parts {
		ids[i] = p.StockItemID
	}
	live := map[int64]bool{}
	if err := rowsEach(ctx, tx, `SELECT id FROM stock_items WHERE id = ANY($1) AND NOT archived`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		live[id] = true
		return err
	}); err != nil {
		return nil, err
	}
	out := parts[:0]
	for _, p := range parts {
		if live[p.StockItemID] && p.Qty > 0 {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b StockPart) int { return cmp.Compare(a.StockItemID, b.StockItemID) })
	return out, nil
}

// sellExtras takes what the order itself takes (no line of its own), at
// the average cost; levels are the books locked already, or nil.
func sellExtras(ctx context.Context, tx pgx.Tx, orderID, branchID int64, extras []StockPart, levels map[int64]levelInfo,
	actor Actor) error {
	if len(extras) == 0 {
		return nil
	}
	if levels == nil {
		ids := make([]int64, len(extras))
		for i, x := range extras {
			ids[i] = x.StockItemID
		}
		var err error
		if levels, err = lockLevels(ctx, tx, branchID, ids); err != nil {
			return err
		}
	}
	user := moveUser(actor)
	for _, x := range extras {
		l := levels[x.StockItemID]
		var amt int64
		l.Level, amt = stock.Out(l.Level, x.Qty)
		levels[x.StockItemID] = l
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: x.StockItemID, kind: "sale", qty: -x.Qty, amount: -amt,
			orderID: &orderID, userID: user, note: "takeout", idem: fmt.Sprintf("extra:%d:%d", orderID, x.StockItemID)}); err != nil {
			return err
		}
	}
	return nil
}

// optionChoices maps menu options to the template choices they were copied from.
func optionChoices(ctx context.Context, q Querier, ids []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, template_item_id FROM options WHERE id = ANY($1) AND template_item_id IS NOT NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, c int64
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// wasteKind is how a void gives back what a line took: made already, as
// 退货损耗; not made, back into stock.
func wasteKind(made bool) string {
	if made {
		return "void_waste"
	}
	return ""
}

// stockGiveBack gives back k of the left portions of what a line took
// (§7.1, KC4): in proportion to what it still holds out, at the amounts it
// was taken at; the last of it takes all that is left. key names this
// giving back (one void, a cancellation). waste: the portions were made, so
// they come back and go out again as waste of that kind at the same
// quantity and amount, and the book does not change: void_waste (退货损耗)
// or fail_waste (送失败损耗, docs/DELIVERY_FAIL_DESIGN.md SB5); "" puts them
// back into stock.
func stockGiveBack(ctx context.Context, tx pgx.Tx, lineID int64, k, left int, key, waste string, actor Actor) error {
	rows, err := tx.Query(ctx, `SELECT branch_id, stock_item_id, max(order_id), -sum(qty), -sum(amount) FROM stock_moves
		WHERE order_item_id=$1 AND kind IN ('sale', 'sale_back') GROUP BY branch_id, stock_item_id ORDER BY stock_item_id`, lineID)
	if err != nil {
		return err
	}
	type held struct {
		branch, item, order, qty, amt int64
	}
	var hs []held
	for rows.Next() {
		var h held
		if err := rows.Scan(&h.branch, &h.item, &h.order, &h.qty, &h.amt); err != nil {
			rows.Close()
			return err
		}
		if h.qty != 0 || h.amt != 0 {
			hs = append(hs, h)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(hs) == 0 {
		return err
	}
	ids := make([]int64, len(hs))
	for i, h := range hs {
		ids[i] = h.item
	}
	levels, err := lockLevels(ctx, tx, hs[0].branch, ids)
	if err != nil {
		return err
	}
	user := moveUser(actor)
	for _, h := range hs {
		q, amt := stock.Share(h.qty, h.amt, k, left)
		order, line := h.order, lineID
		back := stockMove{branch: h.branch, item: h.item, kind: "sale_back", qty: q, amount: amt, orderID: &order, lineID: &line,
			userID: user, idem: fmt.Sprintf("back:%s:%d", key, h.item)}
		if waste != "" {
			if err := postMove(ctx, tx, back); err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: waste, qty: -q, amount: -amt,
				orderID: &order, lineID: &line, userID: user, idem: fmt.Sprintf("waste:%s:%d", key, h.item)}); err != nil {
				return err
			}
			continue
		}
		l := levels[h.item]
		var adj int64
		l.Level, adj = stock.In(l.Level, q, amt, false)
		levels[h.item] = l
		if err := postMove(ctx, tx, back); err != nil {
			return err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "cost_adjust", amount: adj, orderID: &order,
				lineID: &line, userID: user, idem: fmt.Sprintf("backadj:%s:%d", key, h.item)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// stockGiveBackOrder gives back all that an order still holds out: it was
// rejected or cancelled. The books are locked first, all at once in one
// order, so two of these never wait on each other.
func stockGiveBackOrder(ctx context.Context, tx pgx.Tx, orderID int64, actor Actor) error {
	return stockBackOrder(ctx, tx, orderID, "", actor)
}

// stockFailWaste is a failed delivery closed (docs/DELIVERY_FAIL_DESIGN.md
// §4.4, SB5): what the order still holds out was made and went out to the
// customer's door, so it comes back and goes out again as 送失败损耗
// (fail_waste) at the same quantity and amount; the book does not change.
func stockFailWaste(ctx context.Context, tx pgx.Tx, orderID int64, actor Actor) error {
	return stockBackOrder(ctx, tx, orderID, "fail_waste", actor)
}

// stockBackOrder gives back all that an order still holds out, into stock
// (waste "") or out again as waste of that kind.
func stockBackOrder(ctx context.Context, tx pgx.Tx, orderID int64, waste string, actor Actor) error {
	type held struct {
		line         *int64
		branch, item int64
		qty, amt     int64
	}
	var hs []held
	if err := rowsEach(ctx, tx, `SELECT order_item_id, branch_id, stock_item_id, -sum(qty), -sum(amount) FROM stock_moves
		WHERE order_id=$1 AND kind IN ('sale', 'sale_back') GROUP BY order_item_id, branch_id, stock_item_id
		HAVING sum(qty) <> 0 OR sum(amount) <> 0 ORDER BY order_item_id NULLS LAST, stock_item_id`, []any{orderID}, func(r pgx.Rows) error {
		var h held
		if err := r.Scan(&h.line, &h.branch, &h.item, &h.qty, &h.amt); err != nil {
			return err
		}
		hs = append(hs, h)
		return nil
	}); err != nil || len(hs) == 0 {
		return err
	}
	ids := make([]int64, len(hs))
	for i, h := range hs {
		ids[i] = h.item
	}
	levels, err := lockLevels(ctx, tx, hs[0].branch, ids)
	if err != nil {
		return err
	}
	var lines []int64
	user := moveUser(actor)
	for _, h := range hs {
		if h.line != nil {
			if !slices.Contains(lines, *h.line) {
				lines = append(lines, *h.line)
			}
			continue
		}
		// what the order itself took (a bag): all of it comes back
		order := orderID
		if waste != "" {
			// and goes out again as waste, the book as it was
			if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "sale_back", qty: h.qty, amount: h.amt,
				orderID: &order, userID: user, note: "takeout", idem: fmt.Sprintf("back:fail:%d:x%d", orderID, h.item)}); err != nil {
				return err
			}
			if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: waste, qty: -h.qty, amount: -h.amt,
				orderID: &order, userID: user, note: "takeout", idem: fmt.Sprintf("waste:fail:%d:x%d", orderID, h.item)}); err != nil {
				return err
			}
			continue
		}
		l := levels[h.item]
		var adj int64
		l.Level, adj = stock.In(l.Level, h.qty, h.amt, false)
		levels[h.item] = l
		if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "sale_back", qty: h.qty, amount: h.amt,
			orderID: &order, userID: user, note: "takeout", idem: fmt.Sprintf("extraback:%d:%d", orderID, h.item)}); err != nil {
			return err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: h.branch, item: h.item, kind: "cost_adjust", amount: adj, orderID: &order,
				userID: user, idem: fmt.Sprintf("extrabackadj:%d:%d", orderID, h.item)}); err != nil {
				return err
			}
		}
	}
	for _, id := range lines {
		key := fmt.Sprintf("close:%d", id)
		if waste != "" {
			key = fmt.Sprintf("fail:%d", id)
		}
		if err := stockGiveBack(ctx, tx, id, 1, 1, key, waste, actor); err != nil {
			return err
		}
	}
	return nil
}
