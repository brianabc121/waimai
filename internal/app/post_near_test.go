package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// "只给附近的人看" (docs/PLAZA_RECO_DESIGN.md RC6, RC72): a post its writer
// keeps near never leaves its city, by its heat or by the platform's hand,
// and the writer alone is told so. The choice can be taken back, and made
// later: what went further comes back at once, and its record says why.
func TestNearOnly(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	near, _ := reachCity(t, p, p.cc, 1.35)
	fans := crowd(t, 6, false)
	body := "楼下新开的小店 " + word("n")
	post, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: body, Topic: "show", At: &app.LatLng{p.lat, p.lng}, NearOnly: true}, uniq("k"))
	noErr(t, err)
	id := post.ID
	travel := func() [2]string {
		t.Helper()
		var tr [2]string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT travel, travel_by FROM posts WHERE id=$1`, id).Scan(&tr[0], &tr[1]))
		return tr
	}
	reads := func(plazaID int64) bool {
		t.Helper()
		_, byID := plazaPosts(t, plazaID, "rec")
		_, ok := byID[id]
		return ok
	}
	if got := travel(); got != [2]string{"local_only", "author"} {
		t.Fatalf("kept near when written: %v", got)
	}
	// the writer is told, a reader is not
	if f, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: writer}, id); err != nil || !f.NearOnly {
		t.Fatalf("the writer's own: %+v %v", f, err)
	}
	if f, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: fans[0]}, id); err != nil || f.NearOnly {
		t.Fatalf("a reader's: %+v %v", f, err)
	}
	// what the post is about is worked out as for any other: the choice stays
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tagged_at = NULL WHERE id=$1`, id)
	noErr(t, err)
	_, err = testApp.RunPostTags(ctx)
	noErr(t, err)
	if got := travel(); got != [2]string{"local_only", "author"} {
		t.Fatalf("kept near after its tags: %v", got)
	}

	// 6 comments: 120, the first tier, and it stays where it is
	did(t, "comment", id, fans)
	if r := reachOf(t, id); r.heat != 120 || r.tier != 1 || r.km != 0 {
		t.Fatalf("hot and kept near: %+v", r)
	}
	if reads(near) || !reads(plazaOf(t, s)) {
		t.Fatalf("hot and kept near: the city 150 km away reads it: %v", reads(near))
	}
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if !mine.FarOK || mine.Posts[0].ID != id || mine.Posts[0].Stay != "near" {
		t.Fatalf("社区记录 of a post kept near: %+v", mine.Posts[0])
	}
	// nor does the platform push what its writer keeps near
	wantCode(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "manual", Km: 200, Days: 3}), "HEAT_FAR_OFF")

	// taken back: it goes as far as its heat
	_, err = testApp.EditCustomerPost(ctx, writer, id, app.CustomerPostIn{Body: body, Topic: "show"})
	noErr(t, err)
	if got := travel(); got[0] == "local_only" || got[1] != "rule" {
		t.Fatalf("the choice taken back: %v", got)
	}
	if f, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: writer}, id); err != nil || f.NearOnly {
		t.Fatalf("the writer's own, taken back: %+v %v", f, err)
	}
	if r := reachOf(t, id); r.km != 100 || !reads(near) {
		t.Fatalf("the choice taken back: %+v, read 150 km away: %v", r, reads(near))
	}
	// (the cities in reach: the one of this test, and whichever others left there)
	if mine, err = testApp.MyHeatOf(ctx, writer); err != nil || mine.Posts[0].Stay != "" || mine.Posts[0].CityN < 1 {
		t.Fatalf("社区记录, taken back: %+v %v", mine.Posts[0], err)
	}

	// made again while it is read further away: back at once, and it stays
	_, err = testApp.EditCustomerPost(ctx, writer, id, app.CustomerPostIn{Body: body, Topic: "show", NearOnly: true})
	noErr(t, err)
	if r := reachNow(t, id); r.km != 0 || travel() != [2]string{"local_only", "author"} {
		t.Fatalf("kept near while hot: %+v %v", r, travel())
	}
	if r := reachOf(t, id); r.km != 0 || r.heat != 120 || reads(near) {
		t.Fatalf("kept near while hot, after a run: %+v, read 150 km away: %v", r, reads(near))
	}
	// its record: the tier it reached while kept near, the step out when the
	// choice was taken back, and who took it back in
	if got := heatLogs(t, id); !slices.Equal(got, []string{"up", "out", "far_off"}) {
		t.Fatalf("the record of a post kept near while hot: %v", got)
	}
	// saved once more as it is: nothing more is said
	_, err = testApp.EditCustomerPost(ctx, writer, id, app.CustomerPostIn{Body: body, Topic: "show", NearOnly: true})
	noErr(t, err)
	if got := heatLogs(t, id); !slices.Equal(got, []string{"up", "out", "far_off"}) {
		t.Fatalf("the record, saved again: %v", got)
	}

	// "求推荐" stays in its city by its topic: the writer's choice on it and
	// off again leaves it there
	ask, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "哪里有好吃的肠粉 " + word("q"), Topic: "ask", At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
	noErr(t, err)
	id = ask.ID
	if got := travel(); got != [2]string{"local_only", "rule"} {
		t.Fatalf("求推荐: %v", got)
	}
	_, err = testApp.EditCustomerPost(ctx, writer, id, app.CustomerPostIn{Body: "哪里有好吃的肠粉", Topic: "ask", NearOnly: true})
	noErr(t, err)
	if got := travel(); got != [2]string{"local_only", "author"} {
		t.Fatalf("求推荐 kept near: %v", got)
	}
	_, err = testApp.EditCustomerPost(ctx, writer, id, app.CustomerPostIn{Body: "哪里有好吃的肠粉", Topic: "ask"})
	noErr(t, err)
	if got := travel(); got != [2]string{"local_only", "rule"} {
		t.Fatalf("求推荐, the choice taken back: %v", got)
	}
}
