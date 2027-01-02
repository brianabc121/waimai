package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 快递集运第二批 (docs/PARCEL_DESIGN.md §4.1, §4.2, §6): checked before the
// comparison and stored value, the table of what may not be sent, no grey
// clearance in what a store writes, the real times of a line, the
// comparison and its order. No amounts of an order change here: the
// comparison's estimates are hand-worked below as the packing desk prices.

// shipCountry takes a country of a test's own (a code no real country has)
// off the mall first: the test database keeps the stores of earlier runs.
func shipCountry(t *testing.T, cc string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET mall_listed=false WHERE country_code=$1`, cc)
	noErr(t, err)
}

// shipShop is a forwarder in the comparison: in the test's own country, with
// a pickup point by Binondo and a delivery area round it.
func shipShop(t *testing.T, cc string) *parcelShop {
	t.Helper()
	s := newParcelShop(t)
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET country_code=$2, lat=14.6, lng=120.975, mall_listed=true, mall_hidden=false,
		opened_at=coalesce(opened_at, now()) WHERE id=$1`, s.branchID, cc)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE parcel_points SET lat=14.6005, lng=120.9745 WHERE id=$1`, s.point)
	noErr(t, err)
	_, err = testApp.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "城里", Fee: 15000, Active: true,
		Polygon: app.Polygon{{14.70, 120.90}, {14.70, 121.05}, {14.50, 121.05}, {14.50, 120.90}}})
	noErr(t, err)
	return s
}

func offerKeys(l *app.ShipList) []string {
	out := []string{}
	for _, o := range l.Offers {
		out = append(out, o.Slug+"/"+o.Line.Name)
	}
	return out
}

func offerOf(t *testing.T, l *app.ShipList, slug, line string) *app.ShipOffer {
	t.Helper()
	for _, o := range l.Offers {
		if o.Slug == slug && o.Line.Name == line {
			return o
		}
	}
	t.Fatalf("no %s %s in %v", slug, line, offerKeys(l))
	return nil
}

// The comparison of QZ's forwarders for 2.5 kg of general goods, hand-worked
// on each line as the packing desk would (JY1–JY5):
//
//	A, air (first 1,000 g 300.00, each 500 g 120.00): 2,500 g → 300.00 + 3 × 120.00 = 660.00
//	A, sea (the least 3,000 g, up to 10 kg at 95.00): 3,000 × 95.00 ÷ 1000 = 285.00
//	A, bulky (by volume, the least 0.10 m³ at 9,000.00): 900.00 (no size given)
//	B, air at 250.00 first:                       250.00 + 3 × 120.00 = 610.00
//	B, sea and bulky as A's
//
// By price: A sea 285.00, B sea 285.00 (A first: it came first), B air
// 610.00, A air 660.00, A bulky 900.00, B bulky 900.00.
func TestParcelCompare(t *testing.T) {
	ctx, a := context.Background(), testApp
	shipCountry(t, "QZ")
	sa, sb := shipShop(t, "QZ"), shipShop(t, "QZ")
	cheap := sb.airPlan
	cheap.FirstPrice = 25000
	_, err := a.SaveParcelLine(ctx, sb.branchID, sb.air, app.ParcelLine{WarehouseID: sb.wh, Name: "空运普货", Mode: "air", DaysMin: 7,
		DaysMax: 10, Customs: "包清关", Goods: []string{"general"}, Plan: cheap, Active: true}, sb.owner)
	noErr(t, err)
	at := &app.LatLng{14.61, 120.98}

	l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "qz", Goods: []string{"general"}, WeightG: 2500, At: at, Sort: "price"})
	noErr(t, err)
	want := []string{sa.slug + "/海运普货", sb.slug + "/海运普货", sb.slug + "/空运普货", sa.slug + "/空运普货",
		sa.slug + "/海运大件", sb.slug + "/海运大件"}
	if !slices.Equal(offerKeys(l), want) || l.Assumed {
		t.Fatalf("by price %v", offerKeys(l))
	}
	for _, c := range []struct {
		slug, line     string
		chargeG, total int64
	}{{sa.slug, "空运普货", 2500, 66000}, {sa.slug, "海运普货", 3000, 28500}, {sa.slug, "海运大件", 2500, 90000},
		{sb.slug, "空运普货", 2500, 61000}} {
		o := offerOf(t, l, c.slug, c.line)
		if o.ChargeG != c.chargeG || o.Total != c.total || o.Freight != c.total || o.Fixed != 0 {
			t.Fatalf("%s %s: %d g, %d (freight %d), hand-worked %d g, %d", c.slug, c.line, o.ChargeG, o.Total, o.Freight, c.chargeG, c.total)
		}
	}
	o := offerOf(t, l, sa.slug, "空运普货")
	if !o.Checked || o.Currency == "" || o.Door == nil || o.Door.FeeFrom != 15000 || o.Covers == nil || !*o.Covers ||
		o.Point == nil || o.Point.DistanceM == nil || *o.Point.DistanceM < 1000 || *o.Point.DistanceM > 1600 {
		t.Fatalf("offer %+v door %+v point %+v", o, o.Door, o.Point)
	}
	if o.Line.Stats == nil || o.Line.Stats.Count != 0 || o.Line.Stats.Median != nil {
		t.Fatalf("a new line shows no numbers: %+v", o.Line.Stats)
	}
	if !slices.Contains(l.Countries, app.ShipCountry{Code: "QZ", Stores: 2}) {
		t.Fatalf("countries %+v", l.Countries)
	}
	if len(l.Rules.Ban) < 10 || len(l.Rules.Limit) < 7 {
		t.Fatalf("the table for every country: %d banned, %d limited", len(l.Rules.Ban), len(l.Rules.Limit))
	}

	// The ways of sending, summed up (LB9): two lines by air, 7–10 days, from
	// B's 610.00; four by sea, from 285.00. Picking one of them, or the order,
	// changes the list and not these.
	wantModes := func(l *app.ShipList, want string) {
		t.Helper()
		got := []string{}
		for _, m := range l.Modes {
			price := "none"
			if m.Price != nil {
				price = fmt.Sprint(*m.Price)
			}
			got = append(got, fmt.Sprintf("%s %d %d-%d %s", m.Mode, m.Lines, m.DaysMin, m.DaysMax, price))
		}
		if g := strings.Join(got, ", "); g != want {
			t.Fatalf("the ways of sending: %q, want %q", g, want)
		}
	}
	wantModes(l, "air 2 7-10 61000, sea 4 7-10 28500")
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", WeightG: 2500, Mode: "sea"})
	noErr(t, err)
	if len(l.Offers) != 4 {
		t.Fatalf("by sea: %v", offerKeys(l))
	}
	wantModes(l, "air 2 7-10 61000, sea 4 7-10 28500")

	// nothing given: 1 kg is priced (300.00 on A's air line)
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Mode: "air"})
	noErr(t, err)
	if !l.Assumed || len(l.Offers) != 2 || offerOf(t, l, sa.slug, "空运普货").Total != 30000 {
		t.Fatalf("1 kg by air: %v %+v", offerKeys(l), l.Offers)
	}
	// the sides: 50 × 40 × 30 cm, 3 kg → volume weight 60,000 ÷ 6 = 10,000 g;
	// air 300.00 + 18 × 120.00 = 2,460.00; bulky 0.06 m³ → the least 0.10 m³, 900.00
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", WeightG: 3000, L: 50, W: 40, H: 30, Sort: "price"})
	noErr(t, err)
	if o := offerOf(t, l, sa.slug, "空运普货"); o.ChargeG != 10000 || o.Total != 246000 {
		t.Fatalf("by size: %d g %d", o.ChargeG, o.Total)
	}
	// filters: batteries (no line takes them), duties included (none), the door
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Goods: []string{"general", "battery"}})
	noErr(t, err)
	if len(l.Offers) != 0 {
		t.Fatalf("batteries: %v", offerKeys(l))
	}
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Tax: true})
	noErr(t, err)
	if len(l.Offers) != 0 {
		t.Fatalf("duties included: %v", offerKeys(l))
	}
	wantModes(l, "") // the switches count, unlike the way picked
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Door: true, At: &app.LatLng{14.30, 120.98}})
	noErr(t, err)
	if len(l.Offers) != 6 || *l.Offers[0].Covers {
		t.Fatalf("door, out of the area: %v", offerKeys(l))
	}
	_, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", L: 10})
	wantCode(t, err, "VALIDATION")

	// B's check taken away: out of the comparison, no stored value
	_, err = a.DB.Exec(ctx, `DELETE FROM branch_licences WHERE branch_id=$1`, sb.branchID)
	noErr(t, err)
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Mode: "air"})
	noErr(t, err)
	if want := []string{sa.slug + "/空运普货"}; !slices.Equal(offerKeys(l), want) {
		t.Fatalf("unchecked: %v", offerKeys(l))
	}
	// a rule of QZ's own, turned off: QZ asks nothing, B is back
	adm := adminActor(t)
	r, err := a.SaveLicenceRule(ctx, 0, app.LicenceRule{CountryCode: "QZ", Industry: "parcel", Name: "QZ 集运核对",
		Fields: []app.LicenceField{{Key: "reg", Label: "登记号"}}}, adm)
	noErr(t, err)
	t.Cleanup(func() { _ = a.DeleteLicenceRule(context.Background(), r.ID, adm) })
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Mode: "air"})
	noErr(t, err)
	if len(l.Offers) != 2 || offerOf(t, l, sb.slug, "空运普货").Checked {
		t.Fatalf("QZ asks nothing: %v", offerKeys(l))
	}
	// turned on, it stands for QZ: A was checked on the rule for every country, not this one
	r.Active = true
	_, err = a.SaveLicenceRule(ctx, r.ID, *r, adm)
	noErr(t, err)
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QZ", Mode: "air"})
	noErr(t, err)
	if len(l.Offers) != 0 {
		t.Fatalf("QZ's own rule: %v", offerKeys(l))
	}
	_, err = a.SaveLicenceRule(ctx, 0, app.LicenceRule{CountryCode: "QQQ", Industry: "parcel", Name: "x",
		Fields: []app.LicenceField{{Key: "reg", Label: "登记号"}}}, adm)
	wantCode(t, err, "VALIDATION")
}

// A store's page prices a parcel the customer describes (店铺页“自己填重量尺寸”)
// with the comparison's box and function. Hand-worked on 鹏程's three lines
// (JY1–JY6, sample S71 in docs/PRICING_CHECK.md):
//
//	3.6 kg, 40 × 30 × 25 cm: volume weight ⌈40 × 30 × 25 × 1000 ÷ 6000⌉ = 5,000 g > 3,600 g
//	  air  300.00 + ⌈(5,000 − 1,000) ÷ 500⌉ × 120.00 = 300.00 + 8 × 120.00 = 1,260.00
//	  sea  5,000 g, up to 10 kg at 95.00: 5 × 95.00 = 475.00
//	  bulky 30,000 cm³ = 0.03 m³ < the least 0.10 m³: 0.10 × 9,000.00 = 900.00
//	8 kg, the same box: 8,000 g > the volume weight 5,000 g, so the weight counts
//	  air  300.00 + ⌈(8,000 − 1,000) ÷ 500⌉ × 120.00 = 300.00 + 14 × 120.00 = 1,980.00
//	  sea  8 × 95.00 = 760.00
//	0.8 kg, 20 × 15 × 10 cm = 3,000 cm³: volume weight 3,000 × 1000 ÷ 6000 = 500 g
//	< 800 g, the weight counts, rounded up to 1,000 g
//	  air  the first 1 kg 300.00; sea 1,000 g raised to the least 3 kg: 3 × 95.00 = 285.00
//	31 kg, no sides:
//	  air  300.00 + 60 × 120.00 = 7,500.00, over 30 kg a box: + 500.00 = 8,000.00
//	  sea  over 30 kg at 75.00: 31 × 75.00 = 2,325.00
//	nothing given: 1 kg (assumed): air 300.00, sea the least 3 kg 285.00
func TestParcelStoreQuote(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newParcelShop(t)
	q, err := a.QuoteParcelStore(ctx, s.slug, "", 3600, 40, 30, 25)
	noErr(t, err)
	by := map[int64]app.LineQuote{}
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if q.Assumed || !q.Sized || len(q.Quotes) != 3 {
		t.Fatalf("3.6 kg: %+v", q)
	}
	if x := by[s.air]; x.ChargeG != 5000 || x.Freight != 126000 || x.Fixed != 0 || x.Total != 126000 || x.TooBig {
		t.Fatalf("air %+v, hand-worked 5,000 g 1,260.00", x)
	}
	if x := by[s.sea]; x.ChargeG != 5000 || x.Total != 47500 {
		t.Fatalf("sea %+v, hand-worked 5,000 g 475.00", x)
	}
	var bulky app.LineQuote
	for id, x := range by {
		if id != s.air && id != s.sea {
			bulky = x
		}
	}
	// the box itself is 40 × 30 × 25 = 30,000 cm³, counted as the least 0.1 m³
	if bulky.CC != 100000 || bulky.BoxCC != 30000 || bulky.Total != 90000 {
		t.Fatalf("bulky %+v, hand-worked 0.03 m³ counted as 0.10 m³, 900.00", bulky)
	}
	// how it was counted, for the page to show: the box, its volume, its volume weight and which of the two weights counts
	if q.WeightG != 3600 || q.L != 40 || q.W != 30 || q.H != 25 || q.CC != 30000 {
		t.Fatalf("the box %+v, want 3,600 g, 40 × 30 × 25, 30,000 cm³", q)
	}
	for _, id := range []int64{s.air, s.sea} {
		if x := by[id]; x.VolumeG != 5000 || x.By != "volume" || x.Least {
			t.Fatalf("line %d %+v, want 5,000 g of volume weight to count", id, x)
		}
	}
	if bulky.VolumeG != 0 || bulky.By != "" || bulky.Least {
		t.Fatalf("bulky %+v: a line by volume weighs nothing", bulky)
	}

	// heavier than its volume weight: the weight counts
	q, err = a.QuoteParcelStore(ctx, s.slug, "", 8000, 40, 30, 25)
	noErr(t, err)
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if x := by[s.air]; x.VolumeG != 5000 || x.By != "weight" || x.Least || x.ChargeG != 8000 || x.Total != 198000 {
		t.Fatalf("8 kg by air %+v, hand-worked 1,980.00 by the weight", x)
	}
	if x := by[s.sea]; x.By != "weight" || x.Total != 76000 {
		t.Fatalf("8 kg by sea %+v, hand-worked 760.00", x)
	}

	// small and light: the weight counts, the sea's least raises it
	q, err = a.QuoteParcelStore(ctx, s.slug, "", 800, 20, 15, 10)
	noErr(t, err)
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if x := by[s.air]; q.CC != 3000 || x.VolumeG != 500 || x.By != "weight" || x.Least || x.ChargeG != 1000 || x.Total != 30000 {
		t.Fatalf("0.8 kg by air %+v of %d cm³, hand-worked 300.00", x, q.CC)
	}
	if x := by[s.sea]; x.VolumeG != 500 || !x.Least || x.ChargeG != 3000 || x.Total != 28500 {
		t.Fatalf("0.8 kg by sea %+v, hand-worked the least 3 kg 285.00", x)
	}

	// only the sides: no weight is said, the volume weight counts
	q, err = a.QuoteParcelStore(ctx, s.slug, "", 0, 40, 30, 25)
	noErr(t, err)
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if x := by[s.air]; q.WeightG != 0 || q.Assumed || x.By != "volume" || x.Total != 126000 {
		t.Fatalf("only the sides: %+v, air %+v", q, x)
	}

	q, err = a.QuoteParcelStore(ctx, s.slug, "", 31000, 0, 0, 0)
	noErr(t, err)
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if x := by[s.air]; x.ChargeG != 31000 || x.Total != 800000 || x.TooBig {
		t.Fatalf("31 kg by air %+v, hand-worked 8,000.00", x)
	}
	if x := by[s.sea]; x.Total != 232500 {
		t.Fatalf("31 kg by sea %+v, hand-worked 2,325.00", x)
	}
	// only a weight: the quote says no size was given, so the page shows the
	// line by volume its reference price and no estimate (review 21f1e0c
	// F08+F09a+F09b-4)
	if q.Sized || q.Assumed || q.WeightG != 31000 || q.CC != 0 || q.L != 0 {
		t.Fatalf("31 kg and no size: %+v", q)
	}
	if x := by[s.air]; x.VolumeG != 0 || x.By != "weight" {
		t.Fatalf("31 kg and no size: air %+v, want no volume weight", x)
	}

	q, err = a.QuoteParcelStore(ctx, s.slug, "", 0, 0, 0, 0)
	noErr(t, err)
	for _, x := range q.Quotes {
		by[x.LineID] = x
	}
	if !q.Assumed || by[s.air].Total != 30000 || by[s.sea].Total != 28500 {
		t.Fatalf("nothing given: %+v", q)
	}
	// The store's page and the comparison agree on every line of the same box:
	// the weight charged, which weight it is, the least, the volume and the
	// price (docs/MALL_LISTS_DESIGN.md §4.4: a line tapped in the comparison
	// opens the store at that price). 5 kg with no size, 5 kg in the 60 × 50 ×
	// 40 cm of S71, 3.6 kg and 0.8 kg as above, and only the sides.
	shipCountry(t, "QY")
	sc := shipShop(t, "QY")
	for _, b := range [][4]int64{{5000, 0, 0, 0}, {5000, 60, 50, 40}, {3600, 40, 30, 25}, {800, 20, 15, 10}, {0, 40, 30, 25}, {0, 0, 0, 0}} {
		l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "QY", WeightG: b[0], L: b[1], W: b[2], H: b[3]})
		noErr(t, err)
		q, err = a.QuoteParcelStore(ctx, sc.slug, "", b[0], b[1], b[2], b[3])
		noErr(t, err)
		if len(l.Offers) != 3 || len(q.Quotes) != 3 || l.QuotedBox != q.QuotedBox {
			t.Fatalf("%v: %v, the box %+v and %+v", b, offerKeys(l), l.QuotedBox, q.QuotedBox)
		}
		for _, o := range l.Offers {
			i := slices.IndexFunc(q.Quotes, func(x app.LineQuote) bool { return x.LineID == o.Line.ID })
			if i < 0 || q.Quotes[i] != o.LineQuote {
				t.Fatalf("%v, line %d: the comparison %+v, the page %+v", b, o.Line.ID, o.LineQuote, q.Quotes)
			}
			// a weight tapped is the store page's reference price: the same again
			for _, r := range o.Line.Refs {
				if b[1] == 0 && r.G > 0 && r.G == b[0] && r.Total != o.Total {
					t.Fatalf("%v, line %d: the reference price %d, the comparison %d", b, o.Line.ID, r.Total, o.Total)
				}
			}
		}
	}
	// hand-worked, 5 kg: air 300.00 + 8 × 120.00 = 1,260.00, sea 5 × 95.00 = 475.00;
	// 60 × 50 × 40 cm: 120,000 ÷ 6 = 20,000 g of volume weight:
	// air 300.00 + 38 × 120.00 = 4,860.00, sea (up to 30 kg at 85.00) 20 × 85.00 = 1,700.00,
	// bulky 0.12 m³ × 9,000.00 = 1,080.00
	l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "QY", WeightG: 5000})
	noErr(t, err)
	if o := offerOf(t, l, sc.slug, "空运普货"); o.Total != 126000 || o.VolumeG != 0 || o.By != "weight" || l.Sized || l.CC != 0 {
		t.Fatalf("5 kg by air %+v of %+v", o.LineQuote, l.QuotedBox)
	}
	if o := offerOf(t, l, sc.slug, "海运普货"); o.Total != 47500 {
		t.Fatalf("5 kg by sea %+v", o.LineQuote)
	}
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QY", WeightG: 5000, L: 60, W: 50, H: 40})
	noErr(t, err)
	if o := offerOf(t, l, sc.slug, "空运普货"); o.Total != 486000 || o.VolumeG != 20000 || o.ChargeG != 20000 || o.By != "volume" || l.CC != 120000 {
		t.Fatalf("60 × 50 × 40 by air %+v of %+v", o.LineQuote, l.QuotedBox)
	}
	if o := offerOf(t, l, sc.slug, "海运普货"); o.Total != 170000 || o.VolumeG != 20000 {
		t.Fatalf("60 × 50 × 40 by sea %+v", o.LineQuote)
	}
	if o := offerOf(t, l, sc.slug, "海运大件"); o.Total != 108000 || o.CC != 120000 || o.BoxCC != 120000 || o.By != "" {
		t.Fatalf("60 × 50 × 40 by volume %+v", o.LineQuote)
	}

	_, err = a.QuoteParcelStore(ctx, s.slug, "", 1000, 40, 0, 0)
	wantCode(t, err, "VALIDATION")
	_, err = a.QuoteParcelStore(ctx, s.slug, "", 1_000_001, 0, 0, 0)
	wantCode(t, err, "VALIDATION")
}

// No stored value before the platform's check (§6.1): a customer's money
// waits on a forwarder that is known.
func TestParcelStoredNeedsCheck(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newParcelShop(t)
	c := s.join(t, "Ming")
	_, err := a.DB.Exec(ctx, `DELETE FROM branch_licences WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.CreateTopup(ctx, s.slug, c.id, app.TopupInput{TierID: s.big})
	wantCode(t, err, "PARCEL_UNCHECKED")
	_, err = a.SaveStoredCampaign(ctx, s.branchID, 0, app.StoredCampaignInput{Name: "再充", Tiers: []app.StoredTierInput{{Pay: 10000, Bonus: 1000}}}, s.owner)
	wantCode(t, err, "PARCEL_UNCHECKED")
	parcelVerified(t, s.branchID)
	_, err = a.CreateTopup(ctx, s.slug, c.id, app.TopupInput{TierID: s.big})
	noErr(t, err)
}

