package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// Timed places (docs/SERVICE_DESIGN.md §5.10, rule G6): billiard tables,
// karaoke rooms, courts. A kind of room with a timed plan is a kind of
// table; its service (book_shape timed, free, no person) books a stretch of
// a table. Opening a table starts a running stretch on it (a walk-in opens
// a service order for it); a pause, a move to another table or the bill
// ends the stretch, and an ended stretch is cut into blocks by G6 and
// written as ordinary lines ("台费（平时 30 分钟）× 2"). A booked table has a
// planned stretch with the estimate's lines until it is opened. Drinks and
// snacks go on the same order as goods.

// TimedPlan is how a kind of table is charged (G6).
type TimedPlan struct {
	// BlockMin is a block's minutes (30); Price a block's price, PeakPrice
	// one that starts in Peaks.
	BlockMin  int        `json:"block_min"`
	Price     int64      `json:"price"`
	PeakPrice int64      `json:"peak_price"`
	Peaks     []PeakSpan `json:"peaks"`
	// GraceMin: a last, short block of at most this many minutes is free
	// (5); MinBlocks: at least this many blocks once used (1).
	GraceMin  int `json:"grace_min"`
	MinBlocks int `json:"min_blocks"`
	// Label names the lines ("台费", "包厢费"); "" is 台费 / Table fee.
	Label   string `json:"label"`
	LabelEn string `json:"label_en"`
}

