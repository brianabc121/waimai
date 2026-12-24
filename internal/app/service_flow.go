package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What happens to a service order after it is booked (docs/ORDER_KIND_DESIGN.md
// §5.2–§5.5): moved, its people or rooms changed, confirmed, cancelled or
// missed; checked in (the prices checked again, K5, K6), served line by
// line, added to and paid.

// lockedService is a service order under its row lock.
type lockedService struct {
	*lockedOrder
	Status    string
	StartsAt  time.Time
	Phone     string
	BrandID   int64
	Type      string
	CheckedIn *time.Time
	// ClassID: the order is a seat of a class session (§5.11)
	ClassID *int64
}

func lockService(ctx context.Context, tx pgx.Tx, id int64) (*lockedService, error) {
	o, err := lockOrder(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	s := &lockedService{lockedOrder: o}
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind, COALESCE(service_status, ''), COALESCE(starts_at, created_at), customer_phone,
		brand_id, order_type, checked_in_at, class_session_id FROM orders WHERE id=$1`, id).
		Scan(&kind, &s.Status, &s.StartsAt, &s.Phone, &s.BrandID, &s.Type, &s.CheckedIn, &s.ClassID); err != nil {
		return nil, err
	}
	if kind != KindService {
		return nil, ErrNotFound
	}
	return s, nil
}

var errServiceState = func(what string) error {
	return Err(http.StatusConflict, "INVALID_STATE", what)
}

// liveLine is a line of a service order as it stands.
type liveLine struct {
	ID, ItemID, BatchID   int64
	Kind                  string
	Options               []LineOption
	Note                  string
	Unit, Total           int64
	Qty                   int
	StaffID, LevelID      *int64
	Staff2ID              *int64 // the second of two (B14-11)
	Chosen                bool
	Guest                 int
	GuestName             string
	ResID, ResKindID      *int64
	Starts, Ends, Tidy    *time.Time
	WaitFrom, WaitTo      *time.Time
	Status                *string
	BookedUnit, ExtendsID *int64
	StartedAt, FinishedAt *time.Time
	// TimedID: a table's line of blocks (G6)
	TimedID *int64
}

func loadLiveLines(ctx context.Context, q Querier, orderID int64) ([]*liveLine, error) {
	rows, err := q.Query(ctx, `SELECT id, item_id, batch_id, line_kind, options, note, unit_price, line_total, qty, staff_id,
		level_id, staff_chosen, guest_no, guest_name, resource_id, resource_kind_id, starts_at, ends_at, tidy_to, wait_from,
		wait_to, svc_status, booked_unit, extends_id, started_at, finished_at, timed_id, staff2_id
		FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled' ORDER BY guest_no, starts_at NULLS LAST, id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*liveLine{}
	for rows.Next() {
		l := &liveLine{}
		var opts []byte
		if err := rows.Scan(&l.ID, &l.ItemID, &l.BatchID, &l.Kind, &opts, &l.Note, &l.Unit, &l.Total, &l.Qty, &l.StaffID,
			&l.LevelID, &l.Chosen, &l.Guest, &l.GuestName, &l.ResID, &l.ResKindID, &l.Starts, &l.Ends, &l.Tidy, &l.WaitFrom,
			&l.WaitTo, &l.Status, &l.BookedUnit, &l.ExtendsID, &l.StartedAt, &l.FinishedAt, &l.TimedID, &l.Staff2ID); err != nil {
			return nil, err
		}
		l.Options = []LineOption{}
		_ = json.Unmarshal(opts, &l.Options)
		out = append(out, l)
	}
	return out, rows.Err()
}

// optionIDs are the line's own chosen options (not the system ones).
func (l *liveLine) optionIDs() []int64 {
	ids := []int64{}
	for _, o := range l.Options {
		if o.System == "" && o.OptionID != 0 {
			for k := 0; k < max(1, o.Qty); k++ {
				ids = append(ids, o.OptionID)
			}
		}
	}
	return ids
}

// systemDelta is what the line's system option of kind sys adds.
func (l *liveLine) systemDelta(sys string) int64 {
	var d int64
	for _, o := range l.Options {
		if o.System == sys {
			d += o.PriceDelta
		}
	}
	return d
}

// spanTimes refreshes the order's start and end from its service lines.
func spanTimes(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders o SET starts_at = x.s, ends_at = x.e, biz_date = (x.s AT TIME ZONE $2)::date
		FROM (SELECT min(starts_at) s, max(ends_at) e FROM order_items WHERE order_id=$1 AND line_kind='service'
			AND prep_status <> 'cancelled') x WHERE o.id=$1 AND x.s IS NOT NULL`, orderID, b.Timezone)
	return err
}

// ---- reminders (§7.4) ----

type svcRemind struct {
	OrderID  int64     `json:"order_id"`
	StartsAt time.Time `json:"starts_at"`
}

// remindLater sets the guest's reminders: the evening before at 20:00 and
// two hours before. A reminder for a time the order no longer has does
// nothing, so moving an order only adds its new ones.
func (a *App) remindLater(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, start time.Time) error {
	if b.booking().RemindOff {
		return nil
	}
	now := time.Now()
	loc := b.location()
	y, m, d := start.In(loc).AddDate(0, 0, -1).Date()
	evening := time.Date(y, m, d, 20, 0, 0, 0, loc)
	before := start.Add(-2 * time.Hour)
	for _, at := range []time.Time{evening, before} {
		if at.After(now) && at.Before(start) && !(at.Equal(evening) && start.Sub(evening) < 3*time.Hour) {
			if err := enqueueAfter(ctx, tx, "svc_remind", svcRemind{OrderID: orderID, StartsAt: start}, at.Sub(now)); err != nil {
				return err
			}
		}
	}
	return nil
}

// runRemind reminds the guest of a booking still on for the time it says.
func (a *App) runRemind(ctx context.Context, payload []byte) error {
	var r svcRemind
	if err := json.Unmarshal(payload, &r); err != nil {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id=$1 AND kind='service'
			AND service_status='booked' AND starts_at=$2)`, r.OrderID, r.StartsAt).Scan(&ok); err != nil || !ok {
			return err
		}
		return a.notifyCustomer(ctx, tx, r.OrderID, "svc_remind")
	})
}

// ---- moving an order, and changing its people and rooms ----

// MoveInput moves a booking to another time, or changes who serves a line
// or the room it takes.
type MoveInput struct {
	// Start is the new time (whole order; empty keeps it).
	Start *time.Time `json:"start"`
	// Lines change people and rooms (staff only).
	Lines []LineMove `json:"lines"`
	// Force puts it in where it clashes (staff only).
	Force bool `json:"force"`
	// ExpectedVersion is the order's version the page shows.
	ExpectedVersion int `json:"expected_version"`
}

// LineMove changes one line: who does it, or the room.
type LineMove struct {
	LineID     int64 `json:"line_id"`
	StaffID    int64 `json:"staff_id"`
	ResourceID int64 `json:"resource_id"`
	// Reprice: the guest asked for the new person (or room): the line is
	// priced for them now (BK2, G5), else the store's change costs the guest
	// nothing more.
	Reprice bool `json:"reprice"`
}

