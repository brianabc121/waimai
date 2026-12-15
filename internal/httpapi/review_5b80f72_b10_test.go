package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 10, what needs the assistant and the chat's
// reminders of this package (docs/DESIGN.md §27).

// B19-7: a message the assistant took never counted unread at the store, so
// taking it back takes nothing off what the store has unread.
func TestReviewB10RecallQuietMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	// before the assistant: unread at the store
	if why := talk(t, cIM, bIM, "老板在吗", "", "rq-1"); why != "" {
		t.Fatal(why)
	}
	thread := threadOf(t, f.branchID, custID)
	unread := func() int {
		t.Helper()
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT store_unread FROM chat_threads WHERE id=$1`, thread).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := unread(); n != 1 {
		t.Fatalf("unread before the assistant: %d", n)
	}
	assistOn(t, admin, nil)
	if why := talk(t, cIM, bIM, "我的订单少送了一个卤蛋", "", "rq-2"); why != "" {
		t.Fatal(why)
	}
	if c := caseOf(t, "store", thread); c == nil || c.status != "active" {
		t.Fatalf("the assistant took it: %+v", c)
	}
	if n := unread(); n != 1 {
		t.Fatalf("the assistant's message counted: %d", n)
	}
	if err := a.ChatRecall(ctx, cIM, bIM, "rq-2"); err != nil {
		t.Fatal(err)
	}
	if n := unread(); n != 1 {
		t.Fatalf("taking back the assistant's message took the first one off: %d unread", n)
	}
}

// B19-10: a text a new store's daily cap held back is not marked sent for
// the order; once the day has turned, the next message texts.
func TestReviewB10ChatTextCap(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	push, sms := &fakePush{}, &fakeSMS{}
	oldSMS, oldPush := a.SMS, a.Push
	a.SMS, a.Push = sms, map[string]app.PushSender{"web": push}
	t.Cleanup(func() { a.SMS, a.Push = oldSMS, oldPush })
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	owner := login(t, f.owner)
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	f.order(t, cust)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE branches SET notify_sms=true WHERE id=$1`, f.branchID)
	// a store new on the platform, its texts of the day used up
	exec(`UPDATE merchants SET source='self', reviewed_at=NULL, new_until=now() + interval '10 days'
		WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, f.branchID)
	exec(`INSERT INTO store_sms_days (branch_id, day, sent) SELECT id, (now() AT TIME ZONE timezone)::date, 1000000 FROM branches WHERE id=$1`, f.branchID)
	due := func() {
		t.Helper()
		exec(`UPDATE jobs SET run_at=now() WHERE kind='chat_alert' AND status='pending'`)
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sms.sent = nil // the sign-in's code
	if why := say(t, bIM, cIM, "we are out of rice", ownerID); why != "" {
		t.Fatal(why)
	}
	due()
	var marked *int64
	if err := a.DB.QueryRow(ctx, `SELECT sms_order_id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, f.branchID, custID).Scan(&marked); err != nil {
		t.Fatal(err)
	}
	if marked != nil || len(sms.sent) != 0 {
		t.Fatalf("held back by the cap: marked %v, sent %v", marked, sms.sent)
	}
	// the next day
	exec(`DELETE FROM store_sms_days WHERE branch_id=$1`, f.branchID)
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	if why := say(t, bIM, cIM, "noodles instead?", ownerID); why != "" {
		t.Fatal(why)
	}
	due()
	if len(sms.sent) != 1 {
		t.Fatalf("the next day: %v", sms.sent)
	}
}

// B22a-1: trying platform support with a kind the assistant does not take
// hands it on as unsure, as a real conversation does, instead of failing.
func TestReviewB10TrySupportNotTaken(t *testing.T) {
	admin := adminClient(t)
	assistOn(t, admin, nil)
	tr := admin.want(200, "", "POST", "/admin/assistant/try", map[string]any{"messages": []map[string]string{
		{"from": "customer", "text": "stubnottaken 帮我查一下"}}})
	if tr["handed"] != "unsure" {
		t.Fatalf("handed on: %v", tr)
	}
}

