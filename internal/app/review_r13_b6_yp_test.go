package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 6: the directory (B52a, B52b, M3-8).

// ypPic is a picture a customer uploaded for what they write.
func ypPic(t *testing.T, who int64) app.PostPhoto {
	t.Helper()
	ph, err := testApp.SavePostPhoto(context.Background(), who, app.Upload{Data: smallJPEG(t)}, 8, 8)
	noErr(t, err)
	return *ph
}

// ypTakenDown is the platform taking an entry down.
func ypTakenDown(t *testing.T, admin app.AdminActor, code string) {
	t.Helper()
	ctx := context.Background()
	id, post := ypID(t, code)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: old(t)}, app.ReportIn{Kind: "post", ID: post, Reason: "scam"}))
	one, err := testApp.AdminYpOf(ctx, id)
	noErr(t, err)
	noErr(t, testApp.DecideCase(ctx, admin, one.CaseID, app.DecideIn{Decision: "remove", Rule: 4, Note: "冒充"}))
}

// ypFlagged is n people saying it does not answer.
func ypFlagged(t *testing.T, code string, n int) {
	t.Helper()
	for range n {
		noErr(t, testApp.FlagYp(context.Background(), old(t), code, app.YpFlagIn{Reason: "dead_number"}))
	}
}

// ypLate moves the yellow bar's end to yesterday and runs the upkeep.
func ypLate(t *testing.T, code string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE yp_entries SET flag_until = now() - interval '1 day' WHERE code=$1 AND flag_until IS NOT NULL`, code)
	noErr(t, err)
	ypSweep(t)
}

func ypSweep(t *testing.T) {
	t.Helper()
	_, err := testApp.SweepYp(context.Background())
	noErr(t, err)
}

// ypClaimed is one an owner claims with the code texted to its number.
func ypClaimed(t *testing.T, who int64, code string) {
	t.Helper()
	ctx := context.Background()
	dev := ypDev(t)(testApp.YpClaimCode(ctx, who, code, 0, ""))
	_, err := testApp.ClaimYp(ctx, who, code, app.YpClaimIn{Role: "owner", Code: dev})
	noErr(t, err)
}

// B52a-4, B52a-5: an entry taken down stays down after its post is no
// longer kept: it was out again by its link, its number too, and the
// platform's list answered 500.
func TestR13YpTakenDownStays(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	keeper, asker := old(t), old(t)
	shop, err := c.ypShop(t, keeper, nil)
	noErr(t, err)
	st, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "周末开门吗"})
	noErr(t, err)
	tip, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	for _, code := range []string{shop.Code, tip.Code} {
		ypTakenDown(t, admin, code)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET gone_at = now() - interval '91 days' WHERE id = ANY($1)`, []int64{shop.PostID, tip.PostID})
	noErr(t, err)
	noErr(t, testApp.Cleanup(ctx))
	if _, post := ypID(t, shop.Code); post != 0 {
		t.Fatal("its post is still kept")
	}
	reader := old(t)
	for _, code := range []string{shop.Code, tip.Code} {
		if _, err := testApp.YpByCode(ctx, reader, code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
			t.Fatalf("%s is out again: %v", code, err)
		}
		if _, err := testApp.RevealYp(ctx, reader, code); ypCode(t, err) != "YP_NOT_FOUND" {
			t.Fatalf("its number: %v", err)
		}
		if _, err := testApp.YpClaimCode(ctx, reader, code, 0, ""); err == nil {
			t.Fatal("claimed")
		}
	}
	_, err = testApp.StartYpAsk(ctx, reader, shop.Code, app.DealIn{Body: "在吗"})
	wantCode(t, err, "YP_NOT_FOUND")
	_, err = testApp.SendYpAsk(ctx, asker, st.ID, app.DealIn{Body: "在吗"})
	wantCode(t, err, "DEAL_CLOSED")
	// the platform's list reads it
	list, err := testApp.AdminYps(ctx, "all", shop.Code, "", 0)
	noErr(t, err)
	if len(list.Entries) != 1 || list.Entries[0].State != "removed" {
		t.Fatalf("the platform's list: %+v", list.Entries)
	}
	_, err = testApp.AdminYps(ctx, "all", "", c.p.cc, 0)
	noErr(t, err)
	// its keeper changes it: it stays down, no case of nothing is opened
	in := ypInOf(t, keeper, shop.Code)
	in.Tagline = "换了厨师"
	out, err := testApp.EditYp(ctx, keeper, shop.Code, in)
	noErr(t, err)
	if out.Status != "removed" || countOf(t, `SELECT count(*) FROM moderation_cases WHERE target_id = 0`) != 0 {
		t.Fatalf("changed: %+v", out)
	}
	// B52a-24: deleted by its keeper after, it is gone for them too
	noErr(t, testApp.DeleteYp(ctx, keeper, shop.Code))
	if _, err := testApp.YpByCode(ctx, keeper, shop.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("deleted, its page opens: %v", err)
	}
}

// B52a-24: taken down and then deleted, its post still kept: gone.
func TestR13YpDeletedAfterTakenDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	keeper := old(t)
	shop, err := c.ypShop(t, keeper, nil)
	noErr(t, err)
	ypTakenDown(t, adminActor(t), shop.Code)
	if p, err := testApp.YpByCode(ctx, keeper, shop.Code, "zh", nil); err != nil || p.State != "removed" {
		t.Fatalf("its keeper sees it was taken down: %+v %v", p, err)
	}
	noErr(t, testApp.DeleteYp(ctx, keeper, shop.Code))
	if _, err := testApp.YpByCode(ctx, keeper, shop.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("its page opens: %v", err)
	}
}

