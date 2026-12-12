package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// chain is a merchant with two stores (docs/CHAIN_DESIGN.md): the first
// with the test menu, the second opened by the platform.
type chain struct {
	*store
	mid, b2 int64
	boss    *app.User
}

func newChain(t *testing.T) *chain {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	c := &chain{store: newStore(t, true)}
	c.mid, _ = merchantOf(t, c.branchID)
	// one store: no head office (Q2)
	_, u, err := a.Login(ctx, c.ownerName, "password1")
	noErr(t, err)
	if len(u.HQ) != 0 || !u.InOffice() {
		t.Fatalf("a merchant with one store has no head office: %+v", u.HQ)
	}
	c.b2, err = a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Second", Slug: uniq("b")})
	noErr(t, err)
	c.boss = c.login(t, c.ownerName)
	if len(c.boss.HQ) != 1 || c.boss.HQ[0].Role != app.HQBoss || c.boss.HQ[0].Stores != 2 ||
		!slices.Equal(c.boss.HQ[0].Branches, []int64{c.branchID, c.b2}) || c.boss.RoleIn(c.b2) != "owner" {
		t.Fatalf("the boss of two stores: %+v %+v", c.boss.HQ, c.boss.Roles)
	}
	return c
}

func (c *chain) login(t *testing.T, username string) *app.User {
	t.Helper()
	_, u, err := testApp.Login(context.Background(), username, "password1")
	noErr(t, err)
	return u
}

func (c *chain) scope(t *testing.T, u *app.User) *app.HQScope {
	t.Helper()
	s, err := testApp.HQScopeFor(context.Background(), u, c.mid)
	noErr(t, err)
	return s
}

