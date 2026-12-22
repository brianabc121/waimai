package app_test

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7, first part): a store posts
// jobs for itself under the rules, customers find them near, apply with a
// copy of their card, talk with the store, get an interview and a hire that
// becomes a member of staff; the platform's reports, decisions and stops.

// channelRules sets the numbers of the channels for a test: by default
// nothing is looked at by chance and a store needs no orders to post
// straight away.
func channelRules(t *testing.T, mod func(*app.ChannelRules)) {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	r, err := testApp.ChannelSettingsOf(ctx)
	noErr(t, err)
	rules := r.Rules
	rules.JobSamplePct, rules.JobNewOrders, rules.PersonSamplePct = 0, 0, 0
	if mod != nil {
		mod(&rules)
	}
	_, err = testApp.SaveChannelRules(ctx, admin, rules)
	noErr(t, err)
	t.Cleanup(func() {
		r := rules
		r.JobSamplePct, r.JobNewOrders, r.JobNewDays, r.JobFoldScore, r.JobHighPayX = 10, 30, 30, 2, 2.5
		r.MarketFillDay = 10
		r.PersonJobsLive, r.PersonJobsDay, r.PersonJobsHeld, r.PersonSamplePct = 2, 1, 3, 30
		r.AppliesNew, r.AppliesNormal, r.AppliesLimited, r.MsgsMinute, r.MsgsMinuteLimited = 10, 20, 5, 20, 5
		_, err := testApp.SaveChannelRules(context.Background(), admin, r)
		noErr(t, err)
	})
}

// hirePlace is a place of its own for a test, far from the others' jobs.
type hirePlace struct{ lat, lng float64 }

func newHirePlace() hirePlace {
	return hirePlace{lat: 5 + rand.Float64()*10, lng: 100 + rand.Float64()*20}
}

// hiringStore is a store standing for a while at a place, in a city of its own.
func hiringStore(t *testing.T, p hirePlace, city string) *store {
	t.Helper()
	s := newStore(t, true)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET lat=$2, lng=$3, address='1 Rizal St', country_code='PH', city=$4,
		district='D', opened_at=now() - interval '90 days', created_at=now() - interval '90 days' WHERE id=$1`, s.branchID, p.lat, p.lng, city)
	noErr(t, err)
	return s
}

func waiterJob() app.JobIn {
	return app.JobIn{Category: "waiter", Title: "周末服务员", Kind: "part", Headcount: 2, PayMin: 70000, PayMax: 85000, PayUnit: "day",
		Perks: []string{"meals"}, Langs: []app.JobLang{{Code: "zh", Level: "speak"}}, Experience: "any", Permit: "have",
		Body: "周六周日中午，招待客人、上菜、收台。"}
}

func postJob(t *testing.T, s *store, in app.JobIn) *app.SavedJob {
	t.Helper()
	out, err := testApp.CreateJob(context.Background(), s.branchID, 0, in, uniq("k"))
	noErr(t, err)
	return out
}

func hireOwner(t *testing.T, s *store) *app.User {
	t.Helper()
	_, u, err := testApp.Login(context.Background(), s.ownerName, "password1")
	noErr(t, err)
	return u
}

func seeker(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	_, err := testApp.SaveSeekerCard(context.Background(), id, app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, Kinds: []string{"part"},
		Days: []int{6, 7}, Parts: []string{"noon"}, Area: "Binondo", Langs: []app.JobLang{{Code: "zh", Level: "fluent"}},
		Experience: []app.SeekerExp{{Cat: "waiter", Span: "y1"}}, Intro: "做过一年服务员", AgeOK: true}, false)
	noErr(t, err)
	return id
}

func jobStatus(t *testing.T, id int64) (status, phase string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, phase FROM hire_posts WHERE id=$1`, id).Scan(&status, &phase))
	return
}

