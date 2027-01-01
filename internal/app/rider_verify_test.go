package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 派给骑手就归骑手 (docs/RIDER_VERIFY_DESIGN.md): an order given to a rider is
// theirs at once; until they type the last 3 digits of its ticket they get
// nothing of the customer, and the right digits are the departure.

// what the customer of a verify test has told the store: none of it may
// reach the rider's phone before the digits are right.
var secrets = []string{"Ann Secret", "+639170099001", "ann-wechat", "ann-line", "+639170099002", "ann-tg", "88#",
	"9 Hidden Street", "Hidden Tower", "place-hidden", "Unit 1803", "gate code 4471", "call before you come", "14.5611", "121.0322"}

// secretOrder is a packed order of a customer who signed in, everything
// about them filled in, given to the rider; the rider's phone takes pushes.
func (s *store) secretOrder(t *testing.T, rider int64) (*app.Order, int64) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET lat=14.55, lng=121.02 WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = testApp.RegisterDevice(ctx, rider, "android", uniq("tok"), "1.0", "")
	noErr(t, err)
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	cid, _ := customer(t)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET customer_id=$2, customer_name='Ann Secret', contact_phone='+639170099001',
		contact_title='ms', contact_wechat='ann-wechat', contact_line='ann-line', contact_whatsapp='+639170099002', contact_telegram='ann-tg',
		contact_pin='88#', address_line='Hidden Tower, 9 Hidden Street', place_name='Hidden Tower', place_id='place-hidden',
		address_unit='Unit 1803', address_note='gate code 4471', note='call before you come', zone_name='Pasay',
		dest_lat=14.5611, dest_lng=121.0322 WHERE id=$1`, o.ID, cid)
	noErr(t, err)
	o, err = testApp.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o, err = testApp.Pack(ctx, o.ID, 2, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = testApp.AssignRider(ctx, o.ID, rider, s.staff)
	noErr(t, err)
	return o, cid
}

// leaks fails when any of the customer's secrets is in what v is sent as.
func leaks(t *testing.T, what string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	noErr(t, err)
	for _, x := range secrets {
		if strings.Contains(string(b), x) {
			t.Errorf("%s tells the rider %q: %s", what, x, b)
		}
	}
}

func riderPushes(t *testing.T, rider int64) string {
	t.Helper()
	var all string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(string_agg(payload::text, E'\n'), '') FROM jobs
		WHERE kind='push' AND (payload->>'user_id')::bigint = $1`, rider).Scan(&all))
	return all
}

