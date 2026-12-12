package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestHQSales is the head office's sales report (docs/CHAIN_DESIGN.md
// §12.2, rule LS6): two stores sell the head office's 酸梅汤 and their own
// goods at the counter, for pickup and on Grab. Each store's line is its own
// reconciliation; its channels and its hours add up to it; the head office
// good's sales are the stores' added up, at what each line brought in
// 不含税 (BK5); the channel narrows the goods and the hours. Every order is
// checked.
func TestHQSales(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	tt, s := c.branchID, c.b2
	// T: prices include tax 12%, no service charge or packaging fee; S: no tax, no fees
	_, err := a.SaveSettings(ctx, tt, app.SettingsInput{Name: uniq("T"), AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00", TaxRateBP: 1200, TaxInclusive: true})
	noErr(t, err)
	_, err = a.SaveSettings(ctx, s, app.SettingsInput{Name: uniq("S"), AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	var sSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, s).Scan(&sSlug))

	// the head office's 酸梅汤 80.00, handed down to both; S's own 饭 45.00; T's own water 30.00
	drinks, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "饮品"})
	noErr(t, err)
	plum, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: drinks, Code: "D01", Name: "酸梅汤", Price: 8000,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	tPlum, sPlum := hqCopy(t, tt, plum), hqCopy(t, s, plum)
	if tPlum == nil || sPlum == nil || tPlum.Price != 8000 || sPlum.Price != 8000 {
		t.Fatalf("酸梅汤 handed down at 80.00: %+v %+v", tPlum, sPlum)
	}
	cat, err := a.SaveCategory(ctx, s, 0, app.CategoryInput{Name: "C"})
	noErr(t, err)
	rice, err := a.SaveItem(ctx, s, 0, app.ItemInput{Name: "饭", Price: 4500, CategoryID: cat, Published: true,
		PickupAvailable: true})
	noErr(t, err)

	table := func(branchID int64, name, pay string, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, c.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(lines...), c.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: pay, AmountReceived: bill.Order.Totals.Total,
			ExpectedManifest: bill.Order.ManifestVersion}, c.staff)
		noErr(t, err)
		checked(t, "合并营业报表 "+name, bill.Order.ID)
		return bill.Order
	}
	pickup := func(slug string, done bool, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		q, err := a.CreateQuote(ctx, slug, app.QuoteInput{ServiceType: "pickup", Items: lines}, "+639170000002")
		noErr(t, err)
		p, err := a.PlaceOrder(ctx, slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if done {
			o = pickupDone(t, o)
		}
		checked(t, "合并营业报表自取", o.ID)
		return o
	}
	// T: a table of two 酸梅汤 and a water in cash; one 酸梅汤 picked up
	t1 := table(tt, "T1", "cash", app.QuoteLineInput{ItemID: tPlum.ID, Qty: 2}, app.QuoteLineInput{ItemID: c.water, Qty: 1})
	t2 := pickup(c.slug, true, app.QuoteLineInput{ItemID: tPlum.ID, Qty: 1})
	// S: a table of one 酸梅汤 and two 饭 by card; two 酸梅汤 picked up; one
	// 酸梅汤 on Grab (commission 30%, no markup); one 饭 placed for pickup, not picked up yet
	s1 := table(s, "S1", "card", app.QuoteLineInput{ItemID: sPlum.ID, Qty: 1}, app.QuoteLineInput{ItemID: rice, Qty: 2})
	s2 := pickup(sSlug, true, app.QuoteLineInput{ItemID: sPlum.ID, Qty: 2})
	var grab, sBrand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s).Scan(&sBrand))
	commission, markup := 3000, 0
	_, err = a.SaveBranchPlatforms(ctx, s, sBrand, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		OwnCommission: &commission, OwnMarkup: &markup, RoundStep: 100}})
	noErr(t, err)
	s3, err := a.PlacePlatformOrder(ctx, s, c.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab, PlatformNo: uniq("GF-"),
		CustomerName: "Ann", Items: []app.StaffLine{{ItemID: sPlum.ID, Qty: 1}}})
	noErr(t, err)
	checked(t, "合并营业报表 Grab", s3.ID)
	s4 := pickup(sSlug, false, app.QuoteLineInput{ItemID: rice, Qty: 1})
	// hand-worked: T 2 × 80.00 + 30.00 = 190.00 and 80.00 (tax inside);
	// S 80.00 + 2 × 45.00 = 170.00, 2 × 80.00 = 160.00, 80.00 on Grab
	for _, x := range []struct {
		o    *app.Order
		want int64
	}{{t1, 19000}, {t2, 8000}, {s1, 17000}, {s2, 16000}, {s3, 8000}, {s4, 4500}} {
		if x.o.Totals.Total != x.want {
			t.Fatalf("order %d: %d, hand-worked %d", x.o.ID, x.o.Totals.Total, x.want)
		}
	}
	// S's table was placed two hours before it was paid: its hour is the hour it was placed
	_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at = created_at - interval '2 hours' WHERE id=$1`, s1.ID)
	noErr(t, err)

	b, err := a.BranchByID(ctx, tt)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	today := time.Now().In(loc).Format(time.DateOnly)
	rep, err := a.HQSalesOf(ctx, boss, 0, nil, today, today, "")
	noErr(t, err)
	if len(rep.Stores) != 2 || len(rep.Sums) != 1 || rep.Sums[0].Stores != 2 {
		t.Fatalf("two stores, one currency: %+v", rep)
	}

	// each store is its own reconciliation; its channels and hours add up to it
	for _, st := range rep.Stores {
		r, err := a.Reconciliation(ctx, st.BranchID, nil, today, today)
		noErr(t, err)
		if st.Recon.Total != r.Total || st.Recon.Count != r.Count || st.Recon.Refunds != r.Refunds.Total || st.Recon.Net != r.Net ||
			st.Recon.Discounts != r.Discounts.Total {
			t.Fatalf("store %d is its reconciliation: %+v vs %d/%d", st.BranchID, st.Recon, r.Total, r.Count)
		}
		var n, n2 int
		var sum, sum2 int64
		for _, ch := range rep.Channels {
			for _, cell := range ch.Stores {
				if cell.BranchID == st.BranchID {
					n += cell.Count
					sum += cell.Amount
				}
			}
		}
		for _, h := range rep.Hours {
			for _, cell := range h.Stores {
				if cell.BranchID == st.BranchID {
					n2 += cell.Count
					sum2 += cell.Amount
				}
			}
		}
		if n != r.Count || sum != r.Total || n2 != r.Count || sum2 != r.Total {
			t.Fatalf("store %d: channels %d/%d, hours %d/%d, reconciliation %d/%d", st.BranchID, n, sum, n2, sum2, r.Count, r.Total)
		}
	}
	// hand-worked: T 190.00 + 80.00 = 270.00 from 2; S 170.00 + 160.00 +
	// 80.00 = 410.00 from 3 (the 饭 not picked up is not paid); together
	// 680.00 from 5; Grab's commission 30% × 80.00 = 24.00
	byStore := map[int64]app.HQSalesStore{}
	for _, st := range rep.Stores {
		byStore[st.BranchID] = st
	}
	sum := rep.Sums[0].Recon
	if byStore[tt].Recon.Total != 27000 || byStore[tt].Recon.Count != 2 || byStore[s].Recon.Total != 41000 || byStore[s].Recon.Count != 3 ||
		sum.Total != 68000 || sum.Count != 5 || sum.Commission != 2400 || byStore[s].Recon.Commission != 2400 {
		t.Fatalf("by store (LS6): %+v, together %+v", rep.Stores, sum)
	}

	// by channel, hand-worked: dine-in 190.00 + 170.00 = 360.00 from 2,
	// pickup 80.00 + 160.00 = 240.00 from 2, Grab 80.00 from 1
	ch := map[string]app.HQSalesChannel{}
	for _, x := range rep.Channels {
		ch[x.Channel] = x
	}
	if len(rep.Channels) != 3 || ch["dine_in"].Amount != 36000 || ch["dine_in"].Count != 2 || ch["pickup"].Amount != 24000 ||
		ch["pickup"].Count != 2 || ch["platform"].Amount != 8000 || ch["platform"].Count != 1 || len(ch["dine_in"].Stores) != 2 {
		t.Fatalf("by channel: %+v", rep.Channels)
	}
	if rep.Channels[0].Channel != "dine_in" || rep.Channels[1].Channel != "pickup" || rep.Channels[2].Channel != "platform" {
		t.Fatalf("channels in the page's order: %+v", rep.Channels)
	}

	// by hour: each order in the hour it was placed, on the store's clock
	wantHours := map[int][2]int64{}
	for _, o := range []*app.Order{t1, t2, s1, s2, s3} {
		var at time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT created_at FROM orders WHERE id=$1`, o.ID).Scan(&at))
		h := at.In(loc).Hour()
		w := wantHours[h]
		w[0]++
		w[1] += o.Totals.Total
		wantHours[h] = w
	}
	if len(rep.Hours) != len(wantHours) {
		t.Fatalf("hours: %+v, want %+v", rep.Hours, wantHours)
	}
	for i, h := range rep.Hours {
		if w := wantHours[h.Hour]; int64(h.Count) != w[0] || h.Amount != w[1] || (i > 0 && rep.Hours[i-1].Hour >= h.Hour) {
			t.Fatalf("hour %d: %+v, want %v", h.Hour, h, w)
		}
	}

	// by good, hand-worked 不含税 (BK5): T's table has tax 190.00 × 12/112
	// = 20.357 → 20.36, shared 17.145 / 3.215 → 17.14 + 3.21 short 1 cent,
	// 酸梅汤 has the bigger fraction → 17.15 / 3.21: 酸梅汤 160.00 − 17.15 =
	// 142.85, water 30.00 − 3.21 = 26.79; T's pickup 80.00 − 80.00 × 12/112
	// (8.571 → 8.57) = 71.43; S has no tax. 酸梅汤 = T 2 + 1 = 3 (142.85 +
	// 71.43 = 214.28) and S 1 + 2 + 1 = 4 (80.00 + 160.00 + 80.00 =
	// 320.00): 7, 534.28; 饭 2, 90.00 (S's own); water 1, 26.79 (T's own)
	if len(rep.Items) != 3 {
		t.Fatalf("three goods: %+v", rep.Items)
	}
	p, r, w := rep.Items[0], rep.Items[1], rep.Items[2]
	if p.HQItemID != plum || p.BranchID != 0 || p.Name != "酸梅汤" || p.Code != "D01" || p.Qty != 7 || p.Amount != 53428 || len(p.Stores) != 2 {
		t.Fatalf("酸梅汤 across the stores: %+v", p)
	}
	for _, x := range p.Stores {
		if (x.BranchID == tt && (x.Qty != 3 || x.Amount != 21428)) || (x.BranchID == s && (x.Qty != 4 || x.Amount != 32000)) {
			t.Fatalf("酸梅汤 store by store: %+v", p.Stores)
		}
	}
	if r.HQItemID != 0 || r.BranchID != s || r.ItemID != rice || r.Name != "饭" || r.Qty != 2 || r.Amount != 9000 ||
		w.HQItemID != 0 || w.BranchID != tt || w.ItemID != c.water || w.Qty != 1 || w.Amount != 2679 {
		t.Fatalf("the stores' own goods: %+v %+v", r, w)
	}

	// pickup only: 酸梅汤 T 1 (71.43) + S 2 (160.00) = 3, 231.43; hours
	// of the two pickups; the stores and the channels stay whole
	pk, err := a.HQSalesOf(ctx, boss, 0, nil, today, today, "pickup")
	noErr(t, err)
	if len(pk.Items) != 1 || pk.Items[0].HQItemID != plum || pk.Items[0].Qty != 3 || pk.Items[0].Amount != 23143 {
		t.Fatalf("pickup goods: %+v", pk.Items)
	}
	var hn int
	var ha int64
	for _, h := range pk.Hours {
		hn += h.Count
		ha += h.Amount
	}
	if hn != 2 || ha != 24000 || pk.Sums[0].Recon.Total != 68000 || len(pk.Channels) != 3 {
		t.Fatalf("pickup hours %d/%d, whole stores %+v", hn, ha, pk.Sums)
	}

	// one store picked; a channel that is not one; a period backwards
	one, err := a.HQSalesOf(ctx, boss, 0, []int64{s}, today, today, "")
	noErr(t, err)
	if len(one.Stores) != 1 || one.Sums[0].Recon.Total != 41000 || len(one.Items) != 2 || one.Items[0].Qty != 4 {
		t.Fatalf("S only: %+v", one)
	}
	_, err = a.HQSalesOf(ctx, boss, 0, nil, today, today, "drone")
	wantCode(t, err, "VALIDATION")
	_, err = a.HQSalesOf(ctx, boss, 0, nil, today, "2020-01-01", "")
	wantCode(t, err, "VALIDATION")
	checked(t, "合并营业报表 T 桌重放", t1.ID)
}
