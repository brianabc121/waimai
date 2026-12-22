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
	// Off: the head office took it off sale at this store (在门店下架,
	// docs/BULK_OFFSALE_DESIGN.md §6.3) at OffAt; the store cannot put it
	// on sale itself.
	Off   bool       `json:"off,omitempty"`
	OffAt *time.Time `json:"off_at,omitempty"`
	// Low and High are the store's own price's range when the rule is range.
	Low  int64 `json:"low"`
	High int64 `json:"high"`
	// Options: the choices of the head office's priced templates on it, each
	// with the head office's price and the store's own (§7.6, LS9).
	Options []ItemHQOption `json:"options,omitempty"`
}

// ItemHQOption is a choice of a head office template on a store's head
// office good: the head office's price of it on this good and the store's
// own, within Low–High when the good's rule is range.
type ItemHQOption struct {
	ChoiceID int64  `json:"template_item_id"`
	Template string `json:"template"`
	Name     string `json:"name"`
	HQPrice  int64  `json:"hq_price"`
	Local    *int64 `json:"local_price"`
	Low      int64  `json:"low"`
	High     int64  `json:"high"`
}

// itemHQOptions reads the choices a store's head office goods offer from
// the head office's priced templates (item 0: every good of the store).
func itemHQOptions(ctx context.Context, q Querier, branchID, itemID int64) (map[int64][]ItemHQOption, error) {
	out := map[int64][]ItemHQOption{}
	err := rowsEach(ctx, q, `SELECT i.id, i.price_rule, i.range_bp::bigint, x.id, t.title, x.name, COALESCE(v.hq_price, x.price), v.local_price
		FROM menu_items i JOIN menu_item_option_templates l ON l.item_id = i.id
		JOIN option_templates t ON t.id = l.template_id AND t.priced AND t.hq_template_id IS NOT NULL
		JOIN option_template_items x ON x.template_id = t.id AND x.active
		LEFT JOIN menu_item_option_overrides v ON v.item_id = i.id AND v.template_item_id = x.id
		WHERE i.branch_id=$1 AND i.hq_item_id IS NOT NULL AND NOT i.archived AND ($2 = 0 OR i.id = $2) AND NOT COALESCE(v.hidden, false)
		ORDER BY i.id, l.sort, x.sort, x.id`, []any{branchID, itemID}, func(r pgx.Rows) error {
		var id, rangeBP int64
		var rule string
		var o ItemHQOption
		if err := r.Scan(&id, &rule, &rangeBP, &o.ChoiceID, &o.Template, &o.Name, &o.HQPrice, &o.Local); err != nil {
			return err
		}
		if rule == "range" {
			o.Low, o.High = pricing.PriceRange(o.HQPrice, rangeBP)
		}
		out[id] = append(out[id], o)
		return nil
	})
	return out, err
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
	// Off: the goods the head office took off sale here, the latest first
	// (the line “总部在 … 让本店下架了 N 件”).
	Off []HQOffItem `json:"off"`
}

