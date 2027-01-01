package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"testing"
	"time"
)

// Review 1184f67, batch 6: 运营接口、黄页 over HTTP.

// B52b-9: where a page of chats ends is read or said to be wrong, never left
// out: the first page over and over was the rest of them.
func TestR14OpsChatsBefore(t *testing.T) {
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("私聊"), "perms": []string{"chat"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	at := time.Now().In(time.FixedZone("", 8*3600)).Format(time.RFC3339Nano)
	oc.want(200, "", "GET", "/chats?before_at="+url.QueryEscape(at)+"&before_id=7", nil)
	admin.want(200, "", "GET", "/admin/ops/chats?before_at="+url.QueryEscape(at)+"&before_id=7", nil)
	for _, c := range []struct{ q, field string }{
		{"before_at=" + at + "&before_id=7", "before_at"}, // its + not escaped: a space
		{"before_at=yesterday&before_id=7", "before_at"},
		{"before_id=7", "before_at"},
		{"before_at=" + url.QueryEscape(at), "before_id"},
		{"before_at=" + url.QueryEscape(at) + "&before_id=x", "before_id"},
	} {
		_, got := oc.want(422, "VALIDATION", "GET", "/chats?"+c.q, nil)
		e, _ := got["error"].(map[string]any)
		if d, _ := e["details"].(map[string]any); d["field"] != c.field {
			t.Fatalf("%s: %v", c.q, got)
		}
		admin.want(422, "VALIDATION", "GET", "/admin/ops/chats?"+c.q, nil)
	}
}

// F26a-8: what one may list at a point, and the country it is in.
func TestR14YpQuotaOfAPoint(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	who := verifiedCustomer(t)
	who.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	q := who.want(200, "", "GET", fmt.Sprintf("/customer/yp/quota?lat=%f&lng=%f", lat+0.01, lng), nil)
	if q["country"] != cc || q["mode"] != "open" {
		t.Fatalf("at the point: %v", q)
	}
}
