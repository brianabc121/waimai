package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §4–8, §12). The amounts here
// are SJ-S1–SJ-S4 of docs/PRICING_CHECK.md §4 and B-S80 of
// docs/BALANCE_CHECK.md §4, worked out by hand there; never copy one from
// the program's output.

// runShop is a store whose orders cost their goods (no tax, service charge
// or packaging), with its area's delivery fee 49.00 and minimum 150.00.
type runShop struct {
	*store
	owner              *app.User
	tea, rice, noodles int64
	lat, lng           float64
	serve              time.Time
	token              string
}

func newRunShop(t *testing.T) *runShop {
	t.Helper()
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	s := newStore(t, false)
	plainStore(t, s)
	_, err := a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 4900, MinOrder: 15000, Active: true})
	noErr(t, err)
	r := &runShop{store: s, owner: userByLogin(t, s.ownerName), lat: 14.5547, lng: 121.0244,
		serve: time.Now().Add(3 * time.Hour).Truncate(time.Minute)}
	r.tea, r.rice, r.noodles = s.goods(t, "珍珠奶茶", 9000), s.goods(t, "卤肉饭", 15000), s.goods(t, "牛肉面", 18000)
	return r
}

// drop is a run to Ayala Tower One at r.serve, each order's fee 10.00 and
// minimum 0, changed by more.
func (r *runShop) drop(t *testing.T, more func(*app.GroupRunIn)) *app.GroupRun {
	t.Helper()
	lat, lng := r.lat, r.lng
	in := app.GroupRunIn{Mode: "drop", PlaceName: "Ayala Tower One", PlaceLine: "Ayala Ave, Makati", PlaceLat: &lat, PlaceLng: &lng,
		PlaceShelf: "一楼大堂前台左边", ServeAt: r.serve, Fee: 1000}
	if more != nil {
		more(&in)
	}
	run, err := testApp.StartGroupRun(context.Background(), r.branchID, r.owner, in)
	noErr(t, err)
	return run
}

func (r *runShop) runQuote(t *testing.T, run *app.GroupRun, phone string, coupons []int64, lines ...app.QuoteLineInput) (*app.Quote, error) {
	t.Helper()
	if coupons == nil {
		coupons = []int64{}
	}
	// what the browser says of the way, the address and the time is the run's
	return testApp.CreateQuote(context.Background(), r.slug, app.QuoteInput{GroupRun: run.ID, ServiceType: "pickup", ZoneID: &r.zoneID,
		Items: lines, CouponIDs: &coupons}, phone)
}

// order places an order of the run as the quote has it; r.token is its
// customer's token.
func (r *runShop) order(t *testing.T, q *app.Quote, phone string, use bool, expect *int64) (*app.Order, error) {
	t.Helper()
	ctx := context.Background()
	p, err := testApp.PlaceOrder(ctx, r.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressNote: "18F 前台找 Ann", UseCredit: use, CreditExpected: expect})
	if err != nil {
		return nil, err
	}
	r.token = p.AccessToken
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	if o.Totals.Total != q.Totals.Total {
		t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
	}
	checked(t, "placed", o.ID)
	return o, nil
}

func (r *runShop) place(t *testing.T, run *app.GroupRun, phone string, lines ...app.QuoteLineInput) *app.Order {
	t.Helper()
	q, err := r.runQuote(t, run, phone, nil, lines...)
	noErr(t, err)
	o, err := r.order(t, q, phone, false, nil)
	noErr(t, err)
	return o
}

func runLine(id int64, qty int) app.QuoteLineInput { return app.QuoteLineInput{ItemID: id, Qty: qty} }

