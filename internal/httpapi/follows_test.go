package httpapi_test

import (
	"testing"
)

// 关注 over HTTP (docs/FOLLOW_DESIGN.md §17.4): the routes of following a
// person and a store, the lists, a follower taken off, the page "关注" and
// its row of faces; who is not signed in is told so.
func TestFollowsOverHTTP(t *testing.T) {
	f := newFixture(t)
	join := func() (*client, string) {
		t.Helper()
		c := verifiedCustomer(t)
		me := c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		return c, me["handle"].(string)
	}
	ann, annH := join()
	bob, bobH := join()
	anon := newClient(t)

	// signed in only (a visitor is told to verify their number)
	anon.want(403, "PHONE_NOT_VERIFIED", "PUT", "/customer/follows/people/"+bobH, map[string]any{})
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/follows", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/plaza/following/seen", map[string]any{})
	if out := anon.want(200, "", "GET", "/plaza/following", nil); out["need_login"] != true {
		t.Fatalf("the page asks to sign in: %v", out)
	}
	if out := anon.want(200, "", "GET", "/plaza/following/strip", nil); out["dot"] != false {
		t.Fatalf("no dot for anyone: %v", out)
	}

	// a person: follow, twice the same, star, the page and the card say so
	ann.want(404, "PERSON_NOT_FOUND", "PUT", "/customer/follows/people/nobody", map[string]any{})
	ann.want(422, "VALIDATION", "PUT", "/customer/follows/people/"+annH, map[string]any{})
	for range 2 {
		if out := ann.want(200, "", "PUT", "/customer/follows/people/"+bobH+"?source=page", map[string]any{}); out["followed"] != true || out["followers"].(float64) != 1 {
			t.Fatalf("followed: %v", out)
		}
	}
	ann.want(200, "", "PUT", "/customer/follows/people/"+bobH+"/star", map[string]any{"on": true})
	bob.want(409, "NOT_FOLLOWING", "PUT", "/customer/follows/people/"+annH+"/star", map[string]any{"on": true})
	page := ann.want(200, "", "GET", "/people/"+bobH, nil)
	if fo, _ := page["follow"].(map[string]any); fo == nil || fo["followers"].(float64) != 1 || fo["followed"] != true || fo["starred"] != true || fo["can"] != "yes" {
		t.Fatalf("bob's page to ann: %v", page["follow"])
	}
	card := bob.want(200, "", "GET", "/people/"+annH+"/card", nil)
	if fo, _ := card["follow"].(map[string]any); fo == nil || fo["following"].(float64) != 1 || fo["follows_me"] != true {
		t.Fatalf("ann's card to bob: %v", card["follow"])
	}

	// a store: kept is followed, with its followers; its card says so
	if out := ann.want(200, "", "PUT", "/customer/favorites/"+f.slug+"?source=store", map[string]any{}); out["favorite"] != true || out["followed"] != true ||
		out["followers"].(float64) != 1 {
		t.Fatalf("the store followed: %v", out)
	}
	ann.want(200, "", "PUT", "/customer/favorites/"+f.slug+"/star", map[string]any{"on": true})
	bob.want(409, "NOT_FOLLOWING", "PUT", "/customer/favorites/"+f.slug+"/star", map[string]any{"on": true})
	// the store page's button: the followers to anyone, whether one follows
	// it to those signed in; the posts' first page carries the three numbers
	if out := anon.want(200, "", "GET", "/customer/favorites/"+f.slug, nil); out["favorite"] != false || out["followed"] != false || out["followers"].(float64) != 1 {
		t.Fatalf("the store's followers to a visitor: %v", out)
	}
	if out := ann.want(200, "", "GET", "/customer/favorites/"+f.slug, nil); out["favorite"] != true || out["starred"] != true || out["followers"].(float64) != 1 {
		t.Fatalf("the store's button to ann: %v", out)
	}
	anon.want(404, "NOT_FOUND", "GET", "/customer/favorites/no-such-store", nil)
	if n, _ := anon.want(200, "", "GET", "/stores/"+f.slug+"/posts", nil)["numbers"].(map[string]any); n == nil || n["followers"].(float64) != 1 {
		t.Fatalf("the numbers over the store's posts: %v", n)
	}
	sc := ann.want(200, "", "GET", "/stores/"+f.slug+"/card", nil)
	if fo, _ := sc["follow"].(map[string]any); fo == nil || fo["followers"].(float64) != 1 || fo["followed"] != true || fo["starred"] != true {
		t.Fatalf("the store's card: %v", sc["follow"])
	}

	// the lists: her own; hers to bob only once she opens them
	mine := ann.want(200, "", "GET", "/customer/follows", nil)
	if rows := list(mine, "rows"); len(rows) != 1 || mine["people"].(float64) != 1 || mine["stores"].(float64) != 1 || mine["mine"] != true {
		t.Fatalf("whom ann follows: %v", mine)
	}
	if rows := list(ann.want(200, "", "GET", "/customer/follows?tab=stores", nil), "rows"); len(rows) != 1 {
		t.Fatalf("her stores: %v", rows)
	}
	fans := bob.want(200, "", "GET", "/customer/follows?tab=fans", nil)
	if rows := list(fans, "rows"); len(rows) != 1 || rows[0].(map[string]any)["new"] != true || fans["new_fans"].(float64) != 1 {
		t.Fatalf("bob's followers: %v", fans)
	}
	ann.want(422, "VALIDATION", "GET", "/customer/follows?tab=x", nil)
	bob.want(403, "FOLLOW_LISTS_PRIVATE", "GET", "/people/"+annH+"/follows", nil)
	pv := ann.want(200, "", "GET", "/customer/community/privacy", nil)
	if pv["follow_ok"] != true || pv["lists_public"] != false || pv["suggest_ok"] != true || pv["fans_notify"] != true {
		t.Fatalf("the four switches: %v", pv)
	}
	pv = ann.want(200, "", "PUT", "/customer/community/privacy", map[string]any{"visibility": "all", "show_city": true, "show_stores": true,
		"lists_public": true})
	if pv["lists_public"] != true || pv["follow_ok"] != true {
		t.Fatalf("the lists are open, the rest stays: %v", pv)
	}
	if rows := list(bob.want(200, "", "GET", "/people/"+annH+"/follows?tab=people", nil), "rows"); len(rows) != 1 {
		t.Fatalf("ann's list to bob: %v", rows)
	}
	if rows := list(anon.want(200, "", "GET", "/people/"+annH+"/follows?tab=stores", nil), "rows"); len(rows) != 1 {
		t.Fatalf("ann's stores to anyone: %v", rows)
	}

	// the page "关注" and the row of faces
	feed := ann.want(200, "", "GET", "/plaza/following", nil)
	if feed["following"].(float64) != 2 || feed["days"].(float64) != 30 || feed["need_login"] == true {
		t.Fatalf("the page: %v", feed)
	}
	ann.want(422, "VALIDATION", "GET", "/plaza/following?filter=x", nil)
	strip := ann.want(200, "", "GET", "/plaza/following/strip", nil)
	if faces := list(strip, "accounts"); len(faces) != 2 || strip["following"].(float64) != 2 {
		t.Fatalf("two faces: %v", strip)
	}
	ann.want(200, "", "POST", "/plaza/following/seen", map[string]any{})
	if feed = ann.want(200, "", "GET", "/plaza/following?filter=people", nil); feed["seen_at"] == nil {
		t.Fatalf("when it was opened: %v", feed)
	}

	// whom to follow, the accounts a search finds, and a post's others
	// (the second batch): anyone may read them, "不感兴趣" is for one signed in
	for _, c := range []*client{anon, ann} {
		if out := c.want(200, "", "GET", "/plaza/following/suggest?round=0", nil); out["rows"] == nil {
			t.Fatalf("suggestions: %v", out)
		}
		if out := c.want(200, "", "GET", "/plaza/accounts?q="+f.slug, nil); out["people"] == nil || out["stores"] == nil {
			t.Fatalf("the accounts found: %v", out)
		}
	}
	ann.want(422, "VALIDATION", "GET", "/plaza/following/suggest?round=5000", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/follows/suggest/skip", map[string]any{"kind": "store", "id": f.slug})
	ann.want(200, "", "POST", "/customer/follows/suggest/skip", map[string]any{"kind": "store", "id": f.slug})
	ann.want(200, "", "POST", "/customer/follows/suggest/skip", map[string]any{"kind": "person", "id": bobH})
	ann.want(404, "PERSON_NOT_FOUND", "POST", "/customer/follows/suggest/skip", map[string]any{"kind": "person", "id": "nobody"})
	ann.want(422, "VALIDATION", "POST", "/customer/follows/suggest/skip", map[string]any{"kind": "x", "id": bobH})
	anon.want(404, "POST_NOT_FOUND", "GET", "/posts/999999999/others", nil)

	// bob takes ann off; she lets the store go
	bob.want(200, "", "DELETE", "/customer/fans/"+annH, nil)
	if out := ann.want(200, "", "DELETE", "/customer/follows/people/"+bobH, nil); out["followed"] != false || out["followers"].(float64) != 0 {
		t.Fatalf("nothing left to let go: %v", out)
	}
	if out := ann.want(200, "", "DELETE", "/customer/favorites/"+f.slug, nil); out["favorite"] != false || out["followers"].(float64) != 0 {
		t.Fatalf("the store let go: %v", out)
	}
	if fav := ann.want(200, "", "GET", "/customer/favorites/"+f.slug, nil); fav["favorite"] != false {
		t.Fatalf("not kept: %v", fav)
	}
}
