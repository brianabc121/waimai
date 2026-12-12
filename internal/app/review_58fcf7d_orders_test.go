package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/jackc/pgx/v5"
)

// review 58fcf7d M11: numbers waiting in a group the manager took out go to
// the group that now takes their party size; left behind, nobody could call
// them.
func TestReviewRetiredGroupKeepsItsNumbers(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	for _, seats := range []int{2, 4, 6} {
		_, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: uniq("T"), Active: true, Seats: seats})
		noErr(t, err)
	}
	set, err := a.QueueSettings(ctx, s.branchID)
	noErr(t, err)
	set.Restaurant = true
	_, err = a.SaveQueueSettings(ctx, s.branchID, set, s.staff)
	noErr(t, err)
	d, err := a.QueueDesk(ctx, s.branchID)
	noErr(t, err)
	if len(d.Groups) != 3 || d.Groups[2].MinPeople != 5 {
		t.Fatalf("groups: %+v", d.Groups)
	}
	six, err := a.TakeTicket(ctx, s.branchID, app.TakeTicketInput{People: 6, Source: "staff"}, s.staff)
	noErr(t, err)
	// the big tables' group goes; the middle one now takes up to 8
	g, err := a.SaveQueueGroups(ctx, s.branchID, []app.QueueGroupInput{
		{ID: d.Groups[0].ID, Letter: "A", MinPeople: 1, MaxPeople: 2},
		{ID: d.Groups[1].ID, Letter: "B", MinPeople: 3, MaxPeople: 8}}, s.staff)
	noErr(t, err)
	d, err = a.QueueDesk(ctx, s.branchID)
	noErr(t, err)
	for _, tk := range d.Tickets {
		if tk.ID == six.ID && (tk.GroupID != g[1].ID || tk.Position != 1) {
			t.Fatalf("the number of the group taken out: group %d (want %d), place %d", tk.GroupID, g[1].ID, tk.Position)
		}
	}
	_, err = a.CallTicket(ctx, s.branchID, six.ID, app.QueueAction{}, s.staff)
	noErr(t, err)
}

// review 58fcf7d M12: saving the queue settings keeps "pause" as the queue
// page's button left it.
func TestReviewQueueSettingsKeepPause(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	set, err := a.QueueSettings(ctx, s.branchID)
	noErr(t, err)
	set.Restaurant = true
	_, err = a.SaveQueueSettings(ctx, s.branchID, set, s.staff)
	noErr(t, err)
	page, err := a.QueueSettings(ctx, s.branchID) // the manager's settings page, open
	noErr(t, err)
	_, err = a.SetQueuePaused(ctx, s.branchID, true, s.staff) // the desk pauses
	noErr(t, err)
	page.DineMinutes = 70
	_, err = a.SaveQueueSettings(ctx, s.branchID, page, s.staff)
	noErr(t, err)
	now, err := a.QueueSettings(ctx, s.branchID)
	noErr(t, err)
	if !now.Paused || now.DineMinutes != 70 {
		t.Fatalf("after the settings were saved: paused %v, dine %d", now.Paused, now.DineMinutes)
	}
}

// review 58fcf7d M13: "upload finished" sent again while the first is still
// at it, or after a first that placed the file but stopped before saying so,
// answers the same instead of "the file has not arrived".
func TestReviewUploadFinishedTwice(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	pic := realJPEG(t, 40, 30)
	useMem(t)
	tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if code := put(t, tk, "image/jpeg", pic); code/100 != 2 {
		t.Fatalf("upload refused: %d", code)
	}
	const n = 4
	urls, errs := make([]string, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); urls[i], errs[i] = a.CompleteUpload(ctx, staff, tk.Token) }()
	}
	wg.Wait()
	for i := range n {
		noErr(t, errs[i])
		if urls[i] != "/api/v1/images/"+tk.Token {
			t.Fatalf("answer %d: %q", i, urls[i])
		}
	}
	// placed, then stopped before it was written down
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET state='pending', confirmed_at=NULL WHERE token=$1`, tk.Token)
	noErr(t, err)
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	noErr(t, err)
	if uploadState(t, tk.Token) != "ready" {
		t.Fatal("not ready after the file was found in place")
	}
}

// review 58fcf7d M18: the mall's places list a city only when the mall
// shows a store there: a self-opened store not ready yet does not count.
func TestReviewMallRegionsByMallRule(t *testing.T) {
	a, ctx := need(t), context.Background()
	out := signup(t, signupInput(signupPhone()))
	city := uniq("City")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET city=$2, country_code='PH', country='Philippines', lat=14.6, lng=121.0,
		opened_at=now(), mall_listed=true, mall_hidden=false, delivery_enabled=true WHERE id=$1`, out.BranchID, city)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET status='active' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, out.BranchID)
	noErr(t, err)
	rs, err := a.MallRegions(ctx)
	noErr(t, err)
	for _, c := range rs {
		for _, x := range c.Cities {
			if x.City == city {
				t.Fatalf("a city with no store the mall shows: %+v", x)
			}
		}
	}
}

