package httpapi_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// Review 2e50bcc H02, N1 and M05: one who works on some brands only.
//   - With OpenIM, where the whole store shares one account that sees every
//     conversation, they cannot sign in to it (H02); when the owner limits
//     them, the shared account is signed out, so a page they had open stops (N1).
//   - With this system as the engine, the store's live stream tells them of
//     the conversations of their brands only, and tells nothing of messages to
//     one who may not read messages at all (M05).
func TestReviewChatKeepsToBrands(t *testing.T) {
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	keepIntegrations(t)
	b := fmt.Sprint(f.branchID)
	owner, desk, kitchen, admin := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen), adminClient(t)
	cust := verifiedCustomer(t)
	cIM := fmt.Sprintf("c_%v", cust.want(200, "", "GET", "/customer/me", nil)["id"])

	code := fmt.Sprintf("RV%05d", time.Now().UnixNano()/1000%100000)
	br := owner.want(200, "", "POST", "/merchant/branches/"+b+"/brands", map[string]any{"name": "好吃党", "code": code, "delivery": true})
	var deskID string
	for _, s := range owner.want(200, "", "GET", "/merchant/branches/"+b+"/staff", nil)["staff"].([]any) {
		if m := s.(map[string]any); m["username"] == f.cashier {
			deskID = fmt.Sprint(m["id"])
		}
	}

	// OpenIM: a cashier of every brand signs in to the store's account
	desk.want(200, "", "POST", "/merchant/branches/"+b+"/chats/login", nil)
	im.out = nil
	owner.want(200, "", "PUT", "/merchant/branches/"+b+"/staff/"+deskID+"/brands", map[string]any{"brand_ids": []any{br["id"]}})
	if !slices.Contains(im.out, "b_"+b) {
		t.Fatalf("limiting a cashier to a brand did not sign the store's account out: %v", im.out)
	}
	desk.want(403, "CHAT_BRANDS_OPENIM", "POST", "/merchant/branches/"+b+"/chats/login", nil)
	owner.want(200, "", "POST", "/merchant/branches/"+b+"/chats/login", nil)

	// this system: they sign in, and hear of their own brand only
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": "own"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": ""}})
	})
	desk.want(200, "", "POST", "/merchant/branches/"+b+"/chats/login", nil)
	ownerS := stream(t, owner, "/merchant/branches/"+b+"/events")
	deskS := stream(t, desk, "/merchant/branches/"+b+"/events")
	kitchenS := stream(t, kitchen, "/merchant/branches/"+b+"/events")
	time.Sleep(300 * time.Millisecond)

	// a customer writes to the store's main brand
	cust.want(200, "", "POST", "/customer/im/b_"+b+"/messages", map[string]any{"text": "在吗", "client_id": "rv1"})
	if h := heard(ownerS, 3*time.Second); h == nil || h["p"] != cIM {
		t.Fatalf("the owner heard %v", h)
	}
	if h := heard(deskS, 500*time.Millisecond); h != nil {
		t.Fatalf("a cashier of another brand heard %v", h)
	}
	if h := heard(kitchenS, 500*time.Millisecond); h != nil {
		t.Fatalf("the kitchen heard %v", h)
	}
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/typing", nil)
	if got := typed(ownerS, 3*time.Second); got == nil {
		t.Fatal("the owner did not hear the customer typing")
	}
	if got := typed(deskS, 500*time.Millisecond); got != nil {
		t.Fatalf("a cashier of another brand heard typing: %v", got)
	}
	if got := typed(kitchenS, 500*time.Millisecond); got != nil {
		t.Fatalf("the kitchen heard typing: %v", got)
	}

	// the conversation moves to the cashier's brand: now they hear it
	if _, err := a.DB.Exec(t.Context(), `UPDATE chat_threads SET brand_id=$3 WHERE branch_id=$1 AND customer_id=$2`,
		f.branchID, cust.want(200, "", "GET", "/customer/me", nil)["id"], br["id"]); err != nil {
		t.Fatal(err)
	}
	cust.want(200, "", "POST", "/customer/im/b_"+b+"/messages", map[string]any{"text": "还在吗", "client_id": "rv2"})
	if h := heard(deskS, 3*time.Second); h == nil || h["p"] != cIM {
		t.Fatalf("the cashier of the brand heard %v", h)
	}
	if h := heard(ownerS, 3*time.Second); h == nil {
		t.Fatal("the owner did not hear it")
	}
}
