package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 平台运营接口第四批上① (docs/OPS_API_DESIGN.md §10): the directory's entries
// a key puts in.

type opsYpCity struct {
	c   *meetupCity
	k   *app.OpsKey
	src *app.OpsSource
	n   int
}

func newOpsYpCity(t *testing.T, mod func(*app.OpsRules)) *opsYpCity {
	t.Helper()
	opsRules(t, mod)
	c := ypCity(t)
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"directory"}})
	src, err := testApp.AdminSaveOpsSource(context.Background(), opsAdmin(t), 0, app.OpsSourceInput{Name: uniq("开放数据"),
		URL: "https://overturemaps.example", Kind: "open", Uses: "summary", Credit: "Overture Maps 开放数据", LicenseNote: "CDLA-Permissive-2.0"})
	noErr(t, err)
	return &opsYpCity{c: c, k: k, src: src}
}

// item is a shop of the city 250 m from the one before, so none is near another.
func (o *opsYpCity) item(mod func(*app.OpsYpIn)) app.OpsYpIn {
	o.n++
	at := app.LatLng{o.c.p.lat + 0.0025*float64(o.n), o.c.p.lng - 0.0025*float64(o.n)}
	in := app.OpsYpIn{Kind: "business", Category: "chinese-restaurant", Name: "福满楼" + wordOf("f", 6), Tagline: "早茶点心",
		Phones: []string{ypNumber()}, Address: "Ongpin St 88, Binondo", At: &at, Hours: app.YpHours{Mode: "24h"}, Langs: []string{"zh"},
		Source: app.OpsSourceRef{ID: o.src.ID, URL: "https://overturemaps.example/places/" + wordOf("p", 8), Date: "2026-11-30"}, Ref: uniq("yp")}
	if mod != nil {
		mod(&in)
	}
	return in
}

func errDetailsOf(t *testing.T, err error, code string) map[string]any {
	t.Helper()
	if got := ypCode(t, err); got != code {
		t.Fatalf("want %s, got %s (%v)", code, got, err)
	}
	var e *app.Error
	_ = errors.As(err, &e)
	b, _ := json.Marshal(e.Details)
	var d map[string]any
	_ = json.Unmarshal(b, &d)
	return d
}

