package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/MANUAL_ADDRESS_DESIGN.md batch 2: the location link (§7), "位置待确认"
// (§10), the rider's drop (§11) and what the address book learns from them.

// placeShop is a store on the map with two areas: Z (₱50) around the store,
// C (₱89) east of it.
func placeShop(t *testing.T) *pickShop {
	t.Helper()
	p := newPickShop(t)
	_, err := mapsOn().SaveZone(context.Background(), p.branchID, 0, app.ZoneInput{Name: "C", Fee: 8900, Active: true,
		Polygon: app.Polygon{p.at(3000, -3000), p.at(6000, -3000), p.at(6000, 3000), p.at(3000, 3000)}})
	noErr(t, err)
	return p
}

// staffOrder places a delivery at the desk for phone, at the pin given.
func (p *pickShop) staffOrder(t *testing.T, phone, line, pin string, at app.LatLng, unsure bool, req int64) *app.StaffOrder {
	t.Helper()
	m := app.MemberInput{Phone: phone, Source: "wechat", AddressLine: line, Lat: &at[0], Lng: &at[1], PinSource: pin}
	out, err := mapsOn().PlaceStaffOrder(context.Background(), p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m,
		ServiceType: "delivery", Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}, PinUnsure: unsure, PlaceRequestID: req})
	noErr(t, err)
	return out
}

type pinRow struct {
	lat, lng    float64
	source      string
	unsure      bool
	moved       bool
	zone        *string
	zoneFee     *int64
	fee         int64
	dropLat     *float64
	addrSource  string
	addrSure    bool
	addrDropLat *float64
}

func pinOf(t *testing.T, orderID int64) pinRow {
	t.Helper()
	var r pinRow
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT o.dest_lat, o.dest_lng, o.pin_source, o.pin_unsure,
		o.pin_moved_at IS NOT NULL, o.pin_zone, o.pin_zone_fee, o.delivery_fee, o.drop_lat,
		ad.pin_source, ad.pin_confirmed_at IS NOT NULL, ad.drop_lat
		FROM orders o JOIN store_member_addresses ad ON ad.member_id = o.member_id AND lower(ad.address_line) = lower(o.address_line)
		WHERE o.id=$1`, orderID).Scan(&r.lat, &r.lng, &r.source, &r.unsure, &r.moved, &r.zone, &r.zoneFee, &r.fee, &r.dropLat,
		&r.addrSource, &r.addrSure, &r.addrDropLat))
	return r
}

func bookOf(t *testing.T, branchID int64, line string) (confirmed string, drops, reports int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT a.confirmed, a.drops,
		(SELECT count(*) FROM address_book_reports r WHERE r.book_id = a.id AND r.reason = 'drop' AND r.status = 'open')
		FROM address_book a JOIN branches b ON b.id = $1
		WHERE a.country_code = b.country_code AND a.province = b.province AND a.city = b.city AND a.line_key = addr_key($2)`,
		branchID, line).Scan(&confirmed, &drops, &reports))
	return
}

func near(a, b float64) bool { return a-b < 1e-7 && b-a < 1e-7 }

