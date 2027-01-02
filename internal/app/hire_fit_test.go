package app_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 招聘页新设计 (docs/JOBS_RESEARCH_DESIGN.md): jobs set against the reader's
// card, the map, the calendar of one-off jobs, the jobs kept, 有新的告诉我,
// how lately a poster came and how soon they answer, and a word asked
// before applying.

// jobsCity is a city with a store hiring in it, and its plaza.
type jobsCity struct {
	*market
	g     *tgAgency
	plaza int64
}

func newJobsCity(t *testing.T) *jobsCity {
	t.Helper()
	m := personHiring(t, func(r *app.ChannelRules) { r.JobsLive, r.JobsDay = 20, 20 }, false)
	return &jobsCity{market: m, g: m.tgJobStore(t, 0, 0), plaza: plazaOf(t, m.s)}
}

// job posts a part-time waiter's job of the store, changed by mod.
func (c *jobsCity) job(t *testing.T, mod func(in *app.JobIn)) int64 {
	t.Helper()
	in := waiterJob()
	in.Title, in.Body = "服务员 "+word(""), tgJobBody+word(" ")
	if mod != nil {
		mod(&in)
	}
	return postJob(t, c.g.s, in).ID
}

// wants is a customer after evening work as a waiter or at the till, part
// time or one-off, on Fridays and weekends; fluent Chinese, some English.
func (c *jobsCity) wants(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	_, err := testApp.SaveSeekerCard(context.Background(), id, app.SeekerCard{Name: "小林", Wants: []string{"waiter", "cashier"},
		Kinds: []string{"part", "gig"}, Days: []int{5, 6, 7}, Parts: []string{"evening"}, Area: "Binondo",
		Langs: []app.JobLang{{Code: "zh", Level: "fluent"}, {Code: "en", Level: "speak"}}, AgeOK: true}, false)
	noErr(t, err)
	return id
}

func (c *jobsCity) query(who int64, sort string) app.JobQuery {
	return app.JobQuery{PlazaID: c.plaza, Lat: &c.p.lat, Lng: &c.p.lng, CustomerID: who, Sort: sort}
}

func (c *jobsCity) list(t *testing.T, q app.JobQuery) *app.JobPage {
	t.Helper()
	out, err := testApp.Jobs(context.Background(), q)
	noErr(t, err)
	return out
}

func jobIDs(list []*app.JobCard) []int64 {
	out := []int64{}
	for _, j := range list {
		out = append(out, j.ID)
	}
	return out
}

func sameIDs(t *testing.T, what string, got []int64, want ...int64) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
}

