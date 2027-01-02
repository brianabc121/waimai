package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md, DF1–DF15). The amounts of
// DF-S1–DF-S8 are worked out by hand in docs/PRICING_CHECK.md §4 and, as
// B-S119–B-S125, in docs/BALANCE_CHECK.md §4; never copy one from the
// program's output.

// payShop is a store of runShop's goods (rice 150.00, noodles 180.00, tea
// 90.00, its area's fee 49.00, minimum 150.00) with a GCash code.
type payShop struct {
	*runShop
	gcash int64
}

func newPayShop(t *testing.T) *payShop {
	t.Helper()
	r := newRunShop(t)
	was := app.PayAskOn
	app.PayAskOn = true
	t.Cleanup(func() { app.PayAskOn = was })
	s := &payShop{runShop: r, gcash: r.payCode(t)}
	// somebody listens to its orders
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO webhook_endpoints (merchant_id, url, secret, secret_last4, types, all_branches, created_by)
		SELECT merchant_id, 'https://example.com/hook', '\x00', 'xxxx', '{order.created}', true, $2 FROM branches WHERE id=$1`, s.branchID, r.owner.ID)
	noErr(t, err)
	return s
}

// holds is a customer with so much of balance at the store: given back of an
// order of five portions of rice, 750.00.
func (s *payShop) holds(t *testing.T, amount int64) (int64, string) {
	t.Helper()
	ctx, a := context.Background(), testApp
	id, phone := customer(t)
	pre, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{runLine(s.rice, 5)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, s.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "卤肉饭").ID, 5), Reason: "凉了", ToCredit: true,
		Amount: i64(amount), Consent: "in_person", IdemKey: uniq("i")}, s.staff)
	noErr(t, err)
	s.has(t, "given", id, amount)
	return id, phone
}

// has checks a customer's balance at the store.
func (s *payShop) has(t *testing.T, step string, customerID, want int64) {
	t.Helper()
	if c := creditAt(t, customerID, s.branchID); c != want {
		t.Fatalf("%s: customer %d holds %d; by hand %d", step, customerID, c, want)
	}
}

// asking is an order of one of each (420.00 + 49.00 = 469.00, more by opt)
// with what its page and its link know of it.
type asking struct {
	id          int64
	token, code string
}

func (s *payShop) set() []app.QuoteLineInput {
	return []app.QuoteLineInput{runLine(s.rice, 1), runLine(s.noodles, 1), runLine(s.tea, 1)}
}

func (s *payShop) quoteFor(t *testing.T, phone, service string, at *time.Time) *app.Quote {
	t.Helper()
	in := app.QuoteInput{ServiceType: service, Items: s.set(), ScheduledFor: at}
	if service == "delivery" {
		in.ZoneID = &s.zoneID
	}
	q, err := testApp.CreateQuote(context.Background(), s.slug, in, phone)
	noErr(t, err)
	return q
}

// first places the order to be paid by a friend first (DF3).
func (s *payShop) first(t *testing.T, phone, service string, at *time.Time) (asking, error) {
	t.Helper()
	q := s.quoteFor(t, phone, service, at)
	p, err := testApp.PlaceOrder(context.Background(), s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周",
		AddressLine: "1 Ayala Ave", PayAsk: &app.PayAskIn{Note: "帮我付一下"}})
	if err != nil {
		return asking{}, err
	}
	return asking{id: p.OrderID, token: p.AccessToken, code: p.PayCode}, nil
}

func (s *payShop) mustFirst(t *testing.T, phone string) asking {
	t.Helper()
	k, err := s.first(t, phone, "delivery", nil)
	noErr(t, err)
	checked(t, "asked first", k.id)
	return k
}

// later places it to be paid at the door, then asks (DF4).
func (s *payShop) later(t *testing.T, customerID int64, phone string, use bool) asking {
	t.Helper()
	ctx, a := context.Background(), testApp
	q := s.quoteFor(t, phone, "delivery", nil)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周", AddressLine: "1 Ayala Ave",
		UseCredit: use, CashTender: i64(50000)})
	noErr(t, err)
	v, err := a.AskPay(ctx, p.AccessToken, customerID, app.PayAskIn{Note: "帮我付一下"})
	noErr(t, err)
	checked(t, "asked later", p.OrderID)
	return asking{id: p.OrderID, token: p.AccessToken, code: v.Code}
}

func (s *payShop) order(t *testing.T, id int64) *app.Order {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	return o
}

// pays is a friend paying it all from their balance.
func (s *payShop) pays(t *testing.T, k asking, friend, amount int64) error {
	t.Helper()
	_, err := testApp.PayFromBalance(context.Background(), k.code, friend, uniq("p"), app.PayAskPayIn{Amount: amount})
	return err
}

// friendPaysOne leaves an order a friend paid from their balance, for the
// checks over all orders (booksTogetherAsAlone).
func friendPaysOne(t *testing.T) {
	t.Helper()
	s := newPayShop(t)
	_, phone := customer(t)
	jie, _ := s.holds(t, 62000)
	k := s.mustFirst(t, phone)
	noErr(t, s.pays(t, k, jie, 46900))
	checked(t, "paid by a friend", k.id)
}

// sends is a friend transferring to the store's code and saying so.
func (s *payShop) sends(t *testing.T, k asking, friend int64, amount *int64) error {
	t.Helper()
	ctx, a := context.Background(), testApp
	pic, err := a.AddPayAskProof(ctx, k.code, friend, app.Upload{Data: smallJPEG(t)})
	if err != nil {
		return err
	}
	_, err = a.ClaimPayAsk(ctx, k.code, friend, app.RunPayIn{ChannelID: s.gcash, ProofID: pic, Ref: "GC-" + uniq("")[:6], Amount: amount})
	return err
}

// takes is a friend saying they pay it.
func (s *payShop) takes(t *testing.T, k asking, friend int64) {
	t.Helper()
	_, err := testApp.TakePayAsk(context.Background(), k.code, friend)
	noErr(t, err)
}

// says is the store's word on the transfer it looks at.
func (s *payShop) says(t *testing.T, k asking, came bool) (*app.Order, error) {
	t.Helper()
	return testApp.DecidePayAsk(context.Background(), s.branchID, k.id, payWord(t, k.id, came), s.owner)
}

// out makes the order's goods and gives it to a rider who leaves with it.
func (s *payShop) out(t *testing.T, id int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	o := s.ready(t, id)
	o, err := a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	return o
}

// ready makes the order's goods and packs it.
func (s *payShop) ready(t *testing.T, id int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), testApp
	o := s.order(t, id)
	var err error
	if o.AcceptanceStatus != "accepted" {
		o, err = a.Accept(ctx, id, 0, s.staff)
		noErr(t, err)
	}
	for _, it := range o.Items {
		if it.PrepStatus != "cancelled" && it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	return o
}

// late moves the asking's time and its friend's ten minutes by so much back.
func (s *payShop) late(t *testing.T, k asking, by time.Duration) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE pay_asks SET expires_at = expires_at - make_interval(secs => $2),
		hold_until = hold_until - make_interval(secs => $2), ended_at = ended_at - make_interval(secs => $2) WHERE code=$1`, k.code, by.Seconds())
	noErr(t, err)
}

func (s *payShop) clock(t *testing.T) {
	t.Helper()
	_, err := testApp.RunPayAskClock(context.Background())
	noErr(t, err)
}

func (s *payShop) view(t *testing.T, k asking, who int64) *app.PayAsk {
	t.Helper()
	v, err := testApp.PayAskOf(context.Background(), k.code, who)
	noErr(t, err)
	return v
}

func (s *payShop) listed(t *testing.T, id int64) bool {
	t.Helper()
	l, err := testApp.ListOrders(context.Background(), s.branchID, "active")
	noErr(t, err)
	for _, o := range l {
		if o.ID == id {
			return true
		}
	}
	return false
}

