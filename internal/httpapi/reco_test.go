package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The first part of the plaza's recommendations over HTTP
// (docs/PLAZA_RECO_DESIGN.md §12.6, §16.4): a reader keeps a post and finds
// it again in a list only they read; the interest tags and the keywords
// need the platform's sign-in.
func TestRecoOverHTTP(t *testing.T) {
	f := newFixture(t)
	anon, ann, bob, owner, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), login(t, f.owner), adminClient(t)

	// ---- 收藏 ----
	ids := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/posts", f.branchID), map[string]any{"body": "今天的新品 " + uniq("x")})["ids"].([]any)
	pid := int64(ids[0].(float64))
	save := fmt.Sprintf("/customer/posts/%d/save", pid)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", save, map[string]any{})
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/saves", nil)
	if out := ann.want(200, "", "POST", save, map[string]any{}); out["saves"].(float64) != 1 || out["saved"] != true {
		t.Fatalf("kept: %v", out)
	}
	if out := ann.want(200, "", "POST", save, map[string]any{}); out["saves"].(float64) != 1 {
		t.Fatalf("kept twice is kept once: %v", out)
	}
	if out := bob.want(200, "", "POST", save, map[string]any{}); out["saves"].(float64) != 2 {
		t.Fatalf("kept by two: %v", out)
	}
	ann.want(404, "POST_NOT_FOUND", "POST", "/customer/posts/999999999/save", map[string]any{})
	// the number for anyone, the mark for the one who kept it
	if d := anon.want(200, "", "GET", fmt.Sprintf("/posts/%d", pid), nil); d["saves"].(float64) != 2 || d["saved"] != nil {
		t.Fatalf("read by anyone: saves %v, saved %v", d["saves"], d["saved"])
	}
	if d := ann.want(200, "", "GET", fmt.Sprintf("/posts/%d", pid), nil); d["saved"] != true {
		t.Fatalf("read by the one who kept it: %v", d["saved"])
	}
	mine := ann.want(200, "", "GET", "/customer/saves", nil)
	items := mine["items"].([]any)
	if mine["total"].(float64) != 1 || len(items) != 1 || items[0].(map[string]any)["post"].(map[string]any)["saved"] != true {
		t.Fatalf("what I kept: %v", mine)
	}
	if out := ann.want(200, "", "DELETE", save, nil); out["saves"].(float64) != 1 || out["saved"] != false {
		t.Fatalf("no longer kept: %v", out)
	}
	if mine := ann.want(200, "", "GET", "/customer/saves", nil); mine["total"].(float64) != 0 || len(mine["items"].([]any)) != 0 {
		t.Fatalf("after taking it off: %v", mine)
	}
	// read with care: a mark like the others
	ann.want(200, "", "POST", "/posts/events", map[string]any{"events": []map[string]any{{"id": pid, "k": "read", "src": "plaza"}}})

	// ---- 兴趣标签 ----
	for _, path := range []string{"/admin/community/reco/tags", "/admin/community/reco/keywords"} {
		anon.want(401, "UNAUTHENTICATED", "GET", path, nil)
		ann.want(401, "UNAUTHENTICATED", "GET", path, nil)
	}
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/tags", map[string]any{})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/tags/run", map[string]any{})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/similar/run", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/grow", map[string]any{})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/grow", map[string]any{})
	ann.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/reco/tags/1", map[string]any{})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/tags/1/merge", map[string]any{"into": 2})
	ann.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/reco/keywords/1", map[string]any{"off": true})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/reco/keywords/1/merge", map[string]any{"into": 2})

	page := admin.want(200, "", "GET", "/admin/community/reco/tags", nil)
	if len(page["groups"].([]any)) != 9 || page["posts"] == nil || page["waiting"] == nil {
		t.Fatalf("the page: %v", page)
	}
	// what the sweep does within the minute, now (200 posts at a time, so
	// other tests' posts may still wait after it)
	if out := admin.want(200, "", "POST", "/admin/community/reco/tags/run", map[string]any{}); out["tagged"] == nil {
		t.Fatalf("worked out now: %v", out)
	}
	// which posts are alike, counted now rather than within the hour (RC81)
	if out := admin.want(200, "", "POST", "/admin/community/reco/similar/run", map[string]any{}); out["counted"] == nil {
		t.Fatalf("counted now: %v", out)
	}
	// the tags growing by themselves (§25.11): the page says what the daily
	// look goes by, and the look can be had now; no model reads posts here,
	// so nothing is made
	grow := page["grow"].(map[string]any)
	if grow["model_on"] != false || grow["min_posts"] != 6.0 || grow["min_writers"] != 4.0 || grow["night_max"] != 2.0 || grow["keep_days"] != 30.0 {
		t.Fatalf("how the tags grow: %v", grow)
	}
	if byCode := page["tags"].([]any)[0].(map[string]any); byCode["made_by"] != "seed" {
		t.Fatalf("who made the first tag: %v", byCode["made_by"])
	}
	looked := admin.want(200, "", "POST", "/admin/community/reco/grow", map[string]any{})
	if looked["asked"] != false || looked["note"] != "no_model" || len(looked["made"].([]any)) != 0 || looked["hot"] == nil || looked["day"] == "" {
		t.Fatalf("the look had now: %v", looked)
	}
	if last := admin.want(200, "", "GET", "/admin/community/reco/tags", nil)["grow"].(map[string]any)["last"].(map[string]any); last["day"] != looked["day"] {
		t.Fatalf("the last look on the page: %v", last)
	}
	if after := admin.want(200, "", "GET", "/admin/community/reco/tags", nil); after["tagged"].(float64) < 1 {
		t.Fatalf("after working them out: tagged %v of %v", after["tagged"], after["posts"])
	}
	byCode := map[string]map[string]any{}
	for _, x := range page["tags"].([]any) {
		tag := x.(map[string]any)
		byCode[tag["code"].(string)] = tag
	}
	eat := byCode["eatout"]
	if eat == nil || eat["group"] != "food" || len(eat["names"].(map[string]any)) != 12 || len(eat["words"].([]any)) == 0 {
		t.Fatalf("a tag the platform starts with: %v", eat)
	}
	code := "h" + strings.ToLower(strings.NewReplacer("-", "_").Replace(uniq("")))
	in := map[string]any{"code": code, "group": "fun", "life": "normal", "sort": 990, "names": map[string]any{"zh": "测试标签", "en": "A test tag"}, "words": []string{"测试词甲", "测试词乙"}}
	admin.want(422, "VALIDATION", "POST", "/admin/community/reco/tags", map[string]any{"code": "Bad Code", "group": "fun", "life": "normal", "names": map[string]any{"zh": "x"}})
	admin.want(422, "VALIDATION", "POST", "/admin/community/reco/tags", map[string]any{"code": code, "group": "nowhere", "life": "normal", "names": map[string]any{"zh": "x"}})
	admin.want(422, "VALIDATION", "POST", "/admin/community/reco/tags", map[string]any{"code": code, "group": "fun", "life": "normal", "names": map[string]any{"en": "no Chinese name"}})
	made := admin.want(200, "", "POST", "/admin/community/reco/tags", in)
	id := int64(made["id"].(float64))
	if made["code"] != code || made["off"] != false || len(made["words"].([]any)) != 2 {
		t.Fatalf("a tag added: %v", made)
	}
	admin.want(409, "RECO_TAG_TAKEN", "POST", "/admin/community/reco/tags", in)
	in["life"], in["words"] = "ever", []string{"测试词甲"}
	in["code"] = "another" // its code stays whatever is sent
	if saved := admin.want(200, "", "PUT", fmt.Sprintf("/admin/community/reco/tags/%d", id), in); saved["life"] != "ever" || saved["code"] != code || len(saved["words"].([]any)) != 1 {
		t.Fatalf("a tag changed: %v", saved)
	}
	admin.want(404, "RECO_TAG_NOT_FOUND", "PUT", "/admin/community/reco/tags/999999999", in)
	admin.want(422, "RECO_MERGE_SELF", "POST", fmt.Sprintf("/admin/community/reco/tags/%d/merge", id), map[string]any{"into": id})
	admin.want(404, "RECO_TAG_NOT_FOUND", "POST", fmt.Sprintf("/admin/community/reco/tags/%d/merge", id), map[string]any{"into": 999999999})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/reco/tags/%d/merge", id), map[string]any{"into": int64(byCode["fun"]["id"].(float64))})
	for _, x := range admin.want(200, "", "GET", "/admin/community/reco/tags", nil)["tags"].([]any) {
		if tag := x.(map[string]any); tag["code"] == code && (tag["off"] != true || tag["merged_into"] != byCode["fun"]["id"]) {
			t.Fatalf("merged: %v", tag)
		}
	}

	// ---- 关键词 ----
	list := admin.want(200, "", "GET", "/admin/community/reco/keywords?state=all&q="+uniq("nothing"), nil)
	if list["total"].(float64) != 0 || len(list["items"].([]any)) != 0 || list["size"].(float64) != 50 {
		t.Fatalf("no such keyword: %v", list)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/community/reco/keywords?state=nowhere", nil)
	admin.want(404, "RECO_KEYWORD_NOT_FOUND", "PUT", "/admin/community/reco/keywords/999999999", map[string]any{"off": true})
	admin.want(404, "RECO_KEYWORD_NOT_FOUND", "POST", "/admin/community/reco/keywords/999999999/merge", map[string]any{"into": 999999998})
}

