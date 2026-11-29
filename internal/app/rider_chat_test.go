package app_test

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func smallJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
	return b.Bytes()
}

// riderChatOrder places a delivery order and hands it to rider1.
func riderChatOrder(t *testing.T, s *store) (*app.Order, int64) {
	t.Helper()
	ctx := context.Background()
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	// the order of a customer who signed in
	cid, _ := customer(t)
	_, err := testApp.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cid)
	noErr(t, err)
	o, err = testApp.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o, err = testApp.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	if _, err := testApp.RiderChat(ctx, app.RiderChatViewer{Admin: true}, o.ID, 0); err == nil {
		t.Fatal("a conversation before a rider has the order")
	}
	o, err = testApp.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	return o, cid
}

func TestRiderChat(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, customer := riderChatOrder(t, s)
	cu, r1, r2 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{RiderID: s.rider2}
	desk := app.RiderChatViewer{BranchID: s.branchID}

	v, err := a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if !v.Open || !v.Delivering || !v.CanSend || v.Peer.Name != "R1" || v.Token == "" || len(v.Quick) != 6 {
		t.Fatalf("customer's view: %+v", v)
	}
	// nobody else's
	_, err = a.RiderChat(ctx, app.RiderChatViewer{CustomerID: customer + 999}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderChat(ctx, r2, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID + 999}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")

	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: " gate code 1234 ", ClientID: "c1"})
	noErr(t, err)
	if m.Body != "gate code 1234" || m.Sender != "customer" {
		t.Fatalf("message: %+v", m)
	}
	// the same message sent again is the same message
	again, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "c1"})
	noErr(t, err)
	if again.ID != m.ID {
		t.Fatalf("sent twice: %d and %d", m.ID, again.ID)
	}
	var jobs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='rider_chat_alert' AND (payload->>'order_id')::bigint=$1`, o.ID).Scan(&jobs))
	if jobs != 1 {
		t.Fatalf("reminders queued: %d", jobs)
	}
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "  "})
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"}) // a rider's sentence
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderChatSend(ctx, desk, o.ID, app.RiderChatInput{Kind: "text", Text: "hello"})
	wantCode(t, err, "RIDER_CHAT_READONLY")

	rv, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if rv.Unread != 1 || len(rv.Messages) != 1 || rv.Peer.Phone == "" || rv.PeerReadID != m.ID {
		t.Fatalf("rider's view: %+v", rv)
	}
	noErr(t, a.RiderChatRead(ctx, r1, o.ID))
	q, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"})
	noErr(t, err)
	token, err := a.AddRiderChatImage(ctx, r1, o.ID, smallJPEG(t))
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "image", Token: token}) // the rider's file
	wantCode(t, err, "VALIDATION")
	pic, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "image", Token: token})
	noErr(t, err)
	if pic.URL == "" {
		t.Fatalf("picture: %+v", pic)
	}
	f, err := a.OpenRiderMedia(ctx, token)
	noErr(t, err)
	if f.Mime != "image/jpeg" || f.Size == 0 {
		t.Fatalf("file: %+v", f)
	}
	v, err = a.RiderChat(ctx, cu, o.ID, m.ID)
	noErr(t, err)
	if v.Unread != 2 || len(v.Messages) != 2 || v.Messages[0].ID != q.ID || v.PeerReadID != pic.ID {
		t.Fatalf("customer after the rider's answers: %+v", v)
	}
	list, err := a.RiderChats(ctx, cu)
	noErr(t, err)
	if len(list) != 1 || list[0].Unread != 2 || list[0].LastKind != "image" || !list[0].Open {
		t.Fatalf("customer's list: %+v", list)
	}
	// the order pages know
	noErr(t, a.RiderChatBriefs(ctx, "customer", o))
	if o.RiderChat == nil || o.RiderChat.Unread != 2 {
		t.Fatalf("on the order: %+v", o.RiderChat)
	}

	// another rider takes over: the first one only reads what was written until then
	o, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "still me"})
	wantCode(t, err, "RIDER_CHAT_REPLACED")
	late, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "quick", Code: "coming"})
	noErr(t, err)
	old, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if old.CanSend || old.Why != "replaced" || old.Peer.Phone != "" {
		t.Fatalf("replaced rider: %+v", old)
	}
	for _, x := range old.Messages {
		if x.ID == late.ID {
			t.Fatal("a replaced rider reads what was written after")
		}
	}
	nv, err := a.RiderChat(ctx, r2, o.ID, 0)
	noErr(t, err)
	// three messages, the note that the rider changed, and the new one
	if !nv.CanSend || nv.Unread != 1 || len(nv.Messages) != 5 || nv.Messages[1].RiderName != "R1" || nv.Messages[3].Body != "rider_changed" {
		t.Fatalf("new rider: %+v", nv)
	}
	lists, err := a.RiderChats(ctx, r1)
	noErr(t, err)
	if len(lists) != 0 {
		t.Fatalf("replaced rider's list: %+v", lists)
	}

	// delivered: the conversation stays open for a while
	_, err = a.RiderPickup(ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider2, o.Totals.Total)
	noErr(t, err)
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if !v.Open || v.Delivering || v.ClosesAt == nil || v.WindowHours != 3 || v.Messages[len(v.Messages)-1].Body != "delivered" {
		t.Fatalf("after delivery: %+v", v)
	}
	_, err = a.RiderChatSend(ctx, r2, o.ID, app.RiderChatInput{Kind: "text", Text: "left it at the door"})
	noErr(t, err)
	rv, err = a.RiderChat(ctx, r2, o.ID, 0)
	noErr(t, err)
	if rv.Peer.Phone != "" {
		t.Fatal("the rider keeps the customer's number after delivery")
	}

	// three hours later both only read
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '3 hours 1 minute' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "hello?"})
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	_, err = a.AddRiderChatImage(ctx, r2, o.ID, smallJPEG(t))
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if v.Open || v.CanSend || v.Why != "closed" || v.Peer.Phone != "" || len(v.Messages) != 7 {
		t.Fatalf("closed: %+v", v)
	}
	noErr(t, a.RiderChatBriefs(ctx, "customer", o))
	if o.RiderChat.Open || o.Delivery.RiderPhone != "" {
		t.Fatalf("closed, on the order: %+v", o.RiderChat)
	}
	dv, err := a.RiderChat(ctx, desk, o.ID, 0)
	noErr(t, err)
	if dv.CanSend || dv.Customer == nil || dv.Rider.Name != "R2" || len(dv.Messages) != 7 {
		t.Fatalf("the store's view: %+v", dv)
	}
}

// An order nobody signed in for, or one the store keyed in, has no conversation.
func TestRiderChatOnlyForOwnOrders(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	o, _ := riderChatOrder(t, s)
	_, err := testApp.DB.Exec(ctx, `DELETE FROM rider_threads WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET order_type='staff' WHERE id=$1`, o.ID)
	noErr(t, err)
	_, err = testApp.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	_, err = testApp.RiderChat(ctx, app.RiderChatViewer{Admin: true}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
}
