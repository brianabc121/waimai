package app

// A store's side of the head office's goods (docs/CHAIN_DESIGN.md §7.3, §7.8,
// 效果图 07): the store sees which goods come from the head office, sets its
// own price where the head office allows it, takes a good off sale unless it
// must sell it, and marks it sold out. Everything else of such a good changes
// only at the head office.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// ItemHQ is what a store's good keeps of the head office's.
type ItemHQ struct {
	ItemID     int64  `json:"item_id"`
	PlanPrice  int64  `json:"plan_price"`
	LocalPrice *int64 `json:"local_price"`
	Rule       string `json:"price_rule"`
	RangeBP    int64  `json:"range_bp"`
	MustSell   bool   `json:"must_sell"`
	// Low and High are the store's own price's range when the rule is range.
	Low  int64 `json:"low"`
	High int64 `json:"high"`
}

// StoreHQMenu is the line on top of a store's menu page.
type StoreHQMenu struct {
	Items       int        `json:"items"`
	Local       int        `json:"local"`
	LocalItems  bool       `json:"local_items"`
	PublishedAt *time.Time `json:"published_at"`
	// Upcoming: what the head office's hand-downs set for a time will
	// change here (§7.8).
	Upcoming []HQUpcoming `json:"upcoming"`
}

// storeHQMenu marks the store's goods that come from the head office; nil
// when the merchant has no head office goods at this store and lets the store
// add its own.
func storeHQMenu(ctx context.Context, q Querier, branchID int64, cats []Category) (*StoreHQMenu, error) {
	hq := map[int64]*ItemHQ{}
	if err := rowsEach(ctx, q, `SELECT id, hq_item_id, plan_price, local_price, price_rule, range_bp, must_sell
		FROM menu_items WHERE branch_id=$1 AND hq_item_id IS NOT NULL AND NOT archived`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		var h ItemHQ
		if err := r.Scan(&id, &h.ItemID, &h.PlanPrice, &h.LocalPrice, &h.Rule, &h.RangeBP, &h.MustSell); err != nil {
			return err
		}
		if h.Rule == "range" {
			h.Low, h.High = pricing.PriceRange(h.PlanPrice, h.RangeBP)
		}
		hq[id] = &h
		return nil
	}); err != nil {
		return nil, err
	}
	out := &StoreHQMenu{}
	if err := q.QueryRow(ctx, `SELECT m.local_items, m.items_published_at FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.id=$1`, branchID).Scan(&out.LocalItems, &out.PublishedAt); err != nil {
		return nil, err
	}
	var err error
	if out.Upcoming, err = storeUpcoming(ctx, q, branchID); err != nil {
		return nil, err
	}
	if len(hq) == 0 && out.LocalItems && len(out.Upcoming) == 0 {
		return nil, nil
	}
	for ci := range cats {
		for ii := range cats[ci].Items {
			it := &cats[ci].Items[ii]
			if h, ok := hq[it.ID]; ok {
				it.HQ = h
				out.Items++
			} else {
				out.Local++
			}
		}
	}
	return out, nil
}

