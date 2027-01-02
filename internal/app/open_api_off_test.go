package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家 API 有自己的开关 (docs/MERCHANT_FEATURES_DESIGN.md §22.6, GJ32, brian
// 2027-01-02): a store has it off until its owner turns it on, an old store
// too; off, no key reaches the store and no webhook is sent of it, and the
// keys are kept for when it is on again.
func TestMerchantAPIOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	mid, _ := merchantOf(t, s.branchID)
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "BGC", Slug: uniq("b2")})
	noErr(t, err)
	owner := ownerUser(t, s.ownerName)
	owner.TwoStep = true
	f, err := a.FeaturesOf(ctx, s.branchID)
	noErr(t, err)
	if x := featureState(t, f, "open_api"); x.On || x.Group != "main" {
		t.Fatalf("before the owner turned it on: %+v", x)
	}

	// on at the first store: the key for both reaches that one
	_, err = a.SetFeature(ctx, owner, s.branchID, "open_api", true)
	noErr(t, err)
	k, token, err := a.CreateOpenKey(ctx, owner, s.branchID, app.OpenKeyInput{Name: "ERP", BranchIDs: []int64{s.branchID, b2},
		Perms: []string{"order.view"}, Password: "password1"})
	noErr(t, err)
	reaches := func(on, off []int64) {
		t.Helper()
		c, err := a.OpenCallerByKey(ctx, token)
		noErr(t, err)
		got := []int64{}
		for _, r := range c.User.Roles {
			got = append(got, r.BranchID)
		}
		if !slices.Equal(got, on) || !slices.Equal(c.Off, off) {
			t.Fatalf("the key reaches %v, off %v; want %v, %v", got, c.Off, on, off)
		}
	}
	reaches([]int64{s.branchID}, []int64{b2})

	// two addresses for every event: the page's and the key's
	_, err = a.DB.Exec(ctx, `INSERT INTO webhook_endpoints (merchant_id, key_id, url, secret, secret_last4, types, all_branches, branch_ids, created_by)
		VALUES ($1, NULL, 'https://example.com/page', '\x00', 'abcd', '{order.created}', true, '{}', $2),
			($1, $3, 'https://example.com/key', '\x00', 'abcd', '{order.created}', false, $4, $2)`, mid, owner.ID, k.ID, []int64{s.branchID, b2})
	noErr(t, err)
	handed := func(want int) {
		t.Helper()
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
		for {
			n, err := a.FanOutEvents(ctx)
			noErr(t, err)
			if n == 0 {
				break
			}
		}
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries d JOIN open_events e ON e.id = d.event_id
			WHERE e.object_kind = 'order' AND e.object_id = $1`, o.ID).Scan(&n))
		if n != want {
			t.Fatalf("handed to %d addresses, want %d", n, want)
		}
	}
	handed(2)

	// turning it off waits for nobody and says what stops
	c, err := a.FeatureOffCheck(ctx, s.branchID, "open_api")
	noErr(t, err)
	kinds := map[string]app.FeatureBlock{}
	for _, b := range c.Blocks {
		if !b.Notice {
			t.Fatalf("%s holds it on", b.Kind)
		}
		kinds[b.Kind] = b
	}
	if b := kinds["keys_live"]; b.Count != 1 || !slices.Equal(b.Items, []string{"ERP"}) {
		t.Fatalf("the keys it says: %+v", b)
	}
	if kinds["hooks_live"].Count != 2 || kinds["shops_bound"].Count != 0 {
		t.Fatalf("what it says: %+v", c.Blocks)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "open_api", false)
	noErr(t, err)
	handed(0)

	// off at every store of the key: refused, as a key of ours, and kept
	_, err = a.OpenCallerByKey(ctx, token)
	wantCode(t, err, "FEATURE_OFF")
	var kr *app.KeyRefusal
	if !errors.As(err, &kr) || kr.KeyID != k.ID || kr.MerchantID != mid {
		t.Fatalf("refused as %+v", err)
	}
	l, err := a.OpenKeys(ctx, owner, s.branchID)
	noErr(t, err)
	if len(l) != 1 || l[0].State != app.KeyActive {
		t.Fatalf("the key after: %+v", l)
	}

	// on again, and at the second store: as before, without a new key
	_, err = a.SetFeature(ctx, owner, b2, "open_api", true)
	noErr(t, err)
	reaches([]int64{b2}, []int64{s.branchID})
	_, err = a.SetFeature(ctx, owner, s.branchID, "open_api", true)
	noErr(t, err)
	reaches([]int64{s.branchID, b2}, nil)
	handed(2)

	// a merchant that only hires has no 进阶功能 (GJ20): nothing to turn on
	_, err = a.DB.Exec(ctx, `DELETE FROM branch_features WHERE branch_id = ANY($1) AND feature = 'open_api'`, []int64{s.branchID, b2})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = '{hire}' WHERE id = $1`, b2)
	noErr(t, err)
	reaches([]int64{b2}, []int64{s.branchID})
	on, err := a.OpenAPIOn(ctx, b2)
	noErr(t, err)
	if !on {
		t.Fatal("the store that only hires has it off")
	}
}