func TestJobRules(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := newStore(t, true)

	// the place of work is the store's address: none yet, nothing to post
	_, err := testApp.CreateJob(ctx, s.branchID, 0, waiterJob(), uniq("k"))
	wantCode(t, err, "NEED_ADDRESS")
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3, address='1 Rizal St', city=$4, opened_at=now() - interval '90 days' WHERE id=$1`,
		s.branchID, p.lat, p.lng, uniq("city"))
	noErr(t, err)

	// the pay is a range, always (Q17)
	in := waiterJob()
	in.PayMin = 0
	_, err = testApp.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
	wantCode(t, err, "PAY_RANGE")
	in = waiterJob()
	in.Permit = ""
	_, err = testApp.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
	wantCode(t, err, "PERMIT_NEEDED")

	// asking for money, an age or a sex, work abroad, a contact: changed before it goes out
	for text, failed := range map[string]string{
		"入职先交押金 500":          "fee",
		"限女，35岁以下，形象好":        "discrim",
		"包机票，去迪拜工作":           "abroad",
		"加微信 abcdef12 详谈":     "contact",
		"apply at www.job.ph": "contact",
	} {
		in := waiterJob()
		in.Body = text
		_, err := testApp.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
		wantCode(t, err, "JOB_CHECK")
		d := err.(*app.Error).Details.(map[string]any)
		if f := d["failed"].([]string); !slices.Contains(f, failed) {
			t.Fatalf("%q: failed %v, want %s", text, f, failed)
		}
	}
	// a language may be asked for, and "any age" is not a condition
	in = waiterJob()
	in.Body = "会说普通话和粤语，年龄不限，男女不限，年满18岁"
	// the same words posted by another merchant this week would be held (同文多号): earlier runs' are put away
	_, err = testApp.DB.Exec(ctx, `UPDATE hire_posts SET status='deleted' WHERE body=$1`, in.Body)
	noErr(t, err)
	chk, err := testApp.PreviewJob(ctx, s.branchID, 0, in)
	noErr(t, err)
	for k, v := range chk.Checks {
		if !v {
			t.Fatalf("check %s failed: %+v", k, chk)
		}
	}

	// a store standing for a while goes out straight away
	out := postJob(t, s, in)
	if out.Status != "published" || len(out.Flags) != 0 {
		t.Fatalf("an old store's job: %+v", out)
	}
	// the same job again within a day is refused
	_, err = testApp.CreateJob(ctx, s.branchID, 0, in, uniq("k"))
	wantCode(t, err, "JOB_REPEAT")

	// a new store's job waits for the platform (§7.1)
	ns := newStore(t, true)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3, address='2 Rizal St', opened_at=now() - interval '3 days' WHERE id=$1`, ns.branchID, p.lat, p.lng)
	noErr(t, err)
	held := postJob(t, ns, waiterJob())
	if held.Status != "pending" || !slices.Contains(held.Flags, "new_store") {
		t.Fatalf("a new store's job: %+v", held)
	}
	var sources []string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT sources FROM moderation_cases WHERE target_kind='job' AND target_id=$1 AND status='open'`, held.ID).Scan(&sources))
	if !slices.Contains(sources, "prereview") {
		t.Fatalf("sources %v", sources)
	}
	list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5})
	noErr(t, err)
	if len(list.Jobs) != 1 || list.Jobs[0].ID != out.ID {
		t.Fatalf("the channel shows what is out only: %+v", list.Jobs)
	}
	// the platform lets it out: its days start now
	admin := adminActor(t)
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='job' AND target_id=$1 AND status='open'`, held.ID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "keep"}))
	if st, _ := jobStatus(t, held.ID); st != "published" {
		t.Fatalf("kept: %s", st)
	}

	// pay far over what the city pays is held; under the local minimum is a hint
	city := uniq("city")
	for i := 0; i < 3; i++ {
		o := hiringStore(t, p, city)
		j := waiterJob()
		j.Title = "服务员" + string(rune('A'+i))
		postJob(t, o, j)
	}
	hi := hiringStore(t, p, city)
	j := waiterJob()
	j.PayMin, j.PayMax = 300000, 400000
	got := postJob(t, hi, j)
	if got.Status != "pending" || !slices.Contains(got.Flags, "high_pay") {
		t.Fatalf("too good to be true: %+v", got)
	}
	_, err = testApp.SaveMinWage(ctx, admin, 0, app.MinWage{Country: "ZZ", Amount: 64500, Unit: "day", Currency: "PHP", Source: "https://example.org"})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET country_code='ZZ' WHERE id=$1`, hi.branchID)
	noErr(t, err)
	j = waiterJob()
	j.Title, j.PayMin, j.PayMax = "洗碗", 50000, 60000
	chk, err = testApp.PreviewJob(ctx, hi.branchID, 0, j)
	noErr(t, err)
	if !slices.Contains(chk.Flags, "low_pay") || chk.MinWage == nil || chk.Held && !slices.Contains(chk.Flags, "high_pay") && !slices.Contains(chk.Flags, "new_store") {
		t.Fatalf("under the minimum: %+v", chk)
	}
	_, err = testApp.DB.Exec(ctx, `DELETE FROM hire_min_wages WHERE country_code='ZZ'`)
	noErr(t, err)

	// jobs switched off in a country: nothing posted, nothing shown
	_, err = testApp.SaveChannelCountry(ctx, admin, app.ChannelCountry{Code: "ZZ", JobsOn: false, Market: "view", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM channel_countries WHERE country_code='ZZ'`)
	})
	_, err = testApp.CreateJob(ctx, hi.branchID, 0, waiterJob(), uniq("k"))
	wantCode(t, err, "JOBS_OFF")
}