// hookSaid are the webhook events said of an order.
func hookSaid(t *testing.T, id int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(string_agg(type, ' ' ORDER BY id), '') FROM open_events
		WHERE object_kind='order' AND object_id=$1`, id).Scan(&s))
	return s
}

// journalsOf are the kinds of the journals of an order with what each moved
// on the customers' accounts.
func journalsOf(t *testing.T, id int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(string_agg(x.kind || ' ' || x.customer_id || ' ' || x.amount, ', ' ORDER BY x.id), '')
		FROM (SELECT j.id, j.kind, w.customer_id, sum(p.amount) AS amount FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id=$1 AND w.customer_id IS NOT NULL GROUP BY 1, 2, 3) x`, id).Scan(&s))
	return s
}

// B-S119 and DF-S1: 150.00 + 180.00 + 90.00 + 49.00 = 469.00, asked of a
// friend as it is placed. A-Jie's 620.00 pays it: 151.00 left. The tea is
// out of stock: 90.00 goes back to A-Jie, 241.00, nothing to Xiao Zhou.
func TestBalanceSampleBS119_FriendPaysFromBalance(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	jie, _ := s.holds(t, 62000)
	k := s.mustFirst(t, zhouPhone)
	o := s.order(t, k.id)
	if o.Totals.Total != 46900 || !o.AwaitingPayer || o.CashTender != nil || o.CreditPaid != 0 {
		t.Fatalf("DF-S1 placed: %d waiting %v tender %v; by hand 469.00", o.Totals.Total, o.AwaitingPayer, o.CashTender)
	}
	// the store does not see it, nor do its webhooks (DF3)
	if s.listed(t, k.id) || hookSaid(t, k.id) != "" {
		t.Fatalf("DF-S1: the store sees it before it is paid: %v %q", s.listed(t, k.id), hookSaid(t, k.id))
	}
	_, err := a.Accept(ctx, k.id, 0, s.staff)
	wantCode(t, err, "PAY_ASK_WAITS")
	if v := s.view(t, k, 0); v.Status != "open" || v.Amount != 46900 || v.Note != "帮我付一下" || v.ExpiresAt == nil || v.Mine {
		t.Fatalf("DF-S1 the page: %s", toJSON(t, v))
	}

	s.takes(t, k, jie)
	if v := s.view(t, k, jie); v.Status != "paying" || !v.Mine || v.HoldUntil == nil {
		t.Fatalf("DF-S1 A-Jie's page: %s", toJSON(t, v))
	}
	noErr(t, s.pays(t, k, jie, 46900))
	checked(t, "DF-S1 paid", k.id)
	s.has(t, "DF-S1 paid", jie, 15100)
	s.has(t, "DF-S1 paid", zhou, 0)
	o = s.order(t, k.id)
	if o.AwaitingPayer || o.CreditPaid != 46900 || o.Due != 0 || o.PayerCustomerID != jie ||
		!s.listed(t, k.id) || hookSaid(t, k.id) != "order.created" {
		t.Fatalf("DF-S1 paid: waiting %v, balance %d, due %d, payer %d, listed %v, told %q", o.AwaitingPayer, o.CreditPaid, o.Due,
			o.PayerCustomerID, s.listed(t, k.id), hookSaid(t, k.id))
	}
	if v := s.view(t, k, jie); v.Status != "paid" || !v.Mine || v.Amount != 46900 || v.PaidHow != "credit" {
		t.Fatalf("DF-S1 A-Jie's page, paid: %s", toJSON(t, v))
	}
	walletClean(t)

	o, err = a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	r, err := a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "卖完了"}, s.staff, true)
	noErr(t, err)
	if r.Order.Totals.Total != 37900 || r.Order.CreditPaid != 37900 {
		t.Fatalf("DF-S1 no tea: %d, %d of it from the balance; by hand 379.00", r.Order.Totals.Total, r.Order.CreditPaid)
	}
	s.has(t, "DF-S1 no tea", jie, 24100)
	s.has(t, "DF-S1 no tea", zhou, 0)
	checked(t, "DF-S1 no tea", k.id)
	walletClean(t)

	// the rider takes nothing (DF13); given back after it was delivered, it is A-Jie's again:
	// 150.00 of rice, 241.00 + 150.00 = 391.00
	o = s.out(t, k.id)
	checked(t, "DF-S1 on the way", k.id)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Due != 0 {
		t.Fatalf("DF-S1 delivered: %s, due %d", o.PaymentStatus, o.Due)
	}
	checked(t, "DF-S1 delivered", k.id)
	_, _, err = a.Refund(ctx, k.id, app.RefundInput{Lines: refundLines(itemByName(o, "卤肉饭").ID, 1), Reason: "凉了", Method: "balance", IdemKey: uniq("i")}, s.staff)
	noErr(t, err)
	s.has(t, "DF-S1 refunded", jie, 39100)
	s.has(t, "DF-S1 refunded", zhou, 0)
	checked(t, "DF-S1 refunded", k.id)
	walletClean(t)
}

// DF-S2 (DF8, DF12, P6): 420.00 − 30.00 + 49.00 = 439.00 by transfer, seen,
// accepted in the same press; the store cancels it: 439.00 is A-Jie's to have
// back, the promotion's use is given back, the store keeps nothing.
func TestPricingSampleDFS2_TransferThenCancelled(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	promo := s.promo(t, app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000, AppliesDelivery: true})
	_, zhouPhone := customer(t)
	jie, _ := customer(t)
	k := s.mustFirst(t, zhouPhone)
	if o := s.order(t, k.id); o.Totals.Total != 43900 {
		t.Fatalf("DF-S2: %d; by hand 439.00", o.Totals.Total)
	}
	if n := s.used(t, promo); n != 1 {
		t.Fatalf("DF-S2: the promotion was used %d times", n)
	}
	// who did not say they pay it sends nothing
	wantCode(t, s.sends(t, k, jie, nil), "PAY_ASK_NOT_YOURS")
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, i64(43900)))
	checked(t, "DF-S2 sent", k.id)
	// the store sees it now, and says whether the money came before anything else
	if o := s.order(t, k.id); o.AwaitingPayer || !s.listed(t, k.id) || hookSaid(t, k.id) != "order.created" {
		t.Fatalf("DF-S2 sent: waiting %v, listed %v, told %q", o.AwaitingPayer, s.listed(t, k.id), hookSaid(t, k.id))
	}
	_, err := a.Accept(ctx, k.id, 0, s.staff)
	wantCode(t, err, "PAY_ASK_UNSEEN")
	o, err := s.says(t, k, true)
	noErr(t, err)
	if o.AcceptanceStatus != "accepted" || o.PaymentStatus != "paid" || o.PaymentMethod != "prepaid" || o.AmountReceived == nil || *o.AmountReceived != 43900 ||
		o.PayerCustomerID != jie {
		t.Fatalf("DF-S2 seen: %s %s %s received %v payer %d", o.AcceptanceStatus, o.PaymentStatus, o.PaymentMethod, o.AmountReceived, o.PayerCustomerID)
	}
	checked(t, "DF-S2 seen", k.id)
	_, err = s.says(t, k, true)
	if err == nil {
		t.Fatal("DF-S2: the same transfer was seen twice")
	}
	o, err = a.StaffCancel(ctx, k.id, 0, "厨房停电", s.staff)
	noErr(t, err)
	o = s.order(t, k.id)
	if o.Overpaid != 43900 || o.OverpaidOwed != 43900 || !o.OverpaidOpen || s.used(t, promo) != 0 {
		t.Fatalf("DF-S2 cancelled: over %d owed %d open %v, promotion used %d; by hand 439.00", o.Overpaid, o.OverpaidOwed, o.OverpaidOpen, s.used(t, promo))
	}
	checked(t, "DF-S2 cancelled", k.id)
	if o, err = a.RefundOverpaid(ctx, k.id, app.OverpaidInput{IdemKey: uniq("i")}, s.staff); err != nil || o.OverpaidOwed != 0 {
		t.Fatalf("DF-S2 given back: %v, owed %d", err, o.OverpaidOwed)
	}
	checked(t, "DF-S2 given back", k.id)
	if j := journalsOf(t, k.id); j != "" {
		t.Fatalf("DF-S2: no balance has a part in it: %s", j)
	}
	walletClean(t)
}