// The default order (综合, §6.4): a cheap line with poor times loses to one
// a little dearer that is on time; a store with nothing sent comes after.
func TestParcelCompareRanks(t *testing.T) {
	ctx, a := context.Background(), testApp
	defer app.SetLineStatsMin(3)()
	shipCountry(t, "QX")
	s := shipShop(t, "QX")
	c := s.join(t, "Lan")
	// three shipments on the air line: 6, 8 and 12 days on the way (promised 7–10)
	var ids []int64
	for i := 0; i < 3; i++ {
		p := s.stored(t, c, 1000, 0, 0)
		placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
			How: "pickup", PointID: s.point})
		noErr(t, err)
		_, err = a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}}, s.staff)
		noErr(t, err)
		ids = append(ids, placed.OrderID)
	}
	for i, d := range []int{6, 8, 12} {
		_, err := a.DB.Exec(ctx, `UPDATE parcel_shipments SET departed_at = now() - interval '30 days',
			arrived_at = now() - interval '30 days' + make_interval(days => $2) WHERE order_id=$1`, ids[i], d)
		noErr(t, err)
	}
	info, err := a.ParcelStore(ctx, s.slug, "", "")
	noErr(t, err)
	var air *app.ParcelLine
	for _, l := range info.Lines {
		if l.ID == s.air {
			air = l
		}
	}
	// the middle of 6, 8, 12 is 8; on time (≤ 10 days) 2 of 3 = 67%
	if air == nil || air.Stats.Count != 3 || air.Stats.Median == nil || *air.Stats.Median != 8 || *air.Stats.OnTime != 67 {
		t.Fatalf("air line stats %+v", air)
	}
	// the reference prices on the store's page, hand-worked:
	//	air 1 kg 300.00; 2 kg 300.00 + 2 × 120.00 = 540.00; 5 kg + 8 × 120.00 = 1,260.00; 10 kg + 18 × 120.00 = 2,460.00
	//	sea 1 and 2 kg at the least 3 kg: 3 × 95.00 = 285.00; 5 kg 475.00; 10 kg (up to 10 kg) 950.00
	//	bulky 0.1 m³ 900.00; 0.5 m³ 4,500.00; 1 m³ 9,000.00
	for _, c := range []struct {
		line int64
		want []app.LineRef
	}{{s.air, []app.LineRef{{G: 1000, Total: 30000}, {G: 2000, Total: 54000}, {G: 5000, Total: 126000}, {G: 10000, Total: 246000}}},
		{s.sea, []app.LineRef{{G: 1000, Total: 28500}, {G: 2000, Total: 28500}, {G: 5000, Total: 47500}, {G: 10000, Total: 95000}}},
		{s.bulky, []app.LineRef{{CC: 100000, Total: 90000}, {CC: 500000, Total: 450000}, {CC: 1000000, Total: 900000}}}} {
		for _, l := range info.Lines {
			if l.ID == c.line && !slices.Equal(l.Refs, c.want) {
				t.Fatalf("%s refs %+v, hand-worked %+v", l.Name, l.Refs, c.want)
			}
		}
	}
	if info.Shipped90 != 3 || !info.Checked || info.Door == nil || info.Rules == nil || info.Reviews == nil {
		t.Fatalf("home %+v", info)
	}
	l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "QX", Sort: "days", Mode: "air"})
	noErr(t, err)
	if len(l.Offers) != 1 || l.Offers[0].Shipped90 != 3 {
		t.Fatalf("days %v", offerKeys(l))
	}
	// a second store, nothing sent: 综合 puts the first ahead on the same prices
	s2 := shipShop(t, "QX")
	l, err = a.ShipCompare(ctx, app.ShipQuery{Country: "QX", Mode: "air"})
	noErr(t, err)
	if len(l.Offers) < 2 || l.Offers[0].Slug != s.slug || l.Offers[1].Slug != s2.slug {
		t.Fatalf("综合 %v", offerKeys(l))
	}
}

