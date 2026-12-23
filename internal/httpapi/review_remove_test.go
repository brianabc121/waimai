package httpapi_test

import (
	"context"
	"testing"
)

// 删除评价 over HTTP (docs/STORE_REVIEW_DESIGN.md §8): whoever holds the
// order's link deletes its review; a signed-in customer sees which reviews
// of a store's page are their own; a deleted one is gone from every list
// and the order is not reviewed again.
func TestReviewRemoveHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cust := verifiedCustomer(t)
	me := cust.want(200, "", "GET", "/customer/session", nil)["customer_id"]
	review := func(orderID int64, rating int, comment string) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, comment, display_name)
			VALUES ($1, $2, $3, $3, $3, $4, '用户-000001')`, f.branchID, orderID, rating, comment); err != nil {
			t.Fatal(err)
		}
	}
	id1, token1 := f.order(t, cust)
	id2, token2 := f.order(t, cust)
	review(id1, 2, "等了很久")
	review(id2, 5, "")
	reviews := func(c *client) []any {
		t.Helper()
		return c.want(200, "", "GET", "/stores/"+f.slug+"/reviews?filter=all", nil)["reviews"].([]any)
	}

	// whose they are: only the customer who ordered is told, and given the link
	anon, stranger := newClient(t), verifiedCustomer(t)
	for _, c := range []*client{anon, stranger} {
		for _, r := range reviews(c) {
			if x := r.(map[string]any); x["mine"] != nil || x["token"] != nil {
				t.Fatalf("someone else is told whose review it is: %v", x)
			}
		}
	}
	got := reviews(cust)
	if len(got) != 2 {
		t.Fatalf("reviews: %v", got)
	}
	for _, r := range got {
		x := r.(map[string]any)
		want := token1
		if x["rating"] == float64(5) {
			want = token2
		}
		if x["mine"] != true || x["token"] != want {
			t.Fatalf("my own review is not marked: %v", x)
		}
	}

	// deleting: a write like any other (the header), by the order's link
	anon.want(403, "CSRF", "DELETE", "/customer/orders/"+token1+"/review", nil, "X-Requested-With", "")
	anon.want(404, "NOT_FOUND", "DELETE", "/customer/orders/no-such-link/review", nil)
	_, token3 := f.order(t, cust)
	anon.want(404, "NOT_REVIEWED", "DELETE", "/customer/orders/"+token3+"/review", nil)
	out := anon.want(200, "", "DELETE", "/customer/orders/"+token1+"/review", nil)
	if out["review"] != nil || out["can_review"] != false || out["removed_at"] == nil {
		t.Fatalf("deleted: %v", out)
	}
	again := cust.want(200, "", "DELETE", "/customer/orders/"+token1+"/review", nil)
	if again["removed_at"] != out["removed_at"] {
		t.Fatalf("deleted twice: %v, first %v", again, out)
	}
	if st := anon.want(200, "", "GET", "/customer/orders/"+token1+"/review", nil); st["removed_at"] != out["removed_at"] || st["can_review"] != false {
		t.Fatalf("the order's review after deleting: %v", st)
	}
	anon.want(409, "REVIEW_DELETED", "POST", "/customer/orders/"+token1+"/review", map[string]any{"rating": 5, "taste": 5, "packaging": 5, "delivery": 5})

	// with the link alone nobody's name is kept; signed in, the customer's
	cust.want(200, "", "DELETE", "/customer/orders/"+token2+"/review", nil)
	var by1, by2 *int64
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT removed_by FROM review_removals WHERE order_id=$1),
		(SELECT removed_by FROM review_removals WHERE order_id=$2)`, id1, id2).Scan(&by1, &by2); err != nil {
		t.Fatal(err)
	}
	if by1 != nil || by2 == nil || float64(*by2) != me {
		t.Fatalf("who deleted them: %v %v, the customer is %v", by1, by2, me)
	}

	// gone from the store's page, the customer's reviews, and marked on the list of orders
	page := cust.want(200, "", "GET", "/stores/"+f.slug+"/reviews?filter=all", nil)
	if len(page["reviews"].([]any)) != 0 || page["summary"].(map[string]any)["count"] != float64(0) {
		t.Fatalf("the store's page after deleting: %v", page)
	}
	if l := cust.want(200, "", "GET", "/customer/reviews", nil)["reviews"].([]any); len(l) != 0 {
		t.Fatalf("my reviews after deleting: %v", l)
	}
	removed := 0
	for _, o := range cust.want(200, "", "GET", "/customer/orders?tab=all", nil)["orders"].([]any) {
		if x := o.(map[string]any); x["review_removed"] == true {
			removed++
			if x["can_review"] != false || x["reviewed"] != false {
				t.Fatalf("a card whose review was deleted: %v", x)
			}
		}
	}
	if removed != 2 {
		t.Fatalf("%d cards say their review was deleted, want 2", removed)
	}
}