// B-S120 and DF-S3 (DF12): 469.00 by transfer, delivered; 90.00 of tea given
// back into a balance is A-Jie's 90.00, nobody else's, whatever code the
// staff took; the store keeps 469.00 − 90.00 = 379.00.
func TestBalanceSampleBS120_TransferRefundedIntoBalance(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	jie, _ := customer(t)
	k := s.mustFirst(t, zhouPhone)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	o, err := s.says(t, k, true)
	noErr(t, err)
	o = s.out(t, k.id)
	checked(t, "DF-S3 on the way", k.id)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	checked(t, "DF-S3 delivered", k.id)
	in := app.RefundInput{Lines: refundLines(itemByName(o, "珍珠奶茶").ID, 1), Reason: "洒了", ToCredit: true, Consent: "chat", Dry: true}
	rq, _, err := a.Refund(ctx, k.id, in, s.staff)
	noErr(t, err)
	if !rq.CanCredit || rq.Suggested != 9000 {
		t.Fatalf("DF-S3 the refund dialog: %s; by hand 90.00", toJSON(t, rq))
	}
	in.Dry, in.IdemKey = false, uniq("i")
	_, _, err = a.Refund(ctx, k.id, in, s.staff)
	noErr(t, err)
	s.has(t, "DF-S3 refunded", jie, 9000)
	s.has(t, "DF-S3 refunded", zhou, 0)
	checked(t, "DF-S3 refunded", k.id)
	if rc := s.reconToday(t); reconRow(rc, "online") != 46900 {
		t.Fatalf("DF-S3: the online row is %d; by hand 469.00", reconRow(rc, "online"))
	}
	walletClean(t)
}