// PeakSpan is a stretch of peak hours on some days of the week (0 Sunday to
// 6 Saturday), "HH:MM" local time. A span whose end is not after its start
// runs into the next morning: Thursday's 18:00–02:00 holds Friday 01:30.
type PeakSpan struct {
	Days []int  `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

// A stretch's states.
const (
	TimedPlanned   = "planned"
	TimedRunning   = "running"
	TimedEnded     = "ended"
	TimedCancelled = "cancelled"
)

// book shapes of a service (how it is booked).
const (
	ShapeSlot  = "slot"
	ShapeTimed = "timed"
	ShapeClass = "class"
)

// clockOf reads "HH:MM" (00:00 to 24:00) as minutes of the day.
func clockOf(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 24 || mm < 0 || mm > 59 || (hh == 24 && mm != 0) {
		return 0, false
	}
	return hh*60 + mm, true
}

// clean checks a plan and fills in its defaults.
func (p *TimedPlan) clean() error {
	p.Label, p.LabelEn = strings.TrimSpace(p.Label), strings.TrimSpace(p.LabelEn)
	if p.BlockMin == 0 {
		p.BlockMin = 30
	}
	if p.MinBlocks == 0 {
		p.MinBlocks = 1
	}
	if p.Peaks == nil {
		p.Peaks = []PeakSpan{}
	}
	switch {
	case p.BlockMin < 5 || p.BlockMin > 240:
		return ErrValidation("a block is 5 to 240 minutes")
	case p.Price <= 0 || p.Price > 100000000 || p.PeakPrice < 0 || p.PeakPrice > 100000000:
		return ErrValidation("a block's price is out of range")
	case len(p.Peaks) > 0 && p.PeakPrice <= 0:
		return ErrValidation("peak hours need a peak price")
	case p.GraceMin < 0 || p.GraceMin >= p.BlockMin:
		return ErrValidation("the grace is shorter than a block")
	case p.MinBlocks < 1 || p.MinBlocks > 24:
		return ErrValidation("at least 1 to 24 blocks")
	case len(p.Peaks) > 14:
		return ErrValidation("at most 14 stretches of peak hours")
	case len([]rune(p.Label)) > 10 || len(p.LabelEn) > 30:
		return ErrValidation("the name of the fee is too long")
	}
	for i := range p.Peaks {
		s := &p.Peaks[i]
		from, ok1 := clockOf(s.From)
		to, ok2 := clockOf(s.To)
		if !ok1 || !ok2 || from >= 24*60 || to == 0 || from == to || len(s.Days) == 0 || len(s.Days) > 7 {
			return ErrValidation("peak hours are days and a time from–to")
		}
		seen := map[int]bool{}
		for _, d := range s.Days {
			if d < 0 || d > 6 || seen[d] {
				return ErrValidation("days are 0 (Sunday) to 6, once each")
			}
			seen[d] = true
		}
		slices.Sort(s.Days)
	}
	if len(p.Peaks) == 0 {
		p.PeakPrice = 0
	}
	return nil
}

// peakAt says whether a block starting at t is at the peak price.
func (p TimedPlan) peakAt(t time.Time, loc *time.Location) bool {
	lt := t.In(loc)
	m := lt.Hour()*60 + lt.Minute()
	day, prev := int(lt.Weekday()), (int(lt.Weekday())+6)%7
	for _, s := range p.Peaks {
		from, _ := clockOf(s.From)
		to, _ := clockOf(s.To)
		if from < to {
			if slices.Contains(s.Days, day) && m >= from && m < to {
				return true
			}
		} else if (slices.Contains(s.Days, day) && m >= from) || (slices.Contains(s.Days, prev) && m < to) {
			return true
		}
	}
	return false
}

// blocks is the plan as the pricing package cuts it.
func (p TimedPlan) blocks(loc *time.Location) pricing.BlockPlan {
	return pricing.BlockPlan{BlockMin: p.BlockMin, Price: p.Price, PeakPrice: p.PeakPrice, GraceMin: p.GraceMin,
		MinBlocks: p.MinBlocks, Peak: func(t time.Time) bool { return p.peakAt(t, loc) }}
}

// lineName is a line of blocks' name: "台费（平时 30 分钟）".
func (p TimedPlan) lineName(peak bool) (string, string) {
	label, en := p.Label, p.LabelEn
	if label == "" {
		label = "台费"
	}
	if en == "" {
		en = "Table fee"
	}
	switch {
	case len(p.Peaks) == 0:
		return fmt.Sprintf("%s（%d 分钟）", label, p.BlockMin), fmt.Sprintf("%s (%d min)", en, p.BlockMin)
	case peak:
		return fmt.Sprintf("%s（高峰 %d 分钟）", label, p.BlockMin), fmt.Sprintf("%s (peak, %d min)", en, p.BlockMin)
	}
	return fmt.Sprintf("%s（平时 %d 分钟）", label, p.BlockMin), fmt.Sprintf("%s (standard, %d min)", en, p.BlockMin)
}

// timedQuote is what a stretch from from to to comes to (G6): the minutes
// used, the blocks, and a line for each price.
func timedQuote(p TimedPlan, from, to time.Time, loc *time.Location) (int, []pricing.Block, []QuoteLine) {
	minutes, blocks := pricing.SplitBlocks(from, to, p.blocks(loc))
	lines := []QuoteLine{}
	for _, g := range pricing.GroupBlocks(blocks) {
		name, en := p.lineName(g.Peak)
		lines = append(lines, QuoteLine{Name: name, NameEn: en, UnitPrice: g.Price, Qty: g.Count,
			LineTotal: g.Price * int64(g.Count), Options: []LineOption{}, NoteTags: []LineNoteTag{}, Basket: 1})
	}
	return minutes, blocks, lines
}

// lowerPlan is what a booked table is charged at once opened (K5): the plan
// it was booked at, unless today's costs no more in every way (the same
// blocks and peak hours, no dearer prices, no shorter grace, no more
// blocks at least).
func lowerPlan(booked TimedPlan, now *TimedPlan) TimedPlan {
	if now == nil || now.BlockMin != booked.BlockMin || now.Price > booked.Price || now.PeakPrice > booked.PeakPrice ||
		now.GraceMin < booked.GraceMin || now.MinBlocks > booked.MinBlocks {
		return booked
	}
	a, _ := json.Marshal(now.Peaks)
	b, _ := json.Marshal(booked.Peaks)
	if string(a) != string(b) {
		return booked
	}
	return *now
}

// timedSeg is a stretch of a table.
type timedSeg struct {
	ID, OrderID int64
	LineID      *int64
	ResID       int64
	ResName     string
	Plan        TimedPlan
	State       string
	Start       time.Time
	End         *time.Time
	Reason      string
	Minutes     int
}

const segCols = `id, order_id, line_id, resource_id, resource_name, plan, state, starts_at, ends_at, end_reason, minutes`

func scanSeg(row interface{ Scan(...any) error }) (*timedSeg, error) {
	s := &timedSeg{}
	var plan []byte
	if err := row.Scan(&s.ID, &s.OrderID, &s.LineID, &s.ResID, &s.ResName, &plan, &s.State, &s.Start, &s.End, &s.Reason,
		&s.Minutes); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(plan, &s.Plan); err != nil {
		return nil, wrap("timed plan", err)
	}
	return s, nil
}

func loadSegs(ctx context.Context, q Querier, orderID int64) ([]*timedSeg, error) {
	rows, err := q.Query(ctx, `SELECT `+segCols+` FROM timed_sessions WHERE order_id=$1 ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*timedSeg{}
	for rows.Next() {
		s, err := scanSeg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// held says table res's last stretch of the order is paused: it keeps the
// table. An order can have two tables (one added to it), so each is held or
// timed on its own (review 5b80f72 B14-8); res 0 is the order's last
// stretch, for an order on one table.
func held(segs []*timedSeg, res int64) *timedSeg {
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		if res != 0 && s.ResID != res {
			continue
		}
		if s.State == TimedEnded && s.Reason == "pause" {
			return s
		}
		return nil
	}
	return nil
}

// running is the order's stretch being timed on table res (0: any), nil for none.
func running(segs []*timedSeg, res int64) *timedSeg {
	for _, s := range segs {
		if s.State == TimedRunning && (res == 0 || s.ResID == res) {
			return s
		}
	}
	return nil
}

var (
	errTableBusy    = Err(http.StatusConflict, "TABLE_BUSY", "this table is in use")
	errTimerRunning = Err(http.StatusConflict, "TIMER_RUNNING", "stop the table's timer first")
	errNotTimed     = Err(http.StatusConflict, "NOT_TIMED", "this is not a table charged by the time")
)

// timedTable is a table and its kind, for opening or moving to it.
func timedTable(kinds []*ResourceKind, resID int64) (*ResourceKind, *Resource) {
	for _, k := range kinds {
		for i := range k.Resources {
			if r := &k.Resources[i]; r.ID == resID {
				return k, r
			}
		}
	}
	return nil, nil
}

// tableFree locks a table and says whether another order uses it now (a
// stretch running on it, or paused on it).
func tableFree(ctx context.Context, tx pgx.Tx, resID, orderID int64) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM resources WHERE id=$1 FOR UPDATE`, resID); err != nil {
		return err
	}
	var used bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM timed_sessions t JOIN orders o ON o.id = t.order_id
		WHERE t.resource_id=$1 AND t.order_id <> $2 AND o.service_status IN ('arrived', 'in_service', 'to_pay')
		AND (t.state='running' OR (t.state='ended' AND t.end_reason='pause'
			AND NOT EXISTS (SELECT 1 FROM timed_sessions x WHERE x.order_id = t.order_id AND x.resource_id = t.resource_id
				AND x.id > t.id))))`,
		resID, orderID).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return errTableBusy
	}
	return nil
}

// planSeg writes a booked table's stretch and its estimate (planned): the
// table, its plan now, the booked times, the lines they would come to.
func planSeg(ctx context.Context, tx pgx.Tx, b *Branch, orderID, lineID, batchID int64, k *ResourceKind, r *Resource,
	from, to time.Time) error {
	if k.Timed == nil {
		return errNoSuchService
	}
	plan, _ := json.Marshal(k.Timed)
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO timed_sessions (branch_id, order_id, line_id, resource_id, resource_name, plan, state,
		starts_at, ends_at) VALUES ($1,$2,$3,$4,$5,$6,'planned',$7,$8) RETURNING id`, b.ID, orderID, lineID, r.ID, r.Name, plan,
		from, to).Scan(&id); err != nil {
		return err
	}
	_, _, lines := timedQuote(*k.Timed, from, to, b.location())
	return writeTimedLines(ctx, tx, b, orderID, batchID, id, r.ID, k.ID, lines)
}

// writeTimedLines writes a stretch's lines (fee lines of the store's hidden
// fee item, tied to the stretch).
func writeTimedLines(ctx context.Context, tx pgx.Tx, b *Branch, orderID, batchID, segID, resID, kindID int64, lines []QuoteLine) error {
	if len(lines) == 0 {
		return nil
	}
	fee, err := feeItem(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en, unit_price, qty,
			line_total, options, note, needs_prep, prep_status, line_kind, guest_no, resource_id, resource_kind_id, timed_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'[]','',false,'ready','fee',1,$10,$11,$12)`, orderID, b.ID, batchID, fee, l.Name,
			l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, resID, kindID, segID); err != nil {
			return wrap("insert timed line", err)
		}
	}
	return nil
}

