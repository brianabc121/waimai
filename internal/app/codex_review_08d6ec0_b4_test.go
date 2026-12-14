package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// codex review 08d6ec0, batch 4 (reliability and the pages): M01 what is
// left counted apart to go and eaten here (KC-S20), M04 每天补到 N 份 goes
// with the item by the piece, M08 a file brought back from the trash while
// the cleaning puts it there, M15 an exam's analysis by the pass mark each
// try was handed in under, M18 a training file's job run again, M22 the
// jobs' filters and order asked of the database before its cap, M23 what
// search engines are told: the cursor moves once it was told.

// KC-S20 (M01, rule KC8): 牛肉面 120.00 takes 200 g of noodles both ways, a
// box (外卖才扣) to go and a bowl (堂食才扣) eaten here; boxes and bowls
// stop selling when they run out. 1 box, 3 bowls, 10,000 g of noodles for
// 2.00, 15.00 and 500.00 (5.00 a bowl, 0.05 a gram).
//
//   - to go 1 left (the box), eaten here 3 (the bowls); the old count took
//     a box and a bowl for every portion: 1 both ways
//   - 2 to go: refused, nothing taken; 3 at a table: taken, 360.00, service
//     5% 18.00, tax 12% of 378.00 = 45.36, 423.36; bowls −3 for −15.00,
//     noodles −600 g for −30.00, no box
//   - eaten here sold out (0 bowls), to go still 1; a 4th at the table
//     refused; 1 to pick up: 120.00 + packing 10.00 + service 6.00 = 136.00,
//     tax 16.32, 152.32; the box −1 for −2.00, noodles −200 g for −10.00
//   - sold out both ways now
func TestStockSampleKCS20_EachWayItsOwn(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	bowl, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "pack", Name: "t-bowl", Unit: "pc"}, sys)
	noErr(t, err)
	s.ids["bowl"] = bowl
	s.setStop(t, "bag", "pack", "pc", true)
	s.setStop(t, "bowl", "pack", "pc", true)
	cat, yes := findItem(mustStorefront(t, s.slug), s.tea).CategoryID, true
	noodle, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "牛肉面", Price: 12000, Published: true,
		PickupAvailable: true, DeliveryAvailable: true, DineInAvailable: &yes, NeedsPrep: true})
	noErr(t, err)
	noErr(t, a.SaveItemStock(ctx, s.branchID, noodle, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: s.ids["rice"], Qty: 200 * milli},
		{StockItemID: s.ids["bag"], Qty: milli, Only: "takeout"},
		{StockItemID: bowl, Qty: milli, Only: "dine_in"}}}, sys))
	s.receive(t, "bag", 1, 200, "bowl", 3, 1500, "rice", 10000, 50000)

	left := func(service string) (*int64, bool) {
		t.Helper()
		sf, err := a.StorefrontFor(ctx, s.slug, 0, service)
		noErr(t, err)
		it := findItem(sf, noodle)
		return it.Left, it.SoldOut
	}
	// customers see 仅剩 N from 5 down: to go 1, at the table 3
	if l, out := left(""); l == nil || *l != 1 || out {
		t.Fatalf("KC-S20 to go: %v %v, want 1", l, out)
	}
	if l, out := left("dine_in"); l == nil || *l != 3 || out {
		t.Fatalf("KC-S20 eaten here: %v %v, want 3", l, out)
	}
	// the store's menu shows what goes out
	if l := adminLeft(t, s.branchID, noodle); l == nil || *l != 1 {
		t.Fatalf("KC-S20 the store's menu: %v, want 1", l)
	}

	// two to go: more than the boxes
	wantCode(t, s.tryPlace(t, []app.QuoteLineInput{{ItemID: noodle, Qty: 2}}), "ITEM_UNAVAILABLE")
	if q, _ := s.level(t, "rice"); q != 10000*milli {
		t.Fatalf("KC-S20 a refused order took noodles: %d", q)
	}
	// three at a table: the bowls, not the box
	tbl, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "K1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tbl, 3, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: noodle, Qty: 3}), s.staff)
	noErr(t, err)
	o := bill.Order
	if o.Totals.Subtotal != 36000 || o.Totals.ServiceCharge != 1800 || o.Totals.TaxAmount != 4536 || o.Totals.Total != 42336 {
		t.Fatalf("KC-S20 three at the table: %+v, hand-worked 360.00 / 18.00 / 45.36 / 423.36", o.Totals)
	}
	checked(t, "KC-S20 three at the table", o.ID)
	got := s.moves(t, o.Items[0].ID, "sale")
	if got["bowl"] != [2]int64{-3 * milli, -1500} || got["rice"] != [2]int64{-600 * milli, -3000} || got["bag"] != [2]int64{} {
		t.Fatalf("KC-S20 the table took %v, want 3 bowls for 15.00 and 600 g for 30.00, no box", got)
	}
	s.clean(t, "KC-S20 three at the table")

	// eaten here sold out, to go still one
	if l, out := left("dine_in"); !out || l != nil {
		t.Fatalf("KC-S20 eaten here now: %v %v, want sold out", l, out)
	}
	if l, out := left(""); l == nil || *l != 1 || out {
		t.Fatalf("KC-S20 to go now: %v %v, want 1", l, out)
	}
	_, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: noodle, Qty: 1}), s.staff)
	wantCode(t, err, "ITEM_UNAVAILABLE")
	p := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: noodle, Qty: 1}})
	if p.Totals.Subtotal != 12000 || p.Totals.Total != 15232 {
		t.Fatalf("KC-S20 one to pick up: %+v, hand-worked 120.00 and 152.32", p.Totals)
	}
	checked(t, "KC-S20 one to pick up", p.ID)
	got = s.moves(t, p.Items[0].ID, "sale")
	if got["bag"] != [2]int64{-milli, -200} || got["rice"] != [2]int64{-200 * milli, -1000} || got["bowl"] != [2]int64{} {
		t.Fatalf("KC-S20 the pickup took %v, want a box for 2.00 and 200 g for 10.00, no bowl", got)
	}
	if q, amt := s.level(t, "rice"); q != 9200*milli || amt != 46000 {
		t.Fatalf("KC-S20 noodles left %d / %d, want 9,200 g / 460.00", q, amt)
	}
	s.clean(t, "KC-S20 one to pick up")
	if _, out := left(""); !out {
		t.Fatal("KC-S20 to go: sold out now")
	}
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	listed := false
	for _, x := range ov.SoldOut {
		listed = listed || (x.ItemID == noodle && x.Why == "t-bag")
	}
	if !listed {
		t.Fatalf("KC-S20 the overview lists it, for the box: %+v", ov.SoldOut)
	}
}

