package app_test

// codex review 08d6ec0, batch 2: who may see and change what — the second
// step of a sign-in, the brands a member of staff works on, the store's
// ledger of its people, the order desk's address suggestions.

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// H01: an account still to set up its app gets a setup ticket at every
// sign-in with the password. The first ticket used sets the app up; another
// ticket of the same account cannot put another app in its place, and one
// ticket sent twice at once is used once.
func TestReviewTwoStepSetupOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	name := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	one, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	two, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if one.Step != "setup" || two.Step != "setup" || one.Setup.Secret == two.Setup.Secret {
		t.Fatalf("two setups: %+v %+v", one, two)
	}
	s1, err := app.ParseTOTPSecret(one.Setup.Secret)
	noErr(t, err)
	s2, err := app.ParseTOTPSecret(two.Setup.Secret)
	noErr(t, err)
	done, err := a.SignInCode(ctx, one.Ticket, app.TOTPCode(s1, time.Now()))
	noErr(t, err)
	if len(done.BackupCodes) != 10 {
		t.Fatalf("set up: %+v", done)
	}
	_, err = a.SignInCode(ctx, two.Ticket, app.TOTPCode(s2, time.Now()))
	wantCode(t, err, "TWO_STEP_EXPIRED")
	// the first app is still the one
	in, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "code" {
		t.Fatalf("asks for the code: %+v", in)
	}
	if app.TOTPCode(s2, time.Now().Add(30*time.Second)) != app.TOTPCode(s1, time.Now().Add(30*time.Second)) {
		_, err = a.SignInCode(ctx, in.Ticket, app.TOTPCode(s2, time.Now().Add(30*time.Second)))
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	_, err = a.SignInCode(ctx, in.Ticket, app.TOTPCode(s1, time.Now().Add(30*time.Second)))
	noErr(t, err)

	// one setup ticket sent twice at the same moment: one sign-in, one set of codes
	name = uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	in, err = a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	sec, err := app.ParseTOTPSecret(in.Setup.Secret)
	noErr(t, err)
	code := app.TOTPCode(sec, time.Now())
	var wg sync.WaitGroup
	got := make([]*app.SignIn, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = a.SignInCode(ctx, in.Ticket, code)
		}()
	}
	wg.Wait()
	won := 0
	for i := range 2 {
		if errs[i] == nil {
			won++
		} else {
			wantCode(t, errs[i], "TWO_STEP_EXPIRED")
		}
	}
	if won != 1 {
		t.Fatalf("the ticket worked %d times: %v", won, errs)
	}
	var sets int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(DISTINCT created_at) FROM user_backup_codes b JOIN users u ON u.id = b.user_id
		WHERE u.username=$1`, name).Scan(&sets))
	if sets != 1 {
		t.Fatalf("%d sets of backup codes", sets)
	}
}

// N1: turning two steps on while they are on is refused: a signed-in page
// and the password do not put another app in place of the one there.
func TestReviewTwoStepOnTwice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	first := a.NewTwoStep(owner)
	fs, err := app.ParseTOTPSecret(first.Secret)
	noErr(t, err)
	_, err = a.TwoStepOn(ctx, owner, first.Secret, app.TOTPCode(fs, time.Now()), "password1")
	noErr(t, err)
	other := a.NewTwoStep(owner)
	os, err := app.ParseTOTPSecret(other.Secret)
	noErr(t, err)
	_, err = a.TwoStepOn(ctx, owner, other.Secret, app.TOTPCode(os, time.Now()), "password1")
	wantCode(t, err, "TWO_STEP_ON")
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id=$1`, owner.ID).Scan(&sealed))
	// turned off with the first app's code, the other app can be put on
	noErr(t, a.TwoStepOff(ctx, owner, app.TOTPCode(fs, time.Now().Add(30*time.Second)), "password1"))
	_, err = a.TwoStepOn(ctx, owner, other.Secret, app.TOTPCode(os, time.Now()), "password1")
	noErr(t, err)
	var now []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id=$1`, owner.ID).Scan(&now))
	if string(now) == string(sealed) {
		t.Fatal("the app did not change after turning off and on")
	}
}

// limitedStaff is a cashier of the store who works on these brands only.
func limitedStaff(t *testing.T, s *store, brands ...int64) *app.User {
	t.Helper()
	ctx, a := context.Background(), testApp
	name := uniq("desk")
	id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "前台", Role: "cashier"})
	noErr(t, err)
	noErr(t, a.SetStaffBrands(ctx, s.branchID, id, userByLogin(t, s.ownerName), brands))
	return userByLogin(t, name)
}

// brandOrder is a customer's delivery order from one of the store's brands.
func (b *brandStore) brandOrder(t *testing.T, phone string, brand int64, platformCoupons ...int64) *app.Order {
	t.Helper()
	ctx := context.Background()
	// the brand is the one whose page the customer orders on
	slug := b.slug
	if brand != b.main {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, brand).Scan(&slug))
	}
	in := app.QuoteInput{ServiceType: "delivery", ZoneID: &b.zoneID,
		Items: []app.QuoteLineInput{{ItemID: b.pork, Qty: 1}, {ItemID: b.rice, Qty: 1}}}
	if len(platformCoupons) > 0 {
		in.CouponIDs = &platformCoupons
	}
	q, err := testApp.CreateQuote(ctx, slug, in, phone)
	noErr(t, err)
	p, err := testApp.PlaceOrder(ctx, slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "1 Main St"})
	noErr(t, err)
	o, err := testApp.OrderByToken(ctx, p.AccessToken)
	noErr(t, err)
	return o
}

// H02: the conversation is one per customer and store (MULTI_BRAND_DESIGN
// §16.6). Who works on a brand opens it when the customer has had dealings
// with that brand — not only when they wrote to it last — and sees the
// orders of their brands only.
func TestReviewChatByDealings(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	third, err := a.CreateBrand(ctx, b.branchID, b.staff, app.BrandInput{Name: "第三家", Code: brandCode("TD"), Delivery: true})
	noErr(t, err)
	cid, phone := customer(t)
	hOrder := b.brandOrder(t, phone, b.hcd)
	mOrder := b.brandOrder(t, phone, b.main)
	// the customer writes from the main brand's page: the conversation is the main brand's
	_, err = a.ChatSend(ctx, fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", b.branchID), nil,
		app.ChatSendIn{Text: "在吗", ClientID: uniq("h02"), Brand: b.main})
	noErr(t, err)
	for _, c := range []struct {
		brands []int64
		want   bool
	}{{[]int64{b.main}, true}, {[]int64{b.hcd}, true}, {[]int64{third.ID}, false}, {[]int64{}, false}} {
		in, err := a.ChatInBrands(ctx, b.branchID, cid, c.brands)
		noErr(t, err)
		if in != c.want {
			t.Fatalf("H02 brands %v: %v, want %v", c.brands, in, c.want)
		}
	}
	// 好吃党's desk: its own order only, and it is the open one
	sc, err := a.StoreChatWith(ctx, b.branchID, cid, []int64{b.hcd})
	noErr(t, err)
	if sc.Total != 1 || len(sc.Orders) != 1 || sc.Orders[0].ID != hOrder.ID || sc.Order == nil || sc.Order.ID != hOrder.ID {
		t.Fatalf("H02 好吃党's view: total %d, orders %+v, open %+v", sc.Total, sc.Orders, sc.Order)
	}
	sc, err = a.StoreChatWith(ctx, b.branchID, cid, nil)
	noErr(t, err)
	if sc.Total != 2 || len(sc.Orders) != 2 || sc.Order == nil || sc.Order.ID != mOrder.ID {
		t.Fatalf("H02 the whole store's view: total %d, open %+v", sc.Total, sc.Order)
	}
	list, _, err := a.StoreChats(ctx, b.branchID, app.ChatFilter{Brands: []int64{b.hcd}})
	noErr(t, err)
	found := false
	for _, th := range list {
		if th.CustomerID == cid {
			found = true
			if th.Order == nil || th.Order.ID != hOrder.ID {
				t.Fatalf("H02 好吃党's list shows the open order %+v", th.Order)
			}
		}
	}
	if !found {
		t.Fatal("H02 好吃党's list leaves out a customer of 好吃党")
	}
	list, _, err = a.StoreChats(ctx, b.branchID, app.ChatFilter{Brands: []int64{third.ID}})
	noErr(t, err)
	for _, th := range list {
		if th.CustomerID == cid {
			t.Fatal("H02 a brand the customer never dealt with lists them")
		}
	}

	// M06: the conversation's pictures by the same rule
	tok, err := a.AddChatImage(ctx, "customer", b.branchID, cid, app.Upload{Data: realJPEG(t, 20, 20),
		By: app.UploadActor{Type: "customer", ID: cid}})
	noErr(t, err)
	hDesk, tDesk := limitedStaff(t, b.store, b.hcd), limitedStaff(t, b.store, third.ID)
	_, err = a.ChatImageFor(ctx, tok, app.FileViewer{Staff: hDesk}, false)
	noErr(t, err)
	_, err = a.ChatImageFor(ctx, tok, app.FileViewer{Staff: tDesk}, false)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.ChatImageFor(ctx, tok, app.FileViewer{Staff: userByLogin(t, b.ownerName)}, false)
	noErr(t, err)

	for _, o := range []*app.Order{hOrder, mOrder} {
		_, err := a.Reject(ctx, o.ID, o.Version, "测试", app.Actor{Type: "system"})
		noErr(t, err)
	}
}

// M05: who works on some brands sees their brands' part of the platform's
// statements, and their brands' orders behind it; not the whole store's
// amount or its transfer.
func TestReviewStatementByBrand(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	lastMonth := "date_trunc('month', now() AT TIME ZONE 'Asia/Manila') AT TIME ZONE 'Asia/Manila' - interval '5 days'"
	done := func(o *app.Order) {
		_, err := a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status='delivered',
			completed_at=`+lastMonth+`, created_at=LEAST(created_at, `+lastMonth+`) WHERE id=$1`, o.ID)
		noErr(t, err)
	}
	pm := b.give(t, cust, app.CouponPlatformFree, 800, 0, 30)
	ph := b.give(t, cust, app.CouponPlatformFree, 300, 0, 30)
	om := b.brandOrder(t, phone, b.main, pm)
	oh := b.brandOrder(t, phone, b.hcd, ph)
	if om.Totals.PlatformSubsidy != 800 || oh.Totals.PlatformSubsidy != 300 {
		t.Fatalf("M05 the coupons: %d %d", om.Totals.PlatformSubsidy, oh.Totals.PlatformSubsidy)
	}
	done(om)
	done(oh)
	_, err := a.MakeSettlements(ctx)
	noErr(t, err)
	today := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	whole, err := a.BillSummary(ctx, b.branchID, nil, today, today)
	noErr(t, err)
	if len(whole.Settlements) != 1 || whole.Settlements[0].Orders != 2 || whole.Settlements[0].Amount != 1100 || whole.Settlements[0].Part {
		t.Fatalf("M05 the store's statement: %+v", whole.Settlements)
	}
	st := whole.Settlements[0]
	// the platform transfers it out of the merchant's balance
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, b.branchID).Scan(&mid))
	_, err = a.WithdrawMerchantBalance(ctx, adminActor(t), mid, app.MBWithdrawInput{Currency: "PHP", Kind: app.MBPayout, Amount: 1100,
		PaidOn: time.Now().Format("2006-01-02"), TransferRef: "BDO-777"}, uniq("paid"))
	noErr(t, err)
	if len(whole.Balances) != 1 || whole.Balances[0].Balance != 1100 {
		t.Fatalf("M05 the merchant's balance before the transfer: %+v", whole.Balances)
	}
	part, err := a.BillSummary(ctx, b.branchID, []int64{b.hcd}, today, today)
	noErr(t, err)
	if len(part.Settlements) != 1 || part.Settlements[0].Orders != 1 || part.Settlements[0].Amount != 300 ||
		!part.Settlements[0].Part || part.Balances != nil || part.Withdrawals != nil {
		t.Fatalf("M05 好吃党's part: %+v", part.Settlements)
	}
	behind, err := a.SettlementOrders(ctx, b.branchID, st.ID, []int64{b.hcd})
	noErr(t, err)
	if len(behind) != 1 || behind[0].ID != oh.ID || behind[0].PlatformFree != 300 {
		t.Fatalf("M05 好吃党's orders behind it: %+v", behind)
	}
	behind, err = a.SettlementOrders(ctx, b.branchID, st.ID, nil)
	noErr(t, err)
	if len(behind) != 2 {
		t.Fatalf("M05 the store's orders behind it: %+v", behind)
	}
	none, err := a.BillSummary(ctx, b.branchID, []int64{}, today, today)
	noErr(t, err)
	if len(none.Settlements) != 0 {
		t.Fatalf("M05 no brand, no statement: %+v", none.Settlements)
	}
	whole, err = a.BillSummary(ctx, b.branchID, nil, today, today)
	noErr(t, err)
	if whole.Settlements[0].Amount != 1100 || len(whole.Balances) != 1 || whole.Balances[0].Balance != 0 || len(whole.Withdrawals) != 1 ||
		whole.Withdrawals[0].TransferRef != "BDO-777" {
		t.Fatalf("M05 the owner's statement and the transfer: %+v, %+v", whole.Settlements[0], whole.Withdrawals)
	}
}

