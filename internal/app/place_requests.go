package app

// Asking the customer where (docs/MANUAL_ADDRESS_DESIGN.md §7, §10, §11).
//
// The order desk sends the customer a link; the customer opens it on the
// phone, with no account, and puts the pin where they are. The desk sees the
// answer within seconds and the pin goes there. Placed with the link, the
// order takes the pin the customer gives until the rider picks the food up;
// the fee stays what it was when the order was placed (Q12: no money moves).
//
// The page says nothing of the order: the store's name and logo only, since
// links get forwarded. Only the token's hash is kept; what the customer
// answered is sealed with the month's chat key, as a location sent in the
// chat is (docs/SECURITY_DESIGN.md §6.2.3).
//
// The rider's drop (§11): where the rider's phone was when "delivered" was
// pressed, from the positions taken while on duty (no new permission).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// placeRequestTTL: how long a link may be answered (Q3)
	placeRequestTTL = 2 * time.Hour
	// placeRequestsPerDay: links one store makes in 24 hours
	placeRequestsPerDay = 300
	// placeAnswersMax: how often one link may be answered
	placeAnswersMax = 10
	// placeMovedFar: the customer's pin this far from the one staff chose is said (§7.1)
	placeMovedFar = 150
	// dropRecent, dropAccuracy: the rider's position when "delivered" was pressed (§11.1)
	dropRecent   = 2 * time.Minute
	dropAccuracy = 50
	// dropMoves: an unsure pin moves to the drop when within this (§11.2)
	dropMoves = 3000
	// dropMatches: a sure pin and a drop this close agree (§11.2)
	dropMatches = 150
)

// PlaceAnswer is where the customer says they are.
type PlaceAnswer struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// Acc: how exact the phone said it was, in metres; 0 for a place picked on the map
	Acc int `json:"acc,omitempty"`
	// the place picked, when one was: its name, its street address, Google's id
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
	PlaceID string `json:"place_id,omitempty"`
	// for the rider: the unit, and how to find the door
	Unit string `json:"unit,omitempty"`
	Note string `json:"note,omitempty"`
}

func (p *PlaceAnswer) clean() error {
	if !validLatLng(LatLng{p.Lat, p.Lng}) || (p.Lat == 0 && p.Lng == 0) {
		return ErrValidation("a location has a point on the map")
	}
	if p.Acc < 0 || p.Acc > 100000 {
		return ErrValidation("accuracy is in metres")
	}
	cut := func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		if utf8.RuneCountInString(s) > n {
			s = string([]rune(s)[:n])
		}
		return s
	}
	p.Name, p.Address, p.PlaceID = cut(p.Name, 120), cut(p.Address, 200), cut(p.PlaceID, 300)
	p.Unit, p.Note = cut(p.Unit, 100), cut(p.Note, 200)
	return nil
}

// PlaceRequest is a link as the order desk sees it.
type PlaceRequest struct {
	ID int64 `json:"id"`
	// Token is given once, when the link is made; the page is /l/<token>.
	Token      string       `json:"token,omitempty"`
	Phone      string       `json:"phone"`
	OrderID    *int64       `json:"order_id"`
	CreatedAt  time.Time    `json:"created_at"`
	ExpiresAt  time.Time    `json:"expires_at"`
	Answers    int          `json:"answers"`
	AnsweredAt *time.Time   `json:"answered_at"`
	Answer     *PlaceAnswer `json:"answer"`
}

var (
	errPlaceLinkGone   = Err(http.StatusGone, "LINK_EXPIRED", "this link has expired, ask the store for a new one")
	errPlaceLinkClosed = Err(http.StatusGone, "LINK_CLOSED", "the order is on its way, call the store to change where it goes")
)

// newPlaceToken makes a link's token (128 random bits) and its hash.
func newPlaceToken() (string, []byte) {
	t := base64.RawURLEncoding.EncodeToString(randomBytes(16))
	return t, hashToken(t)
}

// NewPlaceRequest makes a link for the customer of this number to say where
// they are. The caller checked the staff member may take orders.
func (a *App) NewPlaceRequest(ctx context.Context, branchID, brandID, staffID int64, phone string) (*PlaceRequest, error) {
	var out *PlaceRequest
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = newPlaceRequest(ctx, tx, branchID, brandID, staffID, phone)
		return err
	})
	return out, err
}

