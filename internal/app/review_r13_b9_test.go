package app_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.9), 第 9 批: the helper and
// what is kept worked out.

// B58-2: two workers whose clocks come round together check the kept numbers
// once and tell of a fault once. B58-8: which part of the rest a night takes
// goes by the runs there were.
func TestR13B9StoredCheckOnce(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: "+639172230009", Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	var mu sync.Mutex
	var told []string
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		told = append(told, string(b))
		mu.Unlock()
		time.Sleep(200 * time.Millisecond)
	}))
	defer hook.Close()
	t.Setenv("WALLET_ALERT_WEBHOOK", hook.URL)
	// everything as it was, and nothing this night yet
	tamper(t, `UPDATE stored_checks SET ran_at = ran_at - interval '3 days'`)
	tamper(t, `UPDATE stored_faults SET alerted_at = now() WHERE alerted_at IS NULL`)
	_, spent := keptTotals(t, out.Member.ID)
	tamper(t, `UPDATE member_totals SET spent = 88888800 WHERE member_id = $1`, out.Member.ID)
	t.Cleanup(func() {
		tamper(t, `UPDATE member_totals SET spent = $2 WHERE member_id = $1`, out.Member.ID, spent)
		tamper(t, `DELETE FROM stored_faults WHERE ref_id = $1 AND kind LIKE 'member%'`, out.Member.ID)
	})
	runs := func() int { return countOf(t, `SELECT count(*) FROM stored_checks WHERE kind='members'`) }
	before := runs()
	// each worker has its own connections, as two processes do
	pool, err := pgxpool.New(ctx, a.DB.Config().ConnString())
	noErr(t, err)
	defer pool.Close()
	other := app.New(pool, string(a.Secret))
	for _, err := range sameTime(func() error { _, err := a.StoredCheckDue(ctx); return err }, func() error { _, err := other.StoredCheckDue(ctx); return err }) {
		noErr(t, err)
	}
	if n := runs() - before; n != 1 {
		t.Fatalf("checked %d times", n)
	}
	n := 0
	for _, x := range told {
		n += strings.Count(x, "88888800")
	}
	if len(told) != 1 || n == 0 {
		t.Fatalf("told %d times: %v", len(told), told)
	}
	if n, err := a.StoredCheckDue(ctx); err != nil || n != 0 || runs()-before != 1 {
		t.Fatalf("again the same night: %d %v", n, err)
	}
}

