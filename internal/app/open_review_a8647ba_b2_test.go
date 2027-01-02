package app_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, second batch: permissions and privacy
// (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 2 批”). Each of these
// failed before the fix.

// ownerAt makes a person the owner of these stores (and no boss of the
// merchant): a manager first, then owner wherever named.
func ownerAt(t *testing.T, stores ...int64) (string, *app.User) {
	t.Helper()
	ctx := context.Background()
	name := uniq("own")
	id, err := testApp.CreateStaff(ctx, stores[0], app.NewUser{Username: name, Password: "password1", DisplayName: name, Role: "manager"})
	noErr(t, err)
	for _, b := range stores {
		_, err := testApp.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'owner')
			ON CONFLICT (user_id, branch_id) DO UPDATE SET role = 'owner'`, id, b)
		noErr(t, err)
	}
	u := ownerUser(t, name)
	u.TwoStep = true
	return name, u
}

// A-6, A-10: an expired key changed works again only within the 20, and a
// key's account name carries nothing of the key.
func TestReviewA8647bExpiredKeyCounts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	in := func() app.OpenKeyInput {
		return app.OpenKeyInput{Name: uniq("k"), BranchIDs: []int64{s.branchID}, Perms: []string{"order.view"}, Password: "password1"}
	}
	keys := []*app.OpenKey{}
	for range app.OpenKeyMax {
		k, token, err := a.CreateOpenKey(ctx, u, s.branchID, in())
		noErr(t, err)
		keys = append(keys, k)
		// A-10: "api-" and 16 random hex, none of the key's own letters
		var name string
		noErr(t, a.DB.QueryRow(ctx, `SELECT username FROM users WHERE id=$1`, k.UserID).Scan(&name))
		if !regexp.MustCompile(`^api-[0-9a-f]{16}$`).MatchString(name) || strings.Contains(name, strings.ToLower(token[len(token)-6:])) {
			t.Fatalf("the key's account %q of %s…", name, token[:10])
		}
	}
	// five run out; five new ones fill the 20 again
	expired := keys[:5]
	for _, k := range expired {
		_, err := a.DB.Exec(ctx, `UPDATE api_keys SET expires_at = now() - interval '1 minute' WHERE id=$1`, k.ID)
		noErr(t, err)
	}
	for range 5 {
		_, _, err := a.CreateOpenKey(ctx, u, s.branchID, in())
		noErr(t, err)
	}
	_, _, err := a.CreateOpenKey(ctx, u, s.branchID, in())
	wantCode(t, err, "KEY_LIMIT")
	// an expired one given a new date (none: a year) would be the 21st
	_, err = a.UpdateOpenKey(ctx, u, s.branchID, expired[0].ID, in())
	wantCode(t, err, "KEY_LIMIT")
	var working int
	count := func() int {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE merchant_id=(SELECT merchant_id FROM branches WHERE id=$1)
			AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())`, s.branchID).Scan(&working))
		return working
	}
	if n := count(); n != app.OpenKeyMax {
		t.Fatalf("working keys %d, want %d", n, app.OpenKeyMax)
	}
	// a working one changes as ever
	_, err = a.UpdateOpenKey(ctx, u, s.branchID, keys[10].ID, in())
	noErr(t, err)
	// one revoked: room for one
	noErr(t, a.RevokeOpenKey(ctx, u, s.branchID, keys[10].ID, "换了", "password1"))
	_, err = a.UpdateOpenKey(ctx, u, s.branchID, expired[0].ID, in())
	noErr(t, err)
	if n := count(); n != app.OpenKeyMax {
		t.Fatalf("working keys %d after the change, want %d", n, app.OpenKeyMax)
	}
}