// Given to a rider: theirs, nothing of the customer; the right digits open it
// and are the departure, with no second tap (§2, §3).
func TestRiderVerifyOpensAndDeparts(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o, cid := s.secretOrder(t, s.rider1)
	task := o.Delivery.ID
	checked(t, "assigned", o.ID)
	if o.FulfillmentStatus != "awaiting_handoff" || o.Delivery.RiderID != s.rider1 {
		t.Fatalf("given to the rider, not gone: %s %+v", o.FulfillmentStatus, o.Delivery)
	}

	tasks, err := a.RiderTasks(ctx, s.rider1)
	noErr(t, err)
	if len(tasks) != 1 {
		t.Fatalf("the rider's list: %d", len(tasks))
	}
	noErr(t, a.RiderChatBriefs(ctx, "rider", tasks...))
	noErr(t, a.ForRider(ctx, tasks...))
	v := tasks[0]
	leaks(t, "the task", v)
	if v.Check == nil || v.OrderNo != "" || v.RiderChat != nil || v.DestLat != nil || v.AddressPhoto {
		t.Fatalf("locked: %+v", v.Check)
	}
	// how far, to the half kilometre, and by when: 14.55, 121.02 to the pin is 1.8 km
	if v.Check.DistanceM != 2000 || v.Check.Promise == nil {
		t.Fatalf("how far and by when: %+v", v.Check)
	}
	// what the rider does get: which bag, how many, where about, what to take
	if v.ZoneName != "Pasay" || v.Bags == nil || *v.Bags != 2 || v.DaySeq == nil || v.Due != o.Due || len(v.Items) != 1 {
		t.Fatalf("before the digits: %q %v %v %d", v.ZoneName, v.Bags, v.DaySeq, v.Due)
	}
	leaks(t, "the push", riderPushes(t, s.rider1))
	if p := riderPushes(t, s.rider1); !strings.Contains(p, "Pasay") {
		t.Fatalf("the push names the area: %s", p)
	}

	// no conversation, on either side
	r1, cu := app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{CustomerID: cid}
	_, err = a.RiderChat(ctx, r1, o.ID, 0)
	wantCode(t, err, "RIDER_CHAT_WAITING")
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "hello"})
	wantCode(t, err, "RIDER_CHAT_WAITING")
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code"})
	wantCode(t, err, "RIDER_CHAT_WAITING")
	for _, w := range []app.RiderChatViewer{r1, cu} {
		cards, err := a.RiderChats(ctx, w)
		noErr(t, err)
		if len(cards) != 0 {
			t.Fatalf("no conversation is listed yet: %+v", cards)
		}
	}
	noErr(t, a.RiderChatBriefs(ctx, "customer", o))
	if o.RiderChat != nil {
		t.Fatalf("the customer's page offers no conversation yet: %+v", o.RiderChat)
	}

	// wrong digits open nothing
	res, err := a.RiderCheckTask(ctx, task, s.rider1, notTail(o))
	noErr(t, err)
	if res.OK || res.Fails != 1 {
		t.Fatalf("wrong: %+v", res)
	}
	leaks(t, "wrong digits", res)
	v = forRider(t, o.ID)
	leaks(t, "after wrong digits", v)

	// the right ones: gone, no other tap
	res, err = a.RiderCheckTask(ctx, task, s.rider1, tailOf(o))
	noErr(t, err)
	if !res.OK || res.Checked == nil || res.Checked.Bags != 2 {
		t.Fatalf("right: %+v", res)
	}
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	checked(t, "gone", o.ID)
	if got.FulfillmentStatus != "out_for_delivery" || got.Delivery.Status != "picked_up" || got.Delivery.CheckedAt == nil || got.HandedOffAt == nil {
		t.Fatalf("the right digits are the departure: %s %+v", got.FulfillmentStatus, got.Delivery)
	}
	if d := auditOf(t, o.ID, "order.handed_off"); d["rider_id"] != float64(s.rider1) {
		t.Fatalf("the order's log: %+v", d)
	}
	v = forRider(t, o.ID)
	if v.CustomerName != "Ann Secret" || v.ContactPhone != "+639170099001" || v.AddressUnit != "Unit 1803" || v.AddressNote != "gate code 4471" ||
		v.DestLat == nil || v.OrderNo != o.OrderNo || v.Check != nil {
		t.Fatalf("open: %+v", v)
	}
	// set off without clocking on: at work all the same
	var on bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE user_id=$1 AND ended_at IS NULL)`, s.rider1).Scan(&on))
	if !on {
		t.Fatal("on the road is at work")
	}
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "on my way"})
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "thanks"})
	noErr(t, err)

	// the old phone's second step, sent after it, changes nothing
	got, err = a.RiderPickup(ctx, task, s.rider1)
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("picked up again: %s", got.FulfillmentStatus)
	}
	var trips int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_trip_orders WHERE order_id=$1`, o.ID).Scan(&trips))
	if trips != 1 {
		t.Fatalf("on the trip once: %d", trips)
	}
}

// From the list's one box, a bag after another: each right one is gone (§8).
func TestRiderVerifyFromTheList(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	one := s.packed(t, s.rider1)
	two := s.packedApart(t, s.rider1, one)
	for _, o := range []*app.Order{one, two} {
		res, err := a.RiderCheck(ctx, s.rider1, tailOf(o))
		noErr(t, err)
		if !res.OK || res.Checked == nil || res.Checked.OrderID != o.ID {
			t.Fatalf("from the list: %+v", res)
		}
		got, err := a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if got.FulfillmentStatus != "out_for_delivery" {
			t.Fatalf("gone: %s", got.FulfillmentStatus)
		}
	}
	// the digits of the rider's other order, on this one's page: that one goes
	three := s.packedApart(t, s.rider1, one, two)
	four := s.packedApart(t, s.rider1, one, two, three)
	res, err := a.RiderCheckTask(ctx, three.Delivery.ID, s.rider1, tailOf(four))
	noErr(t, err)
	if res.OK || res.Checked == nil || res.Checked.OrderID != four.ID {
		t.Fatalf("the other one's digits: %+v", res)
	}
	g3, err := a.GetOrder(ctx, three.ID)
	noErr(t, err)
	g4, err := a.GetOrder(ctx, four.ID)
	noErr(t, err)
	if g3.FulfillmentStatus != "awaiting_handoff" || g4.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("the bag in the hand goes: %s %s", g3.FulfillmentStatus, g4.FulfillmentStatus)
	}
}

