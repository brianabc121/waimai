package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API's alerts (docs/OPEN_API_DESIGN.md §9.5, Q22): what the worker
// finds opens an alert once, told to the alert webhook (again at the next
// look while it fails) and, for a merchant's key or address, to the owner;
// one quiet for 30 minutes closes, and opens again untold within 6 hours.
func TestOpenAlerts(t *testing.T) {
	a := need(t)
	ctx := context.Background()

	// the alert webhook: down first, then up
	var mu sync.Mutex
	var got []map[string]any
	down := true
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		got = append(got, v)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	t.Setenv("WALLET_ALERT_WEBHOOK", hook.URL)

	// a store with two keys, one of them revoked; a partner pushing for another
	s := newStore(t, false)
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	in := app.OpenKeyInput{Name: uniq("对接"), BranchIDs: []int64{s.branchID}, Perms: []string{"order.view"}, Password: "password1"}
	k1, _, err := a.CreateOpenKey(ctx, u, s.branchID, in)
	noErr(t, err)
	in.Name = uniq("旧的")
	k2, _, err := a.CreateOpenKey(ctx, u, s.branchID, in)
	noErr(t, err)
	noErr(t, a.RevokeOpenKey(ctx, u, s.branchID, k2.ID, "换了新的", "password1"))
	f := newPushStore(t, "auto")
	pid := f.partner.ID
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&mid))
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM open_alerts WHERE key_id = ANY($1) OR partner_id = $2 OR merchant_id = $3`,
			`DELETE FROM open_api_stats WHERE key_id = ANY($1) OR partner_id = $2 OR merchant_id = $3`,
			`DELETE FROM open_api_requests WHERE key_id = ANY($1) OR partner_id = $2 OR merchant_id = $3`} {
			_, _ = a.DB.Exec(context.Background(), q, []int64{k1.ID, k2.ID}, pid, mid)
		}
	})

	now := time.Now().UTC().Truncate(time.Minute)
	stat := func(key, partner, merchant int64, class, count, limited int) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `INSERT INTO open_api_stats (grain, bucket, key_id, partner_id, merchant_id, method, route, class,
			count, limited, sum_ms, max_ms, hist) VALUES ('m', $1, $2, $3, $4, 'GET', '/open/v1/stores/{store}/orders', $5, $6, $7, 0, 0,
			'{0,0,0,0,0,0,0,0,0,0,0}')`, now, key, partner, merchant, class, count, limited)
		noErr(t, err)
	}
	req := func(key, partner int64, method, route string, status int, code, country, ip string) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `INSERT INTO open_api_requests (at, request_id, key_id, partner_id, merchant_id, method, route,
			status, code, duration_ms, ip, country) VALUES (now(), 'r', $1, $2, 0, $3, $4, $5, $6, 1, $7, $8)`,
			key, partner, method, route, status, code, ip, country)
		noErr(t, err)
	}
	// 1. key 1: 25 of 100 calls answered 5xx (25%, more than 20)
	stat(k1.ID, 0, mid, 2, 75, 0)
	stat(k1.ID, 0, mid, 5, 25, 0)
	// 2. the partner limited 1,200 times
	stat(0, pid, 0, 4, 1200, 1200)
	// 3. the partner's pushes refused 6 times (the 3 limited are not refusals)
	for i := 0; i < 6; i++ {
		code := "ITEM_UNKNOWN"
		if i >= 4 {
			code = "VALIDATION"
		}
		req(0, pid, "POST", app.PushRoute, 422, code, "", "203.0.113.5")
	}
	for i := 0; i < 3; i++ {
		req(0, pid, "POST", app.PushRoute, 429, "RATE_LIMITED", "", "203.0.113.5")
	}
	// 4. 3 pushes of 3 with amounts that disagree
	for i := 0; i < 3; i++ {
		_, err := a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37550), nil)
		noErr(t, err)
	}
	// 5. a webhook address failing for 25 hours
	var ep int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO webhook_endpoints (merchant_id, url, secret, secret_last4, types, all_branches,
		failing_since, created_by) VALUES ($1, 'https://hooks.example.com/hm', '\x00', 'abcd', '{order.created}', true,
		now() - interval '25 hours', (SELECT id FROM users WHERE username=$2)) RETURNING id`, mid, s.ownerName).Scan(&ep))
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM webhook_endpoints WHERE id=$1`, ep) })
	// 6. key 1 called from three countries in the hour
	for _, cc := range []string{"PH", "SG", "PH", "JP"} {
		req(k1.ID, 0, "GET", "/open/v1/me", 200, "", cc, "198.51.100.7")
	}
	// 7. the revoked key tried twice
	req(k2.ID, 0, "GET", "/open/v1/me", 401, "KEY_REVOKED", "", "198.51.100.9")
	req(k2.ID, 0, "GET", "/open/v1/me", 401, "KEY_REVOKED", "", "198.51.100.8")
	// 8. the server made a call wait
	req(k1.ID, 0, "GET", "/open/v1/me", 503, "SERVER_BUSY", "", "198.51.100.7")

	n, err := a.OpenAlertsCheck(ctx)
	noErr(t, err)
	if n < 7 {
		t.Fatalf("opened %d", n)
	}
	type mine struct {
		id                        int64
		facts                     map[string]any
		sent, noted, closed, read bool
	}
	look := func(kind string, key, partner, endpoint int64) mine {
		t.Helper()
		var m mine
		var sent, noted, closed, read *time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT id, facts, sent_at, noted_at, closed_at, read_at FROM open_alerts
			WHERE kind=$1 AND key_id=$2 AND partner_id=$3 AND endpoint_id=$4 ORDER BY id DESC LIMIT 1`, kind, key, partner, endpoint).
			Scan(&m.id, &m.facts, &sent, &noted, &closed, &read))
		m.sent, m.noted, m.closed, m.read = sent != nil, noted != nil, closed != nil, read != nil
		return m
	}
	errs := look(app.AlertErrors, k1.ID, 0, 0)
	if errs.facts["c5"] != 25.0 || errs.facts["calls"] != 100.0 || errs.sent || !errs.noted {
		t.Fatalf("errors: %+v", errs)
	}
	lim := look(app.AlertLimited, 0, pid, 0)
	if lim.facts["limited"] != 1200.0 || lim.noted {
		t.Fatalf("limited (a partner: no owner to tell): %+v", lim)
	}
	ref := look(app.AlertPushRefused, 0, pid, 0)
	if ref.facts["refused"] != 6.0 || len(ref.facts["codes"].([]any)) != 2 {
		t.Fatalf("refused: %+v", ref)
	}
	mis := look(app.AlertMismatch, 0, pid, 0)
	if mis.facts["pushed"] != 3.0 || mis.facts["mismatch"] != 3.0 {
		t.Fatalf("mismatch: %+v", mis)
	}
	wh := look(app.AlertWebhookFailing, 0, 0, ep)
	if wh.facts["url"] != "https://hooks.example.com/hm" || !wh.noted {
		t.Fatalf("webhook: %+v", wh)
	}
	cc := look(app.AlertKeyCountries, k1.ID, 0, 0)
	if strings.Join(toStrings(cc.facts["countries"]), ",") != "JP,PH,SG" || !cc.noted {
		t.Fatalf("countries: %+v", cc)
	}
	rv := look(app.AlertRevokedTried, k2.ID, 0, 0)
	if rv.facts["tries"] != 2.0 || rv.facts["last_ip"] == "" || !rv.noted {
		t.Fatalf("revoked: %+v", rv)
	}
	look(app.AlertBusy, 0, 0, 0)

	// the webhook was down: nothing marked told; up now, the next look tells
	mu.Lock()
	down = false
	mu.Unlock()
	_, err = a.OpenAlertsCheck(ctx)
	noErr(t, err)
	if !look(app.AlertErrors, k1.ID, 0, 0).sent || !look(app.AlertMismatch, 0, pid, 0).sent {
		t.Fatal("not told once the webhook was up")
	}
	mu.Lock()
	var texts []string
	for _, v := range got {
		texts = append(texts, v["text"].(string))
	}
	mu.Unlock()
	all := strings.Join(texts, "\n")
	for _, want := range []string{"开放平台告警", "5 分钟内出错（5xx）25 次，占 25.0%", "5 分钟内被限流 1200 次", "推单被拒 6 张",
		"金额不符 3 张（100.0%）", "连续失败超过 24 小时", "从 3 个国家调用（JP、PH、SG）", "1 小时内还被试了 2 次"} {
		if !strings.Contains(all, want) {
			t.Fatalf("the webhook did not hear %q:\n%s", want, all)
		}
	}

	// the platform's view and 知道了
	v, err := a.AdminOpenAlerts(ctx)
	noErr(t, err)
	if !v.Webhook || v.Unread < 8 {
		t.Fatalf("view: webhook %v unread %d", v.Webhook, v.Unread)
	}
	before, err := a.OpenAlertsUnread(ctx)
	noErr(t, err)
	noErr(t, a.ReadOpenAlert(ctx, app.AdminActor{ID: 1}, errs.id))
	after, err := a.OpenAlertsUnread(ctx)
	noErr(t, err)
	if after != before-1 || !look(app.AlertErrors, k1.ID, 0, 0).read {
		t.Fatalf("知道了: %d → %d", before, after)
	}
	wantCode(t, a.ReadOpenAlert(ctx, app.AdminActor{ID: 1}, 1<<40), "NOT_FOUND")

	// the countries go quiet: still open within 30 minutes, closed after
	_, err = a.DB.Exec(ctx, `DELETE FROM open_api_requests WHERE key_id=$1 AND country <> ''`, k1.ID)
	noErr(t, err)
	_, err = a.OpenAlertsCheck(ctx)
	noErr(t, err)
	if look(app.AlertKeyCountries, k1.ID, 0, 0).closed {
		t.Fatal("closed at once")
	}
	_, err = a.DB.Exec(ctx, `UPDATE open_alerts SET seen_at = seen_at - interval '31 minutes' WHERE id=$1`, cc.id)
	noErr(t, err)
	_, err = a.OpenAlertsCheck(ctx)
	noErr(t, err)
	if !look(app.AlertKeyCountries, k1.ID, 0, 0).closed {
		t.Fatal("not closed after 30 quiet minutes")
	}
	// again within 6 hours: the same alert, opened again, not told again
	mu.Lock()
	heard := len(got)
	mu.Unlock()
	for _, c := range []string{"PH", "SG", "JP"} {
		req(k1.ID, 0, "GET", "/open/v1/me", 200, "", c, "198.51.100.7")
	}
	_, err = a.OpenAlertsCheck(ctx)
	noErr(t, err)
	again := look(app.AlertKeyCountries, k1.ID, 0, 0)
	mu.Lock()
	defer mu.Unlock()
	if again.id != cc.id || again.closed || len(got) != heard {
		t.Fatalf("again: %+v, the webhook heard %d more", again, len(got)-heard)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
