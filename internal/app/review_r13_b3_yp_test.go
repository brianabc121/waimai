package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): the directory.

// ypPerson lists a person's services who goes 5 km, from their home.
func (c *meetupCity) ypPerson(t *testing.T, who int64, home app.LatLng, mod func(*app.YpIn)) *app.SavedYp {
	t.Helper()
	in := app.YpIn{Kind: "person", Own: true, Category: "aircon", Name: "阿珍空调清洗 " + wordOf("p", 5), Intro: "上门清洗挂机柜机",
		Phones: []string{phoneOf(t, who)}, PlaceMode: "visit", At: &home, VisitKm: 5, Hours: app.YpHours{Mode: "ask"}, NotesOK: true, NotSame: true}
	if mod != nil {
		mod(&in)
	}
	out, err := testApp.CreateYp(context.Background(), who, in, uniq("yp"))
	noErr(t, err)
	return out
}

func ypID(t *testing.T, code string) (id, post int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id, coalesce(post_id, 0) FROM yp_entries WHERE code=$1`, code).Scan(&id, &post))
	return id, post
}

// B52a-1: asked from here and there, the list answers of the round shown on
// the map, not of where they live: what they reach does not change when
// their home moves inside that cell.
func TestR13YpHomeNotMeasured(t *testing.T) {
	need(t)
	c := ypCity(t)
	who := old(t)
	home := app.LatLng{c.p.lat + 0.0011, c.p.lng + 0.0203}
	got := c.ypPerson(t, who, home, nil)
	q := app.YpQuery{PlazaID: c.plaza, Category: "aircon"}
	q.At = &app.LatLng{home[0] + 0.01, home[1]}
	card := ypListed(t, q, got.Code)
	if card == nil || card.Pin == nil {
		t.Fatalf("near: %+v", card)
	}
	// where the edge of the list lies, looking from the pin to each side
	edge := func(dLat, dLng float64) float64 {
		lo, hi := 0.0, 0.2
		for range 16 {
			mid := (lo + hi) / 2
			q.At = &app.LatLng{card.Pin.Lat + dLat*mid, card.Pin.Lng + dLng*mid}
			if ypListed(t, q, got.Code) != nil {
				lo = mid
			} else {
				hi = mid
			}
		}
		return lo
	}
	n, s, e, w := edge(1, 0), edge(-1, 0), edge(0, 1), edge(0, -1)
	if d := n - s; d > 1e-4 || d < -1e-4 {
		t.Fatalf("the middle north to south is not the pin: %v %v", n, s)
	}
	if d := e - w; d > 1e-4 || d < -1e-4 {
		t.Fatalf("the middle east to west is not the pin: %v %v", e, w)
	}
}

// B52a-2: one who never opened the community has the same limits, and is
// stopped the same.
func TestR13YpRevealsWithNoProfile(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.RevealsDay, r.RevealsHour = 20, 2, 100 })
	var codes []string
	for range 3 {
		e, err := c.ypShop(t, old(t), nil)
		noErr(t, err)
		codes = append(codes, e.Code)
	}
	fresh, _ := customer(t)
	for _, code := range []string{codes[0], codes[0], codes[1]} {
		_, err := testApp.RevealYp(ctx, fresh, code)
		noErr(t, err)
	}
	if _, err := testApp.RevealYp(ctx, fresh, codes[2]); ypCode(t, err) != "YP_REVEAL_LIMIT" {
		t.Fatalf("a day: %v", err)
	}
	id, _ := ypID(t, codes[0])
	if n := countOf(t, `SELECT reveals FROM yp_entries WHERE id=$1`, id); n != 1 {
		t.Fatalf("the same one twice is counted once: %d", n)
	}
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.RevealsDay, r.RevealsHour = 20, 100, 2 })
	if _, err := testApp.RevealYp(ctx, fresh, codes[2]); ypCode(t, err) != "YP_REVEAL_STOP" {
		t.Fatalf("an hour: %v", err)
	}
	if countOf(t, `SELECT count(*) FROM community_profiles WHERE customer_id=$1 AND yp_reveal_stop > now() + interval '23 hours'`, fresh) != 1 {
		t.Fatal("the stop is kept")
	}
}

// B52a-3, B52b-6: a private number complained of goes from the entry's
// WhatsApp and Viber as from its phones, while it is looked at and after.
func TestR13YpHeldNumberEverywhere(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	theirs, kept := ypNumber(), ypNumber()
	shop, err := c.ypShop(t, old(t), func(in *app.YpIn) {
		in.Own, in.Phones, in.Messengers = false, []string{theirs, kept}, map[string]string{"whatsapp": theirs, "viber": kept, "wechat": "laowang_88"}
	})
	noErr(t, err)
	victim := old(t)
	dev := ypDev(t)(testApp.YpNumberCode(ctx, victim, shop.Code, 0, ""))
	noErr(t, testApp.ComplainYpNumber(ctx, victim, shop.Code, 0, dev))
	got, err := testApp.RevealYp(ctx, old(t), shop.Code)
	noErr(t, err)
	if !got.Held || len(got.Phones) != 0 || len(got.Messengers) != 0 {
		t.Fatalf("while it is looked at: %+v", got)
	}
	page, err := testApp.YpByCode(ctx, old(t), shop.Code, "zh", nil)
	noErr(t, err)
	if len(page.Messengers) != 0 {
		t.Fatalf("no button of an account that is not given: %v", page.Messengers)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Q: theirs}, shop.Code) != nil {
		t.Fatal("nor is it found by that number")
	}
	id, _ := ypID(t, shop.Code)
	var case1 int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM yp_number_complaints WHERE entry_id=$1`, id).Scan(&case1))
	noErr(t, testApp.DecideYpNumber(ctx, adminActor(t), case1, true, ""))
	got, err = testApp.RevealYp(ctx, old(t), shop.Code)
	noErr(t, err)
	if len(got.Phones) != 1 || got.Phones[0] != kept || got.Messengers["whatsapp"] != "" || got.Messengers["viber"] != kept || got.Messengers["wechat"] != "laowang_88" {
		t.Fatalf("taken off everywhere: %+v", got)
	}
}