func TestJobApplyHire(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	job := postJob(t, s, waiterJob())

	// found near, with the store's card
	here := p.lat + 0.01
	list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &here, Lng: &p.lng, DistKm: 5})
	noErr(t, err)
	if len(list.Jobs) != 1 || list.Jobs[0].DistanceM == nil || *list.Jobs[0].DistanceM < 1000 || list.Jobs[0].Store.Days < 80 {
		t.Fatalf("near: %+v", list.Jobs)
	}

	// no card, no application; the card says the applicant is old enough
	nobody, _ := customer(t)
	_, err = testApp.Apply(ctx, nobody, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "NEED_CARD")
	_, err = testApp.SaveSeekerCard(ctx, nobody, app.SeekerCard{Name: "阿明", Wants: []string{"cook"}, Intro: "call 09171234567"}, false)
	wantCode(t, err, "CONTACT_FOUND")
	// a card is for at least one kind of job (docs/SEEKER_CARD_DESIGN.md Q4)
	_, err = testApp.SaveSeekerCard(ctx, nobody, app.SeekerCard{Name: "阿明"}, false)
	wantCode(t, err, "NEED_WANTS")
	_, err = testApp.SaveSeekerCard(ctx, nobody, app.SeekerCard{Name: "阿明", Wants: []string{"cook"}}, false)
	noErr(t, err)
	_, err = testApp.Apply(ctx, nobody, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "AGE_NEEDED")
	// a card saved before the rule, with no kind of job, is asked for one when it is sent
	_, err = testApp.DB.Exec(ctx, `UPDATE seeker_cards SET wants='{}' WHERE customer_id=$1`, nobody)
	noErr(t, err)
	_, err = testApp.Apply(ctx, nobody, job.ID, app.ApplyIn{PermitOK: true, AgeOK: true}, uniq("k"))
	wantCode(t, err, "NEED_WANTS")

	cust := seeker(t)
	// the job needs the right to work already: the applicant says so
	_, err = testApp.Apply(ctx, cust, job.ID, app.ApplyIn{}, uniq("k"))
	wantCode(t, err, "PERMIT_OK_NEEDED")
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "周末都可以"}, uniq("k"))
	noErr(t, err)
	_, err = testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "APPLIED")

	// the store sees the copy of the card, without the place, and no phone unless given
	badge, err := testApp.HireBadge(ctx, s.branchID)
	noErr(t, err)
	if badge != 1 {
		t.Fatalf("badge %d", badge)
	}
	owner := hireOwner(t, s)
	sa, err := testApp.StoreApplicationOf(ctx, s.branchID, owner.ID, applied.ID)
	noErr(t, err)
	if sa.Card == nil || sa.Card.Name != "小林" || sa.Card.Lat != nil || sa.Phone != "" || !sa.PermitOK || sa.Status != "seen" {
		t.Fatalf("store's view: %+v", sa)
	}
	other := hiringStore(t, p, uniq("city"))
	_, err = testApp.StoreApplicationOf(ctx, other.branchID, 0, applied.ID)
	wantCode(t, err, "APPLICATION_NOT_FOUND")
	mine, err := testApp.MyApplicationOf(ctx, cust, applied.ID)
	noErr(t, err)
	if mine.Status != "seen" {
		t.Fatalf("opened by the store: %s", mine.Status)
	}
	var msgs int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND kind='jobs' AND msg_key='jobs.seen'`, cust).Scan(&msgs))
	if msgs != 1 {
		t.Fatalf("told it was seen: %d", msgs)
	}

	// talking: no links; a store asking for money puts a warning under it for the applicant only
	store := app.DealParty{BranchID: s.branchID, UserID: owner.ID}
	_, err = testApp.SendDeal(ctx, store, applied.ThreadID, app.DealIn{Body: "see www.example.com"})
	wantCode(t, err, "LINK_BLOCKED")
	sent, err := testApp.SendDeal(ctx, store, applied.ThreadID, app.DealIn{Body: "来面试要先交培训费 300", ClientID: "c1"})
	noErr(t, err)
	if !slices.Contains(sent.Tips, "fee") {
		t.Fatalf("tips %v", sent.Tips)
	}
	again, err := testApp.SendDeal(ctx, store, applied.ThreadID, app.DealIn{Body: "来面试要先交培训费 300", ClientID: "c1"})
	noErr(t, err)
	if again.ID != sent.ID {
		t.Fatalf("the same client id twice is one message")
	}
	cv, err := testApp.DealOf(ctx, app.DealParty{CustomerID: cust}, applied.ThreadID, 0)
	noErr(t, err)
	sv, err := testApp.DealOf(ctx, store, applied.ThreadID, 0)
	noErr(t, err)
	tips := func(v *app.DealView) int {
		n := 0
		for _, m := range v.Messages {
			if m.Kind == "tip" {
				n++
			}
		}
		return n
	}
	if tips(cv) != 1 || tips(sv) != 0 {
		t.Fatalf("the warning is the applicant's: %d / %d", tips(cv), tips(sv))
	}
	if st := mustApplication(t, applied.ID); st != "talking" {
		t.Fatalf("after the store wrote: %s", st)
	}
	n, err := testApp.DealUnread(ctx, cust)
	noErr(t, err)
	if n == 0 {
		t.Fatalf("unread for the applicant")
	}
	_, err = testApp.ReadDeal(ctx, app.DealParty{CustomerID: cust}, applied.ThreadID, 0)
	noErr(t, err)
	n, err = testApp.DealUnread(ctx, cust)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("read: %d", n)
	}

	// the phone, when the store asks and the applicant gives it
	noErr(t, testApp.AskPhone(ctx, s.branchID, owner.ID, applied.ID))
	noErr(t, testApp.SharePhone(ctx, cust, applied.ID))
	sa, err = testApp.StoreApplicationOf(ctx, s.branchID, owner.ID, applied.ID)
	noErr(t, err)
	if !strings.HasPrefix(sa.Phone, "+63") {
		t.Fatalf("phone %q", sa.Phone)
	}

	// an interview at the store, answered
	noErr(t, testApp.SetInterview(ctx, s.branchID, owner.ID, applied.ID, app.InterviewIn{At: time.Now().Add(26 * time.Hour), Who: "王经理", Bring: "无"}))
	noErr(t, testApp.ReplyInterview(ctx, cust, applied.ID, app.InterviewReply{Reply: "ok"}))
	mine, err = testApp.MyApplicationOf(ctx, cust, applied.ID)
	noErr(t, err)
	var iv map[string]any
	noErr(t, json.Unmarshal(mine.Interview, &iv))
	if mine.Status != "interview" || iv["reply"] != "ok" || iv["address"] != "1 Rizal St" {
		t.Fatalf("interview: %s %v", mine.Status, iv)
	}

	// hired: a member of staff who remembers where they came from
	draft, err := testApp.HireDraftOf(ctx, s.branchID, applied.ID)
	noErr(t, err)
	if draft.DisplayName != "小林" || draft.Role != "staff" || draft.Phone == "" {
		t.Fatalf("draft %+v", draft)
	}
	hired, err := testApp.Hire(ctx, s.branchID, owner, applied.ID, app.HireIn{AddStaff: true, Staff: app.NewUser{Username: uniq("w"),
		Password: "password1", DisplayName: draft.DisplayName, Phone: draft.Phone, Role: draft.Role}})
	noErr(t, err)
	var from int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT hired_from FROM users WHERE id=$1`, hired.UserID).Scan(&from))
	if from != applied.ID || mustApplication(t, applied.ID) != "hired" {
		t.Fatalf("hired from %d", from)
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='jobs.hired'`, cust).Scan(&msgs))
	if msgs != 1 {
		t.Fatalf("told of the hire: %d", msgs)
	}
	var closes *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT closes_at FROM deal_threads WHERE id=$1`, applied.ThreadID).Scan(&closes))
	if closes == nil || closes.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("the conversation closes 30 days on: %v", closes)
	}

	// another applicant: a polite no, and one who takes it back
	two := seeker(t)
	a2, err := testApp.Apply(ctx, two, job.ID, app.ApplyIn{PermitOK: true, SharePhone: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.RejectApplication(ctx, s.branchID, owner.ID, a2.ID, "hours"))
	if mustApplication(t, a2.ID) != "rejected" {
		t.Fatalf("rejected")
	}
	three := seeker(t)
	a3, err := testApp.Apply(ctx, three, job.ID, app.ApplyIn{PermitOK: true, SharePhone: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.WithdrawApplication(ctx, three, a3.ID))
	var card string
	var phone string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT card::text, phone FROM hire_applications WHERE id=$1`, a3.ID).Scan(&card, &phone))
	if card != "{}" || phone != "" {
		t.Fatalf("withdrawn keeps nothing: %s %s", card, phone)
	}
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: three}, a3.ThreadID, app.DealIn{Body: "还在吗"})
	wantCode(t, err, "DEAL_CLOSED")

	// full: the applications still going close; open again, they come back
	four := seeker(t)
	a4, err := testApp.Apply(ctx, four, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.SetJobPhase(ctx, s.branchID, owner.ID, job.ID, "full"))
	if mustApplication(t, a4.ID) != "closed" || mustApplication(t, a2.ID) != "rejected" {
		t.Fatalf("full")
	}
	list, err = testApp.Jobs(ctx, app.JobQuery{Lat: &here, Lng: &p.lng, DistKm: 5})
	noErr(t, err)
	if len(list.Jobs) != 0 {
		t.Fatalf("a full job is not shown")
	}
	noErr(t, testApp.SetJobPhase(ctx, s.branchID, owner.ID, job.ID, "open"))
	if mustApplication(t, a4.ID) != "new" {
		t.Fatalf("open again: %s", mustApplication(t, a4.ID))
	}

	// the store's list and the applicant's
	sl, err := testApp.StoreApplications(ctx, s.branchID, "", 0)
	noErr(t, err)
	if sl.Counts["all"] != 4 || sl.Counts["hired"] != 1 || sl.Counts["rejected"] != 1 || sl.Counts["ended"] != 1 || sl.Counts["new"] != 1 {
		t.Fatalf("counts %v", sl.Counts)
	}
	my, err := testApp.MyJobApplications(ctx, cust)
	noErr(t, err)
	if len(my) != 1 || my[0].Job.Title != "周末服务员" || my[0].Job.Store.Brand.Name == "" {
		t.Fatalf("mine %+v", my)
	}
}

func mustApplication(t *testing.T, id int64) string {
	t.Helper()
	var s string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status FROM hire_applications WHERE id=$1`, id).Scan(&s))
	return s
}