func roleRow(t *testing.T, userID, branchID int64) (role, via, base string) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT role, COALESCE(via, ''), COALESCE(base_role, '') FROM user_branch_roles
		WHERE user_id=$1 AND branch_id=$2`, userID, branchID).Scan(&role, &via, &base)
	if err != nil {
		return "", "", ""
	}
	return
}

// Head office roles reach the stores as store roles, and come off again
// (§5.1, §11): the area manager is a manager in the stores of their group,
// their own role underneath comes back; the store cannot change them.
func TestHQRoles(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	if !boss.All || !boss.Can(app.PermHQOpen) || boss.ReadOnly {
		t.Fatalf("boss scope: %+v", boss)
	}
	cashierName := uniq("c")
	cashier, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: cashierName, Password: "password1", DisplayName: "Mia", Role: "cashier"})
	noErr(t, err)

	// a group of the first store; an area manager needs a group
	_, err = a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: " ", Branches: []int64{c.branchID}})
	wantCode(t, err, "VALIDATION")
	g1, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "马尼拉区", Branches: []int64{c.branchID}})
	noErr(t, err)
	_, err = a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "马尼拉区", Branches: []int64{c.b2}})
	wantCode(t, err, "GROUP_NAME_TAKEN")
	other := newStore(t, true)
	_, err = a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "别人", Branches: []int64{other.branchID}})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: cashier, Role: app.HQArea})
	wantCode(t, err, "HQ_AREA_GROUPS")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: other.rider1, Role: app.HQFinance})
	wantCode(t, err, "NOT_FOUND")

	// the cashier becomes the area manager of 马尼拉区: a manager at the
	// first store, their cashier role kept underneath
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: cashier, Role: app.HQArea, GroupIDs: []int64{g1}})
	noErr(t, err)
	if r, via, base := roleRow(t, cashier, c.branchID); r != "manager" || via != "area" || base != "cashier" {
		t.Fatalf("area manager at the store: %s %s %s", r, via, base)
	}
	u := c.login(t, cashierName)
	if u.RoleIn(c.branchID) != "manager" || u.RoleIn(c.b2) != "" || len(u.HQ) != 1 || u.HQ[0].Role != app.HQArea ||
		!slices.Equal(u.HQ[0].Branches, []int64{c.branchID}) || !slices.Equal(u.HQ[0].Groups, []string{"马尼拉区"}) {
		t.Fatalf("area manager: %+v %+v", u.Roles, u.HQ)
	}
	area := c.scope(t, u)
	if area.All || area.Has(c.b2) || !area.Can(app.PermHQStaff) || area.Can(app.PermHQStores) {
		t.Fatalf("area scope: %+v", area)
	}
	// the store's own staff page cannot change or remove the head office's role
	owner := c.boss
	wantCode(t, a.UpdateStaff(ctx, c.branchID, cashier, app.StaffPatch{Role: ptr("staff")}, owner), "HQ_ROLE")
	wantCode(t, a.DeleteStaff(ctx, c.branchID, cashier, owner), "HQ_ROLE")
	list, err := a.ListStaff(ctx, c.branchID)
	noErr(t, err)
	if i := slices.IndexFunc(list, func(m app.StaffMember) bool { return m.ID == cashier }); i < 0 || list[i].Via != "area" {
		t.Fatalf("the staff page marks the head office's role: %+v", list)
	}
	// only the boss gives roles
	_, err = a.SaveHQRole(ctx, area, app.HQRoleInput{UserID: cashier, Role: app.HQBoss})
	wantCode(t, err, "BOSS_ONLY")

	// the group takes the second store too: the area manager reaches it
	_, err = a.SaveStoreGroup(ctx, boss, g1, app.StoreGroupInput{Name: "马尼拉区", Branches: []int64{c.branchID, c.b2}})
	noErr(t, err)
	if r, via, base := roleRow(t, cashier, c.b2); r != "manager" || via != "area" || base != "" {
		t.Fatalf("area manager at the second store: %s %s %s", r, via, base)
	}
	// the group cannot go while it is the area manager's only one
	wantCode(t, a.DeleteStoreGroup(ctx, boss, g1), "GROUP_IN_USE")

	// finance: an account of the head office's own, at no store
	finName := uniq("fin")
	fin, err := a.SaveHQRole(ctx, boss, app.HQRoleInput{Role: app.HQFinance,
		New: &app.NewUser{Username: finName, Password: "password1", DisplayName: "Anna"}})
	noErr(t, err)
	fu := c.login(t, finName)
	if len(fu.Roles) != 0 || len(fu.HQ) != 1 || fu.HQ[0].Role != app.HQFinance || !fu.InOffice() ||
		!slices.Equal(fu.HQ[0].Perms, []string{app.PermHQFinance}) {
		t.Fatalf("finance: %+v %+v", fu.Roles, fu.HQ)
	}

	// an administrator: a manager everywhere, with what the boss ticked
	admName := uniq("adm")
	adm, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: admName, Password: "password1", DisplayName: "Wang", Role: "staff"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: adm, Role: app.HQAdmin, Perms: []string{app.PermHQStores, "hq.nope"}})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: adm, Role: app.HQAdmin, Perms: []string{app.PermHQStores}})
	noErr(t, err)
	au := c.login(t, admName)
	as := c.scope(t, au)
	if au.RoleIn(c.branchID) != "manager" || au.RoleIn(c.b2) != "manager" || !as.All || !as.Can(app.PermHQStores) || as.Can(app.PermHQOpen) {
		t.Fatalf("administrator: %+v %+v", au.Roles, as)
	}
	l, err := a.ListHQRoles(ctx, boss)
	noErr(t, err)
	if len(l.People) != 4 || l.People[0].Role != app.HQBoss || l.People[1].Role != app.HQAdmin || l.People[2].Role != app.HQArea ||
		l.People[3].Role != app.HQFinance || l.People[2].Stores != 2 || l.People[3].UserID != fin {
		t.Fatalf("roles list: %+v", l.People)
	}

	// the last boss stays; a second boss lets the first go
	wantCode(t, a.DeleteHQRole(ctx, boss, c.boss.ID), "LAST_BOSS")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: c.boss.ID, Role: app.HQAdmin})
	wantCode(t, err, "LAST_BOSS")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: adm, Role: app.HQBoss})
	noErr(t, err)
	if r, via, _ := roleRow(t, adm, c.b2); r != "owner" || via != "boss" {
		t.Fatalf("a new boss owns the stores: %s %s", r, via)
	}
	newBoss := c.scope(t, c.login(t, admName))
	_, err = a.SaveHQRole(ctx, newBoss, app.HQRoleInput{UserID: c.boss.ID, Role: app.HQAdmin, Perms: []string{app.PermHQStaff}})
	noErr(t, err)
	// the first store was the old boss's own before: they own it still; the
	// second they run as an administrator
	if r, via, base := roleRow(t, c.boss.ID, c.branchID); r != "owner" || via != "" || base != "" {
		t.Fatalf("the old boss at their own store: %s %s %s", r, via, base)
	}
	if r, via, _ := roleRow(t, c.boss.ID, c.b2); r != "manager" || via != "admin" {
		t.Fatalf("the old boss at the second store: %s %s", r, via)
	}

	// the area role goes: the cashier is a cashier again, and gone from the second store
	noErr(t, a.DeleteHQRole(ctx, newBoss, cashier))
	if r, via, base := roleRow(t, cashier, c.branchID); r != "cashier" || via != "" || base != "" {
		t.Fatalf("the cashier back: %s %s %s", r, via, base)
	}
	if r, _, _ := roleRow(t, cashier, c.b2); r != "" {
		t.Fatalf("the second store's role should go with the area role, got %s", r)
	}
	noErr(t, a.DeleteStoreGroup(ctx, newBoss, g1))

	// a store opened later: the bosses own it, the administrator manages it
	b3, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Third", Slug: uniq("b")})
	noErr(t, err)
	if r, via, _ := roleRow(t, adm, b3); r != "owner" || via != "boss" {
		t.Fatalf("boss at a new store: %s %s", r, via)
	}
	if r, via, _ := roleRow(t, c.boss.ID, b3); r != "manager" || via != "admin" {
		t.Fatalf("administrator at a new store: %s %s", r, via)
	}

	// someone of another merchant finds nothing here; the platform reads
	ou := c.login(t, other.ownerName)
	_, err = a.HQScopeFor(ctx, ou, c.mid)
	wantCode(t, err, "NOT_FOUND")
}

// The head office's home (§12.1): each store's takings are its own
// reconciliation, a currency's total is the stores added up (LS6); a store
// paused for more than an hour is on the list of what needs the boss.
func TestHQOverview(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	b, err := a.BranchByID(ctx, c.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format(time.DateOnly)

	paid := func(name string) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, c.branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, c.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: c.water, Qty: 2}), c.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: "cash", AmountReceived: 1000000,
			ExpectedManifest: bill.Order.ManifestVersion}, c.staff)
		noErr(t, err)
		return bill.Order
	}
	o1, o2 := paid("H1"), paid("H2")
	c.place(t, "pickup", []app.QuoteLineInput{{ItemID: c.tea, Qty: 1}}) // not paid yet: in progress
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, c.b2)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused_at = now() - interval '90 minutes' WHERE id=$1`, c.b2)
	noErr(t, err)

	ov, err := a.HQOverviewOf(ctx, boss, c.boss, "today", 0, time.Now())
	noErr(t, err)
	if len(ov.Stores) != 2 || len(ov.Totals) != 1 {
		t.Fatalf("overview: %+v", ov)
	}
	var sum int64
	var orders int
	for _, d := range ov.Stores {
		r, err := a.Reconciliation(ctx, d.BranchID, nil, today, today)
		noErr(t, err)
		if d.Sales != r.Total || d.Orders != r.Count || d.From != today || d.To != today {
			t.Fatalf("store %d: %+v, reconciliation %d/%d", d.BranchID, d, r.Total, r.Count)
		}
		sum += r.Total
		orders += r.Count
	}
	first := ov.Stores[0]
	if first.Sales != o1.Totals.Total+o2.Totals.Total || first.Orders != 2 || first.Avg != (first.Sales+1)/2 || first.InProgress != 1 ||
		len(first.Hours) != 24 || first.Status != "open" {
		t.Fatalf("first store: %+v", first)
	}
	// the average, rounded to the cent: the total over the orders (LS6)
	if tot := ov.Totals[0]; tot.Sales != sum || tot.Orders != orders || tot.Stores != 2 || tot.Currency != b.Currency ||
		tot.Avg != (sum+int64(orders)/2)/int64(orders) {
		t.Fatalf("total is the stores added up (LS6): %+v, want %d/%d", tot, sum, orders)
	}
	if ov.Stores[1].Status != "paused" {
		t.Fatalf("second store: %+v", ov.Stores[1])
	}
	i := slices.IndexFunc(ov.Todos, func(x app.HQTodo) bool { return x.Kind == "paused" && x.BranchID == c.b2 })
	if i < 0 || ov.Todos[i].Minutes < 89 || !ov.Todos[i].Warn {
		t.Fatalf("todos: %+v", ov.Todos)
	}

	// one group: its stores only; an area manager sees theirs only
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: "二店", Branches: []int64{c.b2}})
	noErr(t, err)
	ov, err = a.HQOverviewOf(ctx, boss, c.boss, "week", g, time.Now())
	noErr(t, err)
	if len(ov.Stores) != 1 || ov.Stores[0].BranchID != c.b2 || ov.Stores[0].Hours != nil {
		t.Fatalf("one group: %+v", ov.Stores)
	}
	_, err = a.HQOverviewOf(ctx, boss, c.boss, "year", 0, time.Now())
	wantCode(t, err, "VALIDATION")
	mgrName := uniq("m")
	mgr, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: mgrName, Password: "password1", DisplayName: "Joy", Role: "manager"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: mgr, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	mu := c.login(t, mgrName)
	ov, err = a.HQOverviewOf(ctx, c.scope(t, mu), mu, "today", 0, time.Now())
	noErr(t, err)
	if len(ov.Stores) != 1 || ov.Stores[0].BranchID != c.b2 {
		t.Fatalf("the area manager sees their stores only: %+v", ov.Stores)
	}
	// a manager of their own who becomes the area manager of their store keeps it as their own
	if r, via, base := roleRow(t, mgr, c.b2); r != "manager" || via != "area" || base != "manager" {
		t.Fatalf("manager under the area role: %s %s %s", r, via, base)
	}
	// the stores page
	st, err := a.HQStoreList(ctx, boss)
	noErr(t, err)
	if len(st.Stores) != 2 || st.Merchant.Stores != 2 || len(st.Groups) != 1 || !slices.Equal(st.Groups[0].Areas, []string{"Joy"}) ||
		!slices.Equal(st.Stores[1].Groups, []int64{g}) {
		t.Fatalf("stores page: %+v", st)
	}
}
