package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// How long logs and notices are kept (docs/RECOMPUTE_DESIGN.md §7, CF17):
// what is past its time goes, what something still reads stays, and the
// calls of the models stay as each store's months.
func TestOldRowsGo(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	cust, _ := customer(t)
	var mid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&mid))
	put := func(sql string, args ...any) (id int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, sql+` RETURNING id`, args...).Scan(&id))
		return id
	}
	type row struct {
		table string
		id    int64
		stays bool
		what  string
	}
	var rows []row
	add := func(stays bool, table, what string, id int64) { rows = append(rows, row{table, id, stays, what}) }

	audit := `INSERT INTO audit_logs (branch_id, actor_type, action, created_at) VALUES ($1, 'staff', $2, now() - $3::interval)`
	add(false, "audit_logs", "past two years", put(audit, s.branchID, "item.start", "2 years 1 hour"))
	add(true, "audit_logs", "not yet two years", put(audit, s.branchID, "item.start", "2 years -2 hours"))
	add(true, "audit_logs", "a commission staff changed", put(audit, s.branchID, "order.platform_commission", "3 years"))
	add(true, "audit_logs", "a failed delivery closed", put(audit, s.branchID, "order.closed_after_failed_delivery", "3 years"))

	note := `INSERT INTO customer_messages (customer_id, kind, title, created_at) VALUES ($1, 'wallet', 'x', now() - $2::interval)`
	add(false, "customer_messages", "past 180 days", put(note, cust, "181 days"))
	add(true, "customer_messages", "not yet", put(note, cust, "179 days"))
	told := put(note, cust, "300 days")
	add(true, "customer_messages", "a balance spent by itself", told)
	tamper(t, `INSERT INTO wallet_auto_uses (id, auto_id, customer_id, order_id, amount, cap, message_id) VALUES (-77, -77, $1, -77, 1, 1, $2)`, cust, told)
	t.Cleanup(func() { tamper(t, `DELETE FROM wallet_auto_uses WHERE id=-77`) })

	try := `INSERT INTO handoff_checks (branch_id, actor_type, typed, ok, created_at) VALUES ($1, 'staff', '123', false, now() - $2::interval)`
	add(false, "handoff_checks", "past 180 days", put(try, s.branchID, "181 days"))
	add(true, "handoff_checks", "not yet", put(try, s.branchID, "179 days"))

	card := `INSERT INTO card_events (chat, thread_id, client_msg_id, k, card_id, customer_id, event, at) VALUES ('chat', 1, $1, 'promo', 1, $2, 'open', now() - $3::interval)`
	sent := uniq("sent")
	add(false, "card_events", "past 180 days", put(card, uniq("m"), cust, "181 days"))
	add(true, "card_events", "not yet", put(card, uniq("m"), cust, "179 days"))
	add(true, "card_events", "of a sending, whose page counts it", put(card, sent, cust, "300 days"))
	tamper(t, `INSERT INTO card_send_targets (send_id, customer_id, status, client_msg_id) VALUES (-77, $1, 'sent', $2)`, cust, sent)
	t.Cleanup(func() { tamper(t, `DELETE FROM card_send_targets WHERE send_id=-77`) })

	heat := func(what string, tier int, ago string) (id int64) {
		tamper(t, `INSERT INTO post_heat_log (post_id, heat, tier, what, at) VALUES (-77, 1, $1, $2, now() - $3::interval)`, tier, what, ago)
		noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM post_heat_log`).Scan(&id))
		return id
	}
	add(false, "post_heat_log", "past 90 days", heat("down", 0, "91 days"))
	add(true, "post_heat_log", "not yet", heat("down", 0, "89 days"))
	add(true, "post_heat_log", "the first tier, which the writer's level counts", heat("up", 1, "200 days"))
	t.Cleanup(func() { tamper(t, `DELETE FROM post_heat_log WHERE post_id=-77`) })

	run := `INSERT INTO wallet_check_runs (full_check, ran_at) VALUES ($1, now() - $2::interval)`
	add(false, "wallet_check_runs", "an hourly check past 90 days", put(run, false, "91 days"))
	add(true, "wallet_check_runs", "an hourly check", put(run, false, "89 days"))
	add(true, "wallet_check_runs", "a daily check", put(run, true, "400 days"))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM wallet_check_runs WHERE ran_at < now() - interval '88 days'`)
	})

	// 1,100 calls of a store in one old month, more than a lot takes; one of
	// the month after that failed and has no price; one of the platform; one
	// of today
	jan := time.Date(time.Now().Year()-1, 1, 15, 3, 0, 0, 0, time.UTC)
	feb := jan.AddDate(0, 1, 0)
	call := `INSERT INTO ai_calls (started_at, created_at, feature, merchant_id, branch_id, source, model, input_tokens, output_tokens, cache_read_tokens, cost_usd, status)
		SELECT $1, $1, $2, $3, $4, 'anthropic', 'm1', 100, 20, 3, $5::numeric, $6 FROM generate_series(1, $7)`
	feature := uniq("f")
	for _, c := range []struct {
		at       time.Time
		mid, bid any
		cost     any
		status   string
		n        int
	}{{jan, mid, s.branchID, 0.002, "ok", 1100}, {feb, mid, s.branchID, nil, "failed", 1}, {jan, nil, nil, 0.5, "ok", 1}, {time.Now(), mid, s.branchID, 0.002, "ok", 1}} {
		_, err := a.DB.Exec(ctx, call, c.at, feature, c.mid, c.bid, c.cost, c.status, c.n)
		noErr(t, err)
	}

	noErr(t, a.Cleanup(ctx))
	// the books' own lines go with their check, whose lane the clean-up is not in
	_, err := a.DB.Exec(ctx, `UPDATE wallet_check_runs SET ran_at = ran_at - interval '2 hours' WHERE ran_at > now() - interval '1 hour'`)
	noErr(t, err)
	_, err = a.WalletCheckDue(ctx)
	noErr(t, err)
	for _, r := range rows {
		var there bool
		noErr(t, a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE id=$1)`, r.table), r.id).Scan(&there))
		if there != r.stays {
			t.Errorf("%s, %s: there %v, want %v", r.table, r.what, there, r.stays)
		}
	}

	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature=$1`, feature).Scan(&left))
	if left != 1 {
		t.Fatalf("%d calls left, want today's", left)
	}
	usage := func(f app.AIUsageFilter) []app.AIUsageMonth {
		t.Helper()
		f.Feature = feature
		u, err := a.AIUsage(ctx, f)
		noErr(t, err)
		if u.Totals.Calls > 1 {
			t.Fatalf("the period's own sums take in the months: %+v", u.Totals)
		}
		return u.Months
	}
	from := jan.AddDate(0, 0, 10)
	got := usage(app.AIUsageFilter{From: &from})
	month := func(at time.Time) string { return at.Format("2006-01") }
	if len(got) != 3 || got[0].Month != month(feb) || got[0].Calls != 1 || got[0].Failed != 1 || got[0].Tokens != 123 || got[0].CostUSD != 0 {
		t.Fatalf("the months: %+v", got)
	}
	// 1,100 × 123 tokens, 1,100 × 0.002 dollars
	if x := got[1]; x.Month != month(jan) || x.BranchID != s.branchID || x.MerchantID != mid || x.Calls != 1100 || x.Failed != 0 || x.Tokens != 135300 || x.CostUSD != 2.2 {
		t.Fatalf("the store's January: %+v", x)
	}
	if x := got[2]; x.BranchID != 0 || x.MerchantID != 0 || x.Calls != 1 || x.CostUSD != 0.5 {
		t.Fatalf("the platform's January: %+v", x)
	}
	// calls of a month that was summed up already are added to it
	_, err = a.DB.Exec(ctx, call, jan.AddDate(0, 0, 1), feature, mid, s.branchID, 0.002, "ok", 1)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	to := feb.AddDate(0, 0, -14) // the 1st of February, 03:00
	if got = usage(app.AIUsageFilter{From: &from, To: &to, BranchID: s.branchID}); len(got) != 2 || got[1].Calls != 1101 {
		t.Fatalf("the store's months again: %+v", got)
	}
	jan31 := time.Date(jan.Year(), 1, 31, 0, 0, 0, 0, time.UTC)
	if got = usage(app.AIUsageFilter{To: &jan31, Merchant: "platform"}); len(got) != 1 || got[0].Calls != 1 {
		t.Fatalf("the platform's until the end of January: %+v", got)
	}
	// what the sums do not tell apart is not answered from them
	if got = usage(app.AIUsageFilter{From: &from, Status: "failed"}); len(got) != 0 {
		t.Fatalf("only failed ones: %+v", got)
	}
}