// B-S121 and DF-S4 (DF6, DF9, DF13): Xiao Zhou paid 50.00 of 469.00 from
// their own balance, 419.00 to pay at the door with 500.00. A-Jie pays all of
// it, 469.00 of 500.00: 31.00 left. Xiao Zhou has their 50.00 back at once;
// the rider takes nothing and brings no change.
func TestBalanceSampleBS121_OwnBalanceComesBack(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := s.holds(t, 5000)
	jie, _ := s.holds(t, 50000)
	k := s.later(t, zhou, zhouPhone, true)
	o := s.order(t, k.id)
	if o.CreditPaid != 5000 || o.Due != 41900 || o.CashTender == nil {
		t.Fatalf("DF-S4 placed: %d from the balance, due %d, tender %v; by hand 50.00, 419.00", o.CreditPaid, o.Due, o.CashTender)
	}
	s.has(t, "DF-S4 placed", zhou, 0)
	// an order to pay at the door goes its way meanwhile (DF4)
	if !s.listed(t, k.id) || o.AwaitingPayer {
		t.Fatal("DF-S4: an order paid at the door waits for a friend")
	}
	o, err := a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	if v := s.view(t, k, jie); v.Amount != 46900 || v.ExpiresAt != nil || v.Timing != "later" {
		t.Fatalf("DF-S4 the page: %s; by hand all of it, 469.00", toJSON(t, v))
	}
	noErr(t, s.pays(t, k, jie, 46900))
	checked(t, "DF-S4 paid", k.id)
	s.has(t, "DF-S4 paid", zhou, 5000)
	s.has(t, "DF-S4 paid", jie, 3100)
	o = s.order(t, k.id)
	if o.CreditPaid != 46900 || o.Due != 0 || o.CashTender != nil {
		t.Fatalf("DF-S4 paid: %d from the balance, due %d, tender %v", o.CreditPaid, o.Due, o.CashTender)
	}
	walletClean(t)
	o = s.out(t, k.id)
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	checked(t, "DF-S4 delivered", k.id)
	var taken int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount_collected), 0) FROM cash_collections WHERE order_id=$1`, k.id).Scan(&taken))
	if taken != 0 {
		t.Fatalf("DF-S4: the rider took %d; by hand nothing", taken)
	}
	walletClean(t)
}

// B-S122 and DF-S5 (DF5, DF8): A-Jie says 469.00 was sent; Maria cannot pay
// meanwhile; the store did not get it; then Maria's 500.00 pays it: 31.00
// left. The order took in nothing in advance and 469.00 from a balance, not
// 938.00.
func TestBalanceSampleBS122_NotSeenThenAnotherPays(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	_, zhouPhone := customer(t)
	jie, _ := customer(t)
	maria, _ := s.holds(t, 50000)
	k := s.mustFirst(t, zhouPhone)
	s.takes(t, k, jie)
	wantCode(t, s.pays(t, k, maria, 46900), "PAY_TAKEN")
	noErr(t, s.sends(t, k, jie, nil))
	// his ten minutes are over, his transfer still waits for the store
	s.late(t, k, 20*time.Minute)
	wantCode(t, s.pays(t, k, maria, 46900), "PAY_TAKEN")
	_, err := a.TakePayAsk(ctx, k.code, maria)
	wantCode(t, err, "PAY_TAKEN")
	if v := s.view(t, k, maria); v.Status != "checking" || v.Mine {
		t.Fatalf("DF-S5 Maria's page: %s", toJSON(t, v))
	}
	s.has(t, "DF-S5 refused", maria, 50000)

	_, err = s.says(t, k, false)
	noErr(t, err)
	checked(t, "DF-S5 not seen", k.id)
	o := s.order(t, k.id)
	if !o.AwaitingPayer || o.AmountReceived != nil || s.listed(t, k.id) {
		t.Fatalf("DF-S5 not seen: waiting %v, received %v, listed %v", o.AwaitingPayer, o.AmountReceived, s.listed(t, k.id))
	}
	// he may send it again for ten minutes, then others may pay
	wantCode(t, s.pays(t, k, maria, 46900), "PAY_TAKEN")
	_, err = a.LeavePayAsk(ctx, k.code, jie)
	noErr(t, err)
	noErr(t, s.pays(t, k, maria, 46900))
	checked(t, "DF-S5 Maria paid", k.id)
	s.has(t, "DF-S5 Maria paid", maria, 3100)
	o = s.order(t, k.id)
	if o.CreditPaid != 46900 || o.AmountReceived != nil || o.PayerCustomerID != maria || o.AwaitingPayer {
		t.Fatalf("DF-S5 Maria paid: %d from the balance, %v in advance, payer %d; by hand 469.00 and nothing", o.CreditPaid, o.AmountReceived, o.PayerCustomerID)
	}
	// said once only, though the store saw the transfer, then not, then the order paid
	if x := hookSaid(t, k.id); strings.Count(x, "order.created") != 1 {
		t.Fatalf("DF-S5 the webhooks: %q", x)
	}
	walletClean(t)
}

// DF-S6 (§8, DF12, P6): nobody paid by the time: cancelled, its coupon and
// its stock back, nothing taken. A-Jie had begun to pay, and says 15 minutes
// later that 469.00 was sent: seen, all 469.00 is his to have back.
func TestPricingSampleDFS6_PaidAfterItWasCancelled(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	jie, _ := customer(t)
	maria, _ := customer(t)
	coupon := s.give(t, zhou, app.CouponStoreFree, 2000, 0, 7)
	one := int64(1)
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{LimitSet: true, Limit: &one}, app.Actor{Type: "system"}))
	none := []int64{}
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: s.set(), CouponIDs: &none}, zhouPhone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, zhouPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周", AddressLine: "1 Ayala Ave",
		PayAsk: &app.PayAskIn{}})
	noErr(t, err)
	k := asking{id: p.OrderID, token: p.AccessToken, code: p.PayCode}
	if o := s.order(t, k.id); o.Totals.Total != 46900 {
		t.Fatalf("DF-S6: %d; by hand 469.00", o.Totals.Total)
	}
	s.takes(t, k, jie)
	// its time is up while he is paying: it waits for his ten minutes
	_, err = a.DB.Exec(ctx, `UPDATE pay_asks SET expires_at = now() - interval '1 minute' WHERE code=$1`, k.code)
	noErr(t, err)
	s.clock(t)
	if st, _ := orderState(t, k.id); st != "pending" {
		t.Fatalf("DF-S6: %s while a friend is paying it", st)
	}
	s.late(t, k, 11*time.Minute)
	s.clock(t)
	if st, why := orderState(t, k.id); st != "cancelled" || why != "pay_ask_expired" || hookSaid(t, k.id) != "" {
		t.Fatalf("DF-S6 its time was up: %s %q, told %q", st, why, hookSaid(t, k.id))
	}
	checked(t, "DF-S6 cancelled", k.id)
	if v := s.view(t, k, jie); v.Status != "expired" {
		t.Fatalf("DF-S6 the page: %s", toJSON(t, v))
	}
	// the tea is there to be ordered again, the coupon was never touched
	if _, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &s.zoneID, Items: s.set()}, zhouPhone); err != nil {
		t.Fatalf("DF-S6: the last tea is not back: %v", err)
	}
	if st, _ := couponStatus(t, coupon); st != "unused" {
		t.Fatalf("DF-S6: the coupon is %s", st)
	}
	// nobody begins to pay it now, and who never did sends nothing
	_, err = a.TakePayAsk(ctx, k.code, maria)
	wantCode(t, err, "PAY_ASK_OVER")
	wantCode(t, s.sends(t, k, maria, nil), "PAY_ASK_OVER")

	noErr(t, s.sends(t, k, jie, nil))
	checked(t, "DF-S6 sent late", k.id)
	o, err := s.says(t, k, true)
	noErr(t, err)
	o = s.order(t, k.id)
	if o.AcceptanceStatus != "cancelled" || o.Overpaid != 46900 || o.OverpaidOwed != 46900 || o.PayerCustomerID != jie {
		t.Fatalf("DF-S6 seen late: %s over %d owed %d payer %d; by hand 469.00", o.AcceptanceStatus, o.Overpaid, o.OverpaidOwed, o.PayerCustomerID)
	}
	checked(t, "DF-S6 seen late", k.id)
	s.has(t, "DF-S6", zhou, 0)
	// a day later it is too late
	k2 := s.mustFirst(t, zhouPhone)
	s.takes(t, k2, jie)
	s.late(t, k2, time.Hour)
	s.clock(t)
	s.late(t, k2, 25*time.Hour)
	wantCode(t, s.sends(t, k2, jie, nil), "PAY_ASK_OVER")
	walletClean(t)
}

// B-S123 and DF-S7 (DF5, DF6, DF7): what is refused takes nothing: 400.00
// does not pay 469.00; a page that says 469.00 after the tea was taken off
// (379.00); the one who asked paying it from their own balance. The same
// press twice pays once.
func TestBalanceSampleBS123_RefusedTakesNothing(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := s.holds(t, 60000)
	jie, _ := s.holds(t, 40000)
	maria, _ := s.holds(t, 50000)
	k := s.later(t, zhou, zhouPhone, false)
	wantCode(t, s.pays(t, k, jie, 46900), "CREDIT_SHORT")
	s.has(t, "DF-S7 short", jie, 40000)
	wantCode(t, s.pays(t, k, zhou, 46900), "PAY_ASK_OWN")
	_, err := a.TakePayAsk(ctx, k.code, zhou)
	wantCode(t, err, "PAY_ASK_OWN")
	s.has(t, "DF-S7 own", zhou, 60000)

	o, err := a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	_, err = a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "卖完了"}, s.staff, true)
	noErr(t, err)
	checked(t, "DF-S7 no tea", k.id)
	wantCode(t, s.pays(t, k, maria, 46900), "PAY_CHANGED")
	s.has(t, "DF-S7 changed", maria, 50000)
	if j := journalsOf(t, k.id); j != "" {
		t.Fatalf("DF-S7: refused, and in the books: %s", j)
	}
	// 400.00 pays 379.00: 21.00 left; the same press again pays nothing more
	key := uniq("p")
	for range 2 {
		_, err = a.PayFromBalance(ctx, k.code, jie, key, app.PayAskPayIn{Amount: 37900})
		noErr(t, err)
		s.has(t, "DF-S7 paid", jie, 2100)
	}
	wantCode(t, s.pays(t, k, maria, 37900), "PAY_ASK_OVER")
	s.has(t, "DF-S7 paid", maria, 50000)
	checked(t, "DF-S7 paid", k.id)
	walletClean(t)
}

// B-S124 (DF7, DF12): a friend's stored value pays as any: 550.00 of it, a
// 50.00 bonus in it, pays 469.00 by its parts (426.37 + 42.63), and has both
// back when the store refuses the order. Two friends at once: one pays.
func TestBalanceSampleBS124_StoredValuePaysForAFriend(t *testing.T) {
	ts := tierStore(t, 50000, 5000)
	ctx, a := context.Background(), testApp
	was := app.PayAskOn
	app.PayAskOn = true
	t.Cleanup(func() { app.PayAskOn = was })
	s := &payShop{runShop: &runShop{store: ts.store, owner: userByLogin(t, ts.ownerName)}}
	plainStore(t, ts.store)
	s.gcash = s.payCode(t)
	_, err := a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 4900, Active: true})
	noErr(t, err)
	s.tea, s.rice, s.noodles = s.goods(t, "珍珠奶茶", 9000), s.goods(t, "卤肉饭", 15000), s.goods(t, "牛肉面", 18000)
	zhou, zhouPhone := customer(t)
	jie, _ := customer(t)
	ts.topupByCode(t, jie, ts.big)
	maria, _ := customer(t)
	ts.topupByCode(t, maria, ts.big)
	holdsStored(t, "B-S124 topped up", jie, s.branchID, 50000, 5000)
	k := s.mustFirst(t, zhouPhone)
	errs := make(chan error, 2)
	for _, who := range []int64{jie, maria} {
		go func() {
			_, err := a.PayFromBalance(ctx, k.code, who, uniq("p"), app.PayAskPayIn{Amount: 46900})
			errs <- err
		}()
	}
	e1, e2 := <-errs, <-errs
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("B-S124: two friends at once: %v, %v; by hand one of them pays", e1, e2)
	}
	o := s.order(t, k.id)
	payer, other := o.PayerCustomerID, jie+maria-o.PayerCustomerID
	// 469.00 × 50.00 ÷ 550.00 = 42.636…, the bonus part is rounded down: 42.63; principal 426.37
	holdsStored(t, "B-S124 paid", payer, s.branchID, 50000-42637, 5000-4263)
	holdsStored(t, "B-S124 the other", other, s.branchID, 50000, 5000)
	checked(t, "B-S124 paid", k.id)
	walletClean(t)
	_, err = a.Reject(ctx, k.id, 0, "忙不过来", s.staff)
	noErr(t, err)
	holdsStored(t, "B-S124 refused", payer, s.branchID, 50000, 5000)
	s.has(t, "B-S124 refused", zhou, 0)
	checked(t, "B-S124 refused", k.id)
	walletClean(t)
}

// DF-S8 (Q10, DF6, DF12, HD3–HD7): a group order of the group Ann made with
// Bob and Cat, paid by a friend outside it. Rice 150.00 is Ann's, noodles
// 180.00 Bob's, tea 90.00 Cat's, the fee 48.00 is 16.00 a head: 166.00,
// 196.00 and 106.00 make 468.00, all of it A-Jie's. No tea: 24.00 a head,
// 174.00, 204.00 and 0 make 378.00, and A-Jie has 90.00 back. What the three
// owe is between them: nobody's balance but A-Jie's moves.
func TestBalanceSampleBS125_FriendPaysAGroupOrder(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	ownRules(t, nil)
	_, err := a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 4800, Active: true})
	noErr(t, err)
	g := &gshop{store: s.store, brand: mainBrand(t, s.branchID), ann: old(t), bob: old(t), cat: old(t)}
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, g.ann).Scan(&g.annPhone))
	g.gid = ownGroup(t, g.ann)
	comeIn(t, g.gid, g.ann, g.bob, g.cat)
	lat, lng := 14.5547, 121.0244
	ad, err := a.SaveAddress(ctx, g.ann, 0, app.AddressInput{ContactName: "Ann", Phone: g.annPhone, PlaceName: "Tower",
		PlaceAddress: "1 Main St", Lat: &lat, Lng: &lng, Unit: "18F"})
	noErr(t, err)
	g.address = ad.ID
	jie, _ := s.holds(t, 62000)

	cart := g.start(t)
	g.add(t, g.ann, cart, runLine(s.rice, 1))
	g.add(t, g.bob, cart, runLine(s.noodles, 1))
	g.add(t, g.cat, cart, runLine(s.tea, 1))
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, g.annPhone, uniq("k"), app.PlaceOrderInput{QuoteID: g.quote(t, cart).ID, PayAsk: &app.PayAskIn{}})
	noErr(t, err)
	k := asking{id: p.OrderID, token: p.AccessToken, code: p.PayCode}
	checked(t, "DF-S8 asked", k.id)
	g.want(t, "DF-S8 asked", cart, 16600, 19600, 10600)

	noErr(t, s.pays(t, k, jie, 46800))
	checked(t, "DF-S8 paid", k.id)
	s.has(t, "DF-S8 paid", jie, 15200)
	g.want(t, "DF-S8 paid", cart, 16600, 19600, 10600)
	o, err := a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	_, err = a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "卖完了"}, s.staff, true)
	noErr(t, err)
	checked(t, "DF-S8 no tea", k.id)
	s.has(t, "DF-S8 no tea", jie, 24200)
	g.want(t, "DF-S8 no tea", cart, 17400, 20400, 0)
	for _, id := range []int64{g.ann, g.bob, g.cat} {
		s.has(t, "DF-S8", id, 0)
	}
	walletClean(t)
}

// DF1, DF14, DF15 and §8: what cannot be asked, until when it waits, and how
// often one asks.
func TestPayAskRefusedAndLimits(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	other, _ := customer(t)

	app.PayAskOn = false
	_, err := s.first(t, zhouPhone, "delivery", nil)
	wantCode(t, err, "PAY_ASK_OFF")
	app.PayAskOn = true
	_, err = a.DB.Exec(ctx, `UPDATE store_pay_codes SET file_id = file_id WHERE branch_id=$1`, s.branchID)
	noErr(t, err)

	// closing in 25 minutes it waits until then; in 5 minutes there is no time
	zone := s.zoneOf(t)
	hm := func(d time.Duration) string { return time.Now().In(zone).Add(d).Format("15:04") }
	hours := func(open, shut string) {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time=$2, close_time=$3 WHERE id=$1`, s.branchID, open, shut)
		noErr(t, err)
	}
	hours(hm(-time.Hour), hm(5*time.Minute))
	_, err = s.first(t, zhouPhone, "delivery", nil)
	wantCode(t, err, "PAY_ASK_NO_TIME")
	hours(hm(-time.Hour), hm(25*time.Minute))
	k := s.mustFirst(t, zhouPhone)
	if v := s.view(t, k, 0); v.ExpiresAt.After(time.Now().Add(25*time.Minute)) || v.ExpiresAt.Before(time.Now().Add(20*time.Minute)) {
		t.Fatalf("closing in 25 minutes it waits until %v", v.ExpiresAt)
	}
	hours("00:00", "00:00")

	// one asking an order; nobody but the one who placed it asks
	_, err = a.AskPay(ctx, k.token, other, app.PayAskIn{})
	wantCode(t, err, "NOT_YOURS")
	v, err := a.AskPay(ctx, k.token, zhou, app.PayAskIn{})
	noErr(t, err)
	if v.Code != k.code {
		t.Fatalf("asked again: another link, %s and %s", v.Code, k.code)
	}
	_, err = a.AskPay(ctx, k.token, zhou, app.PayAskIn{Note: strings.Repeat("付", 51)})
	wantCode(t, err, "VALIDATION")

	// a new customer asks twice a day
	s.mustFirst(t, zhouPhone)
	_, err = s.first(t, zhouPhone, "delivery", nil)
	wantCode(t, err, "PAY_ASK_LIMIT")
	// one who has been here longer 5 times, 3 of them open at once
	_, err = a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, zhou)
	noErr(t, err)
	k3 := s.mustFirst(t, zhouPhone)
	_, err = s.first(t, zhouPhone, "delivery", nil)
	wantCode(t, err, "PAY_ASK_LIMIT")
	// three in a row nobody paid: no more waiting today, asking after it is placed still goes
	_, err = a.DB.Exec(ctx, `UPDATE pay_asks SET expires_at = now() - interval '1 minute' WHERE customer_id=$1`, zhou)
	noErr(t, err)
	s.clock(t)
	if st, why := orderState(t, k3.id); st != "cancelled" || why != "pay_ask_expired" {
		t.Fatalf("not paid in time: %s %q", st, why)
	}
	_, err = s.first(t, zhouPhone, "delivery", nil)
	wantCode(t, err, "PAY_ASK_LIMIT")
	s.later(t, zhou, zhouPhone, false)

	// a pickup, one for later: a day at most, until an hour before the store starts on it
	_, meiPhone := customer(t)
	setFeature(t, s.branchID, "scheduled", true)
	soon := time.Now().Add(6 * time.Hour).Truncate(30 * time.Minute)
	kp, err := s.first(t, meiPhone, "pickup", &soon)
	noErr(t, err)
	var prep int
	noErr(t, a.DB.QueryRow(ctx, `SELECT prep_minutes FROM branches WHERE id=$1`, s.branchID).Scan(&prep))
	if v := s.view(t, kp, 0); v.Amount != 42000 || v.ExpiresAt.Sub(soon.Add(-time.Hour-time.Duration(prep)*time.Minute)).Abs() > time.Second {
		t.Fatalf("for %v: 420.00 until %v, by hand an hour and %d minutes before", soon, v.ExpiresAt, prep)
	}
	checked(t, "a pickup for later", kp.id)

	// an order of a 商家拼单 is not a friend's to pay (Q10)
	run := s.drop(t, nil)
	q, err := s.runQuote(t, run, meiPhone, nil, runLine(s.rice, 1))
	noErr(t, err)
	_, err = a.PlaceOrder(ctx, s.slug, meiPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Mei", PayAsk: &app.PayAskIn{}})
	wantCode(t, err, "PAY_ASK_NOT")
	// nor at a store with no code to transfer to
	bare := newRunShop(t)
	q, err = a.CreateQuote(ctx, bare.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{runLine(bare.rice, 1)}}, meiPhone)
	noErr(t, err)
	_, err = a.PlaceOrder(ctx, bare.slug, meiPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Mei", PayAsk: &app.PayAskIn{}})
	wantCode(t, err, "PAY_ASK_OFF")
	_, err = a.PayAskOf(ctx, "nosuchcode", 0)
	wantCode(t, err, "NOT_FOUND")
}

