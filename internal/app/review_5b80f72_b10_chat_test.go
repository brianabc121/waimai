package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 10: the store's chat and the rider's conversation
// (B19). docs/DESIGN.md §27.

// B19-1, B19-2: the store's answer while closed leaves the customer's
// message unread at the store, and the first word of someone at the store
// after it is told to the customer.
func TestReviewB10ClosedAnswer(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET paused=true, chat_auto_reply_on=true, chat_auto_reply='' WHERE id=$1`, s.branchID)
	noErr(t, err)
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "还有鱼头吗？", ClientID: "b19-1"})
	noErr(t, err)
	var thread int64
	var storeUnread, customerUnread, autos int
	var storeRead int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id, store_unread, customer_unread, store_read_id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`,
		s.branchID, cid).Scan(&thread, &storeUnread, &customerUnread, &storeRead))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages WHERE thread_id=$1 AND sender='store'`, thread).Scan(&autos))
	if autos != 1 || customerUnread != 1 {
		t.Fatalf("the answer while closed: %d messages, customer unread %d", autos, customerUnread)
	}
	if storeUnread != 1 || storeRead != 0 {
		t.Fatalf("the store read the customer's words by answering while closed: unread %d, read up to %d", storeUnread, storeRead)
	}
	alerts := func(to string) int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='chat_alert' AND (payload->>'thread_id')::bigint=$1 AND payload->>'to'=$2`,
			thread, to).Scan(&n))
		return n
	}
	if alerts("store") != 1 || alerts("customer") != 0 {
		t.Fatalf("reminders: store %d, customer %d", alerts("store"), alerts("customer"))
	}
	// in the morning someone at the store answers: the customer is told
	owner := ownerOf(t, s.branchID)
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "有的，给您留一份", ClientID: "b19-2"})
	noErr(t, err)
	if alerts("customer") != 1 || alerts("sms") != 1 {
		t.Fatalf("the answer of someone at the store after the closed answer: customer %d, sms %d", alerts("customer"), alerts("sms"))
	}
}

// B19-3, B19-11: a store conversation the customer deleted is found again
// for what came after; voice messages and videos are found and counted.
func TestReviewB10FindAfterHidden(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, cid, s.branchID).Scan(&thread))
	tag := uniq("h")
	put := func(sender, kind, body string, minsAgo int) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `INSERT INTO chat_messages (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
			VALUES ($1, $2, $3, $4, $5, $5, now() - make_interval(mins => $6))`, thread, sender, kind, body, uniq(tag), minsAgo)
		noErr(t, err)
	}
	put("customer", "text", "以前的话 "+tag, 30)
	_, err := a.DB.Exec(ctx, `UPDATE chat_threads SET customer_hidden_at = now() - interval '20 minutes' WHERE id=$1`, thread)
	noErr(t, err)
	put("store", "text", "新消息 "+tag, 10)
	put("customer", "voice", "tokv"+tag, 9)
	put("store", "video", "tokm"+tag, 8)
	put("store", "image", "toki"+tag, 7)

	found, err := a.FindInConvs(ctx, cid, app.ConvFind{Q: tag})
	noErr(t, err)
	if len(found.Hits) != 1 || found.Hits[0].Text != "新消息 "+tag {
		t.Fatalf("after deleting, the new words: %+v", found.Hits)
	}
	found, err = a.FindInConvs(ctx, cid, app.ConvFind{Type: "voice", Kind: app.InboxStore, ID: thread})
	noErr(t, err)
	if len(found.Hits) != 1 || found.Hits[0].What != "voice" || found.Hits[0].URL != "/api/v1/chat-media/tokv"+tag {
		t.Fatalf("voice: %+v", found.Hits)
	}
	found, err = a.FindInConvs(ctx, cid, app.ConvFind{Type: "photo", Kind: app.InboxStore, ID: thread})
	noErr(t, err)
	if len(found.Hits) != 2 || found.Hits[0].URL != "/api/v1/chat-images/toki"+tag || found.Hits[1].URL != "/api/v1/chat-media/tokm"+tag {
		t.Fatalf("pictures and videos: %+v", found.Hits)
	}
	n, _, err := a.CountInConv(ctx, cid, app.InboxStore, thread)
	noErr(t, err)
	if n.Photos != 2 {
		t.Fatalf("counted %+v", n)
	}
}