// An entry put in goes out at once, the platform's, saying where it is
// from and "平台整理 · 待商家确认" until a person checks it; the owner may
// claim it; none of a person's services, the platform's own categories,
// the words only the platform uses or the number of someone's account
// (YY61–YY64, YY66).
func TestOpsDirectory(t *testing.T) {
	need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, nil)
	k := o.k

	for _, c := range []struct {
		name string
		mod  func(*app.OpsYpIn)
		code string
	}{
		{"a person's", func(in *app.OpsYpIn) { in.Kind = "person" }, "VALIDATION"},
		{"no source", func(in *app.OpsYpIn) { in.Source.ID = 0 }, "VALIDATION"},
		{"no point", func(in *app.OpsYpIn) { in.At = nil }, "VALIDATION"},
		{"no address", func(in *app.OpsYpIn) { in.Address = "" }, "VALIDATION"},
		{"the platform's own", func(in *app.OpsYpIn) { in.Kind, in.Category = "org", "embassy" }, "YP_PLATFORM_ONLY"},
		{"a name only the platform gives", func(in *app.OpsYpIn) { in.Name = "测试银行" + wordOf("b", 4) }, "YP_RESERVED_NAME"},
		{"a source nobody registered", func(in *app.OpsYpIn) { in.Source.ID = 1 << 40 }, "SOURCE_NOT_FOUND"},
	} {
		if _, err := testApp.OpsCreateYp(ctx, k, o.item(c.mod)); ypCode(t, err) != c.code {
			t.Fatalf("%s: want %s, got %v", c.name, c.code, err)
		}
	}
	person := old(t)
	var mine string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, person).Scan(&mine))
	if _, err := testApp.OpsCreateYp(ctx, k, o.item(func(in *app.OpsYpIn) { in.Phones = []string{mine} })); ypCode(t, err) != "YP_PERSONAL_NUMBER" {
		t.Fatalf("a person's number: %v", err)
	}

	a := o.item(nil)
	saved, err := testApp.OpsCreateYp(ctx, k, a)
	noErr(t, err)
	if saved.Status != "live" || saved.Code == "" || saved.Existing {
		t.Fatalf("out at once: %+v", saved)
	}
	again, err := testApp.OpsCreateYp(ctx, k, a)
	noErr(t, err)
	if !again.Existing || again.ID != saved.ID {
		t.Fatalf("its ref again: %+v", again)
	}
	var author string
	var keeper, adder, admin *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT p.author, e.customer_id, e.added_by, e.by_admin FROM yp_entries e JOIN posts p ON p.id = e.post_id
		WHERE e.id=$1`, saved.ID).Scan(&author, &keeper, &adder, &admin))
	if author != "platform" || keeper != nil || adder != nil || admin != nil {
		t.Fatalf("the platform's, nobody keeps it: %s %v %v %v", author, keeper, adder, admin)
	}
	page, err := testApp.YpByCode(ctx, person, saved.Code, "zh", nil)
	noErr(t, err)
	if page.Ops == nil || page.Ops.Name != "Overture Maps 开放数据" || page.Ops.Date != "2026-11-30" || page.Ops.Kind != "open" || page.Ops.URL == "" ||
		page.ByOthers || page.Unclaimed || slices.Contains(page.Marks, "platform") || !page.Claim || page.Ask {
		t.Fatalf("平台整理 · 待商家确认, its source, to be claimed: %+v %+v", page, page.Ops)
	}
	// no number: it may be put in all the same, its date the month it came in
	bare, err := testApp.OpsCreateYp(ctx, k, o.item(func(in *app.OpsYpIn) { in.Phones, in.Source.Date = nil, "" }))
	noErr(t, err)
	page, err = testApp.YpByCode(ctx, 0, bare.Code, "zh", nil)
	noErr(t, err)
	if page.Phones || page.Ops == nil || len(page.Ops.Date) != 7 {
		t.Fatalf("no number: %+v %+v", page, page.Ops)
	}

	// a category looked at first: 黄页 › 待审核
	clinic, err := testApp.OpsCreateYp(ctx, k, o.item(func(in *app.OpsYpIn) { in.Category, in.Name = "clinic", "仁心诊所"+wordOf("c", 5) }))
	noErr(t, err)
	if clinic.Status != "review" {
		t.Fatalf("looked at first: %+v", clinic)
	}
	tab, err := testApp.AdminYps(ctx, "review", clinic.Code, "", 0)
	noErr(t, err)
	if len(tab.Entries) != 1 || !tab.Entries[0].Imported || !tab.Entries[0].Due {
		t.Fatalf("待审核: %+v", tab.Entries)
	}
	if !contains(caseSources(t, tab.Entries[0].PostID), "ops_check") {
		t.Fatalf("its case: %v", caseSources(t, tab.Entries[0].PostID))
	}

	// 待核实: checked by a person, 平台核实 from then, its source still said
	tab, err = testApp.AdminYps(ctx, "imported", saved.Code, "", 0)
	noErr(t, err)
	if len(tab.Entries) != 1 || tab.Imported < 1 {
		t.Fatalf("待核实: %+v %d", tab.Entries, tab.Imported)
	}
	noErr(t, testApp.AdminConfirmYp(ctx, opsAdmin(t), saved.ID))
	tab, err = testApp.AdminYps(ctx, "imported", saved.Code, "", 0)
	noErr(t, err)
	if len(tab.Entries) != 0 {
		t.Fatalf("checked: %+v", tab.Entries)
	}
	page, err = testApp.YpByCode(ctx, person, saved.Code, "zh", nil)
	noErr(t, err)
	if !slices.Contains(page.Marks, "platform") || page.Ops == nil || !page.Claim {
		t.Fatalf("平台核实, still to claim: %+v", page)
	}
	// 180 days on it is due again
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET confirmed_at = now() - interval '181 days' WHERE id=$1`, saved.ID)
	noErr(t, err)
	tab, err = testApp.AdminYps(ctx, "imported", saved.Code, "", 0)
	noErr(t, err)
	if len(tab.Entries) != 1 {
		t.Fatalf("due again: %+v", tab.Entries)
	}

	// what the key reads of its own; another key nothing
	row, err := testApp.OpsYpOf(ctx, k, saved.Code)
	noErr(t, err)
	if row.State != "live" || !row.Verified || row.Ref != a.Ref || row.Category != "chinese-restaurant" || row.Src.Name == "" {
		t.Fatalf("its entry: %+v", row)
	}
	l, _, err := testApp.OpsYps(ctx, k, "review", 0, 0)
	noErr(t, err)
	if len(l) != 1 || l[0].Code != clinic.Code {
		t.Fatalf("those in review: %+v", l)
	}
	other, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"directory"}})
	if _, err := testApp.OpsYpOf(ctx, other, saved.Code); ypCode(t, err) != "ENTRY_NOT_FOUND" {
		t.Fatalf("another key's: %v", err)
	}
	cats, err := testApp.OpsYpCategories(ctx)
	noErr(t, err)
	var sawClinic bool
	for _, c := range cats {
		if c.Slug == "embassy" || c.Mode == "banned" || slices.Contains(c.Kinds, "person") {
			t.Fatalf("not one to put in: %+v", c)
		}
		sawClinic = sawClinic || c.Slug == "clinic" && c.Mode == "held"
	}
	if !sawClinic {
		t.Fatal("a category looked at first is listed with its mode")
	}

	// claimed by its owner: theirs, no more the platform's label, not the key's to take back
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET customer_id=$2, claimed_at=now() WHERE id=$1`, saved.ID, old(t))
	noErr(t, err)
	page, err = testApp.YpByCode(ctx, person, saved.Code, "zh", nil)
	noErr(t, err)
	if page.Ops != nil || !slices.Contains(page.Marks, "claimed") {
		t.Fatalf("claimed: %+v", page)
	}
	if err := testApp.OpsDeleteYp(ctx, k, saved.Code); ypCode(t, err) != "YP_CLAIMED" {
		t.Fatalf("its owner's now: %v", err)
	}
	if row, err = testApp.OpsYpOf(ctx, k, saved.Code); err != nil || row.State != "claimed" {
		t.Fatalf("claimed: %+v %v", row, err)
	}
	// one nobody claimed is taken back
	noErr(t, testApp.OpsDeleteYp(ctx, k, bare.Code))
	if _, err := testApp.YpByCode(ctx, person, bare.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("taken back: %v", err)
	}
}

// One that may be there already is not put in: it waits in 黄页 › 导入 with
// the entries it may be, to be merged into one (what it lacks filled in),
// let in as not the same, or dropped (YY65).
func TestOpsDirectorySame(t *testing.T) {
	need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, nil)
	admin := opsAdmin(t)
	first, err := testApp.OpsCreateYp(ctx, o.k, o.item(func(in *app.OpsYpIn) { in.Tagline = "" }))
	noErr(t, err)
	var phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT phone_keys[1] FROM yp_entries WHERE id=$1`, first.ID).Scan(&phone))

	same := func(mod func(*app.OpsYpIn)) (app.OpsYpIn, int64) {
		t.Helper()
		in := o.item(func(in *app.OpsYpIn) {
			in.Name, in.Phones, in.Website, in.Intro, in.Tagline = "福满楼酒家"+wordOf("x", 3), []string{phone}, "https://fml.example.com", "四十年老字号", "早茶"
			if mod != nil {
				mod(in)
			}
		})
		_, err := testApp.OpsCreateYp(ctx, o.k, in)
		d := errDetailsOf(t, err, "DUPLICATE")
		if d["code"] != first.Code || d["held_id"] == nil {
			t.Fatalf("the one it may be: %v", d)
		}
		// sent again: the same one waiting
		_, err = testApp.OpsCreateYp(ctx, o.k, in)
		if d2 := errDetailsOf(t, err, "DUPLICATE"); d2["held_id"] != d["held_id"] {
			t.Fatalf("the same one waits: %v %v", d, d2)
		}
		return in, int64(d["held_id"].(float64))
	}
	_, merge := same(nil)
	_, create := same(nil)
	_, drop := same(nil)

	list, _, err := testApp.AdminOpsYpHeld(ctx, "", 0)
	noErr(t, err)
	var seen int
	for _, h := range list {
		if h.ID == merge || h.ID == create || h.ID == drop {
			seen++
			if len(h.Same) == 0 || h.Same[0].Code != first.Code || h.KeyID != o.k.ID || h.Input.Website == "" {
				t.Fatalf("waiting: %+v", h)
			}
		}
	}
	if seen != 3 {
		t.Fatalf("three waiting: %d of %+v", seen, list)
	}
	tab, err := testApp.AdminYps(ctx, "all", "", "", 0)
	noErr(t, err)
	if tab.Imports < 3 {
		t.Fatalf("导入's number: %d", tab.Imports)
	}

	m, err := testApp.AdminOpsYpMerge(ctx, admin, merge, first.Code, "同一家")
	noErr(t, err)
	if !slices.Contains(m.Filled, "website") || !slices.Contains(m.Filled, "intro") || !slices.Contains(m.Filled, "tagline") || slices.Contains(m.Filled, "phones") {
		t.Fatalf("what it lacked: %+v", m)
	}
	page, err := testApp.YpByCode(ctx, 0, first.Code, "zh", nil)
	noErr(t, err)
	if page.Website != "https://fml.example.com" || page.Intro != "四十年老字号" || page.Tagline != "早茶" {
		t.Fatalf("filled in: %+v", page)
	}
	if _, err := testApp.AdminOpsYpMerge(ctx, admin, merge, first.Code, ""); ypCode(t, err) != "HELD_DECIDED" {
		t.Fatalf("decided: %v", err)
	}
	made, err := testApp.AdminOpsYpCreate(ctx, admin, create, "不是同一家：分店")
	noErr(t, err)
	if made.Status != "live" || made.ID == first.ID {
		t.Fatalf("let in: %+v", made)
	}
	noErr(t, testApp.AdminOpsYpDrop(ctx, admin, drop, "重复"))
	for status, id := range map[string]int64{"merged": merge, "created": create, "dropped": drop} {
		l, _, err := testApp.AdminOpsYpHeld(ctx, status, 0)
		noErr(t, err)
		if !slices.ContainsFunc(l, func(h app.OpsYpHeld) bool { return h.ID == id && h.By != "" && h.DecidedAt != nil }) {
			t.Fatalf("%s: %+v", status, l)
		}
	}
	// one its owner keeps is theirs to fill in
	_, keep := same(nil)
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET customer_id=$2, claimed_at=now() WHERE id=$1`, first.ID, old(t))
	noErr(t, err)
	if _, err := testApp.AdminOpsYpMerge(ctx, admin, keep, first.Code, ""); ypCode(t, err) != "YP_KEPT" {
		t.Fatalf("kept: %v", err)
	}
	// validate_only says so without keeping one
	_, err = testApp.OpsCreateJob(ctx, o.k, app.OpsJobIn{Kind: "directory", ValidateOnly: true,
		Entries: []app.OpsYpIn{o.item(func(in *app.OpsYpIn) { in.Phones = []string{phone} })}}, false)
	noErr(t, err)
}

// 2,000 a day of every key's; 50 of a kind in a city, then more once those
// were out a week with fewer than one in twenty said to be wrong (YY70).
func TestOpsDirectoryLimits(t *testing.T) {
	need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, func(r *app.OpsRules) { r.YpTrial, r.YpTrialDays, r.YpTrialFlags = 3, 7, 30 })
	var ids []int64
	for range 3 {
		s, err := testApp.OpsCreateYp(ctx, o.k, o.item(nil))
		noErr(t, err)
		ids = append(ids, s.ID)
	}
	_, err := testApp.OpsCreateYp(ctx, o.k, o.item(nil))
	if d := errDetailsOf(t, err, "OPS_LIMIT"); d["limit"] != "directory_trial" || d["until"] == nil {
		t.Fatalf("three first: %v", d)
	}
	// another category of the city is its own
	_, err = testApp.OpsCreateYp(ctx, o.k, o.item(func(in *app.OpsYpIn) { in.Category = "hotpot-bbq" }))
	if err != nil && ypCode(t, err) == "OPS_LIMIT" {
		t.Fatalf("another kind: %v", err)
	}
	// a week on, none said to be wrong: more
	_, err = testApp.DB.Exec(ctx, `UPDATE ops_yp SET created_at = created_at - interval '8 days' WHERE entry_id = ANY($1)`, ids)
	noErr(t, err)
	s, err := testApp.OpsCreateYp(ctx, o.k, o.item(nil))
	noErr(t, err)
	ids = append(ids, s.ID)
	// two of four said to be wrong: no more
	for _, id := range ids[:2] {
		_, err = testApp.DB.Exec(ctx, `INSERT INTO yp_flags (entry_id, reason) VALUES ($1, 'closed')`, id)
		noErr(t, err)
	}
	_, err = testApp.OpsCreateYp(ctx, o.k, o.item(nil))
	if d := errDetailsOf(t, err, "OPS_LIMIT"); d["limit"] != "directory_trial" || d["flagged"] != float64(2) || d["until"] != nil {
		t.Fatalf("said to be wrong: %v", d)
	}

	// the day of every key's
	var today int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM ops_yp WHERE day = (now() AT TIME ZONE 'Asia/Manila')::date AND NOT by_admin`).Scan(&today))
	opsRules(t, func(r *app.OpsRules) { r.YpDay = today })
	_, err = testApp.OpsCreateYp(ctx, o.k, o.item(func(in *app.OpsYpIn) { in.Category = "bakery" }))
	if d := errDetailsOf(t, err, "OPS_LIMIT"); d["limit"] != "directory_day" {
		t.Fatalf("the day: %v", d)
	}
}