func (s *payShop) zoneOf(t *testing.T) *time.Location {
	t.Helper()
	var name string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&name))
	l, err := time.LoadLocation(name)
	noErr(t, err)
	return l
}

// DF10: once a friend paid it, the order only comes to less; while one is
// paying, it does not change under them.
func TestPayAskOnlyComesToLess(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	jie, _ := s.holds(t, 75000)
	tea := []app.QuoteLineInput{runLine(s.tea, 1)}
	staffTea := app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}

	// one that waits for a friend takes no more goods
	w := s.mustFirst(t, zhouPhone)
	_, err := a.CustomerAddon(ctx, w.token, uniq("k"), app.AddonInput{Items: tea, Customer: zhou})
	wantCode(t, err, "PAY_ASK_WAITS")
	_, err = a.CustomerCancel(ctx, w.token)
	noErr(t, err)
	checked(t, "taken back by who asked", w.id)
	if v := s.view(t, w, 0); v.Status != "ended" || v.EndReason != "closed" {
		t.Fatalf("its page: %s", toJSON(t, v))
	}

	// asked later and nobody paying yet: it takes more, and that is what is to pay (559.00)
	k := s.later(t, zhou, zhouPhone, false)
	_, err = a.CustomerAddon(ctx, k.token, uniq("k"), app.AddonInput{Items: tea, Customer: zhou})
	noErr(t, err)
	checked(t, "more before anybody pays", k.id)
	if v := s.view(t, k, 0); v.Amount != 55900 {
		t.Fatalf("with a tea more: %d; by hand 559.00", v.Amount)
	}
	// while he is paying nothing is added, and it is not called off
	s.takes(t, k, jie)
	_, err = a.CustomerAddon(ctx, k.token, uniq("k"), app.AddonInput{Items: tea, Customer: zhou})
	wantCode(t, err, "PAY_ASK_BUSY")
	_, err = a.CustomerCancel(ctx, k.token)
	wantCode(t, err, "PAY_ASK_BUSY")
	_, err = a.EndPayAsk(ctx, k.token, zhou, "withdrawn")
	wantCode(t, err, "PAY_ASK_BUSY")

	// accepted, and asked for one more that the store did not answer: paid, that one is off
	_, err = a.LeavePayAsk(ctx, k.code, jie)
	noErr(t, err)
	o, err := a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	_, err = a.CustomerAddon(ctx, k.token, uniq("k"), app.AddonInput{Items: tea, Customer: zhou})
	noErr(t, err)
	noErr(t, s.pays(t, k, jie, 55900))
	s.has(t, "paid 559.00 of 750.00", jie, 19100)
	checked(t, "paid, with an add-on waiting", k.id)
	_, err = a.AcceptAddon(ctx, k.id, 3, s.staff)
	wantCode(t, err, "ADDON_DECIDED")
	_, err = a.CustomerAddon(ctx, k.token, uniq("k"), app.AddonInput{Items: tea, Customer: zhou})
	wantCode(t, err, "PAID_BY_FRIEND")
	_, err = a.StaffAddon(ctx, k.id, uniq("k"), staffTea, s.staff)
	wantCode(t, err, "PAID_BY_FRIEND")
	s.has(t, "nothing more taken", jie, 19100)

	// less is given back to him at once: one of two teas, 90.00
	o = s.order(t, k.id)
	_, err = a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{Qty: 1, ReasonKind: "customer", Reason: "不要了"}, s.staff, true)
	noErr(t, err)
	s.has(t, "one tea less", jie, 28100)
	checked(t, "one tea less", k.id)
	// called off by the store: all of it back to him
	_, err = a.StaffCancel(ctx, k.id, 0, "没货了", s.staff)
	noErr(t, err)
	s.has(t, "called off", jie, 75000)
	s.has(t, "called off", zhou, 0)
	checked(t, "called off", k.id)
	walletClean(t)
}

