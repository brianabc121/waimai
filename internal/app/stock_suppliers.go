package app

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Suppliers (docs/INVENTORY_DESIGN.md §9.1): the merchant's, shared by its
// stores; each says how it is paid (现结 / 月结), when it delivers, where
// orders go and in what language, and what it supplies (its own code and
// name, the unit it is bought in, the least it takes, the main supplier of
// an item). Every merchant has a built-in 菜市场 / 零买, paid on the spot.

const suppliersMax = 200
const supplierItemsMax = 300

var errSupplierOwed = Err(http.StatusConflict, "SUPPLIER_OWED", "the stores still owe this supplier or it owes them: settle first")

type Supplier struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Contact     string `json:"contact"`
	Phone       string `json:"phone"`
	PhoneExt    string `json:"phone_ext"`
	Chat        string `json:"chat"`
	ChatID      string `json:"chat_id"`
	Lang        string `json:"lang"`
	Terms       string `json:"terms"`
	TermsDays   int    `json:"terms_days"`
	DeliverDays int    `json:"deliver_days"`
	OrderBefore string `json:"order_before"`
	MinAmount   int64  `json:"min_amount"`
	Note        string `json:"note"`
	Market      bool   `json:"market"`
	Archived    bool   `json:"archived,omitempty"`
	// for a store: the next day it can deliver an order sent now, and what
	// the store owes it (nil without 进货付款)
	NextDelivery string         `json:"next_delivery,omitempty"`
	Due          *int64         `json:"due,omitempty"`
	Items        []SupplierItem `json:"items"`
	// what of it falls due within 3 days or is late, and the first day
	// anything owed falls due (with 进货付款)
	DueSoon int64  `json:"due_soon,omitempty"`
	DueLate int64  `json:"due_late,omitempty"`
	DueOn   string `json:"due_on,omitempty"`
}

// SupplierItem is a stock item a supplier supplies. LastPrice is what the
// store last paid this supplier for one base unit, in thousandths of a
// cent (nil without inventory.cost or never bought from it).
type SupplierItem struct {
	StockItemID int64  `json:"stock_item_id"`
	Item        string `json:"item"`
	Unit        string `json:"unit"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	UnitID      *int64 `json:"unit_id"`
	UnitName    string `json:"unit_name"`
	Factor      int64  `json:"factor"`
	MinQty      int64  `json:"min_qty"`
	Main        bool   `json:"main"`
	LastPrice   *int64 `json:"last_price"`
}

type SupplierItemInput struct {
	StockItemID int64  `json:"stock_item_id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	UnitID      *int64 `json:"unit_id"`
	MinQty      int64  `json:"min_qty"`
	Main        bool   `json:"main"`
}

type SupplierInput struct {
	Name        string              `json:"name"`
	Contact     string              `json:"contact"`
	Phone       string              `json:"phone"`
	PhoneExt    string              `json:"phone_ext"`
	Chat        string              `json:"chat"`
	ChatID      string              `json:"chat_id"`
	Lang        string              `json:"lang"`
	Terms       string              `json:"terms"`
	TermsDays   int                 `json:"terms_days"`
	DeliverDays int                 `json:"deliver_days"`
	OrderBefore string              `json:"order_before"`
	MinAmount   int64               `json:"min_amount"`
	Note        string              `json:"note"`
	Items       []SupplierItemInput `json:"items"`
}

// ensureMarket makes the merchant's 菜市场 / 零买 when it has none yet.
func ensureMarket(ctx context.Context, q Querier, merchantID int64) error {
	_, err := q.Exec(ctx, `INSERT INTO suppliers (merchant_id, name, market) VALUES ($1, '', true)
		ON CONFLICT (merchant_id) WHERE market DO NOTHING`, merchantID)
	return err
}

