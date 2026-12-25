package app

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// The head office's sales report (docs/CHAIN_DESIGN.md §12.2, mockup 13):
// the stores side by side, the goods across the stores, the channels and
// the hours of the day, for the stores in reach, a group or some stores.
// Nothing here is worked out anew (rule LS6): a store's line is its own
// reconciliation (Reconciliation, the same as the takings page); the
// channels and the hours split that same set of orders (paid in the
// period, each at receivableSQL), so a store's channels and hours add up
// to its line; the goods are the lines of those orders at what they
// brought in, 不含税 (pricing.StaffBases, rule BK5, as the store's margin
// report and the commissions). Several stores are those added up, each
// currency on its own, never converted.

// HQChannels are the channels an order is in, one each, in the order the
// page lists them: dine-in, delivery the store brings, pickup, the delivery
// platforms, orders the staff took for customers (代客, not dine-in),
// service orders and parcels.
var HQChannels = []string{"dine_in", "delivery", "pickup", "platform", "staff", "service", "parcel"}

const hqChannelSQL = `(CASE WHEN o.kind = 'parcel' THEN 'parcel' WHEN o.kind = 'service' THEN 'service'
	WHEN o.order_type = 'platform' THEN 'platform' WHEN o.service_type = 'dine_in' THEN 'dine_in'
	WHEN o.order_type = 'staff' THEN 'staff' WHEN o.service_type = 'pickup' THEN 'pickup' ELSE 'delivery' END)`

// HQSalesCell is one store's part of a row.
type HQSalesCell struct {
	BranchID int64 `json:"branch_id"`
	Count    int   `json:"count"`
	Amount   int64 `json:"amount"`
}

// HQSalesStore is one store's line: its reconciliation in short.
type HQSalesStore struct {
	BranchID int64      `json:"branch_id"`
	Name     string     `json:"name"`
	Currency string     `json:"currency"`
	Recon    HQFinRecon `json:"recon"`
}

// HQSalesSum is the stores of one currency added up.
type HQSalesSum struct {
	Currency string     `json:"currency"`
	Stores   int        `json:"stores"`
	Recon    HQFinRecon `json:"recon"`
}

// HQSalesChannel is one channel in one currency: the orders and what they
// came to (receivableSQL), added up and store by store.
type HQSalesChannel struct {
	Currency string        `json:"currency"`
	Channel  string        `json:"channel"`
	Count    int           `json:"count"`
	Amount   int64         `json:"amount"`
	Stores   []HQSalesCell `json:"stores"`
}

// HQSalesHour is one hour of the day (the store's own clock, when the order
// was placed) in one currency, over every day of the period.
type HQSalesHour struct {
	Currency string        `json:"currency"`
	Hour     int           `json:"hour"`
	Count    int           `json:"count"`
	Amount   int64         `json:"amount"`
	Stores   []HQSalesCell `json:"stores"`
}

// HQSalesItemStore is what one store sold of a good.
type HQSalesItemStore struct {
	BranchID int64 `json:"branch_id"`
	Qty      int   `json:"qty"`
	Amount   int64 `json:"amount"`
}

// HQSalesItem is one good in one currency: a head office good with every
// store's sales of it together (HQItemID set), or a store's own good
// (BranchID set; ItemID 0 for a line of no good, by its name).
type HQSalesItem struct {
	Currency string             `json:"currency"`
	HQItemID int64              `json:"hq_item_id"`
	BranchID int64              `json:"branch_id"`
	ItemID   int64              `json:"item_id"`
	Code     string             `json:"code"`
	Name     string             `json:"name"`
	Qty      int                `json:"qty"`
	Amount   int64              `json:"amount"`
	Stores   []HQSalesItemStore `json:"stores"`
}