// M04: an item no longer taken by the piece (the 用料 tab set to nothing or
// a recipe, the quick 限量 cleared) takes its 每天补到 N 份 with it: the
// next morning nothing is filled up. Another item of the store still taken
// from the same stock item keeps it.
func TestStockRefillGoesWithItem(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	ten := int64(10)
	s.pieceItem(t, "water", s.water, &ten)
	s.pieceItem(t, "teaPc", s.tea, &ten)
	refill := func(key string) *int64 {
		t.Helper()
		var to *int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT refill_to FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
			s.branchID, s.ids[key]).Scan(&to))
		return to
	}
	if to := refill("water"); to == nil || *to != 10*milli {
		t.Fatalf("set: %v", to)
	}
	// water: not from stock any more; tea: the quick 限量 cleared
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{}, sys))
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{LimitSet: true}, sys))
	if refill("water") != nil || refill("teaPc") != nil {
		t.Fatalf("still filled up: %v %v", refill("water"), refill("teaPc"))
	}
	// one set before this fix, its item gone: the morning leaves it alone
	_, err := a.DB.Exec(ctx, `UPDATE stock_levels SET refill_to=$3 WHERE branch_id=$1 AND stock_item_id=$2`,
		s.branchID, s.ids["water"], 10*milli)
	noErr(t, err)
	_, err = a.StockDailyAt(ctx, time.Now().Add(24*time.Hour))
	noErr(t, err)
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE branch_id=$1 AND kind='refill'`, s.branchID).Scan(&n))
	if n != 0 {
		t.Fatalf("filled up for items gone: %d moves", n)
	}

	// two items by the piece from one stock item: one leaving keeps it. The
	// stock item is one the store has (docs/INVENTORY_DESIGN.md §27.19): an
	// item's own count is its alone (STOCK_ITEM_OWN), as at the head office.
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "count", StockItemID: s.ids["cupM"], RefillTo: &ten}, sys))
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.chicken, app.ItemStockInput{Mode: "count", StockItemID: s.ids["cupM"], RefillTo: &ten}, sys))
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "recipe"}, sys))
	if to := refill("cupM"); to == nil || *to != 10*milli {
		t.Fatalf("kept for the other item: %v", to)
	}
	s.clean(t, "refill")
}

// M08: a file brought back from the trash just as the cleaning, having put
// it there, deletes the original: it ends up where it was, and in use.
func TestUploadRestoreWhileCleaning(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	m := useMem(t)
	url, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, realJPEG(t, 20, 20))
	noErr(t, err)
	tok := token(url)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, tok)
	noErr(t, err)
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM uploads WHERE token=$1`, tok).Scan(&id))
	// the restore comes in as the original is deleted; it gets a moment to
	// finish (it did, before: then the delete took the file it brought back)
	restored := make(chan error, 1)
	var once sync.Once
	m.BeforeDelete = func(b storage.Bucket, key string) {
		if b != storage.Public || key != "p/"+tok+".jpg" {
			return
		}
		once.Do(func() {
			done := make(chan error, 1)
			go func() { done <- a.RestoreUpload(ctx, id) }()
			select {
			case err := <-done:
				restored <- err
			case <-time.After(300 * time.Millisecond):
				go func() { restored <- <-done }()
			}
		})
	}
	defer func() { m.BeforeDelete = nil }()
	noErr(t, a.CleanUploads(ctx))
	select {
	case err := <-restored:
		noErr(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the restore never came back")
	}
	if uploadState(t, tok) != "ready" || !m.Has(storage.Public, "p/"+tok+".jpg") || m.Has(storage.Private, "trash/public/p/"+tok+".jpg") {
		t.Fatalf("after: %s, in place %v, in the trash %v", uploadState(t, tok), m.Has(storage.Public, "p/"+tok+".jpg"),
			m.Has(storage.Private, "trash/public/p/"+tok+".jpg"))
	}
}

