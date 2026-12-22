package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 听过没 (docs/READ_RECEIPT_DESIGN.md §8): the other side's voice message or
// video played once is heard for good; the sender's receipt says when, the
// store's says who; one's own, a text, a second play change nothing.
func TestReadHeard(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, cid, s.branchID).Scan(&thread))
	tag := uniq("hd")
	put := func(sender, kind string) string {
		t.Helper()
		id := uniq(tag)
		_, err := a.DB.Exec(ctx, `INSERT INTO chat_messages (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
			VALUES ($1, $2, $3, $4, $4, $4, now())`, thread, sender, kind, id)
		noErr(t, err)
		return id
	}
	voice, video, text := put("customer", "voice"), put("store", "video"), put("customer", "text")
	owner := ownerOf(t, s.branchID)
	_, err := a.DB.Exec(ctx, `UPDATE users SET display_name='小林' WHERE id=$1`, owner.ID)
	noErr(t, err)
	heard := func(id string) bool {
		t.Helper()
		var at *string
		noErr(t, a.DB.QueryRow(ctx, `SELECT heard_at::text FROM chat_messages WHERE client_msg_id=$1`, id).Scan(&at))
		return at != nil
	}

	// one's own, and a text: nothing
	noErr(t, a.ChatHeard(ctx, cIM, bIM, voice, 0))
	noErr(t, a.ChatHeard(ctx, cIM, bIM, text, 0))
	noErr(t, a.ChatHeard(ctx, bIM, cIM, text, owner.ID))
	if heard(voice) || heard(text) {
		t.Fatal("one's own voice message, a text: not heard")
	}
	rc, err := a.ChatReceipt(ctx, cIM, bIM, voice)
	noErr(t, err)
	if rc.Media != "voice" || rc.Heard || rc.HeardAt != nil {
		t.Fatalf("the customer's voice message before the store played it: %+v", rc)
	}
	rc, err = a.ChatReceipt(ctx, cIM, bIM, text)
	noErr(t, err)
	if rc.Media != "" || rc.Heard {
		t.Fatalf("a text has no 听过: %+v", rc)
	}

	// the store plays the customer's: heard, by 小林
	noErr(t, a.ChatHeard(ctx, bIM, cIM, voice, owner.ID))
	if !heard(voice) {
		t.Fatal("the store played it")
	}
	rc, err = a.ChatReceipt(ctx, cIM, bIM, voice)
	noErr(t, err)
	if !rc.Mine || !rc.Heard || rc.HeardAt == nil || rc.HeardBy != "" {
		t.Fatalf("the customer's receipt: heard, when, never who: %+v", rc)
	}
	rc, err = a.ChatReceipt(ctx, bIM, cIM, voice)
	noErr(t, err)
	if rc.Mine || !rc.Heard || rc.HeardBy != "小林" {
		t.Fatalf("the store's receipt says who of them: %+v", rc)
	}
	// played again by another: stays the first
	other := s.staff.ID
	noErr(t, a.ChatHeard(ctx, bIM, cIM, voice, other))
	rc, err = a.ChatReceipt(ctx, bIM, cIM, voice)
	noErr(t, err)
	if rc.HeardBy != "小林" {
		t.Fatalf("heard once, by the first: %+v", rc)
	}

	// the customer who hides when they were online plays the store's video:
	// the store knows it was played, not when
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=true WHERE id=$1`, cid)
	noErr(t, err)
	noErr(t, a.ChatHeard(ctx, cIM, bIM, video, 0))
	rc, err = a.ChatReceipt(ctx, bIM, cIM, video)
	noErr(t, err)
	if !rc.Mine || rc.Media != "video" || !rc.Heard || rc.HeardAt != nil {
		t.Fatalf("the store's receipt of its video: %+v", rc)
	}
	// the platform sees when anyway
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=false WHERE id=$1`, cid)
	noErr(t, err)

	// both pages see it on the message
	ms, _, err := a.ChatMessages(ctx, bIM, cIM, app.ChatQuery{})
	noErr(t, err)
	got := map[string]bool{}
	for _, m := range ms {
		got[m.ClientMsgID] = m.Heard
	}
	if !got[voice] || !got[video] || got[text] {
		t.Fatalf("heard on the messages: %+v", got)
	}

	// an order's conversation with its rider: the customer plays the rider's
	o, _ := riderChatOrder(t, s)
	var rcid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, o.ID).Scan(&rcid))
	cu, r1 := app.RiderChatViewer{CustomerID: rcid}, app.RiderChatViewer{RiderID: s.rider1}
	var rv int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO rider_messages (id, order_id, sender, rider_id, kind, body, token, sec)
		VALUES (nextval(pg_get_serial_sequence('rider_messages', 'id')), $1, 'rider', $2, 'voice', '', $3, 4) RETURNING id`,
		o.ID, s.rider1, uniq("rtok")).Scan(&rv))
	noErr(t, a.RiderChatHeard(ctx, r1, o.ID, rv))
	rr, err := a.RiderReceipt(ctx, r1, o.ID, rv)
	noErr(t, err)
	if rr.Heard {
		t.Fatalf("the rider's own voice message: %+v", rr)
	}
	noErr(t, a.RiderChatHeard(ctx, cu, o.ID, rv))
	rr, err = a.RiderReceipt(ctx, r1, o.ID, rv)
	noErr(t, err)
	if !rr.Mine || rr.Media != "voice" || !rr.Heard || rr.HeardAt == nil {
		t.Fatalf("the rider's receipt: %+v", rr)
	}
	view, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	found := false
	for _, m := range view.Messages {
		if m.ID == rv {
			found = m.Heard
		}
	}
	if !found {
		t.Fatal("heard on the rider's message")
	}
	var by *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT heard_by FROM rider_messages WHERE id=$1`, rv).Scan(&by))
	if by != nil {
		t.Fatalf("a customer is nobody's user: %v", *by)
	}
}

