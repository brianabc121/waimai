package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 黄页第二批② (docs/YELLOW_PAGES_DESIGN.md §22.4): 报错 and the yellow bar,
// 还在营业吗 every half year, claims with a code or through the platform,
// a private number hidden at once.

func ypState(t *testing.T, code string) (status, why string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, fold_why FROM yp_entries WHERE code=$1`, code).Scan(&status, &why))
	return status, why
}

func ypCount(keys []string, k string) int {
	n := 0
	for _, x := range keys {
		if x == k {
			n++
		}
	}
	return n
}

// ypDev is a code texted for the directory, or skips where codes are not echoed.
func ypDev(t *testing.T) func(string, error) string {
	return func(dev string, err error) string {
		t.Helper()
		noErr(t, err)
		if dev == "" {
			t.Skip("codes are not echoed here")
		}
		return dev
	}
}

// Three people saying it no longer answers hang the yellow bar, its keeper
// is told; 还在营业 takes it down. A better address or hours its keeper
// takes in with one tap or sets aside. Not answered in its days: folded,
// and 还在营业 brings it back (HY33, HY49).
func TestYpFlagBar(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner := old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	q := app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}
	if err := testApp.FlagYp(ctx, owner, shop.Code, app.YpFlagIn{Reason: "closed"}); ypCode(t, err) != "YP_OWN_FLAG" {
		t.Fatalf("its keeper: %v", err)
	}
	if err := testApp.FlagYp(ctx, old(t), shop.Code, app.YpFlagIn{Reason: "other"}); err == nil {
		t.Fatal("其他 says what")
	}
	if err := testApp.FlagYp(ctx, old(t), shop.Code, app.YpFlagIn{Reason: "rude"}); err == nil {
		t.Fatal("no such reason")
	}
	a1, a2, a3 := old(t), old(t), old(t)
	noErr(t, testApp.FlagYp(ctx, a1, shop.Code, app.YpFlagIn{Reason: "closed"}))
	if err := testApp.FlagYp(ctx, a1, shop.Code, app.YpFlagIn{Reason: "closed"}); ypCode(t, err) != "YP_FLAGGED" {
		t.Fatalf("once in 30 days: %v", err)
	}
	noErr(t, testApp.FlagYp(ctx, a2, shop.Code, app.YpFlagIn{Reason: "closed"}))
	if card := ypListed(t, q, shop.Code); card == nil || card.Flag != "" {
		t.Fatalf("two are not enough: %+v", card)
	}
	noErr(t, testApp.FlagYp(ctx, a3, shop.Code, app.YpFlagIn{Reason: "closed"}))
	if card := ypListed(t, q, shop.Code); card == nil || card.Flag != "closed" {
		t.Fatalf("the yellow bar: %+v", card)
	}
	if ypCount(messageKeys(t, owner), "yp.flag_bar") != 1 {
		t.Fatalf("its keeper is told: %v", messageKeys(t, owner))
	}
	flags, err := testApp.YpFlagsOf(ctx, owner, shop.Code)
	noErr(t, err)
	if flags.Bar != "closed" || flags.BarUntil == nil || time.Until(*flags.BarUntil) < 6*24*time.Hour || len(flags.BarDays) == 0 || len(flags.Open) != 0 {
		t.Fatalf("its keeper's view: %+v", flags)
	}
	if _, err := testApp.YpFlagsOf(ctx, a1, shop.Code); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("not theirs: %v", err)
	}
	// a better address and better hours: told once a day; taken in or set aside
	hours := app.YpHours{Mode: "week", Days: [][][2]string{{}, {{"10:00", "21:00"}}, {{"10:00", "21:00"}}, {{"10:00", "21:00"}}, {{"10:00", "21:00"}}, {{"10:00", "22:00"}}, {{"10:00", "22:00"}}}}
	noErr(t, testApp.FlagYp(ctx, a1, shop.Code, app.YpFlagIn{Reason: "wrong_hours", Note: "周日不开", Hours: &hours}))
	noErr(t, testApp.FlagYp(ctx, a2, shop.Code, app.YpFlagIn{Reason: "wrong_address", Address: "Jupiter St 14, Makati"}))
	if ypCount(messageKeys(t, owner), "yp.flag_note") != 1 {
		t.Fatalf("told once a day: %v", messageKeys(t, owner))
	}
	flags, err = testApp.YpFlagsOf(ctx, owner, shop.Code)
	noErr(t, err)
	var hoursFlag, addrFlag int64
	for _, f := range flags.Open {
		switch {
		case f.Reason == "wrong_hours" && f.Fix != nil && f.Fix.Hours != nil && f.Note == "周日不开":
			hoursFlag = f.ID
		case f.Reason == "wrong_address" && f.Fix != nil && f.Fix.Address == "Jupiter St 14, Makati":
			addrFlag = f.ID
		}
	}
	if hoursFlag == 0 || addrFlag == 0 || len(flags.Open) != 2 {
		t.Fatalf("what they said: %+v", flags.Open)
	}
	noErr(t, testApp.SettleYpFlag(ctx, owner, shop.Code, hoursFlag, true))
	page, err := testApp.YpByCode(ctx, a1, shop.Code, "zh", nil)
	noErr(t, err)
	if page.Hours.Mode != "week" || len(page.Hours.Days[0]) != 0 {
		t.Fatalf("its hours taken in: %+v", page.Hours)
	}
	noErr(t, testApp.SettleYpFlag(ctx, owner, shop.Code, addrFlag, false))
	if err := testApp.SettleYpFlag(ctx, owner, shop.Code, addrFlag, true); ypCode(t, err) != "YP_FLAG_NOT_FOUND" {
		t.Fatalf("set aside already: %v", err)
	}
	if page.Address != "Jupiter St 12, Makati" {
		t.Fatalf("its address kept: %q", page.Address)
	}
	// still open: the bar comes down
	noErr(t, testApp.ConfirmYp(ctx, owner, shop.Code))
	if card := ypListed(t, q, shop.Code); card == nil || card.Flag != "" {
		t.Fatalf("the bar is down: %+v", card)
	}
	flags, err = testApp.YpFlagsOf(ctx, owner, shop.Code)
	noErr(t, err)
	if flags.Bar != "" || len(flags.Open) != 0 {
		t.Fatalf("nothing left: %+v", flags)
	}
	// again, and not answered in its days: folded, told, and back with one tap
	for range 3 {
		noErr(t, testApp.FlagYp(ctx, old(t), shop.Code, app.YpFlagIn{Reason: "dead_number"}))
	}
	if card := ypListed(t, q, shop.Code); card == nil || card.Flag != "dead_number" {
		t.Fatalf("the bar again: %+v", card)
	}
	list, err := testApp.AdminYps(ctx, "flagged", shop.Code, "", 0)
	noErr(t, err)
	if len(list.Entries) != 1 || list.Entries[0].FlagUntil == nil || list.Entries[0].FlagCounts["dead_number"] != 3 || list.Flagged == 0 {
		t.Fatalf("报错多的: %+v", list)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET flag_until = now() - interval '1 minute' WHERE code=$1`, shop.Code)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	if st, why := ypState(t, shop.Code); st != "folded" || why != "flags" {
		t.Fatalf("folded: %s %s", st, why)
	}
	if ypListed(t, q, shop.Code) != nil || ypCount(messageKeys(t, owner), "yp.flag_folded") != 1 {
		t.Fatalf("folded and told: %v", messageKeys(t, owner))
	}
	noErr(t, testApp.ConfirmYp(ctx, owner, shop.Code))
	if st, _ := ypState(t, shop.Code); st != "live" || ypListed(t, q, shop.Code) == nil {
		t.Fatalf("back: %s", st)
	}
}

