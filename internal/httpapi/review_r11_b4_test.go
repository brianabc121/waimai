package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Review 21f1e0c B34+B35-3: a fault of our own side is not a failed try of
// the merchant's address.
//
// An address a key made, one event for it. (1) The server stops while the
// message is being made (the items' table is locked, the turn's context is
// called off): the delivery goes back as it was taken: 0 tries, nothing
// written, the address not failing (before: a failed try "the message
// could not be made", the wait started, the address failing since now). (2) Our side cannot send it for now: held a minute, still 0 tries,
// the address still not failing. (3) The next turn that can send it does:
// 1 try, delivered.
func TestReviewR11B4OurFaultIsNotTheAddressFailing(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
	tick() // what other tests left
	// and what they left to be tried again: kept out of this test's turns
	// (another test's try of a minute before came due in the middle of it)
	if _, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET next_at = now() + interval '1 day' WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	hook := newHookCatcher(t)
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{"order.view"}})
	oc := newOpenCall(t, token)
	_, made, _ := oc.write(201, "", "POST", "/webhooks", map[string]any{"url": hook.srv.URL + "/k", "types": []string{"item.sold_out"},
		"store_ids": []string{fmt.Sprint(f.branchID)}}, "Idempotency-Key", uniq("w"))
	var ep int64
	if _, err := fmt.Sscan(fmt.Sprint(made["data"].(map[string]any)["id"]), &ep); err != nil {
		t.Fatalf("the address's id: %v (%v)", err, made)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out = true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}

	type del struct {
		status, lastError string
		attempts, tries   int
		due, waits, taken bool
		failing           bool
	}
	of := func() del {
		t.Helper()
		var d del
		if err := a.DB.QueryRow(ctx, `SELECT d.status, d.last_error, d.attempts, (SELECT count(*) FROM webhook_attempts x WHERE x.delivery_id = d.id),
				d.next_at <= now(), d.next_at > now() + interval '30 seconds', d.locked_until IS NOT NULL,
				w.failing_since IS NOT NULL OR w.last_fail_at IS NOT NULL
			FROM webhook_deliveries d JOIN webhook_endpoints w ON w.id = d.endpoint_id WHERE d.endpoint_id=$1`, ep).
			Scan(&d.status, &d.lastError, &d.attempts, &d.tries, &d.due, &d.waits, &d.taken, &d.failing); err != nil {
			t.Fatal(err)
		}
		return d
	}

	// (1) the turn hands the event out and takes the delivery, then waits
	// for the items' table to make the message; the server stops
	lock, err := a.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx) //nolint:errcheck
	if _, err := lock.Exec(ctx, `LOCK TABLE menu_items IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	stopping, stop := context.WithCancel(ctx)
	defer stop()
	turned := make(chan struct{})
	go func() {
		httpSrv.Webhooks.Tick(stopping)
		close(turned)
	}()
	waiting := false
	for i := 0; i < 200 && !waiting; i++ {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			WHERE c.relname = 'menu_items' AND NOT l.granted
				AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if !waiting {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if !waiting {
		t.Fatal("the turn never came to make the message")
	}
	stop()
	select {
	case <-turned:
	case <-time.After(20 * time.Second):
		t.Fatal("the turn did not end when the server stopped")
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if d := of(); d.status != "pending" || d.attempts != 0 || d.tries != 0 || d.lastError != "" || !d.due || d.taken || d.failing {
		t.Fatalf("the server stopped while the message was made: %+v; want pending, 0 tries, nothing written, due, handed back, the address not failing", d)
	}
	if got := hook.take(); len(got) != 0 {
		t.Fatalf("sent while stopping: %d", len(got))
	}

	// (2) our side cannot send it for now: held a minute, not a try
	due, err := a.ClaimDeliveries(ctx, 50, 20)
	if err != nil {
		t.Fatal(err)
	}
	held := 0
	for _, d := range due {
		if d.EndpointID != ep {
			t.Fatalf("a delivery of another test's: %+v", d)
		}
		if err := a.DeliveryHeld(ctx, d, "not sent yet: our side could not read the address for now"); err != nil {
			t.Fatal(err)
		}
		held++
	}
	if d := of(); held != 1 || d.status != "pending" || d.attempts != 0 || d.tries != 0 || !d.waits || d.taken || d.failing ||
		d.lastError != "not sent yet: our side could not read the address for now" {
		t.Fatalf("held (%d): %+v; want pending, 0 tries, waiting a minute, the address not failing", held, d)
	}
	tick()
	if got := hook.take(); len(got) != 0 {
		t.Fatalf("a held delivery came back at once: %d", len(got))
	}

	// (3) the minute over, it is sent: the first try
	if _, err := a.DB.Exec(ctx, `UPDATE webhook_deliveries SET next_at = now() WHERE endpoint_id=$1`, ep); err != nil {
		t.Fatal(err)
	}
	tick()
	if got := hook.take(); len(got) != 1 {
		t.Fatalf("sent after the wait: %d", len(got))
	}
	if d := of(); d.status != "ok" || d.attempts != 1 || d.tries != 1 || d.failing {
		t.Fatalf("delivered: %+v; want ok at the first try", d)
	}

	// a delivery held past the days an event is tried is given up
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out = false WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET sold_out = true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FanOutEvents(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE open_events SET created_at = now() - interval '3 days' WHERE id IN (
		SELECT event_id FROM webhook_deliveries WHERE endpoint_id=$1 AND status='pending')`, ep); err != nil {
		t.Fatal(err)
	}
	due, err = a.ClaimDeliveries(ctx, 50, 20)
	if err != nil || len(due) != 1 || due[0].EndpointID != ep {
		t.Fatalf("the second event's delivery: %+v, %v", due, err)
	}
	if err := a.DeliveryHeld(ctx, due[0], "not sent yet"); err != nil {
		t.Fatal(err)
	}
	var status string
	var tries int
	var failing bool
	if err := a.DB.QueryRow(ctx, `SELECT d.status, d.attempts, w.failing_since IS NOT NULL FROM webhook_deliveries d
		JOIN webhook_endpoints w ON w.id = d.endpoint_id WHERE d.id=$1`, due[0].ID).Scan(&status, &tries, &failing); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || tries != 0 || failing {
		t.Fatalf("held 3 days after its event: %s, %d tries, the address failing %v; want given up, 0, not failing", status, tries, failing)
	}
}
