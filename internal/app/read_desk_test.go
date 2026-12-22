package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Who at the store saw the customer's last message, and "已读未回" (seen,
// not answered for 3 minutes in opening hours; docs/READ_RECEIPT_DESIGN.md
// §6.1, §6.2), and the panel of who read beside the conversation.
func TestReadDeskStore(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	owner := ownerOf(t, s.branchID)
	_, err := a.DB.Exec(ctx, `UPDATE users SET display_name='小林' WHERE id=$1`, owner.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)

	ask, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "还有鱼头吗？", ClientID: "rd-1"})
	noErr(t, err)
	smile, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "🙂", ClientID: "rd-2"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET kind='sticker' WHERE id=$1`, smile.Seq)
	noErr(t, err)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cid).Scan(&thread))

	row := func(f app.ChatFilter) *app.ChatThread {
		t.Helper()
		l, _, err := a.StoreChats(ctx, s.branchID, f)
		noErr(t, err)
		for i := range l {
			if l[i].CustomerID == cid {
				return &l[i]
			}
		}
		return nil
	}
	waiting := func() int {
		t.Helper()
		n, err := a.StoreWaiting(ctx, s.branchID, nil)
		noErr(t, err)
		return n
	}
	// minutes pass: what happened is moved back
	later := func(d time.Duration) {
		t.Helper()
		secs := d.Seconds()
		_, err := a.DB.Exec(ctx, `UPDATE chat_messages SET sent_at = sent_at - make_interval(secs => $2) WHERE thread_id=$1`, thread, secs)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE im_reads SET at = at - make_interval(secs => $2) WHERE kind='store' AND thread_id=$1`, thread, secs)
		noErr(t, err)
	}

	if r := row(app.ChatFilter{}); r == nil || r.Seen != nil {
		t.Fatalf("nobody at the store saw it yet: %+v", r)
	}
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, 0, owner.ID)
	noErr(t, err)
	r := row(app.ChatFilter{})
	if r == nil || r.Seen == nil || r.Seen.By != "小林" || r.Seen.ID != ask.Seq || r.Seen.Waiting != 0 {
		t.Fatalf("小林 saw the question (the sticker after it asks for nothing), just now: %+v", r.Seen)
	}
	sc, err := a.StoreChatWith(ctx, s.branchID, cid, nil)
	noErr(t, err)
	if sc.Seen == nil || sc.Seen.ID != ask.Seq || sc.Seen.By != "小林" {
		t.Fatalf("the pane says it under the question: %+v", sc.Seen)
	}
	if waiting() != 0 || row(app.ChatFilter{Waiting: true}) != nil {
		t.Fatal("not 3 minutes yet")
	}

	later(5 * time.Minute)
	r = row(app.ChatFilter{})
	if r.Seen == nil || r.Seen.Waiting < 3 {
		t.Fatalf("seen 5 minutes ago and not answered: %+v", r.Seen)
	}
	if waiting() != 1 || row(app.ChatFilter{Waiting: true}) == nil {
		t.Fatal("the filter finds it")
	}
	// closed: the minutes do not count
	loc, _ := time.LoadLocation("Asia/Manila")
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	if l, err := time.LoadLocation(tz); err == nil {
		loc = l
	}
	now := time.Now().In(loc)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time=$2, close_time=$3 WHERE id=$1`, s.branchID,
		now.Add(2*time.Hour).Format("15:04"), now.Add(3*time.Hour).Format("15:04"))
	noErr(t, err)
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.Waiting != 0 || waiting() != 0 {
		t.Fatalf("the store was closed all the while: %+v", r.Seen)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)

	// the automatic answer is no answer; someone at the store answering is
	ast, err := a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "小林"}, app.ChatSendIn{Text: "您好，我是助手", ClientID: "rd-auto"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET bot=true, staff_user_id=NULL WHERE id=$1`, ast.Seq)
	noErr(t, err)
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.Waiting < 3 {
		t.Fatalf("the assistant's answer is not the store's: %+v", r.Seen)
	}
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "小林"}, app.ChatSendIn{Text: "有的", ClientID: "rd-ans"})
	noErr(t, err)
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.Waiting != 0 || waiting() != 0 {
		t.Fatalf("answered: %+v", r.Seen)
	}

	// 不用回: until the customer writes again
	again, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "谢谢", ClientID: "rd-3"})
	noErr(t, err)
	if r = row(app.ChatFilter{}); r.Seen != nil {
		t.Fatalf("the customer's last message is not seen yet: unread, no line: %+v", r.Seen)
	}
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, 0, owner.ID)
	noErr(t, err)
	later(10 * time.Minute)
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.ID != again.Seq || r.Seen.Waiting < 3 {
		t.Fatalf("谢谢 seen and waiting: %+v", r.Seen)
	}
	noErr(t, a.SkipStoreChat(ctx, s.branchID, cid))
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.Waiting != 0 {
		t.Fatalf("不用回: %+v", r.Seen)
	}
	_, err = a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "对了，要辣", ClientID: "rd-4"})
	noErr(t, err)
	_, err = a.ReadChat(ctx, "store", s.branchID, cid, 0, owner.ID)
	noErr(t, err)
	later(4 * time.Minute)
	if r = row(app.ChatFilter{}); r.Seen == nil || r.Seen.Waiting < 3 {
		t.Fatalf("the next message waits again: %+v", r.Seen)
	}
	if err := a.SkipStoreChat(ctx, s.branchID, cid+100000); err != app.ErrNotFound {
		t.Fatalf("no such conversation: %v", err)
	}

	// the panel: who of the store read, latest first; how far the customer read
	p, err := a.StoreChatReads(ctx, s.branchID, cid)
	noErr(t, err)
	if len(p.Steps) < 2 || p.Steps[0].By != "小林" || p.Steps[0].Text != "对了，要辣" || p.Steps[0].At == nil {
		t.Fatalf("the steps: %+v", p.Steps)
	}
	if p.Peer == nil || p.Peer.Text != "有的" || p.Peer.At == nil || p.Peer.By != "小林" {
		t.Fatalf("the customer read the answer (by writing again): %+v", p.Peer)
	}
	if p.Unseen != nil {
		t.Fatalf("nothing of the store's waits: %+v", p.Unseen)
	}
	_, err = a.ChatSend(ctx, bIM, cIM, &app.ChatStaff{ID: owner.ID, Name: "小林"}, app.ChatSendIn{Text: "好的，加辣", ClientID: "rd-ans2"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET online_hidden=true WHERE id=$1`, cid)
	noErr(t, err)
	p, err = a.StoreChatReads(ctx, s.branchID, cid)
	noErr(t, err)
	if p.Unseen == nil || p.Unseen.Text != "好的，加辣" || p.Peer == nil || p.Peer.At != nil {
		t.Fatalf("the customer hides when they read; the new answer waits: %+v %+v", p.Peer, p.Unseen)
	}
}

// The platform's support desk: which administrator saw it, 已读未回 always
// counting (the platform keeps no hours), 不用回, the panel (§6.1, §6.2, §10).
func TestReadDeskSupport(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	_, err := a.DB.Exec(ctx, `UPDATE users SET display_name='平台小王' WHERE id=$1`, admin.ID)
	noErr(t, err)
	cid, phone := customer(t)
	cIM := fmt.Sprintf("c_%d", cid)
	q, err := a.ChatSend(ctx, cIM, app.PlatformParty, nil, app.ChatSendIn{Text: "退款没到", ClientID: "rd-sp-1"})
	noErr(t, err)
	_, err = a.ReadSupport(ctx, cIM, true, 0, admin.ID)
	noErr(t, err)
	row := func(f app.SupportFilter) (*app.SupportRow, int) {
		t.Helper()
		f.Q = phone
		l, err := a.AdminSupport(ctx, f)
		noErr(t, err)
		for i := range l.Chats {
			if l.Chats[i].Party == cIM {
				return &l.Chats[i], l.Waiting
			}
		}
		return nil, l.Waiting
	}
	r, _ := row(app.SupportFilter{})
	if r == nil || r.Seen == nil || r.Seen.ID != q.Seq || r.Seen.By != "平台小王" || r.Seen.Waiting != 0 {
		t.Fatalf("seen by 平台小王 just now: %+v", r)
	}
	_, err = a.DB.Exec(ctx, `UPDATE im_reads SET at = at - interval '7 minutes' WHERE kind='support' AND thread_id=$1`, r.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE support_messages SET sent_at = sent_at - interval '7 minutes' WHERE thread_id=$1`, r.ID)
	noErr(t, err)
	r, n := row(app.SupportFilter{Waiting: true})
	if r == nil || r.Seen == nil || r.Seen.Waiting < 6 || n < 1 {
		t.Fatalf("waiting 7 minutes: %+v (%d)", r, n)
	}
	d, err := a.AdminSupportChat(ctx, cIM)
	noErr(t, err)
	if d.Seen == nil || d.Seen.By != "平台小王" {
		t.Fatalf("the desk's pane: %+v", d.Seen)
	}
	p, err := a.SupportReads(ctx, cIM)
	noErr(t, err)
	if len(p.Steps) != 1 || p.Steps[0].By != "平台小王" || p.Steps[0].Text != "退款没到" || p.Peer != nil {
		t.Fatalf("the panel: %+v", p)
	}
	noErr(t, a.SkipSupport(ctx, cIM))
	if r, _ = row(app.SupportFilter{}); r.Seen == nil || r.Seen.Waiting != 0 {
		t.Fatalf("不用回: %+v", r.Seen)
	}
	if r, _ = row(app.SupportFilter{Waiting: true}); r != nil {
		t.Fatal("not in the filter any more")
	}
}
