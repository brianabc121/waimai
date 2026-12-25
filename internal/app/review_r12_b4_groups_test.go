package app_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746 (R12) batch 4: the group orders of customers' own. No
// amount is worked out differently: who is in one, who is put out, whether
// it is open, and what its pages say.

// poolOf is an app of its own on a pool of n connections.
func poolOf(t *testing.T, n string) *app.App {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if strings.Contains(url, "?") {
		url += "&pool_max_conns=" + n
	} else {
		url += "?pool_max_conns=" + n
	}
	p, err := pgxpool.New(context.Background(), url)
	noErr(t, err)
	t.Cleanup(p.Close)
	return app.New(p, "test-secret")
}

// B42-1, B42-20: a number in a group order is one person's for good. "Put
// him out" sent twice does not put out who came next, and the quote numbers
// its people as the page does.
func TestReviewR12B4PutOutSentTwice(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.cat, cart, one(rice))
	cat := g.page(t, g.ann, cart).People[1].Pos
	_, err := a.GroupOrderOut(ctx, g.ann, cart, cat, 0, "zh")
	noErr(t, err)
	g.add(t, g.bob, cart, one(rice))
	// the same tap again, its answer lost the first time
	_, err = a.GroupOrderOut(ctx, g.ann, cart, cat, 0, "zh")
	wantCode(t, err, "NOT_FOUND")
	p := g.page(t, g.ann, cart).People
	if len(p) != 2 || p[1].Pos == cat {
		t.Fatalf("Bob is in it under a number of his own: %s", toJSON(t, p))
	}
	g.add(t, g.bob, cart, one(rice), one(rice)) // and still may add
	_, err = a.GroupOrderClose(ctx, g.ann, cart, "zh")
	noErr(t, err)
	q := g.quote(t, cart)
	for i, x := range q.Group.People {
		if x.Pos != p[i].Pos || x.Name != p[i].Name {
			t.Fatalf("the quote's people %s, the page's %s", toJSON(t, q.Group.People), toJSON(t, p))
		}
	}
}

// B42-5: a group order started on a store's page whose message a manager
// took down goes on by its link, and does not keep the group from starting
// one of its own.
func TestReviewR12B4ShownInTheGroupNoMore(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	v := g.storeStart(t, nil)
	m, err := a.GroupSend(ctx, g.ann, g.gid, app.GroupSendIn{Kind: "gorder", GOrder: &app.GOrderIn{Cart: v.ID}})
	noErr(t, err)
	pickup := gorderIn(g, func(in *app.GOrderIn) { in.ServiceType, in.AddressID = "pickup", nil })
	_, err = a.GroupSend(ctx, g.bob, g.gid, pickup)
	wantCode(t, err, "GORDER_OPEN")
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_messages SET status='removed' WHERE id=$1`, m.ID)
	noErr(t, err)
	_, err = a.GroupSend(ctx, g.bob, g.gid, pickup)
	noErr(t, err)
	// one at a time still
	_, err = a.GroupSend(ctx, g.cat, g.gid, pickup)
	wantCode(t, err, "GORDER_OPEN")
	dan := old(t)
	_, err = a.GoJoin(ctx, dan, v.Code, "阿丹", "zh")
	noErr(t, err)
	g.add(t, dan, v.ID, one(rice))
	g.add(t, g.ann, v.ID, one(rice))
	checked(t, "ordered by its link", g.order(t, v.ID).ID)
}

// B42-8: starting one, or a poll of stores, needs no second connection of
// the pool: as many at once as it has waited for each other.
func TestReviewR12B4StartsOnOneConnection(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	small := poolOf(t, "2")
	// the keys its words are sealed with are read once, on a second one
	_, err := small.GroupSend(ctx, g.ann, g.gid, app.GroupSendIn{Kind: "text", Body: "中午点什么"})
	noErr(t, err)
	busy, err := small.DB.Acquire(ctx)
	noErr(t, err)
	defer busy.Release()
	m, err := small.GroupSend(ctx, g.ann, g.gid, gorderIn(g, nil))
	noErr(t, err)
	_, err = testApp.GroupOrderCancel(ctx, g.ann, m.GOrder.ID, "zh")
	noErr(t, err)
	_, err = small.GroupOrderStart(ctx, g.ann, app.GOrderIn{Store: g.brand, ServiceType: "pickup"}, "zh")
	noErr(t, err)
	card := &app.CardRef{K: "store", ID: g.brand}
	_, err = small.GroupSend(ctx, g.bob, g.gid, app.GroupSendIn{Kind: "poll", Poll: &app.OwnPollIn{Question: "中午吃哪家", Hours: 24,
		Options: []app.OwnPollOptIn{{Card: card}, {Text: "都行"}}}})
	noErr(t, err)
}

// B42-9: the link's page and coming in by it count its people alike: a
// starter who added nothing has a seat too.
func TestReviewR12B4FullIsFull(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	v := g.storeStart(t, nil)
	var last int64
	for range 19 {
		last = old(t)
		_, err := a.GoJoin(ctx, last, v.Code, "朋友", "zh")
		noErr(t, err)
		g.add(t, last, v.ID, one(rice))
	}
	dan := old(t)
	if j := goLink(t, v.Code, dan); j.Seat != "no" || j.Why != "full" {
		t.Fatalf("20 with the starter, and the link says %s (%s)", j.Seat, j.Why)
	}
	_, err := a.GoJoin(ctx, dan, v.Code, "阿丹", "zh")
	wantCode(t, err, "GORDER_FULL")
	if j := goLink(t, v.Code, last); j.Seat != "in" {
		t.Fatalf("the last who came in: %s", j.Seat)
	}
}

// B42-11: ordered to another address than it was started for, its page says
// where the order goes.
func TestReviewR12B4PageSaysWhereItGoes(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(rice))
	lat, lng := 14.5550, 121.0250
	ad, err := a.SaveAddress(ctx, g.ann, 0, app.AddressInput{ContactName: "Ann", Phone: g.annPhone, PlaceName: "Tower B",
		PlaceAddress: "2 Main St", Lat: &lat, Lng: &lng, Unit: "3F"})
	noErr(t, err)
	if p := g.page(t, g.bob, cart); p.Place != "Tower" {
		t.Fatalf("started for %q", p.Place)
	}
	g.address = ad.ID
	o := g.order(t, cart)
	if p := g.page(t, g.bob, cart); p.Place != "Tower B" || o.PlaceName != "Tower B" {
		t.Fatalf("the order goes to %q, Bob's page says %q", o.PlaceName, p.Place)
	}
}

// B42-12: two of the group starting one at the same moment: the one who
// comes second is told there is one, not of a fault of ours.
func TestReviewR12B4TwoStartAtOnce(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	tx, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM chat_groups WHERE id=$1 FOR UPDATE`, g.gid)
	noErr(t, err)
	c := make(chan error, 2)
	for _, who := range []int64{g.ann, g.bob} {
		// each sends one of their own: it is tidied where it lies
		pickup := gorderIn(g, func(in *app.GOrderIn) { in.ServiceType, in.AddressID = "pickup", nil })
		go func() { _, err := a.GroupSend(ctx, who, g.gid, pickup); c <- err }()
	}
	lockWaiters(t, 2)
	noErr(t, tx.Rollback(ctx))
	x, y := <-c, <-c
	if x != nil {
		x, y = y, x
	}
	noErr(t, x)
	wantCode(t, y, "GORDER_OPEN")
	if id, _ := detailOf(t, y)["id"].(int64); id == 0 {
		t.Fatalf("which one is open: %+v", detailOf(t, y))
	}
}

