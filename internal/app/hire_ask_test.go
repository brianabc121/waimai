package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 先问一句 (docs/JOBS_RESEARCH_DESIGN.md §3): one who has not applied asks a
// job three ready questions, each once; they write on only once the poster
// has answered, and apply in the same conversation.
func TestAskJob(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who := c.wants(t)
	id := c.job(t, nil)
	store := app.DealParty{BranchID: c.g.s.branchID, UserID: c.g.owner.ID}
	me := app.DealParty{CustomerID: who}

	ap, err := testApp.AskJob(ctx, who, id, "open", uniq("k"))
	noErr(t, err)
	// the question is there, in words and as which it is
	v, err := testApp.MyApplicationOf(ctx, who, ap.ID)
	noErr(t, err)
	if v.Status != "asking" || v.Ask == nil || v.Ask.Answered || !slices.Equal(v.Ask.Qs, []string{"open"}) {
		t.Fatalf("asking: %s %+v", v.Status, v.Ask)
	}
	m := v.Deal.Messages[len(v.Deal.Messages)-1]
	var data struct{ Ask string }
	noErr(t, json.Unmarshal(m.Data, &data))
	if !m.Mine || m.Kind != "text" || m.Body == "" || data.Ask != "open" {
		t.Fatalf("the question: %+v %s", m, m.Data)
	}
	// it is no application
	d, err := testApp.JobOf(ctx, id, who, nil, nil)
	noErr(t, err)
	if d.Applied != nil || d.Asked == nil || d.Asked.ID != ap.ID || d.Asked.Thread != ap.ThreadID {
		t.Fatalf("the job's page: %+v %+v", d.Applied, d.Asked)
	}
	// the dot on the store's menu: somebody new wrote, until it is looked at
	if n, err := testApp.HireBadge(ctx, c.g.s.branchID); err != nil || n != 1 {
		t.Fatalf("the dot: %d %v", n, err)
	}
	noErr(t, testApp.SeenHire(ctx, c.g.s.branchID))
	if n, err := testApp.HireBadge(ctx, c.g.s.branchID); err != nil || n != 0 {
		t.Fatalf("looked at: %d %v", n, err)
	}
	var applies int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT applies FROM hire_posts WHERE id=$1`, id).Scan(&applies))
	if applies != 0 {
		t.Fatalf("applies %d", applies)
	}
	list, err := testApp.StoreApplications(ctx, c.g.s.branchID, "asking", 0)
	noErr(t, err)
	if len(list.Applications) != 1 || list.Counts["asking"] != 1 || list.Counts["new"] != 0 || list.Applications[0].Unread != 1 {
		t.Fatalf("the store's list: %d %v", len(list.Applications), list.Counts)
	}
	// the store sees who by the name they go by here, nothing of the card
	s, err := testApp.StoreApplicationOf(ctx, c.g.s.branchID, c.g.owner.ID, ap.ID)
	noErr(t, err)
	if s.Status != "asking" || s.Phone != "" || s.Card == nil || s.Card.Wants == nil || s.Card.Langs == nil || (s.Card.Name == "小林" || len(s.Card.Wants) > 0 || len(s.Card.Langs) > 0) {
		t.Fatalf("what the store sees: %s %+v", s.Status, s.Card)
	}

	// each question once; no words of one's own before an answer
	_, err = testApp.AskJob(ctx, who, id, "open", uniq("k"))
	wantCode(t, err, "ASKED")
	_, err = testApp.AskJob(ctx, who, id, "你好", uniq("k"))
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SendDeal(ctx, me, ap.ThreadID, app.DealIn{Body: "在吗"})
	wantCode(t, err, "ASK_WAIT")
	again, err := testApp.AskJob(ctx, who, id, "live", uniq("k"))
	noErr(t, err)
	if again.ID != ap.ID || again.ThreadID != ap.ThreadID {
		t.Fatalf("the same conversation: %+v %+v", ap, again)
	}
	// nothing but words comes of a question: no interview, no "no", no hire
	wantCode(t, testApp.RejectApplication(ctx, c.g.s.branchID, c.g.owner.ID, ap.ID, "other"), "ONLY_ASKED")
	wantCode(t, testApp.AskPhone(ctx, c.g.s.branchID, c.g.owner.ID, ap.ID), "ONLY_ASKED")
	wantCode(t, testApp.SharePhone(ctx, who, ap.ID), "ONLY_ASKED")
	wantCode(t, testApp.WithdrawApplication(ctx, who, ap.ID), "ONLY_ASKED")

	// answered: they talk on, and it is still no application
	_, err = testApp.SendDeal(ctx, store, ap.ThreadID, app.DealIn{Body: "还招，包住"})
	noErr(t, err)
	_, err = testApp.SendDeal(ctx, me, ap.ThreadID, app.DealIn{Body: "好的，我想来"})
	noErr(t, err)
	v, err = testApp.MyApplicationOf(ctx, who, ap.ID)
	noErr(t, err)
	if v.Status != "asking" || !v.Ask.Answered {
		t.Fatalf("answered: %s %+v", v.Status, v.Ask)
	}

	// applying goes on in the same conversation, with the card
	got, err := testApp.Apply(ctx, who, id, app.ApplyIn{PermitOK: true, AgeOK: true}, uniq("k"))
	noErr(t, err)
	if got.ID != ap.ID || got.ThreadID != ap.ThreadID {
		t.Fatalf("the same conversation: %+v %+v", ap, got)
	}
	d, err = testApp.JobOf(ctx, id, who, nil, nil)
	noErr(t, err)
	if d.Asked != nil || d.Applied == nil || d.Applied.Status != "new" {
		t.Fatalf("applied: %+v %+v", d.Applied, d.Asked)
	}
	s, err = testApp.StoreApplicationOf(ctx, c.g.s.branchID, c.g.owner.ID, ap.ID)
	noErr(t, err)
	if s.Status != "seen" || s.Card == nil || s.Card.Name != "小林" {
		t.Fatalf("the store has the card now: %s %+v", s.Status, s.Card)
	}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT applies FROM hire_posts WHERE id=$1`, id).Scan(&applies))
	if applies != 1 {
		t.Fatalf("applies %d", applies)
	}
	_, err = testApp.AskJob(ctx, who, id, "start", uniq("k"))
	wantCode(t, err, "APPLIED")
}