// A-7: a key for every store reaches the stores the person who set it
// owns, the ones opened later too, not a store someone else owns.
func TestReviewA8647bAllStoresKeyFollowsItsSetter(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	mid, _ := merchantOf(t, s.branchID)
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "BGC", Slug: uniq("b2")})
	noErr(t, err)
	openAPIOn(t, s.branchID)
	// C owns both stores, and is not the merchant's boss
	_, c := ownerAt(t, s.branchID, b2)
	k, _, err := a.CreateOpenKey(ctx, c, s.branchID, app.OpenKeyInput{Name: uniq("全部"), AllBranches: true,
		Perms: []string{"order.view"}, PII: true, Password: "password1"})
	noErr(t, err)
	stores := func() []int64 {
		t.Helper()
		caller, err := a.OpenCallerByKeyID(ctx, k.ID)
		noErr(t, err)
		out := []int64{}
		for _, r := range caller.User.Roles {
			out = append(out, r.BranchID)
		}
		return out
	}
	if got := stores(); !slices.Equal(got, []int64{s.branchID, b2}) {
		t.Fatalf("C's key reaches %v", got)
	}
	// a third store opens; the boss owns it, C does not
	b3, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b3")})
	noErr(t, err)
	openAPIOn(t, b3)
	if got := stores(); !slices.Equal(got, []int64{s.branchID, b2}) {
		t.Fatalf("C's key after a store C does not own opened: %v, want the two C owns", got)
	}
	// C still manages it (it reaches only C's stores); B, owner of the new
	// store only, does not see it
	l, err := a.OpenKeys(ctx, c, s.branchID)
	noErr(t, err)
	if i := slices.IndexFunc(l, func(x *app.OpenKey) bool { return x.ID == k.ID }); i < 0 || !l[i].CanManage ||
		!slices.Equal(l[i].Reach, []int64{s.branchID, b2}) {
		t.Fatalf("C's list: %+v", l)
	}
	_, bUser := ownerAt(t, b3)
	l, err = a.OpenKeys(ctx, bUser, b3)
	noErr(t, err)
	if slices.ContainsFunc(l, func(x *app.OpenKey) bool { return x.ID == k.ID }) {
		t.Fatal("the new store's owner sees a key that does not reach the store")
	}
	// C made owner of the third store: the key reaches it too
	_, err = a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'owner')`, c.ID, b3)
	noErr(t, err)
	if got := stores(); !slices.Equal(got, []int64{s.branchID, b2, b3}) {
		t.Fatalf("C's key after C owns the third store: %v", got)
	}
	// the boss's key for every store reaches every store, those opened later too
	boss := ownerUser(t, s.ownerName)
	boss.TwoStep = true
	bk, _, err := a.CreateOpenKey(ctx, boss, s.branchID, app.OpenKeyInput{Name: uniq("老板"), AllBranches: true,
		Perms: []string{"order.view"}, Password: "password1"})
	noErr(t, err)
	b4, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "Alabang", Slug: uniq("b4")})
	noErr(t, err)
	openAPIOn(t, b4)
	caller, err := a.OpenCallerByKeyID(ctx, bk.ID)
	noErr(t, err)
	if n := len(caller.User.Roles); n != 4 || caller.User.Roles[3].BranchID != b4 {
		t.Fatalf("the boss's key reaches %d stores", n)
	}
}

// F-3: on the sandbox, on the internet with OTP_DEV_ECHO on, only a new
// store's code is shown: not a new password's, a customer's or the second
// step of signing in, which would let anyone who knows a number in.
func TestReviewA8647bSandboxShowsOnlyTheSignupCode(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	if !a.OTPDevEcho {
		t.Skip("the tests run with OTP_DEV_ECHO")
	}
	s := newStore(t, false)
	const key = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	noErr(t, a.SetTwoStepSecret(ctx, s.ownerName, key))
	phone := func() string { return fmt.Sprintf("+6391%08d", time.Now().UnixNano()%1e8) }
	ownerPhone := func() string {
		p := phone()
		_, err := a.DB.Exec(ctx, `UPDATE users SET phone=$2, phone_verified_at=now() WHERE username=$1`, s.ownerName, p)
		noErr(t, err)
		return p
	}
	codes := func() (signup, customer, reset, second string) {
		t.Helper()
		var err error
		signup, err = a.SignupOTP(ctx, signupPhone(), "", "")
		noErr(t, err)
		customer, err = a.RequestOTP(ctx, phone(), "")
		noErr(t, err)
		reset, err = a.PasswordResetOTP(ctx, ownerPhone(), "")
		noErr(t, err)
		in, err := a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
		noErr(t, err)
		if in.Step != "code" {
			t.Fatalf("signing in: %+v", in)
		}
		return signup, customer, reset, in.DevCode
	}
	// tests and demos: every code shown
	if su, cu, re, se := codes(); su == "" || cu == "" || re == "" || se == "" {
		t.Fatalf("demo codes: %q %q %q %q", su, cu, re, se)
	}
	sandbox(t)
	su, cu, re, se := codes()
	if su == "" || cu != "" || re != "" || se != "" {
		t.Fatalf("the sandbox shows signup %q, customer %q, new password %q, second step %q", su, cu, re, se)
	}
}
