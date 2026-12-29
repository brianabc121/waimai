package httpapi_test

import (
	"context"
	"testing"
)

// Review bea0966, batch 8 (the plaza, "推荐", following), over HTTP.

// B56-17: the first account someone ever follows may be a store: the
// answer says so, for the button to tell what "特别关注" is for (GS46).
func TestR13FirstFollowIsAStore(t *testing.T) {
	f, g := newFixture(t), newFixture(t)
	ann := verifiedCustomer(t)
	if out := ann.want(200, "", "PUT", "/customer/favorites/"+f.slug+"?source=store", map[string]any{}); out["first"] != true || out["followed"] != true {
		t.Fatalf("the first: %+v", out)
	}
	if out := ann.want(200, "", "PUT", "/customer/favorites/"+g.slug+"?source=store", map[string]any{}); out["first"] != nil || out["followed"] != true {
		t.Fatalf("the second: %+v", out)
	}
}

// F30b-5: rules read before another admin saved theirs are refused, those
// read after it are saved.
func TestR13RecoRulesStale(t *testing.T) {
	ctx := context.Background()
	var was []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT reco_rules FROM community_settings)`).Scan(&was))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE community_settings SET reco_rules = coalesce($1::jsonb, '{}'::jsonb)`, was)
	})
	one, two := adminClient(t), adminClient(t)
	const at = "/admin/community/reco/rules"
	page := one.want(200, "", "GET", at, nil)
	rules, first := page["rules"].(map[string]any), page["version"].(string)
	rules["batch"] = 12
	two.want(200, "", "PUT", at+"?was="+first, rules)
	rules["batch"], rules["like_by"] = 10, 2
	one.want(409, "RECO_RULES_STALE", "PUT", at+"?was="+first, rules)
	page = one.want(200, "", "GET", at, nil)
	if n := page["rules"].(map[string]any)["batch"]; n != 12.0 || page["version"] == first {
		t.Fatalf("theirs stand: a batch of %v", n)
	}
	rules = page["rules"].(map[string]any)
	rules["like_by"] = 2
	one.want(200, "", "PUT", at+"?was="+page["version"].(string), rules)
	// a number too few is not a list of nothing
	rules["books"] = []float64{1}
	one.want(422, "VALIDATION", "PUT", at, rules)
}