// firstBatch is the order's first batch (where a table's lines go).
func firstBatch(ctx context.Context, q Querier, orderID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM order_batches WHERE order_id=$1 ORDER BY seq LIMIT 1`, orderID).Scan(&id)
	return id, err
}

// replanTimed writes a booked order's planned stretches again from its
// lines as they are now (moved to another time or table): the plan is the
// lower of the booked one and the new table's (K5), the estimate anew.
func replanTimed(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64) error {
	segs, err := loadSegs(ctx, tx, orderID)
	if err != nil {
		return err
	}
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	for _, s := range segs {
		if s.State != TimedPlanned || s.LineID == nil {
			continue
		}
		var resID *int64
		var from, to time.Time
		// for as long as the last of those at the table stays, as when it
		// was booked (insertSvcLines): by the holding line alone, a table
		// two booked to 15:00 and 16:00 was planned to 15:00 once moved,
		// and its last hour shown free (review 21f1e0c B12b…B16-12)
		if err := tx.QueryRow(ctx, `SELECT oi.resource_id, oi.starts_at, GREATEST(oi.ends_at, (SELECT max(o.ends_at) FROM order_items o
				WHERE o.order_id = oi.order_id AND o.id <> oi.id AND o.line_kind = $2 AND o.prep_status <> 'cancelled'
					AND o.resource_id = oi.resource_id AND o.ends_at IS NOT NULL))
			FROM order_items oi WHERE oi.id=$1`, *s.LineID, ItemService).Scan(&resID, &from, &to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE timed_id=$1`, s.ID); err != nil {
			return err
		}
		if resID == nil {
			continue
		}
		k, r := timedTable(kinds, *resID)
		if k == nil {
			continue
		}
		plan := lowerPlan(s.Plan, k.Timed)
		raw, _ := json.Marshal(plan)
		if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET resource_id=$2, resource_name=$3, plan=$4, starts_at=$5, ends_at=$6
			WHERE id=$1`, s.ID, r.ID, r.Name, raw, from, to); err != nil {
			return err
		}
		batch, err := firstBatch(ctx, tx, orderID)
		if err != nil {
			return err
		}
		_, _, lines := timedQuote(plan, from, to, b.location())
		if err := writeTimedLines(ctx, tx, b, orderID, batch, s.ID, r.ID, k.ID, lines); err != nil {
			return err
		}
	}
	// A guest who shared a table (only the line holding it has the
	// stretch, B14-1) and was moved alone to another has that table
	// to themselves now: it is theirs in the calendar, so it is timed and
	// paid too (G6; review 21f1e0c B12b+B13+B14+B15a+B15b+B16-8: it had no
	// stretch, was never opened and cost nothing). One stretch a table. A
	// service at a price of its own that is done in a room charged by the
	// time never has one, moved or not, as when it was booked
	// (insertSvcLines; review d70f746 B09…B23-1: moving it added the room's
	// time to the bill).
	rows, err := tx.Query(ctx, `SELECT oi.id, oi.resource_id, oi.starts_at, oi.ends_at FROM order_items oi
			JOIN menu_items i ON i.id = oi.item_id AND i.book_shape = 'timed'
		WHERE oi.order_id=$1 AND oi.line_kind=$2 AND oi.prep_status <> 'cancelled' AND oi.svc_status=$3
			AND oi.resource_id IS NOT NULL AND oi.starts_at IS NOT NULL AND oi.ends_at IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM timed_sessions ts WHERE ts.order_id = oi.order_id AND ts.resource_id = oi.resource_id
				AND ts.state IN ('planned', 'running'))
		ORDER BY oi.guest_no, oi.id`, orderID, ItemService, LineWaiting)
	if err != nil {
		return err
	}
	type bare struct {
		line, res int64
		from, to  time.Time
	}
	alone, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (bare, error) {
		var x bare
		return x, r.Scan(&x.line, &x.res, &x.from, &x.to)
	})
	if err != nil {
		return err
	}
	planned := map[int64]bool{}
	for _, x := range alone {
		k, r := timedTable(kinds, x.res)
		if k == nil || k.Timed == nil || planned[x.res] {
			continue
		}
		planned[x.res] = true
		batch, err := firstBatch(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if err := planSeg(ctx, tx, b, orderID, x.line, batch, k, r, x.from, x.to); err != nil {
			return err
		}
	}
	return nil
}

// startTimed opens an order's booked tables (the guest is here, walked in,
// or a table was added): each planned stretch starts running, from now, or
// from the booked start when the guest is late and the store counts from
// the booking (TimedLate ""), at the lower of the booked plan and today's
// (K5). The estimate's lines go; the real ones are written when the
// stretch ends.
func startTimed(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, actor Actor) error {
	segs, err := loadSegs(ctx, tx, orderID)
	if err != nil {
		return err
	}
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	now := time.Now()
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	started := 0
	// the order's tables being timed: a second stretch planned on one of them
	// (two guests at one table) is not opened beside it (B14-1)
	open := map[int64]bool{}
	for _, s := range segs {
		if s.State == TimedRunning {
			open[s.ResID] = true
		}
	}
	for _, s := range segs {
		if s.State != TimedPlanned {
			continue
		}
		if open[s.ResID] {
			if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE timed_id=$1`, s.ID); err != nil {
				return err
			}
			// taken away, not kept as cancelled: the order's last stretch says whether
			// its table is paused (held)
			if _, err := tx.Exec(ctx, `DELETE FROM timed_sessions WHERE id=$1`, s.ID); err != nil {
				return err
			}
			if s.LineID != nil {
				if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='in_service', started_at=$2 WHERE id=$1 AND svc_status='waiting'`,
					*s.LineID, now); err != nil {
					return err
				}
			}
			continue
		}
		open[s.ResID] = true
		started++
		k, r := timedTable(kinds, s.ResID)
		if k == nil || k.Timed == nil || !r.Active {
			return errNotTimed
		}
		if err := tableFree(ctx, tx, r.ID, orderID); err != nil {
			return err
		}
		start := now
		if b.booking().TimedLate != "arrival" && s.Start.Before(now) {
			start = s.Start
		}
		plan := lowerPlan(s.Plan, k.Timed)
		raw, _ := json.Marshal(plan)
		if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE timed_id=$1`, s.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE timed_sessions SET state='running', starts_at=$2, ends_at=NULL, plan=$3, resource_id=$4,
			resource_name=$5, started_by=$6 WHERE id=$1`, s.ID, start, raw, r.ID, r.Name, by)
		if isUnique(err, "timed_sessions_running") {
			return errTableBusy
		}
		if err != nil {
			return err
		}
		if s.LineID != nil {
			if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='in_service', started_at=$2 WHERE id=$1 AND svc_status='waiting'`,
				*s.LineID, start); err != nil {
				return err
			}
		}
		// the guests sharing the table are at it too
		with, err := sharerLines(ctx, tx, orderID, r.ID, segs)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='in_service', started_at=$2 WHERE id = ANY($1) AND svc_status='waiting'`,
			with, start); err != nil {
			return err
		}
	}
	if started == 0 {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET service_status='in_service', version=version+1, updated_at=now()
		WHERE id=$1 AND service_status IN ('arrived', 'in_service', 'to_pay')`, orderID)
	return err
}

