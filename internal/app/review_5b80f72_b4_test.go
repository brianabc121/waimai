package app_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4 (who may do and see what), the first part: signing
// in, accounts, the platform's own.

// codesOf runs n tries at the same moment and counts the answers by code
// ("" for one that went through).
func codesOf(n int, try func(i int) error) map[string]int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := map[string]int{}
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := try(i)
			code := ""
			var ae *app.Error
			if errors.As(err, &ae) {
				code = ae.Code
			} else if err != nil {
				code = err.Error()
			}
			mu.Lock()
			out[code]++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()
	return out
}

// B12a-1: wrong codes sent at the same moment are counted before they are
// looked at: a ticket takes five, an account ten passwords or codes in 15
// minutes, however many come at once. A right password before the second
// step is not a wrong try.
func TestSignInTriesAtOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	setup := a.NewTwoStep(owner)
	secret, err := app.ParseTOTPSecret(setup.Secret)
	noErr(t, err)
	_, err = a.TwoStepOn(ctx, owner, setup.Secret, app.TOTPCode(secret, time.Now()), "password1")
	noErr(t, err)

	// the right password twelve times, no code yet: nothing is locked
	var in *app.SignIn
	for range 12 {
		in, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
		noErr(t, err)
	}
	// 30 wrong codes for one ticket at once: five are looked at, the ticket
	// is gone, and so many at once lock the account
	got := codesOf(30, func(int) error {
		_, err := a.SignInCode(ctx, in.Ticket, "aaaa-aaaa")
		return err
	})
	if got["TWO_STEP_INVALID"] != 5 || got[""] != 0 || got["TWO_STEP_INVALID"]+got["TWO_STEP_EXPIRED"]+got["ACCOUNT_LOCKED"] != 30 {
		t.Fatalf("30 wrong codes at once for one ticket: %v, want 5 looked at", got)
	}
	_, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	wantCode(t, err, "ACCOUNT_LOCKED")

	// over several tickets the account's ten hold: three wrong codes one
	// after another, then 28 at once over four tickets: seven more at most
	_, err = a.DB.Exec(ctx, `DELETE FROM login_failures WHERE key = 'u:' || $1::bigint`, owner.ID)
	noErr(t, err)
	tickets := make([]string, 4)
	for i := range tickets {
		in, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
		noErr(t, err)
		tickets[i] = in.Ticket
	}
	for range 3 {
		_, err = a.SignInCode(ctx, tickets[0], "bbbb-bbbb")
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	got = codesOf(28, func(i int) error {
		_, err := a.SignInCode(ctx, tickets[i%4], "bbbb-bbbb")
		return err
	})
	if n := got["TWO_STEP_INVALID"]; n < 1 || n > 7 || got[""] != 0 {
		t.Fatalf("28 wrong codes at once over four tickets after three wrong ones: %v, want 7 more looked at at most", got)
	}
	_, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	wantCode(t, err, "ACCOUNT_LOCKED")

	// passwords the same: 40 wrong ones at once, ten are looked at
	s2 := newStore(t, true)
	got = codesOf(40, func(int) error {
		_, _, err := a.Login(ctx, s2.ownerName, "password9")
		return err
	})
	if got["BAD_CREDENTIALS"] != 10 || got["ACCOUNT_LOCKED"] != 30 {
		t.Fatalf("40 wrong passwords at once: %v, want 10 looked at", got)
	}
	_, _, err = a.Login(ctx, s2.ownerName, "password1")
	wantCode(t, err, "ACCOUNT_LOCKED")
}

// B12a-4: the password asked for when setting the approval code is counted
// like a sign-in; an account switched off meanwhile is told to sign in.
func TestApprovePinCountsPasswords(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	for range 10 {
		wantCode(t, a.SetApprovePin(ctx, owner.ID, "password9", "123456"), "BAD_PASSWORD")
	}
	wantCode(t, a.SetApprovePin(ctx, owner.ID, "password1", "123456"), "ACCOUNT_LOCKED")
	_, _, err := a.Login(ctx, s.ownerName, "password1")
	wantCode(t, err, "ACCOUNT_LOCKED")

	s2 := newStore(t, true)
	o2 := userByLogin(t, s2.ownerName)
	noErr(t, a.SetApprovePin(ctx, o2.ID, "password1", "123456"))
	_, err = a.DB.Exec(ctx, `UPDATE users SET active=false WHERE id=$1`, o2.ID)
	noErr(t, err)
	wantCode(t, a.SetApprovePin(ctx, o2.ID, "password1", "654321"), "UNAUTHENTICATED")
}

