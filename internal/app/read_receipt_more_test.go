package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 聊天已读/未读第一批下 (docs/READ_RECEIPT_DESIGN.md): an order's
// conversation with its rider and the conversations of listings and
// applications read up to a message, say when, hide it as §11 says, and
// the store's applications have "标为未读" and "全部标为已读".

func TestRiderReadUpTo(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cid := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: cid}, app.RiderChatViewer{RiderID: s.rider1}
	desk := app.RiderChatViewer{BranchID: s.branchID}
	var ms []*app.RiderMessage
	for i, w := range []string{"到了", "在门口", "请下楼"} {
		m, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: w, ClientID: "rr-r" + string(rune('a'+i))})
		noErr(t, err)
		ms = append(ms, m)
	}

	// the customer saw the first two
	got, err := a.RiderChatRead(ctx, cu, o.ID, ms[1].ID)
	noErr(t, err)
	if got.ReadID != ms[1].ID || got.Unread != 1 {
		t.Fatalf("read two of three: %+v", got)
	}
	// never back
	got, err = a.RiderChatRead(ctx, cu, o.ID, ms[0].ID)
	noErr(t, err)
	if got.ReadID != ms[1].ID || got.Unread != 1 {
		t.Fatalf("back: %+v", got)
	}
	v, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if v.PeerReadID != ms[1].ID {
		t.Fatalf("the rider's ticks: %d", v.PeerReadID)
	}
	rc, err := a.RiderReceipt(ctx, r1, o.ID, ms[0].ID)
	noErr(t, err)
	if !rc.Mine || !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the rider's first, read: %+v", rc)
	}
	rc, err = a.RiderReceipt(ctx, r1, o.ID, ms[2].ID)
	noErr(t, err)
	if rc.Read || rc.At != nil {
		t.Fatalf("the third, not yet: %+v", rc)
	}

	// a customer who hides when they were online: read, not when
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=true WHERE id=$1`, cid)
	noErr(t, err)
	rc, err = a.RiderReceipt(ctx, r1, o.ID, ms[0].ID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("hidden: %+v", rc)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=false WHERE id=$1`, cid)
	noErr(t, err)

	// answering reads what came before
	ans, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "马上", ClientID: "rr-r-ans"})
	noErr(t, err)
	rc, err = a.RiderReceipt(ctx, r1, o.ID, ms[2].ID)
	noErr(t, err)
	if !rc.Read {
		t.Fatalf("read by answering: %+v", rc)
	}
	var steps int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM im_reads WHERE kind='rider' AND thread_id=$1 AND side='customer'`, o.ID).Scan(&steps))
	if steps != 2 {
		t.Fatalf("the customer's steps: %d", steps)
	}

	// the customer's own message: not read until the rider reads
	rc, err = a.RiderReceipt(ctx, cu, o.ID, ans.ID)
	noErr(t, err)
	if !rc.Mine || rc.Read {
		t.Fatalf("not yet read by the rider: %+v", rc)
	}
	_, err = a.RiderChatRead(ctx, r1, o.ID, 0)
	noErr(t, err)
	rc, err = a.RiderReceipt(ctx, cu, o.ID, ans.ID)
	noErr(t, err)
	if !rc.Read || rc.At == nil {
		t.Fatalf("the rider read it: %+v", rc)
	}
	// a rider who blocked the customer reads without a time for them
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET rider_blocked_at=now() WHERE order_id=$1`, o.ID)
	noErr(t, err)
	rc, err = a.RiderReceipt(ctx, cu, o.ID, ans.ID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("blocked: %+v", rc)
	}
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET rider_blocked_at=NULL WHERE order_id=$1`, o.ID)
	noErr(t, err)

	// the store's read-only page neither reads nor asks
	_, err = a.RiderReceipt(ctx, desk, o.ID, ans.ID)
	wantCode(t, err, "NOT_FOUND")
	got, err = a.RiderChatRead(ctx, desk, o.ID, 0)
	noErr(t, err)
	if got.ReadID != 0 {
		t.Fatalf("the store's page read: %+v", got)
	}

	// the platform sees under each message when the other side read it
	av, err := a.AdminRiderChat(ctx, adminActor(t), o.ID, 0, time.Time{})
	noErr(t, err)
	reads := map[int64]bool{}
	for _, m := range av.Messages {
		reads[m.ID] = m.Read != nil
	}
	if !reads[ms[0].ID] || !reads[ms[2].ID] || !reads[ans.ID] {
		t.Fatalf("the platform's lines: %v", reads)
	}
}

func TestDealReadUpTo(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 5 })
	ann := m.seller(t)
	sofa := m.list(t, ann, "布艺沙发")
	bob, _ := customer(t)
	st, err := a.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "还在吗？", ClientID: "rr-d1"})
	noErr(t, err)
	seller, buyer := app.DealParty{CustomerID: ann}, app.DealParty{CustomerID: bob}
	s1, err := a.SendDeal(ctx, seller, st.ID, app.DealIn{Body: "在的", ClientID: "rr-d2"})
	noErr(t, err)
	s2, err := a.SendDeal(ctx, seller, st.ID, app.DealIn{Body: "周末能看", ClientID: "rr-d3"})
	noErr(t, err)

	// the seller answering read the buyer's question
	rc, err := a.DealReceipt(ctx, buyer, st.ID, st.SentDeal.ID)
	noErr(t, err)
	if !rc.Mine || !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the buyer's question, read by the answer: %+v", rc)
	}
	// the buyer read the first answer only
	got, err := a.ReadDeal(ctx, buyer, st.ID, s1.ID)
	noErr(t, err)
	if got.ReadID != s1.ID || got.Unread != 1 {
		t.Fatalf("read one of two: %+v", got)
	}
	rc, err = a.DealReceipt(ctx, seller, st.ID, s1.ID)
	noErr(t, err)
	if !rc.Read || rc.At == nil {
		t.Fatalf("the seller's first: %+v", rc)
	}
	rc, err = a.DealReceipt(ctx, seller, st.ID, s2.ID)
	noErr(t, err)
	if rc.Read {
		t.Fatalf("the seller's second, not yet: %+v", rc)
	}
	// a buyer who hides: read, not when; one who hides sees nobody's time (对等)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=true WHERE id=$1`, bob)
	noErr(t, err)
	rc, err = a.DealReceipt(ctx, seller, st.ID, s1.ID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("the buyer hides: %+v", rc)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=(id=$2) WHERE id IN ($1, $2)`, bob, ann)
	noErr(t, err)
	rc, err = a.DealReceipt(ctx, seller, st.ID, s1.ID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("the seller hides, and sees no time either: %+v", rc)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=false WHERE id=$1`, ann)
	noErr(t, err)
}