// B19-4: a translation of a rider's conversation that fails for good can be
// asked again; a message taken back is not translated.
func TestReviewB10RiderTranslationFails(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := app.New(testApp.DB, "test-secret")
	o, cust := riderChatOrder(t, s)
	noErr(t, a.RunJobs(ctx))
	tr := &markTranslator{fail: true}
	a.Translator = tr
	cu := app.RiderChatViewer{CustomerID: cust, Lang: "zh"}
	r1 := app.RiderChatViewer{RiderID: s.rider1, Lang: "en"}
	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "请放前台"})
	noErr(t, err)
	st, err := a.RiderChatTranslate(ctx, r1, o.ID, m.ID)
	noErr(t, err)
	if !st.Pending {
		t.Fatalf("asked: %+v", st)
	}
	// the last of its tries
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET attempts=4, run_at=now() WHERE kind='rider_chat_tr' AND (payload->>'order_id')::bigint=$1 AND status='pending'`, o.ID)
	noErr(t, err)
	_ = a.RunJobs(ctx)
	var marked bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(tr ? 'en', false) FROM rider_messages WHERE id=$1`, m.ID).Scan(&marked))
	if marked {
		t.Fatal("after the last try the message stays 翻译中")
	}
	st, err = a.RiderChatTranslate(ctx, r1, o.ID, m.ID)
	noErr(t, err)
	var waiting int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='rider_chat_tr' AND (payload->>'order_id')::bigint=$1 AND status='pending'`, o.ID).Scan(&waiting))
	if !st.Pending || waiting != 1 {
		t.Fatalf("asked again: %+v, %d waiting", st, waiting)
	}

	// taken back before its translation ran: not translated
	tr.fail = false
	gone, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "密码 4321"})
	noErr(t, err)
	_, err = a.RiderChatTranslate(ctx, r1, o.ID, gone.ID)
	noErr(t, err)
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, gone.ID))
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='rider_chat_tr' AND (payload->>'order_id')::bigint=$1 AND status='pending'`, o.ID)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	var kept string
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(tr->>'en', '') FROM rider_messages WHERE id=$1`, gone.ID).Scan(&kept))
	if kept != "" {
		t.Fatalf("a message taken back was translated: %q", kept)
	}
}

// B19-5: "正在输入…" in a rider's conversation after the delivery, while
// messages can still go.
func TestReviewB10RiderTypingAfterDelivery(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	heard := hearTyping(t)
	o, cid := riderChatOrder(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '10 minutes' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	noErr(t, a.RiderChatTyping(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID))
	ev := heard(3 * time.Second)
	if ev == nil || len(ev.RiderIDs) != 1 || ev.RiderIDs[0] != s.rider1 || ev.Typing.ID != o.ID {
		t.Fatalf("the rider heard %+v", ev)
	}
}

// B19-6: a message is taken back by its own sender's id, though the other
// side sent one with the same id.
func TestReviewB10RecallOwnByID(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "在吗", ClientID: "same-1"})
	noErr(t, err)
	sent, err := a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "价格写错了", ClientID: "same-1"})
	noErr(t, err)
	if sent.SendID != bIM || sent.TextElem == nil || sent.TextElem.Content != "价格写错了" {
		t.Fatalf("the store's message as kept: %+v", sent)
	}
	noErr(t, a.ChatRecall(ctx, bIM, cIM, "same-1"))
	rows, err := a.DB.Query(ctx, `SELECT m.sender, m.recalled_at IS NOT NULL FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.branch_id=$1 AND t.customer_id=$2 ORDER BY m.id`, s.branchID, cid)
	noErr(t, err)
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var who string
		var gone bool
		noErr(t, rows.Scan(&who, &gone))
		got[who] = gone
	}
	if !got["store"] || got["customer"] {
		t.Fatalf("taken back: %v", got)
	}
	// the customer cannot take back the store's
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "O"}, app.ChatSendIn{Text: "只有我的", ClientID: "only-store"})
	noErr(t, err)
	wantCode(t, a.ChatRecall(ctx, cIM, bIM, "only-store"), "FORBIDDEN")
}

// B19-8: pinning a rider's conversation that went into the archive by itself
// brings it out, pinned.
func TestReviewB10PinArchived(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cust := riderChatOrder(t, s)
	_, err := a.RiderChatSend(ctx, app.RiderChatViewer{CustomerID: cust}, o.ID, app.RiderChatInput{Kind: "text", Text: "thanks", ClientID: "pa1"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '2 days' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	on := true
	noErr(t, a.SetInboxPref(ctx, cust, app.InboxRider, o.ID, app.InboxPrefIn{Pin: &on}))
	in, err := a.CustomerInbox(ctx, cust, nil)
	noErr(t, err)
	for _, r := range in.Rows {
		if r.Kind == app.InboxRider && r.Key == o.OrderNo {
			if !r.Pinned || r.Archived {
				t.Fatalf("pinned: %+v", r)
			}
			return
		}
	}
	t.Fatalf("the conversation is not in the inbox: %+v", in.Rows)
}

// B19-9: a rider's message taken back shows nothing of what it quoted.
func TestReviewB10RecalledQuoteGone(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cust := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: cust}, app.RiderChatViewer{RiderID: s.rider1}
	first, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "leave it at the door", ClientID: "q1"})
	noErr(t, err)
	ans, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "no", ClientID: "q2", Reply: first.ID})
	noErr(t, err)
	noErr(t, a.RiderChatRecall(ctx, r1, o.ID, ans.ID))
	for _, v := range []app.RiderChatViewer{cu, r1, {BranchID: s.branchID}} {
		view, err := a.RiderChat(ctx, v, o.ID, 0)
		noErr(t, err)
		for _, m := range view.Messages {
			if m.ID == ans.ID && (!m.Recalled || m.Reply != nil) {
				t.Fatalf("taken back, read by %+v: %+v %+v", v, m, m.Reply)
			}
		}
	}
}

// B19-12: a rider-chat message kept already is answered as kept when sent
// again after the conversation closed.
func TestReviewB10RiderResendAfterClose(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cust := riderChatOrder(t, s)
	cu := app.RiderChatViewer{CustomerID: cust}
	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "rs1"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '5 hours' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	again, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "rs1"})
	noErr(t, err)
	if again.ID != m.ID {
		t.Fatalf("sent again: %d, kept %d", again.ID, m.ID)
	}
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "one more", ClientID: "rs2"})
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	// someone else's order: nothing of it
	stranger, _ := customer(t)
	_, err = a.RiderChatSend(ctx, app.RiderChatViewer{CustomerID: stranger}, o.ID, app.RiderChatInput{Kind: "text", Text: "x", ClientID: "rs1"})
	wantCode(t, err, "NOT_FOUND")
}

// B19-10: a text a new store's daily cap held back is not marked sent, and
// one goes once the day has turned.
func TestReviewB10RiderTextCap(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := app.New(testApp.DB, "test-secret")
	// what earlier tests queued runs first and the saved keys are read now:
	// a job that reads them again (freshSettings, the message assistant's)
	// would put the configured sender back in the middle of the test, the
	// text then going nowhere (as fakePushOn)
	noErr(t, a.RunJobs(ctx))
	noErr(t, a.ReloadSettings(ctx))
	sms := &fakeSMS{}
	a.SMS = sms
	o, cust := riderChatOrder(t, s)
	noErr(t, a.RunJobs(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE branches SET notify_sms=true WHERE id=$1`, s.branchID)
	noErr(t, err)
	// a store new on the platform, its texts of the day used up
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET source='self', reviewed_at=NULL, new_until=now() + interval '10 days'
		WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO store_sms_days (branch_id, day, sent) SELECT id, (now() AT TIME ZONE timezone)::date, 1000000
		FROM branches WHERE id=$1`, s.branchID)
	noErr(t, err)
	r1, cu := app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{CustomerID: cust}
	due := func() {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='rider_chat_alert' AND (payload->>'order_id')::bigint=$1 AND status='pending'`, o.ID)
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
	}
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "I'm downstairs", ClientID: "tc1"})
	noErr(t, err)
	due()
	var marked bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT sms_sent FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&marked))
	if marked || len(sms.sent) != 0 {
		t.Fatalf("held back by the cap: marked %v, sent %v", marked, sms.sent)
	}
	// the next day
	_, err = a.DB.Exec(ctx, `DELETE FROM store_sms_days WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.RiderChatRead(ctx, cu, o.ID, 0)
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "still here", ClientID: "tc2"})
	noErr(t, err)
	due()
	if len(sms.sent) != 1 {
		t.Fatalf("the next day: %v", sms.sent)
	}
}