// B12a-7, B12a-9: one's own password is changed with the password one has
// now; the other sign-ins of the account end and the one it is changed from
// stays. A password reset by someone else ends a sign-in half done too.
func TestOwnPasswordNeedsTheOldOne(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	mname := uniq("m")
	mid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	here, manager, err := a.Login(ctx, mname, "password1")
	noErr(t, err)
	phone, _, err := a.Login(ctx, mname, "password1")
	noErr(t, err)

	wantCode(t, a.ResetStaffPassword(ctx, s.branchID, mid, "password7", manager), "PASSWORD_NEEDED")
	wantCode(t, a.ChangeOwnPassword(ctx, s.branchID, "password7", app.OwnPassword{Session: here}, manager), "PASSWORD_NEEDED")
	wantCode(t, a.ChangeOwnPassword(ctx, s.branchID, "password7", app.OwnPassword{Current: "password9", Session: here}, manager), "BAD_PASSWORD")
	_, _, err = a.Login(ctx, mname, "password7")
	wantCode(t, err, "BAD_CREDENTIALS")
	noErr(t, a.ChangeOwnPassword(ctx, s.branchID, "password7", app.OwnPassword{Current: "password1", Session: here}, manager))
	if _, err := a.UserBySession(ctx, here); err != nil {
		t.Fatalf("the sign-in it was changed from stays: %v", err)
	}
	if _, err := a.UserBySession(ctx, phone); err == nil {
		t.Fatal("the other sign-in is still on after the password changed")
	}
	_, _, err = a.Login(ctx, mname, "password7")
	noErr(t, err)

	// two steps on; a sign-in waits for its code when the owner resets the
	// password: the code no longer finishes it
	manager, err = a.UserBySession(ctx, here)
	noErr(t, err)
	setup := a.NewTwoStep(manager)
	secret, err := app.ParseTOTPSecret(setup.Secret)
	noErr(t, err)
	_, err = a.TwoStepOn(ctx, manager, setup.Secret, app.TOTPCode(secret, time.Now()), "password7")
	noErr(t, err)
	in, err := a.SignInTo(ctx, mname, "password7", app.EntryOffice)
	noErr(t, err)
	if in.Step != "code" {
		t.Fatalf("asks for the code: %+v", in)
	}
	noErr(t, a.ResetStaffPassword(ctx, s.branchID, mid, "password8", userByLogin(t, s.ownerName)))
	_, err = a.SignInCode(ctx, in.Ticket, app.TOTPCode(secret, time.Now().Add(30*time.Second)))
	wantCode(t, err, "TWO_STEP_EXPIRED")
}

// B12a-8: an account that also signs in to the platform (an administrator, a
// news editor) is not a store's to reset, switch off or retire.
func TestStoreCannotTouchPlatformAccounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	for _, kind := range []string{"admin", "editor"} {
		name := uniq("p")
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "P", Role: "cashier"})
		noErr(t, err)
		if kind == "admin" {
			_, err = a.DB.Exec(ctx, `UPDATE users SET is_platform_admin=true WHERE id=$1`, id)
		} else {
			_, err = a.DB.Exec(ctx, `INSERT INTO news_editors (user_id, name, slug) VALUES ($1, 'P', $2)`, id, uniq("ed"))
		}
		noErr(t, err)
		off := false
		wantCode(t, a.ResetStaffPassword(ctx, s.branchID, id, "password9", owner), "PLATFORM_ACCOUNT")
		wantCode(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Active: &off}, owner), "PLATFORM_ACCOUNT")
		wantCode(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Username: str(uniq("q"))}, owner), "PLATFORM_ACCOUNT")
		// what is the store's stays the store's: their posts, taking them off the store
		noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Posts: &[]app.PostInput{{Kind: "packing"}}}, owner))
		noErr(t, a.DeleteStaff(ctx, s.branchID, id, owner))
		var active, deleted, here bool
		var username string
		noErr(t, a.DB.QueryRow(ctx, `SELECT active, deleted_at IS NOT NULL, username,
			EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = u.id) FROM users u WHERE id=$1`, id).
			Scan(&active, &deleted, &username, &here))
		if !active || deleted || username != name || here {
			t.Fatalf("%s taken off the store: active %v, deleted %v, name %s, still at a store %v; want the account as it was, off the store",
				kind, active, deleted, username, here)
		}
	}
}

