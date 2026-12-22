package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A store tapping a customer's picture (docs/PROFILE_MOMENTS_DESIGN.md §8):
// only from where it deals with them; their page as anyone sees it, not
// when they keep it from stores or hid the store; what they did about this
// store; 500 customers a day.
func TestMerchantCustomerCard(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	groupRules(t, nil)
	p := newPlace(t)
	s, other := newStore(t, false), newStore(t, false)
	p.in(t, s, 0)
	p.in(t, other, 0.01)
	p.in(t, newStore(t, false), 0.02)
	p.mode(t, "open", "")
	ann := eater(t, s)
	var order int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM orders WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, ann).Scan(&order))
	var brand int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT brand_id FROM orders WHERE id=$1`, order).Scan(&brand))
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	bio := "爱喝奶茶"
	_, err = testApp.SaveLook(ctx, ann, app.Look{Bio: &bio})
	noErr(t, err)
	plain, err := customerPost(t, ann, s, "今天在家")
	noErr(t, err)
	shown, err := customerPost(t, ann, s, "晒一晒这家店 "+word("s")) // the same words thrice a day wait for review
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET tag_brand_id=$2 WHERE id=$1`, shown.ID, brand)
	noErr(t, err)
	// a comment under the store's post, and a review
	sp := storePost(t, s, "周五新品")
	_, err = testApp.AddComment(ctx, ann, sp, app.CommentIn{Body: "好想吃"})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, comment, display_name, brand_id)
		VALUES ($1,$2,5,5,5,'很好吃','安',$3)`, s.branchID, order, brand)
	noErr(t, err)

	fromOrder := app.CardFrom{From: "order", Ref: order}
	card, err := testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if card.Why != "" || card.Handle != me.Handle || card.Bio != bio || card.Posts != 2 || len(card.Thumbs) != 2 || card.Hidden ||
		card.Store.Orders != 1 || card.Store.FirstAt == nil || card.Store.PhoneTail == "" {
		t.Fatalf("the card from the order: %+v", card)
	}
	if card.Ours != (app.ShopOurs{Shown: 1, Reviews: 1, Comments: 1}) {
		t.Fatalf("what they did about the store: %+v", card.Ours)
	}
	ours, err := testApp.CustomerMomentsOf(ctx, s.branchID, ann, fromOrder, true, 0)
	noErr(t, err)
	if len(ours.Posts) != 1 || ours.Posts[0].ID != shown.ID || len(ours.Comments) != 1 || ours.Comments[0].Post != "周五新品" ||
		ours.Comments[0].Body != "好想吃" || len(ours.Reviews) != 1 || ours.Reviews[0].Comment != "很好吃" {
		t.Fatalf("ours: %+v", ours)
	}
	all, err := testApp.CustomerMomentsOf(ctx, s.branchID, ann, fromOrder, false, 0)
	noErr(t, err)
	if len(all.Posts) != 2 || all.Posts[1].ID != plain.ID || len(all.Comments) != 0 {
		t.Fatalf("all: %+v", all)
	}

	// only from where the store deals with them
	_, err = testApp.CustomerCardOf(ctx, other.branchID, ann, fromOrder, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "chat"}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "rider", Ref: order}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "search"}, "zh")
	wantCode(t, err, "VALIDATION")
	// a brand the person does not work on
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "order", Ref: order, Brands: []int64{brand + 1_000_000}}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	// an order of more than a year ago
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET created_at = now() - interval '400 days' WHERE id=$1`, order)
	noErr(t, err)
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET created_at = now() WHERE id=$1`, order)
	noErr(t, err)
	// they wrote to the store
	_, err = testApp.ChatSend(ctx, fmt.Sprintf("c_%d", ann), fmt.Sprintf("b_%d", s.branchID), nil, app.ChatSendIn{Text: "在吗", ClientID: uniq("p")})
	noErr(t, err)
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "chat"}, "zh")
	noErr(t, err)
	if card.Why != "" || card.Posts != 2 {
		t.Fatalf("from the conversation: %+v", card)
	}
	// in the fans' group, or in it 90 days ago
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	joinGroup(t, ann, code)
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "group", Ref: gid}, "zh")
	noErr(t, err)
	if card.Store.JoinedAt == nil || card.Store.Source != "store" || card.Store.BrandOrders == nil || *card.Store.BrandOrders != 1 {
		t.Fatalf("from the group: %+v", card.Store)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE chat_group_members SET left_at = now() - interval '100 days', left_how='self' WHERE group_id=$1 AND customer_id=$2`, gid, ann)
	noErr(t, err)
	_, err = testApp.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "group", Ref: gid}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")

	// their page's choice: the last 30 days, only themselves
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "month", ShowCity: true})
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '40 days' WHERE id=$1`, plain.ID)
	noErr(t, err)
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if card.Visibility != "month" || card.Posts != 1 || card.City == "" {
		t.Fatalf("the last 30 days: %+v", card)
	}
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "self", ShowCity: true})
	noErr(t, err)
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if !card.Hidden || card.Posts != 0 || len(card.Thumbs) != 0 || card.Bio != bio || card.Nickname == "" || card.City != "" {
		t.Fatalf("only themselves: %+v", card)
	}
	all, err = testApp.CustomerMomentsOf(ctx, s.branchID, ann, fromOrder, false, 0)
	noErr(t, err)
	if !all.Hidden || len(all.Posts) != 0 {
		t.Fatalf("only themselves, the drawer: %+v", all)
	}
	// kept from stores: what the store knew, and the reviews
	off := false
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShopsSee: &off})
	noErr(t, err)
	pv, err := testApp.PrivacyOf(ctx, ann)
	noErr(t, err)
	if pv.ShopsSee == nil || *pv.ShopsSee {
		t.Fatalf("switched off: %+v", pv)
	}
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if card.Why != "off" || card.Handle != "" || card.Bio != "" || card.Posts != 0 || card.Ours != (app.ShopOurs{Reviews: 1}) || card.Store.Orders != 1 {
		t.Fatalf("kept from stores: %+v", card)
	}
	ours, err = testApp.CustomerMomentsOf(ctx, s.branchID, ann, fromOrder, true, 0)
	noErr(t, err)
	if ours.Why != "off" || len(ours.Posts) != 0 || len(ours.Comments) != 0 || len(ours.Reviews) != 1 {
		t.Fatalf("kept from stores, ours: %+v", ours)
	}
	on := true
	_, err = testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShopsSee: &on})
	noErr(t, err)
	// the store hidden in the plaza: the same
	noErr(t, testApp.HideBrand(ctx, ann, brand, true))
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if card.Why != "off" {
		t.Fatalf("the store hidden: %+v", card)
	}
	noErr(t, testApp.HideBrand(ctx, ann, brand, false))
	// a customer outside the community: what the store knew
	bob := eater(t, s)
	_, err = testApp.DB.Exec(ctx, `DELETE FROM community_profiles WHERE customer_id=$1`, bob)
	noErr(t, err)
	var bobOrder int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM orders WHERE customer_id=$1`, bob).Scan(&bobOrder))
	card, err = testApp.CustomerCardOf(ctx, s.branchID, bob, app.CardFrom{From: "order", Ref: bobOrder}, "zh")
	noErr(t, err)
	if card.Why != "none" || card.Store.Orders != 1 {
		t.Fatalf("no community: %+v", card)
	}

	// 500 a day: one seen today still opens, a new one does not
	_, err = testApp.DB.Exec(ctx, `UPDATE merchant_profile_views SET n = 500 WHERE branch_id=$1 AND day = current_date`, s.branchID)
	noErr(t, err)
	card, err = testApp.CustomerCardOf(ctx, s.branchID, ann, fromOrder, "zh")
	noErr(t, err)
	if card.Why != "" {
		t.Fatalf("seen today: %+v", card)
	}
	cy := eater(t, s)
	var cyOrder int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM orders WHERE customer_id=$1`, cy).Scan(&cyOrder))
	card, err = testApp.CustomerCardOf(ctx, s.branchID, cy, app.CardFrom{From: "order", Ref: cyOrder}, "zh")
	noErr(t, err)
	if card.Why != "limit" || card.Store.Orders != 1 {
		t.Fatalf("past 500: %+v", card)
	}
	days, err := testApp.ShopViews(ctx, 7)
	noErr(t, err)
	found := false
	for _, d := range days {
		if d.BranchID == s.branchID {
			found = d.N == 500 && d.Refused == 1
		}
	}
	if !found {
		t.Fatalf("the platform's count: %+v", days)
	}
}
