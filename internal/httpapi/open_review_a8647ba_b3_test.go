package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, third batch: limits, signatures and
// reliability (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 3 批”). Each
// of these failed before the fix.

// publishEvents hands out every event written (FanOutEvents, as the
// sender does every second): GET /open/v1/events reads them once published
// (review a8647ba D-6), and the sender does not run in tests.
func publishEvents(t *testing.T) {
	t.Helper()
	for {
		n, err := a.FanOutEvents(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

// D-3, D-4: a failure whose words are Chinese is written (it was cut in
// the middle of a character and never kept, tried again every minute for
// ever); a delivery whose address's secret cannot be read is a failed try
// that waits (it was handed back and taken again every second).
func TestReviewA8647bDeliveryFailuresWritten(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
	tick() // what other tests left
	// 97 × 服 after "HTTP 500: ": 301 bytes, the 300th inside a character
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(strings.Repeat("服", 97)))
	}))
	defer failing.Close()
	fine := newHookCatcher(t)
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	base := fmt.Sprintf("/merchant/branches/%d/webhooks", f.branchID)
	add := func(u string) int64 {
		made := owner.want(201, "", "POST", base, map[string]any{"url": u, "types": []string{"item.sold_out"},
			"branch_ids": []int64{f.branchID}, "password": "password1"})
		return int64(made["webhook"].(map[string]any)["id"].(float64))
	}
	chinese, broken := add(failing.URL+"/hook"), add(fine.srv.URL+"/hook")
	if _, err := a.DB.Exec(ctx, `UPDATE webhook_endpoints SET secret = '\x00'::bytea WHERE id=$1`, broken); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out = true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	tick()
	type del struct {
		status, lastError string
		attempts, tries   int
		waits             bool
	}
	of := func(ep int64) del {
		t.Helper()
		var d del
		if err := a.DB.QueryRow(ctx, `SELECT d.status, d.last_error, d.attempts, (SELECT count(*) FROM webhook_attempts x WHERE x.delivery_id = d.id),
				d.next_at > now() + interval '30 seconds' AND d.locked_until IS NULL
			FROM webhook_deliveries d WHERE d.endpoint_id=$1`, ep).Scan(&d.status, &d.lastError, &d.attempts, &d.tries, &d.waits); err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := of(chinese); d.attempts != 1 || d.tries != 1 || !strings.HasPrefix(d.lastError, "HTTP 500: 服") || d.status != "pending" || !d.waits {
		t.Fatalf("the Chinese failure: %+v", d)
	}
	if d := of(broken); d.attempts != 1 || d.tries != 1 || d.lastError != "the address's signing secret could not be read" ||
		d.status != "pending" || !d.waits {
		t.Fatalf("the address whose secret cannot be read: %+v", d)
	}
	if got := fine.take(); len(got) != 0 {
		t.Fatalf("sent unsigned: %d", len(got))
	}
}

// A-3: a real key that expired or was revoked, tried again and again, is a
// program to be fixed, not a guess: the address's other keys go on.
func TestReviewA8647bRealKeysNotGuesses(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	keys := fmt.Sprintf("/merchant/branches/%d/open-keys", f.branchID)
	_, good := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	gone, revoked := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	owner.want(200, "", "POST", fmt.Sprintf("%s/%d/revoke", keys, gone), map[string]any{"reason": "test", "password": "password1"})
	oc := newOpenCall(t, revoked)
	for range 12 {
		oc.want(401, "KEY_REVOKED", "GET", "/me")
	}
	oc.token = good
	oc.want(200, "", "GET", "/me")
	// a made-up one still counts
	oc.token = "hm_live_" + strings.Repeat("0", 34) + "BBBBBB"
	for range 10 {
		oc.want(401, "KEY_INVALID", "GET", "/me")
	}
	oc.token = good
	oc.want(429, "RATE_LIMITED", "GET", "/me")
}

// A-3: a partner's token whose hour is over is not a guess either.
func TestReviewA8647bOldPartnerTokenNotAGuess(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	out := admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("聚合"), "platform_ids": []int64{grabID(t)}})
	clientID, secret := out["partner"].(map[string]any)["client_id"].(string), out["client_secret"].(string)
	pc := newPlatformCall(t)
	token := func() string {
		t.Helper()
		_, tok := pc.want(200, "", "POST", "/oauth/token", map[string]any{"grant_type": "client_credentials", "client_id": clientID, "client_secret": secret})
		return tok["access_token"].(string)
	}
	old := token()
	if _, err := a.DB.Exec(ctx, `UPDATE open_partner_tokens SET expires_at = now() - interval '1 minute'
		WHERE partner_id = (SELECT id FROM open_partners WHERE client_id=$1)`, clientID); err != nil {
		t.Fatal(err)
	}
	pc.token = old
	for range 12 {
		pc.want(401, "TOKEN_INVALID", "GET", "/stores/x/status", nil)
	}
	pc.token = token()
	pc.want(403, "STORE_NOT_BOUND", "GET", "/stores/x/status", nil)
}

