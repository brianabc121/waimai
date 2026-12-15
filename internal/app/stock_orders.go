package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Purchase orders (订货单 DH-, docs/INVENTORY_DESIGN.md §9.2): written by
// hand or from the suggestions (what is below its alert, filled up to its
// par less what is on the way, in the unit it is bought in), then sent as a
// text to paste into WhatsApp / 微信 / LINE in the supplier's language (the
// system never talks to suppliers). Draft → sent → partly in → all in;
// what is not wanted any more is closed. What was sent and has not come is
// on the way (在途).

const orderLinesMax = 100

type OrderLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
	// the price of one of the unit as expected (the last price unless set)
	Price *int64 `json:"price"`
}

type OrderInput struct {
	SupplierID int64            `json:"supplier_id"`
	DeliverOn  string           `json:"deliver_on"`
	Note       string           `json:"note"`
	Lines      []OrderLineInput `json:"lines"`
	// the template it was made from (§13)
	TemplateID *int64 `json:"template_id"`
}

// SaveOrder writes a draft order (a new one when id is 0).
func (a *App) SaveOrder(ctx context.Context, u *User, branchID, id int64, in OrderInput, actor Actor) (*StockDoc, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 300 {
		return nil, ErrValidation("the note is up to 300 characters")
	}
	if len(in.Lines) == 0 || len(in.Lines) > orderLinesMax {
		return nil, ErrValidation("an order has 1 to 100 lines")
	}
	var deliver *string
	if in.DeliverOn != "" {
		if _, err := time.Parse("2006-01-02", in.DeliverOn); err != nil {
			return nil, ErrValidation("the delivery day is a date")
		}
		deliver = &in.DeliverOn
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := supplierOf(ctx, tx, branchID, in.SupplierID)
		if err != nil {
			return err
		}
		if id == 0 {
			seq, err := nextDocSeq(ctx, tx, branchID, "order")
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, supplier_name, supplier_id, note, deliver_on,
				created_by) VALUES ($1, 'order', $2, 'draft', $3, $4, $5, $6, $7) RETURNING id`, branchID, seq, s.Name, s.ID, in.Note, deliver,
				nullID(actor.ID)).Scan(&id); err != nil {
				return err
			}
		} else {
			var kind, status string
			err := tx.QueryRow(ctx, `SELECT kind, status FROM stock_docs WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).Scan(&kind, &status)
			if isNoRows(err) || (err == nil && kind != "order") {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if status != "draft" {
				return ErrInvalidState("only a draft order can be changed")
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET supplier_name=$2, supplier_id=$3, note=$4, deliver_on=$5 WHERE id=$1`,
				id, s.Name, s.ID, in.Note, deliver); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM stock_doc_lines WHERE doc_id=$1`, id); err != nil {
				return err
			}
		}
		if err := useTemplate(ctx, tx, branchID, id, "order", in.TemplateID, actor); err != nil {
			return err
		}
		levels := map[int64]stock.Level{}
		if err := rowsEach(ctx, tx, `SELECT stock_item_id, last_amt, last_qty FROM stock_levels WHERE branch_id=$1`, []any{branchID},
			func(r pgx.Rows) error {
				var it int64
				var l stock.Level
				if err := r.Scan(&it, &l.LastAmt, &l.LastQty); err != nil {
					return err
				}
				levels[it] = l
				return nil
			}); err != nil {
			return err
		}
		var total int64
		for i, x := range in.Lines {
			if x.UnitQty <= 0 || x.UnitQty > 1_000_000_000 || (x.Price != nil && *x.Price < 0) {
				return ErrValidation("every line needs how many")
			}
			if x.Price != nil && *x.Price > moneyMax {
				return errAmountBig(i)
			}
			var unit string
			if err := tx.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`, x.StockItemID, mid).
				Scan(&unit); err != nil {
				if isNoRows(err) {
					return ErrValidation("no such stock item")
				}
				return err
			}
			var factor int64 = stock.Milli
			if x.UnitID != nil {
				err := tx.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
					Scan(&unit, &factor)
				if isNoRows(err) {
					return ErrValidation("no such unit")
				} else if err != nil {
					return err
				}
			}
			qty := stock.MulDiv(x.UnitQty, factor, stock.Milli)
			// the expected price: as written, or the last paid for one of the unit
			var price int64
			if x.Price != nil {
				price = *x.Price
			} else {
				price = levels[x.StockItemID].AtLast(factor)
			}
			amt := stock.MulDiv(x.UnitQty, price, stock.Milli)
			if amt > moneyMax {
				return errAmountBig(i)
			}
			total += amt
			if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, price, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, x.StockItemID, x.UnitID, unit, x.UnitQty, qty, amt, price, i); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE stock_docs SET total=$2 WHERE id=$1`, id, total)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, id)
}

