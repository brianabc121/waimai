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