// HQOffItem is a good the head office took off sale at the store.
type HQOffItem struct {
	ID   int64     `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// storeHQMenu marks the store's goods that come from the head office; nil
// when the merchant has no head office goods at this store and lets the store
// add its own.
func storeHQMenu(ctx context.Context, q Querier, branchID int64, cats []Category) (*StoreHQMenu, error) {
	hq := map[int64]*ItemHQ{}
	off := []HQOffItem{}
	if err := rowsEach(ctx, q, `SELECT id, hq_item_id, plan_price, local_price, price_rule, range_bp, must_sell, hq_off, hq_off_at, code, name
		FROM menu_items WHERE branch_id=$1 AND hq_item_id IS NOT NULL AND NOT archived
		ORDER BY hq_off_at DESC NULLS LAST, id`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		var h ItemHQ
		var code, name string
		if err := r.Scan(&id, &h.ItemID, &h.PlanPrice, &h.LocalPrice, &h.Rule, &h.RangeBP, &h.MustSell, &h.Off, &h.OffAt, &code, &name); err != nil {
			return err
		}
		if h.Off && h.OffAt != nil {
			off = append(off, HQOffItem{ID: id, Code: code, Name: name, At: *h.OffAt})
		}
		if h.Rule == "range" {
			h.Low, h.High = pricing.PriceRange(h.PlanPrice, h.RangeBP)
		}
		hq[id] = &h
		return nil
	}); err != nil {
		return nil, err
	}
	if len(hq) > 0 {
		opts, err := itemHQOptions(ctx, q, branchID, 0)
		if err != nil {
			return nil, err
		}
		for id, h := range hq {
			h.Options = opts[id]
		}
	}
	out := &StoreHQMenu{Off: off}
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
// back to the plan price (恢复方案价). Options, when given, are its own
// prices of choices of the head office's templates on it (nil: back to the
// head office's); choices left out keep theirs.
type LocalPriceInput struct {
	Price   *int64              `json:"price"`
	Options *[]LocalOptionPrice `json:"options"`
}

// LocalOptionPrice is a store's own price of a choice on a head office good.
type LocalOptionPrice struct {
	ChoiceID int64  `json:"template_item_id"`
	Price    *int64 `json:"price"`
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
		if in.Options != nil {
			if err := setLocalOptionPrices(ctx, tx, branchID, itemID, *rule, *rangeBP, *in.Options, actor); err != nil {
				return err
			}
		}
		*out = ItemHQ{ItemID: *hqID, PlanPrice: *plan, LocalPrice: local, Rule: *rule, RangeBP: *rangeBP}
		if *rule == "range" {
			out.Low, out.High = pricing.PriceRange(*plan, *rangeBP)
		}
		opts, err := itemHQOptions(ctx, tx, branchID, itemID)
		if err != nil {
			return err
		}
		out.Options = opts[itemID]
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

// setLocalOptionPrices sets a store's own prices of choices of the head
// office's templates on one of its head office goods, as the good's price
// rule lets it (LS9): not at all when locked, within ±range of the head
// office's price of the choice, or any price.
func setLocalOptionPrices(ctx context.Context, tx pgx.Tx, branchID, itemID int64, rule string, rangeBP int64, list []LocalOptionPrice,
	actor Actor) error {
	seen := map[int64]bool{}
	for _, o := range list {
		if seen[o.ChoiceID] {
			return ErrValidation("a choice is changed twice")
		}
		seen[o.ChoiceID] = true
		var name string
		var hq int64
		var row, hidden bool
		err := tx.QueryRow(ctx, `SELECT x.name, COALESCE(v.hq_price, x.price), v.item_id IS NOT NULL, COALESCE(v.hidden, false)
			FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id AND t.priced AND t.hq_template_id IS NOT NULL
			JOIN option_template_items x ON x.template_id = t.id AND x.active
			LEFT JOIN menu_item_option_overrides v ON v.item_id = l.item_id AND v.template_item_id = x.id
			WHERE l.item_id=$1 AND x.id=$2`, itemID, o.ChoiceID).Scan(&name, &hq, &row, &hidden)
		if isNoRows(err) || err == nil && hidden {
			return ErrValidation("the choice is not one of this good's head office choices")
		} else if err != nil {
			return err
		}
		local := o.Price
		if local != nil && *local == hq {
			local = nil // the head office's price is no price of the store's own
		}
		if local != nil {
			if rule == "locked" {
				return Err(http.StatusConflict, "HQ_PRICE_LOCKED", "the head office does not let the stores change this price")
			}
			if !pricing.LocalPriceOK(rule, hq, rangeBP, *local) {
				low, high := pricing.PriceRange(hq, rangeBP)
				return ErrD(http.StatusConflict, "HQ_PRICE_RANGE", "the price is outside what the head office allows",
					map[string]any{"low": low, "high": high, "name": name})
			}
		}
		switch {
		case row && local == nil && !hidden:
			// back to the head office's price: a line that only held the
			// store's own price goes, or the head office would show the good
			// as waiting to be handed down; one with the good's own head office
			// price stays (review 5b80f72 B09-7). The line itself says which
			// it is: the head office's price in it is the template's. The
			// head office's draft does not: a price of the good's own taken
			// out of the draft and not handed down yet is still the store's
			// (LS9; review 21f1e0c B09+B10+B11+B12a-3)
			if _, err := tx.Exec(ctx, `UPDATE menu_item_option_overrides SET local_price=NULL, price=hq_price
				WHERE item_id=$1 AND template_item_id=$2`, itemID, o.ChoiceID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM menu_item_option_overrides v USING option_template_items x
				WHERE v.item_id=$1 AND v.template_item_id=$2 AND x.id = v.template_item_id
				  AND COALESCE(v.hq_price, x.price) = x.price`, itemID, o.ChoiceID); err != nil {
				return err
			}
		case row:
			if _, err := tx.Exec(ctx, `UPDATE menu_item_option_overrides SET local_price=$3, price=COALESCE($3, hq_price)
				WHERE item_id=$1 AND template_item_id=$2`, itemID, o.ChoiceID, local); err != nil {
				return err
			}
		case local != nil:
			if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_overrides (item_id, template_item_id, price, hidden, hq_price, local_price)
				VALUES ($1,$2,$3,false,$4,$3)`, itemID, o.ChoiceID, *local, hq); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "item.local_option_price", map[string]any{"item_id": itemID, "choice": name,
			"to": local, "hq_price": hq}); err != nil {
			return err
		}
	}
	return syncItemTemplates(ctx, tx, itemID)
}

// CheckHQPrices checks rules LS1, LS9 and LS13 of docs/PRICING_CHECK.md §2.2h over
// every store's copies of head office goods: each sells at its own price or
// the plan price, its own price is one the head office allows, and the plan
// price is what the last hand-down worked out from the head office's price
// and the store's plan (pricing.PlanPrice); every choice of a head office
// template on them likewise (checkHQOptions), and every outlet's brand menu
// row the head office handed down (checkBrandMenus). It only reads and
// returns one line per broken copy, choice or row.
func (a *App) CheckHQPrices(ctx context.Context) ([]string, error) {
	bad := []string{}
	err := rowsEach(ctx, a.DB, `SELECT i.id, i.branch_id, i.name, i.price, i.plan_price, i.local_price, i.price_rule, i.range_bp::bigint,
			(SELECT l.after FROM hq_publish_lines l WHERE l.menu_item_id = i.id AND l.action IN ('add', 'link', 'update') ORDER BY l.id DESC LIMIT 1)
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
	if err != nil {
		return bad, err
	}
	more, err := a.checkHQOptions(ctx)
	bad = append(bad, more...)
	if err != nil {
		return bad, err
	}
	more, err = a.checkBrandMenus(ctx)
	bad = append(bad, more...)
	if err != nil {
		return bad, err
	}
	// the settings the head office locks (LS14, hq_settings.go)
	err = checkHQSettings(ctx, a.DB, &bad)
	return bad, err
}
