package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/fx"
)

// Review 1184f67, batch 6: 汇率、运营接口、黄页 (B52b, F26a).

// robot is a robot of 企业微信, 钉钉 or 飞书 as they answer: 200 to what they
// do not take too, with why in the body. word: one it must read, when set.
type robot struct {
	mu   sync.Mutex
	path string
	word string
	url  string
	took []string
}

func newRobot(t *testing.T, path string) *robot {
	t.Helper()
	r := &robot{path: path}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, r.answer(b))
	}))
	t.Cleanup(srv.Close)
	r.url = srv.URL + path
	return r
}

func (r *robot) answer(b []byte) string {
	var in struct {
		MsgType  string `json:"msgtype"`
		MsgType2 string `json:"msg_type"`
		Text     struct {
			Content string `json:"content"`
		} `json:"text"`
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	_ = json.Unmarshal(b, &in)
	feishu := strings.HasPrefix(r.path, "/open-apis")
	said, text := in.MsgType, in.Text.Content
	if feishu {
		said, text = in.MsgType2, in.Content.Text
	}
	switch {
	case said != "text" || text == "":
		if feishu {
			return `{"code":9499,"msg":"Bad Request","data":{}}`
		}
		return `{"errcode":40008,"errmsg":"invalid message type"}`
	case !strings.Contains(text, r.word):
		if feishu {
			return `{"code":19024,"msg":"Key Words Not Found","data":{}}`
		}
		return `{"errcode":310000,"errmsg":"keywords not in content"}`
	case len(text) > 2048:
		return `{"errcode":45002,"errmsg":"content size out of limit"}`
	}
	r.took = append(r.took, text)
	if feishu {
		return `{"StatusCode":0,"StatusMessage":"success","code":0,"data":{},"msg":"success"}`
	}
	return `{"errcode":0,"errmsg":"ok"}`
}

func (r *robot) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.took...)
}

// B52b-1: the robots of 企业微信, 钉钉 and 飞书 take the alerts; what one
// turns back with a 200 is not told, and goes again.
func TestR14AlertRobots(t *testing.T) {
	a := fxReset(t)
	day := fxLastWeekday(0)
	for _, path := range []string{"/cgi-bin/webhook/send?key=abc", "/robot/send?access_token=abc", "/open-apis/bot/v2/hook/abc"} {
		fxReset(t)
		r := newRobot(t, path)
		t.Setenv("FX_ALERT_WEBHOOK", r.url)
		noErr(t, fxRead(t, a))
		r.mu.Lock()
		r.word = "别的词"
		r.mu.Unlock()
		fxJumps("SGD", day, 1.1)
		noErr(t, fxRead(t, a))
		if n := countOf(t, `SELECT count(*) FROM fx_held WHERE status='pending' AND NOT told`); n != 1 || len(r.got()) != 0 {
			t.Fatalf("%s: turned back, %d not told, took %v", path, n, r.got())
		}
		r.mu.Lock()
		r.word = "河马点餐"
		r.mu.Unlock()
		for range 2 {
			noErr(t, fxRead(t, a))
		}
		if got := r.got(); len(got) != 1 || !strings.Contains(got[0], "汇率跳得太多") {
			t.Fatalf("%s: took %v", path, got)
		}
		if n := countOf(t, `SELECT count(*) FROM fx_held WHERE status='pending' AND NOT told`); n != 0 {
			t.Fatalf("%s: %d not told still", path, n)
		}
		// as long as the robot takes, cut between two characters
		noErr(t, app.SendAlertForTest(context.Background(), r.url, strings.Repeat("很长", 1000), nil))
		if got := r.got(); len(got) != 2 || !strings.HasSuffix(got[1], "…") || strings.ContainsRune(got[1], '\uFFFD') {
			t.Fatalf("%s: a long one", path)
		}
	}
	// its address is in no error
	err := app.SendAlertForTest(context.Background(), "http://127.0.0.1:1/robot/send?access_token=secret", "试一下", nil)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("the address in %v", err)
	}
}

// fxTold runs the worker until what it is to tell is told.
func fxTold(t *testing.T, a *app.App) {
	t.Helper()
	for range 50 {
		if countOf(t, `SELECT count(*) FROM jobs WHERE kind='fx_tell' AND status='pending'`) == 0 {
			return
		}
		_, err := a.RunJobLane(context.Background(), false)
		noErr(t, err)
	}
	t.Fatal("the telling still waits")
}

