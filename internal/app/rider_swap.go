package app

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 配送途中换骑手 (docs/RIDER_SWAP_DESIGN.md), batch 1: a rider whose vehicle
// broke down or who had an accident on the way says so once for all the
// orders they carry (§4.1, Q1); the store sees it at once and is reminded
// (§4.2, Q9); the desk sends another rider to take the bags over on the
// road, or has them brought back to the store (§4.3, Q2–Q5, Q11); the new
// rider types the last 3 digits of each bag's ticket and the order is
// theirs from that moment, its change with it (§4.4, JJ3); the rider who
// broke down is out of the queue until they say it is fixed or are back
// (§4.5, Q8); the customer is told once (§4.6, Q6). No order's money
// changes (JJ1): the orders keep their amounts, what is to take at the door
// and how they were paid; only who carries the bag, the change and the cash
// taken at the door move with it (JJ2–JJ4).

const (
	// SwapRemindMin and SwapRemindMax bound how often the store is reminded
	// of a breakdown nobody was sent to (Q9).
	SwapRemindMin, SwapRemindMax = 3, 30
	// swapNearM: riders on the road this close to the meeting point can
	// come (Q3), swapNearMax of them at most.
	swapNearM   = 2000
	swapNearMax = 3
	// swapHandMinutes: handing the bags over takes this long (§4.3).
	swapHandMinutes = 2
	// swapKmh: how fast a rider goes, as the crow flies (as expectBack).
	swapKmh = 20.0
	// troubleFixAge: the phone's position is taken as where it happened
	// when it is no older than this.
	troubleFixAge = 10 * time.Minute
	// swapShownFor: a new rider's take-over stays on their phone this long
	// after it ended (taken, missed, called off).
	swapShownFor = 30 * time.Minute
)

// TroubleKinds: the vehicle broke down, an accident (someone hurt too),
// something else (said in words); TroubleFoods: how the food is.
var (
	TroubleKinds = []string{"vehicle", "accident", "other"}
	TroubleFoods = []string{"ok", "damaged", "unknown"}
)

var errNotOnRoad = Err(http.StatusConflict, "NOT_ON_THE_ROAD", "no order of the rider is on the way: nothing to hand over")

// TroubleInput is a breakdown as the rider (or the store for them) says it:
// what happened, how the food is and where (the phone's position, or a
// point on the map, and words).
type TroubleInput struct {
	Kind      string   `json:"kind"`
	Note      string   `json:"note"`
	Food      string   `json:"food"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
	Accuracy  *float32 `json:"accuracy"`
	PlaceNote string   `json:"place_note"`
}

func (in *TroubleInput) clean() error {
	in.Kind, in.Note, in.Food, in.PlaceNote = strings.TrimSpace(in.Kind), strings.TrimSpace(in.Note), strings.TrimSpace(in.Food),
		strings.TrimSpace(in.PlaceNote)
	if !slices.Contains(TroubleKinds, in.Kind) {
		return ErrValidation("kind is vehicle, accident or other")
	}
	if in.Food == "" {
		in.Food = "ok"
	}
	if !slices.Contains(TroubleFoods, in.Food) {
		return ErrValidation("food is ok, damaged or unknown")
	}
	if in.Kind == "other" && in.Note == "" {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say what happened", map[string]any{"field": "note"})
	}
	if len([]rune(in.Note)) > 200 || len([]rune(in.PlaceNote)) > 200 {
		return ErrValidation("at most 200 characters")
	}
	if (in.Lat == nil) != (in.Lng == nil) {
		return ErrValidation("lat and lng go together")
	}
	if in.Lat != nil && !goodPoint(*in.Lat, *in.Lng) {
		return ErrValidation("invalid coordinates")
	}
	return nil
}

func goodPoint(lat, lng float64) bool {
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 && (lat != 0 || lng != 0)
}

// RiderTrouble is a breakdown as the desk and the rider see it.
type RiderTrouble struct {
	ID         int64  `json:"id"`
	BranchID   int64  `json:"branch_id"`
	RiderID    int64  `json:"rider_id"`
	RiderName  string `json:"rider_name"`
	RiderPhone string `json:"rider_phone"`
	Kind       string `json:"kind"`
	Note       string `json:"note"`
	Food       string `json:"food"`
	// where it happened: the phone's position then (LocatedAt, Accuracy) or
	// a point the store put on the map, and the words said of it
	Lat        *float64   `json:"lat"`
	Lng        *float64   `json:"lng"`
	LocatedAt  *time.Time `json:"located_at"`
	Accuracy   *float32   `json:"accuracy"`
	PlaceNote  string     `json:"place_note"`
	ByStaff    bool       `json:"by_staff"`
	ReportedBy string     `json:"reported_by"`
	ReportedAt time.Time  `json:"reported_at"`
	Status     string     `json:"status"`
	ArrangedAt *time.Time `json:"arranged_at"`
	EndedAt    *time.Time `json:"ended_at"`
	// RemindAt: nobody sent yet, when the store is reminded next (Q9)
	RemindAt *time.Time `json:"remind_at,omitempty"`
	// where the rider's phone is now, and its battery
	NowLat  *float64   `json:"now_lat"`
	NowLng  *float64   `json:"now_lng"`
	NowAt   *time.Time `json:"now_at"`
	Battery *int16     `json:"battery"`
	// Carried: the orders still on the rider's hands that can change hands
	// (on the way, not at the door); Swaps: each order's latest change of
	// rider since the breakdown
	Carried    []int64    `json:"carried"`
	Swaps      []SwapLine `json:"swaps"`
	StorePhone string     `json:"store_phone,omitempty"`
	// Timezone is the store's: the rider's phone shows its times in it
	Timezone string `json:"timezone"`
}

// SwapLine is one order's change of rider on the road.
type SwapLine struct {
	ID        int64  `json:"id"`
	TroubleID int64  `json:"trouble_id"`
	BranchID  int64  `json:"branch_id"`
	OrderID   int64  `json:"order_id"`
	PublicNo  string `json:"public_no"`
	// Tail: the last 3 digits of the order number, for the rider who hands
	// the bag over; NoHead: the number without them, for the one who takes
	// it and checks them on the ticket (docs/HANDOFF_CHECK_DESIGN.md Q7)
	Tail        string `json:"tail,omitempty"`
	NoHead      string `json:"no_head,omitempty"`
	Bags        int    `json:"bags"`
	Address     string `json:"address,omitempty"`
	FromRiderID int64  `json:"from_rider_id"`
	FromName    string `json:"from_name"`
	FromPhone   string `json:"from_phone,omitempty"`
	ToRiderID   int64  `json:"to_rider_id"`
	ToName      string `json:"to_name"`
	ToPhone     string `json:"to_phone,omitempty"`
	Mode        string `json:"mode"`
	Status      string `json:"status"`
	// the meeting point, and where the rider who broke down is now
	MeetLat  *float64   `json:"meet_lat"`
	MeetLng  *float64   `json:"meet_lng"`
	MeetNote string     `json:"meet_note"`
	FromLat  *float64   `json:"from_lat,omitempty"`
	FromLng  *float64   `json:"from_lng,omitempty"`
	FromAt   *time.Time `json:"from_at,omitempty"`
	// when the new rider should be there and at the door, how much later
	// than promised
	EtaMeet     *time.Time `json:"eta_meet"`
	EtaDrop     *time.Time `json:"eta_drop"`
	LateMinutes int        `json:"late_minutes"`
	// FloatWith: the order's change goes with the bag; Float how much of it
	// (JJ3). FromStore: the new rider set off from the store.
	FloatWith    bool       `json:"float_with"`
	Float        int64      `json:"float"`
	FromStore    bool       `json:"from_store"`
	CheckOn      bool       `json:"check_on"`
	ToldCustomer bool       `json:"told_customer"`
	ArrangedBy   string     `json:"arranged_by,omitempty"`
	ArrangedAt   time.Time  `json:"arranged_at"`
	TakenAt      *time.Time `json:"taken_at"`
	TakenM       *int       `json:"taken_m,omitempty"`
	EndedAt      *time.Time `json:"ended_at"`
	EndNote      string     `json:"end_note,omitempty"`
	LostAt       *time.Time `json:"lost_at,omitempty"`
	// Kind: the breakdown's (vehicle, accident, other)
	Kind string `json:"kind"`
	// Timezone is the store's, for the times on the riders' phones
	Timezone string `json:"timezone,omitempty"`
	// Currency is the order's: the money Float is in. The riders' cards
	// took it from another order the rider carried or held cash for, and a
	// free rider sent to a store of another money read "₱20" of RM20
	// (review 21f1e0c F03-5).
	Currency string `json:"currency,omitempty"`
	// RemakeOld: made again at the store (JJ6), what the rider does with
	// the portion they carry (bring, toss); WasteNo: the waste it is on
	RemakeOld string `json:"remake_old,omitempty"`
	WasteNo   string `json:"waste_no,omitempty"`
}

// ForCustomer leaves of a change of rider what the customer is told (§4.6):
// that it happens, who comes and when it should be there.
func (s *SwapLine) ForCustomer() {
	*s = SwapLine{Mode: s.Mode, Status: s.Status, ToName: s.ToName, EtaDrop: s.EtaDrop, LateMinutes: s.LateMinutes,
		TakenAt: s.TakenAt, ArrangedAt: s.ArrangedAt, Kind: s.Kind}
}

const swapCols = `s.id, s.trouble_id, s.branch_id, s.order_id, o.public_no, o.order_no, COALESCE(o.bags, 0),
	trim(o.address_line || ' ' || o.address_unit),
	s.from_rider_id, COALESCE(fu.display_name, ''), COALESCE(fu.phone, ''),
	COALESCE(s.to_rider_id, 0), COALESCE(tu.display_name, ''), COALESCE(tu.phone, ''), s.mode, s.status,
	s.meet_lat, s.meet_lng, s.meet_note, fr.lat, fr.lng, fr.located_at,
	s.eta_meet, s.eta_drop, s.late_minutes, s.float_with,
	COALESCE((SELECT f.amount FROM rider_floats f WHERE f.order_id = s.order_id
		AND f.rider_id = CASE WHEN s.status = 'done' AND s.mode = 'meet' AND f.moved_from = s.from_rider_id THEN s.to_rider_id ELSE s.from_rider_id END
		AND (f.status = 'out' OR f.moved_from = s.from_rider_id) ORDER BY f.id DESC LIMIT 1), 0),
	s.from_store, feature_on(b.id, 'handoff_check') AND o.kind = 'goods', s.told_customer, COALESCE(au.display_name, ''), s.arranged_at,
	s.taken_at, s.taken_m, s.ended_at, s.end_note, s.lost_at, tr.kind, b.timezone, s.remake_old,
	(SELECT d.seq FROM stock_docs d WHERE d.swap_id = s.id), o.currency`

const swapFrom = `FROM rider_swaps s JOIN orders o ON o.id = s.order_id JOIN branches b ON b.id = s.branch_id
	JOIN rider_troubles tr ON tr.id = s.trouble_id
	LEFT JOIN users fu ON fu.id = s.from_rider_id LEFT JOIN users tu ON tu.id = s.to_rider_id
	LEFT JOIN users au ON au.id = s.arranged_by LEFT JOIN rider_status fr ON fr.user_id = s.from_rider_id`

func querySwaps(ctx context.Context, q Querier, where string, args ...any) ([]SwapLine, error) {
	rows, err := q.Query(ctx, `SELECT `+swapCols+` `+swapFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (SwapLine, error) {
		var s SwapLine
		var no string
		var waste *int
		err := r.Scan(&s.ID, &s.TroubleID, &s.BranchID, &s.OrderID, &s.PublicNo, &no, &s.Bags, &s.Address, &s.FromRiderID, &s.FromName, &s.FromPhone,
			&s.ToRiderID, &s.ToName, &s.ToPhone, &s.Mode, &s.Status, &s.MeetLat, &s.MeetLng, &s.MeetNote, &s.FromLat, &s.FromLng,
			&s.FromAt, &s.EtaMeet, &s.EtaDrop, &s.LateMinutes, &s.FloatWith, &s.Float, &s.FromStore, &s.CheckOn, &s.ToldCustomer,
			&s.ArrangedBy, &s.ArrangedAt, &s.TakenAt, &s.TakenM, &s.EndedAt, &s.EndNote, &s.LostAt, &s.Kind, &s.Timezone, &s.RemakeOld, &waste,
			&s.Currency)
		if waste != nil {
			s.WasteNo = docNo("waste", *waste)
		}
		s.Tail = noTail(no)
		if len(no) > 3 {
			s.NoHead = no[:len(no)-3]
		}
		if !s.FloatWith {
			s.Float = 0
		}
		if staffContactsOff(ctx) {
			s.FromPhone, s.ToPhone = "", ""
		}
		return s, err
	})
}

const troubleCols = `t.id, t.branch_id, t.rider_id, COALESCE(u.display_name, ''), COALESCE(u.phone, ''), t.kind, t.note, t.food,
	t.lat, t.lng, t.located_at, t.accuracy, t.place_note, t.by_staff, COALESCE(rb.display_name, ''), t.reported_at, t.status,
	t.arranged_at, t.ended_at,
	CASE WHEN t.status = 'open' THEN t.reported_at + make_interval(mins => b.swap_remind_minutes
		* (1 + floor(extract(epoch FROM now() - t.reported_at) / 60 / b.swap_remind_minutes))::int) END,
	rs.lat, rs.lng, rs.located_at, rs.battery, b.phone, b.timezone`

func queryTroubles(ctx context.Context, q Querier, where string, args ...any) ([]*RiderTrouble, error) {
	rows, err := q.Query(ctx, `SELECT `+troubleCols+` FROM rider_troubles t JOIN branches b ON b.id = t.branch_id
		LEFT JOIN users u ON u.id = t.rider_id LEFT JOIN users rb ON rb.id = t.reported_by
		LEFT JOIN rider_status rs ON rs.user_id = t.rider_id WHERE `+where+` ORDER BY t.reported_at, t.id`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*RiderTrouble, error) {
		t := &RiderTrouble{Carried: []int64{}, Swaps: []SwapLine{}}
		err := r.Scan(&t.ID, &t.BranchID, &t.RiderID, &t.RiderName, &t.RiderPhone, &t.Kind, &t.Note, &t.Food, &t.Lat, &t.Lng,
			&t.LocatedAt, &t.Accuracy, &t.PlaceNote, &t.ByStaff, &t.ReportedBy, &t.ReportedAt, &t.Status, &t.ArrangedAt, &t.EndedAt,
			&t.RemindAt, &t.NowLat, &t.NowLng, &t.NowAt, &t.Battery, &t.StorePhone, &t.Timezone)
		if staffContactsOff(ctx) {
			t.RiderPhone = ""
		}
		return t, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, len(out))
	for i, t := range out {
		ids[i] = t.ID
		if t.Carried, err = troubleOrders(ctx, q, t.BranchID, t.RiderID); err != nil {
			return nil, err
		}
	}
	// each order's latest change of rider of the breakdown
	swaps, err := querySwaps(ctx, q, `s.trouble_id = ANY($1) AND s.id IN (SELECT max(x.id) FROM rider_swaps x
		WHERE x.trouble_id = ANY($1) GROUP BY x.trouble_id, x.order_id) ORDER BY s.order_id`, ids)
	if err != nil {
		return nil, err
	}
	for _, s := range swaps {
		for _, t := range out {
			if t.ID == s.TroubleID {
				t.Swaps = append(t.Swaps, s)
			}
		}
	}
	return out, nil
}

// troubleOrders are the orders a rider carries for the branch that can
// change hands: on the way, not at the customer's door (§4.10).
func troubleOrders(ctx context.Context, q Querier, branchID, riderID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT t.order_id FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
		WHERE t.branch_id = $1 AND t.rider_id = $2 AND t.status = 'picked_up' AND o.fulfillment_status = 'out_for_delivery'
		ORDER BY t.order_id`, branchID, riderID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if out == nil {
		out = []int64{}
	}
	return out, err
}