// moveOrder re-places an order's waiting service lines (all of them from a
// new start, or the lines named in moves at their own times) and saves it.
func (a *App) moveOrder(ctx context.Context, tx pgx.Tx, b *Branch, s *lockedService, in MoveInput, customer bool, actor Actor) error {
	lines, err := loadLiveLines(ctx, tx, s.ID)
	if err != nil {
		return err
	}
	whole := in.Start != nil
	moves := map[int64]LineMove{}
	for _, m := range in.Lines {
		moves[m.LineID] = m
	}
	var waiting []*liveLine
	for _, l := range lines {
		if l.Kind != ItemService {
			continue
		}
		_, named := moves[l.ID]
		if whole || named {
			if l.Status == nil || *l.Status != LineWaiting {
				if named {
					return errServiceState("this service has started")
				}
				return errServiceState("some services have started; change them one by one")
			}
			waiting = append(waiting, l)
		}
	}
	if len(waiting) == 0 {
		return ErrValidation("nothing to change")
	}
	if len(moves) > 0 && customer {
		return ErrValidation("ask the store to change who serves you")
	}
	ids := []int64{}
	for _, l := range waiting {
		ids = append(ids, l.ID)
	}
	from := s.StartsAt
	if whole {
		from = *in.Start
	}
	bk, err := loadBookSkipping(ctx, tx, b, from.Add(-24*time.Hour), from.Add(48*time.Hour), ids)
	if err != nil {
		return err
	}
	bk.customer, bk.force = customer, !customer && in.Force
	bk.atHome(s.ServiceType == "home")
	inputs := []ServiceLineInput{}
	for _, l := range waiting {
		si := ServiceLineInput{Guest: l.Guest, GuestName: l.GuestName, ItemID: l.ItemID, OptionIDs: l.optionIDs()}
		if l.Chosen && l.StaffID != nil {
			si.StaffID = *l.StaffID
		}
		if l.ResKindID != nil {
			si.RoomKindID = *l.ResKindID
		}
		if m, ok := moves[l.ID]; ok {
			if m.StaffID != 0 {
				si.StaffID = m.StaffID
			}
			if m.ResourceID != 0 {
				si.ResourceID = m.ResourceID
			}
		}
		if !whole && si.ResourceID == 0 && l.ResID != nil {
			// a line moved on its own keeps its room
			si.keepRoom = true
		}
		inputs = append(inputs, si)
	}
	if err := bk.checkLines(inputs); err != nil {
		return err
	}
	var plan []*planLine
	if whole {
		p, ok := bk.plan(*in.Start, inputs)
		if !ok {
			return errNoTime
		}
		plan = p
	} else {
		for i, l := range waiting {
			p, ok := bk.plan(*l.Starts, inputs[i:i+1])
			if !ok {
				return errNoTime
			}
			plan = append(plan, p...)
			// what this line takes is taken for the next one
			keepBusy(p)
			bk.busy = append(bk.busy, p[0].busy...)
		}
	}
	keepBusy(plan)
	levels, err := loadLevels(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	lv := map[int64]StaffLevel{}
	for _, l := range levels {
		lv[l.ID] = l
	}
	set := b.booking()
	for i, l := range waiting {
		p := plan[i]
		// what it takes now replaces what it took
		q := `DELETE FROM service_busy WHERE order_item_id=$1`
		if inputs[i].keepRoom {
			q += ` AND staff_id IS NOT NULL`
		}
		if _, err := tx.Exec(ctx, q, l.ID); err != nil {
			return err
		}
		var staffID, staff2 *int64
		chosen := false
		if len(p.staff) > 0 {
			staffID, chosen = &p.staff[0], p.chosen[0]
		}
		if len(p.staff) > 1 {
			staff2 = &p.staff[1] // B14-11
		}
		// the money (BK2, G2): the store's change never costs the guest more
		opts := l.Options
		unit := l.Unit
		m, named := moves[l.ID]
		// asks: the guest asks for this person now (点钟). Reprice with a room
		// only is about the room (followRoomFees): whoever the rota then gives
		// the line was not asked for (review 5b80f72 B13-4)
		asks := named && m.Reprice && m.StaffID != 0 && staffID != nil
		if named && m.StaffID != 0 && !l.Chosen && !m.Reprice {
			// the store gave a guest who asked for nobody someone else: still nobody asked
			chosen = false
		}
		changed := staffID != nil && l.StaffID != nil && *staffID != *l.StaffID
		// asking for the person the line already has, when nobody was asked for
		// before, is asking all the same (B13-7)
		if !customer && (asks && (changed || !l.Chosen) || changed && l.Chosen) {
			it := bk.items[l.ItemID]
			var newLevel *LineOption
			if staffID != nil {
				newLevel = levelOption(it, bk.byStaff[*staffID], lv)
			}
			keep := []LineOption{}
			for _, o := range opts {
				if o.System == "" {
					keep = append(keep, o)
				}
			}
			oldLevel, oldChosen := l.systemDelta(sysLevel), l.systemDelta(sysChosen)
			base := unit - oldLevel - oldChosen
			switch {
			case asks:
				// the guest asked for this person: their price, and the fee for asking
				if newLevel != nil {
					keep = append(keep, *newLevel)
				}
				if c := chosenOption(it, set); c != nil {
					keep = append(keep, *c)
				}
				chosen = true
			default:
				// the store took away the person asked for: no fee for asking,
				// and the lower of the two levels
				if newLevel != nil && newLevel.PriceDelta < oldLevel {
					keep = append(keep, *newLevel)
				} else if newLevel != nil && oldLevel != 0 {
					for _, o := range opts {
						if o.System == sysLevel {
							keep = append(keep, o)
						}
					}
				}
				chosen = false
			}
			opts, unit = keep, base
			for _, o := range keep {
				if o.System != "" {
					unit += o.PriceDelta
				}
			}
		}
		var resID *int64
		if p.res != nil {
			id := p.res.ID
			resID = &id
		} else if inputs[i].keepRoom {
			resID = l.ResID
		}
		var waitFrom, waitTo *time.Time
		if !p.waitFrom.IsZero() {
			waitFrom, waitTo = &p.waitFrom, &p.waitTo
		}
		raw, _ := json.Marshal(opts)
		var levelID *int64
		if chosen && staffID != nil {
			levelID = bk.byStaff[*staffID].LevelID
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET staff_id=$2, staff_chosen=$3, resource_id=$4, starts_at=$5, wait_from=$6,
			wait_to=$7, ends_at=$8, tidy_to=$9, options=$10, unit_price=$11, line_total=$11::bigint * qty, level_id=$12,
			booked_unit = CASE WHEN booked_unit IS NULL THEN NULL WHEN $13 THEN $11 ELSE LEAST(booked_unit, $11) END,
			staff2_id=$14
			WHERE id=$1`, l.ID, staffID, chosen, resID, p.start, waitFrom, waitTo, p.end, p.tidy, raw, unit, levelID, asks, staff2); err != nil {
			return err
		}
		if err := insertBusy(ctx, tx, b.ID, l.ID, p.busy, bk.force); err != nil {
			return err
		}
	}
	// room fees follow the rooms (G5): the same kind costs what it did; a
	// room the store moved the guest to costs no more, and nothing when free
	if err := a.followRoomFees(ctx, tx, b, s.ID, moves, actor); err != nil {
		return err
	}
	// a booked table's estimate follows its new time and table (G6, K5)
	if err := replanTimed(ctx, tx, b, s.ID); err != nil {
		return err
	}
	if err := spanTimes(ctx, tx, b, s.ID); err != nil {
		return err
	}
	if whole {
		if err := a.remindLater(ctx, tx, b, s.ID, *in.Start); err != nil {
			return err
		}
	}
	if err := a.pushLineStaff(ctx, tx, s.ID, "moved", ids); err != nil {
		return err
	}
	if err := moneyEvent(ctx, tx, "service_moved", 0, actor); err != nil {
		return err
	}
	// K6: a guest who moves it gets the promotion of the new day; a move by
	// the store keeps what they had, or a better one
	pol, drop := storeMovePolicy, false
	if customer {
		pol, drop = bookPolicy, true
	} else if s.Status != SvcPending && s.Status != SvcBooked {
		pol = svcPolicy
	}
	_, err = repriceService(ctx, tx, b, s.ID, pol, drop)
	return err
}

// followRoomFees puts each room fee line on the room its guest now has.
func (a *App) followRoomFees(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, moves map[int64]LineMove, actor Actor) error {
	lines, err := loadLiveLines(ctx, tx, orderID)
	if err != nil {
		return err
	}
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	fees := map[int64]int64{}
	for _, k := range kinds {
		for _, r := range k.Resources {
			fees[r.ID] = r.fee(k)
		}
	}
	// the rooms the guests hold now, by guest (the line holding each room)
	holds := map[int]*liveLine{}
	for _, l := range lines {
		if l.Kind == ItemService && l.ResID != nil {
			var has bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_busy WHERE order_item_id=$1 AND resource_id IS NOT NULL)`,
				l.ID).Scan(&has); err != nil {
				return err
			}
			if has && holds[l.Guest] == nil {
				holds[l.Guest] = l
			}
		}
	}
	// asked: the guests who asked for the room they now have; only their fee is
	// today's, everyone else's costs no more than it did (review 5b80f72 B13-4)
	asked := map[int]bool{}
	for _, l := range lines {
		if m, ok := moves[l.ID]; ok && m.Reprice && m.ResourceID != 0 {
			asked[l.Guest] = true
		}
	}
	for _, l := range lines {
		if l.Kind != ItemFee || l.TimedID != nil {
			continue
		}
		h := holds[l.Guest]
		if h == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE id=$1`, l.ID); err != nil {
				return err
			}
			continue
		}
		now := fees[*h.ResID]
		unit := l.Unit
		if asked[l.Guest] {
			unit = now
		} else if now < unit {
			unit = now
		}
		if unit == 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE id=$1`, l.ID); err != nil {
				return err
			}
			continue
		}
		var kindID *int64
		for _, k := range kinds {
			for _, r := range k.Resources {
				if r.ID == *h.ResID {
					id := k.ID
					kindID = &id
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET resource_id=$2, resource_kind_id=$3, unit_price=$4, line_total=$4::bigint * qty,
			booked_unit = CASE WHEN booked_unit IS NULL THEN NULL WHEN $5 THEN $4 ELSE LEAST(booked_unit, $4) END WHERE id=$1`,
			l.ID, h.ResID, kindID, unit, asked[l.Guest]); err != nil {
			return err
		}
	}
	// a guest who asked for a room that costs, and has none on the bill yet
	if len(asked) > 0 {
		for g, h := range holds {
			has := slices.ContainsFunc(lines, func(l *liveLine) bool { return l.Kind == ItemFee && l.TimedID == nil && l.Guest == g })
			if !asked[g] || has || fees[*h.ResID] == 0 {
				continue
			}
			for _, k := range kinds {
				for i := range k.Resources {
					r := &k.Resources[i]
					if r.ID != *h.ResID {
						continue
					}
					fid, err := feeItem(ctx, tx, b.ID)
					if err != nil {
						return err
					}
					ql := roomFeeLine(k, r, r.fee(k))
					rid, kid := r.ID, k.ID
					if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en,
						unit_price, qty, line_total, options, note, needs_prep, prep_status, line_kind, guest_no, resource_id, resource_kind_id)
						VALUES ($1,$2,$3,$4,$5,$6,$7,1,$7,'[]','',false,'ready','fee',$8,$9,$10)`, orderID, b.ID, h.BatchID, fid,
						ql.Name, ql.NameEn, ql.UnitPrice, g, rid, kid); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// loadBookSkipping is loadBook leaving out the lines being placed again.
func loadBookSkipping(ctx context.Context, q Querier, b *Branch, from, to time.Time, lines []int64) (*bookBook, error) {
	bk, err := loadBook(ctx, q, b, from, to, 0)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT COALESCE(staff_id, 0), COALESCE(resource_id, 0), lower(during), upper(during)
		FROM service_busy WHERE order_item_id = ANY($1)`, lines)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var drop []busySpan
	for rows.Next() {
		var s busySpan
		if err := rows.Scan(&s.staff, &s.res, &s.from, &s.to); err != nil {
			return nil, err
		}
		drop = append(drop, s)
	}
	bk.busy = slices.DeleteFunc(bk.busy, func(x busySpan) bool {
		return slices.ContainsFunc(drop, func(d busySpan) bool {
			return d.staff == x.staff && d.res == x.res && d.from.Equal(x.from) && d.to.Equal(x.to)
		})
	})
	return bk, rows.Err()
}

// MoveService moves an order or changes its people and rooms (staff).
func (a *App) MoveService(ctx context.Context, orderID int64, in MoveInput, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if in.ExpectedVersion != 0 && in.ExpectedVersion != s.Version {
			return ErrVersion
		}
		if s.ClassID != nil {
			return errClassNoMove
		}
		switch s.Status {
		case SvcPending, SvcBooked:
		case SvcArrived, SvcInService, SvcToPay:
			if in.Start != nil {
				return errServiceState("the guest is here; change the services one by one")
			}
		default:
			return errServiceState("this order is closed")
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if err := a.moveOrder(ctx, tx, b, s, in, false, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, s.ID, actor, "service.moved", map[string]any{"start": in.Start, "lines": in.Lines,
			"forced": in.Force}); err != nil {
			return err
		}
		if s.Status == SvcPending || s.Status == SvcBooked {
			if err := a.notifyCustomer(ctx, tx, s.ID, "svc_changed"); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// changeOpen says the guest may still change or cancel the booking themselves.
func changeOpen(b *Branch, s *lockedService) bool {
	if s.ClassID != nil {
		return (s.Status == SvcPending || s.Status == SvcBooked) && time.Now().Before(s.StartsAt)
	}
	return (s.Status == SvcPending || s.Status == SvcBooked) &&
		time.Now().Add(time.Duration(b.booking().ChangeMin)*time.Minute).Before(s.StartsAt)
}

var errChangeClosed = Err(http.StatusConflict, "CHANGE_CLOSED", "it is too late to change this booking here; please contact the store")

var errMovedEnough = Err(http.StatusConflict, "MOVED_ENOUGH", "this booking was moved several times; please contact the store to move it again")

// CustomerMoveService is a guest moving their own booking (token = the order's).
func (a *App) CustomerMoveService(ctx context.Context, token string, start time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		s, err := lockService(ctx, tx, id)
		if err != nil {
			return err
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if s.ClassID != nil {
			return errClassNoMove
		}
		if !changeOpen(b, s) {
			return errChangeClosed
		}
		if err := checkCustomerTime(b, start, s.ServiceType == "home"); err != nil {
			return err
		}
		// every move reaches the people on it: a few, then the store does it
		// (docs/SECURITY_REVIEW_NEW_MODULES.md R4)
		var moves int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='service.moved'
			AND detail->>'by' = 'customer'`, s.ID).Scan(&moves); err != nil {
			return err
		}
		if moves >= customerMovesPerOrder {
			return errMovedEnough
		}
		if err := a.moveOrder(ctx, tx, b, s, MoveInput{Start: &start}, true, Actor{Type: "customer"}); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, s.ID, Actor{Type: "customer"}, "service.moved", map[string]any{"start": start, "by": "customer"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// ---- cancelling, missing, confirming ----

// cancelService closes an order that will not happen: its people and rooms
// are free again, what it took from stock comes back, and it never counts as
// a sale (K7).
func (a *App) cancelService(ctx context.Context, tx pgx.Tx, s *lockedService, status, by, reason string, actor Actor) error {
	if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE order_item_id IN (SELECT id FROM order_items WHERE order_id=$1)`, s.ID); err != nil {
		return err
	}
	if err := releaseCoupons(ctx, tx, s.ID); err != nil {
		return err
	}
	if err := releasePromotion(ctx, tx, s.ID); err != nil {
		return err
	}
	if err := cancelSegs(ctx, tx, s.ID); err != nil {
		return err
	}
	// goods sold on it since the guest came in go back on the shelf, like a
	// cancelled goods order's (KC6; codex review 08d6ec0 M03)
	if err := stockGiveBackOrder(ctx, tx, s.ID, actor); err != nil {
		return err
	}
	// What the order was paid from the customer's balance goes back, all of
	// it, as a cancelled goods order's does (closeOrder; W4: a closed order
	// keeps nothing paid from a balance). It stayed taken, on an order that
	// would never happen (review 5b80f72 B13-1).
	if err := giveCreditBack(ctx, tx, s.ID, math.MaxInt64, actor, "service order "+status); err != nil {
		return err
	}
	noShow := "NULL"
	if status == SvcNoShow {
		noShow = "now()"
	}
	// a cancelled order to every list of sales (K7)
	if _, err := tx.Exec(ctx, `UPDATE orders SET service_status=$2, acceptance_status='cancelled', cancel_by=$3, cancel_reason=$4,
		no_show_at=`+noShow+`, closed_at=now(), version=version+1, updated_at=now() WHERE id=$1`, s.ID, status, by, reason); err != nil {
		return err
	}
	if err := audit(ctx, tx, s.BranchID, s.ID, actor, "service."+status, map[string]any{"by": by, "reason": reason}); err != nil {
		return err
	}
	// a class seat given up or missed: late, a use of the card, the waitlist (§5.11)
	if s.ClassID != nil {
		return a.seatClosed(ctx, tx, s, status, by, actor)
	}
	return nil
}

// CancelService cancels a booking for the store: by is "customer" when the
// guest said they will not come (not a missed booking), "store" otherwise.
func (a *App) CancelService(ctx context.Context, orderID int64, by, reason string, actor Actor) error {
	if by != "customer" {
		by = "store"
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return ErrValidation("the reason is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		switch s.Status {
		case SvcPending, SvcBooked, SvcArrived:
		default:
			return errServiceState("only a booking not yet served can be cancelled")
		}
		var started bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items WHERE order_id=$1 AND svc_status <> 'waiting')`,
			s.ID).Scan(&started); err != nil {
			return err
		}
		if started {
			return errServiceState("a service has started")
		}
		if err := a.cancelService(ctx, tx, s, SvcCancelled, by, reason, actor); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, s.ID, "svc_cancelled"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// CustomerCancelService is a guest cancelling their own booking in time.
func (a *App) CustomerCancelService(ctx context.Context, token, reason string) error {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return ErrValidation("the reason is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		s, err := lockService(ctx, tx, id)
		if err != nil {
			return err
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if !changeOpen(b, s) {
			return errChangeClosed
		}
		if err := a.cancelService(ctx, tx, s, SvcCancelled, "customer", reason, Actor{Type: "customer"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// NoShowService marks a guest who did not come (15 minutes after the start).
func (a *App) NoShowService(ctx context.Context, orderID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Status != SvcBooked && s.Status != SvcPending {
			return errServiceState("only a booking the guest has not come for")
		}
		if time.Now().Before(s.StartsAt.Add(15 * time.Minute)) {
			return Err(http.StatusConflict, "TOO_EARLY", "a guest is missed 15 minutes after the start")
		}
		if err := a.cancelService(ctx, tx, s, SvcNoShow, "", "", actor); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// UndoNoShow takes a "did not come" back within a day (the guest was late):
// the booking is on again, its times kept even where they clash now.
func (a *App) UndoNoShow(ctx context.Context, orderID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		var at *time.Time
		if err := tx.QueryRow(ctx, `SELECT no_show_at FROM orders WHERE id=$1`, s.ID).Scan(&at); err != nil {
			return err
		}
		if s.Status != SvcNoShow || at == nil || time.Since(*at) > 24*time.Hour {
			return errServiceState("only a missed booking of the last 24 hours")
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if s.ClassID != nil {
			if err := a.seatBack(ctx, tx, s, actor); err != nil {
				return err
			}
		} else if err := a.retake(ctx, tx, b, s.ID); err != nil {
			return err
		}
		// a booked table is booked again (it never started)
		if _, err := tx.Exec(ctx, `UPDATE timed_sessions SET state='planned' WHERE order_id=$1 AND state='cancelled'`, s.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='booked', acceptance_status='accepted', no_show_at=NULL, closed_at=NULL,
			version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, s.ID, actor, "service.no_show_undone", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// retake writes again what an order's lines take, as they are (forced: the
// time is gone or someone may have it now).
func (a *App) retake(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64) error {
	lines, err := loadLiveLines(ctx, tx, orderID)
	if err != nil {
		return err
	}
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	tidy := map[int64]int{}
	for _, k := range kinds {
		for _, r := range k.Resources {
			tidy[r.ID] = k.TidyMin
		}
	}
	way, err := orderWay(ctx, tx, b, orderID)
	if err != nil {
		return err
	}
	seenRoom := map[int64]bool{}
	for _, l := range lines {
		if l.Kind != ItemService || l.Starts == nil {
			continue
		}
		var spans []busySpan
		// both people of a service that takes two (review 5b80f72 B14-11)
		for _, who := range []*int64{l.StaffID, l.Staff2ID} {
			if who == nil {
				continue
			}
			if way > 0 {
				back := *l.Ends
				if l.Tidy != nil {
					back = laterOf(back, *l.Tidy)
				}
				spans = append(spans, busySpan{staff: *who, from: l.Starts.Add(-way), to: *l.Starts, kind: "trip"},
					busySpan{staff: *who, from: back, to: back.Add(way), kind: "trip"})
			}
			if l.WaitFrom != nil {
				spans = append(spans, busySpan{staff: *who, from: *l.Starts, to: *l.WaitFrom, kind: "do"},
					busySpan{staff: *who, from: *l.WaitTo, to: *l.Ends, kind: "do"})
			} else {
				spans = append(spans, busySpan{staff: *who, from: *l.Starts, to: *l.Ends, kind: "do"})
			}
			if l.Tidy != nil && l.Tidy.After(*l.Ends) {
				spans = append(spans, busySpan{staff: *who, from: *l.Ends, to: *l.Tidy, kind: "tidy"})
			}
		}
		if l.ResID != nil && !seenRoom[*l.ResID] {
			seenRoom[*l.ResID] = true
			end := *l.Ends
			for _, x := range lines {
				if x.Kind == ItemService && x.ResID != nil && *x.ResID == *l.ResID && x.Ends != nil {
					end = laterOf(end, *x.Ends)
				}
			}
			spans = append(spans, busySpan{res: *l.ResID, from: *l.Starts, to: end, kind: "stay"})
			if t := tidy[*l.ResID]; t > 0 {
				spans = append(spans, busySpan{res: *l.ResID, from: end, to: end.Add(time.Duration(t) * time.Minute), kind: "tidy"})
			}
		}
		if err := insertBusy(ctx, tx, b.ID, l.ID, spans, true); err != nil {
			return err
		}
	}
	return nil
}

// ConfirmService confirms a booking that waited for the store, or turns it
// down (ok false, with a reason).
func (a *App) ConfirmService(ctx context.Context, orderID int64, ok bool, reason string, actor Actor) error {
	// as long as a cancel's reason (review 5b80f72 B13-13)
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return ErrValidation("the reason is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Status != SvcPending {
			return errServiceState("this booking is not waiting for the store")
		}
		if !ok {
			if err := a.cancelService(ctx, tx, s, SvcCancelled, "store", reason, actor); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, s.ID, "svc_cancelled"); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='booked', version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, s.ID, actor, "service.confirmed", nil); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, s.ID, "svc_confirmed"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// TrustGuest lets a guest who missed bookings book online again without the
// store confirming (§7.5).
func (a *App) TrustGuest(ctx context.Context, branchID int64, phone string, actor Actor) error {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return ErrValidation("phone is required")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO booking_trust (branch_id, phone, trusted_by) VALUES ($1,$2,$3)
			ON CONFLICT (branch_id, phone) DO UPDATE SET trusted_at=now(), trusted_by=EXCLUDED.trusted_by`, branchID, phone, by); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "service.guest_trusted", map[string]any{"phone": phone})
	})
}

// ---- at the store ----

// checkIn makes a booked order "here": each line booked ahead costs the
// lower of its quote and today's price (K5), and the promotion is the
// better of what it had and what runs now (K6).
func (a *App) checkIn(ctx context.Context, tx pgx.Tx, b *Branch, s *lockedService, actor Actor) error {
	lines, err := loadLiveLines(ctx, tx, s.ID)
	if err != nil {
		return err
	}
	items, err := loadItems(ctx, tx, b.ID, false)
	if err != nil {
		return err
	}
	byID := map[int64]*Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	staff, err := loadStaff(ctx, tx, b.ID, true)
	if err != nil {
		return err
	}
	byStaff := map[int64]*ServiceStaff{}
	for _, x := range staff {
		byStaff[x.ID] = x
	}
	levels, err := loadLevels(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	lv := map[int64]StaffLevel{}
	for _, l := range levels {
		lv[l.ID] = l
	}
	kinds, err := loadResourceKinds(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	fees := map[int64]int64{}
	for _, k := range kinds {
		for _, r := range k.Resources {
			fees[r.ID] = r.fee(k)
		}
	}
	set := b.booking()
	for _, l := range lines {
		if l.BookedUnit == nil {
			continue
		}
		var now int64
		var opts []LineOption
		switch l.Kind {
		case ItemService:
			it := byID[l.ItemID]
			if it == nil || it.Kind != ItemService {
				continue
			}
			ql, _, err := priceLines(ctx, tx, b.ID, "visit", []QuoteLineInput{{ItemID: l.ItemID, Qty: l.Qty, OptionIDs: l.optionIDs(),
				repeat: true}})
			if err != nil {
				continue // not sold as booked any more: the quote stands
			}
			q := ql[0]
			// the level and the fee for asking the line carries, whether the
			// person was asked for or the store put them there keeping the
			// lower level (BK2): the estimate and the bill are the same
			// (review 5b80f72 B13-5)
			if l.StaffID != nil {
				var lvl, ch *LineOption
				if l.systemDelta(sysLevel) != 0 {
					lvl = levelOption(it, byStaff[*l.StaffID], lv)
				}
				if l.systemDelta(sysChosen) != 0 {
					ch = chosenOption(it, set)
				}
				withSystem(&q, lvl, ch)
			}
			now, opts = q.UnitPrice, q.Options
		case ItemFee:
			if l.ResID == nil || l.TimedID != nil {
				continue
			}
			now, opts = fees[*l.ResID], l.Options
		default:
			continue
		}
		if now >= *l.BookedUnit || now >= l.Unit {
			continue
		}
		raw, _ := json.Marshal(opts)
		if _, err := tx.Exec(ctx, `UPDATE order_items SET unit_price=$2, line_total=$2::bigint * qty, options=$3 WHERE id=$1`,
			l.ID, now, raw); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='arrived', checked_in_at=now(), version=version+1,
		updated_at=now() WHERE id=$1`, s.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE class_seats SET status='attended', changed_at=now() WHERE order_id=$1 AND status='booked'`,
		s.ID); err != nil {
		return err
	}
	// a seat a meetup booked: checked in there too, with its coupon (docs/MEETUP_DESIGN.md HZ47, HZ51)
	if err := a.classMeetupArrived(ctx, tx, s.ID); err != nil {
		return err
	}
	if err := moneyEvent(ctx, tx, "service_arrived", 0, actor); err != nil {
		return err
	}
	// a booked table's time starts (G6)
	if err := startTimed(ctx, tx, b, s.ID, actor); err != nil {
		return err
	}
	if _, err := repriceService(ctx, tx, b, s.ID, svcPolicy, false); err != nil {
		return err
	}
	s.Status = SvcArrived
	return audit(ctx, tx, b.ID, s.ID, actor, "service.arrived", nil)
}

// ArriveService checks a guest in.
func (a *App) ArriveService(ctx context.Context, orderID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Status != SvcBooked && s.Status != SvcPending {
			return errServiceState("only a booking can be checked in")
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if err := a.checkIn(ctx, tx, b, s, actor); err != nil {
			return err
		}
		if err := a.pushLineStaff(ctx, tx, s.ID, "arrived", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// shrinkBusy frees what a line took after now (it ended early): the doing
// and the stay end now, the tidying moves up to now.
func shrinkBusy(ctx context.Context, tx pgx.Tx, lineIDs []int64, kinds []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE order_item_id = ANY($1) AND kind = ANY($2) AND kind <> 'tidy'
		AND lower(during) >= now()`, lineIDs, kinds); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE service_busy SET during = tstzrange(lower(during), now())
		WHERE order_item_id = ANY($1) AND kind = ANY($2) AND kind <> 'tidy' AND upper(during) > now()`, lineIDs, kinds); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE service_busy SET during = tstzrange(now(), now() + (upper(during) - lower(during)))
		WHERE order_item_id = ANY($1) AND kind = 'tidy' AND lower(during) > now()
		AND ((staff_id IS NOT NULL AND 'do' = ANY($2)) OR (resource_id IS NOT NULL AND 'stay' = ANY($2)))`, lineIDs, kinds)
	return err
}

// LineAction starts ("start", 上钟) or finishes ("finish", 下钟) a service
// line. A booked guest is checked in on the first start. staffUser, when
// not 0, is the person doing it from the work app: only their own lines.
func (a *App) LineAction(ctx context.Context, orderID, lineID int64, action string, staffUser int64, actor Actor) error {
	if action != "start" && action != "finish" {
		return ErrValidation("start or finish")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return a.lineAction(ctx, tx, s, lineID, action, staffUser, actor)
	})
}

// lineAction is LineAction on an order already locked.
func (a *App) lineAction(ctx context.Context, tx pgx.Tx, s *lockedService, lineID int64, action string, staffUser int64, actor Actor) error {
	var status *string
	var staffID *int64
	if err := tx.QueryRow(ctx, `SELECT svc_status, staff_id FROM order_items WHERE id=$1 AND order_id=$2
		AND line_kind='service' AND prep_status <> 'cancelled'`, lineID, s.ID).Scan(&status, &staffID); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if staffUser != 0 {
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_staff WHERE id=$1 AND user_id=$2)`,
			staffID, staffUser).Scan(&mine); err != nil {
			return err
		}
		if !mine {
			return Err(http.StatusForbidden, "NOT_YOUR_LINE", "this is someone else's service")
		}
	}
	b, err := readBranch(ctx, tx, s.BranchID)
	if err != nil {
		return err
	}
	switch s.Status {
	case SvcPending, SvcBooked:
		if action == "finish" {
			return errServiceState("the guest is not here yet")
		}
		if err := a.checkIn(ctx, tx, b, s, actor); err != nil {
			return err
		}
	case SvcArrived, SvcInService, SvcToPay:
	default:
		return errServiceState("this order is closed")
	}
	if action == "start" {
		if *status != LineWaiting {
			return errServiceState("this service has started")
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='in_service', started_at=now() WHERE id=$1`, lineID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='in_service', version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
	} else {
		if *status == LineDone {
			return errServiceState("this service is done")
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='done', started_at=COALESCE(started_at, LEAST(starts_at, now())),
			finished_at=now() WHERE id=$1`, lineID); err != nil {
			return err
		}
		if err := shrinkBusy(ctx, tx, []int64{lineID}, []string{"do"}); err != nil {
			return err
		}
		// all done: the bill is next
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status = CASE WHEN NOT EXISTS (SELECT 1 FROM order_items
			WHERE order_id=$1 AND line_kind='service' AND prep_status <> 'cancelled' AND svc_status <> 'done') THEN 'to_pay'
			ELSE 'in_service' END, version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
	}
	if err := audit(ctx, tx, b.ID, s.ID, actor, "service.line_"+action, map[string]any{"line": lineID}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
}

// ToPayService marks an order ready for the bill (去结账) without every
// line ticked off.
func (a *App) ToPayService(ctx context.Context, orderID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Status != SvcArrived && s.Status != SvcInService {
			return errServiceState("the guest is not being served")
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='to_pay', version=version+1, updated_at=now() WHERE id=$1`, s.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// ---- adding at the store (加项目、加钟、卖商品) ----

// ServiceAddInput is what staff add to an order the guest is at the store for.
type ServiceAddInput struct {
	// Services are more services, from when the guest's last one ends (or now).
	Services []ServiceLineInput `json:"services"`
	// Extend adds a service (加钟) right after line ExtendLine, by the same
	// person in the same room.
	ExtendLine int64 `json:"extend_line"`
	ExtendItem int64 `json:"extend_item"`
	// Goods are things sold over the counter.
	Goods []QuoteLineInput `json:"goods"`
	Force bool             `json:"force"`
	// ExpectedVersion is the order's version the page shows.
	ExpectedVersion int `json:"expected_version"`
}

// AddToService adds to an order whose guest is here: a new batch at today's
// prices (K5 holds for what was booked only).
func (a *App) AddToService(ctx context.Context, orderID int64, in ServiceAddInput, actor Actor) error {
	if len(in.Services) == 0 && in.ExtendItem == 0 && len(in.Goods) == 0 {
		return ErrValidation("nothing to add")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if in.ExpectedVersion != 0 && in.ExpectedVersion != s.Version {
			return ErrVersion
		}
		switch s.Status {
		case SvcArrived, SvcInService, SvcToPay:
		default:
			return errServiceState("add things once the guest is here")
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		lines, err := loadLiveLines(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		now := time.Now().Truncate(time.Minute)
		var add []svcLine
		forced := in.Force
		var bk *bookBook
		if len(in.Services) > 0 || in.ExtendItem != 0 {
			if bk, err = loadBook(ctx, tx, b, now.Add(-24*time.Hour), now.Add(48*time.Hour), 0); err != nil {
				return err
			}
			bk.force = in.Force
			// at a home: whoever is added is someone who goes to homes, already
			// there; the way back moves after what is added
			if s.ServiceType == "home" {
				bk.home = true
				if err := dropWayBack(ctx, tx, s.ID, bk); err != nil {
					return err
				}
			}
		}
		if in.ExtendItem != 0 {
			var x *liveLine
			for _, l := range lines {
				if l.ID == in.ExtendLine && l.Kind == ItemService {
					x = l
				}
			}
			if x == nil || x.Ends == nil {
				return ErrValidation("extend one of the order's services")
			}
			from := *x.Ends
			if x.FinishedAt != nil {
				from = laterOf(*x.FinishedAt, now)
			}
			// the line's tidying moves after the extension
			if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE order_item_id=$1 AND kind='tidy'`, x.ID); err != nil {
				return err
			}
			bk.busy = slices.DeleteFunc(bk.busy, func(sp busySpan) bool {
				return sp.kind == "tidy" && ((x.StaffID != nil && sp.staff == *x.StaffID) || (x.ResID != nil && sp.res == *x.ResID)) &&
					!sp.from.Before(*x.Ends) && sp.from.Before(x.Ends.Add(time.Minute))
			})
			si := ServiceLineInput{Guest: x.Guest, GuestName: x.GuestName, ItemID: in.ExtendItem}
			if x.StaffID != nil {
				si.StaffID = *x.StaffID
			}
			if x.ResID != nil {
				si.ResourceID = *x.ResID
			}
			if err := bk.checkLines([]ServiceLineInput{si}); err != nil {
				return err
			}
			p, ok := bk.plan(from, []ServiceLineInput{si})
			if !ok {
				return errNoTime
			}
			keepBusy(p)
			sl, err := pricePlan(ctx, tx, b, bk, p, "", false)
			if err != nil {
				return err
			}
			// G3: an extension is by the same person, counted as asked for,
			// at the extension's own price (its level's, when it has one) with
			// no fee for asking; the room it stays in is not charged again
			for i := range sl {
				if sl[i].kind != ItemService {
					continue
				}
				keep := []LineOption{}
				for _, o := range sl[i].Options {
					if o.System != sysChosen {
						keep = append(keep, o)
					} else {
						sl[i].UnitPrice -= o.PriceDelta
					}
				}
				sl[i].Options = keep
				sl[i].LineTotal = sl[i].UnitPrice * int64(sl[i].Qty)
				p[0].chosen = []bool{true}
				ext := x.ID
				sl[i].extends = &ext
				add = append(add, sl[i])
			}
		}
		if len(in.Services) > 0 {
			// each guest's new services follow what they have
			start := now
			for _, l := range lines {
				if l.Kind == ItemService && l.Ends != nil && (l.Status == nil || *l.Status != LineDone) {
					start = laterOf(start, *l.Ends)
				}
			}
			if err := bk.checkLines(in.Services); err != nil {
				return err
			}
			// a table charged by the time is timed from the moment it is added
			// (startTimed below), so it takes the table from then, beside the
			// tables the order has, and at any hour, as one opened at the
			// tables page: not after the guest's first table's hour, which
			// near closing or midnight was refused (G6; review 5b80f72 B14-7)
			var tables, rest []ServiceLineInput
			for _, l := range in.Services {
				if bk.items[l.ItemID].Service.BookShape == ShapeTimed {
					tables = append(tables, l)
				} else {
					rest = append(rest, l)
				}
			}
			bk.anyHour = true
			for _, set := range []struct {
				at    time.Time
				lines []ServiceLineInput
			}{{time.Now(), tables}, {start, rest}} {
				if len(set.lines) == 0 {
					continue
				}
				p, ok := bk.plan(set.at, set.lines)
				if !ok {
					return errNoTime
				}
				keepBusy(p)
				for _, x := range p {
					bk.busy = append(bk.busy, x.busy...)
				}
				sl, err := pricePlan(ctx, tx, b, bk, p, "", false)
				if err != nil {
					return err
				}
				add = append(add, sl...)
			}
		}
		if len(in.Goods) > 0 {
			// only goods are sold this way: a service or a class here would be
			// a goods line with no one, no time and nothing kept busy (review
			// 5b80f72 B13-3)
			ids := make([]int64, 0, len(in.Goods))
			for _, g := range in.Goods {
				ids = append(ids, g.ItemID)
			}
			var other bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items WHERE id = ANY($1) AND kind <> 'goods')`,
				ids).Scan(&other); err != nil {
				return err
			}
			if other {
				return Err(http.StatusUnprocessableEntity, "NOT_GOODS", "a service is added as a service, not as goods")
			}
			ql, _, err := priceLines(ctx, tx, b.ID, "visit", in.Goods)
			if err != nil {
				return err
			}
			for _, q := range ql {
				add = append(add, svcLine{QuoteLine: q, kind: ItemGoods})
			}
		}
		for _, l := range add {
			if l.kind == ItemGoods {
				continue
			}
			if it := bk.items[l.ItemID]; l.kind == ItemService && (it == nil || it.Kind != ItemService) {
				return errNoSuchService
			}
		}
		var placedBy *int64
		if actor.ID != 0 {
			placedBy = &actor.ID
		}
		var batchID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq, source, placed_by)
			VALUES ($1, (SELECT COALESCE(max(seq), 0) + 1 FROM order_batches WHERE order_id=$1), 'staff', $2) RETURNING id`,
			s.ID, placedBy).Scan(&batchID); err != nil {
			return err
		}
		ids, err := insertSvcLines(ctx, tx, b, s.ID, batchID, add, forced, false, actor)
		if err != nil {
			return err
		}
		if err := stockSell(ctx, tx, batchID, actor, false); err != nil {
			return err
		}
		if bk != nil && bk.home {
			if err := wayBack(ctx, tx, b, s.ID, forced); err != nil {
				return err
			}
		}
		// a table added to the order starts its time now
		if err := startTimed(ctx, tx, b, s.ID, actor); err != nil {
			return err
		}
		for i, l := range add {
			if l.extends != nil {
				if _, err := tx.Exec(ctx, `UPDATE order_items SET extends_id=$2, staff_chosen=true WHERE id=$1`, ids[i], *l.extends); err != nil {
					return err
				}
			}
		}
		services := slices.ContainsFunc(add, func(l svcLine) bool { return l.kind == ItemService })
		if services && s.Status == SvcToPay {
			if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='in_service' WHERE id=$1`, s.ID); err != nil {
				return err
			}
		}
		if err := spanTimes(ctx, tx, b, s.ID); err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "service_add", batchID, actor); err != nil {
			return err
		}
		t, err := repriceService(ctx, tx, b, s.ID, svcPolicy, false)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, s.ID, actor, "service.added", map[string]any{"lines": len(add), "extend": in.ExtendLine,
			"total": t.Total, "forced": forced}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: s.ID})
	})
}

// ---- the bill ----

// ServiceCheckout is the bill as the desk shows it before payment: the
// guest's coupons that can be used on it, and the amounts with them.
type ServiceCheckout struct {
	Totals  Totals          `json:"totals"`
	Coupons []CouponChoice  `json:"coupons"`
	Applied []AppliedCoupon `json:"applied"`
	// Packs are the guest's cards that can pay for the order's service lines
	// (BK6), a line at a time.
	Packs []PackChoice `json:"packs"`
}

// ServicePayInput is the payment of a service order: CloseInput as a
// table's, and the guest's coupons to use (K3, K7: taken only now).
type ServicePayInput struct {
	CloseInput
	CouponIDs []int64 `json:"coupon_ids"`
	// Packs are the guest's cards paying for service lines (BK6): a card pays
	// the base part of its line, and the rest is paid as usual.
	Packs []PackUseInput `json:"packs"`
	// Tips are given on top of the bill (G8), paid like the bill unless
	// TipPayType says how.
	Tips         []TipInput `json:"tips"`
	TipPayType   string     `json:"tip_pay_type"`
	TipChannelID int64      `json:"tip_pay_channel_id"`
}

// withCoupons prices the order with the guest's coupons ids: those of them
// that can be used on it, one of each kind.
func withCoupons(ctx context.Context, q Querier, b *Branch, orderID int64, ids []int64) (*orderMoney, *priced, *couponPick, error) {
	m, err := loadMoney(ctx, q, orderID)
	if err != nil {
		return nil, nil, nil, err
	}
	m.Coupons = slices.DeleteFunc(m.Coupons, func(c orderCoupon) bool { return c.CouponID != nil })
	p, _, err := m.reprice(ctx, q, b, nil, svcPolicy(m))
	if err != nil {
		return nil, nil, nil, err
	}
	own, err := ownSiteOrder(ctx, q, orderID)
	if err != nil {
		return nil, nil, nil, err
	}
	wallet, err := walletFor(ctx, q, m.Phone, b, m.BrandID, own)
	if err != nil {
		return nil, nil, nil, err
	}
	var dish int64
	for _, d := range p.dishDiscounts() {
		dish += d.Amount
	}
	pick, err := pickCoupons(wallet, ids, false, m.ServiceType, m.sum()-dish, m.DeliveryFee, Discount{Goods: p.Totals.PromotionDiscount})
	if err != nil {
		return nil, nil, nil, err
	}
	m.Coupons = append(m.Coupons, pick.used()...)
	if len(pick.applied) > 0 || pick.platform != nil {
		if p, _, err = m.reprice(ctx, q, b, nil, svcPolicy(m)); err != nil {
			return nil, nil, nil, err
		}
	}
	return m, p, pick, nil
}

// PreviewServiceCheckout is the bill with coupons ids and the discount at
// checkout (nil for none), before payment: the amount PayService takes.
func (a *App) PreviewServiceCheckout(ctx context.Context, orderID int64, ids []int64, adj *Adjust) (*ServiceCheckout, error) {
	var b *Branch
	var branchID int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1 AND kind='service'`, orderID).Scan(&branchID); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if err := noTimerRunning(ctx, a.DB, orderID); err != nil {
		return nil, err
	}
	m, p, pick, err := withCoupons(ctx, a.DB, b, orderID, ids)
	if err != nil {
		return nil, err
	}
	out := &ServiceCheckout{Totals: p.Totals, Coupons: pick.choices, Applied: []AppliedCoupon{}}
	if out.Packs, err = packChoices(ctx, a.DB, orderID); err != nil {
		return nil, err
	}
	if !adj.empty() {
		if err := adj.validate(); err != nil {
			return nil, err
		}
		// as PayService reads it back once the coupons are saved
		m.Promo, m.PromoAmount, m.Coupons = p.Promo, p.Totals.PromotionDiscount, p.Coupons
		adjusted, err := m.withAdjust(*adj)
		if err != nil {
			return nil, err
		}
		out.Totals = adjusted.Totals
	}
	for _, c := range p.Coupons {
		if c.CouponID != nil && c.Amount > 0 {
			out.Applied = append(out.Applied, AppliedCoupon{ID: *c.CouponID, Kind: c.Kind, Name: c.Name, NameEn: c.NameEn,
				Amount: c.Amount, FundedBy: c.FundedBy})
		}
	}
	return out, nil
}

// PayService takes the payment of a service order, like a table's bill
// (dinein.go CloseTable): coupons, the discount at checkout, the store
// balance, cash, card or online. The promotion's use and the coupons are
// taken now (K7). Lines nobody ticked off are taken as done at the times
// they were booked for.
func (a *App) PayService(ctx context.Context, orderID int64, in ServicePayInput, actor Actor) error {
	in.PayMethod = strings.TrimSpace(in.PayMethod)
	if len(in.Note) > 200 || len([]rune(in.PayMethod)) > 20 {
		return ErrValidation("note too long")
	}
	promoGone := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Status == SvcDone {
			return nil // paid already: nothing twice
		}
		switch s.Status {
		case SvcArrived, SvcInService, SvcToPay:
		default:
			return errServiceState("check the guest in first")
		}
		if err := noTimerRunning(ctx, tx, s.ID); err != nil {
			return err
		}
		if in.ExpectedManifest == 0 || in.ExpectedManifest != s.ManifestVersion {
			return ErrVersion
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "close", 0, actor); err != nil {
			return err
		}
		// the guest's coupons (K3), taken now
		if len(in.CouponIDs) > 0 {
			_, p, _, err := withCoupons(ctx, tx, b, s.ID, in.CouponIDs)
			if err != nil {
				return err
			}
			if err := saveMoney(ctx, tx, b, s.ID, p, false); err != nil {
				return err
			}
			for _, c := range p.Coupons {
				if c.CouponID == nil {
					continue
				}
				tag, err := tx.Exec(ctx, `UPDATE customer_coupons SET status='used', order_id=$2, used_at=now()
					WHERE id=$1 AND status='unused' AND expires_at > now()
						AND customer_id = (SELECT id FROM customers WHERE phone=$3)`, *c.CouponID, s.ID, s.Phone)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return Err(http.StatusConflict, "VERSION_CONFLICT", "a coupon is no longer available")
				}
			}
		}
		var total int64
		if err := tx.QueryRow(ctx, `SELECT total FROM orders WHERE id=$1`, s.ID).Scan(&total); err != nil {
			return err
		}
		var adjusted *priced
		if !in.Adjust.empty() {
			if err := in.Adjust.validate(); err != nil {
				return err
			}
			m, err := loadMoney(ctx, tx, s.ID)
			if err != nil {
				return err
			}
			if adjusted, err = m.withAdjust(*in.Adjust); err != nil {
				return err
			}
			total = adjusted.Totals.Total
		}
		if in.ExpectedTotal != nil && *in.ExpectedTotal != total {
			return ErrVersion
		}
		// the guest's cards pay first (BK6); a store balance used before
		// gives back what they now pay
		packPaid, err := usePacks(ctx, tx, s.ID, total, in.Packs, actor)
		if err != nil {
			return err
		}
		var fromCredit int64
		if err := tx.QueryRow(ctx, `SELECT credit_paid FROM orders WHERE id=$1`, s.ID).Scan(&fromCredit); err != nil {
			return err
		}
		if packPaid > 0 && fromCredit+packPaid > total {
			if err := giveCreditBack(ctx, tx, s.ID, fromCredit+packPaid-total, actor, "a card paid part of the bill"); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT credit_paid FROM orders WHERE id=$1`, s.ID).Scan(&fromCredit); err != nil {
				return err
			}
		}
		fromCredit = min(fromCredit, total-packPaid)
		due := total - fromCredit - packPaid
		var channel *int64
		if due == 0 && fromCredit+packPaid > 0 {
			in.PayType, in.PayMethod, in.AmountReceived = "credit", "", 0
		} else if in.PayType != "" {
			ch, name, err := resolvePay(ctx, tx, s.BranchID, PayInput{Type: in.PayType, ChannelID: in.PayChannelID})
			if err != nil {
				return err
			}
			channel, in.PayMethod = ch, name
			if in.PayType != "cash" {
				in.AmountReceived = due
			}
		}
		// tips on top of the bill (G8), paid like the bill unless said otherwise
		var tipNames map[int64]string
		var tipSum, cashTips int64
		var tipChannel *int64
		var tipType, tipMethod string
		if len(in.Tips) > 0 {
			if tipNames, tipSum, err = checkTips(ctx, tx, s.BranchID, in.Tips, total); err != nil {
				return err
			}
			tipCh := in.TipChannelID
			tipType = in.TipPayType
			if tipType == "" {
				tipType, tipCh = in.PayType, in.PayChannelID
			}
			if tipType != "cash" && tipType != "card" && tipType != "online" {
				return ErrValidation("say how the tip was paid: cash, card or online")
			}
			if tipChannel, tipMethod, err = resolvePay(ctx, tx, s.BranchID, PayInput{Type: tipType, ChannelID: tipCh}); err != nil {
				return err
			}
			if tipType == "cash" && in.PayType == "cash" {
				cashTips = tipSum
			}
		}
		// the bill's cash taken to the smallest unit of the country (LQ4);
		// the tips are as given
		cashOff, err := counterCash(ctx, tx, s.ID, due, in.PayType)
		if err != nil {
			return err
		}
		if in.AmountReceived < due-cashOff+cashTips {
			return ErrValidation("the amount received is less than the bill")
		}
		// what was handed over for the bill: the change is worked out from it
		in.AmountReceived -= cashTips
		var promoID, discount int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(promotion_id, 0),
			COALESCE((SELECT sum(d.amount) FROM order_discounts d WHERE d.order_id = o.id AND d.kind = 'promotion'), o.discount)
			FROM orders o WHERE o.id=$1`, s.ID).Scan(&promoID, &discount); err != nil {
			return err
		}
		if promoID != 0 {
			// the promotion the order holds counts now (K7), on its own terms
			// even if the store stopped it since the booking (K6)
			if err := claimPromotionAs(ctx, tx, s.BranchID, promoID, s.ID, s.Phone, discount, true); err != nil {
				if isCode(err, "QUOTE_CHANGED") {
					promoGone = true
				}
				return err
			}
		}
		if adjusted != nil {
			if err := saveMoney(ctx, tx, b, s.ID, adjusted, false); err != nil {
				return err
			}
			if err := writeAdjusted(ctx, tx, s.ID, adjusted.Totals, in.Adjust.Reason, actor); err != nil {
				return err
			}
			if err := audit(ctx, tx, s.BranchID, s.ID, actor, "order.adjusted", map[string]any{"adjust": in.Adjust,
				"total_after": total, "staff_discount": adjusted.Totals.StaffDiscount, "round_off": adjusted.Totals.RoundOff}); err != nil {
				return err
			}
		}
		// the cash rounded now it is taken, after the discount (LQ5)
		if cashOff != 0 {
			if _, err := takeCash(ctx, tx, s.ID, due, actor); err != nil {
				return err
			}
			total -= cashOff
		}
		// what nobody ticked off was done as booked
		if _, err := tx.Exec(ctx, `UPDATE order_items SET svc_status='done', started_at=COALESCE(started_at, LEAST(starts_at, now())),
			finished_at=COALESCE(finished_at, LEAST(ends_at, now())) WHERE order_id=$1 AND line_kind='service' AND svc_status <> 'done'`, s.ID); err != nil {
			return err
		}
		// what the services used (耗材) is taken now, never holding up the bill
		if err := stockServices(ctx, tx, s.ID, actor); err != nil {
			return err
		}
		var lineIDs []int64
		rows, err := tx.Query(ctx, `SELECT id FROM order_items WHERE order_id=$1`, s.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			lineIDs = append(lineIDs, id)
		}
		rows.Close()
		if err := shrinkBusy(ctx, tx, lineIDs, []string{"do", "stay"}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET service_status='done', payment_status='paid', amount_received=$2,
			payment_note=$3, pay_method=$4, pay_type=$5, pay_channel_id=$6, completed_at=now(), paid_at=now(),
			version=version+1, updated_at=now() WHERE id=$1`, s.ID, in.AmountReceived, in.Note, in.PayMethod, in.PayType, channel); err != nil {
			return err
		}
		if err := saveTips(ctx, tx, s.ID, s.BranchID, b.Currency, in.Tips, tipNames, tipType, tipMethod, tipChannel, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, s.ID, actor, "service.paid", map[string]any{"total": total, "received": in.AmountReceived,
			"pay_type": in.PayType, "pay_method": in.PayMethod, "coupons": in.CouponIDs, "packs": in.Packs, "pack_paid": packPaid,
			"tips": tipSum, "tip_pay_type": tipType}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, s.ID, "svc_done"); err != nil {
			return err
		}
		// completed: the platform's coupon goes into the merchant's balance
		// (W70) and the platform's fee is booked (FW6), last
		if err := booksOnCompletion(ctx, tx, s.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
	if promoGone {
		// the promotion's last use went elsewhere: the bill is priced again
		// without it, and the desk confirms the new amount
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			s, err := lockService(ctx, tx, orderID)
			if err != nil {
				return err
			}
			b, err := readBranch(ctx, tx, s.BranchID)
			if err != nil {
				return err
			}
			if _, err := repriceService(ctx, tx, b, s.ID, bookPolicy, true); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
		}); err != nil {
			return err
		}
		return ErrD(http.StatusConflict, "VERSION_CONFLICT", "the promotion's quota ran out; the bill was priced again",
			map[string]any{"reason": "promotion_used_up"})
	}
	return err
}
