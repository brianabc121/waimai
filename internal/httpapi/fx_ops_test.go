package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// 平台运营接口第四批上③ over HTTP (docs/OPS_API_DESIGN.md §12): a key
// pushes a currency set to 接口推送 and reports a wrong price; the back
// office sees whose they are.
func TestFxOpsAPI(t *testing.T) {
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE fx_meta SET next_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FxFetchDue(ctx); err != nil {
		t.Fatal(err)
	}
	admin := opsAdminClient(t)
	me := newClient(t)
	key := func(perms ...string) *opsCall {
		out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("汇率"), "perms": perms,
			"allowed_ips": []string{me.ip}, "password": "password1"})
		kid := int64(out["key"].(map[string]any)["id"].(float64))
		t.Cleanup(func() {
			_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
		})
		return &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	}
	oc, news := key("fx"), key("news")
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE fx_currencies SET feed='auto', push_note='{}' WHERE code='MMK'`)
	})
	// the last weekday that has a price, and the one before
	var day, prev string
	var before float64
	if err := a.DB.QueryRow(ctx, `SELECT day::text FROM fx_rates WHERE src='blend' AND ccy='MMK' ORDER BY day DESC LIMIT 1`).Scan(&day); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT day::text, per_usd FROM fx_rates WHERE src='blend' AND ccy='MMK' AND day < $1::date
		ORDER BY day DESC LIMIT 1`, day).Scan(&prev, &before); err != nil {
		t.Fatal(err)
	}
	if d, _ := time.Parse(time.DateOnly, day); time.Since(d) > 9*24*time.Hour {
		t.Skipf("the stub's last price is of %s", day)
	}

	_, got := oc.want(200, "", "GET", "/fx/currencies", nil)
	if list, _ := got["currencies"].([]any); len(list) < 20 {
		t.Fatalf("currencies: %v", got)
	}
	push := map[string]any{"day": day, "rates": []any{map[string]any{"ccy": "MMK", "per_usd": before * 1.02}}, "source_note": "市面牌价"}
	news.want(403, "KEY_NOT_ALLOWED", "PUT", "/fx/rates", push, "Idempotency-Key", uniq("i"))
	oc.want(409, "FX_NOT_PUSH", "PUT", "/fx/rates", push, "Idempotency-Key", uniq("i"))
	// the back office sets it to 接口推送, with the page's line
	var mmk map[string]any
	for _, c := range admin.want(200, "", "GET", "/admin/fx/currencies", nil)["currencies"].([]any) {
		if c := c.(map[string]any); c["code"] == "MMK" {
			mmk = c
		}
	}
	if mmk == nil || mmk["feed"] != "auto" {
		t.Fatalf("the kyat: %v", mmk)
	}
	mmk["feed"], mmk["push_note"] = "push", map[string]string{"zh": "平台整理的参考价"}
	admin.want(200, "", "PUT", "/admin/fx/currencies/MMK", mmk)
	admin.want(422, "VALIDATION", "PUT", "/admin/fx/currencies/USD", map[string]any{"shown": true, "feed": "push"})
	_, got = oc.want(200, "", "PUT", "/fx/rates", push, "Idempotency-Key", uniq("i"))
	if rates, _ := got["rates"].([]any); len(rates) != 1 || rates[0].(map[string]any)["status"] != "saved" || got["saved"] != float64(1) {
		t.Fatalf("pushed: %v", got)
	}
	b := me.want(200, "", "GET", "/rates/board?country=MM&lang=zh", nil)
	if pushed, _ := b["pushed"].(map[string]any); pushed["MMK"] != "平台整理的参考价" {
		t.Fatalf("the board's line: %v", b["pushed"])
	}

	// a wrong price of an automatic currency
	fix := map[string]any{"ccy": "EUR", "day": prev, "per_usd": 0.5, "reason": "欧洲央行当天的参考价"}
	_, got = oc.want(201, "", "POST", "/fx/corrections", fix, "Idempotency-Key", uniq("i"))
	h := got["held"].(map[string]any)
	if h["kind"] != "fix" || h["status"] != "pending" || h["reason"] != "欧洲央行当天的参考价" {
		t.Fatalf("the fix: %v", got)
	}
	// two a minute
	oc.want(429, "OPS_LIMIT", "POST", "/fx/corrections", fix, "Idempotency-Key", uniq("i"))
	_, got = oc.want(200, "", "GET", "/fx/held?status=pending", nil)
	if list, _ := got["held"].([]any); len(list) != 1 {
		t.Fatalf("the key's held: %v", got)
	}
	// the back office sees whose it is, and throws it out
	list := admin.want(200, "", "GET", "/admin/fx/held", nil)
	found := false
	for _, x := range list["held"].([]any) {
		if x := x.(map[string]any); x["id"] == h["id"] {
			found = x["kind"] == "fix" && x["key"] != ""
		}
	}
	if !found {
		t.Fatalf("the back office's held: %v", list)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/fx/held/%d/discard", int64(h["id"].(float64))), nil)
}