// B52a-11, B52b-1: one claimed with the code keeps the pictures the one who
// listed it gave when its owner changes something else; it is not 平台核实
// for that.
func TestR13YpClaimedKeepsPictures(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	adder, boss := old(t), old(t)
	pics := []app.PostPhoto{ypPic(t, adder), ypPic(t, adder)}
	shop, err := c.ypShop(t, adder, func(in *app.YpIn) { in.Own, in.Photos = false, pics })
	noErr(t, err)
	ypClaimed(t, boss, shop.Code)
	if card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, shop.Code); card == nil ||
		slices.Contains(card.Marks, "platform") || !slices.Contains(card.Marks, "phone") {
		t.Fatalf("claimed with a code: %+v", card)
	}
	in := ypInOf(t, boss, shop.Code)
	in.Photos = append(slices.Clone(pics), ypPic(t, boss))
	in.Tagline = "老板自己来管了"
	_, err = testApp.EditYp(ctx, boss, shop.Code, in)
	noErr(t, err)
	p, err := testApp.YpByCode(ctx, boss, shop.Code, "zh", nil)
	noErr(t, err)
	if len(p.Photos) != 3 || p.Photos[0].URL != pics[0].URL {
		t.Fatalf("its pictures: %+v", p.Photos)
	}
	// another's is still not theirs to use
	in.Photos = append(in.Photos, ypPic(t, old(t)))
	if _, err := testApp.EditYp(ctx, boss, shop.Code, in); err == nil {
		t.Fatal("another's picture used")
	}
}

// B52a-12, M3-8: given back to its owner, who asked before asks its owner:
// the old conversation is only read, by both.
func TestR13YpAskMoves(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld = 0, 0 })
	taker, owner, asker := old(t), old(t), old(t)
	shop, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	ypClaimed(t, taker, shop.Code)
	was, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "周六有位子吗"})
	noErr(t, err)
	id, err := testApp.AskYpClaim(ctx, owner, shop.Code, app.YpClaimAsk{Kind: "appeal", Role: "owner", Note: "执照发给客服了"})
	noErr(t, err)
	noErr(t, testApp.DecideYpClaim(ctx, adminActor(t), id, true, ""))

	page, err := testApp.YpByCode(ctx, asker, shop.Code, "zh", nil)
	noErr(t, err)
	if page.AskID != 0 || !page.Ask {
		t.Fatalf("its page opens the taker's conversation: %d", page.AskID)
	}
	now, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "订周六六位"})
	noErr(t, err)
	if now.ID == was.ID {
		t.Fatal("sent to the one it was taken from")
	}
	if row := ypAskRow(t, owner, now.ID); row == nil || row.Side != "keeper" || row.Unread != 1 || !row.Open {
		t.Fatalf("its owner reads it: %+v", row)
	}
	if row := ypAskRow(t, taker, now.ID); row != nil {
		t.Fatalf("the taker reads it: %+v", row)
	}
	for _, who := range []int64{taker, asker} {
		v, err := testApp.YpAskOf(ctx, who, was.ID, 0)
		noErr(t, err)
		if !v.Moved || v.Gone || v.Open || len(v.Messages) == 0 {
			t.Fatalf("the old one is only read: %s", toJSON(t, v))
		}
		if row := ypAskRow(t, who, was.ID); row == nil || row.Open {
			t.Fatalf("in the list: %+v", row)
		}
		_, err = testApp.SendYpAsk(ctx, who, was.ID, app.DealIn{Body: "可以，来吧"})
		wantCode(t, err, "DEAL_CLOSED")
	}
	page, err = testApp.YpByCode(ctx, asker, shop.Code, "zh", nil)
	noErr(t, err)
	if page.AskID != now.ID {
		t.Fatalf("its page opens the new one: %d", page.AskID)
	}
}

// B52a-17: the first question sent twice at once is one conversation, one
// message.
func TestR13YpAskTwiceAtOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	shop, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	for range 3 {
		asker := old(t)
		var wg sync.WaitGroup
		ids, errs := make([]int64, 4), make([]error, 4)
		for i := range ids {
			wg.Go(func() {
				st, err := testApp.StartYpAsk(ctx, asker, shop.Code, app.DealIn{Body: "现在有位子吗", ClientID: "one"})
				if errs[i] = err; err == nil {
					ids[i] = st.ID
				}
			})
		}
		wg.Wait()
		for i := range ids {
			noErr(t, errs[i])
			if ids[i] != ids[0] {
				t.Fatalf("conversations: %v", ids)
			}
		}
		if n := countOf(t, `SELECT count(*) FROM deal_messages WHERE thread_id=$1 AND kind='text'`, ids[0]); n != 1 {
			t.Fatalf("said %d times", n)
		}
	}
}

