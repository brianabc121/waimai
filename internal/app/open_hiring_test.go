package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 求职招聘开放给各行业 (docs/OPEN_HIRING_DESIGN.md, first part): the
// industries over the kinds of job, a one-off job paid by the job, the work
// the channel does not take, the minimum wage of a kind of job and blocking
// under it, and the merchants who sign up only to hire.

// hireOnlyInput is a sign-up of a home-help company that only hires.
func hireOnlyInput(phone string) app.SignupInput {
	in := signupInput(phone)
	in.StoreName, in.BusinessType, in.Modes, in.From = "Happy Home 安心家政", "domestic", []string{"hire"}, "jobs"
	return in
}

// countrySwitch sets a country's switches of the channels for a test and
// puts them back after.
func countrySwitch(t *testing.T, code string, mod func(*app.ChannelCountry)) {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	set, err := testApp.ChannelSettingsOf(ctx)
	noErr(t, err)
	was := app.ChannelCountry{Code: code, JobsOn: true, NewsOn: true, Market: "view", MarketAge: 16, ApplyAge: 18, HireOnlySignup: true}
	for _, c := range set.Countries {
		if c.Code == code {
			was = c
		}
	}
	c := was
	mod(&c)
	_, err = testApp.SaveChannelCountry(ctx, admin, c)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveChannelCountry(context.Background(), admin, was)
		noErr(t, err)
	})
}