// nextDay is the next day of the week (1 Monday … 7 Sunday) from two days on.
func nextDay(weekday int) string {
	d := time.Now().UTC().AddDate(0, 0, 2)
	for int(d.Weekday()+6)%7+1 != weekday {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format(time.DateOnly)
}

func gigOn(in *app.JobIn, start, end string, days ...string) {
	in.Kind, in.GigHours, in.GigDates = "gig", 5, nil
	for _, d := range days {
		in.GigDates = append(in.GigDates, app.GigDate{Date: d, Start: start, End: end})
	}
}

// 适合我的: what all matches first, then what misses one thing, nothing that
// misses two; each card says what of it matches, whatever the order.
func TestJobsFit(t *testing.T) {
	need(t)
	c := newJobsCity(t)
	who := c.wants(t)

	// 晚班 three days a week, Chinese: kind of job, kind of work, language and time all match
	all := c.job(t, func(in *app.JobIn) {
		in.DaysWeek, in.Shifts = 3, []app.JobShift{{Name: "早班", Start: "09:00", End: "15:00"}, {Name: "晚班", Start: "17:00", End: "22:00"}}
	})
	// a cook: misses the kind of job (no hours said: not known, not missing)
	cook := c.job(t, func(in *app.JobIn) { in.Category = "cook" })
	// full time and fluent English: misses two
	two := c.job(t, func(in *app.JobIn) { in.Kind, in.Langs = "full", []app.JobLang{{Code: "en", Level: "fluent"}} })
	// six days a week with three days free: misses the time
	days := c.job(t, func(in *app.JobIn) { in.DaysWeek = 6 })
	// only mornings at the till: misses the time
	part := c.job(t, func(in *app.JobIn) {
		in.Category, in.Shifts = "cashier", []app.JobShift{{Name: "早班", Start: "07:00", End: "15:00"}}
	})
	// one-off: a Saturday evening matches, a Monday evening does not
	sat := c.job(t, func(in *app.JobIn) { gigOn(in, "18:00", "22:00", nextDay(6)) })
	mon := c.job(t, func(in *app.JobIn) { gigOn(in, "18:00", "22:00", nextDay(1)) })

	out := c.list(t, c.query(who, "fit"))
	// as near as each other: the newest of each part first
	sameIDs(t, "what fits", jobIDs(out.Jobs), sat, all, mon, part, days, cook)
	if out.Sort != "fit" || out.Fits == nil || out.Fits.All != 2 || out.Fits.Near != 4 {
		t.Fatalf("the two parts: %s %+v", out.Sort, out.Fits)
	}
	want := map[int64]app.JobFit{
		all:  {Cat: "yes", Kind: "yes", Lang: "yes", Time: "yes", Part: "evening"},
		cook: {Cat: "no", Kind: "yes", Lang: "yes", Miss: 1},
		two:  {Cat: "yes", Kind: "no", Lang: "no", Miss: 2},
		days: {Cat: "yes", Kind: "yes", Lang: "yes", Time: "no", Why: "days", Miss: 1},
		part: {Cat: "yes", Kind: "yes", Lang: "yes", Time: "no", Why: "part", Miss: 1},
		sat:  {Cat: "yes", Kind: "yes", Lang: "yes", Time: "yes", Part: "evening"},
		mon:  {Cat: "yes", Kind: "yes", Lang: "yes", Time: "no", Why: "days", Miss: 1},
	}
	// 附近 has all seven, each with what of it matches, and the same counts
	near := c.list(t, c.query(who, ""))
	if len(near.Jobs) != 7 || near.Sort != "near" || near.Fits == nil || near.Fits.All != 2 || near.Fits.Near != 4 {
		t.Fatalf("near: %d %s %+v", len(near.Jobs), near.Sort, near.Fits)
	}
	for _, j := range near.Jobs {
		if j.Fit == nil || *j.Fit != want[j.ID] {
			t.Errorf("job %d fits %+v, want %+v", j.ID, j.Fit, want[j.ID])
		}
	}
	// a filter counts too
	q := c.query(who, "fit")
	q.Kind = "gig"
	out = c.list(t, q)
	sameIDs(t, "one-off ones", jobIDs(out.Jobs), sat, mon)
	if out.Fits.All != 1 || out.Fits.Near != 1 {
		t.Fatalf("one-off ones: %+v", out.Fits)
	}

	// no card, or nobody: 附近, and nothing said of what fits
	bare, _ := customer(t)
	for _, id := range []int64{0, bare} {
		out = c.list(t, c.query(id, "fit"))
		if out.Sort != "near" || out.Fits != nil || len(out.Jobs) != 7 || out.Jobs[0].Fit != nil {
			t.Fatalf("without a card: %s %+v %d", out.Sort, out.Fits, len(out.Jobs))
		}
	}

	// a card that leaves the days, the parts and the kinds open takes any; no language on it: not known
	_, err := testApp.SaveSeekerCard(context.Background(), who, app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, AgeOK: true}, false)
	noErr(t, err)
	out = c.list(t, c.query(who, "fit"))
	if out.Fits.All != 5 || out.Fits.Near != 2 {
		t.Fatalf("an open card: %+v", out.Fits)
	}
	for _, j := range out.Jobs {
		if j.ID == two && (j.Fit.Lang != "" || j.Fit.Kind != "yes" || j.Fit.Miss != 0) {
			t.Fatalf("no language on the card: %+v", j.Fit)
		}
	}
}

