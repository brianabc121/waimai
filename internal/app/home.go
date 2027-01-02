package app

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Home visits (上门服务, docs/SERVICE_DESIGN.md §5.9, rule G7, Q34, Q35): a
// way of selling services next to the store's own (visit). The customer
// picks an address when booking; outside the store's delivery areas there is
// no booking. Only people the store sends to homes take them, and each visit
// keeps the way there and back free (two visits in a row share it). The fee
// for coming is the order's delivery fee, so it is not taxed, not counted
// towards a threshold, taken off by a free-delivery promotion and refunded
// with the last line (G7). On the day the person says they left, arrived
// (where the phone says they are, near the address), started and finished;
// the customer sees it, talks to them through the order's conversation (the
// riders' one, no phone numbers) and either side can call for help, which
// reaches the owner and the platform. Massage at home waits for the
// platform's check (Q34); the platform can turn home visits off by country.

// whereHome reads where a booking is: "" or visit at the store, home at the
// customer's.
func whereHome(where string) (bool, error) {
	switch where {
	case "", WhereVisit:
		return false, nil
	case WhereHome:
		return true, nil
	}
	return false, ErrValidation("where is visit or home")
}

// customerLead is how soon a customer may book: a home visit needs more time
// to plan the way.
func customerLead(set BookingSettings, home bool) int {
	if home {
		return max(set.LeadMin, set.HomeLeadMin)
	}
	return set.LeadMin
}

// atHome makes the books plan a visit at the customer's home.
func (bk *bookBook) atHome(home bool) {
	bk.home, bk.trip = home, 0
	if home {
		bk.trip = time.Duration(bk.b.booking().HomeTrip) * time.Minute
	}
}

var (
	errHomeOff    = Err(http.StatusConflict, "HOME_UNAVAILABLE", "this store does not come to homes")
	errHomeReview = Err(http.StatusConflict, "HOME_UNDER_REVIEW", "this store's home visits wait for the platform's check")
	errVisitOff   = Err(http.StatusConflict, "VISIT_UNAVAILABLE", "this store only comes to homes")
)

// homeCountryOn says the platform lets stores of a country come to homes
// (on unless it turned it off).
func homeCountryOn(ctx context.Context, q Querier, country string) (bool, error) {
	on := true
	err := q.QueryRow(ctx, `SELECT enabled FROM home_countries WHERE country_code = upper($1)`, country).Scan(&on)
	if isNoRows(err) {
		return true, nil
	}
	return on, err
}

// whereOpen checks the store takes bookings there: at home, it sells that
// way, its country allows it and, for massage, the platform checked it.
func whereOpen(ctx context.Context, q Querier, b *Branch, home bool) error {
	if !home {
		if b.SellsHome() && !b.SellsVisit() {
			return errVisitOff
		}
		return nil
	}
	if !b.SellsHome() {
		return errHomeOff
	}
	if on, err := homeCountryOn(ctx, q, b.CountryCode); err != nil {
		return err
	} else if !on {
		return errHomeOff
	}
	if !homeReviewed(b) {
		return errHomeReview
	}
	return nil
}

// homeReviewed: for massage at home, the platform checked the store.
func homeReviewed(b *Branch) bool {
	return !watchedIndustry(b.BusinessType) || b.HomeReview == "approved"
}

// homePlace is where a home visit is, and what coming there costs.
type homePlace struct {
	AddressID           *int64
	Line, Unit, Note    string
	PlaceName           string
	Lat, Lng            float64
	ZoneID              *int64
	ZoneName            string
	DistanceM           *int
	Fee                 int64
	ContactName, Phone  string
	Wechat, Telegram    string
	LineID, Whatsapp    string
	ContactTitle, Label string
}

// HomeAt is the address of a home visit as a booking gives it.
type HomeAt struct {
	Line string `json:"line"`
	Unit string `json:"unit"`
	Note string `json:"note"`
	// Fee is what coming there costs (the delivery fee, G7).
	Fee int64 `json:"fee"`
}

