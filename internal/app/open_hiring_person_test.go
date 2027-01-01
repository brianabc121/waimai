package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 求职招聘开放给个人 (docs/OPEN_HIRING_DESIGN.md, second part): a person
// posts a job for their home or a one-off job; the door never leaves the
// server but on the interview card of the place of work; their first jobs,
// a job living in and a number not of the country are looked at first; the
// conversation is with the person; the platform stops a person's hiring.

// personHiring is a market where people may post jobs, with a store in it
// that is a place to meet.
func personHiring(t *testing.T, mod func(*app.ChannelRules), foreignHold bool) *market {
	t.Helper()
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) {
		r.MarketSamplePct, r.MarketNewHeld = 0, 0
		r.PersonJobsLive, r.PersonJobsDay, r.PersonJobsHeld = 10, 10, 0
		if mod != nil {
			mod(r)
		}
	})
	_, err := testApp.SaveChannelCountry(context.Background(), adminActor(t), app.ChannelCountry{Code: m.p.cc, JobsOn: true, Market: "open",
		MarketAge: 16, ApplyAge: 18, HirePerson: true, HireForeignPhoneHold: foreignHold})
	noErr(t, err)
	// the city of the plaza the place of work is in
	plazaOf(t, m.s)
	return m
}

// homeJob is a person's job for their home: the door is kept, the area shown.
func (m *market) homeJob(title string) app.PersonJobIn {
	return app.PersonJobIn{JobIn: app.JobIn{Category: "housekeeper", Title: title, Kind: "part", Headcount: 1, PayMin: 60000, PayMax: 70000,
		PayUnit: "day", Experience: "any", Permit: "have", Langs: []app.JobLang{{Code: "zh", Level: "speak"}},
		Body: "每周一三五上午打扫三房两厅，擦窗、洗衣、整理厨房。" + word("编号")},
		PosterName: "陈太太", Lat: m.p.lat + 0.002, Lng: m.p.lng, Addr: "翠景花园 7 栋 12B", Area: "Legazpi Village"}
}

// poster is a customer who took the rules of posting jobs.
func poster(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	noErr(t, testApp.TakeHireRules(context.Background(), id))
	return id
}

func postHome(t *testing.T, m *market, who int64, in app.PersonJobIn) *app.SavedJob {
	t.Helper()
	out, err := testApp.CreatePersonJob(context.Background(), who, in, uniq("k"))
	noErr(t, err)
	return out
}