// B52a-6: a category looked at first is, as one of its others too, when
// it is listed and when it is changed.
func TestR13YpOtherCategoryLookedAt(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	held, err := c.ypShop(t, who, func(in *app.YpIn) { in.Extra = []string{"clinic"} })
	noErr(t, err)
	if held.Status != "review" {
		t.Fatalf("a clinic among its others: %+v", held)
	}
	shop, err := c.ypShop(t, who, nil)
	noErr(t, err)
	in := ypInOf(t, who, shop.Code)
	in.Extra = []string{"clinic"}
	out, err := testApp.EditYp(ctx, who, shop.Code, in)
	noErr(t, err)
	if out.Status != "review" || ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "clinic"}, shop.Code) != nil {
		t.Fatalf("changed to one: %+v", out)
	}
}

// ypInOf is an entry as its keeper's form sends it back.
func ypInOf(t *testing.T, who int64, code string) app.YpIn {
	t.Helper()
	p, err := testApp.YpByCode(context.Background(), who, code, "zh", nil)
	noErr(t, err)
	if p.Mine == nil {
		t.Fatalf("not theirs: %s", code)
	}
	in := app.YpIn{Kind: p.Kind, Category: p.Mine.Category, Extra: p.Mine.Extra, Name: p.Name, Tagline: p.Tagline, Intro: p.Intro, PlaceMode: p.PlaceMode,
		Address: p.Address, At: p.Mine.At, VisitKm: p.Mine.VisitKm, Hours: p.Hours, Website: p.Website, Messengers: p.Mine.Messengers, NotSame: true}
	if in.At == nil && p.Lat != nil && p.Lng != nil {
		in.At = &app.LatLng{*p.Lat, *p.Lng}
	}
	for _, n := range p.Mine.Phones {
		in.Phones = append(in.Phones, n.N)
	}
	return in
}

