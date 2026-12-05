package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/CARD_MESSAGE_DESIGN.md §9: in the conversation of an order the rider
// and the customer send where they are. A location does not move, it has to
// be near the order, and 30 days after the conversation only "a location was
// sent" is left.
func TestRiderLocation(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cust := riderChatOrder(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE orders SET dest_lat=14.5547, dest_lng=121.0244, address_line='Ayala Tower 1' WHERE id=$1`, o.ID)
	noErr(t, err)
	cu, r1 := app.RiderChatViewer{CustomerID: cust}, app.RiderChatViewer{RiderID: s.rider1}

	// the rider at the gate, about 200 m from the house
	m, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "location", ClientID: "l1",
		Loc: &app.ChatLocation{Lat: 14.5565, Lng: 121.0244, Acc: 12, Name: "  Gate   2 ", Note: "at the guard house"}})
	noErr(t, err)
	if m.Kind != "location" || m.Body != "" || m.Loc == nil || m.Loc.Name != "Gate 2" || m.Loc.Acc != 12 || m.Loc.Note != "at the guard house" {
		t.Fatalf("the rider's location: %+v", m)
	}
	// the customer picks a place on the map, the same message once
	for range 2 {
		m, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "location", ClientID: "l2",
			Loc: &app.ChatLocation{Lat: 14.5550, Lng: 121.0250, Addr: "Lobby B"}})
		noErr(t, err)
	}
	if m.Sender != "customer" || m.Loc == nil || m.Loc.Addr != "Lobby B" || m.Loc.Acc != 0 {
		t.Fatalf("the customer's location: %+v", m)
	}
	// far from the order, or no point at all
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "location", Loc: &app.ChatLocation{Lat: 14.83, Lng: 121.0244}})
	wantCode(t, err, "LOCATION_FAR")
	for _, l := range []*app.ChatLocation{nil, {}, {Lat: 91, Lng: 121}, {Lat: 14.55, Lng: 121.02, Acc: -1}} {
		_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "location", Loc: l})
		wantCode(t, err, "VALIDATION")
	}

	// both read them, beside the order's address
	for _, v := range []app.RiderChatViewer{cu, r1, {BranchID: s.branchID}} {
		view, err := a.RiderChat(ctx, v, o.ID, 0)
		noErr(t, err)
		if view.Dest == nil || view.Dest.Addr != "Ayala Tower 1" || view.Dest.Lat != 14.5547 {
			t.Fatalf("the order's address: %+v", view.Dest)
		}
		var locs int
		for _, m := range view.Messages {
			if m.Kind == "location" {
				locs++
				if m.Loc == nil || m.Body != "" {
					t.Fatalf("a location: %+v", m)
				}
			}
		}
		if locs != 2 {
			t.Fatalf("%d locations", locs)
		}
	}
	// kept sealed (docs/SECURITY_DESIGN.md §6.2.3): the messages and the list's line
	var last, lastText string
	var lastSealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind, last_text, last_sealed FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&last, &lastText, &lastSealed))
	if last != "location" || lastText != "" || a.LastWords(ctx, "rider_threads", o.ID, lastText, lastSealed) != "Lobby B" {
		t.Fatalf("the list: %s %q", last, lastText)
	}
	var plain int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_messages WHERE order_id=$1 AND kind='location' AND (body <> '' OR sealed IS NULL
		OR position('Gate' in encode(sealed, 'escape')) > 0)`, o.ID).Scan(&plain))
	if plain != 0 {
		t.Fatalf("%d locations kept as they were sent", plain)
	}

	// kept while the conversation can be read, gone 30 days after it ended
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '20 days' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if n := riderLocations(t, o.ID); n != 2 {
		t.Fatalf("cleared too soon: %d", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '40 days' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if n := riderLocations(t, o.ID); n != 0 {
		t.Fatalf("%d locations left", n)
	}
	view, err := a.RiderChat(ctx, app.RiderChatViewer{Admin: true}, o.ID, 0)
	noErr(t, err)
	for _, m := range view.Messages {
		if m.Kind == "location" && (m.Loc != nil || m.Body != "") {
			t.Fatalf("a cleared location: %+v", m)
		}
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_text, last_sealed FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&lastText, &lastSealed))
	if lastText != "" || lastSealed != nil {
		t.Fatalf("the list still names the place: %q %v", lastText, lastSealed)
	}
}

