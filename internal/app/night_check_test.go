package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// nightDone says that this night's checks ran, for a test that has the
// worker take its turns: they would go over every order the other tests left.
func nightDone(t *testing.T) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO stored_checks (kind, checked, wrong) VALUES ('order_money', 0, 0), ('growth', 0, 0)`)
	noErr(t, err)
}

// The nightly check of the orders' money (docs/RECOMPUTE_DESIGN.md CF13): an
// order whose stored amounts were changed is found, shown and told once, and
// left as it is.
func TestNightlyOrderMoney(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	var ids []int64
	for range 3 {
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: "+639172230001", Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 2}}})
		noErr(t, err)
		ids = append(ids, out.Order.ID)
	}
	type stored struct {
		Total, Subtotal int64
		Version         int
		Updated         time.Time
	}
	read := func(id int64) (o stored) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT total, subtotal, version, updated_at FROM orders WHERE id = $1`, id).Scan(&o.Total, &o.Subtotal, &o.Version, &o.Updated))
		return o
	}
	mine := func() (out []app.StoredFault) {
		t.Helper()
		all, err := a.StoredFaults(ctx)
		noErr(t, err)
		for _, f := range all {
			if f.Kind == "order_money" && slices.Contains(ids, f.RefID) {
				out = append(out, f)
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
		// an order that is gone by the time it is read is no fault
		n, err := a.RecheckOrders(ctx, append(slices.Clone(ids), 1<<50))
		noErr(t, err)
		if n != want {
			t.Fatalf("%d orders wrong, want %d", n, want)
		}
	}
	check(0)

	// somebody writes 1.00 more on the order
	was := read(ids[1])
	write := func(total, subtotal int64) {
		t.Helper()
		// with the triggers: what the member spent is worked out again too
		_, err := a.DB.Exec(ctx, `UPDATE orders SET total = $2, subtotal = $3 WHERE id = $1`, ids[1], total, subtotal)
		noErr(t, err)
	}
	write(was.Total+100, was.Subtotal)
	t.Cleanup(func() { write(was.Total, was.Subtotal) })
	broken := read(ids[1])
	check(1)
	f := mine()
	if len(f) != 1 || f[0].RefID != ids[1] || f[0].Group != "order_money" || !strings.Contains(f[0].Live, "D2 ") || f[0].Scope == "" {
		t.Fatalf("faults: %+v", f)
	}
	if len(told) != 1 || !strings.Contains(told[0], "计价规则") || !strings.Contains(told[0], f[0].Scope) {
		t.Fatalf("told: %v", told)
	}
	if now := read(ids[1]); now != broken {
		t.Fatalf("the check changed the order: %+v, was %+v", now, broken)
	}
	st, err := a.WorkerStatus(ctx)
	noErr(t, err)
	if c := st.OrderCheck; c == nil || c.Checked != 4 || c.Wrong != 1 {
		t.Fatalf("the last check: %+v", c)
	}

	// the next night it is the same fault, and nobody is told twice
	check(1)
	if g := mine(); len(g) != 1 || g[0].ID != f[0].ID || len(told) != 1 {
		t.Fatalf("the next night: %+v, told %d times", g, len(told))
	}
	// it is among the next night's orders, whichever part comes
	for part := range 2 {
		next, err := a.OrdersToCheck(ctx, time.Now().Add(time.Hour), part)
		noErr(t, err)
		if !slices.Contains(next, ids[1]) {
			t.Fatalf("part %d leaves the order out", part)
		}
	}

	// an administrator looked: it is off the page, the order is as it was,
	// and the same is not raised again
	var admin int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin))
	n, err := a.FixStoredFaults(ctx, app.AdminActor{ID: admin}, []int64{f[0].ID})
	noErr(t, err)
	if n != 1 || len(mine()) != 0 || read(ids[1]) != broken {
		t.Fatalf("seen: %d, %+v left, the order %+v", n, mine(), read(ids[1]))
	}
	check(1)
	if g := mine(); len(g) != 0 || len(told) != 1 {
		t.Fatalf("raised again: %+v, told %d times", g, len(told))
	}

	// something else is wrong with it now: that is new
	write(was.Total+100, was.Subtotal-100)
	check(1)
	if g := mine(); len(g) != 1 || g[0].ID == f[0].ID || len(told) != 2 {
		t.Fatalf("another fault: %+v, told %d times", g, len(told))
	}

	// put right, it closes by itself
	write(was.Total, was.Subtotal)
	check(0)
	var auto int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_faults WHERE kind = 'order_money' AND ref_id = $1 AND fixed_at IS NOT NULL
		AND fixed_by IS NULL`, ids[1]).Scan(&auto))
	if auto != 1 || len(mine()) != 0 {
		t.Fatalf("%d closed by itself, %+v left", auto, mine())
	}
}

// Which orders a night looks at: those touched lately, and in thirty nights
// every order there is.
func TestOrdersOfANight(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	var id int64
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: "+639172230002", Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	id = out.Order.ID
	of := func(since time.Time, part int) []int64 {
		t.Helper()
		ids, err := a.OrdersToCheck(ctx, since, part)
		noErr(t, err)
		if !slices.IsSorted(ids) || len(slices.Compact(slices.Clone(ids))) != len(ids) {
			t.Fatalf("an order twice, or out of order: %v", ids)
		}
		return ids
	}
	if other := int(id+1) % 30; !slices.Contains(of(time.Now().Add(-time.Hour), other), id) {
		t.Fatal("an order placed just now is left out")
	}
	all := map[int64]int{}
	later := time.Now().Add(time.Hour)
	for part := range 30 {
		for _, id := range of(later, part) {
			all[id]++
		}
	}
	var orders int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&orders))
	if len(all) != orders || all[id] != 1 {
		t.Fatalf("thirty nights look at %d of %d orders, at this one %d times", len(all), orders, all[id])
	}

	// the night starts at 03:00 in Manila, 19:00 UTC
	for now, want := range map[string]string{
		"2026-12-25T18:59:59Z": "2026-12-24T19:00:00Z",
		"2026-12-25T19:00:00Z": "2026-12-25T19:00:00Z",
		"2026-12-26T03:00:00Z": "2026-12-25T19:00:00Z",
	} {
		at, err := time.Parse(time.RFC3339, now)
		noErr(t, err)
		if got := app.NightOf(at).UTC().Format(time.RFC3339); got != want {
			t.Errorf("%s belongs to the night of %s, want %s", now, got, want)
		}
	}

	// once a night: with this night's run noted there is nothing to do
	nightDone(t)
	last := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_checks WHERE kind IN ('order_money', 'growth')`).Scan(&n))
		return n
	}
	before := last()
	for _, due := range []func(context.Context) (int, error){a.OrderMoneyDue, a.GrowthDue} {
		if n, err := due(ctx); err != nil || n != 0 {
			t.Fatalf("run twice in a night: %d %v", n, err)
		}
	}
	if last() != before {
		t.Fatal("run twice in a night")
	}
}

