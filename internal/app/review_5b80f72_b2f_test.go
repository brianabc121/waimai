package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 2, the pages' part: what the server holds a page to.

// F03-4: a card is given back for the amount the staff was shown. The card
// "剪发 10 次" 2,500.00, worth 300.00 a use, one use made (principal
// 2,500.00 ÷ 10 = 250.00 + card discount 50.00), 2,250.00 left:
//
//	the customer's reasons  2,500.00 − 1 × 300.00 = 2,200.00 paid, 50.00 kept
//	the store's reasons     2,250.00 paid, nothing kept
//
// The screen still says 2,200.00 when the reason sent is the store's: the
// card is not given back for 2,250.00 behind the staff's back.
func TestPackGivenBackForTheAmountShown(t *testing.T) {
	s := newPackShop(t)
	ctx := context.Background()
	plan := s.plan(t, "剪发 10 次", s.cut, 10, 250000)
	_, phone := customer(t)
	p := s.sellPack(t, phone, plan)
	s.visit(t, phone, s.at(1, 10, 0), map[int]int64{0: p.ID}, app.ServiceLineInput{Guest: 1, ItemID: s.cut})
	if x := s.pack(t, p.ID); x.PrincipalLeft != 225000 || x.UsesLeft != 9 {
		t.Fatalf("after one use %+v", x)
	}
	for reason, paid := range map[string]int64{"customer": 220000, "store": 225000} {
		q, err := testApp.QuotePackRefund(ctx, s.branchID, p.ID, reason)
		noErr(t, err)
		if q.Paid != paid || q.Kept != 225000-paid {
			t.Fatalf("%s: quote %+v, hand-worked %d paid", reason, q, paid)
		}
	}
	owner := ownerOf(t, s.branchID)
	_, err := testApp.RefundPack(ctx, s.branchID, p.ID, app.PackRefundInput{Reason: "store", PayType: "cash", Note: "搬家",
		Expect: ptr(int64(220000)), IdemKey: uniq("pr")}, owner)
	wantCode(t, err, "PACK_QUOTE_CHANGED")
	if d := details(t, err); d["paid"] != int64(225000) || d["shown"] != int64(220000) {
		t.Fatalf("what it says: %v", d)
	}
	if x := s.pack(t, p.ID); x.Status != "active" || x.PrincipalLeft != 225000 {
		t.Fatalf("refused, the card is as it was: %+v", x)
	}
	wantBooks(t, "refused", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000, "store_pack_sales": 30000,
		"store_pack_discount": -5000})
	walletClean(t)

	// the amount on the screen and the reason sent agree: given back
	got, err := testApp.RefundPack(ctx, s.branchID, p.ID, app.PackRefundInput{Reason: "store", PayType: "cash", Note: "搬家",
		Expect: ptr(int64(225000)), IdemKey: uniq("pr")}, owner)
	noErr(t, err)
	if got.Paid != 225000 || got.Kept != 0 {
		t.Fatalf("given back %+v", got)
	}
	wantBooks(t, "given back", storeBooks(t, s.branchID), map[string]int64{"store_pack_in": -250000, "store_pack_sales": 30000,
		"store_pack_discount": -5000, "store_pack_cashout": 225000})
	if x := s.pack(t, p.ID); x.Status != "refunded" || x.PrincipalLeft != 0 {
		t.Fatalf("given back %+v", x)
	}
	walletClean(t)
}