// L13: only a balance going below zero is "not enough balance"; any other
// rule of the books broken is a fault and is not passed off as one.
func TestReviewOnlyShortIsCreditShort(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	var cur string
	noErr(t, a.DB.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, s.branchID).Scan(&cur))
	var credit, sales int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT wallet_account_id('store_credit', $1, $2, $3), wallet_account_id('store_sales', $1, NULL, $3)`,
		s.branchID, cust, cur).Scan(&credit, &sales))

	// the customer holds nothing: spending 100 from it is short
	err := a.PostTestJournal(ctx, "spend", s.branchID, cur, credit, sales, 100)
	wantCode(t, err, "CREDIT_SHORT")

	// a journal of a store's kind with no store breaks another rule
	err = a.PostTestJournal(ctx, "spend", 0, cur, sales, credit, 100)
	var ae *app.Error
	if err == nil || (errors.As(err, &ae) && ae.Code == "CREDIT_SHORT") {
		t.Fatalf("a journal without its store: want a fault, got %v", err)
	}
	walletClean(t)
}

// L12: a refund's record keeps who made it, when and why; only a revoke
// changes how it was paid.
func TestReviewRefundKeepsWhoAndWhen(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	rq, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了",
		ToCredit: true, Consent: "in_person", Amount: i64(2000)}, s.staff)
	noErr(t, err)
	for _, set := range []string{
		`created_at = created_at - interval '1 day'`, `refunded_by = NULL`, `approved_by = refunded_by`,
		`reason = 'x'`, `reason_kind = 'customer'`, `consent = 'chat'`,
		`pay_type = 'cash'`, `method = '现金'`, `revoked_at = now()`, `revoked_by = refunded_by`,
	} {
		_, err := a.DB.Exec(ctx, `UPDATE order_refunds SET `+set+` WHERE id=$1`, rq.RefundID)
		if err == nil {
			t.Fatalf("a refund let %s through", set)
		}
	}
	// a revoke still changes it
	noErr(t, a.RevokeCreditRefund(ctx, rq.RefundID, "", s.staff))
	var pay string
	noErr(t, a.DB.QueryRow(ctx, `SELECT pay_type FROM order_refunds WHERE id=$1`, rq.RefundID).Scan(&pay))
	if pay != "cash" {
		t.Fatalf("after the revoke the refund was paid %q", pay)
	}
	checked(t, "L12 refund revoked", o.ID)
	walletClean(t)
}

// L10: a journal that committed after the last hourly check had read
// max(id) has an id below that mark; the next check still reads it.
func TestReviewWalletCheckRereadsLateJournals(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	s.topupByCode(t, cust, s.big)
	prin := acctID(t, s.branchID, "stored_principal", cust)
	var late, topJ, topP int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_postings WHERE account_id=$1 AND seq=1`, prin).Scan(&late))
	noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM wallet_journals`).Scan(&topJ))
	noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM wallet_postings`).Scan(&topP))
	// the check before the last stopped before the late posting; the last
	// one's mark is past it although it never saw it
	_, err := a.DB.Exec(ctx, `DELETE FROM wallet_check_runs`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO wallet_check_runs (ran_at, problems, full_check, last_journal_id, last_posting_id, digest, warnings)
		VALUES (now() - interval '3 hours', '[]', true, 0, $1, '', '[]'), (now() - interval '2 hours', '[]', false, $2, $3, '', '[]')`,
		late-1, topJ, topP)
	noErr(t, err)
	tamper(t, `UPDATE wallet_postings SET amount = amount + 1 WHERE id=$1`, late)
	defer func() {
		tamper(t, `UPDATE wallet_postings SET amount = amount - 1 WHERE id=$1`, late)
		_, _ = a.DB.Exec(ctx, `DELETE FROM wallet_check_runs`)
	}()
	n, err := a.WalletCheckDue(ctx)
	noErr(t, err)
	if n == 0 {
		t.Fatal("the hourly check did not read the posting committed after the last mark")
	}
}

// L11: one worker checks at a time; another finds the check under way and
// leaves it.
func TestReviewWalletCheckOneAtATime(t *testing.T) {
	ctx, a := context.Background(), need(t)
	_, err := a.DB.Exec(ctx, `DELETE FROM wallet_check_runs`)
	noErr(t, err)
	defer func() { _, _ = a.DB.Exec(ctx, `DELETE FROM wallet_check_runs`) }()
	runs := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_check_runs`).Scan(&n))
		return
	}
	other, err := a.DB.Acquire(ctx)
	noErr(t, err)
	defer other.Release()
	_, err = other.Exec(ctx, `SELECT pg_advisory_lock(hashtext('wallet_check'))`)
	noErr(t, err)
	_, err = a.WalletCheckDue(ctx)
	noErr(t, err)
	if r := runs(); r != 0 {
		t.Fatalf("checked while another worker was checking: %d runs", r)
	}
	_, err = other.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('wallet_check'))`)
	noErr(t, err)
	_, err = a.WalletCheckDue(ctx)
	noErr(t, err)
	if r := runs(); r != 1 {
		t.Fatalf("after the other worker: %d runs", r)
	}
}

// L14: % and _ typed into a search match themselves, not anything.
func TestReviewSearchTakesWildcardsLiterally(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	rows := func(p string) int {
		l, err := a.WalletLedger(ctx, app.LedgerFilter{BranchID: s.branchID, Phone: p})
		noErr(t, err)
		return len(l.Rows)
	}
	if n := rows(phone[len(phone)-4:]); n == 0 {
		t.Fatal("the phone's last digits found nothing")
	}
	if n := rows("_"); n != 0 {
		t.Fatalf("a phone ending in _ found %d rows", n)
	}
	tok := uniq("trash")
	_, err := a.DB.Exec(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, direct, state, trashed_at)
		VALUES ($1, 'media', 'public', 'trash/p/' || $1 || '.jpg', 'image/jpeg', 1, $2, 'staff', true, 'trashed', now())`, tok, s.branchID)
	noErr(t, err)
	defer func() { _, _ = a.DB.Exec(ctx, `DELETE FROM uploads WHERE token=$1`, tok) }()
	if _, total, err := a.AdminStorageTrash(ctx, tok, 1); err != nil || total != 1 {
		t.Fatalf("the trash search by key: %d, %v", total, err)
	}
	_, total, err := a.AdminStorageTrash(ctx, "%", 1)
	noErr(t, err)
	if total != 0 {
		t.Fatalf("a %% in the trash search found %d files", total)
	}
}

