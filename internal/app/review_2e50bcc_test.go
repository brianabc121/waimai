package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 2e50bcc H01: one who works at store A and store B as a cashier: A's
// manager or owner, who cannot manage them at B, cannot change the account
// (password, name, number, turning it off), which reaches B. What only
// concerns A still can; so can one who manages them at both stores, and the
// person themselves.
func TestAccountChangeNeedsEveryStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	storeA, storeB := newStore(t, true), newStore(t, true)
	xname := uniq("x")
	x, err := a.CreateStaff(ctx, storeA.branchID, app.NewUser{Username: xname, Password: "password1", DisplayName: "X", Role: "cashier"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'staff')`, x, storeB.branchID)
	noErr(t, err)
	mname := uniq("m")
	_, err = a.CreateStaff(ctx, storeA.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	manager, ownerA := userByLogin(t, mname), userByLogin(t, storeA.ownerName)
	str := func(v string) *string { return &v }
	off := false

	for _, by := range []*app.User{manager, ownerA} {
		wantCode(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password9", by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Active: &off}, by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Phone: str("09170000001")}, by), "ELSEWHERE")
		wantCode(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{DisplayName: str("XX")}, by), "ELSEWHERE")
	}
	// the old password still signs in at both stores
	_, _, err = a.Login(ctx, xname, "password1")
	noErr(t, err)
	// what is only store A's: the posts there, the form saved unchanged
	b := staffOf(t, storeA.branchID, x)
	noErr(t, a.UpdateStaff(ctx, storeA.branchID, x, app.StaffPatch{Username: str(b.Username), DisplayName: str(b.DisplayName),
		Phone: str(b.Phone), Posts: &[]app.PostInput{{Kind: "packing"}}}, manager))
	// the person changes their own
	self := userByLogin(t, xname)
	noErr(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password7", self))
	_, _, err = a.Login(ctx, xname, "password7")
	noErr(t, err)
	noErr(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password1", self))

	// one who manages them at B too may: as B's manager (a cashier there
	// is theirs to manage) or as B's owner
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'manager')`, manager.ID, storeB.branchID)
	noErr(t, err)
	noErr(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password8", userByLogin(t, mname)))
	_, _, err = a.Login(ctx, xname, "password8")
	noErr(t, err)
	// a manager at B whom B's owner did not let manage staff may not
	_, err = a.DB.Exec(ctx, `INSERT INTO branch_role_perms (branch_id, role, perms) VALUES ($1, 'manager', '{order.view}')
		ON CONFLICT (branch_id, role) DO UPDATE SET perms = EXCLUDED.perms`, storeB.branchID)
	noErr(t, err)
	wantCode(t, a.ResetStaffPassword(ctx, storeA.branchID, x, "password6", userByLogin(t, mname)), "ELSEWHERE")
}

// Review 2e50bcc M01: one who works on some brands checks the online
// payments and removes the platform statements of those brands only; a batch
// with another brand's payment in it changes nothing.
func TestReconcileWritesKeepToBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	gcash := payPH(t, s)
	main, err := a.MainBrandID(ctx, s.branchID)
	noErr(t, err)
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("RW"), Delivery: true})
	noErr(t, err)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")

	paid := func(name string) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, s.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 2}), s.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: "online", PayChannelID: gcash,
			ExpectedManifest: bill.Order.ManifestVersion}, s.staff)
		noErr(t, err)
		return bill.Order
	}
	o1, o2 := paid("B1"), paid("B2")
	if o1.BrandID != main {
		t.Fatalf("the table's order is the main brand's: %d", o1.BrandID)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET brand_id=$2 WHERE id=$1`, o2.ID, other.ID)
	noErr(t, err)
	checks := func() map[int64]string {
		l, err := a.OnlinePayments(ctx, s.branchID, nil, today, today, 0, "")
		noErr(t, err)
		out := map[int64]string{}
		for _, p := range l {
			out[p.OrderID] = p.Status
		}
		return out
	}
	mine := []int64{other.ID}
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID}, "ok", "", s.staff, mine), "BRAND_FORBIDDEN")
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o2.ID, o1.ID}, "ok", "", s.staff, mine), "BRAND_FORBIDDEN")
	if c := checks(); c[o1.ID] != "" || c[o2.ID] != "" {
		t.Fatalf("a refused batch changed something: %v", c)
	}
	noErr(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o2.ID, o2.ID}, "ok", "", s.staff, mine))
	if c := checks(); c[o1.ID] != "" || c[o2.ID] != "ok" {
		t.Fatalf("their own brand's payment: %v", c)
	}
	// and taking a check back is a change like any other
	wantCode(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID}, "", "", s.staff, mine), "BRAND_FORBIDDEN")
	noErr(t, a.SetPaymentChecks(ctx, s.branchID, []int64{o1.ID, o2.ID}, "ok", "", s.staff, nil))

	// a delivery platform's statement of the main brand
	grab := grabFor(t, s)
	amt := int64(10000)
	noErr(t, a.SavePlatformPayout(ctx, s.branchID, app.PlatformPayoutInput{PlatformID: grab, BrandID: main, From: today, To: today, Amount: &amt}, s.staff))
	var payout int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM platform_payouts WHERE branch_id=$1`, s.branchID).Scan(&payout))
	wantCode(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, mine), "BRAND_FORBIDDEN")
	noErr(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, []int64{main}))
	wantCode(t, a.DeletePlatformPayout(ctx, s.branchID, payout, s.staff, nil), "NOT_FOUND")

	// review 2e50bcc N2: another brand's order does not name its customer
	_, err = a.ChatCustomerOfOrder(ctx, s.branchID, o1.ID, mine)
	wantCode(t, err, "BRAND_FORBIDDEN")
	_, err = a.ChatCustomerOfOrder(ctx, s.branchID, o2.ID, mine)
	wantCode(t, err, "CHAT_NO_ACCOUNT")
}
