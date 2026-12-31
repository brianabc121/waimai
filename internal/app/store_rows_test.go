package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/IM_PERF_DESIGN.md LT8: the message desk reads the rows a hint names,
// by the customer or by the order. They are the rows of the whole list, with
// what puts them in their place there; one that is not on the list under
// the filter does not come back.
func TestStoreChatRowsByName(t *testing.T) {
	s, other := newStore(t, true), newStore(t, false)
	ctx, a := context.Background(), testApp
	var custs []int64
	orders := map[int64]int64{} // an order's customer
	for i := range 9 {
		cid, phone := customer(t)
		custs = append(custs, cid)
		for _, b := range []*store{s, other} {
			_, err := a.DB.Exec(ctx, `INSERT INTO chat_threads (customer_id, branch_id, last_kind, last_text, last_sender, last_at, msg_count)
				VALUES ($1, $2, 'text', '好的', 'customer', now(), 1)`, cid, b.branchID)
			noErr(t, err)
		}
		if i < 4 {
			o := s.placeFor(t, phone, "delivery", nil)
			_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cid)
			noErr(t, err)
			orders[o.ID] = cid
		}
	}
	ids := func(l []app.ChatThread) (out []int64) {
		for _, c := range l {
			out = append(out, c.CustomerID)
		}
		return out
	}
	shake := []string{
		`UPDATE chat_threads SET store_unread = floor(random()*3), last_sender = CASE WHEN random() < 0.5 THEN 'store' ELSE 'customer' END, last_at = now() - random() * interval '72 hours' WHERE branch_id=$1`,
		`UPDATE orders SET fulfillment_status = CASE WHEN random() < 0.5 THEN 'delivered' ELSE 'none' END WHERE branch_id=$1`,
		`DELETE FROM assist_cases WHERE branch_id=$1`,
		`INSERT INTO assist_cases (kind, thread_id, branch_id, customer_id, status, urgent) SELECT 'store', id, branch_id, customer_id, 'pending', random() < 0.5
			FROM chat_threads WHERE branch_id=$1 AND random() < 0.4`,
	}
	ranks := map[int]bool{}
	for turn := range 25 {
		for _, sql := range shake {
			_, err := a.DB.Exec(ctx, sql, s.branchID)
			noErr(t, err)
		}
		f := app.ChatFilter{Unread: turn%5 == 1, Active: turn%5 == 2, Need: turn%5 == 3}
		whole, unread, err := a.StoreChats(ctx, s.branchID, f)
		noErr(t, err)
		if !slices.IsSortedFunc(whole, func(x, y app.ChatThread) int {
			if x.Rank != y.Rank {
				return y.Rank - x.Rank
			}
			return y.LastAt.Compare(x.LastAt)
		}) {
			t.Fatalf("not in the order of rank and time: %s", toJSON(t, whole))
		}
		for _, c := range whole {
			ranks[c.Rank] = true
		}
		// two customers by name, and whoever two orders are of
		f.Customers = []int64{custs[turn%9], custs[(turn*2+5)%9]}
		asked := slices.Clone(f.Customers)
		for oid, cid := range orders {
			if len(f.OfOrders) < 2 {
				f.OfOrders, asked = append(f.OfOrders, oid), append(asked, cid)
			}
		}
		rows, n, err := a.StoreChats(ctx, s.branchID, f)
		noErr(t, err)
		if n != unread {
			t.Fatalf("%d unread beside the rows, %d beside the list", n, unread)
		}
		want := slices.DeleteFunc(whole, func(c app.ChatThread) bool { return !slices.Contains(asked, c.CustomerID) })
		if toJSON(t, rows) != toJSON(t, want) {
			t.Fatalf("turn %d %+v:\nthe rows %s\nof the list %s", turn, f, toJSON(t, rows), toJSON(t, want))
		}
	}
	for r := range 6 {
		if !ranks[r] {
			t.Errorf("no conversation of rank %d was seen: %v", r, ranks)
		}
	}
	// another store's order is nobody's here
	o := other.place(t, "delivery", []app.QuoteLineInput{{ItemID: other.water, Qty: 1}})
	_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, custs[0])
	noErr(t, err)
	rows, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{OfOrders: []int64{o.ID}})
	noErr(t, err)
	if len(rows) != 0 {
		t.Fatalf("another store's order: %v", ids(rows))
	}
}

// What happens in a store's conversations is told with the name of the one
// it was in, so that the store's other pages read nothing again.
func TestStoreHintsNamed(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	channelRules(t, nil)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h := newHomesCity(t)
	s := h.s
	owner := storeOwner(t, s)
	home, err := a.CreateStoreHouse(ctx, s.branchID, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	asker := h.lister(t)
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	hiring := hiringStore(t, newHirePlace(), uniq("city"))
	job, seeking := postJob(t, hiring, waiterJob()), seeker(t)

	heard := hintsHeard(t)
	check := func(what string, branch int64, want ...string) {
		t.Helper()
		var got []string
		for _, ev := range heard() {
			if ev.BranchID == branch && ev.Typing == nil && ev.Chat == nil && !slices.Contains(got, ev.Conv) {
				got = append(got, ev.Conv)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: the store was told of %q, want %q", what, got, want)
		}
	}
	mine := fmt.Sprintf("store:%d", cid)
	m, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "在吗？", ClientID: uniq("h")})
	noErr(t, err)
	check("a customer writes", s.branchID, mine)
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, 0, owner)
	noErr(t, err)
	check("the store reads", s.branchID, mine)
	noErr(t, a.SkipStoreChat(ctx, s.branchID, cid))
	check("no answer needed", s.branchID, mine)
	noErr(t, a.MarkStoreChat(ctx, s.branchID, cid, owner, true))
	check("marked unread", s.branchID, mine)
	noErr(t, a.ChatRecall(ctx, cIM, bIM, m.ClientMsgID))
	check("taken back", s.branchID, mine)

	chatText(t, "p_1", fmt.Sprintf("s_%d", s.branchID), "您好", fmt.Sprintf(`{"uid":%d}`, adminActor(t).ID))
	check("the platform writes", s.branchID, "support")
	_, err = a.ReadSupport(ctx, app.StoreParty(s.branchID), false, 0, owner)
	noErr(t, err)
	check("the store reads the platform's", s.branchID, "support")

	talk, err := a.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "周末能看吗？"})
	noErr(t, err)
	check("asked about a home", s.branchID, fmt.Sprintf("house:%d", talk.ID))
	noErr(t, a.MarkStoreDeal(ctx, s.branchID, talk.ID, owner, true))
	check("that one marked unread", s.branchID, fmt.Sprintf("house:%d", talk.ID))

	applied, err := a.Apply(ctx, seeking, job.ID, app.ApplyIn{PermitOK: true, Note: "周末都可以"}, uniq("k"))
	noErr(t, err)
	heard()
	_, err = a.SendDeal(ctx, app.DealParty{CustomerID: seeking}, applied.ThreadID, app.DealIn{Body: "几点上班？", ClientID: uniq("h")})
	noErr(t, err)
	check("an applicant writes", hiring.branchID, fmt.Sprintf("hiring:%d", applied.ID))
}
