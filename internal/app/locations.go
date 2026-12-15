package app

// Location cards (docs/CARD_MESSAGE_DESIGN.md §9). In the conversation of an
// order the rider and the customer send where they are (a rider message of
// kind "location"); in a store's chat the customer sends "my location" as a
// card naming a row of chat_locations. A location is where someone was when
// they sent it: it does not move. It has to be near the order (or the
// store), and 30 days on only "a location was sent" is left (§9.6).

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// ChatLocation is a place someone sends.
type ChatLocation struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// Acc is how exact the phone said it was, in metres; 0 for a place picked on the map.
	Acc  int    `json:"acc,omitempty"`
	Name string `json:"name,omitempty"`
	Addr string `json:"addr,omitempty"`
	Note string `json:"note,omitempty"`
}

const (
	// locationRange is how far from the order's address (or the store) a
	// location may be (§9.6): anything further is a mistake or made up.
	locationRange = 20000
	// locationKeep is how long after the conversation a location keeps its point (Q21).
	locationKeep = 30 * 24 * time.Hour
	// a card names a location sent a moment ago, never an old one
	locationFresh = time.Hour
)

var errLocationFar = Err(http.StatusUnprocessableEntity, "LOCATION_FAR", "the location is too far from the order")

// clean checks a location's shape and trims its words.
func (l *ChatLocation) clean() error {
	if math.IsNaN(l.Lat) || math.IsNaN(l.Lng) || l.Lat < -90 || l.Lat > 90 || l.Lng < -180 || l.Lng > 180 || (l.Lat == 0 && l.Lng == 0) {
		return ErrValidation("a location has a point on the map")
	}
	if l.Acc < 0 || l.Acc > 100000 {
		return ErrValidation("accuracy is in metres")
	}
	cut := func(s string, n int) string {
		s = strings.Join(strings.Fields(s), " ")
		if utf8.RuneCountInString(s) > n {
			s = string([]rune(s)[:n])
		}
		return s
	}
	l.Name, l.Addr, l.Note = cut(l.Name, 80), cut(l.Addr, 200), cut(l.Note, 100)
	return nil
}

// near says whether l is within locationRange of a point, when there is one.
func (l *ChatLocation) near(lat, lng *float64) bool {
	if lat == nil || lng == nil {
		return true
	}
	return metresBetween(LatLng{l.Lat, l.Lng}, LatLng{*lat, *lng}) <= locationRange
}

// line is what a conversation list shows for a location.
func (l *ChatLocation) line() string {
	return firstOf(l.Name, l.Addr)
}

// riderLocationBody checks a location sent in the conversation of an order:
// near the customer's pin, or the store when the order has none.
func riderLocationBody(ctx context.Context, q Querier, orderID int64, l *ChatLocation) (string, error) {
	if l == nil {
		return "", ErrValidation("a location has a point on the map")
	}
	if err := l.clean(); err != nil {
		return "", err
	}
	var lat, lng *float64
	if err := q.QueryRow(ctx, `SELECT COALESCE(o.dest_lat, b.lat), COALESCE(o.dest_lng, b.lng) FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id=$1`, orderID).Scan(&lat, &lng); err != nil {
		return "", err
	}
	if !l.near(lat, lng) {
		return "", errLocationFar
	}
	b, _ := json.Marshal(l)
	return string(b), nil
}

// riderLocation reads a location message's body; nil once it was cleared.
func riderLocation(body string) *ChatLocation {
	if body == "" {
		return nil
	}
	var l ChatLocation
	if json.Unmarshal([]byte(body), &l) != nil {
		return nil
	}
	return &l
}

// AddChatLocation keeps "my location" a customer is about to send to a store
// (§9.1, Q22); the card that follows names it. It has to be near the store.
func (a *App) AddChatLocation(ctx context.Context, customerID int64, slug string, l ChatLocation) (int64, error) {
	if err := l.clean(); err != nil {
		return 0, err
	}
	bid, err := a.ChatBranch(ctx, slug)
	if err != nil {
		return 0, err
	}
	var lat, lng *float64
	if err := a.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, bid).Scan(&lat, &lng); err != nil {
		return 0, err
	}
	if !l.near(lat, lng) {
		return 0, errLocationFar
	}
	var recent int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_locations WHERE customer_id=$1 AND created_at > now() - interval '1 hour'`,
		customerID).Scan(&recent); err != nil {
		return 0, err
	}
	if recent >= 30 {
		return 0, Err(http.StatusTooManyRequests, "CHAT_TOO_FAST", "too many locations, wait a moment")
	}
	// sealed (docs/SECURITY_DESIGN.md §6.2.3): the point and the words together
	id, err := nextID(ctx, a.DB, "chat_locations")
	if err != nil {
		return 0, err
	}
	raw, _ := json.Marshal(l)
	sealed, err := a.seal(ctx, "chat", msgWhat("chat_locations", id), raw)
	if err != nil {
		return 0, err
	}
	// the store it is for: its order desk may use it (docs/MANUAL_ADDRESS_DESIGN.md §6)
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_locations (id, customer_id, sealed, branch_id) VALUES ($1,$2,$3,$4)`, id, customerID, sealed, bid)
	return id, err
}

