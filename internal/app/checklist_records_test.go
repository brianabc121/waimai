package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The third batch of the daily checklists (docs/CHECKLIST_DESIGN.md §9.3–9.5,
// §10, §16): what looks wrong is flagged and only managers see which rule;
// an item done by scanning its code; one done offline and sent later; the
// records, their export and photo wall; the numbers; several stores; the
// platform's templates; the store's line on the platform; the column of the
// in-store work summary.

func flagsOf(r *app.CkRun, name string) []string {
	for _, m := range r.Marks {
		if m.Name == name {
			return m.Flags
		}
	}
	return nil
}

func hasFlag(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func TestChecklistRecords(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	// yesterday, so that what counts "the last 7 days" by the real clock sees it
	f.day = time.Now().In(f.loc).AddDate(0, 0, -1).Format("2006-01-02")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='09:00', close_time='22:00', lat=14.55, lng=121.02 WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	near, far := app.LatLng{14.5501, 121.0201}, app.LatLng{14.56, 121.02} // ~15 m, ~1.1 km

	items := []app.ChecklistItem{{Name: "冷藏柜温度", Method: "number", Unit: "°C"}, {Name: "洗手间", Method: "photo", MinPhotos: 1, MaxPhotos: 2},
		{Name: "后门", Method: "scan"}}
	for _, n := range []string{"k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8", "k9", "关灯"} {
		items = append(items, app.ChecklistItem{Name: n, Method: "tick"})
	}
	c, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "巡查", DaysKind: "daily", Anchor: "fixed", StartAt: "09:00",
		DueMin: 60, CloseMin: 120, GraceMin: 10, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: items})
	noErr(t, err)
	code := c.Items[2].ScanCode
	if len(code) != 8 || c.Items[0].ScanCode != "" {
		t.Fatalf("scan code: %+v", c.Items[:3])
	}
	// saved again, the code stays (it is stuck on the wall)
	c2, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, *c)
	noErr(t, err)
	if c2.Items[2].ScanCode != code {
		t.Fatalf("code changed: %s → %s", code, c2.Items[2].ScanCode)
	}
	// seven times a day of a number and a photo: the same number, the same photo
	temp, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "温度", DaysKind: "daily", Anchor: "fixed",
		Times: []string{"10:00", "11:00", "12:00", "13:00", "14:00", "15:00", "16:00"}, DueMin: 30, CloseMin: 30, GraceMin: 10,
		Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "冷冻柜", Method: "number", Unit: "°C"}, {Name: "冷冻柜照片", Method: "photo", MinPhotos: 1, MaxPhotos: 1}}})
	noErr(t, err)
	if len(temp.Times) != 7 {
		t.Fatalf("times: %v", temp.Times)
	}
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:01"), "巡查")
	byName := map[string]app.CkMark{}
	for _, m := range r.Marks {
		byName[m.Name] = m
	}

	// a scan item is done by scanning its code, nothing else
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["后门"].ID, app.CkMarkInput{Pos: &near}, f.at(t, "09:02"))
	wantCode(t, err, "VALIDATION")
	_, err = a.ScanChecklist(ctx, f.waiter, f.s.branchID, "ZZZZZZZZ", &near, f.at(t, "09:02"))
	wantCode(t, err, "NOT_FOUND")
	got, err := a.ScanChecklist(ctx, f.waiter, f.s.branchID, strings.ToLower(code), &near, f.at(t, "09:02"))
	noErr(t, err)
	if got.MarkID != byName["后门"].ID || got.RunID != r.ID {
		t.Fatalf("scanned: %+v", got)
	}
	_, err = a.ScanChecklist(ctx, f.waiter, f.s.branchID, code, &near, f.at(t, "09:03"))
	wantCode(t, err, "NOTHING_TO_SCAN")
	// the cook is not sent this checklist
	_, err = a.ScanChecklist(ctx, f.cook, f.s.branchID, code, &near, f.at(t, "09:03"))
	wantCode(t, err, "NOTHING_TO_SCAN")

	// 1.1 km from the store: "not in the store"; no position at all: "no position"
	v := 3.0
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["冷藏柜温度"].ID, app.CkMarkInput{Value: &v, Pos: &far}, f.at(t, "09:04"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["k9"].ID, app.CkMarkInput{}, f.at(t, "09:05"))
	noErr(t, err)
	// a photo shot 20 minutes before it was sent: "not taken now"
	shot := f.at(t, "08:45")
	_, err = a.AddChecklistPhotoMeta(ctx, f.waiter, byName["洗手间"].ID, app.Upload{Data: jpegOf(2000)},
		app.CkPhotoMeta{ShotAt: &shot}, f.at(t, "09:06"))
	noErr(t, err)
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["洗手间"].ID, app.CkMarkInput{Pos: &near}, f.at(t, "09:06"))
	noErr(t, err)
	// eight ticks within a minute: all of them "too fast"
	for i, n := range []string{"k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8"} {
		_, err = a.DoChecklistMark(ctx, f.waiter, byName[n].ID, app.CkMarkInput{Pos: &near}, f.at(t, "09:10").Add(time.Duration(i*5)*time.Second))
		noErr(t, err)
	}
	boss, err := a.ChecklistRun(ctx, f.s.branchID, r.ID, f.at(t, "09:12"))
	noErr(t, err)
	if fl := flagsOf(boss, "冷藏柜温度"); !hasFlag(fl, "away") || hasFlag(fl, "no_pos") {
		t.Fatalf("away: %v", fl)
	}
	if fl := flagsOf(boss, "k9"); !hasFlag(fl, "no_pos") || hasFlag(fl, "fast") {
		t.Fatalf("no position: %v", fl)
	}
	if fl := flagsOf(boss, "洗手间"); len(fl) != 1 || fl[0] != "not_live" {
		t.Fatalf("not live: %v", fl)
	}
	if fl := flagsOf(boss, "后门"); len(fl) != 0 {
		t.Fatalf("scanned near the store: %v", fl)
	}
	for _, n := range []string{"k1", "k5", "k8"} {
		if fl := flagsOf(boss, n); !hasFlag(fl, "fast") {
			t.Fatalf("%s fast: %v", n, fl)
		}
	}
	// the person sees "the manager will look at it", not which rule
	mineRun, err := a.WorkChecklistRun(ctx, f.waiter, r.ID, "zh", f.at(t, "09:12"))
	noErr(t, err)
	for _, m := range mineRun.Marks {
		if m.Flags != nil {
			t.Fatalf("hidden: %+v", m)
		}
	}
	if !byNameOf(mineRun, "冷藏柜温度").Watched || !byNameOf(mineRun, "k1").Watched || byNameOf(mineRun, "后门").Watched {
		t.Fatalf("watched: %+v", mineRun.Marks)
	}
	// done at 09:40 on a phone without signal, sent at 10:05: counted at
	// 09:40 (on time), "sent later"
	at940 := f.at(t, "09:40")
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["关灯"].ID, app.CkMarkInput{Offline: true, At: &at940, Pos: &near}, f.at(t, "10:05"))
	noErr(t, err)
	boss, err = a.ChecklistRun(ctx, f.s.branchID, r.ID, f.at(t, "10:06"))
	noErr(t, err)
	if m := byNameOf(boss, "关灯"); !m.Offline || m.LateMin != 0 || !m.DoneAt.Equal(at940) || len(m.Flags) != 1 || m.Flags[0] != "offline" || boss.Status != "done" {
		t.Fatalf("offline: %+v %s", m, boss.Status)
	}

	// a store setting moves "not in the store"
	_, err = a.SaveChecklistSettings(ctx, f.owner, f.s.branchID, app.ChecklistSettings{AwayM: ptrInt(40)})
	wantCode(t, err, "VALIDATION")
	st, err := a.SaveChecklistSettings(ctx, f.owner, f.s.branchID, app.ChecklistSettings{AwayM: ptrInt(2000)})
	noErr(t, err)
	if *st.AwayM != 2000 || *st.KitchenBar != true {
		t.Fatalf("settings: %+v", st)
	}

	// the number seven times running, the same photo again
	same := 3.0
	var tempRuns []*app.CkRun
	for i, h := range []string{"10", "11", "12", "13", "14", "15", "16"} {
		d := f.mine(t, f.waiter, h+":01")
		var tr *app.CkRun
		for _, x := range d.Runs {
			if x.Name == "温度" && x.StartsAt.Equal(f.at(t, h+":00")) {
				tr = x
			}
		}
		if tr == nil {
			t.Fatalf("no 温度 at %s", h)
		}
		full, err := a.WorkChecklistRun(ctx, f.waiter, tr.ID, "zh", f.at(t, h+":01"))
		noErr(t, err)
		tempRuns = append(tempRuns, full)
		_, err = a.DoChecklistMark(ctx, f.waiter, byNameOf(full, "冷冻柜").ID, app.CkMarkInput{Value: &same, Pos: &near}, f.at(t, h+":02"))
		noErr(t, err)
		if i < 2 {
			ph := int64(0x0F0F0F0F0F0F0F0F)
			if i == 1 {
				ph ^= 0x3 // two bits off: the same picture sent again
			}
			now := f.at(t, h+":03")
			_, err = a.AddChecklistPhotoMeta(ctx, f.waiter, byNameOf(full, "冷冻柜照片").ID, app.Upload{Data: jpegOf(2000 + i)},
				app.CkPhotoMeta{ShotAt: &now, PHash: &ph}, now)
			noErr(t, err)
			_, err = a.DoChecklistMark(ctx, f.waiter, byNameOf(full, "冷冻柜照片").ID, app.CkMarkInput{Pos: &near}, now)
			noErr(t, err)
		}
	}
	for i, tr := range tempRuns {
		x, err := a.ChecklistRun(ctx, f.s.branchID, tr.ID, f.at(t, "16:10"))
		noErr(t, err)
		if fl := flagsOf(x, "冷冻柜"); hasFlag(fl, "same_number") != (i == 6) {
			t.Fatalf("same number at %d: %v", i, fl)
		}
		if i < 2 {
			if fl := flagsOf(x, "冷冻柜照片"); hasFlag(fl, "same_photo") != (i == 1) {
				t.Fatalf("same photo at %d: %v", i, fl)
			}
		}
	}

	// offline: done at 16:20 by the phone, sent at 16:50; too old or a desk: refused
	tr16, err := a.WorkChecklistRun(ctx, f.waiter, tempRuns[6].ID, "zh", f.at(t, "16:20"))
	noErr(t, err)
	photo16 := byNameOf(tr16, "冷冻柜照片")
	at := f.at(t, "16:05")
	_, err = a.DoChecklistMark(ctx, f.waiter, photo16.ID, app.CkMarkInput{Offline: true, At: &at, Pos: &near}, f.at(t, "16:20"))
	wantCode(t, err, "NEED_PHOTOS") // a photo item still needs its photo, sent with signal
	old := f.at(t, "13:00")
	_, err = a.DoChecklistMark(ctx, f.waiter, byName["k9"].ID, app.CkMarkInput{Offline: true, At: &old}, f.at(t, "16:20"))
	wantCode(t, err, "OFFLINE_TOO_OLD")
	_, err = a.DoChecklistMark(ctx, f.waiter, photo16.ID, app.CkMarkInput{Offline: true, At: &at, Via: "desk"}, f.at(t, "16:20"))
	wantCode(t, err, "OFFLINE_TOO_OLD")
	ahead := f.at(t, "16:30")
	_, err = a.DoChecklistMark(ctx, f.waiter, photo16.ID, app.CkMarkInput{Offline: true, At: &ahead}, f.at(t, "16:20"))
	wantCode(t, err, "OFFLINE_TOO_OLD")

	// a time of 巡查 is left with an item never done: missed when it closes
	_, err = a.CloseChecklistsAt(ctx, f.at(t, "23:59"))
	noErr(t, err)

	// the records: every time of the day, newest first; filters
	now := f.at(t, "23:59")
	recs, err := a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day}, now)
	noErr(t, err)
	if len(recs.Records) != 8 || recs.Records[len(recs.Records)-1].Name != "巡查" || recs.Records[0].Name != "温度" {
		t.Fatalf("records: %d", len(recs.Records))
	}
	xun := recs.Records[len(recs.Records)-1]
	if xun.Flagged != 11 || xun.Offline != 1 || xun.Status != "done" {
		t.Fatalf("巡查 record: %+v", xun)
	}
	flagged, err := a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day, State: "flagged"}, now)
	noErr(t, err)
	if len(flagged.Records) != 3 { // 巡查, 温度 at 11:00 (photo), at 16:00 (number)
		t.Fatalf("flagged: %d", len(flagged.Records))
	}
	missed, err := a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day, State: "missed"}, now)
	noErr(t, err)
	if len(missed.Records) != 5 { // 温度 at 12:00 … 16:00: no photo
		t.Fatalf("missed: %d", len(missed.Records))
	}
	byList, err := a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day, ListID: c.ID, UserID: f.waiterID}, now)
	noErr(t, err)
	if len(byList.Records) != 1 {
		t.Fatalf("by list and person: %d", len(byList.Records))
	}
	none, err := a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day, UserID: f.cookID}, now)
	noErr(t, err)
	if len(none.Records) != 0 {
		t.Fatalf("the cook's: %d", len(none.Records))
	}
	_, err = a.ChecklistRecords(ctx, f.s.branchID, app.CkRecordFilter{From: "2026-01-01", To: f.day}, now)
	wantCode(t, err, "VALIDATION")
	// the export: an item a row
	ex, err := a.ChecklistExport(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day}, now)
	noErr(t, err)
	if len(ex.Rows) != 13+7*2 || ex.From != f.day || ex.To != f.day || ex.More {
		t.Fatalf("export rows: %d", len(ex.Rows))
	}
	// the photo wall
	wall, err := a.ChecklistWall(ctx, f.s.branchID, app.CkRecordFilter{From: f.day, To: f.day}, 1, now)
	noErr(t, err)
	if len(wall.Photos) != 3 || wall.More || !hasFlag(wall.Photos[0].Flags, "same_photo") {
		t.Fatalf("wall: %+v", wall.Photos)
	}

	// the numbers: 巡查 13 done on time; 温度 7 numbers and 2 photos done, 5
	// photos missed: 22 of 27 on time, 81 %
	stats, err := a.ChecklistStats(ctx, f.s.branchID, "", f.day, now) // the week up to that day
	noErr(t, err)
	tot := stats.Totals
	if tot.Should != 27 || tot.Done != 22 || tot.OnTime != 22 || tot.Missed != 5 || tot.Flagged != 13 || tot.Rate == nil || *tot.Rate != 81 {
		t.Fatalf("totals: %+v", tot)
	}
	if len(stats.People) != 1 || stats.People[0].ID != f.waiterID || stats.People[0].Should != 27 || stats.People[0].Missed != 5 {
		t.Fatalf("people: %+v", stats.People)
	}
	if len(stats.Lists) != 2 || len(stats.Lists[0].Days) != 7 || stats.Lists[0].Days[6].Rate == nil || *stats.Lists[0].Days[6].Rate != 100 ||
		*stats.Lists[1].Days[6].Rate != 64 || stats.Lists[1].Missed != 5 {
		t.Fatalf("lists: %+v", stats.Lists)
	}
	var h16 *app.CkHourStat
	for i := range stats.Hours {
		if stats.Hours[i].Hour == 16 {
			h16 = &stats.Hours[i]
		}
	}
	if h16 == nil || h16.Due != 2 || h16.Missed != 1 {
		t.Fatalf("hours: %+v", stats.Hours)
	}
	// several stores: the owner's
	stores, err := a.ChecklistStores(ctx, f.owner, now)
	noErr(t, err)
	if len(stores) != 1 || stores[0].ID != f.s.branchID || !stores[0].Any {
		t.Fatalf("stores: %+v", stores)
	}
	stores, err = a.ChecklistStores(ctx, f.waiter, now)
	noErr(t, err)
	if len(stores) != 0 {
		t.Fatalf("a waiter sees no stores: %+v", stores)
	}
	// the platform's line: two on, 81 % of the last 7 days
	ab, err := a.AdminBranchByID(ctx, f.s.branchID)
	noErr(t, err)
	if ab.Checklists != 2 || ab.ChecklistRate == nil || *ab.ChecklistRate != 81 {
		t.Fatalf("admin branch: %d %v", ab.Checklists, ab.ChecklistRate)
	}
	// the in-store work summary has the column
	kr, err := a.KitchenReport(ctx, f.s.branchID, f.day, f.day, "")
	noErr(t, err)
	found := false
	for _, p := range kr.People {
		if p.ID == f.waiterID {
			found = p.CkShould == 27 && p.CkOnTime == 22 && p.CkRate != nil && *p.CkRate == 81
		}
	}
	if !found {
		t.Fatalf("kitchen report: %+v", kr.People)
	}
}

