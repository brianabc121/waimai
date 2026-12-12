package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func ptrF(f float64) *float64 { return &f }

// manila is a place in the Philippines for a new store.
func manila() app.SignupPlace {
	return app.SignupPlace{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Makati",
		Address: "1 Ayala Ave", Lat: ptrF(14.5547), Lng: ptrF(121.0244)}
}

// Opening a store from the head office (docs/CHAIN_DESIGN.md §6.3, Q3, Q4):
// copied from a store of the merchant, the goods, their sizes and own
// prices, the settings, the permissions and the tables come along and a
// goods costs the same at both stores; the platform can stop it or cap the
// number of stores; closing waits until nothing is open (§6.4).
func TestHQOpenStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)

	// the old store: a size template, a goods with its own price for the
	// large size, a table, the order takers may see the reports
	cat := findItem(mustStorefront(t, c.slug), c.tea).CategoryID
	size, err := a.SaveOptionTemplate(ctx, c.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯", Preset: true}, {Name: "大杯", Price: 2000}}})
	noErr(t, err)
	x := tplItems(t, c.branchID, size)
	tpl := []int64{size}
	p3000 := int64(3000)
	_, err = a.SaveItem(ctx, c.branchID, 0, app.ItemInput{CategoryID: cat, Name: "芝士奶盖", Price: 15000, Published: true,
		PickupAvailable: true, TemplateIDs: &tpl, TemplateOverrides: &[]app.OptionOverride{{TemplateItemID: x["大杯"], Price: &p3000}}})
	noErr(t, err)
	_, err = a.SaveTable(ctx, c.branchID, 0, app.TableInput{Name: "A1", Active: true, Area: "大厅", Seats: 6})
	noErr(t, err)
	rp, err := a.RolePerms(ctx, c.branchID)
	noErr(t, err)
	_, err = a.SaveRolePerms(ctx, c.boss.ID, c.branchID, app.RolePermsInput{Cashier: append(rp.Cashier, app.PermCheckoutDiscount), Manager: rp.Manager})
	noErr(t, err)
	cashier, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: uniq("c"), Password: "password1", DisplayName: "Mia", Role: "cashier"})
	noErr(t, err)
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("区"), Branches: []int64{c.b2}})
	noErr(t, err)
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)

	in := app.HQOpenInput{Name: "BGC 店", Modes: []string{"pickup", "delivery"}, Place: manila(), From: c.branchID,
		Copy: app.HQCopy{Settings: true, Items: true, Perms: true, Tables: true}, Groups: []int64{g},
		Manager: &app.HQOpenPerson{New: &app.NewUser{Username: uniq("mgr"), Password: "password1", DisplayName: "Leo"}},
		People:  []app.HQOpenPerson{{UserID: cashier, Role: "cashier"}, {UserID: c.rider1, Role: "staff"}}}

	// who may: the boss; an administrator only when ticked; never finance or an area manager
	finName := uniq("fin")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{Role: app.HQFinance,
		New: &app.NewUser{Username: finName, Password: "password1", DisplayName: "Fin"}})
	noErr(t, err)
	_, err = a.HQOpenStore(ctx, c.scope(t, c.login(t, finName)), in)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQOpenStore(ctx, c.scope(t, c.login(t, areaName)), in)
	wantCode(t, err, "FORBIDDEN")

	// the platform stops it, or caps the stores
	noErr(t, a.AdminSetChain(ctx, adminActor(t), c.mid, app.AdminChainInput{SelfOpen: false}))
	_, err = a.HQOpenStore(ctx, boss, in)
	wantCode(t, err, "SELF_OPEN_OFF")
	two := 2
	noErr(t, a.AdminSetChain(ctx, adminActor(t), c.mid, app.AdminChainInput{SelfOpen: true, MaxStores: &two}))
	_, err = a.HQOpenStore(ctx, boss, in)
	wantCode(t, err, "MAX_STORES")
	noErr(t, a.AdminSetChain(ctx, adminActor(t), c.mid, app.AdminChainInput{SelfOpen: true}))

	// goods carry prices: not into a store of other money
	sg := in
	sg.Place = app.SignupPlace{CountryCode: "SG", Country: "Singapore", City: "Singapore", Address: "1 Orchard Rd",
		Lat: ptrF(1.3048), Lng: ptrF(103.8318)}
	_, err = a.HQOpenStore(ctx, boss, sg)
	wantCode(t, err, "COPY_CURRENCY")

	pv, err := a.HQCopyPreview(ctx, boss, c.branchID)
	noErr(t, err)
	if pv.Items != 5 || pv.Templates != 1 || pv.Tables != 1 || !pv.PermsOwn || pv.TaxRateBP != 1200 || pv.Currency != "PHP" {
		t.Fatalf("what the old store gives: %+v", pv)
	}
	_, err = a.HQCopyPreview(ctx, c.scope(t, c.login(t, finName)), c.branchID)
	wantCode(t, err, "FORBIDDEN")
	ppl, err := a.HQPeople(ctx, boss, "")
	noErr(t, err)
	if len(ppl) < 4 {
		t.Fatalf("people of the stores: %+v", ppl)
	}

	out, err := a.HQOpenStore(ctx, boss, in)
	noErr(t, err)
	if out.Items < 5 || out.Templates < 2 || out.Tables != 1 || out.People != 3 || out.Currency != "PHP" {
		t.Fatalf("opened: %+v", out)
	}
	nb := out.BranchID
	var preparing bool
	var tax, svc int
	var pack int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT opened_at IS NULL, tax_rate_bp, service_charge_bp, packaging_fee FROM branches WHERE id=$1`, nb).
		Scan(&preparing, &tax, &svc, &pack))
	if !preparing || tax != 1200 || svc != 500 || pack != 1000 {
		t.Fatalf("the new store is getting ready with the old one's settings: %v %d %d %d", preparing, tax, svc, pack)
	}
	// its people: the bosses own it, the group's area manager manages it,
	// the new manager and the order taker brought along
	if r, via, _ := roleRow(t, c.boss.ID, nb); r != "owner" || via != "boss" {
		t.Fatalf("boss at the new store: %s %s", r, via)
	}
	if r, via, _ := roleRow(t, area, nb); r != "manager" || via != "area" {
		t.Fatalf("area manager at the new store: %s %s", r, via)
	}
	if r, _, _ := roleRow(t, cashier, nb); r != "cashier" {
		t.Fatalf("order taker brought along: %s", r)
	}
	var rides bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts WHERE user_id=$1 AND branch_id=$2 AND kind='rider')`,
		c.rider1, nb).Scan(&rides))
	if !rides {
		t.Fatal("a rider brought along rides at the new store too")
	}
	var mgr string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.display_name FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND r.role='manager' AND r.via IS NULL`, nb).Scan(&mgr))
	if mgr != "Leo" {
		t.Fatalf("store manager: %q", mgr)
	}
	nrp, err := a.RolePerms(ctx, nb)
	noErr(t, err)
	if !slices.Contains(nrp.Cashier, app.PermCheckoutDiscount) {
		t.Fatalf("the order takers' permissions: %v", nrp.Cashier)
	}
	var tables, perms int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dining_tables WHERE branch_id=$1 AND seats=6 AND area='大厅'),
		(SELECT count(*) FROM branch_role_perms WHERE branch_id=$1)`, nb).Scan(&tables, &perms))
	if tables != 1 || perms != 1 {
		t.Fatalf("tables %d, permission rows %d", tables, perms)
	}

	// the same goods cost the same at both stores (the engine and the
	// order's snapshot are untouched: a copy is a store's own goods)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET opened_at=now(), open_time='00:00', close_time='00:00' WHERE id=$1`, nb)
	noErr(t, err)
	var newSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, nb).Scan(&newSlug))
	if newSlug != out.Slug {
		t.Fatalf("slug %q vs %q", newSlug, out.Slug)
	}
	quote := func(slug string) *app.Quote {
		t.Helper()
		sf := mustStorefront(t, slug)
		var ch, ck *app.Item
		for _, cat := range sf.Categories {
			for i := range cat.Items {
				switch cat.Items[i].Name {
				case "chicken":
					ch = &cat.Items[i]
				case "芝士奶盖":
					ck = &cat.Items[i]
				}
			}
		}
		if ch == nil || ck == nil {
			t.Fatalf("goods at %s: %+v", slug, sf.Categories)
		}
		q, err := a.CreateQuote(ctx, slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
			{ItemID: ch.ID, Qty: 2, OptionIDs: []int64{optionOf(groupOf(ch, "spice"), "hot").ID}},
			{ItemID: ck.ID, Qty: 1, OptionIDs: []int64{optionOf(groupOf(ck, "杯型"), "大杯").ID}}}}, "+639170000001")
		noErr(t, err)
		return q
	}
	q1, q2 := quote(c.slug), quote(newSlug)
	// 2 × (169.00 + 10.00) + (150.00 + 30.00) = 538.00, 5% service, 12% tax in
	if q1.Totals.Subtotal != 53800 || q2.Totals.Subtotal != q1.Totals.Subtotal || q2.Totals.Total != q1.Totals.Total ||
		q2.Totals.TaxAmount != q1.Totals.TaxAmount || q2.Totals.ServiceCharge != q1.Totals.ServiceCharge {
		t.Fatalf("old %+v new %+v", q1.Totals, q2.Totals)
	}

	// an order at the new store passes the pricing check, as the old store's
	// does; rejected, it leaves nothing open there
	p2, err := a.PlaceOrder(ctx, newSlug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q2.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	checked(t, "开分店复制的商品下单", p2.OrderID)
	_, err = a.Reject(ctx, p2.OrderID, 0, "test", c.staff)
	noErr(t, err)
	checked(t, "新店拒单", p2.OrderID)

	// closing: not while an order is open, not the last store
	o := c.place(t, "pickup", []app.QuoteLineInput{{ItemID: c.tea, Qty: 1}})
	blk, err := a.HQCloseCheck(ctx, boss, c.branchID)
	noErr(t, err)
	if blk.Orders != 1 {
		t.Fatalf("close check: %+v", blk)
	}
	wantCode(t, a.HQCloseStore(ctx, boss, c.branchID), "CLOSE_BLOCKED")
	_ = o
	noErr(t, a.HQCloseStore(ctx, boss, c.b2))
	st, err := a.HQStoreList(ctx, c.scope(t, c.login(t, c.ownerName)))
	noErr(t, err)
	if len(st.Stores) != 2 || len(st.Closed) != 1 || st.Closed[0].ID != c.b2 {
		t.Fatalf("after closing: %d open, closed %+v", len(st.Stores), st.Closed)
	}
	// the area manager's only store was the closed one: no head office now
	if r, _, _ := roleRow(t, area, c.b2); r != "cashier" {
		t.Fatalf("the closed store keeps its records: %q", r)
	}
	noErr(t, a.HQCloseStore(ctx, boss, nb))
	wantCode(t, a.HQCloseStore(ctx, boss, c.branchID), "LAST_STORE")
	ch, err := a.GetMerchant(ctx, c.mid)
	noErr(t, err)
	if ch.Chain == nil || !ch.Chain.SelfOpen || ch.Chain.Stores != 1 || len(ch.Chain.Closed) != 2 {
		t.Fatalf("platform's chain block: %+v", ch.Chain)
	}
}