// suppliersOf reads the merchant's suppliers (one by id, or all of them),
// with what each supplies.
func suppliersOf(ctx context.Context, q Querier, merchantID int64, id *int64, archived bool) ([]Supplier, error) {
	out := []Supplier{}
	err := rowsEach(ctx, q, `SELECT id, name, contact, phone, phone_ext, chat, chat_id, lang, terms, terms_days, deliver_days, order_before,
			min_amount, note, market, archived FROM suppliers
		WHERE merchant_id=$1 AND ($2::bigint IS NULL OR id=$2) AND (NOT archived OR $3 OR $2::bigint IS NOT NULL)
		ORDER BY archived, market DESC, name, id`, []any{merchantID, id, archived}, func(r pgx.Rows) error {
		s := Supplier{Items: []SupplierItem{}}
		if err := r.Scan(&s.ID, &s.Name, &s.Contact, &s.Phone, &s.PhoneExt, &s.Chat, &s.ChatID, &s.Lang, &s.Terms, &s.TermsDays, &s.DeliverDays,
			&s.OrderBefore, &s.MinAmount, &s.Note, &s.Market, &s.Archived); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, s := range out {
		idx[s.ID], ids[i] = i, s.ID
	}
	err = rowsEach(ctx, q, `SELECT x.supplier_id, x.stock_item_id, s.name, s.unit, x.code, x.name, x.unit_id, COALESCE(u.name, ''),
			COALESCE(u.factor, 1000), x.min_qty, x.main
		FROM supplier_items x JOIN stock_items s ON s.id = x.stock_item_id LEFT JOIN stock_units u ON u.id = x.unit_id
		WHERE x.supplier_id = ANY($1) AND NOT s.archived ORDER BY x.sort, s.name, s.id`, []any{ids}, func(r pgx.Rows) error {
		var sid int64
		var it SupplierItem
		if err := r.Scan(&sid, &it.StockItemID, &it.Item, &it.Unit, &it.Code, &it.Name, &it.UnitID, &it.UnitName, &it.Factor,
			&it.MinQty, &it.Main); err != nil {
			return err
		}
		out[idx[sid]].Items = append(out[idx[sid]].Items, it)
		return nil
	})
	return out, err
}

// Suppliers lists the merchant's suppliers for a store: when each can
// deliver next, what the store last paid each for what it supplies (with
// inventory.cost) and what the store owes each (with 进货付款).
func (a *App) Suppliers(ctx context.Context, u *User, branchID int64, archived bool, now time.Time) ([]Supplier, error) {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := ensureMarket(ctx, a.DB, mid); err != nil {
		return nil, err
	}
	out, err := suppliersOf(ctx, a.DB, mid, nil, archived)
	if err != nil {
		return nil, err
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].NextDelivery = nextDelivery(&out[i], now, b.location()).Format("2006-01-02")
	}
	if canCost(u, branchID) {
		last, err := supplierPrices(ctx, a.DB, branchID)
		if err != nil {
			return nil, err
		}
		for i := range out {
			for j := range out[i].Items {
				if p, ok := last[[2]int64{out[i].ID, out[i].Items[j].StockItemID}]; ok {
					out[i].Items[j].LastPrice = &p
				}
			}
		}
	}
	if u == nil || u.Entry != EntryWork && u.Can(branchID, PermInventoryPurchase) {
		dues, err := a.SupplierDues(ctx, branchID)
		if err != nil {
			return nil, err
		}
		for i := range out {
			var d int64
			for _, x := range dues {
				if x.SupplierID == out[i].ID {
					d = x.Due
				}
			}
			out[i].Due = &d
			if d <= 0 {
				continue
			}
			bills, err := openBills(ctx, a.DB, branchID, &out[i], d, b.location(), now)
			if err != nil {
				return nil, err
			}
			for _, bl := range bills {
				if bl.Open == 0 {
					continue
				}
				if out[i].DueOn == "" {
					out[i].DueOn = bl.DueOn
				}
				if bl.Late {
					out[i].DueLate += bl.Open
				} else if bl.Soon {
					out[i].DueSoon += bl.Open
				}
			}
		}
	}
	return out, nil
}

// supplierPrices is what the store last paid each supplier for one base
// unit of each stock item (thousandths of a cent), from its receipts that
// stand. A line given free ("buy ten, one free") is not a price paid: read
// as the last price it made a return's default value 0, and what the store
// owed did not go down (review 5b80f72 B07-1).
func supplierPrices(ctx context.Context, q Querier, branchID int64) (map[[2]int64]int64, error) {
	out := map[[2]int64]int64{}
	err := rowsEach(ctx, q, `SELECT DISTINCT ON (d.supplier_id, l.stock_item_id) d.supplier_id, l.stock_item_id, l.amount, l.qty
		FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id
		WHERE d.branch_id = $1 AND d.kind = 'receive' AND d.status = 'posted' AND d.supplier_id IS NOT NULL AND l.qty > 0
			AND NOT l.gift AND l.amount > 0
		ORDER BY d.supplier_id, l.stock_item_id, d.id DESC, l.id DESC`, []any{branchID}, func(r pgx.Rows) error {
		var s, it, amt, qty int64
		if err := r.Scan(&s, &it, &amt, &qty); err != nil {
			return err
		}
		out[[2]int64{s, it}] = unitPrice(amt, qty)
		return nil
	})
	return out, err
}

// nextDelivery is the first day an order sent at now can come: from
// tomorrow (the day after when it is past the supplier's time to order),
// on one of its delivery days.
func nextDelivery(s *Supplier, now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	if s.OrderBefore != "" && l.Format("15:04") >= s.OrderBefore {
		d = d.AddDate(0, 0, 1)
	}
	for i := 0; i < 7 && s.DeliverDays != 0 && s.DeliverDays&(1<<int(d.Weekday())) == 0; i++ {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func (in *SupplierInput) clean() error {
	trim := func(p *string) { *p = strings.TrimSpace(*p) }
	for _, p := range []*string{&in.Name, &in.Contact, &in.Phone, &in.ChatID, &in.Lang, &in.Note, &in.OrderBefore} {
		trim(p)
	}
	n := utf8.RuneCountInString
	switch {
	case n(in.Name) > 60 || n(in.Contact) > 40 || n(in.Phone) > 30 || n(in.ChatID) > 60 || n(in.Lang) > 10 || n(in.Note) > 200:
		return ErrValidation("a field is too long")
	case in.Chat != "" && in.Chat != "whatsapp" && in.Chat != "wechat" && in.Chat != "line" && in.Chat != "telegram" && in.Chat != "viber":
		return ErrValidation("no such chat app")
	case in.Terms != "cash" && in.Terms != "month":
		return ErrValidation("paid on the spot or by the month")
	case in.Terms == "month" && (in.TermsDays < 1 || in.TermsDays > 120):
		return ErrValidation("by the month is 1 to 120 days")
	case in.DeliverDays < 0 || in.DeliverDays > 127:
		return ErrValidation("no such delivery days")
	case in.OrderBefore != "" && !hhmm.MatchString(in.OrderBefore):
		return ErrValidation("order before is a time like 16:00")
	case in.MinAmount < 0:
		return ErrValidation("the least order is from 0")
	case len(in.Items) > supplierItemsMax:
		return ErrValidation("a supplier supplies up to 300 stock items")
	}
	// paid on the spot keeps no days of its own: a number left over from
	// 月结 is not written (review 5b80f72 B07-17: 150 broke the table's check)
	if in.Terms == "cash" && (in.TermsDays < 1 || in.TermsDays > 120) {
		in.TermsDays = 0
	}
	if in.TermsDays == 0 {
		in.TermsDays = 30
	}
	seen := map[int64]bool{}
	for i := range in.Items {
		it := &in.Items[i]
		trim(&it.Code)
		trim(&it.Name)
		if seen[it.StockItemID] {
			return ErrValidation("a stock item is in the list twice")
		}
		seen[it.StockItemID] = true
		if n(it.Code) > 30 || n(it.Name) > 60 || it.MinQty < 0 {
			return ErrValidation("a supplied item is not right")
		}
	}
	return nil
}

// SaveSupplier writes a supplier and what it supplies (inventory.purchase).
// The built-in 菜市场 keeps paying on the spot.
func (a *App) SaveSupplier(ctx context.Context, branchID, id int64, in SupplierInput, actor Actor) (int64, error) {
	if err := in.clean(); err != nil {
		return 0, err
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	// the supplier's number as kept, one without its code of the store's country (docs/PHONE_CHECK_DESIGN.md §8)
	cc, err := storeCountry(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	if in.Phone, in.PhoneExt, err = bizPhone(in.Phone, in.PhoneExt, cc); err != nil {
		return 0, err
	}
	var saved int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		sid := id // a try run again starts from the id asked for
		if sid == 0 {
			if in.Name == "" {
				return ErrValidation("a supplier needs a name")
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM suppliers WHERE merchant_id=$1 AND NOT archived`, mid).Scan(&n); err != nil {
				return err
			}
			if n >= suppliersMax {
				return ErrValidation("up to 200 suppliers")
			}
			if err := tx.QueryRow(ctx, `INSERT INTO suppliers (merchant_id, name, contact, phone, chat, chat_id, lang, terms, terms_days,
				deliver_days, order_before, min_amount, note, created_by, phone_ext) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`,
				mid, in.Name, in.Contact, in.Phone, in.Chat, in.ChatID, in.Lang, in.Terms, in.TermsDays, in.DeliverDays, in.OrderBefore,
				in.MinAmount, in.Note, nullID(actor.ID), in.PhoneExt).Scan(&sid); err != nil {
				return err
			}
		} else {
			var market bool
			err := tx.QueryRow(ctx, `SELECT market FROM suppliers WHERE id=$1 AND merchant_id=$2 AND NOT archived FOR UPDATE`, sid, mid).Scan(&market)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if market {
				in.Terms = "cash"
			} else if in.Name == "" {
				return ErrValidation("a supplier needs a name")
			}
			if _, err = tx.Exec(ctx, `UPDATE suppliers SET name=$2, contact=$3, phone=$4, chat=$5, chat_id=$6, lang=$7, terms=$8, terms_days=$9,
				deliver_days=$10, order_before=$11, min_amount=$12, note=$13, phone_ext=$14, updated_at=now() WHERE id=$1`,
				sid, in.Name, in.Contact, in.Phone, in.Chat, in.ChatID, in.Lang, in.Terms, in.TermsDays, in.DeliverDays, in.OrderBefore,
				in.MinAmount, in.Note, in.PhoneExt); err != nil {
				return err
			}
		}
		saved = sid
		if in.Items == nil {
			return nil
		}
		// what it supplies is written with it: a list refused leaves no
		// supplier made or changed behind (review 5b80f72 B07-6: saved again,
		// it was a second supplier of the same name)
		return saveSupplierItems(ctx, tx, mid, sid, in.Items)
	})
	if err != nil {
		return 0, err
	}
	return saved, nil
}

// saveSupplierItems replaces what a supplier supplies. An item made this
// supplier's main one stops being another's.
func saveSupplierItems(ctx context.Context, tx pgx.Tx, merchantID, supplierID int64, items []SupplierItemInput) error {
	{
		for _, it := range items {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
				it.StockItemID, merchantID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("no such stock item")
			}
			if it.UnitID != nil {
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_units WHERE id=$1 AND stock_item_id=$2)`,
					*it.UnitID, it.StockItemID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return ErrValidation("no such unit")
				}
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM supplier_items WHERE supplier_id=$1`, supplierID); err != nil {
			return err
		}
		for i, it := range items {
			if it.Main {
				if _, err := tx.Exec(ctx, `UPDATE supplier_items SET main=false WHERE stock_item_id=$1 AND main`, it.StockItemID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO supplier_items (supplier_id, stock_item_id, code, name, unit_id, min_qty, main, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, supplierID, it.StockItemID, it.Code, it.Name, it.UnitID, it.MinQty, it.Main, i); err != nil {
				return err
			}
		}
		return nil
	}
}

// ArchiveSupplier stops a supplier (停用). One that is owed, or owes, at
// any store stays until that is settled (BALANCE_CHECK.md §2); the built-in
// 菜市场 stays.
func (a *App) ArchiveSupplier(ctx context.Context, branchID, id int64) error {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var market bool
		err := tx.QueryRow(ctx, `SELECT market FROM suppliers WHERE id=$1 AND merchant_id=$2 AND NOT archived FOR UPDATE`, id, mid).Scan(&market)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if market {
			return ErrValidation("the market stays")
		}
		var owed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM wallet_accounts WHERE kind='supplier_due' AND supplier_id=$1 AND balance <> 0)`,
			id).Scan(&owed); err != nil {
			return err
		}
		if owed {
			return errSupplierOwed
		}
		// an order sent and not all in yet can only be taken in from a
		// supplier in use, and counts as on its way till then: taken in or
		// closed first (review 5b80f72 B07-7)
		var nos []string
		if err := rowsEach(ctx, tx, `SELECT seq FROM stock_docs WHERE supplier_id=$1 AND kind='order' AND status IN ('sent', 'partial')
			ORDER BY id LIMIT 5`, []any{id}, func(r pgx.Rows) error {
			var seq int
			err := r.Scan(&seq)
			nos = append(nos, docNo("order", seq))
			return err
		}); err != nil {
			return err
		}
		if len(nos) > 0 {
			return ErrD(http.StatusConflict, "SUPPLIER_ORDERS", "orders sent to this supplier are not all in: take them in or close them first",
				map[string]any{"nos": strings.Join(nos, ", ")})
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='voided' WHERE supplier_id=$1 AND kind='order' AND status='draft'`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE suppliers SET archived=true, updated_at=now() WHERE id=$1`, id)
		return err
	})
}

// supplierOf reads a supplier of the store's merchant that is in use.
func supplierOf(ctx context.Context, q Querier, branchID, id int64) (*Supplier, error) {
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	s, err := suppliersOf(ctx, q, mid, &id, false)
	if err != nil {
		return nil, err
	}
	if len(s) == 0 || s[0].Archived {
		return nil, ErrValidation("no such supplier")
	}
	return &s[0], nil
}
