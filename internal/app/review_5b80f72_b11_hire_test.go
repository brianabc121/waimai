package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11: second-hand and jobs (B25).

func b11Gig(days int) app.JobIn {
	gig := waiterJob()
	gig.Category, gig.Title, gig.Kind, gig.PayUnit, gig.PayMin, gig.PayMax = "moving_help", "周六搬家帮手", "gig", "job", 150000, 200000
	gig.GigDates = []app.GigDate{{Date: time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02"), Start: "09:00", End: "13:00"}}
	gig.GigHours = 4
	return gig
}

// B25-5: a one-off job renewed runs to its last day, never a month past
// it; one whose days are past is not renewed.
func TestReviewB11GigRenewCapped(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	g := postJob(t, s, b11Gig(2))
	noErr(t, testApp.RenewJob(ctx, s.branchID, 0, g.ID))
	var ends time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT expires_at FROM hire_posts WHERE id=$1`, g.ID).Scan(&ends))
	if ends.After(time.Now().AddDate(0, 0, 4)) {
		t.Fatalf("renewed to %v", ends)
	}
	// its day went by
	_, err := testApp.DB.Exec(ctx, `UPDATE hire_posts SET gig_dates = jsonb_set(gig_dates, '{0,date}', to_jsonb($2::text)) WHERE id=$1`,
		g.ID, time.Now().UTC().AddDate(0, 0, -3).Format("2006-01-02"))
	noErr(t, err)
	wantCode(t, testApp.RenewJob(ctx, s.branchID, 0, g.ID), "GIG_OVER")
}

// B25-6: the job of a merchant stopped takes no application, and is gone
// for all but who applied.
func TestReviewB11StoppedMerchantJob(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job := postJob(t, s, waiterJob())
	before := seeker(t)
	_, err := testApp.Apply(ctx, before, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE merchants SET status='suspended' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE merchants SET status='active' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	})
	_, err = testApp.Apply(ctx, seeker(t), job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	wantCode(t, err, "JOB_CLOSED")
	_, err = testApp.JobOf(ctx, job.ID, 0, nil, nil)
	wantCode(t, err, "JOB_NOT_FOUND")
	d, err := testApp.JobOf(ctx, job.ID, before, nil, nil)
	noErr(t, err)
	if d.Phase != "closed" {
		t.Fatalf("who applied sees it %s", d.Phase)
	}
}

// B25-7: an application taken back while the job was closed does not come
// back, empty, when the job opens again; it may be sent anew.
func TestReviewB11WithdrawnStaysWithdrawn(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.SetJobPhase(ctx, s.branchID, 0, job.ID, "full"))
	if st := mustApplication(t, applied.ID); st != "closed" {
		t.Fatalf("with the job filled: %s", st)
	}
	noErr(t, testApp.WithdrawApplication(ctx, cust, applied.ID))
	noErr(t, testApp.SetJobPhase(ctx, s.branchID, 0, job.ID, "open"))
	if st := mustApplication(t, applied.ID); st != "closed" {
		t.Fatalf("taken back, then the job opened: %s", st)
	}
	again, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	if again.ID != applied.ID || mustApplication(t, applied.ID) != "new" {
		t.Fatalf("sent anew: %+v", again)
	}
}

// B25-9: with no place, the mall's cards count the country's, not the
// whole world's.
func TestReviewB11HomeCardsByCountry(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	postJob(t, s, waiterJob())
	m := newMarket(t)
	m.list(t, m.seller(t), word("旧沙发"))
	// a country nobody posts in
	home, err := testApp.JobsHome(ctx, nil, nil, "QZ")
	noErr(t, err)
	if home.Jobs != 0 || home.Top != nil {
		t.Fatalf("jobs: %+v", home)
	}
	mh, err := testApp.MarketHomeOf(ctx, nil, "QZ")
	noErr(t, err)
	if mh.Count != 0 {
		t.Fatalf("things: %+v", mh)
	}
}

// B25-12: the conversation of an application under way is not cleared at
// its time, and one cleared opens again for the poster to deal with it.
func TestReviewB11ApplicationThreadKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE deal_threads SET delete_at = now() - interval '1 day' WHERE application_id=$1`, applied.ID)
	noErr(t, err)
	_, err = testApp.SweepDeals(ctx)
	noErr(t, err)
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE application_id=$1`, applied.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("the conversation of an application under way was cleared")
	}
	// one cleared before: the store still says no
	_, err = testApp.DB.Exec(ctx, `DELETE FROM deal_threads WHERE application_id=$1`, applied.ID)
	noErr(t, err)
	noErr(t, testApp.RejectApplication(ctx, s.branchID, 0, applied.ID, ""))
	if st := mustApplication(t, applied.ID); st != "rejected" {
		t.Fatalf("after the no: %s", st)
	}
}

// B25-13: what waits for the commit runs after it, and never when the
// transaction is rolled back.
func TestReviewB11AfterCommit(t *testing.T) {
	need(t)
	ctx := context.Background()
	ran := 0
	noErr(t, testApp.InTxAfterCommit(ctx, func() { ran++ }, false))
	if ran != 1 {
		t.Fatalf("after the commit: ran %d", ran)
	}
	if err := testApp.InTxAfterCommit(ctx, func() { ran++ }, true); err == nil || ran != 1 {
		t.Fatalf("after a rollback: ran %d (%v)", ran, err)
	}
	testApp.AfterCommitNow(func() { ran++ })
	if ran != 2 {
		t.Fatalf("outside a transaction: ran %d", ran)
	}
}
