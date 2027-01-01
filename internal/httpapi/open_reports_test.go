package httpapi_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 评估 96a6f25 第 7 批: the reconciliation page, the bill, the shift report
// and exports of them in the stable API. Sample KF-S8 of
// docs/PRICING_CHECK.md (§3 第 144 格) and KF-B5 of docs/BALANCE_CHECK.md:
// every figure below was worked out by hand from the rules, not read off
// the program.
//
// The store: no tax, no service fee, no packaging; tea 69.00; delivery to
// the zone 50.00; PHP. The platform's fee of a mall order is 5% (FW2).
//
//	O1  甲, mall, delivery, 2 teas: 138.00 + 50.00 = 188.00, cash at the door,
//	    handed in and checked. Fee 138.00 × 5% = 6.90.
//	    One tea is refunded into 甲's store balance: 69.00. Fee 69.00 × 5% = 3.45.
//	O2  乙, mall, delivery, 1 tea: 69.00 + 50.00 = 119.00, turned down by the store.
//	O3  a key takes a pickup order for 甲, 2 teas: 138.00; the balance pays
//	    min(138.00, 69.00) = 69.00, the counter takes 69.00 in cash. No fee (staff).
func TestEvalOpenMoneyReports(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	ctx := context.Background()
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	staff := app.Actor{Type: "staff", ID: 1}

	// shifts on, so the shift report has columns
	owner.want(200, "", "POST", "/merchant/branches/"+b+"/features/work_shifts", map[string]any{"on": true})
	ws := owner.want(200, "", "PUT", "/merchant/branches/"+b+"/work-shifts", map[string]any{"shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "21:00", "end": "09:00"}}})
	shiftDay := ws["now"].(map[string]any)["shift_day"].(string)

	delivery := func(c *client, qty int) int64 {
		t.Helper()
		q := c.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
			"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": qty}}})
		out := c.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
			"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
		return placedID(t, out)
	}

	// O1: delivered, 188.00 in cash at the door, handed in and checked
	jia := verifiedCustomer(t)
	o1 := delivery(jia, 2)
	o, err := a.Accept(ctx, o1, 0, staff)
	noErr(t, err)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o1, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o1, 1, o.ManifestVersion, staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o1, f.riderID, staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, o1, staff)
	noErr(t, err)
	if o.Totals.Total != 18800 {
		t.Fatalf("O1 comes to %d, hand-worked 18800", o.Totals.Total)
	}
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, f.riderID, 18800)
	noErr(t, err)
	moneyOK(t, "O1 delivered", o1)
	cash := owner.want(200, "", "GET", "/merchant/branches/"+b+"/cash-collections", nil)
	cid := fmt.Sprint(int64(cash["collections"].([]any)[0].(map[string]any)["id"].(float64)))
	owner.want(200, "", "POST", "/merchant/cash-collections/"+cid+"/reconcile", map[string]any{"amount_returned": 18800})
	// one tea back into 甲's balance: the suggested amount, 69.00
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/refunds", o1), map[string]any{
		"lines": []map[string]any{{"item_id": o.Items[0].ID, "qty": 1}}, "reason": "凉了",
		"to_credit": true, "consent": "in_person"}, "Idempotency-Key", uniq("idem"))
	moneyOK(t, "O1, one tea refunded into the balance", o1)
	jia.want(200, "", "PUT", "/customer/store-credits/"+b+"/auto", map[string]any{"on": true, "cap": 100000})
	balance := func() float64 {
		t.Helper()
		items := jia.want(200, "", "GET", "/customer/store-credits", nil)["items"].([]any)
		if len(items) == 0 {
			return 0
		}
		return items[0].(map[string]any)["balance"].(float64)
	}
	if got := balance(); got != 6900 {
		t.Fatalf("KF-B5: 甲 holds %v after the refund, hand-worked 6900", got)
	}

	// the keys: one that works the desk and moves money, one that only reads
	// the books (read-only), one that reads the bills alone
	var cur, phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, f.branchID).Scan(&cur))
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, o1).Scan(&phone))
	if cur != "PHP" {
		t.Fatalf("the store's currency: %s", cur)
	}
	_, deskKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderManual, app.PermOrderHandle},
		"pii": true, "money": true, "money_caps": map[string]any{cur: 1000000}})
	_, booksKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermBills, app.PermReconcile, app.PermWalletView},
		"read_only": true})
	_, billsKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermBills}})
	_, deskOnly := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	// the test reads a minute's worth of reports in a second: the platform
	// gives this merchant the room (开放平台 → 额度规则)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid))
	defer func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM api_limit_rules WHERE scope='merchant' AND scope_id=$1`, mid)
		_ = httpSrv.ReloadOpenLimits(ctx)
	}()
	for _, layer := range []string{"read", "write", "heavy", "merchant", "merchant_heavy"} {
		noErr(t, a.SaveOpenLimitRule(ctx, app.AdminActor{}, app.OpenLimitRule{Scope: "merchant", ScopeID: mid, Layer: layer, Rate: 600, Burst: 600}, false))
	}
	noErr(t, httpSrv.ReloadOpenLimits(ctx))
	desk, books, bills := newOpenCall(t, deskKey), newOpenCall(t, booksKey), newOpenCall(t, billsKey)
	write := func(c *openCall, status int, code, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := c.write(status, code, "POST", path, body, "Idempotency-Key", uniq("k"))
		return out
	}

	// O2: turned down by the store
	yi := verifiedCustomer(t)
	o2 := delivery(yi, 1)
	write(desk, 200, "", "/orders/"+orderNo(t, o2)+"/reject", map[string]any{"reason": "忙不过来"})
	moneyOK(t, "O2 turned down", o2)

	// O3: the key takes a pickup order for 甲; the balance pays 69.00 of the
	// 138.00, the counter takes the other 69.00 when it is picked up
	placed := write(desk, 201, "", "/stores/"+b+"/manual-orders", map[string]any{
		"member": map[string]any{"phone": phone, "source": "wechat"}, "service_type": "pickup",
		"items": []map[string]any{{"item_id": fmt.Sprint(f.itemID), "qty": 2}}, "credit": map[string]any{"auto": true}})["data"].(map[string]any)
	amounts := placed["amounts"].(map[string]any)
	if amounts["total"].(float64) != 13800 || amounts["balance_paid"].(float64) != 6900 || amounts["due"].(float64) != 6900 || balance() != 0 {
		t.Fatalf("O3: %v, 甲 holds %v; hand-worked 13800 = 6900 from the balance + 6900 at the counter, 0 left", amounts, balance())
	}
	o3no := placed["id"].(string)
	o3 := openOrderID(t, o3no)
	if placed["acceptance_status"] == "pending" {
		write(desk, 200, "", "/orders/"+o3no+"/accept", map[string]any{})
	}
	write(desk, 200, "", "/orders/"+o3no+"/ready", map[string]any{"bags": 1})
	if got := write(desk, 200, "", "/orders/"+o3no+"/handoff", nil)["data"].(map[string]any); got["fulfillment_status"] != "picked_up" ||
		got["payment_status"] != "paid" {
		t.Fatalf("O3 picked up: %v", got)
	}
	moneyOK(t, "O3 picked up", o3)

	// the ledger before anything is read: reading must add nothing to it
	journals := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE branch_id=$1`, f.branchID).Scan(&n))
		return n
	}
	before := journals()

	// yearFrom: the longest an export may ask, 366 days, to tomorrow (the
	// year was once written out, and the test failed on the new year's day)
	var from, to, yearFrom string
	noErr(t, a.DB.QueryRow(ctx, `SELECT ((now() AT TIME ZONE timezone)::date - 1)::text, ((now() AT TIME ZONE timezone)::date + 1)::text,
		((now() AT TIME ZONE timezone)::date + 1 - 365)::text FROM branches WHERE id=$1`, f.branchID).Scan(&from, &to, &yearFrom))
	days := "?from=" + from + "&to=" + to
	rep := "/stores/" + b + "/reports"
	data := func(c *openCall, path string) map[string]any {
		t.Helper()
		_, out := c.want(200, "", "GET", path)
		d, _ := out["data"].(map[string]any)
		if d == nil {
			t.Fatalf("%s: no data: %v", path, out)
		}
		return d
	}
	num := func(m any, keys ...string) float64 {
		t.Helper()
		for _, k := range keys[:len(keys)-1] {
			m = m.(map[string]any)[k]
		}
		v, ok := m.(map[string]any)[keys[len(keys)-1]].(float64)
		if !ok {
			t.Fatalf("no number at %v in %v", keys, m)
		}
		return v
	}
	office := func(path string) map[string]any {
		t.Helper()
		return owner.want(200, "", "GET", "/merchant/branches/"+b+path, nil)
	}
	// the parts of an answer that are nothing but amounts and counts are
	// the back office's to the cent
	same := func(what string, got, want map[string]any, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !reflect.DeepEqual(got[p], want[p]) {
				t.Errorf("%s.%s: the key reads %v, the back office %v", what, p, got[p], want[p])
			}
		}
	}

	// ---- the reconciliation page (the read-only key reads) ----
	rc := data(books, rep+"/reconciliation"+days)
	if rc["currency"] != "PHP" || rc["count"].(float64) != 2 || rc["total"].(float64) != 32600 || rc["net"].(float64) != 25700 {
		t.Fatalf("KF-S8 reconciliation: %v orders, total %v, net %v; hand-worked 2, 32600 (188.00 + 138.00), 25700 (less the 69.00 refunded)",
			rc["count"], rc["total"], rc["net"])
	}
	rows := map[string]map[string]any{}
	for _, r := range rc["rows"].([]any) {
		rows[r.(map[string]any)["pay_type"].(string)] = r.(map[string]any)
	}
	if len(rows) != 2 || num(rows["cash"], "count") != 2 || num(rows["cash"], "amount") != 25700 || num(rows["cash"], "takeaway") != 25700 ||
		num(rows["store_credit"], "count") != 1 || num(rows["store_credit"], "amount") != 6900 {
		t.Fatalf("KF-S8 rows: %v; hand-worked cash 2 orders 25700 (188.00 + 138.00 − 69.00), the balance 1 order 6900", rc["rows"])
	}
	if num(rc, "cash", "counter") != 6900 || num(rc, "cash", "rider_collected") != 18800 || num(rc, "cash", "rider_returned") != 18800 ||
		num(rc, "cash", "rider_pending") != 0 || num(rc, "cash", "refunded") != 0 || num(rc, "cash", "expected") != 25700 {
		t.Fatalf("KF-S8 the drawer: %v; hand-worked counter 6900, riders took and handed in 18800, no cash refunded, expected 25700", rc["cash"])
	}
	if num(rc, "refunds", "count") != 1 || num(rc, "refunds", "total") != 6900 || num(rc, "refunds", "cash") != 0 ||
		num(rc, "refunds", "to_credit") != 6900 || num(rc, "refunds", "to_stored") != 0 {
		t.Fatalf("KF-B5 refunds: %v; hand-worked one of 6900, all of it into a balance", rc["refunds"])
	}
	if num(rc, "discounts", "total") != 0 || num(rc, "stored", "paid") != 0 || num(rc, "stored", "spent_principal") != 0 {
		t.Fatalf("no discount and no stored value in the sample: %v %v", rc["discounts"], rc["stored"])
	}
	types := map[string]float64{}
	for _, x := range rc["types"].([]any) {
		types[x.(map[string]any)["type"].(string)] += x.(map[string]any)["amount"].(float64)
	}
	if types["mall"] != 18800 || types["staff"] != 13800 || len(types) != 2 {
		t.Fatalf("KF-S8 by order type: %v; hand-worked mall 18800, staff 13800", types)
	}
	same("reconciliation", rc, office("/reconcile"+days), "count", "total", "net", "fail_kept", "problems", "cash", "discounts", "refunds",
		"stored", "packs", "overpaid", "claims", "couriers", "staff", "suppliers", "whole", "currency", "timezone", "from", "to")
	// ids are strings, none is a number
	for _, r := range rc["brands"].([]any) {
		if _, ok := r.(map[string]any)["brand_id"].(string); !ok {
			t.Fatalf("a brand's id is no string: %v", r)
		}
	}
	if br := rc["brands"].([]any); len(br) != 1 || num(br[0], "count") != 2 || num(br[0], "amount") != 32600 || num(br[0], "refunds") != 6900 {
		t.Fatalf("KF-S8 by brand: %v; hand-worked one brand, 2 orders, 32600, 6900 refunded", rc["brands"])
	}

	// ---- the bill ----
	bl := data(books, rep+"/bills"+days)
	tot := bl["total"].(map[string]any)
	if bl["count"].(float64) != 3 || bl["shown"].(float64) != 3 || tot["food"].(float64) != 27600 || tot["delivery_fee"].(float64) != 5000 ||
		tot["paid"].(float64) != 32600 || tot["takings"].(float64) != 32600 || tot["platform_fee"].(float64) != 345 ||
		tot["promotion"].(float64)+tot["dish_promotion"].(float64)+tot["store_free"].(float64)+tot["store_threshold"].(float64)+
			tot["store_delivery"].(float64)+tot["platform_free"].(float64)+tot["delivery_platform"].(float64) != 0 {
		t.Fatalf("KF-S8 the bill: %v orders, total %v; hand-worked 3 orders, food 27600, delivery 5000, paid 32600, fee 345", bl["count"], tot)
	}
	byID := map[string]map[string]any{}
	for _, r := range bl["orders"].([]any) {
		byID[r.(map[string]any)["id"].(string)] = r.(map[string]any)
	}
	type row struct {
		id                                int64
		service, state                    string
		food, fee, paid, takings, platFee float64
	}
	for _, w := range []row{{o1, "delivery", "completed", 13800, 5000, 18800, 18800, 345}, {o2, "delivery", "cancelled", 6900, 5000, 0, 0, 0},
		{o3, "pickup", "completed", 13800, 0, 13800, 13800, 0}} {
		// an order's id is its order number, as everywhere in the stable API
		r := byID[orderNo(t, w.id)]
		if r == nil || r["service_type"] != w.service || r["state"] != w.state || r["kind"] != "goods" || r["food"].(float64) != w.food ||
			r["delivery_fee"].(float64) != w.fee || r["paid"].(float64) != w.paid || r["takings"].(float64) != w.takings ||
			r["platform_fee"].(float64) != w.platFee || len(r["discounts"].([]any)) != 0 || r["number"] == "" || r["brand_id"] == nil {
			t.Fatalf("KF-S8 the bill's row of order %d: %v; hand-worked %+v", w.id, r, w)
		}
	}
	back := office("/bills" + days)
	same("bills", bl, back, "count", "shown", "currency", "timezone", "from", "to")
	if !reflect.DeepEqual(func() map[string]any {
		m := map[string]any{}
		raw, _ := json.Marshal(tot)
		_ = json.Unmarshal(raw, &m)
		return m
	}(),
		func() map[string]any {
			m := back["sum"].(map[string]any)
			out := map[string]any{}
			for k := range tot {
				out[k] = m[k]
			}
			return out
		}()) {
		t.Errorf("the bill's total: the key reads %v, the back office %v", tot, back["sum"])
	}
	_, out := books.want(422, "VALIDATION", "GET", rep+"/bills"+days+"&filter=tea")
	if out["error"].(map[string]any)["details"].(map[string]any)["field"] != "filter" {
		t.Fatalf("a filter there is none of: %v", out)
	}
	if none := data(books, rep+"/bills"+days+"&filter=coupon"); none["count"].(float64) != 0 {
		t.Fatalf("orders with a coupon: %v", none)
	}

	// ---- the bill summed up ----
	sm := data(books, rep+"/bills/summary"+days)
	for k, want := range map[string]float64{"orders": 2, "cancelled": 1, "food": 27600, "merchant_discount": 0, "platform_discount": 0,
		"delivery_platform": 0, "paid": 32600, "takings": 32600, "refunded": 6900, "refunded_to_credit": 6900, "paid_by_credit": 6900,
		"stored_principal": 0, "stored_bonus": 0, "refunded_to_stored": 0, "stored_topups": 0, "stored_given": 0} {
		if sm[k] != want {
			t.Errorf("KF-S8 / KF-B5 the summary's %s: %v, hand-worked %v", k, sm[k], want)
		}
	}
	if d := sm["days"].([]any); len(d) != 1 || num(d[0], "orders") != 2 || num(d[0], "food") != 27600 || num(d[0], "paid") != 32600 {
		t.Fatalf("KF-S8 the summary by day: %v; hand-worked one day, 2 orders, food 27600, paid 32600", sm["days"])
	}
	if k := sm["by_kind"].([]any); len(k) != 1 || k[0].(map[string]any)["kind"] != "goods" || num(k[0], "orders") != 2 || num(k[0], "takings") != 32600 {
		t.Fatalf("KF-S8 the summary by kind of order: %v", sm["by_kind"])
	}
	same("summary", sm, office("/bills/summary"+days), "orders", "cancelled", "food", "merchant_discount", "platform_discount", "delivery_platform",
		"paid", "takings", "refunded", "refunded_to_credit", "paid_by_credit", "stored_principal", "stored_bonus", "refunded_to_stored",
		"stored_topups", "stored_given", "kinds", "days", "by_kind", "repurchase")

	// ---- the shift report ----
	sd := data(books, rep+"/shifts/"+shiftDay)
	sales := sd["total"].(map[string]any)["sales"].(map[string]any)
	if sd["enabled"] != true || len(sd["shifts"].([]any)) != 2 || sales["orders"].(float64) != 2 || sales["cancelled"].(float64) != 1 ||
		sales["subtotal"].(float64) != 27600 || sales["discount"].(float64) != 0 || sales["total"].(float64) != 32600 ||
		num(sd, "total", "takings", "total") != 32600 || num(sd, "total", "takings", "cash", "expected") != 25700 {
		t.Fatalf("KF-S8 the day's shifts: %v; hand-worked 2 orders and 1 cancelled, goods 27600, sales 32600, takings 32600, drawer 25700", sd["total"])
	}
	bd := office("/shift-report/day?day=" + shiftDay)
	same("the day's total", sd["total"].(map[string]any), bd["total"].(map[string]any), "sales")
	same("the day's takings", sd["total"].(map[string]any)["takings"].(map[string]any), bd["total"].(map[string]any)["takings"].(map[string]any),
		"count", "total", "net", "cash", "refunds", "discounts", "stored")
	for _, col := range sd["shifts"].([]any) {
		c := col.(map[string]any)
		if _, ok := c["id"].(string); !ok && c["id"] != nil {
			t.Fatalf("a shift's id is no string: %v", c["id"])
		}
		// its stretch of time on the store's clock, as every time here
		if at, err := time.Parse(time.RFC3339, c["from"].(string)); err != nil || at.Location() == time.UTC {
			t.Fatalf("a shift's from: %v (%v)", c["from"], err)
		}
	}
	sr := data(books, rep+"/shifts?from="+shiftDay+"&to="+shiftDay)
	if sr["days_on"].(float64) != 1 || sr["orders"].(float64) != 2 || sr["total"].(float64) != 32600 {
		t.Fatalf("KF-S8 sales by shift: %v; hand-worked 1 day with shifts, 2 orders, 32600", sr)
	}
	same("shifts", sr, office("/shift-report/range?from="+shiftDay+"&to="+shiftDay), "days_on", "orders", "total", "days", "shifts", "first_day")
	books.want(422, "VALIDATION", "GET", rep+"/shifts/today")

	// ---- who reads what ----
	for _, path := range []string{"/reconciliation", "/shifts", "/shifts/" + shiftDay} {
		_, out := bills.want(403, "FORBIDDEN", "GET", rep+path)
		if fmt.Sprint(out["error"].(map[string]any)["details"].(map[string]any)["permissions"]) != "[reconcile]" {
			t.Fatalf("%s without reconcile: %v", path, out)
		}
	}
	data(bills, rep+"/bills"+days)
	newOpenCall(t, deskOnly).want(403, "FORBIDDEN", "GET", rep+"/bills")
	books.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/reports/bills", other.branchID))
	// a read gives 31 days; more is an export's
	_, long := books.want(422, "RANGE_TOO_LONG", "GET", rep+"/bills?from=2026-01-01&to=2026-03-01")
	if long["error"].(map[string]any)["details"].(map[string]any)["max_days"].(float64) != 31 {
		t.Fatalf("too long: %v", long)
	}

	// ---- exports ----
	exports := "/stores/" + b + "/exports"
	ask := func(c *openCall, status int, code string, body map[string]any) map[string]any {
		t.Helper()
		out := write(c, status, code, exports, body)
		d, _ := out["data"].(map[string]any)
		if status == http.StatusAccepted && d == nil {
			t.Fatalf("an export asked for: %v", out)
		}
		if d == nil {
			return out
		}
		return d
	}
	// the read-only key asks: the one write it may make; any other is refused
	_, ro, _ := books.write(403, "KEY_NOT_ALLOWED", "POST", "/webhooks", map[string]any{"url": "https://example.com/k", "types": []string{"order.created"}},
		"Idempotency-Key", uniq("k"))
	if ro["error"].(map[string]any)["details"].(map[string]any)["why"] != "read_only" {
		t.Fatalf("a read-only key's write: %v", ro)
	}
	exp := ask(books, 202, "", map[string]any{"kind": "bills", "from": from, "to": to})
	eid := exp["id"].(string)
	if exp["status"] != "pending" || exp["kind"] != "bills" || exp["from"] != from || exp["to"] != to || exp["store_id"] != b ||
		exp["ready_at"] != nil || exp["expires_at"] != nil {
		t.Fatalf("asked for: %v", exp)
	}
	one := exports + "/" + eid
	if got := data(books, one); got["status"] != "pending" {
		t.Fatalf("waiting: %v", got)
	}
	books.want(409, "EXPORT_NOT_READY", "GET", one+"/file")
	// what may not be asked
	ask(books, 422, "VALIDATION", map[string]any{"kind": "orders", "from": from, "to": to})
	ask(books, 422, "VALIDATION", map[string]any{"kind": "bills", "from": "yesterday", "to": to})
	ask(books, 422, "VALIDATION", map[string]any{"kind": "bills", "from": to, "to": from})
	ask(books, 422, "VALIDATION", map[string]any{"kind": "reconciliation", "from": from, "to": to, "filter": "coupon"})
	tooLong := ask(books, 422, "RANGE_TOO_LONG", map[string]any{"kind": "bills", "from": "2025-01-01", "to": "2026-01-03"})
	if tooLong["error"].(map[string]any)["details"].(map[string]any)["max_days"].(float64) != 366 {
		t.Fatalf("an export too long: %v", tooLong)
	}
	// a key of the bills alone asks for the bills, not for the reconciliation
	lacks := ask(bills, 403, "FORBIDDEN", map[string]any{"kind": "reconciliation", "from": from, "to": to})
	if fmt.Sprint(lacks["error"].(map[string]any)["details"].(map[string]any)["permissions"]) != "[reconcile]" {
		t.Fatalf("an export of what the key may not read: %v", lacks)
	}
	newOpenCall(t, deskOnly).write(403, "FORBIDDEN", "POST", exports, map[string]any{"kind": "bills", "from": from, "to": to},
		"Idempotency-Key", uniq("k"))
	recon := ask(books, 202, "", map[string]any{"kind": "reconciliation", "from": yearFrom, "to": to}) // 366 days: the longest
	shifts := ask(books, 202, "", map[string]any{"kind": "shifts", "from": shiftDay, "to": shiftDay})
	bills.want(403, "FORBIDDEN", "GET", exports+"/"+recon["id"].(string))
	bills.want(403, "FORBIDDEN", "GET", exports+"/"+recon["id"].(string)+"/file")
	books.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/exports/%s", other.branchID, eid))
	books.want(404, "NOT_FOUND", "GET", exports+"/0")

	// made in the background: ready, and the store's addresses hear of it
	made, err := httpSrv.BuildExports(ctx)
	noErr(t, err)
	if made != 3 {
		t.Fatalf("%d exports made, want 3", made)
	}
	ready := data(books, one)
	if ready["status"] != "ready" || ready["rows"].(float64) != 3 || ready["size"].(float64) <= 0 || ready["ready_at"] == nil || ready["expires_at"] == nil {
		t.Fatalf("ready: %v", ready)
	}
	at, err1 := time.Parse(time.RFC3339, ready["ready_at"].(string))
	until, err2 := time.Parse(time.RFC3339, ready["expires_at"].(string))
	if err1 != nil || err2 != nil || until.Sub(at) != 24*time.Hour {
		t.Fatalf("kept 24 hours: %v to %v", ready["ready_at"], ready["expires_at"])
	}
	publishEvents(t)
	_, evs := books.want(200, "", "GET", "/events?types=export.ready&store_id="+b)
	heard := map[string]map[string]any{}
	for _, e := range evs["data"].([]any) {
		d := e.(map[string]any)["data"].(map[string]any)
		if e.(map[string]any)["type"] != "export.ready" || d["object_type"] != "export" {
			t.Fatalf("an event: %v", e)
		}
		heard[d["object_id"].(string)] = d["object"].(map[string]any)
	}
	if len(heard) != 3 || heard[eid]["status"] != "ready" || heard[eid]["kind"] != "bills" || heard[eid]["id"] != eid {
		t.Fatalf("export.ready: %v", heard)
	}
	// a key that may read neither report hears nothing of exports
	if _, none := newOpenCall(t, deskOnly).want(200, "", "GET", "/events?store_id="+b); len(none["data"].([]any)) != 0 {
		for _, e := range none["data"].([]any) {
			if e.(map[string]any)["type"] == "export.ready" {
				t.Fatalf("a key without the books hears export.ready: %v", e)
			}
		}
	}

	// the file: the report as its read answers it, every order of the bill
	file := func(path string, headers ...string) (http.Header, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/open/v1"+path, nil)
		req.Header.Set("X-Forwarded-For", books.ip)
		req.Header.Set("Authorization", "Bearer "+booksKey)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultTransport.RoundTrip(req)
		noErr(t, err)
		defer res.Body.Close()
		var body io.Reader = res.Body
		if res.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(res.Body)
			noErr(t, err)
			body = zr
		}
		raw, err := io.ReadAll(body)
		noErr(t, err)
		out := map[string]any{}
		if res.StatusCode != 200 || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("the file %s: %d %s", path, res.StatusCode, raw)
		}
		if int64(len(raw)) != int64(ready["size"].(float64)) && path == one+"/file" {
			t.Fatalf("the file is %d bytes, the export says %v", len(raw), ready["size"])
		}
		return res.Header, out
	}
	h, plain := file(one+"/file", "Accept-Encoding", "identity")
	if h.Get("Content-Encoding") != "" || h.Get("Content-Type") != "application/json; charset=utf-8" ||
		h.Get("Content-Disposition") != fmt.Sprintf(`attachment; filename="bills_%s_%s.json"`, from, to) {
		t.Fatalf("the file's headers: %v", h)
	}
	h, zipped := file(one+"/file", "Accept-Encoding", "gzip")
	if h.Get("Content-Encoding") != "gzip" || !reflect.DeepEqual(plain, zipped) {
		t.Fatalf("the file gzipped: %v", h)
	}
	if !reflect.DeepEqual(plain["data"], any(bl)) {
		t.Errorf("the export of the bill is not what the read answers:\n%v\n%v", plain["data"], bl)
	}
	if which := plain["export"].(map[string]any); which["id"] != eid || which["kind"] != "bills" || which["store_id"] != b {
		t.Fatalf("the file says which export it is: %v", which)
	}
	_, shiftFile := file(exports + "/" + shifts["id"].(string) + "/file")
	if !reflect.DeepEqual(shiftFile["data"], any(sr)) {
		t.Errorf("the export of the shifts is not what the read answers:\n%v\n%v", shiftFile["data"], sr)
	}
	// a year's reconciliation: the sample's figures, there being nothing else in the year
	_, year := file(exports + "/" + recon["id"].(string) + "/file")
	if yd := year["data"].(map[string]any); yd["total"].(float64) != 32600 || yd["net"].(float64) != 25700 ||
		num(yd, "refunds", "to_credit") != 6900 || num(yd, "cash", "expected") != 25700 {
		t.Fatalf("KF-S8 the year's reconciliation: %v", year["data"])
	}

	// reading and exporting posted nothing: the ledger is as it was
	if after := journals(); after != before {
		t.Fatalf("KF-B5: %d vouchers before the reports were read, %d after", before, after)
	}
	_, bal := books.want(200, "", "GET", "/stores/"+b+"/balances")
	if owed := bal["data"].(map[string]any)["balance_owed"]; owed != float64(0) {
		t.Fatalf("KF-B5: the store owes its customers %v, hand-worked 0 (69.00 refunded in, 69.00 spent)", owed)
	}
	for step, id := range map[string]int64{"O1 after the reports": o1, "O2 after the reports": o2, "O3 after the reports": o3} {
		moneyOK(t, step, id)
	}
	if bad, err := a.CheckWallet(ctx); err != nil || len(bad) > 0 {
		t.Fatalf("the wallet after: %v %v", bad, err)
	}

	// ---- an export's end ----
	// kept 24 hours: then its file is gone, and the sweep drops what it held
	_, err = a.DB.Exec(ctx, `UPDATE open_exports SET expires_at = now() - interval '1 minute' WHERE id=$1`, eid)
	noErr(t, err)
	if got := data(books, one); got["status"] != "expired" {
		t.Fatalf("after 24 hours: %v", got)
	}
	books.want(410, "EXPORT_EXPIRED", "GET", one+"/file")
	noErr(t, a.RollOpenStats(ctx))
	var held bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT body IS NOT NULL FROM open_exports WHERE id=$1`, eid).Scan(&held))
	if held {
		t.Fatal("the sweep kept an expired export's file")
	}
	// one that cannot be made is tried three times, then failed
	bad := ask(books, 202, "", map[string]any{"kind": "bills", "from": from, "to": to})
	for try := 1; try <= 3; try++ {
		_, err = a.DB.Exec(ctx, `UPDATE open_exports SET locked_until = NULL WHERE id=$1`, bad["id"])
		noErr(t, err)
		e, err := a.ClaimOpenExport(ctx)
		noErr(t, err)
		if e == nil || fmt.Sprint(e.ID) != bad["id"] || e.Attempts != try {
			t.Fatalf("try %d took %v", try, e)
		}
		noErr(t, a.FailOpenExport(ctx, e))
		want := "pending"
		if try == 3 {
			want = "failed"
		}
		if got := data(books, exports+"/"+bad["id"].(string)); got["status"] != want {
			t.Fatalf("after try %d: %v, want %s", try, got["status"], want)
		}
	}
	books.want(409, "EXPORT_FAILED", "GET", exports+"/"+bad["id"].(string)+"/file")
	// five waiting at once, no more
	for i := 0; i < 5; i++ {
		ask(books, 202, "", map[string]any{"kind": "bills", "from": from, "to": to})
	}
	full := ask(books, 409, "EXPORTS_WAITING", map[string]any{"kind": "bills", "from": from, "to": to})
	if d := full["error"].(map[string]any)["details"].(map[string]any); d["waiting"].(float64) != 5 || d["max"].(float64) != 5 {
		t.Fatalf("too many waiting: %v", full)
	}
	// the same key again answers the first answer again, and asks for nothing new
	k := uniq("k")
	_, err = a.DB.Exec(ctx, `DELETE FROM open_exports WHERE branch_id=$1 AND status='pending'`, f.branchID)
	noErr(t, err)
	body := map[string]any{"kind": "shifts", "from": shiftDay, "to": shiftDay}
	_, first, raw := books.write(202, "", "POST", exports, body, "Idempotency-Key", k)
	h2, _, raw2 := books.write(202, "", "POST", exports, body, "Idempotency-Key", k)
	var waiting int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM open_exports WHERE branch_id=$1 AND status='pending'`, f.branchID).Scan(&waiting))
	if h2.Get("Idempotent-Replayed") != "true" || !bytes.Equal(raw, raw2) || waiting != 1 || first["data"] == nil {
		t.Fatalf("asked twice with one key: %d waiting, %s / %s", waiting, raw, raw2)
	}
}