// A-11: made-up keys are not kept in the cache of keys looked up, so that
// they cannot fill it and push the real ones out.
func TestReviewA8647bMadeUpKeysNotKept(t *testing.T) {
	before := httpSrv.OpenCachedCallers()
	for range 6 {
		b := make([]byte, 21)
		_, _ = rand.Read(b)
		newOpenCall(t, "hm_live_"+hex.EncodeToString(b)).want(401, "KEY_INVALID", "GET", "/me")
	}
	newOpenCall(t, "hm_live_x").want(401, "KEY_INVALID", "GET", "/me")
	if after := httpSrv.OpenCachedCallers(); after > before {
		t.Fatalf("made-up keys kept: %d before, %d after", before, after)
	}
}

func grabID(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// E-2: one partner, Grab and foodpanda, the same shop number on both: the
// number alone is not guessed; ?platform= says which.
func TestReviewA8647bShopOnTwoPlatforms(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	grab := grabID(t)
	var fp int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='FP'`).Scan(&fp); err != nil {
		t.Fatal(err)
	}
	c, m := 3000, 2000
	for _, p := range []int64{grab, fp} {
		if _, err := a.SaveBranchPlatforms(ctx, f.branchID, 0, []app.BranchPlatformInput{{PlatformID: p, Enabled: true,
			OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}}); err != nil {
			t.Fatal(err)
		}
	}
	admin := adminClient(t)
	out := admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("聚合"), "platform_ids": []int64{grab, fp}})
	clientID, secret := out["partner"].(map[string]any)["client_id"].(string), out["client_secret"].(string)
	pc := newPlatformCall(t)
	_, tok := pc.want(200, "", "POST", "/oauth/token", map[string]any{"grant_type": "client_credentials", "client_id": clientID, "client_secret": secret})
	pc.token = tok["access_token"].(string)
	owner := twoStepOwner(t, f)
	shop := uniq("S-")
	for _, p := range []int64{grab, fp} {
		code := owner.want(201, "", "POST", fmt.Sprintf("/merchant/branches/%d/platform-bindings/code", f.branchID),
			map[string]any{"platform_id": p, "password": "password1"})
		pc.want(201, "", "POST", "/bindings", map[string]any{"code": code["code"], "shop_ref": shop})
	}
	bound := func(p int64) bool {
		t.Helper()
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM branch_platforms WHERE branch_id=$1 AND platform_id=$2 AND shop_ref=$3
			AND partner_id IS NOT NULL`, f.branchID, p, shop).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if !bound(grab) || !bound(fp) {
		t.Fatal("bound on both")
	}
	pc.want(409, "PLATFORM_NEEDED", "GET", "/stores/"+url.PathEscape(shop)+"/status", nil)
	_, st := pc.want(200, "", "GET", "/stores/"+url.PathEscape(shop)+"/status?platform=FP", nil)
	if d := dataOf(st); d["platform"] != "foodpanda" && d["platform"] != "FP" {
		t.Fatalf("foodpanda's status: %v", st)
	}
	pc.want(409, "PLATFORM_NEEDED", "GET", "/stores/"+url.PathEscape(shop)+"/catalog", nil)
	pc.want(409, "PLATFORM_NEEDED", "DELETE", "/bindings/"+url.PathEscape(shop), nil)
	pc.want(204, "", "DELETE", "/bindings/"+url.PathEscape(shop)+"?platform=FP", nil)
	if !bound(grab) || bound(fp) {
		t.Fatalf("after foodpanda's unbinding: Grab %v, foodpanda %v", bound(grab), bound(fp))
	}
	// one left: the number alone is enough again
	pc.want(200, "", "GET", "/stores/"+url.PathEscape(shop)+"/status", nil)
}

// C2-1: a count line's place_id as a string, as the reads give it.
func TestReviewA8647bCountPlaceAsString(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	milk := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	place := owner.want(200, "", "POST", base+"/stock/places", map[string]any{"name": uniq("冷柜")})
	sheet := owner.want(200, "", "POST", base+"/stock/count-sheets", map[string]any{"name": uniq("每天"), "item_ids": []any{milk["id"]}})
	_, key := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryDaily}})
	o := newOpenCall(t, key)
	store := fmt.Sprintf("/stores/%d", f.branchID)
	_, cnt, _ := o.write(201, "", "POST", store+"/stock/counts", map[string]any{"sheet_id": fmt.Sprint(sheet["id"])}, "Idempotency-Key", uniq("idem"))
	cid := cnt["data"].(map[string]any)["id"].(string)
	line := fmt.Sprintf("%s/stock/counts/%s/lines/%v", store, cid, milk["id"])
	o.write(200, "", "PUT", line, map[string]any{"qty": 3500000, "place_id": fmt.Sprint(place["id"])}, "Idempotency-Key", uniq("idem"))
	o.write(422, "VALIDATION", "PUT", line, map[string]any{"qty": 3500000, "place_id": "x"}, "Idempotency-Key", uniq("idem"))
}