// B42-13: its starter closed their account: nobody else can order it, so it
// ends, whichever way it was started.
func TestReviewR12B4StarterCloses(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	rice := g.goods(t, "卤肉饭", 15000)
	v := g.storeStart(t, nil)
	dan := old(t)
	_, err := a.GoJoin(ctx, dan, v.Code, "阿丹", "zh")
	noErr(t, err)
	g.add(t, dan, v.ID, one(rice))
	noErr(t, a.CloseAccount(ctx, g.ann, "注销"))
	if st := cartStatus(t, v.ID); st != "cancelled" {
		t.Fatalf("its starter is gone and it is %s", st)
	}
	_, err = a.GroupOrderMine(ctx, dan, v.ID, []app.QuoteLineInput{one(rice), one(rice)}, "zh")
	wantCode(t, err, "GORDER_OVER")
}

// B42-14: told they have two open already, a customer is told which.
func TestReviewR12B4WhichTwoAreOpen(t *testing.T) {
	g := newGShop(t, 0, nil)
	ctx, a := context.Background(), testApp
	pickup := func(in *app.GOrderIn) { in.ServiceType, in.AddressID = "pickup", nil }
	v1, v2 := g.storeStart(t, pickup), g.storeStart(t, pickup)
	_, err := a.GroupOrderStart(ctx, g.ann, app.GOrderIn{Store: g.brand, ServiceType: "pickup"}, "zh")
	wantCode(t, err, "GORDER_MANY")
	var open []struct {
		ID    int64
		Store string
	}
	noErr(t, json.Unmarshal([]byte(toJSON(t, detailOf(t, err)["open"])), &open))
	if len(open) != 2 || open[0].ID != v1.ID || open[1].ID != v2.ID || open[0].Store != v1.Store {
		t.Fatalf("the two open: %v", open)
	}
}

// B42-21: the store's name is on one started in a group too: the growth
// lines of it are titled with it.
func TestReviewR12B4StoreNamedInTheGroup(t *testing.T) {
	g := newGShop(t, 0, nil)
	cart := g.start(t)
	var name, brand string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT c.store_name, b.name FROM group_carts c JOIN brands b ON b.id=c.brand_id
		WHERE c.id=$1`, cart).Scan(&name, &brand))
	if name == "" || name != brand {
		t.Fatalf("the store is %q, on the group order %q", brand, name)
	}
}