// retableTimed puts a booked order's planned stretch on another table
// before it is opened (the booked one is still in use, or the guest asked).
func retableTimed(ctx context.Context, tx pgx.Tx, b *Branch, orderID, resID int64) error {
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	k, r := timedTable(kinds, resID)
	if k == nil || k.Timed == nil || !r.Active {
		return errNotTimed
	}
	segs, err := loadSegs(ctx, tx, orderID)
	if err != nil {
		return err
	}
	for _, s := range segs {
		if s.State != TimedPlanned {
			continue
		}
		// only a table of a kind the booked service is for: the booked plan is that
		// kind's, and K5's "the lower of the two" compares it with today's of the
		// same kind, not with another kind's (review 5b80f72 B14-10). Once open, the
		// guest can move to any table at its own price (switch).
		if s.LineID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items oi JOIN menu_item_resource_kinds x ON x.item_id = oi.item_id
				WHERE oi.id=$1 AND x.kind_id=$2)`, *s.LineID, k.ID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return Err(http.StatusConflict, "TABLE_KIND", "this booking is for another kind of table")
			}
		}
		with, err := sharerLines(ctx, tx, orderID, s.ResID, segs)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET resource_id=$2, resource_name=$3 WHERE id=$1`, s.ID, r.ID, r.Name); err != nil {
			return err
		}
		if s.LineID != nil {
			with = append(with, *s.LineID)
		}
		for _, id := range with {
			if err := moveLineTable(ctx, tx, id, r.ID, k.ID); err != nil {
				return err
			}
		}
		return nil
	}
	return errNotTimed
}

// moveLineTable puts a table's booking line on another table; what it took
// of the old one is let go (the running stretch holds the new one).
func moveLineTable(ctx context.Context, tx pgx.Tx, lineID, resID, kindID int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE order_item_id=$1 AND resource_id IS NOT NULL`, lineID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE order_items SET resource_id=$2, resource_kind_id=$3 WHERE id=$1`, lineID, resID, kindID)
	return err
}

// endSeg ends a running stretch at at, for reason (pause, switch, end), and
// writes its lines (G6).
func endSeg(ctx context.Context, tx pgx.Tx, b *Branch, s *timedSeg, at time.Time, reason string, actor Actor) error {
	minutes, _, lines := timedQuote(s.Plan, s.Start, at, b.location())
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET state='ended', ends_at=$2, end_reason=$3, minutes=$4, ended_by=$5
		WHERE id=$1`, s.ID, at, reason, minutes, by); err != nil {
		return err
	}
	var kindID int64
	if err := tx.QueryRow(ctx, `SELECT kind_id FROM resources WHERE id=$1`, s.ResID).Scan(&kindID); err != nil {
		return err
	}
	batch, err := firstBatch(ctx, tx, s.OrderID)
	if err != nil {
		return err
	}
	if err := writeTimedLines(ctx, tx, b, s.OrderID, batch, s.ID, s.ResID, kindID, lines); err != nil {
		return err
	}
	s.State, s.End, s.Reason, s.Minutes = TimedEnded, &at, reason, minutes
	return nil
}

// goingOn is the plan of a stretch that goes on from another of the same
// visit (resumed after a pause, or on the table moved to): the visit's
// least number of blocks was charged on its first stretch, so not again;
// and the grace is the visit's, given once, on its first stretch, so not
// again either. A stretch that goes on is charged from its first minute and
// its last block whole however short: pausing and going on every few
// minutes is charged, and 34 minutes, a pause and 34 more come to the three
// blocks 68 minutes come to (G6; review 5b80f72 B14-9, brian: 宽限时间整场
// 只算一次).
func goingOn(p TimedPlan) TimedPlan {
	p.MinBlocks = 1
	p.GraceMin = 0
	return p
}

// newSeg starts a running stretch of an order on a table, at plan.
func newSeg(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, lineID *int64, r *Resource, plan TimedPlan, at time.Time,
	actor Actor) error {
	raw, _ := json.Marshal(plan)
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	_, err := tx.Exec(ctx, `INSERT INTO timed_sessions (branch_id, order_id, line_id, resource_id, resource_name, plan, state,
		starts_at, started_by) VALUES ($1,$2,$3,$4,$5,$6,'running',$7,$8)`, b.ID, orderID, lineID, r.ID, r.Name, raw, at, by)
	if isUnique(err, "timed_sessions_running") {
		return errTableBusy
	}
	return err
}

// cancelSegs closes an order's stretches that will not be charged: the
// booking was cancelled or missed, or the table opened by mistake.
func cancelSegs(ctx context.Context, tx pgx.Tx, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE timed_sessions SET state='cancelled', ends_at=COALESCE(ends_at, now()), end_reason=''
		WHERE order_id=$1 AND state IN ('planned', 'running')`, orderID)
	return err
}

