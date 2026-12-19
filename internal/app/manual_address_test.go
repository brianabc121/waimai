package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/MANUAL_ADDRESS_DESIGN.md batch 1: the order desk keeps who put a pin
// where it is, never makes a sure pin less sure by picking it again, and
// says for each address it offers how far it is, how often the store went
// there and how sure its pin is.
func TestManualAddressPins(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.5547, lng=121.0244 WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, phone := customer(t)
	line := uniq("Asten Residences Tower 2, Yakal St ")
	lat, lng := 14.5640, 121.0300
	place := func(no int, pin string, la, ln *float64) (*app.Order, int) {
		t.Helper()
		m := app.MemberInput{No: no, Phone: phone, Source: "wechat", AddressLine: line, AddressUnit: "1203", Lat: la, Lng: ln, PinSource: pin}
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{Member: m, ServiceType: "delivery",
			ZoneID: &s.zoneID, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
		noErr(t, err)
		return out.Order, out.Member.No
	}
	pins := func(orderID int64) (order, member, addr string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT o.pin_source, m.pin_source, ad.pin_source FROM orders o
			JOIN store_members m ON m.id = o.member_id
			JOIN store_member_addresses ad ON ad.member_id = m.id AND lower(ad.address_line) = lower(o.address_line)
			WHERE o.id=$1`, orderID).Scan(&order, &member, &addr))
		return
	}

	// the customer's Google Maps link, pasted in
	o, no := place(0, "paste", &lat, &lng)
	if p, m, ad := pins(o.ID); p != "paste" || m != "paste" || ad != "paste" {
		t.Fatalf("pasted pin: order %q member %q address %q", p, m, ad)
	}
	// picked from the list the next time, the same pin: still the customer's
	o, _ = place(no, "mine", &lat, &lng)
	if p, m, ad := pins(o.ID); p != "paste" || m != "paste" || ad != "paste" {
		t.Fatalf("picked again: order %q member %q address %q", p, m, ad)
	}
	// moved by staff: staff's now
	lat2 := lat + 0.001
	o, _ = place(no, "staff", &lat2, &lng)
	if p, m, ad := pins(o.ID); p != "staff" || m != "staff" || ad != "staff" {
		t.Fatalf("moved: order %q member %q address %q", p, m, ad)
	}
	// a pin nobody named is staff's; no pin, no source
	o, _ = place(no, "bogus", &lat2, &lng)
	if p, _, _ := pins(o.ID); p != "staff" {
		t.Fatalf("unknown source: %q", p)
	}
	o, _ = place(no, "paste", nil, nil)
	if p, _, _ := pins(o.ID); p != "" {
		t.Fatalf("no pin, no source: %q", p)
	}

	// The desk's list: the phone's own address, how far, how often, how sure.
	hs, err := a.AddressHints(ctx, s.branchID, 0, line, phone)
	noErr(t, err)
	if len(hs) == 0 || hs[0].Kind != "mine" || hs[0].Pin != "staff" || hs[0].Uses != 5 || hs[0].StoreM == nil ||
		*hs[0].StoreM < 1100 || *hs[0].StoreM > 1300 {
		t.Fatalf("own address: %+v", hs)
	}
	// another phone sees it as a place of the address book (the four orders with a pin)
	hs, err = a.AddressHints(ctx, s.branchID, 0, line, "+639170000999")
	noErr(t, err)
	if len(hs) == 0 || hs[0].Kind != "book" || hs[0].Line != line || hs[0].Uses != 4 || hs[0].Pin != "book" || hs[0].StoreM == nil {
		t.Fatalf("the book's place: %+v", hs)
	}
}

// §6, Q6: a location the customer sent the store in its chat is offered at
// that store's order desk for a day, to nobody else.
func TestDeskChatLocation(t *testing.T) {
	s := newStore(t, false)
	other := newStore(t, false)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.5547, lng=121.0244 WHERE id = ANY($1)`, []int64{s.branchID, other.branchID})
	noErr(t, err)
	cust, phone := customer(t)

	l, err := a.DeskChatLocation(ctx, s.branchID, phone)
	noErr(t, err)
	if l != nil {
		t.Fatalf("nothing sent yet: %+v", l)
	}
	id, err := a.AddChatLocation(ctx, cust, s.slug, app.ChatLocation{Lat: 14.5560, Lng: 121.0230, Acc: 15, Name: "Greenbelt 5", Note: "blue gate"})
	noErr(t, err)
	l, err = a.DeskChatLocation(ctx, s.branchID, phone)
	noErr(t, err)
	if l == nil || l.Lat != 14.5560 || l.Lng != 121.0230 || l.Acc != 15 || l.Name != "Greenbelt 5" || l.Note != "blue gate" {
		t.Fatalf("the location sent: %+v", l)
	}
	// another store, another phone, junk: nothing
	for _, c := range []struct {
		bid   int64
		phone string
	}{{other.branchID, phone}, {s.branchID, "+639170000998"}, {s.branchID, "x"}} {
		l, err := a.DeskChatLocation(ctx, c.bid, c.phone)
		noErr(t, err)
		if l != nil {
			t.Fatalf("%d %s sees %+v", c.bid, c.phone, l)
		}
	}
	// a day later, or cleared: nothing
	_, err = a.DB.Exec(ctx, `UPDATE chat_locations SET created_at = now() - interval '25 hours' WHERE id=$1`, id)
	noErr(t, err)
	l, err = a.DeskChatLocation(ctx, s.branchID, phone)
	noErr(t, err)
	if l != nil {
		t.Fatalf("a day old: %+v", l)
	}
}

// The order desk says when the number typed is a customer's account: the
// order goes into that account's "My orders" (brian 2026-12-16 kept that and
// asked for the warning). Yes or no only, and a closed account is none.
func TestPhoneIsCustomer(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	for _, c := range []struct {
		phone string
		want  bool
	}{{phone, true}, {" " + phone[:6] + " " + phone[6:] + " ", true}, {"0" + phone[3:], true}, {"+63 0" + phone[3:], true},
		{"+639170000997", false}, {"x", false}, {"", false}} {
		has, err := a.PhoneIsCustomer(ctx, s.branchID, c.phone)
		noErr(t, err)
		if has != c.want {
			t.Fatalf("%q: account %v, want %v", c.phone, has, c.want)
		}
	}
	// what the warning says: the order shows in that account's orders
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: phone, Source: "wechat"},
		ServiceType: "pickup", Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	page, err := a.CustomerOrders(ctx, cust, "all", "", 0)
	noErr(t, err)
	if len(page.Orders) != 1 || page.Orders[0].PublicNo != out.Order.PublicNo {
		t.Fatalf("the staff order in the account's orders: %+v", page.Orders)
	}
	// a closed account gives its number up
	_, err = a.DB.Exec(ctx, `UPDATE customers SET phone = 'closed:' || id, closed_at = now() WHERE id=$1`, cust)
	noErr(t, err)
	has, err := a.PhoneIsCustomer(ctx, s.branchID, phone)
	noErr(t, err)
	if has {
		t.Fatal("a closed account still has the number")
	}
}