// B12a-11: what a workbench person may do with the stock, and the drawer's
// line the owner gave them, end with the workbench role.
func TestDrawerLineEndsWithTheRole(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	mname := uniq("m")
	_, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	manager := userByLogin(t, mname)
	id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("x"), Password: "password1", DisplayName: "X", Role: "staff",
		Posts: []app.PostInput{{Kind: "packing"}}})
	noErr(t, err)
	acts, limit := []string{"view", "receive"}, int64(50000)
	noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{StockActs: &acts}, owner))
	noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{StockPayLimit: &limit}, owner))
	line := func() (acts []string, limit *int64) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT stock_acts, stock_pay_limit FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2`,
			s.branchID, id).Scan(&acts, &limit))
		return
	}
	if ac, l := line(); len(ac) != 2 || l == nil || *l != 50000 {
		t.Fatalf("the line given: %v %v", ac, l)
	}
	noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Role: str("cashier")}, owner))
	noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Role: str("staff")}, manager))
	if ac, l := line(); len(ac) != 0 || l != nil {
		t.Fatalf("made a cashier, then staff again by a manager: ticks %v, the drawer's line %v; want none, the owner gives it again", ac, l)
	}
}

// B12a-2: a store's conversations opened "for support" count toward the
// alert; only the platform's own support desk does not.
func TestViewAlertCountsSupportReason(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	name := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, name).Scan(&id))
	actor := app.AdminActor{ID: id, IP: "203.0.113.7"}
	alerts := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_alerts WHERE user_id=$1`, id).Scan(&n))
		return n
	}
	// 60 of the platform's own support desk: its daily work
	_, err := a.DB.Exec(ctx, `INSERT INTO admin_view_logs (user_id, kind, target_id, reason, ip)
		SELECT $1, 'support', g, 'support', '' FROM generate_series(1000000001, 1000000060) g`, id)
	noErr(t, err)
	// 50 store chats said to be for support, then one more
	_, err = a.DB.Exec(ctx, `INSERT INTO admin_view_logs (user_id, kind, target_id, reason, ip)
		SELECT $1, 'store_chat', g, 'support', '' FROM generate_series(1000000001, 1000000050) g`, id)
	noErr(t, err)
	cust, _ := customer(t)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1,$2) RETURNING id`, cust, s.branchID).Scan(&thread))
	noErr(t, a.LogView(ctx, actor, app.ViewRef{Kind: app.ViewStoreChat, TargetID: thread}, app.ViewReason{Reason: "support"}))
	if alerts() != 1 {
		t.Fatalf("51 store chats opened in an hour with the reason support: %d alerts, want 1", alerts())
	}
}

// B12b-2: a store the platform stops is not its owner's to bring back,
// whether it was archived before or still is.
func TestPlatformStopOfAnArchivedStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := app.AdminActor{ID: 1}
	archive := func(s *store) (merchant int64) {
		noErr(t, a.DB.QueryRow(ctx, `UPDATE merchants m SET status='suspended', suspend_reason=$2, suspended_at=now(), archived_at=now()
			FROM branches b WHERE b.id=$1 AND m.id = b.merchant_id RETURNING m.id`, s.branchID, app.ArchiveReason).Scan(&merchant))
		return
	}
	state := func(m int64) (status string, archived bool, reason string) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT status, archived_at IS NOT NULL, suspend_reason FROM merchants WHERE id=$1`, m).
			Scan(&status, &archived, &reason))
		return
	}
	owner := app.Actor{Type: "staff", ID: 1}

	// archived, brought back by the platform, later stopped by the platform
	s := newStore(t, true)
	m := archive(s)
	noErr(t, a.ResumeMerchant(ctx, admin, m))
	if st, ar, _ := state(m); st != "active" || ar {
		t.Fatalf("brought back by the platform: %s, archived %v", st, ar)
	}
	noErr(t, a.SuspendMerchant(ctx, admin, m, "fraud"))
	wantCode(t, a.RestoreArchived(ctx, s.branchID, owner), "NOT_ARCHIVED")
	if st, _, why := state(m); st != "suspended" || why != "fraud" {
		t.Fatalf("stopped by the platform: %s %q", st, why)
	}

	// still archived when the platform stops it
	s2 := newStore(t, true)
	m2 := archive(s2)
	noErr(t, a.SuspendMerchant(ctx, admin, m2, "fraud"))
	if st, ar, why := state(m2); st != "suspended" || ar || why != "fraud" {
		t.Fatalf("an archived store stopped by the platform: %s, archived %v, %q; want the platform's stop in the archive's place", st, ar, why)
	}
	wantCode(t, a.RestoreArchived(ctx, s2.branchID, owner), "NOT_ARCHIVED")

	// an archive alone is still the owner's to undo
	s3 := newStore(t, true)
	m3 := archive(s3)
	noErr(t, a.RestoreArchived(ctx, s3.branchID, owner))
	if st, ar, _ := state(m3); st != "active" || ar {
		t.Fatalf("the owner's restore: %s, archived %v", st, ar)
	}
}

