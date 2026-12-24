package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Order types and numbers (docs/ORDER_TYPES_DESIGN.md §3–4).
func TestOrderTypesAndNumbers(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp

	// The store code: letters and digits, unique, upper-cased.
	_, err := a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: "a", DayResetTime: "04:00"})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: "YP-X", DayResetTime: "04:00"})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: "YPX1", DayResetTime: "09:00"})
	wantCode(t, err, "VALIDATION")
	code := fmt.Sprintf("T%07d", time.Now().UnixNano()%1e7)
	b, err := a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: code, DayResetTime: "03:00"})
	noErr(t, err)
	// a new reset time takes effect on the next business day (docs/ORDER_SEQ_DESIGN.md §4.3)
	if b.StoreCode != code || b.DayResetTime != "04:00" || b.DayResetNext != "03:00" || b.DayResetFrom == "" {
		t.Fatalf("saved numbering: %q %q %q %q", b.StoreCode, b.DayResetTime, b.DayResetNext, b.DayResetFrom)
	}
	other := newStore(t, false)
	_, err = a.SaveOrderNumbering(ctx, other.branchID, app.OrderNumbering{StoreCode: code, DayResetTime: "04:00"})
	wantCode(t, err, "STORE_CODE_TAKEN")

	// Customers' own orders: Hippo-1, Hippo-2, each with its type.
	o1 := s.place(t, "pickup", s.cart())
	o2 := s.place(t, "delivery", s.cart())
	// no number of the day until the store accepts them (docs/ORDER_SEQ_DESIGN.md §3.2)
	if o1.PublicNo != "Hippo-1" || o2.PublicNo != "Hippo-2" || o1.OrderType != app.TypeMall || o1.DaySeq != nil {
		t.Fatalf("mall numbers: %s %s %s %v", o1.PublicNo, o2.PublicNo, o1.OrderType, o1.DaySeq)
	}
	checked(t, "mall order", o1.ID)

	// Staff orders: the store code and the member number, -2 for the member's next one today.
	in := app.StaffOrderInput{
		Member:      app.MemberInput{No: 123, Phone: "+639450001234", Source: "wechat"},
		ServiceType: "pickup", Accept: true,
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}},
	}
	p1, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	p2, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	// accepted as they are placed: #1 and #2 of the day
	if p1.Order.PublicNo != code+"000123" || p2.Order.PublicNo != code+"000123-2" || p1.Order.OrderType != app.TypeStaff ||
		p1.Order.DaySeq == nil || *p1.Order.DaySeq != 1 || p2.Order.DaySeq == nil || *p2.Order.DaySeq != 2 || !p2.Order.SeqToday {
		t.Fatalf("staff numbers: %s %s %v %v", p1.Order.PublicNo, p2.Order.PublicNo, p1.Order.DaySeq, p2.Order.DaySeq)
	}
	checked(t, "staff order", p2.Order.ID)

	// Dine-in: DineIn-1 opened by staff stays staff; a table whose first round
	// came from the customer's phone is self-ordered.
	t1, _ := s.table(t, "A1")
	t2, qr := s.table(t, "A2")
	bill1, err := a.OpenTable(ctx, t1, 2, nil, s.staff)
	noErr(t, err)
	bill2, err := a.OpenTable(ctx, t2, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.AddBatch(ctx, bill1.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	noErr(t, err)
	token, err := a.ExchangeTableCode(ctx, qr)
	noErr(t, err)
	phone, err := a.AccessByToken(ctx, token)
	noErr(t, err)
	_, err = a.AddBatch(ctx, phone.SessionID, "qr", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), app.Actor{Type: "guest"})
	noErr(t, err)
	d1, err := a.GetOrder(ctx, bill1.Order.ID)
	noErr(t, err)
	d2, err := a.GetOrder(ctx, bill2.Order.ID)
	noErr(t, err)
	if d1.PublicNo != "DineIn-1" || d2.PublicNo != "DineIn-2" || d1.OrderType != app.TypeDineIn ||
		d1.DineSource != "staff" || d2.DineSource != "self" {
		t.Fatalf("dine-in: %s/%s %s/%s %s", d1.PublicNo, d1.DineSource, d2.PublicNo, d2.DineSource, d1.OrderType)
	}
	checked(t, "dine-in round", d2.ID)

	// Every order has its business day.
	var missing int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1 AND biz_date IS NULL`, s.branchID).Scan(&missing))
	if missing != 0 {
		t.Fatalf("%d orders without a business day", missing)
	}
	// The other store numbers its own orders from 1.
	if o := other.place(t, "pickup", other.cart()); o.PublicNo != "Hippo-1" {
		t.Fatalf("other store: %s", o.PublicNo)
	}
}

// A store without a code takes one with its first staff order: the first
// letters and digits of its link, else those and its id. Both can be taken
// already: a store that signed up by itself has "S" and its store number for
// a code, which spells the same as the link's "S10" and the id 674 (a test
// run met exactly that). The order was refused, "no free store code"; now a
// letter and the id is tried, down the alphabet.
func TestStoreCodeWhenBothAreTaken(t *testing.T) {
	a, ctx := need(t), context.Background()
	s, one, two := newStore(t, false), newStore(t, false), newStore(t, false)
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= '0' && r <= '9':
			return r
		}
		return -1
	}, s.slug)[:3]
	byID := fmt.Sprintf("%s%d", base, s.branchID)
	// two other stores hold them (the first may be another test's store already)
	for o, code := range map[*store]string{one: base, two: byID} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET store_code=$2 WHERE id=$1
			AND NOT EXISTS (SELECT 1 FROM branches x WHERE x.store_code=$2)`, o.branchID, code)
		noErr(t, err)
	}
	p, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: fmt.Sprintf("+63917%07d", time.Now().UnixNano()%1e7), Source: "wechat", AddressLine: "1 Code St"},
		ServiceType: "delivery", ZoneID: &s.zoneID, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	var code string
	noErr(t, a.DB.QueryRow(ctx, `SELECT store_code FROM branches WHERE id=$1`, s.branchID).Scan(&code))
	if want := fmt.Sprintf("A%d", s.branchID); code != want || !strings.HasPrefix(p.Order.PublicNo, want) {
		t.Fatalf("the store's code %q and the order %q, want %q", code, p.Order.PublicNo, want)
	}
}