func (a *App) troubleView(ctx context.Context, id int64) (*RiderTrouble, error) {
	ts, err := queryTroubles(ctx, a.DB, `t.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 {
		return nil, ErrNotFound
	}
	return ts[0], nil
}

// BranchTroubles are the breakdowns of the branch's riders not dealt with:
// the rider is not back in the queue yet.
func branchTroubles(ctx context.Context, q Querier, branchID int64) ([]*RiderTrouble, error) {
	return queryTroubles(ctx, q, `t.branch_id = $1 AND t.cleared_at IS NULL`, branchID)
}

// RiderOwnTrouble is the rider's own breakdown not dealt with, nil when none.
func (a *App) RiderOwnTrouble(ctx context.Context, riderID int64) (*RiderTrouble, error) {
	ts, err := queryTroubles(ctx, a.DB, `t.rider_id = $1 AND t.cleared_at IS NULL`, riderID)
	if err != nil || len(ts) == 0 {
		return nil, err
	}
	return ts[0], nil
}

// RiderTakeovers are the bags the rider is sent to take over (§4.4): on the
// way, and those that ended in the last swapShownFor.
func (a *App) RiderTakeovers(ctx context.Context, riderID int64) ([]SwapLine, error) {
	out, err := querySwaps(ctx, a.DB, `s.to_rider_id = $1 AND (s.status = 'going' OR s.ended_at > now() - make_interval(secs => $2))
		ORDER BY s.arranged_at, s.order_id`, riderID, swapShownFor.Seconds())
	if err != nil {
		return nil, err
	}
	for i := range out {
		// the new rider checks the digits on the ticket: they are not told
		// them, nor where it goes before they are right (then the order is
		// among their own, docs/RIDER_VERIFY_DESIGN.md §3.2)
		out[i].Tail = ""
		if out[i].CheckOn {
			out[i].Address = ""
		}
		if out[i].Status == "done" {
			out[i].FromLat, out[i].FromLng, out[i].FromAt = nil, nil, nil
		}
	}
	return out, nil
}

// ---- the rider says their vehicle broke down (§4.1) ----

// ReportTrouble is the rider's "车坏了 / 出事故": the orders they carry are
// marked, the store is told at once, the rider is out of the queue. Their
// orders and money stay as they are (JJ1). Told again before it is dealt
// with, the breakdown already told is the answer.
func (a *App) ReportTrouble(ctx context.Context, riderID int64, idemKey string, in TroubleInput) (*RiderTrouble, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var branchID int64
	err := a.DB.QueryRow(ctx, `SELECT t.branch_id FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
		WHERE t.rider_id = $1 AND t.status = 'picked_up' AND o.fulfillment_status = 'out_for_delivery'
		ORDER BY t.picked_up_at DESC NULLS LAST, t.id DESC LIMIT 1`, riderID).Scan(&branchID)
	if isNoRows(err) {
		// already told: the one not dealt with
		if t, err := a.RiderOwnTrouble(ctx, riderID); err != nil || (t != nil && (t.Status == "open" || t.Status == "arranged")) {
			return t, err
		}
		return nil, errNotOnRoad
	} else if err != nil {
		return nil, err
	}
	return a.reportTrouble(ctx, branchID, riderID, idemKey, in, Actor{Type: "rider", ID: riderID})
}

// StaffTrouble is the store telling a breakdown for its rider, who called
// (the phone flat, an accident): the same as the rider's (§4.2).
func (a *App) StaffTrouble(ctx context.Context, branchID, riderID int64, idemKey string, in TroubleInput, actor Actor) (*RiderTrouble, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	return a.reportTrouble(ctx, branchID, riderID, idemKey, in, actor)
}

func (a *App) reportTrouble(ctx context.Context, branchID, riderID int64, idemKey string, in TroubleInput, actor Actor) (*RiderTrouble, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("rider-trouble:%d:%d", branchID, riderID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &id); err != nil || replayed {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('rider_trouble:' || $1::bigint::text, 0))`, riderID); err != nil {
			return err
		}
		// the store tells it for its own rider: asked first, a rider of
		// another store (of another merchant) with a breakdown not dealt
		// with was answered with that store's breakdown, the rider's place,
		// the customers' addresses and the digits of the tickets (review
		// 21f1e0c B37-1)
		if actor.Type != "rider" {
			if err := storeRider(ctx, tx, branchID, riderID); err != nil {
				return err
			}
		}
		var cur, at int64
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status, branch_id FROM rider_troubles WHERE rider_id = $1 AND cleared_at IS NULL FOR UPDATE`, riderID).
			Scan(&cur, &status, &at)
		switch {
		case err == nil && (status == "open" || status == "arranged"):
			if at != branchID && actor.Type != "rider" {
				// a rider of two stores, broken down with the other's orders:
				// that store arranges it, and this one is not shown how
				return Err(http.StatusConflict, "TROUBLE_ELSEWHERE", "the rider told a breakdown at another store, which arranges it")
			}
			id = cur
			return idemSave(ctx, tx, scope, idemKey, id)
		case err == nil:
			// an earlier one dealt with and not cleared: this is another
			if err := clearTroubles(ctx, tx, riderID); err != nil {
				return err
			}
		case !isNoRows(err):
			return err
		}
		orders, err := troubleOrders(ctx, tx, branchID, riderID)
		if err != nil {
			return err
		}
		if len(orders) == 0 {
			return errNotOnRoad
		}
		lat, lng, acc := in.Lat, in.Lng, in.Accuracy
		var located *time.Time
		if lat != nil && actor.Type == "rider" {
			now := time.Now()
			located = &now
		}
		if lat == nil {
			// the phone's last position, when the rider's own and fresh, or
			// any the store has (it may say more on the map)
			var plat, plng *float64
			var pacc *float32
			var pat *time.Time
			err := tx.QueryRow(ctx, `SELECT lat, lng, accuracy, located_at FROM rider_status WHERE user_id = $1 AND on_duty`, riderID).
				Scan(&plat, &plng, &pacc, &pat)
			if err != nil && !isNoRows(err) {
				return err
			}
			if plat != nil && plng != nil && pat != nil && (actor.Type != "rider" || time.Since(*pat) <= troubleFixAge) {
				lat, lng, acc, located = plat, plng, pacc, pat
			}
		}
		if lat == nil && in.PlaceNote == "" {
			return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "no position: say where", map[string]any{"field": "place_note"})
		}
		if err := storeRider(ctx, tx, branchID, riderID); err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO rider_troubles (branch_id, rider_id, kind, note, food, lat, lng, located_at, accuracy,
				place_note, reported_by, by_staff) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
			branchID, riderID, in.Kind, in.Note, in.Food, lat, lng, located, acc, in.PlaceNote, by, actor.Type != "rider").Scan(&id); err != nil {
			return err
		}
		for _, oid := range orders {
			detail := map[string]any{"rider_id": riderID, "trouble_id": id, "kind": in.Kind, "food": in.Food, "note": in.Note,
				"place_note": in.PlaceNote, "located": lat != nil}
			if err := audit(ctx, tx, branchID, oid, actor, "rider.trouble", detail); err != nil {
				return err
			}
			if err := bump(ctx, tx, oid); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: oid, RiderIDs: []int64{riderID}}); err != nil {
				return err
			}
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.troubleView(ctx, id)
}

// storeRider: the rider has a rider's post at the store.
func storeRider(ctx context.Context, q Querier, branchID, riderID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts WHERE user_id=$1 AND branch_id=$2 AND kind='rider')`,
		riderID, branchID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// clearTroubles puts the rider back in the queue: their breakdowns dealt
// with are over (they said it is fixed, are back at the store, went off
// duty).
func clearTroubles(ctx context.Context, q Querier, riderID int64) error {
	_, err := q.Exec(ctx, `UPDATE rider_troubles SET cleared_at = now() WHERE rider_id = $1 AND cleared_at IS NULL
		AND status IN ('done', 'fixed')`, riderID)
	return err
}

// TroubleFixed is the rider's "修好了": before anyone took a bag over, the
// change of rider is called off and they go on with their orders (bags
// taken over stay with whoever took them); once every bag is handed over,
// they are back in the queue, last (§4.1, §4.5, Q8).
func (a *App) TroubleFixed(ctx context.Context, riderID int64, idemKey string) (*RiderTrouble, error) {
	// the breakdown not cleared yet, else the one cleared last: said again
	// with the key of the first time (the answer was lost on the way) it is
	// answered as the first time was, which troubleFixed looks up before
	// anything. Looked for among those not cleared only, the second send
	// was a 409 NO_TROUBLE on the rider's phone for a thing done (review
	// 21f1e0c B31+B32-8).
	var id, branchID int64
	err := a.DB.QueryRow(ctx, `SELECT id, branch_id FROM rider_troubles WHERE rider_id = $1
		ORDER BY (cleared_at IS NULL) DESC, cleared_at DESC, id DESC LIMIT 1`, riderID).Scan(&id, &branchID)
	if isNoRows(err) {
		return nil, Err(http.StatusConflict, "NO_TROUBLE", "nothing told to be fixed")
	} else if err != nil {
		return nil, err
	}
	return a.troubleFixed(ctx, branchID, riderID, idemKey, Actor{Type: "rider", ID: riderID})
}

// StaffTroubleFixed is the store's "车修好了" for its rider (§4.7).
func (a *App) StaffTroubleFixed(ctx context.Context, branchID, riderID int64, idemKey string, actor Actor) (*RiderTrouble, error) {
	return a.troubleFixed(ctx, branchID, riderID, idemKey, actor)
}

func (a *App) troubleFixed(ctx context.Context, branchID, riderID int64, idemKey string, actor Actor) (*RiderTrouble, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("rider-trouble-fixed:%d:%d", branchID, riderID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(nil), &id); err != nil || replayed {
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status FROM rider_troubles WHERE rider_id = $1 AND branch_id = $2 AND cleared_at IS NULL
			FOR UPDATE`, riderID, branchID).Scan(&id, &status)
		if isNoRows(err) {
			return Err(http.StatusConflict, "NO_TROUBLE", "nothing told to be fixed")
		} else if err != nil {
			return err
		}
		// the orders still on the way to a new rider: called off (§4.1)
		going, err := querySwaps(ctx, tx, `s.trouble_id = $1 AND s.status = 'going' ORDER BY s.order_id`, id)
		if err != nil {
			return err
		}
		for _, s := range going {
			if err := a.endSwapTx(ctx, tx, s, "cancelled", "fixed", actor); err != nil {
				return err
			}
		}
		if status == "open" || status == "arranged" {
			if _, err := tx.Exec(ctx, `UPDATE rider_troubles SET status = 'fixed', ended_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_troubles SET cleared_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "rider.trouble_fixed", map[string]any{"rider_id": riderID, "trouble_id": id,
			"was": status, "called_off": len(going)}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{riderID}}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	return a.troubleView(ctx, id)
}

// troubleSettle works out where a breakdown is after one of its orders
// changed: nothing left with the rider and nobody on the way, done; some
// left and nobody on the way, open again (the store sees it at once, a bag
// that was missed, a change of rider called off); someone on the way,
// arranged.
func troubleSettle(ctx context.Context, tx pgx.Tx, troubleID int64) error {
	var status string
	var branchID, riderID int64
	if err := tx.QueryRow(ctx, `SELECT status, branch_id, rider_id FROM rider_troubles WHERE id = $1 FOR UPDATE`, troubleID).
		Scan(&status, &branchID, &riderID); err != nil {
		return err
	}
	if status == "fixed" || status == "done" {
		return nil
	}
	var going int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM rider_swaps WHERE trouble_id = $1 AND status = 'going'`, troubleID).Scan(&going); err != nil {
		return err
	}
	carried, err := troubleOrders(ctx, tx, branchID, riderID)
	if err != nil {
		return err
	}
	now := "arranged"
	switch {
	case going == 0 && len(carried) == 0:
		now = "done"
		_, err = tx.Exec(ctx, `UPDATE rider_troubles SET status = 'done', ended_at = now() WHERE id = $1`, troubleID)
	case going == 0:
		now = "open"
		_, err = tx.Exec(ctx, `UPDATE rider_troubles SET status = 'open' WHERE id = $1`, troubleID)
	default:
		_, err = tx.Exec(ctx, `UPDATE rider_troubles SET status = 'arranged', arranged_at = COALESCE(arranged_at, now()) WHERE id = $1`, troubleID)
	}
	if err != nil || now == status || len(carried) == 0 {
		return err
	}
	// every order the rider still carries shows the breakdown, not only the
	// one that changed: the desk reads them all again
	return notify(ctx, tx, Event{BranchID: branchID})
}

// swapLeftTx is called when an order stops being on the road with its
// rider another way than by a change of rider: they brought it to the door
// after all, it could not be delivered, it was closed. A change of rider
// still going for it is called off (the new rider is told not to come, the
// change given them at the store is theirs to hand back, PS9), and the
// breakdowns of the rider who had it are worked out again: nothing left
// with them and nobody on the way, done. Before, both stayed as they were
// until someone tapped "fixed": the rider out of the queue, the card on the
// new rider's phone, their change not asked back (review 21f1e0c B37-2).
func (a *App) swapLeftTx(ctx context.Context, tx pgx.Tx, orderID, riderID int64, actor Actor) error {
	ss, err := querySwaps(ctx, tx, `s.order_id = $1 AND s.status = 'going'`, orderID)
	if err != nil {
		return err
	}
	var troubles []int64
	for _, s := range ss {
		if err := a.endSwapTx(ctx, tx, s, "cancelled", "left", actor); err != nil {
			return err
		}
		troubles = append(troubles, s.TroubleID)
	}
	if riderID != 0 {
		rows, err := tx.Query(ctx, `SELECT id FROM rider_troubles WHERE rider_id = $1 AND status IN ('open', 'arranged')`, riderID)
		if err != nil {
			return err
		}
		open, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		troubles = append(troubles, open...)
	}
	slices.Sort(troubles)
	for _, id := range slices.Compact(troubles) {
		if err := troubleSettle(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// ---- who can come, and when the orders get there (§4.3) ----

// SwapOptions is what the desk's "换骑手" sheet starts from.
type SwapOptions struct {
	Trouble *RiderTrouble `json:"trouble"`
	Store   *LatLng       `json:"store"`
	// Meet: the meeting point to start from, where it happened or where
	// the rider is now; nil when neither is known
	Meet    *LatLng       `json:"meet"`
	Orders  []SwapOrder   `json:"orders"`
	Waiting []SwapWaiting `json:"waiting"`
	Riders  []SwapRider   `json:"riders"`
	Now     time.Time     `json:"now"`
}

// SwapOrder is an order the rider who broke down carries: what is to take
// at the door, the change they hold for it, when it was promised.
type SwapOrder struct {
	OrderID  int64     `json:"order_id"`
	PublicNo string    `json:"public_no"`
	Address  string    `json:"address"`
	Lat      *float64  `json:"lat"`
	Lng      *float64  `json:"lng"`
	Due      int64     `json:"due"`
	Change   int64     `json:"change"`
	Promise  time.Time `json:"promise"`
	Bags     int       `json:"bags"`
	// Remake: the store can make it again (goods; not a parcel, JJ6)
	Remake bool `json:"remake"`
	// Going: a new rider is on the way for it already
	Going *SwapLine `json:"going,omitempty"`
}

// SwapWaiting is an order given to the rider they have not collected yet
// (Q11): given to the next rider with the rest, unless the desk says not.
type SwapWaiting struct {
	OrderID  int64  `json:"order_id"`
	PublicNo string `json:"public_no"`
	Address  string `json:"address"`
}

// SwapRider is a rider who can come: waiting at the store (Where "in", in
// the queue's order, Next the first) or on the road near the meeting point
// ("road"). MeetMinutes: how long to the meeting point; Drops: when each
// order would be at the door and how much later than promised; OwnLate:
// how much later the orders they carry get (on the road).
type SwapRider struct {
	RiderID     int64              `json:"rider_id"`
	Name        string             `json:"name"`
	Phone       string             `json:"phone"`
	Where       string             `json:"where"`
	Next        bool               `json:"next"`
	DistanceM   *int               `json:"distance_m"`
	MeetMinutes *int               `json:"meet_minutes"`
	Carrying    int                `json:"carrying"`
	Own         []SwapOwn          `json:"own"`
	OwnLate     int                `json:"own_late"`
	Drops       map[int64]SwapDrop `json:"drops"`
}

// SwapOwn is an order a rider on the road carries.
type SwapOwn struct {
	PublicNo string     `json:"public_no"`
	EtaDrop  *time.Time `json:"eta_drop"`
}

// SwapDrop is when an order would be at the door, how many minutes later
// than promised (0 not later).
type SwapDrop struct {
	At   *time.Time `json:"at"`
	Late int        `json:"late"`
}

// swapMinutes is how long riding m metres takes, whole minutes up.
func swapMinutes(m float64) int {
	return int(math.Ceil(m / (swapKmh * 1000 / 60)))
}

func lateBy(at time.Time, promise time.Time) int {
	if !at.After(promise) {
		return 0
	}
	return int(math.Ceil(at.Sub(promise).Minutes()))
}

// SwapOptions reads who can come for the rider's orders and when they
// would get there (§4.3, Q3). meet: a meeting point the desk moved to
// (nil: where it happened).
func (a *App) SwapOptions(ctx context.Context, branchID, riderID int64, meet *LatLng) (*SwapOptions, error) {
	ts, err := queryTroubles(ctx, a.DB, `t.branch_id = $1 AND t.rider_id = $2 AND t.cleared_at IS NULL`, branchID, riderID)
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 {
		return nil, Err(http.StatusConflict, "NO_TROUBLE", "the rider told no breakdown")
	}
	out := &SwapOptions{Trouble: ts[0], Orders: []SwapOrder{}, Waiting: []SwapWaiting{}, Riders: []SwapRider{}, Now: time.Now()}
	tr := out.Trouble
	switch {
	case meet != nil:
		out.Meet = meet
	case tr.Lat != nil:
		out.Meet = &LatLng{*tr.Lat, *tr.Lng}
	case tr.NowLat != nil && tr.NowLng != nil:
		out.Meet = &LatLng{*tr.NowLat, *tr.NowLng}
	}
	if err := swapOrders(ctx, a.DB, branchID, riderID, out); err != nil {
		return nil, err
	}
	queue, store, err := readRiderQueue(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.Store = store
	out.Riders, err = swapRiders(ctx, a.DB, branchID, riderID, queue, store, out.Meet, out.Orders, out.Now, swapNearMax)
	return out, err
}

func swapOrders(ctx context.Context, q Querier, branchID, riderID int64, out *SwapOptions) error {
	orders, err := queryOrders(ctx, q, `o.id IN (SELECT t.order_id FROM delivery_tasks t WHERE t.branch_id = $1 AND t.rider_id = $2
		AND t.status IN ('assigned', 'picked_up')) ORDER BY o.id`, branchID, riderID)
	if err != nil {
		return err
	}
	promise := map[int64]time.Time{}
	if err := rowsEach(ctx, q, `SELECT o.id, `+promiseSQL+` FROM orders o JOIN branches br ON br.id = o.branch_id
		LEFT JOIN delivery_zones z ON z.id = o.zone_id WHERE o.id IN (SELECT t.order_id FROM delivery_tasks t
		WHERE t.branch_id = $1 AND t.rider_id = $2 AND t.status = 'picked_up')`, []any{branchID, riderID}, func(r pgx.Rows) error {
		var id int64
		var at time.Time
		if err := r.Scan(&id, &at); err != nil {
			return err
		}
		promise[id] = at
		return nil
	}); err != nil {
		return err
	}
	going, err := querySwaps(ctx, q, `s.from_rider_id = $1 AND s.branch_id = $2 AND s.status = 'going'`, riderID, branchID)
	if err != nil {
		return err
	}
	for _, o := range orders {
		d := o.Delivery
		addr := strings.TrimSpace(o.AddressLine + " " + o.AddressUnit)
		switch {
		case d.Status == "assigned":
			out.Waiting = append(out.Waiting, SwapWaiting{OrderID: o.ID, PublicNo: o.PublicNo, Address: addr})
		case o.FulfillmentStatus == "out_for_delivery":
			so := SwapOrder{OrderID: o.ID, PublicNo: o.PublicNo, Address: addr, Lat: o.DestLat, Lng: o.DestLng,
				Due: boardDue(o), Change: d.Change, Promise: promise[o.ID], Remake: o.Kind == "goods"}
			if o.Bags != nil {
				so.Bags = *o.Bags
			}
			for i := range going {
				if going[i].OrderID == o.ID {
					so.Going = &going[i]
				}
			}
			out.Orders = append(out.Orders, so)
		}
	}
	return nil
}

// swapRiders lists the riders who can come (Q3): at the store, in the
// queue's order; on the road within swapNearM of the meeting point, the
// nearest swapNearMax. Off duty, broken down themselves, the rider who
// broke down: not.
func swapRiders(ctx context.Context, q Querier, branchID, riderID int64, queue []QueuedRider, store *LatLng, meet *LatLng,
	orders []SwapOrder, now time.Time, nearMax int) ([]SwapRider, error) {
	var in, road []SwapRider
	for _, r := range queue {
		if r.ID == riderID || r.State == "off" || r.State == "trouble" || r.State == "elsewhere" {
			continue
		}
		c := SwapRider{RiderID: r.ID, Name: r.DisplayName, Phone: r.Phone, Next: r.Next, Carrying: r.Carrying,
			Own: []SwapOwn{}, Drops: map[int64]SwapDrop{}}
		if staffContactsOff(ctx) {
			c.Phone = "" // no key reads a rider's number (review 1184f67 B37-3)
		}
		var from *LatLng
		switch {
		case r.State == "in":
			c.Where = "in"
			from = store
			if from == nil && r.Lat != nil && r.Lng != nil {
				from = &LatLng{*r.Lat, *r.Lng}
			}
		case (r.State == "out" || r.State == "away") && r.Lat != nil && r.Lng != nil:
			c.Where = "road"
			from = &LatLng{*r.Lat, *r.Lng}
		default:
			continue
		}
		if from != nil && meet != nil {
			m := metresBetween(*from, *meet)
			dm, mm := int(math.Round(m)), swapMinutes(m)
			c.DistanceM, c.MeetMinutes = &dm, &mm
		}
		if c.Where == "road" && (c.DistanceM == nil || *c.DistanceM > swapNearM) {
			continue
		}
		if c.MeetMinutes != nil {
			for _, o := range orders {
				if o.Lat == nil || o.Lng == nil {
					continue
				}
				at := now.Add(time.Duration(*c.MeetMinutes+swapHandMinutes+swapMinutes(metresBetween(*meet, LatLng{*o.Lat, *o.Lng}))) * time.Minute)
				c.Drops[o.OrderID] = SwapDrop{At: &at, Late: lateBy(at, o.Promise)}
			}
		}
		if c.Where == "road" {
			if err := swapOwn(ctx, q, branchID, &c, *from, meet, now); err != nil {
				return nil, err
			}
			road = append(road, c)
		} else {
			in = append(in, c)
		}
	}
	sort.SliceStable(road, func(i, j int) bool { return *road[i].DistanceM < *road[j].DistanceM })
	// nearMax: how many of those on the road are listed (0: all of them,
	// for the arrangement to find the one picked among)
	if nearMax > 0 && len(road) > nearMax {
		road = road[:nearMax]
	}
	out := append(in, road...)
	if out == nil {
		out = []SwapRider{}
	}
	return out, nil
}

// swapOwn reads the orders a rider on the road carries and how much later
// they get when the rider goes to the meeting point first (§4.3).
func swapOwn(ctx context.Context, q Querier, branchID int64, c *SwapRider, from LatLng, meet *LatLng, now time.Time) error {
	return rowsEach(ctx, q, `SELECT o.public_no, o.dest_lat, o.dest_lng FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
		WHERE t.rider_id = $1 AND t.branch_id = $2 AND t.status IN ('picked_up', 'arrived') ORDER BY t.picked_up_at, t.id`,
		[]any{c.RiderID, branchID}, func(r pgx.Rows) error {
			var no string
			var lat, lng *float64
			if err := r.Scan(&no, &lat, &lng); err != nil {
				return err
			}
			own := SwapOwn{PublicNo: no}
			if lat != nil && lng != nil {
				dest := LatLng{*lat, *lng}
				direct := swapMinutes(metresBetween(from, dest))
				at := now.Add(time.Duration(direct) * time.Minute)
				own.EtaDrop = &at
				if meet != nil {
					via := swapMinutes(metresBetween(from, *meet)) + swapHandMinutes + swapMinutes(metresBetween(*meet, dest))
					if late := via - direct; late > c.OwnLate {
						c.OwnLate = late
					}
				}
			}
			c.Own = append(c.Own, own)
			return nil
		})
}

// ---- the desk sends another rider (§4.3) ----

// SwapPlan is what the desk does with one order the rider who broke down
// carries: meet (RiderID takes the bag over at the meeting point,
// FloatWith its change goes with it, JJ3) or back (brought back to the
// store: a failed delivery for the vehicle, JJ5).
type SwapPlan struct {
	OrderID   int64  `json:"order_id"`
	Mode      string `json:"mode"`
	RiderID   int64  `json:"rider_id"`
	FloatWith bool   `json:"float_with"`
	// Old: an order made again (remake), what the rider does with the
	// portion they carry: bring it back (bring, the default) or throw it
	// away there (toss); wasted either way (JJ6)
	Old string `json:"old,omitempty"`
}

// SwapWaitPlan gives an order the rider had not collected yet to RiderID
// (an ordinary reassignment, Q11).
type SwapWaitPlan struct {
	OrderID int64 `json:"order_id"`
	RiderID int64 `json:"rider_id"`
}

// SwapArrange is the desk's "确认换骑手": the breakdown it was opened for,
// the meeting point, each order's plan, the orders not collected yet and
// whether the customers are told (Q6).
type SwapArrange struct {
	TroubleID int64          `json:"trouble_id"`
	MeetLat   *float64       `json:"meet_lat"`
	MeetLng   *float64       `json:"meet_lng"`
	MeetNote  string         `json:"meet_note"`
	Orders    []SwapPlan     `json:"orders"`
	Waiting   []SwapWaitPlan `json:"waiting"`
	Tell      bool           `json:"tell"`
}

func (in *SwapArrange) clean(riderID int64) error {
	in.MeetNote = strings.TrimSpace(in.MeetNote)
	if in.TroubleID == 0 {
		return ErrValidation("say which breakdown")
	}
	n := len(in.Orders) + len(in.Waiting)
	if n == 0 || n > dispatchBatchMax {
		return ErrValidation(fmt.Sprintf("pick 1 to %d orders", dispatchBatchMax))
	}
	if len([]rune(in.MeetNote)) > 200 {
		return ErrValidation("the meeting point's note must be at most 200 characters")
	}
	if (in.MeetLat == nil) != (in.MeetLng == nil) || (in.MeetLat != nil && !goodPoint(*in.MeetLat, *in.MeetLng)) {
		return ErrValidation("invalid meeting point")
	}
	seen := map[int64]bool{}
	meet := false
	for i := range in.Orders {
		p := &in.Orders[i]
		if p.Mode != "remake" && p.Old != "" {
			return ErrValidation("only an order made again says what happens to the portion the rider carries")
		}
		switch p.Mode {
		case "meet":
			if p.RiderID == 0 || p.RiderID == riderID {
				return ErrValidation("pick the rider who takes the bag over")
			}
			meet = true
		case "back":
			if p.RiderID != 0 {
				return ErrValidation("an order brought back goes to no rider")
			}
		case "remake":
			// made again at the store (JJ6): sent out again from there
			if p.RiderID != 0 {
				return ErrValidation("an order made again goes to no rider yet")
			}
			if p.Old == "" {
				p.Old = "bring"
			}
			if !slices.Contains(remakeOlds, p.Old) {
				return ErrValidation("the portion the rider carries is brought back or thrown away")
			}
		default:
			return ErrValidation("mode is meet, back or remake")
		}
		if seen[p.OrderID] {
			return ErrValidation("an order is picked twice")
		}
		seen[p.OrderID] = true
	}
	for _, w := range in.Waiting {
		if w.RiderID == 0 || w.RiderID == riderID {
			return ErrValidation("pick the rider the order goes to")
		}
		if seen[w.OrderID] {
			return ErrValidation("an order is picked twice")
		}
		seen[w.OrderID] = true
	}
	if meet && in.MeetLat == nil && in.MeetNote == "" {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say where they meet", map[string]any{"field": "meet_note"})
	}
	return nil
}

// ArrangeSwap sends other riders for the orders of the rider who broke
// down, in one transaction (§4.3): an order taken over on the road stays
// the rider's until the new rider takes its bag (TakeSwap); one brought
// back is a failed delivery at once (JJ5); one not collected yet is given
// to another rider (Q11); one made again goes back to the kitchen and its
// portion is wasted (JJ6, remakeTx). The new riders and the rider are told,
// and the customers when the desk says so. No order's money changes (JJ1); a new
// rider setting off from the store without the change going with the bag
// is given the order's change there (JJ3).
func (a *App) ArrangeSwap(ctx context.Context, branchID, riderID int64, idemKey string, in SwapArrange, actor Actor) (*RiderTrouble, error) {
	if err := in.clean(riderID); err != nil {
		return nil, err
	}
	type step struct {
		plan *SwapPlan
		wait *SwapWaitPlan
		id   int64
	}
	steps := []step{}
	for i := range in.Orders {
		steps = append(steps, step{plan: &in.Orders[i], id: in.Orders[i].OrderID})
	}
	for i := range in.Waiting {
		steps = append(steps, step{wait: &in.Waiting[i], id: in.Waiting[i].OrderID})
	}
	// one lock order for every desk (as BatchAssign)
	sort.Slice(steps, func(i, j int) bool { return steps[i].id < steps[j].id })
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rider-swap:%d:%d", branchID, riderID), idemKey, in, func() error {
			var status, kind, tz string
			err := tx.QueryRow(ctx, `SELECT t.status, t.kind, b.timezone FROM rider_troubles t JOIN branches b ON b.id = t.branch_id
				WHERE t.id = $1 AND t.branch_id = $2 AND t.rider_id = $3 AND t.cleared_at IS NULL FOR UPDATE OF t`,
				in.TroubleID, branchID, riderID).Scan(&status, &kind, &tz)
			if isNoRows(err) || status == "done" || status == "fixed" {
				return Err(http.StatusConflict, "TROUBLE_GONE", "the breakdown was dealt with meanwhile")
			} else if err != nil {
				return err
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = time.UTC
			}
			queue, store, err := readRiderQueue(ctx, tx, branchID)
			if err != nil {
				return err
			}
			var meet *LatLng
			if in.MeetLat != nil {
				meet = &LatLng{*in.MeetLat, *in.MeetLng}
			}
			// the riders who come, as the sheet showed them
			var arranged []SwapOrder
			opts := &SwapOptions{}
			if err := swapOrders(ctx, tx, branchID, riderID, opts); err != nil {
				return err
			}
			arranged = opts.Orders
			// every rider near enough, not only the nearest few the sheet
			// lists: the one picked may be the fourth nearest by now, and
			// was refused as far (RIDER_FAR) at 1.5 km (review 21f1e0c B37-10)
			cands, err := swapRiders(ctx, tx, branchID, riderID, queue, store, meet, arranged, time.Now(), 0)
			if err != nil {
				return err
			}
			byRider := map[int64]SwapRider{}
			for _, c := range cands {
				byRider[c.RiderID] = c
			}
			pushTo := map[int64][]string{}
			comingTo := map[int64]bool{}
			// the orders made again, and what the rider does with each one's portion
			remade := []string{}
			oldOf := map[string][]string{}
			for _, s := range steps {
				o, err := lockOrder(ctx, tx, s.id)
				if err != nil {
					return err
				}
				if o.BranchID != branchID {
					return ErrNotFound
				}
				var taskID, owner int64
				var tstatus, no string
				err = tx.QueryRow(ctx, `SELECT t.id, t.rider_id, t.status, o.public_no FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
					WHERE t.order_id = $1 FOR UPDATE OF t`, o.ID).Scan(&taskID, &owner, &tstatus, &no)
				if isNoRows(err) {
					return aboutOrder(errNotOnRoad, o.ID, "")
				} else if err != nil {
					return err
				}
				if s.wait != nil {
					if owner != riderID || tstatus != "assigned" {
						return aboutOrder(ErrInvalidState("the order is no longer waiting for the rider"), o.ID, no)
					}
					if _, err := a.assignTx(ctx, tx, o, s.wait.RiderID, nil, nil, actor, true); err != nil {
						return aboutOrder(err, o.ID, no)
					}
					continue
				}
				if owner != riderID || tstatus != "picked_up" || o.Fulfillment != "out_for_delivery" {
					return aboutOrder(errNotOnRoad, o.ID, no)
				}
				var open bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_swaps WHERE order_id = $1 AND status = 'going')`, o.ID).
					Scan(&open); err != nil {
					return err
				}
				if open {
					return aboutOrder(Err(http.StatusConflict, "SWAP_OPEN", "a rider is on the way for this order already"), o.ID, no)
				}
				p := s.plan
				if p.Mode == "remake" {
					// made again at the store (JJ6)
					if _, err := a.remakeTx(ctx, tx, o, riderID, &in, p, kind, loc, actor); err != nil {
						return aboutOrder(err, o.ID, no)
					}
					remade = append(remade, no)
					oldOf[p.Old] = append(oldOf[p.Old], no)
					continue
				}
				if p.Mode == "back" {
					// brought back to the store: the failed delivery there is (JJ5)
					if err := a.failTx(ctx, tx, o, taskID, riderID, FailInput{Code: "vehicle"}, actor); err != nil {
						return aboutOrder(err, o.ID, no)
					}
					var sid int64
					if err := tx.QueryRow(ctx, `INSERT INTO rider_swaps (trouble_id, branch_id, order_id, from_rider_id, mode, status,
							meet_lat, meet_lng, meet_note, arranged_by, ended_at)
						VALUES ($1,$2,$3,$4,'back','done',$5,$6,$7,NULLIF($8, 0),now()) RETURNING id`,
						in.TroubleID, branchID, o.ID, riderID, in.MeetLat, in.MeetLng, in.MeetNote, actor.ID).Scan(&sid); err != nil {
						return err
					}
					if err := audit(ctx, tx, branchID, o.ID, actor, "delivery.swap_arranged", map[string]any{"rider_id": riderID,
						"swap_id": sid, "mode": "back"}); err != nil {
						return err
					}
					if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: o.ID, RiderIDs: []int64{riderID}}); err != nil {
						return err
					}
					continue
				}
				c, ok := byRider[p.RiderID]
				if !ok {
					return aboutOrder(swapRiderRefused(ctx, tx, branchID, p.RiderID), o.ID, no)
				}
				var etaMeet, etaDrop *time.Time
				late := 0
				if c.MeetMinutes != nil {
					at := time.Now().Add(time.Duration(*c.MeetMinutes) * time.Minute)
					etaMeet = &at
				}
				if d, ok := c.Drops[o.ID]; ok {
					etaDrop, late = d.At, d.Late
				}
				fromStore := c.Where == "in"
				var sid int64
				if err := tx.QueryRow(ctx, `INSERT INTO rider_swaps (trouble_id, branch_id, order_id, from_rider_id, to_rider_id, mode,
						status, meet_lat, meet_lng, meet_note, eta_meet, eta_drop, late_minutes, float_with, from_store, told_customer,
						arranged_by)
					VALUES ($1,$2,$3,$4,$5,'meet','going',$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15, 0)) RETURNING id`,
					in.TroubleID, branchID, o.ID, riderID, p.RiderID, in.MeetLat, in.MeetLng, in.MeetNote, etaMeet, etaDrop, late,
					p.FloatWith, fromStore, in.Tell, actor.ID).Scan(&sid); err != nil {
					return err
				}
				// the change stays with the rider who broke down: a new rider
				// setting off from the store is given the order's own (JJ3)
				if !p.FloatWith && fromStore {
					if _, err := giveChangeTx(ctx, tx, o, p.RiderID, nil, nil, false, actor); err != nil {
						return aboutOrder(err, o.ID, no)
					}
				}
				detail := map[string]any{"rider_id": p.RiderID, "from_rider_id": riderID, "swap_id": sid, "mode": "meet",
					"float_with": p.FloatWith, "from_store": fromStore, "meet_note": in.MeetNote, "eta_drop": etaDrop, "late": late,
					"told": in.Tell}
				if err := audit(ctx, tx, branchID, o.ID, actor, "delivery.swap_arranged", detail); err != nil {
					return err
				}
				if in.Tell {
					event := "rider_swap_ontime"
					switch {
					case etaDrop == nil:
						event = "rider_swap_plain"
					case late > 0:
						event = "rider_swap"
					}
					when := ""
					if etaDrop != nil {
						when = etaDrop.In(loc).Format("15:04")
					}
					if err := a.notifyCustomerWith(ctx, tx, o.ID, event, &orderNews{Args: []string{"trouble", kind, "name", c.Name,
						"time", when, "late", fmt.Sprint(late)}}); err != nil {
						return err
					}
				}
				if err := bump(ctx, tx, o.ID); err != nil {
					return err
				}
				if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: o.ID, RiderIDs: []int64{riderID, p.RiderID}}); err != nil {
					return err
				}
				pushTo[p.RiderID] = append(pushTo[p.RiderID], no)
				comingTo[p.RiderID] = true
			}
			if err := troubleSettle(ctx, tx, in.TroubleID); err != nil {
				return err
			}
			var name string
			if err := tx.QueryRow(ctx, `SELECT display_name FROM users WHERE id = $1`, riderID).Scan(&name); err != nil {
				return err
			}
			ids := make([]int64, 0, len(pushTo))
			for id := range pushTo {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			names := []string{}
			for _, id := range ids {
				if err := pushRiderText(ctx, tx, id, "swap_go", name+" · "+strings.Join(pushTo[id], " · "), "swap"); err != nil {
					return err
				}
				names = append(names, byRider[id].Name)
			}
			if len(comingTo) > 0 {
				if err := pushRiderText(ctx, tx, riderID, "swap_coming", strings.Join(names, " · "), "swap"); err != nil {
					return err
				}
			}
			if len(remade) > 0 {
				// the rider hears what to do with what they carry of each
				for _, old := range remakeOlds {
					if len(oldOf[old]) > 0 {
						if err := pushRiderText(ctx, tx, riderID, "swap_remake_"+old, strings.Join(oldOf[old], " · "), "swap"); err != nil {
							return err
						}
					}
				}
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return a.troubleView(ctx, in.TroubleID)
}

// swapRiderRefused says why a rider cannot come (Q3): broken down
// themselves, off duty, not a rider of the store.
func swapRiderRefused(ctx context.Context, q Querier, branchID, riderID int64) error {
	var rider, trouble, on bool
	if err := q.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM staff_posts p JOIN users u ON u.id = p.user_id WHERE p.user_id=$1 AND p.branch_id=$2
				AND p.kind='rider' AND u.active),
			EXISTS (SELECT 1 FROM rider_troubles WHERE rider_id=$1 AND cleared_at IS NULL),
			EXISTS (SELECT 1 FROM rider_status WHERE user_id=$1 AND on_duty)`, riderID, branchID).Scan(&rider, &trouble, &on); err != nil {
		return err
	}
	switch {
	case !rider:
		return ErrValidation("rider not found in this branch")
	case trouble:
		return Err(http.StatusConflict, "RIDER_TROUBLE", "the rider picked broke down too")
	case !on:
		return Err(http.StatusConflict, "RIDER_OFF", "the rider picked is off duty")
	}
	return Err(http.StatusConflict, "RIDER_FAR", "the rider picked is not at the store or near the meeting point")
}

// pushRiderText tells the rider's phone of a change of rider: key is
// sys.push.rider.<key>, body says whose orders and which.
func pushRiderText(ctx context.Context, tx pgx.Tx, riderID int64, key, body, tag string) error {
	if _, ok := sysTexts["sys.push.rider."+key]; !ok || riderID == 0 {
		return nil
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, riderID).Scan(&has); err != nil || !has {
		return err
	}
	if r := []rune(body); len(r) > 160 {
		body = string(r[:159]) + "…"
	}
	return enqueue(ctx, tx, "push", pushJob{UserID: riderID, Message: PushMessage{
		TitleKey: "sys.push.rider." + key, Body: body, Tag: tag, URL: "/work"}})
}

// ---- the new rider takes the bag over (§4.4) ----

// TakeInput is the new rider taking a bag over: the last 3 digits of its
// ticket (a store that checks, Q4) and, when its change goes with it,
// that they took the change (FloatTaken).
type TakeInput struct {
	Digits     string `json:"digits"`
	FloatTaken bool   `json:"float_taken"`
}

// TakeSwap is the new rider taking one bag over with the right digits of
// its ticket: the order is theirs from this moment (§4.4).
func (a *App) TakeSwap(ctx context.Context, swapID, riderID int64, in TakeInput) (*Order, error) {
	return a.takeSwap(ctx, swapID, in, Actor{Type: "rider", ID: riderID})
}

// StaffTakeSwap is the store taking a bag over for the new rider, who read
// the digits on the phone (§4.4, as HANDOFF_CHECK §6).
func (a *App) StaffTakeSwap(ctx context.Context, swapID int64, in TakeInput, actor Actor) (*Order, error) {
	return a.takeSwap(ctx, swapID, in, actor)
}

// SwapBranch is the store of a change of rider, for permission checks.
func (a *App) SwapBranch(ctx context.Context, swapID int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM rider_swaps WHERE id = $1`, swapID).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

