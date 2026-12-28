package httpapi_test

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 7: the keys' interface.
func TestR13OpsInterface(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, plaza := f.plazaCity(t, "PH")
	opsFastWrites(t)
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("采集"), "perms": app.OpsPerms,
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	_, out = oc.want(200, "", "POST", "/accounts/batch", map[string]any{"accounts": []map[string]any{{"ref": uniq("r"), "name": "栏目" + uniq(""),
		"plaza_id": plaza}}}, "Idempotency-Key", uniq("i"))
	acc := out["results"].([]any)[0].(map[string]any)
	if acc["ok"] != true {
		t.Fatalf("the account: %v", acc)
	}
	id := int64(acc["account"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE customers SET closed_at = coalesce(closed_at, now()), phone = 'closed:' || id WHERE id=$1`, id)
	})

	// B54a-7: a file to be checked is, however true is written; what is no
	// yes or no is refused, and nothing queued
	file := []byte(`{"as": ` + strconv.FormatInt(id, 10) + `, "body": "x"}`)
	post := func(status int, code, v string) map[string]any {
		t.Helper()
		_, out := oc.want(status, code, "POST", "/jobs?kind=posts&validate_only="+v, file, "Content-Type", "application/x-ndjson", "Idempotency-Key", uniq("i"))
		if _, err := a.DB.Exec(ctx, `DELETE FROM ops_jobs WHERE key_id=$1`, kid); err != nil { // two at work at most
			t.Fatal(err)
		}
		return out
	}
	for v, want := range map[string]bool{"true": true, "1": true, "True": true, "TRUE": true, "false": false, "0": false, "": false} {
		if j := post(202, "", v)["job"].(map[string]any); (j["validate_only"] == true) != want {
			t.Fatalf("validate_only=%s: %v", v, j)
		}
	}
	post(422, "VALIDATION", "yes")

	// B54a-24: a reason sent without its length (chunked) is kept
	req, _ := http.NewRequest("POST", server.URL+"/ops/v1/accounts/"+strconv.FormatInt(id, 10)+"/pause", io.MultiReader(strings.NewReader(`{"reason": "先停`), strings.NewReader(`一下"}`)))
	req.Header.Set("X-Forwarded-For", me.ip)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+oc.token)
	req.Header.Set("Idempotency-Key", uniq("i"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	var why string
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(ops_pause_why, '') FROM customers WHERE id=$1 AND ops_paused_at IS NOT NULL`, id).Scan(&why); err != nil || why != "先停一下" {
		t.Fatalf("paused, and why: %d %q %v", res.StatusCode, why, err)
	}
	// and none at all is none
	oc.want(200, "", "POST", "/accounts/"+strconv.FormatInt(id, 10)+"/resume", nil, "Idempotency-Key", uniq("i"))

	// B54a-3: the inbox says what to ask with next. It is that of every
	// account there is, those of other tests too: read to its end first
	since := 0.0
	for i := 0; ; i++ {
		_, out := oc.want(200, "", "GET", "/inbox?since="+strconv.FormatInt(int64(since), 10), nil)
		n := len(out["items"].([]any))
		next, _ := out["next"].(float64)
		if n == 0 {
			if next != since || out["more"] != false {
				t.Fatalf("nothing new after %v: %v", since, out)
			}
			break
		}
		if next <= since || i > 1000 {
			t.Fatalf("%d entries after %v, and to ask with next: %v", n, since, out["next"])
		}
		since = next
	}
	// B54a-25: a number past the 2^31 is none, not an error of ours
	for _, p := range []string{"/admin/ops/posts?account_id=9000000000", "/admin/ops/overview?plaza_id=9000000000", "/admin/ops/news?key_id=9000000000"} {
		admin.want(200, "", "GET", p, nil)
	}
}