// M2-4: a store that changed what a role may do before a permission existed
// gets the permission the role has by default; a row saved after it existed
// is the owner's choice and stays. The migration's own statement is run
// again here over rows made for it.
func TestLaterPermsReachChangedRoles(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	file, err := os.ReadFile("../db/migrations/00266_review_5b80f72_b4.sql")
	noErr(t, err)
	_, body, ok := strings.Cut(string(file), "-- +goose StatementBegin")
	body, _, ok2 := strings.Cut(body, "-- +goose StatementEnd")
	if !ok || !ok2 {
		t.Fatal("the migration has no statement block")
	}
	old, late := newStore(t, true), newStore(t, true)
	// the first store changed its roles long ago, the second one just now
	for _, r := range []struct {
		branch int64
		role   string
		perms  string
		at     string
	}{
		{old.branchID, "manager", "{order.view,order.handle,checklist.view}", "2020-01-01"},
		{old.branchID, "cashier", "{order.view}", "2020-01-01"},
		{late.branchID, "manager", "{order.view,order.handle}", "2999-01-01"},
	} {
		_, err := a.DB.Exec(ctx, `INSERT INTO branch_role_perms (branch_id, role, perms, updated_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (branch_id, role) DO UPDATE SET perms = EXCLUDED.perms, updated_at = EXCLUDED.updated_at`, r.branch, r.role, r.perms, r.at)
		noErr(t, err)
	}
	t.Cleanup(func() {
		a.DB.Exec(context.Background(), `DELETE FROM branch_role_perms WHERE branch_id = ANY($1)`, []int64{old.branchID, late.branchID}) //nolint:errcheck
	})
	run := func() {
		t.Helper()
		_, err := a.DB.Exec(ctx, body)
		noErr(t, err)
	}
	perms := func(branch int64, role string) []string {
		t.Helper()
		var p []string
		noErr(t, a.DB.QueryRow(ctx, `SELECT perms FROM branch_role_perms WHERE branch_id=$1 AND role=$2`, branch, role).Scan(&p))
		return p
	}
	run()
	mgr := perms(old.branchID, "manager")
	for _, want := range []string{
		"service.orders", "service.schedule", "post.write", "hire.manage", "chat.rider_view",
		"parcel.inbound", "parcel.pack", "parcel.pickup", "parcel.batch", "parcel.lines", "parcel.claims",
		"training.manage", "training.signoff", "checklist.manage", "request.approve", "rota.manage",
		"request.pay", "discipline.manage", "inventory.daily", "inventory.manage", "inventory.return_confirm",
	} {
		if !slices.Contains(mgr, want) {
			t.Errorf("the manager of a store that changed its roles long ago has no %s: %v", want, mgr)
		}
	}
	// what the role does not have by default is not given
	for _, never := range []string{"inventory.cost", "inventory.purchase", "staff.money", "brand.manage"} {
		if slices.Contains(mgr, never) {
			t.Errorf("the manager got %s, which is the owner's unless given", never)
		}
	}
	cash := perms(old.branchID, "cashier")
	slices.Sort(cash)
	if want := []string{"order.view", "parcel.inbound", "parcel.pack", "parcel.pickup", "service.orders"}; !slices.Equal(cash, want) {
		t.Errorf("the order taker of that store: %v, want %v", cash, want)
	}
	if got := perms(late.branchID, "manager"); !slices.Equal(got, []string{"order.view", "order.handle"}) {
		t.Errorf("a row saved after the permissions existed was changed: %v", got)
	}
	// a second run adds nothing twice
	run()
	if again := perms(old.branchID, "manager"); !slices.Equal(again, mgr) {
		t.Errorf("a second run changed the row: %v, was %v", again, mgr)
	}
	// and the people of that store can use it: a manager there may open the
	// service orders and the stock
	mname := uniq("m")
	_, err = a.CreateStaff(ctx, old.branchID, app.NewUser{Username: mname, Password: "password1", DisplayName: "M", Role: "manager"})
	noErr(t, err)
	u := userByLogin(t, mname)
	if !u.Can(old.branchID, app.PermServiceOrders) || !u.Can(old.branchID, app.PermInventoryDaily) {
		t.Errorf("the manager still cannot use what came later: %v", u.Roles)
	}
}