// B52a-16: changed without its point it stays where it was, not where its
// keeper lives now. B52a-21: a language that is none is not kept.
func TestR13YpEditStaysPut(t *testing.T) {
	need(t)
	ctx := context.Background()
	c, far := ypCity(t), newMeetupCity(t)
	who := old(t)
	home := app.LatLng{c.p.lat + 0.01, c.p.lng + 0.02}
	mine := c.ypPerson(t, who, home, func(in *app.YpIn) { in.Lang = "xx-随便什么" })
	if n := countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND lang=''`, mine.PostID); n != 1 {
		t.Fatal("a language that is none is kept")
	}
	_, err := testApp.SaveAddress(ctx, who, 0, app.AddressInput{ContactName: "Ann", Phone: phoneOf(t, who), PlaceName: "Tower", PlaceAddress: "Far St 1",
		Lat: &far.p.lat, Lng: &far.p.lng, Unit: "3F", IsDefault: true})
	noErr(t, err)
	in := ypInOf(t, who, mine.Code)
	in.At, in.Tagline, in.Lang = nil, "周末也上门", "klingon"
	in.Hours = app.YpHours{Mode: "ask"}
	_, err = testApp.EditYp(ctx, who, mine.Code, in)
	noErr(t, err)
	var at app.LatLng
	var plaza int64
	var lang string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT e.lat, e.lng, e.plaza_id, p.lang FROM yp_entries e JOIN posts p ON p.id = e.post_id WHERE e.code=$1`,
		mine.Code).Scan(&at[0], &at[1], &plaza, &lang))
	if at != home || plaza != c.plaza || lang != "" {
		t.Fatalf("moved to %v, city %d (was %d), lang %q", at, plaza, c.plaza, lang)
	}
}

// B52a-19: a top category goes only when no entry has one of its own as
// another category either.
func TestR13YpCategoryDeleteExtras(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	names := map[string]string{"zh": "测试大类", "en": "Test"}
	top, err := testApp.SaveYpCategory(ctx, admin, 0, app.YpCategoryIn{Slug: wordOf("t", 8), Names: names, Mode: "open", Kinds: []string{"business"}})
	noErr(t, err)
	sub, err := testApp.SaveYpCategory(ctx, admin, 0, app.YpCategoryIn{Parent: top.Slug, Slug: wordOf("u", 8), Names: names, Mode: "open", Kinds: []string{"business"}})
	noErr(t, err)
	keeper := old(t)
	shop, err := c.ypShop(t, keeper, func(in *app.YpIn) { in.Extra = []string{sub.Slug} })
	noErr(t, err)
	if err := testApp.DeleteYpCategory(ctx, admin, top.ID); err == nil {
		t.Fatal("deleted while an entry is in it too")
	}
	in := ypInOf(t, keeper, shop.Code)
	in.Extra = nil
	_, err = testApp.EditYp(ctx, keeper, shop.Code, in)
	noErr(t, err)
	noErr(t, testApp.DeleteYpCategory(ctx, admin, sub.ID))
	noErr(t, testApp.DeleteYpCategory(ctx, admin, top.ID))
}

// B52a-20: folded by the platform though folded already, its keeper does
// not bring it back; let go it is what it was before.
func TestR13YpPlatformFold(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	yes, no := true, false
	who := old(t)
	shop, err := c.ypShop(t, who, func(in *app.YpIn) { in.Phones = []string{phoneOf(t, who)} })
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET status='folded', fold_why='stale' WHERE id=$1`, shop.ID)
	noErr(t, err)
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &yes, Note: "店已经换了招牌"}))
	if st, why := ypState(t, shop.Code); st != "folded" || why != "platform" {
		t.Fatalf("folded by the platform: %s %s", st, why)
	}
	if countOf(t, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND title='你的黄页暂时收起来了'`, who) != 1 {
		t.Fatal("its keeper is not told")
	}
	noErr(t, testApp.ConfirmYp(ctx, who, shop.Code))
	noErr(t, testApp.PauseYp(ctx, who, shop.Code, false))
	if st, why := ypState(t, shop.Code); st != "folded" || why != "platform" {
		t.Fatalf("its keeper brought it back: %s %s", st, why)
	}
	// said to be there meanwhile: out once the platform lets it go
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &no}))
	if st, _ := ypState(t, shop.Code); st != "live" {
		t.Fatalf("let go: %s", st)
	}
	// paused by its keeper: paused still
	noErr(t, testApp.PauseYp(ctx, who, shop.Code, true))
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &yes, Note: "再看看"}))
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &no}))
	if st, why := ypState(t, shop.Code); st != "paused" || why != "" {
		t.Fatalf("paused before, let go: %s %s", st, why)
	}
	// waiting on its keeper: waiting still
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET status='folded', fold_why='stale' WHERE id=$1`, shop.ID)
	noErr(t, err)
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &yes, Note: "第三次"}))
	noErr(t, testApp.AdminSetYp(ctx, admin, shop.ID, app.AdminYpIn{Fold: &no}))
	if st, why := ypState(t, shop.Code); st != "folded" || why != "stale" {
		t.Fatalf("stale before, let go: %s %s", st, why)
	}
}

// B52a-22, B52a-26: a word reserved since does not stop the keeper of an
// entry that has it; a name is not refused for a word made of the end of
// one of its words and the start of the next.
func TestR13YpReservedWords(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	word := wordOf("q", 9)
	bank, long := strings.ToUpper(wordOf("z", 3)), wordOf("casino", 11)
	who := old(t)
	shop, err := c.ypShop(t, who, func(in *app.YpIn) { in.Name = "老王 " + word + " 小馆" })
	noErr(t, err)
	ypRules(t, func(r *app.YpRules) {
		r.NewDay, r.AddsDay = 50, 50
		r.ReservedWords = append(slices.Clone(r.ReservedWords), word, bank, "大使馆", long)
	})
	in := ypInOf(t, who, shop.Code)
	in.Hours = app.YpHours{Mode: "ask"}
	_, err = testApp.EditYp(ctx, who, shop.Code, in)
	noErr(t, err)
	in.Name = "老李 " + word + " 小馆"
	if _, err := testApp.EditYp(ctx, who, shop.Code, in); ypCode(t, err) != "YP_RESERVED_NAME" {
		t.Fatalf("another name with it: %v", err)
	}
	// claimed and checked by the platform (HY51): it may
	yes := true
	noErr(t, testApp.AdminSetYp(ctx, adminActor(t), shop.ID, app.AdminYpIn{Verified: &yes}))
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET claimed_at=now() WHERE id=$1`, shop.ID)
	noErr(t, err)
	_, err = testApp.EditYp(ctx, who, shop.Code, in)
	noErr(t, err)

	lower := strings.ToLower(bank)
	for name, ok := range map[string]bool{
		"Clu" + lower[:1] + " " + lower[1:] + "rado KTV": true, // the word across two
		"Hotel " + lower + "yard":                        true, // in a word
		bank + " Makati":                                 false,
		"Mga " + lower + "s":                             false,
		"老王" + bank + "网点":                               false,
		bank + "网点":                                      false,
		"中国 大使 馆旁小卖部":                                    false, // characters stand anywhere
		"Online" + long:                                  false, // a long one stuck to another
		long + "world":                                   false,
	} {
		_, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Name = name })
		if ok {
			noErr(t, err)
		} else if err == nil || ypCode(t, err) != "YP_RESERVED_NAME" {
			t.Fatalf("%q (%s): %v", name, long, err)
		}
	}
}