// The next time a line leaves: Tuesdays and Fridays, paid by 18:00 the day
// before, on the warehouse's clock (Beijing).
func TestParcelNextDeparture(t *testing.T) {
	sh, _ := time.LoadLocation("Asia/Shanghai")
	l := &app.ParcelLine{DepartDays: []int{2, 5}, CutoffDays: 1, CutoffTime: "18:00"}
	// Monday 7 December 2026, 17:00: Tuesday's, by today 18:00
	d := app.NextDeparture(l, sh, time.Date(2026, 12, 7, 17, 0, 0, 0, sh))
	if d == nil || d.On != "2026-12-08" || !d.PayBy.Equal(time.Date(2026, 12, 7, 18, 0, 0, 0, sh)) {
		t.Fatalf("before the cut-off %+v", d)
	}
	// 19:00: Tuesday's is missed, Friday's by Thursday 18:00
	d = app.NextDeparture(l, sh, time.Date(2026, 12, 7, 19, 0, 0, 0, sh))
	if d == nil || d.On != "2026-12-11" || !d.PayBy.Equal(time.Date(2026, 12, 10, 18, 0, 0, 0, sh)) {
		t.Fatalf("after the cut-off %+v", d)
	}
	// Friday 11 December 20:00, the next is Tuesday the 15th; no days set: none
	d = app.NextDeparture(l, sh, time.Date(2026, 12, 11, 20, 0, 0, 0, sh))
	if d == nil || d.On != "2026-12-15" {
		t.Fatalf("over the weekend %+v", d)
	}
	if app.NextDeparture(&app.ParcelLine{}, sh, time.Now()) != nil {
		t.Fatal("a line with no days has no next departure")
	}
}

