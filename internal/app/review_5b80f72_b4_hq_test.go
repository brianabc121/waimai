package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4: the head office's roles.

// B10-1: finance kept to one group of stores is not given every store by
// deleting the group: the group stays until finance has another one, or is
// given every store in so many words.
func TestGroupOfKeptFinanceIsNotDeleted(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	g1, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("马尼拉区"), Branches: []int64{c.branchID}})
	noErr(t, err)
	g2, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("宿务区"), Branches: []int64{c.b2}})
	noErr(t, err)
	name := uniq("f")
	fin, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Fe", Role: "cashier"})
	noErr(t, err)
	reach := func() []int64 {
		t.Helper()
		u := c.login(t, name)
		if len(u.HQ) != 1 {
			t.Fatalf("finance's head office role: %+v", u.HQ)
		}
		if s := c.scope(t, u); !slices.Equal(s.Branches, u.HQ[0].Branches) {
			t.Fatalf("scope %v, role %v", s.Branches, u.HQ[0].Branches)
		}
		return u.HQ[0].Branches
	}
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: fin, Role: app.HQFinance, GroupIDs: []int64{g1}})
	noErr(t, err)
	if got := reach(); !slices.Equal(got, []int64{c.branchID}) {
		t.Fatalf("finance of one group reaches %v", got)
	}
	wantCode(t, a.DeleteStoreGroup(ctx, boss, g1), "GROUP_IN_USE")
	if got := reach(); !slices.Equal(got, []int64{c.branchID}) {
		t.Fatalf("after the refused delete finance reaches %v, want its one store", got)
	}
	// with a second group the first can go, and finance keeps the second
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: fin, Role: app.HQFinance, GroupIDs: []int64{g1, g2}})
	noErr(t, err)
	noErr(t, a.DeleteStoreGroup(ctx, boss, g1))
	if got := reach(); !slices.Equal(got, []int64{c.b2}) {
		t.Fatalf("finance of two groups, one deleted, reaches %v, want the other group's store", got)
	}
	// finance of every store (no groups) is in nobody's way
	wantCode(t, a.DeleteStoreGroup(ctx, boss, g2), "GROUP_IN_USE")
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: fin, Role: app.HQFinance})
	noErr(t, err)
	noErr(t, a.DeleteStoreGroup(ctx, boss, g2))
	if got := reach(); !slices.Equal(got, []int64{c.branchID, c.b2}) {
		t.Fatalf("finance of every store reaches %v", got)
	}
}

// B10-5: the brands a store kept a person to are the limit of the role they
// had there. Made the boss or an area manager, they work on every brand of
// the store; when the head office role ends, the limit holds again. A store
// that makes someone an owner takes the limit away for good.
func TestHeadOfficeRoleIsNotKeptToBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	var main int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, c.branchID).Scan(&main))
	other := main + 1_000_000 // any other brand of the store
	name := uniq("c")
	mia, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Mia", Role: "cashier"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET brand_ids=$3 WHERE user_id=$1 AND branch_id=$2`, mia, c.branchID, []int64{main})
	noErr(t, err)
	kept := func(step string, want bool) {
		t.Helper()
		u := c.login(t, name)
		if got := !u.MayUseBrand(c.branchID, other); got != want || (u.BrandsOf(c.branchID) != nil) != want {
			t.Fatalf("%s: kept to her brand %v (brands %v), want %v", step, got, u.BrandsOf(c.branchID), want)
		}
		list, err := a.ListStaff(ctx, c.branchID)
		noErr(t, err)
		for _, m := range list {
			if m.ID == mia && (len(m.BrandIDs) > 0) != want {
				t.Fatalf("%s: the staff page shows her brands as %v", step, m.BrandIDs)
			}
		}
	}
	kept("a cashier of one brand", true)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: mia, Role: app.HQBoss})
	noErr(t, err)
	if r, via, _ := roleRow(t, mia, c.branchID); r != "owner" || via != "boss" {
		t.Fatalf("made the boss: %s via %s", r, via)
	}
	kept("made the boss", false)
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("区"), Branches: []int64{c.branchID}})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: mia, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	kept("an area manager", false)
	noErr(t, a.DeleteHQRole(ctx, boss, mia))
	if r, via, _ := roleRow(t, mia, c.branchID); r != "cashier" || via != "" {
		t.Fatalf("the head office role taken away: %s via %s", r, via)
	}
	kept("a cashier again", true)

	// a store of its own makes a cashier of one brand an owner
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("o"), Password: "password1", DisplayName: "O", Role: "cashier"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET brand_ids = ARRAY(SELECT id FROM brands WHERE branch_id=$2 AND is_main)
		WHERE user_id=$1 AND branch_id=$2`, id, s.branchID)
	noErr(t, err)
	noErr(t, a.UpdateStaff(ctx, s.branchID, id, app.StaffPatch{Role: str("owner")}, owner))
	var left []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT brand_ids FROM user_branch_roles WHERE user_id=$1 AND branch_id=$2`, id, s.branchID).Scan(&left))
	if left != nil {
		t.Fatalf("made an owner, the row still keeps them to brands %v", left)
	}
}

// B10-9: the head office's people as an area manager reads them: who and
// what role, not their user names, phones and ticks. Their own line, and
// everything to whoever reaches every store.
func TestHQRolesListForAnAreaManager(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	_, err := a.DB.Exec(ctx, `UPDATE users SET phone='+639170000001' WHERE id=$1`, c.boss.ID)
	noErr(t, err)
	g, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("区"), Branches: []int64{c.branchID}})
	noErr(t, err)
	areaName, adminName := uniq("am"), uniq("ad")
	area, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	admin, err := a.CreateStaff(ctx, c.branchID, app.NewUser{Username: adminName, Password: "password1", DisplayName: "Admin", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{g}})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: admin, Role: app.HQAdmin, Perms: []string{app.PermHQStores, app.PermHQStaff}})
	noErr(t, err)
	people := func(s *app.HQScope) map[int64]app.HQPerson {
		t.Helper()
		out, err := a.ListHQRoles(ctx, s)
		noErr(t, err)
		m := map[int64]app.HQPerson{}
		for _, p := range out.People {
			m[p.UserID] = p
		}
		if len(m) != 3 {
			t.Fatalf("the head office's people: %+v", out.People)
		}
		return m
	}
	all := people(boss)
	if all[c.boss.ID].Phone == "" || all[admin].Username != adminName || len(all[admin].Perms) == 0 || all[area].Username != areaName {
		t.Fatalf("the boss reads everything: %+v", all)
	}
	for who, s := range map[string]*app.HQScope{"the administrator": c.scope(t, c.login(t, adminName))} {
		if got := people(s); got[c.boss.ID].Phone == "" || got[area].Username == "" {
			t.Fatalf("%s reaches every store and reads everything: %+v", who, got)
		}
	}
	got := people(c.scope(t, c.login(t, areaName)))
	for id, p := range got {
		if p.DisplayName == "" || p.Role == "" {
			t.Fatalf("an area manager reads who has what role: %+v", p)
		}
		if id == area {
			if p.Username != areaName {
				t.Fatalf("their own line: %+v", p)
			}
			continue
		}
		if p.Username != "" || p.Phone != "" || len(p.Perms) != 0 {
			t.Fatalf("an area manager reads the user name, phone or ticks of %s: %+v", p.DisplayName, p)
		}
	}
}