var errRiderSwapGone = Err(http.StatusConflict, "SWAP_GONE", "this change of rider was called off or is over")

func (a *App) takeSwap(ctx context.Context, swapID int64, in TakeInput, actor Actor) (*Order, error) {
	ss, err := querySwaps(ctx, a.DB, `s.id = $1`, swapID)
	if err != nil {
		return nil, err
	}
	if len(ss) == 0 || (actor.Type == "rider" && ss[0].ToRiderID != actor.ID) {
		return nil, Err(http.StatusNotFound, "NOT_ASSIGNED", "this hand-over is not yours")
	}
	s := ss[0]
	if s.Mode != "meet" {
		return nil, errRiderSwapGone
	}
	if s.Status == "done" {
		return loadOrder(ctx, a.DB, s.OrderID)
	}
	if s.Status != "going" {
		return nil, errRiderSwapGone
	}
	tail := ""
	if s.CheckOn {
		if strings.TrimSpace(in.Digits) == "" {
			return nil, errCheckRequired
		}
		if tail = checkTail(in.Digits); tail == "" {
			return nil, errCheckDigits
		}
		_, wait, err := checkStreak(ctx, a.DB, actor)
		if err != nil {
			return nil, err
		}
		if wait != nil {
			return nil, errCheckWait(wait)
		}
		if tail != s.Tail {
			return nil, a.swapWrong(ctx, s, tail, actor)
		}
	}
	// the change going with the bag: the new rider says they took it (§4.4)
	var float int64
	if s.FloatWith {
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM rider_floats WHERE order_id = $1 AND rider_id = $2
			AND status = 'out'`, s.OrderID, s.FromRiderID).Scan(&float); err != nil {
			return nil, err
		}
		if float > 0 && !in.FloatTaken {
			return nil, ErrD(http.StatusUnprocessableEntity, "FLOAT_CONFIRM", "tick that you took the order's change",
				map[string]any{"float": float})
		}
	}
	return a.command(ctx, s.OrderID, func(tx pgx.Tx, o *lockedOrder) error {
		var status string
		var tripTrouble int64
		if err := tx.QueryRow(ctx, `SELECT status, trouble_id FROM rider_swaps WHERE id = $1 FOR UPDATE`, swapID).Scan(&status, &tripTrouble); err != nil {
			return err
		}
		if status != "going" {
			return errRiderSwapGone
		}
		var taskID, owner int64
		var tstatus string
		if err := tx.QueryRow(ctx, `SELECT id, rider_id, status FROM delivery_tasks WHERE order_id = $1 FOR UPDATE`, o.ID).
			Scan(&taskID, &owner, &tstatus); err != nil {
			return err
		}
		if owner != s.FromRiderID || tstatus != "picked_up" || o.Fulfillment != "out_for_delivery" {
			return errNotOnRoad
		}
		if tail != "" {
			if _, err := recordTry(ctx, tx, handoffTry{branchID: o.BranchID, orderID: o.ID, matchedID: o.ID, actor: actor,
				typed: tail, ok: true}); err != nil {
				return err
			}
		}
		// the bag is the new rider's: the task, the chat (rider_thread_sync)
		// and what is to take at the door with it (JJ2)
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET rider_id = $2, assignment_version = assignment_version + 1,
			checked_at = now(), checked_by = $2, taken_over_at = now(), seen_at = now() WHERE id = $1`, taskID, s.ToRiderID); err != nil {
			return err
		}
		detail := map[string]any{"rider_id": s.ToRiderID, "from_rider_id": s.FromRiderID, "swap_id": swapID, "typed": tail}
		if s.FloatWith {
			// its change goes with it: the drawer does not move (JJ3); a
			// new rider who holds this order's change already keeps theirs
			var fid, amount int64
			err := tx.QueryRow(ctx, `UPDATE rider_floats SET rider_id = $3, moved_from = $2, moved_at = now()
				WHERE order_id = $1 AND rider_id = $2 AND status = 'out'
					AND NOT EXISTS (SELECT 1 FROM rider_floats g WHERE g.order_id = $1 AND g.rider_id = $3 AND g.status = 'out')
				RETURNING id, amount`, o.ID, s.FromRiderID, s.ToRiderID).Scan(&fid, &amount)
			switch {
			case err == nil:
				detail["float"] = amount
				if err := audit(ctx, tx, o.BranchID, o.ID, actor, "cash.float_moved", map[string]any{"rider_id": s.ToRiderID,
					"from_rider_id": s.FromRiderID, "float_id": fid, "amount": amount, "swap_id": swapID}); err != nil {
					return err
				}
			case !isNoRows(err):
				return err
			}
		}
		if err := tripDrop(ctx, tx, o.ID, "handed", ""); err != nil {
			return err
		}
		if err := tripTake(ctx, tx, s.ToRiderID, o.BranchID, o.ID, swapID); err != nil {
			return err
		}
		var meters *int
		if s.MeetLat != nil {
			var lat, lng *float64
			if err := tx.QueryRow(ctx, `SELECT lat, lng FROM rider_status WHERE user_id = $1 AND located_at > now() - interval '10 minutes'`,
				s.ToRiderID).Scan(&lat, &lng); err != nil && !isNoRows(err) {
				return err
			}
			if lat != nil && lng != nil {
				m := int(math.Round(metresBetween(LatLng{*lat, *lng}, LatLng{*s.MeetLat, *s.MeetLng})))
				meters = &m
				detail["meters"] = m
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_swaps SET status = 'done', taken_at = now(), taken_by = NULLIF($2, 0), taken_m = $3,
			ended_at = now() WHERE id = $1`, swapID, actor.ID, meters); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.swapped", detail); err != nil {
			return err
		}
		if err := troubleSettle(ctx, tx, tripTrouble); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{s.FromRiderID, s.ToRiderID}})
	})
}

// swapWrong records digits that are not those of the bag's ticket and
// makes the person wait after checkTries wrong ones in a row (Q6 of the
// check), as at the counter.
func (a *App) swapWrong(ctx context.Context, s SwapLine, tail string, actor Actor) error {
	res := &HandoffCheckResult{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tried, err := recordTry(ctx, tx, handoffTry{branchID: s.BranchID, orderID: s.OrderID, actor: actor, typed: tail})
		if err != nil {
			return err
		}
		res.Fails, res.WaitUntil = tried.fails, tried.until
		tripped := tried.until != nil
		if err := audit(ctx, tx, s.BranchID, s.OrderID, actor, "handoff.check_wrong", map[string]any{"typed": tail, "tripped": tripped,
			"rider_id": s.ToRiderID, "swap_id": s.ID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.OrderID})
	})
	if err != nil {
		return err
	}
	return ErrD(http.StatusUnprocessableEntity, "CHECK_WRONG", "the digits are not those of this bag's ticket", res)
}

// ---- called off, missed (§4.4, §4.10) ----

// CancelSwap is the desk calling a change of rider off before the bag was
// taken over: the order stays with the rider who broke down, the new rider
// is told not to come. Change given to them at the store for it is theirs
// to hand back (PS9).
func (a *App) CancelSwap(ctx context.Context, swapID int64, idemKey string, actor Actor) (*RiderTrouble, error) {
	var troubleID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rider-swap-cancel:%d", swapID), idemKey, nil, func() error {
			ss, err := querySwaps(ctx, tx, `s.id = $1`, swapID)
			if err != nil {
				return err
			}
			if len(ss) == 0 {
				return ErrNotFound
			}
			s := ss[0]
			troubleID = s.TroubleID
			if _, err := lockOrder(ctx, tx, s.OrderID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT status FROM rider_swaps WHERE id = $1 FOR UPDATE`, swapID).Scan(&s.Status); err != nil {
				return err
			}
			if s.Status != "going" {
				return errRiderSwapGone
			}
			if err := a.endSwapTx(ctx, tx, s, "cancelled", "desk", actor); err != nil {
				return err
			}
			return troubleSettle(ctx, tx, s.TroubleID)
		})
	})
	if err != nil {
		return nil, err
	}
	if troubleID == 0 {
		if err := a.DB.QueryRow(ctx, `SELECT trouble_id FROM rider_swaps WHERE id = $1`, swapID).Scan(&troubleID); err != nil {
			return nil, err
		}
	}
	return a.troubleView(ctx, troubleID)
}

