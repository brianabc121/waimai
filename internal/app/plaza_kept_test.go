package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// With the server keeping what every reading of the plaza asks for, a page
// is not read anew from what another process wrote in the last half minute;
// a change made here is there at once: the rules, the city, the tags. A
// reader's city is written down when it is another one alone (PF15, PF16).
func TestPlazaKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	b := newBusyCity(t, 40)
	admin := adminActor(t)
	testApp.KeepPlaza(true)
	t.Cleanup(func() { testApp.KeepPlaza(false) })
	read := func() *app.PlazaPage {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: b.ann}, b.home, app.PlazaQuery{Tab: "new", Lang: "zh"})
		noErr(t, err)
		return page
	}
	line := func() (at string) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT ctid::text || xmin::text FROM community_profiles WHERE customer_id = $1`, b.ann).Scan(&at))
		return at
	}
	first := read()
	if !first.HotTab {
		t.Fatal("the city has no 热门 to begin with")
	}
	was := line()
	tamper(t, `UPDATE plazas SET name = '改了名' WHERE id = $1`, b.home)
	if p := read(); p.City.Name != first.City.Name {
		t.Errorf("read anew: %q, was %q", p.City.Name, first.City.Name)
	}
	if now := line(); now != was {
		t.Errorf("the reader's line was written again with the city the same: %s, was %s", now, was)
	}
	noErr(t, testApp.SetPlazaState(ctx, admin, b.home, app.PlazaStateIn{State: "normal"}))
	if p := read(); p.City.Name != "改了名" {
		t.Errorf("after the platform changed the city: %q", p.City.Name)
	}
	heatRules(t, func(r *app.HeatRules) { r.HotTab = false })
	if read().HotTab {
		t.Error("the platform took 热门 away, and it is there still")
	}
}
