package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The fourth batch of the platform's fee over HTTP (docs/PLATFORM_FEE_DESIGN.md
// §13.4): the head office reads its merchant's fees and its boss pays them,
// also while the merchant is stopped; the lists come as Excel; the link page
// and the last step of opening a store are told the rates; the open API's
// order carries its fee; the platform reads where the orders are placed.
//
//	a mall delivery, 69.00 × 5% = 3.45 owed; the merchant's own limit is 3.00: stopped
//	3.45 sent in by the boss at the head office and confirmed: 0, working again
func TestPlatformFeeHQOverHTTP(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	ctx := context.Background()
	owner, admin := twoStepOwner(t, f), adminClient(t)
	stranger, cook := login(t, other.owner), login(t, f.kitchen)
	var merchant, cashier int64
	var storeName, merchantName string
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchant))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier))
	// names of their own, to be found in the files
	storeName, merchantName = uniq("Store"), uniq("Chain")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET name=$2 WHERE id=$1`, f.branchID, storeName)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET name=$2 WHERE id=$1`, merchant, merchantName)
	noErr(t, err)
	hq := fmt.Sprintf("/hq/%d", merchant)
	fees, store := hq+"/fees", fmt.Sprintf("/merchant/branches/%d/fees", f.branchID)
	mURL := fmt.Sprintf("/admin/fees/merchants/%d", merchant)
	b2 := int64(admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", merchant),
		map[string]any{"name": "Two", "slug": uniq("two")})["id"].(float64))
	// the cashier of the first store is the area manager of the second
	g := owner.want(200, "", "POST", hq+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	owner.want(200, "", "POST", hq+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	area := login(t, f.cashier)

	// the rates the link page says: anyone of the store reads them
	for _, c := range []*client{owner, cook, area} {
		if r := c.want(200, "", "GET", store+"/rates", nil); r["kind"] != "goods" || r["mall_bp"].(float64) != 500 || r["web_bp"].(float64) != 50 ||
			r["own_bp"].(float64) != 0 {
			t.Fatalf("the store's rates: %v", r)
		}
	}
	stranger.want(404, "NOT_FOUND", "GET", store+"/rates", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", store+"/rates", nil)
	// and the last step of opening a store, before there is one
	for modes, kind := range map[string]string{"": "goods", "delivery,pickup": "goods", "visit": "service", "parcel": "parcel"} {
		w := newClient(t).want(200, "", "GET", "/signup/where?cc=PH&modes="+modes, nil)
		if r, _ := w["fee"].(map[string]any); r == nil || r["kind"] != kind || r["mall_bp"].(float64) != 500 || r["web_bp"].(float64) != 50 ||
			r["own_bp"].(float64) != 0 || w["currency"] != "PHP" {
			t.Fatalf("a store to be opened selling %q: %v", modes, w)
		}
	}
	if w := newClient(t).want(200, "", "GET", "/signup/where?cc=ZZ", nil); w["fee"] != nil {
		t.Fatalf("a country nobody opens a store in has rates: %v", w)
	}

	// 3.45 owed over a limit of 3.00: the merchant only looks
	admin.want(200, "", "PUT", mURL+"/limit", map[string]any{"currency": "PHP", "limit": 300, "note": "新店先给低上限"})
	orderID, _ := feeDelivered(t, f)
	book := func(c *client) map[string]any {
		t.Helper()
		sum := c.want(200, "", "GET", fees, nil)
		if sum["stores"].(float64) != 2 || len(sum["books"].([]any)) != 1 {
			t.Fatalf("the merchant's books at the head office: %v", sum)
		}
		k := sum["books"].([]any)[0].(map[string]any)
		k["_locked"] = sum["locked"]
		return k
	}
	// the boss, the area manager (who sees the bills of the stores in reach)
	// and the platform read the one book
	for _, c := range []*client{owner, area, admin} {
		if k := book(c); k["due"].(float64) != 345 || k["currency"] != "PHP" || k["_locked"] != true {
			t.Fatalf("owed, as the head office reads it: %v", k)
		}
	}
	reads := []string{fees, fees + "/lines", fees + "/statements", fees + "/payments", fees + "/pay-accounts",
		fees + "/lines?format=xlsx", fees + "/statements?format=xlsx", fees + "/payments?format=xlsx"}
	for _, url := range reads {
		newClient(t).want(401, "UNAUTHENTICATED", "GET", url, nil)
		stranger.want(404, "NOT_FOUND", "GET", url, nil)
		cook.want(404, "NOT_FOUND", "GET", url, nil) // no role at the head office
	}
	lines := func(c *client, q string) []any {
		t.Helper()
		return c.want(200, "", "GET", fees+"/lines"+q, nil)["lines"].([]any)
	}
	if l := lines(owner, ""); len(l) != 1 {
		t.Fatalf("every store's lines: %v", l)
	} else if x := l[0].(map[string]any); x["kind"] != "fee_charge" || x["amount"].(float64) != 345 || x["base"].(float64) != 6900 ||
		x["rate_bp"].(float64) != 500 || x["branch_id"].(float64) != float64(f.branchID) || x["branch_name"] != storeName ||
		x["order_id"].(float64) != float64(orderID) || x["merchant_name"] != nil && x["merchant_name"] != "" {
		t.Fatalf("the order's fee at the head office: %v", x)
	}
	if l := lines(owner, fmt.Sprintf("?branch_id=%d", f.branchID)); len(l) != 1 {
		t.Fatalf("the first store's lines: %v", l)
	}
	if l := lines(owner, fmt.Sprintf("?branch_id=%d", b2)); len(l) != 0 {
		t.Fatalf("the second store has no orders: %v", l)
	}
	owner.want(404, "NOT_FOUND", "GET", fmt.Sprintf("%s/lines?branch_id=%d", fees, other.branchID), nil)
	owner.want(422, "VALIDATION", "GET", fees+"/lines?kind=topup", nil)
	// the area manager is not shown the orders of a store out of reach
	if l := lines(area, ""); len(l) != 0 {
		t.Fatalf("the area manager reads the first store's orders: %v", l)
	}
	area.want(404, "NOT_FOUND", "GET", fmt.Sprintf("%s/lines?branch_id=%d", fees, f.branchID), nil)
	if st, _, _ := area.raw(fmt.Sprintf("%s/lines?format=xlsx&branch_id=%d", fees, f.branchID)); st != 404 {
		t.Fatalf("the area manager took the first store's lines as a file: %d", st)
	}

	// paying is the boss's; the platform only looks; and it stays open while
	// every other write of the head office is refused
	var pic bytes.Buffer
	noErr(t, jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 24, 24)), nil))
	acc := map[string]any{"country": "PH", "title": uniq("GCash"), "holder": "Hippo Order Inc.", "account_no": "0917 000 0000", "active": true}
	accID := admin.want(200, "", "POST", "/admin/fees/pay-accounts", acc)["account"].(map[string]any)["id"].(float64)
	shown := false
	for _, x := range area.want(200, "", "GET", fees+"/pay-accounts", nil)["accounts"].([]any) {
		shown = shown || x.(map[string]any)["id"].(float64) == accID
	}
	if !shown {
		t.Fatal("the head office is not shown where to pay")
	}
	owner.want(402, "FEE_LOCKED", "POST", hq+"/groups", map[string]any{"name": "三店", "branches": []int64{b2}})
	pay := func(proof any) map[string]any {
		return map[string]any{"amount": 345, "account_id": accID, "paid_at": time.Now().Add(-time.Hour).Format(time.RFC3339),
			"ref_tail": "9F3K", "proof_id": proof}
	}
	if st, _ := area.postFile(fees+"/proofs", pic.Bytes()); st != 403 {
		t.Fatalf("the area manager put a photo of a transfer: %d", st)
	}
	if st, _ := admin.postFile(fees+"/proofs", pic.Bytes()); st != 403 {
		t.Fatalf("the platform put a photo of a transfer for the merchant: %d", st)
	}
	if st, _ := stranger.postFile(fees+"/proofs", pic.Bytes()); st != 404 {
		t.Fatalf("another merchant put a photo of a transfer: %d", st)
	}
	area.want(403, "BOSS_ONLY", "POST", fees+"/payments", pay(1), "Idempotency-Key", uniq("k"))
	admin.want(403, "READ_ONLY", "POST", fees+"/payments", pay(1), "Idempotency-Key", uniq("k"))
	stranger.want(404, "NOT_FOUND", "POST", fees+"/payments", pay(1), "Idempotency-Key", uniq("k"))
	st, out := owner.postFile(fees+"/proofs", pic.Bytes())
	if st != 200 {
		t.Fatalf("the boss's photo of the transfer, while stopped: %d %v", st, out)
	}
	owner.want(422, "VALIDATION", "POST", fees+"/payments", pay(out["id"])) // no key
	// the same request sent twice: one body, since pay() writes the time into it
	key, sent := uniq("k"), pay(out["id"])
	p := owner.want(200, "", "POST", fees+"/payments", sent, "Idempotency-Key", key)["payment"].(map[string]any)
	again := owner.want(200, "", "POST", fees+"/payments", sent, "Idempotency-Key", key)["payment"].(map[string]any)
	pid := p["id"].(float64)
	if p["status"] != "submitted" || p["amount"].(float64) != 345 || p["due_then"].(float64) != 345 || again["id"] != p["id"] {
		t.Fatalf("sent in at the head office: %v / %v", p, again)
	}
	// the payment is the merchant's: the store's page and the head office's read the same one
	for what, url := range map[string]string{"the head office": fees + "/payments", "the store": store + "/payments"} {
		if l := owner.want(200, "", "GET", url, nil)["payments"].([]any); len(l) != 1 || l[0].(map[string]any)["id"].(float64) != pid {
			t.Fatalf("the payment as %s lists it: %v", what, l)
		}
	}
	if l := area.want(200, "", "GET", fees+"/payments", nil)["payments"].([]any); len(l) != 1 {
		t.Fatalf("the area manager reads the payments: %v", l)
	}
	if st, _, body := area.raw(fmt.Sprintf("%s/payments/%.0f/proof", fees, pid)); st != 200 || !bytes.Equal(body, pic.Bytes()) {
		t.Fatalf("the photo, read at the head office: %d", st)
	}
	if st, _, _ := stranger.raw(fmt.Sprintf("%s/payments/%.0f/proof", fees, pid)); st != 404 {
		t.Fatalf("another merchant read the photo: %d", st)
	}
	if k := book(area); k["due"].(float64) != 345 || k["waiting"].(float64) != 1 || k["waiting_amount"].(float64) != 345 {
		t.Fatalf("sent in, nothing booked: %v", k)
	}
	withdraw := fmt.Sprintf("%s/payments/%.0f/withdraw", fees, pid)
	area.want(403, "BOSS_ONLY", "POST", withdraw, nil)
	admin.want(403, "READ_ONLY", "POST", withdraw, nil)
	if w := owner.want(200, "", "POST", withdraw, nil)["payment"].(map[string]any); w["status"] != "withdrawn" {
		t.Fatalf("withdrawn at the head office: %v", w)
	}
	// sent in again and confirmed: paid in full, so working again
	st, out = owner.postFile(fees+"/proofs", pic.Bytes())
	if st != 200 {
		t.Fatalf("the second photo: %d %v", st, out)
	}
	p2 := owner.want(200, "", "POST", fees+"/payments", pay(out["id"]), "Idempotency-Key", uniq("k"))["payment"].(map[string]any)["id"].(float64)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/fees/payments/%.0f/confirm", p2), map[string]any{}, "Idempotency-Key", uniq("k"))
	if k := book(owner); k["due"].(float64) != 0 || k["waiting"].(float64) != 0 || k["_locked"] != false {
		t.Fatalf("paid at the head office: %v", k)
	}
	owner.want(200, "", "POST", hq+"/groups", map[string]any{"name": "三店", "branches": []int64{b2}})
	if l := lines(owner, ""); len(l) != 2 || l[0].(map[string]any)["kind"] != "fee_pay" || l[0].(map[string]any)["amount"].(float64) != -345 ||
		l[0].(map[string]any)["due_after"].(float64) != 0 {
		t.Fatalf("the book after the payment: %v", l)
	}
	// the payment is the merchant's, not a store's: the area manager reads it too
	if l := lines(area, ""); len(l) != 1 || l[0].(map[string]any)["kind"] != "fee_pay" {
		t.Fatalf("what the area manager reads of the book: %v", l)
	}

	// the lists as files: what the page shows, the amounts in pesos
	file := func(c *client, url string, n int, has ...string) []string {
		t.Helper()
		st, h, body := c.raw(url)
		if st != 200 || !strings.Contains(h.Get("Content-Disposition"), ".xlsx") {
			t.Fatalf("%s as a file: %d %v", url, st, h)
		}
		_, sh := sheets(t, body)
		if len(sh) != n {
			t.Fatalf("%s: %d sheets, want %d", url, len(sh), n)
		}
		for _, w := range has {
			if !strings.Contains(strings.Join(sh, ""), w) {
				t.Fatalf("%s does not say %q:\n%s", url, w, strings.Join(sh, "\n"))
			}
		}
		return sh
	}
	no := orderNo(t, orderID)
	sh := file(owner, fees+"/lines?format=xlsx&lang=zh", 1, "门店", storeName, "订单服务费", "商城单", no, "5%", "3.45", "-3.45", "PHP", "付款")
	if strings.Contains(sh[0], "商户号") {
		t.Fatalf("the head office's file names the merchant on every row:\n%s", sh[0])
	}
	if sh := file(owner, store+"/lines?format=xlsx&lang=en", 1, "Order fee", "Mall order", no, "3.45", "Payment"); strings.Contains(sh[0], storeName) ||
		strings.Contains(sh[0], ">Store<") {
		t.Fatalf("the store's file has a column for the store:\n%s", sh[0])
	}
	if sh := file(area, fees+"/lines?format=xlsx&lang=zh", 1, "付款", "-3.45"); strings.Contains(sh[0], no) {
		t.Fatalf("the area manager's file has the first store's order:\n%s", sh[0])
	}
	file(owner, fees+"/lines?format=xlsx&lang=zh&kind=fee_pay", 1, "付款")
	manila, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	month := time.Now().In(manila).Format("2006-01")
	for _, url := range []string{fees, store} {
		file(owner, url+"/statements?format=xlsx&lang=zh", 1, month, "月底欠", "商城单 服务费", "3.45", "本月还没结束")
		file(owner, url+"/payments?format=xlsx&lang=zh", 1, "已确认", "已撤回", "3.45", "9F3K")
	}
	cook.want(403, "FORBIDDEN", "GET", store+"/lines?format=xlsx", nil)
	stranger.want(404, "NOT_FOUND", "GET", store+"/payments?format=xlsx", nil)
	// the platform's: the merchants, the lines, the payments, a merchant's months
	file(admin, fmt.Sprintf("/admin/fees/merchants?format=xlsx&lang=zh&q=%s", merchantName), 2, merchantName, fmt.Sprintf("M-%d", merchant), "PHP")
	file(admin, fmt.Sprintf("/admin/fees/lines?format=xlsx&lang=zh&merchant_id=%d", merchant), 1, "商户号", merchantName, storeName, no, "3.45", "付款")
	file(admin, fmt.Sprintf("/admin/fees/payments?format=xlsx&lang=zh&merchant_id=%d", merchant), 1, merchantName, "已确认", "已撤回", "3.45")
	file(admin, mURL+"/statements?format=xlsx&lang=zh&currency=PHP", 1, month, "3.45")
	for _, url := range []string{"/admin/fees/merchants?format=xlsx", "/admin/fees/lines?format=xlsx", "/admin/fees/payments?format=xlsx",
		mURL + "/statements?format=xlsx&currency=PHP", "/admin/fees/sources", "/admin/fees/sources?format=xlsx"} {
		for _, c := range []*client{newClient(t), owner} {
			c.want(401, "UNAUTHENTICATED", "GET", url, nil)
		}
	}

	// the open API's order carries the fee it was charged
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	_, got := newOpenCall(t, token).want(200, "", "GET", "/orders/"+no)
	if k, _ := got["data"].(map[string]any)["platform_service_fee"].(map[string]any); k == nil || k["source"] != "mall" || k["rate_bp"].(float64) != 500 ||
		k["state"] != "charged" || k["currency"] != "PHP" || k["base"].(float64) != 6900 || k["fee"].(float64) != 345 ||
		k["charged"].(float64) != 345 || k["returned"].(float64) != 0 || k["charged_at"] == nil {
		t.Fatalf("the open API's order: %v", got["data"])
	}
	_, list := newOpenCall(t, token).want(200, "", "GET", fmt.Sprintf("/stores/%d/orders?created_from=%s&created_to=%s", f.branchID,
		time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05Z"), time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05Z")))
	if l, _ := list["data"].([]any); len(l) != 1 || l[0].(map[string]any)["platform_service_fee"].(map[string]any)["fee"].(float64) != 345 {
		t.Fatalf("the open API's list of orders: %v", list)
	}

	// where the merchant's orders are placed: the one mall order of these 30 days
	src := admin.want(200, "", "GET", "/admin/fees/sources?q="+merchantName, nil)
	if rows := src["rows"].([]any); src["days"].(float64) != 30 || len(rows) != 1 {
		t.Fatalf("the sources: %v", src)
	} else if r := rows[0].(map[string]any); r["merchant_id"].(float64) != float64(merchant) || r["stores"].(float64) != 2 || r["watch"] != false ||
		r["now"].(map[string]any)["mall"].(float64) != 1 || r["now"].(map[string]any)["mall_share"].(float64) != 100 ||
		r["before"].(map[string]any)["mall_share"] != nil || r["drop"] != nil {
		t.Fatalf("the merchant's sources: %v", r)
	}
	admin.want(200, "", "GET", "/admin/fees/sources?days=7", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/fees/sources?days=5", nil)
	file(admin, "/admin/fees/sources?format=xlsx&lang=zh&days=90&q="+merchantName, 1, merchantName, "100%")
}
