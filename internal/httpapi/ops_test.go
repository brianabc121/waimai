package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's own API at /ops/v1 (docs/OPS_API_DESIGN.md §5, §16): the
// back office makes a key with its addresses; the key signs in from them
// only, does what its permissions say, carries an Idempotency-Key on every
// write, and every call is in the request log under the key.

type opsCall struct {
	t     *testing.T
	ip    string
	token string
}

func (o *opsCall) want(status int, code, method, path string, body any, headers ...string) (http.Header, map[string]any) {
	o.t.Helper()
	var rd io.Reader = http.NoBody
	if raw, ok := body.([]byte); ok {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, server.URL+"/ops/v1"+path, rd)
	req.Header.Set("X-Forwarded-For", o.ip)
	req.Header.Set("Content-Type", "application/json")
	if o.token != "" {
		req.Header.Set("Authorization", "Bearer "+o.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		o.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	if res.StatusCode != status || errCode(out) != code {
		o.t.Fatalf("%s %s: want %d %q, got %d %q (%s)", method, path, status, code, res.StatusCode, errCode(out), b)
	}
	return res.Header, out
}

// opsAdminClient is a platform administrator signed in, with two steps on.
func opsAdminClient(t *testing.T) *client {
	t.Helper()
	ctx := context.Background()
	if err := a.EnsurePlatformAdmin(ctx, "admin-opshttp", "password1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE users SET totp_on_at = NULL WHERE username='admin-opshttp'`); err != nil {
		t.Fatal(err)
	}
	c := adminLogin(t, "admin-opshttp")
	// two steps turned on after signing in (the sign-in would ask for its code)
	if _, err := a.DB.Exec(ctx, `UPDATE users SET totp_on_at = now() WHERE username='admin-opshttp'`); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOpsAPI(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f
	var plaza int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(min(id), 0) FROM plazas`).Scan(&plaza); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE community_settings SET ops_rules = '{}'`); err != nil {
		t.Fatal(err)
	}

	admin := opsAdminClient(t)
	me := newClient(t)
	admin.want(422, "VALIDATION", "POST", "/admin/ops/keys", map[string]any{"name": "采集", "perms": []string{"feed"},
		"allowed_ips": []string{}, "password": "password1"})
	admin.want(401, "BAD_PASSWORD", "POST", "/admin/ops/keys", map[string]any{"name": "采集", "perms": []string{"feed"},
		"allowed_ips": []string{me.ip}, "password": "nope"})
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("采集"), "perms": []string{"feed", "accounts"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	token := out["token"].(string)
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	list := admin.want(200, "", "GET", "/admin/ops/keys", nil)
	if b, _ := json.Marshal(list); strings.Contains(string(b), token) {
		t.Fatal("the list shows the key")
	}
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/ops/keys", nil)

	// signed in from its address only
	(&opsCall{t: t, ip: me.ip}).want(401, "UNAUTHENTICATED", "GET", "/me", nil)
	(&opsCall{t: t, ip: me.ip, token: "hm_ops_" + strings.Repeat("a", 40)}).want(401, "KEY_INVALID", "GET", "/me", nil)
	away := newClient(t).ip
	(&opsCall{t: t, ip: away, token: token}).want(403, "IP_NOT_ALLOWED", "GET", "/me", nil)
	// refused, the call is the key's all the same (review bea0966 B54a-15)
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var asked int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM open_api_requests WHERE ops_key_id = $1 AND code = 'IP_NOT_ALLOWED'`, kid).Scan(&asked); err != nil || asked != 1 {
		t.Fatalf("the call from another address in the key's log: %d %v", asked, err)
	}
	oc := &opsCall{t: t, ip: me.ip, token: token}
	h, out := oc.want(200, "", "GET", "/me", nil)
	if k := out["key"].(map[string]any); int64(k["id"].(float64)) != kid || h.Get("RateLimit") == "" || h.Get("Hippo-Api-Version") != "v1" {
		t.Fatalf("me: %v %v", out, h)
	}
	oc.want(200, "", "GET", "/plazas", nil)
	oc.want(404, "NOT_FOUND", "GET", "/nothing-here", nil)

	// writes carry an Idempotency-Key; the same key answers the same
	body := map[string]any{"accounts": []map[string]any{{"ref": uniq("r"), "name": "城市美食栏目",
		"plaza_id": plaza}}, "validate_only": true}
	oc.want(422, "VALIDATION", "POST", "/accounts/batch", body)
	idem := uniq("idem")
	_, out = oc.want(200, "", "POST", "/accounts/batch", body, "Idempotency-Key", idem)
	if out["validate_only"] != true || len(out["results"].([]any)) != 1 {
		t.Fatalf("checked: %v", out)
	}
	_, again := oc.want(200, "", "POST", "/accounts/batch", body, "Idempotency-Key", idem)
	if fmt.Sprint(again) != fmt.Sprint(out) {
		t.Fatalf("the same key, the same answer: %v / %v", out, again)
	}
	oc.want(200, "", "GET", "/accounts", nil)
	// a permission the key has not
	oc.want(403, "KEY_NOT_ALLOWED", "POST", "/posts/1/comments", map[string]any{"account_id": 1, "body": "x"}, "Idempotency-Key", uniq("i"))
	// the platform switches them all off: writes wait
	// (the rule it says alone: what another page changed since stays, review
	// bea0966 F29-3)
	limit := admin.want(200, "", "GET", "/admin/ops/rules", nil)["rules"].(map[string]any)["max"].(float64)
	admin.want(200, "", "PUT", "/admin/ops/rules", map[string]any{"max": limit + 1})
	admin.want(200, "", "PUT", "/admin/ops/rules", map[string]any{"off": true})
	if r := admin.want(200, "", "GET", "/admin/ops/rules", nil)["rules"].(map[string]any); r["off"] != true || r["max"].(float64) != limit+1 {
		t.Fatalf("the rules: %v", r)
	}
	body["validate_only"] = false
	oc.want(503, "OPS_OFF", "POST", "/accounts/batch", body, "Idempotency-Key", uniq("i"))
	admin.want(200, "", "PUT", "/admin/ops/rules", map[string]any{"off": false, "max": limit})

	// paused and revoked in the back office: refused at once
	path := fmt.Sprintf("/admin/ops/keys/%d", kid)
	admin.want(200, "", "POST", path+"/pause", map[string]any{"reason": "核对"})
	oc.want(403, "KEY_PAUSED", "GET", "/me", nil)
	admin.want(422, "VALIDATION", "POST", path+"/resume", map[string]any{})
	admin.want(200, "", "POST", path+"/resume", map[string]any{"password": "password1"})
	oc.want(200, "", "GET", "/me", nil)
	admin.want(200, "", "POST", path+"/revoke", map[string]any{"reason": "不用了", "password": "password1"})
	oc.want(401, "KEY_REVOKED", "GET", "/me", nil)

	// the rules page
	r := admin.want(200, "", "GET", "/admin/ops/rules", nil)["rules"].(map[string]any)
	r["comment_day"] = 20
	admin.want(200, "", "PUT", "/admin/ops/rules", r)
	if got, err := a.OpsRulesOf(ctx); err != nil || got.CommentDay != 20 {
		t.Fatalf("rules: %+v %v", got, err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE community_settings SET ops_rules = '{}'`); err != nil {
		t.Fatal(err)
	}
	httpSrv.ForgetOpsRules()
	admin.want(200, "", "GET", "/admin/ops/accounts", nil)
	admin.want(200, "", "GET", fmt.Sprintf("/admin/ops/actions?key_id=%d", kid), nil)

	// every call is in the request log under the key, the refused ones not counted
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var calls, refused int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status IN (401, 403))
		FROM open_api_requests WHERE ops_key_id=$1`, kid).Scan(&calls, &refused); err != nil {
		t.Fatal(err)
	}
	if calls < 10 || refused < 3 {
		t.Fatalf("request log: %d calls, %d refused", calls, refused)
	}
	if used := httpSrv.OpenStats.OpsUsed(kid); used == 0 {
		t.Fatal("today's calls of the key")
	}
	_ = app.OpsPerms
}

// The second batch's routes (docs/OPS_API_DESIGN.md §8, §13): the back
// office registers the sources; a key with "post" reads them and writes.
func TestOpsPostAPI(t *testing.T) {
	ctx := context.Background()
	var plaza int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(min(id), 0) FROM plazas`).Scan(&plaza); err != nil {
		t.Fatal(err)
	}
	admin := opsAdminClient(t)
	me := newClient(t)
	admin.want(422, "VALIDATION", "POST", "/admin/ops/sources", map[string]any{"name": "某报", "kind": "licensed", "uses": "full"})
	out := admin.want(200, "", "POST", "/admin/ops/sources", map[string]any{"name": uniq("商报"), "kind": "licensed", "uses": "summary",
		"credit": "经 商报 授权", "license_note": "授权书在私有存储"})
	sid := int64(out["source"].(map[string]any)["id"].(float64))
	path := fmt.Sprintf("/admin/ops/sources/%d", sid)
	admin.want(200, "", "PUT", path, map[string]any{"name": uniq("商报"), "kind": "licensed", "uses": "link", "license_note": "只能链接"})
	admin.want(200, "", "POST", path+"/off", nil)
	admin.want(404, "NOT_FOUND", "POST", path+"/sideways", nil)
	list := admin.want(200, "", "GET", "/admin/ops/sources", nil)
	if len(list["kinds"].([]any)) != len(app.OpsSourceKinds) || len(list["sources"].([]any)) < 2 {
		t.Fatalf("the back office's sources: %v", list)
	}
	admin.want(200, "", "POST", path+"/on", nil)
	admin.want(200, "", "GET", "/admin/ops/posts", nil)
	if plaza != 0 {
		admin.want(200, "", "GET", fmt.Sprintf("/admin/ops/plazas/%d/today", plaza), nil)
	}

	out = admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("发帖"), "perms": []string{"post"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	_, got := oc.want(200, "", "GET", "/sources", nil)
	found := false
	for _, s := range got["sources"].([]any) {
		m := s.(map[string]any)
		found = found || int64(m["id"].(float64)) == sid
		if m["license_note"] != nil {
			t.Fatalf("a key does not read the licence: %v", m)
		}
	}
	if !found {
		t.Fatalf("the key's sources: %v", got)
	}
	if plaza != 0 {
		oc.want(200, "", "GET", fmt.Sprintf("/plazas/%d/today", plaza), nil)
	}
	oc.want(422, "VALIDATION", "POST", "/posts", map[string]any{"as": 1, "body": "没有来源"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "ACCOUNT_NOT_FOUND", "POST", "/posts", map[string]any{"as": -1, "body": "x", "source": map[string]any{"id": sid}},
		"Idempotency-Key", uniq("i"))
	oc.want(404, "POST_NOT_FOUND", "PATCH", "/posts/999999999999", map[string]any{"body": "x"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "POST_NOT_FOUND", "DELETE", "/posts/999999999999", nil, "Idempotency-Key", uniq("i"))
	// reading the plaza is another permission
	oc.want(403, "KEY_NOT_ALLOWED", "GET", "/feed?plaza_id=1", nil)
}

// Batches over the wire: items as JSON or a JSONL file larger than any
// other write, the same Idempotency-Key the same batch, two at work a key,
// stopped; the back office reads every key's and sets the key's address.
// opsFastWrites lets a test's writes come one after another: more than two a second.
func opsFastWrites(t *testing.T) {
	t.Helper()
	// a new database has no row yet
	if _, err := a.DB.Exec(context.Background(), `INSERT INTO community_settings (id, ops_rules) VALUES (true, '{"write": 50}')
		ON CONFLICT (id) DO UPDATE SET ops_rules = excluded.ops_rules`); err != nil {
		t.Fatal(err)
	}
	httpSrv.ForgetOpsRules()
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE community_settings SET ops_rules = '{}'`)
		httpSrv.ForgetOpsRules()
	})
}

func TestOpsJobAPI(t *testing.T) {
	opsFastWrites(t)
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("批量"), "perms": []string{"post"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	oc.want(422, "VALIDATION", "POST", "/jobs", map[string]any{"items": []any{}}, "Idempotency-Key", uniq("i"))
	idem := uniq("i")
	item := map[string]any{"as": -1, "body": "x", "source": map[string]any{"id": 1}}
	_, got := oc.want(202, "", "POST", "/jobs", map[string]any{"items": []any{item}, "note": "试一下"}, "Idempotency-Key", idem)
	job := got["job"].(map[string]any)
	id := int64(job["id"].(float64))
	if job["status"] != "queued" || job["total"].(float64) != 1 {
		t.Fatalf("taken: %v", job)
	}
	// sent again: the same batch
	_, again := oc.want(202, "", "POST", "/jobs", map[string]any{"items": []any{item}, "note": "试一下"}, "Idempotency-Key", idem)
	if int64(again["job"].(map[string]any)["id"].(float64)) != id {
		t.Fatalf("the same key, the same batch: %v", again)
	}
	oc.want(200, "", "GET", fmt.Sprintf("/jobs/%d", id), nil)
	_, l := oc.want(200, "", "GET", fmt.Sprintf("/jobs/%d/items?status=queued", id), nil)
	if len(l["items"].([]any)) != 1 {
		t.Fatalf("the items: %v", l)
	}

	// a file past 1 MB, only checked
	var file bytes.Buffer
	body := strings.Repeat("长", 300)
	for i := range 1300 {
		fmt.Fprintf(&file, "{\"as\": -1, \"body\": \"%s %d\", \"source\": {\"id\": 1}}\n", body, i)
	}
	if file.Len() < 1<<20 {
		t.Fatalf("the file is %d bytes", file.Len())
	}
	_, got = oc.want(202, "", "POST", "/jobs?validate_only=true&note=file", file.Bytes(), "Idempotency-Key", uniq("i"),
		"Content-Type", "application/x-ndjson")
	if f := got["job"].(map[string]any); f["total"].(float64) != 1300 || f["validate_only"] != true {
		t.Fatalf("the file: %v", f)
	}
	_, got = oc.want(422, "VALIDATION", "POST", "/jobs", []byte("{\"as\": 1}\nnope\n"), "Idempotency-Key", uniq("i"),
		"Content-Type", "application/x-ndjson")
	if got["error"].(map[string]any)["details"].(map[string]any)["line"].(float64) != 2 {
		t.Fatalf("the bad line: %v", got)
	}
	oc.want(429, "JOBS_BUSY", "POST", "/jobs", map[string]any{"items": []any{item}}, "Idempotency-Key", uniq("i"))
	oc.want(200, "", "POST", fmt.Sprintf("/jobs/%d/cancel", id), nil, "Idempotency-Key", uniq("i"))
	oc.want(409, "JOB_DONE", "POST", fmt.Sprintf("/jobs/%d/cancel", id), nil, "Idempotency-Key", uniq("i"))
	_, jobs := oc.want(200, "", "GET", "/jobs", nil)
	if len(jobs["jobs"].([]any)) != 2 {
		t.Fatalf("the key's batches: %v", jobs)
	}

	all := admin.want(200, "", "GET", "/admin/ops/jobs", nil)
	if len(all["jobs"].([]any)) < 2 {
		t.Fatalf("the back office's batches: %v", all)
	}
	admin.want(200, "", "GET", fmt.Sprintf("/admin/ops/jobs/%d/items", id), nil)
	path := fmt.Sprintf("/admin/ops/keys/%d/webhook", kid)
	admin.want(422, "VALIDATION", "PUT", path, map[string]any{"url": "ftp://x"})
	admin.want(422, "VALIDATION", "PUT", path, map[string]any{"url": "https://hooks.example.com/ops"})
	set := admin.want(200, "", "PUT", path, map[string]any{"url": "https://hooks.example.com/ops", "password": "password1"})
	if s, _ := set["secret"].(string); !strings.HasPrefix(s, "whsec_") || set["key"].(map[string]any)["webhook_url"] != "https://hooks.example.com/ops" {
		t.Fatalf("the address: %v", set)
	}
	admin.want(200, "", "GET", fmt.Sprintf("/admin/ops/keys/%d/callbacks", kid), nil)
}

// Pictures come as the body, larger than a JSON write; a piece of a video
// needs no Idempotency-Key.
func TestOpsMediaAPI(t *testing.T) {
	opsFastWrites(t)
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("图片"), "perms": []string{"post", "accounts"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	big := bytes.Repeat([]byte{0xFF}, 3<<19) // 1.5 MB: past a JSON body, read whole
	oc.want(404, "ACCOUNT_NOT_FOUND", "POST", "/photos?as=999999999999", big, "Idempotency-Key", uniq("i"), "Content-Type", "image/png")
	oc.want(413, "FILE_TOO_LARGE", "POST", "/photos?as=999999999999", bytes.Repeat([]byte{0xFF}, 10<<20+1), "Idempotency-Key", uniq("i"),
		"Content-Type", "image/png")
	oc.want(404, "ACCOUNT_NOT_FOUND", "PUT", "/accounts/999999999999/avatar", []byte{0xFF, 0xD8, 0xFF}, "Idempotency-Key", uniq("i"),
		"Content-Type", "image/jpeg")
	oc.want(404, "ACCOUNT_NOT_FOUND", "POST", "/videos", map[string]any{"as": 999999999999, "route": "copy"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "VIDEO_NOT_FOUND", "PUT", "/videos/999999999999/parts/1", []byte("piece"), "Content-Type", "application/octet-stream")
	oc.want(404, "VIDEO_NOT_FOUND", "GET", "/videos/999999999999", nil)
}

// The description of /ops/v1, for a key and for the back office; the
// accounts watched; a request to take down what an account wrote, from
// anyone (docs/OPS_API_DESIGN.md §16, YY24, YY92).
func TestOpsDocAndTakedownAPI(t *testing.T) {
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("说明"), "perms": []string{"feed"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	_, doc := oc.want(200, "", "GET", "/openapi.json", nil)
	paths := doc["paths"].(map[string]any)
	job, ok := paths["/jobs/{id}/cancel"].(map[string]any)
	if !ok || doc["servers"].([]any)[0].(map[string]any)["url"] != "/ops/v1" {
		t.Fatalf("the routes: %v", doc["servers"])
	}
	post := job["post"].(map[string]any)
	if !strings.Contains(fmt.Sprint(post["parameters"]), "Idempotency-Key") {
		t.Fatalf("a write: %v", post)
	}
	// a batch's permission goes by its kind; a post's is post
	if p := paths["/posts"].(map[string]any)["post"].(map[string]any); p["x-hippo-permission"] != "post" {
		t.Fatalf("its permission: %v", p)
	}
	piece := paths["/videos/{id}/parts/{n}"].(map[string]any)["put"].(map[string]any)
	if strings.Contains(fmt.Sprint(piece["parameters"]), "Idempotency-Key") {
		t.Fatalf("a piece of a video takes no Idempotency-Key: %v", piece)
	}
	if _, ok := doc["webhooks"].(map[string]any)["ops.job.finished"]; !ok {
		t.Fatalf("the callbacks: %v", doc["webhooks"])
	}
	admin.want(200, "", "GET", "/admin/ops/openapi.json", nil)
	(&opsCall{t: t, ip: me.ip}).want(401, "UNAUTHENTICATED", "GET", "/openapi.json", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/ops/openapi.json", nil)

	admin.want(200, "", "GET", "/admin/ops/watch", nil)
	admin.want(200, "", "GET", "/admin/ops/takedowns?status=open", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/ops/takedowns?status=maybe", nil)
	// anyone, signed in or not: only what an account wrote
	anon := newClient(t)
	anon.want(422, "VALIDATION", "POST", "/ops-takedowns", map[string]any{"kind": "post", "id": 1, "reason": "mine",
		"body": "我的", "email": "nope"})
	anon.want(404, "NOT_FOUND", "POST", "/ops-takedowns", map[string]any{"kind": "account", "handle": "nobody-" + uniq("h"),
		"reason": "mine", "body": "用了我的名字", "email": "me@example.com"})
	anon.want(200, "", "POST", "/ops-takedowns", map[string]any{"kind": "account", "handle": "nobody", "reason": "mine",
		"body": "用了我的名字", "email": "me@example.com", "website": "http://spam.example"})
}

// The third batch's private chats over the wire (docs/OPS_API_DESIGN.md
// YY57): a key with "chat" lists and writes, the person's routes and the
// back office's are there; the rules are in internal/app/ops_chat_test.go.
func TestOpsChatAPI(t *testing.T) {
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("私聊"), "perms": []string{"chat"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	_, got := oc.want(200, "", "GET", "/chats?unread=1", nil)
	if _, ok := got["chats"].([]any); !ok {
		t.Fatalf("the key's chats: %v", got)
	}
	oc.want(422, "VALIDATION", "POST", "/chats", map[string]any{"as": 1, "body": "你好"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "ACCOUNT_NOT_FOUND", "POST", "/chats", map[string]any{"as": -1, "handle": "someone", "body": "你好"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "CHAT_NOT_FOUND", "GET", "/chats/999999999999/messages", nil)
	oc.want(404, "CHAT_NOT_FOUND", "POST", "/chats/999999999999/messages", map[string]any{"body": "你好"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "CHAT_NOT_FOUND", "POST", "/chats/999999999999/handoff", nil, "Idempotency-Key", uniq("i"))
	oc.want(403, "KEY_NOT_ALLOWED", "GET", "/feed?plaza_id=1", nil)

	admin.want(200, "", "GET", "/admin/ops/chats?human=yes", nil)
	admin.want(404, "CHAT_NOT_FOUND", "GET", "/admin/ops/chats/999999999999", nil)
	if r := admin.want(200, "", "GET", "/admin/ops/rules", nil)["rules"].(map[string]any); r["chat_first"] != float64(2) || r["chat_day"] != float64(50) {
		t.Fatalf("the chat's numbers: %v", r)
	}

	cu := verifiedCustomer(t)
	cu.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	cu.want(404, "PERSON_NOT_FOUND", "POST", "/customer/ops-chats", map[string]any{"handle": "nobody-here"})
	cu.want(404, "DEAL_NOT_FOUND", "GET", "/customer/ops-chats/999999999999", nil)
	cu.want(404, "DEAL_NOT_FOUND", "POST", "/customer/ops-chats/999999999999/messages", map[string]any{"body": "你好"})
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/ops-chats/1", nil)
}

// Chats with stores over the wire (YY51): the routes are there and the key
// with "chat" reaches them; the rules are in internal/app/ops_store_chat_test.go.
func TestOpsStoreChatAPI(t *testing.T) {
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("找店"), "perms": []string{"chat"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	_, got := oc.want(200, "", "GET", "/store-chats", nil)
	if _, ok := got["chats"].([]any); !ok {
		t.Fatalf("the key's chats with stores: %v", got)
	}
	oc.want(422, "VALIDATION", "POST", "/store-chats", map[string]any{"as": 1, "body": "你好"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "ACCOUNT_NOT_FOUND", "POST", "/store-chats", map[string]any{"as": -1, "store": "x", "body": "你好"}, "Idempotency-Key", uniq("i"))
	oc.want(404, "CHAT_NOT_FOUND", "GET", "/store-chats/999999999999/messages", nil)
	oc.want(404, "CHAT_NOT_FOUND", "POST", "/store-chats/999999999999/messages", map[string]any{"body": "你好"}, "Idempotency-Key", uniq("i"))
}

// 平台客服由程序接着回 (YY49, YY50): a key with "support" reads and answers
// as the platform; the customer's page shows the answer as the platform's,
// the AI one marked; an administrator answering takes the conversation.
func TestOpsSupportAPI(t *testing.T) {
	opsFastWrites(t)
	admin := opsAdminClient(t)
	me := newClient(t)
	out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("客服"), "perms": []string{"support"},
		"allowed_ips": []string{me.ip}, "password": "password1"})
	kid := int64(out["key"].(map[string]any)["id"].(float64))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
	})
	oc := &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	cust := verifiedCustomer(t)
	cid := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM := fmt.Sprintf("c_%d", cid)
	if why := say(t, cIM, "p_1", uniq("退款"), 0); why != "" {
		t.Fatalf("the customer writes: %q", why)
	}
	var tid int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM support_threads WHERE party=$1`, cIM).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/support/threads/%d", tid)
	_, got := oc.want(200, "", "GET", "/support/threads?unread=1", nil)
	found := false
	for _, x := range got["threads"].([]any) {
		found = found || int64(x.(map[string]any)["id"].(float64)) == tid
	}
	if !found {
		t.Fatalf("the key's list: %v", got)
	}
	oc.want(422, "VALIDATION", "GET", "/support/threads?status=x", nil)
	if _, v := oc.want(200, "", "GET", path+"/messages", nil); v["can_write"] != true || len(v["messages"].([]any)) != 1 {
		t.Fatalf("the key reads it: %v", v)
	}
	oc.want(201, "", "POST", path+"/messages", map[string]any{"body": uniq("三个工作日到账"), "ai": true}, "Idempotency-Key", uniq("i"))
	s := cust.want(200, "", "GET", "/customer/support", nil)
	if s["unread"].(float64) != 1 {
		t.Fatalf("the customer has the answer: %v", s)
	}
	oc.want(404, "THREAD_NOT_FOUND", "POST", "/support/threads/999999999999/messages", map[string]any{"body": "你好"}, "Idempotency-Key", uniq("i"))

	// an administrator answers: the key only reads it; handed back, it writes
	adminID := int64(admin.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	if why := say(t, "p_1", cIM, uniq("我是客服"), adminID); why != "" {
		t.Fatalf("the administrator answers: %q", why)
	}
	if _, v := oc.want(200, "", "GET", path+"/messages", nil); v["can_write"] != false {
		t.Fatalf("the people's now: %v", v)
	}
	oc.want(409, "SUPPORT_HUMAN", "POST", path+"/messages", map[string]any{"body": uniq("你好")}, "Idempotency-Key", uniq("i"))
	admin.want(200, "", "POST", fmt.Sprintf("/admin/ops/support/%d/handback", tid), nil)
	oc.want(201, "", "POST", path+"/messages", map[string]any{"body": uniq("你好")}, "Idempotency-Key", uniq("i"))
	oc.want(200, "", "POST", path+"/handoff", nil, "Idempotency-Key", uniq("i"))
	oc.want(409, "SUPPORT_HUMAN", "POST", path+"/messages", map[string]any{"body": uniq("你好")}, "Idempotency-Key", uniq("i"))
}
