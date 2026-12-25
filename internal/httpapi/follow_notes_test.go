package httpapi_test

import "testing"

// 关注 第三批下 over HTTP (docs/FOLLOW_DESIGN.md §23.8): the page of 关注
// carries the lines of what the followed put up (none here), with or
// without notes=0; "把我发布的职位、房源、黄页告诉粉丝" is in the privacy
// settings, off until its owner turns it on.
func TestFollowNotesOverHTTP(t *testing.T) {
	newFixture(t)
	join := func() (*client, string) {
		t.Helper()
		c := verifiedCustomer(t)
		me := c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		return c, me["handle"].(string)
	}
	ann, _ := join()
	bob, bobH := join()
	ann.want(200, "", "PUT", "/customer/follows/people/"+bobH+"?source=page", map[string]any{})

	for _, q := range []string{"", "?notes=0", "?filter=people&notes=1"} {
		page := ann.want(200, "", "GET", "/plaza/following"+q, nil)
		if notes, ok := page["notes"].([]any); !ok || len(notes) != 0 {
			t.Fatalf("GET /plaza/following%s: notes %v", q, page["notes"])
		}
	}

	// off to begin with; turned on, it stays on when another switch is saved
	p := bob.want(200, "", "GET", "/customer/community/privacy", nil)
	if p["tell_posted"] != false {
		t.Fatalf("to begin with: %v", p["tell_posted"])
	}
	p["tell_posted"] = true
	if out := bob.want(200, "", "PUT", "/customer/community/privacy", p); out["tell_posted"] != true {
		t.Fatalf("turned on: %v", out["tell_posted"])
	}
	delete(p, "tell_posted")
	p["fans_notify"] = false
	if out := bob.want(200, "", "PUT", "/customer/community/privacy", p); out["tell_posted"] != true || out["fans_notify"] != false {
		t.Fatalf("another switch saved: %v %v", out["tell_posted"], out["fans_notify"])
	}
	if p := bob.want(200, "", "GET", "/customer/community/privacy", nil); p["tell_posted"] != true {
		t.Fatalf("read again: %v", p["tell_posted"])
	}
}