// findHome is where a home booking goes: a customer's saved address, or
// (staff) the address they typed or picked with its pin. Outside the
// store's areas there is no visit; the fee is the area's (G7).
func findHome(ctx context.Context, q Querier, b *Branch, phone string, in *BookingInput, customer bool) (*homePlace, error) {
	h := &homePlace{}
	switch {
	case in.AddressID != nil && !customer:
		// A saved address is the customer's own: staff who typed a phone
		// number could otherwise read the addresses that person keeps at any
		// store by trying ids (docs/SECURITY_REVIEW_NEW_MODULES.md R1). Staff
		// type the address.
		return nil, ErrValidation("type the address: saved addresses are the customer's own")
	case in.AddressID != nil:
		ad, err := addressOf(ctx, q, phone, *in.AddressID)
		if err != nil {
			return nil, err
		}
		if ad.Lat == nil || ad.Lng == nil {
			return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the address on the map")
		}
		c := *ad
		c.onlyAsked(b)
		h.AddressID, h.Line, h.Unit, h.Note, h.PlaceName = &ad.ID, ad.line(), ad.Unit, ad.Note, ad.placeOfLine()
		h.Lat, h.Lng = *ad.Lat, *ad.Lng
		h.ContactName, h.Phone, h.ContactTitle = ad.ContactName, ad.Phone, ad.Title
		h.Wechat, h.Telegram, h.LineID, h.Whatsapp = c.Wechat, c.Telegram, c.Line, c.Whatsapp
	case customer:
		return nil, ErrValidation("pick one of your addresses")
	default:
		h.Line, h.Unit, h.Note = strings.TrimSpace(in.AddressLine), strings.TrimSpace(in.AddressUnit), strings.TrimSpace(in.AddressNote)
		if h.Line == "" || len([]rune(h.Line)) > 300 || len([]rune(h.Unit)) > 100 || len([]rune(h.Note)) > 300 {
			return nil, ErrValidation("enter the address, up to 300 characters")
		}
		if in.Lat == nil || in.Lng == nil {
			return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the address on the map")
		}
		h.Lat, h.Lng = *in.Lat, *in.Lng
	}
	loc, err := locate(ctx, q, b, LatLng{h.Lat, h.Lng})
	if err != nil {
		return nil, err
	}
	if loc.Zone == nil {
		return nil, ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this address is outside the area the store comes to",
			map[string]any{"nearest": loc.Nearest})
	}
	id := loc.Zone.ID
	h.ZoneID, h.ZoneName, h.Fee = &id, loc.Zone.Name, loc.Zone.Fee
	if loc.DistanceM > 0 {
		d := loc.DistanceM
		h.DistanceM = &d
	}
	return h, nil
}

// homeOf is where in says the booking is: nil at the store.
func homeOf(ctx context.Context, q Querier, b *Branch, phone string, in *BookingInput, customer bool) (*homePlace, error) {
	home, err := whereHome(in.Where)
	if err != nil {
		return nil, err
	}
	if err := whereOpen(ctx, q, b, home); err != nil || !home {
		return nil, err
	}
	return findHome(ctx, q, b, phone, in, customer)
}

func (h *homePlace) at() *HomeAt {
	if h == nil {
		return nil
	}
	return &HomeAt{Line: h.Line, Unit: h.Unit, Note: h.Note, Fee: h.Fee}
}

// serviceType is a service order's: at the store or at the home.
func (h *homePlace) serviceType() string {
	if h == nil {
		return "visit"
	}
	return "home"
}

func (h *homePlace) fee() int64 {
	if h == nil {
		return 0
	}
	return h.Fee
}

func (h *homePlace) lat() *float64 {
	if h == nil {
		return nil
	}
	return &h.Lat
}

func (h *homePlace) lng() *float64 {
	if h == nil {
		return nil
	}
	return &h.Lng
}