func newPlaceRequest(ctx context.Context, tx pgx.Tx, branchID, brandID, staffID int64, phone string) (*PlaceRequest, error) {
	phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(phone))
	if !memberPhoneRe.MatchString(phone) {
		return nil, Err(http.StatusUnprocessableEntity, "PHONE_REQUIRED", "a phone number is required")
	}
	brand, err := memberBrand(ctx, tx, branchID, brandID)
	if err != nil {
		return nil, err
	}
	// one store's links go one at a time, so the daily count holds
	if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
		return nil, err
	}
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM place_requests WHERE branch_id=$1 AND created_at > now() - interval '24 hours'`,
		branchID).Scan(&today); err != nil {
		return nil, err
	}
	if today >= placeRequestsPerDay {
		return nil, Err(http.StatusTooManyRequests, "PLACE_LINK_LIMIT", "too many location links today")
	}
	token, hash := newPlaceToken()
	out := &PlaceRequest{Token: token, Phone: phone}
	err = tx.QueryRow(ctx, `INSERT INTO place_requests (branch_id, brand_id, token_hash, phone, created_by, expires_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, 0), now() + make_interval(secs => $6)) RETURNING id, created_at, expires_at`,
		branchID, brand, hash, phone, staffID, placeRequestTTL.Seconds()).Scan(&out.ID, &out.CreatedAt, &out.ExpiresAt)
	return out, wrap("new place request", err)
}

// DeskPlaceRequest is a link of this store, with the answer once there is one.
func (a *App) DeskPlaceRequest(ctx context.Context, branchID, id int64) (*PlaceRequest, error) {
	r := &PlaceRequest{ID: id}
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT phone, order_id, created_at, expires_at, answers, answered_at, sealed
		FROM place_requests WHERE id=$1 AND branch_id=$2`, id, branchID).
		Scan(&r.Phone, &r.OrderID, &r.CreatedAt, &r.ExpiresAt, &r.Answers, &r.AnsweredAt, &sealed)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Answer = a.placeAnswer(ctx, id, sealed)
	return r, nil
}

func (a *App) placeAnswer(ctx context.Context, id int64, sealed []byte) *PlaceAnswer {
	if sealed == nil {
		return nil
	}
	var p PlaceAnswer
	if json.Unmarshal([]byte(a.openedOr(ctx, msgWhat("place_requests", id), sealed)), &p) != nil || !validLatLng(LatLng{p.Lat, p.Lng}) {
		return nil
	}
	return &p
}

// PlaceAsk is what the customer's page shows: the store, never the order.
type PlaceAsk struct {
	// State: open; expired (the 2 hours passed, or answered too often); closed (the rider has the food)
	State     string    `json:"state"`
	StoreName string    `json:"store_name"`
	LogoURL   string    `json:"logo_url"`
	Country   string    `json:"country"`
	Currency  string    `json:"currency"`
	Lat       *float64  `json:"lat"`
	Lng       *float64  `json:"lng"`
	ExpiresAt time.Time `json:"expires_at"`
	// Answer: what this link was answered with before, to start from
	Answer *PlaceAnswer `json:"answer,omitempty"`
}

type placeRow struct {
	id, branchID int64
	orderID      *int64
	expires      time.Time
	answers      int
	sealed       []byte
	phone        string
}

// placeAskRow reads a link by its token: the link, and what the page shows of the store.
func placeAskRow(ctx context.Context, q Querier, token string, lock bool) (*placeRow, *PlaceAsk, error) {
	if token == "" || len(token) > 64 {
		return nil, nil, ErrNotFound
	}
	sql := `SELECT r.id, r.branch_id, r.order_id, r.expires_at, r.answers, r.sealed, r.phone,
		COALESCE(br.name, b.name), COALESCE(NULLIF(br.logo_url, ''), ct.published->>'logo_url', ''), b.country_code, b.currency, b.lat, b.lng
		FROM place_requests r JOIN branches b ON b.id = r.branch_id
		LEFT JOIN brands br ON br.id = r.brand_id
		LEFT JOIN channel_templates ct ON ct.branch_id = b.id AND ct.channel = 'delivery'
		WHERE r.token_hash = $1`
	if lock {
		sql += ` FOR UPDATE OF r`
	}
	r, ask := &placeRow{}, &PlaceAsk{State: "open"}
	err := q.QueryRow(ctx, sql, hashToken(token)).Scan(&r.id, &r.branchID, &r.orderID, &r.expires, &r.answers, &r.sealed, &r.phone,
		&ask.StoreName, &ask.LogoURL, &ask.Country, &ask.Currency, &ask.Lat, &ask.Lng)
	if isNoRows(err) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	ask.ExpiresAt = r.expires
	if time.Now().After(r.expires) || r.answers >= placeAnswersMax {
		ask.State = "expired"
	}
	if r.orderID != nil {
		var open bool
		if err := q.QueryRow(ctx, `SELECT `+pinMovable+` FROM orders o WHERE o.id=$1`, *r.orderID).Scan(&open); err != nil {
			return nil, nil, err
		}
		if !open {
			ask.State = "closed"
		}
	}
	return r, ask, nil
}

