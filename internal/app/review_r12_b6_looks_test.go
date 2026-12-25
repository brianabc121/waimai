package app_test

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review R12 (main d70f746), the sixth batch: a group's own posts, the
// stores' looks and the search for a number (docs/reviews/R12-d70f746.md §7.6).

// B38…-7: a waiting group post moved by way of a day whose reminder is
// taken holds one again on a day that has it.
func TestReviewR12B6ReminderComesBack(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r) })
	s := newStore(t, false)
	g, _, _ := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	day := func(n int) *time.Time { x := time.Now().Add(time.Duration(n) * 24 * time.Hour); return &x }
	_, err := groupPost(t, s, "占了三天后的提醒 "+word("p"), app.PostIn{PublishAt: day(3)}, g)
	noErr(t, err)
	mine, err := groupPost(t, s, "要改时间的 "+word("p"), app.PostIn{PublishAt: day(2)}, g)
	noErr(t, err)
	quiet, err := groupPost(t, s, "不要提醒的 "+word("p"), app.PostIn{PublishAt: day(4), Ping: ptr(false)}, g)
	noErr(t, err)
	ping := func(id int64) (on bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT ping FROM post_groups WHERE post_id=$1 AND group_id=$2`, id, g).Scan(&on))
		return on
	}
	move := func(id int64, n int) {
		t.Helper()
		noErr(t, a.EditPost(ctx, s.branchID, id, app.PostIn{Body: "改时间 " + word("p"), Audience: "groups", PublishAt: day(n)}))
	}
	if !ping(mine) || ping(quiet) {
		t.Fatalf("written: %v, asked for none: %v", ping(mine), ping(quiet))
	}
	move(mine, 3)
	if ping(mine) {
		t.Fatal("two reminders on one day")
	}
	move(mine, 5)
	if !ping(mine) {
		t.Fatal("moved on to a day with none, the reminder the store asked for is lost")
	}
	move(quiet, 6)
	if ping(quiet) {
		t.Fatal("a reminder nobody asked for")
	}
}

// B38…-8: a group post taken down while it waited for its video gives the
// day's room back: the post, the reminder and the offer.
func TestReviewR12B6PostGoneBeforeItWasOut(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r) })
	videoRules(t, func(r *app.VideoRules) {})
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	g, _, _ := newGroup(t, s, owner, app.GroupIn{})
	v, err := a.BeginStoreVideo(ctx, sender(t, s), vidIn("local", 1<<20, 3, 1))
	noErr(t, err)
	t.Cleanup(func() { tamper(t, `UPDATE videos SET state='failed' WHERE id=$1`, v.ID) })
	room := func() app.GroupPostRoom {
		t.Helper()
		d, err := a.StoreGroups(ctx, s.branchID, owner)
		noErr(t, err)
		for _, x := range d.Groups {
			if x.ID == g {
				return x.Posts
			}
		}
		t.Fatal("no such group on the desk")
		return app.GroupPostRoom{}
	}
	before := room()
	id, err := groupPost(t, s, "后厨的视频 "+word("p"), app.PostIn{Media: []app.PostMedia{{T: "video", Video: v.ID, W: 1280, H: 720}}}, g)
	noErr(t, err)
	if st := postStatus(t, "post", id); st != "preparing" {
		t.Fatalf("waits for its video: %s", st)
	}
	if r := room(); r.Left != before.Left-1 || r.Pings != before.Pings-1 {
		t.Fatalf("waiting it takes its room: %+v, before %+v", r, before)
	}
	noErr(t, a.DeletePost(ctx, s.branchID, id))
	if r := room(); r != before {
		t.Fatalf("taken down before it was out: %+v, before %+v", r, before)
	}
	// one that was out keeps the room it took
	id, err = groupPost(t, s, "发出去又删掉的 "+word("p"), app.PostIn{}, g)
	noErr(t, err)
	noErr(t, a.DeletePost(ctx, s.branchID, id))
	if r := room(); r.Left != before.Left-1 || r.Pings != before.Pings-1 {
		t.Fatalf("taken down after it was out: %+v, before %+v", r, before)
	}
}

// ownTemplate puts a template of the test's own on the platform.
func ownTemplate(t *testing.T, key, state string) {
	t.Helper()
	ctx, a := context.Background(), need(t)
	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = key, "0.1.0", "测试模板"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM theme_stats_hourly WHERE theme = $1`, `DELETE FROM themes WHERE key = $1`,
			`DELETE FROM store_themes WHERE published->>'theme' = $1 OR draft->>'theme' = $1`} {
			_, _ = a.DB.Exec(context.Background(), q, key)
		}
		_ = a.LoadThemePresets(context.Background())
	}
	clean()
	t.Cleanup(func() { app.Themes = app.Themes[:at]; clean() })
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state = $2, state_before = $2, listed_version = '0.1.0', listed_at = now() WHERE key = $1`, key, state)
	noErr(t, err)
}

// B38…-5: a colour scheme the platform put away is not picked anew: neither
// by going back to a look published before, nor in a look the head office
// hands down.
func TestReviewR12B6SchemePutAwayStaysAway(t *testing.T) {
	ctx, a := context.Background(), need(t)
	ownTemplate(t, "putaway", "listed")
	admin := adminActor(t)
	c := newChain(t)
	boss := c.scope(t, c.boss)
	makati := c.branchID
	owner := app.Actor{Type: "staff", ID: c.boss.ID}
	tokens := maps.Clone(app.Themes[0].Presets[0].Tokens)
	maps.Copy(tokens, map[string]any{"brand": "#2B8A3E", "accent": "#a5480b"})
	p, err := a.AdminAddThemePreset(ctx, admin, "putaway", app.ThemePresetInput{Name: map[string]string{"zh": "森林绿", "en": "Forest"}, Tokens: tokens})
	noErr(t, err)
	look := func(preset string) app.ThemeLook { return app.ThemeLook{Theme: "putaway", Preset: preset} }
	publish := func(preset string) {
		t.Helper()
		noErr(t, a.SaveThemeDraft(ctx, makati, 0, "delivery", look(preset)))
		noErr(t, a.PublishTheme(ctx, makati, 0, "delivery", owner))
	}
	publish(p.Key)
	h, err := a.ThemeHistory(ctx, makati, 0, "delivery")
	noErr(t, err)
	green := h[0].ID
	publish(app.Themes[0].Presets[0].Key)
	hq := func(preset string) error {
		l := look(preset)
		return a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "suggest", Value: app.SettingValue{Look: &l}}})
	}
	noErr(t, a.AdminSetThemePreset(ctx, admin, "putaway", p.Key, app.ThemePresetInput{Name: map[string]string{"zh": "森林绿", "en": "Forest"}, Hidden: true}))
	wantCode(t, a.RestoreTheme(ctx, makati, 0, "delivery", green, owner), "THEME_PRESET_GONE")
	wantCode(t, hq(p.Key), "THEME_PRESET_GONE")
	// offered again, both may; put away once handed down, it goes on
	noErr(t, a.AdminSetThemePreset(ctx, admin, "putaway", p.Key, app.ThemePresetInput{Name: map[string]string{"zh": "森林绿", "en": "Forest"}}))
	noErr(t, a.RestoreTheme(ctx, makati, 0, "delivery", green, owner))
	noErr(t, hq(p.Key))
	noErr(t, a.AdminSetThemePreset(ctx, admin, "putaway", p.Key, app.ThemePresetInput{Name: map[string]string{"zh": "森林绿", "en": "Forest"}, Hidden: true}))
	l := look(p.Key)
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock", Value: app.SettingValue{Look: &l}}}))
}

// B38…-10: pages asking at once for a colour scheme just added elsewhere
// all wait for the one reading them.
func TestReviewR12B6SchemeAskedForAtOnce(t *testing.T) {
	ctx, a := context.Background(), need(t)
	noErr(t, a.LoadThemePresets(ctx))
	app.ForgetThemePresetAsk()
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `LOCK TABLE theme_presets IN ACCESS EXCLUSIVE MODE`)
	noErr(t, err)
	var wg sync.WaitGroup
	var mu sync.Mutex
	read := 0
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if app.AskThemePresets() {
				mu.Lock()
				read++
				mu.Unlock()
			}
		}()
	}
	time.Sleep(200 * time.Millisecond) // all of them are asking by now
	noErr(t, tx.Rollback(ctx))
	wg.Wait()
	if read != 6 {
		t.Fatalf("%d of 6 looked again once they were read", read)
	}
}

// B38…-11: a template on trial broken for guests of two stores, each behind
// one address: nothing is switched off, and the platform is told that it may
// well be broken, not that the counts look made up.
func TestReviewR12B6TrialBrokenAtFewStores(t *testing.T) {
	ctx, a := context.Background(), need(t)
	ownTemplate(t, "tryme", "trial")
	for range 2 {
		_, err := a.DB.Exec(ctx, `INSERT INTO theme_trials (theme, branch_id, ends_at) VALUES ('tryme', $1, now() + interval '7 days')`, newStore(t, false).branchID)
		noErr(t, err)
	}
	hour := time.Now().UTC().Truncate(time.Hour)
	now := hour.Add(10 * time.Minute)
	st := a.NewThemeStats(t.Logf)
	st.Now = func() time.Time { return now }
	for i := range 2 {
		for range 5 { // 2 × 5 × 25 = 250 opens, 10 of them broken: 4 %
			if n := st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "tryme", Version: "0.1.0", Opens: 25, Fallbacks: 1}}},
				fmt.Sprintf("203.0.113.%d", i+1)); n != 1 {
				t.Fatalf("counted %d", n)
			}
		}
	}
	noErr(t, st.Flush(ctx))
	_, err := a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	d, err := a.AdminTheme(ctx, "tryme")
	noErr(t, err)
	if d.State == app.ThemeBlocked || len(d.Alerts) != 1 || d.Alerts[0].Kind != "few_sources" || d.Alerts[0].Facts["trial_stores"] != float64(2) {
		t.Fatalf("on trial at two stores: %s %+v", d.State, d.Alerts)
	}
	if text := d.Alerts[0].Text(); !strings.Contains(text, "可能真的坏了") || strings.Contains(text, "伪造") {
		t.Fatalf("the platform is told: %s", text)
	}
}

// B38…-9: the end of a number that reads as 00, a code and a 0 finds the
// number; half a number written with 00 and its code still does too.
func TestReviewR12B6EndOfANumberWithZeros(t *testing.T) {
	ctx, a := context.Background(), need(t)
	s := newStore(t, false)
	phone := "+63917900" + "6301"
	_, err := a.DB.Exec(ctx, `INSERT INTO store_members (branch_id, brand_id, member_no, status, phone, name, source)
		VALUES ($1, $2, 900001, 'active', $3, '尾号带零', 'staff')`,
		s.branchID, brandOf(t, s.branchID), phone)
	noErr(t, err)
	for _, q := range []string{"006301", "0063 0917 90", "0063 917 900", "6301"} {
		list, err := a.ListMembers(ctx, app.MemberFilter{BranchID: s.branchID, Q: q})
		noErr(t, err)
		if len(list.Items) != 1 || list.Items[0].Phone != phone {
			t.Errorf("%q finds %d of the members, want the one", q, len(list.Items))
		}
		if found, err := a.SearchMembers(ctx, s.branchID, brandOf(t, s.branchID), q); err != nil || len(found) != 1 {
			t.Errorf("%q at the desk finds %d of the members: %v", q, len(found), err)
		}
	}
}

// F12-10: a store with reviews, all of them older than the rules count, has
// the default stars but is no new store: the mall is told somebody has
// reviewed it.
func TestReviewR12B6MallRated(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	// far out at sea, where no other test puts a store
	at := app.LatLng{-52.4, 151.9}
	old, fresh := newStore(t, false), newStore(t, false)
	for _, s := range []*store{old, fresh} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET mall_listed=true, lat=$2, lng=$3 WHERE id=$1`, s.branchID, at[0]+0.01, at[1])
		noErr(t, err)
	}
	o := old.place(t, "pickup", []app.QuoteLineInput{{ItemID: old.tea, Qty: 1}})
	_, err := a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, display_name, created_at)
		VALUES ($1, $2, 4, 4, 4, '顾客', now() - interval '200 days')`, old.branchID, o.ID)
	noErr(t, err)
	list, err := a.MallStores(ctx, app.MallQuery{At: &at})
	noErr(t, err)
	got := map[string]*app.MallStore{}
	for i, s := range list.Stores {
		got[s.Slug] = &list.Stores[i]
	}
	if s := got[old.slug]; s == nil || !s.Rated || !s.RatingDefault {
		t.Fatalf("reviewed long ago: %s", toJSON(t, s))
	}
	if s := got[fresh.slug]; s == nil || s.Rated || !s.RatingDefault {
		t.Fatalf("never reviewed: %s", toJSON(t, s))
	}
}
