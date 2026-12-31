package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// kitchenPage does what the kitchen's screen does (KitchenScreen.vue): it
// keeps the tickets it read, and at a hint reads just the orders named.
type kitchenPage struct {
	t      *testing.T
	branch int64
	conn   *pgxpool.Conn
	shown  []*app.Order
	marks  int
	part   int // steps that read a part only
}

func newKitchenPage(t *testing.T, branch int64) *kitchenPage {
	t.Helper()
	ctx := context.Background()
	conn, err := testApp.DB.Acquire(ctx)
	noErr(t, err)
	_, err = conn.Exec(ctx, `LISTEN `+app.NotifyChannel)
	noErr(t, err)
	t.Cleanup(func() { _, _ = conn.Exec(ctx, `UNLISTEN `+app.NotifyChannel); conn.Release() })
	p := &kitchenPage{t: t, branch: branch, conn: conn}
	p.shown, err = testApp.KitchenBoard(ctx, branch)
	noErr(t, err)
	return p
}

// after runs do, reads what the hints of it name, and fails unless the
// screen is then what the whole board says.
func (p *kitchenPage) after(step string, do func()) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	do()
	p.marks++
	mark := fmt.Sprintf(`{"fo":["kitchen-%d"]}`, p.marks)
	_, err := testApp.DB.Exec(ctx, `SELECT pg_notify($1, $2)`, app.NotifyChannel, mark)
	noErr(p.t, err)
	var ids []int64
	whole, told := false, false
	for {
		n, err := p.conn.Conn().WaitForNotification(ctx)
		noErr(p.t, err)
		if n.Payload == mark {
			break
		}
		var ev app.Event
		noErr(p.t, json.Unmarshal([]byte(n.Payload), &ev))
		if ev.BranchID != p.branch || ev.Typing != nil || ev.Chat != nil {
			continue
		}
		told = true
		if ev.OrderID == 0 {
			whole = true
		} else if !slices.Contains(ids, ev.OrderID) {
			ids = append(ids, ev.OrderID)
		}
	}
	all, err := testApp.KitchenBoard(ctx, p.branch)
	noErr(p.t, err)
	if !told {
		p.t.Fatalf("%s: the screen was told nothing", step)
	}
	if whole {
		p.shown = all
		return
	}
	got, err := testApp.KitchenBoard(ctx, p.branch, ids...)
	noErr(p.t, err)
	p.shown = mergeAsPage(p.shown, ids, got)
	p.part++
	a, _ := json.Marshal(p.shown)
	b, _ := json.Marshal(all)
	if string(a) != string(b) {
		p.t.Fatalf("%s: told of %v, the screen shows\n%s\nthe board is\n%s", step, ids, a, b)
	}
}

// mergeAsPage is web/src/orderMerge.ts.
func mergeAsPage(list []*app.Order, asked []int64, got []*app.Order) []*app.Order {
	out := []*app.Order{}
	for _, o := range list {
		if i := slices.IndexFunc(got, func(g *app.Order) bool { return g.ID == o.ID }); i >= 0 {
			out = append(out, got[i])
			got = slices.Delete(slices.Clone(got), i, i+1)
		} else if !slices.Contains(asked, o.ID) {
			out = append(out, o)
		}
	}
	for _, o := range got {
		i := slices.IndexFunc(out, func(x *app.Order) bool { return x.AcceptedAt.After(*o.AcceptedAt) })
		if i < 0 {
			i = len(out)
		}
		out = slices.Insert(out, i, o)
	}
	return out
}

