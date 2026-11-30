package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/CARD_MESSAGE_DESIGN.md §7.4, §10: the platform's support gives a
// customer a coupon of a manual platform batch and sends a card saying it is
// in their account. It is the existing manual giving: the same budget, one
// each, and the same coupon as one given by phone number, so the same order
// costs the same with either. Every order is checked (docs/PRICING_CHECK.md).
func TestPlatformCouponCard(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	// this test's store is the only one in its province
	prov := uniq("Province ")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', country='Philippines', province=$2 WHERE id=$1`, s.branchID, prov)
	noErr(t, err)
	// worth two coupons
	batch, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "补偿券", Value: 500, ValidDays: 7,
		Source: "manual", CountryCode: "PH", Province: prov, Budget: ptr(int64(1000))})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, batch, "ended") }()
	newcomer, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "新人礼", Value: 500, ValidDays: 7,
		Source: "new_customer", CountryCode: "PH", Province: prov})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, newcomer, "ended") }()

	viaCard, cardPhone := customer(t)
	byHand, handPhone := customer(t)
	third, _ := customer(t)
	cIM, pIM := fmt.Sprintf("c_%d", viaCard), "p_1"
	as := fmt.Sprintf(`{"uid":%d}`, admin.ID)
	card := []app.CardRef{{K: "pcoupon", ID: batch}}

	// the card never gives a coupon: before the customer has one, it cannot be sent
	_, err = chatCards(t, pIM, cIM, card, as)
	wantCode(t, err, "CARD_NOT_HERE")
	// only a batch given by hand is given from support
	_, err = a.GiveSupportCoupon(ctx, admin, cIM, newcomer)
	wantCode(t, err, "VALIDATION")
	_, err = a.GiveSupportCoupon(ctx, admin, fmt.Sprintf("s_%d", s.branchID), batch)
	wantCode(t, err, "VALIDATION") // a store gets no platform coupon

	// given from support: one coupon, then the card
	fromCard, err := a.GiveSupportCoupon(ctx, admin, cIM, batch)
	noErr(t, err)
	if fromCard.Issuer != "platform" || fromCard.Value != 500 || fromCard.Status != "available" {
		t.Fatalf("given: %+v", fromCard)
	}
	msg, err := chatCards(t, pIM, cIM, card, as)
	noErr(t, err)
	var last, lastText string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind, last_text FROM support_threads WHERE party=$1`, cIM).Scan(&last, &lastText))
	if last != "card:pcoupon" || lastText != "补偿券" {
		t.Fatalf("support list: %s %s (%s)", last, lastText, msg)
	}
	// once each, as by phone number
	_, err = a.GiveSupportCoupon(ctx, admin, cIM, batch)
	wantCode(t, err, "COUPON_HAD")
	// nobody else sends it: not the customer, not a store, not to a store
	_, err = chatCards(t, cIM, pIM, card, "")
	wantCode(t, err, "CARD_NOT_HERE")
	chatText(t, cIM, fmt.Sprintf("b_%d", s.branchID), "在吗", "")
	_, err = chatCards(t, fmt.Sprintf("b_%d", s.branchID), cIM, card, fmt.Sprintf(`{"uid":%d}`, ownerID(t, s)))
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, pIM, fmt.Sprintf("s_%d", s.branchID), card, as)
	wantCode(t, err, "CARD_NOT_HERE")

	// the card shows the customer the coupon in their account
	vs, err := a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: viaCard}, card, "zh")
	noErr(t, err)
	if v := vs[0]; v.State != "ok" || v.MineID != fromCard.ID || v.Value != 500 || v.Issuer != "platform" ||
		!strings.Contains(v.Where, prov) || v.Text == "" {
		t.Fatalf("the customer's card: %+v", v)
	}
	if vs, _ := a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: third}, card, "zh"); vs[0].State != "invalid" {
		t.Fatalf("someone else's: %+v", vs[0])
	}
	if vs, _ := a.CardViews(ctx, app.CardViewer{Kind: "platform"}, card, "zh"); vs[0].State != "ok" || vs[0].Name != "补偿券" {
		t.Fatalf("the platform's: %+v", vs[0])
	}

	// by phone number, the manual giving as before
	res, err := a.IssuePlatform(ctx, admin, batch, app.IssueInput{Phones: []string{handPhone}})
	noErr(t, err)
	if res.Given != 1 {
		t.Fatalf("by hand: %+v", res)
	}
	mine, err := a.MyCoupons(ctx, byHand)
	noErr(t, err)
	var byHandCp *app.CustomerCoupon
	for i := range mine {
		if mine[i].Issuer == "platform" && mine[i].Value == 500 {
			byHandCp = &mine[i]
		}
	}
	if byHandCp == nil || byHandCp.Kind != fromCard.Kind || byHandCp.Threshold != fromCard.Threshold ||
		!byHandCp.ExpiresAt.Truncate(time.Hour).Equal(fromCard.ExpiresAt.Truncate(time.Hour)) || byHandCp.Province != fromCard.Province {
		t.Fatalf("card %+v, by hand %+v", fromCard, byHandCp)
	}
	// both took the budget the same way: it is spent, and support cannot give a third
	list, err := a.ListPlatformBatches(ctx)
	noErr(t, err)
	for _, b := range list {
		if b.ID == batch && b.Stats.Issued != 2 {
			t.Fatalf("batch: %+v", b)
		}
	}
	var given int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT sum(value) FROM customer_coupons WHERE batch_id=$1`, batch).Scan(&given))
	if given != 1000 {
		t.Fatalf("budget taken %d, want 1000", given)
	}
	_, err = a.GiveSupportCoupon(ctx, admin, fmt.Sprintf("c_%d", third), batch)
	wantCode(t, err, "COUPON_BUDGET")
	picks, err := a.AdminCardPicks(ctx, "pcoupon", 0, "", "zh")
	noErr(t, err)
	var seen bool
	for _, p := range picks {
		if p.Card.ID == batch {
			seen = p.Why == "budget"
		}
		if p.Card.ID == newcomer {
			t.Fatal("a new-customer batch is not offered in support")
		}
	}
	if !seen {
		t.Fatalf("the spent batch says why: %+v", picks)
	}

	// the same cart, each with its coupon
	place := func(phone string, coupon int64) *app.Order {
		ids := []int64{coupon}
		q := s.quoteAs(t, phone, "pickup", &ids)
		p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if o.Totals.Total != q.Totals.Total {
			t.Fatalf("placed %d, quoted %d", o.Totals.Total, q.Totals.Total)
		}
		return o
	}
	oc := place(cardPhone, fromCard.ID)
	checked(t, "platform coupon given from support", oc.ID)
	oh := place(handPhone, byHandCp.ID)
	checked(t, "platform coupon given by phone number", oh.ID)
	if oc.Totals != oh.Totals {
		t.Fatalf("card %+v, by hand %+v", oc.Totals, oh.Totals)
	}
	if oc.Totals.PlatformSubsidy != 500 {
		t.Fatalf("the platform pays the coupon: %+v", oc.Totals)
	}
	if len(oc.Discounts) != len(oh.Discounts) {
		t.Fatalf("discounts: %+v / %+v", oc.Discounts, oh.Discounts)
	}
	for i := range oc.Discounts {
		dc, dh := oc.Discounts[i], oh.Discounts[i]
		if dc.Kind != dh.Kind || dc.Amount != dh.Amount || dc.FundedBy != dh.FundedBy || dc.Name != dh.Name {
			t.Fatalf("discount %d: %+v / %+v", i, dc, dh)
		}
	}
	// the card now says it was used
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "customer", CustomerID: viaCard}, card, "zh")
	noErr(t, err)
	if vs[0].State != "used" {
		t.Fatalf("used: %+v", vs[0])
	}
}