// L16: two devices counting a shift for the first time at once: one count
// is kept, the other is told the shift was counted.
func TestReviewShiftCountedTwiceAtOnce(t *testing.T) {
	s := newShiftStory(t, threeShifts)
	ctx, a := context.Background(), testApp
	r, err := a.ShiftDay(ctx, s.branchID, nil, s.day)
	noErr(t, err)
	early := r.Shifts[0].ID
	// a count not yet committed holds both back at the same point: each has
	// found no count and is writing its own
	hold, err := a.DB.Begin(ctx)
	noErr(t, err)
	_, err = hold.Exec(ctx, `INSERT INTO cash_counts (branch_id, day, shift_def_id, expected, counted, note)
		VALUES ($1, $2::date, $3, 0, 0, '')`, s.branchID, s.day, early)
	noErr(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.SaveShiftCount(ctx, s.branchID, s.day, early, int64(8000+i), "", false, s.staff)
		}()
	}
	time.Sleep(time.Second)
	noErr(t, hold.Rollback(ctx))
	wg.Wait()
	ok, counted := 0, 0
	for _, err := range errs {
		var ae *app.Error
		switch {
		case err == nil:
			ok++
		case errors.As(err, &ae) && ae.Code == "SHIFT_COUNTED":
			counted++
		default:
			t.Fatalf("a count at the same time failed: %v", err)
		}
	}
	if ok != 1 || counted != 1 {
		t.Fatalf("%d kept, %d told it was counted", ok, counted)
	}
}