// "推荐 · 附近 · 热门" over HTTP (docs/PLAZA_RECO_DESIGN.md §10): 推荐 comes ten
// at a time and gives what to ask the next ten with; 附近 may be sorted by
// distance; 热门 has its lists. What a tab does not have is refused.
func TestRecoFeedOverHTTP(t *testing.T) {
	newFixture(t)
	anon, admin := newClient(t), adminClient(t)
	// a city anyone may read
	feed := ""
	for _, x := range admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any) {
		path := fmt.Sprintf("/plaza/%d/feed", int64(x.(map[string]any)["id"].(float64)))
		if status, _ := anon.do("GET", path, nil); status == 200 {
			feed = path
			break
		}
	}
	if feed == "" {
		t.Skip("no city of the plaza is open")
	}
	page := anon.want(200, "", "GET", feed, nil)
	cursor, _ := page["cursor"].(string)
	if len(page["posts"].([]any)) > 10 || len(cursor) != 32 {
		t.Fatalf("推荐: %d posts, cursor %q", len(page["posts"].([]any)), cursor)
	}
	next := anon.want(200, "", "GET", feed+"?cursor="+cursor, nil)
	if next["cursor"] != cursor && page["more"] == true {
		t.Fatalf("the next ten of the same reading: cursor %v, was %q", next["cursor"], cursor)
	}
	// one that is nobody's starts a reading
	if again := anon.want(200, "", "GET", feed+"?cursor="+strings.Repeat("0", 32), nil); again["cursor"] == nil {
		t.Fatalf("an unknown cursor: %v", again)
	}
	anon.want(422, "VALIDATION", "GET", feed+"?cursor="+strings.Repeat("x", 65), nil)
	// 附近
	anon.want(200, "", "GET", feed+"?tab=new", nil)
	anon.want(200, "", "GET", feed+"?tab=new&sort=near&lat=14.55&lng=121.02", nil)
	anon.want(422, "VALIDATION", "GET", feed+"?tab=new&sort=far", nil)
	anon.want(422, "VALIDATION", "GET", feed+"?sort=near", nil)
	// 热门
	hot := anon.want(200, "", "GET", feed+"?tab=hot", nil)
	if hot["hot_tab"] == true {
		scopes, _ := hot["hot_scopes"].([]any)
		if len(scopes) == 0 || scopes[0] != "city" {
			t.Fatalf("热门 has its lists, the city's first: %v", hot["hot_scopes"])
		}
	}
	anon.want(200, "", "GET", feed+"?tab=hot&scope=country", nil)
	anon.want(200, "", "GET", feed+"?tab=hot&scope=world", nil)
	anon.want(422, "VALIDATION", "GET", feed+"?tab=hot&scope=town", nil)
	anon.want(422, "VALIDATION", "GET", feed+"?scope=country", nil)
}

