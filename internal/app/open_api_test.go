package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API filters orders by the display status in SQL: it must say what
// DisplayStatus says for every pair (docs/OPEN_API_DESIGN.md §6.2).
func TestOpenDisplayStatusSQL(t *testing.T) {
	a := need(t)
	acceptance := []string{"pending", "accepted", "rejected", "cancelled", ""}
	fulfillment := []string{"", "pending", "preparing", "awaiting_handoff", "awaiting_pickup", "out_for_delivery", "arrived",
		"delivered", "picked_up", "dined", "delivery_failed", "returned"}
	for _, ac := range acceptance {
		for _, fu := range fulfillment {
			var got string
			noErr(t, a.DB.QueryRow(context.Background(), `SELECT `+app.DisplayStatusSQL()+`
				FROM (VALUES ($1::text, $2::text)) AS o(acceptance_status, fulfillment_status)`, ac, fu).Scan(&got))
			want := app.DisplayStatus(ac, fu)
			if got != want {
				t.Errorf("%s/%s: SQL %q, Go %q", ac, fu, got, want)
			}
			if !slices.Contains(app.OpenStatuses, want) {
				t.Errorf("%q is not a status the open API lists", want)
			}
		}
	}
}

// Minutes fold into hours and hours into days, again and again the same
// (§9.3): a second run does not count twice.
func TestRollOpenStats(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	key := time.Now().UnixNano() % 1e12
	hour := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	ins := func(grain string, at time.Time, count, limited, sum, maxMS int) {
		hist := make([]int32, 11)
		hist[3] = int32(count)
		_, err := a.DB.Exec(ctx, `INSERT INTO open_api_stats (grain, bucket, key_id, merchant_id, method, route, class, count,
			limited, sum_ms, max_ms, hist) VALUES ($1,$2,$3,0,'GET','/open/v1/me',2,$4,$5,$6,$7,$8)`,
			grain, at, key, count, limited, sum, maxMS, hist)
		noErr(t, err)
	}
	ins("m", hour.Add(5*time.Minute), 3, 1, 90, 40)
	ins("m", hour.Add(50*time.Minute), 2, 0, 60, 70)
	ins("h", day.Add(3*time.Hour), 10, 2, 300, 100)
	ins("h", day.Add(20*time.Hour), 5, 0, 150, 30)
	for i := 0; i < 2; i++ {
		noErr(t, a.RollOpenStats(ctx))
	}
	var count, limited, sum, maxMS int
	var hist []int32
	noErr(t, a.DB.QueryRow(ctx, `SELECT count, limited, sum_ms, max_ms, hist FROM open_api_stats
		WHERE grain='h' AND key_id=$1 AND bucket=$2`, key, hour).Scan(&count, &limited, &sum, &maxMS, &hist))
	if count != 5 || limited != 1 || sum != 150 || maxMS != 70 || hist[3] != 5 {
		t.Fatalf("the hour: %d %d %d %d %v", count, limited, sum, maxMS, hist)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT count, limited, sum_ms, max_ms FROM open_api_stats
		WHERE grain='d' AND key_id=$1 AND bucket=$2`, key, day).Scan(&count, &limited, &sum, &maxMS))
	// yesterday's hours, plus the hour folded just now when it was yesterday too
	want := 15
	if hour.Before(day.Add(24 * time.Hour)) {
		want = 20
	}
	if count != want || maxMS != 100 {
		t.Fatalf("the day: %d (want %d) max %d", count, want, maxMS)
	}
	_, err := a.DB.Exec(ctx, `DELETE FROM open_api_stats WHERE key_id=$1`, key)
	noErr(t, err)
}