// What may not be sent (§6.2): the table for every country and QW's own,
// the store's own on top; no grey clearance in what a store writes (§6.3).
func TestParcelRulesAndWords(t *testing.T) {
	ctx, a := context.Background(), testApp
	shipCountry(t, "QW")
	s := shipShop(t, "QW")
	adm := adminActor(t)
	r, err := a.SaveParcelRule(ctx, 0, app.ParcelRule{CountryCode: "qw", Kind: "ban", Name: "槟榔", NameEn: "Betel nut", Active: true}, adm)
	noErr(t, err)
	t.Cleanup(func() { _ = a.DeleteParcelRule(context.Background(), r.ID, adm) })
	_, err = a.SaveParcelRule(ctx, 0, app.ParcelRule{CountryCode: "QW", Kind: "limit", Goods: "general", Name: "x", Active: true}, adm)
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveStoreParcelRule(ctx, s.branchID, 0, app.StoreParcelRule{Name: "整箱香烟", Note: "我们的线路都不收"}, s.owner)
	noErr(t, err)
	info, err := a.ParcelStore(ctx, s.slug, "", "")
	noErr(t, err)
	last := info.Rules.Ban[len(info.Rules.Ban)-1]
	if last.Name != "槟榔" || info.Rules.Ban[0].Name != "枪支弹药和仿真枪" || len(info.Rules.Store) != 1 || info.Rules.Store[0].Name != "整箱香烟" {
		t.Fatalf("rules %+v", info.Rules)
	}
	for _, lim := range info.Rules.Limit {
		if lim.Goods == "" || lim.Goods == "general" {
			t.Fatalf("limited without its kind %+v", lim)
		}
	}
	// other countries do not see QW's
	l, err := a.ShipCompare(ctx, app.ShipQuery{Country: "QY"})
	noErr(t, err)
	for _, b := range l.Rules.Ban {
		if b.Name == "槟榔" {
			t.Fatal("QW's rule shows in QY")
		}
	}

	// grey clearance
	line := app.ParcelLine{WarehouseID: s.wh, Name: "空运灰清专线", Mode: "air", DaysMin: 5, DaysMax: 8, Customs: "包清关",
		Goods: []string{"general"}, Plan: s.airPlan, Active: true}
	_, err = a.SaveParcelLine(ctx, s.branchID, 0, line, s.owner)
	wantCode(t, err, "PARCEL_WORDS")
	line.Name, line.Customs = "空运特快", "包过，免 查验"
	_, err = a.SaveParcelLine(ctx, s.branchID, 0, line, s.owner)
	wantCode(t, err, "PARCEL_WORDS")
	line.Customs = "我们统一报关，包税"
	_, err = a.SaveParcelLine(ctx, s.branchID, 0, line, s.owner)
	noErr(t, err)
	intro := "专走 Grey Clearance，便宜"
	_, err = a.SaveSettings(ctx, s.branchID, app.SettingsInput{Name: "鹏程集运", AcceptTimeoutMinutes: 10, DeliveryEnabled: true,
		PickupEnabled: true, OpenTime: "00:00", CloseTime: "00:00", Intro: &intro})
	wantCode(t, err, "PARCEL_WORDS")
	_, err = a.SaveStoreParcelRule(ctx, s.branchID, 0, app.StoreParcelRule{Name: "走私品"}, s.owner)
	wantCode(t, err, "PARCEL_WORDS")
}