// OrderAct sends a draft order (send: it is on the way), closes one that is
// waiting for goods (close: the rest is not wanted) or drops a draft
// (drop).
func (a *App) OrderAct(ctx context.Context, u *User, branchID, id int64, act string) (*StockDoc, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, status string
		err := tx.QueryRow(ctx, `SELECT kind, status FROM stock_docs WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).Scan(&kind, &status)
		if isNoRows(err) || (err == nil && kind != "order") {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		switch {
		case act == "send" && status == "draft":
			_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='sent', sent_at=now() WHERE id=$1`, id)
		case act == "send" && (status == "sent" || status == "partial"):
			// sent again (pasted once more): nothing changes
		case act == "close" && (status == "sent" || status == "partial"):
			_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='closed', voided_at=now() WHERE id=$1`, id)
		case act == "drop" && status == "draft":
			_, err = tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now() WHERE id=$1`, id)
		default:
			return ErrInvalidState("the order is " + status)
		}
		if err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, id)
}

// OrderText is the order as a message for the supplier, in its language
// (the store's when it has none, or lang when asked): the store, the
// number, the day, each line in the supplier's own name and code of it,
// the note. Amounts are left out.
func (a *App) OrderText(ctx context.Context, branchID, id int64, lang string) (string, error) {
	docs, err := stockDocs(ctx, a.DB, branchID, &id, "order", nil, 1, false)
	if err != nil {
		return "", err
	}
	if len(docs) == 0 {
		return "", ErrNotFound
	}
	d := docs[0]
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return "", err
	}
	theirs := map[int64][2]string{}
	if d.SupplierID != nil {
		var sl string
		if err := a.DB.QueryRow(ctx, `SELECT lang FROM suppliers WHERE id=$1`, *d.SupplierID).Scan(&sl); err != nil {
			return "", err
		}
		if lang == "" {
			lang = sl
		}
		if err := rowsEach(ctx, a.DB, `SELECT stock_item_id, code, name FROM supplier_items WHERE supplier_id=$1`, []any{*d.SupplierID},
			func(r pgx.Rows) error {
				var it int64
				var c, n string
				if err := r.Scan(&it, &c, &n); err != nil {
					return err
				}
				theirs[it] = [2]string{c, n}
				return nil
			}); err != nil {
			return "", err
		}
	}
	if lang == "" {
		lang = b.MenuLang
	}
	var sb strings.Builder
	sb.WriteString(a.sysText(ctx, lang, "sys.kc.po.head", "store", b.Name, "no", d.No))
	sb.WriteString("\n")
	if d.DeliverOn != nil {
		sb.WriteString(a.sysText(ctx, lang, "sys.kc.po.deliver", "date", *d.DeliverOn))
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
	for i, l := range d.Lines {
		name := l.Name
		if t, ok := theirs[l.StockItemID]; ok {
			if t[1] != "" {
				name = t[1]
			}
			if t[0] != "" {
				name = "[" + t[0] + "] " + name
			}
		}
		fmt.Fprintf(&sb, "%d. %s × %s %s\n", i+1, name, milliText(l.UnitQty), a.unitWord(ctx, lang, l.UnitName))
	}
	if d.Note != "" {
		sb.WriteString("\n")
		sb.WriteString(a.sysText(ctx, lang, "sys.kc.po.note", "note", d.Note))
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
	sb.WriteString(a.sysText(ctx, lang, "sys.kc.po.thanks"))
	return sb.String(), nil
}

// unitWord is a base unit with a name in every language (stockUnits) in
// lang: pc is 个 to a Chinese supplier; any other unit is as written.
func (a *App) unitWord(ctx context.Context, lang, unit string) string {
	if c := strings.ToLower(strings.TrimSpace(unit)); slices.Contains(stockUnits, c) {
		return a.sysText(ctx, lang, "sys.kc.u."+c)
	}
	return unit
}

// milliText writes thousandths as a plain number: 12000 is "12", 1500 "1.5".
func milliText(v int64) string {
	s := fmt.Sprintf("%d.%03d", v/stock.Milli, v%stock.Milli)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// ---- the suggestions (订货建议) ----

// SuggestLine is one stock item to buy: how many of the unit it is bought
// in (rounded up), what the book has, what is on the way, what it is
// filled up to, and what it should cost at the last price.
type SuggestLine struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitID      *int64 `json:"unit_id"`
	UnitName    string `json:"unit_name"`
	UnitQty     int64  `json:"unit_qty"`
	Book        int64  `json:"book"`
	Transit     int64  `json:"transit"`
	Target      int64  `json:"target"`
	Status      string `json:"status"`
	Amount      *int64 `json:"amount"`
}

// SuggestGroup is what to buy of one supplier (none: the items no supplier
// is main for), with the next day it can deliver.
type SuggestGroup struct {
	Supplier     *Supplier     `json:"supplier"`
	NextDelivery string        `json:"next_delivery,omitempty"`
	Lines        []SuggestLine `json:"lines"`
	Amount       *int64        `json:"amount"`
	// below the supplier's least order
	Short bool `json:"short,omitempty"`
}

// OrderSuggest is what the store should buy (§9.2): the stock items below
// their alert line, each filled up to its par (a quantity, or so many days
// of use; the alert line when no par is set) less the book and what is on
// the way, in the unit it is bought in rounded up, at least the supplier's
// least; grouped by the item's main supplier.
func (a *App) OrderSuggest(ctx context.Context, u *User, branchID int64, now time.Time) ([]SuggestGroup, error) {
	costs := canCost(u, branchID)
	items, err := stockItems(ctx, a.DB, branchID, nil, true)
	if err != nil {
		return nil, err
	}
	transit, err := onTheWay(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	sups, err := a.Suppliers(ctx, nil, branchID, false, now)
	if err != nil {
		return nil, err
	}
	type src struct {
		sup *Supplier
		it  SupplierItem
	}
	main := map[int64]src{}
	for i := range sups {
		for _, it := range sups[i].Items {
			if it.Main {
				main[it.StockItemID] = src{&sups[i], it}
			}
		}
	}
	groups := map[int64]*SuggestGroup{}
	var keys []int64
	for _, s := range items {
		l := s.Level
		if l == nil || l.Unused || s.Class == "semi" && s.SemiMode == "expand" || (l.Status != "low" && l.Status != "out" && l.Status != "negative") {
			continue
		}
		var target int64
		switch {
		case l.ParQty != nil:
			target = *l.ParQty
		case l.ParDays != nil && l.DailyUse != nil:
			target = int64(*l.ParDays) * *l.DailyUse
		case l.AlertQty != nil:
			target = *l.AlertQty
		case l.AlertDays != nil && l.DailyUse != nil:
			target = int64(*l.AlertDays) * *l.DailyUse
		}
		if target-l.Avail()-transit[s.ID] <= 0 {
			continue
		}
		m, has := main[s.ID]
		// the unit it is bought in: the supplier's, the item's buying unit, the base
		var unitID *int64
		unitName, factor := s.Unit, int64(stock.Milli)
		if has && m.it.UnitID != nil {
			unitID, unitName, factor = m.it.UnitID, m.it.UnitName, m.it.Factor
		} else {
			for _, x := range s.Units {
				if x.BuyDefault {
					id := x.ID
					unitID, unitName, factor = &id, x.Name, x.Factor
				}
			}
		}
		// whole units, rounded up
		n := fillUp(target, l.Avail(), transit[s.ID], factor)
		if has {
			// the least the supplier takes an order of is in the supplier's
			// unit: written in the base unit while the line is in the item's
			// buying unit, it is so many whole buying units
			least := m.it.MinQty
			if m.it.UnitID == nil && unitID != nil && factor > 0 {
				least = (least + factor - 1) / factor * stock.Milli
			}
			n = max(n, least)
		}
		line := SuggestLine{StockItemID: s.ID, Name: s.Name, Unit: s.Unit, UnitID: unitID, UnitName: unitName, UnitQty: n, Book: l.Avail(),
			Transit: transit[s.ID], Target: target, Status: l.Status}
		var key int64
		if has {
			key = m.sup.ID
		}
		g := groups[key]
		if g == nil {
			g = &SuggestGroup{Lines: []SuggestLine{}}
			if has {
				g.Supplier, g.NextDelivery = m.sup, m.sup.NextDelivery
			}
			groups[key] = g
			keys = append(keys, key)
		}
		if costs && l.LastPrice != nil {
			amt := stock.MulDiv(stock.MulDiv(n, factor, stock.Milli), *l.LastPrice, stock.Milli*1000)
			line.Amount = &amt
		}
		g.Lines = append(g.Lines, line)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] != 0 && (keys[j] == 0 || keys[i] < keys[j]) })
	out := []SuggestGroup{}
	for _, k := range keys {
		g := groups[k]
		if costs {
			var sum int64
			for _, l := range g.Lines {
				if l.Amount != nil {
					sum += *l.Amount
				}
			}
			g.Amount = &sum
			g.Short = g.Supplier != nil && g.Supplier.MinAmount > 0 && sum < g.Supplier.MinAmount
		}
		if g.Supplier != nil {
			g.Supplier.Items = nil
		}
		out = append(out, *g)
	}
	return out, nil
}