// L18: a dish brought back from the archive does not share its code with a
// dish on sale.
func TestReviewRestoredDishKeepsCodesApart(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT category_id FROM menu_items WHERE id=$1`, s.tea).Scan(&cat))
	mk := func(name string) int64 {
		id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: name, Price: 1000, Code: "a1", Published: true,
			DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
		return id
	}
	yes, no := true, false
	old := mk("old")
	noErr(t, a.PatchItem(ctx, s.branchID, old, app.ItemPatch{Archived: &yes}, app.Actor{Type: "system"}))
	mk("new")
	wantCode(t, a.PatchItem(ctx, s.branchID, old, app.ItemPatch{Archived: &no}, app.Actor{Type: "system"}), "CODE_TAKEN")
	// without a code it comes back
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{Archived: &yes}, app.Actor{Type: "system"}))
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{Archived: &no}, app.Actor{Type: "system"}))
}

// L20: a sheet that says a dish needs no making takes it off its station
// too, as the dish form does; the kitchen would still show it otherwise.
func TestReviewImportNoPrepLeavesStation(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	st, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "炉灶", Active: true})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET station_id=$2 WHERE id=$1`, s.tea, st)
	noErr(t, err)
	m := runImport(t, s.branchID, sheet(t, [][]any{{"分类 *", "菜名 *", "价格（PHP） *", "需要制作"}, {"C", "tea", 69, "否"}}))
	_, err = a.ApplyMenuImport(ctx, s.branchID, m.ID, app.Actor{Type: "staff"})
	noErr(t, err)
	tea := itemsByName(t, s.branchID)["tea"]
	if tea.NeedsPrep || tea.StationID != nil {
		t.Fatalf("tea after the sheet: needs prep %v, station %v", tea.NeedsPrep, tea.StationID)
	}
}

// L21: a message about an order names the brand it was ordered from.
func TestReviewOrderMessageNamesTheBrand(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	o := b.staffOrder(t, b.hcd, 1).Order
	_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cust)
	noErr(t, err)
	noErr(t, a.TellOrderDelivered(ctx, o.ID))
	msgs, _, err := a.MyMessages(ctx, cust, 0)
	noErr(t, err)
	if len(msgs) == 0 || msgs[0].Args["store"] != "好吃党" || !strings.HasPrefix(msgs[0].Body, "好吃党 · ") {
		t.Fatalf("the message: %+v", msgs)
	}
}

// L22: "most ordered" at the table counts what guests ordered, not what came
// free with it.
func TestReviewDineTopLeavesGiftsOut(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "dine_in")
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	tbl, _ := s.table(t, "G1")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 2}), s.staff)
	noErr(t, err)
	if giftQty(bill.Order) != 2 {
		t.Fatalf("gifts: %+v", bill.Order.Items)
	}
	top, err := a.DineTop(ctx, s.branchID)
	noErr(t, err)
	if len(top) != 1 || top[0] != s.tea {
		t.Fatalf("most ordered: %v (tea %d, water %d)", top, s.tea, s.water)
	}
}

// L23: editing a platform without saying where it goes keeps its place.
func TestReviewPlatformKeepsItsPlace(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	in := app.PlatformInput{Name: "PlaceEats", Prefix: fmt.Sprintf("P%d", time.Now().UnixNano()%1e8), Countries: []string{"PH"},
		Color: "#123456", Active: true}
	id, err := a.SavePlatform(ctx, admin, 0, in)
	noErr(t, err)
	sort := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT sort FROM delivery_platforms WHERE id=$1`, id).Scan(&n))
		return
	}
	was := sort()
	if was == 0 {
		t.Fatal("a new platform goes last, not first")
	}
	in.Color = "#654321"
	_, err = a.SavePlatform(ctx, admin, id, in)
	noErr(t, err)
	if got := sort(); got != was {
		t.Fatalf("after an edit: place %d, was %d", got, was)
	}
	in.Sort = 1
	_, err = a.SavePlatform(ctx, admin, id, in)
	noErr(t, err)
	if got := sort(); got != 1 {
		t.Fatalf("moved to 1: %d", got)
	}
	_, _ = a.DB.Exec(ctx, `UPDATE delivery_platforms SET active=false WHERE id=$1`, id)
}

// L29: a category chosen twice in the marketplace listing is taken once.
func TestReviewMallCategoryChosenTwice(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM store_categories WHERE active ORDER BY id LIMIT 1`).Scan(&cat))
	l, err := a.SaveMallListing(ctx, s.branchID, app.MallListingInput{Listed: true, CategoryIDs: []int64{cat, cat}})
	noErr(t, err)
	if len(l.CategoryIDs) != 1 || l.CategoryIDs[0] != cat {
		t.Fatalf("categories: %v", l.CategoryIDs)
	}
}