// Who may ask, and when: not one's own job, not one closed, not a poster who
// blocked them, as many a day as they may apply; nobody has to have a card.
func TestAskJobWho(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newJobsCity(t)
	who, _ := customer(t)
	id := c.job(t, nil)
	store := app.DealParty{BranchID: c.g.s.branchID, UserID: c.g.owner.ID}
	ap, err := testApp.AskJob(ctx, who, id, "start", uniq("k"))
	noErr(t, err)

	// closed: the conversation closes, the question stays one; open again, it goes on
	noErr(t, testApp.SetJobPhase(ctx, c.g.s.branchID, 0, id, "closed"))
	_, err = testApp.AskJob(ctx, who, id, "open", uniq("k"))
	wantCode(t, err, "JOB_CLOSED")
	state := func() (status string, closing bool) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT x.status, t.closes_at IS NOT NULL FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id
			WHERE x.id=$1`, ap.ID).Scan(&status, &closing))
		return
	}
	if st, closing := state(); st != "asking" || !closing {
		t.Fatalf("closed: %s %v", st, closing)
	}
	noErr(t, testApp.SetJobPhase(ctx, c.g.s.branchID, 0, id, "open"))
	if st, closing := state(); st != "asking" || closing {
		t.Fatalf("open again: %s %v", st, closing)
	}
	// blocked by the store: no question, and no application
	noErr(t, testApp.BlockDeal(ctx, store, ap.ThreadID, true))
	_, err = testApp.AskJob(ctx, who, id, "open", uniq("k"))
	wantCode(t, err, "DEAL_BLOCKED")
	_, err = testApp.SaveSeekerCard(ctx, who, app.SeekerCard{Name: "小王", Wants: []string{"waiter"}, AgeOK: true}, false)
	noErr(t, err)
	_, err = testApp.Apply(ctx, who, id, app.ApplyIn{PermitOK: true, AgeOK: true}, uniq("k"))
	wantCode(t, err, "DEAL_BLOCKED")

	// a person's own job
	owner := poster(t)
	home := postHome(t, c.market, owner, c.homeJob("打扫 "+word("")))
	_, err = testApp.AskJob(ctx, owner, home.ID, "open", uniq("k"))
	wantCode(t, err, "OWN_JOB")
	// and another's: the person gets it with their jobs' conversations
	got, err := testApp.AskJob(ctx, who, home.ID, "open", uniq("k"))
	noErr(t, err)
	convs, err := testApp.MyHiringConvs(ctx, owner)
	noErr(t, err)
	if len(convs) != 1 || convs[0].ID != got.ID || convs[0].Status != "asking" || convs[0].Unread != 1 {
		t.Fatalf("the person's conversations: %+v", convs)
	}

	// as many a day as one may apply: this one may three, and asked two jobs
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, who)
	noErr(t, err)
	channelRules(t, func(r *app.ChannelRules) { r.AppliesNormal = 3 })
	_, err = testApp.AskJob(ctx, who, c.job(t, nil), "open", uniq("k"))
	noErr(t, err)
	next := c.job(t, nil)
	_, err = testApp.AskJob(ctx, who, next, "open", uniq("k"))
	wantCode(t, err, "DAILY_LIMIT")
	// one more question to a job asked already is not one more a day, nor is applying to it
	_, err = testApp.AskJob(ctx, who, home.ID, "start", uniq("k"))
	noErr(t, err)
	_, err = testApp.Apply(ctx, who, home.ID, app.ApplyIn{PermitOK: true, AgeOK: true}, uniq("k"))
	noErr(t, err)
}