// locationSendable: only the customer sends their own location, a moment
// after keeping it, and only to a store (the platform's support takes none).
func locationSendable(ctx context.Context, q Querier, s cardScope, id int64) (bool, error) {
	if s.Sender != "customer" || s.CustomerID == 0 || s.BranchID == 0 || s.AnyStore {
		return false, nil
	}
	var ok bool
	// kept for this store: it was checked to be near it, and only it may open it
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_locations WHERE id=$1 AND customer_id=$2 AND cleared_at IS NULL
		AND created_at > now() - make_interval(secs => $3) AND branch_id=$4)`, id, s.CustomerID, locationFresh.Seconds(), s.BranchID).Scan(&ok)
	return ok, err
}

// viewLocations shows location cards to the customer who sent them, a store
// the customer talks to, and the platform. A cleared one says only when.
func (a *App) viewLocations(ctx context.Context, v CardViewer, cs []*CardView, _ string) error {
	for _, c := range cs {
		var owner int64
		var sealed []byte
		var at time.Time
		var cleared *time.Time
		var branch *int64
		err := a.DB.QueryRow(ctx, `SELECT customer_id, sealed, created_at, cleared_at, branch_id FROM chat_locations WHERE id=$1`, c.ID).
			Scan(&owner, &sealed, &at, &cleared, &branch)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		switch v.Kind {
		case "customer":
			if owner != v.CustomerID {
				continue
			}
		case "store":
			// only the store it was sent to (B27-8): talking with the
			// customer is not enough to open what they sent another store
			if branch == nil || *branch != v.BranchID {
				continue
			}
			var ok bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_threads WHERE branch_id=$1 AND customer_id=$2)`,
				v.BranchID, owner).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		c.CreatedAt = &at
		// cleared, or its key gone: only "a location was sent"
		var l ChatLocation
		if cleared != nil || sealed == nil || json.Unmarshal([]byte(a.openedOr(ctx, msgWhat("chat_locations", c.ID), sealed)), &l) != nil {
			c.State = "expired"
			continue
		}
		c.Loc, c.State = &l, "ok"
		c.Name = l.line()
	}
	return nil
}

// clearOldLocations takes the point and the words out of locations whose
// conversation ended 30 days ago (run daily with the other clean-ups).
func (a *App) clearOldLocations(ctx context.Context) error {
	if _, err := a.DB.Exec(ctx, `UPDATE chat_locations SET sealed=NULL, cleared_at=now()
		WHERE cleared_at IS NULL AND created_at < now() - make_interval(secs => $1)`, locationKeep.Seconds()); err != nil {
		return err
	}
	keep := a.riderChatWindow() + locationKeep
	if _, err := a.DB.Exec(ctx, `UPDATE rider_messages m SET body='', sealed=NULL FROM rider_threads t
		WHERE t.order_id = m.order_id AND m.kind='location' AND (m.body <> '' OR m.sealed IS NOT NULL)
		  AND t.ended_at IS NOT NULL AND t.ended_at < now() - make_interval(secs => $1)`, keep.Seconds()); err != nil {
		return err
	}
	// the lists named the place when it was the last message
	if _, err := a.DB.Exec(ctx, `UPDATE rider_threads SET last_text='', last_sealed=NULL WHERE last_kind='location' AND (last_text <> '' OR last_sealed IS NOT NULL)
		AND ended_at IS NOT NULL AND ended_at < now() - make_interval(secs => $1)`, keep.Seconds()); err != nil {
		return err
	}
	_, err := a.DB.Exec(ctx, `UPDATE chat_threads SET last_text='', last_sealed=NULL WHERE last_kind='card:loc' AND (last_text <> '' OR last_sealed IS NOT NULL)
		AND last_at < now() - make_interval(secs => $1)`, locationKeep.Seconds())
	return err
}