func TestHireOnlyMerchant(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)

	// "只招人" is the only way of selling it has, of a known industry
	bad := hireOnlyInput(signupPhone())
	bad.Modes = []string{"hire", "pickup"}
	_, err := a.Signup(ctx, bad, "", "")
	wantCode(t, err, "VALIDATION")
	for _, bt := range []string{"food", "nope"} {
		bad = hireOnlyInput(signupPhone())
		bad.BusinessType = bt
		code, err := a.SignupOTP(ctx, bad.Phone, "", "")
		noErr(t, err)
		bad.Code = code
		_, err = a.Signup(ctx, bad, "", "")
		wantCode(t, err, "VALIDATION")
	}
	// a country where the platform turned it off
	countrySwitch(t, "TH", func(c *app.ChannelCountry) { c.HireOnlySignup = false })
	cfg, err := a.SignupConfig(ctx)
	noErr(t, err)
	if !slices.Contains(cfg.HireOnlyOff, "TH") {
		t.Fatalf("sign-up config: %+v", cfg)
	}
	off := hireOnlyInput(signupPhone())
	code, err := a.SignupOTP(ctx, off.Phone, "", "")
	noErr(t, err)
	off.Code = code
	_, err = a.Signup(ctx, off, "", "")
	wantCode(t, err, "HIRE_ONLY_CLOSED")
	countrySwitch(t, "TH", func(c *app.ChannelCountry) { c.HireOnlySignup = true })

	// no licence, no goods: the account and the store, signed in at once
	out := signup(t, hireOnlyInput(signupPhone()))
	if len(out.User.Roles) != 1 || !out.User.Roles[0].HireOnly {
		t.Fatalf("roles %+v", out.User.Roles)
	}
	b, err := a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	if !b.HireOnly() || b.BusinessType != "domestic" || !b.Preparing || b.DeliveryEnabled || b.PickupEnabled {
		t.Fatalf("branch %+v", b)
	}
	var from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.signup_from FROM merchants m JOIN branches b ON b.merchant_id = m.id WHERE b.id=$1`, out.BranchID).Scan(&from))
	if from != "jobs" {
		t.Fatalf("signed up from %q", from)
	}
	// it never opens to orders; its guide is the hiring guide
	_, err = a.OpenStore(ctx, out.BranchID, false, app.Actor{Type: "user", ID: out.User.ID})
	wantCode(t, err, "HIRE_ONLY")
	g, err := a.Onboarding(ctx, out.BranchID, out.User.ID)
	noErr(t, err)
	var keys []string
	for _, s := range g.Steps {
		keys = append(keys, s.Key)
	}
	if !g.HireOnly || !slices.Equal(keys, []string{"account", "place", "job", "images"}) || len(g.More) != 0 || g.Next != "job" || !g.Pinned {
		t.Fatalf("guide %+v", g)
	}

	// its first jobs wait for the platform; the card says "商家", never new
	p := newHirePlace()
	_, err = a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3, address='3 Sukhumvit', district='D', city=$4 WHERE id=$1`,
		out.BranchID, p.lat, p.lng, uniq("city"))
	noErr(t, err)
	in := waiterJob()
	in.Category, in.Title, in.Body = "housekeeper", "住家保姆", "做饭、打扫、照顾老人，周日休息。"
	in.PayMin, in.PayMax, in.PayUnit = 1500000, 1800000, "month"
	in.Kind = "full"
	job, err := a.CreateJob(ctx, out.BranchID, 0, in, uniq("k"))
	noErr(t, err)
	if job.Status != "pending" || !slices.Contains(job.Flags, "new_store") {
		t.Fatalf("a new merchant's job: %+v", job)
	}
	g, err = a.Onboarding(ctx, out.BranchID, out.User.ID)
	noErr(t, err)
	if g.Steps[2].Key != "job" || !g.Steps[2].Done {
		t.Fatalf("guide after a job %+v", g.Steps)
	}
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET status='published', published_at=now() WHERE id=$1`, job.ID)
	noErr(t, err)
	list, m, err := a.StoreHiring(ctx, out.Slug)
	noErr(t, err)
	if m == nil || m.Industry != "domestic" || m.Jobs != 1 || len(list) != 1 {
		t.Fatalf("its page: %+v %d", m, len(list))
	}
	c := list[0].Store
	if !c.HireOnly || c.New || c.Industry != "domestic" || c.Slug == "" {
		t.Fatalf("its card %+v", c)
	}
	// a store that sells has no such line
	seller := hiringStore(t, p, uniq("city"))
	var slug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, seller.branchID).Scan(&slug))
	_, sm, err := a.StoreHiring(ctx, slug)
	noErr(t, err)
	if sm != nil {
		t.Fatalf("a store that sells: %+v", sm)
	}

	// it is old enough and posted enough: its jobs go out straight away
	channelRules(t, func(r *app.ChannelRules) { r.JobNewPosts = 1 })
	_, err = a.DB.Exec(ctx, `UPDATE branches SET created_at = now() - interval '60 days' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	in.Title, in.Category = "钟点工", "housekeeper"
	in.Kind, in.PayMin, in.PayMax, in.PayUnit = "hourly", 15000, 20000, "hour"
	two, err := a.CreateJob(ctx, out.BranchID, 0, in, uniq("k"))
	noErr(t, err)
	if two.Status != "published" {
		t.Fatalf("an older merchant's job: %+v", two)
	}

	// the platform's list of who posts jobs shows it, with its risk tags
	_, err = a.DB.Exec(ctx, `INSERT INTO merchant_flags (merchant_id, kind, detail)
		SELECT merchant_id, 'same_ip', '' FROM branches WHERE id=$1 ON CONFLICT DO NOTHING`, out.BranchID)
	noErr(t, err)
	pubs, err := a.HireStores(ctx, "Happy Home", "hire_only")
	noErr(t, err)
	found := false
	for _, s := range pubs {
		if s.BranchID == out.BranchID {
			found = s.HireOnly && s.Industry == "domestic" && slices.Contains(s.Flags, "same_ip")
		}
		if !s.HireOnly {
			t.Fatalf("the filter lets a store through: %+v", s)
		}
	}
	if !found {
		t.Fatal("not in the list of those who only hire")
	}

	// it starts selling: the ways it sells, and the opening guide from there
	actor := app.Actor{Type: "user", ID: out.User.ID}
	noErr(t, a.OpenOrdering(ctx, out.BranchID, []string{"pickup"}, actor))
	b, err = a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	if b.HireOnly() || !slices.Equal(b.ServiceModes, []string{"pickup"}) || !b.PickupEnabled || b.DeliveryEnabled || !b.Preparing {
		t.Fatalf("selling: %+v", b)
	}
	wantCode(t, a.OpenOrdering(ctx, out.BranchID, []string{"pickup"}, actor), "NOT_HIRE_ONLY")
	// what a new store of goods starts with (§22; pickup only: no 配送) and
	// 招聘, which it was using (docs/MERCHANT_FEATURES_DESIGN.md §4)
	if got := onKeys(t, a, out.BranchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "staff", "hiring"}) {
		t.Fatalf("selling, its 进阶功能: %v", got)
	}
	var logged bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE branch_id=$1 AND action='store.open_ordering')`, out.BranchID).Scan(&logged))
	if !logged {
		t.Fatal("not in the store's log")
	}
}

func TestHireOnlyArchive(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	out := signup(t, hireOnlyInput(signupPhone()))
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, out.BranchID).Scan(&merchant))
	archived := func() bool {
		t.Helper()
		_, err := a.SweepNewStores(ctx)
		noErr(t, err)
		var at *time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT archived_at FROM merchants WHERE id=$1`, merchant).Scan(&at))
		return at != nil
	}
	// past a store's 90 days it stays: it has half a year (§4.3)
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '100 days' WHERE id=$1`, merchant)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE users SET last_login_at = now() - interval '100 days' WHERE id=$1`, out.User.ID)
	noErr(t, err)
	if archived() {
		t.Fatal("archived after 100 days")
	}
	// signed in lately: it stays
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '200 days' WHERE id=$1`, merchant)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE users SET last_login_at = now() - interval '3 days' WHERE id=$1`, out.User.ID)
	noErr(t, err)
	if archived() {
		t.Fatal("archived while it signs in")
	}
	// no job and nobody signed in for half a year: archived
	_, err = a.DB.Exec(ctx, `UPDATE users SET last_login_at = now() - interval '200 days' WHERE id=$1`, out.User.ID)
	noErr(t, err)
	if !archived() {
		t.Fatal("not archived after half a year")
	}
	var idle bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchant_flags WHERE merchant_id=$1 AND kind='idle')`, merchant).Scan(&idle))
	if idle {
		t.Fatal("one that only hires is never idle for not opening")
	}
}

func TestJobIndustriesAndGig(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)

	// fourteen industries, the kinds of job under each, who may post them
	tree, err := a.HireTreeOf(ctx, false)
	noErr(t, err)
	var inds []string
	for _, i := range tree.Industries {
		inds = append(inds, i.Code)
	}
	if len(inds) < 14 || inds[0] != "food" || !slices.Contains(inds, "gig") {
		t.Fatalf("industries %v", inds)
	}
	byCode := map[string]app.HireCategory{}
	for _, c := range tree.Cats {
		byCode[c.Code] = c
	}
	if c := byCode["housekeeper"]; c.Industry != "domestic" || !slices.Equal(c.Who, []string{"merchant", "person"}) || c.Prereview {
		t.Fatalf("housekeeper %+v", c)
	}
	if c := byCode["confinement"]; !c.Prereview || c.Industry != "care" {
		t.Fatalf("confinement %+v", c)
	}
	if c := byCode["waiter"]; c.Industry != "food" || !slices.Equal(c.Who, []string{"merchant"}) {
		t.Fatalf("waiter %+v", c)
	}

	// the platform renames a kind of job and adds an industry
	admin := adminActor(t)
	all, err := a.HireTreeOf(ctx, true)
	noErr(t, err)
	orig := *all
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM hire_categories WHERE code = 'test_role'`)
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM hire_industries WHERE code = 'test_ind'`)
		noErr(t, a.SaveHireTree(context.Background(), admin, orig))
	})
	next := app.HireTree{Industries: slices.Clone(all.Industries), Cats: slices.Clone(all.Cats)}
	next.Industries = append(next.Industries, app.HireIndustry{Code: "test_ind", Sort: 99, Active: true})
	wantCode(t, a.SaveHireTree(ctx, admin, next), "VALIDATION") // a new one is named
	next.Industries[len(next.Industries)-1].Names = map[string]string{"zh": "测试行业", "en": "Test"}
	next.Cats = append(next.Cats, app.HireCategory{Code: "test_role", Sort: 1, Active: true, Role: "staff", Industry: "test_ind",
		Who: []string{"person"}, Names: map[string]string{"zh": "测试岗位", "en": "Test role"}})
	noErr(t, a.SaveHireTree(ctx, admin, next))
	tree, err = a.HireTreeOf(ctx, false)
	noErr(t, err)
	if !slices.ContainsFunc(tree.Cats, func(c app.HireCategory) bool { return c.Code == "test_role" && c.Names["zh"] == "测试岗位" }) {
		t.Fatal("the new kind of job is not offered")
	}
	// one only people may post is not a merchant's
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	in := waiterJob()
	in.Category = "test_role"
	_, err = a.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
	wantCode(t, err, "CATEGORY_NOT_MERCHANT")
	form, err := a.JobFormOf(ctx, s.branchID)
	noErr(t, err)
	if slices.ContainsFunc(form.Categories, func(c app.HireCategory) bool { return c.Code == "test_role" }) || form.Industry != "food" {
		t.Fatalf("the form offers %+v", form.Industry)
	}
	// an industry the platform turns off takes its kinds of job with it
	for i := range next.Industries {
		if next.Industries[i].Code == "test_ind" {
			next.Industries[i].Active = false
		}
	}
	noErr(t, a.SaveHireTree(ctx, admin, next))
	cats, err := a.HireCategories(ctx, false)
	noErr(t, err)
	if slices.ContainsFunc(cats, func(c app.HireCategory) bool { return c.Code == "test_role" }) {
		t.Fatal("a kind of job of an industry turned off is offered")
	}

	// a store posts a shop's job and a one-off job: the channel by industry
	shop := waiterJob()
	shop.Category, shop.Title = "shop_assistant", "店员"
	retail := postJob(t, s, shop)
	food := postJob(t, s, waiterJob())
	tomorrow := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	gig := waiterJob()
	gig.Category, gig.Title, gig.Kind, gig.PayUnit, gig.PayMin, gig.PayMax = "moving_help", "周六搬家帮手", "gig", "job", 150000, 200000

	// a one-off job says its days and about how long it takes
	_, err = a.PreviewJob(ctx, s.branchID, 0, gig)
	noErr(t, err)
	_, err = a.CreateJob(ctx, s.branchID, 0, gig, uniq("k"))
	wantCode(t, err, "GIG_DATES")
	gig.GigDates = []app.GigDate{{Date: tomorrow, Start: "09:00", End: "13:00"}, {Date: tomorrow, Start: "14:00", End: "18:00"}}
	gig.GigHours = 4
	_, err = a.CreateJob(ctx, s.branchID, 0, gig, uniq("k"))
	wantCode(t, err, "GIG_DATES") // each day once
	gig.GigDates = gig.GigDates[:1]
	// paid by the job only when it is one
	part := waiterJob()
	part.PayUnit = "job"
	_, err = a.CreateJob(ctx, s.branchID, 0, part, uniq("k"))
	wantCode(t, err, "PAY_RANGE")
	// (another store: three industries in a week are looked at first)
	s2 := hiringStore(t, p, uniq("city"))
	g := postJob(t, s2, gig)
	if g.Status != "published" {
		t.Fatalf("a one-off job: %+v", g)
	}
	var ends time.Time
	var hours int
	noErr(t, a.DB.QueryRow(ctx, `SELECT expires_at, gig_hours FROM hire_posts WHERE id=$1`, g.ID).Scan(&ends, &hours))
	if hours != 4 || ends.After(time.Now().AddDate(0, 0, 4)) {
		t.Fatalf("it ends at %v after %d hours", ends, hours)
	}
	d, err := a.JobOf(ctx, g.ID, 0, nil, nil)
	noErr(t, err)
	if len(d.GigDates) != 1 || d.GigDates[0].Date != tomorrow || d.GigHours != 4 {
		t.Fatalf("its days %+v", d.GigDates)
	}

	page, err := a.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5, Ind: "retail"})
	noErr(t, err)
	if len(page.Jobs) != 1 || page.Jobs[0].ID != retail.ID {
		t.Fatalf("retail jobs %+v", page.Jobs)
	}
	counts := map[string]int{}
	for _, c := range page.Inds {
		counts[c.Code] = c.N
	}
	if counts["retail"] != 1 || counts["food"] != 1 || counts["gig"] != 1 {
		t.Fatalf("the industries' counts %+v", page.Inds)
	}
	page, err = a.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5, Kind: "gig"})
	noErr(t, err)
	if len(page.Jobs) != 1 || page.Jobs[0].ID != g.ID || len(page.Jobs[0].GigDates) != 1 {
		t.Fatalf("one-off jobs %+v", page.Jobs)
	}
	page, err = a.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5, Cat: "waiter"})
	noErr(t, err)
	if len(page.Jobs) != 1 || page.Jobs[0].ID != food.ID {
		t.Fatalf("waiters %+v", page.Jobs)
	}
}

func TestJobBannedHeldAndMinWage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))

	// work the channel does not take: refused, with the rule (§7.1)
	in := waiterJob()
	in.Body = "在家兼职，手机就能做，日入500"
	_, err := a.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
	wantCode(t, err, "JOB_CHECK")
	dt := err.(*app.Error).Details.(map[string]any)
	if f := dt["failed"].([]string); !slices.Contains(f, "banned") || dt["rule"] != 2 {
		t.Fatalf("refused for %v, rule %v", f, dt["rule"])
	}
	// what is often a scam waits for the platform
	in = waiterJob()
	in.Title, in.Body = "日结搬运", "仓库搬货，日结工资。"
	held := postJob(t, s, in)
	if held.Status != "pending" || !slices.Contains(held.Flags, "risky") {
		t.Fatalf("a word worth a look: %+v", held)
	}
	// and every job of a kind the platform looks at first
	in = waiterJob()
	in.Category, in.Title, in.Body = "confinement", "月嫂", "照顾产妇和新生儿 26 天。"
	held = postJob(t, s, in)
	if held.Status != "pending" || !slices.Contains(held.Flags, "role") {
		t.Fatalf("a kind looked at first: %+v", held)
	}
	// jobs of three industries in a week: looked at
	in = waiterJob()
	in.Category, in.Title, in.Body = "electrician", "水电工", "装修工地水电。"
	held = postJob(t, s, in)
	if !slices.Contains(held.Flags, "mixed") {
		t.Fatalf("three industries: %+v", held)
	}
	// a sign the platform raised on the merchant holds its jobs
	_, err = a.DB.Exec(ctx, `INSERT INTO merchant_flags (merchant_id, kind, detail) SELECT merchant_id, 'brand', '' FROM branches WHERE id=$1`, s.branchID)
	noErr(t, err)
	chk, err := a.PreviewJob(ctx, s.branchID, 0, waiterJob())
	noErr(t, err)
	if !chk.Held || !slices.Contains(chk.Flags, "brand") {
		t.Fatalf("a brand sign: %+v", chk)
	}

	// the minimum wage of a kind of job; where the law says so, under it is refused
	admin := adminActor(t)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM hire_min_wages WHERE country_code='ZY'`)
	})
	_, err = a.SaveMinWage(ctx, admin, 0, app.MinWage{Country: "ZY", Amount: 50000, Unit: "day", Currency: "PHP", Source: "https://example.org"})
	noErr(t, err)
	_, err = a.SaveMinWage(ctx, admin, 0, app.MinWage{Country: "ZY", Category: "waiter", Amount: 80000, Unit: "day", Currency: "PHP",
		Source: "https://example.org"})
	noErr(t, err)
	_, err = a.SaveMinWage(ctx, admin, 0, app.MinWage{Country: "ZY", Category: "nope", Amount: 1, Unit: "day", Currency: "PHP",
		Source: "https://example.org"})
	wantCode(t, err, "VALIDATION")
	o := hiringStore(t, p, uniq("city"))
	_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='ZY' WHERE id=$1`, o.branchID)
	noErr(t, err)
	countrySwitch(t, "ZY", func(c *app.ChannelCountry) { c.MinWageBlock = false })
	in = waiterJob() // 700 a day: over the minimum, under a waiter's
	chk, err = a.PreviewJob(ctx, o.branchID, 0, in)
	noErr(t, err)
	if !slices.Contains(chk.Flags, "low_pay") || chk.MinWage == nil || chk.MinWage.Category != "waiter" || chk.MinWageBlock {
		t.Fatalf("a waiter under a waiter's minimum: %+v", chk)
	}
	in.Category = "dishwasher"
	chk, err = a.PreviewJob(ctx, o.branchID, 0, in)
	noErr(t, err)
	if slices.Contains(chk.Flags, "low_pay") || chk.MinWage == nil || chk.MinWage.Category != "" {
		t.Fatalf("a dishwasher over the minimum: %+v", chk)
	}
	countrySwitch(t, "ZY", func(c *app.ChannelCountry) { c.MinWageBlock = true })
	_, err = a.CreateJob(ctx, o.branchID, 0, waiterJob(), uniq("k"))
	wantCode(t, err, "JOB_CHECK")
	if f := err.(*app.Error).Details.(map[string]any)["failed"].([]string); !slices.Contains(f, "min_wage") {
		t.Fatalf("blocked for %v", f)
	}
	ok := waiterJob()
	ok.PayMin, ok.PayMax = 80000, 90000
	chk, err = a.PreviewJob(ctx, o.branchID, 0, ok)
	noErr(t, err)
	if !chk.MinWageBlock || !chk.Checks["min_wage"] {
		t.Fatalf("at the minimum: %+v", chk)
	}
	// Australia blocks by default
	set, err := a.ChannelSettingsOf(ctx)
	noErr(t, err)
	for _, c := range set.Countries {
		if c.Code == "AU" && !c.MinWageBlock {
			t.Fatalf("Australia %+v", c)
		}
	}
}

// The small page of a merchant who only hires is listed (§10): its name,
// industry and jobs, the organization as structured data, no hours or goods;
// a one-off job is TEMPORARY, and paid by the job it has no baseSalary.
func TestSEOHireOnly(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	out := signup(t, hireOnlyInput(signupPhone()))
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, q, args...)
		noErr(t, err)
	}
	exec(`UPDATE branches SET district='Sukhumvit' WHERE id=$1`, out.BranchID)
	day := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO hire_posts (branch_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency,
			perks, permit, body, lang, status, expires_at, published_at, gig_dates, gig_hours)
		VALUES ($1, 'moving_help', '搬家帮手', 'gig', 2, 150000, 200000, 'job', 'THB', '{}', 'have', '周六搬家', 'zh',
			'published', now() + interval '5 days', now(), $2, 4) RETURNING id`, out.BranchID, `[{"date":"`+day+`","start":"09:00","end":"13:00"}]`).Scan(&id))

	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/mall/s/"+out.Slug, "zh")
	noErr(t, err)
	if h.Status != 200 || h.Robots != "" || !strings.Contains(h.Title, "正在招聘") || !strings.Contains(h.Description, "家政") ||
		!strings.Contains(h.Body, "搬家帮手") || !strings.Contains(h.Body, "商家 · 只招人") || strings.Contains(h.Body, "营业时间") {
		t.Fatalf("its page: %+v", h)
	}
	own, err := a.StoreHome(ctx, brandOf(t, out.BranchID), "https://order.test")
	noErr(t, err)
	oh, err := a.PageHead(ctx, own, strings.TrimSuffix(strings.TrimPrefix(own, "https://"), "/"), "/", "zh")
	noErr(t, err)
	if v := pageLD(t, oh); v != nil {
		org := v["@graph"].([]any)[0].(map[string]any)
		if org["@type"] != "Organization" || org["openingHoursSpecification"] != nil {
			t.Fatalf("its structured data %v", v)
		}
	}

	h, err = a.PageHead(ctx, "https://order.test", "order.test", fmt.Sprintf("/jobs/%d", id), "zh")
	noErr(t, err)
	jp := pageLD(t, h)
	if jp["employmentType"] != "TEMPORARY" || jp["baseSalary"] != nil || !strings.Contains(h.Body, day+" 09:00–13:00") ||
		!strings.Contains(h.Body, "/次") {
		t.Fatalf("a one-off job: %v\n%s", jp, h.Body)
	}
}

func brandOf(t *testing.T, branchID int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, branchID).Scan(&id))
	return id
}