// storeItemFree says whether the store may edit good id as its own (id 0: a
// new good): not when it comes from the head office, and no new one when
// the head office lets the stores sell only its goods (Q6).
func storeItemFree(ctx context.Context, q Querier, branchID, id int64) error {
	if id == 0 {
		var local bool
		if err := q.QueryRow(ctx, `SELECT m.local_items FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`,
			branchID).Scan(&local); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if !local {
			return errHQLocalOff
		}
		return nil
	}
	var hq bool
	var name string
	err := q.QueryRow(ctx, `SELECT hq_item_id IS NOT NULL, name FROM menu_items WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&hq, &name)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if hq {
		return errHQItem(name)
	}
	return nil
}

// LocalPriceInput is a store's own price for a head office good; nil goes
// back to the plan price (恢复方案价).
type LocalPriceInput struct {
	Price *int64 `json:"price"`
}

// SetLocalPrice sets a store's own price for a head office good within what
// the head office allows (LS1): not at all when locked, within ±range of the
// plan price, or any price. The head office's next hand-down keeps it (Q9).
func (a *App) SetLocalPrice(ctx context.Context, branchID, itemID int64, in LocalPriceInput, actor Actor) (*ItemHQ, error) {
	out := &ItemHQ{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var name string
		var hqID *int64
		var plan, price, rangeBP *int64
		var rule *string
		err := tx.QueryRow(ctx, `SELECT name, hq_item_id, plan_price, price, price_rule, range_bp::bigint FROM menu_items
			WHERE id=$1 AND branch_id=$2 AND NOT archived FOR UPDATE`, itemID, branchID).Scan(&name, &hqID, &plan, &price, &rule, &rangeBP)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if hqID == nil {
			return ErrValidation("only a head office good has a store price")
		}
		local := in.Price
		if local != nil && *local == *plan {
			local = nil // the plan price is no price of the store's own
		}
		if local != nil {
			if *rule == "locked" {
				return Err(http.StatusConflict, "HQ_PRICE_LOCKED", "the head office does not let the stores change this price")
			}
			if !pricing.LocalPriceOK(*rule, *plan, *rangeBP, *local) {
				low, high := pricing.PriceRange(*plan, *rangeBP)
				return ErrD(http.StatusConflict, "HQ_PRICE_RANGE", "the price is outside what the head office allows",
					map[string]any{"low": low, "high": high})
			}
		}
		next := *plan
		if local != nil {
			next = *local
		}
		if _, err := tx.Exec(ctx, `UPDATE menu_items SET local_price=$3, price=$4, updated_at=now() WHERE id=$1 AND branch_id=$2`,
			itemID, branchID, local, next); err != nil {
			return err
		}
		*out = ItemHQ{ItemID: *hqID, PlanPrice: *plan, LocalPrice: local, Rule: *rule, RangeBP: *rangeBP}
		if *rule == "range" {
			out.Low, out.High = pricing.PriceRange(*plan, *rangeBP)
		}
		if err := audit(ctx, tx, branchID, 0, actor, "item.local_price", map[string]any{"item_id": itemID, "name": name,
			"from": *price, "to": next, "plan_price": *plan}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CheckHQPrices checks rule LS1 of docs/PRICING_CHECK.md §2.2h over every
// store's copies of head office goods: each sells at its own price or the
// plan price, its own price is one the head office allows, and the plan price
// is what the last hand-down worked out from the head office's price and the
// store's plan (pricing.PlanPrice). It only reads and returns one line per
// broken copy.
func (a *App) CheckHQPrices(ctx context.Context) ([]string, error) {
	bad := []string{}
	err := rowsEach(ctx, a.DB, `SELECT i.id, i.branch_id, i.name, i.price, i.plan_price, i.local_price, i.price_rule, i.range_bp::bigint,
			(SELECT l.after FROM hq_publish_lines l WHERE l.menu_item_id = i.id AND l.action <> 'off' ORDER BY l.id DESC LIMIT 1)
		FROM menu_items i WHERE i.hq_item_id IS NOT NULL ORDER BY i.id`, nil, func(r pgx.Rows) error {
		var id, branch, price, plan, rangeBP int64
		var name, rule string
		var local *int64
		var raw []byte
		if err := r.Scan(&id, &branch, &name, &price, &plan, &local, &rule, &rangeBP, &raw); err != nil {
			return err
		}
		say := func(f string, args ...any) {
			bad = append(bad, fmt.Sprintf("LS1 store %d item %d (%s): ", branch, id, name)+fmt.Sprintf(f, args...))
		}
		want := plan
		if local != nil {
			want = *local
			if !pricing.LocalPriceOK(rule, plan, rangeBP, *local) {
				say("the store's own price %d is not allowed (%s, plan %d, range %d bp)", *local, rule, plan, rangeBP)
			}
		}
		if price != want {
			say("sells at %d, its own or plan price is %d", price, want)
		}
		if raw == nil {
			say("no hand-down wrote it")
			return nil
		}
		var af hqAfter
		if err := json.Unmarshal(raw, &af); err != nil {
			return err
		}
		if p := pricing.PlanPrice(af.HQPrice, af.PctBP, af.RoundTo, af.Fixed); p != af.PlanPrice || p != plan {
			say("plan price %d, the hand-down worked out %d from %d %+d bp up to %d", plan, p, af.HQPrice, af.PctBP, af.RoundTo)
		}
		return nil
	})
	return bad, err
}