// onTheWay is what each stock item has on the way: ordered on orders sent
// and not closed, less what came (an order line something else came for
// is not on the way any more).
func onTheWay(ctx context.Context, q Querier, branchID int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	// ordered and not come yet, and sent by another store of the merchant
	// and not taken in yet (调拨在途, §12)
	err := rowsEach(ctx, q, `SELECT item, sum(n) FROM (
		SELECT l.stock_item_id AS item, GREATEST(l.qty - COALESCE((SELECT sum(r.qty) FROM stock_doc_lines r
			JOIN stock_docs x ON x.id = r.doc_id WHERE r.order_line = l.id AND x.status = 'posted'), 0), 0) AS n
		FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id
		WHERE d.branch_id = $1 AND d.kind = 'order' AND d.status IN ('sent', 'partial')
			AND NOT EXISTS (SELECT 1 FROM stock_doc_lines r JOIN stock_docs x ON x.id = r.doc_id
				WHERE r.order_line = l.id AND x.status = 'posted' AND r.sub_for IS NOT NULL)
		UNION ALL
		SELECT l.stock_item_id, l.qty FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id
		WHERE d.other_branch = $1 AND d.kind = 'transfer' AND d.status = 'sent') t
		GROUP BY item`, []any{branchID}, func(r pgx.Rows) error {
		var it, n int64
		if err := r.Scan(&it, &n); err != nil {
			return err
		}
		out[it] = n
		return nil
	})
	return out, err
}
