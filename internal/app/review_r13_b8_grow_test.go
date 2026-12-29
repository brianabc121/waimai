package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review bea0966, batch 8: the tags of "推荐" that grow by themselves
// (docs/PLAZA_RECO_DESIGN.md §25.11), and the rules' page.

// B55a-11: the outlets of one chain are one writer: a chain that posts the
// same at four stores makes no kind of post of its own.
func TestR13GrowChainIsOneWriter(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 50 })
	c := newChain(t)
	chainID, err := a.SaveChainBrand(ctx, c.scope(t, c.boss), 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("H"),
		FromBrandID: brandOf(t, c.branchID)})
	noErr(t, err)
	var stores []*store
	for range 4 {
		s := newStore(t, false)
		stores = append(stores, s)
		tamper(t, `UPDATE brands SET chain_brand_id=$2 WHERE id=$1`, brandOf(t, s.branchID), chainID)
	}
	chained, apart := word("chainpromo"), word("apartpromo")
	growClean(t)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM reco_keywords WHERE word = ANY($1)`, []string{chained, apart})
	})
	posts := map[int64]string{}
	for i := range 6 {
		posts[storePost(t, stores[i%4], "说说这个 "+wordOf("zq", 8))] = chained
		posts[storePost(t, newStore(t, false), "说说这个 "+wordOf("zq", 8))] = apart
	}
	tagNow(t)
	for id, w := range posts {
		facets(t, id, map[string]float64{}, w)
	}
	run, err := a.RecoGrowNow(ctx, adminActor(t))
	noErr(t, err)
	hot := map[string]int{}
	for _, h := range run.Hot {
		hot[h.Word] = h.Writers
	}
	if hot[chained] != 0 || hot[apart] != 6 {
		t.Fatalf("a word at four outlets of one chain is listed as of %d writers (want it not listed), one of six stores apart as of %d (6)", hot[chained], hot[apart])
	}
}

// B55a-14, B55a-12: a look that fails after it made a tag says what it
// made; one cut off is had again after an hour, and not before.
func TestR13GrowKeepsWhatItMade(t *testing.T) {
	need(t)
	ctx := context.Background()
	answer := `{"tags":[]}`
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_grow_r13_%d", n), "claude-haiku-5-5", answer, 5200, 600, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-test-123456"})
	admin := adminActor(t)
	quiet := func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 }
	communityRules(t, quiet)
	_, s, c1 := heatCity(t)
	writers := []int64{c1, eater(t, s), eater(t, s), eater(t, s)}
	wa, wb := wordOf("growra", 12), wordOf("growrb", 12)
	for i := range 6 {
		for _, w := range []string{wa, wb} {
			_, err := customerPost(t, writers[i%4], s, "都在说 "+w+" "+wordOf("zq", 8))
			noErr(t, err)
		}
	}
	tagNow(t)
	ca, cb := word("ga"), word("gb")
	growClean(t, ca, cb)
	one := func(code, word string) string {
		raw, err := json.Marshal(map[string]any{"code": code, "group": "fun", "life": "normal", "why": "大家在发",
			"names": map[string]string{"zh": "测试" + code, "en": "Test " + code}, "words": []string{word}})
		noErr(t, err)
		return string(raw)
	}
	answer = `{"tags":[` + one(ca, wa) + `,` + one(cb, wb) + `]}`
	communityRules(t, func(r *app.CommunityRules) { quiet(r); r.AIOn, r.AIModel = true, "claude-haiku-5-5" })
	fn := "r13_bad_tag_" + cb
	tamper(t, `CREATE FUNCTION `+fn+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.code = '`+cb+`' THEN RAISE EXCEPTION 'broken on purpose'; END IF; RETURN NEW; END $$`)
	tamper(t, `CREATE TRIGGER `+fn+` BEFORE INSERT ON reco_tags FOR EACH ROW EXECUTE FUNCTION `+fn+`()`)
	drop := func() { _, _ = testApp.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+fn+`() CASCADE`) }
	t.Cleanup(drop)
	tamper(t, `DELETE FROM reco_tag_grows WHERE day = current_date`)

	_, err := a.RecoGrowNow(ctx, admin)
	if err == nil || !strings.Contains(err.Error(), "broken on purpose") {
		t.Fatalf("the second tag cannot be made: %v", err)
	}
	drop()
	if growTag(t, a, ca) == nil || growTag(t, a, cb) != nil {
		t.Fatal("the first is made, the second not")
	}
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	if g := page.Grow; g == nil || g.Last == nil || len(g.Last.Made) != 1 || g.Last.Made[0].Code != ca || !strings.HasPrefix(g.Last.Note, "error: ") {
		t.Fatalf("the page says what the look made, and that it failed: %+v", page.Grow)
	}
	var audits int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action = 'community.reco_grow' AND detail->'made' ? $1`, ca).Scan(&audits))
	if audits != 1 {
		t.Fatalf("%d records of the look", audits)
	}

	// the day's look: one that is going on is left to it, one cut off is had again
	answer = `{"tags":[]}`
	tamper(t, `DELETE FROM reco_tag_grows WHERE day = current_date`)
	tamper(t, `INSERT INTO reco_tag_grows (day, note, ran_at) VALUES (current_date, 'running', now() - interval '10 minutes')`)
	note := func() string {
		t.Helper()
		_, err := a.RunTagGrow(ctx)
		noErr(t, err)
		var note string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT note FROM reco_tag_grows WHERE day = current_date`).Scan(&note))
		return note
	}
	if n := note(); n != "running" {
		t.Fatalf("a look of ten minutes ago: %q, want it let be", n)
	}
	tamper(t, `UPDATE reco_tag_grows SET ran_at = now() - interval '2 hours' WHERE day = current_date`)
	if n := note(); n == "running" {
		t.Fatal("a look cut off two hours ago is not had again")
	}
	// cut off now: the day says that it failed
	tamper(t, `UPDATE reco_tag_grows SET note = 'running', ran_at = now() - interval '2 hours' WHERE day = current_date`)
	cut, stop := context.WithTimeout(ctx, time.Nanosecond)
	defer stop()
	_, _ = a.RunTagGrow(cut)
}

// F30b-5: the rules saved by another admin since the page read them are not
// written over: the page is told, and saves again on what they are now.
func TestR13RecoRulesOfTwoAdmins(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	admin := adminActor(t)
	first, err := a.RecoRulesOf(ctx)
	noErr(t, err)
	other := app.RecoRulesIn{RecoRules: first.Rules, Was: first.Version}
	other.Batch = 20
	_, err = a.SaveRecoRules(ctx, admin, other)
	noErr(t, err)
	mine := app.RecoRulesIn{RecoRules: first.Rules, Was: first.Version}
	mine.LikeBy = 2
	_, err = a.SaveRecoRules(ctx, admin, mine)
	wantCode(t, err, "RECO_RULES_STALE")
	now, err := a.RecoRulesOf(ctx)
	noErr(t, err)
	if now.Rules.Batch != 20 || now.Rules.LikeBy != first.Rules.LikeBy || now.Version == first.Version {
		t.Fatalf("a batch of %d, liking by %v", now.Rules.Batch, now.Rules.LikeBy)
	}
	mine.RecoRules, mine.Was = now.Rules, now.Version
	mine.LikeBy = 2
	saved, err := a.SaveRecoRules(ctx, admin, mine)
	noErr(t, err)
	if saved.Batch != 20 || saved.LikeBy != 2 {
		t.Fatalf("both: a batch of %d, liking by %v", saved.Batch, saved.LikeBy)
	}
}
