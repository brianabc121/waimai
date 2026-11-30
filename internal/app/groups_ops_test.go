package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Running the groups (docs/CUSTOMER_GROUP_DESIGN.md §9.6, §12.5, §16): the
// group code under the receipt, the opening guide's step, members against the
// others ordering again, and joining gifts taken by many new accounts at once.

func TestGroupReceiptCode(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	guide := func() bool {
		o, err := a.Onboarding(ctx, s.branchID, owner.ID)
		noErr(t, err)
		for _, st := range o.More {
			if st.Key == "group" {
				return st.Done
			}
		}
		t.Fatalf("no group step: %+v", o.More)
		return false
	}
	empty := func(why string) {
		t.Helper()
		r, err := a.GroupReceipt(ctx, s.branchID, 0)
		noErr(t, err)
		if r.Code != "" || r.Gift != nil {
			t.Fatalf("%s: %+v", why, r)
		}
	}

	// no group yet: the guide's step is open, and nothing is printed even when on
	if guide() {
		t.Fatal("the group step done with no group")
	}
	noErr(t, a.SetGroupReceipt(ctx, s.branchID, owner, 0, true))
	empty("no group")
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7}))
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	if !guide() {
		t.Fatal("the group step not done with a group")
	}
	r, err := a.GroupReceipt(ctx, s.branchID, 0)
	noErr(t, err)
	if r.Code != brand || r.Brand == "" || r.Gift == nil || r.Gift.Value != 500 {
		t.Fatalf("the receipt's code: %+v", r)
	}
	desk, err := a.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	if !desk.ReceiptQR[desk.Groups[0].BrandID] {
		t.Fatalf("the desk's switch: %+v", desk.ReceiptQR)
	}

	// turned off: nothing; the group closed: nothing
	noErr(t, a.SetGroupReceipt(ctx, s.branchID, owner, 0, false))
	empty("off")
	noErr(t, a.SetGroupReceipt(ctx, s.branchID, owner, 0, true))
	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET status='dissolved' WHERE id=$1`, id)
	noErr(t, err)
	empty("closed")
}

// Members against the others: of who ordered in the days, who ordered again
// within 30 days of their first order (§9.6).
func TestGroupRepurchase(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})

	ann, annPhone := customer(t) // a member, orders twice
	joinGroup(t, ann, brand)
	bob, bobPhone := customer(t) // a member, orders once
	joinGroup(t, bob, brand)
	_, cyPhone := customer(t)  // not a member, orders twice
	_, dePhone := customer(t)  // not a member, orders once
	ed, edPhone := customer(t) // ordered before joining: counted as not a member
	for _, p := range []string{annPhone, annPhone, bobPhone, cyPhone, cyPhone, dePhone, edPhone} {
		s.placeWith(t, p)
	}
	joinGroup(t, ed, brand)

	st, err := a.GroupStatsOf(ctx, s.branchID, owner, app.GroupStatsIn{GroupID: id})
	noErr(t, err)
	if r := st.Repurchase; r.Members != 2 || r.MembersAgain != 1 || r.Others != 3 || r.OthersAgain != 1 {
		t.Fatalf("repurchase: %+v", r)
	}
}

// Joining gifts to new accounts from one network in an hour, or one browser
// in a day, are listed for the platform; an old account is not counted and
// nothing is done by itself (§12.5).
func TestGroupGiftAlerts(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	noErr(t, a.SaveGroupGift(ctx, s.branchID, owner, app.GroupGiftIn{On: true, Kind: "store_free", Value: 500, ValidDays: 7}))
	_, brand, _ := newGroup(t, s, owner, app.GroupIn{})

	// a network of its own, so earlier runs on the same database are not counted
	n := time.Now().UnixNano()/1000 + seq.Add(1)
	prefix := fmt.Sprintf("%d.%d.%d.", 11+n%180, (n/180)%250, (n/45000)%250)
	device := fmt.Sprintf("%x-%d", n, seq.Add(1)) // a browser's random mark
	var gifts []int64
	join := func(ip, dev string, old bool) int64 {
		t.Helper()
		c, _ := customer(t)
		if old {
			_, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, c)
			noErr(t, err)
		}
		out, err := a.JoinGroup(ctx, c, app.GroupJoinIn{Code: brand, IP: ip, Device: dev})
		noErr(t, err)
		if out.Gift == nil {
			t.Fatalf("no gift for %d", c)
		}
		gifts = append(gifts, c)
		return c
	}
	// four new accounts and an old one from one network, two of them from one browser
	for i := range 4 {
		dev := ""
		if i < 2 {
			dev = device
		}
		join(fmt.Sprintf("%s%d", prefix, 10+i), dev, false)
	}
	join(prefix+"99", "", true)
	// all within one hour, whatever the clock says now
	place := func() {
		_, err := a.DB.Exec(ctx, `UPDATE chat_group_gifts SET at = date_trunc('hour', now()) - interval '30 minutes' WHERE customer_id = ANY($1)`, gifts)
		noErr(t, err)
	}
	place()
	var net string
	noErr(t, a.DB.QueryRow(ctx, `SELECT net FROM chat_group_gifts WHERE customer_id=$1`, gifts[0]).Scan(&net))
	if net != prefix+"0/24" {
		t.Fatalf("the network kept: %q", net)
	}
	find := func(kind, key string) *app.GiftAlert {
		t.Helper()
		all, err := a.GroupGiftAlerts(ctx, 1)
		noErr(t, err)
		for i := range all {
			if all[i].Kind == kind && all[i].Key == key {
				return &all[i]
			}
		}
		return nil
	}
	shortDevice := string([]rune(device)[:8]) + "…"
	if al := find("net", net); al != nil {
		t.Fatalf("four new accounts are not a burst: %+v", al)
	}
	if al := find("device", shortDevice); al != nil {
		t.Fatalf("two from one browser are not a burst: %+v", al)
	}

	// the fifth new account on the network, the third on the browser
	fifth := join(prefix+"200", device, false)
	place()
	al := find("net", net)
	if al == nil || al.Gifts != 5 || len(al.Accounts) != 5 || len(al.Groups) != 1 || len(al.Stores) != 1 ||
		al.Accounts[0].Phone[0] != '*' || len(al.Accounts[0].Phone) != 5 || !slices.ContainsFunc(al.Accounts, func(x app.GiftAlertAccount) bool { return x.ID == fifth }) {
		t.Fatalf("the network's burst: %+v", al)
	}
	if slices.ContainsFunc(al.Accounts, func(x app.GiftAlertAccount) bool { return x.ID == gifts[4] }) {
		t.Fatalf("the old account counted: %+v", al.Accounts)
	}
	if d := find("device", shortDevice); d == nil || d.Gifts != 3 {
		t.Fatalf("the browser's burst: %+v", d)
	}
	// nothing was taken back: the coupons are still there
	var unused int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE customer_id = ANY($1) AND status = 'unused'`, gifts).Scan(&unused))
	if unused != len(gifts) {
		t.Fatalf("gifts taken back: %d of %d", unused, len(gifts))
	}
}
