package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review 1184f67, batch 6: 房屋 (B51a).

// B51a-8: one three people said was gone, which its lister then said is
// rented, is not put away for the yellow bar.
func TestR14HomeGoneSaidDone(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay, r.GoneDays = 20, 3 })
	owner := h.lister(t)
	home, left := h.listHome(t, owner, h.homeIn(t, owner)), h.listHome(t, owner, h.homeIn(t, owner))
	for _, x := range []*app.SavedHouse{home, left} {
		for range 3 {
			noErr(t, testApp.SayHouseGone(ctx, h.lister(t), x.Code, "done"))
		}
		setHouse(t, x.Code, `said_gone_at = now() - interval '4 days'`)
	}
	noErr(t, testApp.SetHousePhase(ctx, owner, home.Code, app.HousePhaseIn{Phase: "done"}))
	// one marked before this was put right
	old := h.listHome(t, owner, h.homeIn(t, owner))
	noErr(t, testApp.SetHousePhase(ctx, owner, old.Code, app.HousePhaseIn{Phase: "done"}))
	setHouse(t, old.Code, `said_gone_at = now() - interval '4 days'`)
	_, err := testApp.HouseSweep(ctx)
	noErr(t, err)
	for _, x := range []*app.SavedHouse{home, old} {
		if _, status, phase := houseRow(t, x.Code); status != "published" || phase != "done" {
			t.Fatalf("said rented: %s %s", status, phase)
		}
	}
	if _, status, _ := houseRow(t, left.Code); status != "folded" {
		t.Fatalf("one not answered: %s", status)
	}
	if countOf(t, `SELECT count(*) FROM house_listings WHERE code=$1 AND said_gone_at IS NULL`, home.Code) != 1 {
		t.Fatal("the bar hangs still")
	}
}