// L30: a picture for something that is not there is refused before it is
// kept: nothing is left in the object store.
func TestReviewNoFileKeptForNothing(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	useMem(t)
	files := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM uploads WHERE kind IN ('poster', 'banner')`).Scan(&n))
		return
	}
	was := files()
	_, err := a.SetMediaPoster(ctx, s.branchID, 99999999, app.Upload{Data: realJPEG(t, 20, 20)})
	wantCode(t, err, "NOT_FOUND")
	err = a.AdminSetBannerImage(ctx, adminActor(t), 99999999, &app.Upload{Data: realJPEG(t, 20, 20)})
	wantCode(t, err, "NOT_FOUND")
	if n := files(); n != was {
		t.Fatalf("%d files kept for nothing", n-was)
	}
}

// L32: copying the roles' permissions to several stores changes all of them
// or none.
func TestReviewCopyPermsAllOrNone(t *testing.T) {
	s1, s2 := newStore(t, true), newStore(t, true)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s1.branchID)
	src, err := a.RolePerms(ctx, s1.branchID)
	noErr(t, err)
	before, err := a.RolePerms(ctx, s2.branchID)
	noErr(t, err)
	_, err = a.SaveRolePerms(ctx, owner.ID, s1.branchID, app.RolePermsInput{Cashier: []string{}, Manager: src.Manager})
	noErr(t, err)
	gone := int64(99999999) // a store the copy fails at
	u := &app.User{ID: owner.ID, Roles: []app.BranchRole{{BranchID: s1.branchID, Role: "owner"},
		{BranchID: s2.branchID, Role: "owner"}, {BranchID: gone, Role: "owner"}}}
	if err := a.CopyRolePerms(ctx, u, s1.branchID, []int64{s2.branchID, gone}); err == nil {
		t.Fatal("copied to a store that is not there")
	}
	after, err := a.RolePerms(ctx, s2.branchID)
	noErr(t, err)
	if !slices.Equal(after.Cashier, before.Cashier) {
		t.Fatalf("half copied: cashier %v, was %v", after.Cashier, before.Cashier)
	}
	noErr(t, a.CopyRolePerms(ctx, u, s1.branchID, []int64{s2.branchID}))
	want, err := a.RolePerms(ctx, s1.branchID)
	noErr(t, err)
	after, err = a.RolePerms(ctx, s2.branchID)
	noErr(t, err)
	if !slices.Equal(after.Cashier, want.Cashier) || slices.Equal(after.Cashier, before.Cashier) {
		t.Fatalf("copied: cashier %v, want %v", after.Cashier, want.Cashier)
	}
}

// sendsFail makes every message this system sends by itself fail, until undone.
func sendsFail() (undo func()) {
	old := testApp.SendTap
	testApp.SendTap = func(_, _, _, _, _ string, _ func() error) error { return errors.New("not sent") }
	return func() { testApp.SendTap = old }
}

// L45: a membership reminder that could not be sent is sent on a later
// round, not marked as sent.
func TestReviewMembershipReminderTriedAgain(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `INSERT INTO branch_memberships (branch_id, kind, starts_at, ends_at)
		VALUES ($1, 'trial', now() - interval '1 day', now() + interval '6 days')`, s.branchID)
	noErr(t, err)
	marks := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM membership_reminders WHERE branch_id=$1`, s.branchID).Scan(&n))
		return
	}
	undo := sendsFail()
	_, err = a.RemindMemberships(ctx)
	undo()
	noErr(t, err)
	if n := marks(); n != 0 {
		t.Fatalf("a reminder not sent is marked sent: %d", n)
	}
	l := watchSends(t)
	_, err = a.RemindMemberships(ctx)
	noErr(t, err)
	if n := marks(); n != 1 || len(l.sent) == 0 {
		t.Fatalf("the next round: %d marks, sent %v", n, l.sent)
	}
}

