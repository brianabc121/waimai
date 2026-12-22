package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Read receipts in a store's chat (docs/READ_RECEIPT_DESIGN.md §4, §5):
// the store reads up to the message the page saw, never back, never past
// the last; the receipt says when and, to the store, who; the sender's own
// writing reads what came before.
func TestReadUpTo(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	var sent []*app.ChatWire
	for i, text := range []string{"还有鱼头吗？", "两份", "送到公司"} {
		m, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: text, ClientID: fmt.Sprintf("rr-up-%d", i)})
		noErr(t, err)
		sent = append(sent, m)
	}
	owner := ownerOf(t, s.branchID)
	_, err := a.DB.Exec(ctx, `UPDATE users SET display_name='小林' WHERE id=$1`, owner.ID)
	noErr(t, err)

	// the page saw the first: two still wait
	r, err := a.ReadChat(ctx, "store", s.branchID, cid, sent[0].Seq, owner.ID)
	noErr(t, err)
	if r.ReadID != sent[0].Seq || r.Unread != 2 {
		t.Fatalf("read up to the first: %+v", r)
	}
	// the second, then the first again: the line does not go back
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, sent[1].Seq, owner.ID)
	noErr(t, err)
	r, err = a.ReadChat(ctx, "store", s.branchID, cid, sent[0].Seq, owner.ID)
	noErr(t, err)
	if r.ReadID != sent[1].Seq || r.Unread != 1 {
		t.Fatalf("read never goes back: %+v", r)
	}
	n, err := a.StoreUnread(ctx, s.branchID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("one message left for the store: %d", n)
	}

	// what the customer sees of their own messages: read, when, never who
	rc, err := a.ChatReceipt(ctx, cIM, bIM, sent[0].ClientMsgID)
	noErr(t, err)
	if !rc.Mine || !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the customer's receipt of the first: %+v", rc)
	}
	rc, err = a.ChatReceipt(ctx, cIM, bIM, sent[2].ClientMsgID)
	noErr(t, err)
	if !rc.Mine || rc.Read || rc.At != nil {
		t.Fatalf("the last is not read yet: %+v", rc)
	}
	// the store sees who among them read it
	rc, err = a.ChatReceipt(ctx, bIM, cIM, sent[1].ClientMsgID)
	noErr(t, err)
	if rc.Mine || !rc.Read || rc.By != "小林" {
		t.Fatalf("the store's receipt of the customer's message: %+v", rc)
	}
	ch, err := a.CustomerChats(ctx, cid)
	noErr(t, err)
	if len(ch) != 1 || ch[0].PeerReadID != sent[1].Seq {
		t.Fatalf("the customer's list says how far the store read: %+v", ch)
	}

	// past the last is the last
	r, err = a.ReadChat(ctx, "store", s.branchID, cid, sent[2].Seq+1000, owner.ID)
	noErr(t, err)
	if r.ReadID != sent[2].Seq || r.Unread != 0 {
		t.Fatalf("read to the last at most: %+v", r)
	}

	// answering reads: the customer, writing again, read the store's answer
	ans, err := a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "小林"}, app.ChatSendIn{Text: "有的", ClientID: "rr-up-ans"})
	noErr(t, err)
	rc, err = a.ChatReceipt(ctx, bIM, cIM, ans.ClientMsgID)
	noErr(t, err)
	if !rc.Mine || rc.Read {
		t.Fatalf("the answer waits: %+v", rc)
	}
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "好的", ClientID: "rr-up-4"})
	noErr(t, err)
	rc, err = a.ChatReceipt(ctx, bIM, cIM, ans.ClientMsgID)
	noErr(t, err)
	if !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the customer's answer read the store's: %+v", rc)
	}

	// the platform's page of the conversation says when each side read
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cid).Scan(&thread))
	ac, err := a.AdminChat(ctx, adminActor(t), thread, 0)
	noErr(t, err)
	got := map[int64]*app.LineRead{}
	for _, l := range ac.Messages {
		got[l.ID] = l.Read
	}
	if l := got[sent[0].Seq]; l == nil || l.By != "小林" {
		t.Fatalf("the platform sees who at the store read: %+v", l)
	}
	if l := got[ans.Seq]; l == nil || l.By != "" {
		t.Fatalf("the platform sees when the customer read: %+v", l)
	}
	if countOf(t, `SELECT count(*) FROM im_reads WHERE kind='store' AND thread_id=$1 AND side='store'`, thread) != 3 {
		t.Fatal("each step forward is kept; an answer with nothing new to read is none")
	}
}