// ---- at the tables ----

// TimedInput is a table action on an order: start (open a booked one, on
// ResourceID or the booked table), pause, resume, switch (to ResourceID),
// stop (the bill: every stretch ends and the lines are written) or undo
// (opened by mistake: nothing used beyond the grace, nothing else on the
// order; the order is cancelled).
type TimedInput struct {
	Action     string `json:"action"`
	ResourceID int64  `json:"resource_id"`
	// TableID is the table paused, resumed, moved from or undone, for an
	// order on two tables (0: the order's one; review 5b80f72 B14-8).
	TableID         int64 `json:"table_id"`
	ExpectedVersion int   `json:"expected_version"`
}

// TimedAction does a table action on an order.
func (a *App) TimedAction(ctx context.Context, orderID int64, in TimedInput, actor Actor) error {
	if !slices.Contains([]string{"start", "pause", "resume", "switch", "stop", "undo"}, in.Action) {
		return ErrValidation("start, pause, resume, switch, stop or undo")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if in.ExpectedVersion != 0 && in.ExpectedVersion != s.Version {
			return ErrVersion
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		segs, err := loadSegs(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		if len(segs) == 0 {
			return errNotTimed
		}
		now := time.Now()
		run := running(segs, in.TableID)
		wrote := false
		detail := map[string]any{"action": in.Action}
		switch in.Action {
		case "start":
			if s.Status != SvcPending && s.Status != SvcBooked {
				return errServiceState("this table is open already")
			}
			if in.ResourceID != 0 {
				if err := retableTimed(ctx, tx, b, s.ID, in.ResourceID); err != nil {
					return err
				}
			}
			// checking in opens the tables (startTimed)
			if err := a.checkIn(ctx, tx, b, s, actor); err != nil {
				return err
			}
			detail["resource"] = in.ResourceID
		case "pause":
			if run == nil || !openService(s.Status) {
				return errServiceState("the table is not being timed")
			}
			if err := endSeg(ctx, tx, b, run, now, "pause", actor); err != nil {
				return err
			}
			wrote = true
			detail["segment"], detail["minutes"] = run.ID, run.Minutes
		case "resume":
			h := held(segs, in.TableID)
			if run != nil || h == nil || !openService(s.Status) {
				return errServiceState("the table is not paused")
			}
			if err := tableFree(ctx, tx, h.ResID, s.ID); err != nil {
				return err
			}
			var r Resource
			r.ID, r.Name = h.ResID, h.ResName
			if err := newSeg(ctx, tx, b, s.ID, h.LineID, &r, goingOn(h.Plan), now, actor); err != nil {
				return err
			}
		case "switch":
			h := held(segs, in.TableID)
			if (run == nil && h == nil) || !openService(s.Status) {
				return errServiceState("the table is not open")
			}
			from := run
			if from == nil {
				from = h
			}
			if in.ResourceID == 0 || in.ResourceID == from.ResID {
				return ErrValidation("pick another table")
			}
			kinds, err := loadResourceKinds(ctx, tx, b.ID)
			if err != nil {
				return err
			}
			k, r := timedTable(kinds, in.ResourceID)
			if k == nil || k.Timed == nil || !r.Active {
				return errNotTimed
			}
			if err := tableFree(ctx, tx, r.ID, s.ID); err != nil {
				return err
			}
			if run != nil {
				if err := endSeg(ctx, tx, b, run, now, "switch", actor); err != nil {
					return err
				}
				wrote = true
			} else if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET end_reason='switch' WHERE id=$1`, h.ID); err != nil {
				return err
			}
			// the new table at its own price (the guest moved; G6 cuts each table's stretch apart)
			if err := newSeg(ctx, tx, b, s.ID, from.LineID, r, goingOn(*k.Timed), now, actor); err != nil {
				return err
			}
			with, err := sharerLines(ctx, tx, s.ID, from.ResID, segs)
			if err != nil {
				return err
			}
			if from.LineID != nil {
				with = append(with, *from.LineID)
			}
			for _, id := range with {
				if err := moveLineTable(ctx, tx, id, r.ID, k.ID); err != nil {
					return err
				}
			}
			detail["from"], detail["to"] = from.ResID, r.ID
		case "stop":
			if !openService(s.Status) {
				return errServiceState("this order is closed")
			}
			// the bill: every table of the order stops
			for _, r := range segs {
				if r.State != TimedRunning {
					continue
				}
				if err := endSeg(ctx, tx, b, r, now, "end", actor); err != nil {
					return err
				}
				wrote = true
				detail["minutes"] = r.Minutes
			}
			if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET end_reason='end' WHERE order_id=$1 AND state='ended' AND end_reason='pause'`,
				s.ID); err != nil {
				return err
			}
			if err := finishTimedLines(ctx, tx, s.ID, segs); err != nil {
				return err
			}
		case "undo":
			if run == nil || !openService(s.Status) {
				return errServiceState("the table is not being timed")
			}
			minutes, blocks, _ := timedQuote(run.Plan, run.Start, now, b.location())
			mine := segLines(segs)
			with, err := sharerLines(ctx, tx, s.ID, 0, segs)
			if err != nil {
				return err
			}
			mine = append(mine, with...)
			var others bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled'
				AND (line_kind='goods' OR timed_id IS NOT NULL OR (line_kind='service' AND NOT id = ANY($2))))`,
				s.ID, mine).Scan(&others); err != nil {
				return err
			}
			if len(blocks) > 0 || others || len(segs) > 1 {
				return Err(http.StatusConflict, "TABLE_USED", "the table has been used: stop it and take the bill")
			}
			if err := cancelSegs(ctx, tx, s.ID); err != nil {
				return err
			}
			if err := a.cancelService(ctx, tx, s, SvcCancelled, "store", "开错台", actor); err != nil {
				return err
			}
			detail["minutes"] = minutes
		}
		if wrote || in.Action == "start" || in.Action == "stop" {
			if err := moneyEvent(ctx, tx, "timed_"+in.Action, s.ID, actor); err != nil {
				return err
			}
			if in.Action != "start" {
				if _, err := repriceService(ctx, tx, b, s.ID, svcPolicy, false); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, s.ID, actor, "service.timed_"+in.Action, detail); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// openService says an order's guest is at the store and not yet billed.
func openService(status string) bool {
	return status == SvcArrived || status == SvcInService || status == SvcToPay
}

// segLines are the booking lines of an order's stretches.
func segLines(segs []*timedSeg) []int64 {
	ids := []int64{}
	for _, s := range segs {
		if s.LineID != nil && !slices.Contains(ids, *s.LineID) {
			ids = append(ids, *s.LineID)
		}
	}
	return ids
}

// sharerLines are the lines of the guests who share an order's booked table
// with the guest whose line has its stretch: lines of a table service with
// no stretch of their own (one table is timed once, B14-1). resID 0: at any
// of the order's tables.
func sharerLines(ctx context.Context, q Querier, orderID, resID int64, segs []*timedSeg) ([]int64, error) {
	out := []int64{}
	err := rowsEach(ctx, q, `SELECT oi.id FROM order_items oi JOIN menu_items i ON i.id = oi.item_id
		WHERE oi.order_id=$1 AND oi.line_kind='service' AND oi.prep_status <> 'cancelled' AND i.book_shape='timed'
			AND NOT oi.id = ANY($2) AND ($3 = 0 OR oi.resource_id = $3) ORDER BY oi.id`, []any{orderID, segLines(segs), resID},
		func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
			return nil
		})
	return out, err
}

// finishTimedLines ticks off a stopped order's table lines and lets go what
// they took after now; the bill is next when nothing else is being done.
func finishTimedLines(ctx context.Context, tx pgx.Tx, orderID int64, segs []*timedSeg) error {
	ids := segLines(segs)
	with, err := sharerLines(ctx, tx, orderID, 0, segs)
	if err != nil {
		return err
	}
	ids = append(ids, with...)
	if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='done', started_at=COALESCE(started_at, LEAST(starts_at, now())),
		finished_at=now() WHERE id = ANY($1) AND svc_status <> 'done'`, ids); err != nil {
		return err
	}
	if err := shrinkBusy(ctx, tx, ids, []string{"do", "stay"}); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET service_status = CASE WHEN NOT EXISTS (SELECT 1 FROM order_items
		WHERE order_id=$1 AND line_kind='service' AND prep_status <> 'cancelled' AND svc_status <> 'done') THEN 'to_pay'
		ELSE service_status END WHERE id=$1`, orderID)
	return err
}

// ensureTableService gives a kind of table the service that books it (book
// shape timed): free (the time is charged by G6), no person, the kind's
// tables, an hour long until the store changes it, booked by staff until
// the store lets guests book it online. A kind that has one keeps it.
func ensureTableService(ctx context.Context, tx pgx.Tx, branchID, kindID int64, name, nameEn string, plan TimedPlan) error {
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items i JOIN menu_item_resource_kinds x ON x.item_id = i.id
		WHERE i.branch_id=$1 AND x.kind_id=$2 AND i.book_shape='timed' AND NOT i.archived)`, branchID, kindID).Scan(&has); err != nil {
		return err
	}
	if has {
		return nil
	}
	var lang string
	if err := tx.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, branchID).Scan(&lang); err != nil {
		return err
	}
	cat, catEn := "场地", "Tables"
	if lang != "zh" && lang != "zh-Hant" {
		cat, catEn = "Tables", ""
	}
	var catID int64
	err := tx.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 AND name=$2 AND NOT archived`, branchID, cat).Scan(&catID)
	if isNoRows(err) {
		err = tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort)
			VALUES ($1, $2, $3, COALESCE((SELECT max(sort)+1 FROM menu_categories WHERE branch_id=$1), 0)) RETURNING id`,
			branchID, cat, catEn).Scan(&catID)
	}
	if err != nil {
		return err
	}
	dur := max(60, plan.BlockMin*plan.MinBlocks)
	var itemID int64
	if err := tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, sort, kind, book_shape,
		dur_do, dur_wait, dur_do2, buffer_min, online_bookable, price_from, staff_need, needs_prep,
		delivery_available, pickup_available, dine_in_available, published)
		VALUES ($1, $2, $3, $4, 0, COALESCE((SELECT max(sort)+1 FROM menu_items WHERE branch_id=$1 AND category_id=$2), 0),
			'service', 'timed', $5, 0, 0, 0, false, false, 0, false, false, false, false, true) RETURNING id`,
		branchID, catID, name, nameEn, min(dur, 720)).Scan(&itemID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO menu_item_resource_kinds (item_id, kind_id, sort) VALUES ($1,$2,0)`, itemID, kindID)
	return err
}

