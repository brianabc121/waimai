package app

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Numbers worked out once and kept are compared with what they were worked
// out from, each night (docs/RECOMPUTE_DESIGN.md 5.1): those of the last
// day, and one in thirty of all the others, so that a month goes over
// everything.
//
// Money that does not match is not put right by itself: it is kept in
// stored_faults, the pages go by the live numbers again, the platform is
// told, and an administrator has it worked out again after looking (brian,
// 2026-12-25, Q5). A count or a date that does not match is worked out again
// at once and leaves a line too.

const (
	storedCheckParts = 30
	// storedCheckInterval is a little under a day, so that the check does not
	// drift past a night.
	storedCheckInterval = 24 * time.Hour

	faultMemberSpent = "member_spent"
	faultMemberCount = "member_count"
	// faultFollowCount: a number of followers or of following (follows.go),
	// counted again where it was found
	faultFollowCount = "follow_count"
)

// storedFault is a kept number that is not what it should be.
type storedFault struct {
	Kind           string
	RefID, ScopeID int64
	Part           string
	Stored, Live   string
}

// money says whether the fault is of an amount.
func (f storedFault) money() bool { return f.Kind != faultMemberCount && f.Kind != faultFollowCount }

// StoredCheckDue runs the night's comparison once a day.
func (a *App) StoredCheckDue(ctx context.Context) (int, error) {
	var last *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT max(ran_at) FROM stored_checks WHERE kind = 'members'`).Scan(&last); err != nil {
		return 0, err
	}
	if last != nil && time.Since(*last) < storedCheckInterval-time.Hour {
		return 0, nil
	}
	since := time.Now().Add(-storedCheckInterval - 2*time.Hour)
	if last != nil && last.Add(-2*time.Hour).Before(since) {
		since = last.Add(-2 * time.Hour) // after days without a worker
	}
	return a.CheckStored(ctx, since, int(time.Now().Unix()/86400%storedCheckParts))
}

// CheckStored compares what was worked out since a moment and one part in
// thirty of the rest (all of it when part is negative), deals with what is
// wrong, and answers how much is.
func (a *App) CheckStored(ctx context.Context, since time.Time, part int) (int, error) {
	wrong := 0
	for _, k := range []struct {
		kind  string
		check func(context.Context, time.Time, int) (int, []storedFault, error)
	}{{"fee_months", a.checkFeeMonths}, {"members", a.checkMemberTotals}, {"follows", a.checkFollowCounts}} {
		n, faults, err := k.check(ctx, since, part)
		if err != nil {
			return wrong, wrap("check stored "+k.kind, err)
		}
		if err := a.keepFaults(ctx, faults); err != nil {
			return wrong, err
		}
		if _, err := a.DB.Exec(ctx, `INSERT INTO stored_checks (kind, checked, wrong) VALUES ($1, $2, $3)`, k.kind, n, len(faults)); err != nil {
			return wrong, err
		}
		wrong += len(faults)
	}
	return wrong, a.tellFaults(ctx)
}

// keepFaults writes the faults down. One found again is the same one.
func (a *App) keepFaults(ctx context.Context, faults []storedFault) error {
	if len(faults) == 0 {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var again []int64
		for _, f := range faults {
			if f.Kind == faultMemberCount {
				again = append(again, f.RefID)
			}
			if !f.money() {
				log.Printf("stored check: %s of %d was %s, is %s: worked out again", f.Kind, f.RefID, f.Stored, f.Live)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO stored_faults (kind, ref_id, scope_id, part, stored, live, fixed_at)
				VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN NOT $7::boolean THEN now() END)
				ON CONFLICT (kind, ref_id, part) WHERE fixed_at IS NULL DO UPDATE SET scope_id = EXCLUDED.scope_id, stored = EXCLUDED.stored,
					live = EXCLUDED.live, seen_at = now()`, f.Kind, f.RefID, f.ScopeID, f.Part, f.Stored, f.Live, f.money()); err != nil {
				return err
			}
		}
		return memberTotalsDue(ctx, tx, again)
	})
}