// L46: one coupon reminder that cannot be written leaves the round's
// coupons unmarked, to be reminded the next time, instead of the ones
// after it never being told.
func TestReviewCouponRemindersAllOrNone(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	good, _ := customer(t)
	bad, _ := customer(t)
	c1 := s.give(t, good, app.CouponStoreFree, 1000, 0, 2)
	c2 := s.give(t, bad, app.CouponStoreFree, 1000, 0, 2)
	_, err := a.DB.Exec(ctx, `UPDATE customer_coupons SET issued_at = now() - interval '2 days' WHERE id = ANY($1)`, []int64{c1, c2})
	noErr(t, err)
	// the message to one customer is refused
	drop := refuseInserts(t, "customer_messages", fmt.Sprintf("NEW.customer_id = %d", bad))
	_, err = a.RemindExpiringCoupons(ctx)
	if err == nil {
		t.Fatal("a refused message went unnoticed")
	}
	reminded := func(id int64) (r bool) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT reminded_at IS NOT NULL FROM customer_coupons WHERE id=$1`, id).Scan(&r))
		return
	}
	if reminded(c1) || reminded(c2) {
		t.Fatalf("marked without a message: %v %v", reminded(c1), reminded(c2))
	}
	drop()
	_, err = a.RemindExpiringCoupons(ctx)
	noErr(t, err)
	if !reminded(c1) || !reminded(c2) {
		t.Fatal("the next round did not remind them")
	}
}

// refuseInserts makes the database refuse new rows of table that match
// when (SQL on NEW) until the returned function is called.
func refuseInserts(t *testing.T, table, when string) func() {
	t.Helper()
	ctx := context.Background()
	fn := fmt.Sprintf("refuse_%d", time.Now().UnixNano())
	_, err := testApp.DB.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF %[3]s THEN RAISE EXCEPTION 'refused'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER %[1]s BEFORE INSERT ON %[2]s FOR EACH ROW EXECUTE FUNCTION %[1]s()`, fn, table, when))
	noErr(t, err)
	done := false
	stop := func() {
		if !done {
			done = true
			_, err := testApp.DB.Exec(ctx, fmt.Sprintf(`DROP TRIGGER %[1]s ON %[2]s; DROP FUNCTION %[1]s()`, fn, table))
			noErr(t, err)
		}
	}
	t.Cleanup(stop)
	return stop
}

// L47: a job's "3 days left" note that could not be queued is tried again
// on the next round.
func TestReviewJobReminderTriedAgain(t *testing.T) {
	s := hiringStore(t, newHirePlace(), uniq("city"))
	ctx, a := context.Background(), testApp
	job := postJob(t, s, waiterJob())
	_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', phase='open', reminded_at=NULL,
		expires_at = now() + interval '2 days' WHERE id=$1`, job.ID)
	noErr(t, err)
	reminded := func() (r bool) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT reminded_at IS NOT NULL FROM hire_posts WHERE id=$1`, job.ID).Scan(&r))
		return
	}
	stop := refuseInserts(t, "jobs", "NEW.kind = 'community_store_note'")
	if _, err := a.HireSweep(ctx); err == nil {
		t.Fatal("a note that could not be queued went unnoticed")
	}
	if reminded() {
		t.Fatal("marked reminded without its note")
	}
	stop()
	_, err = a.HireSweep(ctx)
	noErr(t, err)
	if !reminded() {
		t.Fatal("the next round did not remind it")
	}
}

// L48: a picture read again counts toward the day's readings when a new
// picture is added, as it does when one is tried again.
func TestReviewVisionLimitCountsRetries(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{}})
	id, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), s.staff)
	noErr(t, err)
	// 59 pictures today, one of them read three times: 61 readings of 60
	_, err = a.DB.Exec(ctx, `INSERT INTO menu_import_images (import_id, branch_id, seq, filename, media_type, sha256, status, attempts)
		SELECT $1, $2, n, 'f', 'image/jpeg', 'r' || n, 'done', CASE WHEN n = 1 THEN 3 ELSE 1 END FROM generate_series(1, 59) n`, id, s.branchID)
	noErr(t, err)
	st, err := a.ImageImportStatus(ctx, app.StoreImports(s.branchID))
	noErr(t, err)
	if st.Used != 61 {
		t.Fatalf("used: %d", st.Used)
	}
	id2, err := a.CreateImageImport(ctx, app.StoreImports(s.branchID), s.staff)
	noErr(t, err)
	_, err = a.AddImportImage(ctx, app.StoreImports(s.branchID), id2, "x.jpg", picture(t, 91))
	wantCode(t, err, "VISION_LIMIT")
}