type HQSalesView struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Channel string `json:"channel"`
	// Brand is the head office brand the report is narrowed to (0 every
	// order); Brands the head office's brands to pick from.
	Brand    int64            `json:"brand"`
	Brands   []HQSalesBrand   `json:"brands"`
	Stores   []HQSalesStore   `json:"stores"`
	Sums     []HQSalesSum     `json:"sums"`
	Channels []HQSalesChannel `json:"channels"`
	Hours    []HQSalesHour    `json:"hours"`
	Items    []HQSalesItem    `json:"items"`
}

// HQSalesBrand is a head office brand the report can be narrowed to.
type HQSalesBrand struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// HQSalesOf reads the report. channel ("" all) narrows the goods and the
// hours; the stores and the channels are always every order, as the
// stores' takings pages. brand (0 none) narrows everything to the orders of
// one head office brand: each store that has an outlet of it, its line that
// outlet's reconciliation (the store's takings page read for that brand,
// docs/MULTI_BRAND_DESIGN.md §12, rule R), its channels, hours and goods
// those orders' (docs/CHAIN_DESIGN.md §24.14).
func (a *App) HQSalesOf(ctx context.Context, s *HQScope, groupID int64, picked []int64, from, to, channel string, brand int64) (*HQSalesView, error) {
	if !s.Can(PermHQFinance) {
		return nil, errHQForbidden
	}
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	if channel != "" && !slices.Contains(HQChannels, channel) {
		return nil, ErrValidation("unknown channel")
	}
	ids, err := a.pickedStores(ctx, s, groupID, picked)
	if err != nil {
		return nil, err
	}
	out := &HQSalesView{From: from, To: to, Channel: channel, Brand: brand, Brands: []HQSalesBrand{}, Stores: []HQSalesStore{},
		Sums: []HQSalesSum{}, Channels: []HQSalesChannel{}, Hours: []HQSalesHour{}, Items: []HQSalesItem{}}
	if err := rowsEach(ctx, a.DB, `SELECT id, name FROM chain_brands WHERE merchant_id = $1 AND status = 'active' ORDER BY sort, id`,
		[]any{s.MerchantID}, func(r pgx.Rows) error {
			var b HQSalesBrand
			if err := r.Scan(&b.ID, &b.Name); err != nil {
				return err
			}
			out.Brands = append(out.Brands, b)
			return nil
		}); err != nil {
		return nil, err
	}
	// a brand's outlets (the brands of the stores that are it), and the
	// stores that have one; nil: every order of the stores
	var only []int64
	if brand != 0 {
		if !slices.ContainsFunc(out.Brands, func(b HQSalesBrand) bool { return b.ID == brand }) {
			return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such brand at the head office")
		}
		only = []int64{}
		has := map[int64]bool{}
		if err := rowsEach(ctx, a.DB, `SELECT branch_id, id FROM brands WHERE chain_brand_id = $1 AND branch_id = ANY($2) ORDER BY id`,
			[]any{brand, ids}, func(r pgx.Rows) error {
				var b, id int64
				if err := r.Scan(&b, &id); err != nil {
					return err
				}
				only, has[b] = append(only, id), true
				return nil
			}); err != nil {
			return nil, err
		}
		ids = slices.DeleteFunc(ids, func(id int64) bool { return !has[id] })
	}
	if len(ids) == 0 {
		return out, nil
	}
	// every store at once, each as its own page has it
	w := reconWin{many: sameDays(ids, from, to)}
	recons, err := a.hqRecons(ctx, w.many, only)
	if err != nil {
		return nil, err
	}
	names, err := a.hqStoreNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	chans, err := salesCells(ctx, a.DB, w, 0, only, "", hqChannelSQL)
	if err != nil {
		return nil, err
	}
	hours, err := salesCells(ctx, a.DB, w, 0, only, channel, `extract(hour FROM o.created_at AT TIME ZONE b.timezone)::int::text`)
	if err != nil {
		return nil, err
	}
	sold, err := goodsSold(ctx, a.DB, w, 0, only, channel)
	if err != nil {
		return nil, err
	}
	items := map[string]*HQSalesItem{}
	var itemKeys []string
	for _, id := range ids {
		cur := names[id].Currency
		st := HQSalesStore{BranchID: id, Name: names[id].Name, Currency: cur, Recon: recons[id].HQFinRecon}
		out.Stores = append(out.Stores, st)
		i := slices.IndexFunc(out.Sums, func(x HQSalesSum) bool { return x.Currency == cur })
		if i < 0 {
			out.Sums = append(out.Sums, HQSalesSum{Currency: cur})
			i = len(out.Sums) - 1
		}
		out.Sums[i].Stores++
		out.Sums[i].Recon.add(st.Recon)

		for _, ch := range HQChannels {
			c, ok := chans[id][ch]
			if !ok {
				continue
			}
			j := slices.IndexFunc(out.Channels, func(x HQSalesChannel) bool { return x.Currency == cur && x.Channel == ch })
			if j < 0 {
				out.Channels = append(out.Channels, HQSalesChannel{Currency: cur, Channel: ch, Stores: []HQSalesCell{}})
				j = len(out.Channels) - 1
			}
			x := &out.Channels[j]
			x.Count += c.Count
			x.Amount += c.Amount
			x.Stores = append(x.Stores, c)
		}
		for h := 0; h < 24; h++ {
			c, ok := hours[id][strconv.Itoa(h)]
			if !ok {
				continue
			}
			j := slices.IndexFunc(out.Hours, func(x HQSalesHour) bool { return x.Currency == cur && x.Hour == h })
			if j < 0 {
				out.Hours = append(out.Hours, HQSalesHour{Currency: cur, Hour: h, Stores: []HQSalesCell{}})
				j = len(out.Hours) - 1
			}
			x := &out.Hours[j]
			x.Count += c.Count
			x.Amount += c.Amount
			x.Stores = append(x.Stores, c)
		}
		for _, l := range sold[id] {
			key := cur + ":"
			switch {
			case l.hq > 0:
				key += "hq:" + strconv.FormatInt(l.hq, 10)
			case l.item > 0:
				key += "item:" + strconv.FormatInt(l.item, 10)
			default:
				key += "line:" + strconv.FormatInt(id, 10) + ":" + l.name
			}
			it := items[key]
			if it == nil {
				it = &HQSalesItem{Currency: cur, HQItemID: l.hq, ItemID: l.item, Code: l.code, Name: l.name, Stores: []HQSalesItemStore{}}
				if l.hq == 0 {
					it.BranchID = id
				}
				items[key] = it
				itemKeys = append(itemKeys, key)
			}
			it.Qty += l.qty
			it.Amount += l.base
			k := slices.IndexFunc(it.Stores, func(x HQSalesItemStore) bool { return x.BranchID == id })
			if k < 0 {
				it.Stores = append(it.Stores, HQSalesItemStore{BranchID: id})
				k = len(it.Stores) - 1
			}
			it.Stores[k].Qty += l.qty
			it.Stores[k].Amount += l.base
		}
	}
	slices.SortStableFunc(out.Hours, func(x, y HQSalesHour) int { return cmp.Compare(x.Hour, y.Hour) })
	for _, k := range itemKeys {
		out.Items = append(out.Items, *items[k])
	}
	// the most portions first; then what they brought in; then by name
	slices.SortStableFunc(out.Items, func(x, y HQSalesItem) int {
		if c := cmp.Compare(y.Qty, x.Qty); c != 0 {
			return c
		}
		if c := cmp.Compare(y.Amount, x.Amount); c != 0 {
			return c
		}
		return cmp.Compare(x.Name, y.Name)
	})
	return out, nil
}