// Every half year its keeper is asked once; not answered for long it is
// folded, and 还在营业 brings it back. A person's entry takes a code to its
// number again (HY33, HY35, HY36).
func TestYpStillThere(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner := old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET confirmed_at = now() - interval '181 days' WHERE code=$1`, shop.Code)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	if n := ypCount(messageKeys(t, owner), "yp.ask"); n != 1 {
		t.Fatalf("asked once: %d", n)
	}
	mine, err := testApp.MyYp(ctx, owner, "")
	noErr(t, err)
	if len(mine.Entries) != 1 || !mine.Entries[0].Ask {
		t.Fatalf("还在营业吗 in my directory: %+v", mine.Entries)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET confirmed_at = now() - interval '271 days' WHERE code=$1`, shop.Code)
	noErr(t, err)
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	if st, why := ypState(t, shop.Code); st != "folded" || why != "stale" || ypCount(messageKeys(t, owner), "yp.stale_folded") != 1 {
		t.Fatalf("folded for not answering: %s %s %v", st, why, messageKeys(t, owner))
	}
	noErr(t, testApp.ConfirmYp(ctx, owner, shop.Code))
	if st, _ := ypState(t, shop.Code); st != "live" {
		t.Fatalf("back: %s", st)
	}
	mine, err = testApp.MyYp(ctx, owner, "")
	noErr(t, err)
	if mine.Entries[0].Ask || time.Since(mine.Entries[0].Confirmed) > time.Minute {
		t.Fatalf("the half year starts again: %+v", mine.Entries[0])
	}
	// a person's: a code to its number again, unless it is the one they sign in with
	who := old(t)
	num := ypNumber()
	home := app.LatLng{c.p.lat, c.p.lng + 0.02}
	in := app.YpIn{Kind: "person", Own: true, Category: "aircon", Name: "阿明空调 " + wordOf("a", 4), Intro: "上门清洗挂机柜机", PlaceMode: "visit",
		At: &home, VisitKm: 5, Phones: []string{num}, Hours: app.YpHours{Mode: "24h"}, NotesOK: true, NotSame: true}
	dev := ypDev(t)(testApp.YpPhoneCode(ctx, who, num, "PH", ""))
	_, err = testApp.YpPhoneCheck(ctx, who, num, "PH", dev)
	noErr(t, err)
	person, err := testApp.CreateYp(ctx, who, in, uniq("yp"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_phone_checks SET checked_at = now() - interval '2 days' WHERE customer_id=$1`, who)
	noErr(t, err)
	if err := testApp.ConfirmYp(ctx, who, person.Code); ypCode(t, err) != "YP_PHONE_UNCHECKED" {
		t.Fatalf("a code again: %v", err)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, num)
	noErr(t, err)
	dev = ypDev(t)(testApp.YpPhoneCode(ctx, who, num, "PH", ""))
	_, err = testApp.YpPhoneCheck(ctx, who, num, "PH", dev)
	noErr(t, err)
	noErr(t, testApp.ConfirmYp(ctx, who, person.Code))
	in.Name, in.Category, in.Phones = "阿明修电脑 "+wordOf("p", 4), "appliance-repair", []string{phoneOf(t, who)}
	signIn, err := testApp.CreateYp(ctx, who, in, uniq("yp"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_phone_checks SET checked_at = now() - interval '2 days' WHERE customer_id=$1`, who)
	noErr(t, err)
	noErr(t, testApp.ConfirmYp(ctx, who, signIn.Code))
}

