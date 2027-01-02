package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// the features that need the store's own riders (GJ23): off before it
var needRiders = []string{"dispatch", "handoff_check", "rider_chat", "riders"}

func switchOwnRiders(t *testing.T, branchID int64, on bool) {
	t.Helper()
	ctx := context.Background()
	if !on {
		for _, k := range needRiders {
			_, err := testApp.SetFeature(ctx, &app.User{}, branchID, k, false)
			noErr(t, err)
		}
	}
	_, err := testApp.SetFeature(ctx, &app.User{}, branchID, "own_riders", on)
	noErr(t, err)
}

// 配送 off (docs/MERCHANT_FEATURES_DESIGN.md §22.3): the store has no riders
// of its own, a delivery goes by an outside courier (叫跑腿 is basic, GJ27).
// It is turned off once no order is with a rider; a rider is not added
// then, the ones there keep their post till it is taken off. The money is
// the order's as before: checked after every step (docs/PRICING_CHECK.md §3
// row 200).
func TestOwnRidersOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	owner := hireOwner(t, s)

	// a delivery with a rider keeps them on: what needs them first (GJ23),
	// then the order on the rider's hands (GJ6)
	d := s.place(t, "delivery", s.cart()) // 2 x chicken, tea, water
	d, err := a.Accept(ctx, d.ID, d.Version, s.staff)
	noErr(t, err)
	d, err = a.ReadyAll(ctx, d.ID, 1, s.staff)
	noErr(t, err)
	d, err = a.AssignRider(ctx, d.ID, s.rider1, s.staff)
	noErr(t, err)
	checked(t, "delivery given a rider", d.ID)
	_, err = a.SetFeature(ctx, owner, s.branchID, "own_riders", false)
	wantCode(t, err, "FEATURE_NEEDED")
	for _, k := range needRiders {
		_, err = a.SetFeature(ctx, owner, s.branchID, k, false)
		noErr(t, err)
	}
	c, err := a.FeatureOffCheck(ctx, s.branchID, "own_riders")
	noErr(t, err)
	if len(c.Blocks) != 1 || c.Blocks[0].Kind != "rider_orders" || c.Blocks[0].Count != 1 || !slices.Equal(c.Blocks[0].Items, []string{d.PublicNo}) {
		t.Fatalf("off check %+v", c)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "own_riders", false)
	wantCode(t, err, "FEATURE_IN_USE")
	// taken back from the rider: off
	d, err = a.UnassignRider(ctx, d.ID, s.staff)
	noErr(t, err)
	checked(t, "delivery taken back from the rider", d.ID)
	f, err := a.SetFeature(ctx, owner, s.branchID, "own_riders", false)
	noErr(t, err)
	if featureState(t, f, "own_riders").On || featureState(t, f, "dispatch").On {
		t.Fatal("still on")
	}

	// no new rider: not as a post, not as a new person; a rider there keeps
	// the post and can lose it
	err = a.UpdateStaff(ctx, s.branchID, s.rider2, app.StaffPatch{Posts: &[]app.PostInput{}}, owner)
	noErr(t, err)
	err = a.UpdateStaff(ctx, s.branchID, s.rider2, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostRider}}}, owner)
	wantCode(t, err, "FEATURE_OFF")
	_, err = a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: "R3", Role: "rider"})
	wantCode(t, err, "FEATURE_OFF")
	err = a.UpdateStaff(ctx, s.branchID, s.rider1, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostRider}, {Kind: app.PostPacking}}}, owner)
	noErr(t, err)

	// the courier: written down, handed the bag with the cash it collects at
	// the door, delivered; the order's money is what it was
	total := d.Totals.Total
	d, err = a.BookCourier(ctx, d.ID, lalamove("Rico 0917 555 0101", 9000), s.staff)
	noErr(t, err)
	if d.Courier == nil || d.Courier.Status != "booked" || d.FulfillmentStatus != "awaiting_handoff" || d.PaymentStatus != "unpaid" {
		t.Fatalf("booked: %+v %s %s", d.Courier, d.FulfillmentStatus, d.PaymentStatus)
	}
	checked(t, "delivery with a courier booked", d.ID)
	due := d.Totals.Total
	d, err = a.HandCourier(ctx, d.ID, app.CourierHandInput{JobID: d.Courier.ID, Due: &due}, s.staff)
	noErr(t, err)
	if d.FulfillmentStatus != "out_for_delivery" || d.PaymentStatus != "paid" || d.Totals.Total != total || d.Courier == nil || d.Courier.Cash != total {
		t.Fatalf("handed: %s %s %d %+v", d.FulfillmentStatus, d.PaymentStatus, d.Totals.Total, d.Courier)
	}
	checked(t, "delivery handed to the courier", d.ID)
	d, err = a.CourierDone(ctx, d.ID, s.staff)
	noErr(t, err)
	if d.FulfillmentStatus != "delivered" || d.PaymentStatus != "paid" || d.Totals.Total != total {
		t.Fatalf("delivered: %s %s %d", d.FulfillmentStatus, d.PaymentStatus, d.Totals.Total)
	}
	checked(t, "delivery delivered by the courier", d.ID)

	// 配送调度 brings them back on with it (GJ23), and a rider can have an order
	f, err = a.SetFeature(ctx, owner, s.branchID, "dispatch", true)
	noErr(t, err)
	if !featureState(t, f, "own_riders").On {
		t.Fatal("dispatch on without the riders")
	}
	e := s.place(t, "delivery", s.cart())
	e, err = a.Accept(ctx, e.ID, e.Version, s.staff)
	noErr(t, err)
	e, err = a.ReadyAll(ctx, e.ID, 1, s.staff)
	noErr(t, err)
	e, err = a.AssignRider(ctx, e.ID, s.rider1, s.staff)
	noErr(t, err)
	checked(t, "riders on again: a delivery given a rider", e.ID)
	err = a.UpdateStaff(ctx, s.branchID, s.rider2, app.StaffPatch{Posts: &[]app.PostInput{{Kind: app.PostRider}}}, owner)
	noErr(t, err)
}
