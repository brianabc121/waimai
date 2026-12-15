package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13, brian 2026-12-14): when
// nobody who works a kitchen station (后厨工作台) is in, its goods cannot be
// made, so the store picks one or more stations, sees their goods, unticks
// the ones to keep and takes the rest off sale; when the people are back it
// puts on sale again the ones this took off. The stations say who holds
// their post and, where the store clocks in, who is in now.

// StationPerson is someone holding a station's post; In while their shift
// is open.
type StationPerson struct {
	Name string `json:"name"`
	In   bool   `json:"in"`
}

// StationSaleBrief is an active station to pick: who works it, how many
// goods it makes and how many of them are on sale.
type StationSaleBrief struct {
	ID     int64           `json:"id"`
	Name   string          `json:"name"`
	NameEn string          `json:"name_en"`
	People []StationPerson `json:"people"`
	Goods  int             `json:"goods"`
	OnSale int             `json:"on_sale"`
}

// StationGood is a good made at a picked station. OffHere: the last change
// of its sale was 下架 from this page, so 上架 offers it ticked; sold out and
// back in stock meanwhile do not count (review 5b80f72 B11-17).
type StationGood struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	Category  string `json:"category"`
	StationID int64  `json:"station_id"`
	Published bool   `json:"published"`
	SoldOut   bool   `json:"sold_out"`
	MustSell  bool   `json:"must_sell"`
	HQOff     bool   `json:"hq_off"`
	OffHere   bool   `json:"off_here"`
}

// StationGoods is the page: the store's active stations; Clocks, whether it
// has clocked anyone in lately (else nobody is ever "in"); and the goods of
// the stations picked.
type StationGoods struct {
	Stations []StationSaleBrief `json:"stations"`
	Clocks   bool               `json:"clocks"`
	Goods    []StationGood      `json:"goods"`
}

// stationSaleMax is the most stations one request may name.
const stationSaleMax = 50

// StationGoods lists the stations and the goods of those picked (none: only
// the stations).
func (a *App) StationGoods(ctx context.Context, branchID int64, picked []int64) (*StationGoods, error) {
	picked = slices.Compact(slices.Sorted(slices.Values(picked)))
	if len(picked) > stationSaleMax {
		return nil, ErrValidation("pick at most 50 stations")
	}
	out := &StationGoods{Stations: []StationSaleBrief{}, Goods: []StationGood{}}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE branch_id=$1 AND NOT voided
		AND started_at > now() - make_interval(days => $2))`, branchID, ckAttendanceDays).Scan(&out.Clocks); err != nil {
		return nil, err
	}
	at := map[int64]int{}
	if err := rowsEach(ctx, a.DB, `SELECT s.id, s.name, s.name_en,
		count(m.id), count(m.id) FILTER (WHERE m.published AND NOT m.hq_off)
		FROM kitchen_stations s LEFT JOIN menu_items m ON m.station_id = s.id AND m.needs_prep AND NOT m.archived AND m.kind <> 'fee'
		WHERE s.branch_id=$1 AND s.active GROUP BY s.id ORDER BY s.sort, s.id`, []any{branchID}, func(r pgx.Rows) error {
		s := StationSaleBrief{People: []StationPerson{}}
		if err := r.Scan(&s.ID, &s.Name, &s.NameEn, &s.Goods, &s.OnSale); err != nil {
			return err
		}
		at[s.ID] = len(out.Stations)
		out.Stations = append(out.Stations, s)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT p.station_id, u.display_name, EXISTS (SELECT 1 FROM staff_shifts f
		WHERE f.user_id = u.id AND f.branch_id = p.branch_id AND f.ended_at IS NULL AND NOT f.voided)
		FROM staff_posts p JOIN users u ON u.id = p.user_id
		WHERE p.branch_id=$1 AND p.kind='station' AND u.active ORDER BY u.display_name, u.id`, []any{branchID}, func(r pgx.Rows) error {
		var sid int64
		var p StationPerson
		if err := r.Scan(&sid, &p.Name, &p.In); err != nil {
			return err
		}
		if i, ok := at[sid]; ok {
			out.Stations[i].People = append(out.Stations[i].People, p)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, a.DB, `SELECT i.id, i.name, i.code, COALESCE(c.name, ''), i.station_id, i.published, i.sold_out,
		i.hq_item_id IS NOT NULL AND i.must_sell, i.hq_off,
		COALESCE((SELECT l.change = 'off' AND l.via = 'station' FROM item_sale_log l WHERE l.item_id = i.id
			AND l.change IN ('new_on', 'new_off', 'on', 'off', 'delete', 'restore') ORDER BY l.id DESC LIMIT 1), false)
		FROM menu_items i JOIN kitchen_stations s ON s.id = i.station_id AND s.active
		LEFT JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id=$1 AND i.station_id = ANY($2) AND i.needs_prep AND NOT i.archived AND i.kind <> 'fee'
		ORDER BY s.sort, s.id, COALESCE(c.sort, 0), c.id, i.sort, i.id`, []any{branchID, picked}, func(r pgx.Rows) error {
		var g StationGood
		if err := r.Scan(&g.ID, &g.Name, &g.Code, &g.Category, &g.StationID, &g.Published, &g.SoldOut, &g.MustSell, &g.HQOff, &g.OffHere); err != nil {
			return err
		}
		out.Goods = append(out.Goods, g)
		return nil
	})
	return out, err
}

// StationSale puts the goods ticked on or off sale from the stations page:
// the goods page's bulk 上架 / 下架 (skipping as it does), marked in
// 上下架记录 as from 按工作台, the stations it was for kept in the log.
func (a *App) StationSale(ctx context.Context, branchID int64, ids, stationIDs []int64, action string, actor Actor) (*BulkResult, error) {
	if action != "publish" && action != "unpublish" {
		return nil, ErrValidation("unknown action")
	}
	if len(stationIDs) == 0 || len(stationIDs) > stationSaleMax {
		return nil, ErrValidation("pick 1 to 50 stations")
	}
	stationIDs, ids = uniqueIDs(stationIDs), uniqueIDs(ids)
	var res *BulkResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the stations are this store's, and every good is one made at them:
		// this page does not change the rest of the store's goods, and what
		// it writes down as "by station" is true (review 5b80f72 B11-18)
		var stations, goods int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM kitchen_stations WHERE branch_id=$1 AND id = ANY($2)),
			(SELECT count(*) FROM menu_items WHERE branch_id=$1 AND id = ANY($3) AND needs_prep AND station_id = ANY($2))`,
			branchID, stationIDs, ids).Scan(&stations, &goods); err != nil {
			return err
		}
		if stations != len(stationIDs) {
			return ErrNotFound
		}
		if goods != len(ids) {
			return Err(http.StatusConflict, "STATION_GOODS_CHANGED", "some of these goods are not made at these stations any more: open the page again")
		}
		if err := saleMark(ctx, tx, staffID(actor), "station"); err != nil {
			return err
		}
		var err error
		if res, err = bulkItemsTx(ctx, tx, branchID, ids, action, actor.ID); err != nil {
			return err
		}
		d := res.detail(ids)
		d["station_ids"] = stationIDs
		return audit(ctx, tx, branchID, 0, actor, "item.bulk_"+action, d)
	})
	return res, err
}