// One listed by someone else is claimed by its owner with the code texted
// to its number: theirs now, the one who listed it thanked. One claimed by
// someone else is appealed; the platform moves it (HY39, HY43).
func TestYpClaimByCode(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	adder := old(t)
	num := ypNumber()
	shop, err := c.ypShop(t, adder, func(in *app.YpIn) { in.Own, in.Phones = false, []string{num} })
	noErr(t, err)
	boss := old(t)
	page, err := testApp.YpByCode(ctx, boss, shop.Code, "zh", nil)
	noErr(t, err)
	if !page.Claim || len(page.Masked) != 1 || !page.Masked[0].Texts || page.Masked[0].Masked == num || page.Appeal {
		t.Fatalf("to claim: %+v %+v", page.Claim, page.Masked)
	}
	if mine, err := testApp.YpByCode(ctx, adder, shop.Code, "zh", nil); err != nil || mine.Claim || mine.Masked != nil {
		t.Fatalf("the one who listed it claims nothing: %+v %v", mine, err)
	}
	if _, err := testApp.ClaimYp(ctx, boss, shop.Code, app.YpClaimIn{Role: "chef", Code: "123456"}); err == nil {
		t.Fatal("老板 or 店长")
	}
	dev := ypDev(t)(testApp.YpClaimCode(ctx, boss, shop.Code, 0, ""))
	if _, err := testApp.ClaimYp(ctx, boss, shop.Code, app.YpClaimIn{Role: "owner", Code: "000000x"}); ypCode(t, err) != "OTP_INVALID" {
		t.Fatalf("a wrong code: %v", err)
	}
	got, err := testApp.ClaimYp(ctx, boss, shop.Code, app.YpClaimIn{Role: "owner", Code: dev})
	noErr(t, err)
	if got.Code != shop.Code {
		t.Fatalf("claimed: %+v", got)
	}
	mine, err := testApp.YpByCode(ctx, boss, shop.Code, "zh", nil)
	noErr(t, err)
	if mine.Mine == nil || mine.Numbers == nil || len(mine.Numbers.Phones) != 1 {
		t.Fatalf("theirs to keep: %+v", mine)
	}
	card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, shop.Code)
	if card == nil || card.Unclaimed || !slices.Contains(card.Marks, "phone") {
		t.Fatalf("认领了, the number checked: %+v", card)
	}
	if ypCount(messageKeys(t, adder), "yp.claimed") != 1 {
		t.Fatalf("the one who listed it is thanked: %v", messageKeys(t, adder))
	}
	if _, err := testApp.YpFlagsOf(ctx, adder, shop.Code); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("no longer theirs: %v", err)
	}
	if _, err := testApp.YpClaimCode(ctx, old(t), shop.Code, 0, ""); ypCode(t, err) != "YP_NOT_CLAIMABLE" {
		t.Fatalf("claimed already: %v", err)
	}
	// someone says it is theirs
	rival := old(t)
	page, err = testApp.YpByCode(ctx, rival, shop.Code, "zh", nil)
	noErr(t, err)
	if page.Claim || !page.Appeal || len(page.Masked) != 1 {
		t.Fatalf("appeal: %+v", page)
	}
	id, err := testApp.AskYpClaim(ctx, rival, shop.Code, app.YpClaimAsk{Kind: "appeal", Role: "owner", Note: "营业执照发给客服了"})
	noErr(t, err)
	if _, err := testApp.AskYpClaim(ctx, rival, shop.Code, app.YpClaimAsk{Kind: "appeal", Role: "owner"}); ypCode(t, err) != "YP_CLAIM_PENDING" {
		t.Fatalf("once: %v", err)
	}
	if _, err := testApp.AskYpClaim(ctx, boss, shop.Code, app.YpClaimAsk{Kind: "appeal", Role: "owner"}); ypCode(t, err) != "YP_NOT_CLAIMABLE" {
		t.Fatalf("its keeper appeals nothing: %v", err)
	}
	page, err = testApp.YpByCode(ctx, rival, shop.Code, "zh", nil)
	noErr(t, err)
	if page.Asked != "appeal" {
		t.Fatalf("waiting: %+v", page.Asked)
	}
	claims, err := testApp.AdminYpClaims(ctx, "")
	noErr(t, err)
	var seen *app.AdminYpClaim
	for i := range claims {
		if claims[i].ID == id {
			seen = &claims[i]
		}
	}
	if seen == nil || seen.Kind != "appeal" || seen.Who == nil || seen.Keeper == nil || seen.Note != "营业执照发给客服了" {
		t.Fatalf("认领申请: %+v", seen)
	}
	if err := testApp.DecideYpClaim(ctx, admin, id, false, ""); err == nil {
		t.Fatal("refused says why")
	}
	noErr(t, testApp.DecideYpClaim(ctx, admin, id, true, ""))
	if err := testApp.DecideYpClaim(ctx, admin, id, true, ""); ypCode(t, err) != "YP_CLAIM_NOT_FOUND" {
		t.Fatalf("decided: %v", err)
	}
	if mine, err := testApp.YpByCode(ctx, rival, shop.Code, "zh", nil); err != nil || mine.Mine == nil {
		t.Fatalf("theirs now: %+v %v", mine, err)
	}
	if ypCount(messageKeys(t, rival), "yp.claim_ok") != 1 || ypCount(messageKeys(t, boss), "yp.claim_moved") != 1 {
		t.Fatalf("both told: %v %v", messageKeys(t, rival), messageKeys(t, boss))
	}
}