// The part of the day a shift is of: 早 from five to before eleven, 晚 from
// four on, before five, or from noon on till half past nine or past
// midnight; what is between is 中.
func TestJobsFitParts(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	id := c.job(t, nil)
	for _, x := range []struct{ start, end, part string }{
		{"05:00", "13:00", "morning"}, {"06:00", "14:00", "morning"}, {"10:59", "20:00", "morning"},
		{"11:00", "15:00", "noon"}, {"12:00", "21:00", "noon"}, {"15:30", "21:29", "noon"}, {"11:30", "23:00", "noon"},
		{"12:00", "21:30", "evening"}, {"14:00", "23:00", "evening"}, {"15:00", "00:30", "evening"}, {"16:00", "20:00", "evening"},
		{"22:00", "07:00", "evening"}, {"00:00", "08:00", "evening"}, {"04:59", "12:00", "evening"},
	} {
		_, err := testApp.DB.Exec(ctx, `UPDATE hire_posts SET shifts = jsonb_build_array(jsonb_build_object('name', '班', 'start', $2::text, 'end', $3::text)) WHERE id=$1`,
			id, x.start, x.end)
		noErr(t, err)
		for _, free := range []string{"morning", "noon", "evening"} {
			who, _ := customer(t)
			_, err := testApp.SaveSeekerCard(ctx, who, app.SeekerCard{Name: "小林", Wants: []string{"waiter"}, Parts: []string{free}}, false)
			noErr(t, err)
			d, err := testApp.JobOf(ctx, id, who, nil, nil)
			noErr(t, err)
			want := app.JobFit{Cat: "yes", Kind: "yes", Time: "no", Why: "part", Miss: 1}
			if free == x.part {
				want = app.JobFit{Cat: "yes", Kind: "yes", Time: "yes", Part: x.part}
			}
			if d.Fit == nil || *d.Fit != want {
				t.Errorf("%s–%s for one free in the %s: %+v, want %+v", x.start, x.end, free, d.Fit, want)
			}
		}
	}
}

// On a job's page the distance is set against the card too: from the place
// on it, or else from where the reader is; ten kilometres is near.
func TestJobsFitDistance(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	id := c.job(t, nil)
	who := c.wants(t)
	north := func(km float64) *float64 { x := c.p.lat + km/111.195; return &x }

	d, err := testApp.JobOf(ctx, id, who, north(4), &c.p.lng)
	noErr(t, err)
	if d.Reach == nil || math.Abs(float64(d.Reach.Metres-4000)) > 20 || d.Reach.Card || !d.Reach.Near {
		t.Fatalf("from the reader: %+v", d.Reach)
	}
	card, err := testApp.SeekerCardOf(ctx, who)
	noErr(t, err)
	card.Lat, card.Lng = north(12), &c.p.lng
	_, err = testApp.SaveSeekerCard(ctx, who, *card, false)
	noErr(t, err)
	d, err = testApp.JobOf(ctx, id, who, north(4), &c.p.lng)
	noErr(t, err)
	if d.Reach == nil || math.Abs(float64(d.Reach.Metres-12000)) > 40 || !d.Reach.Card || d.Reach.Near {
		t.Fatalf("from the place on the card: %+v", d.Reach)
	}
	// nobody's card: nothing set against
	d, err = testApp.JobOf(ctx, id, 0, north(4), &c.p.lng)
	noErr(t, err)
	if d.Reach != nil || d.Fit != nil {
		t.Fatalf("nobody: %+v %+v", d.Reach, d.Fit)
	}
}