// salesCells splits the stores' orders paid in the period (the takings
// page's orders, reconWin.paid) by a key, with how many and what they came
// to (receivableSQL), by store: every order falls under one key, so a store's
// keys add up to its reconciliation. brands (nil all) narrows them to some
// brands, as the reconciliation; channel ("" all) to one channel.
func salesCells(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64, channel, key string) (map[int64]map[string]HQSalesCell, error) {
	out := map[int64]map[string]HQSalesCell{}
	err := rowsEach(ctx, q, `SELECT b.id, `+key+`, count(*), COALESCE(sum(`+receivableSQL+`), 0)
		FROM `+w.of("orders", "o")+`
		WHERE `+w.paid()+` AND (`+w.next()+`::text = '' OR `+hqChannelSQL+` = `+w.next()+`)
		GROUP BY 1, 2`, w.args(branchID, brands, channel), func(r pgx.Rows) error {
		var k string
		var c HQSalesCell
		if err := r.Scan(&c.BranchID, &k, &c.Count, &c.Amount); err != nil {
			return err
		}
		if out[c.BranchID] == nil {
			out[c.BranchID] = map[string]HQSalesCell{}
		}
		out[c.BranchID][k] = c
		return nil
	})
	return out, err
}

// goodSold is what was sold of a good in the period: the lines of it added
// up, each at what it brought in (不含税, BK5).
type goodSold struct {
	soldGood
	qty  int
	base int64
}