// B33-1: the demo data never takes over an administrator who is already
// there: the password stays, and the public authenticator key is not set.
// A missing account is made with both, and a second run changes nothing.
func TestDemoAdminLeavesARealOne(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	const demoKey = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	real := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, real, "a real password"))
	theirs, err := a.DemoPlatformAdmin(ctx, real, "demo1234", demoKey)
	noErr(t, err)
	if !theirs {
		t.Fatal("an administrator with a password of its own was taken for the demo's")
	}
	_, err = a.SignInTo(ctx, real, "demo1234", app.EntryAdmin)
	wantCode(t, err, "BAD_CREDENTIALS")
	in, err := a.SignInTo(ctx, real, "a real password", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "setup" {
		t.Fatalf("the real administrator got the demo's authenticator key: step %q, want its own setup", in.Step)
	}

	demo := uniq("adm")
	for i := range 2 {
		theirs, err := a.DemoPlatformAdmin(ctx, demo, "demo1234", demoKey)
		noErr(t, err)
		if theirs {
			t.Fatalf("run %d: the demo's own account was left without its key", i+1)
		}
		in, err := a.SignInTo(ctx, demo, "demo1234", app.EntryAdmin)
		noErr(t, err)
		if in.Step != "code" {
			t.Fatalf("run %d: the demo administrator signs in with step %q, want the code of the demo key", i+1, in.Step)
		}
		if i > 0 {
			continue // a code signs in once
		}
		secret, err := app.ParseTOTPSecret(demoKey)
		noErr(t, err)
		done, err := a.SignInCode(ctx, in.Ticket, app.TOTPCode(secret, time.Now()))
		noErr(t, err)
		if done.Token == "" {
			t.Fatalf("run %d: the demo key does not sign in", i+1)
		}
	}
}

