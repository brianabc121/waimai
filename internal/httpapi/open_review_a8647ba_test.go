package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, first batch (docs/OPEN_API_DESIGN.md §14.1
// “审查 a8647ba 第 1 批”, BALANCE_CHECK.md sample KF-B3): one customer's
// store balance, asked for with ?customer_id= or carried by wallet.changed,
// is theirs, however many hold more (B-6: past the 500 who hold the most it
// was 0).
func TestReviewA8647bBalanceOfOne(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	_, key := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermWalletView}})
	m := newOpenCall(t, key)
	// 501 customers hold 100.00 each (balanced refund vouchers into their
	// store balance), one 69.00
	post := func(cust int64, amount int64, idem string) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `SELECT wallet_post_journal('refund', $4, $1, 'PHP', NULL, NULL, NULL, NULL, 'system', NULL, NULL, '', NULL,
			ARRAY[wallet_account_id('store_credit', $1::bigint, $2::bigint, 'PHP'), wallet_account_id('store_refund', $1::bigint, NULL, 'PHP')],
			ARRAY[$3::bigint, -$3::bigint])`, f.branchID, cust, amount, idem); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UnixNano() % 1e5
	if _, err := a.DB.Exec(ctx, `WITH c AS (INSERT INTO customers (phone)
			SELECT '+63918' || lpad($2::bigint::text, 5, '0') || lpad(g::text, 3, '0') FROM generate_series(1, 501) g
			ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id)
		SELECT wallet_post_journal('refund', 'a8647b-b6-' || $1::bigint || '-' || c.id, $1::bigint, 'PHP', NULL, NULL, NULL, NULL, 'system', NULL, NULL, '',
			NULL, ARRAY[wallet_account_id('store_credit', $1::bigint, c.id, 'PHP'), wallet_account_id('store_refund', $1::bigint, NULL, 'PHP')],
			ARRAY[10000, -10000]::bigint[]) FROM c`, f.branchID, stamp); err != nil {
		t.Fatal(err)
	}
	var target int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1) ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone
		RETURNING id`, fmt.Sprintf("+63919%07d", time.Now().UnixNano()%1e7)).Scan(&target); err != nil {
		t.Fatal(err)
	}
	post(target, 6900, uniq("b6-"))
	tid := fmt.Sprint(target)

	// ?customer_id=: that one only, 69.00
	_, out := m.want(200, "", "GET", "/stores/"+b+"/balances?customer_id="+tid)
	d := out["data"].(map[string]any)
	rows := d["customers"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["customer_id"] != tid || rows[0].(map[string]any)["balance"] != float64(6900) {
		t.Fatalf("KF-B3 balances of one: %d rows %v", len(rows), func() any {
			if len(rows) > 0 {
				return rows[0]
			}
			return nil
		}())
	}
	// the store's own figures are the store's: 501 × 100.00 + 69.00 owed
	if d["balance_owed"] != float64(501*10000+6900) {
		t.Fatalf("KF-B3 owed %v, hand-worked 5016900", d["balance_owed"])
	}
	// one with none: nobody
	_, out = m.want(200, "", "GET", "/stores/"+b+"/balances?customer_id=1")
	if rows := out["data"].(map[string]any)["customers"].([]any); len(rows) != 0 {
		t.Fatalf("KF-B3 nobody's: %v", rows)
	}

	// wallet.changed: the customer's balance now, 69.00
	if _, err := a.DB.Exec(ctx, `UPDATE open_events SET created_at = created_at - interval '5 seconds' WHERE branch_id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	publishEvents(t) // read once handed out (review a8647ba D-6)
	found := false
	for page, since := 0, ""; page < 20 && !found; page++ {
		_, ev := m.want(200, "", "GET", "/events?types=wallet.changed&limit=100"+since)
		for _, e := range ev["data"].([]any) {
			d := e.(map[string]any)["data"].(map[string]any)
			if d["object_id"] == tid {
				found = true
				if o := d["object"].(map[string]any); o["balance"] != float64(6900) || d["previous"].(map[string]any)["balance"] != float64(6900) {
					t.Fatalf("KF-B3 wallet.changed: %v", d)
				}
			}
		}
		if ev["has_more"] != true {
			break
		}
		since = "&since=" + ev["next_since"].(string)
	}
	if !found {
		t.Fatal("KF-B3 no wallet.changed for the customer")
	}
	// reads only: the books are as they were
	if bad, err := a.CheckWallet(ctx); err != nil || len(bad) > 0 {
		t.Fatalf("KF-B3 wallet check: %v %v", bad, err)
	}
}