// M15: the pass mark changed while the exam runs: the analysis counts who
// passed as their tries were marked, not by the mark now.
func TestExamAnalysisKeepsPassMark(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	for _, text := range []string{"上班先洗手", "围裙每天洗", "刀用完放回刀架", "生熟分开"} {
		_, err := a.SaveBankQuestion(ctx, ts.owner, bid, 0, app.BankQuestionInput{Kind: "yesno", Text: text, Answer: []int{0}})
		noErr(t, err)
	}
	in := examInput("及格线改了", app.ExamScope{Manual: 0, N: 4})
	in.Pass = 80
	in.Rules = []app.TrainingRule{{Target: "user", Ref: strconv.FormatInt(ts.cook.ID, 10)}}
	e, err := a.SaveTrainingExam(ctx, ts.owner, bid, 0, in)
	noErr(t, err)
	_, err = a.PublishTrainingExam(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	// three of four right: 75, under 80
	v, err := a.StartExamOn(ctx, ts.cook, e.ID, "zh", "")
	noErr(t, err)
	_, err = a.SaveExamAnswers(ctx, ts.cook, v.ID, app.ExamAnswers{Picked: examPicks(t, ts, v, map[string]bool{v.Questions[0].Key: true, v.Questions[1].Key: true, v.Questions[2].Key: true})})
	noErr(t, err)
	done, err := a.SubmitExam(ctx, ts.cook, v.ID, "zh", "")
	noErr(t, err)
	if done.Score == nil || *done.Score != 75 || done.Passed == nil || *done.Passed {
		t.Fatalf("handed in: %+v", done)
	}
	// the mark taken down to 75 afterwards
	in.Pass = 75
	_, err = a.SaveTrainingExam(ctx, ts.owner, bid, e.ID, in)
	noErr(t, err)
	an, err := a.ExamAnalysisOf(ctx, ts.owner, bid, e.ID)
	noErr(t, err)
	if an.People != 1 || an.Passed != 0 || an.Pass != 75 {
		t.Fatalf("the analysis: %d people, %d passed (mark now %d)", an.People, an.Passed, an.Pass)
	}
}

// M18: a PDF of a manual whose job failed its last try (the file marked
// failed, "upload it again"): run again from the back office, the file goes
// back to processing with it. One whose original is gone is not run again:
// the back office is told it has to be uploaded again.
func TestTrainingFileJobRetried(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID
	admin := adminActor(t)
	by := app.UploadActor{Type: "staff", ID: ts.owner.ID}
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "员工守则", Start: "doc"})
	noErr(t, err)
	file := func(name string) (int64, int64) {
		t.Helper()
		up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", name, 0, app.Upload{Data: samplePDF(1), By: by})
		noErr(t, err)
		var job int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM jobs WHERE kind='training_pdf' AND (payload->>'file')::bigint=$1`, up.File.ID).Scan(&job))
		return up.File.ID, job
	}
	f1, j1 := file("一.pdf")
	f2, j2 := file("二.pdf")
	lastTry := func(f, j int64) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE training_files SET state='failed', error='the file could not be processed, upload it again' WHERE id=$1`, f)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE jobs SET status='failed', attempts=5, finished_at=now() WHERE id=$1`, j)
		noErr(t, err)
	}
	state := func(f, j int64) (string, string) {
		t.Helper()
		var fs, js string
		noErr(t, a.DB.QueryRow(ctx, `SELECT f.state, j.status FROM training_files f, jobs j WHERE f.id=$1 AND j.id=$2`, f, j).Scan(&fs, &js))
		return fs, js
	}
	lastTry(f1, j1)
	lastTry(f2, j2)
	// the second's original is gone
	_, err = a.DB.Exec(ctx, `UPDATE training_files SET src_data=NULL, src_object=NULL WHERE id=$1`, f2)
	noErr(t, err)
	wantCode(t, a.RetryJob(ctx, admin, j2), "TRAINING_REUPLOAD")
	if fs, js := state(f2, j2); fs != "failed" || js != "failed" {
		t.Fatalf("not run again: %s %s", fs, js)
	}
	noErr(t, a.RetryJob(ctx, admin, j1))
	if fs, js := state(f1, j1); fs != "processing" || js != "pending" {
		t.Fatalf("run again: %s %s", fs, js)
	}
	// all failed ones at once: the first again, not the second
	lastTry(f1, j1)
	_, err = a.RetryFailedJobs(ctx, admin, "training_pdf")
	noErr(t, err)
	if fs, js := state(f1, j1); fs != "processing" || js != "pending" {
		t.Fatalf("all at once, the first: %s %s", fs, js)
	}
	if fs, js := state(f2, j2); fs != "failed" || js != "failed" {
		t.Fatalf("all at once, the second: %s %s", fs, js)
	}
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET status='discarded' WHERE id = ANY($1)`, []int64{j1, j2})
	noErr(t, err)
}