// 地图: a store's jobs are one pin, its best for the reader first; a
// person's job a circle of 500 m; 搜这一片 reads a part of the map only.
func TestJobsMap(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who := c.wants(t)
	cook := c.job(t, func(in *app.JobIn) { in.Category, in.PayMin, in.PayMax = "cook", 90000, 120000 })
	waiter := c.job(t, func(in *app.JobIn) { in.PayMin, in.PayMax = 70000, 85000 })
	cook2 := c.job(t, func(in *app.JobIn) { in.Category = "cook" })
	owner := poster(t)
	home := postHome(t, c.market, owner, c.homeJob("打扫 "+word("")))

	m, err := testApp.JobsOnMap(ctx, c.query(who, ""))
	noErr(t, err)
	if len(m.Pins) != 2 || m.Jobs != 4 || m.Cut {
		t.Fatalf("the map: %+v", m)
	}
	store, person := m.Pins[0], m.Pins[1]
	if store.AreaM != 0 {
		store, person = person, store
	}
	// the waiter's matches the card, so it is the pin's: its pay, and green
	sameIDs(t, "the store's", store.IDs, waiter, cook2, cook)
	if store.N != 3 || !store.Fit || store.PayMin != 70000 || store.PayMax != 85000 || store.PayUnit != "day" || store.Currency == "" ||
		math.Abs(store.Lat-c.p.lat) > 1e-6 || store.AreaM != 0 {
		t.Fatalf("the store's pin: %+v", store)
	}
	if person.N != 1 || person.AreaM != 500 || person.Fit || !slices.Equal(person.IDs, []int64{home.ID}) {
		t.Fatalf("the person's pin: %+v", person)
	}
	// the point shown, never the real one
	d, err := testApp.JobOf(ctx, home.ID, 0, nil, nil)
	noErr(t, err)
	if person.Lat != *d.Store.Lat || person.Lng != *d.Store.Lng || person.Lat == c.p.lat+0.002 {
		t.Fatalf("the person's place: %+v", person)
	}
	// nobody's card: the store's newest, none green
	m, err = testApp.JobsOnMap(ctx, c.query(0, ""))
	noErr(t, err)
	for _, p := range m.Pins {
		if p.Fit || p.AreaM == 0 && p.IDs[0] != cook2 {
			t.Fatalf("without a card: %+v", p)
		}
	}

	// a part of the map round the store only (the person's point is 222 m north, shown some hundred metres off)
	q := c.query(who, "")
	q.Box = &[4]float64{c.p.lat - 0.0001, c.p.lng - 0.0001, c.p.lat + 0.0001, c.p.lng + 0.0001}
	m, err = testApp.JobsOnMap(ctx, q)
	noErr(t, err)
	if len(m.Pins) != 1 || m.Pins[0].AreaM != 0 {
		t.Fatalf("a part of the map: %+v", m.Pins)
	}
	out := c.list(t, q)
	if len(out.Jobs) != 3 || slices.Contains(jobIDs(out.Jobs), home.ID) {
		t.Fatalf("the list of a part of the map: %v", jobIDs(out.Jobs))
	}
	// one upside down, or too wide, is refused
	q.Box = &[4]float64{c.p.lat + 1, c.p.lng, c.p.lat, c.p.lng + 1}
	_, err = testApp.Jobs(ctx, q)
	wantCode(t, err, "VALIDATION")
	_, err = testApp.JobsOnMap(ctx, q)
	wantCode(t, err, "VALIDATION")

	// the cards of a pin, in its order, with what matches
	cards, err := testApp.JobsByID(ctx, who, []int64{cook, waiter}, &c.p.lat, &c.p.lng)
	noErr(t, err)
	sameIDs(t, "a pin's cards", jobIDs(cards), cook, waiter)
	if cards[1].Fit == nil || cards[1].Fit.Miss != 0 || cards[1].DistanceM == nil || cards[1].Store.Name == "" {
		t.Fatalf("a pin's card: %+v", cards[1])
	}
	// one closed since is left out
	noErr(t, testApp.SetJobPhase(ctx, c.g.s.branchID, 0, cook, "closed"))
	cards, err = testApp.JobsByID(ctx, who, []int64{cook, waiter}, nil, nil)
	noErr(t, err)
	sameIDs(t, "open ones only", jobIDs(cards), waiter)
}

// 短工日历: the one-off jobs by the first of their days still to come, and
// how many there are with the industries.
func TestJobGigs(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	later := c.job(t, func(in *app.JobIn) { gigOn(in, "09:00", "17:00", day(5)) })
	// begun already, its next day is before the other's
	begun := c.job(t, func(in *app.JobIn) { gigOn(in, "09:00", "17:00", day(-1), day(3), day(9)) })
	c.job(t, nil)
	cook := c.job(t, func(in *app.JobIn) { in.Category = "cook"; gigOn(in, "09:00", "17:00", day(4)) })

	out, err := testApp.JobGigs(ctx, c.query(0, ""))
	noErr(t, err)
	sameIDs(t, "by the day", jobIDs(out.Jobs), begun, cook, later)
	if out.Today != day(0) && out.Today != day(-1) && out.Today != day(1) {
		t.Fatalf("today there: %s", out.Today)
	}
	q := c.query(0, "")
	q.Cat = "cook"
	out, err = testApp.JobGigs(ctx, q)
	noErr(t, err)
	sameIDs(t, "a cook's", jobIDs(out.Jobs), cook)
	if n := c.list(t, c.query(0, "")).Gigs; n != 3 {
		t.Fatalf("%d one-off jobs, want 3", n)
	}
}