// L50: a question of the assistant changed or taken away through the
// questions list is on the knowledge's page too, with who did it.
func TestReviewFAQChangesKept(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	f, err := a.SaveAssistFAQ(ctx, s.branchID, owner.ID, app.AssistFAQ{Question: "几点关门？", Answer: "晚上十点"})
	noErr(t, err)
	f.Answer = "晚上十一点"
	_, err = a.SaveAssistFAQ(ctx, s.branchID, owner.ID, *f)
	noErr(t, err)
	noErr(t, a.DeleteAssistFAQ(ctx, s.branchID, owner.ID, f.ID))
	rows, err := a.DB.Query(ctx, `SELECT kind || ':' || answer || ':' || COALESCE(actor_id, 0) FROM assist_learn_events
		WHERE branch_id=$1 AND item_id=$2 ORDER BY id`, s.branchID, f.ID)
	noErr(t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	noErr(t, err)
	by := fmt.Sprint(owner.ID)
	want := []string{"added:晚上十点:" + by, "edited:晚上十一点:" + by, "deleted:晚上十一点:" + by}
	if !slices.Equal(got, want) {
		t.Fatalf("the knowledge's page: %v", got)
	}
}

// L51: a long conversation on the assistant's test page shows its last 30
// messages, oldest first, not its first 30.
func TestReviewDebugCaseShowsTheLatest(t *testing.T) {
	ctx, a := context.Background(), need(t)
	cust, _ := customer(t)
	var thread, cs int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO support_threads (party, customer_id, msg_count) VALUES ($1,$2,40) RETURNING id`,
		app.CustomerParty(cust), cust).Scan(&thread))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO assist_cases (kind, thread_id, status) VALUES ('support', $1, 'done') RETURNING id`,
		thread).Scan(&cs))
	_, err := a.DB.Exec(ctx, `INSERT INTO support_messages (thread_id, sender, kind, body, im_msg_id, assist_case_id)
		SELECT $1, 'customer', 'text', 'm' || n, $3 || n, $2 FROM generate_series(1, 40) n`, thread, cs, uniq("im"))
	noErr(t, err)
	msgs, err := a.AdminDebugCase(ctx, cs)
	noErr(t, err)
	if len(msgs) != 30 || msgs[0].Text != "m11" || msgs[29].Text != "m40" {
		t.Fatalf("%d messages, %q … %q", len(msgs), msgs[0].Text, msgs[len(msgs)-1].Text)
	}
}

// L52: adding tags to many stickers keeps to the same 20 as editing one,
// and a tag it already has does not count twice.
func TestReviewBulkTagsKeepTheLimit(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	tags := func(from, n int) []string {
		out := []string{}
		for i := from; i < from+n; i++ {
			out = append(out, fmt.Sprintf("t%02d", i))
		}
		return out
	}
	// a static sticker goes in a pack: there is one
	_, err := a.AdminSaveStickerPack(ctx, admin, 0, app.StickerGroupInput{Name: fmt.Sprintf("包%d", time.Now().UnixNano()%1e9)})
	noErr(t, err)
	s := addSticker(t, "static", uniq("tag"), tags(0, 15))
	n, err := a.AdminBulkStickers(ctx, admin, app.StickerBulk{IDs: []int64{s.ID}, Action: "add_tags", Tags: tags(15, 6)})
	noErr(t, err)
	got, err := a.AdminStickerByID(ctx, s.ID)
	noErr(t, err)
	if n != 0 || len(got.Tags) != 15 {
		t.Fatalf("21 tags: %d changed, %d tags", n, len(got.Tags))
	}
	n, err = a.AdminBulkStickers(ctx, admin, app.StickerBulk{IDs: []int64{s.ID}, Action: "add_tags", Tags: append(tags(10, 5), tags(15, 5)...)})
	noErr(t, err)
	got, err = a.AdminStickerByID(ctx, s.ID)
	noErr(t, err)
	if n != 1 || !slices.Equal(got.Tags, tags(0, 20)) {
		t.Fatalf("20 tags: %d changed, %v", n, got.Tags)
	}
	all := got.Tags
	_, err = a.AdminEditSticker(ctx, admin, s.ID, app.StickerEdit{Tags: &all, Name: ptr(got.Name)})
	noErr(t, err)
}