// §4.3, §7, §8: who asked pays it after all, a transfer the store has to look
// at before it leaves, one sent after it was withdrawn, and one that came to
// less after it was sent.
func TestPayAskEndsAndTransfers(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	_, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, zhou)
	noErr(t, err)
	jie, _ := customer(t)

	// placed for a friend, then paid at the door after all: the store's from now on
	k := s.mustFirst(t, zhouPhone)
	_, err = a.EndPayAsk(ctx, k.token, zhou, "withdrawn")
	wantCode(t, err, "INVALID_STATE")
	_, err = a.EndPayAsk(ctx, k.token, jie, "self")
	wantCode(t, err, "NOT_YOURS")
	s.takes(t, k, jie)
	_, err = a.EndPayAsk(ctx, k.token, zhou, "self")
	wantCode(t, err, "PAY_ASK_BUSY")
	s.late(t, k, 11*time.Minute)
	o, err := a.EndPayAsk(ctx, k.token, zhou, "self")
	noErr(t, err)
	if o.AwaitingPayer || o.Due != 46900 || !s.listed(t, k.id) || hookSaid(t, k.id) != "order.created" {
		t.Fatalf("paid at the door after all: waiting %v due %d listed %v told %q", o.AwaitingPayer, o.Due, s.listed(t, k.id), hookSaid(t, k.id))
	}
	checked(t, "paid at the door after all", k.id)

	// A-Jie's transfer was on its way: he says so, and it is his to pay again
	noErr(t, s.sends(t, k, jie, nil))
	checked(t, "sent after it was theirs to pay", k.id)
	// paid at the door unless the store sees it: accepted as any, and it does not leave before
	s.ready(t, k.id)
	o, err = a.AssignRider(ctx, k.id, s.rider1, s.staff)
	noErr(t, err)
	_, err = a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, ticketTail(a, ctx, k.id))
	wantCode(t, err, "PAY_ASK_UNSEEN")
	checked(t, "held at the counter", k.id)
	o, err = s.says(t, k, true)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.AmountReceived == nil || *o.AmountReceived != 46900 || o.PayerCustomerID != jie {
		t.Fatalf("seen: %s received %v payer %d", o.PaymentStatus, o.AmountReceived, o.PayerCustomerID)
	}
	checked(t, "seen", k.id)
	// his account stays while the order he paid goes on
	wantCode(t, a.CloseAccount(ctx, jie, "注销"), "ACCOUNT_HAS_ORDERS")
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	checked(t, "delivered", k.id)

	// nobody paid: it leaves, and is nobody else's to pay any more; 469.00 at the door
	k = s.later(t, zhou, zhouPhone, false)
	o = s.out(t, k.id)
	if v := s.view(t, k, jie); v.Status != "ended" || v.EndReason != "handed" {
		t.Fatalf("it left: %s", toJSON(t, v))
	}
	_, err = a.TakePayAsk(ctx, k.code, jie)
	wantCode(t, err, "PAY_ASK_OVER")
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 46900)
	noErr(t, err)
	checked(t, "paid at the door", k.id)

	// the tea ran out after he sent 469.00: 379.00 is to pay, 90.00 is his to have back (P6)
	k = s.later(t, zhou, zhouPhone, false)
	o, err = a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	s.takes(t, k, jie)
	_, err = a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "卖完了"}, s.staff, true)
	noErr(t, err)
	wantCode(t, s.sends(t, k, jie, i64(50000)), "PAY_CHANGED")
	noErr(t, s.sends(t, k, jie, i64(46900)))
	checked(t, "sent what it came to before", k.id)
	_, err = a.StaffAddon(ctx, k.id, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.rice, Qty: 1}}}, s.staff)
	wantCode(t, err, "PAY_ASK_BUSY")
	_, err = s.says(t, k, true)
	noErr(t, err)
	o = s.out(t, k.id)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	o = s.order(t, k.id)
	if o.Totals.Total != 37900 || o.Overpaid != 9000 || o.OverpaidOwed != 9000 {
		t.Fatalf("sent 469.00 of 379.00: %d, over %d owed %d; by hand 90.00", o.Totals.Total, o.Overpaid, o.OverpaidOwed)
	}
	checked(t, "sent 469.00 of 379.00", k.id)
	walletClean(t)

	// the store never answers a transfer it was sent: the order times out as
	// any, and the transfer it sees afterwards is his to have back
	k = s.mustFirst(t, zhouPhone)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	_, err = a.DB.Exec(ctx, `UPDATE orders SET accept_deadline = now() - interval '1 minute' WHERE id=$1`, k.id)
	noErr(t, err)
	_, err = a.ExpirePendingOrders(ctx)
	noErr(t, err)
	if st, _ := orderState(t, k.id); st == "pending" || st == "accepted" {
		t.Fatalf("not answered in time: %s", st)
	}
	checked(t, "not answered in time", k.id)
	_, err = s.says(t, k, true)
	noErr(t, err)
	if o = s.order(t, k.id); o.OverpaidOwed != 46900 {
		t.Fatalf("seen after it was closed: owed %d; by hand 469.00", o.OverpaidOwed)
	}
	checked(t, "seen after it was closed", k.id)
}