// B01-16: only a message that went ends the writer's own "正在输入…". One
// that was refused, or one for a conversation the caller is not in, ends
// nobody's.
func TestDealMessageEndsOnlyItsWritersTyping(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 0 })
	ann := m.seller(t)
	sofa := m.list(t, ann, "布艺沙发")
	bob, _ := customer(t)
	eve, _ := customer(t)
	st, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	buyer, seller := "customerd"+strconv.FormatInt(st.ID, 10), "otherd"+strconv.FormatInt(st.ID, 10)
	both := func(step string, wantBuyer, wantSeller bool) {
		t.Helper()
		if b, s := app.TypingHeld(buyer), app.TypingHeld(seller); b != wantBuyer || s != wantSeller {
			t.Fatalf("%s: the buyer's typing held %v, the seller's %v; want %v, %v", step, b, s, wantBuyer, wantSeller)
		}
	}
	noErr(t, testApp.DealTyping(ctx, app.DealParty{CustomerID: bob}, st.ID))
	noErr(t, testApp.DealTyping(ctx, app.DealParty{CustomerID: ann}, st.ID))
	both("both write", true, true)
	// somebody else writes to their conversation
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: eve}, st.ID, app.DealIn{Body: "在吗"})
	wantCode(t, err, "DEAL_NOT_FOUND")
	both("a stranger's message", true, true)
	// the buyer's message with a link is refused
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: bob}, st.ID, app.DealIn{Body: "看这里 https://bit.ly/x"})
	wantCode(t, err, "LINK_BLOCKED")
	both("a refused message", true, true)
	// the buyer's message goes: theirs ends, the seller's does not
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: bob}, st.ID, app.DealIn{Body: "能便宜点吗"})
	noErr(t, err)
	both("the buyer's message went", false, true)
}

// B04-12: the codes of orders (to spend a balance, to refund into one) go to
// a number the staff type, and count toward the store's limits like the
// codes of cards and top-ups: once a minute and ten a day to one number over
// all the store's orders, sixty an hour to all numbers. One read out by the
// customer does not count.
func TestOrderCodesCountForTheStore(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	order := func() int64 {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
			Member:      app.MemberInput{No: 1, Phone: phone, Source: "wechat"},
			ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}})
		noErr(t, err)
		return out.Order.ID
	}
	// every code to a number of the staff's choosing, each for an order of its own
	target := "+639171234567"
	ask := func() error {
		_, err := a.RequestCreditCode(ctx, order(), target, "refund", s.staff)
		return err
	}
	age := func() {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE wallet_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, target)
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `DELETE FROM wallet_verifications WHERE phone=$1`, target)
	noErr(t, err)
	noErr(t, ask())
	wantCode(t, ask(), "OTP_WAIT") // another order, the same number, the same minute
	for range 9 {
		age()
		noErr(t, ask())
	}
	age()
	wantCode(t, ask(), "OTP_DAILY_LIMIT") // ten today over eleven orders

	// a code the customer read out is not counted: one of the ten is used
	_, err = a.DB.Exec(ctx, `UPDATE wallet_verifications SET consumed_at = now() WHERE id =
		(SELECT max(id) FROM wallet_verifications WHERE phone=$1)`, target)
	noErr(t, err)
	noErr(t, ask())

	// the store's hour: ten to this number are not read out yet, 50 more to other numbers make 60
	_, err = a.DB.Exec(ctx, `INSERT INTO wallet_verifications (phone, purpose, code_hash, expires_at, order_id)
		SELECT '+6399800' || lpad(g::text, 5, '0'), purpose, code_hash, expires_at, order_id FROM generate_series(1, 50) g,
			(SELECT * FROM wallet_verifications WHERE phone=$1 ORDER BY id DESC LIMIT 1) v`, target)
	noErr(t, err)
	_, other := customer(t)
	_, err = a.RequestCreditCode(ctx, order(), other, "refund", s.staff)
	wantCode(t, err, "OTP_STORE_LIMIT")
	// and a top-up's code is held by the same hour
	_, err = a.StartStaffTopup(ctx, s.branchID, app.TopupInput{TierID: s.big, Phone: other}, s.staff)
	wantCode(t, err, "OTP_STORE_LIMIT")
}