func orderState(t *testing.T, id int64) (accept, reason string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT acceptance_status, close_reason FROM orders WHERE id=$1`, id).
		Scan(&accept, &reason))
	return
}

// SJ1–SJ12: what a store may start, and what it may change once people ordered.
func TestGroupRunStart(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	lat, lng := r.lat, r.lng
	start := func(in app.GroupRunIn) error {
		_, err := a.StartGroupRun(ctx, r.branchID, r.owner, in)
		return err
	}
	base := app.GroupRunIn{Mode: "drop", PlaceName: "Tower", PlaceLat: &lat, PlaceLng: &lng, ServeAt: r.serve, Fee: 1000}
	bad := func(code string, change func(*app.GroupRunIn)) {
		t.Helper()
		in := base
		change(&in)
		wantCode(t, start(in), code)
	}
	bad("VALIDATION", func(in *app.GroupRunIn) { in.Mode = "boat" })
	bad("VALIDATION", func(in *app.GroupRunIn) { in.PlaceName = "" })
	bad("VALIDATION", func(in *app.GroupRunIn) { in.PlaceLat = nil })
	bad("VALIDATION", func(in *app.GroupRunIn) { in.PlaceName = strings.Repeat("塔", 31) })
	bad("VALIDATION", func(in *app.GroupRunIn) { in.Fee = -1 })
	bad("VALIDATION", func(in *app.GroupRunIn) { n, m := 5, int64(30000); in.NeedOrders, in.NeedAmount = &n, &m })
	bad("VALIDATION", func(in *app.GroupRunIn) { n := 1; in.NeedOrders = &n })
	bad("VALIDATION", func(in *app.GroupRunIn) { n, m := 5, 3; in.NeedOrders, in.MaxOrders = &n, &m })
	bad("VALIDATION", func(in *app.GroupRunIn) { in.Items = []app.GroupRunItemIn{{ItemID: r.chicken + 1_000_000}} })
	// the deadline: at least 20 minutes before, at least 10 minutes from now; the time within 7 days
	bad("RUN_TIME", func(in *app.GroupRunIn) { at := r.serve.Add(-10 * time.Minute); in.ClosesAt = &at })
	bad("RUN_TIME", func(in *app.GroupRunIn) { in.ServeAt = time.Now().Add(25 * time.Minute) })
	bad("SCHEDULE_INVALID", func(in *app.GroupRunIn) { in.ServeAt = time.Now().Add(8 * 24 * time.Hour) })
	bad("SCHEDULE_INVALID", func(in *app.GroupRunIn) { in.ServeAt = time.Now().Add(-time.Hour) })

	// a pickup has no place and no fee; to each one's address no minimum either
	run, err := a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "pickup", PlaceName: "x", ServeAt: r.serve, Fee: 500, MinOrder: 2000})
	noErr(t, err)
	if run.PlaceName != "" || run.Fee != 0 || run.MinOrder != 2000 || !run.ClosesAt.Equal(r.serve.Add(-time.Hour)) || run.Status != "open" ||
		len(run.Code) != 8 || run.WaitMinutes != 15 {
		t.Fatalf("a pickup run: %s", toJSON(t, run))
	}
	// one to a place and a time (SJ11); the same key twice is one run
	in := base
	in.Key = uniq("k")
	first, err := a.StartGroupRun(ctx, r.branchID, r.owner, in)
	noErr(t, err)
	again, err := a.StartGroupRun(ctx, r.branchID, r.owner, in)
	noErr(t, err)
	if again.ID != first.ID {
		t.Fatalf("the same key started two runs: %d, %d", first.ID, again.ID)
	}
	wantCode(t, start(base), "RUN_SAME")
	// the link of a run is found as a group order's is
	v, err := a.GoLink(ctx, first.Code, 0, "zh")
	noErr(t, err)
	if v.Seat != "run" || v.Run == nil || v.Run.PlaceName != "Tower" || v.Run.Fee != 1000 || v.Run.Orders != 0 || v.Order != nil {
		t.Fatalf("the run's link: %s", toJSON(t, v))
	}

	// before anyone orders, anything changes; after, the place and the money stay (SJ12)
	ed := base
	twenty := 20
	ed.Note, ed.Fee, ed.MaxOrders = "十二点前下单", 1500, &twenty
	run, err = a.EditGroupRun(ctx, r.branchID, first.ID, r.owner, ed)
	noErr(t, err)
	if run.Fee != 1500 || run.Note != "十二点前下单" {
		t.Fatalf("edited before any order: %s", toJSON(t, run))
	}
	_, phone := customer(t)
	r.place(t, run, phone, runLine(r.tea, 1))
	ed.Fee = 1000
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, ed)
	wantCode(t, err, "RUN_LOCKED")
	ed.Fee, ed.ServeAt = 1500, r.serve.Add(time.Hour)
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, ed)
	wantCode(t, err, "RUN_LOCKED")
	ed.ServeAt, ed.Note = r.serve, "改了一句话"
	m := 30
	ed.MaxOrders = &m
	run, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, ed)
	noErr(t, err)
	fewer := 25
	ed.MaxOrders = &fewer
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, ed)
	wantCode(t, err, "RUN_LOCKED")
	if run.Note != "改了一句话" || run.Orders != 1 || run.Goods != 9000 {
		t.Fatalf("edited after an order: %s", toJSON(t, run))
	}
	// staff of another store do not see it
	other := newStore(t, false)
	if _, err := a.StoreGroupRun(ctx, other.branchID, run.ID, userByLogin(t, other.ownerName)); err == nil {
		t.Fatal("another store read the run")
	}
}

// SJ18–SJ24, SJ39, SJ40: ordering on a run, and its deadline.
func TestGroupRunOrders(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	one := 1
	two := 2
	run := r.drop(t, func(in *app.GroupRunIn) {
		in.MaxOrders = &two
		in.Items = []app.GroupRunItemIn{{ItemID: r.tea, Cap: &one}, {ItemID: r.rice}}
	})
	_, ann := customer(t)
	_, bob := customer(t)
	_, cat := customer(t)

	// only these goods, and no more than there are
	_, err := r.runQuote(t, run, ann, nil, runLine(r.noodles, 1))
	wantCode(t, err, "RUN_ONLY")
	_, err = r.runQuote(t, run, ann, nil, runLine(r.tea, 2))
	wantCode(t, err, "RUN_ITEM_FULL")
	// two at once for the last tea: one gets it
	qa, err := r.runQuote(t, run, ann, nil, runLine(r.tea, 1))
	noErr(t, err)
	qb, err := r.runQuote(t, run, bob, nil, runLine(r.tea, 1), runLine(r.rice, 1))
	noErr(t, err)
	if qa.ServiceType != "delivery" || qa.ScheduledFor == nil || !qa.ScheduledFor.Equal(r.serve) || qa.Totals.DeliveryFee != 1000 ||
		qa.Run == nil || qa.Run.Code != run.Code || qa.Input.ZoneID != nil {
		t.Fatalf("a run's quote: %s", toJSON(t, qa))
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, x := range []struct {
		q     *app.Quote
		phone string
	}{{qa, ann}, {qb, bob}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.PlaceOrder(ctx, r.slug, x.phone, uniq("k"), app.PlaceOrderInput{QuoteID: x.q.ID, CustomerName: "N"})
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("two orders for the last tea: %v, %v", errs[0], errs[1])
	}
	for _, err := range errs {
		if err != nil {
			wantCode(t, err, "RUN_ITEM_FULL")
		}
	}
	// whoever did not get it orders rice; one order each (SJ20)
	who, other := ann, bob
	if errs[0] != nil {
		who, other = bob, ann
	}
	riceNote := runLine(r.rice, 1)
	riceNote.Note = "不要葱"
	o2 := r.place(t, run, other, riceNote)
	tok := r.token
	_, err = r.runQuote(t, run, who, nil, runLine(r.rice, 1))
	wantCode(t, err, "RUN_ORDERED")
	// it takes two orders
	_, err = r.runQuote(t, run, cat, nil, runLine(r.rice, 1))
	wantCode(t, err, "RUN_FULL")

	so, err := a.GetOrder(ctx, o2.ID)
	noErr(t, err)
	if so.AddressLine != "Ayala Ave, Makati" || so.AddressNote != "18F 前台找 Ann" || so.ServiceType != "delivery" {
		t.Fatalf("the order to the place: %s", toJSON(t, so))
	}
	var no int
	var deadline time.Time
	var typ, place string
	noErr(t, a.DB.QueryRow(ctx, `SELECT run_no, accept_deadline, order_type, place_name FROM orders WHERE id=$1`, o2.ID).Scan(&no, &deadline, &typ, &place))
	if no != 2 || !deadline.After(run.ClosesAt) || typ != "web" || place != "Ayala Tower One" {
		t.Fatalf("the order's run: no %d, deadline %v, type %s, place %s", no, deadline, typ, place)
	}
	// it waits on the run's page: not on the order desk, not accepted by hand, not timed out (SJ23)
	desk, err := a.ListOrders(ctx, r.branchID, "active")
	noErr(t, err)
	hist, err := a.ListOrders(ctx, r.branchID, "history")
	noErr(t, err)
	for _, o := range append(desk, hist...) {
		if o.ID == o2.ID {
			t.Fatal("an order of an open run is on the order desk")
		}
	}
	_, err = a.Accept(ctx, o2.ID, 0, r.staff)
	wantCode(t, err, "RUN_OPEN")
	_, err = a.DB.Exec(ctx, `UPDATE orders SET accept_deadline = now() - interval '1 minute' WHERE id=$1`, o2.ID)
	noErr(t, err)
	_, err = a.ExpirePendingOrders(ctx)
	noErr(t, err)
	if st, _ := orderState(t, o2.ID); st != "pending" {
		t.Fatalf("the timer took the order of an open run: %s", st)
	}
	// the store's list names who and where; anyone's names a first letter and the goods
	rows, err := a.GroupRunOrders(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if len(rows) != 2 || rows[0].RunNo != 1 || rows[1].RunNo != 2 || rows[0].Unit != "" || rows[1].Unit != "18F 前台找 Ann" ||
		len(rows[1].Goods) != 1 || rows[1].Goods[0].Name != "卤肉饭" || rows[1].Goods[0].Qty != 1 {
		t.Fatalf("the store's list: %s", toJSON(t, rows))
	}
	// the kitchen's sum lists the note after (SJ25); the label prints the order number's last 3 (SJ26)
	if rows[1].Goods[0].Note != "不要葱" || rows[0].Goods[0].Note != "" || rows[1].OrderNo != so.OrderNo || len(so.OrderNo) != 20 {
		t.Fatalf("the store's list, its notes and numbers: %s (order %s)", toJSON(t, rows), so.OrderNo)
	}
	pub, err := a.GroupRunByCode(ctx, run.Code, 0)
	noErr(t, err)
	if pub.Orders != 2 || len(pub.Lines) != 2 || pub.Lines[1].Who != "N**" && pub.Lines[1].Who != "A**" || pub.Lines[1].Goods != "卤肉饭 ×1" ||
		pub.Items[0].Taken != 1 || strings.Contains(toJSON(t, pub), "18F") {
		t.Fatalf("the run's page: %s", toJSON(t, pub))
	}

	// 加单 before the deadline (SJ22): within its goods
	_, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{runLine(r.noodles, 1)}})
	wantCode(t, err, "RUN_ONLY")
	o, err := a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{runLine(r.rice, 1)}})
	noErr(t, err)
	checked(t, "added to before the deadline", o.ID)

	// the deadline: both accepted together, nothing more after (SJ23, SJ24)
	_, err = a.DB.Exec(ctx, `UPDATE group_runs SET closes_at = now() - interval '1 minute' WHERE id=$1`, run.ID)
	noErr(t, err)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	got, err := a.StoreGroupRun(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if got.Status != "closed" || got.EndedAt == nil {
		t.Fatalf("the run at its deadline: %s", toJSON(t, got))
	}
	for _, x := range rows {
		if st, _ := orderState(t, x.OrderID); st != "accepted" {
			t.Fatalf("order %d at the deadline: %s", x.OrderID, st)
		}
		checked(t, "accepted at the deadline", x.OrderID)
	}
	_, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{runLine(r.rice, 1)}})
	wantCode(t, err, "RUN_CLOSED")
	if v, err := a.OrderByToken(ctx, tok); err != nil || v.Addon == nil || v.Addon.Open || v.Addon.Why != "run_closed" {
		t.Fatalf("the order's page after the deadline: %v %s", err, toJSON(t, v.Addon))
	}
	_, err = r.runQuote(t, run, cat, nil, runLine(r.rice, 1))
	wantCode(t, err, "RUN_CLOSED")
	desk, err = a.ListOrders(ctx, r.branchID, "active")
	noErr(t, err)
	if len(desk) != 2 {
		t.Fatalf("after the deadline the order desk has %d orders", len(desk))
	}
	// the place and the time go with the run
	win, err := a.OrderEditWindow(ctx, o2.ID)
	noErr(t, err)
	if win.Fields[app.FieldAddress] != "group_run" || win.Fields[app.FieldTime] != "group_run" || win.Fields[app.FieldWayIn] != "" {
		t.Fatalf("what may change on an order of a run: %v", win.Fields)
	}

	// postponed: the orders move, no amount does (SJ38)
	later := r.serve.Add(30 * time.Minute)
	_, err = a.PostponeGroupRun(ctx, r.branchID, run.ID, r.owner, later)
	noErr(t, err)
	var at time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT scheduled_for FROM orders WHERE id=$1`, o2.ID).Scan(&at))
	if !at.Equal(later) {
		t.Fatalf("postponed to %v, the order is for %v", later, at)
	}
	checked(t, "postponed", o2.ID)
}