// B52a-7: asking whether a shop is listed already does not say whose a
// private number is, nor what waits or was taken down.
func TestR13YpSameTellsNoOne(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who, asker := old(t), old(t)
	off := false
	person := c.ypPerson(t, who, app.LatLng{c.p.lat, c.p.lng}, func(in *app.YpIn) { in.PhonesShown = &off })
	same, err := testApp.YpSameOf(ctx, asker, app.YpSameIn{Phones: []string{phoneOf(t, who)}, Country: "PH"})
	noErr(t, err)
	if len(same) != 0 {
		t.Fatalf("whose number it is: %+v", same)
	}
	if same, err = testApp.YpSameOf(ctx, who, app.YpSameIn{Phones: []string{phoneOf(t, who)}, Country: "PH"}); err != nil || len(same) != 1 || same[0].Code != person.Code {
		t.Fatalf("their own: %+v %v", same, err)
	}
	num := ypNumber()
	clinic, err := c.ypShop(t, who, func(in *app.YpIn) { in.Category, in.Phones = "clinic", []string{num} })
	noErr(t, err)
	same, err = testApp.YpSameOf(ctx, asker, app.YpSameIn{Phones: []string{num}, Country: "PH"})
	noErr(t, err)
	if len(same) != 1 || !same[0].Hidden || same[0].Code != "" || same[0].Name != "" || same[0].Area != "" {
		t.Fatalf("one that waits is there, no more: %+v", same)
	}
	if same, err = testApp.YpSameOf(ctx, who, app.YpSameIn{Phones: []string{num}, Country: "PH"}); err != nil || len(same) != 1 || same[0].Code != clinic.Code {
		t.Fatalf("to its keeper: %+v %v", same, err)
	}
	// so many numbers at once, as an entry has: a list is not looked through
	shop, err := c.ypShop(t, who, func(in *app.YpIn) { in.Phones = []string{ypNumber()} })
	noErr(t, err)
	last := ypInOf(t, who, shop.Code).Phones[0]
	same, err = testApp.YpSameOf(ctx, asker, app.YpSameIn{Phones: []string{ypNumber(), ypNumber(), ypNumber(), last}, Country: "PH"})
	noErr(t, err)
	if len(same) != 0 {
		t.Fatalf("the fourth is not asked: %+v", same)
	}
}

