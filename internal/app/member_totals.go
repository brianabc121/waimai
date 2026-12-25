package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What each member ordered, worked out once and kept (docs/RECOMPUTE_DESIGN.md
// CF8). The member lists sorted by spending, orders or the last order need it
// of every member before they can show the first twenty; those shown are
// worked out from the orders all the same. Nothing that takes or gives money
// reads the copy.
//
// An order or a member that changes leaves a line in member_totals_due (the
// tables' triggers, migration 00438); the worker works those members out
// again whole, never adding or taking away. Each night some are compared with
// the orders (stored_check.go).

// memberTotalsSQL works out the totals of the members whose ids the SQL
// expression ids (a bigint[]) gives: member_id, orders, spent, last_at,
// last_branch_id, usual_branch_id.
//
// A member's orders are those kept against them and those from their phone
// number, at their brand or, a head office brand's member, at every outlet
// of it (docs/CHAIN_DESIGN.md §9.1), leaving out declined and cancelled ones.
// Spent counts those in the currency of the store they joined at.
func memberTotalsSQL(ids string) string {
	const cols = `o.branch_id, o.total, o.currency, o.created_at`
	return `(WITH who AS MATERIALIZED (SELECT m.id, m.phone, b.currency, m.brand_id, br.chain_brand_id FROM store_members m
				JOIN branches b ON b.id = m.branch_id JOIN brands br ON br.id = m.brand_id WHERE m.id = ANY(` + ids + `)),
			outlet AS MATERIALIZED (SELECT w.brand_id AS kept, x.id, x.branch_id FROM (SELECT DISTINCT brand_id, chain_brand_id FROM who) w
				JOIN brands x ON x.id = w.brand_id OR x.chain_brand_id = w.chain_brand_id),
			theirs AS (
				SELECT w.id, w.currency AS cur, ` + cols + ` FROM who w JOIN outlet x ON x.kept = w.brand_id
					JOIN orders o ON o.branch_id = x.branch_id AND o.brand_id = x.id AND o.customer_phone = w.phone
				WHERE w.phone <> '' AND o.acceptance_status NOT IN ('rejected','cancelled')
				UNION ALL
				SELECT w.id, w.currency, ` + cols + ` FROM who w JOIN orders o ON o.member_id = w.id
					JOIN outlet x ON x.kept = w.brand_id AND x.id = o.brand_id
				WHERE (w.phone = '' OR o.customer_phone <> w.phone) AND o.acceptance_status NOT IN ('rejected','cancelled')),
			stores AS (SELECT id, branch_id, count(*) AS n, COALESCE(sum(total) FILTER (WHERE currency = cur), 0) AS spent,
					max(created_at) AS last FROM theirs GROUP BY id, branch_id)
		SELECT w.id AS member_id, COALESCE(sum(s.n), 0)::int AS orders, COALESCE(sum(s.spent), 0)::bigint AS spent, max(s.last) AS last_at,
			(array_agg(s.branch_id ORDER BY s.last DESC, s.branch_id))[1] AS last_branch_id,
			(array_agg(s.branch_id ORDER BY s.n DESC, s.last DESC, s.branch_id))[1] AS usual_branch_id
		FROM who w LEFT JOIN stores s ON s.id = w.id GROUP BY w.id)`
}

const (
	// memberTotalsRound is how many changes the worker takes at a time, and
	// how many members one query works out.
	memberTotalsRound = 5000
	// memberTotalsRounds bounds one run of the task: what is left waits five
	// seconds.
	memberTotalsRounds = 20
	// memberTotalsNow is how many changes of its own members a list settles by
	// itself before it goes by the totals.
	memberTotalsNow = 200
)

// SettleMemberTotals works out again the members something changed for and
// answers how many.
func (a *App) SettleMemberTotals(ctx context.Context) (int, error) {
	n := 0
	for range memberTotalsRounds {
		members, lines, err := a.settleMembers(ctx, false, "true")
		n += members
		if err != nil || lines < memberTotalsRound {
			return n, err
		}
	}
	return n, nil
}

// settleMembersFirst works out the few members something just changed for,
// so that a list sorted or narrowed by what is kept takes in the order placed
// a moment ago. brands is an SQL list of the brands whose members the list is
// of ("" for every brand): how much waits for other stores does not matter.
// When many of its own wait (a brand's members moved, an import), the worker
// goes on with them and the list is some seconds behind.
func (a *App) settleMembersFirst(ctx context.Context, brands string, args ...any) {
	of := "true"
	if brands != "" {
		// a line names the brand of the order or of the member; a head office
		// brand's members order at every outlet of it
		of = `d.brand_id IN (SELECT x.id FROM brands k JOIN brands x ON x.id = k.id OR x.chain_brand_id = k.chain_brand_id WHERE k.id IN ` + brands + `)`
	}
	var due int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM member_totals_due d WHERE `+of+
		fmt.Sprintf(` LIMIT %d) d`, memberTotalsNow+1), args...).Scan(&due)
	if err == nil && due > 0 && due <= memberTotalsNow {
		_, _, err = a.settleMembers(ctx, true, of, args...)
	}
	if err != nil && ctx.Err() == nil {
		log.Printf("member totals: before a list: %v", err)
	}
}

// settleMembers takes one round of the lines of member_totals_due d that of
// picks; when somebody else is at it, wait says to go on after them,
// otherwise it is left to them.
func (a *App) settleMembers(ctx context.Context, wait bool, of string, args ...any) (members, lines int, err error) {
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		members, lines = 0, 0
		// one at a time: what was read earlier is not written later
		mine := true
		if wait {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('member_totals'))`); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('member_totals'))`).Scan(&mine); err != nil || !mine {
			return err
		}
		var due, ids []int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(id), '{}') FROM (SELECT d.id FROM member_totals_due d WHERE `+of+
			fmt.Sprintf(` ORDER BY d.id LIMIT %d) d`, memberTotalsRound), args...).Scan(&due); err != nil || len(due) == 0 {
			return err
		}
		lines = len(due)
		if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(id ORDER BY id), '{}') FROM `+membersDue(`d.id = ANY($1)`)+` m`, due).
			Scan(&ids); err != nil {
			return err
		}
		// worked out after the lines were read, so with everything they tell of
		for len(ids) > 0 {
			some := ids[:min(len(ids), memberTotalsRound)]
			ids = ids[len(some):]
			tag, err := tx.Exec(ctx, `INSERT INTO member_totals (member_id, orders, spent, last_at, last_branch_id, usual_branch_id)
				SELECT member_id, orders, spent, last_at, last_branch_id, usual_branch_id FROM `+memberTotalsSQL("$1::bigint[]")+` t
				ON CONFLICT (member_id) DO UPDATE SET orders = EXCLUDED.orders, spent = EXCLUDED.spent, last_at = EXCLUDED.last_at,
					last_branch_id = EXCLUDED.last_branch_id, usual_branch_id = EXCLUDED.usual_branch_id, worked_out_at = now()`, some)
			if err != nil {
				return err
			}
			members += int(tag.RowsAffected())
		}
		_, err := tx.Exec(ctx, `DELETE FROM member_totals_due WHERE id = ANY($1)`, due)
		return err
	})
	return members, lines, err
}

// membersDue is, in SQL, the ids of the members that the lines of
// member_totals_due d picked by cond tell of.
func membersDue(cond string) string {
	return `(SELECT d.member_id AS id FROM member_totals_due d JOIN store_members m ON m.id = d.member_id WHERE ` + cond + `
		UNION SELECT m.id FROM member_totals_due d JOIN brands ob ON ob.id = d.brand_id
			JOIN brands kept ON kept.id = ob.id OR kept.chain_brand_id = ob.chain_brand_id
			JOIN store_members m ON m.brand_id = kept.id AND m.phone = d.phone
		WHERE d.phone <> '' AND ` + cond + `)`
}

// checkMemberTotals compares the kept totals of some members with their
// orders: those worked out since a moment, and one in thirty of all by the
// day (part, or all of them when it is negative). A member still waiting to
// be worked out is passed over. What is wrong: the spending is a fault the
// platform looks at (stored_check.go), anything else is put right.
func (a *App) checkMemberTotals(ctx context.Context, since time.Time, part int) (checked int, faults []storedFault, err error) {
	var ids []int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(array_agg(m.id ORDER BY m.id), '{}') FROM store_members m
		LEFT JOIN member_totals t ON t.member_id = m.id WHERE $2 < 0 OR m.id % $3 = $2 OR t.worked_out_at >= $1`, since, part, storedCheckParts).
		Scan(&ids); err != nil {
		return 0, nil, err
	}
	for len(ids) > 0 {
		some := ids[:min(len(ids), memberTotalsRound)]
		ids = ids[len(some):]
		checked += len(some)
		// in one snapshot: an order placed meanwhile is in both or in neither
		err := pgx.BeginTxFunc(ctx, a.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			return rowsEach(ctx, tx, `SELECT m.id, m.brand_id, t.member_id IS NOT NULL, COALESCE(t.spent, 0), l.spent,
					concat_ws(' ', t.orders, extract(epoch FROM t.last_at), t.last_branch_id, t.usual_branch_id),
					concat_ws(' ', l.orders, extract(epoch FROM l.last_at), l.last_branch_id, l.usual_branch_id)
				FROM `+memberTotalsSQL("$1::bigint[]")+` l JOIN store_members m ON m.id = l.member_id LEFT JOIN member_totals t ON t.member_id = m.id
				WHERE (t.member_id IS NULL OR (t.orders, t.spent, t.last_at, t.last_branch_id, t.usual_branch_id)
						IS DISTINCT FROM (l.orders, l.spent, l.last_at, l.last_branch_id, l.usual_branch_id))
					AND m.id NOT IN (SELECT id FROM `+membersDue(`true`)+` w) ORDER BY m.id`, []any{some}, func(r pgx.Rows) error {
				var id, brand, spent, liveSpent int64
				var kept bool
				var rest, liveRest string
				if err := r.Scan(&id, &brand, &kept, &spent, &liveSpent, &rest, &liveRest); err != nil {
					return err
				}
				f := storedFault{Kind: faultMemberCount, RefID: id, ScopeID: brand, Stored: rest, Live: liveRest}
				if kept && spent != liveSpent {
					f.Kind, f.Stored, f.Live = faultMemberSpent, fmt.Sprint(spent), fmt.Sprint(liveSpent)
				} else if !kept {
					f.Stored = "-"
				}
				faults = append(faults, f)
				return nil
			})
		})
		if err != nil {
			return checked, faults, err
		}
	}
	return checked, faults, nil
}

// memberTotalsDue has these members worked out again at the worker's next turn.
func memberTotalsDue(ctx context.Context, q Querier, members []int64) error {
	_, err := q.Exec(ctx, `INSERT INTO member_totals_due (member_id, brand_id) SELECT id, brand_id FROM store_members WHERE id = ANY($1)`, members)
	return err
}

// memberSpentSure says whether the kept spending of the members of these
// brands (an SQL list; "" for every brand) may be sorted by: no member of
// theirs has one that did not match their orders.
func memberSpentSure(ctx context.Context, q Querier, brands string, args ...any) (bool, error) {
	where := ""
	if strings.TrimSpace(brands) != "" {
		where = ` AND f.scope_id IN ` + brands
	}
	var wrong bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stored_faults f WHERE f.kind = '`+faultMemberSpent+`' AND f.fixed_at IS NULL`+
		where+`)`, args...).Scan(&wrong)
	return !wrong, err
}
