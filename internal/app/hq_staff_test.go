package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's people page (docs/CHAIN_DESIGN.md §11.1, Q21): one list
// of everyone; a person put into another store keeps one account; moving a
// person is adding them there and taking them off the old store; an area
// manager moves order takers and staff between the stores of their groups.
func TestHQStaff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	now := time.Now()

	miaName, riderName := uniq("mia"), uniq("rico")
	mia, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: miaName, Password: "password1", DisplayName: "Mia", Role: "cashier"})
	noErr(t, err)
	rico, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: riderName, Password: "password1", DisplayName: "Rico", Role: "staff",
		Posts: []app.PostInput{{Kind: app.PostRider}}})
	noErr(t, err)

	l, err := a.HQStaff(ctx, boss, now)
	noErr(t, err)
	find := func(l *app.HQStaffList, id int64) *app.HQStaffPerson {
		for i := range l.People {
			if l.People[i].UserID == id {
				return &l.People[i]
			}
		}
		return nil
	}
	if p := find(l, c.boss.ID); p == nil || p.HQRole != app.HQBoss || len(p.Where) != 2 || p.Where[0].Via != "boss" {
		t.Fatalf("the boss: %+v", p)
	}
	if p := find(l, rico); p == nil || len(p.Where) != 1 || !slices.Equal(p.Where[0].Posts, []string{"rider"}) || p.Where[0].Role != "staff" {
		t.Fatalf("the rider: %+v", p)
	}
	if len(l.Stores) != 2 || !l.Managers {
		t.Fatalf("stores to add to: %+v", l)
	}

	// 加到别的店: Mia also takes orders at the second store and packs there
	_, err = a.HQAddToStore(ctx, boss, c.boss, mia, app.HQAddInput{BranchID: c.b2, Role: "cashier", Posts: []string{"packing"}}, now)
	noErr(t, err)
	if r, via, _ := roleRow(t, mia, c.b2); r != "cashier" || via != "" {
		t.Fatalf("Mia at the second store: %s %s", r, via)
	}
	if r, _, _ := roleRow(t, mia, c.branchID); r != "cashier" {
		t.Fatalf("Mia stays at the first store: %s", r)
	}
	u := c.login(t, miaName)
	if u.RoleIn(c.branchID) != "cashier" || u.RoleIn(c.b2) != "cashier" {
		t.Fatalf("one account, two stores: %+v", u.Roles)
	}
	_, err = a.HQAddToStore(ctx, boss, c.boss, mia, app.HQAddInput{BranchID: c.b2, Role: "cashier"}, now)
	wantCode(t, err, "ALREADY_THERE")
	_, err = a.HQAddToStore(ctx, boss, c.boss, mia, app.HQAddInput{BranchID: c.b2, Role: "owner"}, now)
	wantCode(t, err, "VALIDATION")
	_, err = a.HQAddToStore(ctx, boss, c.boss, mia, app.HQAddInput{BranchID: c.b2, Role: "staff", Posts: []string{"station"}}, now)
	wantCode(t, err, "VALIDATION")
	other := newStore(t, true)
	_, err = a.HQAddToStore(ctx, boss, c.boss, mia, app.HQAddInput{BranchID: other.branchID, Role: "cashier"}, now)
	wantCode(t, err, "NOT_FOUND")
	stranger, err := a.CreateStaff(ctx, other.branchID, app.NewUser{Username: uniq("x"), Password: "password1", DisplayName: "X", Role: "cashier"})
	noErr(t, err)
	_, err = a.HQAddToStore(ctx, boss, c.boss, stranger, app.HQAddInput{BranchID: c.b2, Role: "cashier"}, now)
	wantCode(t, err, "NOT_FOUND")

	// 调店: Rico moves to the second store, his rider post with him
	_, err = a.HQAddToStore(ctx, boss, c.boss, rico, app.HQAddInput{BranchID: c.b2, Role: "staff", Posts: []string{"rider"}, MoveFrom: c.branchID}, now)
	noErr(t, err)
	if r, _, _ := roleRow(t, rico, c.branchID); r != "" {
		t.Fatalf("Rico left the first store: %s", r)
	}
	riders, err := a.ListRiders(ctx, c.b2)
	noErr(t, err)
	if !slices.ContainsFunc(riders, func(m app.StaffMember) bool { return m.ID == rico }) {
		t.Fatalf("Rico rides at the second store: %+v", riders)
	}
	if u := c.login(t, riderName); u.RoleIn(c.b2) != "staff" || u.RoleIn(c.branchID) != "" {
		t.Fatalf("Rico's account: %+v", u.Roles)
	}

	// 新建员工 at the head office: a new account at one store
	nu, err := a.HQAddToStore(ctx, boss, c.boss, 0, app.HQAddInput{BranchID: c.b2, Role: "staff", Posts: []string{"rider", "packing"},
		New: &app.NewUser{Username: uniq("new"), Password: "password1", DisplayName: "Joy"}}, now)
	noErr(t, err)
	if r, _, _ := roleRow(t, nu, c.b2); r != "staff" {
		t.Fatalf("the new account: %s", r)
	}
	_, err = a.HQAddToStore(ctx, boss, c.boss, 0, app.HQAddInput{BranchID: c.b2, Role: "staff", MoveFrom: c.branchID,
		New: &app.NewUser{Username: uniq("new"), Password: "password1", DisplayName: "Joy"}}, now)
	wantCode(t, err, "VALIDATION")

	// an area manager of the second store: order takers and staff only,
	// between the stores of their group
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "二店", Branches: []int64{c.b2}})
	noErr(t, err)
	areaName := uniq("area")
	area, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Mark", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	as := c.scope(t, c.login(t, areaName))
	al, err := a.HQStaff(ctx, as, now)
	noErr(t, err)
	if find(al, rico) == nil || find(al, c.boss.ID) == nil || al.Managers || len(al.Stores) != 1 {
		t.Fatalf("the area manager's list: %+v", al)
	}
	if p := find(al, mia); p == nil || len(p.Where) != 1 || p.Where[0].BranchID != c.b2 {
		t.Fatalf("the area manager sees Mia at their store only: %+v", p)
	}
	_, err = a.HQAddToStore(ctx, as, c.login(t, areaName), rico, app.HQAddInput{BranchID: c.branchID, Role: "staff"}, now)
	wantCode(t, err, "NOT_FOUND")
	cashier2, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: uniq("c2"), Password: "password1", DisplayName: "Lea", Role: "cashier"})
	noErr(t, err)
	_, err = a.HQAddToStore(ctx, as, c.login(t, areaName), cashier2, app.HQAddInput{BranchID: c.b2, Role: "cashier"}, now)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.HQAddToStore(ctx, as, c.login(t, areaName), nu, app.HQAddInput{BranchID: c.b2, Role: "manager"}, now)
	wantCode(t, err, "OWNER_ONLY")

	// a role the head office gave stays until it is changed there: the
	// area manager cannot be moved off their store, and nothing is added
	_, err = a.HQAddToStore(ctx, boss, c.boss, area, app.HQAddInput{BranchID: c.branchID, Role: "cashier", MoveFrom: c.b2}, now)
	wantCode(t, err, "HQ_ROLE")
	if r, _, _ := roleRow(t, area, c.branchID); r != "" {
		t.Fatalf("a refused move adds nobody: %s", r)
	}

	// finance looks only
	finName := uniq("fin")
	fin, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: finName, Password: "password1", DisplayName: "Anna", Role: "staff"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: fin, Role: app.HQFinance})
	noErr(t, err)
	_, err = a.HQStaff(ctx, c.scope(t, c.login(t, finName)), now)
	wantCode(t, err, "FORBIDDEN")
}