func byNameOf(r *app.CkRun, name string) app.CkMark {
	for _, m := range r.Marks {
		if m.Name == name {
			return m
		}
	}
	return app.CkMark{}
}

func ptrInt(v int) *int { return &v }

func TestChecklistPlatformTemplates(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	f := newCkFixture(t)
	admin := app.AdminActor{ID: f.owner.ID}
	_, _ = a.DB.Exec(ctx, `DELETE FROM checklist_platform_templates`)
	list, err := a.PlatformChecklistTemplates(ctx)
	noErr(t, err)
	if len(list) < 10 || !list[0].Builtin || list[0].Changed || list[0].List.Name == "" {
		t.Fatalf("built-in: %+v", list[0])
	}
	// a new one; refused when sent to a person
	in := app.CkTemplateInput{Kind: "food", List: app.Checklist{Name: "炸炉换油", DaysKind: "weekly", Weekdays: []int{1}, Anchor: "close",
		Offset: 0, DueMin: 30, CloseMin: 60, GraceMin: 10, Targets: []app.ChecklistTarget{{Kind: "station", Name: "炸炉"}},
		Items: []app.ChecklistItem{{Name: "油温", Method: "number", Unit: "°C", High: f64p(190), Fixes: []string{"关火"}},
			{Name: "换油", Method: "photo", MinPhotos: 1, MaxPhotos: 2}}}}
	bad := in
	bad.List.Targets = []app.ChecklistTarget{{Kind: "user", UserID: &f.waiterID}}
	_, err = a.SavePlatformChecklistTemplate(ctx, admin, "", bad)
	wantCode(t, err, "VALIDATION")
	key, err := a.SavePlatformChecklistTemplate(ctx, admin, "", in)
	noErr(t, err)
	if !strings.HasPrefix(key, "p_") {
		t.Fatalf("key %s", key)
	}
	_, err = a.SavePlatformChecklistTemplate(ctx, admin, "nope", in)
	wantCode(t, err, "NOT_FOUND")
	// a built-in one turned off
	first := list[0]
	off := app.CkTemplateInput{Kind: first.Kind, Status: "off", List: first.List}
	_, err = a.SavePlatformChecklistTemplate(ctx, admin, first.Key, off)
	noErr(t, err)

	tpls, err := a.ChecklistTemplates(ctx, f.s.branchID)
	noErr(t, err)
	var mine *app.CkTemplate
	for i := range tpls {
		if tpls[i].Key == first.Key {
			t.Fatalf("turned off but offered")
		}
		if tpls[i].Key == key {
			mine = &tpls[i]
		}
	}
	if mine == nil || mine.List.Name != "炸炉换油" || mine.List.Branches[0] != f.s.branchID || mine.List.Items[0].Fixes[0] != "关火" {
		t.Fatalf("new one offered: %+v", mine)
	}
	// an English store gets the translation, English when its own is not there
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM checklist_platform_templates WHERE key=$1`, key).Scan(&id))
	// made from the texts as they are (the hash of the Chinese written): a
	// translation of an earlier wording is not used (review 5b80f72 B18-10)
	_, err = a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		VALUES ('ck_template', $1, 'name', 'en', NULL, 'Fryer oil', 'machine', md5('zh' || chr(31) || '炸炉换油')),
			('ck_template', $1, 'i0.fixes', 'en', NULL, 'Turned it off', 'machine', md5('zh' || chr(31) || '关火')),
			('ck_template', $1, 'i0.name', 'en', NULL, 'Old first item', 'machine', md5('zh' || chr(31) || '旧的第一项'))`, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET menu_lang='th' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	tpls, err = a.ChecklistTemplates(ctx, f.s.branchID)
	noErr(t, err)
	for _, x := range tpls {
		if x.Key == key && (x.List.Name != "Fryer oil" || x.List.Items[0].Fixes[0] != "Turned it off" || x.List.Items[0].Name != "油温") {
			t.Fatalf("translated: %+v", x.List)
		}
	}
	list, err = a.PlatformChecklistTemplates(ctx)
	noErr(t, err)
	if !list[0].Changed || list[0].Status != "off" || list[len(list)-1].Key != key || list[len(list)-1].Builtin || len(list[len(list)-1].Langs) != 1 {
		t.Fatalf("platform list: %+v / %+v", list[0], list[len(list)-1])
	}
	// back to the code's; the new one deleted
	noErr(t, a.DropPlatformChecklistTemplate(ctx, admin, first.Key))
	noErr(t, a.DropPlatformChecklistTemplate(ctx, admin, key))
	wantCode(t, a.DropPlatformChecklistTemplate(ctx, admin, key), "NOT_FOUND")
	list, err = a.PlatformChecklistTemplates(ctx)
	noErr(t, err)
	if list[0].Changed || list[len(list)-1].Key == key {
		t.Fatalf("after: %+v", list[0])
	}
}

func f64p(v float64) *float64 { return &v }