// A number that takes no texts: its owner asks the platform with photos
// (sent to 平台客服) and the number it has now; agreed, theirs, the others
// waiting told; refused, told why (HY40).
func TestYpClaimPhotos(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	adder := old(t)
	shop, err := c.ypShop(t, adder, func(in *app.YpIn) { in.Own, in.Phones = false, []string{"+6328" + ypNumber()[6:]} })
	noErr(t, err)
	p1, p2, p3 := old(t), old(t), old(t)
	page, err := testApp.YpByCode(ctx, p1, shop.Code, "zh", nil)
	noErr(t, err)
	if !page.Claim || len(page.Masked) != 1 || page.Masked[0].Texts {
		t.Fatalf("a landline: %+v", page.Masked)
	}
	if _, err := testApp.YpClaimCode(ctx, p1, shop.Code, 0, ""); ypCode(t, err) != "YP_NO_TEXTS" {
		t.Fatalf("no texts: %v", err)
	}
	if _, err := testApp.AskYpClaim(ctx, p1, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner"}); err == nil {
		t.Fatal("the number it has now")
	}
	now := ypNumber()
	id1, err := testApp.AskYpClaim(ctx, p1, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: now, Note: "门头照片发给客服了"})
	noErr(t, err)
	id2, err := testApp.AskYpClaim(ctx, p2, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "manager", Phone: ypNumber()})
	noErr(t, err)
	id3, err := testApp.AskYpClaim(ctx, p3, shop.Code, app.YpClaimAsk{Kind: "photos", Role: "owner", Phone: ypNumber()})
	noErr(t, err)
	noErr(t, testApp.DecideYpClaim(ctx, admin, id3, false, "照片看不出是这家店"))
	if ypCount(messageKeys(t, p3), "yp.claim_no") != 1 {
		t.Fatalf("told why: %v", messageKeys(t, p3))
	}
	list, err := testApp.AdminYps(ctx, "", shop.Code, "", 0)
	noErr(t, err)
	if list.Claims < 2 {
		t.Fatalf("认领申请 counted: %+v", list)
	}
	noErr(t, testApp.DecideYpClaim(ctx, admin, id1, true, ""))
	mine, err := testApp.YpByCode(ctx, p1, shop.Code, "zh", nil)
	noErr(t, err)
	if mine.Mine == nil || mine.Numbers == nil || len(mine.Numbers.Phones) != 1 || mine.Numbers.Phones[0] != now {
		t.Fatalf("theirs, with the number now: %+v", mine.Numbers)
	}
	if ypCount(messageKeys(t, p1), "yp.claim_ok") != 1 || ypCount(messageKeys(t, p2), "yp.claim_gone") != 1 || ypCount(messageKeys(t, adder), "yp.claimed") != 1 {
		t.Fatalf("told: %v %v %v", messageKeys(t, p1), messageKeys(t, p2), messageKeys(t, adder))
	}
	if err := testApp.DecideYpClaim(ctx, admin, id2, true, ""); ypCode(t, err) != "YP_CLAIM_NOT_FOUND" {
		t.Fatalf("gone: %v", err)
	}
}

