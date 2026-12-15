package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// Review 5b80f72, batch 4 中 (permissions and privacy): the message
// assistant over the chat.

// B22a-2: the card for the staff sums a long conversation up as the
// inquiry's call: the store's usage and route, the customer's details hidden.
func TestCardSummaryCallsAreTheInquirys(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	watchSends(t)
	assistOn(t, adminClient(t), nil)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	bIM, cIM := fmt.Sprintf("b_%d", f.branchID), fmt.Sprintf("c_%d", custID)
	for i := 1; i <= 14; i++ {
		if why := talk(t, cIM, bIM, fmt.Sprintf("第%d个问题，奶茶可以少糖吗", i), "", fmt.Sprintf("roll-%d", i)); why != "" {
			t.Fatal(why)
		}
	}
	if why := talk(t, cIM, bIM, "转人工", "", "roll-h"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	thread := threadOf(t, f.branchID, custID)
	if c := caseOf(t, "store", thread); c == nil || !c.hasSummary {
		t.Fatalf("handed on with a card: %+v", c)
	}
	var ours, astray int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE feature='chat_assistant' AND branch_id=$1 AND ref_id=$2),
			count(*) FILTER (WHERE feature<>'chat_assistant' OR branch_id IS NULL)
		FROM ai_calls WHERE step='rolling' AND created_at > now() - interval '5 minutes'`, f.branchID, thread).Scan(&ours, &astray); err != nil {
		t.Fatal(err)
	}
	if ours == 0 || astray != 0 {
		t.Fatalf("the long conversation is summed up as the inquiry's: %d, %d not", ours, astray)
	}
}

// B22a-11: "忘掉我的信息" opens an inquiry of its own when none is open; it
// is not one of the conversation's (or the store's) inquiries of the day.
func TestForgetMeIsNotOneOfTheDaysInquiries(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	watchSends(t)
	assistOn(t, adminClient(t), nil)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	bIM, cIM := fmt.Sprintf("b_%d", f.branchID), fmt.Sprintf("c_%d", custID)
	for i := 0; i < 6; i++ {
		if why := talk(t, cIM, bIM, "忘掉我的信息", "", fmt.Sprintf("fg-%d", i)); why != "" {
			t.Fatal(why)
		}
		memoryDue(t)
	}
	thread := threadOf(t, f.branchID, custID)
	count := func() (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_cases WHERE kind='store' AND thread_id=$1`, thread).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	forgets := count()
	if forgets < 5 {
		t.Fatalf("each answered by the code: %d", forgets)
	}
	if why := talk(t, cIM, bIM, "你们几点关门", "", "fg-q"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	if n := count(); n != forgets+1 {
		t.Fatalf("the question still gets the assistant: %d inquiries after %d", n, forgets)
	}
}

// B22b-20: the platform deleting all a customer's support memories holds
// against a reading of an inquiry under way, as a store's does.
func TestSupportForgetAllHoldsAgainstAReading(t *testing.T) {
	ctx := context.Background()
	watchSends(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	sup := verifiedCustomer(t)
	supID := int64(sup.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := talk(t, fmt.Sprintf("c_%d", supID), "p_1", "我不要香菜，stubunsure", "", "sf-1"); why != "" {
		t.Fatal(why)
	}
	memoryDue(t)
	var sthread int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party=$1`, fmt.Sprintf("c_%d", supID)).Scan(&sthread); err != nil {
		t.Fatal(err)
	}
	sc := caseOf(t, "support", sthread)
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/support/c_%d/memories", supID), nil)
	// the inquiry is finished after: its reading writes nothing back
	admin.want(200, "", "POST", fmt.Sprintf("/admin/support/c_%d/cases/%d", supID, sc.id), map[string]string{"do": "done"})
	memoryDue(t)
	if ms := memoriesOf(t, 0, supID); len(ms) != 0 {
		t.Fatalf("deleted, and back again: %+v", ms)
	}
}