// tableService is the service that books a kind of table (opening one).
func tableService(ctx context.Context, q Querier, branchID, kindID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT i.id FROM menu_items i JOIN menu_item_resource_kinds x ON x.item_id = i.id
		WHERE i.branch_id=$1 AND x.kind_id=$2 AND i.book_shape='timed' AND NOT i.archived AND i.published
		ORDER BY i.id LIMIT 1`, branchID, kindID).Scan(&id)
	if isNoRows(err) {
		return 0, errNotTimed
	}
	return id, err
}

// noTimerRunning refuses the bill of an order with a table still timed, or
// paused and kept: the table is stopped first, which ticks its lines off
// and lets the table go (G6; review 5b80f72 B14-17). A stretch ended by a
// pause keeps that reason until the table is stopped or the guest moves.
func noTimerRunning(ctx context.Context, q Querier, orderID int64) error {
	var on bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM timed_sessions WHERE order_id=$1
		AND (state='running' OR state='ended' AND end_reason='pause'))`, orderID).
		Scan(&on); err != nil {
		return err
	}
	if on {
		return errTimerRunning
	}
	return nil
}

// tablesInUse are the tables in use now (timed, or paused and kept), as
// taken from their start until a block from now or the end they were
// booked to, whichever is later: a guest booking online is not given a
// table someone is playing on. skip is an order being moved.
func tablesInUse(ctx context.Context, q Querier, branchID, skip int64) ([]busySpan, error) {
	rows, err := q.Query(ctx, `SELECT t.resource_id, t.starts_at,
			GREATEST(now() + make_interval(mins => (t.plan->>'block_min')::int), COALESCE(i.ends_at, now()))
		FROM timed_sessions t JOIN orders o ON o.id = t.order_id LEFT JOIN order_items i ON i.id = t.line_id
		WHERE t.branch_id=$1 AND t.order_id <> $2 AND o.service_status IN ('arrived', 'in_service', 'to_pay')
			AND (t.state='running' OR (t.state='ended' AND t.end_reason='pause'
				AND NOT EXISTS (SELECT 1 FROM timed_sessions x WHERE x.order_id = t.order_id AND x.resource_id = t.resource_id
					AND x.id > t.id)))`, branchID, skip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []busySpan{}
	for rows.Next() {
		s := busySpan{kind: "stay"}
		if err := rows.Scan(&s.res, &s.from, &s.to); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---- the tables page (场地状态) ----

// OpenVenueInput opens a table for a guest who walked in (开台).
type OpenVenueInput struct {
	ResourceID int64       `json:"resource_id"`
	BrandID    int64       `json:"brand_id"`
	Member     MemberInput `json:"member"`
	Guests     int         `json:"guests"`
	StaffNote  string      `json:"staff_note"`
}

// OpenVenueTable opens a table for a guest here now: a walk-in service order
// for the table's service, its time running from now (G6).
func (a *App) OpenVenueTable(ctx context.Context, branchID int64, idemKey string, in OpenVenueInput, actor Actor) (*BookedOrder, error) {
	kinds, err := loadResourceKinds(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	k, r := timedTable(kinds, in.ResourceID)
	if k == nil || k.Timed == nil || !r.Active {
		return nil, errNotTimed
	}
	item, err := tableService(ctx, a.DB, branchID, k.ID)
	if err != nil {
		return nil, err
	}
	guests := min(max(in.Guests, 1), 9)
	lines := []ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: r.ID}}
	bi := BookingInput{Lines: lines, BrandID: in.BrandID, Member: in.Member, StaffNote: in.StaffNote, WalkIn: true, Force: true}
	anon := strings.TrimSpace(in.Member.Phone) == ""
	if !anon {
		if err := a.cleanMember(ctx, a.DB, branchID, &bi.Member, false); err != nil {
			return nil, err
		}
	}
	var out BookedOrder
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// asked again with the key of an open that went through: the table
		// is taken by that open, which staffBookTx answers with (review
		// 5b80f72 B14-2)
		var again bool
		if idemKey != "" {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM idempotency_records WHERE scope=$1 AND key=$2)`,
				fmt.Sprintf("staff-book:%d", branchID), idemKey).Scan(&again); err != nil {
				return err
			}
		}
		if !again {
			if err := tableFree(ctx, tx, r.ID, 0); err != nil {
				return err
			}
		}
		if err := a.staffBookTx(ctx, tx, branchID, idemKey, &bi, anon, actor, &out); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE orders SET guests=$2 WHERE id=$1`, out.OrderID, guests)
		return err
	})
	if err != nil {
		return nil, wrap("open table", err)
	}
	return &out, nil
}

