package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The assistant knows the store's offers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
// §5), with the stand-in model: it says them in the pages' words, only those
// that apply to this customer, brings one up at most once an inquiry where
// the store lets it, shows cards the code checked, and an amount it worked
// out itself is held back.
func TestAssistantOffers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	staff := app.Actor{Type: "staff", ID: 1}
	promo := func(in app.PromotionInput) int64 {
		t.Helper()
		id, err := a.SavePromotion(ctx, f.branchID, 0, in, staff)
		if err == nil {
			err = a.SetPromotionStatus(ctx, f.branchID, id, "active", staff)
		}
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// what applies: ₱30 off over ₱300 for delivery and pickup, the second tea at half price,
	// and one later today (its window is not now)
	promo(app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000, AppliesDelivery: true, AppliesPickup: true})
	promo(app.PromotionInput{Name: "奶茶第二杯", Kind: "dish_second", Value: 5000, AppliesDelivery: true, AppliesPickup: true, ItemIDs: []int64{f.itemID}})
	b, err := a.BranchByID(ctx, f.branchID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(b.Timezone)
	if loc == nil {
		loc = time.UTC
	}
	later := time.Now().In(loc).Add(2 * time.Hour)
	promo(app.PromotionInput{Name: "晚市", Kind: "amount_off", Threshold: 50000, Value: 8000, AppliesDelivery: true, AppliesPickup: true,
		DailyStart: later.Format("15:04"), DailyEnd: later.Add(time.Hour).Format("15:04")})
	// what does not: dine-in only, used up, another brand's
	promo(app.PromotionInput{Scope: "dine_in", Name: "堂食", Kind: "amount_off", Threshold: 40000, Value: 4400})
	gone := promo(app.PromotionInput{Name: "抢光了", Kind: "amount_off", Threshold: 60000, Value: 6600, AppliesDelivery: true, TotalQuota: ptrInt(1)})
	if _, err := a.DB.Exec(ctx, `UPDATE promotions SET used_count=1 WHERE id=$1`, gone); err != nil {
		t.Fatal(err)
	}
	other, err := a.CreateBrand(ctx, f.branchID, staff, app.BrandInput{Name: "Other", Code: fmt.Sprintf("OB%05d", time.Now().UnixNano()/1000%100000), Delivery: true})
	if err != nil {
		t.Fatal(err)
	}
	promo(app.PromotionInput{Name: "别的品牌", Kind: "amount_off", Threshold: 70000, Value: 7700, AppliesDelivery: true, BrandIDs: []int64{other.ID}})
	batch, err := a.SaveStoreBatch(ctx, f.branchID, 0, app.CouponBatchInput{Name: "新客券", Kind: app.CouponStoreThreshold, Value: 2000, Threshold: 20000, ValidDays: 5}, staff)
	if err != nil {
		t.Fatal(err)
	}

	try := func(text string) map[string]any {
		t.Helper()
		return owner.want(200, "", "POST", "/merchant/branches/"+bid+"/assistant/try", map[string]any{"messages": []map[string]string{{"from": "customer", "text": text}}})
	}
	// 1. asked about offers: every one that applies, in the pages' words
	out := try("你们有什么优惠活动")
	reply := out["reply"].(string)
	for _, want := range []string{"满₱300减₱30", "第二件半价", "满₱500减₱80", "满₱200减₱20"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("the offers are said as the pages say them (%s): %q", want, reply)
		}
	}
	for _, not := range []string{"₱44", "₱66", "₱77"} {
		if strings.Contains(reply, not) {
			t.Fatalf("dine-in, used-up and other brands' offers are not said (%s): %q", not, reply)
		}
	}
	if !strings.Contains(reply, "每天 "+later.Format("15:04")) {
		t.Fatalf("an offer later today says when: %q", reply)
	}
	cards := list(out, "cards")
	if len(cards) != 1 || cards[0].(map[string]any)["k"] != "offer" || cards[0].(map[string]any)["text"] != "满₱300减₱30" ||
		cards[0].(map[string]any)["for"] != "both" || cards[0].(map[string]any)["go"] != "store" {
		t.Fatalf("the offer's card, written by the code: %v", cards)
	}
	if out["mentioned"] != nil && out["mentioned"] != "" {
		t.Fatalf("answering a question about offers is not bringing one up: %v", out)
	}

	// 2. asked about a product: its own offer on it, a card, and the one offer brought up;
	// in the customer's language
	if out := try("tea"); !strings.Contains(out["reply"].(string), "₱69（Second one half price）") || out["mentioned"] != "Second one half price" {
		t.Fatalf("in English: %v", out)
	}
	out = try("有 tea 吗")
	reply = out["reply"].(string)
	if !strings.Contains(reply, "tea 标价 ₱69（第二件半价）") || out["mentioned"] != "第二件半价" {
		t.Fatalf("the product's offer is brought up: %q %v", reply, out["mentioned"])
	}
	cards = list(out, "cards")
	if len(cards) != 1 || cards[0].(map[string]any)["k"] != "item" || cards[0].(map[string]any)["id"].(float64) != float64(f.itemID) ||
		cards[0].(map[string]any)["tag"] != "第二件半价" || cards[0].(map[string]any)["price"] != "₱69" || cards[0].(map[string]any)["go"] != "item" {
		t.Fatalf("the product's card: %v", cards)
	}
	// the debug page keeps each answer's cards and the offer it brought up, also when opened again
	now := admin.want(200, "", "GET", "/admin/assistant/models", nil)["config"].(map[string]any)
	run := admin.want(200, "", "POST", "/admin/assistant/debug/one", map[string]any{"kind": "store", "branch_id": f.branchID, "source": "typed",
		"messages": []map[string]string{{"from": "customer", "text": "有 tea 吗"}},
		"configs":  []any{map[string]any{"label": "现在", "models": now}, map[string]any{"label": "又一次", "models": now}}})
	again := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", int64(run["id"].(float64))), nil)
	for _, r := range list(list(again, "rows")[0].(map[string]any), "results") {
		r := r.(map[string]any)
		if cs := list(r, "cards"); len(cs) != 1 || cs[0].(map[string]any)["k"] != "item" || cs[0].(map[string]any)["price"] != "₱69" || r["mentioned"] != "第二件半价" {
			t.Fatalf("the debug page's cards and the offer brought up: %v", r)
		}
	}

	// 3. an amount it worked out itself is held back (§5.2)
	if out := try("满减活动 stubcalc"); out["held"] != "money" || strings.Contains(out["reply"].(string), "₱1") {
		t.Fatalf("an amount in no offer's words is held back: %v", out)
	}

	// 4. the store turns bringing offers up off
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": true, "mode": "instant", "idle_minutes": 3,
		"intents": []string{"order_status", "aftersale", "change_order", "product", "booking", "invoice", "store_info", "other"}, "promote": false})
	out = try("有 tea 吗")
	if out["mentioned"] != nil && out["mentioned"] != "" || strings.Contains(out["reply"].(string), "另外") {
		t.Fatalf("not brought up when the store says no: %v", out)
	}
	if !strings.Contains(out["reply"].(string), "（第二件半价）") {
		t.Fatalf("the product's own offer is still part of the product: %v", out)
	}
	// a save that leaves the setting out keeps it as it is
	set := owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": true, "mode": "instant", "idle_minutes": 3,
		"intents": []string{"order_status", "aftersale", "change_order", "product", "booking", "invoice", "store_info", "other"}})
	if set["promote"] != false {
		t.Fatalf("kept off: %v", set)
	}
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", map[string]any{"enabled": true, "mode": "instant", "idle_minutes": 3,
		"intents": []string{"order_status", "aftersale", "change_order", "product", "booking", "invoice", "store_info", "other"}, "promote": true})

	// 5. a real conversation: the customer's own coupon; brought up once an
	// inquiry, and not again in the conversation the same day
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.ClaimCoupon(ctx, f.slug, batch, custID); err != nil {
		t.Fatal(err)
	}
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	if why := talk(t, cIM, bIM, "我有什么券", "", "of-1"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	_, ex := botSays(t, im, bIM, cIM)
	thread := threadOf(t, f.branchID, custID)
	if body := lastBotText(t, "store", thread); !strings.Contains(body, "满₱200减₱20") {
		t.Fatalf("the customer's own coupon: %q", body)
	}
	// as card messages carry them: kind and number, looked up when opened (docs/CARD_MESSAGE_DESIGN.md §6.5)
	if cs, ok := ex["c"].([]any); !ok || len(cs) != 1 || cs[0].(map[string]any)["k"] == "" || cs[0].(map[string]any)["name"] != nil {
		t.Fatalf("the card goes with the message: %v", ex)
	}
	if why := talk(t, cIM, bIM, "有 tea 吗", "", "of-2"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	var mentioned string
	if err := a.DB.QueryRow(ctx, `SELECT promo_mentioned FROM assist_cases WHERE kind='store' AND thread_id=$1 ORDER BY id DESC LIMIT 1`, thread).Scan(&mentioned); err != nil {
		t.Fatal(err)
	}
	if mentioned != "第二件半价" || !strings.Contains(lastBotText(t, "store", thread), "另外，本店有活动") {
		t.Fatalf("brought up and put down: %q %q", mentioned, lastBotText(t, "store", thread))
	}
	if why := talk(t, cIM, bIM, "tea 还有吗", "", "of-3"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	if body := lastBotText(t, "store", thread); strings.Contains(body, "另外，本店有活动") {
		t.Fatalf("once an inquiry, and not again in the conversation the same day: %q", body)
	}
}

func ptrInt(n int) *int { return &n }