// B52b-2: a hook that takes the call and does not answer keeps no key
// waiting, and is told all the same. B52b-10: what it says is how many are
// new, and how many wait in all.
func TestR14FxToldByTheWorker(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	fxPushed(t, a, "MMK", map[string]string{"zh": "平台整理的参考价"})
	day, prev := fxLastWeekday(0), fxLastWeekday(1)

	var mu sync.Mutex
	var texts []string
	stuck := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		select {
		case <-stuck:
		case <-r.Context().Done():
			return
		}
		mu.Lock()
		texts = append(texts, fmt.Sprint(m["text"]))
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM jobs WHERE kind='fx_tell'`)
	})
	t.Setenv("FX_ALERT_WEBHOOK", srv.URL)
	soon := func(what string, do func() error) {
		t.Helper()
		from := time.Now()
		noErr(t, do())
		if d := time.Since(from); d > 4*time.Second {
			t.Fatalf("%s waited %v for the hook", what, d)
		}
	}
	before := fxKept(t, a, "MMK", prev)
	soon("a push", func() error {
		out, err := a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: before * 1.3}}})
		if err == nil && out.Held != 1 {
			t.Fatalf("pushed: %+v", out)
		}
		return err
	})
	fxRested(t, a, k)
	soon("a report", func() error {
		_, err := a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "EUR", Day: prev, PerUSD: fxKept(t, a, "EUR", prev) * 1.01, Reason: "欧洲央行当天的参考价是这个"})
		return err
	})
	close(stuck)
	fxTold(t, a)
	mu.Lock()
	defer mu.Unlock()
	if len(texts) != 2 || !strings.Contains(texts[0], "新的 1 个，待确认里共 2 个") || !strings.Contains(texts[1], "报 EUR "+prev+" 的汇率不对（新的 1 个，待确认里共 2 个）") {
		t.Fatalf("told: %q", texts)
	}
	if n := countOf(t, `SELECT count(*) FROM fx_held WHERE status='pending' AND NOT told`); n != 0 {
		t.Fatalf("%d not told", n)
	}
}

// B52b-7: one money whose history fails does not keep the others' waiting.
func TestR14FxHistoryTurns(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	noErr(t, fxRead(t, a))
	_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_done = true`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE fx_currencies SET history_due = true WHERE code IN ('AUD', 'SGD', 'THB')`)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE fx_currencies SET history_due = false, history_tries = 0`)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(srv.Close)
	t.Setenv("FX_SOURCE", "url")
	t.Setenv("FX_SOURCE_URL", srv.URL)
	for range 3 {
		_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_next = now()`)
		noErr(t, err)
		if _, err := a.FxBackfillDue(ctx); err == nil {
			t.Fatal("read from a broken source")
		}
	}
	if n := countOf(t, `SELECT count(DISTINCT note) FROM fx_fetches WHERE kind='backfill' AND NOT ok AND note IN ('AUD', 'SGD', 'THB')`); n != 3 {
		t.Fatalf("%d of the three had a turn", n)
	}
	// one that answers has its history read while another waits
	t.Setenv("FX_SOURCE", "stub")
	fx.SetStubTweak(nil)
	for range 3 {
		_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_next = now()`)
		noErr(t, err)
		_, err = a.FxBackfillDue(ctx)
		noErr(t, err)
	}
	if n := countOf(t, `SELECT count(*) FROM fx_currencies WHERE history_due OR history_tries > 0`); n != 0 {
		t.Fatalf("%d still wait", n)
	}
}

// B52b-5: what came of an item is kept though its time is used up: it was
// written, and is not to be said refused.
func TestR14OpsItemKept(t *testing.T) {
	a := need(t)
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	j, err := a.OpsCreateJob(context.Background(), k, app.OpsJobIn{Items: []app.OpsPostIn{{As: o.ID, Body: fresh("一条"), Source: app.OpsSourceRef{ID: ownSource(t)}}}}, false)
	noErr(t, err)
	t.Cleanup(func() { runJobs(t) })
	over, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-over.Done()
	noErr(t, a.OpsItemDone(over, j.ID, 0, "ok"))
	if n := countOf(t, `SELECT count(*) FROM ops_job_items WHERE job_id=$1 AND seq=0 AND status='ok'`, j.ID); n != 1 {
		t.Fatal("not kept")
	}
	_, err = a.DB.Exec(context.Background(), `UPDATE ops_job_items SET status='queued' WHERE job_id=$1`, j.ID)
	noErr(t, err)
}

// B52b-6: codes the gateway did not take are not of the day's.
func TestR14YpCodesNotSent(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := ypCity(t)
	shop, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	was, echo := a.SMS, a.OTPDevEcho
	t.Cleanup(func() { a.SMS, a.OTPDevEcho = was, echo })
	a.SMS, a.OTPDevEcho = &fakeSMS{fail: 1 << 30}, false
	who := old(t)
	for range 11 {
		_, err := a.YpPhoneCode(ctx, who, ypNumber(), "PH", "")
		wantCode(t, err, "SMS_FAILED")
	}
	a.SMS = &fakeSMS{}
	_, err = a.YpClaimCode(ctx, who, shop.Code, 0, "")
	noErr(t, err)
	for range 9 {
		_, err := a.YpPhoneCode(ctx, who, ypNumber(), "PH", "")
		noErr(t, err)
	}
	// ten went out: the day is full
	if _, err := a.YpPhoneCode(ctx, who, ypNumber(), "PH", ""); ypCode(t, err) != "YP_CODES_DAY" {
		t.Fatalf("an eleventh: %v", err)
	}
}

