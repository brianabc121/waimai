package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func keptChannels(t *testing.T) {
	t.Helper()
	testApp.KeepPlaza(true)
	t.Cleanup(func() { testApp.KeepPlaza(false) })
}

// The plaza's bar asks once which channels a country has (SP1): one to look
// at only still shows, one put away does not, and with no country known all
// are there. What the platform changes shows at once, though it is kept.
func TestPlazaChannelsBar(t *testing.T) {
	need(t)
	ctx := context.Background()
	channelRules(t, nil)
	keptChannels(t)
	cc := newsCountry()
	admin := adminActor(t)
	bar := func(cc string) app.PlazaChannels {
		t.Helper()
		out, err := testApp.PlazaChannelsOf(ctx, cc)
		noErr(t, err)
		return out
	}
	all := app.PlazaChannels{News: true, Market: true, Jobs: true, Events: true, Yp: true, Homes: true}
	if got := bar(cc); got != all {
		t.Fatalf("a country nothing is set for: %+v", got)
	}
	if got := bar(""); got != all {
		t.Fatalf("no country known: %+v", got)
	}
	noErr(t, testApp.SetYpCountry(ctx, admin, cc, "off"))
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM yp_countries WHERE country_code = $1`, cc)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM house_countries WHERE country_code = $1`, cc)
	})
	if got := bar(cc); got.Yp || !got.Homes || !got.Events {
		t.Errorf("the directory put away: %+v", got)
	}
	noErr(t, testApp.SetYpCountry(ctx, admin, cc, "view"))
	if got := bar(cc); !got.Yp {
		t.Errorf("the directory to look at only: %+v", got)
	}
	// written past the app, as by another process: not till it is asked anew
	tamper(t, `INSERT INTO house_countries (country_code, mode) VALUES ($1, 'off')`, cc)
	if got := bar(cc); !got.Homes {
		t.Errorf("read anew: %+v", got)
	}
	testApp.PlazaChanged()
	if got := bar(cc); got.Homes {
		t.Errorf("after it was forgotten: %+v", got)
	}
}

// The directory's first page (SP3): what a city's readers see alike is
// worked out once in five minutes, the same as worked out anew; one paused,
// taken off or of a person the reader blocked is gone from the cards at
// once.
func TestYpHomeKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owners := []int64{old(t), old(t), old(t)}
	var shops []*app.SavedYp
	for i, slug := range []string{"chinese-restaurant", "hotpot-bbq", "chinese-restaurant"} {
		s, err := c.ypShop(t, owners[i], func(in *app.YpIn) {
			in.Category = slug
			if i == 0 {
				in.Extra = []string{"hotpot-bbq"}
			}
		})
		noErr(t, err)
		shops = append(shops, s)
	}
	fan, reader := old(t), old(t)
	for _, s := range shops {
		_, err := testApp.LikePost(ctx, fan, s.PostID, true)
		noErr(t, err)
	}
	home := func(who int64) *app.YpHome {
		t.Helper()
		out, err := testApp.YpHomeOf(ctx, who, c.plaza, nil)
		noErr(t, err)
		return out
	}
	codes := func(l []*app.YpCard) (out []string) {
		for _, e := range l {
			out = append(out, e.Code)
		}
		return out
	}
	counts := func(h *app.YpHome) map[string]int {
		out := map[string]int{}
		for _, top := range h.Categories {
			out[top.Slug] = top.Count
			for _, s := range top.Subs {
				out[s.Slug] = s.Count
			}
		}
		return out
	}
	was := home(reader)
	n := counts(was)
	// the first is in two of 美食's: once in each, once in 美食
	if was.Total != 3 || n["food"] != 3 || n["chinese-restaurant"] != 2 || n["hotpot-bbq"] != 2 {
		t.Fatalf("counted: total %d, %v", was.Total, n)
	}
	all := []string{shops[2].Code, shops[1].Code, shops[0].Code}
	if !slices.Equal(codes(was.New), all) || len(was.Top) != 3 {
		t.Fatalf("the newest %v, want %v; the most recommended %v", codes(was.New), all, codes(was.Top))
	}
	keptChannels(t)
	first := home(reader)
	if first.Total != was.Total || !slices.Equal(codes(first.New), all) || !slices.Equal(codes(first.Top), codes(was.Top)) {
		t.Fatalf("kept: %d %v %v, worked out anew: %d %v %v", first.Total, codes(first.New), codes(first.Top), was.Total, codes(was.New), codes(was.Top))
	}
	for k, v := range n {
		if got := counts(first)[k]; got != v {
			t.Errorf("%s: %d kept, %d anew", k, got, v)
		}
	}
	// a new one waits its five minutes; one paused is off the cards at once
	late, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	noErr(t, testApp.PauseYp(ctx, owners[1], shops[1].Code, true))
	h := home(reader)
	if got := codes(h.New); slices.Contains(got, late.Code) || slices.Contains(got, shops[1].Code) || len(got) != 2 {
		t.Errorf("one added, one paused: %v", got)
	}
	if slices.Contains(codes(h.Top), shops[1].Code) {
		t.Error("the paused one is still recommended")
	}
	// blocked by this reader: gone for them, there for others
	noErr(t, testApp.Block(ctx, reader, handleOf(t, owners[0]), true))
	if got := codes(home(reader).New); slices.Contains(got, shops[0].Code) {
		t.Errorf("of one they blocked: %v", got)
	}
	if got := codes(home(fan).New); !slices.Contains(got, shops[0].Code) {
		t.Errorf("for another reader: %v", got)
	}
	// its rules changed: worked out anew
	ypRules(t, func(r *app.YpRules) { r.NewDays = 30 })
	if h := home(fan); h.Total != 3 || !slices.Contains(codes(h.New), late.Code) {
		t.Errorf("after the platform changed something: %d %v", h.Total, codes(h.New))
	}
}