// 收藏: kept and let go; the list marks them, "我的投递" has them newest
// kept first, one closed says so, one deleted is gone; they go with the account.
func TestJobFavs(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who := c.wants(t)
	a, b := c.job(t, nil), c.job(t, nil)
	noErr(t, testApp.FavJob(ctx, who, a, true))
	noErr(t, testApp.FavJob(ctx, who, a, true)) // twice is once
	noErr(t, testApp.FavJob(ctx, who, b, true))
	for _, j := range c.list(t, c.query(who, "")).Jobs {
		if !j.Fav {
			t.Fatalf("job %d is kept", j.ID)
		}
	}
	for _, j := range c.list(t, c.query(0, "")).Jobs {
		if j.Fav {
			t.Fatal("kept by nobody")
		}
	}
	d, err := testApp.JobOf(ctx, b, who, nil, nil)
	noErr(t, err)
	if !d.Fav {
		t.Fatal("the page says it is kept")
	}
	noErr(t, testApp.SetJobPhase(ctx, c.g.s.branchID, 0, a, "closed"))
	kept, err := testApp.MyJobFavs(ctx, who)
	noErr(t, err)
	sameIDs(t, "kept", jobIDs(kept), b, a)
	if kept[0].Phase != "open" || kept[1].Phase != "closed" {
		t.Fatalf("phases %s %s", kept[0].Phase, kept[1].Phase)
	}
	noErr(t, testApp.FavJob(ctx, who, b, false))
	noErr(t, testApp.DeleteJob(ctx, c.g.s.branchID, 0, a))
	kept, err = testApp.MyJobFavs(ctx, who)
	noErr(t, err)
	sameIDs(t, "let go and deleted", jobIDs(kept))
	wantCode(t, testApp.FavJob(ctx, who, a, true), "JOB_NOT_FOUND")
}

