package httpapi_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// hookCatcher is a merchant's server that webhooks go to.
type hookCatcher struct {
	srv    *httptest.Server
	status atomic.Int32
	mu     sync.Mutex
	got    []hookGot
}

type hookGot struct {
	id, ts, sig string
	raw         []byte
	body        map[string]any
}

func newHookCatcher(t *testing.T) *hookCatcher {
	h := &hookCatcher{}
	h.status.Store(200)
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		g := hookGot{id: r.Header.Get("webhook-id"), ts: r.Header.Get("webhook-timestamp"), sig: r.Header.Get("webhook-signature"), raw: raw}
		_ = json.Unmarshal(raw, &g.body)
		h.mu.Lock()
		h.got = append(h.got, g)
		h.mu.Unlock()
		w.WriteHeader(int(h.status.Load()))
		_, _ = w.Write([]byte("thanks"))
	}))
	t.Cleanup(h.srv.Close)
	return h
}

// take is what came since the last take.
func (h *hookCatcher) take() []hookGot {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.got
	h.got = nil
	return out
}

// signedBy checks the Standard Webhooks signature with each secret.
func signedBy(t *testing.T, g hookGot, secrets ...string) {
	t.Helper()
	ts, err := strconv.ParseInt(g.ts, 10, 64)
	if err != nil || time.Since(time.Unix(ts, 0)) > 5*time.Minute {
		t.Fatalf("timestamp %q", g.ts)
	}
	sigs := strings.Fields(g.sig)
	for _, sec := range secrets {
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sec, "whsec_"))
		if err != nil {
			t.Fatal(err)
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(g.id + "." + g.ts + "." + string(g.raw)))
		want := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
		found := false
		for _, s := range sigs {
			found = found || s == want
		}
		if !found {
			t.Fatalf("no signature by %s…: %q", sec[:10], g.sig)
		}
	}
	if len(sigs) != len(secrets) {
		t.Fatalf("signatures %q, want %d", g.sig, len(secrets))
	}
}

func onlyOf(t *testing.T, l []hookGot, typ string) hookGot {
	t.Helper()
	if len(l) != 1 || l[0].body["type"] != typ {
		types := []any{}
		for _, g := range l {
			types = append(types, g.body["type"])
		}
		t.Fatalf("want one %s, got %v", typ, types)
	}
	return l[0]
}

func hookData(g hookGot) map[string]any {
	d, _ := g.body["data"].(map[string]any)
	return d
}