// The homes of a city by deal are counted once a minute (SP5).
func TestHousesHomeKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	who := h.lister(t)
	flat := h.listHome(t, who, h.homeIn(t, who))
	plaza := housePlaza(t, flat.Code)
	keptChannels(t)
	rent := func() int {
		t.Helper()
		out, err := testApp.HousesHomeOf(ctx, plaza, nil)
		noErr(t, err)
		return out.Rent
	}
	n := rent()
	if n < 1 {
		t.Fatalf("to rent: %d", n)
	}
	noErr(t, testApp.SetHousePhase(ctx, who, flat.Code, app.HousePhaseIn{Phase: "done"}))
	if got := rent(); got != n {
		t.Errorf("within the minute: %d, was %d", got, n)
	}
	// the channel shut by the platform: at once
	_, err := testApp.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "off"})
	noErr(t, err)
	if out, err := testApp.HousesHomeOf(ctx, plaza, nil); err != nil || out.Mode != "off" {
		t.Errorf("shut: %+v, %v", out, err)
	}
	_, err = testApp.SaveHouseCountry(ctx, adminActor(t), app.HouseCountry{Code: h.p.cc, Mode: "open"})
	noErr(t, err)
	if got := rent(); got != n-1 {
		t.Errorf("counted anew: %d, want %d", got, n-1)
	}
}

// The news' first page is kept half a minute for those who read the same
// place in the same language (SP4); one that goes out or is taken down
// shows at once.
func TestNewsHomeKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	ed, _ := newsEditor(t, false)
	keptChannels(t)
	has := func(id int64) bool {
		t.Helper()
		page, err := testApp.NewsHome(ctx, app.NewsViewer{Lang: "zh", Country: cc}, app.NewsQuery{})
		noErr(t, err)
		return slices.Contains(newsIDs(page.Items), id)
	}
	in := newsReport(t, ed, "local", cc, word("外国人年度报到"))
	id, err := testApp.SaveNews(ctx, ed, 0, in)
	noErr(t, err)
	if has(id) {
		t.Fatal("a draft on the first page")
	}
	st, err := testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("it went %s", st)
	}
	if !has(id) {
		t.Fatal("gone out, and not on the first page")
	}
	tamper(t, `UPDATE news_articles SET status = 'removed' WHERE id = $1`, id)
	if !has(id) {
		t.Error("read anew within the half minute")
	}
	testApp.PlazaChanged()
	if has(id) {
		t.Error("taken down, and there still")
	}
}

// The answers to a host's questions are forgotten 90 days after, by the
// worker's cleaning, not on each tick of the meetups' clock (SP6).
func TestClearMeetupAnswers(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host, bob := old(t), old(t)
	m, err := c.start(t, host, nil)
	noErr(t, err)
	_, err = testApp.JoinMeetup(ctx, bob, m.ID, app.MeetupJoinIn{})
	noErr(t, err)
	tamper(t, `UPDATE meetup_people SET answers = '["吃辣"]' WHERE meetup_id = $1 AND customer_id = $2`, m.ID, bob)
	kept := func() (n int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM meetup_people WHERE meetup_id = $1 AND answers IS NOT NULL`, m.ID).Scan(&n))
		return n
	}
	_, err = testApp.ClearMeetupAnswers(ctx)
	noErr(t, err)
	if kept() != 1 {
		t.Fatal("forgotten before its time")
	}
	tamper(t, `UPDATE meetups SET starts_at = now() - interval '92 days', closes_at = now() - interval '93 days', ends_at = now() - interval '91 days', ended_at = now() - interval '91 days' WHERE id = $1`, m.ID)
	n, err := testApp.ClearMeetupAnswers(ctx)
	noErr(t, err)
	if n < 1 || kept() != 0 {
		t.Fatalf("91 days after: %d cleared, %d left", n, kept())
	}
}