// The other side's reactions to one's messages are new until their writer
// saw them (docs/READ_RECEIPT_DESIGN.md §9); a changed one is new again; one
// can only see those to one's own messages.
func TestReactsNew(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	mine, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "要两份", ClientID: uniq("rn")})
	noErr(t, err)
	owner := ownerOf(t, s.branchID)
	theirs, err := a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "小林"}, app.ChatSendIn{Text: "好的", ClientID: uniq("rn")})
	noErr(t, err)
	newOf := func(self, peer, id string) (n, all int) {
		t.Helper()
		ms, _, err := a.ChatMessages(ctx, self, peer, app.ChatQuery{})
		noErr(t, err)
		for _, m := range ms {
			if m.ClientMsgID != id {
				continue
			}
			for _, r := range m.Reacts {
				all++
				if r.New {
					n++
				}
			}
		}
		return
	}

	noErr(t, a.ChatReact(ctx, bIM, cIM, mine.ClientMsgID, "❤"))
	noErr(t, a.ChatReact(ctx, cIM, bIM, theirs.ClientMsgID, "👍"))
	if n, all := newOf(cIM, bIM, mine.ClientMsgID); n != 1 || all != 1 {
		t.Fatalf("the store's ❤ is new to the customer: %d of %d", n, all)
	}
	// the customer can't see away the reactions to the store's message
	noErr(t, a.ChatReactsSeen(ctx, cIM, bIM, []int64{theirs.Seq}))
	if n, _ := newOf(bIM, cIM, theirs.ClientMsgID); n != 1 {
		t.Fatalf("only the writer sees them: %d", n)
	}
	// nor the store their own
	noErr(t, a.ChatReactsSeen(ctx, bIM, cIM, []int64{mine.Seq}))
	if n, _ := newOf(cIM, bIM, mine.ClientMsgID); n != 1 {
		t.Fatalf("the store's own ❤ is not for it to see: %d", n)
	}
	noErr(t, a.ChatReactsSeen(ctx, cIM, bIM, []int64{mine.Seq}))
	if n, all := newOf(cIM, bIM, mine.ClientMsgID); n != 0 || all != 1 {
		t.Fatalf("seen: %d of %d", n, all)
	}
	// changed: new again
	noErr(t, a.ChatReact(ctx, bIM, cIM, mine.ClientMsgID, "😂"))
	if n, _ := newOf(cIM, bIM, mine.ClientMsgID); n != 1 {
		t.Fatalf("a changed reaction is new again: %d", n)
	}
	noErr(t, a.ChatReactsSeen(ctx, bIM, cIM, []int64{theirs.Seq}))
	if n, _ := newOf(bIM, cIM, theirs.ClientMsgID); n != 0 {
		t.Fatalf("the store saw the customer's 👍: %d", n)
	}

	// an order's conversation with its rider
	o, _ := riderChatOrder(t, s)
	var rcid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, o.ID).Scan(&rcid))
	cu, r1 := app.RiderChatViewer{CustomerID: rcid}, app.RiderChatViewer{RiderID: s.rider1}
	rm, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "到楼下了"})
	noErr(t, err)
	noErr(t, a.RiderChatReact(ctx, cu, o.ID, rm.ID, "👍"))
	riderNew := func() int {
		t.Helper()
		v, err := a.RiderChat(ctx, r1, o.ID, 0)
		noErr(t, err)
		n := 0
		for _, m := range v.Messages {
			if m.ID == rm.ID {
				for _, r := range m.Reacts {
					if r.New {
						n++
					}
				}
			}
		}
		return n
	}
	if riderNew() != 1 {
		t.Fatal("the customer's 👍 is new to the rider")
	}
	noErr(t, a.RiderReactsSeen(ctx, cu, o.ID, []int64{rm.ID}))
	if riderNew() != 1 {
		t.Fatal("the customer can't see it for the rider")
	}
	noErr(t, a.RiderReactsSeen(ctx, r1, o.ID, []int64{rm.ID}))
	if riderNew() != 0 {
		t.Fatal("the rider saw it")
	}
}