func TestDealReadStore(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	channelRules(t, nil)
	p := newHirePlace()
	s := hiringStore(t, p, uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := a.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "周末都可以"}, uniq("k"))
	noErr(t, err)
	var note int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM deal_messages WHERE thread_id=$1 AND sender='customer'`, applied.ThreadID).Scan(&note))
	owner := hireOwner(t, s)
	store, me := app.DealParty{BranchID: s.branchID, UserID: owner.ID}, app.DealParty{CustomerID: cust}

	got, err := a.ReadDeal(ctx, store, applied.ThreadID, 0)
	noErr(t, err)
	if got.Unread != 0 {
		t.Fatalf("the store read: %+v", got)
	}
	// at the store who read; the applicant only that it was
	rc, err := a.DealReceipt(ctx, store, applied.ThreadID, note)
	noErr(t, err)
	if rc.Mine || !rc.Read || rc.By == "" {
		t.Fatalf("the store sees who: %+v", rc)
	}
	rc, err = a.DealReceipt(ctx, me, applied.ThreadID, note)
	noErr(t, err)
	if !rc.Mine || !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the applicant sees when, not who: %+v", rc)
	}

	// 标为未读 for the whole store, gone when someone opens it
	marked := func() *app.ReadMark {
		t.Helper()
		l, err := a.StoreApplications(ctx, s.branchID, "", 0)
		noErr(t, err)
		for _, x := range l.Applications {
			if x.ID == applied.ID {
				return x.Marked
			}
		}
		t.Fatal("not on the list")
		return nil
	}
	noErr(t, a.MarkStoreDeal(ctx, s.branchID, applied.ThreadID, owner.ID, true))
	if mk := marked(); mk == nil || mk.By == "" {
		t.Fatalf("marked: %+v", mk)
	}
	_, err = a.ReadDeal(ctx, store, applied.ThreadID, 0)
	noErr(t, err)
	if mk := marked(); mk != nil {
		t.Fatalf("opened, the mark goes: %+v", mk)
	}
	wantCode(t, a.MarkStoreDeal(ctx, s.branchID+999, applied.ThreadID, owner.ID, true), "DEAL_NOT_FOUND")

	// 全部标为已读: the marked one and the one with something new
	noErr(t, a.MarkStoreDeal(ctx, s.branchID, applied.ThreadID, owner.ID, true))
	n, err := a.ReadAllStoreDeals(ctx, s.branchID, owner.ID)
	noErr(t, err)
	if n != 1 || marked() != nil {
		t.Fatalf("read all: %d", n)
	}
	// the applicant writes, the store answers: answering reads it
	q, err := a.SendDeal(ctx, me, applied.ThreadID, app.DealIn{Body: "几点面试？", ClientID: "rr-s1"})
	noErr(t, err)
	_, err = a.SendDeal(ctx, store, applied.ThreadID, app.DealIn{Body: "下午三点", ClientID: "rr-s2"})
	noErr(t, err)
	rc, err = a.DealReceipt(ctx, me, applied.ThreadID, q.ID)
	noErr(t, err)
	if !rc.Read {
		t.Fatalf("answered, read: %+v", rc)
	}
	var unread int
	noErr(t, a.DB.QueryRow(ctx, `SELECT other_unread FROM deal_threads WHERE id=$1`, applied.ThreadID).Scan(&unread))
	if unread != 0 {
		t.Fatalf("the store's unread after answering: %d", unread)
	}
}