// When the reader keeps when they were online to themselves, they keep when
// they read; a store that blocked a customer is hidden from them
// (docs/READ_RECEIPT_DESIGN.md §11). Neither changes that it was read.
func TestReadTimePrivacy(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	q, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "在吗", ClientID: "rr-pv-1"})
	noErr(t, err)
	ans, err := a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "在的", ClientID: "rr-pv-2"})
	noErr(t, err)
	_, err = a.ReadChat(ctx, "customer", s.branchID, cid, 0, 0)
	noErr(t, err)

	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=true WHERE id=$1`, cid)
	noErr(t, err)
	rc, err := a.ChatReceipt(ctx, bIM, cIM, ans.ClientMsgID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("read, but not when: %+v", rc)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=false WHERE id=$1`, cid)
	noErr(t, err)

	_, err = a.DB.Exec(ctx, `INSERT INTO chat_blocks (customer_id, branch_id) VALUES ($1, $2)`, cid, s.branchID)
	noErr(t, err)
	rc, err = a.ChatReceipt(ctx, cIM, bIM, q.ClientMsgID)
	noErr(t, err)
	if !rc.Read || rc.At != nil {
		t.Fatalf("a store that blocked the customer: read, not when: %+v", rc)
	}
}

// "标为未读" and "全部标为已读" at a store (docs/READ_RECEIPT_DESIGN.md §6.3):
// a mark is the whole store's, counts one, and goes when someone reads or
// answers; reading all leaves nothing unread.
func TestMarkUnreadDesk(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	bIM := fmt.Sprintf("b_%d", s.branchID)
	var cids []int64
	for i := 0; i < 3; i++ {
		cid, _ := customer(t)
		cids = append(cids, cid)
		_, err := a.ChatSend(ctx, fmt.Sprintf("c_%d", cid), bIM, nil, app.ChatSendIn{Text: "hi", ClientID: fmt.Sprintf("rr-mk-%d", i)})
		noErr(t, err)
	}
	unread := func() int {
		n, err := a.StoreUnread(ctx, s.branchID)
		noErr(t, err)
		return n
	}
	if unread() != 3 {
		t.Fatalf("three to read: %d", unread())
	}
	_, err := a.ReadChat(ctx, "store", s.branchID, cids[0], 0, owner.ID)
	noErr(t, err)
	noErr(t, a.MarkStoreChat(ctx, s.branchID, cids[0], owner.ID, true))
	if unread() != 3 {
		t.Fatalf("a mark counts one: %d", unread())
	}
	ch, err := a.StoreChatWith(ctx, s.branchID, cids[0], nil)
	noErr(t, err)
	if ch.Marked == nil || ch.Unread != 0 {
		t.Fatalf("marked, nothing unread: %+v", ch.ChatThread)
	}
	list, _, err := a.StoreChats(ctx, s.branchID, app.ChatFilter{Unread: true})
	noErr(t, err)
	if len(list) != 3 {
		t.Fatalf("the unread filter keeps the marked one: %d", len(list))
	}
	// opening it again takes the mark away
	_, err = a.ReadChat(ctx, "store", s.branchID, cids[0], 0, owner.ID)
	noErr(t, err)
	if unread() != 2 {
		t.Fatalf("read again, the mark goes: %d", unread())
	}
	// as does an answer
	noErr(t, a.MarkStoreChat(ctx, s.branchID, cids[0], owner.ID, true))
	_, err = a.ChatSend(ctx, bIM, fmt.Sprintf("c_%d", cids[0]), &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "ok", ClientID: "rr-mk-ans"})
	noErr(t, err)
	if unread() != 2 {
		t.Fatalf("answered, the mark goes: %d", unread())
	}
	wantCode(t, a.MarkStoreChat(ctx, s.branchID, -1, owner.ID, true), "NOT_FOUND")

	noErr(t, a.MarkStoreChat(ctx, s.branchID, cids[0], owner.ID, true))
	n, err := a.ReadAllStoreChats(ctx, s.branchID, owner.ID, nil)
	noErr(t, err)
	if n != 3 || unread() != 0 {
		t.Fatalf("read all: %d conversations, %d left", n, unread())
	}
}