// SJ-S4: an order of a run delivered, then given back line by line; the
// last line takes the run's fee with it (S11).
func TestGroupRunSampleSJS4(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	run := r.drop(t, nil)
	// rice 150.00 + tea 90.00 = 240.00, below 300.00; + 10.00 = 250.00
	// how to find them at the place is 50 characters at most (SJ19)
	q, err := r.runQuote(t, run, phone, nil, runLine(r.rice, 1), runLine(r.tea, 1))
	noErr(t, err)
	_, err = a.PlaceOrder(ctx, r.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "D", AddressNote: strings.Repeat("楼", 51)})
	wantCode(t, err, "VALIDATION")
	o := r.place(t, run, phone, runLine(r.rice, 1), runLine(r.tea, 1))
	if o.Totals.Total != 25000 || o.Totals.DeliveryFee != 1000 {
		t.Fatalf("SJ-S4: %+v", o.Totals)
	}
	_, err = a.DB.Exec(ctx, `UPDATE group_runs SET closes_at = now() - interval '1 minute' WHERE id=$1`, run.ID)
	noErr(t, err)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	o = deliver(t, r.store, o)
	if o.RunNo != 1 {
		t.Fatalf("SJ-S4: the order's number in the run is %d", o.RunNo)
	}
	// the tea, 90.00; then the rice, the last line: 150.00 + 10.00 = 160.00; 90.00 + 160.00 = 250.00
	refundOf(t, r.store, o, "store", 9000, nil, itemByName(o, "珍珠奶茶"))
	refundOf(t, r.store, o, "store", 16000, nil, itemByName(o, "卤肉饭"))
}

