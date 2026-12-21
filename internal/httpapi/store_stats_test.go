package httpapi_test

import (
	"fmt"
	"strings"
	"testing"
)

// 店铺统计 over HTTP (docs/FAIL_WASTE_STATS_DESIGN.md §4.1): who may see it
// (report.view: the owner and managers, not the desk), other merchants see
// nothing, each block downloads as Excel, a period that is not one is
// refused.
func TestStoreStatsOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	base := fmt.Sprintf("/merchant/branches/%d/stats", f1.branchID)
	owner, owner2, cashier := login(t, f1.owner), login(t, f2.owner), login(t, f1.cashier)

	for _, p := range []string{"/overview?period=today", "/waste?period=today", "/failed?period=today", "/waste/docs?reason=1&period=today"} {
		cashier.want(403, "FORBIDDEN", "GET", base+p, nil)
		owner2.want(404, "NOT_FOUND", "GET", base+p, nil)
	}
	w := owner.want(200, "", "GET", base+"/waste", nil)
	per := w["period"].(map[string]any)
	if per["period"] != "month" || per["currency"] == "" || per["store"] == "" || w["costs"] != true {
		t.Fatalf("the waste of this month: %v", w)
	}
	// a store keeping no stock: the goods at their price
	if w["stock"] != false || w["goods"] == nil {
		t.Fatalf("no stock: %v", w)
	}
	fl := owner.want(200, "", "GET", base+"/failed?period=last_month", nil)
	if fl["fails"] != float64(0) || fl["money"] != true || fl["period"].(map[string]any)["period"] != "last_month" {
		t.Fatalf("failed deliveries: %v", fl)
	}
	ov := owner.want(200, "", "GET", base+"/overview?period=yesterday", nil)
	if ov["money"] != true || ov["count"] == nil || ov["total"] == nil || len(ov["days"].([]any)) != 1 ||
		ov["period"].(map[string]any)["period"] != "yesterday" {
		t.Fatalf("the overview of yesterday: %v", ov)
	}
	owner.want(422, "VALIDATION", "GET", base+"/overview?period=year", nil)
	owner.want(422, "VALIDATION", "GET", base+"/waste?period=quarter", nil)
	owner.want(422, "VALIDATION", "GET", base+"/failed?period=custom&from=2026-12-10&to=2026-12-01", nil)

	for _, c := range []struct{ path, sheet, words string }{
		{"/overview?period=month&format=xlsx&lang=zh", "商品", "营业额"},
		{"/waste?period=week&format=xlsx&lang=zh", "合计", "损耗合计"},
		{"/failed?period=week&format=xlsx&lang=en", "Summary", "Failed deliveries"},
	} {
		status, hdr, body := owner.raw(base + c.path)
		if status != 200 || !strings.Contains(hdr.Get("Content-Disposition"), ".xlsx") {
			t.Fatalf("%s: %d %v", c.path, status, hdr)
		}
		book, sh := sheets(t, body)
		if !strings.Contains(book, c.sheet) || !strings.Contains(sh[0], c.words) {
			t.Fatalf("%s: %s %s", c.path, book, sh[0])
		}
	}
}