// VenueBoard is the tables page: every kind of table with its tables, what
// each is doing now, and its next booking today.
type VenueBoard struct {
	Now      time.Time   `json:"now"`
	Timezone string      `json:"timezone"`
	Kinds    []VenueKind `json:"kinds"`
}

type VenueKind struct {
	ID     int64        `json:"id"`
	Name   string       `json:"name"`
	NameEn string       `json:"name_en"`
	Plan   TimedPlan    `json:"plan"`
	Tables []VenueTable `json:"tables"`
}

// VenueTable is one table: free, running (timed now) or paused (kept by
// its order); the order on it; the running stretch as it would be billed
// now; the next booking on it today.
type VenueTable struct {
	ID     int64       `json:"id"`
	Name   string      `json:"name"`
	Color  string      `json:"color"`
	Active bool        `json:"active"`
	State  string      `json:"state"`
	Order  *VenueOrder `json:"order,omitempty"`
	Next   *VenueNext  `json:"next,omitempty"`
}

// VenueOrder is the order on a table: its stretches so far, the running
// one's minutes and blocks if it ended now, and what the order comes to
// with them (the goods and the ended stretches are on it already).
type VenueOrder struct {
	ID       int64          `json:"id"`
	PublicNo string         `json:"public_no"`
	Customer string         `json:"customer"`
	Guests   int            `json:"guests"`
	Status   string         `json:"status"`
	Version  int            `json:"version"`
	Since    time.Time      `json:"since"`
	Minutes  int            `json:"minutes"`
	Blocks   []VenueBlock   `json:"blocks"`
	Live     []QuoteLine    `json:"live"`
	Goods    int            `json:"goods"`
	Totals   Totals         `json:"totals"`
	Segments []VenueSegment `json:"segments"`
}

type VenueBlock struct {
	Start time.Time `json:"start"`
	Peak  bool      `json:"peak"`
	Price int64     `json:"price"`
}

type VenueSegment struct {
	Table   string     `json:"table"`
	Start   time.Time  `json:"start"`
	End     *time.Time `json:"end"`
	Minutes int        `json:"minutes"`
	Reason  string     `json:"reason"`
	State   string     `json:"state"`
}

// VenueNext is a table's next booking today.
type VenueNext struct {
	OrderID  int64     `json:"order_id"`
	PublicNo string    `json:"public_no"`
	Customer string    `json:"customer"`
	Guests   int       `json:"guests"`
	Start    time.Time `json:"start"`
	Status   string    `json:"status"`
}