func TestPersonJobPost(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := personHiring(t, func(r *app.ChannelRules) { r.PersonJobsHeld = 1 }, false)
	who, _ := customer(t)

	// the form: the rules first, and only the kinds of job a person may post
	form, err := testApp.PersonHireFormOf(ctx, who, m.at(0.002))
	noErr(t, err)
	if !slices.Contains(form.Need, "rules") || !form.On || form.Country != m.p.cc || !form.Held || form.Merchant {
		t.Fatalf("form %+v", form)
	}
	for _, c := range form.Categories {
		if !slices.Contains(c.Who, "person") {
			t.Fatalf("a business's kind of job on a person's form: %s", c.Code)
		}
	}
	if !slices.ContainsFunc(form.Categories, func(c app.HireCategory) bool { return c.Code == "housekeeper" }) ||
		slices.ContainsFunc(form.Categories, func(c app.HireCategory) bool { return c.Code == "waiter" }) {
		t.Fatalf("categories %+v", form.Categories)
	}
	_, err = testApp.CreatePersonJob(ctx, who, m.homeJob("钟点工阿姨"), uniq("k"))
	wantCode(t, err, "COMMUNITY_GATE")
	noErr(t, testApp.TakeHireRules(ctx, who))

	// a business's kind of job, a place not picked, a name too long
	in := m.homeJob("钟点工阿姨")
	in.Category = "waiter"
	_, err = testApp.CreatePersonJob(ctx, who, in, uniq("k"))
	wantCode(t, err, "CATEGORY_NOT_PERSON")
	in = m.homeJob("钟点工阿姨")
	in.Lat, in.Lng = 0, 0
	_, err = testApp.CreatePersonJob(ctx, who, in, uniq("k"))
	wantCode(t, err, "NEED_PLACE")
	in = m.homeJob("钟点工阿姨")
	in.PosterName = strings.Repeat("陈", 21)
	_, err = testApp.CreatePersonJob(ctx, who, in, uniq("k"))
	wantCode(t, err, "POSTER_NAME")

	// a country where people do not post jobs
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, JobsOn: true, Market: "open", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)
	_, err = testApp.CreatePersonJob(ctx, who, m.homeJob("钟点工阿姨"), uniq("k"))
	wantCode(t, err, "HIRE_PERSON_OFF")
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, JobsOn: true, Market: "open", MarketAge: 16,
		ApplyAge: 18, HirePerson: true})
	noErr(t, err)

	// the first job is looked at first; not shown until it is let out
	first := postHome(t, m, who, m.homeJob("钟点工阿姨"))
	if first.Status != "pending" || !slices.Contains(first.Flags, "person_new") {
		t.Fatalf("first %+v", first)
	}
	_, err = testApp.JobOf(ctx, first.ID, 0, nil, nil)
	wantCode(t, err, "JOB_NOT_FOUND")
	decideLast(t, "job", first.ID, app.DecideIn{Decision: "keep"})
	if st, _ := jobStatus(t, first.ID); st != "published" {
		t.Fatalf("kept: %s", st)
	}

	// what anyone reads: the area and a point some hundred metres off, never the door
	d, err := testApp.JobOf(ctx, first.ID, 0, nil, nil)
	noErr(t, err)
	if !d.Store.Person || d.Store.Name != "陈太太" || d.Store.Address != "" || d.Store.District != "Legazpi Village" || d.Store.Lat == nil {
		t.Fatalf("detail %+v", d.Store)
	}
	off := haversineM(*d.Store.Lat, *d.Store.Lng, m.p.lat+0.002, m.p.lng)
	if off < 250 || off > 550 {
		t.Fatalf("the point shown is %.0f m from the place", off)
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "翠景花园") || strings.Contains(string(b), "12B") {
		t.Fatalf("the door in the job: %s", b)
	}
	near := m.p.lat + 0.003
	list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &near, Lng: &m.p.lng, DistKm: 5, Poster: "person"})
	noErr(t, err)
	if !slices.ContainsFunc(list.Jobs, func(c *app.JobCard) bool { return c.ID == first.ID }) {
		t.Fatalf("person's jobs %+v", list.Jobs)
	}
	b, _ = json.Marshal(list)
	if strings.Contains(string(b), "翠景花园") {
		t.Fatalf("the door in the list")
	}
	list, err = testApp.Jobs(ctx, app.JobQuery{Lat: &near, Lng: &m.p.lng, DistKm: 5, Poster: "merchant"})
	noErr(t, err)
	if slices.ContainsFunc(list.Jobs, func(c *app.JobCard) bool { return c.ID == first.ID }) {
		t.Fatalf("a person's job among the merchants'")
	}

	// the next goes out straight away; the same again in a day does not
	second := postHome(t, m, who, m.homeJob("做饭阿姨"))
	if second.Status != "published" || len(second.Flags) != 0 {
		t.Fatalf("second %+v", second)
	}
	again := m.homeJob("做饭阿姨")
	again.Body = mustJobBody(t, second.ID)
	_, err = testApp.CreatePersonJob(ctx, who, again, uniq("k"))
	wantCode(t, err, "JOB_REPEAT")

	// living in is looked at first, and only for a home or care job
	live := m.homeJob("住家保姆")
	live.Category, live.LiveIn = "live_in", true
	lj := postHome(t, m, who, live)
	if lj.Status != "pending" || !slices.Contains(lj.Flags, "live_in") {
		t.Fatalf("live in %+v", lj)
	}
	tutor := m.homeJob("小学数学家教")
	tutor.Category, tutor.LiveIn = "tutor", true
	tj := postHome(t, m, who, tutor)
	var liveIn bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT live_in FROM hire_posts WHERE id=$1`, tj.ID).Scan(&liveIn))
	if liveIn || tj.Status != "published" {
		t.Fatalf("a tutor does not live in: %v %s", liveIn, tj.Status)
	}
	// R35: living in said in the words, the box not ticked, is looked at first too
	words := m.homeJob("钟点工阿姨")
	words.Body += "，包吃住，周末休息。"
	wj := postHome(t, m, who, words)
	if wj.Status != "pending" || !slices.Contains(wj.Flags, "live_in") {
		t.Fatalf("live in in the words %+v", wj)
	}

	// a number not of the country: every job is looked at first where the country says so
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: m.p.cc, JobsOn: true, Market: "open", MarketAge: 16,
		ApplyAge: 18, HirePerson: true, HireForeignPhoneHold: true})
	noErr(t, err)
	form, err = testApp.PersonHireFormOf(ctx, who, m.at(0.002))
	noErr(t, err)
	if !form.Foreign || form.Held || len(form.Need) != 0 || !form.Posted {
		t.Fatalf("form after %+v", form)
	}
	fj := postHome(t, m, who, m.homeJob("遛狗"))
	if fj.Status != "pending" || !slices.Contains(fj.Flags, "foreign_phone") {
		t.Fatalf("foreign %+v", fj)
	}

	// the platform's limits: jobs hiring at once
	channelRules(t, func(r *app.ChannelRules) { r.PersonJobsLive, r.PersonJobsDay, r.PersonJobsHeld = 2, 10, 0 })
	_, err = testApp.CreatePersonJob(ctx, who, m.homeJob("洗车"), uniq("k"))
	wantCode(t, err, "DAILY_LIMIT")

	// a merchant posts in the back office, under the store's name
	boss, phone := customer(t)
	noErr(t, testApp.TakeHireRules(ctx, boss))
	_, err = testApp.DB.Exec(ctx, `UPDATE users SET phone=$2, phone_verified_at=now() WHERE id=$1`, hireOwner(t, m.s).ID, phone)
	noErr(t, err)
	form, err = testApp.PersonHireFormOf(ctx, boss, m.at(0.002))
	noErr(t, err)
	if !form.Merchant {
		t.Fatalf("a merchant's number")
	}
	_, err = testApp.CreatePersonJob(ctx, boss, m.homeJob("钟点工"), uniq("k"))
	wantCode(t, err, "HIRE_MERCHANT")

	// "我的招聘" lists them, with the door for the person themself
	mine, err := testApp.MyHiringJobs(ctx, who)
	noErr(t, err)
	if len(mine) != 6 {
		t.Fatalf("mine %d", len(mine))
	}
	one, err := testApp.MyHiringJobOf(ctx, who, first.ID)
	noErr(t, err)
	if one.Place == nil || one.Place.Addr != "翠景花园 7 栋 12B" {
		t.Fatalf("my job's place %+v", one.Place)
	}
	_, err = testApp.MyHiringJobOf(ctx, boss, first.ID)
	wantCode(t, err, "JOB_NOT_FOUND")
}

func mustJobBody(t *testing.T, id int64) string {
	t.Helper()
	var b string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT body FROM hire_posts WHERE id=$1`, id).Scan(&b))
	return b
}

