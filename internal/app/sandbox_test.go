package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// sandbox turns the test App into the open API's sandbox for one test.
func sandbox(t *testing.T) *app.App {
	t.Helper()
	a := need(t)
	a.OpenSandbox = true
	t.Cleanup(func() { a.OpenSandbox = false })
	return a
}

// The sandbox (docs/OPEN_API_DESIGN.md §10, batch 6下): a store signed up
// there starts with the demo goods, its tables and a delivery area; on the
// live site it starts empty as it always did.
func TestSandboxStarter(t *testing.T) {
	ctx := context.Background()
	goods := func(bid int64) (cats, items, opts, tables, zones int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM menu_categories WHERE branch_id=$1),
			(SELECT count(*) FROM menu_items WHERE branch_id=$1 AND published AND code <> '' AND NOT placeholder),
			(SELECT count(*) FROM option_groups g JOIN menu_items i ON i.id = g.item_id WHERE i.branch_id=$1 AND g.name IN ('辣度', '加料')),
			(SELECT count(*) FROM dining_tables WHERE branch_id=$1),
			(SELECT count(*) FROM delivery_zones WHERE branch_id=$1 AND active)`, bid).Scan(&cats, &items, &opts, &tables, &zones))
		return
	}
	live := signup(t, signupInput(signupPhone()))
	if c, i, _, _, _ := goods(live.BranchID); c != 0 || i != 0 {
		t.Fatalf("a live store starts with %d categories and %d goods", c, i)
	}

	sandbox(t)
	in := signupInput(signupPhone())
	in.Modes = []string{"delivery", "pickup", "dine_in"}
	out := signup(t, in)
	if c, i, o, tb, z := goods(out.BranchID); c != 3 || i != 7 || o != 4 || tb != 2 || z != 1 {
		t.Fatalf("the sandbox's store: %d categories, %d goods, %d choices, %d tables, %d areas", c, i, o, tb, z)
	}
	// the area is round the store: Bangkok's pin in it
	var inside bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_zones z JOIN branches b ON b.id = z.branch_id
		WHERE z.branch_id=$1 AND (z.polygon->0->>0)::float > b.lat AND (z.polygon->2->>0)::float < b.lat
		AND (z.polygon->0->>1)::float < b.lng AND (z.polygon->1->>1)::float > b.lng)`, out.BranchID).Scan(&inside))
	if !inside {
		t.Fatal("the delivery area is not round the store")
	}
	// a store only hiring sells nothing: no goods
	hire := signup(t, hireOnlyInput(signupPhone()))
	if c, i, _, _, _ := goods(hire.BranchID); c != 0 || i != 0 {
		t.Fatalf("a store only hiring: %d categories, %d goods", c, i)
	}
}

// A delivery platform has the sandbox's store accept, finish, reject and
// cancel its orders, and hears the callbacks it would from staff; on the
// live site there is no such thing.
func TestSandboxStoreActions(t *testing.T) {
	ctx := context.Background()
	f := newPushStore(t, "store")
	p := f.listen(t, "store")
	a := testApp
	push := func() string {
		t.Helper()
		no := uniq("GF-")
		_, err := a.PushOrder(ctx, p, f.kfs1(no, 37600), nil)
		noErr(t, err)
		return no
	}
	no := push()
	_, err := a.SandboxStoreAction(ctx, p, app.PushRef{No: no}, "accept", "")
	wantCode(t, err, "NOT_FOUND")

	sandbox(t)
	before := lastCallback(callbacksOf(t, p.ID, 0))
	r, err := a.SandboxStoreAction(ctx, p, app.PushRef{No: no}, "accept", "")
	noErr(t, err)
	if r.Status != "accepted" {
		t.Fatalf("accepted: %+v", r)
	}
	r, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: no}, "ready", "")
	noErr(t, err)
	if r.Status != "ready" || r.ReadyAt == nil {
		t.Fatalf("ready: %+v", r)
	}
	other := push()
	r, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: other}, "reject", "试一下拒单")
	noErr(t, err)
	if r.Status != "rejected" {
		t.Fatalf("rejected: %+v", r)
	}
	third := push()
	_, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: third}, "accept", "")
	noErr(t, err)
	r, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: third}, "cancel", "")
	noErr(t, err)
	if r.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", r)
	}
	got := cbTypes(callbacksOf(t, p.ID, before))
	for _, want := range []string{"order.accepted", "order.ready", "order.rejected", "order.cancelled_by_store"} {
		if !strings.Contains(got, want) {
			t.Fatalf("callbacks %q lack %s", got, want)
		}
	}
	// the store's record says who: the system, on the sandbox
	var by string
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_type FROM audit_logs WHERE order_id=$1 AND action='order.cancelled' ORDER BY id DESC LIMIT 1`,
		pushedOrder(t, r.OrderID)).Scan(&by))
	if by != "system" {
		t.Fatalf("cancelled by %q", by)
	}

	_, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: third}, "refund", "")
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: "GF-nope"}, "accept", "")
	wantCode(t, err, "ORDER_NOT_FOUND")
	_, err = a.SandboxStoreAction(ctx, p, app.PushRef{No: no}, "reject", string(make([]rune, 201)))
	wantCode(t, err, "VALIDATION")
}

// The sandbox runs with OTP_DEV_ECHO on, so that developers sign up with the
// code shown on the page; its platform administrator still types the
// authenticator's code: the sign-in shows none at the admin door there.
func TestSandboxAdminTwoStep(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	name := uniq("sbadm")
	const key = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	noErr(t, a.SetTwoStepSecret(ctx, name, key))
	in, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "code" || in.DevCode == "" {
		t.Fatalf("tests and demos show a code: %+v", in)
	}

	sandbox(t)
	in, err = a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "code" || in.DevCode != "" {
		t.Fatalf("the sandbox's admin door shows a code: %+v", in)
	}
	_, err = a.SignInCode(ctx, in.Ticket, "000000")
	if secret, _ := app.ParseTOTPSecret(key); app.TOTPCode(secret, time.Now()) != "000000" {
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	secret, err := app.ParseTOTPSecret(key)
	noErr(t, err)
	done, err := a.SignInCode(ctx, in.Ticket, app.TOTPCode(secret, time.Now()))
	noErr(t, err)
	if done.Token == "" || !done.User.IsPlatformAdmin {
		t.Fatalf("signed in: %+v", done)
	}
}