// 有新的告诉我: new jobs that match all of the card are told, not at night,
// each once, three times a day at most; off, nothing is.
func TestJobAlerts(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who := c.wants(t)
	c.job(t, nil) // there before it was on
	bare, _ := customer(t)
	wantCode(t, testApp.SetJobAlerts(ctx, bare, c.plaza, true), "NEED_CARD")
	noErr(t, testApp.SetJobAlerts(ctx, who, c.plaza, true))
	card, err := testApp.SeekerCardOf(ctx, who)
	noErr(t, err)
	if !card.Alerts {
		t.Fatal("the card says it is on")
	}
	night, day := time.Now(), time.Now()
	for !app.HouseQuietAt(night, c.p.cc, c.p.lat, c.p.lng) {
		night = night.Add(time.Hour)
	}
	for app.HouseQuietAt(day, c.p.cc, c.p.lat, c.p.lng) {
		day = day.Add(time.Hour)
	}
	round := func(at time.Time, want int) {
		t.Helper()
		_, err := testApp.JobAlertRoundAt(ctx, at)
		noErr(t, err)
		if n := toldKey(t, who, "jobs.fit"); n != want {
			t.Fatalf("told %d times, want %d", n, want)
		}
	}
	round(day, 0) // nothing new
	time.Sleep(10 * time.Millisecond)
	c.job(t, func(in *app.JobIn) { in.Category = "cook" }) // misses one
	round(day, 0)
	time.Sleep(10 * time.Millisecond)
	c.job(t, nil)
	c.job(t, nil)
	round(night, 0)
	round(day, 1)
	round(day, 1)
	var args map[string]string
	var link string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT msg_args, link FROM customer_messages WHERE customer_id=$1 AND msg_key='jobs.fit'`, who).Scan(&args, &link))
	if args["n"] != "2" || link != "/jobs?sort=fit" {
		t.Fatalf("told %v %s", args, link)
	}
	// three times a day at most
	for i, want := range []int{2, 3, 3} {
		time.Sleep(10 * time.Millisecond)
		c.job(t, func(in *app.JobIn) { in.Title = "服务员 " + word("") + string(rune('a'+i)) })
		round(day, want)
	}
	noErr(t, testApp.SetJobAlerts(ctx, who, c.plaza, false))
	round(day.Add(24*time.Hour), 3)
	// saving the card again leaves the switch as it was
	noErr(t, testApp.SetJobAlerts(ctx, who, c.plaza, true))
	card.Intro = "做过一年"
	card, err = testApp.SaveSeekerCard(ctx, who, *card, false)
	noErr(t, err)
	if !card.Alerts {
		t.Fatal("saving the card turned it off")
	}
}

// 招人的来没来过 to the day, and how soon they answer: the middle one of the
// applications of 90 days, those never answered the slowest; three at least.
func TestHirerCameAndAnswers(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	id := c.job(t, nil)
	store := func() *app.JobStore {
		t.Helper()
		d, err := testApp.JobOf(ctx, id, 0, nil, nil)
		noErr(t, err)
		return &d.Store
	}
	if s := store(); s.CameDays != nil || s.AnswerH != 0 {
		t.Fatalf("never came, no application: %+v", s)
	}
	seat := app.StoreSeat(c.g.s.branchID, app.DeskHire)
	noErr(t, testApp.Here(ctx, []string{seat}, false))
	if s := store(); s.CameDays == nil || *s.CameDays != 0 {
		t.Fatalf("came today: %+v", s.CameDays)
	}
	_, err := testApp.DB.Exec(ctx, `UPDATE presence SET seen_at = now() - interval '72 hours' WHERE seat=$1`, seat)
	noErr(t, err)
	if s := store(); s.CameDays == nil || *s.CameDays != 3 {
		t.Fatalf("came three days ago: %+v", s.CameDays)
	}

	// answered after 1, 2 and 30 hours
	apply := func(hours ...int) {
		t.Helper()
		for _, h := range hours {
			who, _ := customer(t)
			_, err := testApp.DB.Exec(ctx, `INSERT INTO hire_applications (post_id, branch_id, customer_id, status, created_at, answered_at)
				VALUES ($1, $2, $3, 'talking', now() - interval '5 days', CASE WHEN $4::int > 0 THEN now() - interval '5 days' + make_interval(hours => $4::int) END)`,
				id, c.g.s.branchID, who, h)
			noErr(t, err)
		}
	}
	apply(1, 2)
	if s := store(); s.AnswerH != 0 {
		t.Fatalf("two are not enough: %d", s.AnswerH)
	}
	apply(30)
	if s := store(); s.AnswerH != 2 {
		t.Fatalf("the middle of 1, 2, 30 hours: %d", s.AnswerH)
	}
	// two never answered: 1, 2, 30, never, never → 30 hours
	apply(0, 0)
	if s := store(); s.AnswerH != 30 {
		t.Fatalf("the middle with two never answered: %d", s.AnswerH)
	}
	// four never answered: the middle one never was, so nothing is said
	apply(0, 0)
	if s := store(); s.AnswerH != 0 {
		t.Fatalf("most never answered: %d", s.AnswerH)
	}

	// a person's: as lately as they came, unless they hide it
	owner := poster(t)
	home := postHome(t, c.market, owner, c.homeJob("打扫 "+word("")))
	noErr(t, testApp.Here(ctx, []string{app.CustomerSeat(owner)}, false))
	d, err := testApp.JobOf(ctx, home.ID, 0, nil, nil)
	noErr(t, err)
	if d.Store.CameDays == nil || *d.Store.CameDays != 0 {
		t.Fatalf("the person came today: %+v", d.Store.CameDays)
	}
	noErr(t, testApp.SetShowOnline(ctx, owner, false))
	d, err = testApp.JobOf(ctx, home.ID, 0, nil, nil)
	noErr(t, err)
	if d.Store.CameDays != nil {
		t.Fatalf("they hide it: %+v", d.Store.CameDays)
	}
}

// An application is answered by the first word of the other side, once.
func TestApplicationAnswered(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who := c.wants(t)
	id := c.job(t, nil)
	ap, err := testApp.Apply(ctx, who, id, app.ApplyIn{PermitOK: true, AgeOK: true, Note: "我周末有空"}, uniq("k"))
	noErr(t, err)
	answered := func() (at *time.Time) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT answered_at FROM hire_applications WHERE id=$1`, ap.ID).Scan(&at))
		return
	}
	_, err = testApp.StoreApplicationOf(ctx, c.g.s.branchID, c.g.owner.ID, ap.ID)
	noErr(t, err)
	if answered() != nil {
		t.Fatal("read is not answered")
	}
	side := app.DealParty{BranchID: c.g.s.branchID, UserID: c.g.owner.ID}
	_, err = testApp.SendDeal(ctx, side, ap.ThreadID, app.DealIn{Body: "你好，周六能来吗"})
	noErr(t, err)
	first := answered()
	if first == nil {
		t.Fatal("answered")
	}
	_, err = testApp.SendDeal(ctx, side, ap.ThreadID, app.DealIn{Body: "中午也行"})
	noErr(t, err)
	if got := answered(); !got.Equal(*first) {
		t.Fatalf("the first answer stays: %v %v", got, first)
	}
}
