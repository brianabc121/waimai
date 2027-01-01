package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), first batch: each test
// here failed before its fix.

// sendText sends a body as it is written, with a key.
func sendText(t *testing.T, token, method, path, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+"/api/v1"+path, bytes.NewReader([]byte(body)))
	noErr(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Forwarded-For", newClient(t).ip)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	noErr(t, err)
	defer func() { _ = resp.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// B34-1, B34-2: a key without 动钱 pays nobody, however the body is
// written. The check read the whole body and saw no fields where anything
// followed the object, or where a later null took the place of a value that
// the handler keeps; the handler reads the first object and every field of
// it. A staff member's ask sent back to the supplier with the money on the
// spot is a return with a refund: money as well.
func TestReviewR12B1KeyBodyReadAsTheHandlerDoes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	b := fmt.Sprint(f.branchID)
	base := "/merchant/branches/" + b
	work := "/work/branches/" + b
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("r12-鲜奶"), "unit": "ml"})
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": "鲜奶行", "terms": "month", "terms_days": 30,
		"items": []map[string]any{{"stock_item_id": item["id"], "main": true}}})
	rk := owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": sup["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 5000000, "price": 10}}}, "Idempotency-Key", uniq("rk"))
	_, key := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryPurchase, app.PermInventoryReturnConfirm, app.PermHireManage, app.PermOrderHandle}, "pii": true})

	paid := func() (n int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM supplier_moves WHERE branch_id=$1 AND way = 'cash'`, f.branchID).Scan(&n))
		return n
	}
	before := paid()
	refused := func(path, body, why string) {
		t.Helper()
		st, out := sendText(t, key, "POST", path, body, "Idempotency-Key", uniq("b34"))
		if st != 403 || errCode(out) != "KEY_NOT_ALLOWED" || out["error"].(map[string]any)["details"].(map[string]any)["why"] != why {
			t.Fatalf("%s %s: %d %v", path, body, st, out)
		}
	}
	receipt := fmt.Sprintf(`{"supplier_id":%v,"lines":[{"stock_item_id":%v,"unit_qty":1000000,"price":10}],"pay":{"way":"cash","amount":1000}}`, sup["id"], item["id"])
	for _, tail := range []string{"", " x", " {}", "\n]"} {
		refused(base+"/stock/receipts", receipt+tail, "money")
	}
	// a number the handler keeps past a later null
	refused(base+"/staff-orders", `{"credit":100,"credit":null}`, "money_off")
	refused(fmt.Sprintf("%s/hire/applications/%d/hire", base, jobApplication(t, f, "周末服务员")),
		`{"add_staff":true,"add_staff":null,"staff":{"username":"r12","password":"password1","display_name":"x","role":"cashier"}} x`, "never")
	if n := paid(); n != before {
		t.Fatalf("a key without 动钱 paid a supplier: %d payments, were %d", n, before)
	}

	// an ask of the kitchen's, sent back with 1.00 on the spot
	var kid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.kitchen).Scan(&kid))
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%d", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)
	line := kitchen.want(200, "", "GET", work+"/stock/return-requests", nil)["receipts"].([]any)[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
	_, ph := raw(t, kitchen, work+"/stock/photos", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 2000)...))
	ask := kitchen.want(200, "", "POST", work+"/stock/return-requests", map[string]any{"line_id": line["id"], "unit_qty": 1000000,
		"reason": "broken", "photo_ids": []any{ph["id"]}}, "Idempotency-Key", uniq("ra"))
	back := fmt.Sprintf("%s/stock/return-requests/%v/return", base, ask["id"])
	refused(back, `{"refund":{"way":"cash","amount":100}}`, "money")
	refused(back, `{"Refund":{"way":"cash","amount":100}} x`, "money")
	// without the money it is the key's, as the page sends it
	st, out := sendText(t, key, "POST", back, `{"refund":null}`, "Idempotency-Key", uniq("b34"))
	if st != 200 || out["status"] != "returned" {
		t.Fatalf("sent back without money: %d %v (goods-in %v)", st, out, rk["no"])
	}
}

// drawerRows are the figures of an exported sheet between the drawer's
// heading and what it should hold, and that figure; col is the column
// (B: the first after the names).
func drawerRows(t *testing.T, sheet, col string) (rows map[string]float64, sum, hold float64) {
	t.Helper()
	cell := func(row, ref string) string {
		m := regexp.MustCompile(`<c r="` + ref + `[0-9]+"[^>]*>(?:<is><t[^>]*>([^<]*)</t></is>|<v>([^<]*)</v>)</c>`).FindStringSubmatch(row)
		if m == nil {
			return ""
		}
		return m[1] + m[2]
	}
	rows = map[string]float64{}
	in := false
	for _, r := range regexp.MustCompile(`(?s)<row .*?</row>`).FindAllString(sheet, -1) {
		name := cell(r, "A")
		if strings.HasPrefix(name, "钱箱（") {
			in = true
			continue
		}
		if !in {
			continue
		}
		n, err := strconv.ParseFloat(cell(r, col), 64)
		noErr(t, err)
		if name == "钱箱应有现金" {
			return rows, sum, n
		}
		rows[name] = n
		sum += n
	}
	t.Fatalf("no drawer in the sheet: %s", sheet)
	return nil, 0, 0
}

// B04…B08-9 (P3, PS12): the files of the reconciliation and of the shift report
// say all the drawer's cash is made of. A tea 69.00 + 50.00 = 119.00, cash
// on delivery; the outside courier hands 119.00 over as it leaves; moved on
// the way at 20.00: 89.00. The drawer holds 89.00 of the order and 30.00
// that goes back to the courier: 119.00 (before: the lines came to 89.00 and
// the file said 119.00).
func TestReviewR12B1DrawerExportsAddUp(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0 WHERE id=$1`, f.branchID)
	noErr(t, err)
	near, err := a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "Near", Fee: 2000, Active: true})
	noErr(t, err)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	store := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", store+"/features/work_shifts", map[string]any{"on": true})
	ws := owner.want(200, "", "PUT", store+"/work-shifts", map[string]any{"shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "21:00", "end": "09:00"}}})
	id, _ := f.order(t, verifiedCustomer(t))
	base := fmt.Sprintf("/merchant/orders/%d", id)
	desk.want(200, "", "POST", base+"/accept", map[string]any{})
	packed(t, id)
	desk.want(200, "", "POST", base+"/courier", map[string]any{"service": "Lalamove", "rider": "Rico", "fee": 0, "hand": true,
		"check_digits": ticketTail(a, ctx, id), "due": 11900})
	owner.want(200, "", "POST", base+"/details", map[string]any{"address_line": "2 Near Rd", "zone_id": near, "delivery_fee": 2000,
		"reason": "call"}, "Idempotency-Key", uniq("k"))
	moneyOK(t, "moved on the way", id)

	day := func(d int) string { return time.Now().UTC().AddDate(0, 0, d).Format("2006-01-02") }
	shiftDay := ws["now"].(map[string]any)["shift_day"].(string)
	for _, x := range []struct{ url, col string }{
		{fmt.Sprintf("%s/reconcile?from=%s&to=%s&format=xlsx&lang=zh", store, day(-1), day(1)), "B"},
		{store + "/shift-report/day?day=" + shiftDay + "&format=xlsx&lang=zh", ""},
	} {
		st, _, body := owner.raw(x.url)
		if st != 200 {
			t.Fatalf("%s: %d", x.url, st)
		}
		_, sh := sheets(t, body)
		// the shift report has a column a shift; the last is all of them
		if x.col == "" {
			head := regexp.MustCompile(`<c r="([A-Z]+)1"`).FindAllStringSubmatch(sh[0], -1)
			x.col = head[len(head)-1][1]
		}
		rows, sum, hold := drawerRows(t, sh[0], x.col)
		if rows["店里收的现金"] != 89 || rows["跑腿多交的现金（减已退跑腿的）"] != 30 || sum != 119 || hold != 119 {
			t.Fatalf("%s: %v come to %v, the drawer should hold %v; hand-worked 89.00 + 30.00 = 119.00", x.url, rows, sum, hold)
		}
	}
}