// M19: the store's ledger of a person is of its own people: someone who
// works or worked here, or had money or requests here. Anyone else's name is
// not found.
func TestReviewLedgerOfOwnPeople(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	l, err := a.StaffLedgerPerson(ctx, f.owner, f.s.branchID, f.linID, now)
	noErr(t, err)
	if l.Name != "小林" {
		t.Fatalf("M19 小林: %+v", l)
	}
	other := newStore(t, true)
	stranger := userByLogin(t, other.ownerName)
	_, err = a.StaffLedgerPerson(ctx, f.owner, f.s.branchID, stranger.ID, now)
	wantCode(t, err, "NOT_FOUND")
}

// M21: the order desk suggests other customers' deliveries of the brand as
// places only: their door number and their note stay theirs. The phone's own
// addresses keep theirs; another brand's deliveries are not suggested.
func TestReviewDeskSuggestsPlacesOnly(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	place := func(brand int64, phone, unit, note string) {
		_, err := a.PlaceStaffOrder(ctx, b.branchID, b.staff, uniq("k"), app.StaffOrderInput{
			BrandID: brand, Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "88 Ayala Avenue Makati",
				AddressUnit: unit, AddressNote: note},
			ServiceType: "delivery", ZoneID: &b.zoneID, Accept: true,
			Items: []app.StaffLine{{ItemID: b.rice, Qty: 2}},
		})
		noErr(t, err)
	}
	place(b.main, "+639450001111", "Unit 1203", "门口密码 4455")
	place(b.hcd, "+639450002222", "Unit 9901", "交给保安")
	hints, err := a.SuggestAddresses(ctx, app.AddressAsk{Staff: true, BranchID: b.branchID, BrandID: b.main, Q: "88 Ayala",
		Phone: "+639450003333"})
	noErr(t, err)
	seen := 0
	for _, h := range hints {
		if h.Kind == "store" {
			seen++
			if h.Unit != "" || h.Note != "" {
				t.Fatalf("M21 someone else's door and note: %+v", h)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("M21 the brand's deliveries suggested: %d in %+v", seen, hints)
	}
	own, err := a.SuggestAddresses(ctx, app.AddressAsk{Staff: true, BranchID: b.branchID, BrandID: b.main, Q: "88 Ayala",
		Phone: "+639450001111"})
	noErr(t, err)
	if len(own) == 0 || own[0].Kind != "mine" || own[0].Unit != "Unit 1203" || own[0].Note != "门口密码 4455" {
		t.Fatalf("M21 the phone's own address: %+v", own)
	}
}