// B51a-10: of two homes saved at once, the one begun first may be seen last:
// the search is told of it all the same.
func TestR14HomeSavedLate(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	first := h.listHome(t, owner, h.homeIn(t, owner))
	plaza := housePlaza(t, first.Code)
	seeker := h.lister(t)
	alert, err := testApp.KeepHouseSearch(ctx, seeker, app.HouseAlertIn{PlazaID: plaza, Query: app.HouseAlertQuery{Tab: "rent"}})
	noErr(t, err)
	day := time.Now()
	for app.HouseQuietAt(day, h.p.cc, h.p.lat, h.p.lng) {
		day = day.Add(time.Hour)
	}
	setHouse(t, first.Code, `first_published_at = now() - interval '1 hour'`)
	_, err = testApp.DB.Exec(ctx, `UPDATE house_alerts SET seen_at = now() - interval '30 minutes', looked_at = now() - interval '30 minutes' WHERE id=$1`, alert.ID)
	noErr(t, err)
	// one that was begun a minute ago and is seen; its saving took longer
	// than that of the other
	late, quick := h.listHome(t, owner, h.homeIn(t, owner)), h.homeIn(t, owner)
	quick.Deal, quick.Kind = "rent", "whole"
	seen := h.listHome(t, owner, quick)
	setHouse(t, late.Code, `status = 'folded', first_published_at = now() - interval '20 seconds'`)
	setHouse(t, seen.Code, `first_published_at = now() - interval '10 seconds'`)
	_, err = testApp.HouseAlertRoundSettled(ctx, day, 3*time.Minute)
	noErr(t, err)
	// both of them young: left for the next round
	if toldKey(t, seeker, "homes.alert") != 0 {
		t.Fatal("told of one whose neighbours may be on their way")
	}
	setHouse(t, late.Code, `status = 'published'`)
	for _, x := range []*app.SavedHouse{late, seen} {
		setHouse(t, x.Code, `first_published_at = first_published_at - interval '5 minutes'`)
	}
	// five minutes later, for the search too: another test's home of this country, a few minutes old, had it looked through
	_, err = testApp.DB.Exec(ctx, `UPDATE house_alerts SET looked_at = looked_at - interval '5 minutes' WHERE id=$1`, alert.ID)
	noErr(t, err)
	_, err = testApp.HouseAlertRoundSettled(ctx, day, 3*time.Minute)
	noErr(t, err)
	if toldKey(t, seeker, "homes.alert") != 1 {
		t.Fatal("not told")
	}
	if n := countOf(t, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='homes.alert' AND msg_args->>'n' = '2'`, seeker); n != 1 {
		t.Fatal("told of one of the two")
	}
}

// B51a-11: the model that checks a home not built yet is told that it is
// one, and how many of its pictures are drawn.
func TestR14PresaleChecked(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t)
	relay := newFakeRelay(t, func(n int, _ relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_presale_%d", n), "claude-haiku-5-5", `{"verdict":"pass","rule":0,"reason":"没问题"}`, 900, 30, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-homes"})
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "claude-haiku-5-5" })
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: word("REB ")}))
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: owner, Number: word("PRC ")}))
	pre := h.storeHomeIn(t)
	pre.Deal, pre.Kind, pre.Role, pre.Price, pre.Advance, pre.Deposit = "sale", "presale", "developer", 1250000000, nil, nil
	pre.Handover, pre.TitleType, pre.ForeignOK, pre.LicenseNo = "2028-06", "contract", "yes", word("LTS No. ")
	pre.Photos, pre.Renders = pre.Photos[:1], pre.Photos[1:]
	built := h.storeHomeIn(t)
	for _, c := range []struct {
		in   app.HouseIn
		want string
	}{{pre, "1 photos of the place, 2 renders"}, {built, ""}} {
		home, err := a.CreateStoreHouse(ctx, bid, owner, c.in, uniq("k"))
		noErr(t, err)
		id, _, _ := houseRow(t, home.Code)
		n := relay.count()
		for range 50 {
			if countOf(t, `SELECT count(*) FROM jobs WHERE kind='community_review' AND status='pending' AND payload->>'id' = $1::text`, fmt.Sprint(id)) == 0 {
				break
			}
			_, err := a.RunJobLane(ctx, false)
			noErr(t, err)
		}
		if relay.count() == n {
			t.Fatal("the model was not asked")
		}
		body := ""
		for i := n + 1; i <= relay.count(); i++ {
			if r := relay.req(i).RawBody; strings.Contains(r, c.in.Title) {
				body = r
			}
		}
		if body == "" || strings.Contains(body, "The app says: A home not built yet") != (c.want != "") || !strings.Contains(body, c.want) {
			t.Fatalf("the model was told %.3000s", body)
		}
	}
}

// B51a-14: its bedrooms put right, a home keeps the papers sent and the mark
// they gave; moved to another floor it does not, and its lister is told.
func TestR14HomePapersKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	owner := h.lister(t)
	home := h.listHome(t, owner, h.homeIn(t, owner))
	edit := func(mod func(*app.HouseIn)) *app.SavedHouse {
		t.Helper()
		in, err := testApp.MyHouseOf(ctx, owner, home.Code)
		noErr(t, err)
		mod(in)
		in.NotesOK = true
		out, err := testApp.EditHouse(ctx, owner, home.Code, *in)
		noErr(t, err)
		return out
	}
	id, _, _ := houseRow(t, home.Code)
	papers := func() (marks, checks int) {
		t.Helper()
		return countOf(t, `SELECT count(*) FROM house_listings WHERE id=$1 AND papers_ok_at IS NOT NULL`, id),
			countOf(t, `SELECT count(*) FROM house_checks WHERE house_id=$1 AND status='pending'`, id)
	}
	_, err := testApp.AddHouseCheckFile(ctx, owner, home.Code, app.Upload{Data: realJPEG(t, 60, 40)})
	noErr(t, err)
	_, err = testApp.SendHouseCheck(ctx, owner, home.Code, app.HouseCheckIn{Kind: "title"})
	noErr(t, err)
	setHouse(t, home.Code, `papers_ok_at = now(), papers_kind = 'title'`)
	if out := edit(func(in *app.HouseIn) { in.Beds = 2 }); out.PapersGone {
		t.Fatal("its bedrooms are no other place")
	}
	if m, c := papers(); m != 1 || c != 1 {
		t.Fatalf("with its bedrooms put right: %d marks, %d papers", m, c)
	}
	if out := edit(func(in *app.HouseIn) { in.Kind = "room" }); out.PapersGone {
		t.Fatal("nor is its kind")
	}
	if out := edit(func(in *app.HouseIn) { in.FloorBand = "high" }); !out.PapersGone {
		t.Fatal("moved, and its lister is not told")
	}
	if m, c := papers(); m != 0 || c != 0 {
		t.Fatalf("moved: %d marks, %d papers", m, c)
	}
	if out := edit(func(in *app.HouseIn) { in.FloorBand = "low" }); out.PapersGone {
		t.Fatal("there was nothing to lose")
	}
}

// B51a-15: a sum with its thousands apart by dots.
func TestR14HouseAmountDots(t *testing.T) {
	for s, want := range map[string]int64{"15.000.000": 1500000000, "₫15.000.000": 1500000000, "1.234.567.000 ": 123456700000,
		"45.5": 4550, "12,500.50": 1250050, "4.125k": 412500, "1.250万": 1250000} {
		if got, ok := app.HouseAmountForTest(s); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"45.000", "15.000.00", "₱4.500"} {
		if got, ok := app.HouseAmountForTest(s); ok {
			t.Errorf("%q read as %d", s, got)
		}
	}
}