// B22a-3: a card of a sending is no one at the store writing: the
// assistant still takes the customer's next words.
func TestReviewB10SendingNotStaff(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	if why := talk(t, cIM, bIM, "你好", "", "sn-1"); why != "" {
		t.Fatal(why)
	}
	thread := threadOf(t, f.branchID, custID)
	// the store's sending of cards, and its closed answer, a moment ago
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_messages (thread_id, sender, kind, body, sent_at, promo, ex, im_msg_id) VALUES
		($1, 'store', 'cards', '', now(), true, '{"send": 7}', $2),
		($1, 'store', 'text', '本店已打烊', now(), false, '{"auto": true}', $3)`, thread, fmt.Sprintf("sn-send-%d", thread), fmt.Sprintf("sn-auto-%d", thread)); err != nil {
		t.Fatal(err)
	}
	assistOn(t, admin, nil)
	if why := talk(t, cIM, bIM, "我的订单少送了一个卤蛋", "", "sn-2"); why != "" {
		t.Fatal(why)
	}
	if c := caseOf(t, "store", thread); c == nil || c.status != "active" {
		t.Fatalf("the assistant takes it: %+v", c)
	}
}

// B22a-4: the clock does not hand on an inquiry the customer just wrote to.
func TestReviewB10SweepAfterCustomerWrote(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	talk(t, cIM, bIM, "我想预订 8 人", "", "sw-1")
	assistDue(t)
	thread := threadOf(t, f.branchID, custID)
	if c := caseOf(t, "store", thread); c.status != "confirming" {
		t.Fatalf("recap: %+v", c)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET updated_at = now() - interval '11 minutes' WHERE thread_id=$1 AND kind='store'`, thread); err != nil {
		t.Fatal(err)
	}
	talk(t, cIM, bIM, "改成 10 人", "", "sw-2")
	if _, err := a.AssistSweep(ctx); err != nil {
		t.Fatal(err)
	}
	if c := caseOf(t, "store", thread); c.status == "pending" {
		t.Fatalf("handed on while the answer was coming: %+v", c)
	}
}

// B22a-5: a health word in an earlier message of the same burst hands the
// inquiry on at once, with the emergency line.
func TestReviewB10EarlierHealthWord(t *testing.T) {
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	talk(t, cIM, bIM, "我吃完你们的饭食物中毒了", "", "hw-1")
	talk(t, cIM, bIM, "怎么办", "", "hw-2")
	assistDue(t)
	thread := threadOf(t, f.branchID, custID)
	if c := caseOf(t, "store", thread); c.status != "pending" || c.reason != "sensitive" || !c.urgent {
		t.Fatalf("to the staff at once: %+v", c)
	}
}

// B22a-9: given back to the assistant, the customer's unanswered words get
// its answer.
func TestReviewB10ResumeAnswers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner := login(t, f.owner)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", f.branchID)
	talk(t, cIM, bIM, "我想预订 8 人", "", "rs-1")
	assistDue(t)
	thread := threadOf(t, f.branchID, custID)
	c := caseOf(t, "store", thread)
	caseURL := fmt.Sprintf("/merchant/branches/%d/assist-cases/%d", f.branchID, c.id)
	talk(t, cIM, bIM, "改成 10 人", "", "rs-2")
	owner.want(200, "", "POST", caseURL, map[string]string{"do": "take"})
	assistDue(t) // its job finds the staff on it
	bots := func() int {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages WHERE thread_id=$1 AND bot`, thread).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := bots()
	if v := owner.want(200, "", "POST", caseURL, map[string]string{"do": "resume"}); v["status"] != "active" {
		t.Fatalf("resume: %v", v)
	}
	assistDue(t)
	if n := bots(); n != before+1 {
		t.Fatalf("the assistant answers the words left: %d → %d", before, n)
	}
}