// L53: a pack's icon is one of its stickers that is still there.
func TestReviewPackIconNotDeleted(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	pack, err := a.AdminSaveStickerPack(ctx, admin, 0, app.StickerGroupInput{Name: fmt.Sprintf("包%d", time.Now().UnixNano()%1e9)})
	noErr(t, err)
	s := addSticker(t, "static", uniq("icon"), nil)
	_, err = a.AdminEditSticker(ctx, admin, s.ID, app.StickerEdit{PackID: &pack})
	noErr(t, err)
	noErr(t, a.AdminDeleteSticker(ctx, admin, s.ID, "版权方投诉"))
	_, err = a.AdminSaveStickerPack(ctx, admin, pack, app.StickerGroupInput{Name: "包", IconID: &s.ID})
	wantCode(t, err, "VALIDATION")
}

// L54: pausing offers and keeping customers quiet keep their own reasons.
func TestReviewGroupReasonsApart(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	admin := adminActor(t)
	gid, _, _ := newGroup(t, s, owner, app.GroupIn{})
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "staff_only", Note: "整顿"}))
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "pause", Days: 7, Note: "进群礼异常"}))
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if g := desk.Groups[0]; g.PausedNote != "进群礼异常" || g.StaffOnlyNote != "整顿" {
		t.Fatalf("store sees %q / %q", g.PausedNote, g.StaffOnlyNote)
	}
	list, err := a.AdminGroups(ctx, app.AdminGroupFilter{})
	noErr(t, err)
	i := slices.IndexFunc(list, func(g app.AdminGroup) bool { return g.ID == gid })
	if i < 0 || list[i].PausedNote != "进群礼异常" || list[i].StaffOnlyNote != "整顿" {
		t.Fatalf("platform sees %+v", list)
	}
	noErr(t, a.ActOnGroup(ctx, admin, gid, app.AdminGroupAction{Action: "open_up"}))
	desk, err = a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if g := desk.Groups[0]; g.PausedNote != "进群礼异常" || g.StaffOnlyNote != "" {
		t.Fatalf("opened up: %q / %q", g.PausedNote, g.StaffOnlyNote)
	}
}

// L57: an edit that goes back for a look keeps when the listing or job
// first went out: the seller is not new again, the store hears no second
// "passed".
func TestReviewRereviewKeepsPublishedAt(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 1 })
	ann := m.seller(t)
	first, err := testApp.CreateListing(ctx, ann, m.listingIn(t, ann, "宜家三人沙发"), uniq("k"))
	noErr(t, err)
	decideLast(t, "listing", first.ID, app.DecideIn{Decision: "keep"})
	var was, now *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT published_at FROM market_listings WHERE id=$1`, first.ID).Scan(&was))
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 2 })
	in := m.listingIn(t, ann, "宜家三人沙发")
	in.Body = "九成新，搬家急出"
	out, err := testApp.EditListing(ctx, ann, first.ID, in)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT published_at FROM market_listings WHERE id=$1`, first.ID).Scan(&now))
	if out.Status != "pending" || was == nil || now == nil || !now.Equal(*was) {
		t.Fatalf("listing back for a look: %s, out %v then %v", out.Status, was, now)
	}

	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("City"))
	owner := hireOwner(t, s)
	job := postJob(t, s, waiterJob())
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT published_at FROM hire_posts WHERE id=$1`, job.ID).Scan(&was))
	channelRules(t, func(r *app.ChannelRules) { r.JobNewOrders = 1000 })
	jin := waiterJob()
	jin.Body = "周六周日中午，招待客人、上菜、收台，包午饭。"
	saved, err := testApp.EditJob(ctx, s.branchID, owner.ID, job.ID, jin)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT published_at FROM hire_posts WHERE id=$1`, job.ID).Scan(&now))
	if saved.Status != "pending" || was == nil || now == nil || !now.Equal(*was) {
		t.Fatalf("job back for a look: %s, out %v then %v", saved.Status, was, now)
	}
}

// L58: a language filter that is no language finds nothing, without a 500;
// one that is finds the job.
func TestReviewJobLanguageFilter(t *testing.T) {
	need(t)
	ctx := context.Background()
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("City"))
	job := postJob(t, s, waiterJob())
	for lang, want := range map[string]bool{"zh": true, "en": false, "\x01": false, `zh"}]`: false, "日本": false} {
		list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5, Lang: lang})
		noErr(t, err)
		found := slices.ContainsFunc(list.Jobs, func(j *app.JobCard) bool { return j.ID == job.ID })
		if found != want {
			t.Fatalf("%q: found %v", lang, found)
		}
	}
}