// B-S38: moving a person off a store goes the store's way: what the store
// and the person owe each other must be square first (W34, W46); a refused
// move writes no voucher and adds them nowhere.
func TestBalanceSampleChainMoveHeld(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newRqFixture(t)
	mid, _ := merchantOf(t, f.s.branchID)
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "Second", Slug: uniq("b")})
	noErr(t, err)
	owner := c2login(t, f.owner.Username)
	s, err := a.HQScopeFor(ctx, owner, mid)
	noErr(t, err)
	now := time.Now()
	day := f.day(0)

	// 小林 spent 200.00 of his own on the store's shopping; approved, not paid yet
	cl := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 20000, Day: day, Vendor: "店", Category: "other"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, cl.ID, "approve", "", now)
	noErr(t, err)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 20000 {
		t.Fatalf("the store owes 小林 %d, hand-worked 200.00", d)
	}
	var before int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_postings`).Scan(&before))
	_, err = a.HQAddToStore(ctx, s, owner, f.linID, app.HQAddInput{BranchID: b2, Role: "staff", MoveFrom: f.s.branchID}, now)
	wantCode(t, err, "STAFF_UNSETTLED")
	var after int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_postings`).Scan(&after))
	if after != before {
		t.Fatalf("a refused move writes nothing: %d postings, then %d", before, after)
	}
	if r, _, _ := roleRow(t, f.linID, b2); r != "" {
		t.Fatalf("a refused move adds nobody: %s", r)
	}
	if r, _, _ := roleRow(t, f.linID, f.s.branchID); r != "staff" {
		t.Fatalf("小林 stays: %s", r)
	}
	staffChecked(t, "B-S38 move refused")

	// paid in cash from the drawer: square, he moves
	f.pay(t, f.owner, app.StaffMoveInput{RequestID: cl.ID, Amount: 20000, Way: "cash"}, uniq("bs38"), now)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 0 {
		t.Fatalf("after paying: %d", d)
	}
	_, err = a.HQAddToStore(ctx, s, owner, f.linID, app.HQAddInput{BranchID: b2, Role: "staff", Posts: []string{"packing"}, MoveFrom: f.s.branchID}, now)
	noErr(t, err)
	if r, _, _ := roleRow(t, f.linID, b2); r != "staff" {
		t.Fatalf("小林 moved: %s", r)
	}
	if r, _, _ := roleRow(t, f.linID, f.s.branchID); r != "" {
		t.Fatalf("小林 left: %s", r)
	}
	staffChecked(t, "B-S38 moved")
	walletClean(t)
}

