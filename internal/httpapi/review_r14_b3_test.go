package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// The review of 1184f67, B57c-20 (docs/reviews/R14-1184f67.md 7.3): a head
// office person without a store asks, looks up and walks as of their chain,
// so that what three chains teach is of three merchants.
func TestR14HelperHeadOffice(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	keepIntegrations(t)
	set := func(v map[string]string) { admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": ""})
	t.Cleanup(func() { set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": ""}) })

	var mid, uid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	pw, err := bcrypt.GenerateFromPassword([]byte("password1"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	name := uniq("hqfin")
	if err := a.DB.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name) VALUES ($1, $2, '财务') RETURNING id`, name, string(pw)).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO merchant_roles (merchant_id, user_id, role) VALUES ($1, $2, 'finance')`, mid, uid); err != nil {
		t.Fatal(err)
	}
	fin := login(t, name)
	of := func(table string, side string) (m int64) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM `+table+` WHERE account_kind='staff' AND account_id=$1 AND side=$2 ORDER BY id DESC LIMIT 1`, uid, side).Scan(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	fin.want(200, "", "POST", "/help/ask", map[string]any{"side": "hq", "lang": "zh", "page": "/hq", "q": "储值方案在哪里改"})
	if m := of("helper_asks", "hq"); m != mid {
		t.Fatalf("asked as of the chain: %d, want %d", m, mid)
	}
	fin.want(200, "", "POST", "/help/picks", map[string]any{"side": "hq", "picks": []map[string]any{{"q": "储值方案", "entry": "", "page": "/hq", "lang": "zh"}}})
	if m := of("helper_picks", "hq"); m != mid {
		t.Fatalf("looked up as of the chain: %d, want %d", m, mid)
	}
}
