package app

import "testing"

// A key with head office work is the chain's boss's to change, even for
// someone who owns every store it reaches (docs/OPEN_API_DESIGN.md §5.2).
func TestCanManageHQKey(t *testing.T) {
	stores := []BranchRole{{BranchID: 1, MerchantID: 7, Role: "owner"}, {BranchID: 2, MerchantID: 7, Role: "owner"}}
	owner := &User{Roles: stores}
	boss := &User{Roles: stores, HQ: []HQRole{{MerchantID: 7, Role: HQBoss}}}
	admin := &User{Roles: stores, HQ: []HQRole{{MerchantID: 7, Role: HQAdmin}}}
	all := []int64{1, 2}
	plain := &OpenKey{MerchantID: 7, AllBranches: true}
	hq := &OpenKey{MerchantID: 7, AllBranches: true, HQPerms: []string{PermHQItems}}
	for _, c := range []struct {
		name string
		u    *User
		k    *OpenKey
		want bool
	}{
		{"the owner of every store, a key of the stores", owner, plain, true},
		{"the owner of every store, a head office key", owner, hq, false},
		{"the head office's administrator, a head office key", admin, hq, false},
		{"the boss, a head office key", boss, hq, true},
	} {
		if got := canManageKey(c.u, c.k, all); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