// B52a-25 (HY55): deleted and listed again within a month is the same one:
// said so, and looked at first when they go on.
func TestR13YpListedAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	num, name := ypNumber(), "回头客面馆 "+wordOf("b", 5)
	list := func(who int64, notSame bool) (*app.SavedYp, error) {
		return c.ypShop(t, who, func(in *app.YpIn) { in.Name, in.Phones, in.NotSame = name, []string{num}, notSame })
	}
	shop, err := list(who, false)
	noErr(t, err)
	noErr(t, testApp.DeleteYp(ctx, who, shop.Code))
	_, err = list(who, false)
	if ypCode(t, err) != "YP_SAME" {
		t.Fatalf("listed again: %v", err)
	}
	same, err := testApp.YpSameOf(ctx, who, app.YpSameIn{Name: name, Phones: []string{num}, Country: c.p.cc})
	noErr(t, err)
	if len(same) != 1 || !same[0].Deleted || !same[0].Mine {
		t.Fatalf("the same: %+v", same)
	}
	again, err := list(who, true)
	noErr(t, err)
	if again.Status != "review" {
		t.Fatalf("the platform looks first: %+v", again)
	}
	noErr(t, testApp.DeleteYp(ctx, who, again.Code))
	// another lists it: what someone took down themselves is not theirs to know
	other, err := list(old(t), false)
	noErr(t, err)
	noErr(t, testApp.DeleteYp(ctx, ypKeeperOf(t, other.Code), other.Code))
	// a month after it is a new one
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET updated_at = now() - interval '31 days' WHERE phone_keys && $1`, []string{num})
	noErr(t, err)
	last, err := list(who, false)
	noErr(t, err)
	if last.Status != "live" {
		t.Fatalf("a month after: %+v", last)
	}
}

func ypKeeperOf(t *testing.T, code string) (who int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT customer_id FROM yp_entries WHERE code=$1`, code).Scan(&who))
	return who
}

