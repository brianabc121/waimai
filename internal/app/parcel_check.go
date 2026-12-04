package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
)

// checkParcelOrder is the parcel order's part of CheckOrderMoney
// (docs/PRICING_CHECK.md JY rules): each fee line is worked out again from
// what it kept (the boxes, the line's prices, the days, the declared value)
// and must come to what it holds. Nothing for other orders.
func checkParcelOrder(ctx context.Context, q Querier, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var kind, typ, status, shipKind string
	var pack, svc, ship int64
	var svcBP int
	if err := q.QueryRow(ctx, `SELECT o.kind, o.service_type, o.packaging_fee, o.service_charge, o.service_charge_bp, o.delivery_fee,
		CASE WHEN o.acceptance_status IN ('cancelled', 'rejected') THEN 'cancelled'
			ELSE COALESCE((SELECT s.status FROM parcel_shipments s WHERE s.order_id = o.id), '') END,
		COALESCE((SELECT s.kind FROM parcel_shipments s WHERE s.order_id = o.id), '')
		FROM orders o WHERE o.id=$1`, orderID).Scan(&kind, &typ, &pack, &svc, &svcBP, &ship, &status, &shipKind); err != nil {
		return nil, err
	}
	if kind != KindParcel {
		return nil, nil
	}
	// JY11 a parcel order has no packaging fee or service charge; at a
	// pickup point no home fee
	if pack != 0 || svc != 0 || svcBP != 0 || (typ == "pickup" && ship != 0) || (typ != "pickup" && typ != "delivery") {
		fail("JY11 parcel order packaging %d service %d (%d bp) delivery %d on %s", pack, svc, svcBP, ship, typ)
	}
	if status == "" {
		fail("JY11 parcel order without its shipment")
		return bad, nil
	}
	rows, err := q.Query(ctx, `SELECT id, line_kind, fee_kind, unit_price, qty, line_total, COALESCE(fee_calc, 'null')
		FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled' ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	type line struct {
		id                int64
		lineKind, feeKind string
		unit, total       int64
		qty               int
		calc              []byte
	}
	var lines []line
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.id, &l.lineKind, &l.feeKind, &l.unit, &l.qty, &l.total, &l.calc); err != nil {
			rows.Close()
			return nil, err
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var boxes []pricing.Box
	if boxes, err = shipmentBoxes(ctx, q, orderID); err != nil {
		return nil, err
	}
	var nParcels int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM parcels WHERE shipment_id=$1`, orderID).Scan(&nParcels); err != nil {
		return nil, err
	}
	var freight *pricing.FreightResult
	var plan pricing.LinePlan
	seen := map[string]int{}
	for _, l := range lines {
		if l.lineKind != "fee" || l.feeKind == "" {
			fail("JY11 line %d is not a parcel fee (%s/%s)", l.id, l.lineKind, l.feeKind)
			continue
		}
		seen[l.feeKind]++
		if l.unit*int64(l.qty) != l.total || l.qty < 1 {
			fail("JY6 line %d: %d × %d is not %d", l.id, l.unit, l.qty, l.total)
		}
		switch l.feeKind {
		case "freight":
			var c struct {
				Plan    pricing.LinePlan `json:"plan"`
				Boxes   []pricing.Box    `json:"boxes"`
				LevelBP int              `json:"level_bp"`
				List    *int64           `json:"list_freight"`
			}
			if err := json.Unmarshal(l.calc, &c); err != nil {
				fail("JY1 line %d keeps no boxes", l.id)
				continue
			}
			r, err := pricing.Freight(c.Plan, c.Boxes)
			if err != nil {
				fail("JY1 line %d does not price again: %v", l.id, err)
				continue
			}
			freight, plan = &r, c.Plan
			want := r.Freight
			if c.LevelBP != 0 {
				// JY13: the member's level's price, of the freight the boxes come to
				if c.LevelBP < 5000 || c.LevelBP > 9999 {
					fail("JY13 freight line %d at a level's rate of %d", l.id, c.LevelBP)
				}
				if c.List == nil || *c.List != r.Freight {
					fail("JY13 freight line %d keeps a list freight other than the boxes' %d", l.id, r.Freight)
				}
				if want, err = pricing.LevelFreight(r.Freight, c.LevelBP); err != nil {
					fail("JY13 freight line %d does not price at its level: %v", l.id, err)
				}
			}
			if want != l.total || l.qty != 1 {
				fail("JY1–JY5, JY13 freight line %d holds %d, the boxes come to %d", l.id, l.total, want)
			}
			if len(c.Boxes) != len(boxes) {
				fail("JY1 freight line %d priced %d boxes, the shipment has %d", l.id, len(c.Boxes), len(boxes))
			} else {
				for i := range boxes {
					if boxes[i] != c.Boxes[i] {
						fail("JY1 box %d is %+v, priced as %+v", i+1, boxes[i], c.Boxes[i])
					}
				}
			}
		case "extra":
			var c struct {
				Per   string `json:"per"`
				Price int64  `json:"price"`
				Qty   int    `json:"qty"`
			}
			_ = json.Unmarshal(l.calc, &c)
			want := map[string]int{"order": 1, "box": len(boxes), "parcel": nParcels}[c.Per]
			if c.Price != l.unit || c.Qty != l.qty || want != l.qty {
				fail("JY6 extra line %d: %d × %d, per %s should be %d", l.id, l.unit, l.qty, c.Per, want)
			}
		case "fixed":
			var c struct {
				Fixed int64 `json:"fixed_fee"`
			}
			_ = json.Unmarshal(l.calc, &c)
			if c.Fixed != l.total || l.qty != 1 {
				fail("JY6 fixed fee line %d holds %d, the line's fee is %d", l.id, l.total, c.Fixed)
			}
		case "storage":
			var c struct {
				Free    int    `json:"free_days"`
				PerDay  int64  `json:"per_day"`
				To      string `json:"to"`
				Parcels []struct {
					ID     int64     `json:"id"`
					Stored time.Time `json:"stored"`
					Days   int       `json:"days"`
				} `json:"parcels"`
			}
			if err := json.Unmarshal(l.calc, &c); err != nil {
				fail("JY7 storage line %d keeps no days", l.id)
				continue
			}
			to, err := time.Parse("2006-01-02", c.To)
			if err != nil {
				fail("JY7 storage line %d has no day it counts to", l.id)
				continue
			}
			days := []int{}
			for _, p := range c.Parcels {
				var stored time.Time
				var tz string
				if err := q.QueryRow(ctx, `SELECT p.stored_at, COALESCE(w.timezone, 'Asia/Shanghai') FROM parcels p
					LEFT JOIN parcel_warehouses w ON w.id = p.warehouse_id WHERE p.id=$1 AND p.shipment_id=$2`, p.ID, orderID).Scan(&stored, &tz); err != nil {
					fail("JY7 storage line %d counts parcel %d, not in the shipment", l.id, p.ID)
					continue
				}
				d := int(to.Sub(warehouseDay(tz, stored)).Hours() / 24)
				if d != p.Days {
					fail("JY7 parcel %d stayed %d days, counted %d", p.ID, d, p.Days)
				}
				days = append(days, d)
			}
			if len(c.Parcels) != nParcels {
				fail("JY7 storage line %d counts %d parcels, the shipment has %d", l.id, len(c.Parcels), nParcels)
			}
			if n := pricing.StorageDays(days, c.Free); n != l.qty || c.PerDay != l.unit {
				fail("JY7 storage line %d: %d days × %d, worked out %d days × %d", l.id, l.qty, l.unit, n, c.PerDay)
			}
		case "return":
			// JY6 sending parcels back: the store's fee for each parcel
			var c struct {
				Fee     int64 `json:"fee"`
				Parcels int   `json:"parcels"`
			}
			_ = json.Unmarshal(l.calc, &c)
			if shipKind != shipReturn || c.Fee != l.unit || c.Parcels != l.qty || l.qty != nParcels {
				fail("JY6 return line %d: %d × %d on a %s shipment of %d parcels", l.id, l.unit, l.qty, shipKind, nParcels)
			}
		case "insurance":
			var c struct {
				DeclaredCny int64 `json:"declared_cny"`
				Rate        int64 `json:"cny_rate"`
				BP          int   `json:"bp"`
				Min         int64 `json:"min"`
			}
			_ = json.Unmarshal(l.calc, &c)
			declared, err1 := pricing.Convert(c.DeclaredCny, c.Rate)
			fee, err2 := pricing.Insurance(declared, c.BP, c.Min)
			var shipDeclared int64
			if err := q.QueryRow(ctx, `SELECT declared_cny FROM parcel_shipments WHERE order_id=$1`, orderID).Scan(&shipDeclared); err != nil {
				return nil, err
			}
			if err1 != nil || err2 != nil || fee != l.total || l.qty != 1 || shipDeclared != c.DeclaredCny {
				fail("JY8 insurance line %d holds %d, ¥%d × rate %d × %d bp (least %d) is %d", l.id, l.total, c.DeclaredCny,
					c.Rate, c.BP, c.Min, fee)
			}
		}
	}
	for k, n := range seen {
		if n > 1 && k != "extra" {
			fail("JY6 %d %s lines", n, k)
		}
	}
	// JY6 the surcharge: once a box over the line's weight or length
	if freight != nil {
		var over int64
		for _, l := range lines {
			if l.feeKind == "over" {
				over = l.total
				if l.qty != freight.OverBoxes || l.unit != plan.OverFee {
					fail("JY6 surcharge line %d: %d × %d, the boxes: %d over at %d", l.id, l.qty, l.unit, freight.OverBoxes, plan.OverFee)
				}
			}
		}
		if over == 0 && freight.Surcharge != 0 {
			fail("JY6 %d boxes over the line's limits pay no surcharge", freight.OverBoxes)
		}
	}
	// a parcel sent back has no line, no boxes and no promotion: its fee
	// and its storage only (JY6, JY7)
	if shipKind == shipReturn {
		var promo, coupons int64
		if err := q.QueryRow(ctx, `SELECT COALESCE(promotion_id, 0), (SELECT count(*) FROM order_discounts d WHERE d.order_id = o.id)
			FROM orders o WHERE o.id=$1`, orderID).Scan(&promo, &coupons); err != nil {
			return nil, err
		}
		for k := range seen {
			if k != "return" && k != "storage" {
				fail("JY6 a parcel sent back has a %s line", k)
			}
		}
		if len(boxes) > 0 || promo != 0 || coupons > 0 || ship != 0 {
			fail("JY6 a parcel sent back has %d boxes, promotion %d, %d discounts, home fee %d", len(boxes), promo, coupons, ship)
		}
		return append(bad, checkClaimSuggestions(ctx, q, orderID)...), nil
	}
	// a quote has its freight; before packing there are no lines
	switch status {
	case "requested":
		if len(lines) > 0 {
			fail("JY9 a shipment not packed yet has %d lines", len(lines))
		}
	case "cancelled":
	default:
		if freight == nil {
			fail("JY9 a quoted shipment without its freight line")
		}
	}
	return append(bad, checkClaimSuggestions(ctx, q, orderID)...), nil
}