// riderLocations counts the location messages of an order that still have their point.
func riderLocations(t *testing.T, orderID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM rider_messages WHERE order_id=$1 AND kind='location' AND (body <> '' OR sealed IS NOT NULL)`,
		orderID).Scan(&n))
	return n
}

// §9.1, Q22: in a store's chat the customer sends "my location" as a card.
// It is kept first, near the store; only its owner sends it, only to a store,
// and only a moment after keeping it.
func TestStoreChatLocation(t *testing.T) {
	s := newStore(t, false)
	other := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.5547, lng=121.0244 WHERE id=$1`, s.branchID)
	noErr(t, err)
	cust, _ := customer(t)
	someone, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID)

	_, err = a.AddChatLocation(ctx, cust, s.slug, app.ChatLocation{Lat: 14.9, Lng: 121.0244})
	wantCode(t, err, "LOCATION_FAR")
	_, err = a.AddChatLocation(ctx, cust, s.slug, app.ChatLocation{Lat: 0, Lng: 0})
	wantCode(t, err, "VALIDATION")
	id, err := a.AddChatLocation(ctx, cust, s.slug, app.ChatLocation{Lat: 14.5560, Lng: 121.0230, Acc: 30, Name: "Greenbelt 5", Note: "  can I pick up here? "})
	noErr(t, err)
	card := []app.CardRef{{K: "loc", ID: id}}

	// the customer sends it to the store
	chatText(t, cIM, bIM, "在吗", "")
	_, err = chatCards(t, cIM, bIM, card, "")
	noErr(t, err)
	var last, lastText string
	var lastSealed []byte
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id, last_kind, last_text, last_sealed FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cust).
		Scan(&thread, &last, &lastText, &lastSealed))
	if last != "card:loc" || lastText != "" || a.LastWords(ctx, "chat_threads", thread, lastText, lastSealed) != "Greenbelt 5" {
		t.Fatalf("the store's list: %s %q", last, lastText)
	}
	// the location itself is kept sealed
	var kept []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT sealed FROM chat_locations WHERE id=$1`, id).Scan(&kept))
	if len(kept) == 0 || strings.Contains(string(kept), "Greenbelt") || strings.Contains(string(kept), "14.556") {
		t.Fatalf("the location is kept as it was sent: %q", kept)
	}
	// nobody else sends it: not another customer, not the store, not to the platform
	_, err = chatCards(t, fmt.Sprintf("c_%d", someone), bIM, card, "")
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, bIM, cIM, card, fmt.Sprintf(`{"uid":%d}`, ownerID(t, s)))
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, cIM, "p_1", card, "")
	wantCode(t, err, "CARD_NOT_HERE")
	// a location kept long ago is not sent again
	_, err = a.DB.Exec(ctx, `UPDATE chat_locations SET created_at = now() - interval '2 hours' WHERE id=$1`, id)
	noErr(t, err)
	_, err = chatCards(t, cIM, bIM, card, "")
	wantCode(t, err, "CARD_NOT_HERE")

	// who sees it: the customer, the store they talk to, the platform
	for _, v := range []app.CardViewer{{Kind: "customer", CustomerID: cust}, {Kind: "store", BranchID: s.branchID}, {Kind: "platform"}} {
		vs, err := a.CardViews(ctx, v, card, "zh")
		noErr(t, err)
		if c := vs[0]; c.State != "ok" || c.Loc == nil || c.Loc.Lat != 14.5560 || c.Loc.Note != "can I pick up here?" || c.Name != "Greenbelt 5" || c.CreatedAt == nil {
			t.Fatalf("%s sees %+v", v.Kind, c)
		}
	}
	for _, v := range []app.CardViewer{{Kind: "customer", CustomerID: someone}, {Kind: "store", BranchID: other.branchID}} {
		vs, err := a.CardViews(ctx, v, card, "zh")
		noErr(t, err)
		if vs[0].Loc != nil || vs[0].State == "ok" {
			t.Fatalf("%s sees someone else's location: %+v", v.Kind, vs[0])
		}
	}

	// 30 days on, only "a location was sent"
	_, err = a.DB.Exec(ctx, `UPDATE chat_locations SET created_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_threads SET last_at = now() - interval '31 days' WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cust)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_text, last_sealed FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cust).
		Scan(&lastText, &lastSealed))
	if lastText != "" || lastSealed != nil {
		t.Fatalf("the store's list still names the place: %q", lastText)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT sealed FROM chat_locations WHERE id=$1`, id).Scan(&kept))
	if kept != nil {
		t.Fatalf("not cleared: %q", kept)
	}
	vs, err := a.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, card, "zh")
	noErr(t, err)
	if c := vs[0]; c.State != "expired" || c.Loc != nil || c.CreatedAt == nil {
		t.Fatalf("a cleared location: %+v", c)
	}
}
