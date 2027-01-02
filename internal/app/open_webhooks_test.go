package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestOpenEventTriggers: what the database writes for the events of §6.8,
// in the transaction of the change, once the merchant listens (a key or an
// address); handed out to the addresses that want them, a fair share of
// each taken at a time.
func TestOpenEventTriggers(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	openAPIOn(t, s.branchID)
	events := func() []string {
		t.Helper()
		rows, err := a.DB.Query(ctx, `SELECT type FROM open_events WHERE branch_id=$1 ORDER BY id`, s.branchID)
		noErr(t, err)
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var typ string
			noErr(t, rows.Scan(&typ))
			out = append(out, typ)
		}
		return out
	}

	// nobody listens yet: nothing is written
	s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	if l := events(); len(l) != 0 {
		t.Fatalf("written for nobody: %v", l)
	}

	var mid, owner int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.merchant_id, u.id FROM branches b, users u WHERE b.id=$1 AND u.username=$2`,
		s.branchID, s.ownerName).Scan(&mid, &owner))
	var wid int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO webhook_endpoints (merchant_id, url, secret, secret_last4, types, all_branches, created_by)
		VALUES ($1, 'https://example.com/h', '\x00', 'abcd', '{order.created,review.created}', true, $2) RETURNING id`, mid, owner).Scan(&wid))

	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	o, err := a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o2 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	o2, err = a.Accept(ctx, o2.ID, 0, s.staff)
	noErr(t, err)
	_, err = a.StaffCancel(ctx, o2.ID, o2.Version, "out of tea", s.staff)
	noErr(t, err)
	sold := true
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{SoldOut: &sold}, s.staff))
	sold = false
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{SoldOut: &sold}, s.staff))
	m, err := a.NewMember(ctx, s.branchID, 0, 0)
	noErr(t, err)
	_, err = a.SaveMember(ctx, s.branchID, 0, 0, app.MemberInput{No: m.No, Phone: "+639171234567", Name: "Ann", Source: "wechat", AddressLine: "1 Main St"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, s.branchID)
	noErr(t, err)
	tid, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "T1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tid, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.ReleaseTable(ctx, bill.SessionID, s.staff)
	noErr(t, err)
	var doc int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status, posted_at) VALUES ($1, 'receive', 1, 'posted', now())
		RETURNING id`, s.branchID).Scan(&doc))
	_, err = a.DB.Exec(ctx, `INSERT INTO stock_alerts (branch_id, kind, ref, day) VALUES ($1, 'low', '424242', current_date),
		($1, 'refill', '424243', current_date)`, s.branchID)
	noErr(t, err)
	var review int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, comment, display_name)
		VALUES ($1, $2, 5, 5, 4, 'good', 'A***') RETURNING id`, s.branchID, o.ID).Scan(&review))

	got := events()
	for _, want := range []string{"order.created", "order.status_changed", "order.cancelled", "item.sold_out", "item.back_in_stock",
		"member.created", "member.updated", "store.status_changed", "table.opened", "table.closed", "stock.doc_posted", "stock.low",
		"review.created"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %s in %v", want, got)
		}
	}
	n := 0
	for _, typ := range got {
		if !slices.Contains(app.WebhookTypes, typ) {
			t.Errorf("%s is not an event type", typ)
		}
		if typ == "order.created" {
			n++
		}
	}
	// two pickups and the table's own order
	if n != 3 {
		t.Fatalf("order.created %d", n)
	}

	// the brief objects
	r, _, err := a.OpenBrief(ctx, "review", review, s.branchID)
	noErr(t, err)
	if r["order_id"] != o.OrderNo || r["rating"] != 5 || r["comment"] != "good" { // the order by its number
		t.Fatalf("review %v", r)
	}
	d, _, err := a.OpenBrief(ctx, "stock_doc", doc, s.branchID)
	noErr(t, err)
	if d["kind"] != "receive" || d["posted_at"] == nil {
		t.Fatalf("stock doc %v", d)
	}
	if gone, _, err := a.OpenBrief(ctx, "stock_item", 424242, s.branchID); err != nil || gone != nil {
		t.Fatalf("a stock item not there: %v %v", gone, err)
	}

	// handed out: the address gets the three orders and the review, nothing else
	for {
		k, err := a.FanOutEvents(ctx)
		noErr(t, err)
		if k == 0 {
			break
		}
	}
	var deliveries int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM webhook_deliveries WHERE endpoint_id=$1`, wid).Scan(&deliveries))
	if deliveries != 4 {
		t.Fatalf("deliveries %d", deliveries)
	}
	// one at a time of this address
	took, err := a.ClaimDeliveries(ctx, 100, 1)
	noErr(t, err)
	mine := []int64{}
	others := []int64{}
	for _, dd := range took {
		if dd.EndpointID == wid {
			mine = append(mine, dd.ID)
		} else {
			others = append(others, dd.ID)
		}
	}
	noErr(t, a.ReleaseDeliveries(ctx, others))
	if len(mine) != 1 {
		t.Fatalf("taken of one address: %d", len(mine))
	}
	// taken: not taken again until handed back
	again, err := a.ClaimDeliveries(ctx, 100, 5)
	noErr(t, err)
	for _, dd := range again {
		if dd.ID == mine[0] {
			t.Fatal("taken twice")
		}
	}
	ids := []int64{}
	for _, dd := range again {
		ids = append(ids, dd.ID)
	}
	noErr(t, a.ReleaseDeliveries(ctx, append(ids, mine...)))
	_, err = a.DB.Exec(ctx, `UPDATE webhook_endpoints SET deleted_at=now() WHERE id=$1`, wid)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE webhook_deliveries SET status='failed' WHERE endpoint_id=$1`, wid)
	noErr(t, err)
}