// F09b-18: the owner's buttons on a fine or a bonus, pressed again with the
// same key after a lost answer, answer with the letter as the first press
// left it; nothing is booked twice. The manager gives 小林 a bonus of 300.00
// (the owner confirms it: 小林 +300.00); the owner fines 阿成 500.00, lessens
// it to 200.00 on review (阿成 −200.00) and takes it back (阿成 0.00).
func TestLetterButtonsPressedAgainWithTheSameKey(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)

	bonus, err := f.give(f.mgr, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "一个人顶了两个人的班", Amount: 30000,
		How: "cash"}, now)
	noErr(t, err)
	confirm := func(ok bool, note, key string) (*app.StaffAction, error) {
		return a.ConfirmStaffActionKeyed(ctx, f.owner, f.s.branchID, bonus.ID, ok, note, key, now)
	}
	v, err := confirm(true, "", "confirm-1")
	noErr(t, err)
	if v.State != "effective" || staffDueOf(t, f.s.branchID, f.linID) != 30000 {
		t.Fatalf("confirmed %+v, 小林 %d", v, staffDueOf(t, f.s.branchID, f.linID))
	}
	// the answer was lost: the same press again
	v, err = confirm(true, "", "confirm-1")
	noErr(t, err)
	if v.State != "effective" || staffDueOf(t, f.s.branchID, f.linID) != 30000 || pushes(t, f.linID, "sys.push.jg.bonus") != 1 {
		t.Fatalf("confirmed again %+v, 小林 %d, told %d times", v, staffDueOf(t, f.s.branchID, f.linID), pushes(t, f.linID, "sys.push.jg.bonus"))
	}
	// the key on something else is not that press; no key is a new press
	_, err = confirm(false, "证据不够", "confirm-1")
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = confirm(true, "", "")
	wantCode(t, err, "INVALID_STATE")
	_, err = confirm(true, "", "confirm-2")
	wantCode(t, err, "INVALID_STATE")
	staffChecked(t, "bonus confirmed")

	fine, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 50000, How: "cash"}, now)
	noErr(t, err)
	_, err = a.ExplainStaffAction(ctx, f.cheng, fine.ID, "那天客人多，找错了钱", now)
	noErr(t, err)
	review := func(key string) (*app.StaffAction, error) {
		return a.ReviewStaffActionKeyed(ctx, f.owner, f.s.branchID, fine.ID, "lessen", "第一次，少罚一点", 20000, key, now)
	}
	for i := 0; i < 2; i++ {
		v, err = review("review-1")
		noErr(t, err)
		if v.State != "effective" || v.Amount != 20000 || staffDueOf(t, f.s.branchID, f.chengID) != -20000 {
			t.Fatalf("press %d: lessened %+v, 阿成 %d, hand-worked −200.00", i+1, v, staffDueOf(t, f.s.branchID, f.chengID))
		}
	}
	_, err = review("")
	wantCode(t, err, "INVALID_STATE")
	wantBooks(t, "fined", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_fine": 20000, "store_staff_reward": -30000})
	staffChecked(t, "fined")

	revoke := func(key string) (*app.StaffAction, error) {
		return a.RevokeStaffActionKeyed(ctx, f.owner, f.s.branchID, fine.ID, "监控看了，是客人给错了", key, now)
	}
	for i := 0; i < 2; i++ {
		v, err = revoke("revoke-1")
		noErr(t, err)
		if v.State != "revoked" || staffDueOf(t, f.s.branchID, f.chengID) != 0 {
			t.Fatalf("press %d: revoked %+v, 阿成 %d", i+1, v, staffDueOf(t, f.s.branchID, f.chengID))
		}
	}
	_, err = revoke("")
	wantCode(t, err, "INVALID_STATE")
	wantBooks(t, "taken back", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_reward": -30000})
	staffChecked(t, "taken back")
}

// F09b-18: a request approved, the answer lost, approved again with the
// same key: the request as it is, approved once. 小林 asks to borrow
// 1,000.00; nothing is in her account until the money is paid.
func TestRequestApprovedAgainWithTheSameKey(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	r := f.advance(t, f.lin, 100000, now)
	approve := func(key string) (*app.StaffRequest, error) {
		return a.DecideRequestFull(ctx, f.owner, f.s.branchID, r.ID, app.DecideInput{Action: "approve", IdemKey: key}, now)
	}
	for i := 0; i < 2; i++ {
		v, err := approve("approve-1")
		noErr(t, err)
		if v.Status != "approved" || pushes(t, f.linID, "sys.push.rq.approved") != 1 {
			t.Fatalf("press %d: %s, told %d times", i+1, v.Status, pushes(t, f.linID, "sys.push.rq.approved"))
		}
	}
	var steps int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM staff_request_steps WHERE request_id=$1 AND action='approve'`, r.ID).Scan(&steps))
	if steps != 1 {
		t.Fatalf("approved %d times on its record", steps)
	}
	// the key on another decision is not that press; no key is a new press
	_, err := a.DecideRequestFull(ctx, f.owner, f.s.branchID, r.ID, app.DecideInput{Action: "reject", IdemKey: "approve-1"}, now)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = approve("")
	wantCode(t, err, "INVALID_STATE")
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 0 {
		t.Fatalf("小林 before the money is paid: %d", d)
	}
	staffChecked(t, "approved")
}