// saveHome writes a home visit's address on its order, as a delivery's: the
// order keeps its own copy.
func saveHome(ctx context.Context, tx pgx.Tx, orderID int64, h *homePlace) error {
	if h == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET address_line=$2, address_unit=$3, address_note=$4, zone_id=$5, zone_name=$6,
		zone_distance_m=$7, address_id=$8, contact_phone=$9, contact_title=$10, contact_wechat=$11, contact_telegram=$12,
		contact_line=$13, contact_whatsapp=$14, place_name=$15 WHERE id=$1`, orderID, h.Line, h.Unit, h.Note, h.ZoneID, h.ZoneName,
		h.DistanceM, h.AddressID, h.Phone, h.ContactTitle, h.Wechat, h.Telegram, h.LineID, h.Whatsapp, h.PlaceName)
	return err
}

// orderWay is the time kept for the way to an order's home and back, 0 at
// the store.
func orderWay(ctx context.Context, q Querier, b *Branch, orderID int64) (time.Duration, error) {
	var typ string
	if err := q.QueryRow(ctx, `SELECT service_type FROM orders WHERE id=$1`, orderID).Scan(&typ); err != nil {
		return 0, err
	}
	if typ != "home" {
		return 0, nil
	}
	return time.Duration(b.booking().HomeTrip) * time.Minute, nil
}

// wayThereSQL: the trip sb is a way to the home, one that ends where its
// line's work starts; any other trip of the order is a way back.
const wayThereSQL = `EXISTS (SELECT 1 FROM service_busy d WHERE d.order_item_id = sb.order_item_id AND d.staff_id = sb.staff_id
	AND d.kind = 'do' AND lower(d.during) = upper(sb.during))`

// dropWayBack frees the way back from a home (more is being done there; the
// way back follows it, wayBack), in the books and in bk. The way there of a
// person who comes later stays kept (review 5b80f72 B28b-4).
func dropWayBack(ctx context.Context, tx pgx.Tx, orderID int64, bk *bookBook) error {
	rows, err := tx.Query(ctx, `DELETE FROM service_busy sb USING order_items i, orders o
		WHERE sb.order_item_id = i.id AND i.order_id = o.id AND o.id = $1 AND sb.kind = 'trip' AND lower(sb.during) >= o.starts_at
			AND NOT `+wayThereSQL+`
		RETURNING sb.staff_id, lower(sb.during), upper(sb.during)`, orderID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var gone []busySpan
	for rows.Next() {
		var s busySpan
		if err := rows.Scan(&s.staff, &s.from, &s.to); err != nil {
			return err
		}
		gone = append(gone, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	bk.busy = slices.DeleteFunc(bk.busy, func(x busySpan) bool {
		return x.kind == "trip" && slices.ContainsFunc(gone, func(g busySpan) bool {
			return g.staff == x.staff && g.from.Equal(x.from) && g.to.Equal(x.to)
		})
	})
	return nil
}

// wayBack keeps the way back from a home for each person of the order, after
// the last thing they do there (and on their last line).
func wayBack(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, forced bool) error {
	way := time.Duration(b.booking().HomeTrip) * time.Minute
	if way <= 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (sb.staff_id) sb.staff_id, sb.order_item_id, upper(sb.during)
		FROM service_busy sb JOIN order_items i ON i.id = sb.order_item_id
		WHERE i.order_id = $1 AND i.prep_status <> 'cancelled' AND sb.staff_id IS NOT NULL AND sb.kind IN ('do', 'tidy')
		ORDER BY sb.staff_id, upper(sb.during) DESC`, orderID)
	if err != nil {
		return err
	}
	type last struct {
		staff, line int64
		at          time.Time
	}
	var all []last
	for rows.Next() {
		var l last
		if err := rows.Scan(&l.staff, &l.line, &l.at); err != nil {
			rows.Close()
			return err
		}
		all = append(all, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range all {
		if _, err := tx.Exec(ctx, `DELETE FROM service_busy sb USING order_items i WHERE sb.order_item_id = i.id AND i.order_id=$1
			AND sb.staff_id=$2 AND sb.kind='trip' AND lower(sb.during) >= (SELECT starts_at FROM orders WHERE id=$1)
			AND NOT `+wayThereSQL, orderID, l.staff); err != nil {
			return err
		}
		if err := insertBusy(ctx, tx, b.ID, l.line, []busySpan{{staff: l.staff, from: l.at, to: l.at.Add(way), kind: "trip"}}, forced); err != nil {
			return err
		}
	}
	return nil
}

// ---- on the day: the way there, arriving, help ----

// arriveWithinM is how near the address a person must be to say they
// arrived (the phone's position, §5.9).
const arriveWithinM = 200

// TripInfo is one person's way to a home visit, as the customer, the store
// and the person see it.
type TripInfo struct {
	StaffID    int64      `json:"staff_id"`
	StaffName  string     `json:"staff_name"`
	DepartedAt *time.Time `json:"departed_at"`
	ArrivedAt  *time.Time `json:"arrived_at"`
	// ArrivedM is how far from the address the phone was on arriving.
	ArrivedM *int `json:"arrived_m,omitempty"`
}

// HelpCall is a call for help on a home visit (一键求助).
type HelpCall struct {
	ID         int64      `json:"id"`
	OrderID    int64      `json:"order_id"`
	PublicNo   string     `json:"public_no"`
	BranchID   int64      `json:"branch_id"`
	Store      string     `json:"store"`
	Side       string     `json:"side"`
	StaffName  string     `json:"staff_name"`
	Customer   string     `json:"customer"`
	Address    string     `json:"address"`
	Lat        *float64   `json:"lat"`
	Lng        *float64   `json:"lng"`
	Note       string     `json:"note"`
	CreatedAt  time.Time  `json:"created_at"`
	HandledAt  *time.Time `json:"handled_at"`
	HandledBy  string     `json:"handled_by"`
	HandleNote string     `json:"handle_note"`
	// Timezone is the store's: the time of the call is said in it.
	Timezone string `json:"timezone"`
}

// attachTrips reads the ways of the home visits among orders.
func attachTrips(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	home := []int64{}
	for _, id := range ids {
		if o := byID[id]; o.ServiceType == "home" && o.Service != nil {
			home = append(home, id)
		}
	}
	if len(home) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT t.order_id, t.staff_id, s.name, t.departed_at, t.arrived_at, t.arrived_m
		FROM service_trips t JOIN service_staff s ON s.id = t.staff_id WHERE t.order_id = ANY($1) ORDER BY t.departed_at, t.staff_id`, home)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var t TripInfo
		if err := rows.Scan(&orderID, &t.StaffID, &t.StaffName, &t.DepartedAt, &t.ArrivedAt, &t.ArrivedM); err != nil {
			return err
		}
		o := byID[orderID]
		o.Service.Trips = append(o.Service.Trips, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	hr, err := q.Query(ctx, `SELECT order_id, count(*) FROM service_help WHERE order_id = ANY($1) AND handled_at IS NULL GROUP BY order_id`, home)
	if err != nil {
		return err
	}
	defer hr.Close()
	for hr.Next() {
		var orderID int64
		var n int
		if err := hr.Scan(&orderID, &n); err != nil {
			return err
		}
		byID[orderID].Service.HelpOpen = n
	}
	return hr.Err()
}

// homeStaffOf is the person, among the order's, signed in as user.
func homeStaffOf(ctx context.Context, tx pgx.Tx, orderID, userID int64) (int64, error) {
	var staffID int64
	err := tx.QueryRow(ctx, `SELECT s.id FROM service_staff s WHERE s.user_id=$2 AND s.active AND EXISTS (
			SELECT 1 FROM order_items i WHERE i.order_id=$1 AND i.prep_status <> 'cancelled' AND (i.staff_id = s.id
				OR EXISTS (SELECT 1 FROM service_busy sb WHERE sb.order_item_id = i.id AND sb.staff_id = s.id)))
		ORDER BY s.id LIMIT 1`, orderID, userID).Scan(&staffID)
	if isNoRows(err) {
		return 0, Err(http.StatusForbidden, "NOT_YOUR_LINE", "this is someone else's service")
	}
	return staffID, err
}

// HomeDepart is a person setting off for a home visit (出发): the customer
// sees it and the two can talk on the order's conversation.
func (a *App) HomeDepart(ctx context.Context, orderID, userID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.ServiceType != "home" {
			return errServiceState("this is not a home visit")
		}
		if s.Status != SvcBooked {
			return errServiceState("only a booked visit is set off for")
		}
		staffID, err := homeStaffOf(ctx, tx, orderID, userID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO service_trips (order_id, staff_id, branch_id, departed_at) VALUES ($1,$2,$3,now())
			ON CONFLICT (order_id, staff_id) DO NOTHING`, orderID, staffID, s.BranchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errServiceState("already on the way")
		}
		// the order's conversation opens (the riders' one): the customer and
		// the person write and call each other without phone numbers
		if _, err := tx.Exec(ctx, `INSERT INTO rider_threads (order_id, branch_id, customer_id, rider_id)
			SELECT o.id, o.branch_id, o.customer_id, $2 FROM orders o WHERE o.id=$1 AND o.customer_id IS NOT NULL
			ON CONFLICT (order_id) DO UPDATE SET ended_at = NULL`, orderID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rider_thread_riders (order_id, rider_id)
			SELECT order_id, $2 FROM rider_threads WHERE order_id=$1 ON CONFLICT (order_id, rider_id) DO UPDATE SET left_at = NULL`,
			orderID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "service.departed", map[string]any{"staff": staffID}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "svc_departed"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
}

// HomeArrive is a person at the home (到达): where their phone says they are
// must be near the address; the visit is checked in, as at the store.
func (a *App) HomeArrive(ctx context.Context, orderID, userID int64, pos *LatLng, actor Actor) (int, error) {
	dist := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.ServiceType != "home" {
			return errServiceState("this is not a home visit")
		}
		switch s.Status {
		case SvcBooked, SvcArrived, SvcInService:
		default:
			return errServiceState("this visit is not on")
		}
		staffID, err := homeStaffOf(ctx, tx, orderID, userID)
		if err != nil {
			return err
		}
		if pos == nil || !validLatLng(*pos) {
			return Err(http.StatusUnprocessableEntity, "NEED_LOCATION", "share where you are to say you arrived")
		}
		var lat, lng float64
		if err := tx.QueryRow(ctx, `SELECT dest_lat, dest_lng FROM orders WHERE id=$1`, orderID).Scan(&lat, &lng); err != nil {
			return err
		}
		dist = int(math.Round(metresBetween(LatLng{lat, lng}, *pos)))
		if dist > arriveWithinM {
			return ErrD(http.StatusConflict, "TOO_FAR", "you are not at the address yet", map[string]any{"distance_m": dist})
		}
		tag, err := tx.Exec(ctx, `INSERT INTO service_trips (order_id, staff_id, branch_id, departed_at, arrived_at, arrived_lat, arrived_lng, arrived_m)
			VALUES ($1,$2,$3,now(),now(),$4,$5,$6)
			ON CONFLICT (order_id, staff_id) DO UPDATE SET arrived_at=now(), arrived_lat=$4, arrived_lng=$5, arrived_m=$6
			WHERE service_trips.arrived_at IS NULL`, orderID, staffID, s.BranchID, (*pos)[0], (*pos)[1], dist)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errServiceState("already arrived")
		}
		if s.Status == SvcBooked {
			b, err := readBranch(ctx, tx, s.BranchID)
			if err != nil {
				return err
			}
			if err := a.checkIn(ctx, tx, b, s, actor); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "service.arrived_home", map[string]any{"staff": staffID, "m": dist}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
	return dist, err
}

// HelpInput is a call for help.
type HelpInput struct {
	Note string  `json:"note"`
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
}

// callHelp writes a call for help on a home visit: the store's desk and the
// platform see it at once.
func (a *App) callHelp(ctx context.Context, tx pgx.Tx, orderID int64, side string, staffID *int64, in HelpInput, actor Actor) error {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 200 {
		return ErrValidation("at most 200 characters")
	}
	var branchID int64
	var typ string
	var under bool
	// while the visit is on: booked, there, being done or paid for, and two
	// hours after its last service ended (review 5b80f72 B28b-10)
	if err := tx.QueryRow(ctx, `SELECT branch_id, service_type, service_status IN ('booked', 'arrived', 'in_service', 'to_pay')
			OR (service_status = 'done' AND coalesce((SELECT max(i.finished_at) FROM order_items i WHERE i.order_id = o.id), o.ends_at)
				> now() - interval '2 hours')
		FROM orders o WHERE id=$1 AND kind='service'`, orderID).Scan(&branchID, &typ, &under); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if typ != "home" {
		return errServiceState("help is for home visits")
	}
	if !under {
		return errServiceState("help is for a visit that is on")
	}
	var lat, lng *float64
	if p := (LatLng{in.Lat, in.Lng}); (in.Lat != 0 || in.Lng != 0) && validLatLng(p) {
		lat, lng = &in.Lat, &in.Lng
	}
	// once a minute is enough
	var recent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_help WHERE order_id=$1 AND side=$2
		AND created_at > now() - interval '1 minute')`, orderID, side).Scan(&recent); err != nil {
		return err
	}
	if recent {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO service_help (order_id, branch_id, side, staff_id, lat, lng, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, orderID, branchID, side, staffID, lat, lng, in.Note); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
		return err
	}
	if err := audit(ctx, tx, branchID, orderID, actor, "service.help", map[string]any{"side": side}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
}

// StaffHelp is the person on a home visit calling for help.
func (a *App) StaffHelp(ctx context.Context, orderID, userID int64, in HelpInput, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		staffID, err := homeStaffOf(ctx, tx, orderID, userID)
		if err != nil {
			return err
		}
		return a.callHelp(ctx, tx, orderID, "staff", &staffID, in, actor)
	})
}

