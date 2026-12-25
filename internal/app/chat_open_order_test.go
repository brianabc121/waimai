package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// An order is under way in a conversation until the customer has it: from
// then on the store's list does not put them first for it, "进行中" leaves
// them out, and the customer's page keeps it over the messages for the 2
// hours done_at gives (docs/IM_UX_DESIGN.md §6.2). A new one counts again.
func TestChatOrderUnderWay(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, phone := customer(t)
	other, _ := customer(t)
	for i, c := range []int64{cid, other} {
		_, err := a.ChatSend(ctx, fmt.Sprintf("c_%d", c), fmt.Sprintf("b_%d", s.branchID), nil, app.ChatSendIn{Text: "在吗", ClientID: fmt.Sprintf("uw-%d", i)})
		noErr(t, err)
	}
	want := func(step string, order int64, active int, first int64) {
		t.Helper()
		all, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{})
		noErr(t, err)
		if len(all) != 2 || all[0].CustomerID != first {
			t.Fatalf("%s: %d conversations, the first with %d, want %d", step, len(all), all[0].CustomerID, first)
		}
		for _, c := range all {
			var id int64
			if c.Order != nil {
				id = c.Order.ID
			}
			if c.CustomerID == cid && id != order || c.CustomerID == other && id != 0 {
				t.Fatalf("%s: the list says order %d of %d is under way, want %d", step, id, c.CustomerID, order)
			}
		}
		open, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{Active: true})
		noErr(t, err)
		admin, err := a.AdminChats(ctx, app.ChatFilter{BranchID: s.branchID})
		noErr(t, err)
		if len(open) != active || admin.Total != 2 || len(admin.Chats) != 2 {
			t.Fatalf("%s: %d under way, want %d; the platform sees %d of %d", step, len(open), active, len(admin.Chats), admin.Total)
		}
		mine, err := a.CustomerChats(ctx, cid)
		noErr(t, err)
		card, err := a.CustomerCardOf(ctx, s.branchID, cid, app.CardFrom{From: "chat"}, "zh")
		noErr(t, err)
		if len(mine) != 1 || (mine[0].Order != nil) != (order != 0) || card.Store.Going != active {
			t.Fatalf("%s: the customer's list %s, the card counts %d", step, toJSON(t, mine), card.Store.Going)
		}
	}
	// the other wrote last, so is first while nothing is under way
	want("no order", 0, 0, other)
	o := s.placeFor(t, phone, "delivery", nil)
	want("placed", o.ID, 1, cid)
	deliver(t, s, o)
	want("delivered", 0, 0, other)
	page, err := a.CustomerChat(ctx, cid, s.slug)
	noErr(t, err)
	if len(page.Orders) != 1 || page.Orders[0].Open || page.Orders[0].DoneAt == nil {
		t.Fatalf("the customer's page: %s", toJSON(t, page.Orders))
	}
	next := s.placeFor(t, phone, "delivery", nil)
	want("ordered again", next.ID, 1, cid)
}
