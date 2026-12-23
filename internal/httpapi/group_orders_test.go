package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A group order in a group customers made (docs/USER_GROUP_DESIGN.md §11.2,
// §12; internal/app/group_orders.go) over the routes: a member starts one as
// a message, the members add their own goods, its starter stops it and
// orders it like any order, and each one reads what they owe the starter.
// Nobody outside the group reads or touches it.
func TestGroupOrderOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	anon, ann, bob, cat := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{ann, bob, cat} {
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	}
	name := "pindan " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	g, msgs := fmt.Sprintf("/customer/own-groups/%d", gid), fmt.Sprintf("/customer/groups/%d", gid)
	code := ann.want(200, "", "GET", g+"/link", nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	var brand int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, f.branchID).Scan(&brand); err != nil {
		t.Fatal(err)
	}

	// started as a message; the same message again is the same group order
	start := map[string]any{"store": brand, "service_type": "pickup", "minutes": 20, "note": "一起点"}
	ann.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "gorder"})
	ann.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": map[string]any{"store": brand, "service_type": "delivery"}})
	cat.want(403, "NOT_MEMBER", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": start})
	sent := ann.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": start, "client_id": "g1"})
	card, _ := sent["gorder"].(map[string]any)
	if sent["kind"] != "gorder" || sent["body"] != nil || card["state"] != "open" || card["starter"] != true || card["note"] != "一起点" ||
		card["service_type"] != "pickup" || card["people"] != 0.0 {
		t.Fatalf("started: %v", sent)
	}
	if again := ann.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": start, "client_id": "g1"}); again["seq"] != sent["seq"] {
		t.Fatalf("started again: %v", again)
	}
	var carts int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM group_carts WHERE group_id=$1`, gid).Scan(&carts); err != nil || carts != 1 {
		t.Fatalf("one group order: %d %v", carts, err)
	}
	cart := int64(card["id"].(float64))
	one := fmt.Sprintf("/customer/group-orders/%d", cart)
	ask := fmt.Sprintf("%s/group-orders?ids=%d,x,0", g, cart)
	if out := bob.want(409, "GORDER_OPEN", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": start}); out == nil {
		t.Fatal("a second one in the group")
	}
	mine := list(bob.want(200, "", "GET", "/customer/groups", nil), "groups")
	if row := mine[0].(map[string]any); row["last_kind"] != "gorder" || row["last_text"] == "" {
		t.Fatalf("on a member's list: %v", mine[0])
	}

	// nobody outside it
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", one, nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "PUT", one+"/mine", map[string]any{"items": []any{}})
	cat.want(404, "NOT_FOUND", "GET", one, nil)
	cat.want(404, "NOT_FOUND", "PUT", one+"/mine", map[string]any{"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})
	cat.want(404, "NOT_FOUND", "POST", one+"/close", nil)
	cat.want(404, "NOT_FOUND", "GET", ask, nil)

	// each adds their own
	v := bob.want(200, "", "PUT", one+"/mine", map[string]any{"items": []any{map[string]any{"item_id": f.itemID, "qty": 2}}})
	if p := list(v, "people_list"); v["state"] != "open" || v["can_add"] != true || v["mine"] != true || len(p) != 2 || v["subtotal"] != 13800.0 ||
		p[1].(map[string]any)["me"] != true || len(list(p[1].(map[string]any), "lines")) != 1 || len(list(v, "my_items")) != 1 || v["slug"] != f.slug {
		t.Fatalf("after Bob added: %v", v)
	}
	ann.want(200, "", "PUT", one+"/mine", map[string]any{"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}, map[string]any{"item_id": f.itemID, "qty": 1, "note": "少冰"}}})
	bob.want(409, "ITEM_UNAVAILABLE", "PUT", one+"/mine", map[string]any{"items": []any{map[string]any{"item_id": 1 << 40, "qty": 1}}})
	if got := list(bob.want(200, "", "GET", ask, nil), "group_orders"); len(got) != 1 || got[0].(map[string]any)["people"] != 2.0 || got[0].(map[string]any)["mine"] != true {
		t.Fatalf("asked again: %v", got)
	}
	if got := list(bob.want(200, "", "GET", g+"/group-orders", nil), "group_orders"); len(got) != 0 {
		t.Fatalf("asked for none: %v", got)
	}

	// only its starter takes a line out, stops it and orders it
	v = ann.want(200, "", "GET", one, nil)
	annLines := list(list(v, "people_list")[0].(map[string]any), "lines")
	line := fmt.Sprintf("%s/lines/%d", one, int64(annLines[1].(map[string]any)["id"].(float64)))
	bob.want(403, "GORDER_STARTER", "DELETE", line, nil)
	bob.want(403, "GORDER_STARTER", "POST", one+"/close", nil)
	bob.want(403, "GORDER_STARTER", "POST", one+"/cancel", nil)
	ann.want(404, "NOT_FOUND", "DELETE", one+"/lines/x", nil)
	if v = ann.want(200, "", "DELETE", line, nil); v["subtotal"] != 20700.0 {
		t.Fatalf("after a line taken out: %v", v)
	}
	quote := map[string]any{"service_type": "pickup", "group_cart": cart}
	ann.want(409, "GORDER_TAKING", "POST", "/stores/"+f.slug+"/quotes", quote)
	if v = ann.want(200, "", "POST", one+"/close", nil); v["state"] != "closed" || v["can_add"] != nil {
		t.Fatalf("stopped: %v", v)
	}
	bob.want(409, "GORDER_CLOSED", "PUT", one+"/mine", map[string]any{"items": []any{}})
	bob.want(403, "GORDER_STARTER", "POST", "/stores/"+f.slug+"/quotes", quote)
	anon.want(403, "GORDER_STARTER", "POST", "/stores/"+f.slug+"/quotes", quote)
	ann.want(409, "INVALID_STATE", "POST", one+"/paid", map[string]any{"handle": "x", "paid": true})

	// ordered like any order: the quote says what each would owe, and the page never learns who the others are
	q := ann.want(200, "", "POST", "/stores/"+f.slug+"/quotes", quote)
	qg, _ := q["group"].(map[string]any)
	people := list(qg, "people")
	if len(list(q, "lines")) != 2 || list(q, "lines")[0].(map[string]any)["who"] != 1.0 || list(q, "lines")[1].(map[string]any)["who"] != 2.0 || len(people) != 2 {
		t.Fatalf("the quote: %v", q)
	}
	total := q["totals"].(map[string]any)["total"].(float64)
	due := func(p any) float64 { return p.(map[string]any)["due"].(float64) }
	if due(people[0])+due(people[1]) != total || due(people[1]) != 2*due(people[0]) {
		t.Fatalf("the quote's sums: %v of %v", people, total)
	}
	if js := fmt.Sprint(q); strings.Contains(js, "added_by") || strings.Contains(js, "customer_id") {
		t.Fatalf("the quote tells who the customers are: %v", q)
	}
	out := ann.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"}, "Idempotency-Key", uniq("key"))
	orderID := placedID(t, out)
	if bad, err := a.CheckOrderMoney(ctx, orderID); err != nil || len(bad) > 0 {
		t.Fatalf("the order's money: %v %v", bad, err)
	}
	ann.want(409, "GORDER_OVER", "POST", "/stores/"+f.slug+"/quotes", quote)
	ann.want(409, "INVALID_STATE", "POST", one+"/cancel", nil)

	// each reads what they owe; the starter alone opens the order
	v = bob.want(200, "", "GET", one, nil)
	o, _ := v["order"].(map[string]any)
	if p := list(v, "people_list"); v["state"] != "ordered" || v["due"] != due(people[1]) || o["public_no"] != out["public_no"] || o["total"] != total ||
		o["token"] != nil || due(p[0]) != due(people[0]) || p[1].(map[string]any)["paid"] != false || p[0].(map[string]any)["paid"] != nil {
		t.Fatalf("as Bob reads it: %v", v)
	}
	v = ann.want(200, "", "GET", one, nil)
	if o, _ := v["order"].(map[string]any); o["token"] != out["access_token"] || v["due"] != due(people[1]) {
		t.Fatalf("as Ann reads it: %v", v)
	}
	if got := list(bob.want(200, "", "GET", ask, nil), "group_orders"); len(got) != 1 || got[0].(map[string]any)["state"] != "ordered" ||
		got[0].(map[string]any)["due"] != due(people[1]) || got[0].(map[string]any)["order_no"] != out["public_no"] {
		t.Fatalf("the card once ordered: %v", got)
	}
	// in the starter's orders it is a group order; the store reads how many ordered together
	orders := list(ann.want(200, "", "GET", "/customer/orders", nil), "orders")
	if row := orders[0].(map[string]any); row["group_order"] != float64(cart) || row["group_name"] != name {
		t.Fatalf("the starter's orders: %v", orders[0])
	}
	if got := list(bob.want(200, "", "GET", "/customer/orders", nil), "orders"); len(got) != 0 {
		t.Fatalf("a member's orders: %v", got)
	}
	owner := login(t, f.owner)
	so := owner.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", orderID), nil)
	if items := list(so, "items"); so["group_people"] != 2.0 || items[0].(map[string]any)["who"] != 1.0 || items[1].(map[string]any)["who"] != 2.0 ||
		strings.Contains(fmt.Sprint(so), name) {
		t.Fatalf("the store's order: %v", so)
	}

	// "received"
	handle := list(v, "people_list")[1].(map[string]any)["handle"].(string)
	bob.want(403, "GORDER_STARTER", "POST", one+"/paid", map[string]any{"handle": handle, "paid": true})
	ann.want(404, "NOT_FOUND", "POST", one+"/paid", map[string]any{"handle": "nobody-here", "paid": true})
	if v = ann.want(200, "", "POST", one+"/paid", map[string]any{"handle": handle, "paid": true}); list(v, "people_list")[1].(map[string]any)["paid"] != true {
		t.Fatalf("noted as received: %v", v)
	}
	if v = bob.want(200, "", "GET", one, nil); list(v, "people_list")[1].(map[string]any)["paid"] != true {
		t.Fatalf("as Bob reads the note: %v", v)
	}

	// called off before it is ordered
	sent = bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "gorder", "gorder": start})
	next := fmt.Sprintf("/customer/group-orders/%d", int64(sent["gorder"].(map[string]any)["id"].(float64)))
	if v = bob.want(200, "", "POST", next+"/cancel", nil); v["state"] != "cancelled" {
		t.Fatalf("called off: %v", v)
	}
	ann.want(409, "GORDER_OVER", "PUT", next+"/mine", map[string]any{"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})
}