// Taken back, given to another, taken off, sent out again: locked again, and
// the rider before gets nothing they had not seen (§3.3).
func TestRiderVerifyLocksAgain(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o, cid := s.secretOrder(t, s.rider1)
	r1, r2, cu := app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{RiderID: s.rider2}, app.RiderChatViewer{CustomerID: cid}

	// given to another before the digits: the first one never had it
	o, err := a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	_, err = a.RiderChat(ctx, r1, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	leaks(t, "the push of an order given to another", riderPushes(t, s.rider1))
	leaks(t, "the next rider's task", forRider(t, o.ID))
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	_, err = a.RiderChat(ctx, r1, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderChatSend(ctx, r2, o.ID, app.RiderChatInput{Kind: "text", Text: "coming"})
	noErr(t, err)

	// back to the counter
	o, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	leaks(t, "taken back", forRider(t, o.ID))
	_, err = a.RiderChat(ctx, r2, o.ID, 0)
	wantCode(t, err, "RIDER_CHAT_WAITING")
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "where are you"})
	wantCode(t, err, "RIDER_CHAT_WAITING")
	// the customer still reads what was written
	cv, err := a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if cv.CanSend || cv.Why != "waiting" || cv.Peer.Phone != "" || len(cv.Messages) == 0 {
		t.Fatalf("the customer's view at the counter: %+v", cv)
	}

	// taken off: nobody has it, nobody writes
	o, err = a.UnassignRider(ctx, o.ID, s.staff)
	noErr(t, err)
	_, err = a.RiderChat(ctx, r2, o.ID, 0)
	wantCode(t, err, "RIDER_CHAT_WAITING")

	// out, failed, sent out again with the same rider
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, s.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	o, err = a.Redeliver(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	checked(t, "sent out again", o.ID)
	leaks(t, "sent out again", forRider(t, o.ID))
	_, err = a.RiderChat(ctx, r1, o.ID, 0)
	wantCode(t, err, "RIDER_CHAT_WAITING")
	leaks(t, "the pushes", riderPushes(t, s.rider1)+riderPushes(t, s.rider2))
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	if v := forRider(t, o.ID); v.CustomerName != "Ann Secret" {
		t.Fatalf("open again: %+v", v)
	}
	checked(t, "gone again", o.ID)
}

// The photo of the door, and the push of a change of the details (§3.2).
func TestRiderVerifyPhotoAndChange(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o, cid := s.secretOrder(t, s.rider1)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, cid).Scan(&phone))
	lat, lng := 14.5611, 121.0322
	ad, err := a.SaveAddress(ctx, cid, 0, app.AddressInput{ContactName: "Ann", Phone: phone, PlaceName: uniq("Tower"),
		PlaceAddress: "9 Hidden Street", Lat: &lat, Lng: &lng, Unit: "Unit 1803"})
	noErr(t, err)
	_, err = a.SaveAddressPhoto(ctx, cid, ad.ID, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET address_id=$2 WHERE id=$1`, o.ID, ad.ID)
	noErr(t, err)
	_, err = a.RiderAddressPhoto(ctx, o.Delivery.ID, s.rider1)
	wantCode(t, err, "NOT_FOUND")
	if v := forRider(t, o.ID); v.AddressPhoto {
		t.Fatal("nor is the rider told there is one")
	}
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderAddressPhoto(ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
}

// Being packed again after an add-on: the digits wait, and are no wrong try (§2).
func TestRiderVerifyNotPacked(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	_, err := a.DB.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none' WHERE id=$1`, o.ID)
	noErr(t, err)
	_, err = a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	wantCode(t, err, "ITEMS_NOT_READY")
	_, err = a.RiderCheck(ctx, s.rider1, tailOf(o))
	wantCode(t, err, "ITEMS_NOT_READY")
	if n, _ := checks(t, o.ID); n != 0 {
		t.Fatalf("no try is kept: %d", n)
	}
	if v := forRider(t, o.ID); v.Check == nil || v.CustomerName != "" {
		t.Fatalf("locked meanwhile: %+v", v)
	}
}