// docs/MERCHANT_PERF_DESIGN.md SD14: a kitchen screen that reads only the
// tickets it was told of shows what one that reads everything shows, whatever
// happens to an order: made, rushed, added to, taken off, packed, sent back,
// its table moved, cancelled, given to a rider, gone.
func TestKitchenBoardByOrder(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	other := s.place(t, "delivery", s.cart()) // waits to be accepted: not on the board
	keep, err := a.Accept(ctx, s.place(t, "pickup", s.cart()).ID, 0, s.staff)
	noErr(t, err)
	p := newKitchenPage(t, s.branchID)
	if len(p.shown) != 1 || p.shown[0].ID != keep.ID {
		t.Fatalf("the board at first: %d orders", len(p.shown))
	}

	// a delivery from its acceptance to its leaving
	o := s.place(t, "delivery", s.cart())
	reload := func() { o, err = a.GetOrder(ctx, o.ID); noErr(t, err) }
	p.after("accepted", func() { _, err := a.Accept(ctx, o.ID, o.Version, s.staff); noErr(t, err) })
	reload()
	line := func(item int64) *app.OrderItem {
		for i := range o.Items {
			if o.Items[i].ItemID == item && o.Items[i].PrepStatus != "cancelled" {
				return &o.Items[i]
			}
		}
		t.Fatalf("no line of item %d", item)
		return nil
	}
	p.after("one started", func() { _, err := a.SetItemStatus(ctx, o.ID, line(s.chicken).ID, "start", s.staff); noErr(t, err) })
	p.after("added to", func() {
		_, err := staffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 2}}}, s.staff)
		noErr(t, err)
	})
	reload()
	p.after("all made", func() { _, err := a.ReadyAll(ctx, o.ID, 1, s.staff); noErr(t, err) })
	reload()
	if o.PackingStatus != "packed" {
		p.after("packed", func() { _, err := a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff); noErr(t, err) })
	}
	reload()
	p.after("unpacked", func() { _, err := a.Unpack(ctx, o.ID, o.Version, s.staff); noErr(t, err) })
	reload()
	p.after("sent back to be made", func() { _, err := a.BackToKitchen(ctx, o.ID, o.Version, s.staff); noErr(t, err) })
	p.after("made again", func() { _, err := a.ReadyAll(ctx, o.ID, 1, s.staff); noErr(t, err) })
	reload()
	if o.PackingStatus != "packed" {
		p.after("packed again", func() { _, err := a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff); noErr(t, err) })
	}
	p.after("a rider for it", func() { _, err := a.AssignRider(ctx, o.ID, s.rider1, s.staff); noErr(t, err) })
	p.after("another rider", func() { _, err := a.AssignRider(ctx, o.ID, s.rider2, s.staff); noErr(t, err) })
	p.after("on its way", func() {
		_, err := a.StaffHandoffChecked(ctx, o.ID, o.OrderNo[len(o.OrderNo)-3:], s.staff)
		noErr(t, err)
	})
	if slices.ContainsFunc(p.shown, func(x *app.Order) bool { return x.ID == o.ID }) {
		t.Fatal("an order on its way is still on the board")
	}

	// a table: opened, rounds, a rush, goods taken off, another table, paid
	a1, _ := s.table(t, "K1")
	a2, _ := s.table(t, "K2")
	bill, err := a.OpenTable(ctx, a1, 2, nil, s.staff)
	noErr(t, err)
	sid := bill.SessionID
	p.after("a round", func() {
		bill, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.chicken, Qty: 3, OptionIDs: []int64{s.spiceMild}}, app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
		noErr(t, err)
	})
	chicken, tea := bill.Order.Items[0].ID, bill.Order.Items[1].ID
	p.after("rushed", func() { _, err := a.RushItem(ctx, chicken, s.staff); noErr(t, err) })
	p.after("one taken off", func() { _, err := a.VoidItem(ctx, chicken, "点错了", 1, s.staff); noErr(t, err) })
	p.after("one started at the table", func() { _, err := a.SetItemStatus(ctx, bill.Order.ID, tea, "start", s.staff); noErr(t, err) })
	p.after("a started one taken off", func() { _, err := a.VoidItem(ctx, tea, "不要了", 1, s.staff); noErr(t, err) })
	var void int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM order_voids WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, bill.Order.ID).Scan(&void))
	p.after("the kitchen saw it", func() { noErr(t, a.AckVoid(ctx, void, s.staff)) })
	p.after("another table", func() { _, err := a.MoveTable(ctx, sid, a2, s.staff); noErr(t, err) })
	g, tags := 5, []string{"VIP"}
	p.after("guests and notes", func() {
		_, err := a.UpdateSession(ctx, sid, app.SessionPatch{Guests: &g, Tags: &tags}, s.staff)
		noErr(t, err)
	})

	// cancelled after it was accepted: it stays, said to be cancelled
	c := s.place(t, "delivery", s.cart())
	p.after("one more", func() { c, err = a.Accept(ctx, c.ID, c.Version, s.staff); noErr(t, err) })
	p.after("cancelled", func() { _, err := a.StaffCancel(ctx, c.ID, c.Version, "卖完了", s.staff); noErr(t, err) })
	if i := slices.IndexFunc(p.shown, func(x *app.Order) bool { return x.ID == c.ID }); i < 0 || p.shown[i].AcceptanceStatus != "cancelled" {
		t.Fatal("the cancelled order left the board without a word")
	}
	// one turned down was never there
	p.after("turned down", func() { _, err := a.Reject(ctx, other.ID, 0, "太忙了", s.staff); noErr(t, err) })
	if p.part < 15 {
		t.Fatalf("only %d steps were read by order: the hints name none", p.part)
	}
}