// The usual lines, off and without prices; a line is turned on once priced.
func TestParcelExamples(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newParcelShop(t)
	n, err := a.AddParcelExamples(ctx, s.branchID, s.owner)
	noErr(t, err)
	// the shop has the three by name already
	if n != 0 {
		t.Fatalf("added %d over the same names", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE parcel_lines SET name = name || ' 旧' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	n, err = a.AddParcelExamples(ctx, s.branchID, s.owner)
	noErr(t, err)
	lines, err := a.ParcelLines(ctx, s.branchID)
	noErr(t, err)
	if n != 3 || len(lines) != 6 {
		t.Fatalf("added %d, lines %d", n, len(lines))
	}
	var air *app.ParcelLine
	for _, l := range lines {
		if l.Name == "空运普货" {
			air = l
		}
	}
	if air == nil || air.Active || air.Plan.FirstPrice != 0 || air.Plan.Divisor != 6000 {
		t.Fatalf("example air %+v", air)
	}
	air.Active = true
	_, err = a.SaveParcelLine(ctx, s.branchID, air.ID, *air, s.owner)
	wantCode(t, err, "LINE_UNPRICED")
	air.Plan.FirstPrice, air.Plan.ExtraPrice = 28000, 11000
	_, err = a.SaveParcelLine(ctx, s.branchID, air.ID, *air, s.owner)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_warehouses SET active=false WHERE id=$1`, s.wh)
	noErr(t, err)
	_, err = a.AddParcelExamples(ctx, s.branchID, s.owner)
	wantCode(t, err, "NO_WAREHOUSE")
}

// 寄快递 for search engines: the comparison's first screen in plain HTML,
// in the sitemap; a country with no forwarder is not indexed.
func TestParcelShipPage(t *testing.T) {
	ctx, a := context.Background(), seoApp(t)
	shipCountry(t, "QV")
	s := shipShop(t, "QV")
	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/ship/qv", "zh")
	noErr(t, err)
	if h == nil || h.Robots != "" || !strings.Contains(h.Body, "/mall/s/"+s.slug) || !strings.Contains(h.Body, "空运普货") ||
		!strings.Contains(h.Body, "₱9,000/m³") || !strings.Contains(h.Title, "集运商家比价") || !app.IsPublicPage("/th/ship/qv") || !app.IsPublicPage("/ship") {
		t.Fatalf("page %+v", h)
	}
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/ship", "en")
	noErr(t, err)
	if h == nil || !strings.Contains(h.Body, "/ship/qv") {
		t.Fatalf("the countries %+v", h)
	}
	if doc := sitemapDoc(t, a, "/sitemap-mall.xml"); !strings.Contains(doc, "https://order.test/ship/qv</loc>") {
		t.Fatal("not in the sitemap")
	}
	h, err = a.PageHead(ctx, "https://order.test", "order.test", "/ship/qu", "en")
	noErr(t, err)
	if h == nil || h.Robots == "" {
		t.Fatalf("no forwarder, indexed: %+v", h)
	}
}