func haversineM(lat1, lng1, lat2, lng2 float64) float64 {
	r := math.Pi / 180
	dLat, dLng := (lat2-lat1)*r, (lng2-lng1)*r
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 6371000 * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func TestPersonJobApplyInterviewHire(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := personHiring(t, nil, false)
	who := poster(t)
	job := postHome(t, m, who, m.homeJob("钟点工阿姨"))
	if job.Status != "published" {
		t.Fatalf("job %+v", job)
	}

	// not one's own job
	_, err := testApp.Apply(ctx, who, job.ID, app.ApplyIn{PermitOK: true, AgeOK: true}, uniq("k"))
	wantCode(t, err, "OWN_JOB")

	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "周一三五都可以"}, uniq("k"))
	noErr(t, err)
	// one waits on "我的", until "我的招聘" is opened
	form, err := testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Waiting != 1 {
		t.Fatalf("waiting %d", form.Waiting)
	}
	noErr(t, testApp.SeenMyHiring(ctx, who))
	form, err = testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Waiting != 0 {
		t.Fatalf("seen: %d", form.Waiting)
	}

	// the conversation is with the person who posted it
	var seller int64
	var branch *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(seller_id, 0), branch_id FROM deal_threads WHERE id=$1`, applied.ThreadID).Scan(&seller, &branch))
	if seller != who || branch != nil {
		t.Fatalf("thread with %d / %v", seller, branch)
	}
	sa, err := testApp.MyHiringApplicationOf(ctx, who, applied.ID)
	noErr(t, err)
	if sa.Card == nil || sa.Card.Name != "小林" || sa.Card.Lat != nil || sa.Phone != "" {
		t.Fatalf("the person's view: %+v", sa)
	}
	other := poster(t)
	_, err = testApp.MyHiringApplicationOf(ctx, other, applied.ID)
	wantCode(t, err, "APPLICATION_NOT_FOUND")
	me := app.DealParty{CustomerID: who}
	_, err = testApp.SendDeal(ctx, me, applied.ThreadID, app.DealIn{Body: "你好，周一上午九点方便吗", ClientID: "p1"})
	noErr(t, err)
	cv, err := testApp.DealOf(ctx, app.DealParty{CustomerID: cust}, applied.ThreadID, 0)
	noErr(t, err)
	pv, err := testApp.DealOf(ctx, me, applied.ThreadID, 0)
	noErr(t, err)
	if cv.Me != "customer" || pv.Me != "other" {
		t.Fatalf("sides %s / %s", cv.Me, pv.Me)
	}
	_, err = testApp.DealOf(ctx, app.DealParty{CustomerID: other}, applied.ThreadID, 0)
	if err == nil {
		t.Fatalf("someone else reads the conversation")
	}

	// the person's inbox has the conversation of their job
	inbox, err := testApp.CustomerInbox(ctx, who, nil)
	noErr(t, err)
	i := slices.IndexFunc(inbox.Rows, func(r *app.InboxRow) bool { return r.Kind == app.InboxHiring && r.ID == applied.ID })
	if i < 0 || inbox.Rows[i].Hiring == nil || inbox.Rows[i].Hiring.ThreadID != applied.ThreadID || inbox.Rows[i].Hiring.Name != "小林" {
		t.Fatalf("inbox %+v", inbox.Rows)
	}

	// an interview at a place to meet near the job
	noErr(t, testApp.SetMeetSpot(ctx, m.s.branchID, 0, true))
	spots, err := testApp.MyHiringMeetSpots(ctx, who, applied.ID)
	noErr(t, err)
	if !slices.ContainsFunc(spots, func(s app.MeetSpot) bool { return s.ID == m.s.branchID }) {
		t.Fatalf("spots %+v", spots)
	}
	at := time.Now().Add(30 * time.Hour)
	err = testApp.MyHiringInterview(ctx, who, applied.ID, app.InterviewIn{At: at, Who: "陈太太", Place: "meet", Spot: -1})
	wantCode(t, err, "NO_SPOT")
	err = testApp.MyHiringInterview(ctx, who, applied.ID, app.InterviewIn{At: at, Who: "陈太太", Place: "public"})
	wantCode(t, err, "NEED_PLACE_NAME")
	noErr(t, testApp.MyHiringInterview(ctx, who, applied.ID, app.InterviewIn{At: at, Who: "陈太太", Place: "meet", Spot: m.s.branchID}))
	mine, err := testApp.MyApplicationOf(ctx, cust, applied.ID)
	noErr(t, err)
	var iv map[string]any
	noErr(t, json.Unmarshal(mine.Interview, &iv))
	b, _ := json.Marshal(mine)
	if mine.Status != "interview" || iv["place"] != "meet" || iv["name"] == "" || strings.Contains(string(b), "翠景花园") {
		t.Fatalf("meet: %v / %s", iv, b)
	}

	// the applicant would rather meet first; the person then gives the place of work
	noErr(t, testApp.ReplyInterview(ctx, cust, applied.ID, app.InterviewReply{Reply: "meet"}))
	noErr(t, testApp.MyHiringInterview(ctx, who, applied.ID, app.InterviewIn{At: at, Who: "陈太太", Place: "work"}))
	mine, err = testApp.MyApplicationOf(ctx, cust, applied.ID)
	noErr(t, err)
	iv = nil
	noErr(t, json.Unmarshal(mine.Interview, &iv))
	if iv["place"] != "work" || !strings.Contains(iv["address"].(string), "翠景花园 7 栋 12B") {
		t.Fatalf("work: %v", iv)
	}
	// the door is this applicant's only: another one's job card has none
	two := seeker(t)
	a2, err := testApp.Apply(ctx, two, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	theirs, err := testApp.MyApplicationOf(ctx, two, a2.ID)
	noErr(t, err)
	b, _ = json.Marshal(theirs)
	if strings.Contains(string(b), "翠景花园") {
		t.Fatalf("the door to another applicant: %s", b)
	}
	// a store's interview is at the store: "meet" is a person's job's only
	s := hiringStore(t, newHirePlace(), uniq("city"))
	sj := postJob(t, s, waiterJob())
	sa3, err := testApp.Apply(ctx, two, sj.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.SetInterview(ctx, s.branchID, hireOwner(t, s).ID, sa3.ID, app.InterviewIn{At: at, Who: "王经理"}))
	err = testApp.ReplyInterview(ctx, two, sa3.ID, app.InterviewReply{Reply: "meet"})
	wantCode(t, err, "VALIDATION")

	// hired: no member of staff, a card in the conversation saying what it means
	noErr(t, testApp.MyHiringHire(ctx, who, applied.ID))
	if mustApplication(t, applied.ID) != "hired" {
		t.Fatalf("hired")
	}
	pv, err = testApp.DealOf(ctx, me, applied.ThreadID, 0)
	noErr(t, err)
	hired := slices.IndexFunc(pv.Messages, func(x app.DealMessage) bool { return x.Kind == "hired" })
	var card map[string]any
	if hired >= 0 {
		noErr(t, json.Unmarshal(pv.Messages[hired].Data, &card))
	}
	if card["person"] != true || card["country"] != m.p.cc || card["live_in"] != false {
		t.Fatalf("hired card %v", card)
	}
	var msgs int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='jobs.hired'`, cust).Scan(&msgs))
	if msgs != 1 {
		t.Fatalf("told of the hire: %d", msgs)
	}
	err = testApp.MyHiringHire(ctx, who, applied.ID)
	wantCode(t, err, "HIRED")
	// the start is settled in the conversation: it stays on the list
	inbox, err = testApp.CustomerInbox(ctx, who, nil)
	noErr(t, err)
	i = slices.IndexFunc(inbox.Rows, func(r *app.InboxRow) bool { return r.Kind == app.InboxHiring && r.ID == applied.ID })
	if i < 0 || inbox.Rows[i].Archived || inbox.Rows[i].Closed {
		t.Fatalf("hired conversation %+v", inbox.Rows)
	}
	noErr(t, testApp.MyHiringReject(ctx, who, a2.ID, "hours"))
	if mustApplication(t, a2.ID) != "rejected" {
		t.Fatalf("rejected")
	}
	apps, err := testApp.MyHiringApplications(ctx, who, "", 0)
	noErr(t, err)
	if apps.Counts["all"] != 2 || apps.Counts["hired"] != 1 || apps.Counts["rejected"] != 1 {
		t.Fatalf("counts %v", apps.Counts)
	}

	inboxShaken(t, who, app.InboxHiring)
	inboxShaken(t, cust, app.InboxJob)
}