// B57a-17: a question no answer came to is not one of the day's.
func TestR13B9NoAnswerIsNotCounted(t *testing.T) {
	need(t)
	ctx := context.Background()
	down := true
	relay := newFakeRelay(t, func(n int, _ relayReq, w http.ResponseWriter) {
		if down {
			http.Error(w, `{"type":"error","error":{"type":"api_error","message":"down"}}`, http.StatusInternalServerError)
			return
		}
		anthropicStream(w, fmt.Sprintf("msg_help_r13_%d", n), "claude-haiku-5-5", `{"kind":"answer","entries":[1],"choices":[],"say":"可以用{1}。"}`, 900, 60, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true, HelperLimits: "customer:2 visitor:1"})
	cid, _ := customer(t)
	ask := func(w app.HelperAsker) *app.HelperAnswer {
		t.Helper()
		out, err := a.HelperAsk(ctx, w, app.HelperAskIn{Side: "customer", Q: "下单后想改地址怎么办", Lang: "zh", Page: "/orders"})
		noErr(t, err)
		return out
	}
	who := app.HelperAsker{Kind: "customer", ID: cid}
	for i := range 4 {
		if out := ask(who); out.Via != "local" || out.Why != "failed" || out.Left == nil || *out.Left != 2 {
			t.Fatalf("no answer, %d: %+v", i, out)
		}
	}
	// a visitor's, off their device and off their address
	guest := app.HelperAsker{Device: uniq("dev"), IP: "203.0.113.9"}
	for i := range 6 {
		if out := ask(guest); out.Why != "failed" {
			t.Fatalf("a visitor's, %d: %+v", i, out)
		}
	}
	down = false
	for left := 1; left >= 0; left-- {
		if out := ask(who); out.Via != "model" || out.Left == nil || *out.Left != left {
			t.Fatalf("answered: %+v, want %d left", out, left)
		}
	}
	if out := ask(who); out.Why != "limit" {
		t.Fatalf("the day's two are used: %+v", out)
	}
}

// B57a-3: settings saved while a tip is told of leave what the tip changed.
func TestR13B9SettingsBesideATip(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	day := time.Now().Format("2006-01-02")
	for range 6 {
		cid, _ := customer(t)
		for _, tip := range []string{"t.c.home.place", "t.c.me.push"} {
			for _, o := range []string{"shown", "ignored"} {
				_, err := a.HelperTipSeen(ctx, "customer", cid, app.TipSeenIn{Tip: tip, Outcome: o, Day: day})
				noErr(t, err)
			}
		}
		_, err := a.HelperTipSeen(ctx, "customer", cid, app.TipSeenIn{Tip: "t.c.privacy.dm", Outcome: "shown", Day: day})
		noErr(t, err)
		plain := "plain"
		saves := []func() error{func() error {
			_, err := a.HelperTipSeen(ctx, "customer", cid, app.TipSeenIn{Tip: "t.c.privacy.dm", Outcome: "ignored", Day: day})
			return err
		}}
		for range 4 {
			saves = append(saves, func() error {
				_, err := a.SaveHelperPrefs(ctx, "customer", cid, app.HelperPrefsIn{Look: &plain})
				return err
			})
		}
		for _, err := range sameTime(saves...) {
			noErr(t, err)
		}
		p, err := a.HelperPrefsOf(ctx, "customer", cid)
		noErr(t, err)
		if p.Look != "plain" || p.QuietUntil == nil || p.IgnoredRun != 0 {
			t.Fatalf("the week of quiet is gone: %+v", p)
		}
	}
}

// B58-10: what an evaluation of the helper and a trial of models cost stays
// after their calls are added up by the month.
func TestR13B9CostsStayAfterTheCalls(t *testing.T) {
	s, o := newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	var eval, trial, idle int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO helper_evals (model, status, finished_at) VALUES ('r13b9', 'done', now()) RETURNING id`).Scan(&eval))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO helper_evals (model, status, finished_at) VALUES ('r13b9', 'done', now()) RETURNING id`).Scan(&idle))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO assist_model_trials (config, status, branch_ids, created_at, ended_at)
		VALUES ('{}', 'stopped', ARRAY[$1::bigint], now() - interval '300 days', now() - interval '10 days') RETURNING id`, s.branchID).Scan(&trial))
	t.Cleanup(func() {
		tamper(t, `DELETE FROM helper_evals WHERE model='r13b9'`)
		tamper(t, `DELETE FROM assist_model_trials WHERE id=$1`, trial)
	})
	call := func(feature, ref string, id, branch int64, cost string, ago int) {
		t.Helper()
		tamper(t, `INSERT INTO ai_calls (feature, ref_kind, ref_id, branch_id, model, source, status, cost_usd, started_at, created_at)
			VALUES ($1, $2, NULLIF($3::bigint, 0), NULLIF($4::bigint, 0), 'r13b9', 'relay', 'ok', $5::numeric, now() - make_interval(days => $6), now() - make_interval(days => $6))`, feature, ref, id, branch, cost, ago)
	}
	call("helper", "helper_eval", eval, 0, "1.25", 200)
	call("helper", "helper_eval", eval, 0, "1.95", 200)
	call("helper", "helper_eval", eval, 0, "0.30", 3)
	call("chat_assistant", "assistant", 0, s.branchID, "0.40", 250)
	call("chat_assistant", "assistant", 0, s.branchID, "0.10", 20)
	call("chat_assistant", "assistant", 0, o.branchID, "2.00", 250)
	call("chat_assistant", "assistant", 0, s.branchID, "9.00", 320) // before the trial
	call("chat_assistant", "assistant", 0, s.branchID, "9.00", 5)   // after it
	costs := func() (out [4]string) {
		t.Helper()
		page, err := a.HelperEvalsOf(ctx)
		noErr(t, err)
		for _, e := range page.Runs {
			if e.ID == eval {
				out[0], out[1] = fmt.Sprintf("%.2f", e.CostUSD), fmt.Sprint(e.Calls)
			} else if e.ID == idle && (e.CostUSD != 0 || e.Calls != 0) {
				t.Fatalf("another evaluation: %+v", e)
			}
		}
		x, err := a.ModelTrialOf(ctx, trial)
		noErr(t, err)
		out[2], out[3] = fmt.Sprintf("%.2f", x.Sides[0].CostUSD), fmt.Sprintf("%.2f", x.Sides[1].CostUSD)
		return out
	}
	was := costs()
	if was[0] != "3.50" || was[1] != "3" || was[2] != "0.50" || was[3] < "2.00" {
		t.Fatalf("before: %v", was)
	}
	noErr(t, a.DropOldRows(ctx))
	if n := countOf(t, `SELECT count(*) FROM ai_calls WHERE model='r13b9'`); n != 3 {
		t.Fatalf("%d calls left, 3 are of the last 180 days", n)
	}
	if now := costs(); now != was {
		t.Fatalf("after the calls went: %v, before %v", now, was)
	}
	noErr(t, a.DropOldRows(ctx))
	if now := costs(); now != was {
		t.Fatalf("folded once more: %v, before %v", now, was)
	}
}
