package app_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// keptTotals is what is kept of a member once the worker had its turn.
func keptTotals(t *testing.T, member int64) (orders int, spent int64) {
	t.Helper()
	_, err := testApp.SettleMemberTotals(context.Background())
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT orders, spent FROM member_totals WHERE member_id = $1`, member).Scan(&orders, &spent))
	return orders, spent
}

// S80: what the list of members sorts by is what their orders come to
// (docs/RECOMPUTE_DESIGN.md CF8). A store without tax or packaging; chicken
// 169.00, tea 69.00, water 30.00. Every amount worked by hand:
//
//	A by staff, 2 tea                138.00  A 138.00, 1 order
//	A on the web, 2 chicken          338.00  A 138 + 338 = 476.00, 2 orders
//	A adds a water to the first       30.00  A 168 + 338 = 506.00
//	B on the web, 3 chicken          507.00  B 507.00: ahead of A by 1.00
//	A one more tea, declined          69.00  while it waits A 575.00, then 506.00 again
//	A's water taken back             −30.00  A 476.00
//	B a tea, B's first refunded      whole   B 507 + 69 = 576.00: a refund leaves the order's total
//	C by staff, 1 water               30.00  C 30.00
//	C's number was wrong: it is D's, from which 1 chicken was ordered
//	                                         C 30 + 169 = 199.00, 2 orders
func TestPricingSampleS80_MemberTotals(t *testing.T) {
	s, other := newStore(t, false), newStore(t, false)
	plainStore(t, s)
	plainStore(t, other)
	ctx, a := context.Background(), testApp
	_, phoneA := customer(t)
	_, phoneB := customer(t)
	_, phoneC := customer(t)
	_, phoneD := customer(t)
	member := func(phone, name string) *app.Member {
		t.Helper()
		m, err := a.SaveMember(ctx, s.branchID, 0, 0, app.MemberInput{Phone: phone, Source: "wechat", Name: name})
		noErr(t, err)
		return m
	}
	byStaff := func(no int, phone string, item int64, qty int) *app.Order {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{No: no, Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: item, Qty: qty}}})
		noErr(t, err)
		return out.Order
	}
	web := func(at *store, phone string, item int64, qty int) *app.Order {
		t.Helper()
		line := app.QuoteLineInput{ItemID: item, Qty: qty}
		if item == at.chicken {
			line.OptionIDs = []int64{at.spiceMild}
		}
		o, err := at.placeAs(t, phone, "pickup", []app.QuoteLineInput{line}, false, nil)
		noErr(t, err)
		return o
	}
	ma, mb := member(phoneA, "A"), member(phoneB, "B")
	is := func(step string, m *app.Member, orders int, spent int64, bills ...*app.Order) {
		t.Helper()
		for _, o := range bills {
			checked(t, "S80 "+step, o.ID)
		}
		if n, sum := keptTotals(t, m.ID); n != orders || sum != spent {
			t.Fatalf("%s: kept %d orders, %d; by hand %d, %d", step, n, sum, orders, spent)
		}
		d, err := a.MemberDetail(ctx, m.ID)
		noErr(t, err)
		if d.Orders != orders || d.Spent != spent || d.Stats.Orders != orders || d.Stats.Spent != spent {
			t.Fatalf("%s: the member's page %d orders, %d (stats %+v); by hand %d, %d", step, d.Orders, d.Spent, d.Stats, orders, spent)
		}
	}
	first := func(step, sort string, want ...*app.Member) {
		t.Helper()
		l, err := a.ListMembers(ctx, app.MemberFilter{BranchID: s.branchID, Sort: sort, Page: app.Page{PageSize: len(want)}})
		noErr(t, err)
		for i, m := range want {
			if l.Items[i].ID != m.ID {
				t.Fatalf("%s by %s: %dth is %s, want %s", step, sort, i+1, l.Items[i].Name, m.Name)
			}
		}
	}
	is("nobody ordered", ma, 0, 0)

	a1 := byStaff(ma.No, phoneA, s.tea, 2)
	is("A by staff", ma, 1, 13800, a1)
	a2 := web(s, phoneA, s.chicken, 2)
	is("A on the web", ma, 2, 13800+33800, a2)
	web(other, phoneA, other.chicken, 1) // another merchant's: not this one's member
	is("A elsewhere", ma, 2, 47600)
	a1, err := staffAddon(ctx, a1.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	is("A adds a water", ma, 2, 16800+33800, a1)

	b1 := web(s, phoneB, s.chicken, 3)
	is("B on the web", mb, 1, 50700, b1)
	first("B 507.00, A 506.00", "spent", mb, ma)
	first("A 2 orders, B 1", "orders", ma, mb)
	first("B ordered last", "recent", mb, ma)

	a3 := web(s, phoneA, s.tea, 1)
	is("A's tea waits", ma, 3, 57500, a3)
	first("A 575.00, B 507.00", "spent", ma, mb)
	a3, err = a.Reject(ctx, a3.ID, 0, "x", s.staff)
	noErr(t, err)
	is("A's tea declined", ma, 2, 50600, a3)

	a1, err = a.GetOrder(ctx, a1.ID)
	noErr(t, err)
	_, err = a.VoidLine(ctx, itemByName(a1, "water").ID, app.VoidInput{ReasonKind: "customer", Reason: "x"}, s.staff, false)
	noErr(t, err)
	is("A's water taken back", ma, 2, 47600, a1)

	b1 = finishPickup(t, b1, s.staff)
	_, _, err = a.Refund(ctx, b1.ID, app.RefundInput{Lines: refundLines(itemByName(b1, "chicken").ID, 3), Reason: "x", Method: "cash"}, s.staff)
	noErr(t, err)
	b2 := web(s, phoneB, s.tea, 1)
	is("B's refund and tea", mb, 2, 50700+6900, b1, b2)

	d1 := web(s, phoneD, s.chicken, 1)
	mc := member(phoneC, "C")
	c1 := byStaff(mc.No, phoneC, s.water, 1)
	is("C by staff", mc, 1, 3000, c1, d1)
	mc, err = a.SaveMember(ctx, s.branchID, 0, 0, app.MemberInput{No: mc.No, Phone: phoneD, Source: "wechat", Name: "C"})
	noErr(t, err)
	is("C gets D's number", mc, 2, 3000+16900)
	first("B 576.00, A 476.00, C 199.00", "spent", mb, ma, mc)
	walletClean(t)
}

// An amount kept that is not what the orders come to: the list goes by the
// orders again, the platform is told once and has it worked out again after
// looking; a count that is wrong is put right by itself (docs/RECOMPUTE_DESIGN.md
// 5.1, Q5).
func TestStoredFaults(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	var members []*app.Member
	for i, qty := range []int{1, 3, 2} {
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: fmt.Sprintf("+63917222000%d", i), Source: "wechat", Name: fmt.Sprint(i)},
			Items:  []app.StaffLine{{ItemID: s.tea, Qty: qty}}})
		noErr(t, err)
		members = append(members, out.Member)
	}
	bySpent := func() (names string) {
		t.Helper()
		l, err := a.ListMembers(ctx, app.MemberFilter{BranchID: s.branchID, Sort: "spent"})
		noErr(t, err)
		for _, m := range l.Items {
			names += m.Name
		}
		return names
	}
	_, spent := keptTotals(t, members[0].ID)
	mine := func() (out []app.StoredFault) {
		t.Helper()
		all, err := a.StoredFaults(ctx)
		noErr(t, err)
		for _, f := range all {
			for _, m := range members {
				if f.RefID == m.ID {
					out = append(out, f)
				}
			}
		}
		return out
	}
	var told []string
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		told = append(told, string(b))
	}))
	defer hook.Close()
	t.Setenv("WALLET_ALERT_WEBHOOK", hook.URL)
	check := func(want int) {
		t.Helper()
		n, err := a.CheckStored(ctx, time.Now(), -1)
		noErr(t, err)
		if n != want {
			t.Fatalf("%d did not match, want %d", n, want)
		}
	}
	check(0)
	if got := bySpent(); got != "120" {
		t.Fatalf("by spent: %s", got)
	}

	// somebody changes the copy: 0 seems to have spent the most
	_, err := a.DB.Exec(ctx, `UPDATE member_totals SET spent = 99999900 WHERE member_id = $1`, members[0].ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE member_totals SET orders = 7 WHERE member_id = $1`, members[1].ID)
	noErr(t, err)
	if got := bySpent(); got != "012" {
		t.Fatalf("by the changed copy: %s", got)
	}
	check(2)
	f := mine()
	if len(f) != 1 || f[0].Kind != "member_spent" || f[0].Stored != "99999900" || f[0].Live != fmt.Sprint(spent) || f[0].Currency != "PHP" {
		t.Fatalf("faults: %+v", f)
	}
	if got := bySpent(); got != "120" {
		t.Fatalf("the list goes by the orders again: %s", got)
	}
	if n, _ := keptTotals(t, members[1].ID); n != 1 {
		t.Fatalf("the count was not put right: %d", n)
	}
	var auto int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_faults WHERE kind = 'member_count' AND ref_id = $1 AND fixed_at IS NOT NULL
		AND fixed_by IS NULL`, members[1].ID).Scan(&auto))
	if auto != 1 {
		t.Fatalf("%d lines of the count put right", auto)
	}
	check(1) // the amount waits for the platform, and is the same fault
	if g := mine(); len(g) != 1 || g[0].ID != f[0].ID {
		t.Fatalf("faults the next night: %+v", g)
	}
	if len(told) != 1 || !strings.Contains(told[0], "stored_faults") || !strings.Contains(told[0], "999999") {
		t.Fatalf("told: %v", told)
	}

	var admin int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin))
	n, err := a.FixStoredFaults(ctx, app.AdminActor{ID: admin}, []int64{f[0].ID})
	noErr(t, err)
	if _, sum := keptTotals(t, members[0].ID); n != 1 || sum != spent || len(mine()) != 0 {
		t.Fatalf("worked out again: %d, %d (want %d), %+v left", n, sum, spent, mine())
	}
	if n, err := a.FixStoredFaults(ctx, app.AdminActor{ID: admin}, []int64{f[0].ID}); err != nil || n != 0 {
		t.Fatalf("twice: %d %v", n, err)
	}
	check(0)
}

// A list takes in the order placed a moment ago however much waits for other
// stores; with a lot of its own waiting it is shown all the same, and is right
// once the worker had its turn.
func TestMemberListSettlesItsOwn(t *testing.T) {
	s, other := newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	var merchant, brand, otherBrand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.merchant_id, r.id FROM branches b JOIN brands r ON r.branch_id = b.id WHERE b.id = $1`, s.branchID).
		Scan(&merchant, &brand))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id = $1`, other.branchID).Scan(&otherBrand))
	order := func(who string, qty int) {
		t.Helper()
		_, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: "+63917333000" + who, Source: "wechat", Name: who},
			Items:  []app.StaffLine{{ItemID: s.tea, Qty: qty}}})
		noErr(t, err)
	}
	waits := func(brand int64) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `INSERT INTO member_totals_due (brand_id) SELECT $1 FROM generate_series(1, 300)`, brand)
		noErr(t, err)
	}
	first := func(f app.MemberFilter, want string) {
		t.Helper()
		f.Sort = "spent"
		l, err := a.ListMembers(ctx, f)
		noErr(t, err)
		if len(l.Items) == 0 || l.Items[0].Name != want {
			t.Fatalf("%+v: %s should be first: %+v", f, want, l.Items)
		}
	}
	waits(otherBrand)
	order("1", 1)
	order("2", 2)
	first(app.MemberFilter{BranchID: s.branchID}, "2")
	order("1", 2)
	first(app.MemberFilter{BrandID: brand}, "1")
	order("2", 2)
	first(app.MemberFilter{MerchantID: merchant}, "2")
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM member_totals_due WHERE brand_id = $1`, otherBrand).Scan(&left))
	if left < 300 {
		t.Fatalf("the other store's are the worker's: %d left", left)
	}

	waits(brand)
	order("1", 3)
	first(app.MemberFilter{BranchID: s.branchID}, "2") // some seconds behind
	_, err := a.SettleMemberTotals(ctx)
	noErr(t, err)
	first(app.MemberFilter{BranchID: s.branchID}, "1")
}