// A run called off (SJ12, SJ37): each of its orders refused, with why.
func TestGroupRunCancel(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	run := r.drop(t, nil)
	o := r.place(t, run, phone, runLine(r.rice, 1))
	_, err := a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "")
	wantCode(t, err, "VALIDATION")
	got, err := a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "下雨送不了")
	noErr(t, err)
	if got.Status != "cancelled" || got.EndReason != "下雨送不了" {
		t.Fatalf("the run called off: %s", toJSON(t, got))
	}
	if st, why := orderState(t, o.ID); st != "rejected" || why != "拼单取消：下雨送不了" {
		t.Fatalf("its order: %s %q", st, why)
	}
	checked(t, "called off", o.ID)
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	wantCode(t, err, "RUN_CLOSED")
	// a pickup run: no fee, its own minimum (SJ36)
	pick, err := a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "pickup", ServeAt: r.serve, MinOrder: 10000})
	noErr(t, err)
	_, err = r.runQuote(t, pick, phone, nil, runLine(r.tea, 1))
	wantCode(t, err, "BELOW_MINIMUM")
	q, err := r.runQuote(t, pick, phone, nil, runLine(r.rice, 1))
	noErr(t, err)
	if q.ServiceType != "pickup" || q.Totals.DeliveryFee != 0 || q.Totals.Total != 15000 {
		t.Fatalf("a pickup run's quote: %s", toJSON(t, q))
	}
	po, err := r.order(t, q, phone, false, nil)
	noErr(t, err)
	checked(t, "a pickup of a run", po.ID)
}

