package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 第四批 会员等级价 (JY13, PRICING_CHECK.md S59 (a)): the store's VIP pays 97%
// of a line's freight, SVIP 90%. The estimate, the quote, a quote holding
// when the level changes, another line at the new level; checked at every
// step, and a level line written wrong is caught.
func TestParcelLevelPrice(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	if set.Levels == nil || len(set.Levels) != 0 {
		t.Fatalf("no levels at first: %#v", set.Levels)
	}
	for _, bad := range [][]app.ParcelLevel{
		{{Name: "VIP", RateBP: 10000}},
		{{Name: "VIP", RateBP: 4999}},
		{{Name: "VIP", RateBP: 9700}, {Name: "VIP", RateBP: 9000}},
		{{No: 1, Name: "VIP", RateBP: 9700}, {No: 1, Name: "SVIP", RateBP: 9000}},
		{{No: 4, Name: "VIP", RateBP: 9700}},
		{{Name: "A", RateBP: 9900}, {Name: "B", RateBP: 9800}, {Name: "C", RateBP: 9700}, {Name: "D", RateBP: 9600}},
	} {
		set.Levels = bad
		_, err := a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
		wantCode(t, err, "VALIDATION")
	}
	set.Levels = []app.ParcelLevel{{Name: " VIP ", RateBP: 9700}, {Name: "SVIP", RateBP: 9000}}
	set, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	if set.Levels[0].Name != "VIP" {
		t.Fatalf("the name trimmed: %+v", set.Levels)
	}
	c := s.join(t, "Vic")
	wantCode(t, a.SetParcelLevel(ctx, s.branchID, c.memberID, 3, s.owner), "VALIDATION")
	noErr(t, a.SetParcelLevel(ctx, s.branchID, c.memberID, 1, s.owner))
	me, err := a.ParcelStore(ctx, s.slug, "", c.phone)
	noErr(t, err)
	if me.Me == nil || me.Me.Level == nil || me.Me.Level.Name != "VIP" || me.Me.Level.RateBP != 9700 {
		t.Fatalf("the member sees their level: %+v", me.Me)
	}

	// one parcel of 10.30 kg; the estimate on sea general is the VIP's:
	// 10,500 g charged at 85.00/kg = 892.50, at 97% 865.725 → 865.73
	p := s.stored(t, c, 10300, 0, 0)
	est, err := a.EstimateParcels(ctx, s.slug, "", c.phone, []int64{p})
	noErr(t, err)
	for _, e := range est {
		if e.LineID == s.sea && (e.ChargeG != 10500 || e.Freight != 86573) {
			t.Fatalf("the estimate at VIP: %+v", e)
		}
	}
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.sea,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 10300, L: 40, W: 30, H: 30}}}, s.staff)
	noErr(t, err)
	wantTotal(t, "VIP quote", o, 86573)
	if l := feeLines(o); len(l) != 1 || !strings.Contains(l[0], "VIP 97折") {
		t.Fatalf("the freight line says the level: %v", l)
	}
	if o.Parcel.Level != 1 {
		t.Fatalf("the shipment shows the level: %d", o.Parcel.Level)
	}
	checked(t, "VIP quote", o.ID)

	// SVIP now: the quote given holds (JY9)
	noErr(t, a.SetParcelLevel(ctx, s.branchID, c.memberID, 2, s.owner))
	o, err = a.ParcelOrderOf(ctx, s.branchID, o.ID)
	noErr(t, err)
	wantTotal(t, "the quote holds", o, 86573)
	checked(t, "the quote holds", o.ID)

	// on air general instead, at SVIP's price: 10,500 g = 300.00 + 19 ×
	// 120.00 = 2,580.00, at 90% 2,322.00
	o, err = a.ChangeLine(ctx, o.ID, s.air, s.staff)
	noErr(t, err)
	wantTotal(t, "air at SVIP", o, 232200)
	if l := feeLines(o); !strings.Contains(l[0], "SVIP 9折") {
		t.Fatalf("the freight line: %v", l)
	}
	checked(t, "air at SVIP", o.ID)

	// a level's rate or list freight written wrong is caught
	for _, x := range []struct{ rule, bad, undo string }{
		{"JY1–JY5, JY13", `UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{level_bp}', '9700') WHERE order_id=$1 AND fee_kind='freight'`,
			`UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{level_bp}', '9000') WHERE order_id=$1 AND fee_kind='freight'`},
		{"JY13", `UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{list_freight}', '232200') WHERE order_id=$1 AND fee_kind='freight'`,
			`UPDATE order_items SET fee_calc = jsonb_set(fee_calc, '{list_freight}', '258000') WHERE order_id=$1 AND fee_kind='freight'`},
	} {
		tamper(t, x.bad, o.ID)
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		found := false
		for _, b := range bad {
			found = found || strings.HasPrefix(b, x.rule)
		}
		if !found {
			t.Fatalf("%s not caught: %v", x.rule, bad)
		}
		tamper(t, x.undo, o.ID)
		checked(t, "put back", o.ID)
	}

	// a level taken away from the store is no level: the list price again;
	// one taken away before another leaves the other's members on it
	d := s.join(t, "Dee")
	noErr(t, a.SetParcelLevel(ctx, s.branchID, d.memberID, 1, s.owner))
	set.Levels = set.Levels[1:]
	set, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	if len(set.Levels) != 1 || set.Levels[0].No != 2 {
		t.Fatalf("SVIP keeps its number: %+v", set.Levels)
	}
	if me, _ := a.ParcelStore(ctx, s.slug, "", d.phone); me.Me.Level != nil {
		t.Fatalf("VIP taken away: %+v", me.Me.Level)
	}
	if me, _ := a.ParcelStore(ctx, s.slug, "", c.phone); me.Me.Level == nil || me.Me.Level.Name != "SVIP" {
		t.Fatalf("still SVIP: %+v", me.Me.Level)
	}
	// a new level takes the free number; Dee, put off VIP, is not on it
	set.Levels = append(set.Levels, app.ParcelLevel{Name: "金卡", RateBP: 9500})
	set, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	if set.Levels[1].No != 1 {
		t.Fatalf("金卡 takes number 1: %+v", set.Levels)
	}
	if me, _ := a.ParcelStore(ctx, s.slug, "", d.phone); me.Me.Level != nil {
		t.Fatalf("Dee is on no level: %+v", me.Me.Level)
	}
	set.Levels = set.Levels[1:]
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	o, err = a.ChangeLine(ctx, o.ID, s.sea, s.staff)
	noErr(t, err)
	wantTotal(t, "no level", o, 89250)
	checked(t, "no level", o.ID)
}