// soldGood says which good a line is of: a head office good, the store's own,
// or (both 0) a line of no good, by its name.
type soldGood struct {
	hq, item   int64
	code, name string
}

// goodsSold is the goods of the stores' orders paid in the period, by store,
// in the order they first sold (the takings page's orders; parcels have no
// goods; a failed delivery closed sold none, only what the store kept of it
// is takings), lines given back and gifts left out, each line at what it
// brought in: its net after the store's discounts, less its tax when prices
// include tax, less its share of the round-off (pricing.StaffBases, the same
// as the margin report and the commissions). A line of a head office good
// carries that good. brands (nil all) narrows the orders to some brands.
// The lines are read order by order and not kept, however many there are.
func goodsSold(ctx context.Context, q Querier, w reconWin, branchID int64, brands []int64, channel string) (map[int64][]goodSold, error) {
	type key struct {
		store int64
		soldGood
	}
	out, at := map[int64][]goodSold{}, map[key]int{}
	// the order being read
	var order, store, round int64
	var incl bool
	var lines []goodSold
	var nets, taxes []int64
	done := func() {
		bases, _ := pricing.StaffBases(nets, taxes, round, incl)
		for i, l := range lines {
			k := key{store, l.soldGood}
			n, ok := at[k]
			if !ok {
				n = len(out[store])
				at[k] = n
				out[store] = append(out[store], goodSold{soldGood: l.soldGood})
			}
			out[store][n].qty += l.qty
			out[store][n].base += bases[i]
		}
		lines, nets, taxes = lines[:0], nets[:0], taxes[:0]
	}
	if err := rowsEach(ctx, q, `SELECT b.id, o.id, o.round_off + o.cash_round, o.tax_inclusive, COALESCE(i.item_id, 0), COALESCE(m.hq_item_id, 0),
			COALESCE(h.code, m.code, ''), COALESCE(h.name, m.name, i.name), i.qty, i.line_total - i.discount_share, i.tax_share
		FROM `+w.of("orders", "o")+` JOIN order_items i ON i.order_id = o.id
			LEFT JOIN menu_items m ON m.id = i.item_id LEFT JOIN hq_items h ON h.id = m.hq_item_id
		WHERE `+w.paid()+` AND `+liveSQL+` AND o.kind <> 'parcel' AND (`+w.next()+`::text = '' OR `+hqChannelSQL+` = `+w.next()+`)
			AND i.prep_status <> 'cancelled' AND NOT i.is_gift
		ORDER BY o.id, i.id`, w.args(branchID, brands, channel), func(r pgx.Rows) error {
		var s, id, off, net, tax int64
		var in bool
		var l goodSold
		if err := r.Scan(&s, &id, &off, &in, &l.item, &l.hq, &l.code, &l.name, &l.qty, &net, &tax); err != nil {
			return err
		}
		if id != order {
			done()
			order, store, round, incl = id, s, off, in
		}
		lines, nets, taxes = append(lines, l), append(nets, net), append(taxes, tax)
		return nil
	}); err != nil {
		return nil, err
	}
	done()
	return out, nil
}
