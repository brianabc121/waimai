package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A platform's item matched to one of ours afterwards (§7.5, sample KC-S36,
// docs/PRICING_CHECK.md §3 row 67): the lines of the last 30 days move onto
// it at the price the platform pushed, and take its stock then.

func teaPush(f *pushFixture, ref, name string, qty int, unit int64) app.PushInput {
	return app.PushInput{PlatformOrderNo: uniq("GF-"), ShopRef: f.shop,
		Items:        []app.PushLine{{Ref: ref, Name: name, Qty: qty, UnitPrice: i64p(unit)}},
		CustomerPaid: i64p(unit * int64(qty))}
}

// KC-S36 by hand: the averages of KC-S1; a 港式奶茶 to go is our tea with
// its recipe: tea 8 g 6.40 + milk 80 ml 7.60 + a medium cup 2.80 + lid 0.90
// + straw 0.30 + a bag 0.15 = 18.15.
//
//	A  2 cups, waiting                        → matched: 2 × 18.15 = 36.30
//	B  3 cups, 1 voided (store) before        → matched: the 2 left 36.30, the voided one nothing
//	C  1 cup, cancelled by the platform       → matched: its name, no stock
//	D  1 cup after the match (known by g-555) → taken at once 18.15
//
// 5 cups out: tea 40 g 32.00 (1,000 g 800.00 → 960 g 768.00), medium cups
// 5 14.00 (100 280.00 → 95 266.00), bags 5 0.75 (100 15.00 → 95 14.25).
func TestPlatformMatchLater(t *testing.T) {
	st := stocked(t)
	ctx, a := context.Background(), testApp
	st.receiveKCS1(t)
	row := func(key string, qty int64, only string) app.RecipeRow {
		return app.RecipeRow{StockItemID: st.ids[key], Qty: qty * milli, Only: only}
	}
	noErr(t, a.SaveItemStock(ctx, st.branchID, st.tea, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		row("tea", 8, ""), row("milk", 80, ""), row("cupM", 1, ""), row("lid", 1, ""), row("straw", 1, ""), row("bag", 1, "takeout")}},
		app.Actor{Type: "system"}))
	f := pushOn(t, st.store, "auto")
	u := ownerUser(t, st.ownerName)

	push := func(step string, in app.PushInput) int64 {
		r, err := a.PushOrder(ctx, f.partner, in, nil)
		noErr(t, err)
		id := pushedOrder(t, r.OrderID)
		checked(t, step, id)
		return id
	}
	idA := push("KC-S36 A 推来，未对应", teaPush(f, "g-555", "港式奶茶", 2, 8500))
	idB := push("KC-S36 B 推来，未对应", teaPush(f, "g-555", "港式奶茶", 3, 8500))
	oB, err := a.GetOrder(ctx, idB)
	noErr(t, err)
	placeholder := itemByName(oB, "港式奶茶（Grab）").ItemID
	_, err = a.VoidLine(ctx, itemByName(oB, "港式奶茶（Grab）").ID, app.VoidInput{Qty: 1, Reason: "做不了", ReasonKind: "store"},
		st.staff, true)
	noErr(t, err)
	checked(t, "KC-S36 B 退掉 1 杯", idB)
	inC := teaPush(f, "g-555", "港式奶茶", 1, 8500)
	idC := push("KC-S36 C 推来，未对应", inC)
	_, err = a.PushCancel(ctx, f.partner, app.PushRef{No: inC.PlatformOrderNo}, "顾客取消", nil)
	noErr(t, err)
	checked(t, "KC-S36 C 平台取消", idC)
	// two lines of one order reading the same (one name, one price): left
	// as they are, the store sorts that order out itself
	inE := teaPush(f, "g-701", "双拼", 1, 5000)
	inE.Items = append(inE.Items, app.PushLine{Ref: "g-702", Name: "双拼", Qty: 1, UnitPrice: i64p(5000)})
	inE.CustomerPaid = i64p(10000)
	idE := push("同名同价两行", inE)
	if q, amt := st.level(t, "tea"); q != 1000*milli || amt != 80000 {
		t.Fatalf("stock taken for lines on 未对应商品: %d / %d", q, amt)
	}

	// the order desk marks the lines: B's is its own and the voided part
	oB, err = a.GetOrder(ctx, idB)
	noErr(t, err)
	if u := oB.Platform.Push.Unmatched; len(u) != 1 || u[0].Ref != "g-555" || u[0].Name != "港式奶茶" || len(u[0].ItemIDs) != 2 {
		t.Fatalf("B's lines not matched: %+v", u)
	}
	un, err := a.PlatformUnmatched(ctx, st.branchID)
	noErr(t, err)
	var tea *app.PlatformUnmatched
	for i := range un {
		if un[i].Ref == "g-555" {
			tea = &un[i]
		}
	}
	if len(un) != 3 || tea == nil || tea.Lines != 3 || tea.Qty != 6 || tea.Orders != 3 || tea.UnitPrice != 8500 || tea.Name != "港式奶茶" ||
		tea.Platform != "Grab" || tea.PlatformID != f.grab {
		t.Fatalf("未对应商品 list: %+v", un)
	}

	// not one of the store's goods: 未对应商品 itself, say
	_, err = a.MatchPlatformItem(ctx, u, st.branchID, app.PlatformMatchInput{PlatformID: f.grab, Ref: "g-555", ItemID: placeholder})
	wantCode(t, err, "ITEM_INVALID")
	_, err = a.MatchPlatformItem(ctx, u, st.branchID, app.PlatformMatchInput{PlatformID: f.grab, ItemID: st.tea})
	wantCode(t, err, "VALIDATION")

	var res *app.PlatformMatchResult
	tells(t, "KC-S36 对上", st.branchID, []int64{idA, idB, idC}, func() {
		res, err = a.MatchPlatformItem(ctx, u, st.branchID, app.PlatformMatchInput{BrandID: tea.BrandID, PlatformID: f.grab, Ref: "g-555",
			ItemID: st.tea})
		noErr(t, err)
	})
	if res.Lines != 3 || res.Orders != 3 || res.Skipped != 0 {
		t.Fatalf("matched: %+v", res)
	}
	for _, x := range []struct {
		step string
		id   int64
	}{{"KC-S36 对上 A", idA}, {"KC-S36 对上 B", idB}, {"KC-S36 对上 C", idC}} {
		checked(t, x.step, x.id)
	}
	st.clean(t, "KC-S36 对上以后")
	lineMoves := func(id int64) (int64, int) {
		o, err := a.GetOrder(ctx, id)
		noErr(t, err)
		var amt int64
		var lines int
		for _, it := range o.Items {
			if it.ItemID != st.tea || it.Name != "tea" {
				t.Fatalf("order %d line %q on item %d", id, it.Name, it.ItemID)
			}
			if m := st.moves(t, it.ID, "sale"); len(m) > 0 {
				amt -= sumAmt(m)
				lines++
			}
		}
		return amt, lines
	}
	if amt, n := lineMoves(idA); amt != 3630 || n != 1 {
		t.Fatalf("A took %d on %d lines, want 36.30", amt, n)
	}
	if amt, n := lineMoves(idB); amt != 3630 || n != 1 {
		t.Fatalf("B took %d on %d lines, want 36.30 (the voided cup nothing)", amt, n)
	}
	if amt, n := lineMoves(idC); amt != 0 || n != 0 {
		t.Fatalf("C (cancelled) took %d", amt)
	}
	if oB, err = a.GetOrder(ctx, idB); err != nil || len(oB.Platform.Push.Unmatched) != 0 || oB.Platform.Push.UnmatchedLines != 0 {
		t.Fatalf("B matched: %+v %v", oB.Platform.Push, err)
	}
	var later int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM platform_push_lines WHERE order_id = ANY($1) AND matched = 'later'
		AND matched_by = $2 AND matched_at IS NOT NULL`, []int64{idA, idB, idC}, u.ID).Scan(&later))
	if later != 3 {
		t.Fatalf("%d lines marked matched later", later)
	}

	// known from now on: the next one is the tea at once, its stock taken then
	idD := push("KC-S36 D 对上以后推来", teaPush(f, "g-555", "港式奶茶", 1, 8500))
	if amt, n := lineMoves(idD); amt != 1815 || n != 1 {
		t.Fatalf("D took %d", amt)
	}
	if q, amt := st.level(t, "tea"); q != 960*milli || amt != 76800 {
		t.Fatalf("tea %d / %d, want 960 g 768.00", q, amt)
	}
	if q, amt := st.level(t, "cupM"); q != 95*milli || amt != 26600 {
		t.Fatalf("medium cups %d / %d, want 95 266.00", q, amt)
	}
	if q, amt := st.level(t, "bag"); q != 95*milli || amt != 1425 {
		t.Fatalf("bags %d / %d, want 95 14.25", q, amt)
	}
	st.clean(t, "KC-S36 D")

	// the order with two lines reading the same is skipped; its lines wait
	res, err = a.MatchPlatformItem(ctx, u, st.branchID, app.PlatformMatchInput{BrandID: tea.BrandID, PlatformID: f.grab, Ref: "g-701",
		ItemID: st.water})
	noErr(t, err)
	if res.Lines != 0 || res.Orders != 0 || res.Skipped != 1 {
		t.Fatalf("two lines reading the same: %+v", res)
	}
	checked(t, "同名同价两行 不动", idE)
	un, err = a.PlatformUnmatched(ctx, st.branchID)
	noErr(t, err)
	if len(un) != 2 {
		t.Fatalf("still on 未对应商品: %+v", un)
	}

	// the store's list of pushed orders: 有未对应商品 is E alone now
	rows, from, to, err := a.PlatformPushes(ctx, st.branchID, "unmatched", "", "")
	noErr(t, err)
	if len(rows) != 1 || rows[0].OrderID != idE || rows[0].UnmatchedLines != 2 || from == "" || to == "" {
		t.Fatalf("unmatched pushes %s..%s: %+v", from, to, rows)
	}
	all, _, _, err := a.PlatformPushes(ctx, st.branchID, "", "", "")
	noErr(t, err)
	if len(all) != 5 {
		t.Fatalf("%d pushes, want 5", len(all))
	}
	_, _, _, err = a.PlatformPushes(ctx, st.branchID, "", "2026-01-01", "2026-03-01")
	wantCode(t, err, "RANGE_TOO_LONG")
	_, _, _, err = a.PlatformPushes(ctx, st.branchID, "lost", "", "")
	wantCode(t, err, "VALIDATION")

	// the numbers known, and one forgotten: its next line hangs on 未对应商品
	maps, err := a.PlatformItemMaps(ctx, st.branchID)
	noErr(t, err)
	if len(maps) != 2 || maps[0].Ref != "g-701" || maps[0].ItemID != st.water || maps[1].Ref != "g-555" || maps[1].Item != "tea" {
		t.Fatalf("maps %+v", maps)
	}
	noErr(t, a.ForgetPlatformItemMap(ctx, u, st.branchID, tea.BrandID, f.grab, "g-555"))
	err = a.ForgetPlatformItemMap(ctx, u, st.branchID, tea.BrandID, f.grab, "g-555")
	wantCode(t, err, "NOT_FOUND")
	r, err := a.PushOrder(ctx, f.partner, teaPush(f, "g-555", "港式奶茶", 1, 8500), nil)
	noErr(t, err)
	if r.UnmatchedLines != 1 {
		t.Fatalf("forgotten, still matched: %+v", r)
	}
	checked(t, "忘掉以后", pushedOrder(t, r.OrderID))
	st.clean(t, "忘掉以后")
}

// The platform's monitor of pushes: a summary for each partner, the list,
// and one order with what came (its reading written down).
func TestAdminPushMonitor(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	admin := app.AdminActor{ID: 1}
	since := time.Now().Add(-time.Minute)
	_, err := a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37600), nil)
	noErr(t, err)
	off, err := a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37550), nil) // KF-S2: 0.50 off
	noErr(t, err)
	un, err := a.PushOrder(ctx, f.partner, teaPush(f, "g-555", "椰子冻", 1, 4500), nil)
	noErr(t, err)
	gone := f.kfs1(uniq("GF-"), 37600)
	_, err = a.PushOrder(ctx, f.partner, gone, nil)
	noErr(t, err)
	_, err = a.PushCancel(ctx, f.partner, app.PushRef{No: gone.PlatformOrderNo}, "顾客取消", nil)
	noErr(t, err)

	sum, err := a.AdminPushSummary(ctx, since)
	noErr(t, err)
	var mine *app.PartnerPushSummary
	for i := range sum {
		if sum[i].PartnerID == f.partner.ID {
			mine = &sum[i]
		}
	}
	if mine == nil || mine.Pushed != 4 || mine.Mismatch != 1 || mine.Unmatched != 1 || mine.Cancelled != 1 || mine.Partner != f.partner.Name {
		t.Fatalf("summary %+v", mine)
	}
	for what, want := range map[string]string{"mismatch": off.OrderID, "unmatched": un.OrderID} {
		l, _, err := a.AdminPushes(ctx, app.AdminPushFilter{PartnerID: f.partner.ID, What: what, Since: since})
		noErr(t, err)
		if len(l) != 1 || l[0].OrderID != pushedOrder(t, want) || l[0].Store == "" || l[0].PartnerID != f.partner.ID {
			t.Fatalf("%s: %+v", what, l)
		}
	}
	l, _, err := a.AdminPushes(ctx, app.AdminPushFilter{PartnerID: f.partner.ID, Since: since})
	noErr(t, err)
	if len(l) != 4 {
		t.Fatalf("all: %d", len(l))
	}
	_, _, err = a.AdminPushes(ctx, app.AdminPushFilter{What: "lost"})
	wantCode(t, err, "VALIDATION")

	d, err := a.AdminPushDetail(ctx, admin, pushedOrder(t, off.OrderID))
	noErr(t, err)
	if d.AmountCheck != "mismatch" || d.Difference != 50 || d.AcceptMode != "auto" || len(d.Lines) != 2 || d.Lines[0].Code != "A12" ||
		d.Lines[0].Matched != "code" || !strings.Contains(string(d.Body), "J*** D.") {
		t.Fatalf("detail %+v body %s", d, d.Body)
	}
	var read int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='open_push.body_read' AND target_id=$1`,
		d.OrderID).Scan(&read))
	if read != 1 {
		t.Fatalf("reading the body written down %d times", read)
	}
	_, err = a.AdminPushDetail(ctx, admin, f.s.branchID*1000+7)
	wantCode(t, err, "NOT_FOUND")
}