// §7, DF4, DF12: wherever an order leaves, a transfer nobody looked at is
// looked at first: at the counter and to an outside courier too. What a
// friend paid comes back to the friend when the area gets cheaper and when a
// failed delivery is closed; the order never costs them more.
func TestPayAskWhereverItLeaves(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	_, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, zhou)
	noErr(t, err)
	jie, _ := s.holds(t, 75000)

	// at the counter: 420.00
	q := s.quoteFor(t, zhouPhone, "pickup", nil)
	p, err := a.PlaceOrder(ctx, s.slug, zhouPhone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周"})
	noErr(t, err)
	v, err := a.AskPay(ctx, p.AccessToken, zhou, app.PayAskIn{})
	noErr(t, err)
	k := asking{id: p.OrderID, token: p.AccessToken, code: v.Code}
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, i64(42000)))
	s.ready(t, k.id)
	_, err = checkedHandoff(a, ctx, k.id, s.staff)
	wantCode(t, err, "PAY_ASK_UNSEEN")
	_, err = s.says(t, k, false)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, k.id, s.staff)
	noErr(t, err)
	checked(t, "paid at the counter", k.id)
	if o := s.order(t, k.id); o.PaymentStatus != "paid" || o.PayType != "cash" || o.PayerCustomerID != 0 {
		t.Fatalf("paid at the counter: %s %s payer %d", o.PaymentStatus, o.PayType, o.PayerCustomerID)
	}

	// to a courier: refused while the transfer waits, nothing of the courier's once it came
	k = s.later(t, zhou, zhouPhone, false)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	s.ready(t, k.id)
	_, err = a.HandToCourier(ctx, k.id, lalamove("Rico", 7000), s.staff)
	wantCode(t, err, "PAY_ASK_UNSEEN")
	_, err = s.says(t, k, true)
	noErr(t, err)
	_, err = a.HandToCourier(ctx, k.id, lalamove("Rico", 7000), s.staff)
	noErr(t, err)
	checked(t, "with the courier", k.id)
	if c := cashOf(t, s.branchID, k.id); c != nil {
		t.Fatalf("the courier handed over %+v; by hand nothing", c)
	}
	_, err = a.CourierDone(ctx, k.id, s.staff)
	noErr(t, err)
	checked(t, "the courier delivered", k.id)

	// 469.00 of 750.00: 281.00 left. To an area of 20.00: 29.00 back to him,
	// 310.00. To one of 60.00: refused, a friend paid it
	near, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Near", Fee: 2000, Active: true})
	noErr(t, err)
	far, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Far", Fee: 6000, Active: true})
	noErr(t, err)
	k = s.later(t, zhou, zhouPhone, false)
	noErr(t, s.pays(t, k, jie, 46900))
	s.has(t, "paid", jie, 28100)
	_, err = a.Accept(ctx, k.id, 0, s.staff)
	noErr(t, err)
	move := func(zone int64, line string) error {
		_, err := a.EditOrderDetails(ctx, k.id, "", app.OrderDetailsInput{AddressLine: &line, ZoneID: &zone, Reason: "typo"}, s.staff)
		return err
	}
	wantCode(t, move(far, "9 Far Rd"), "PAID_BY_FRIEND")
	s.has(t, "a dearer area", jie, 28100)
	noErr(t, move(near, "2 Near St"))
	s.has(t, "a cheaper area", jie, 31000)
	checked(t, "a cheaper area", k.id)
	// it cannot be delivered, for the customer's fault; the store keeps 20.00
	// of 440.00: 420.00 back to him, 310.00 + 420.00 = 730.00
	s.out(t, k.id)
	_, err = a.StaffFail(ctx, k.id, app.FailInput{Code: "address"}, s.staff)
	noErr(t, err)
	_, err = a.CloseFailed(ctx, k.id, closeIn("address", 2000, i64(44000)), s.staff)
	noErr(t, err)
	s.has(t, "closed after it failed", jie, 73000)
	s.has(t, "closed after it failed", zhou, 0)
	checked(t, "closed after it failed", k.id)
	walletClean(t)
}

// The checks see it when the books or the order stop agreeing on who paid
// (checkPayAsk, W85, W86).
func TestPayAskChecksCatchTampering(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	jie, _ := s.holds(t, 60000)
	k := s.mustFirst(t, zhouPhone)
	finds := func(want, sql, undo string, args ...any) {
		t.Helper()
		tamper(t, sql, args...)
		bad, err := a.CheckOrderMoney(ctx, k.id)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), want) {
			t.Fatalf("%s: nothing said of %s: %v", sql, want, bad)
		}
		tamper(t, undo, args...)
		checked(t, "put right", k.id)
	}
	finds("DF3:", `UPDATE orders SET awaiting_payer=false WHERE id=$1`, `UPDATE orders SET awaiting_payer=true WHERE id=$1`, k.id)
	noErr(t, s.pays(t, k, jie, 46900))
	checked(t, "paid", k.id)
	finds("DF12:", `UPDATE orders SET payer_customer_id=NULL WHERE id=$1`, `UPDATE orders SET payer_customer_id=(SELECT paid_by FROM pay_asks
		WHERE order_id=$1) WHERE id=$1`, k.id)
	finds("DF13:", `UPDATE orders SET cash_tender=50000 WHERE id=$1`, `UPDATE orders SET cash_tender=NULL WHERE id=$1`, k.id)
	finds("DF10:", `UPDATE pay_asks SET paid_amount=46800 WHERE order_id=$1`, `UPDATE pay_asks SET paid_amount=46900 WHERE order_id=$1`, k.id)
	finds("W85 ", `UPDATE pay_asks SET paid_amount=47000 WHERE order_id=$1`, `UPDATE pay_asks SET paid_amount=46900 WHERE order_id=$1`, k.id)
	// what he paid moved to the one who placed it
	finds("W86 ", `UPDATE wallet_accounts SET customer_id=$2 WHERE customer_id=$3 AND branch_id=$1`,
		`UPDATE wallet_accounts SET customer_id=$3 WHERE customer_id=$2 AND branch_id=$1`, s.branchID, zhou, jie)

	// a transfer the order does not show
	k = s.mustFirst(t, zhouPhone)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	_, err := s.says(t, k, true)
	noErr(t, err)
	checked(t, "seen", k.id)
	finds("DF8:", `UPDATE orders SET amount_received=46800 WHERE id=$1`, `UPDATE orders SET amount_received=46900 WHERE id=$1`, k.id)
	walletClean(t)
}