// tellFaults posts the faults nobody was told of to the platform's webhook.
func (a *App) tellFaults(ctx context.Context) error {
	open, err := a.StoredFaults(ctx)
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(f StoredFault) bool { return f.Told })
	if len(open) == 0 {
		return nil
	}
	var ids []int64
	var lines []string
	for _, f := range open {
		ids = append(ids, f.ID)
		if len(lines) < 10 {
			lines = append(lines, f.text())
		}
	}
	text := fmt.Sprintf("河马点餐：每晚验算发现 %d 个存下来的金额和现算的对不上，页面已改用现算的数。请到平台后台“Worker 和任务”查看。\n%s", len(open), strings.Join(lines, "\n"))
	if !a.tellWebhook(ctx, "stored check", map[string]any{"text": text, "content": text, "kind": "stored_faults", "faults": open}) {
		return nil
	}
	_, err = a.DB.Exec(ctx, `UPDATE stored_faults SET alerted_at = now() WHERE id = ANY($1)`, ids)
	return err
}

// StoredFault is a kept amount that did not match, for the platform's page.
type StoredFault struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	RefID  int64  `json:"ref_id"`
	Part   string `json:"part"`
	Stored string `json:"stored"`
	Live   string `json:"live"`
	// Scope is whose it is: the store and the brand's member number, or the
	// merchant. Part is which of its numbers, when it has more than one.
	Scope    string    `json:"scope"`
	Currency string    `json:"currency"`
	FoundAt  time.Time `json:"found_at"`
	SeenAt   time.Time `json:"seen_at"`
	Told     bool      `json:"-"`
}

func (f StoredFault) text() string {
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", map[string]string{faultMemberSpent: "会员累计消费", faultFeeMonth: "平台服务费月账单"}[f.Kind], f.Scope,
		f.Part)) + fmt.Sprintf("：存的 %s，现算 %s", moneyText(f.Stored, f.Currency), moneyText(f.Live, f.Currency))
}

// moneyText writes an amount kept as text.
func moneyText(s, currency string) string {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	return fmtMoney(n, currency)
}

// StoredFaults are the amounts that did not match and wait for the platform.
func (a *App) StoredFaults(ctx context.Context) ([]StoredFault, error) {
	out := []StoredFault{}
	err := rowsEach(ctx, a.DB, `SELECT f.id, f.kind, f.ref_id, f.part, f.stored, f.live, f.found_at, f.seen_at, f.alerted_at IS NOT NULL,
			COALESCE(concat(b.name, ' ', br.code) || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0'), mt.name, '#' || f.ref_id),
			COALESCE(b.currency, w.currency, '')
		FROM stored_faults f LEFT JOIN store_members m ON f.kind = '`+faultMemberSpent+`' AND m.id = f.ref_id LEFT JOIN brands br ON br.id = m.brand_id
			LEFT JOIN branches b ON b.id = m.branch_id
			LEFT JOIN wallet_accounts w ON f.kind = '`+faultFeeMonth+`' AND w.id = f.ref_id LEFT JOIN merchants mt ON mt.id = w.merchant_id
		WHERE f.fixed_at IS NULL ORDER BY f.id`, nil, func(r pgx.Rows) error {
		var f StoredFault
		if err := r.Scan(&f.ID, &f.Kind, &f.RefID, &f.Part, &f.Stored, &f.Live, &f.FoundAt, &f.SeenAt, &f.Told, &f.Scope, &f.Currency); err != nil {
			return err
		}
		out = append(out, f)
		return nil
	})
	return out, err
}

// FixStoredFaults works the numbers of these faults out again, once an
// administrator looked at them, and answers how many.
func (a *App) FixStoredFaults(ctx context.Context, actor AdminActor, ids []int64) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n = 0
		var members, books []int64
		if err := rowsEach(ctx, tx, `UPDATE stored_faults SET fixed_at = now(), fixed_by = $2 WHERE id = ANY($1) AND fixed_at IS NULL
			RETURNING kind, ref_id`, []any{ids, actor.ID}, func(r pgx.Rows) error {
			var kind string
			var ref int64
			if err := r.Scan(&kind, &ref); err != nil {
				return err
			}
			switch kind {
			case faultMemberSpent:
				members = append(members, ref)
			case faultFeeMonth:
				books = append(books, ref)
			}
			n++
			return nil
		}); err != nil || n == 0 {
			return err
		}
		if err := memberTotalsDue(ctx, tx, members); err != nil {
			return err
		}
		if err := forgetFeeMonths(ctx, tx, books); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "stored_faults.fixed", "stored_fault", ids[0], map[string]any{"ids": ids, "members": members,
			"fee_books": books})
	})
	if err != nil || n == 0 {
		return 0, err
	}
	if _, err := a.CloseFeeMonths(ctx); err != nil {
		return n, err
	}
	_, err = a.SettleMemberTotals(ctx)
	return n, err
}