// VenueBoardOf reads a store's tables page.
func (a *App) VenueBoardOf(ctx context.Context, branchID int64) (*VenueBoard, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	kinds, err := loadResourceKinds(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := &VenueBoard{Now: now, Timezone: b.Timezone, Kinds: []VenueKind{}}
	byTable := map[int64]*VenueTable{}
	for _, k := range kinds {
		if k.Timed == nil {
			continue
		}
		vk := VenueKind{ID: k.ID, Name: k.Name, NameEn: k.NameEn, Plan: *k.Timed, Tables: []VenueTable{}}
		for _, r := range k.Resources {
			if !r.Active {
				continue
			}
			vk.Tables = append(vk.Tables, VenueTable{ID: r.ID, Name: r.Name, Color: r.Color, Active: r.Active, State: "free"})
		}
		out.Kinds = append(out.Kinds, vk)
	}
	for i := range out.Kinds {
		for j := range out.Kinds[i].Tables {
			byTable[out.Kinds[i].Tables[j].ID] = &out.Kinds[i].Tables[j]
		}
	}
	// the orders on the tables now: the last stretch of each open order on
	// each of its tables, an order on two tables being on both (review
	// 5b80f72 B14-7)
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (t.order_id, t.resource_id) t.order_id, t.resource_id, t.state
		FROM timed_sessions t JOIN orders o ON o.id = t.order_id
		WHERE t.branch_id=$1 AND o.service_status IN ('arrived', 'in_service', 'to_pay') AND t.state IN ('running', 'ended')
		ORDER BY t.order_id, t.resource_id, t.id DESC`, branchID)
	if err != nil {
		return nil, err
	}
	type onTable struct {
		order, table int64
		state        string
	}
	var on []onTable
	for rows.Next() {
		var x onTable
		if err := rows.Scan(&x.order, &x.table, &x.state); err != nil {
			rows.Close()
			return nil, err
		}
		on = append(on, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	segsOf := map[int64][]*timedSeg{}
	for _, x := range on {
		t := byTable[x.table]
		if t == nil {
			continue
		}
		segs, ok := segsOf[x.order]
		if !ok {
			if segs, err = loadSegs(ctx, a.DB, x.order); err != nil {
				return nil, err
			}
			segsOf[x.order] = segs
		}
		switch {
		case running(segs, x.table) != nil:
			t.State = "running"
		case held(segs, x.table) != nil:
			t.State = "paused"
		default:
			continue // stopped or moved: the table is free, the bill is at the desk
		}
		vo, err := a.venueOrder(ctx, b, x.order, x.table, segs, now)
		if err != nil {
			return nil, err
		}
		t.Order = vo
	}
	// the next booking on each table today
	end := endOfDay(now, b.location())
	rows, err = a.DB.Query(ctx, `SELECT DISTINCT ON (t.resource_id) t.resource_id, o.id, o.public_no, o.customer_name, o.guests,
		t.starts_at, o.service_status FROM timed_sessions t JOIN orders o ON o.id = t.order_id
		WHERE t.branch_id=$1 AND t.state='planned' AND o.service_status IN ('pending', 'booked')
			AND t.ends_at > $2 AND t.starts_at < $3
		ORDER BY t.resource_id, t.starts_at`, branchID, now, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var table int64
		n := &VenueNext{}
		if err := rows.Scan(&table, &n.OrderID, &n.PublicNo, &n.Customer, &n.Guests, &n.Start, &n.Status); err != nil {
			return nil, err
		}
		if t := byTable[table]; t != nil {
			t.Next = n
		}
	}
	return out, rows.Err()
}

// endOfDay is the end of t's day in loc.
func endOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, loc)
}

// venueOrder is an order on a table as the tables page shows it: the
// running stretch billed as if it ended now, priced with the rest of the
// order the way the bill will be (loadMoney → reprice, nothing saved).
// The minutes and blocks are table's (the one it is shown on); what it
// comes to counts every table of the order timed now.
func (a *App) venueOrder(ctx context.Context, b *Branch, orderID, table int64, segs []*timedSeg, now time.Time) (*VenueOrder, error) {
	vo := &VenueOrder{ID: orderID, Blocks: []VenueBlock{}, Live: []QuoteLine{}, Segments: []VenueSegment{}}
	if err := a.DB.QueryRow(ctx, `SELECT public_no, customer_name, guests, service_status, version,
		(SELECT count(*) FROM order_items WHERE order_id=$1 AND line_kind='goods' AND prep_status <> 'cancelled' AND void_reason='')
		FROM orders WHERE id=$1`, orderID).Scan(&vo.PublicNo, &vo.Customer, &vo.Guests, &vo.Status, &vo.Version, &vo.Goods); err != nil {
		return nil, err
	}
	vo.Since = segs[0].Start
	for _, s := range segs {
		if s.State == TimedCancelled || s.State == TimedPlanned {
			continue
		}
		vs := VenueSegment{Table: s.ResName, Start: s.Start, End: s.End, Minutes: s.Minutes, Reason: s.Reason, State: s.State}
		if s.State == TimedRunning {
			minutes, blocks, lines := timedQuote(s.Plan, s.Start, now, b.location())
			vs.Minutes = minutes
			vo.Live = append(vo.Live, lines...)
			if table == 0 || s.ResID == table {
				vo.Minutes = minutes
				for _, bl := range blocks {
					vo.Blocks = append(vo.Blocks, VenueBlock{Start: bl.Start, Peak: bl.Peak, Price: bl.Price})
				}
			}
		}
		vo.Segments = append(vo.Segments, vs)
	}
	m, err := loadMoney(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	for i, l := range vo.Live {
		m.Lines = append(m.Lines, moneyLine{ID: int64(-1 - i), Amount: l.LineTotal, Unit: l.UnitPrice})
	}
	p, _, err := m.reprice(ctx, a.DB, b, nil, svcPolicy(m))
	if err != nil {
		return nil, err
	}
	vo.Totals = p.Totals
	return vo, nil
}