func TestPersonHiringStopsAndReports(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := personHiring(t, nil, false)
	who := poster(t)
	job := postHome(t, m, who, m.homeJob("钟点工阿姨"))
	near := m.p.lat + 0.003
	shown := func() bool {
		t.Helper()
		list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &near, Lng: &m.p.lng, DistKm: 5, Poster: "person"})
		noErr(t, err)
		return slices.ContainsFunc(list.Jobs, func(c *app.JobCard) bool { return c.ID == job.ID })
	}
	if !shown() {
		t.Fatalf("not shown")
	}

	// two applicants block the person: no new job until the platform looks
	for range 2 {
		c := seeker(t)
		a, err := testApp.Apply(ctx, c, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
		noErr(t, err)
		noErr(t, testApp.BlockDeal(ctx, app.DealParty{CustomerID: c}, a.ThreadID, true))
	}
	form, err := testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if !form.Paused {
		t.Fatalf("not paused")
	}
	_, err = testApp.CreatePersonJob(ctx, who, m.homeJob("做饭阿姨"), uniq("k"))
	wantCode(t, err, "HIRE_PAUSED")
	persons, err := testApp.HirePersons(ctx, "", "reported")
	noErr(t, err)
	i := slices.IndexFunc(persons, func(p app.HirePosterPerson) bool { return p.CustomerID == who })
	if i < 0 || persons[i].Blocks != 2 || !slices.Contains(persons[i].Flags, "paused") || persons[i].Nickname != "陈太太" {
		t.Fatalf("the platform's list %+v", persons)
	}
	decideLast(t, "job", job.ID, app.DecideIn{Decision: "keep"})
	form, err = testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Paused {
		t.Fatalf("still paused after the platform looked")
	}

	// passing oneself off as another: a reason of its own
	reporter, _ := customer(t)
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: reporter}, app.ReportIn{Kind: "job", ID: job.ID, Reason: "impersonate"}))
	var reason string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reason FROM content_reports WHERE target_kind='job' AND target_id=$1 AND customer_id=$2`, job.ID, reporter).Scan(&reason))
	if reason != "impersonate" {
		t.Fatalf("reason %s", reason)
	}
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: who}, app.ReportIn{Kind: "job", ID: job.ID, Reason: "scam"})
	wantCode(t, err, "NOT_FOUND")
	// one since the platform looked: the blocks before were dealt with
	form, err = testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Paused {
		t.Fatalf("paused by one report after the look")
	}
	// R32: a second new account (never ordered) reporting weighs half too:
	// two new accounts do not pause a person
	other, _ := customer(t)
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: other}, app.ReportIn{Kind: "job", ID: job.ID, Reason: "scam"}))
	form, err = testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Paused {
		t.Fatalf("paused by two new accounts' reports")
	}

	// the platform stops their hiring: the jobs leave, ordering goes on
	err = testApp.StopPersonHiring(ctx, adminActor(t), who, app.MuteIn{Days: 7})
	wantCode(t, err, "VALIDATION")
	noErr(t, testApp.StopPersonHiring(ctx, adminActor(t), who, app.MuteIn{Days: 7, Rule: 1, Note: "冒充中介"}))
	if shown() {
		t.Fatalf("shown while stopped")
	}
	// R33: its page is gone too, and its page for search engines says 410
	_, err = testApp.JobOf(ctx, job.ID, 0, nil, nil)
	wantCode(t, err, "JOB_NOT_FOUND")
	head, err := testApp.PageHead(ctx, "", "", fmt.Sprintf("/jobs/%d", job.ID), "zh")
	noErr(t, err)
	if head.Status != http.StatusGone {
		t.Fatalf("search engines' page %d", head.Status)
	}
	late := seeker(t)
	_, err = testApp.Apply(ctx, late, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "JOB_CLOSED")
	_, err = testApp.CreatePersonJob(ctx, who, m.homeJob("做饭阿姨"), uniq("k"))
	wantCode(t, err, "HIRE_OFF")
	form, err = testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if form.Off == nil || form.Off.Before(time.Now().Add(6*24*time.Hour)) {
		t.Fatalf("off %v", form.Off)
	}
	acts, err := testApp.MyHiringActions(ctx, who)
	noErr(t, err)
	if !slices.ContainsFunc(acts, func(a app.ModAction) bool { return a.Kind == "hire_off_customer" }) {
		t.Fatalf("actions %+v", acts)
	}
	var told int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key LIKE 'community.hire_off%'`, who).Scan(&told))
	if told != 1 {
		t.Fatalf("told why: %d", told)
	}
	persons, err = testApp.HirePersons(ctx, "", "off")
	noErr(t, err)
	if !slices.ContainsFunc(persons, func(p app.HirePosterPerson) bool { return p.CustomerID == who && p.OffUntil != nil }) {
		t.Fatalf("stopped list")
	}

	// let go again: the jobs come back; the next is looked at first
	noErr(t, testApp.ResumePersonHiring(ctx, adminActor(t), who))
	if !shown() {
		t.Fatalf("not shown after resuming")
	}
	next := postHome(t, m, who, m.homeJob("做饭阿姨"))
	if next.Status != "pending" || !slices.Contains(next.Flags, "struck") {
		t.Fatalf("after a stop %+v", next)
	}
	err = testApp.ResumePersonHiring(ctx, adminActor(t), who)
	if err == nil {
		t.Fatalf("resuming twice")
	}
}