func TestPlaceRequest(t *testing.T) {
	p := placeShop(t)
	other := newStore(t, false)
	ctx, a := context.Background(), mapsOn()
	_, phone := customer(t)

	_, err := a.NewPlaceRequest(ctx, p.branchID, 0, 0, "call me")
	wantCode(t, err, "PHONE_REQUIRED")
	r, err := a.NewPlaceRequest(ctx, p.branchID, 0, 0, phone)
	noErr(t, err)
	if len(r.Token) < 20 || r.Answer != nil || r.ExpiresAt.Sub(r.CreatedAt) != 2*time.Hour {
		t.Fatalf("new link: %+v", r)
	}

	// the customer's page: the store, never the order or the number
	ask, err := a.PlaceAsk(ctx, r.Token)
	noErr(t, err)
	raw, _ := json.Marshal(ask)
	if ask.State != "open" || ask.StoreName == "" || ask.Lat == nil || strings.Contains(string(raw), phone[4:]) {
		t.Fatalf("the page: %s", raw)
	}
	_, err = a.PlaceAsk(ctx, r.Token+"x")
	if err != app.ErrNotFound {
		t.Fatalf("a wrong token: %v", err)
	}

	// another country is a slip of the finger
	_, err = a.AnswerPlace(ctx, r.Token, app.PlaceAnswer{Lat: p.base[0] + 1, Lng: p.base[1]})
	wantCode(t, err, "PLACE_TOO_FAR")
	at := p.at(500, 500)
	_, err = a.AnswerPlace(ctx, r.Token, app.PlaceAnswer{Lat: at[0], Lng: at[1], Acc: 12, Unit: "12F", Note: "lobby by the lift"})
	noErr(t, err)
	// the desk sees it; another store does not; it is kept sealed
	d, err := a.DeskPlaceRequest(ctx, p.branchID, r.ID)
	noErr(t, err)
	if d.Answer == nil || !near(d.Answer.Lat, at[0]) || d.Answer.Unit != "12F" || d.Answers != 1 || d.AnsweredAt == nil {
		t.Fatalf("the desk's view: %+v", d)
	}
	_, err = a.DeskPlaceRequest(ctx, other.branchID, r.ID)
	if err != app.ErrNotFound {
		t.Fatalf("another store: %v", err)
	}
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT sealed FROM place_requests WHERE id=$1`, r.ID).Scan(&sealed))
	if strings.Contains(string(sealed), "lobby") {
		t.Fatal("the answer is kept in the clear")
	}

	// placed on the customer's point: the number's address and the book learn it
	line := uniq("Asten Residences Tower 2, Yakal St ")
	o := p.staffOrder(t, phone, line, "link", at, false, r.ID).Order
	if pr := pinOf(t, o.ID); pr.source != "link" || pr.unsure || !pr.addrSure || pr.addrSource != "link" {
		t.Fatalf("placed on the link: %+v", pr)
	}
	if c, _, _ := bookOf(t, p.branchID, line); c != "customer" {
		t.Fatalf("the book: %q", c)
	}
	var hung *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_id FROM place_requests WHERE id=$1`, r.ID).Scan(&hung))
	if hung == nil || *hung != o.ID {
		t.Fatalf("the link is on order %v", hung)
	}
	fee := pinOf(t, o.ID).fee
	if fee != 5000 {
		t.Fatalf("placed in Z: fee %d", fee)
	}

	// the customer moves it, into area C, before the rider has the food: the
	// pin goes there, the fee stays, the order says which area it is in now
	c := p.at(3500, 0)
	_, err = a.AnswerPlace(ctx, r.Token, app.PlaceAnswer{Lat: c[0], Lng: c[1]})
	noErr(t, err)
	pr := pinOf(t, o.ID)
	if !near(pr.lat, c[0]) || !pr.moved || pr.zone == nil || *pr.zone != "C" || pr.zoneFee == nil || *pr.zoneFee != 8900 || pr.fee != 5000 {
		t.Fatalf("moved by the customer: %+v", pr)
	}
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='order.pin_moved'`, o.ID).Scan(&logged))
	if logged != 1 {
		t.Fatalf("logged %d moves", logged)
	}
	checked(t, "pin moved, fee kept", o.ID)

	// the rider has it: the link says to call the store
	o, err = a.Accept(ctx, o.ID, 0, p.staff)
	noErr(t, err)
	o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", app.Actor{Type: "system"})
	noErr(t, err)
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, p.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, p.rider1, p.staff)
	noErr(t, err)
	_, err = a.RiderPickup(ctx, o.Delivery.ID, p.rider1)
	noErr(t, err)
	ask, err = a.PlaceAsk(ctx, r.Token)
	noErr(t, err)
	if ask.State != "closed" || ask.Answer != nil {
		t.Fatalf("picked up: %+v", ask)
	}
	_, err = a.AnswerPlace(ctx, r.Token, app.PlaceAnswer{Lat: at[0], Lng: at[1]})
	wantCode(t, err, "LINK_CLOSED")

	// "位置待确认": the order gets a link of its own for the confirmation
	line2 := uniq("Rockwell, near the old church ")
	out := p.staffOrder(t, phone, line2, "staff", p.at(800, 0), true, 0)
	if out.PlaceToken == "" || !pinOf(t, out.Order.ID).unsure || !out.Order.PinUnsure {
		t.Fatalf("unsure order: token %q %+v", out.PlaceToken, pinOf(t, out.Order.ID))
	}
	right := p.at(900, 100)
	_, err = a.AnswerPlace(ctx, out.PlaceToken, app.PlaceAnswer{Lat: right[0], Lng: right[1], Unit: "3B"})
	noErr(t, err)
	pr = pinOf(t, out.Order.ID)
	if pr.unsure || pr.source != "link" || !near(pr.lat, right[0]) || pr.zone == nil || *pr.zone != "Z" || !pr.addrSure {
		t.Fatalf("confirmed by the customer: %+v", pr)
	}
	var unit string
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_unit FROM orders WHERE id=$1`, out.Order.ID).Scan(&unit))
	if unit != "3B" {
		t.Fatalf("the unit the customer wrote: %q", unit)
	}
	// a link of another number, or of another store, does not hang on the order
	r2, err := a.NewPlaceRequest(ctx, p.branchID, 0, 0, "+639170000777")
	noErr(t, err)
	out = p.staffOrder(t, phone, line2, "staff", p.at(800, 0), false, r2.ID)
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_id FROM place_requests WHERE id=$1`, r2.ID).Scan(&hung))
	if hung != nil || out.PlaceToken != "" {
		t.Fatalf("another number's link hung on %v", hung)
	}

	// two hours on, or answered ten times: gone
	r3, err := a.NewPlaceRequest(ctx, p.branchID, 0, 0, phone)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE place_requests SET expires_at = now() - interval '1 second' WHERE id=$1`, r3.ID)
	noErr(t, err)
	ask, err = a.PlaceAsk(ctx, r3.Token)
	noErr(t, err)
	if ask.State != "expired" {
		t.Fatalf("after two hours: %q", ask.State)
	}
	_, err = a.AnswerPlace(ctx, r3.Token, app.PlaceAnswer{Lat: at[0], Lng: at[1]})
	wantCode(t, err, "LINK_EXPIRED")
	r4, err := a.NewPlaceRequest(ctx, p.branchID, 0, 0, phone)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE place_requests SET answers = 10 WHERE id=$1`, r4.ID)
	noErr(t, err)
	_, err = a.AnswerPlace(ctx, r4.Token, app.PlaceAnswer{Lat: at[0], Lng: at[1]})
	wantCode(t, err, "LINK_EXPIRED")
}

// §11.2: where the rider's phone was when "delivered" was pressed.
func TestPinUnsureDrop(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	_, phone := customer(t)
	deliver := func(o *app.Order, track *app.LatLng, acc int) {
		t.Helper()
		o, err := a.Accept(ctx, o.ID, 0, p.staff)
		noErr(t, err)
		o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
		o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, p.staff)
		noErr(t, err)
		o, err = a.AssignRider(ctx, o.ID, p.rider1, p.staff)
		noErr(t, err)
		_, err = a.RiderPickup(ctx, o.Delivery.ID, p.rider1)
		noErr(t, err)
		_, err = a.RiderArrive(ctx, o.Delivery.ID, p.rider1)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `DELETE FROM rider_tracks WHERE user_id=$1`, p.rider1)
		noErr(t, err)
		if track != nil {
			_, err = a.DB.Exec(ctx, `INSERT INTO rider_tracks (user_id, lat, lng, accuracy, at) VALUES ($1,$2,$3,$4, now() - interval '20 seconds')`,
				p.rider1, track[0], track[1], acc)
			noErr(t, err)
		}
		o, err = a.RiderDeliver(ctx, o.Delivery.ID, p.rider1, o.Totals.Total)
		noErr(t, err)
		checked(t, "delivered", o.ID)
	}

	// unsure, the rider 250 m on: the pin, the number's address and the book take the drop
	line := uniq("Rockwell, behind the chapel ")
	o := p.staffOrder(t, phone, line, "staff", p.at(1000, 0), true, 0).Order
	drop := p.at(1200, 150)
	deliver(o, &drop, 20)
	pr := pinOf(t, o.ID)
	if pr.unsure || pr.source != "rider" || !near(pr.lat, drop[0]) || pr.dropLat == nil || pr.addrSource != "rider" || !pr.addrSure {
		t.Fatalf("unsure, found by the rider: %+v", pr)
	}
	if c, _, _ := bookOf(t, p.branchID, line); c != "rider" {
		t.Fatalf("the book: %q", c)
	}

	// unsure, the rider 5 km off (pressed too early, or elsewhere): nothing moves, the platform checks
	line2 := uniq("Salcedo, by the park ")
	o = p.staffOrder(t, phone, line2, "staff", p.at(-1000, 0), true, 0).Order
	far := p.at(4000, 0)
	deliver(o, &far, 20)
	pr = pinOf(t, o.ID)
	if !pr.unsure || pr.source != "staff" || pr.dropLat == nil {
		t.Fatalf("unsure, far drop: %+v", pr)
	}
	if c, _, rep := bookOf(t, p.branchID, line2); c != "" || rep != 1 {
		t.Fatalf("the book: %q, %d reports", c, rep)
	}

	// sure, handed over at the pin: one more drop for the place
	line3 := uniq("Greenbelt 5, Legazpi St ")
	o = p.staffOrder(t, phone, line3, "paste", p.at(0, 1000), false, 0).Order
	close := p.at(40, 1030)
	deliver(o, &close, 15)
	if _, drops, rep := bookOf(t, p.branchID, line3); drops != 1 || rep != 0 {
		t.Fatalf("at the pin: %d drops, %d reports", drops, rep)
	}
	// sure, 400 m off: nothing moves; the platform checks, the desk is told
	o = p.staffOrder(t, phone, line3, "paste", p.at(0, 1000), false, 0).Order
	off := p.at(0, 1400)
	deliver(o, &off, 15)
	pr = pinOf(t, o.ID)
	if pr.source != "paste" || !near(pr.lat, p.at(0, 1000)[0]) || pr.addrDropLat == nil {
		t.Fatalf("sure, far drop: %+v", pr)
	}
	if _, drops, rep := bookOf(t, p.branchID, line3); drops != 1 || rep != 1 {
		t.Fatalf("off the pin: %d drops, %d reports", drops, rep)
	}
	hs, err := a.AddressHints(ctx, p.branchID, 0, line3, phone)
	noErr(t, err)
	if len(hs) == 0 || hs[0].Kind != "mine" || hs[0].DropM == nil || *hs[0].DropM < 380 || *hs[0].DropM > 420 {
		t.Fatalf("the desk's hint: %+v", hs)
	}
	// the desk takes the drop: the hint goes
	o = p.staffOrder(t, phone, line3, "rider", off, false, 0).Order
	hs, err = a.AddressHints(ctx, p.branchID, 0, line3, phone)
	noErr(t, err)
	if hs[0].DropM != nil || hs[0].Pin != "rider" {
		t.Fatalf("after taking the drop: %+v", hs[0])
	}

	// no exact position: the delivery goes through, nothing is kept
	deliver(o, &off, 80)
	if pinOf(t, o.ID).dropLat != nil {
		t.Fatal("an inexact position was kept")
	}
}