// B52a-8, B52a-13: with the directory off in the country, or its keeper's
// community off, an old link opens nothing, gives no number and starts no
// conversation; its keeper still sees it.
func TestR13YpShutLinks(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who, reader := old(t), old(t)
	shop, err := c.ypShop(t, who, nil)
	noErr(t, err)
	_, post := ypID(t, shop.Code)
	shut := func(why string) {
		t.Helper()
		for _, viewer := range []int64{0, reader} {
			if _, err := testApp.YpByCode(ctx, viewer, shop.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
				t.Fatalf("%s, %d opens it: %v", why, viewer, err)
			}
		}
		if _, err := testApp.RevealYp(ctx, reader, shop.Code); ypCode(t, err) != "YP_NOT_FOUND" {
			t.Fatalf("%s, the number: %v", why, err)
		}
		if _, err := testApp.StartYpAsk(ctx, reader, shop.Code, app.DealIn{Body: "今天开门吗？", ClientID: uniq("c")}); err == nil {
			t.Fatalf("%s, a conversation starts", why)
		}
		if p, err := testApp.YpByCode(ctx, who, shop.Code, "zh", nil); err != nil || p.Mine == nil {
			t.Fatalf("%s, its keeper: %v", why, err)
		}
	}
	noErr(t, testApp.SetYpCountry(ctx, adminActor(t), c.p.cc, "off"))
	t.Cleanup(func() { noErr(t, testApp.SetYpCountry(context.Background(), adminActor(t), c.p.cc, "open")) })
	shut("the country off")
	if _, err := testApp.LikePost(ctx, reader, post, true); err == nil {
		t.Fatal("the country off, recommended")
	}
	noErr(t, testApp.SetYpCountry(ctx, adminActor(t), c.p.cc, "view"))
	if _, err := testApp.YpByCode(ctx, reader, shop.Code, "zh", nil); err != nil {
		t.Fatalf("only to look at: it opens: %v", err)
	}
	noErr(t, testApp.SetYpCountry(ctx, adminActor(t), c.p.cc, "open"))
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET off_at=now() WHERE customer_id=$1`, who)
	noErr(t, err)
	shut("their community off")
}

// B52a-9: one taken down, or folded after reports, stays so whatever its
// keeper changes: no new case, never "waiting".
func TestR13YpTakenDownStaysSo(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	for _, st := range []string{"removed", "folded"} {
		shop, err := c.ypShop(t, who, nil)
		noErr(t, err)
		_, post := ypID(t, shop.Code)
		in := ypInOf(t, who, shop.Code)
		_, err = testApp.DB.Exec(ctx, `UPDATE posts SET status=$2, gone_at = CASE WHEN $2 = 'removed' THEN now() END WHERE id=$1`, post, st)
		noErr(t, err)
		in.Name += "二"
		out, err := testApp.EditYp(ctx, who, shop.Code, in)
		noErr(t, err)
		if out.Status != st {
			t.Fatalf("%s, renamed: %+v", st, out)
		}
		if countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND status=$2`, post, st) != 1 ||
			countOf(t, `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post) != 0 {
			t.Fatalf("%s: back among those waiting", st)
		}
	}
}

// B52a-10: a change that does not say whether the numbers are shown keeps
// it as it was.
func TestR13YpPhonesShownKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	off := false
	e := c.ypPerson(t, who, app.LatLng{c.p.lat, c.p.lng}, func(in *app.YpIn) { in.PhonesShown = &off })
	in := ypInOf(t, who, e.Code)
	in.Intro = "上门清洗挂机柜机，周末也来"
	_, err := testApp.EditYp(ctx, who, e.Code, in)
	noErr(t, err)
	got, err := testApp.RevealYp(ctx, old(t), e.Code)
	noErr(t, err)
	if len(got.Phones) != 0 {
		t.Fatalf("their number is given: %+v", got)
	}
}

// B52a-14, B52a-15: the website and the address are looked at too, and a
// rude word (which this page never asks about) is looked at first.
func TestR13YpWebsiteAddressRude(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	rude := word("难听词")
	_, err := testApp.AddCommunityWords(ctx, adminActor(t), app.WordIn{Words: rude, Kind: "rude", Rule: 2})
	noErr(t, err)
	if _, err := c.ypShop(t, who, func(in *app.YpIn) { in.Website = "https://bdo.com.ph@evil.example/login" }); err == nil {
		t.Fatal("a site dressed as another")
	}
	for name, mod := range map[string]func(*app.YpIn){
		"a rude word":            func(in *app.YpIn) { in.Intro = "本店 " + rude },
		"an account, an address": func(in *app.YpIn) { in.Address = "Jupiter St 12 加微信 huanhui888" },
		"what is never listed":   func(in *app.YpIn) { in.Address = "Jupiter St 12 专业换汇" },
	} {
		got, err := c.ypShop(t, old(t), mod)
		noErr(t, err)
		if got.Status != "review" {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	// early on, a new website is looked at first; the one deciding reads it
	shop, err := c.ypShop(t, who, func(in *app.YpIn) { in.Website = "https://laowang.example" })
	noErr(t, err)
	if shop.Status != "live" {
		t.Fatalf("listed: %+v", shop)
	}
	in := ypInOf(t, who, shop.Code)
	in.Website = "https://other.example/login"
	out, err := testApp.EditYp(ctx, who, shop.Code, in)
	noErr(t, err)
	if out.Status != "review" {
		t.Fatalf("a new website: %+v", out)
	}
	_, post := ypID(t, shop.Code)
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&caseID))
	mc, err := testApp.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if !strings.Contains(mc.Content.Body, "https://other.example/login") || !strings.Contains(mc.Content.Body, "Jupiter St 12, Makati") {
		t.Fatalf("what the one deciding reads: %q", mc.Content.Body)
	}
}

// B52a-23: numbers tried one after another do not say who has an account.
func TestR13YpNumberTries(t *testing.T) {
	need(t)
	c := ypCity(t)
	who := old(t)
	for range 5 {
		friend, _ := customer(t)
		if _, err := c.ypShop(t, who, func(in *app.YpIn) { in.Own, in.Phones = false, []string{phoneOf(t, friend)} }); ypCode(t, err) != "YP_PERSONAL_NUMBER" {
			t.Fatalf("someone's own: %v", err)
		}
	}
	friend, _ := customer(t)
	for _, n := range []string{phoneOf(t, friend), ypNumber()} {
		if _, err := c.ypShop(t, who, func(in *app.YpIn) { in.Own, in.Phones = false, []string{n} }); ypCode(t, err) != "YP_NUMBER_TRIES" {
			t.Fatalf("a sixth, any number: %v", err)
		}
	}
	// their own is no try
	_, err := c.ypShop(t, who, func(in *app.YpIn) { in.Phones = []string{phoneOf(t, who)} })
	noErr(t, err)
}

// B52b-15: codes to others' numbers are for one who may keep an entry, and
// so many a day whatever the numbers.
func TestR13YpCodesByOne(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	adder, bad := old(t), old(t)
	shop, err := c.ypShop(t, adder, func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	theirs, err := c.ypShop(t, bad, nil)
	noErr(t, err)
	id, _ := ypID(t, theirs.Code)
	noErr(t, testApp.BlockYpKeeper(ctx, adminActor(t), id, -1, "假店"))
	if _, err := testApp.YpClaimCode(ctx, bad, shop.Code, 0, ""); ypCode(t, err) != "YP_BLOCKED" {
		t.Fatalf("one stopped, a claim's: %v", err)
	}
	if _, err := testApp.YpPhoneCode(ctx, bad, ypNumber(), "PH", ""); ypCode(t, err) != "YP_BLOCKED" {
		t.Fatalf("one stopped, a number's: %v", err)
	}
	busy := old(t)
	for i := range 10 {
		if _, err := testApp.YpPhoneCode(ctx, busy, ypNumber(), "PH", ""); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, err := testApp.YpPhoneCode(ctx, busy, ypNumber(), "PH", ""); ypCode(t, err) != "YP_CODES_DAY" {
		t.Fatalf("an eleventh: %v", err)
	}
	if _, err := testApp.YpClaimCode(ctx, busy, shop.Code, 0, ""); ypCode(t, err) != "YP_CODES_DAY" {
		t.Fatalf("nor a claim's: %v", err)
	}
}

// B52b-18: what hangs the yellow bar is not set aside by its number.
func TestR13YpBarFlagsNotSetAside(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	shop, err := c.ypShop(t, who, nil)
	noErr(t, err)
	id, _ := ypID(t, shop.Code)
	for range 2 {
		noErr(t, testApp.FlagYp(ctx, old(t), shop.Code, app.YpFlagIn{Reason: "dead_number"}))
	}
	rows, err := testApp.DB.Query(ctx, `SELECT id FROM yp_flags WHERE entry_id=$1`, id)
	noErr(t, err)
	var flags []int64
	for rows.Next() {
		var f int64
		noErr(t, rows.Scan(&f))
		flags = append(flags, f)
	}
	noErr(t, rows.Err())
	for _, f := range flags {
		if err := testApp.SettleYpFlag(ctx, who, shop.Code, f, false); ypCode(t, err) != "YP_FLAG_NOT_FOUND" {
			t.Fatalf("set aside: %v", err)
		}
	}
	noErr(t, testApp.FlagYp(ctx, old(t), shop.Code, app.YpFlagIn{Reason: "dead_number"}))
	if card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, shop.Code); card == nil || card.Flag != "dead_number" {
		t.Fatalf("the third hangs it: %+v", card)
	}
}

// B52b-25: three shops asked for at once, each fine alone: agreed to while
// they may keep one more, the rest says why.
func TestR13YpClaimsOverTheMost(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.AddsDay, r.MaxOwn = 20, 20, 2 })
	who := old(t)
	_, err := c.ypShop(t, who, nil)
	noErr(t, err)
	var ids []int64
	for range 2 {
		shop, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
		noErr(t, err)
		id, err := testApp.AskYpClaim(ctx, who, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: ypNumber()})
		noErr(t, err)
		ids = append(ids, id)
	}
	noErr(t, testApp.DecideYpClaim(ctx, adminActor(t), ids[0], true, ""))
	err = testApp.DecideYpClaim(ctx, adminActor(t), ids[1], true, "")
	if ypCode(t, err) != "YP_CLAIMER_CANT" {
		t.Fatalf("a third of their own: %v", err)
	}
	var e *app.Error
	errors.As(err, &e)
	if d, _ := e.Details.(map[string]any); d["why"] != "YP_LIMIT" {
		t.Fatalf("why: %+v", e.Details)
	}
	noErr(t, testApp.DecideYpClaim(ctx, adminActor(t), ids[1], false, "他已经登满了"))
}

// F27-12: a hotline's source is a page's address, or nothing.
func TestR13YpHotlineSource(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	in := app.YpHotlineIn{Country: c.p.cc, Names: map[string]string{"zh": "报警"}, Phone: "911"}
	for _, src := range []string{"javascript:alert(1)", "官网", "//example.org", "ftp://example.org"} {
		in.Source = src
		if _, err := testApp.SaveYpHotline(ctx, adminActor(t), 0, in); ypCode(t, err) != "VALIDATION" {
			t.Fatalf("%q: %v", src, err)
		}
	}
	in.Source = "https://example.org/911"
	_, err := testApp.SaveYpHotline(ctx, adminActor(t), 0, in)
	noErr(t, err)
}

// M3-6: one stopped in the directory does not shake it off with a new
// account of the same number: for good it goes along, with an end the
// account is not closed before it.
func TestR13YpStopGoesWithTheNumber(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	stop := func(days int) int64 {
		t.Helper()
		who := old(t)
		shop, err := c.ypShop(t, who, nil)
		noErr(t, err)
		id, _ := ypID(t, shop.Code)
		noErr(t, testApp.BlockYpKeeper(ctx, adminActor(t), id, days, "假店"))
		return who
	}
	month := stop(30)
	if err := testApp.CloseAccount(ctx, month, "注销"); ypCode(t, err) != "ACCOUNT_STOPPED" {
		t.Fatalf("closed with 30 days to go: %v", err)
	}
	follow := old(t)
	_, err := testApp.DB.Exec(ctx, `UPDATE community_profiles SET follow_stop_until = now() + interval '30 days' WHERE customer_id=$1`, follow)
	noErr(t, err)
	if err := testApp.CloseAccount(ctx, follow, "注销"); ypCode(t, err) != "ACCOUNT_STOPPED" {
		t.Fatalf("following stopped, closed: %v", err)
	}
	ever := stop(-1)
	phone := phoneOf(t, ever)
	noErr(t, testApp.CloseAccount(ctx, ever, "注销"))
	otp, err := testApp.RequestOTP(ctx, phone, "")
	noErr(t, err)
	token, _, err := testApp.VerifyOTP(ctx, phone, otp)
	noErr(t, err)
	cu, err := testApp.CustomerBySession(ctx, token)
	noErr(t, err)
	again := cu.ID
	if again == ever {
		t.Fatal("a new account")
	}
	_, err = testApp.JoinCommunity(ctx, again, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	q, err := testApp.YpQuotaOf(ctx, again, "", nil)
	noErr(t, err)
	if q.BlockedUntil == nil || q.BlockedUntil.Before(time.Now().AddDate(100, 0, 0)) {
		t.Fatalf("the stop went along: %+v", q)
	}
	if _, err := c.ypShop(t, again, nil); ypCode(t, err) != "YP_BLOCKED" {
		t.Fatalf("listed again: %v", err)
	}
}
