package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The third batch of services (docs/BOOKING_DESIGN.md §11–§12,
// docs/SERVICE_DESIGN.md §5.12; PRICING_CHECK.md BK5–BK7, G8; BALANCE_CHECK.md
// W21–W24): session cards sold, used at checkout, given back with their line
// and given back themselves; tips; the commission report; "time for your
// next visit". Every number here was worked out by hand in those documents;
// never copy a number from the program's output into this file.

// newPackShop is the sample hair salon in the Philippines with cards on.
func newPackShop(t *testing.T) *hairShop {
	t.Helper()
	s := newHairShop(t)
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true,
		Cap: 5000000, PacksEnabled: true}))
	return s
}

// plan sets up a card the store sells; its value per use is left to the
// service's base price.
func (s *hairShop) plan(t *testing.T, name string, item int64, uses int, price int64) int64 {
	t.Helper()
	id, err := testApp.SavePackPlan(context.Background(), s.branchID, 0, app.PackPlanInput{Name: name, ItemIDs: []int64{item},
		Uses: uses, Price: price, Status: "on"}, s.staff0())
	noErr(t, err)
	return id
}

// sellPack sells the guest a card at the counter: their code, then cash.
func (s *hairShop) sellPack(t *testing.T, phone string, plan int64) *app.CustomerPack {
	t.Helper()
	ctx := context.Background()
	st, err := testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone, PlanID: plan}, s.staff0())
	noErr(t, err)
	if st.Pack.Status != "pending" || st.Verify.DevCode == "" {
		t.Fatalf("card waiting for the code: %+v %+v", st.Pack, st.Verify)
	}
	// a wrong code sells nothing
	bad := "000000"
	if st.Verify.DevCode == bad {
		bad = "111111"
	}
	_, err = testApp.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, app.PackConfirm{PayType: "cash",
		Verify: &app.CreditVerify{ID: st.Verify.ID, Code: bad}, IdemKey: uniq("pk")}, s.staff0())
	if err == nil {
		t.Fatal("a wrong code sold the card")
	}
	p, err := testApp.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, app.PackConfirm{PayType: "cash",
		Verify: &app.CreditVerify{ID: st.Verify.ID, Code: st.Verify.DevCode}, IdemKey: uniq("pk")}, s.staff0())
	noErr(t, err)
	return p
}

func (s *hairShop) pack(t *testing.T, id int64) app.CustomerPack {
	t.Helper()
	l, err := testApp.BranchPacks(context.Background(), s.branchID, "")
	noErr(t, err)
	for _, p := range l {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("card %d not in the store's list", id)
	return app.CustomerPack{}
}

// visit books the lines for the guest at start, checks them in and pays:
// the cards on the lines (line index → card), the rest in cash.
func (s *hairShop) visit(t *testing.T, phone string, start time.Time, cards map[int]int64, lines ...app.ServiceLineInput) *app.Order {
	t.Helper()
	ctx := context.Background()
	o := s.book(t, phone, start, lines...)
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "arrived", o.ID)
	var uses []app.PackUseInput
	for i, card := range cards {
		line := lineFor(t, o, lines[i].ItemID, 1)
		if lines[i].StaffID == 0 {
			// two lines of one item: the i-th
			n := 0
			for j := range o.Items {
				if o.Items[j].ItemID == lines[i].ItemID {
					if n == i {
						line = &o.Items[j]
					}
					n++
				}
			}
		}
		uses = append(uses, app.PackUseInput{PackID: card, LineID: line.ID})
	}
	pre, err := testApp.PreviewServiceCheckout(ctx, o.ID, nil, nil)
	noErr(t, err)
	var byCards int64
	for _, u := range uses {
		found := false
		for _, c := range pre.Packs {
			if c.PackID == u.PackID && c.LineID == u.LineID {
				byCards += c.Value
				found = true
			}
		}
		if !found {
			t.Fatalf("checkout offers no card %d for line %d: %+v", u.PackID, u.LineID, pre.Packs)
		}
	}
	total := o.Totals.Total
	noErr(t, testApp.PayService(ctx, o.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
		AmountReceived: total - byCards, PayType: "cash", ExpectedTotal: &total}, Packs: uses}, s.staff0()))
	o = s.order(t, o.ID)
	if o.Service.Status != app.SvcDone || o.PaymentStatus != "paid" {
		t.Fatalf("paid order %s: %s / %s", o.PublicNo, o.Service.Status, o.PaymentStatus)
	}
	checked(t, "paid with cards", o.ID)
	return o
}

func storeDay(s *svcShop) string { return time.Now().In(s.loc).Format("2006-01-02") }