// A batch of entries: started by a key that may put them in, never at a
// time; each item put in, waiting, the same as one there, or refused, with
// the entry it made (YY61, §16).
func TestOpsDirectoryJob(t *testing.T) {
	need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, nil)
	posts, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"post"}})
	if _, err := testApp.OpsCreateJob(ctx, posts, app.OpsJobIn{Kind: "directory", Entries: []app.OpsYpIn{o.item(nil)}}, false); ypCode(t, err) != "KEY_NOT_ALLOWED" {
		t.Fatalf("a key of posts: %v", err)
	}
	at := time.Now().Add(time.Hour)
	if _, err := testApp.OpsCreateJob(ctx, o.k, app.OpsJobIn{Kind: "directory", PublishAt: &at, Entries: []app.OpsYpIn{o.item(nil)}}, false); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("never at a time: %v", err)
	}
	if _, err := testApp.OpsCreateJob(ctx, o.k, app.OpsJobIn{Entries: []app.OpsYpIn{o.item(nil)}}, false); ypCode(t, err) != "KEY_NOT_ALLOWED" {
		t.Fatalf("posts by default, not this key's: %v", err)
	}
	ok := o.item(nil)
	twin := o.item(func(in *app.OpsYpIn) { in.Phones = ok.Phones; in.Name = ok.Name })
	twin.At = ok.At
	j, err := testApp.OpsCreateJob(ctx, o.k, app.OpsJobIn{Kind: "directory", Note: "王彬街", Entries: []app.OpsYpIn{
		ok, twin, o.item(func(in *app.OpsYpIn) { in.Kind = "person" }), o.item(func(in *app.OpsYpIn) { in.Category = "clinic" })}}, false)
	noErr(t, err)
	if j.Kind != "directory" || j.Total != 4 {
		t.Fatalf("the batch: %+v", j)
	}
	for range 5 {
		if _, err := testApp.RunOpsJobs(ctx); err != nil {
			t.Fatal(err)
		}
		if j, err = testApp.OpsJobOf(ctx, o.k, j.ID); err != nil || j.Status == "done" {
			break
		}
	}
	noErr(t, err)
	items, _, err := testApp.OpsJobItems(ctx, o.k, j.ID, "", 0)
	noErr(t, err)
	want := []string{"ok", "duplicate", "refused", "checking"}
	for i, it := range items {
		if it.Status != want[i] {
			t.Fatalf("item %d: want %s, got %+v", i, want[i], it)
		}
	}
	if items[0].EntryID == nil || items[0].Code == "" || items[3].Code == "" || items[1].Error["details"] == nil {
		t.Fatalf("what each made: %+v", items)
	}
	var job *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT job_id FROM ops_yp WHERE entry_id=$1`, *items[0].EntryID).Scan(&job))
	if job == nil || *job != j.ID {
		t.Fatalf("its batch: %v", job)
	}
	// its source's licence ends: what nobody claimed of it is folded
	_, err = testApp.DB.Exec(ctx, `UPDATE ops_sources SET expires_on = current_date - 2 WHERE id=$1`, o.src.ID)
	noErr(t, err)
	_, err = testApp.RollOpsSources(ctx)
	noErr(t, err)
	var status, why string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status, fold_why FROM yp_entries WHERE id=$1`, *items[0].EntryID).Scan(&status, &why))
	if status != "folded" || why != "platform" {
		t.Fatalf("folded: %s %s", status, why)
	}
}