// A pause holds until the platform looks: taking down a job of one's own
// that waited does not lift it, and renewing, opening again and changing a
// job wait too (docs/SECURITY_REVIEW_NEW_MODULES.md R31). The point shown
// for one person at one place is always the same, so jobs cannot be put
// together to find the home (R30).
func TestPersonHiringPauseHolds(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := personHiring(t, nil, false)
	who := poster(t)
	held := postHome(t, m, who, m.homeJob("钟点工阿姨 一"))
	job := postHome(t, m, who, m.homeJob("钟点工阿姨 二"))
	if job.Status != "published" {
		t.Fatalf("the second is out: %+v", job)
	}
	// the first waits for the platform, as a job caught by its words does
	_, err := testApp.DB.Exec(ctx, `UPDATE hire_posts SET status='pending' WHERE id=$1`, held.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO moderation_cases (target_kind, target_id, customer_id, sources, priority)
		VALUES ('job', $1, $2, '{words}', 2)`, held.ID, who)
	noErr(t, err)
	point := func(id int64) (lat, lng float64) {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT pub_lat, pub_lng FROM hire_posts WHERE id=$1`, id).Scan(&lat, &lng))
		return
	}
	la, oa := point(held.ID)
	lb, ob := point(job.ID)
	in := m.homeJob("")
	if la != lb || oa != ob {
		t.Fatalf("one home, two points: %v,%v and %v,%v", la, oa, lb, ob)
	}
	if off := metres(la, oa, in.Lat, in.Lng); off < 290 || off > 510 {
		t.Fatalf("shown %.0f m off", off)
	}
	other := poster(t)
	o := postHome(t, m, other, m.homeJob("做饭阿姨"))
	if lc, oc := point(o.ID); lc == la && oc == oa {
		t.Fatal("another person at the same place shows the same point")
	}

	for range 2 {
		c := seeker(t)
		a, err := testApp.Apply(ctx, c, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
		noErr(t, err)
		noErr(t, testApp.BlockDeal(ctx, app.DealParty{CustomerID: c}, a.ThreadID, true))
	}
	noErr(t, testApp.DeleteMyJob(ctx, who, held.ID))
	form, err := testApp.PersonHireFormOf(ctx, who, nil)
	noErr(t, err)
	if !form.Paused {
		t.Fatal("taking down a job of one's own lifted the pause")
	}
	wantCode(t, testApp.RenewMyJob(ctx, who, job.ID), "HIRE_PAUSED")
	_, err = testApp.EditPersonJob(ctx, who, job.ID, m.homeJob("钟点工阿姨 改"))
	wantCode(t, err, "HIRE_PAUSED")
	noErr(t, testApp.SetMyJobPhase(ctx, who, job.ID, "closed"))
	wantCode(t, testApp.SetMyJobPhase(ctx, who, job.ID, "open"), "HIRE_PAUSED")
	decideLast(t, "job", job.ID, app.DecideIn{Decision: "keep"})
	noErr(t, testApp.SetMyJobPhase(ctx, who, job.ID, "open"))
}