// M22: more jobs in the circle than a list reads back: the kind of job, the
// lowest pay and "best paid" still find the one asked for, and the
// industries count every job, not only those read.
func TestJobsFilteredBeforeTheCap(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	city := plazaOf(t, m.s)
	s := cityStore(t, m.p, "chinese")
	cook := waiterJob()
	cook.Category, cook.Title, cook.PayMin, cook.PayMax = "cook", "炒锅师傅", 150000, 200000
	high := postJob(t, s, cook) // the oldest
	for i := range 3 {
		j := waiterJob()
		j.Title = fmt.Sprintf("服务员 %d", i)
		postJob(t, s, j)
	}
	defer app.SetCandidateCap(4)() // two jobs read back
	one := func(q app.JobQuery) *app.JobPage {
		t.Helper()
		q.PlazaID = city
		jp, err := testApp.Jobs(ctx, q)
		noErr(t, err)
		if len(jp.Jobs) == 0 || jp.Jobs[0].ID != high.ID {
			t.Fatalf("%+v: %d jobs, not %d first", q, len(jp.Jobs), high.ID)
		}
		return jp
	}
	if jp := one(app.JobQuery{Cat: "cook"}); len(jp.Jobs) != 1 {
		t.Fatalf("the cook only: %d", len(jp.Jobs))
	}
	if jp := one(app.JobQuery{MinPay: 150000, MinUnit: "day"}); len(jp.Jobs) != 1 {
		t.Fatalf("1,500 a day and up: %d", len(jp.Jobs))
	}
	jp := one(app.JobQuery{Sort: "pay"})
	n := 0
	for _, x := range jp.Inds {
		n += x.N
	}
	if n != 4 || len(jp.Jobs) != 2 {
		t.Fatalf("counted %d of 4 (%+v), read %d", n, jp.Inds, len(jp.Jobs))
	}
}

// M23: a run cut short while telling IndexNow (the process stopped, the
// request never answered) leaves the cursor where it was: the next run
// tells the same stretch.
func TestSEONotifyCursorAfterTold(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	s := cityStore(t, newPlace(t), "chinese")
	job := postJob(t, s, waiterJob())
	u := fmt.Sprintf("https://order.test/jobs/%d", job.ID)
	_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' WHERE id=$1`, job.ID)
	noErr(t, err)
	var at time.Time
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('indexnow', now() - interval '3 minutes')
		ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at, cursor_id = EXCLUDED.cursor_id RETURNING cursor_at`).Scan(&at))
	cut, cancel := context.WithCancel(ctx)
	defer cancel()
	told := map[string]int{}
	stop := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if stop {
			cancel() // the run is stopped while it waits for the answer
			<-r.Context().Done()
			return
		}
		var v struct {
			URLs []string `json:"urlList"`
		}
		_ = json.Unmarshal(b, &v)
		for _, x := range v.URLs {
			told[x]++
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	old := app.IndexNowURL
	app.IndexNowURL = srv.URL + "/indexnow"
	t.Cleanup(func() { app.IndexNowURL = old })

	if _, err := a.SEONotify(cut); err == nil {
		t.Fatal("the run cut short said nothing")
	}
	var now time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT cursor_at FROM seo_notify_state WHERE kind='indexnow'`).Scan(&now))
	if !now.Equal(at) {
		t.Fatalf("the cursor moved past what was not told: %v → %v", at, now)
	}
	stop = false
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT cursor_at FROM seo_notify_state WHERE kind='indexnow'`).Scan(&now))
	if told[u] != 1 || !now.After(at) {
		t.Fatalf("told %d times, the cursor %v → %v", told[u], at, now)
	}
}