// pinMovable: an order whose food has not left with the rider (nor was
// refused or cancelled) may still have its pin moved (§7.3).
const pinMovable = `(o.service_type = 'delivery' AND o.fulfillment_status IN ('none', 'awaiting_handoff')
	AND o.acceptance_status NOT IN ('rejected', 'cancelled', 'expired') AND o.closed_at IS NULL)`

// PlaceAsk is the customer's page for a link.
func (a *App) PlaceAsk(ctx context.Context, token string) (*PlaceAsk, error) {
	r, ask, err := placeAskRow(ctx, a.DB, token, false)
	if err != nil {
		return nil, err
	}
	if ask.State == "open" {
		ask.Answer = a.placeAnswer(ctx, r.id, r.sealed)
	}
	return ask, nil
}

// AnswerPlace keeps where the customer says they are. On an order not yet
// picked up, the pin moves there.
func (a *App) AnswerPlace(ctx context.Context, token string, in PlaceAnswer) (*PlaceAsk, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var ask *PlaceAsk
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		r, got, err := placeAskRow(ctx, tx, token, true)
		if err != nil {
			return err
		}
		switch got.State {
		case "expired":
			return errPlaceLinkGone
		case "closed":
			return errPlaceLinkClosed
		}
		// near the store: a slip of the finger to another country is not where the food goes
		if got.Lat != nil && got.Lng != nil && metresBetween(LatLng{in.Lat, in.Lng}, LatLng{*got.Lat, *got.Lng}) > locationRange*5 {
			return Err(http.StatusUnprocessableEntity, "PLACE_TOO_FAR", "that is too far from the store")
		}
		raw, _ := json.Marshal(in)
		sealed, err := a.seal(ctx, "chat", msgWhat("place_requests", r.id), raw)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE place_requests SET sealed=$2, answers=answers + 1, answered_at=now() WHERE id=$1`,
			r.id, sealed); err != nil {
			return err
		}
		if r.orderID != nil {
			if err := movePin(ctx, tx, *r.orderID, LatLng{in.Lat, in.Lng}, "link", Actor{Type: "customer"}, &in); err != nil {
				return err
			}
		}
		got.Answer = &in
		ask = got
		return nil
	})
	return ask, err
}

// hangPlaceRequest puts the link the desk sent on the order just placed; an
// order whose place staff were not sure of gets a link of its own, for the
// confirmation sent to the customer (§10). The token of a new link is
// returned (only then is it known).
func hangPlaceRequest(ctx context.Context, tx pgx.Tx, branchID, brandID, staffID, orderID int64, phone string, reqID int64, unsure bool) (string, error) {
	if reqID != 0 {
		var answered bool
		err := tx.QueryRow(ctx, `UPDATE place_requests SET order_id=$1 WHERE id=$2 AND branch_id=$3 AND order_id IS NULL
			AND phone=$4 AND expires_at > now() RETURNING answered_at IS NOT NULL`, orderID, reqID, branchID, phone).Scan(&answered)
		if err != nil && !isNoRows(err) {
			return "", wrap("hang place request", err)
		}
		if err == nil {
			if answered {
				// placed on the point the customer gave: that is where the address is
				var memberID *int64
				var at LatLng
				var line, source string
				if err := tx.QueryRow(ctx, `SELECT member_id, dest_lat, dest_lng, address_line, pin_source FROM orders WHERE id=$1`,
					orderID).Scan(&memberID, &at[0], &at[1], &line, &source); err != nil {
					return "", wrap("hang place request", err)
				}
				if source == "link" {
					if err := teachPin(ctx, tx, branchID, memberID, line, at, "link"); err != nil {
						return "", err
					}
				}
			}
			return "", nil
		}
	}
	if !unsure {
		return "", nil
	}
	r, err := newPlaceRequest(ctx, tx, branchID, brandID, staffID, phone)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `UPDATE place_requests SET order_id=$1 WHERE id=$2`, orderID, r.ID)
	return r.Token, wrap("hang place request", err)
}

// movePin takes an order's pin to where the customer said the place is
// (source link), and teaches it to the number's saved address and to the
// address book (§11.3). (The rider's drop comes after "delivered", past
// pinMovable: that is dropPin.) The fee stays; the order's
// log says which area the new pin is in, so staff see a difference (Q12).
func movePin(ctx context.Context, tx pgx.Tx, orderID int64, to LatLng, source string, actor Actor, ans *PlaceAnswer) error {
	var branchID int64
	var memberID *int64
	var from LatLng
	var line, zoneWas string
	var fee int64
	err := tx.QueryRow(ctx, `SELECT o.branch_id, o.member_id, o.dest_lat, o.dest_lng, o.address_line, o.zone_name, o.delivery_fee
		FROM orders o WHERE o.id=$1 AND `+pinMovable+` AND o.dest_lat IS NOT NULL FOR UPDATE`, orderID).
		Scan(&branchID, &memberID, &from[0], &from[1], &line, &zoneWas, &fee)
	if isNoRows(err) {
		return nil // gone with the rider, or never had a pin: nothing to move
	}
	if err != nil {
		return wrap("move pin", err)
	}
	set := `dest_lat=$2, dest_lng=$3, pin_source=$4, pin_unsure=false, pin_moved_at=now(), version=version+1, updated_at=now()`
	args := []any{orderID, to[0], to[1], source}
	if ans != nil {
		// what the customer wrote fills only what is still empty
		set += `, address_unit = CASE WHEN address_unit = '' THEN $5 ELSE address_unit END,
			address_note = CASE WHEN address_note = '' THEN $6 ELSE address_note END`
		args = append(args, ans.Unit, ans.Note)
	}
	zone, err := zoneOfPoint(ctx, tx, branchID, to)
	if err != nil {
		return err
	}
	var zoneNow string
	var zoneFee *int64
	if zone != nil {
		zoneNow, zoneFee = zone.Name, &zone.Fee
	}
	args = append(args, zoneNow, zoneFee)
	set += `, pin_zone=$` + strconv.Itoa(len(args)-1) + `, pin_zone_fee=$` + strconv.Itoa(len(args))
	if _, err := tx.Exec(ctx, `UPDATE orders SET `+set+` WHERE id=$1`, args...); err != nil {
		return wrap("move pin", err)
	}
	detail := map[string]any{"source": source, "from": from, "to": to, "metres": int(math.Round(metresBetween(from, to))),
		"zone_was": zoneWas, "fee": fee}
	if zone != nil {
		detail["zone_now"], detail["zone_fee"] = zone.Name, zone.Fee
	} else {
		detail["zone_now"] = ""
	}
	if err := audit(ctx, tx, branchID, orderID, actor, "order.pin_moved", detail); err != nil {
		return err
	}
	if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID}); err != nil {
		return err
	}
	return teachPin(ctx, tx, branchID, memberID, line, to, source)
}

// teachPin writes a confirmed point back: the number's saved address (and
// the member's own, when it is that one) and the address book's entry of the
// line, which is marked as confirmed (customer, rider) and moves to the point
// unless it is a place Google names, or the platform's own.
func teachPin(ctx context.Context, tx pgx.Tx, branchID int64, memberID *int64, line string, to LatLng, source string) error {
	if memberID != nil {
		if _, err := tx.Exec(ctx, `UPDATE store_member_addresses SET lat=$3, lng=$4, pin_source=$5, pin_confirmed_at=now(),
			drop_lat=NULL, drop_lng=NULL, drop_at=NULL
			WHERE member_id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, to[0], to[1], source); err != nil {
			return wrap("teach member address", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE store_members SET lat=$3, lng=$4, pin_source=$5
			WHERE id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, to[0], to[1], source); err != nil {
			return wrap("teach member", err)
		}
	}
	confirmed := "customer"
	if source == "rider" {
		confirmed = "rider"
	}
	id, err := bookEntryOf(ctx, tx, branchID, line, "")
	if err != nil || id == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE address_book SET confirmed=$2, confirmed_at=now(),
		lat = CASE WHEN place_id = '' AND source IN ('staff', 'customer') THEN $3 ELSE lat END,
		lng = CASE WHEN place_id = '' AND source IN ('staff', 'customer') THEN $4 ELSE lng END,
		updated_at = now()
		WHERE id=$1`, id, confirmed, to[0], to[1])
	return wrap("teach address book", err)
}

// bookEntryOf is the address book's entry of an address delivered to from
// this store: by Google's id of the place, else by the line; 0 when none.
func bookEntryOf(ctx context.Context, q Querier, branchID int64, line, placeID string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT a.id FROM address_book a JOIN branches b ON b.id = $1
		WHERE a.country_code = b.country_code AND a.province = b.province AND a.city = b.city
		AND (($3 <> '' AND a.place_id = $3) OR a.line_key = addr_key($2))
		ORDER BY ($3 <> '' AND a.place_id = $3) DESC, a.id LIMIT 1`, branchID, line, placeID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, wrap("address book entry", err)
}