func c2login(t *testing.T, username string) *app.User {
	t.Helper()
	_, u, err := testApp.Login(context.Background(), username, "password1")
	noErr(t, err)
	return u
}

// The head office's table of store role permissions (§11.3, Q22): it starts
// from a store's, goes down to every store through the store's own save,
// and while the boss keeps it a store cannot change or copy its own; stores
// opened later take it.
func TestHQPerms(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)

	// the first store lets order takers give discounts at checkout
	first, err := a.RolePerms(ctx, c.branchID)
	noErr(t, err)
	if first.HQ != nil {
		t.Fatalf("no head office table yet: %+v", first.HQ)
	}
	_, err = a.SaveRolePerms(ctx, c.boss.ID, c.branchID, app.RolePermsInput{Cashier: append(slices.Clone(first.Cashier), app.PermCheckoutDiscount),
		Manager: first.Manager})
	noErr(t, err)

	tb, err := a.HQPermsTable(ctx, boss, 0)
	noErr(t, err)
	if tb.Set || tb.From != c.branchID || !slices.Contains(tb.Cashier, app.PermCheckoutDiscount) || len(tb.Stores) != 2 ||
		!tb.Stores[0].Same || tb.Stores[1].Same || tb.Stores[1].Diff == 0 {
		t.Fatalf("the page before the first push: %+v", tb)
	}

	// pushed, stores may not change theirs
	tb, err = a.HQPushPerms(ctx, boss, app.HQPermsInput{Cashier: tb.Cashier, Manager: tb.Manager})
	noErr(t, err)
	if !tb.Set || tb.StoreOwn || tb.PushedAt == nil || !tb.Stores[0].Same || !tb.Stores[1].Same {
		t.Fatalf("after the push: %+v", tb)
	}
	second, err := a.RolePerms(ctx, c.b2)
	noErr(t, err)
	if !slices.Contains(second.Cashier, app.PermCheckoutDiscount) || second.HQ == nil || !second.HQ.Locked || second.UpdatedBy == "" {
		t.Fatalf("the second store's table: %+v", second)
	}
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM role_perm_log WHERE branch_id=$1 AND actor_id=$2`, c.b2, c.boss.ID).Scan(&logged))
	if logged != 1 {
		t.Fatalf("the second store's change log: %d", logged)
	}
	_, err = a.SaveRolePerms(ctx, c.boss.ID, c.b2, app.RolePermsInput{Cashier: first.Cashier, Manager: first.Manager})
	wantCode(t, err, "HQ_PERMS")
	err = a.CopyRolePerms(ctx, c.boss, c.branchID, []int64{c.b2})
	wantCode(t, err, "HQ_PERMS")

	// a store opened afterwards takes the head office's table
	b3, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Third", Slug: uniq("b")})
	noErr(t, err)
	third, err := a.RolePerms(ctx, b3)
	noErr(t, err)
	if !slices.Contains(third.Cashier, app.PermCheckoutDiscount) || !slices.Equal(third.Manager, second.Manager) {
		t.Fatalf("the third store: %+v", third)
	}
	pv, err := a.HQCopyPreview(ctx, c.scope(t, c.login(t, c.ownerName)), c.branchID)
	noErr(t, err)
	if !pv.HQPerms {
		t.Fatalf("the opening wizard says the table comes from the head office: %+v", pv)
	}

	// stores may change theirs: the next push puts them back
	_, err = a.HQPushPerms(ctx, boss, app.HQPermsInput{Cashier: tb.Cashier, Manager: tb.Manager, StoreOwn: true})
	noErr(t, err)
	_, err = a.SaveRolePerms(ctx, c.boss.ID, c.b2, app.RolePermsInput{Cashier: first.Cashier, Manager: first.Manager})
	noErr(t, err)
	tb, err = a.HQPermsTable(ctx, c.scope(t, c.login(t, c.ownerName)), 0)
	noErr(t, err)
	if i := slices.IndexFunc(tb.Stores, func(x app.HQPermsStore) bool { return x.BranchID == c.b2 }); i < 0 || tb.Stores[i].Same {
		t.Fatalf("the second store changed its own: %+v", tb.Stores)
	}

	// who may: the boss and the administrator; not an area manager or finance
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "二店", Branches: []int64{c.b2}})
	noErr(t, err)
	areaName := uniq("area")
	area, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Mark", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	_, err = a.HQPermsTable(ctx, c.scope(t, c.login(t, areaName)), 0)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQPushPerms(ctx, boss, app.HQPermsInput{Cashier: []string{"nope"}, Manager: tb.Manager})
	wantCode(t, err, "VALIDATION")
}

// LS6 carried to the reconciliation and the bill (§12.3): each store's line
// is its own pages' figures for the same days; several stores together are
// those added up, method by method.
func TestHQFinance(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)

	// the second store sells soup 120.00 and rice 45.00, no tax, no service charge
	_, err := a.SaveSettings(ctx, c.b2, app.SettingsInput{Name: "Second", AcceptTimeoutMinutes: 10, PickupEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	cat, err := a.SaveCategory(ctx, c.b2, 0, app.CategoryInput{Name: "C"})
	noErr(t, err)
	soup, err := a.SaveItem(ctx, c.b2, 0, app.ItemInput{Name: "汤", Price: 12000, CategoryID: cat, Published: true})
	noErr(t, err)
	rice, err := a.SaveItem(ctx, c.b2, 0, app.ItemInput{Name: "饭", Price: 4500, CategoryID: cat, Published: true})
	noErr(t, err)

	table := func(branchID int64, name, pay string, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, c.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(lines...), c.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: pay, AmountReceived: bill.Order.Totals.Total,
			ExpectedManifest: bill.Order.ManifestVersion}, c.staff)
		noErr(t, err)
		checked(t, "连锁合并对账 "+name, bill.Order.ID)
		return bill.Order
	}
	// first store (tax 12% inside the price, service charge 5%): two tables of two waters
	o1 := table(c.branchID, "F1", "cash", app.QuoteLineInput{ItemID: c.water, Qty: 2})
	o2 := table(c.branchID, "F2", "cash", app.QuoteLineInput{ItemID: c.water, Qty: 2})
	// second store: soup by card, two rice in cash
	o3 := table(c.b2, "S1", "card", app.QuoteLineInput{ItemID: soup, Qty: 1})
	o4 := table(c.b2, "S2", "cash", app.QuoteLineInput{ItemID: rice, Qty: 2})
	// hand-worked: 2 × 30.00 = 60.00, service charge 5% = 3.00, tax inside: 63.00 a table
	if o1.Totals.Total != 6300 || o2.Totals.Total != 6300 {
		t.Fatalf("the first store's tables: %d, %d, hand-worked 63.00", o1.Totals.Total, o2.Totals.Total)
	}
	if o3.Totals.Total != 12000 || o4.Totals.Total != 9000 {
		t.Fatalf("the second store's tables: %d, %d, hand-worked 120.00 and 2 × 45.00 = 90.00", o3.Totals.Total, o4.Totals.Total)
	}
	// a pickup at the first store, picked up: on the bill
	p := c.place(t, "pickup", []app.QuoteLineInput{{ItemID: c.water, Qty: 1}})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status='picked_up', completed_at=now() WHERE id=$1`, p.ID)
	noErr(t, err)

	b, err := a.BranchByID(ctx, c.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format(time.DateOnly)
	fin, err := a.HQFinanceOf(ctx, boss, 0, nil, today, today)
	noErr(t, err)
	if len(fin.Stores) != 2 || len(fin.Sums) != 1 || fin.Sums[0].Stores != 2 {
		t.Fatalf("two stores, one currency: %+v", fin)
	}
	var count int
	var total, food int64
	for _, st := range fin.Stores {
		r, err := a.Reconciliation(ctx, st.BranchID, nil, today, today)
		noErr(t, err)
		bs, err := a.BillSummary(ctx, st.BranchID, nil, today, today)
		noErr(t, err)
		if st.Recon.Total != r.Total || st.Recon.Count != r.Count || st.Recon.Net != r.Net || st.Recon.Refunds != r.Refunds.Total ||
			st.Recon.Discounts != r.Discounts.Total || st.Bill.Orders != bs.Orders || st.Bill.Paid != bs.Paid || st.Bill.Food != bs.Food ||
			st.Bill.Takings != bs.Takings {
			t.Fatalf("store %d is its own pages' figures: %+v, reconciliation %d/%d, bill %+v", st.BranchID, st, r.Total, r.Count, bs)
		}
		count += r.Count
		total += r.Total
		food += bs.Food
	}
	// hand-worked: the first store 63.00 + 63.00 = 126.00 in cash, the
	// second 120.00 by card and 90.00 in cash; together 336.00 from 4
	// tables, cash 126.00 + 90.00 = 216.00 from 3, card 120.00 from 1
	sum := fin.Sums[0]
	if fin.Stores[0].Recon.Total != 12600 || fin.Stores[1].Recon.Total != 21000 || sum.Recon.Total != 33600 || sum.Recon.Count != 4 ||
		sum.Recon.Total != total || sum.Recon.Count != count {
		t.Fatalf("added up (LS6): %+v, the stores' %d/%d", sum.Recon, total, count)
	}
	pay := map[string]app.HQFinMethod{}
	for _, m := range sum.Methods {
		pay[m.PayType] = m
	}
	if pay["cash"].Amount != 21600 || pay["cash"].Count != 3 || pay["card"].Amount != 12000 || pay["card"].Count != 1 {
		t.Fatalf("by method: %+v", sum.Methods)
	}
	// the bill: the pickup of one water at 30.00 at full price
	if sum.Bill.Orders != 1 || sum.Bill.Food != 3000 || sum.Bill.Food != food {
		t.Fatalf("the bill added up: %+v", sum.Bill)
	}

	// one store picked; a group; an area manager sees theirs only
	one, err := a.HQFinanceOf(ctx, boss, 0, []int64{c.b2}, today, today)
	noErr(t, err)
	if len(one.Stores) != 1 || one.Sums[0].Recon.Total != 21000 {
		t.Fatalf("one store: %+v", one)
	}
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "一店", Branches: []int64{c.branchID}})
	noErr(t, err)
	grp, err := a.HQFinanceOf(ctx, boss, g, nil, today, today)
	noErr(t, err)
	if len(grp.Stores) != 1 || grp.Stores[0].BranchID != c.branchID {
		t.Fatalf("one group: %+v", grp.Stores)
	}
	areaName := uniq("area")
	area, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Mark", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	ar, err := a.HQFinanceOf(ctx, c.scope(t, c.login(t, areaName)), 0, []int64{c.branchID, c.b2}, today, today)
	noErr(t, err)
	if len(ar.Stores) != 1 || ar.Stores[0].BranchID != c.branchID {
		t.Fatalf("the area manager's stores only: %+v", ar.Stores)
	}
	_, err = a.HQFinanceOf(ctx, boss, 0, nil, today, "2020-01-01")
	wantCode(t, err, "VALIDATION")
}