// B52b-4: one without a ref that went into an entry deleted since is put in
// anew, not said to be there.
func TestR14OpsYpDeletedSince(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	o := newOpsYpCity(t, opsNoChecks)
	first, err := a.OpsCreateYp(ctx, o.k, o.item(nil))
	noErr(t, err)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone_keys[1] FROM yp_entries WHERE id=$1`, first.ID).Scan(&phone))
	in, id := o.heldOne(t, phone, func(in *app.OpsYpIn) { in.Ref = "" })
	_, err = a.AdminOpsYpMerge(ctx, admin, id, first.Code, "同一家")
	noErr(t, err)
	again, err := a.OpsCreateYp(ctx, o.k, in)
	noErr(t, err)
	if !again.Existing || again.ID != first.ID {
		t.Fatalf("there still: %+v", again)
	}
	_, err = a.DB.Exec(ctx, `UPDATE yp_entries SET status='deleted' WHERE id=$1`, first.ID)
	noErr(t, err)
	again, err = a.OpsCreateYp(ctx, o.k, in)
	noErr(t, err)
	if again.Existing || again.ID == first.ID || again.Status != "live" {
		t.Fatalf("deleted since: %+v", again)
	}
}

// B52b-11: an account the back office stops while its key lets it write
// again stays stopped.
func TestR14OpsResumeWhileStopped(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	for _, set := range []string{`ops_paused_admin = true, ops_pause_why = '内容要整改'`, `ops_watch_at = now()`} {
		o := opsAccount(t, k, plaza, app.OpsAccountIn{})
		_, err := a.OpsAccountState(ctx, k, nil, o.ID, "pause", "先停一下")
		noErr(t, err)
		tx, err := a.DB.Begin(ctx)
		noErr(t, err)
		_, err = tx.Exec(ctx, `UPDATE customers SET ops_paused_at = now(), `+set+` WHERE id=$1`, o.ID)
		noErr(t, err)
		done := make(chan error, 1)
		go func() {
			_, err := a.OpsAccountState(ctx, k, nil, o.ID, "resume", "")
			done <- err
		}()
		waitForLock(t, tx)
		noErr(t, tx.Commit(ctx))
		wantCode(t, <-done, "ACCOUNT_STOPPED")
		if n := countOf(t, `SELECT count(*) FROM customers WHERE id=$1 AND ops_paused_at IS NOT NULL AND (ops_paused_admin OR ops_watch_at IS NOT NULL)`, o.ID); n != 1 {
			t.Fatalf("let write again over %s", set)
		}
	}
}

// waitForLock waits until another waits for what tx holds.
func waitForLock(t *testing.T, tx pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	var pid int
	noErr(t, tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	for range 200 {
		if countOf(t, `SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, pid) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("nobody waits")
}

// F26a-13: spans of a day that run into one another are one.
func TestR14YpSpansApart(t *testing.T) {
	type d = [][2]string
	for _, c := range []struct{ in, want d }{
		{d{{"09:00", "21:00"}, {"09:00", "21:00"}}, d{{"09:00", "21:00"}}},
		{d{{"09:00", "14:00"}, {"13:00", "21:00"}}, d{{"09:00", "21:00"}}},
		{d{{"17:00", "21:00"}, {"09:00", "14:00"}}, d{{"17:00", "21:00"}, {"09:00", "14:00"}}},
		// past midnight: 18:00–02:00 holds 20:00–01:00
		{d{{"18:00", "02:00"}, {"20:00", "01:00"}}, d{{"18:00", "02:00"}}},
		{d{{"09:00", "14:00"}, {"14:00", "18:00"}}, d{{"09:00", "14:00"}, {"14:00", "18:00"}}},
		{d{{"08:00", "20:00"}, {"19:00", "10:00"}}, d{{"00:00", "24:00"}}},
		{d{{"09:00", "12:00"}, {"11:00", "15:00"}, {"18:00", "22:00"}}, d{{"09:00", "15:00"}, {"18:00", "22:00"}}},
	} {
		if got := app.YpSpansApartTest(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
	need(t)
	c := ypCity(t)
	who := old(t)
	shop, err := c.ypShop(t, who, func(in *app.YpIn) {
		days := make([][][2]string, 7)
		for i := range days {
			days[i] = [][2]string{{"09:00", "21:00"}, {"09:00", "21:00"}}
		}
		in.Hours = app.YpHours{Mode: "week", Days: days}
	})
	noErr(t, err)
	if h := ypInOf(t, who, shop.Code).Hours; len(h.Days) != 7 || len(h.Days[0]) != 1 {
		t.Fatalf("kept as %+v", h)
	}
}

// F26a-8: what may be listed at a point is asked of the country it is in.
func TestR14YpQuotaAtAPoint(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	at := app.LatLng{c.p.lat + 0.01, c.p.lng + 0.01}
	q, err := a.YpQuotaOf(ctx, who, "", &at)
	noErr(t, err)
	there, err := a.YpQuotaOf(ctx, who, c.p.cc, nil)
	noErr(t, err)
	if q.Country != c.p.cc || q.Mode != there.Mode {
		t.Fatalf("at the point %+v, in %s %+v", q, c.p.cc, there)
	}
}