// A store that does not check: given to a rider is gone, open at once (§5).
func TestRiderVerifyOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	off := false
	noErr(t, a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{HandoffCheck: &off}, s.staff))
	o, cid := s.secretOrder(t, s.rider1)
	checked(t, "given is gone", o.ID)
	if o.FulfillmentStatus != "out_for_delivery" || o.Delivery.Status != "picked_up" {
		t.Fatalf("given is gone: %s %s", o.FulfillmentStatus, o.Delivery.Status)
	}
	if v := forRider(t, o.ID); v.CustomerName != "Ann Secret" || v.Check != nil {
		t.Fatalf("open at once: %+v", v)
	}
	_, err := a.RiderChatSend(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, app.RiderChatInput{Kind: "text", Text: "hi"})
	noErr(t, err)
	// several at once from the desk, and with 派单并出发: the same
	p1, p2 := s.packedFree(t, o), s.packedFree(t, o)
	for i, handoff := range []bool{false, true} {
		p := []*app.Order{p1, p2}[i]
		got, err := a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2, Handoff: handoff,
			Orders: []app.DispatchPick{{ID: p.ID}}}, s.staff)
		noErr(t, err)
		if got[0].FulfillmentStatus != "out_for_delivery" {
			t.Fatalf("from the desk: %s", got[0].FulfillmentStatus)
		}
		checked(t, "from the desk", p.ID)
	}
	// failed and sent out again: gone again
	_, err = a.RiderFail(ctx, o.Delivery.ID, s.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	o, err = a.Redeliver(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" || o.Delivery.RiderID != s.rider2 {
		t.Fatalf("sent out again: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	checked(t, "sent out again", o.ID)
}

// The dispatch desk: what is to take at the door goes with the order to the
// rider's side as soon as they have it (§6).
func TestRiderVerifyBoardSums(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	free := s.packedFree(t)
	given := s.packedApart(t, s.rider1, free)
	gone := s.packedApart(t, s.rider1, free, given)
	_, err := checkedPickup(a, ctx, gone.Delivery.ID, s.rider1)
	noErr(t, err)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if b.DueMid != free.Due || b.DueRight != given.Due+gone.Due || free.Due == 0 {
		t.Fatalf("to take at the door: %d waiting for a rider, %d with riders; %d, %d and %d", b.DueMid, b.DueRight, free.Due, given.Due, gone.Due)
	}
	// what the rider hands in when back is of what they carry, not of what waits
	if f := b.Finish[s.rider1]; f.Count != 1 {
		t.Fatalf("the finish: %+v", f)
	}
}

// The store's page of the riders' conversations, its tabs and their numbers
// say the same: an order not left yet has none, one taken back to the store
// is closed until it leaves again (§4).
func TestRiderVerifyDeskNumbers(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o, _ := s.secretOrder(t, s.rider1)
	see := func(what string, active, closed int) {
		t.Helper()
		for state, want := range map[string]int{"": active + closed, "active": active, "closed": closed} {
			l, err := a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: s.branchID, State: state, Counts: true})
			noErr(t, err)
			if l.Total != want || len(l.Chats) != want || l.Counts.Active != active || l.Counts.Closed != closed {
				t.Fatalf("%s, tab %q: %d of %d, numbers %+v; want %d", what, state, len(l.Chats), l.Total, *l.Counts, want)
			}
		}
	}
	see("given to a rider", 0, 0)
	_, err := checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	see("on its way", 1, 0)
	_, err = a.RiderChatSend(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, app.RiderChatInput{Kind: "text", Text: "coming"})
	noErr(t, err)
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	see("taken back to the store", 0, 1)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	see("on its way again", 1, 0)
}