// B52b-2: a store named with one character keeps its entry's name, and the
// directory's upkeep goes on for the others.
func TestR13YpOneCharacterStore(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	_, own := ypStore(t, c)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET name='燚', address='Jupiter St 88, Makati' WHERE id=$1`, c.s.branchID)
	noErr(t, err)
	late, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	ypFlagged(t, late.Code, 3)
	ypLate(t, late.Code)
	if st, why := ypState(t, late.Code); st != "folded" || why != "flags" {
		t.Fatalf("another's upkeep: %s %s", st, why)
	}
	got := storeYpOf(t, c.s.branchID, own.Code)
	if got == nil || got.Name != own.Name {
		t.Fatalf("its name: %+v", got)
	}
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE code=$1 AND address='Jupiter St 88, Makati'`, own.Code); n != 1 {
		t.Fatal("the rest of what the shop says is copied")
	}
	// a name again
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET name='燚 火锅' WHERE id=$1`, c.s.branchID)
	noErr(t, err)
	if got = storeYpOf(t, c.s.branchID, own.Code); got.Name != "燚 火锅" {
		t.Fatalf("named again: %+v", got.Name)
	}
}

// B52b-3, B52b-11, B52b-12, B52b-13: made one with a store's: what came
// along may be saved back, its post says what it says and nothing in
// another language is left, and all that waited on the platform about the
// other is over, those who asked told.
func TestR13YpStoreClaimsOne(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s := c.s
	_, own := ypStore(t, c)
	var phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone FROM branches WHERE id=$1`, s.branchID).Scan(&phone))
	adder, boss, mad := old(t), old(t), old(t)
	pics := []app.PostPhoto{ypPic(t, adder), ypPic(t, adder)}
	rec, err := c.ypShop(t, adder, func(in *app.YpIn) {
		in.Own, in.Phones, in.Photos = false, []string{phone}, pics
		in.Messengers = map[string]string{"whatsapp": phoneOf(t, mad), "wechat": "chuanwei99"}
	})
	noErr(t, err)
	_, err = testApp.AskYpClaim(ctx, boss, rec.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: ypNumber()})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO yp_number_complaints (entry_id, customer_id, phone) VALUES ($1, $2, $3)`, rec.ID, mad, phoneOf(t, mad))
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: old(t)}, app.ReportIn{Kind: "post", ID: rec.PostID, Reason: "scam"}))
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tr='{"en":{"h":"x","t":"old words"}}' WHERE id=$1`, own.PostID)
	noErr(t, err)

	_, err = testApp.ClaimYpForStore(ctx, s.branchID, s.staff.ID, own.BrandID, rec.Code)
	noErr(t, err)
	got := storeYpOf(t, s.branchID, own.Code)
	if len(got.Photos) != 2 || got.Messenger["wechat"] != "chuanwei99" || got.Messenger["whatsapp"] != "" {
		t.Fatalf("what came along: %+v", got)
	}
	var body, tr string
	var media []byte
	post := func() {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT body, tr::text, media FROM posts WHERE id=$1`, own.PostID).Scan(&body, &tr, &media))
	}
	post()
	if !strings.Contains(body, "正宗川味") || !strings.Contains(string(media), pics[0].URL) || tr != "{}" {
		t.Fatalf("its post: %q %s %s", body, media, tr)
	}
	if ypCount(messageKeys(t, boss), "yp.claim_store") != 1 {
		t.Fatalf("who waited to claim it: %v", messageKeys(t, boss))
	}
	for sql, what := range map[string]string{
		`SELECT count(*) FROM yp_claims WHERE entry_id=$1 AND status='pending'`:                                                                           "claims",
		`SELECT count(*) FROM yp_number_complaints WHERE entry_id=$1 AND status='open'`:                                                                   "numbers",
		`SELECT count(*) FROM yp_entries WHERE id=$1 AND status <> 'deleted'`:                                                                             "it",
		`SELECT count(*) FROM moderation_cases c JOIN yp_entries e ON e.post_id = c.target_id WHERE e.id=$1 AND c.target_kind='post' AND c.status='open'`: "cases",
	} {
		if n := countOf(t, sql, rec.ID); n != 0 {
			t.Fatalf("%s left open: %d", what, n)
		}
	}
	// its page saved as it was loaded, the words changed
	in := app.StoreYpIn{Category: got.Category, Tagline: got.Tagline, Intro: "全年无休", Photos: got.Photos, Messengers: got.Messenger, Langs: got.Langs, Lang: "zh"}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tr='{"en":{"h":"x","t":"closed on Mondays"}}' WHERE id=$1`, own.PostID)
	noErr(t, err)
	noErr(t, testApp.SetStoreYp(ctx, s.branchID, 0, own.Code, in))
	if post(); !strings.Contains(body, "全年无休") || tr != "{}" {
		t.Fatalf("its post after: %q %s", body, tr)
	}
	in.Photos = append(in.Photos, app.PostMedia{T: "image", URL: ypPic(t, old(t)).URL})
	if err := testApp.SetStoreYp(ctx, s.branchID, 0, own.Code, in); err == nil {
		t.Fatal("a stranger's picture used")
	}
}

// B52b-12: an extra entry the store deletes while the platform looks at it:
// the case goes, and its post is kept as long as any other deleted.
func TestR13YpStoreDeletes(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	_, own := ypStore(t, c)
	extra, err := testApp.CreateStoreYp(ctx, c.s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味宴会 " + wordOf("e", 4), Category: "catering"}, uniq("k"))
	noErr(t, err)
	asker := old(t)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: asker}, app.ReportIn{Kind: "post", ID: extra.PostID, Reason: "scam"}))
	noErr(t, testApp.DeleteStoreYp(ctx, c.s.branchID, 0, extra.Code))
	if n := countOf(t, `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, extra.PostID); n != 0 {
		t.Fatal("its case is left open")
	}
	if n := countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND status='deleted' AND gone_at <= now()`, extra.PostID); n != 1 {
		t.Fatal("kept longer than the others")
	}
}