// S46 BK-S3 (BALANCE_CHECK.md B-S16): the card "剪发 10 次" 2,500.00, worth
// 300.00 a use (the cut's base price).
//
//	1st use, a cut asked of Ken (director) 450.00 (tax 48.21): the card pays
//	the base 300.00 = principal 2,500.00 ÷ 10 = 250.00 + card discount 50.00,
//	cash 150.00; the order stays 450.00. Left: 2,250.00, 9 uses.
//	Uses 2–4, cuts by anyone 300.00 each, paid by the card alone: 250.00 + 50.00.
//	Left after 4 uses: 2,500.00 − 4 × 250.00 = 1,500.00, 6 uses.
//	Given back, the customer's reasons: 2,500.00 − 4 × 300.00 = 1,300.00
//	paid, 200.00 kept back; the store's: 1,500.00 paid, nothing kept.
func TestPricingSampleS46_SessionCard(t *testing.T) {
	for _, c := range []struct {
		reason     string
		paid, kept int64
	}{{"customer", 130000, 20000}, {"store", 150000, 0}} {
		t.Run(c.reason, func(t *testing.T) {
			s := newPackShop(t)
			ctx := context.Background()
			plan := s.plan(t, "剪发 10 次", s.cut, 10, 250000)
			plans, err := testApp.PackPlans(ctx, s.branchID)
			noErr(t, err)
			if len(plans) != 1 || plans[0].UnitValue != 30000 || plans[0].Price != 250000 {
				t.Fatalf("plans %+v", plans)
			}
			cust, phone := customer(t)
			p := s.sellPack(t, phone, plan)
			if p.Status != "active" || p.PrincipalLeft != 250000 || p.UsesLeft != 10 || p.CustomerID != cust {
				t.Fatalf("card sold %+v", p)
			}
			wantBooks(t, "B-S16 sold", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000})
			walletClean(t)

			o := s.visit(t, phone, s.at(1, 9, 0), map[int]int64{0: p.ID},
				app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
			if o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 || o.PackPaid != 30000 || o.PackPrincipalPaid != 25000 ||
				o.PackDiscountPaid != 5000 || o.Due != 15000 || o.PayType != "cash" {
				t.Fatalf("BK-S3 1st use: total %d tax %d, card %d (%d + %d), due %d, %s", o.Totals.Total, o.Totals.TaxAmount,
					o.PackPaid, o.PackPrincipalPaid, o.PackDiscountPaid, o.Due, o.PayType)
			}
			if x := s.pack(t, p.ID); x.PrincipalLeft != 225000 || x.UsesLeft != 9 {
				t.Fatalf("after the 1st use %+v", x)
			}
			wantBooks(t, "B-S16 1st use", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000,
				"store_pack_sales": 30000, "store_pack_discount": -5000})
			for i := 2; i <= 4; i++ {
				o := s.visit(t, phone, s.at(1, 9+i, 0), map[int]int64{0: p.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut})
				if o.Totals.Total != 30000 || o.PackPaid != 30000 || o.PackPrincipalPaid != 25000 || o.PackDiscountPaid != 5000 ||
					o.Due != 0 || o.PayType != "credit" {
					t.Fatalf("BK-S3 use %d: total %d, card %d (%d + %d), due %d, %s", i, o.Totals.Total, o.PackPaid,
						o.PackPrincipalPaid, o.PackDiscountPaid, o.Due, o.PayType)
				}
			}
			if x := s.pack(t, p.ID); x.PrincipalLeft != 150000 || x.UsesLeft != 6 || len(x.Log) != 4 {
				t.Fatalf("after 4 uses %+v", x)
			}
			// the guest is told of each use (review R10)
			var told int
			var last string
			noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*), COALESCE(max(title) FILTER (WHERE title LIKE '%还剩 6 次'), '') FROM customer_messages
				WHERE customer_id=$1 AND title LIKE '你的次卡“剪发 10 次”用了一次%'`, cust).Scan(&told, &last))
			if told != 4 || last == "" {
				t.Fatalf("the guest was told of %d uses (%q)", told, last)
			}
			wantBooks(t, "B-S16 4 uses", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000,
				"store_pack_sales": 120000, "store_pack_discount": -20000})
			walletClean(t)

			// the day's reconciliation: the cards are paid in advance, what they
			// paid for is takings (a row of its own)
			r, err := testApp.Reconciliation(ctx, s.branchID, nil, storeDay(s.svcShop), storeDay(s.svcShop))
			noErr(t, err)
			if r.Packs.Sold != 1 || r.Packs.SoldPaid != 250000 || r.Packs.Orders != 4 || r.Packs.Paid != 120000 ||
				r.Packs.Principal != 100000 || r.Packs.Discount != 20000 || r.Cash.PacksIn != 250000 || r.Total != 135000 {
				t.Fatalf("reconciliation: packs %+v, cash %+v, takings %d", r.Packs, r.Cash, r.Total)
			}

			q, err := testApp.QuotePackRefund(ctx, s.branchID, p.ID, c.reason)
			noErr(t, err)
			if q.Principal != 150000 || q.Used != 120000 || q.Paid != c.paid || q.Kept != c.kept {
				t.Fatalf("quote %+v, hand-worked paid %d kept %d", q, c.paid, c.kept)
			}
			// a manager gives a card back
			_, err = testApp.RefundPack(ctx, s.branchID, p.ID, app.PackRefundInput{Reason: c.reason, PayType: "cash", Note: "搬家",
				IdemKey: uniq("pr")}, s.mia(t))
			wantCode(t, err, "STORED_NEEDS_APPROVAL")
			key := uniq("pr")
			in := app.PackRefundInput{Reason: c.reason, PayType: "cash", Note: "搬家", IdemKey: key}
			got, err := testApp.RefundPack(ctx, s.branchID, p.ID, in, ownerOf(t, s.branchID))
			noErr(t, err)
			if got.Paid != c.paid || got.Kept != c.kept {
				t.Fatalf("given back %+v", got)
			}
			// the same button again books nothing twice
			again, err := testApp.RefundPack(ctx, s.branchID, p.ID, in, ownerOf(t, s.branchID))
			noErr(t, err)
			if again.Paid != c.paid {
				t.Fatalf("replayed %+v", again)
			}
			want := map[string]int64{"store_pack_in": -250000, "store_pack_sales": 120000, "store_pack_discount": -20000,
				"store_pack_cashout": c.paid}
			if c.kept != 0 {
				want["store_pack_clawback"] = c.kept
			}
			wantBooks(t, "B-S16 given back", storeBooks(t, s.branchID), want)
			if x := s.pack(t, p.ID); x.Status != "refunded" || x.PrincipalLeft != 0 {
				t.Fatalf("given back %+v", x)
			}
			r, err = testApp.Reconciliation(ctx, s.branchID, nil, storeDay(s.svcShop), storeDay(s.svcShop))
			noErr(t, err)
			if r.Packs.PaidOut != c.paid || r.Packs.Kept != c.kept || r.Cash.PacksOut != c.paid {
				t.Fatalf("reconciliation after: packs %+v cash %+v", r.Packs, r.Cash)
			}
			// a card given back pays for nothing more
			o2 := s.book(t, phone, s.at(2, 9, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
			noErr(t, testApp.ArriveService(ctx, o2.ID, s.staff0()))
			o2 = s.order(t, o2.ID)
			total := o2.Totals.Total
			err = testApp.PayService(ctx, o2.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o2.ManifestVersion,
				PayType: "cash", ExpectedTotal: &total}, Packs: []app.PackUseInput{{PackID: p.ID, LineID: o2.Items[0].ID}}}, s.staff0())
			wantCode(t, err, "PACK_USED_UP")
			// nor is a line it paid for refunded: giving the card back settled its uses
			_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Reason: "不满意", Method: "现金"},
				s.staff0())
			wantCode(t, err, "PACK_REFUNDED")
			walletClean(t)
		})
	}
}

// mia is a person of the store who is no manager.
func (s *hairShop) mia(t *testing.T) app.Actor {
	t.Helper()
	id, err := testApp.CreateStaff(context.Background(), s.branchID, app.NewUser{Username: uniq("mia"), Password: "password1",
		DisplayName: "Mia", Role: "cashier"})
	noErr(t, err)
	return app.Actor{Type: "staff", ID: id}
}

// S47 BK-S3, what does not divide (B-S17): 3 uses for 1,000.00, a perm
// 400.00.
//
//	1st: 1,000.00 ÷ 3 = 333.333… up → 333.34 (discount 66.66)
//	2nd: 666.66 ÷ 2 = 333.33 (66.67); 3rd: the rest 333.33 (66.67)
//	principal 1,000.00 and discount 200.00 in all; the card is used up.
func TestPricingSampleS47_CardShares(t *testing.T) {
	s := newPackShop(t)
	perm := s.service(t, 0, app.ItemInput{Name: "烫发", Price: 40000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true}})
	plan := s.plan(t, "烫发 3 次", perm, 3, 100000)
	_, phone := customer(t)
	p := s.sellPack(t, phone, plan)
	for i, want := range []struct{ principal, discount int64 }{{33334, 6666}, {33333, 6667}, {33333, 6667}} {
		o := s.visit(t, phone, s.at(1, 9+2*i, 0), map[int]int64{0: p.ID}, app.ServiceLineInput{Guest: 1, ItemID: perm})
		if o.PackPaid != 40000 || o.PackPrincipalPaid != want.principal || o.PackDiscountPaid != want.discount {
			t.Fatalf("use %d: %d = %d + %d, hand-worked %d + %d", i+1, o.PackPaid, o.PackPrincipalPaid, o.PackDiscountPaid,
				want.principal, want.discount)
		}
	}
	if x := s.pack(t, p.ID); x.Status != "used_up" || x.PrincipalLeft != 0 || x.UsesLeft != 0 {
		t.Fatalf("used up %+v", x)
	}
	wantBooks(t, "B-S17", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -100000, "store_pack_sales": 120000,
		"store_pack_discount": -20000})
	walletClean(t)
}

// S48 BK7 (B-S18): a line a card paid for is refunded. A cut asked of Ken
// 450.00 and scalp care 280.00: 730.00, tax 730 × 12/112 = 78.214… → 78.21
// (48.21 / 30.00). The card pays the cut's base 300.00 (250.00 + 50.00), cash
// 430.00; what the order took in is 430.00.
//
//	Refund the cut: the lines come to 450.00, the card's 300.00 goes back
//	to the card as a use (principal 250.00 back), money 150.00.
//	Refund the scalp care: money 280.00. Money back 430.00 = what came in;
//	the card is as it was sold.
func TestPricingSampleS48_RefundCardLine(t *testing.T) {
	s := newPackShop(t)
	ctx := context.Background()
	plan := s.plan(t, "剪发 10 次", s.cut, 10, 250000)
	_, phone := customer(t)
	p := s.sellPack(t, phone, plan)
	o := s.visit(t, phone, s.at(1, 10, 0), map[int]int64{0: p.ID},
		app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]}, app.ServiceLineInput{Guest: 1, ItemID: s.scalp})
	cut, scalp := lineFor(t, o, s.cut, 1), lineFor(t, o, s.scalp, 1)
	if o.Totals.Total != 73000 || o.Totals.TaxAmount != 7821 || cut.TaxShare != 4821 || scalp.TaxShare != 3000 ||
		o.PackPaid != 30000 || o.Due != 43000 || cut.Svc.PackValue != 30000 {
		t.Fatalf("S48 paid: total %d tax %d (%d / %d), card %d, due %d, line %+v", o.Totals.Total, o.Totals.TaxAmount,
			cut.TaxShare, scalp.TaxShare, o.PackPaid, o.Due, cut.Svc)
	}
	rq, _, err := testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(cut.ID, 1), Reason: "不满意", Method: "现金",
		Dry: true}, s.staff0())
	noErr(t, err)
	if rq.PackPart != 30000 || rq.Suggested != 15000 || rq.Received != 43000 {
		t.Fatalf("S48 cut quote %+v", rq)
	}
	_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(cut.ID, 1), Reason: "不满意", Method: "现金"}, s.staff0())
	noErr(t, err)
	checked(t, "S48 cut refunded", o.ID)
	if x := s.pack(t, p.ID); x.PrincipalLeft != 250000 || x.UsesLeft != 10 || x.Status != "active" {
		t.Fatalf("S48 card after the refund %+v", x)
	}
	wantBooks(t, "B-S18 cut refunded", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000})
	rq, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(scalp.ID, 1), Reason: "不满意", Method: "现金"}, s.staff0())
	noErr(t, err)
	if rq.PackPart != 0 || rq.Suggested != 28000 {
		t.Fatalf("S48 scalp refund %+v", rq)
	}
	checked(t, "S48 all refunded", o.ID)
	walletClean(t)
	// the card pays again as sold
	o = s.visit(t, phone, s.at(2, 10, 0), map[int]int64{0: p.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	if o.PackPrincipalPaid != 25000 || o.PackDiscountPaid != 5000 {
		t.Fatalf("S48 used again %d + %d", o.PackPrincipalPaid, o.PackDiscountPaid)
	}
	walletClean(t)
}

// S49 BK-S4: BK-S1's order (cut asked of Ken 450.00, colour by Mia 1,200.00,
// "1,000 off 150", tax 12% included) set to 1,400.00 at checkout. Cuts 30% /
// 20%, colours 20% / 15%.
//
//	the 100.00 shared over the nets 409.09 : 1,090.91 → 27.27 / 72.73
//	bases: 409.09 − 43.83 − 27.27 = 337.99; 1,090.91 − 116.88 − 72.73 = 901.30
//	Ken 337.99 × 30% = 101.397 → 101.40; Mia 901.30 × 15% = 135.195 → 135.20
//	The colour refunded: Mia gives back 901.30 of base and 135.20.
func TestPricingSampleS49_Commission(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	cuts, err := testApp.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "剪发类"})
	noErr(t, err)
	colours, err := testApp.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "烫染类"})
	noErr(t, err)
	for item, cat := range map[int64]int64{s.cut: cuts, s.colour: colours} {
		_, err := testApp.DB.Exec(ctx, `UPDATE menu_items SET category_id=$2 WHERE id=$1`, item, cat)
		noErr(t, err)
	}
	owner := ownerOf(t, s.branchID)
	noErr(t, testApp.SaveCommissionSettings(ctx, s.branchID, app.CommissionSettings{Rules: []app.CommissionRule{
		{CategoryID: cuts, ChosenBP: 3000, AnyBP: 2000, Set: true}, {CategoryID: colours, ChosenBP: 2000, AnyBP: 1500, Set: true}}},
		owner))
	set, err := testApp.CommissionSettingsOf(ctx, s.branchID)
	noErr(t, err)
	if len(set.Rules) != 3 { // the service category too, without rates
		t.Fatalf("rules %+v", set.Rules)
	}
	s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减150", Kind: "amount_off", Threshold: 100000, Value: 15000})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]},
		app.ServiceLineInput{Guest: 1, ItemID: s.colour})
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	total := int64(140000)
	noErr(t, testApp.PayService(ctx, o.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
		AmountReceived: total, PayType: "cash", ExpectedTotal: &total,
		Adjust: &app.Adjust{Mode: "set_total", Amount: total, Reason: "老顾客"}}}, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "BK-S4 paid", o.ID)
	if o.Totals.Total != 140000 || o.Totals.TaxAmount != 16071 {
		t.Fatalf("BK-S4 totals %+v", o.Totals)
	}
	r, err := testApp.Commission(ctx, s.branchID, storeDay(s.svcShop), storeDay(s.svcShop), 0)
	noErr(t, err)
	row := func(name string) *app.CommissionRow {
		for _, x := range r.Rows {
			if x.Name == name {
				return x
			}
		}
		t.Fatalf("no row for %s: %+v", name, r.Rows)
		return nil
	}
	ken, mia := row("Ken"), row("Mia")
	if ken.Service != 33799 || ken.Commission != 10140 || ken.Chosen != 1 || ken.Services != 1 || ken.Guests != 1 ||
		len(ken.Lines) != 1 || ken.Lines[0].Net != 40909 || ken.Lines[0].Tax != 4383 || ken.Lines[0].RoundShare != 2727 ||
		ken.Lines[0].RateBP != 3000 {
		t.Fatalf("BK-S4 Ken %+v %+v", ken, ken.Lines)
	}
	if mia.Service != 90130 || mia.Commission != 13520 || mia.Chosen != 0 || mia.Lines[0].RoundShare != 7273 ||
		mia.Lines[0].Tax != 11688 || mia.Lines[0].RateBP != 1500 {
		t.Fatalf("BK-S4 Mia %+v %+v", mia, mia.Lines)
	}
	if r.Total.Commission != 23660 || r.Total.Service != 123929 {
		t.Fatalf("BK-S4 total %+v", r.Total)
	}
	// the colour refunded: on the refund's day Mia's line gives back what it earned
	colour := lineFor(t, o, s.colour, 1)
	_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(colour.ID, 1), Reason: "过敏", Method: "现金"}, s.staff0())
	noErr(t, err)
	checked(t, "BK-S4 colour refunded", o.ID)
	r, err = testApp.Commission(ctx, s.branchID, storeDay(s.svcShop), storeDay(s.svcShop), 0)
	noErr(t, err)
	mia = row("Mia")
	if mia.Back != -90130 || mia.Commission != 0 || len(mia.Lines) != 2 || mia.Lines[1].Amount != -13520 {
		t.Fatalf("BK-S4 Mia after the refund %+v %+v", mia, mia.Lines)
	}
	if ken = row("Ken"); ken.Commission != 10140 {
		t.Fatalf("BK-S4 Ken after the refund %+v", ken)
	}
}

// gs1 books G-S1 (SERVICE_DESIGN.md §10.3) and serves it up to the bill:
// 1,600.00, tax 171.43 (105.88 / 25.21 / 40.34).
func (s *massageShop) gs1(t *testing.T, phone string, day int) *app.Order {
	t.Helper()
	ctx := context.Background()
	o := s.book(t, phone, s.at(day, 14, 0),
		app.ServiceLineInput{Guest: 1, ItemID: s.body, OptionIDs: []int64{s.min90}, StaffID: s.staff["Lily"], RoomKindID: s.kinds["双人房"]},
		app.ServiceLineInput{Guest: 2, GuestName: "朋友", ItemID: s.foot, Gender: "f", RoomKindID: s.kinds["双人房"]})
	body := lineFor(t, o, s.body, 1)
	noErr(t, testApp.LineAction(ctx, o.ID, body.ID, "start", 0, s.staff0()))
	o = s.order(t, o.ID)
	noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{ExtendLine: body.ID, ExtendItem: s.more, ExpectedVersion: o.Version}, s.staff0()))
	o = s.order(t, o.ID)
	if o.Totals.Total != 160000 || o.Totals.TaxAmount != 17143 {
		t.Fatalf("G-S1 totals %+v", o.Totals)
	}
	checked(t, "G-S1 served", o.ID)
	return o
}

// S50 G-S4: G-S1 paid with a tip of 100.00 to Lily.
//
//	card: 1,700.00 charged, the order stays 1,600.00 (tax 171.43); the tip
//	is 100.00 by card; takings 1,600.00, tips 100.00 apart.
//	cash: 1,700.00 handed over, the bill takes 1,600.00 and the drawer holds
//	the tip too; given back, the tip leaves the drawer that day.
//	Commission (all one category, asked 30%, anyone 20%; the tip earns
//	nothing): Lily 882.36 × 30% = 264.708 → 264.71 and the 30 more minutes
//	210.08 × 30% = 63.024 → 63.02, 327.73 in all; Mei 336.13 × 20% = 67.226
//	→ 67.23. The bases add up to 1,600.00 − 171.43 = 1,428.57.
func TestPricingSampleS50_Tips(t *testing.T) {
	for _, pay := range []string{"card", "cash"} {
		t.Run(pay, func(t *testing.T) {
			s := newMassageShop(t)
			ctx := context.Background()
			s.promo(t, app.PromotionInput{Scope: "service", Name: "满1000减100", Kind: "amount_off", Threshold: 100000, Value: 10000})
			noErr(t, testApp.SaveCommissionSettings(ctx, s.branchID, app.CommissionSettings{Rules: []app.CommissionRule{
				{CategoryID: s.cat, ChosenBP: 3000, AnyBP: 2000, Set: true}}}, ownerOf(t, s.branchID)))
			_, phone := customer(t)
			o := s.gs1(t, phone, 1)
			total := o.Totals.Total
			in := app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion, PayType: pay, ExpectedTotal: &total,
				AmountReceived: 170000}, Tips: []app.TipInput{{StaffID: s.staff["Lily"], Amount: 10000}}}
			if pay == "cash" {
				// handed over less than the bill and the tip
				short := in
				short.AmountReceived = 169999
				wantCode(t, testApp.PayService(ctx, o.ID, short, s.staff0()), "VALIDATION")
			}
			noErr(t, testApp.PayService(ctx, o.ID, in, s.staff0()))
			o = s.order(t, o.ID)
			checked(t, "G-S4 paid with a tip", o.ID)
			if o.Totals.Total != 160000 || o.Totals.TaxAmount != 17143 || len(o.Tips) != 1 || o.Tips[0].Amount != 10000 ||
				o.Tips[0].StaffName != "Lily" || o.Tips[0].PayType != pay {
				t.Fatalf("G-S4 order %+v tips %+v", o.Totals, o.Tips)
			}
			day := time.Now().In(s.loc).Format("2006-01-02")
			r, err := testApp.Reconciliation(ctx, s.branchID, nil, day, day)
			noErr(t, err)
			var row int64
			for _, x := range r.Rows {
				if x.PayType == pay {
					row = x.Amount
				}
			}
			if r.Total != 160000 || row != 160000 || r.Tips.Total != 10000 || r.Tips.Count != 1 || len(r.Tips.ByStaff) != 1 ||
				r.Tips.ByStaff[0].Amount != 10000 {
				t.Fatalf("G-S4 reconciliation: takings %d (%s %d), tips %+v", r.Total, pay, row, r.Tips)
			}
			if pay == "card" && (r.Tips.Card != 10000 || r.Cash.Tips != 0) {
				t.Fatalf("G-S4 card tip %+v cash %+v", r.Tips, r.Cash)
			}
			if pay == "cash" && (r.Tips.Cash != 10000 || r.Cash.Tips != 10000 || r.Cash.Counter != 160000 ||
				r.Cash.Expected != 170000) {
				t.Fatalf("G-S4 cash tip %+v cash %+v", r.Tips, r.Cash)
			}
			c, err := testApp.Commission(ctx, s.branchID, day, day, 0)
			noErr(t, err)
			var lily, mei *app.CommissionRow
			for _, x := range c.Rows {
				switch x.Name {
				case "Lily":
					lily = x
				case "Mei":
					mei = x
				}
			}
			if lily == nil || mei == nil || lily.Commission != 32773 || lily.Service != 109244 || lily.Tips != 10000 ||
				lily.Chosen != 2 || lily.Services != 2 || lily.Guests != 1 || mei.Commission != 6723 || mei.Service != 33613 ||
				c.Total.Service != 142857 {
				t.Fatalf("G-S4 commission Lily %+v Mei %+v total %+v", lily, mei, c.Total)
			}
			// a refund of the whole order leaves the tip alone
			ref := app.RefundInput{Reason: "投诉", Method: "现金", ReasonKind: "store"}
			for _, it := range o.Items {
				ref.Lines = append(ref.Lines, refundLines(it.ID, it.Qty)...)
			}
			_, _, err = testApp.Refund(ctx, o.ID, app.RefundInput{Lines: ref.Lines, Reason: "投诉", Method: "现金", ReasonKind: "store"}, s.staff0())
			noErr(t, err)
			checked(t, "G-S4 refunded", o.ID)
			o = s.order(t, o.ID)
			if o.Tips[0].RefundedAt != nil {
				t.Fatalf("the refund gave the tip back")
			}
			// the tip given back on its own, once
			wantCode(t, testApp.RefundTip(ctx, s.branchID, o.Tips[0].ID, " ", s.staff0()), "VALIDATION")
			noErr(t, testApp.RefundTip(ctx, s.branchID, o.Tips[0].ID, "顾客要回", s.staff0()))
			wantCode(t, testApp.RefundTip(ctx, s.branchID, o.Tips[0].ID, "顾客要回", s.staff0()), "INVALID_STATE")
			r, err = testApp.Reconciliation(ctx, s.branchID, nil, day, day)
			noErr(t, err)
			// the people add up to the day's total and to what was given back (review 5b80f72 B13-11)
			if r.Tips.Refunded != 10000 || len(r.Tips.ByStaff) != 1 || r.Tips.ByStaff[0].Amount != 10000 || r.Tips.ByStaff[0].Refunded != 10000 ||
				(pay == "cash" && (r.Tips.RefundedCash != 10000 || r.Cash.Tips != 0)) {
				t.Fatalf("G-S4 tip given back %+v cash %+v", r.Tips, r.Cash)
			}
			// the same tip given two days before it went back: the day it was given
			// shows Lily's 100.00, today shows it given back, by her name too
			_, err = testApp.DB.Exec(ctx, `UPDATE order_tips SET created_at = created_at - interval '2 days' WHERE id=$1`, o.Tips[0].ID)
			noErr(t, err)
			then := time.Now().In(s.loc).AddDate(0, 0, -2).Format("2006-01-02")
			r, err = testApp.Reconciliation(ctx, s.branchID, nil, then, then)
			noErr(t, err)
			if r.Tips.Total != 10000 || r.Tips.Refunded != 0 || len(r.Tips.ByStaff) != 1 || r.Tips.ByStaff[0].Name != "Lily" ||
				r.Tips.ByStaff[0].Amount != 10000 || r.Tips.ByStaff[0].Refunded != 0 {
				t.Fatalf("the day it was given: %+v", r.Tips)
			}
			r, err = testApp.Reconciliation(ctx, s.branchID, nil, day, day)
			noErr(t, err)
			if r.Tips.Total != 0 || r.Tips.Refunded != 10000 || len(r.Tips.ByStaff) != 1 || r.Tips.ByStaff[0].Name != "Lily" ||
				r.Tips.ByStaff[0].Amount != 0 || r.Tips.ByStaff[0].Count != 0 || r.Tips.ByStaff[0].Refunded != 10000 {
				t.Fatalf("the day it went back: %+v", r.Tips)
			}
			tipsOf := func(d string) int64 {
				c, err := testApp.Commission(ctx, s.branchID, d, d, s.staff["Lily"])
				noErr(t, err)
				return c.Total.Tips
			}
			if tipsOf(then) != 10000 || tipsOf(day) != -10000 {
				t.Fatalf("Lily's tips by day: %d then, %d today", tipsOf(then), tipsOf(day))
			}
		})
	}
}

// "Time for your next visit": once per visit, only when the guest booked
// nothing since, never to a guest who said no more offers from the store.
func TestComebackReminders(t *testing.T) {
	s := newHairShop(t)
	ctx := context.Background()
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.ComebackWeeks = 4
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	served := func(phone string, weeksAgo int) *app.Order {
		o := s.book(t, phone, s.at(1, 9+int(seq.Add(1)%10), 0), app.ServiceLineInput{Guest: 1, ItemID: s.scalp})
		noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
		o = s.pay(t, o)
		_, err := testApp.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - make_interval(weeks => $2, hours => 1),
			created_at = now() - make_interval(weeks => $2, hours => 2) WHERE id=$1`, o.ID, weeksAgo)
		noErr(t, err)
		return o
	}
	due, duePhone := customer(t)
	served(duePhone, 4)
	_, early := customer(t)
	served(early, 3)
	_, long := customer(t)
	served(long, 7) // more than two weeks late
	_, again := customer(t)
	served(again, 4)
	s.book(t, again, s.at(3, 9, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut}) // booked again
	off, offPhone := customer(t)
	served(offPhone, 4)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO card_optouts (customer_id, branch_id, brand_id, via)
		SELECT $1, $2, id, 'settings' FROM brands WHERE branch_id=$2`, off, s.branchID)
	noErr(t, err)
	sent := func() int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM comeback_sent WHERE branch_id=$1`, s.branchID).Scan(&n))
		return n
	}
	_, err = testApp.RemindComebacks(ctx)
	noErr(t, err)
	if n := sent(); n != 1 {
		t.Fatalf("reminders sent %d, want 1", n)
	}
	var msgs int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='comeback'`, due).Scan(&msgs))
	if msgs != 1 {
		t.Fatalf("the guest got %d reminders", msgs)
	}
	_, err = testApp.RemindComebacks(ctx)
	noErr(t, err)
	if n := sent(); n != 1 {
		t.Fatalf("sent again: %d", n)
	}
}

// B-S19 (BALANCE_CHECK.md): what stops a card being sold, used or given
// back. The country's cap is 3,000.00, held in stored value and cards
// together; cooling-off 7 days; a card over 2,000.00 needs a manager.
//
//	a new store sells no card (NEW_STORE_LIMIT); a country without cards
//	sells none (PACKS_OFF)
//	A "剪发 10 次" 2,500.00 to the first guest: holds 2,500.00
//	another 1,000.00: 3,500.00 > 3,000.00, refused (STORED_CAP); a top-up
//	of 500.00 with 50.00 given: 3,050.00 > 3,000.00, refused too
//	C "头皮护理 2 次" 400.00: 2,900.00, sold
//	A' 2,500.00 to the second guest by a cashier: needs a manager; with one
//	A pays a cut by anyone (250.00 + 50.00): it was used, so it is not given
//	back in full within the cooling-off days (PACK_NOT_COOLING); C was not:
//	400.00 back, nothing kept
//	the store frozen: no card is sold nor pays (CREDIT_FROZEN); freed, A'
//	pays a cut; the country turns cards off: A still pays a cut
//
//	books: cards sold 2,500.00 + 400.00 + 2,500.00 = 5,400.00; three uses
//	pay 900.00 (750.00 principal + 150.00 discount); 400.00 paid back.
//	Cards hold 2,000.00 + 2,250.00 = 4,250.00 = 5,400.00 − 750.00 − 400.00.
func TestBalanceSamplePackLimits(t *testing.T) {
	s := newPackShop(t)
	ctx := context.Background()
	owner := ownerOf(t, s.branchID)
	country := app.StoredCountry{CountryCode: "PH", Enabled: true, Cap: 300000, PacksEnabled: true, CoolingDays: 7}
	noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, country))
	defer func() {
		noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, app.StoredCountry{CountryCode: "PH", Enabled: true,
			Cap: 5000000, PacksEnabled: true}))
	}()
	big := s.plan(t, "剪发 10 次", s.cut, 10, 250000)
	mid := s.plan(t, "剪发 4 次", s.cut, 4, 100000)
	small := s.plan(t, "头皮护理 2 次", s.scalp, 2, 40000)
	first, phone := customer(t)
	_, phone2 := customer(t)
	_, phone3 := customer(t)

	// a store that signed up itself and is new
	_, err := testApp.DB.Exec(ctx, `UPDATE merchants SET source='self', reviewed_at=NULL, new_until=now() + interval '30 days'
		WHERE id = (SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	_, err = testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone, PlanID: big}, owner)
	wantCode(t, err, "NEW_STORE_LIMIT")
	_, err = testApp.DB.Exec(ctx, `UPDATE merchants SET source='platform', new_until=NULL
		WHERE id = (SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	off := country
	off.PacksEnabled = false
	noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, off))
	_, err = testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone, PlanID: big}, owner)
	wantCode(t, err, "PACKS_OFF")
	noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, country))

	a := s.sellPack(t, phone, big)
	_, err = testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone, PlanID: mid}, owner)
	wantCode(t, err, "STORED_CAP")
	noErr(t, testApp.AcceptStoredTerms(ctx, s.branchID, owner))
	_, err = testApp.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "充 500 送 50",
		Tiers: []app.StoredTierInput{{Pay: 50000, Bonus: 5000}}}, owner)
	noErr(t, err)
	ov, err := testApp.StoredOverview(ctx, s.branchID)
	noErr(t, err)
	_, err = testApp.CreateTopup(ctx, s.slug, first, app.TopupInput{TierID: ov.Campaigns[0].Tiers[0].ID})
	wantCode(t, err, "STORED_CAP")
	c := s.sellPack(t, phone, small)
	if b := storedAt(t, first, s.branchID); b.Packs != 290000 {
		t.Fatalf("the guest holds %+v on cards, hand-worked 2,900.00", b)
	}

	// a card over 2,000.00 sold by a cashier
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET pack_approve_over=200000 WHERE id=$1`, s.branchID)
	noErr(t, err)
	mia := s.mia(t)
	st, err := testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone2, PlanID: big}, mia)
	noErr(t, err)
	confirm := app.PackConfirm{PayType: "cash", Verify: &app.CreditVerify{ID: st.Verify.ID, Code: st.Verify.DevCode}, IdemKey: uniq("pk")}
	_, err = testApp.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, confirm, mia)
	wantCode(t, err, "STORED_NEEDS_APPROVAL")
	approved := mia
	approved.ApprovedBy = owner.ID
	a2, err := testApp.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, confirm, approved)
	noErr(t, err)
	if a2.Status != "active" || a2.PrincipalLeft != 250000 {
		t.Fatalf("approved card %+v", a2)
	}
	walletClean(t)

	// within the cooling-off days: a used card is not given back in full, an unused one is
	s.visit(t, phone, s.at(1, 9, 0), map[int]int64{0: a.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	_, err = testApp.QuotePackRefund(ctx, s.branchID, a.ID, "cooling")
	wantCode(t, err, "PACK_NOT_COOLING")
	q, err := testApp.QuotePackRefund(ctx, s.branchID, c.ID, "cooling")
	noErr(t, err)
	if !q.Cooling || q.Paid != 40000 || q.Kept != 0 {
		t.Fatalf("cooling-off quote %+v", q)
	}
	_, err = testApp.RefundPack(ctx, s.branchID, c.ID, app.PackRefundInput{Reason: "cooling", PayType: "cash", Note: "不想要了",
		IdemKey: uniq("pr")}, owner)
	noErr(t, err)
	walletClean(t)

	// the store frozen: no card sold, none pays
	_, err = testApp.AdminFreezeBranchCredits(ctx, app.AdminActor{ID: 1}, s.branchID, true, "store closing")
	noErr(t, err)
	st, err = testApp.StartPackSale(ctx, s.branchID, app.PackSaleInput{Phone: phone3, PlanID: small}, owner)
	noErr(t, err)
	_, err = testApp.ConfirmPackSale(ctx, s.branchID, st.Pack.ID, app.PackConfirm{PayType: "cash",
		Verify: &app.CreditVerify{ID: st.Verify.ID, Code: st.Verify.DevCode}, IdemKey: uniq("pk")}, owner)
	wantCode(t, err, "CREDIT_FROZEN")
	o := s.book(t, phone2, s.at(1, 11, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	total := o.Totals.Total
	pay := app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion, PayType: "cash", ExpectedTotal: &total},
		Packs: []app.PackUseInput{{PackID: a2.ID, LineID: o.Items[0].ID}}}
	wantCode(t, testApp.PayService(ctx, o.ID, pay, s.staff0()), "CREDIT_FROZEN")
	_, err = testApp.AdminFreezeBranchCredits(ctx, app.AdminActor{ID: 1}, s.branchID, false, "")
	noErr(t, err)
	noErr(t, testApp.PayService(ctx, o.ID, pay, s.staff0()))
	checked(t, "B-S19 paid after freeing", o.ID)

	// the country turns cards off: cards sold before still pay
	noErr(t, testApp.SaveStoredCountry(ctx, app.AdminActor{ID: 1}, off))
	s.visit(t, phone, s.at(1, 13, 0), map[int]int64{0: a.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	if x := s.pack(t, a.ID); x.PrincipalLeft != 200000 || x.UsesLeft != 8 {
		t.Fatalf("A after two uses %+v", x)
	}
	if x := s.pack(t, a2.ID); x.PrincipalLeft != 225000 || x.UsesLeft != 9 {
		t.Fatalf("A' after a use %+v", x)
	}
	wantBooks(t, "B-S19", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -540000, "store_pack_sales": 90000,
		"store_pack_discount": -15000, "store_pack_cashout": 40000})
	walletClean(t)
}