// endSwapTx ends a change of rider not taken over (status cancelled or
// missed; why says what happened) and tells the new rider.
func (a *App) endSwapTx(ctx context.Context, tx pgx.Tx, s SwapLine, status, why string, actor Actor) error {
	if _, err := tx.Exec(ctx, `UPDATE rider_swaps SET status = $2, ended_at = now(), end_note = $3 WHERE id = $1`, s.ID, status, why); err != nil {
		return err
	}
	action := "delivery.swap_cancelled"
	if status == "missed" {
		action = "delivery.swap_missed"
	}
	if err := audit(ctx, tx, s.BranchID, s.OrderID, actor, action, map[string]any{"rider_id": s.ToRiderID,
		"from_rider_id": s.FromRiderID, "swap_id": s.ID, "why": why}); err != nil {
		return err
	}
	if err := bump(ctx, tx, s.OrderID); err != nil {
		return err
	}
	if status == "cancelled" {
		if err := pushRiderText(ctx, tx, s.ToRiderID, "swap_cancel", s.FromName+" · "+s.PublicNo, "swap"); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.OrderID, RiderIDs: []int64{s.FromRiderID, s.ToRiderID}})
}

// MissedSwap is the new rider saying they did not get a bag (why "bag":
// the order stays with the rider who broke down and the store sees it
// again) or cannot find the rider ("nobody": the store is told, the
// change of rider stands) (§4.4, §4.10).
func (a *App) MissedSwap(ctx context.Context, swapID, riderID int64, why string) error {
	if why != "bag" && why != "nobody" {
		return ErrValidation("why is bag or nobody")
	}
	ss, err := querySwaps(ctx, a.DB, `s.id = $1`, swapID)
	if err != nil {
		return err
	}
	if len(ss) == 0 || ss[0].ToRiderID != riderID {
		return Err(http.StatusNotFound, "NOT_ASSIGNED", "this hand-over is not yours")
	}
	s := ss[0]
	actor := Actor{Type: "rider", ID: riderID}
	// the order is not answered: the bag is not this rider's, and the order
	// is its number (whose last digits take the bag over), the customer's
	// number and address (review 21f1e0c B31+B32-1, B37-7)
	_, err = a.command(ctx, s.OrderID, func(tx pgx.Tx, o *lockedOrder) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM rider_swaps WHERE id = $1 FOR UPDATE`, swapID).Scan(&status); err != nil {
			return err
		}
		// "I did not get the bag" said again (the answer to the first was
		// lost): it is so already, not a change of rider "called off"
		if status == "missed" && why == "bag" {
			return nil
		}
		if status != "going" {
			return errRiderSwapGone
		}
		if why == "nobody" {
			// it is so of every bag they went for: the desk reads the others
			// again too, not this one alone (review bea0966 B37-1), and each
			// order's own record says so (review 1184f67 B37-4)
			type bag struct{ swap, order int64 }
			var all []bag
			if err := rowsEach(ctx, tx, `UPDATE rider_swaps SET lost_at = now() WHERE trouble_id = $1 AND to_rider_id = $2 AND status = 'going'
					RETURNING id, order_id`, []any{s.TroubleID, riderID}, func(r pgx.Rows) error {
				var b bag
				err := r.Scan(&b.swap, &b.order)
				all = append(all, b)
				return err
			}); err != nil {
				return err
			}
			slices.SortFunc(all, func(x, y bag) int { return cmp.Compare(x.order, y.order) })
			for _, b := range all {
				if err := audit(ctx, tx, o.BranchID, b.order, actor, "delivery.swap_missed", map[string]any{"rider_id": riderID,
					"from_rider_id": s.FromRiderID, "swap_id": b.swap, "why": why}); err != nil {
					return err
				}
				if err := bump(ctx, tx, b.order); err != nil {
					return err
				}
			}
			if len(all) > 1 {
				if err := notify(ctx, tx, Event{BranchID: o.BranchID}); err != nil {
					return err
				}
			}
			return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{s.FromRiderID, riderID}})
		}
		if err := a.endSwapTx(ctx, tx, s, "missed", why, actor); err != nil {
			return err
		}
		return troubleSettle(ctx, tx, s.TroubleID)
	})
	return err
}

// loadSwaps attaches to each order its latest change of rider, and to a
// delivery on its way the breakdown of its rider not dealt with.
func loadSwaps(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	swaps, err := querySwaps(ctx, q, `s.id IN (SELECT max(x.id) FROM rider_swaps x WHERE x.order_id = ANY($1) GROUP BY x.order_id)`, ids)
	if err != nil {
		return err
	}
	for i := range swaps {
		if o := byID[swaps[i].OrderID]; o != nil {
			o.Swap = &swaps[i]
		}
	}
	return rowsEach(ctx, q, `SELECT t.order_id, r.id, r.kind, r.status, r.reported_at FROM delivery_tasks t
		JOIN rider_troubles r ON r.rider_id = t.rider_id AND r.branch_id = t.branch_id AND r.cleared_at IS NULL
			AND r.status IN ('open', 'arranged')
		WHERE t.order_id = ANY($1) AND t.status = 'picked_up'`, []any{ids}, func(r pgx.Rows) error {
		var oid int64
		var tb TroubleBrief
		if err := r.Scan(&oid, &tb.ID, &tb.Kind, &tb.Status, &tb.ReportedAt); err != nil {
			return err
		}
		if o := byID[oid]; o != nil {
			o.Trouble = &tb
		}
		return nil
	})
}

// TroubleBrief names the breakdown of the rider who carries an order, and
// since when (the orders page's red bar, §4.2).
type TroubleBrief struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	ReportedAt *time.Time `json:"reported_at,omitempty"`
}

// tripTake puts an order taken over on the road on the new rider's trip
// (§4.8): the trip they are on for the store, or a new one, not counted as
// back at the store; its row says which change of rider it came from.
func tripTake(ctx context.Context, tx pgx.Tx, riderID, branchID, orderID, swapID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('rider_trip:' || $1::bigint::text, 0))`, riderID); err != nil {
		return err
	}
	now := time.Now()
	var id, tripBranch int64
	var started time.Time
	err := tx.QueryRow(ctx, `SELECT id, branch_id, started_at FROM rider_trips WHERE rider_id=$1 AND status <> 'done' FOR UPDATE`, riderID).
		Scan(&id, &tripBranch, &started)
	switch {
	case isNoRows(err):
		id = 0
	case err != nil:
		return err
	case tripBranch == branchID && now.Sub(started) < tripMaxAge:
	default:
		if err := endTrip(ctx, tx, id, "next_trip", now, nil); err != nil {
			return err
		}
		id = 0
	}
	if id == 0 {
		if err := tx.QueryRow(ctx, `INSERT INTO rider_trips (branch_id, rider_id, started_at, shift_id)
			VALUES ($1,$2,$3,(SELECT id FROM staff_shifts WHERE user_id=$2 AND ended_at IS NULL AND NOT voided))
			RETURNING id`, branchID, riderID, now).Scan(&id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO rider_trip_orders (trip_id, order_id, picked_up_at, from_swap_id) VALUES ($1,$2,$3,$4)`,
		id, orderID, now, swapID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rider_trips SET order_count = order_count + 1, last_drop_at = NULL, `+replanCols+` WHERE id=$1`, id)
	return err
}

// SetSwapRemind sets how often the store is reminded of a breakdown nobody
// was sent to (Q9).
func setSwapRemindTx(ctx context.Context, tx pgx.Tx, branchID int64, n int, actor Actor) error {
	if n < SwapRemindMin || n > SwapRemindMax {
		return ErrValidation(fmt.Sprintf("remind every %d to %d minutes", SwapRemindMin, SwapRemindMax))
	}
	tag, err := tx.Exec(ctx, `UPDATE branches SET swap_remind_minutes=$2 WHERE id=$1`, branchID, n)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit(ctx, tx, branchID, 0, actor, "dispatch.swap_remind", map[string]any{"minutes": n})
}
