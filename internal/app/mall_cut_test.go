package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// With more stores around than a listing looks at, the nearest ones are the
// ones looked at, not the oldest (codex review 979ad91 M13).
func TestMallNearestStoresFirst(t *testing.T) {
	ctx, a := context.Background(), testApp
	// far out at sea, where no other test puts a store
	at := app.LatLng{-47.31, 171.27}
	far := newStore(t, false)
	mid := newStore(t, false)
	near := newStore(t, false) // the newest, so the last by id
	for _, x := range []struct {
		s   *store
		lat float64
	}{{far, at[0] + 0.15}, {mid, at[0] + 0.08}, {near, at[0] + 0.01}} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET mall_listed=true, lat=$2, lng=$3 WHERE id=$1`, x.s.branchID, x.lat, at[1])
		noErr(t, err)
	}
	old := app.SetMallCandidateCap(2)
	defer app.SetMallCandidateCap(old)
	list, err := a.MallStores(ctx, app.MallQuery{At: &at})
	noErr(t, err)
	got := map[string]bool{}
	for _, s := range list.Stores {
		got[s.Slug] = true
	}
	if len(list.Stores) != 2 || !got[near.slug] || !got[mid.slug] || got[far.slug] {
		t.Fatalf("looked at %+v; want the two nearest", got)
	}
}