// Past a limit of the plan's the platform is told, once; seen, it is quiet
// (docs/RECOMPUTE_DESIGN.md CF11, CF18).
func TestGrowth(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	for range 2 {
		_, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: "+639172230003", Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `ANALYZE orders`)
	noErr(t, err)
	grown := func() map[string]app.StoredFault {
		t.Helper()
		all, err := a.StoredFaults(ctx)
		noErr(t, err)
		out := map[string]app.StoredFault{}
		for _, f := range all {
			if f.Group == "growth" {
				out[strings.TrimSpace(f.Kind+" "+f.Part)] = f
			}
		}
		return out
	}
	t.Cleanup(func() {
		_, err := a.DB.Exec(ctx, `DELETE FROM stored_faults WHERE kind LIKE 'grow\_%'`)
		noErr(t, err)
	})
	far := app.GrowthLimits{StoreOrders: 1 << 30, ChainStores: 1 << 30, Read: time.Hour, Orders: 1 << 60, Table: 1 << 60}
	if n, err := a.CheckGrowth(ctx, far); err != nil || n != 0 || len(grown()) != 0 {
		t.Fatalf("far from every limit: %d %v %+v", n, err, grown())
	}
	near := app.GrowthLimits{StoreOrders: 1, ChainStores: 0, Read: time.Nanosecond, Orders: 1, Table: 1}
	_, err = a.CheckGrowth(ctx, near)
	noErr(t, err)
	g := grown()
	for _, k := range []string{"grow_store", "grow_chain", "grow_read recon", "grow_read stats", "grow_orders", "grow_table orders"} {
		if f, ok := g[k]; !ok || f.Live == "" || f.Stored == "" || (k != "grow_orders" && k != "grow_table orders" && f.Scope == "") {
			t.Errorf("%s: %+v", k, f)
		}
	}

	// seen: quiet the next night, though the numbers moved
	var admin int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin))
	_, err = a.FixStoredFaults(ctx, app.AdminActor{ID: admin}, []int64{g["grow_store"].ID})
	noErr(t, err)
	_, err = a.CheckGrowth(ctx, near)
	noErr(t, err)
	if h := grown(); h["grow_store"].ID != 0 || h["grow_orders"].ID != g["grow_orders"].ID {
		t.Fatalf("the next night: %+v", h)
	}
	// three months later it is said again
	_, err = a.DB.Exec(ctx, `UPDATE stored_faults SET fixed_at = now() - interval '91 days' WHERE id = $1`, g["grow_store"].ID)
	noErr(t, err)
	_, err = a.CheckGrowth(ctx, near)
	noErr(t, err)
	if h := grown(); h["grow_store"].ID == 0 {
		t.Fatal("not said again after three months")
	}
	// back under the limits it is gone by itself
	if n, err := a.CheckGrowth(ctx, far); err != nil || n != 0 || len(grown()) != 0 {
		t.Fatalf("back under the limits: %d %v %+v", n, err, grown())
	}

	// the page of slow queries shows the biggest tables, and what they were
	_, err = a.DB.Exec(ctx, `INSERT INTO table_sizes (day, tbl, bytes, total_bytes, row_count) SELECT current_date - d, 'orders', 1, d, 1
		FROM unnest(ARRAY[3, 28, 90]) d ON CONFLICT (day, tbl) DO UPDATE SET total_bytes = EXCLUDED.total_bytes`)
	noErr(t, err)
	q, err := a.SlowQueries(ctx, "")
	noErr(t, err)
	if q.Cache <= 0 || len(q.Tables) == 0 || !slices.IsSortedFunc(q.Tables, func(x, y app.TableSize) int { return int(y.Total - x.Total) }) {
		t.Fatalf("tables: %+v, cache %d", q.Tables, q.Cache)
	}
	for _, x := range q.Tables {
		if x.Name == "orders" && (x.Before == nil || *x.Before != 28) {
			t.Fatalf("a month ago: %+v", x)
		}
	}
}