// One whose private number is on an entry proves it with our code: hidden
// at once (号码核对中), the platform takes it off or shows it again
// (HY34).
func TestYpNumberComplaint(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	adder := old(t)
	theirs, kept := ypNumber(), ypNumber()
	shop, err := c.ypShop(t, adder, func(in *app.YpIn) { in.Own, in.Phones = false, []string{theirs, kept} })
	noErr(t, err)
	victim, reader := old(t), old(t)
	if _, err := testApp.YpNumberCode(ctx, adder, shop.Code, 0, ""); ypCode(t, err) != "YP_OWN_FLAG" {
		t.Fatalf("its keeper: %v", err)
	}
	dev := ypDev(t)(testApp.YpNumberCode(ctx, victim, shop.Code, 0, ""))
	if err := testApp.ComplainYpNumber(ctx, victim, shop.Code, 0, "000000x"); ypCode(t, err) != "OTP_INVALID" {
		t.Fatalf("a wrong code: %v", err)
	}
	noErr(t, testApp.ComplainYpNumber(ctx, victim, shop.Code, 0, dev))
	card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, shop.Code)
	if card == nil || !card.NumbersHeld || card.Phones {
		t.Fatalf("号码核对中: %+v", card)
	}
	if got, err := testApp.RevealYp(ctx, reader, shop.Code); err != nil || len(got.Phones) != 0 || !got.Held {
		t.Fatalf("not shown: %+v %v", got, err)
	}
	if ypCount(messageKeys(t, adder), "yp.number_held") != 1 {
		t.Fatalf("its keeper is told: %v", messageKeys(t, adder))
	}
	list, err := testApp.AdminYpNumbers(ctx, "")
	noErr(t, err)
	var id int64
	for _, n := range list {
		if n.Entry.Code == shop.Code {
			id = n.ID
			if n.Phone != theirs || n.Who == nil || n.Adder == nil || n.Verified {
				t.Fatalf("号码投诉: %+v", n)
			}
		}
	}
	if id == 0 {
		t.Fatal("in the tab")
	}
	noErr(t, testApp.DecideYpNumber(ctx, admin, id, true, ""))
	got, err := testApp.RevealYp(ctx, reader, shop.Code)
	noErr(t, err)
	if got.Held || len(got.Phones) != 1 || got.Phones[0] != kept {
		t.Fatalf("taken off, the other shown: %+v", got)
	}
	if ypCount(messageKeys(t, adder), "yp.number_removed") != 1 {
		t.Fatalf("told: %v", messageKeys(t, adder))
	}
	// one not theirs after all: shown again, told why
	other := old(t)
	dev = ypDev(t)(testApp.YpNumberCode(ctx, other, shop.Code, 0, ""))
	noErr(t, testApp.ComplainYpNumber(ctx, other, shop.Code, 0, dev))
	list, err = testApp.AdminYpNumbers(ctx, "")
	noErr(t, err)
	id = 0
	for _, n := range list {
		if n.Entry.Code == shop.Code {
			id = n.ID
		}
	}
	noErr(t, testApp.DecideYpNumber(ctx, admin, id, false, "这是店里的电话"))
	if err := testApp.DecideYpNumber(ctx, admin, id, false, ""); ypCode(t, err) != "YP_NUMBER_NOT_FOUND" {
		t.Fatalf("decided: %v", err)
	}
	if got, err := testApp.RevealYp(ctx, old(t), shop.Code); err != nil || got.Held || len(got.Phones) != 1 {
		t.Fatalf("shown again: %+v %v", got, err)
	}
	if ypCount(messageKeys(t, other), "yp.number_kept") != 1 {
		t.Fatalf("told why: %v", messageKeys(t, other))
	}
}
