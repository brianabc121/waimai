package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// How long logs and notices are kept (docs/RECOMPUTE_DESIGN.md CF17, Q9).
// Orders and what belongs to them, refunds, the money's and the balances'
// books, stock moves, the platform's and the head offices' logs are kept for
// good and never listed here.

// auditKept are the lines of the stores' log that are read for good: a
// check of an order's amounts goes by the first (KF5, which the nightly
// recheck of old orders runs too), the store's statistics add up the second.
var auditKept = []string{"order.platform_commission", "order.closed_after_failed_delivery"}

// oldRows is a table whose old rows go.
type oldRows struct {
	table, at string
	// keep is a PostgreSQL interval.
	keep string
	// but says which of the old rows go; "" is all. The table is x.
	but string
}

var retention = []oldRows{
	{table: "audit_logs", at: "created_at", keep: "2 years", but: "x.action NOT IN ('" + strings.Join(auditKept, "', '") + "')"},
	// one that says a balance was spent by itself is that entry's proof (rule W56)
	{table: "customer_messages", at: "created_at", keep: noticeKeep, but: "NOT EXISTS (SELECT 1 FROM wallet_auto_uses u WHERE u.message_id = x.id)"},
	{table: "handoff_checks", at: "created_at", keep: noticeKeep},
	// a sending's page counts who opened and claimed its cards
	{table: "card_events", at: "at", keep: noticeKeep, but: "NOT EXISTS (SELECT 1 FROM card_send_targets t WHERE t.client_msg_id = x.client_msg_id)"},
	// a post that reached the first tier counts for its writer's level by when it did (levels.go)
	{table: "post_heat_log", at: "at", keep: "90 days", but: "(x.what <> 'up' OR x.tier < 1)"},
}

// oldWalletChecks go right after a check of the books (WalletCheckDue) and
// not with the clean-up, which waits for nothing of that lane (worker.go,
// tickBooks). The daily check's lines are kept for good.
var oldWalletChecks = oldRows{table: "wallet_check_runs", at: "ran_at", keep: "90 days", but: "NOT x.full_check"}

// noticeKeep is as long as the conversations are kept; aiCallKeep how long
// each call of a model is, before only the month's sums stay.
var (
	noticeKeep = fmt.Sprintf("%d days", chatKeepDays)
	aiCallKeep = "180 days"
)

// Old rows go a few hundred at a time, each lot by itself, so that none
// holds up the store's work; what is left goes with the next clean-up.
const (
	oldRowsLot  = 500
	oldRowsLots = 20
)

func (o oldRows) sql() string {
	but := o.but
	if but == "" {
		but = "true"
	}
	return fmt.Sprintf(`DELETE FROM %[1]s WHERE id IN (SELECT x.id FROM %[1]s x WHERE x.%[2]s < now() - interval '%[3]s' AND %[4]s
		ORDER BY x.%[2]s LIMIT %[5]d)`, o.table, o.at, o.keep, but, oldRowsLot)
}

// foldAICalls adds a lot of old calls up into their months and drops them,
// in one statement: a call is either listed or in its month's sum. An
// evaluation of the helper and a trial of models are added up by what they
// were, not by the month: what theirs cost is kept with them (review bea0966
// B58-10).
var foldAICalls = fmt.Sprintf(`WITH gone AS (
		DELETE FROM ai_calls WHERE id IN (SELECT id FROM ai_calls WHERE created_at < now() - interval '%s' ORDER BY created_at LIMIT %d)
		RETURNING *),
	added AS (INSERT INTO ai_call_months AS m (month, merchant_id, branch_id, feature, model, source, calls, failed,
			input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd, unpriced)
		SELECT date_trunc('month', created_at AT TIME ZONE 'UTC')::date, merchant_id, branch_id, feature, model, source,
			count(*), count(*) FILTER (WHERE status = 'failed'), sum(input_tokens), sum(output_tokens), sum(cache_read_tokens),
			sum(cache_write_tokens), COALESCE(sum(cost_usd), 0), count(*) FILTER (WHERE cost_usd IS NULL AND input_tokens + output_tokens > 0)
		FROM gone GROUP BY 1, 2, 3, 4, 5, 6
		ON CONFLICT (month, merchant_id, branch_id, feature, model, source) DO UPDATE SET calls = m.calls + EXCLUDED.calls,
			failed = m.failed + EXCLUDED.failed, input_tokens = m.input_tokens + EXCLUDED.input_tokens,
			output_tokens = m.output_tokens + EXCLUDED.output_tokens, cache_read_tokens = m.cache_read_tokens + EXCLUDED.cache_read_tokens,
			cache_write_tokens = m.cache_write_tokens + EXCLUDED.cache_write_tokens, cost_usd = m.cost_usd + EXCLUDED.cost_usd,
			unpriced = m.unpriced + EXCLUDED.unpriced),
	evals AS (UPDATE helper_evals e SET old_cost_usd = e.old_cost_usd + g.cost, old_calls = e.old_calls + g.n
		FROM (SELECT ref_id, COALESCE(sum(cost_usd), 0) AS cost, count(*) AS n FROM gone WHERE ref_kind = 'helper_eval' GROUP BY 1) g
		WHERE e.id = g.ref_id),
	trials AS (UPDATE assist_model_trials t SET old_cost_trial = t.old_cost_trial + g.mine, old_cost_others = t.old_cost_others + g.others
		FROM (SELECT x.id, COALESCE(sum(c.cost_usd) FILTER (WHERE c.branch_id = ANY(x.branch_ids)), 0) AS mine,
				COALESCE(sum(c.cost_usd) FILTER (WHERE c.branch_id <> ALL(x.branch_ids)), 0) AS others
			FROM gone c JOIN assist_model_trials x ON c.created_at >= x.created_at AND (x.ended_at IS NULL OR c.created_at < x.ended_at)
			WHERE c.feature = 'chat_assistant' AND c.branch_id IS NOT NULL GROUP BY 1) g
		WHERE t.id = g.id)
	SELECT count(*) FROM gone`, aiCallKeep, oldRowsLot)

