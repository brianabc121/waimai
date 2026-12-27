package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// The directory's entries a key puts in, over HTTP (docs/OPS_API_DESIGN.md
// §10): one, the same again, a batch of them as a file; the back office's
// 黄页 › 导入.
func TestOpsDirectoryAPI(t *testing.T) {
	ctx := context.Background()
	opsFastWrites(t)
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
	admin := opsAdminClient(t)
	me := newClient(t)
	key := func(perms ...string) *opsCall {
		out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("黄页"), "perms": perms,
			"allowed_ips": []string{me.ip}, "password": "password1"})
		kid := int64(out["key"].(map[string]any)["id"].(float64))
		t.Cleanup(func() {
			_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
		})
		return &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	}
	oc, posts := key("directory"), key("post")
	src := admin.want(200, "", "POST", "/admin/ops/sources", map[string]any{"name": uniq("开放数据"), "url": "https://overture.example",
		"kind": "open", "uses": "summary", "credit": "Overture Maps 开放数据", "license_note": "CDLA-Permissive-2.0"})
	sid := src["source"].(map[string]any)["id"]
	n := 0
	item := func() map[string]any {
		n++
		return map[string]any{"kind": "business", "category": "chinese-restaurant", "name": fmt.Sprintf("福满楼%s", uniq("f")),
			"phones": []string{fmt.Sprintf("+63 2 8%03d %04d", rand.IntN(1000), rand.IntN(10000))}, "address": "Ongpin St 88",
			"at": []float64{lat + 0.003*float64(n), lng}, "source": map[string]any{"id": sid, "date": "2026-11-30"}, "ref": uniq("r")}
	}

	_, cats := oc.want(200, "", "GET", "/directory/categories", nil)
	if len(cats["categories"].([]any)) == 0 {
		t.Fatalf("the categories: %v", cats)
	}
	_, _ = oc.want(200, "", "GET", "/sources", nil)
	posts.want(403, "KEY_NOT_ALLOWED", "POST", "/directory/entries", item(), "Idempotency-Key", uniq("i"))
	one := item()
	_, got := oc.want(201, "", "POST", "/directory/entries", one, "Idempotency-Key", uniq("i"))
	e := got["entry"].(map[string]any)
	code := e["code"].(string)
	if e["status"] != "live" {
		t.Fatalf("put in: %v", e)
	}
	// its ref again, with another Idempotency-Key: the same entry
	_, got = oc.want(200, "", "POST", "/directory/entries", one, "Idempotency-Key", uniq("i"))
	if got["entry"].(map[string]any)["code"] != code || got["entry"].(map[string]any)["existing"] != true {
		t.Fatalf("its ref: %v", got)
	}
	_, got = oc.want(200, "", "GET", "/directory/entries/"+code, nil)
	if got["entry"].(map[string]any)["state"] != "live" {
		t.Fatalf("its state: %v", got)
	}
	page := me.want(200, "", "GET", "/yp/entries/"+code, nil)
	if ops, _ := page["ops"].(map[string]any); ops["name"] != "Overture Maps 开放数据" {
		t.Fatalf("its page says where it is from: %v", page["ops"])
	}
	// the same one again: waiting in 黄页 › 导入
	twin := item()
	twin["phones"], twin["at"] = one["phones"], one["at"]
	_, got = oc.want(409, "DUPLICATE", "POST", "/directory/entries", twin, "Idempotency-Key", uniq("i"))
	held := got["error"].(map[string]any)["details"].(map[string]any)["held_id"]
	l := admin.want(200, "", "GET", "/admin/community/yp-imports", nil)
	found := false
	for _, h := range l["held"].([]any) {
		found = found || h.(map[string]any)["id"] == held
	}
	if !found {
		t.Fatalf("waiting: %v", l)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp-imports/%v/merge", held), map[string]any{"code": code, "note": "同一家"})
	admin.want(409, "HELD_DECIDED", "POST", fmt.Sprintf("/admin/community/yp-imports/%v/drop", held), map[string]any{})
	tab := admin.want(200, "", "GET", "/admin/community/yp?tab=imported&q="+code, nil)
	if len(tab["entries"].([]any)) != 1 {
		t.Fatalf("待核实: %v", tab)
	}
	list := admin.want(200, "", "GET", "/admin/ops/directory", nil)
	if len(list["entries"].([]any)) == 0 {
		t.Fatalf("what was put in: %v", list)
	}

	// a batch as a file
	var file strings.Builder
	for range 2 {
		b := item()
		fmt.Fprintf(&file, `{"name": %q, "category": "chinese-restaurant", "address": "Ongpin St", "at": [%v, %v], "source": {"id": %v}}`+"\n",
			b["name"], b["at"].([]float64)[0], lng, sid)
	}
	_, got = oc.want(202, "", "POST", "/jobs?kind=directory", []byte(file.String()), "Idempotency-Key", uniq("i"), "Content-Type", "application/x-ndjson")
	if j := got["job"].(map[string]any); j["kind"] != "directory" || j["total"].(float64) != 2 {
		t.Fatalf("the batch: %v", j)
	}
	posts.want(403, "KEY_NOT_ALLOWED", "POST", "/jobs", map[string]any{"kind": "directory", "items": []any{item()}}, "Idempotency-Key", uniq("i"))
	_, got = oc.want(202, "", "POST", "/jobs", map[string]any{"kind": "directory", "validate_only": true, "items": []any{item()}}, "Idempotency-Key", uniq("i"))
	if got["job"].(map[string]any)["validate_only"] != true {
		t.Fatalf("checked only: %v", got)
	}
	oc.want(200, "", "DELETE", "/directory/entries/"+code, nil, "Idempotency-Key", uniq("i"))
	me.want(404, "YP_NOT_FOUND", "GET", "/yp/entries/"+code, nil)
}
