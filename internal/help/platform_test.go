package help

import (
	"encoding/json"
	"slices"
	"testing"
)

// What the platform adds (§11.4, ZS28, ZS47): its words reach the entries
// they are for, in the served catalog and in the server's own pick; its own
// entries are entries like the files'; a paused tip is not served. The
// files' catalog is the same as before.
func TestOverlay(t *testing.T) {
	files, v, err := JSON("merchant")
	if err != nil {
		t.Fatal(err)
	}
	if b, v2, _ := JSONWith(nil, "merchant"); string(b) != string(files) || v2 != v {
		t.Fatal("nothing added: the files as they are")
	}
	tips, _ := TipsOf("merchant")
	if len(tips) == 0 {
		t.Fatal("the merchant's tips")
	}
	paused := tips[0].ID
	ov := &Overlay{Version: "7",
		Words:   map[string]map[string]map[string][]string{"merchant": {"m.p.menu": {"zh": {"沽清单子奇怪说法"}, "th": {"คำแปลกๆ"}}}},
		Entries: map[string][]Entry{"merchant": {{ID: PlatformID("merchant", 3), Kind: KFAQ, Title: Text{"zh": "为什么顾客看不到我的店", "en": "Why customers cannot see my store"}, Say: Text{"zh": "看看这几处"}, Related: []string{"m.p.menu"}, Words: map[string][]string{"zh": {"看不到我的店"}}}}},
		Paused:  map[string]bool{paused: true},
	}
	b, v2, err := JSONWith(ov, "merchant")
	if err != nil || v2 != v+".7" {
		t.Fatalf("version: %q %v", v2, err)
	}
	var got Served
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var menu, mine *Entry
	for i := range got.Entries {
		switch got.Entries[i].ID {
		case "m.p.menu":
			menu = &got.Entries[i]
		case "m.pf.3":
			mine = &got.Entries[i]
		}
	}
	if menu == nil || !slices.Contains(menu.Words["zh"], "沽清单子奇怪说法") || !slices.Contains(menu.Words["th"], "คำแปลกๆ") || mine == nil || mine.Kind != KFAQ {
		t.Fatalf("served: %+v %+v", menu, mine)
	}
	if slices.ContainsFunc(got.Tips, func(x Tip) bool { return x.ID == paused }) || len(got.Tips) != len(tips)-1 || len(got.Texts) == 0 {
		t.Fatalf("tips: %d of %d, texts %d", len(got.Tips), len(tips), len(got.Texts))
	}
	// the files' catalog did not change
	if f := EntryOf("merchant", "m.p.menu"); slices.Contains(f.Words["zh"], "沽清单子奇怪说法") || EntryOf("merchant", "m.pf.3") != nil {
		t.Fatal("the files changed")
	}
	if e := EntryIn(ov, "merchant", "m.pf.3"); e == nil || PlatformN("merchant", e.ID) != 3 || PlatformN("merchant", "m.p.menu") != 0 {
		t.Fatal("the platform's entry by its id")
	}
	// the server's own pick knows them
	if f := FindIn(ov, "merchant", "沽清单子奇怪说法", "zh", "", 3); len(f) == 0 || f[0].E.ID != "m.p.menu" {
		t.Fatalf("a platform's word: %+v", f)
	}
	if f := FindIn(ov, "merchant", "顾客为什么看不到我的店", "zh", "", 3); len(f) == 0 || f[0].E.ID != "m.pf.3" {
		t.Fatalf("a platform's entry: %+v", f)
	}
	if f := Find("merchant", "沽清单子奇怪说法", "zh", "", 3); len(f) > 0 && f[0].E.ID == "m.p.menu" && f[0].Score > 0.9 {
		t.Fatalf("without it: %+v", f)
	}
	// alike questions
	if Similar("怎么把店铺海报打印出来", "店铺海报怎么打印") < 0.5 || Similar("怎么改地址", "优惠券过期了") > 0.2 {
		t.Fatal("alike")
	}
}