// In platform support the same: the party and the platform read up to a
// message; the platform marks unread and reads all; a customer or a store
// sees "客服已读", never who.
func TestReadSupport(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	cid, _ := customer(t)
	cIM := fmt.Sprintf("c_%d", cid)
	q1, err := a.ChatSend(ctx, cIM, app.PlatformParty, nil, app.ChatSendIn{Text: "退款没到", ClientID: "rr-sp-1"})
	noErr(t, err)
	q2, err := a.ChatSend(ctx, cIM, app.PlatformParty, nil, app.ChatSendIn{Text: "订单 123", ClientID: "rr-sp-2"})
	noErr(t, err)
	r, err := a.ReadSupport(ctx, cIM, true, q1.Seq, admin.ID)
	noErr(t, err)
	if r.ReadID != q1.Seq || r.Unread != 1 {
		t.Fatalf("the platform read the first: %+v", r)
	}
	rc, err := a.ChatReceipt(ctx, cIM, app.PlatformParty, q1.ClientMsgID)
	noErr(t, err)
	if !rc.Read || rc.At == nil || rc.By != "" {
		t.Fatalf("the customer sees it read, not by whom: %+v", rc)
	}
	rc, err = a.ChatReceipt(ctx, app.PlatformParty, cIM, q1.ClientMsgID)
	noErr(t, err)
	if rc.Mine || !rc.Read || rc.By == "" {
		t.Fatalf("the platform sees which of them read: %+v", rc)
	}
	rc, err = a.ChatReceipt(ctx, cIM, app.PlatformParty, q2.ClientMsgID)
	noErr(t, err)
	if rc.Read {
		t.Fatalf("the second waits: %+v", rc)
	}

	unread := func() int {
		return countOf(t, `SELECT count(*) FROM support_threads WHERE party=$1 AND (platform_unread > 0 OR platform_marked_at IS NOT NULL)`, cIM)
	}
	_, err = a.ReadSupport(ctx, cIM, true, 0, admin.ID)
	noErr(t, err)
	if unread() != 0 {
		t.Fatal("all read")
	}
	noErr(t, a.MarkSupport(ctx, cIM, admin.ID, true))
	if unread() != 1 {
		t.Fatal("marked unread")
	}
	l, err := a.AdminSupport(ctx, app.SupportFilter{Unread: true})
	noErr(t, err)
	var marked *app.ReadMark
	for _, r := range l.Chats {
		if r.Party == cIM {
			marked = r.Marked
		}
	}
	if marked == nil || marked.By == "" {
		t.Fatalf("the platform's list keeps the marked one, and who marked it: %+v", l.Chats)
	}
	_, err = a.ReadAllSupport(ctx, admin.ID)
	noErr(t, err)
	if unread() != 0 {
		t.Fatal("read all takes marks away")
	}

	// the platform's answer: the customer reads it up to there
	ans, err := a.ChatSend(ctx, app.PlatformParty, cIM, &app.ChatStaff{ID: admin.ID, Name: "客服"}, app.ChatSendIn{Text: "已退", ClientID: "rr-sp-3"})
	noErr(t, err)
	r, err = a.ReadSupport(ctx, cIM, false, 0, 0)
	noErr(t, err)
	if r.ReadID != ans.Seq || r.Unread != 0 {
		t.Fatalf("the customer read the answer: %+v", r)
	}
	rc, err = a.ChatReceipt(ctx, app.PlatformParty, cIM, ans.ClientMsgID)
	noErr(t, err)
	if !rc.Mine || !rc.Read || rc.At == nil {
		t.Fatalf("the platform sees the customer read: %+v", rc)
	}
}

// "全部标为已读" on the customer's list reads every conversation in view and
// takes the customer's own marks away (docs/READ_RECEIPT_DESIGN.md §9).
func TestReadAllInbox(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	admin := adminActor(t)
	_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "hi", ClientID: "rr-in-1"})
	noErr(t, err)
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "hello", ClientID: "rr-in-2"})
	noErr(t, err)
	_, err = a.ChatSend(ctx, app.PlatformParty, cIM, &app.ChatStaff{ID: admin.ID, Name: "客服"}, app.ChatSendIn{Text: "welcome", ClientID: "rr-in-3"})
	noErr(t, err)
	in, err := a.CustomerInbox(ctx, cid, nil)
	noErr(t, err)
	if in.Unread < 2 {
		t.Fatalf("two to read: %d", in.Unread)
	}
	n, err := a.ReadAllInbox(ctx, cid, nil, false)
	noErr(t, err)
	in, err = a.CustomerInbox(ctx, cid, nil)
	noErr(t, err)
	if n < 2 || in.Unread != 0 {
		t.Fatalf("read all: %d conversations, %d left", n, in.Unread)
	}
	for _, r := range in.Rows {
		if r.Unread != 0 || r.Marked {
			t.Fatalf("a row left unread: %+v", r)
		}
	}
}