// B11-2: a picture that was read and then taken out of its import still
// counts toward the day's readings; one taken out before it was read, or
// answered from an earlier reading, cost nothing and counts nothing.
func TestVisionLimitKeepsRemovedPictures(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{}})
	own := app.StoreImports(s.branchID)
	id, err := a.CreateImageImport(ctx, own, s.staff)
	noErr(t, err)
	used := func() int {
		t.Helper()
		st, err := a.ImageImportStatus(ctx, own)
		noErr(t, err)
		return st.Used
	}
	add := func(seq int, attempts int, cached bool, status string) int64 {
		t.Helper()
		var img int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO menu_import_images (import_id, branch_id, seq, filename, media_type, sha256, status, attempts, cached)
			VALUES ($1, $2, $3::int, 'f', 'image/jpeg', 'v' || $3::int::text, $4, $5, $6) RETURNING id`, id, s.branchID, seq, status, attempts, cached).Scan(&img))
		return img
	}
	read := add(1, 1, false, "done")
	twice := add(2, 2, false, "done")
	waiting := add(3, 0, false, "queued")
	fromBefore := add(4, 0, true, "done")
	if got := used(); got != 4 { // 1 + 2 + 1 waiting, the cached one is free
		t.Fatalf("used with four pictures: %d, want 4", got)
	}
	for _, img := range []int64{read, twice, waiting, fromBefore} {
		noErr(t, a.RemoveImportImage(ctx, own, id, img))
	}
	if got := used(); got != 3 {
		t.Fatalf("used after all four were taken out: %d, want the 3 readings that were made", got)
	}
	// read and take out, again and again: the day ends at its limit
	st, err := a.ImageImportStatus(ctx, own)
	noErr(t, err)
	for i := range st.Limit - 3 {
		noErr(t, a.RemoveImportImage(ctx, own, id, add(10+i, 1, false, "done")))
	}
	if got := used(); got != st.Limit {
		t.Fatalf("used: %d, want the limit %d", got, st.Limit)
	}
	_, err = a.AddImportImage(ctx, own, id, "x.jpg", picture(t, 93))
	wantCode(t, err, "VISION_LIMIT")
	// a day later they no longer count
	_, err = a.DB.Exec(ctx, `UPDATE menu_vision_spent SET spent_at = spent_at - interval '25 hours' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	if got := used(); got != 0 {
		t.Fatalf("used a day later: %d", got)
	}
}

// B32-10: where a store reads the numbers masked, a customer's rows are found
// by their whole number only (as kept, without the +, or dialled at home
// with a 0 in front), never by an ending: by endings the hidden digits came
// out one at a time. The platform, which reads the numbers whole, still
// finds by the last digits.
func TestMaskedLedgerNeedsTheWholeNumber(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t) // +639XXXXXXXXX
	s.topupByCode(t, cust, s.big)
	rows := func(f app.LedgerFilter) int {
		t.Helper()
		l, err := a.WalletLedger(ctx, f)
		noErr(t, err)
		n := 0
		for _, r := range l.Rows {
			if r.CustomerID == cust {
				n++
			}
		}
		return n
	}
	store := func(p string) app.LedgerFilter { return app.LedgerFilter{BranchID: s.branchID, Phone: p, Mask: true} }
	whole := rows(store(phone))
	if whole == 0 {
		t.Fatal("the whole number finds nothing: the test proves nothing")
	}
	for _, p := range []string{phone[len(phone)-4:], phone[len(phone)-6:], "5", " "} {
		if p == " " {
			if rows(store(p)) < whole {
				t.Fatal("no phone at all is no filter")
			}
			continue
		}
		_, err := a.WalletLedger(ctx, store(p))
		wantCode(t, err, "PHONE_WHOLE")
	}
	for _, p := range []string{phone[1:], "0" + phone[3:], phone[:3] + " " + phone[3:6] + "-" + phone[6:]} {
		if got := rows(store(p)); got != whole {
			t.Errorf("the whole number written %q finds %d rows, want %d", p, got, whole)
		}
	}
	// a number that only ends the same finds nothing
	if got := rows(store("+63" + "1" + phone[4:])); got != 0 {
		t.Errorf("another number with the same ending found %d rows", got)
	}
	if got := rows(app.LedgerFilter{BranchID: s.branchID, Phone: phone[len(phone)-6:]}); got != whole {
		t.Errorf("the platform by the last digits: %d rows, want %d", got, whole)
	}
}
