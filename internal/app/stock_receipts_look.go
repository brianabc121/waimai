package app

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// The back office's 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7): what is
// off on the receipts is looked at once (知道了); what was refused can be
// shown to the supplier by a link to its photos; how each supplier delivered
// this month; what was off of each receipt on the supplier's statement.
// None of it moves goods or money.

// SeeReceipt marks a receipt as looked at (what was off of it, a price
// above the last, something given, money paid from the drawer). Once.
func (a *App) SeeReceipt(ctx context.Context, u *User, branchID, docID int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE stock_docs SET seen_at = now(), seen_by = $3
		WHERE id = $2 AND branch_id = $1 AND kind = 'receive' AND seen_at IS NULL`, branchID, docID, u.ID)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_docs WHERE id = $2 AND branch_id = $1 AND kind = 'receive')`,
		branchID, docID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// stockShareDays is how long a link to a receipt's photos for the supplier
// opens.
const stockShareDays = 30

// ReceiptPhotoLinks are links anyone may open, for 30 days, to the photos
// of what was refused on a receipt and of its delivery note (to send the
// supplier with what was short and refused), by photo.
func (a *App) ReceiptPhotoLinks(ctx context.Context, branchID, docID int64) (map[int64]string, error) {
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_docs WHERE id = $2 AND branch_id = $1 AND kind = 'receive')`,
		branchID, docID).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	until := time.Now().Add(stockShareDays * 24 * time.Hour).Unix()
	out := map[int64]string{}
	err := rowsEach(ctx, a.DB, `SELECT p.id FROM stock_photos p LEFT JOIN stock_doc_lines l ON l.id = p.doc_line_id
		WHERE p.branch_id = $1 AND (p.doc_id = $2 OR l.doc_id = $2) ORDER BY p.id`, []any{branchID, docID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		out[id] = fmt.Sprintf("/api/v1/stock-photos/%d/%d/%s", id, until, a.stockShareSig(id, until))
		return nil
	})
	return out, err
}

func (a *App) stockShareSig(id, until int64) string {
	b := make([]byte, 16)
	binary.BigEndian.PutUint64(b, uint64(id))
	binary.BigEndian.PutUint64(b[8:], uint64(until))
	return a.derive("stock-photo-share:", b)[:22]
}

// SharedStockPhoto is a photo of a receipt by its link, while it opens.
func (a *App) SharedStockPhoto(ctx context.Context, id int64, until, sig string) (File, error) {
	u, err := strconv.ParseInt(until, 10, 64)
	if err != nil || time.Now().Unix() > u || subtle.ConstantTimeCompare([]byte(sig), []byte(a.stockShareSig(id, u))) != 1 {
		return File{}, ErrNotFound
	}
	var branchID int64
	if err := a.DB.QueryRow(ctx, `SELECT p.branch_id FROM stock_photos p LEFT JOIN stock_doc_lines l ON l.id = p.doc_line_id
		LEFT JOIN stock_docs d ON d.id = COALESCE(p.doc_id, l.doc_id) WHERE p.id = $1 AND d.kind = 'receive'`, id).Scan(&branchID); err != nil {
		if isNoRows(err) {
			return File{}, ErrNotFound
		}
		return File{}, err
	}
	return a.StockPhotoFile(ctx, branchID, id, false)
}

// SupplierDelivery is how a supplier delivered to a store in a month
// (这个月各家送货准不准): receipts, those against an order, those just as
// ordered (nothing short, refused, something else or another price), the
// lines short, refused, something else, dearer than the last; and what was
// short or refused at the order's price (costs only).
type SupplierDelivery struct {
	SupplierID int64  `json:"supplier_id"`
	Name       string `json:"name"`
	Market     bool   `json:"market,omitempty"`
	Receipts   int    `json:"receipts"`
	Ordered    int    `json:"ordered"`
	Exact      int    `json:"exact"`
	Short      int    `json:"short"`
	Rejected   int    `json:"rejected"`
	Sub        int    `json:"sub"`
	Up         int    `json:"up"`
	Off        *int64 `json:"off,omitempty"`
}

// SupplierDeliveries is how each supplier delivered in a month of the
// store's days ("2026-12"; "" this month), the most receipts first.
func (a *App) SupplierDeliveries(ctx context.Context, u *User, branchID int64, month string) ([]SupplierDelivery, string, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, "", err
	}
	loc := b.location()
	if month == "" {
		month = time.Now().In(loc).Format("2006-01")
	}
	from, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return nil, "", ErrValidation("month is like 2026-12")
	}
	to := from.AddDate(0, 1, 0)
	costs := canCost(u, branchID)
	type doc struct {
		sup     int
		ordered bool
		off     bool
	}
	out := []SupplierDelivery{}
	at := map[int64]int{}
	docs := map[int64]*doc{}
	err = rowsEach(ctx, a.DB, `SELECT d.id, s.id, s.name, s.market, d.order_id IS NOT NULL, l.id IS NOT NULL,
			COALESCE(l.short, 0), COALESCE(l.rejected, 0), l.sub_for IS NOT NULL, COALESCE(l.price_up, 0) > 0,
			COALESCE(ol.price, 0) > 0 AND l.unit_id IS NOT DISTINCT FROM ol.unit_id AND l.sub_for IS NULL AND NOT l.gift
				-- a line taken in by its amount (a note photographed, an amount
				-- in the grid) is off by its amount, as receive says (review
				-- 5b80f72 B07-12: it was never another price)
				AND CASE WHEN l.price IS NOT NULL THEN l.price <> ol.price
					ELSE l.amount <> round(l.unit_qty::numeric * ol.price / 1000) END,
			COALESCE(ol.price, 0), COALESCE(ol.unit_qty, 0), COALESCE(ol.qty, 0), COALESCE(l.price, 0), COALESCE(l.unit_qty, 0), COALESCE(l.qty, 0)
		FROM stock_docs d JOIN suppliers s ON s.id = d.supplier_id
		LEFT JOIN stock_doc_lines l ON l.doc_id = d.id LEFT JOIN stock_doc_lines ol ON ol.id = l.order_line
		WHERE d.branch_id = $1 AND d.kind = 'receive' AND d.status = 'posted' AND d.created_at >= $2 AND d.created_at < $3
		ORDER BY d.id, l.id`, []any{branchID, from, to}, func(r pgx.Rows) error {
		var did, sid int64
		var name string
		var market, ordered, hasLine, sub, up, priced bool
		var short, rejected, oprice, ouq, oq, price, uq, q int64
		if err := r.Scan(&did, &sid, &name, &market, &ordered, &hasLine, &short, &rejected, &sub, &up, &priced,
			&oprice, &ouq, &oq, &price, &uq, &q); err != nil {
			return err
		}
		i, ok := at[sid]
		if !ok {
			i = len(out)
			at[sid] = i
			out = append(out, SupplierDelivery{SupplierID: sid, Name: name, Market: market})
			if costs {
				out[i].Off = new(int64)
			}
		}
		s := &out[i]
		d := docs[did]
		if d == nil {
			d = &doc{sup: i, ordered: ordered}
			docs[did] = d
			s.Receipts++
			if ordered {
				s.Ordered++
			}
		}
		if !hasLine {
			return nil
		}
		if short > 0 {
			s.Short++
		}
		if rejected > 0 {
			s.Rejected++
		}
		if sub {
			s.Sub++
		}
		if up {
			s.Up++
		}
		if short > 0 || rejected > 0 || sub || priced {
			d.off = true
		}
		if s.Off != nil && short+rejected > 0 {
			// at the order's price, else the price it came at
			switch {
			case oprice > 0 && oq > 0:
				*s.Off += offAt(short+rejected, ouq, oprice, oq*1000)
			case price > 0 && q > 0:
				*s.Off += offAt(short+rejected, uq, price, q*1000)
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	for _, d := range docs {
		if d.ordered && !d.off {
			out[d.sup].Exact++
		}
	}
	sortDeliveries(out)
	return out, month, nil
}

// offAt is a × b × c / d rounded half up (all above zero), without
// overflowing on the way.
func offAt(a, b, c, d int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(c)).Mul(n, big.NewInt(2)).Add(n, big.NewInt(d))
	return n.Quo(n, big.NewInt(2*d)).Int64()
}

func sortDeliveries(out []SupplierDelivery) {
	slices.SortStableFunc(out, func(x, y SupplierDelivery) int {
		if c := cmp.Compare(y.Receipts, x.Receipts); c != 0 {
			return c
		}
		return cmp.Compare(x.Name, y.Name)
	})
}

// EntryOff is what was off of a receipt on a supplier's statement: short,
// refused (base thousandths) and why, or something else instead.
type EntryOff struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Short    int64  `json:"short,omitempty"`
	Rejected int64  `json:"rejected,omitempty"`
	Reason   string `json:"reason,omitempty"`
	SubFor   string `json:"sub_for,omitempty"`
}

// entriesOff puts on the receipts of a supplier's entries what was off.
func entriesOff(ctx context.Context, q Querier, es []SupplierEntry) error {
	at := map[int64][]int{}
	var ids []int64
	for i, e := range es {
		if e.DocID != nil && e.Kind == "supplier_bill" {
			if _, ok := at[*e.DocID]; !ok {
				ids = append(ids, *e.DocID)
			}
			at[*e.DocID] = append(at[*e.DocID], i)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return rowsEach(ctx, q, `SELECT l.doc_id, s.name, s.unit, l.short, l.rejected, COALESCE(l.reject_reason, ''), COALESCE(sf.name, '')
		FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id LEFT JOIN stock_items sf ON sf.id = l.sub_for
		WHERE l.doc_id = ANY($1) AND (l.short > 0 OR l.rejected > 0 OR l.sub_for IS NOT NULL) ORDER BY l.sort, l.id`, []any{ids},
		func(r pgx.Rows) error {
			var did int64
			var o EntryOff
			if err := r.Scan(&did, &o.Name, &o.Unit, &o.Short, &o.Rejected, &o.Reason, &o.SubFor); err != nil {
				return err
			}
			for _, i := range at[did] {
				es[i].Off = append(es[i].Off, o)
			}
			return nil
		})
}