func TestOpenWebhooks(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
	tick() // what other tests left
	hook := newHookCatcher(t)
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	base := "/merchant/branches/" + b + "/webhooks"
	owner := twoStepOwner(t, f)

	// a store without a key or an address writes no events
	quiet := newFixture(t)
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=true WHERE id=$1`, quiet.itemID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM open_events WHERE branch_id=$1`, quiet.branchID).Scan(&n)
	if n != 0 {
		t.Fatalf("events of a store nobody listens to: %d", n)
	}

	// only the owner, with the password again; https on the internet only
	login(t, f.cashier).want(403, "OWNER_ONLY", "GET", base, nil)
	in := map[string]any{"url": hook.srv.URL + "/hook", "types": []string{"order.created", "order.status_changed", "item.sold_out", "item.back_in_stock"},
		"branch_ids": []int64{f.branchID}, "note": "ERP"}
	owner.want(401, "BAD_PASSWORD", "POST", base, in)
	in["password"] = "password1"
	a.WebhookLocal = false
	owner.want(422, "VALIDATION", "POST", base, in)
	for _, u := range []string{"http://example.com/x", "https://10.0.0.8/x", "https://localhost/x", "https://user:pw@example.com/x", "https://intranet/x"} {
		owner.want(422, "VALIDATION", "POST", base, map[string]any{"url": u, "types": []string{"order.created"},
			"branch_ids": []int64{f.branchID}, "password": "password1"})
	}
	a.WebhookLocal = true
	owner.want(422, "VALIDATION", "POST", base, map[string]any{"url": hook.srv.URL, "types": []string{"order.paid"},
		"branch_ids": []int64{f.branchID}, "password": "password1"})
	made := owner.want(201, "", "POST", base, in)
	secret := made["secret"].(string)
	wh := made["webhook"].(map[string]any)
	wid := int64(wh["id"].(float64))
	if !strings.HasPrefix(secret, "whsec_") || !strings.HasSuffix(wh["hint"].(string), secret[len(secret)-4:]) {
		t.Fatalf("secret %q, hint %v", secret, wh["hint"])
	}
	list := owner.want(200, "", "GET", base, nil)
	if l := list["webhooks"].([]any); len(l) != 1 || l[0].(map[string]any)["url"] != hook.srv.URL+"/hook" {
		t.Fatalf("list %v", list)
	}
	if strings.Contains(fmt.Sprint(list), secret) {
		t.Fatal("the secret is listed")
	}

	// an order comes: order.created, signed, the order as the API reads it,
	// the customer's phone masked
	cust := verifiedCustomer(t)
	oid := pickupOrder(t, f, cust)
	tick()
	g := onlyOf(t, hook.take(), "order.created")
	signedBy(t, g, secret)
	d := hookData(g)
	obj := d["object"].(map[string]any)
	if g.body["id"] != g.id || !strings.HasPrefix(g.id, "evt_") || g.body["store_id"] != b || g.body["api_version"] != "v1" ||
		d["object_type"] != "order" || d["object_id"] != orderNo(t, oid) || obj["id"] != orderNo(t, oid) || d["version"].(float64) < 1 {
		t.Fatalf("message %s", g.raw)
	}
	cu := obj["customer"].(map[string]any)
	var phone string
	_ = a.DB.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, oid).Scan(&phone)
	if cu["masked"] != true || phone == "" || strings.Contains(string(g.raw), phone) {
		t.Fatalf("contacts sent: %v", cu)
	}
	v1 := d["version"].(float64)

	// accepted: status_changed with what it was before, a later version
	key, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{"order.view", "order.handle"}})
	oc := newOpenCall(t, token)
	oc.write(200, "", "POST", "/orders/"+orderNo(t, oid)+"/accept", map[string]any{}, "Idempotency-Key", uniq("acc"))
	tick()
	g = onlyOf(t, hook.take(), "order.status_changed")
	d = hookData(g)
	if d["previous"].(map[string]any)["acceptance_status"] != "pending" || d["version"].(float64) <= v1 ||
		d["object"].(map[string]any)["acceptance_status"] != "accepted" {
		t.Fatalf("status_changed %s", g.raw)
	}
	// and the status it had as the reads name one, which object (the
	// order as it is when the message is sent) no longer says (评估 96a6f25 第 3 批)
	if d["previous"].(map[string]any)["status"] != "pending_acceptance" || d["object"].(map[string]any)["status"] != "preparing" {
		t.Fatalf("status_changed says no status before: %s", g.raw)
	}

	// the address fails: tried again in a minute, the answer kept
	hook.status.Store(500)
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	tick()
	onlyOf(t, hook.take(), "item.sold_out")
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("tried again at once: %d", len(l))
	}
	dl := owner.want(200, "", "GET", base+fmt.Sprintf("/%d/deliveries?status=failed", wid), nil)["deliveries"].([]any)
	if len(dl) != 1 {
		t.Fatalf("failed deliveries %v", dl)
	}
	fd := dl[0].(map[string]any)
	next, _ := time.Parse(time.RFC3339, fd["next_at"].(string))
	if fd["status"] != "pending" || fd["attempts"].(float64) != 1 || fd["last_code"].(float64) != 500 ||
		!strings.HasPrefix(fd["last_error"].(string), "HTTP 500: thanks") || next.Before(time.Now().Add(50*time.Second)) {
		t.Fatalf("delivery %v", fd)
	}
	soldOut := int64(fd["id"].(float64))
	// three days on it is given up
	if _, err := a.DB.Exec(ctx, `UPDATE open_events e SET created_at = now() - interval '3 days' FROM webhook_deliveries d
		WHERE d.event_id = e.id AND d.id=$1`, soldOut); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET next_at=now() WHERE id=$1`, soldOut); err != nil {
		t.Fatal(err)
	}
	tick()
	hook.take()
	var st string
	var tries int
	_ = a.DB.QueryRow(ctx, `SELECT status, attempts FROM webhook_deliveries WHERE id=$1`, soldOut).Scan(&st, &tries)
	if st != "failed" || tries != 2 {
		t.Fatalf("after 3 days: %s %d", st, tries)
	}
	// every try is kept, and the message as it goes now
	det := owner.want(200, "", "GET", base+fmt.Sprintf("/%d/deliveries/%d", wid, soldOut), nil)
	at := det["attempts"].([]any)
	if len(at) != 2 || at[0].(map[string]any)["code"].(float64) != 500 || at[1].(map[string]any)["n"].(float64) != 2 ||
		det["message"].(map[string]any)["type"] != "item.sold_out" || det["message_id"] != det["message"].(map[string]any)["id"] {
		t.Fatalf("delivery detail %v", det)
	}
	if w := owner.want(200, "", "GET", base, nil)["webhooks"].([]any)[0].(map[string]any); w["failed_24h"].(float64) < 1 ||
		w["sent_24h"].(float64) != 2 || w["avg_ms_24h"] == nil {
		t.Fatalf("24 hours %v", w)
	}

	// nothing through for three days: the address is turned off and the
	// owner told; meanwhile what happens is not sent
	if _, err := a.DB.Exec(ctx, `UPDATE webhook_endpoints SET failing_since = now() - interval '3 days 1 minute' WHERE id=$1`, wid); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=false WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	tick()
	onlyOf(t, hook.take(), "item.back_in_stock")
	w := owner.want(200, "", "GET", base, nil)["webhooks"].([]any)[0].(map[string]any)
	if w["status"] != "disabled" || w["disabled_reason"] == "" {
		t.Fatalf("not turned off: %v", w)
	}
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action='webhook.auto_disabled' AND (detail->>'webhook_id')::bigint=$1`, wid).Scan(&n)
	if n != 1 {
		t.Fatalf("auto_disabled audits %d", n)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("sent while off: %d", len(l))
	}

	// on again with what was missed since it started failing: the sold out
	// given up, the back in stock that failed and the sold out while off
	hook.status.Store(204)
	owner.want(401, "BAD_PASSWORD", "POST", base+fmt.Sprintf("/%d/enable", wid), map[string]any{"backfill": true})
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/enable", wid), map[string]any{"backfill": true, "password": "password1"})
	tick()
	got := hook.take()
	types := map[any]int{}
	for _, g := range got {
		types[g.body["type"]]++
		signedBy(t, g, secret)
	}
	if len(got) != 3 || types["item.back_in_stock"] != 1 || types["item.sold_out"] != 2 {
		t.Fatalf("backfill %v", types)
	}
	w = owner.want(200, "", "GET", base, nil)["webhooks"].([]any)[0].(map[string]any)
	if w["status"] != "active" || w["failing_since"] != nil || w["last_ok_at"] == nil {
		t.Fatalf("after enable %v", w)
	}

	// sent again by hand: the same message id
	ok := owner.want(200, "", "GET", base+fmt.Sprintf("/%d/deliveries?status=ok", wid), nil)["deliveries"].([]any)
	last := ok[0].(map[string]any)
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/deliveries/%v/resend", wid, last["id"]), nil)
	tick()
	g = onlyOf(t, hook.take(), last["type"].(string))
	if g.id != fmt.Sprintf("evt_%v", last["event_id"]) {
		t.Fatalf("resent %s, want evt_%v", g.id, last["event_id"])
	}
	// given up long ago (older than 15 days): not resent
	if _, err := a.DB.Exec(ctx, `UPDATE open_events e SET created_at = now() - interval '16 days' FROM webhook_deliveries d
		WHERE d.event_id = e.id AND d.id=$1`, soldOut); err != nil {
		t.Fatal(err)
	}
	owner.want(409, "NOT_RESENDABLE", "POST", base+fmt.Sprintf("/%d/deliveries/%d/resend", wid, soldOut), nil)

	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out=false WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	tick()
	onlyOf(t, hook.take(), "item.back_in_stock")

	// a new secret: the old one signs too for 7 days
	rot := owner.want(200, "", "POST", base+fmt.Sprintf("/%d/rotate", wid), map[string]any{"password": "password1"})
	secret2 := rot["secret"].(string)
	if secret2 == secret || rot["webhook"].(map[string]any)["old_until"] == nil {
		t.Fatalf("rotate %v", rot)
	}
	test := owner.want(200, "", "POST", base+fmt.Sprintf("/%d/test", wid), nil)["result"].(map[string]any)
	if test["OK"] != true || test["Code"].(float64) != 204 {
		t.Fatalf("test %v", test)
	}
	g = onlyOf(t, hook.take(), "webhook.test")
	signedBy(t, g, secret2, secret)

	// a key: its own addresses, the events it may read, its stores
	other := newFixture(t)
	otherOwner := twoStepOwner(t, other)
	_, otherToken := newOpenKey(t, otherOwner, other.branchID, map[string]any{"perms": []string{"order.view"}})
	oc.write(403, "FORBIDDEN", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"member.created"},
		"store_ids": []string{b}}, "Idempotency-Key", uniq("w"))
	oc.write(422, "VALIDATION", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"order.created"},
		"store_ids": []string{fmt.Sprint(other.branchID)}}, "Idempotency-Key", uniq("w"))
	idem := uniq("w")
	body := map[string]any{"url": hook.srv.URL + "/k", "types": []string{"order.created", "order.cancelled"}, "store_ids": []string{b}}
	_, kw, _ := oc.write(201, "", "POST", "/webhooks", body, "Idempotency-Key", idem)
	kd := kw["data"].(map[string]any)
	ksecret := kd["secret"].(string)
	if !strings.HasPrefix(ksecret, "whsec_") || kd["customer_contacts"] != false || kd["store_ids"].([]any)[0] != b {
		t.Fatalf("key's address %v", kd)
	}
	h, again, raw := oc.write(201, "", "POST", "/webhooks", body, "Idempotency-Key", idem)
	if h.Get("Idempotent-Replayed") != "true" || strings.Contains(string(raw), ksecret) || again["data"].(map[string]any)["id"] != kd["id"] {
		t.Fatalf("replayed with the secret: %s", raw)
	}
	// a key's address's delivery, as the stable API shows it
	var kdel int64
	_ = a.DB.QueryRow(ctx, `SELECT d.id FROM webhook_deliveries d WHERE d.endpoint_id=$1 ORDER BY d.id LIMIT 1`, wid).Scan(&kdel)
	newOpenCall(t, token).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/webhooks/%d/deliveries/%d", wid, kdel))
	_, kl := oc.want(200, "", "GET", "/webhooks")
	if l := kl["data"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != kd["id"] {
		t.Fatalf("key's list %v", kl)
	}
	newOpenCall(t, otherToken).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/webhooks/%v", kd["id"]))
	// the owner sees it, made by the key
	w2 := owner.want(200, "", "GET", base, nil)["webhooks"].([]any)
	if len(w2) != 2 || w2[1].(map[string]any)["key_id"].(float64) != float64(key) {
		t.Fatalf("owner's list %v", w2)
	}
	// a key at the back office never reaches the owner's addresses
	keyed(t, token).want(403, "KEY_NOT_ALLOWED", "GET", base, nil, "Authorization", "Bearer "+token, "X-Requested-With", "")

	// both addresses get the next order, each signed with its own secret
	oid2 := pickupOrder(t, f, cust)
	tick()
	got = hook.take()
	if len(got) != 2 {
		t.Fatalf("two addresses: %d", len(got))
	}
	for _, g := range got {
		if g.body["type"] != "order.created" || g.id != got[0].id {
			t.Fatalf("%s", g.raw)
		}
	}
	_, kdl := oc.want(200, "", "GET", fmt.Sprintf("/webhooks/%v/deliveries", kd["id"]))
	kfirst := kdl["data"].([]any)[0].(map[string]any)
	_, kdet := oc.want(200, "", "GET", fmt.Sprintf("/webhooks/%v/deliveries/%v", kd["id"], kfirst["id"]))
	if a := kdet["data"].(map[string]any)["attempts"].([]any); len(a) != 1 || a[0].(map[string]any)["ok"] != true ||
		kfirst["event_id"] != got[0].id || kfirst["status"] != "ok" || kfirst["object_id"] != orderNo(t, oid2) {
		t.Fatalf("key's delivery %v %v", kfirst, kdet)
	}

	// the events read back: only those the key may read (an order key reads
	// the catalog, not members or stock), in the order they were published
	if _, err := a.DB.Exec(ctx, `UPDATE open_events SET created_at = created_at - interval '5 seconds' WHERE branch_id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	publishEvents(t) // read once handed out (review a8647ba D-6)
	_, ev := oc.want(200, "", "GET", "/events?limit=100")
	prev := 0
	orders := []map[string]any{}
	for _, e := range ev["data"].([]any) {
		m := e.(map[string]any)
		typ := m["type"].(string)
		if strings.HasPrefix(typ, "member.") || strings.HasPrefix(typ, "table.") || strings.HasPrefix(typ, "stock.") {
			t.Fatalf("an event the key may not read: %v", typ)
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(m["id"].(string), "evt_"))
		if id <= prev {
			t.Fatal("not oldest first")
		}
		prev = id
		if strings.HasPrefix(typ, "order.") {
			orders = append(orders, m)
		}
	}
	if len(orders) != 3 || orders[2]["data"].(map[string]any)["object_id"] != orderNo(t, oid2) ||
		orders[2]["data"].(map[string]any)["object"].(map[string]any)["customer"].(map[string]any)["masked"] != true {
		t.Fatalf("order events %v", orders)
	}
	_, ev2 := oc.want(200, "", "GET", "/events?since="+orders[0]["id"].(string)+"&types=order.created")
	if l := ev2["data"].([]any); len(l) != 1 || ev2["next_since"] != l[0].(map[string]any)["id"] || ev2["has_more"] != false {
		t.Fatalf("since %v", ev2)
	}
	oc.want(403, "FORBIDDEN", "GET", "/events?types=member.created")
	oc.want(422, "VALIDATION", "GET", "/events?types=order.paid")
	oc.want(404, "NOT_FOUND", "GET", "/events?store_id="+fmt.Sprint(other.branchID))

	// the platform's view (开放平台 › Webhook): every merchant's addresses,
	// the deliveries, the message as it went (contacts masked), resend kept
	// in the log
	adm := adminClient(t)
	var mid int64
	_ = a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid)
	al := adm.want(200, "", "GET", fmt.Sprintf("/admin/open-api/webhooks?merchant_id=%d", mid), nil)
	if items := al["items"].([]any); len(items) != 2 || items[0].(map[string]any)["merchant"] == "" ||
		al["total"].(float64) != 2 || al["summary"].(map[string]any)["endpoints"].(float64) < 2 {
		t.Fatalf("platform's list %v", al)
	}
	if strings.Contains(fmt.Sprint(al), secret) || strings.Contains(fmt.Sprint(al), ksecret) {
		t.Fatal("the platform's list shows a secret")
	}
	adm.want(422, "VALIDATION", "GET", "/admin/open-api/webhooks?status=odd", nil)
	if l := adm.want(200, "", "GET", fmt.Sprintf("/admin/open-api/webhooks?merchant_id=%d&status=disabled", mid), nil); l["total"].(float64) != 0 {
		t.Fatalf("none is off %v", l)
	}
	adl := adm.want(200, "", "GET", fmt.Sprintf("/admin/open-api/webhooks/%d/deliveries?status=ok", wid), nil)
	var orderDel map[string]any
	for _, x := range adl["deliveries"].([]any) {
		if m := x.(map[string]any); m["type"] == "order.created" {
			orderDel = m
			break
		}
	}
	if orderDel == nil {
		t.Fatalf("platform's deliveries %v", adl)
	}
	adet := adm.want(200, "", "GET", fmt.Sprintf("/admin/open-api/webhooks/%d/deliveries/%v", wid, orderDel["id"]), nil)
	msg := adet["message"].(map[string]any)
	if len(adet["attempts"].([]any)) < 1 || msg["type"] != "order.created" ||
		msg["data"].(map[string]any)["object"].(map[string]any)["customer"].(map[string]any)["masked"] != true {
		t.Fatalf("platform's delivery %v", adet)
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/open-api/webhooks", nil)
	adm.want(200, "", "POST", fmt.Sprintf("/admin/open-api/webhooks/%d/deliveries/%v/resend", wid, orderDel["id"]), nil)
	var logged int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='webhook.resend' AND target_id=$1`,
		int64(orderDel["id"].(float64))).Scan(&logged)
	if logged != 1 {
		t.Fatal("the platform's resend is not in the log")
	}
	tick()
	onlyOf(t, hook.take(), "order.created")

	// a key the platform revokes takes its addresses too
	pkey, ptoken := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{"order.view"}})
	newOpenCall(t, ptoken).write(201, "", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/p", "types": []string{"order.created"},
		"store_ids": []string{b}}, "Idempotency-Key", uniq("w"))
	if l := owner.want(200, "", "GET", base, nil)["webhooks"].([]any); len(l) != 3 {
		t.Fatalf("with the platform-revoked key's %d", len(l))
	}
	adm.want(200, "", "POST", fmt.Sprintf("/admin/open-api/callers/%d/revoke", pkey), map[string]any{"reason": "leaked"})
	if l := owner.want(200, "", "GET", base, nil)["webhooks"].([]any); len(l) != 2 {
		t.Fatalf("after the platform revoked %d", len(l))
	}

	// the key revoked, its addresses go with it
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/open-keys/%d/revoke", b, key),
		map[string]any{"reason": "done", "password": "password1"})
	if l := owner.want(200, "", "GET", base, nil)["webhooks"].([]any); len(l) != 1 {
		t.Fatalf("after revoke %d", len(l))
	}

	// the event that began the failing is older than failing_since: turned
	// off and on again, it is sent again too (from another address: the
	// owner has used up the burst of changes)
	owner.ip = newClient(t).ip
	hook.status.Store(503)
	pickupOrder(t, f, cust)
	tick()
	onlyOf(t, hook.take(), "order.created")
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/disable", wid), map[string]any{"password": "password1"})
	hook.status.Store(204)
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/enable", wid), map[string]any{"backfill": true, "password": "password1"})
	tick()
	onlyOf(t, hook.take(), "order.created")

	// turned off by hand and removed: nothing more is sent
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/disable", wid), map[string]any{"password": "password1"})
	pickupOrder(t, f, cust)
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("sent while off: %d", len(l))
	}
	owner.want(200, "", "POST", base+fmt.Sprintf("/%d/delete", wid), map[string]any{"password": "password1"})
	if l := owner.want(200, "", "GET", base, nil)["webhooks"].([]any); len(l) != 0 {
		t.Fatalf("after delete %d", len(l))
	}
}

// TestWebhookWaits is §6.8's schedule: 1 minute, 5, 30, 2 hours, 5, 10,
// then every 12 hours.
func TestWebhookWaits(t *testing.T) {
	want := []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour, 12 * time.Hour, 12 * time.Hour}
	for i, w := range want {
		if got := app.WebhookWait(i + 1); got != w {
			t.Fatalf("after failure %d: %v, want %v", i+1, got, w)
		}
	}
}
