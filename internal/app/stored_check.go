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
	// storedCheckInterval is how often a night's check comes round.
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

// money says whether the fault is of an amount, or something else that waits
// for an administrator to look at it.
func (f storedFault) money() bool { return f.Kind != faultMemberCount && f.Kind != faultFollowCount }

// StoredCheckDue runs the night's comparison once a night, on one worker at
// a time. The parts go by the runs, not by the date, as the orders' do
// (OrderMoneyDue): a day without a worker leaves none out (review bea0966
// B58-2, B58-8).
func (a *App) StoredCheckDue(ctx context.Context) (int, error) {
	return a.atNight(ctx, "members", func(ctx context.Context, r nightRun) (int, error) {
		since := time.Now().Add(-storedCheckInterval - 2*time.Hour)
		if r.last != nil && r.last.Add(-2*time.Hour).Before(since) {
			since = r.last.Add(-2 * time.Hour) // after days without a worker
		}
		return a.CheckStored(ctx, since, r.runs%storedCheckParts)
	})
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
// The nightly checks end on lanes and workers of their own: one tells at a
// time, and the next finds what is left (review bea0966 B58-2).
func (a *App) tellFaults(ctx context.Context) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // it only holds the lock
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('stored_faults.tell'))`); err != nil {
		return err
	}
	open, err := a.StoredFaults(ctx)
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(f StoredFault) bool { return f.Told })
	if len(open) == 0 {
		return nil
	}
	var ids []int64
	of := map[string][]string{}
	for _, f := range open {
		ids = append(ids, f.ID)
		of[f.group()] = append(of[f.group()], f.text())
	}
	var parts []string
	for _, g := range []struct{ group, say string }{
		{"amounts", "每晚验算发现 %d 个存下来的金额和现算的对不上，页面已改用现算的数"},
		{faultOrderMoney, "每晚复核发现 %d 张订单的金额不符合计价规则，没有改动任何数据"},
		{"growth", "数据量有 %d 处到了该优化的条件"},
	} {
		if n := len(of[g.group]); n > 0 {
			parts = append(parts, fmt.Sprintf("河马点餐："+g.say+"。请到平台后台“Worker 和任务”查看。\n%s", n, strings.Join(of[g.group][:min(n, 10)], "\n")))
		}
	}
	text := strings.Join(parts, "\n\n")
	if !a.tellWebhook(ctx, "stored check", map[string]any{"text": text, "content": text, "kind": "stored_faults", "faults": open}) {
		return nil
	}
	_, err = a.DB.Exec(ctx, `UPDATE stored_faults SET alerted_at = now() WHERE id = ANY($1)`, ids)
	return err
}

// StoredFault is a kept amount that did not match, or another thing the
// nightly checks found, for the platform's page.
type StoredFault struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Group  string `json:"group"` // amounts, order_money or growth
	RefID  int64  `json:"ref_id"`
	Part   string `json:"part"`
	Stored string `json:"stored"`
	Live   string `json:"live"`
	// Scope is whose it is: the store and the brand's member number, the
	// store and the order's number, or the merchant. Part is which of its
	// numbers, when it has more than one.
	Scope    string    `json:"scope"`
	Currency string    `json:"currency"`
	FoundAt  time.Time `json:"found_at"`
	SeenAt   time.Time `json:"seen_at"`
	Told     bool      `json:"-"`
}

// group is which of the three things the nightly checks find it is: a kept
// amount that is not what it should be, an order that breaks a rule, or
// something that has grown past its limit.
func (f StoredFault) group() string {
	switch f.Kind {
	case faultMemberSpent, faultFeeMonth:
		return "amounts"
	case faultOrderMoney:
		return faultOrderMoney
	}
	return "growth"
}

func (f StoredFault) text() string {
	switch f.Kind {
	case faultOrderMoney:
		return fmt.Sprintf("订单 %s：%s", f.Scope, f.Live)
	case faultGrowStore:
		return fmt.Sprintf("%s 最近 30 天 %s 单，超过 %s 单", f.Scope, f.Live, f.Stored)
	case faultGrowChain:
		return fmt.Sprintf("%s 有 %s 家店，超过 %s 家", f.Scope, f.Live, f.Stored)
	case faultGrowRead:
		return fmt.Sprintf("%s 的%s看 30 天要 %s 毫秒，超过 %s 毫秒", f.Scope,
			map[string]string{"recon": "对账页", "stats": "店铺统计", "hq": "总部报表"}[f.Part], f.Live, f.Stored)
	case faultGrowOrders:
		return fmt.Sprintf("订单一共约 %s 张，超过 %s 张", f.Live, f.Stored)
	case faultGrowTable:
		return fmt.Sprintf("数据表 %s 有 %s，超过数据库的缓存 %s", f.Part, sizeText(f.Live), sizeText(f.Stored))
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", map[string]string{faultMemberSpent: "会员累计消费", faultFeeMonth: "平台服务费月账单"}[f.Kind], f.Scope,
		f.Part)) + fmt.Sprintf("：存的 %s，现算 %s", moneyText(f.Stored, f.Currency), moneyText(f.Live, f.Currency))
}

// sizeText writes a number of bytes kept as text.
func sizeText(s string) string {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// moneyText writes an amount kept as text.
func moneyText(s, currency string) string {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s
	}
	return fmtMoney(n, currency)
}

// StoredFaults are what the nightly checks found and waits for the platform.
func (a *App) StoredFaults(ctx context.Context) ([]StoredFault, error) {
	out := []StoredFault{}
	err := rowsEach(ctx, a.DB, `SELECT f.id, f.kind, f.ref_id, f.part, f.stored, f.live, f.found_at, f.seen_at, f.alerted_at IS NOT NULL,
			CASE WHEN f.kind = '`+faultOrderMoney+`' THEN concat_ws(' ', gb.name, COALESCE(o.public_no, '#' || f.ref_id))
				WHEN f.kind IN ('`+faultGrowStore+`', '`+faultGrowRead+`') AND f.part <> 'hq' THEN COALESCE(gb.name, '')
				WHEN f.kind LIKE 'grow\_%' THEN COALESCE(gm.name, '')
				ELSE COALESCE(concat(b.name, ' ', br.code) || lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0'), mt.name, '#' || f.ref_id) END,
			COALESCE(b.currency, w.currency, '')
		FROM stored_faults f LEFT JOIN store_members m ON f.kind = '`+faultMemberSpent+`' AND m.id = f.ref_id LEFT JOIN brands br ON br.id = m.brand_id
			LEFT JOIN branches b ON b.id = m.branch_id
			LEFT JOIN wallet_accounts w ON f.kind = '`+faultFeeMonth+`' AND w.id = f.ref_id LEFT JOIN merchants mt ON mt.id = w.merchant_id
			LEFT JOIN orders o ON f.kind = '`+faultOrderMoney+`' AND o.id = f.ref_id
			LEFT JOIN branches gb ON (f.kind IN ('`+faultOrderMoney+`', '`+faultGrowStore+`') OR (f.kind = '`+faultGrowRead+`' AND f.part <> 'hq')) AND gb.id = f.scope_id
			LEFT JOIN merchants gm ON (f.kind = '`+faultGrowChain+`' OR (f.kind = '`+faultGrowRead+`' AND f.part = 'hq')) AND gm.id = f.scope_id
		WHERE f.fixed_at IS NULL ORDER BY f.id`, nil, func(r pgx.Rows) error {
		var f StoredFault
		if err := r.Scan(&f.ID, &f.Kind, &f.RefID, &f.Part, &f.Stored, &f.Live, &f.FoundAt, &f.SeenAt, &f.Told, &f.Scope, &f.Currency); err != nil {
			return err
		}
		f.Group = f.group()
		out = append(out, f)
		return nil
	})
	return out, err
}

// FixStoredFaults closes these faults, once an administrator looked at them,
// and answers how many: the kept numbers are worked out again. An order's
// money is never changed here: that it was looked at is all there is to note.
func (a *App) FixStoredFaults(ctx context.Context, actor AdminActor, ids []int64) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n = 0
		var members, books, orders []int64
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
			case faultOrderMoney:
				orders = append(orders, ref)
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
			"fee_books": books, "orders": orders})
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
