package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// review 58fcf7d M14: the shift report of a day without shifts comes out
// as Excel too, instead of crashing.
func TestReviewShiftReportWithoutShifts(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	day := time.Now().Format("2006-01-02")
	rep := fmt.Sprintf("/merchant/branches/%d/shift-report/day?day=%s", f.branchID, day)
	if r := owner.want(200, "", "GET", rep, nil); r["enabled"] == true {
		t.Fatalf("shifts on: %v", r)
	}
	code, head, data := owner.raw(rep + "&format=xlsx")
	if code != 200 || len(data) < 200 || head.Get("Content-Disposition") == "" {
		t.Fatalf("xlsx: %d, %d bytes", code, len(data))
	}
}
