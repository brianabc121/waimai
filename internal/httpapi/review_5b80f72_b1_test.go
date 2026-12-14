package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review of main 5b80f72 (2026-12-14), batch 1: order money, over HTTP.

// B30-1: the bill's Excel file shows an item promotion as the page does. Hand
// numbers: a tea 69.00 with "tea 20% off" is 13.80 off; the row and the
// total row both say 13.80 under the promotions, and the summary names the
// kind.
func TestBillExportShowsItemPromotions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id, err := a.SavePromotion(ctx, f.branchID, 0, app.PromotionInput{Name: "茶8折", Kind: "dish_percent", Value: 2000,
		ItemIDs: []int64{f.itemID}, AppliesDelivery: true, AppliesPickup: true}, app.Actor{Type: "system"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetPromotionStatus(ctx, f.branchID, id, "active", app.Actor{Type: "system"}); err != nil {
		t.Fatal(err)
	}
	orderID, _ := f.order(t, verifiedCustomer(t))
	if _, err := a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status='delivered', completed_at=now()
		WHERE id=$1`, orderID); err != nil {
		t.Fatal(err)
	}
	owner := login(t, f.owner)
	today := time.Now().In(time.FixedZone("", 8*3600)).Format("2006-01-02")
	url := fmt.Sprintf("/merchant/branches/%d/bills?from=%s&to=%s", f.branchID, today, today)
	page := owner.want(200, "", "GET", url, nil)
	if sum := page["sum"].(map[string]any); sum["dish_promotion"].(float64) != 1380 {
		t.Fatalf("the page's total: %v, hand-worked 13.80 of item promotions", sum)
	}
	st, _, body := owner.raw(url + "&format=xlsx&lang=zh")
	if st != 200 {
		t.Fatalf("the file: %d", st)
	}
	_, sh := sheets(t, body)
	if len(sh) != 2 {
		t.Fatalf("%d sheets", len(sh))
	}
	if n := strings.Count(sh[0], "<v>13.8</v>"); n != 2 {
		t.Fatalf("13.80 is in the orders sheet %d times, want in the row and in the total", n)
	}
	if !strings.Contains(sh[1], "商品活动") {
		t.Fatalf("the summary does not name the item promotion")
	}
}
