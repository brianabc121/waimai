package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// docs/PERFORMANCE_DESIGN.md P15: the numbers in the back office's menu come
// in one answer, each person getting only those of the pages they may open.
func TestStoreBadges(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d/badges", f.branchID)
	const all = "?parts=chat,groups,checklists,requests,mine,comments,meetups,hires,yp"

	b := owner.want(200, "", "GET", base+all, nil)
	for _, p := range []string{"chat", "groups", "checklists", "requests", "mine", "comments", "meetups", "hires", "yp"} {
		if _, ok := b[p]; !ok {
			t.Errorf("the owner's %s is missing: %v", p, b)
		}
	}
	if len(b) != 9 {
		t.Errorf("the owner's: %v", b)
	}
	// only what was asked for, and an unknown name is no error
	if b = owner.want(200, "", "GET", base+"?parts=hires,nothing", nil); len(b) != 1 || b["hires"] != 0.0 {
		t.Errorf("one part: %v", b)
	}
	if b = owner.want(200, "", "GET", base, nil); len(b) != 0 {
		t.Errorf("nothing asked: %v", b)
	}

	// a customer writes and someone applies: the numbers follow
	cust := verifiedCustomer(t)
	cust.want(200, "", "GET", "/customer/session", nil)
	var cid int64
	if err := a.DB.QueryRow(ctx, `SELECT max(id) FROM customers`).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_threads (branch_id, customer_id, store_unread, last_at) VALUES ($1, $2, 3, now())`, f.branchID, cid); err != nil {
		t.Fatal(err)
	}
	list := desk.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/chats?unread=1", f.branchID), nil)
	chat := desk.want(200, "", "GET", base+all, nil)["chat"].(map[string]any)
	if chat["unread"] != 3.0 || chat["unread"] != list["unread"] || chat["support_unread"] != list["support_unread"] {
		t.Errorf("chats: %v, the messages page says %v", chat, list["unread"])
	}

	// the kitchen may not read chats, posts or applications: they are left out,
	// and their own checklists and requests still come
	b = kitchen.want(200, "", "GET", base+all, nil)
	for _, p := range []string{"chat", "groups", "checklists", "comments", "meetups", "hires", "yp"} {
		if v, ok := b[p]; ok {
			t.Errorf("the kitchen got %s: %v", p, v)
		}
	}
	if b["requests"] != 0.0 || b["mine"] == nil {
		t.Errorf("the kitchen's: %v", b)
	}

	// another store's people, and nobody signed in
	login(t, other.owner).want(404, "NOT_FOUND", "GET", base+all, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", base+all, nil)
}