// "更多推荐" under a post is read without signing in, ten at a time, by its
// own address; what its offset may be is checked.
func TestPostMoreOverHTTP(t *testing.T) {
	newFixture(t)
	anon, admin := newClient(t), adminClient(t)
	// a post of a city anyone may read
	var id int64
	for _, x := range admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any) {
		path := fmt.Sprintf("/plaza/%d/feed?tab=new", int64(x.(map[string]any)["id"].(float64)))
		status, page := anon.do("GET", path, nil)
		if status != 200 {
			continue
		}
		if posts, _ := page["posts"].([]any); len(posts) > 0 {
			id = int64(posts[0].(map[string]any)["id"].(float64))
			break
		}
	}
	if id == 0 {
		t.Skip("no city of the plaza has a post")
	}
	more := fmt.Sprintf("/posts/%d/more", id)
	page := anon.want(200, "", "GET", more, nil)
	posts, ok := page["posts"].([]any)
	if !ok || len(posts) > 10 {
		t.Fatalf("更多推荐: %v", page)
	}
	for _, x := range posts {
		if int64(x.(map[string]any)["id"].(float64)) == id {
			t.Fatalf("更多推荐 has the post itself: %v", posts)
		}
	}
	// further down is for those who sign in
	if next := anon.want(200, "", "GET", more+"?offset=10", nil); len(next["posts"].([]any)) != 0 || next["sign_in"] != true {
		t.Fatalf("further down, not signed in: %v", next)
	}
	anon.want(422, "VALIDATION", "GET", more+"?offset=201", nil)
	anon.want(404, "POST_NOT_FOUND", "GET", "/posts/999999999/more", nil)
}

