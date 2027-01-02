package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The message assistant answers "明天下午 Ken 有空吗" with the free times
// the booking page shows, looked up by the code for the service, the person
// and the day, and the booking card from that day (docs/BOOKING_DESIGN.md
// §13, docs/SERVICE_DESIGN.md §12 第五批). It books nothing itself.
func TestAssistantFreeTimes(t *testing.T) {
	need(t)
	ctx := context.Background()
	clean := func() { _, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`) }
	clean()
	t.Cleanup(clean)
	a := settingsApp(t, config.Config{})
	_, err := a.AdminSaveSettings(ctx, adminActor(t), map[string]string{"ASSISTANT_ON": "true", "ASSISTANT_MODEL": "stub"})
	noErr(t, err)
	s := newHairShop(t)
	try := func(text string) *app.AssistTryOut {
		t.Helper()
		out, err := a.AssistTry(ctx, s.branchID, s.staff0().ID, "staff", "店员", tryIn(t, text))
		noErr(t, err)
		return out
	}
	// the booking page's free times, the part of the day kept, three picked
	// from the first to the last (by hand: the first, the middle, the last)
	want := func(item, staff int64, day int, from, to string) []string {
		t.Helper()
		d := s.day(day).Format("2006-01-02")
		days, err := a.BookingSlots(ctx, s.slug, app.SlotsInput{From: d, Days: 1, Lines: []app.ServiceLineInput{{Guest: 1, ItemID: item, StaffID: staff}}})
		noErr(t, err)
		in := []string{}
		for _, x := range days.Days {
			for _, hm := range x.Times {
				if hm >= from && hm < to {
					in = append(in, x.Day+" "+hm)
				}
			}
		}
		if len(in) < 3 {
			t.Fatalf("too few free times on day %d: %v", day, in)
		}
		return []string{in[0], in[(len(in)-1)/2], in[len(in)-1]}
	}

	// Ken, tomorrow afternoon: the cut (the first service he does)
	out := try("明天下午 Ken 有空吗？")
	times := want(s.cut, s.staff["Ken"], 1, "12:00", "18:00")
	if !strings.Contains(out.Reply, "Ken "+strings.Join(times, "、")+" 可以约男士剪发") {
		t.Fatalf("Ken tomorrow afternoon %v: %+v", times, out)
	}
	if len(out.Cards) != 1 || out.Cards[0].K != "svc" || out.Cards[0].ID != s.cut || out.Cards[0].B != s.staff["Ken"] ||
		out.Cards[0].D != times[0] {
		t.Fatalf("the booking card: %+v", out.Cards)
	}
	// the card shows its times from the reply's first
	views, err := a.CardViews(ctx, app.CardViewer{Kind: "customer"}, []app.CardRef{{K: "svc", ID: s.cut, B: s.staff["Ken"], D: out.Cards[0].D}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "ok" || views[0].D != out.Cards[0].D || views[0].Slots[0].Day+" "+views[0].Slots[0].Times[0] != times[0] {
		t.Fatalf("the card's times: %+v", views)
	}

	// the colour, the day after tomorrow in the morning, anyone
	out = try("染发后天上午有空位吗")
	times = want(s.colour, 0, 2, "00:00", "12:00")
	if !strings.Contains(out.Reply, "店里 "+strings.Join(times, "、")+" 可以约染发") || len(out.Cards) != 1 || out.Cards[0].ID != s.colour ||
		out.Cards[0].B != 0 {
		t.Fatalf("the colour %v: %+v", times, out)
	}

	// a question about something else looks nothing up
	if out := try("你们几点开门"); len(out.Cards) != 0 || strings.Contains(out.Reply, "可以约") {
		t.Fatalf("free times for the hours: %+v", out)
	}
}

// A class's free times are its sessions with places, as the timetable lists
// them; a full session is not offered.
func TestAssistantClassTimes(t *testing.T) {
	need(t)
	ctx := context.Background()
	clean := func() { _, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`) }
	clean()
	t.Cleanup(clean)
	a := settingsApp(t, config.Config{})
	_, err := a.AdminSaveSettings(ctx, adminActor(t), map[string]string{"ASSISTANT_ON": "true", "ASSISTANT_MODEL": "stub"})
	noErr(t, err)
	s := newClassShop(t)
	s.schedule(t, "Ana", "A", s.at(1, 10, 30), 10, 10, 1)
	full := s.schedule(t, "Ben", "B", s.at(1, 18, 0), 1, 1, 1)
	_, err = s.seat("+639170000001", full, false)
	noErr(t, err)
	out, err := a.AssistTry(ctx, s.branchID, s.staff0().ID, "staff", "店员", tryIn(t, "明天的流瑜伽团课还有位吗"))
	noErr(t, err)
	day := s.day(1).Format("2006-01-02")
	if !strings.Contains(out.Reply, "店里 "+day+" 10:30 可以约流瑜伽团课") || strings.Contains(out.Reply, "18:00") {
		t.Fatalf("the class tomorrow: %+v", out)
	}
	if len(out.Cards) != 1 || out.Cards[0].K != "svc" || out.Cards[0].ID != s.yoga {
		t.Fatalf("the class's card: %+v", out.Cards)
	}
	views, err := a.CardViews(ctx, app.CardViewer{Kind: "customer"}, []app.CardRef{{K: "svc", ID: s.yoga, D: day}}, "zh")
	noErr(t, err)
	if len(views) != 1 || views[0].State != "ok" || !views[0].Class || len(views[0].Slots) == 0 || views[0].Slots[0].Day != day ||
		views[0].Slots[0].Times[0] != "10:30" || len(views[0].Slots[0].Times) != 1 {
		t.Fatalf("the class card: %+v", views)
	}
}
