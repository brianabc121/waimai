package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// cardMsg plays a card message through both callbacks with its client id.
func cardMsg(t *testing.T, from, to string, cards []map[string]any, uid int64) (string, string) {
	t.Helper()
	msgSeq++
	data, _ := json.Marshal(map[string]any{"t": "cards", "c": cards})
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	id := fmt.Sprintf("cm-%d-%d", time.Now().UnixNano(), msgSeq)
	body := map[string]any{"sendID": from, "recvID": to, "contentType": 110, "sessionType": 1, "content": string(content),
		"serverMsgID": "s" + id, "clientMsgID": id, "sendTime": time.Now().UnixMilli()}
	if uid != 0 {
		body["ex"] = fmt.Sprintf(`{"uid":%d}`, uid)
	}
	st, out := hook(t, "hook-key", "callbackBeforeSendSingleMsgCommand", body)
	if st != 200 {
		t.Fatalf("before hook: %d %v", st, out)
	}
	if out["nextCode"].(float64) != 0 {
		return "", out["errMsg"].(string)
	}
	if st, out := hook(t, "hook-key", "callbackAfterSendSingleMsgCommand", body); st != 200 {
		t.Fatalf("after hook: %d %v", st, out)
	}
	return id, ""
}

// The routes of card messages (docs/CARD_MESSAGE_DESIGN.md §13.2).
func TestCardRoutes(t *testing.T) {
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	batch, err := a.SaveStoreBatch(t.Context(), f.branchID, 0, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7}, app.Actor{Type: "staff", ID: ownerID})
	if err != nil {
		t.Fatal(err)
	}

	if why := say(t, cIM, bIM, "tea 还有吗", 0); why != "" {
		t.Fatal(why)
	}
	item := []map[string]any{{"k": "item", "id": f.itemID}}
	im1, why := cardMsg(t, cIM, bIM, item, 0)
	if why != "" {
		t.Fatal(why)
	}
	cm, why := cardMsg(t, bIM, cIM, []map[string]any{{"k": "coupon", "id": batch}}, ownerID)
	if why != "" {
		t.Fatal(why)
	}
	if _, why := cardMsg(t, cIM, bIM, []map[string]any{{"k": "tier", "id": 1}}, 0); why != "CARD_NOT_HERE" {
		t.Fatalf("a customer sends no top-up card: %q", why)
	}

	// the customer's page looks the cards up
	look := cust.want(200, "", "POST", "/customer/chat-cards", map[string]any{"cards": append(item, map[string]any{"k": "coupon", "id": batch}),
		"msgs": []string{im1, cm}})
	cards := list(look, "cards")
	if len(cards) != 2 || cards[0].(map[string]any)["name"] != "tea" || cards[1].(map[string]any)["state"] != "ok" ||
		cards[1].(map[string]any)["claimed"] != nil {
		t.Fatalf("look-up: %v", look)
	}
	if sent := look["msgs"].(map[string]any)[im1].(map[string]any)["sent"].([]any); sent[0].(map[string]any)["p"].(float64) != 6900 {
		t.Fatalf("sent with: %v", look["msgs"])
	}
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/chat-cards", map[string]any{"cards": item})

	// opened, then claimed from the card: the claim is the store page's
	cust.want(200, "", "POST", "/customer/chat-cards/open", map[string]any{"chat": "chat", "slug": f.slug, "msg": cm, "k": "coupon", "id": batch})
	cust.want(200, "", "POST", fmt.Sprintf("/stores/%s/coupons/%d/claim?chat=chat&msg=%s", f.slug, batch, cm), nil)
	sl := owner.want(200, "", "POST", "/merchant/branches/"+bid+"/chat-cards", map[string]any{"cards": []map[string]any{{"k": "coupon", "id": batch}},
		"msgs": []string{cm}})
	m := sl["msgs"].(map[string]any)[cm].(map[string]any)
	if len(m["opened"].([]any)) != 1 || len(m["claimed"].([]any)) != 1 {
		t.Fatalf("the store sees it opened and claimed: %v", sl)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+bid+"/chat-cards", map[string]any{"cards": item})
	if ad := admin.want(200, "", "POST", "/admin/chat-cards", map[string]any{"cards": item}); len(list(ad, "cards")) != 1 {
		t.Fatalf("the platform: %v", ad)
	}

	// a link of ours pasted in; a link of somebody else's is not a card
	base := server.URL
	u := cust.want(200, "", "GET", "/customer/chat-unfurl?url="+url.QueryEscape(fmt.Sprintf("%s/mall/s/%s?item=%d", base, f.slug, f.itemID)), nil)
	if u["card"].(map[string]any)["k"] != "item" || u["view"].(map[string]any)["name"] != "tea" {
		t.Fatalf("unfurl: %v", u)
	}
	cust.want(404, "NOT_FOUND", "GET", "/customer/chat-unfurl?url="+url.QueryEscape("https://example.com/mall/s/"+f.slug), nil)
	u = owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chat-unfurl?url="+url.QueryEscape(fmt.Sprintf("%s/mall/s/%s/offers?coupon=%d", base, f.slug, batch)), nil)
	if u["card"].(map[string]any)["k"] != "coupon" {
		t.Fatalf("a coupon link at the desk: %v", u)
	}

	// where the copied product can be pasted
	pt := cust.want(200, "", "POST", "/customer/chat-paste-targets", map[string]any{"k": "item", "id": f.itemID})
	if ts := list(pt, "targets"); len(ts) != 2 || ts[1].(map[string]any)["slug"] != f.slug {
		t.Fatalf("paste targets: %v", pt)
	}
	if ts := list(other.want(200, "", "POST", "/customer/chat-paste-targets", map[string]any{"k": "item", "id": f.itemID}), "targets"); len(ts) != 2 ||
		ts[1].(map[string]any)["new"] != true {
		t.Fatalf("a store not talked to yet: %v", ts)
	}

	// the desk's drawer
	picks := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/card-picks?tab=item&customer=%d", bid, custID), nil)
	if ps := list(picks, "picks"); len(ps) != 1 || ps[0].(map[string]any)["group"] != "mentioned" {
		t.Fatalf("drawer: %v", picks)
	}
	if ps := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/card-picks?tab=offer", nil), "picks"); len(ps) != 1 {
		t.Fatalf("offers: %v", ps)
	}
	owner.want(422, "VALIDATION", "GET", "/merchant/branches/"+bid+"/card-picks?tab=nope", nil)

	// the platform's copy shows the cards, not a body
	chat := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)
	ac := admin.want(200, "", "GET", fmt.Sprintf("/admin/chats/%d?reason=report", int64(chat["thread_id"].(float64))), nil)
	var seen bool
	for _, x := range list(ac, "messages") {
		if l := x.(map[string]any); l["kind"] == "cards" {
			seen = l["body"] == "" && len(l["cards"].([]any)) == 1 && l["msg"] != ""
		}
	}
	if !seen {
		t.Fatalf("the platform sees the cards: %v", ac["messages"])
	}
	row := list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil), "chats")[0].(map[string]any)
	if row["last_kind"] != "card:coupon" || row["last_text"] == "" {
		t.Fatalf("the list: %v", row)
	}
}
