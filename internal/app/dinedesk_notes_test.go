package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 常写的 under the item note of the dine-in desk (docs/DINE_IN_ORDER_DESIGN.md
// §14): what staff wrote by hand on each item over 30 days, each part between
// commas counted once a line, written at least twice, the six most often;
// the guests' own words, cancelled lines and other branches left out.
func TestUsualNotes(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp

	tb, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "N1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tb, 2, nil, s.staff)
	noErr(t, err)
	sid := bill.SessionID
	line := func(item int64, note string) app.QuoteLineInput {
		l := app.QuoteLineInput{ItemID: item, Qty: 1, Note: note}
		if item == s.chicken {
			l.OptionIDs = []int64{s.spiceMild} // its spice is required
		}
		return l
	}
	round := func(source string, actor app.Actor, lines ...app.QuoteLineInput) *app.Bill {
		t.Helper()
		b, err := a.AddBatch(ctx, sid, source, uniq("k"), batch(lines...), actor)
		noErr(t, err)
		return b
	}
	// staff at the table: 炸老一点 on three lines (one with "，", one with ","),
	// 少放盐 on two, 鸡皮另外装 once only; the tea 少冰 twice
	round("staff", s.staff, line(s.chicken, "炸老一点，少放盐"), line(s.tea, "少冰"))
	round("staff", s.staff, line(s.chicken, " 炸老一点 , 少放盐 "), line(s.tea, "少冰"))
	b := round("staff", s.staff, line(s.chicken, "炸老一点，鸡皮另外装"), line(s.chicken, "不要了"), line(s.chicken, "不要了"))
	// the guests' own words do not count, however often
	for i := 0; i < 3; i++ {
		round("qr", app.Actor{Type: "guest"}, line(s.chicken, "加急！！"))
	}
	// a line voided whole does not count: 不要了 is left once
	var gone int64
	for _, it := range b.Order.Items {
		if it.Note == "不要了" {
			gone = it.ID
			break
		}
	}
	_, err = a.VoidItem(ctx, gone, "点错了", 0, s.staff)
	noErr(t, err)

	// a delivery taken by staff counts too
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member: app.MemberInput{Phone: "+639170001234", Source: "wechat", AddressLine: "1 Test St"}, ServiceType: "delivery",
		ZoneID: &s.zoneID, Items: []app.StaffLine{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}, Note: "炸老一点"}}})
	noErr(t, err)

	u, err := a.UsualNotes(ctx, s.branchID)
	noErr(t, err)
	got := fmt.Sprint(u[s.chicken])
	if got != "[{炸老一点 4} {少放盐 2}]" {
		t.Fatalf("chicken: %s (all %v)", got, u)
	}
	if fmt.Sprint(u[s.tea]) != "[{少冰 2}]" || len(u) != 2 {
		t.Fatalf("tea and nothing else: %v", u)
	}

	// six at most, the most written first
	var lines []app.QuoteLineInput
	for i := 1; i <= 8; i++ {
		lines = append(lines, line(s.water, fmt.Sprintf("第%d种", i)))
	}
	round("staff", s.staff, lines...)
	round("staff", s.staff, lines...)
	round("staff", s.staff, line(s.water, "第8种"))
	u, err = a.UsualNotes(ctx, s.branchID)
	noErr(t, err)
	if w := u[s.water]; len(w) != 6 || w[0].Text != "第8种" || w[0].N != 3 || w[1].Text != "第1种" || w[5].Text != "第5种" {
		t.Fatalf("water: %v", w)
	}

	// another branch sees none of it
	other := newStore(t, false)
	u, err = a.UsualNotes(ctx, other.branchID)
	noErr(t, err)
	if len(u) != 0 {
		t.Fatalf("another branch: %v", u)
	}
}