// The platform's own tips and calendar (§12.9): its tip is served with what
// it says, a paused one is not, its id is known by IsTipIn; the calendar is
// the platform's when it changed it, and its greetings come with the texts.
func TestOverlayTips(t *testing.T) {
	hols, err := Holidays()
	if err != nil || len(hols) < 6 {
		t.Fatalf("the files' holidays: %d %v", len(hols), err)
	}
	eid := slices.IndexFunc(hols, func(h Holiday) bool { return h.ID == "h.eid" })
	if eid < 0 || !slices.Contains(hols[eid].Countries, "MY") || len(hols[0].Countries) != 0 {
		t.Fatal("eid in its countries, the new year everywhere")
	}
	id := PlatformTipID("merchant", 5)
	if id != "t.m.pf.5" || PlatformTipKey(5) != "fh.tip.pf.5" {
		t.Fatal(id)
	}
	if s, n := PlatformTipN(id); s != "merchant" || n != 5 {
		t.Fatal("the tip by its id")
	}
	if s, n := PlatformTipN("t.m.menu.import"); s != "" || n != 0 {
		t.Fatal("a file's tip is not the platform's")
	}
	mine := Tip{ID: id, Kind: TNews, Text: PlatformTipKey(5), Go: "m.p.menu", From: "2026-12-25", Until: "2027-01-31", For: &For{Kinds: []string{"services"}}}
	quiet := Tip{ID: PlatformTipID("merchant", 6), Kind: TTrick, Text: PlatformTipKey(6)}
	ov := &Overlay{Version: "9",
		Tips:     map[string][]Tip{"merchant": {mine, quiet}},
		Paused:   map[string]bool{quiet.ID: true},
		Holidays: []Holiday{{ID: "h.spring", Days: []string{"2027-02-06"}, Hat: "party", Text: "fh.hol.spring", Countries: []string{"PH"}}, {ID: PlatformHolidayID(2), Days: []string{"06-12"}, Hat: "party", Text: PlatformHolidayKey(2), Countries: []string{"PH"}}},
		Texts: map[string]Text{
			PlatformTipKey(5): {"zh": "预约到店有新的排班表了", "en": "Bookings have a new rota"}, PlatformTipKey(6): {"zh": "停着的"},
			PlatformHolidayKey(2): {"zh": "独立日快乐！", "en": "Happy Independence Day!"},
		},
	}
	b, _, err := JSONWith(ov, "merchant")
	if err != nil {
		t.Fatal(err)
	}
	var got Served
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(got.Tips, func(x Tip) bool { return x.ID == id })
	if at < 0 || got.Tips[at].Until != "2027-01-31" || got.Tips[at].For == nil || got.Tips[at].For.Kinds[0] != "services" {
		t.Fatalf("the platform's tip: %+v", got.Tips)
	}
	if slices.ContainsFunc(got.Tips, func(x Tip) bool { return x.ID == quiet.ID }) || got.Texts[PlatformTipKey(6)] != nil {
		t.Fatal("a paused tip is not served, nor what it says")
	}
	if got.Texts[PlatformTipKey(5)]["en"] != "Bookings have a new rota" || got.Texts[PlatformHolidayKey(2)]["zh"] != "独立日快乐！" || got.Texts["fh.tip.m.import"] == nil {
		t.Fatalf("texts: %v", got.Texts[PlatformTipKey(5)])
	}
	if len(got.Holidays) != 2 || got.Holidays[0].Countries[0] != "PH" {
		t.Fatalf("the platform's calendar: %+v", got.Holidays)
	}
	if !IsTipIn(ov, id) || IsTip(id) || IsTipIn(nil, id) || !IsTipIn(ov, "t.m.menu.import") {
		t.Fatal("IsTipIn")
	}
	// another side has none of them
	b, _, _ = JSONWith(ov, "customer")
	var c Served
	_ = json.Unmarshal(b, &c)
	if slices.ContainsFunc(c.Tips, func(x Tip) bool { return x.ID == id }) || c.Texts[PlatformTipKey(5)] != nil || len(c.Holidays) != 2 {
		t.Fatal("the customer side")
	}
	if !HolidayDay("02-29") || !HolidayDay("2027-03-10") || HolidayDay("13-01") || HolidayDay("2027-3-10") {
		t.Fatal("HolidayDay")
	}
}