// SJ-S8 (docs/PRICING_CHECK.md §4, worked out by hand there): one who comes
// into a run by its link, wherever it was passed on, pays the run's money.
func TestPricingSampleSJS8_RunByItsLink(t *testing.T) {
	r := newRunShop(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Fee = 2000 })
	_, phone := customer(t)
	// 卤肉饭 150.00 × 2 = 300.00, the run's fee each 20.00: 320.00
	o := r.place(t, run, phone, runLine(r.rice, 2))
	if o.Totals.Subtotal != 30000 || o.Totals.DeliveryFee != 2000 || o.Totals.Total != 32000 {
		t.Fatalf("SJ-S8: %+v; by hand 300.00 + 20.00 = 320.00", o.Totals)
	}
	checked(t, "SJ-S8 从拼单链接加入", o.ID)
	// the same cart outside the run: the area's 49.00, 349.00
	plain, err := r.ownQuote(phone, 0, runLine(r.rice, 2))
	noErr(t, err)
	if plain.Totals.Subtotal != 30000 || plain.Totals.DeliveryFee != 4900 || plain.Totals.Total != 34900 {
		t.Fatalf("SJ-S8 outside the run: %+v; by hand 300.00 + 49.00 = 349.00", plain.Totals)
	}
	_, err = testApp.CloseGroupRunNow(context.Background(), r.branchID, run.ID, r.owner)
	noErr(t, err)
	checked(t, "SJ-S8 截单", o.ID)
}

// Group orders are not posted to the plaza any more (brian 2027-01-02,
// docs/MERCHANT_GROUP_ORDER_DESIGN.md §21.2): it has no topic 拼单, and no
// post, a store's or a customer's, carries one.
func TestGroupOrdersAreNotInThePlaza(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	newPlace(t).in(t, r.store, 0)
	_, err := a.PlazaFeed(ctx, app.PostViewer{}, plazaOf(t, r.store), app.PlazaQuery{Tab: "new", Topic: "run"})
	wantCode(t, err, "VALIDATION")
	run := r.drop(t, nil)
	_, err = a.CreatePosts(ctx, r.branchID, 0, app.PostIn{Body: "一起拼", Cards: []app.CardRef{{K: "run", ID: run.ID}}}, uniq("k"))
	wantCode(t, err, "VALIDATION")
	id, _ := customer(t)
	_, err = a.CreateCustomerPost(ctx, id, app.CustomerPostIn{Body: "一起拼", Topic: "run"}, uniq("k"))
	wantCode(t, err, "VALIDATION")
}