// B52b-4, B52b-22: one the platform keeps, said to be wrong: an editor who
// checked or changed it takes the yellow bar down; folded by the platform
// it is said to be so when changed.
func TestR13YpPlatformKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	at := app.LatLng{c.p.lat + 0.005, c.p.lng}
	in := app.AdminYpEntryIn{Kind: "org", Category: "embassy", Name: "中国驻测试国使馆 " + wordOf("e", 4), Phones: []string{"+63 2 8231 1033"},
		PlaceMode: "shop", Address: "Roxas Blvd 2330", At: &at, Hours: app.YpHours{Mode: "24h"}, Langs: []string{"zh"}}
	saved, err := testApp.AdminCreateYp(ctx, admin, in)
	noErr(t, err)
	clean := func(what string) {
		t.Helper()
		if n := countOf(t, `SELECT count(*) FROM yp_entries e WHERE id=$1 AND status='live' AND flag_until IS NULL AND flag_reason=''
			AND NOT EXISTS (SELECT 1 FROM yp_flags f WHERE f.entry_id = e.id AND f.status='open')`, saved.ID); n != 1 {
			st, why := ypState(t, saved.Code)
			t.Fatalf("%s: %s %s", what, st, why)
		}
	}
	ypFlagged(t, saved.Code, 3)
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE id=$1 AND flag_until > now()`, saved.ID); n != 1 {
		t.Fatal("no yellow bar")
	}
	noErr(t, testApp.AdminConfirmYp(ctx, admin, saved.ID))
	clean("checked")
	ypSweep(t)
	clean("the sweep after")
	ypFlagged(t, saved.Code, 3)
	ypLate(t, saved.Code)
	if st, why := ypState(t, saved.Code); st != "folded" || why != "flags" {
		t.Fatalf("nobody answered: %s %s", st, why)
	}
	in.Tagline = "电话换过了"
	out, err := testApp.AdminEditYp(ctx, admin, saved.ID, in)
	noErr(t, err)
	if out.Status != "live" {
		t.Fatalf("changed: %+v", out)
	}
	clean("changed")
	yes := true
	noErr(t, testApp.AdminSetYp(ctx, admin, saved.ID, app.AdminYpIn{Fold: &yes, Note: "搬家中"}))
	out, err = testApp.AdminEditYp(ctx, admin, saved.ID, in)
	noErr(t, err)
	if out.Status != "folded" {
		t.Fatalf("folded by the platform, said to be %s", out.Status)
	}
}

// B52b-5: folded when the yellow bar's days ran out and brought back, by its
// keeper or by the platform, it stays out.
func TestR13YpBackStaysOut(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	shop, err := c.ypShop(t, who, func(in *app.YpIn) { in.Phones = []string{phoneOf(t, who)} })
	noErr(t, err)
	no := false
	for i, back := range []func() error{
		func() error { return testApp.PauseYp(ctx, who, shop.Code, false) },
		func() error { return testApp.AdminSetYp(ctx, adminActor(t), shop.ID, app.AdminYpIn{Fold: &no}) },
	} {
		ypFlagged(t, shop.Code, 3)
		ypLate(t, shop.Code)
		if st, why := ypState(t, shop.Code); st != "folded" || why != "flags" {
			t.Fatalf("%d folded: %s %s", i, st, why)
		}
		noErr(t, back())
		ypSweep(t)
		if st, _ := ypState(t, shop.Code); st != "live" {
			t.Fatalf("%d folded again", i)
		}
		if n := ypCount(messageKeys(t, who), "yp.flag_folded"); n != i+1 {
			t.Fatalf("told %d times", n)
		}
	}
}

// B52b-7: the owner takes the code while a store claims the same entry, and
// two stores claim one at once: one has it.
func TestR13YpClaimedAtOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s, o := c.s, c.stores[1]
	_, own := ypStore(t, c)
	var phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone FROM branches WHERE id=$1`, s.branchID).Scan(&phone))
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET business_type='full', phone=$2, name=$3 WHERE id=$1`, o.branchID, phone, "川味二店 "+wordOf("s", 4))
	noErr(t, err)
	page, err := testApp.StoreYps(ctx, o.branchID)
	noErr(t, err)
	second := page.Entries[0]

	// held by what comes first; both wait on the entry's row, then go one after the other
	race := func(code string, first, then func() error) (error, error) {
		t.Helper()
		tx, err := testApp.DB.Begin(ctx)
		noErr(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		_, err = tx.Exec(ctx, `SELECT 1 FROM yp_entries WHERE code=$1 FOR UPDATE`, code)
		noErr(t, err)
		a, b := make(chan error, 1), make(chan error, 1)
		go func() { a <- first() }()
		time.Sleep(300 * time.Millisecond)
		go func() { b <- then() }()
		time.Sleep(300 * time.Millisecond)
		noErr(t, tx.Rollback(ctx))
		return <-a, <-b
	}
	tip := func() *app.SavedYp {
		t.Helper()
		out, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own, in.Phones = false, []string{phone} })
		noErr(t, err)
		return out
	}
	forStore := func(s *store, e *app.StoreYp, code string) func() error {
		return func() error {
			_, err := testApp.ClaimYpForStore(ctx, s.branchID, s.staff.ID, e.BrandID, code)
			return err
		}
	}

	rec, boss := tip(), old(t)
	dev := ypDev(t)(testApp.YpClaimCode(ctx, boss, rec.Code, 0, ""))
	ea, eb := race(rec.Code, func() error {
		_, err := testApp.ClaimYp(ctx, boss, rec.Code, app.YpClaimIn{Role: "owner", Code: dev})
		return err
	}, forStore(s, own, rec.Code))
	if (ea == nil) == (eb == nil) {
		t.Fatalf("its owner %v, the store %v", ea, eb)
	}
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE id=$1 AND (customer_id IS NOT NULL) = (status='live') AND (merged_into IS NOT NULL) = (status='deleted')`,
		rec.ID); n != 1 {
		t.Fatal("claimed by its owner and gone")
	}

	rec = tip()
	ea, eb = race(rec.Code, forStore(s, own, rec.Code), forStore(o, second, rec.Code))
	if (ea == nil) == (eb == nil) {
		t.Fatalf("two stores: %v, %v", ea, eb)
	}
	if n := countOf(t, `SELECT count(*) FROM customer_messages WHERE msg_key='yp.claimed' AND customer_id=(SELECT added_by FROM yp_entries WHERE id=$1)`, rec.ID); n != 1 {
		t.Fatalf("thanked %d times", n)
	}
}

// B52b-8: the number on the store's menu counts what its page has to answer.
func TestR13YpStoreBadge(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	_, own := ypStore(t, c)
	badge := func(want int, when string) {
		t.Helper()
		n, err := testApp.StoreYpBadge(ctx, c.s.branchID)
		noErr(t, err)
		if n != want {
			t.Fatalf("%s: %d", when, n)
		}
	}
	badge(0, "nothing said")
	ypFlagged(t, own.Code, 1)
	badge(0, "one said it does not answer: its page shows nothing")
	ypFlagged(t, own.Code, 2)
	badge(1, "the yellow bar")
	noErr(t, testApp.ConfirmStoreYp(ctx, c.s.branchID, 0, own.Code))
	badge(0, "answered")
	noErr(t, testApp.FlagYp(ctx, old(t), own.Code, app.YpFlagIn{Reason: "wrong_address", Note: "搬到对面了", Address: "Jupiter St 3, Makati"}))
	badge(1, "a better address")
}

