package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestReadyLines: 做好 under a ticket on the kitchen screen marks the lines it
// showed ready in one go (docs/KITCHEN_SCREEN_DESIGN.md KS11), under the
// manifest version the screen read; the kitchen report keeps them as the
// screen's.
func TestReadyLines(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	cook, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("cook"), Password: "password1", DisplayName: "Cook", Role: "staff",
		Posts: []app.PostInput{{Kind: app.PostPacking}}})
	noErr(t, err)
	board := app.Actor{Type: "staff", ID: cook, Via: "board"}
	accepted := func() *app.Order {
		t.Helper()
		o := s.place(t, "delivery", s.cart()) // 2 x chicken, tea, water (no cooking)
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		return o
	}
	chicken := func(o *app.Order) int64 { return itemByName(o, "chicken").ID }
	tea := func(o *app.Order) int64 { return itemByName(o, "tea").ID }

	// not accepted yet: nothing to make
	waiting := s.place(t, "delivery", s.cart())
	_, err = a.ReadyLines(ctx, waiting.ID, []int64{tea(waiting)}, waiting.ManifestVersion, board)
	wantCode(t, err, "INVALID_STATE")

	o := accepted()
	_, err = a.ReadyLines(ctx, o.ID, nil, o.ManifestVersion, board)
	wantCode(t, err, "VALIDATION")
	// a line of another order is not this order's
	other := accepted()
	_, err = a.ReadyLines(ctx, o.ID, []int64{tea(o), tea(other)}, o.ManifestVersion, board)
	wantCode(t, err, "NOT_FOUND")

	// the tea taken back moves the manifest: a screen that read it before is refused
	o, err = a.SetItemStatus(ctx, o.ID, tea(o), "ready", board)
	noErr(t, err)
	old := o.ManifestVersion
	o, err = a.SetItemStatus(ctx, o.ID, tea(o), "undo", board)
	noErr(t, err)
	if o.ManifestVersion != old+1 {
		t.Fatalf("undo should move the manifest: %d -> %d", old, o.ManifestVersion)
	}
	_, err = a.ReadyLines(ctx, o.ID, []int64{chicken(o), tea(o)}, old, board)
	wantCode(t, err, "MANIFEST_CHANGED")

	// only the lines given: the chicken alone
	before := o.Version
	o, err = a.ReadyLines(ctx, o.ID, []int64{chicken(o), chicken(o)}, o.ManifestVersion, board)
	noErr(t, err)
	if itemByName(o, "chicken").PrepStatus != "ready" || itemByName(o, "tea").PrepStatus != "preparing" || o.PackingStatus != "waiting_items" {
		t.Fatalf("chicken alone: chicken %s tea %s packing %s", itemByName(o, "chicken").PrepStatus, itemByName(o, "tea").PrepStatus, o.PackingStatus)
	}
	if o.Version != before+1 {
		t.Fatalf("one save, one version: %d -> %d", before, o.Version)
	}

	// the rest of the ticket, the chicken already ready: the tea, and the order waits to be packed
	before = o.Version
	o, err = a.ReadyLines(ctx, o.ID, []int64{chicken(o), tea(o)}, o.ManifestVersion, board)
	noErr(t, err)
	if itemByName(o, "tea").PrepStatus != "ready" || o.PackingStatus != "ready_to_pack" || o.Version != before+1 {
		t.Fatalf("whole ticket: tea %s packing %s version %d -> %d", itemByName(o, "tea").PrepStatus, o.PackingStatus, before, o.Version)
	}
	// all ready already: nothing changes
	before = o.Version
	o, err = a.ReadyLines(ctx, o.ID, []int64{chicken(o), tea(o)}, o.ManifestVersion, board)
	noErr(t, err)
	if o.Version != before {
		t.Fatalf("nothing to mark should not move the version: %d -> %d", before, o.Version)
	}

	// marked on the screen, by the account signed in there
	var via string
	var by int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT ready_via, ready_by FROM order_items WHERE id=$1`, tea(o)).Scan(&via, &by))
	if via != "board" || by != cook {
		t.Fatalf("tea marked via %q by %d", via, by)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='item.ready'`, o.ID).Scan(&n))
	if n != 3 { // the tea once, taken back, then the chicken and the tea again
		t.Fatalf("item.ready audits: %d", n)
	}

	// a cancelled line is refused; put back after, as the order's money still
	// counts it (TestPricingCheckOverAllOrders reads every order the tests made)
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET prep_status='cancelled' WHERE id=$1`, chicken(other))
	noErr(t, err)
	_, err = a.ReadyLines(ctx, other.ID, []int64{chicken(other), tea(other)}, other.ManifestVersion, board)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET prep_status='pending' WHERE id=$1`, chicken(other))
	noErr(t, err)
}