func TestJobReportsAndStops(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	admin := adminActor(t)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	owner := hireOwner(t, s)
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)

	// two who applied report it: hidden at two points (§8.3)
	two := seeker(t)
	_, err = testApp.Apply(ctx, two, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: cust}, app.ReportIn{Kind: "job", ID: job.ID, Reason: "fee"}))
	if st, _ := jobStatus(t, job.ID); st != "published" {
		t.Fatalf("one report: %s", st)
	}
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: two}, app.ReportIn{Kind: "job", ID: job.ID, Reason: "scam"}))
	if st, _ := jobStatus(t, job.ID); st != "folded" {
		t.Fatalf("two reports: %s", st)
	}
	_, err = testApp.EditJob(ctx, s.branchID, owner.ID, job.ID, waiterJob())
	wantCode(t, err, "JOB_FOLDED")
	// the platform takes it down: the applications close, the store hears it and may appeal
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='job' AND target_id=$1 AND status='open'`, job.ID).Scan(&caseID))
	detail, err := testApp.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if detail.Content == nil || !strings.Contains(detail.Content.Body, "周末服务员") || detail.Content.Link == "" || len(detail.ReportList) != 2 {
		t.Fatalf("the case: %+v", detail.Content)
	}
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 3}))
	if st, _ := jobStatus(t, job.ID); st != "removed" {
		t.Fatalf("removed: %s", st)
	}
	if mustApplication(t, applied.ID) != "closed" {
		t.Fatalf("its applications close")
	}
	acts, err := testApp.StoreHireActions(ctx, s.branchID)
	noErr(t, err)
	if len(acts) != 1 || acts[0].Target != "job" || acts[0].AppealUntil == nil {
		t.Fatalf("actions %+v", acts)
	}
	noErr(t, testApp.Appeal(ctx, app.Reporter{BranchID: s.branchID}, acts[0].ID, app.AppealIn{Text: "没有收费"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, acts[0].ID, app.AppealDecision{Overturn: true}))
	if st, _ := jobStatus(t, job.ID); st != "published" {
		t.Fatalf("overturned: %s", st)
	}

	// a message of the conversation reported by the applicant: the platform reads the conversation
	sent, err := testApp.SendDeal(ctx, app.DealParty{BranchID: s.branchID, UserID: owner.ID}, applied.ThreadID, app.DealIn{Body: "把护照押在店里"})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE deal_threads SET closes_at=NULL WHERE id=$1`, applied.ThreadID)
	noErr(t, err)
	err = testApp.ReportHire(ctx, app.Reporter{CustomerID: two}, app.ReportIn{Kind: "deal", ID: sent.ID, Reason: "scam"})
	wantCode(t, err, "NOT_FOUND")
	noErr(t, testApp.ReportHire(ctx, app.Reporter{CustomerID: cust}, app.ReportIn{Kind: "deal", ID: sent.ID, Reason: "privacy"}))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='deal' AND target_id=$1 AND status='open'`, sent.ID).Scan(&caseID))
	detail, err = testApp.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if len(detail.Content.Thread) < 2 || detail.BranchID != s.branchID {
		t.Fatalf("the conversation of the case: %+v", detail.Content)
	}
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 3}))
	cv, err := testApp.DealOf(ctx, app.DealParty{CustomerID: cust}, applied.ThreadID, 0)
	noErr(t, err)
	for _, m := range cv.Messages {
		if m.ID == sent.ID && (!m.Removed || m.Body != "") {
			t.Fatalf("a removed message is not read: %+v", m)
		}
	}

	// the platform stops the store hiring: its jobs leave the channel, posting is refused
	noErr(t, testApp.StopHiring(ctx, admin, s.branchID, app.HireOffIn{Days: 7, Rule: 3}))
	list, err := testApp.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5})
	noErr(t, err)
	if len(list.Jobs) != 0 {
		t.Fatalf("stopped: %+v", list.Jobs)
	}
	_, err = testApp.CreateJob(ctx, s.branchID, 0, waiterJob(), uniq("k"))
	wantCode(t, err, "HIRE_OFF")
	stores, err := testApp.HireStores(ctx, "", "off")
	noErr(t, err)
	if !slices.ContainsFunc(stores, func(h app.HireStore) bool { return h.BranchID == s.branchID && h.OffUntil != nil }) {
		t.Fatalf("hiring stores: %+v", stores)
	}
	noErr(t, testApp.ResumeHiring(ctx, admin, s.branchID))
	list, err = testApp.Jobs(ctx, app.JobQuery{Lat: &p.lat, Lng: &p.lng, DistKm: 5})
	noErr(t, err)
	if len(list.Jobs) != 1 {
		t.Fatalf("resumed: %+v", list.Jobs)
	}

	// the round: a job past its days ends and its applications close
	three := seeker(t)
	a3, err := testApp.Apply(ctx, three, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE hire_posts SET expires_at = now() - interval '1 minute' WHERE id=$1`, job.ID)
	noErr(t, err)
	_, err = testApp.HireSweep(ctx)
	noErr(t, err)
	if _, ph := jobStatus(t, job.ID); ph != "expired" || mustApplication(t, a3.ID) != "closed" {
		t.Fatalf("ended: %s %s", ph, mustApplication(t, a3.ID))
	}
	noErr(t, testApp.RenewJob(ctx, s.branchID, owner.ID, job.ID))
	if _, ph := jobStatus(t, job.ID); ph != "open" || mustApplication(t, a3.ID) != "new" {
		t.Fatalf("renewed: %s %s", ph, mustApplication(t, a3.ID))
	}
}

// The industry a store's jobs open on, from what it said it is.
func TestIndustryOf(t *testing.T) {
	for bt, want := range map[string]string{"": "food", "tea": "food", "mart": "retail", "hair": "beauty", "massage": "beauty",
		"pet": "beauty", "repair": "repair", "photo": "beauty", "car": "repair", "venue": "food"} {
		if got := app.IndustryOf(bt); got != want {
			t.Errorf("%q: %q, want %q", bt, got, want)
		}
	}
}
