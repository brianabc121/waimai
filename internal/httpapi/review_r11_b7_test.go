package httpapi_test

import (
	"fmt"
	"testing"
)

// Review 21f1e0c (R11), batch 7.

// B31+B32-6: a meeting place that is not a number ("NaN" is one to
// ParseFloat, and passes every comparison) is refused: the answer with it
// in could not be written, and the panel had 200 and nothing.
func TestReviewR11B7SwapOptionsNotANumber(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	path := fmt.Sprintf("/merchant/branches/%d/riders/%d/swap-options", f.branchID, f.riderID)
	for _, q := range []string{"?meet_lat=NaN&meet_lng=121", "?meet_lat=14.5&meet_lng=nan", "?meet_lat=Inf&meet_lng=121"} {
		owner.want(422, "VALIDATION", "GET", path+q, nil)
	}
}

// B31+B32-11: any words in X-Approval were taken for an approval by the
// estimate of a void: it said the goods already made could go back, and
// the void that followed was refused. Now the estimate is as the void
// would be: words that are no approval are as none brought.
func TestReviewR11B7VoidQuoteLooksAtTheApproval(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	_, line := startedLine(t, f, owner, desk)
	path := "/merchant/order-items/" + line + "/void-quote"
	needs := func(step string, headers ...string) bool {
		t.Helper()
		out := desk.want(200, "", "POST", path, map[string]any{"qty": 1}, headers...)
		v, ok := out["needs_approval"].(bool)
		if !ok {
			t.Fatalf("%s: no needs_approval in %v", step, out)
		}
		return v
	}
	if !needs("nothing brought") {
		t.Fatal("the cashier may void made goods without anyone's word")
	}
	if !needs("words that are no approval", "X-Approval", "anything") {
		t.Fatal("any words in X-Approval were an approval to the estimate")
	}
	// an approval for something else is none either
	other := approvalFor(t, owner, desk, f.branchID, "order.cancel")
	if !needs("an approval to cancel", "X-Approval", other) {
		t.Fatal("an approval to cancel was one to void to the estimate")
	}
	tok := approvalFor(t, owner, desk, f.branchID, "order.void")
	if needs("the approval", "X-Approval", tok) {
		t.Fatal("the estimate asks for an approval that was brought")
	}
	// looked at, not used: the void itself takes it
	desk.want(200, "", "POST", "/merchant/order-items/"+line+"/void", map[string]any{"qty": 1, "reason": "上太慢"}, "X-Approval", tok)
}
