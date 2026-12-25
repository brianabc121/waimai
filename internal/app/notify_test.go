package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// tells runs do and fails unless the pages were told of each of these orders:
// those that read nothing while nothing changed go by it (docs/RECOMPUTE_DESIGN.md 6.3).
func tells(t *testing.T, step string, branchID int64, orders []int64, do func()) {
	t.Helper()
	a := need(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := a.DB.Acquire(ctx)
	noErr(t, err)
	defer conn.Release()
	_, err = conn.Exec(ctx, `LISTEN `+app.NotifyChannel)
	noErr(t, err)
	defer func() { _, _ = conn.Exec(context.Background(), `UNLISTEN `+app.NotifyChannel) }()
	do()
	left := slices.Clone(orders)
	for len(left) > 0 {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatalf("%s: the pages were not told of orders %v: %v", step, left, err)
		}
		var ev app.Event
		noErr(t, json.Unmarshal([]byte(n.Payload), &ev))
		if ev.BranchID == branchID {
			left = slices.DeleteFunc(left, func(id int64) bool { return id == ev.OrderID })
		}
	}
}