// dropPin keeps where the rider was when the order was delivered, and learns
// from it (§11.2): an unsure pin within 3 km moves there; a sure pin that
// agrees counts one more drop for its place; one that does not is reported
// for the platform to check, and staff see it beside the saved address.
// A rider whose phone gave no exact position recently leaves nothing.
func dropPin(ctx context.Context, tx pgx.Tx, orderID, riderID int64) error {
	var branchID int64
	var memberID *int64
	var dest LatLng
	var unsure bool
	var line, placeID string
	err := tx.QueryRow(ctx, `SELECT branch_id, member_id, dest_lat, dest_lng, pin_unsure, address_line, place_id FROM orders
		WHERE id=$1 AND service_type='delivery' AND dest_lat IS NOT NULL AND drop_lat IS NULL`, orderID).
		Scan(&branchID, &memberID, &dest[0], &dest[1], &unsure, &line, &placeID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return wrap("drop pin", err)
	}
	var at LatLng
	var acc float64
	err = tx.QueryRow(ctx, `SELECT lat, lng, COALESCE(accuracy, 0) FROM rider_tracks WHERE user_id=$1
		AND at > now() - make_interval(secs => $2) AND accuracy IS NOT NULL AND accuracy <= $3 ORDER BY at DESC LIMIT 1`,
		riderID, dropRecent.Seconds(), dropAccuracy).Scan(&at[0], &at[1], &acc)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return wrap("rider's drop", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET drop_lat=$2, drop_lng=$3, drop_acc_m=$4 WHERE id=$1`,
		orderID, at[0], at[1], int(math.Round(acc))); err != nil {
		return wrap("keep drop", err)
	}
	d := metresBetween(dest, at)
	book, err := bookEntryOf(ctx, tx, branchID, line, placeID)
	if err != nil {
		return err
	}
	switch {
	case unsure && d <= dropMoves:
		// the rider found it: this is where it is
		if _, err := tx.Exec(ctx, `UPDATE orders SET dest_lat=$2, dest_lng=$3, pin_source='rider', pin_unsure=false,
			pin_moved_at=now() WHERE id=$1`, orderID, at[0], at[1]); err != nil {
			return wrap("drop pin", err)
		}
		if err := audit(ctx, tx, branchID, orderID, Actor{Type: "rider", ID: riderID}, "order.pin_moved",
			map[string]any{"source": "rider", "from": dest, "to": at, "metres": int(math.Round(d))}); err != nil {
			return err
		}
		return teachPin(ctx, tx, branchID, memberID, line, at, "rider")
	case !unsure && d <= dropMatches:
		if book == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE address_book SET drops = drops + 1 WHERE id=$1`, book)
		return wrap("count drop", err)
	}
	// far from the pin: nothing moves by itself
	if memberID != nil && !unsure {
		if _, err := tx.Exec(ctx, `UPDATE store_member_addresses SET drop_lat=$3, drop_lng=$4, drop_at=now()
			WHERE member_id=$1 AND addr_key(address_line) = addr_key($2)`, *memberID, line, at[0], at[1]); err != nil {
			return wrap("keep member drop", err)
		}
	}
	if book == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO address_book_reports (book_id, rider_id, order_id, reason, note, lat, lng)
		VALUES ($1, $2, $3, 'drop', '', $4, $5) ON CONFLICT (book_id, order_id) WHERE order_id IS NOT NULL DO NOTHING`,
		book, riderID, orderID, at[0], at[1]); err != nil {
		return wrap("report drop", err)
	}
	_, err = tx.Exec(ctx, `UPDATE address_book SET held = true WHERE id=$1 AND NOT held
		AND (SELECT count(*) FROM address_book_reports WHERE book_id=$1 AND status='open') >= $2`, book, placeReportsToHold)
	return wrap("hold place", err)
}

// zoneOfPoint is the store's delivery area a point is in, as an order would
// be placed there (with the store's tolerance); nil outside all of them.
func zoneOfPoint(ctx context.Context, q Querier, branchID int64, at LatLng) (*Zone, error) {
	var tol int
	if err := q.QueryRow(ctx, `SELECT zone_tolerance_m FROM branches WHERE id=$1`, branchID).Scan(&tol); err != nil {
		return nil, wrap("zone tolerance", err)
	}
	zones, err := loadZones(ctx, q, branchID, true)
	if err != nil {
		return nil, err
	}
	if hit, _ := matchZone(zones, at, tol); hit != nil {
		return hit.Zone, nil
	}
	return nil, nil
}