// B52b-9: an appeal of one its keeper deleted meanwhile is not agreed to,
// and the platform sees it is gone. B52b-19: who asked with photos and then
// took the code is not told that another has it.
func TestR13YpClaimsOver(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	taker, owner := old(t), old(t)
	shop, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	rival := old(t)
	for _, who := range []int64{taker, rival} {
		_, err = testApp.AskYpClaim(ctx, who, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: ypNumber()})
		noErr(t, err)
	}
	ypClaimed(t, taker, shop.Code)
	if ypCount(messageKeys(t, taker), "yp.claim_gone") != 0 || ypCount(messageKeys(t, rival), "yp.claim_gone") != 1 {
		t.Fatalf("told: %v %v", messageKeys(t, taker), messageKeys(t, rival))
	}
	id, err := testApp.AskYpClaim(ctx, owner, shop.Code, app.YpClaimAsk{Kind: "appeal", Role: "owner"})
	noErr(t, err)
	noErr(t, testApp.DeleteYp(ctx, taker, shop.Code))
	claims, err := testApp.AdminYpClaims(ctx, "")
	noErr(t, err)
	if i := slices.IndexFunc(claims, func(x app.AdminYpClaim) bool { return x.ID == id }); i >= 0 && claims[i].State != "deleted" {
		t.Fatalf("the platform is not told: %+v", claims[i])
	}
	if err := testApp.DecideYpClaim(ctx, admin, id, true, ""); err == nil {
		t.Fatal("given one that is deleted")
	}
	if ypCount(messageKeys(t, owner), "yp.claim_ok") != 0 || ypCount(messageKeys(t, taker), "yp.claim_moved") != 0 {
		t.Fatalf("told: %v %v", messageKeys(t, owner), messageKeys(t, taker))
	}
}

// B52b-10: the brand's own entry takes no category an extra one has.
func TestR13YpStoreCategories(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	_, own := ypStore(t, c)
	name := "川味宴会 " + wordOf("e", 4)
	extra, err := testApp.CreateStoreYp(ctx, c.s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: name, Category: "catering"}, uniq("k"))
	noErr(t, err)
	if err := testApp.SetStoreYp(ctx, c.s.branchID, 0, own.Code, app.StoreYpIn{Category: "catering"}); ypCode(t, err) != "YP_STORE_SAME_CATEGORY" {
		t.Fatalf("the same category twice: %v", err)
	}
	noErr(t, testApp.SetStoreYp(ctx, c.s.branchID, 0, own.Code, app.StoreYpIn{Category: "chinese-restaurant", Tagline: "堂食外卖"}))
	noErr(t, testApp.SetStoreYp(ctx, c.s.branchID, 0, extra.Code, app.StoreYpIn{Name: name, Category: "catering", Tagline: "十桌起"}))
}