// Two people set off for one home visit: no rider's trip is kept of them,
// and the one who does not have the conversation still reads it (§4).
func TestRiderVerifyHomeVisitOfTwo(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	o, err := s.bookAt(t, s.at(1, 10, 0), "home", s.at2(s.staff["Ann"]))
	noErr(t, err)
	_, err = a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.users["Bea"]}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	noErr(t, a.HomeDepart(ctx, o.ID, s.users["Ann"], s.staff0()))
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_thread_riders (order_id, rider_id) VALUES ($1, $2)`, o.ID, s.users["Bea"])
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, app.RiderChatViewer{RiderID: s.users["Ann"]}, o.ID, app.RiderChatInput{Kind: "text", Text: "on our way"})
	noErr(t, err)
	v, err := a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.users["Bea"]}, o.ID, 0)
	noErr(t, err)
	if len(v.Messages) != 1 || v.CanSend {
		t.Fatalf("the other person's view: %+v", v)
	}
}

// PS-S22 (rule PS1 in docs/PRICING_CHECK.md): an order given to a rider goes
// to the riders' side of the desk with what is to take at its door, and no
// money moves until it is delivered. Every number was worked out by hand
// there: E and G are F 251.00 + 49.00 = 300.00, cash on delivery; H is B
// 207.00 + 49.00 = 256.00 paid by GCash, nothing to take.
func TestPricingSamplePSS22_GivenGoesRight(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oe := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	og := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	oh := p.packed(t, p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1}))
	if oe.Totals.Total != 30000 || og.Totals.Total != 30000 || oh.Totals.Total != 25600 || oh.PaymentStatus != "paid" {
		t.Fatalf("E %d, G %d, H %d %s; hand-worked 300.00, 300.00, 256.00 paid", oe.Totals.Total, og.Totals.Total, oh.Totals.Total, oh.PaymentStatus)
	}
	was := reconToday(t, p.store)
	sees := func(step string, mid, right, taken int64, paid, where string) {
		t.Helper()
		held, m, r := boardCash(t, p.branchID, p.rider1)
		if m != mid || r != right || held != taken {
			t.Fatalf("%s: waiting %d, with riders %d, Jun holds %d; hand-worked %d, %d, %d", step, m, r, held, mid, right, taken)
		}
		o, err := a.GetOrder(ctx, oe.ID)
		noErr(t, err)
		if o.PaymentStatus != paid || o.FulfillmentStatus != where || o.Totals.Total != 30000 {
			t.Fatalf("%s: E %d %s %s; 300.00 %s %s", step, o.Totals.Total, o.PaymentStatus, o.FulfillmentStatus, paid, where)
		}
		now := reconToday(t, p.store)
		if now.Total != was.Total+taken || now.Cash.Counter != was.Cash.Counter || now.Cash.Expected != was.Cash.Expected {
			t.Fatalf("%s: takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked +%d, the same, the same", step, was.Total, now.Total,
				was.Cash.Counter, now.Cash.Counter, was.Cash.Expected, now.Cash.Expected, taken)
		}
		for _, id := range []int64{oe.ID, og.ID, oh.ID} {
			checked(t, "PS-S22 "+step, id)
		}
	}
	sees("packed, nobody has them", 60000, 0, 0, "unpaid", "awaiting_handoff")
	given, err := a.AssignRider(ctx, oe.ID, p.rider1, p.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, oh.ID, p.rider1, p.staff)
	noErr(t, err)
	sees("E and H given to Jun", 30000, 30000, 0, "unpaid", "awaiting_handoff")
	_, err = checkedPickup(a, ctx, given.Delivery.ID, p.rider1)
	noErr(t, err)
	sees("E's digits right", 30000, 30000, 0, "unpaid", "out_for_delivery")
	_, err = a.UndoHandoff(ctx, oe.ID, p.staff)
	noErr(t, err)
	sees("E taken back to the counter", 30000, 30000, 0, "unpaid", "awaiting_handoff")
	_, err = a.UnassignRider(ctx, oe.ID, p.staff)
	noErr(t, err)
	sees("E taken off Jun", 60000, 0, 0, "unpaid", "awaiting_handoff")
	off := false
	noErr(t, a.SetDispatchSettings(ctx, p.branchID, app.DispatchSettingsInput{HandoffCheck: &off}, p.staff))
	given, err = a.AssignRider(ctx, oe.ID, p.rider1, p.staff)
	noErr(t, err)
	sees("E given where nothing is checked", 30000, 30000, 0, "unpaid", "out_for_delivery")
	_, err = a.RiderDeliver(ctx, given.Delivery.ID, p.rider1, 30000)
	noErr(t, err)
	sees("E delivered", 30000, 0, 30000, "paid", "delivered")
}