// A store the platform deletes leaves the head office as a closed one does
// (§6.4): out of its groups, the head office's rows there gone.
func TestHQPlatformDeletesStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("区"), Branches: []int64{c.b2}})
	noErr(t, err)
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, c.b2, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	if r, via, _ := roleRow(t, area, c.b2); r != "manager" || via != "area" {
		t.Fatalf("area manager: %s %s", r, via)
	}
	noErr(t, a.DeleteBranch(ctx, adminActor(t), c.b2))
	if r, via, _ := roleRow(t, area, c.b2); r != "cashier" || via != "" {
		t.Fatalf("their own role stays as the store's record: %s %s", r, via)
	}
	if r, _, _ := roleRow(t, c.boss.ID, c.b2); r != "" {
		t.Fatalf("the boss owned it by the head office only: %q", r)
	}
	var members int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM store_group_members WHERE branch_id=$1`, c.b2).Scan(&members))
	if members != 0 {
		t.Fatalf("still in %d groups", members)
	}
}

// B-S37 (rule W45): customers' money at a store keeps it from closing, and
// trying posts nothing. A store of a chain sells the ₱1,000 tier (₱200
// given): 1,000.00 + 200.00 = 1,200.00 held there, the close check shows
// that, closing is refused, the books are as they were.
func TestBalanceSampleChainCloseHeld(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	mid, _ := merchantOf(t, s.branchID)
	_, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "Second", Slug: uniq("b")})
	noErr(t, err)
	_, u, err := a.Login(ctx, s.ownerName, "password1")
	noErr(t, err)
	boss, err := a.HQScopeFor(ctx, u, mid)
	noErr(t, err)
	cust, _ := customer(t)
	s.topupByCode(t, cust, s.big)

	blk, err := a.HQCloseCheck(ctx, boss, s.branchID)
	noErr(t, err)
	if blk.Credit != 120000 || blk.Orders != 0 || blk.Staff || blk.Supplier != 0 || blk.Currency != "PHP" {
		t.Fatalf("close check: %+v, hand-worked 1,200.00 held", blk)
	}
	var before, after int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_postings`).Scan(&before))
	wantCode(t, a.HQCloseStore(ctx, boss, s.branchID), "CLOSE_BLOCKED")
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_postings`).Scan(&after))
	var gone bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM branches WHERE id=$1`, s.branchID).Scan(&gone))
	if gone || after != before {
		t.Fatalf("a refused close changes nothing: closed %v, postings %d → %d", gone, before, after)
	}
	walletClean(t)
}