// CustomerHelp is the customer of a home visit calling for help.
func (a *App) CustomerHelp(ctx context.Context, token string, in HelpInput) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return a.callHelp(ctx, tx, id, "customer", nil, in, Actor{Type: "customer"})
	})
}

const helpCols = `h.id, h.order_id, o.public_no, h.branch_id, COALESCE(NULLIF(o.brand_name, ''), b.name), h.side,
	COALESCE(s.name, ''), o.customer_name, o.address_line, COALESCE(h.lat, o.dest_lat), COALESCE(h.lng, o.dest_lng), h.note,
	h.created_at, h.handled_at, h.handled_by, h.handle_note, b.timezone`

const helpFrom = ` FROM service_help h JOIN orders o ON o.id = h.order_id JOIN branches b ON b.id = h.branch_id
	LEFT JOIN service_staff s ON s.id = h.staff_id `

func queryHelp(ctx context.Context, q Querier, where string, args ...any) ([]HelpCall, error) {
	rows, err := q.Query(ctx, `SELECT `+helpCols+helpFrom+`WHERE `+where+` ORDER BY h.handled_at IS NULL DESC, h.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HelpCall{}
	for rows.Next() {
		var h HelpCall
		if err := rows.Scan(&h.ID, &h.OrderID, &h.PublicNo, &h.BranchID, &h.Store, &h.Side, &h.StaffName, &h.Customer, &h.Address,
			&h.Lat, &h.Lng, &h.Note, &h.CreatedAt, &h.HandledAt, &h.HandledBy, &h.HandleNote, &h.Timezone); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HandleHelp marks a call for help dealt with by the store.
func (a *App) HandleHelp(ctx context.Context, branchID, id int64, note string, actor Actor) error {
	return a.handleHelp(ctx, branchID, id, note, func(tx pgx.Tx, bid, orderID int64) error {
		return audit(ctx, tx, bid, orderID, actor, "service.help_handled", map[string]any{"by": "store"})
	})
}

// AdminHandleHelp marks a call for help dealt with by the platform.
func (a *App) AdminHandleHelp(ctx context.Context, id int64, note string, actor AdminActor) error {
	return a.handleHelp(ctx, 0, id, note, func(tx pgx.Tx, bid, orderID int64) error {
		return adminAudit(ctx, tx, actor, "home.help_handled", "order", orderID, map[string]any{"help": id})
	})
}

// handleHelp marks a call for help dealt with, by the store or the platform
// (branchID 0).
func (a *App) handleHelp(ctx context.Context, branchID, id int64, note string, log func(tx pgx.Tx, bid, orderID int64) error) error {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return ErrValidation("at most 200 characters")
	}
	by := "store"
	if branchID == 0 {
		by = "platform"
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var orderID, bid int64
		err := tx.QueryRow(ctx, `UPDATE service_help SET handled_at=now(), handled_by=$3, handle_note=$4
			WHERE id=$1 AND ($2 = 0 OR branch_id=$2) AND handled_at IS NULL RETURNING order_id, branch_id`, id, branchID, by, note).
			Scan(&orderID, &bid)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := log(tx, bid, orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: bid, OrderID: orderID})
	})
}

// ---- the store's day of home visits (行程, effect picture 08) ----

// HomeDay is the store's home visits of a day by person, with the calls for
// help still open.
type HomeDay struct {
	Day    string     `json:"day"`
	Trip   int        `json:"trip"`
	Orders []*Order   `json:"orders"`
	Help   []HelpCall `json:"help"`
}

// HomeDayOf reads a store's home visits of a day (YYYY-MM-DD, "" today).
func (a *App) HomeDayOf(ctx context.Context, branchID int64, day string) (*HomeDay, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	from, err := dayIn(b, day)
	if err != nil {
		return nil, err
	}
	out := &HomeDay{Day: from.Format("2006-01-02"), Trip: b.booking().HomeTrip}
	if out.Orders, err = queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.kind='service' AND o.service_type='home'
		AND o.starts_at >= $2 AND o.starts_at < $3 AND o.service_status NOT IN ('cancelled', 'no_show')
		ORDER BY o.starts_at, o.id`, branchID, from, from.AddDate(0, 0, 1)); err != nil {
		return nil, err
	}
	if out.Help, err = queryHelp(ctx, a.DB, `h.branch_id=$1 AND (h.handled_at IS NULL OR h.created_at > now() - interval '1 day')`, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the platform: countries, the check of massage at home, help ----

// HomeCountry is whether stores of a country can come to homes.
type HomeCountry struct {
	CountryCode string `json:"country_code"`
	Enabled     bool   `json:"enabled"`
	Note        string `json:"note"`
}

// HomeReviewStore is a massage store that asked to come to homes.
type HomeReviewStore struct {
	BranchID   int64      `json:"branch_id"`
	Name       string     `json:"name"`
	Country    string     `json:"country_code"`
	City       string     `json:"city"`
	Industry   string     `json:"industry"`
	Review     string     `json:"review"`
	Note       string     `json:"note"`
	AskedAt    *time.Time `json:"asked_at"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	// Licensed: its licence was checked (the platform's licence rules).
	Licensed bool `json:"licensed"`
}

// HomeAdmin is the platform's page of home visits.
type HomeAdmin struct {
	Countries []HomeCountry     `json:"countries"`
	Stores    []HomeReviewStore `json:"stores"`
	Help      []HelpCall        `json:"help"`
}

// HomeAdminOf reads the platform's page of home visits.
func (a *App) HomeAdminOf(ctx context.Context) (*HomeAdmin, error) {
	out := &HomeAdmin{Countries: []HomeCountry{}, Stores: []HomeReviewStore{}}
	rows, err := a.DB.Query(ctx, `SELECT country_code, enabled, note FROM home_countries ORDER BY country_code`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c HomeCountry
		if err := rows.Scan(&c.CountryCode, &c.Enabled, &c.Note); err != nil {
			rows.Close()
			return nil, err
		}
		out.Countries = append(out.Countries, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT b.id, b.name, b.country_code, b.city, b.business_type, b.home_review, b.home_review_note,
		b.home_asked_at, b.home_reviewed_at, `+licensedSQL+`
		FROM branches b WHERE b.home_review <> '' AND b.deleted_at IS NULL
		ORDER BY b.home_review = 'pending' DESC, b.home_asked_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s HomeReviewStore
		if err := rows.Scan(&s.BranchID, &s.Name, &s.Country, &s.City, &s.Industry, &s.Review, &s.Note, &s.AskedAt,
			&s.ReviewedAt, &s.Licensed); err != nil {
			rows.Close()
			return nil, err
		}
		out.Stores = append(out.Stores, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Help, err = queryHelp(ctx, a.DB, `h.handled_at IS NULL OR h.created_at > now() - interval '7 days'`); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveHomeCountry turns home visits on or off in a country.
func (a *App) SaveHomeCountry(ctx context.Context, in HomeCountry, actor AdminActor) error {
	in.CountryCode, in.Note = strings.ToUpper(strings.TrimSpace(in.CountryCode)), strings.TrimSpace(in.Note)
	// two letters, not any two bytes (review 5b80f72 B28b-14)
	if !countryRe.MatchString(in.CountryCode) || len([]rune(in.Note)) > 200 {
		return ErrValidation("a two-letter country and a note of up to 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO home_countries (country_code, enabled, note) VALUES ($1,$2,$3)
			ON CONFLICT (country_code) DO UPDATE SET enabled=$2, note=$3, updated_at=now()`, in.CountryCode, in.Enabled, in.Note); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "home.country", "country", 0, map[string]any{"country": in.CountryCode, "enabled": in.Enabled})
	})
}

// ReviewHome approves or rejects a massage store's home visits (Q34).
func (a *App) ReviewHome(ctx context.Context, branchID int64, ok bool, note string, actor AdminActor) error {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return ErrValidation("at most 200 characters")
	}
	status := "rejected"
	if ok {
		status = "approved"
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET home_review=$2, home_review_note=$3, home_reviewed_at=now()
			WHERE id=$1 AND home_review <> ''`, branchID, status, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := adminAudit(ctx, tx, actor, "home.reviewed", "branch", branchID, map[string]any{"status": status, "note": note}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// askHome puts a massage store that sells at homes in the platform's queue
// (Q34): not checked yet, or turned down before and asking again.
func askHome(ctx context.Context, tx pgx.Tx, branchID int64, modes []string) error {
	if !slices.Contains(modes, "home") {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE branches SET home_review='pending', home_asked_at=now(), home_review_note=''
		WHERE id=$1 AND business_type = ANY($2) AND home_review IN ('', 'rejected')`, branchID, watchedIndustries)
	return err
}
