package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 4985cb9, batch 2 (privacy and changing an order's details), over
// HTTP: the platform's 订单查询 card names only its fields, a change's
// phones and accounts never whole (F1-2, D-2); a phone finds orders only
// whole (D-1); the open API's cursor carries the order number, not our id
// (D-4); the order desk asks whether a number is a customer's account at
// most 30 times a minute a person (D2-4). Each failed before its fix.

// adminCardFields are the fields of the order on the 订单查询 card.
var adminCardFields = map[string]bool{"id": true, "order_no": true, "public_no": true, "day_seq": true, "kind": true,
	"order_type": true, "service_type": true, "display_status": true, "payment_status": true, "close_reason": true,
	"customer_name": true, "customer_phone": true, "contact_phone": true, "address_line": true, "address_unit": true,
	"currency": true, "timezone": true, "totals": true, "credit_paid": true, "due": true, "refunded": true,
	"created_at": true, "scheduled_for": true, "accepted_at": true, "packed_at": true, "handed_off_at": true,
	"details_changed_at": true, "completed_at": true, "closed_at": true, "items": true, "delivery": true, "refunds": true}

func TestReview4985AdminCardOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	oid := fmt.Sprint(id)
	var phone string
	if err := a.DB.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, id).Scan(&phone); err != nil {
		t.Fatal(err)
	}
	// the desk changes the contact's phone and WeChat; the store accepts;
	// the customer asks to change the phone again
	desk := login(t, f.cashier)
	desk.want(200, "", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"contact_phone": "+639179876543",
		"contact_wechat": "wx_ann_2026", "reason": "message"}, "Idempotency-Key", uniq("k"))
	login(t, f.owner).want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	o := cust.want(200, "", "POST", "/customer/orders/"+token+"/details", map[string]any{"contact_phone": "+639175550001"},
		"Idempotency-Key", uniq("k"))
	if o["change_request"] == nil {
		t.Fatalf("no request: %v", o)
	}
	// the store sees the change and the request whole
	mine := desk.want(200, "", "GET", "/merchant/orders/"+oid, nil)
	raw, _ := json.Marshal(mine)
	if !strings.Contains(string(raw), "9179876543") || !strings.Contains(string(raw), "9175550001") {
		t.Fatalf("the store's own view: %s", raw)
	}

	card := adminClient(t).want(200, "", "GET", "/admin/orders/"+oid, nil)
	raw, _ = json.Marshal(card)
	for _, whole := range []string{"9179876543", "wx_ann_2026", "9175550001", strings.TrimPrefix(phone, "+")} {
		if strings.Contains(string(raw), whole) {
			t.Errorf("the card carries %s whole: %s", whole, raw)
		}
	}
	ord := card["order"].(map[string]any)
	for k := range ord {
		if !adminCardFields[k] {
			t.Errorf("the card's order has %q", k)
		}
	}
	if ord["order_no"] != orderNo(t, id) || !strings.Contains(ord["contact_phone"].(string), "•") ||
		!strings.HasSuffix(ord["contact_phone"].(string), "6543") || ord["details_changed_at"] == nil ||
		len(ord["items"].([]any)) != 1 || ord["totals"].(map[string]any)["total"] == nil {
		t.Fatalf("the card: %v", ord)
	}
	var looks int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_logs WHERE kind='order' AND target_id=$1`, id).Scan(&looks); err != nil ||
		looks != 0 {
		t.Fatalf("looks kept %d: %v", looks, err)
	}
}

func TestReview4985AdminFindsByWholePhone(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id, _ := f.order(t, verifiedCustomer(t))
	var phone string
	if err := a.DB.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, id).Scan(&phone); err != nil {
		t.Fatal(err)
	}
	digits := strings.TrimPrefix(phone, "+") // 63 and the 10 digits of the number at home
	home := digits[len(digits)-10:]
	admin := adminClient(t)
	find := func(status int, code, p string) bool {
		t.Helper()
		out := admin.want(status, code, "GET", "/admin/orders?"+url.Values{"phone": {p}}.Encode(), nil)
		l, _ := out["orders"].([]any)
		for _, x := range l {
			if int64(x.(map[string]any)["id"].(float64)) == id {
				return true
			}
		}
		return false
	}
	// by its ending, the hidden digits were found one at a time: under 7
	// digits is no number, 8 of them find nothing
	for _, tail := range []string{home[4:], home[5:]} {
		find(422, "PHONE_WHOLE", tail)
	}
	if find(200, "", home[2:]) {
		t.Error("its last 8 digits found the order")
	}
	// whole: as kept, spaced, dialled at home with its 0, without the code
	for _, p := range []string{phone, "+63 " + home[:3] + " " + home[3:6] + " " + home[6:], "0" + home, home} {
		if !find(200, "", p) {
			t.Errorf("%q did not find the order", p)
		}
	}
	// another country's code, or another number ending alike, find nothing
	for _, p := range []string{"1" + home, home[:9] + string(rune('0'+(home[9]-'0'+1)%10))} {
		if find(200, "", p) {
			t.Errorf("%q found the order", p)
		}
	}
}

func TestReview4985CursorNamesTheOrder(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	cust := verifiedCustomer(t)
	var ids []int64
	for i := 0; i < 3; i++ {
		id, _ := f.order(t, cust)
		ids = append(ids, id)
	}
	erp := newOpenCall(t, token)
	base := fmt.Sprintf("/stores/%d/orders", f.branchID)
	_, p1 := erp.want(200, "", "GET", base+"?limit=2")
	cur := p1["next_cursor"].(string)
	raw, err := base64.RawURLEncoding.DecodeString(cur)
	if err != nil {
		t.Fatal(err)
	}
	// the cursor's last part is the order's number, and no part is our id. Not a
	// search of the text: the number starts with the date (2026…), which our id
	// 2026 or 202 is the start of too.
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[2] != orderNo(t, ids[1]) || slices.Contains(parts, fmt.Sprint(ids[1])) {
		t.Fatalf("the cursor reads %q; the page ended at %s (our id %d)", raw, orderNo(t, ids[1]), ids[1])
	}
	_, p2 := erp.want(200, "", "GET", base+"?limit=2&cursor="+cur)
	if l := p2["data"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != orderNo(t, ids[0]) {
		t.Fatalf("page 2: %v", p2)
	}
	// our id where the number was is no cursor
	bad := base64.RawURLEncoding.EncodeToString([]byte(parts[0] + ":" + parts[1] + ":" + fmt.Sprint(ids[1])))
	erp.want(422, "VALIDATION", "GET", base+"?limit=2&cursor="+bad)
}

func TestReview4985PhoneAccountLimited(t *testing.T) {
	f := newFixture(t)
	ask := fmt.Sprintf("/merchant/branches/%d/phone-account?phone=", f.branchID)
	desk := login(t, f.cashier)
	for i := 0; i < 30; i++ {
		desk.want(200, "", "GET", ask+url.QueryEscape(fmt.Sprintf("+6391700%05d", i)), nil)
	}
	desk.want(429, "RATE_LIMITED", "GET", ask+url.QueryEscape("+639170099999"), nil)
	// another person at the store asks as before
	if out := login(t, f.owner).want(200, "", "GET", ask+url.QueryEscape("+639170099999"), nil); out["account"] != false {
		t.Fatalf("the owner: %v", out)
	}
}