// The platform's "推荐规则", "推荐试算" and "查一查" over HTTP
// (docs/PLAZA_RECO_DESIGN.md §12.2, §12.3, §12.5): all of it needs the
// platform's sign-in; the rules are saved whole or not at all, and a look at
// a reader or a post that is not there says so.
func TestRecoLookOverHTTP(t *testing.T) {
	newFixture(t)
	anon, ann, admin := newClient(t), verifiedCustomer(t), adminClient(t)
	const base = "/admin/community/reco"
	for _, r := range [][2]string{{"GET", "/rules"}, {"PUT", "/rules"}, {"POST", "/try"}, {"GET", "/readers?q=1"}, {"GET", "/readers/1"},
		{"GET", "/posts/1"}, {"PUT", "/posts/1"}} {
		var body any
		if r[0] != "GET" {
			body = map[string]any{}
		}
		anon.want(401, "UNAUTHENTICATED", r[0], base+r[1], body)
		ann.want(401, "UNAUTHENTICATED", r[0], base+r[1], body)
	}

	// ---- 推荐规则 ----
	// what is saved here is put back: saved rules stand over the code's own,
	// which later tests of "推荐" change for themselves
	var was []byte
	if err := a.DB.QueryRow(context.Background(), `SELECT reco_rules FROM community_settings`).Scan(&was); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := a.DB.Exec(context.Background(), `UPDATE community_settings SET reco_rules = $1`, was); err != nil {
			t.Error(err)
		}
	})
	page := admin.want(200, "", "GET", base+"/rules", nil)
	rules := page["rules"].(map[string]any)
	defaults := page["defaults"].(map[string]any)
	ranges := page["ranges"].(map[string]any)
	if defaults["batch"].(float64) != 10 || len(ranges["batch"].([]any)) != 2 || ranges["batch"].([]any)[1].(float64) != 50 || page["log"] == nil ||
		page["follow_max"] == nil || rules["take"].(map[string]any)["city"] == nil {
		t.Fatalf("the page of the rules: %v", page)
	}
	with := func(k string, v any) map[string]any {
		out := map[string]any{}
		for kk, vv := range rules {
			out[kk] = vv
		}
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
		return out
	}
	// a number left out, one out of its range, one the rules do not have
	admin.want(422, "VALIDATION", "PUT", base+"/rules", with("like_by", nil))
	admin.want(422, "VALIDATION", "PUT", base+"/rules", with("batch", 0))
	admin.want(422, "VALIDATION", "PUT", base+"/rules", with("master_switch", 1))
	admin.want(422, "VALIDATION", "PUT", base+"/rules", map[string]any{})
	if again := admin.want(200, "", "GET", base+"/rules", nil)["rules"].(map[string]any); again["batch"] != rules["batch"] {
		t.Fatalf("after savings refused: a batch of %v, was %v", again["batch"], rules["batch"])
	}
	t.Cleanup(func() { admin.want(200, "", "PUT", base+"/rules", rules) })
	next := with("batch", rules["batch"].(float64)-1)
	if saved := admin.want(200, "", "PUT", base+"/rules", next); saved["batch"] != next["batch"] {
		t.Fatalf("saved: %v", saved["batch"])
	}
	log := admin.want(200, "", "GET", base+"/rules", nil)["log"].([]any)
	if len(log) == 0 {
		t.Fatal("the saving is not in the log")
	}
	last := log[0].(map[string]any)["changes"].([]any)
	if c := last[0].(map[string]any); len(last) != 1 || c["k"] != "batch" || c["from"] != rules["batch"] || c["to"] != next["batch"] {
		t.Fatalf("the log: %v", last)
	}

	// ---- 推荐试算 ----
	var plaza int64
	for _, x := range admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any) {
		id := int64(x.(map[string]any)["id"].(float64))
		if status, _ := anon.do("GET", fmt.Sprintf("/plaza/%d/feed", id), nil); status == 200 {
			plaza = id
			break
		}
	}
	admin.want(404, "PLAZA_NOT_FOUND", "POST", base+"/try", map[string]any{"rules": next, "plaza_id": 999999999, "reader": "new"})
	admin.want(422, "VALIDATION", "POST", base+"/try", map[string]any{"rules": with("like_by", nil), "plaza_id": plaza, "reader": "new"})
	if plaza != 0 {
		out := admin.want(200, "", "POST", base+"/try", map[string]any{"rules": next, "plaza_id": plaza, "reader": "new"})
		if out["same"] != true || out["city"] == "" || out["now"].(map[string]any)["rows"] == nil || out["then"].(map[string]any)["sources"] == nil {
			t.Fatalf("tried with the rules as saved: %v", out)
		}
		// a larger batch on the page, not saved
		out = admin.want(200, "", "POST", base+"/try", map[string]any{"rules": with("batch", 20), "plaza_id": plaza, "reader": "new"})
		if out["same"] != false {
			t.Fatalf("tried with another batch: same %v", out["same"])
		}
		admin.want(422, "VALIDATION", "POST", base+"/try", map[string]any{"rules": next, "plaza_id": plaza, "reader": "tags"})
		admin.want(404, "NOT_FOUND", "POST", base+"/try", map[string]any{"rules": next, "plaza_id": plaza, "reader": "customer", "customer_id": 999999999})
	}

	// ---- 查一查 ----
	if out := admin.want(200, "", "GET", base+"/readers?q=", nil); len(out["items"].([]any)) != 0 {
		t.Fatalf("looked for nobody: %v", out)
	}
	if out := admin.want(200, "", "GET", base+"/readers?q="+uniq("nobody"), nil); len(out["items"].([]any)) != 0 {
		t.Fatalf("a name nobody has: %v", out)
	}
	admin.want(404, "NOT_FOUND", "GET", base+"/readers/999999999", nil)
	admin.want(404, "NOT_FOUND", "GET", base+"/posts/999999999", nil)
	admin.want(404, "NOT_FOUND", "PUT", base+"/posts/999999999", map[string]any{"off": true})
	admin.want(422, "VALIDATION", "PUT", base+"/posts/1", map[string]any{"travel": "moon"})
	admin.want(422, "VALIDATION", "PUT", base+"/posts/1", map[string]any{"tags": []int64{}})
}