// dropOldRows is the clean-up's part of the logs and notices.
func (a *App) dropOldRows(ctx context.Context) error {
	var errs []error
	for _, o := range retention {
		errs = append(errs, a.dropOld(ctx, o))
	}
	errs = append(errs, dropLots("ai_calls", func() (n int64, err error) {
		err = a.DB.QueryRow(ctx, foldAICalls).Scan(&n)
		return n, err
	}))
	return errors.Join(errs...)
}

// dropOld drops one table's old rows.
func (a *App) dropOld(ctx context.Context, o oldRows) error {
	q := o.sql()
	return dropLots(o.table, func() (int64, error) {
		tag, err := a.DB.Exec(ctx, q)
		return tag.RowsAffected(), err
	})
}

func dropLots(what string, lot func() (int64, error)) error {
	for range oldRowsLots {
		n, err := lot()
		if err != nil {
			return fmt.Errorf("old rows of %s: %w", what, err)
		}
		if n < oldRowsLot {
			break
		}
	}
	return nil
}

// AIUsageMonth is a month's calls for one store, of which only the sums are
// left (UTC months).
type AIUsageMonth struct {
	Month        string  `json:"month"` // 2026-06
	MerchantID   int64   `json:"merchant_id"`
	MerchantName string  `json:"merchant_name"`
	BranchID     int64   `json:"branch_id"`
	BranchName   string  `json:"branch_name"`
	Calls        int64   `json:"calls"`
	Failed       int64   `json:"failed"`
	Tokens       int64   `json:"tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// aiMonths is what the filter takes in of the months: nothing when it asks
// for something their sums do not tell apart.
func (a *App) aiMonths(ctx context.Context, f AIUsageFilter) ([]AIUsageMonth, error) {
	out := []AIUsageMonth{}
	if f.Status != "" || f.RefID > 0 || f.RelayID > 0 || f.KeyID > 0 || f.Group != "" {
		return out, nil
	}
	from, to := f.From, f.To
	f.From, f.To = nil, nil
	where, args, err := f.where()
	if err != nil {
		return nil, err
	}
	for _, d := range []struct {
		cond string
		at   *time.Time
	}{{"c.month >= date_trunc('month', $%d::timestamptz AT TIME ZONE 'UTC')::date", from}, {"c.month < ($%d::timestamptz AT TIME ZONE 'UTC')", to}} {
		if d.at != nil {
			args = append(args, *d.at)
			where += " AND " + fmt.Sprintf(d.cond, len(args))
		}
	}
	err = rowsEach(ctx, a.DB, `SELECT to_char(c.month, 'YYYY-MM'), COALESCE(c.merchant_id, 0), COALESCE(m.name, ''), COALESCE(c.branch_id, 0), COALESCE(b.name, ''),
			sum(c.calls)::bigint, sum(c.failed)::bigint,
			sum(c.input_tokens + c.output_tokens + c.cache_read_tokens + c.cache_write_tokens)::bigint, sum(c.cost_usd)::float8
		FROM ai_call_months c LEFT JOIN merchants m ON m.id = c.merchant_id LEFT JOIN branches b ON b.id = c.branch_id
		WHERE `+where+` GROUP BY c.month, 2, 3, 4, 5 ORDER BY c.month DESC, 8 DESC, 4 LIMIT 500`, args, func(r pgx.Rows) error {
		var x AIUsageMonth
		if err := r.Scan(&x.Month, &x.MerchantID, &x.MerchantName, &x.BranchID, &x.BranchName, &x.Calls, &x.Failed, &x.Tokens, &x.CostUSD); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}