// B52b-14, B52b-21: a store that moved while the second half failed is moved
// on the next round, its city and its area too; an extra entry has the
// area of the first where the shop says none.
func TestR13YpStoreMoves(t *testing.T) {
	need(t)
	ctx := context.Background()
	c, far := ypCity(t), newMeetupCity(t)
	s := c.s
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET district='' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, own := ypStore(t, c)
	extra, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味宴会 " + wordOf("e", 4), Category: "catering"}, uniq("k"))
	noErr(t, err)
	if n := countOf(t, `SELECT count(DISTINCT area) FROM yp_entries WHERE branch_id=$1 AND area <> ''`, s.branchID); n != 1 {
		t.Fatalf("areas: %d", n)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET country_code=$2, city=$3, lat=$4, lng=$5 WHERE id=$1`, s.branchID, far.p.cc, far.p.city, far.p.lat, far.p.lng)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `CREATE OR REPLACE FUNCTION b6_boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'boom'; END $$;
		CREATE OR REPLACE TRIGGER b6_boom BEFORE UPDATE OF plaza_id ON posts FOR EACH ROW EXECUTE FUNCTION b6_boom()`)
	noErr(t, err)
	calm := func() {
		_, err := testApp.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS b6_boom ON posts; DROP FUNCTION IF EXISTS b6_boom()`)
		noErr(t, err)
	}
	t.Cleanup(calm)
	if _, err := testApp.SweepYp(ctx); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("it did not fail: %v", err)
	}
	calm()
	ypSweep(t)
	for _, code := range []string{own.Code, extra.Code} {
		if n := countOf(t, `SELECT count(*) FROM yp_entries e JOIN posts p ON p.id = e.post_id WHERE e.code=$1 AND e.plaza_id=$2 AND p.plaza_id=$2
			AND abs(e.lat - $3) < 1e-6 AND abs(p.lat - $3) < 1e-6`, code, far.plaza, far.p.lat); n != 1 {
			t.Fatalf("%s stayed in its old city", code)
		}
	}
	// the shop says no city: the area found there, not the old one's
	was := countOf(t, `SELECT count(*) FROM yp_entries WHERE code=$1 AND area=$2`, own.Code, far.p.city)
	if was != 1 {
		t.Fatal("its area")
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET city='', province='', country_code=$2, lat=$3, lng=$4 WHERE id=$1`, s.branchID, c.p.cc, c.p.lat, c.p.lng)
	noErr(t, err)
	ypSweep(t)
	if n := countOf(t, `SELECT count(*) FROM yp_entries WHERE branch_id=$1 AND area=$2`, s.branchID, far.p.city); n != 0 {
		t.Fatal("still said to be in the area it left")
	}
}

// B52b-16, B52b-17: a store that only lists homes is in the search
// engines; a city's page counts what its list has, one in the circles of
// two cities in both.
func TestR13YpSEOCounts(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	c := ypCity(t)
	cc := strings.ToLower(c.p.cc)
	_, own := ypStore(t, c)
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET opened_at=NULL, service_modes='{homes}' WHERE id=$1`, c.s.branchID)
	noErr(t, err)
	ypSweep(t)
	h := pageAt(t, a, "/directory/"+own.Code)
	if h.Status != 200 || h.Robots != "" || strings.Contains(h.Body, "在线点单") || !strings.Contains(h.Body, "看房源") {
		t.Fatalf("a store of homes: %d %q %s", h.Status, h.Robots, h.Body)
	}
	if card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, own.Code); card == nil || !card.Homes || card.Hire {
		t.Fatalf("its card: %+v", card)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET opened_at=now(), service_modes='{delivery,pickup,dine_in}' WHERE id=$1`, c.s.branchID)
	noErr(t, err)

	// another city 40 km off, both circles 100 km
	next := plazaPlace{cc: c.p.cc, city: uniq("City"), lat: c.p.lat + 0.36, lng: c.p.lng}
	var first *store
	for i := range 3 {
		s := newStore(t, false)
		next.in(t, s, 0.001*float64(i))
		if first == nil {
			first = s
		}
	}
	_, slug := citySlug(t, c.s)
	nextID, nextSlug := citySlug(t, first)
	if nextID == c.plaza {
		t.Fatal("one city")
	}
	var codes []string
	for range 3 {
		m, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Category, in.Name = "movers", "搬得快 "+wordOf("m", 5) })
		noErr(t, err)
		codes = append(codes, m.Code)
	}
	for _, city := range []string{slug, nextSlug} {
		page := "/directory/" + cc + "/" + city
		h := pageAt(t, a, page+"/movers")
		n := 0
		for _, code := range codes {
			if strings.Contains(h.Body, `href="/directory/`+code+`"`) {
				n++
			}
		}
		if n != 3 || h.Robots != "" || !strings.Contains(h.Body, "3 条") {
			t.Fatalf("%s lists %d: %q %s", city, n, h.Robots, h.Body)
		}
		if h = pageAt(t, a, page); !strings.Contains(h.Body, `href="`+page+`/movers"`) {
			t.Fatalf("%s has no 搬家: %s", city, h.Body)
		}
	}
}

// B52b-20, B52b-23: a number new to the list says it was checked in the
// audit; the ones due for a look come first.
func TestR13YpHotlines(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := ypCity(t)
	var ids []int64
	for i, n := range []string{"911", "117", "8888"} {
		h, err := testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, Names: map[string]string{"zh": "报警 " + n, "en": "Police " + n}, Phone: n, Sort: i})
		noErr(t, err)
		ids = append(ids, h.ID)
		var d []byte
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT detail FROM admin_audit_logs WHERE action='yp.hotline' AND target_id=$1 ORDER BY id DESC LIMIT 1`, h.ID).Scan(&d))
		var detail map[string]any
		noErr(t, json.Unmarshal(d, &detail))
		if detail["checked"] != true {
			t.Fatalf("its audit: %s", d)
		}
	}
	_, err := testApp.DB.Exec(ctx, `UPDATE yp_hotlines SET checked_at = current_date - 120 WHERE id=$1`, ids[2])
	noErr(t, err)
	list, err := testApp.AdminYpHotlines(ctx, c.p.cc)
	noErr(t, err)
	if len(list) != 3 || list[0].ID != ids[2] || !list[0].Due || list[1].ID != ids[0] {
		t.Fatalf("the due first: %s", toJSON(t, list))
	}
}

// B52b-24: a category the platform took from businesses since is passed by
// for a store that opens.
func TestR13YpStoreMapPassedBy(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	cats, err := testApp.YpCategoriesAll(ctx)
	noErr(t, err)
	names := map[string]string{"zh": "测试小类", "en": "Test"}
	in := app.YpCategoryIn{Parent: cats[0].Slug, Slug: wordOf("t", 8), Names: names, Mode: "open", Kinds: []string{"business"}}
	cat, err := testApp.SaveYpCategory(ctx, admin, 0, in)
	noErr(t, err)
	var was string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT c.slug FROM yp_store_map m JOIN yp_categories c ON c.id = m.category_id WHERE m.source='type:full'`).Scan(&was))
	noErr(t, testApp.SetYpStoreMap(ctx, admin, "type:full", in.Slug))
	t.Cleanup(func() { noErr(t, testApp.SetYpStoreMap(context.Background(), admin, "type:full", was)) })
	in.Mode = "platform"
	_, err = testApp.SaveYpCategory(ctx, admin, cat.ID, in)
	noErr(t, err)
	_, own := ypStore(t, c)
	if own.Category == in.Slug {
		t.Fatal("listed where only the platform lists")
	}
	noErr(t, testApp.SetStoreYp(ctx, c.s.branchID, 0, own.Code, app.StoreYpIn{Category: own.Category, Tagline: "能改"}))
}