// What the store reads of it on 全部订单 and the order's page, in each state
// (docs/PAY_FOR_ME_DESIGN.md §7): who pays, how, until when, the transfer to
// look at. The customer's own page has none of it.
func TestPayAskOnTheDesk(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, zhouPhone := customer(t)
	_, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, zhou)
	noErr(t, err)
	jie, jiePhone := s.holds(t, 62000)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET nickname='阿杰' WHERE id=$1`, jie)
	noErr(t, err)
	// the order as the list has it, and as its page does: the same
	desk := func(step string, k asking, status, how string, amount int64) *app.DeskPayAsk {
		t.Helper()
		all, err := a.ListAllOrders(ctx, s.branchID, "active", app.AllKinds{})
		noErr(t, err)
		o, err := a.DeskOrder(ctx, k.id)
		noErr(t, err)
		for _, x := range all {
			if x.ID != k.id {
				continue
			}
			p := x.PayAsk
			if p == nil || p.Status != status || p.How != how || p.Amount != amount || o.PayAsk == nil || o.PayAsk.Status != status ||
				(x.AwaitingPayer != (status == "waiting" || status == "paying" && p.Timing == "first")) {
				t.Fatalf("%s: the list has %+v (awaiting %v), the page %+v", step, p, x.AwaitingPayer, o.PayAsk)
			}
			mine, err := a.OrderByToken(ctx, k.token)
			noErr(t, err)
			if mine.PayAsk != nil {
				t.Fatalf("%s: the customer's page has %+v", step, mine.PayAsk)
			}
			return p
		}
		t.Fatalf("%s: order %d is not on the list", step, k.id)
		return nil
	}

	k := s.mustFirst(t, zhouPhone)
	if p := desk("waits", k, "waiting", "", 46900); p.Payer != "" || p.ExpiresAt == nil || p.Claim != nil {
		t.Fatalf("waits: %+v", p)
	}
	if s.listed(t, k.id) {
		t.Fatal("an order that waits for a friend is among those to accept")
	}
	s.takes(t, k, jie)
	if p := desk("begun", k, "paying", "", 46900); p.Payer != "阿杰" || p.HoldUntil == nil || p.ExpiresAt == nil {
		t.Fatalf("begun: %+v", p)
	}
	noErr(t, s.sends(t, k, jie, nil))
	p := desk("sent", k, "checking", "transfer", 46900)
	if p.Payer != "阿杰" || strings.Contains(p.PayerPhone, jiePhone[3:]) || p.PayerPhone == "" || p.Claim == nil || p.Claim.Status != "submitted" ||
		p.Claim.Method != "GCash" || p.Claim.FileID == 0 || p.Claim.Ref == "" || p.ExpiresAt != nil {
		t.Fatalf("sent: %+v %+v", p, p.Claim)
	}
	_, err = s.says(t, k, true)
	noErr(t, err)
	if p := desk("came", k, "paid", "transfer", 46900); p.PaidAt == nil || p.Claim == nil || p.Claim.Status != "accepted" && p.Claim.Status != "confirmed" {
		t.Fatalf("came: %+v %+v", p, p.Claim)
	}
	checked(t, "came", k.id)

	// one paid at the door unless somebody does
	k = s.later(t, zhou, zhouPhone, false)
	desk("asked later", k, "asking", "", 46900)
	noErr(t, s.pays(t, k, jie, 46900)) // 620.00 - 469.00
	s.has(t, "paid", jie, 15100)
	if p := desk("from a balance", k, "paid", "credit", 46900); p.Payer != "阿杰" || p.Claim != nil {
		t.Fatalf("from a balance: %+v", p)
	}
	checked(t, "from a balance", k.id)

	// nothing on an order nobody was asked to pay
	own, err := s.placeAs(t, zhouPhone, "pickup", []app.QuoteLineInput{runLine(s.rice, 1)}, false, nil)
	noErr(t, err)
	if o, err := a.DeskOrder(ctx, own.ID); err != nil || o.PayAsk != nil {
		t.Fatalf("an order nobody was asked to pay: %+v %v", o.PayAsk, err)
	}

	// paid by transfer and called off: the cash page says whose the money is
	k = s.mustFirst(t, zhouPhone)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	_, err = s.says(t, k, true)
	noErr(t, err)
	_, err = a.StaffCancel(ctx, k.id, 0, "卖完了", s.staff)
	noErr(t, err)
	checked(t, "called off", k.id)
	over, err := a.OverpaidOrders(ctx, s.branchID)
	noErr(t, err)
	if len(over) != 1 || over[0].OrderID != k.id || over[0].Owed != 46900 || over[0].Payer != "阿杰" {
		t.Fatalf("to give back: %+v", over)
	}
	walletClean(t)
}

// Where it is not to be had (Q9, Q11): the store turned it off (F50), the
// platform in the store's country; and the platform's numbers count.
func TestPayAskSwitches(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	adm := app.AdminActor{ID: s.owner.ID}
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM pay_ask_settings`) })
	_, phone := customer(t)
	asks := func(phone string) error { _, err := s.first(t, phone, "delivery", nil); return err }

	_, err := a.SetFeature(ctx, s.owner, s.branchID, "pay_ask", false)
	noErr(t, err)
	wantCode(t, asks(phone), "PAY_ASK_OFF")
	_, err = a.SetFeature(ctx, s.owner, s.branchID, "pay_ask", true)
	noErr(t, err)

	set, err := a.PayAskSettingsOf(ctx)
	noErr(t, err)
	if r := set.Rules; r != (app.PayAskRules{Open: 3, Day: 5, NewDay: 2, NewDays: 7, Expired: 3, ToOne: 3}) || len(set.CountriesOff) != 0 {
		t.Fatalf("out of the box: %+v", set)
	}
	var country string
	noErr(t, a.DB.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1`, s.branchID).Scan(&country))
	set.CountriesOff = []string{country, country}
	set, err = a.SavePayAskSettings(ctx, adm, *set)
	noErr(t, err)
	if len(set.CountriesOff) != 1 {
		t.Fatalf("countries off: %v", set.CountriesOff)
	}
	wantCode(t, asks(phone), "PAY_ASK_OFF")
	// two a day for somebody new, one at a time now
	set.CountriesOff, set.Rules.Open = nil, 1
	_, err = a.SavePayAskSettings(ctx, adm, *set)
	noErr(t, err)
	noErr(t, asks(phone))
	wantCode(t, asks(phone), "PAY_ASK_LIMIT")
	for _, bad := range []app.PayAskRules{{}, {Open: 3, Day: 5, NewDay: 6, NewDays: 7, Expired: 3, ToOne: 3}, {Open: 3, Day: 51, NewDay: 2, NewDays: 7, Expired: 3, ToOne: 3}} {
		_, err = a.SavePayAskSettings(ctx, adm, app.PayAskSettings{Rules: bad})
		wantCode(t, err, "VALIDATION")
	}
	_, err = a.SavePayAskSettings(ctx, adm, app.PayAskSettings{Rules: set.Rules, CountriesOff: []string{"Philippines"}})
	wantCode(t, err, "VALIDATION")
	// what was asked in the country these 30 days
	set, err = a.PayAskSettingsOf(ctx)
	noErr(t, err)
	if !slices.ContainsFunc(set.Countries, func(c app.PayAskCountry) bool { return c.Country == country && c.Asked > 0 }) {
		t.Fatalf("asked: %+v", set.Countries)
	}
}

// One who was asked says the asking is a cheat: a report on the person who
// asks, with what they asked for; silenced, they ask nobody.
func TestPayAskReported(t *testing.T) {
	s := newPayShop(t)
	ctx, a := context.Background(), testApp
	zhou, phone := customer(t)
	jie, _ := customer(t)
	k := s.mustFirst(t, phone)
	wantCode(t, a.ReportPayAsk(ctx, "nosuchcode", jie, app.ReportIn{Reason: "scam"}), "NOT_FOUND")
	wantCode(t, a.ReportPayAsk(ctx, k.code, zhou, app.ReportIn{Reason: "scam"}), "VALIDATION")
	wantCode(t, a.ReportPayAsk(ctx, k.code, jie, app.ReportIn{Reason: "nope"}), "VALIDATION")
	noErr(t, a.ReportPayAsk(ctx, k.code, jie, app.ReportIn{Reason: "scam", Note: "我不认识这个人"}))
	noErr(t, a.ReportPayAsk(ctx, k.code, jie, app.ReportIn{Reason: "scam", Note: "又来"}))
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='person' AND target_id=$1 AND status='open'`, zhou).Scan(&id))
	c, err := a.ModCaseDetail(ctx, id)
	noErr(t, err)
	if len(c.ReportList) != 1 || !strings.Contains(c.ReportList[0].Note, "469") || !strings.HasSuffix(c.ReportList[0].Note, "\n我不认识这个人") ||
		!strings.HasPrefix(c.ReportList[0].Note, "付款申请 · ") || c.CustomerID != zhou {
		t.Fatalf("the case: %+v", c.ReportList)
	}
	noErr(t, a.MuteCustomer(ctx, app.AdminActor{ID: s.owner.ID}, zhou, app.MuteIn{Days: 7, Rule: 1, Note: "骗钱"}))
	_, err = s.first(t, phone, "delivery", nil)
	wantCode(t, err, "MUTED")
}