// Runs over the members every other test of the package left (called from
// zz_pricecheck_test.go): what is kept of each is what the definition the
// lists used before says, one member at a time. A way for an order or a
// member to change that leaves no line for the worker would show here.
func memberTotalsOverAll(t *testing.T) {
	ctx, a := context.Background(), testApp
	n, err := a.SettleMemberTotals(ctx)
	noErr(t, err)
	type totals struct {
		ID, Orders, Spent int64
		Last              *time.Time
	}
	read := func(sql string) map[int64]totals {
		t.Helper()
		rows, err := a.DB.Query(ctx, sql)
		noErr(t, err)
		defer rows.Close()
		out := map[int64]totals{}
		for rows.Next() {
			var x totals
			noErr(t, rows.Scan(&x.ID, &x.Orders, &x.Spent, &x.Last))
			out[x.ID] = x
		}
		noErr(t, rows.Err())
		return out
	}
	kept := read(`SELECT member_id, orders, spent, last_at FROM member_totals`)
	live := read(`SELECT m.id, s.n, s.spent, s.last FROM store_members m JOIN branches b ON b.id = m.branch_id JOIN brands br ON br.id = m.brand_id
		LEFT JOIN LATERAL (SELECT count(*) AS n, COALESCE(sum(o.total) FILTER (WHERE o.currency = b.currency), 0) AS spent, max(o.created_at) AS last
			FROM orders o WHERE o.brand_id IN (SELECT x.id FROM brands x WHERE x.id = m.brand_id OR x.chain_brand_id = br.chain_brand_id)
				AND (o.member_id = m.id OR (m.phone <> '' AND o.customer_phone = m.phone))
				AND o.acceptance_status NOT IN ('rejected','cancelled')) s ON true`)
	wrong := 0
	for id, l := range live {
		if k, ok := kept[id]; !ok || !reflect.DeepEqual(k, l) {
			if wrong++; wrong <= 20 {
				t.Errorf("member %d: kept %+v, the orders say %+v", id, k, l)
			}
		}
	}
	if len(kept) != len(live) {
		t.Errorf("%d kept, %d members", len(kept), len(live))
	}
	bad, err := a.CheckStored(ctx, time.Now(), -1)
	noErr(t, err)
	t.Logf("%d members, %d just worked out, %d wrong; the nightly comparison finds %d", len(live), n, wrong, bad)
	if bad != 0 {
		t.Errorf("the nightly comparison finds %d", bad)
	}
}
