package httpapi_test

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/MERCHANT_PERF_DESIGN.md SD11: the short answers say what the whole
// item list says, of the same goods in the same order.
func TestShortReadsOfTheMenu(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	ctx := context.Background()
	// one more category with nothing in it, one taken off, an item taken off
	// and one not on sale
	for _, q := range []string{
		`INSERT INTO menu_categories (branch_id, name, sort) VALUES ($1, '空的', 9)`,
		`INSERT INTO menu_categories (branch_id, name, sort, archived) VALUES ($1, '撤掉的', 1, true)`,
		`INSERT INTO menu_items (branch_id, category_id, name, price, published) SELECT $1, category_id, '没上架', 1234, false FROM menu_items WHERE branch_id = $1 LIMIT 1`,
		`INSERT INTO menu_items (branch_id, category_id, name, price, archived) SELECT $1, category_id, '撤掉的商品', 99, true FROM menu_items WHERE branch_id = $1 LIMIT 1`,
	} {
		if _, err := a.DB.Exec(ctx, q, f.branchID); err != nil {
			t.Fatal(err)
		}
	}
	menu := owner.want(200, "", "GET", base+"/menu", nil)
	setup := owner.want(200, "", "GET", base+"/setup", nil)
	if len(setup) != 3 {
		t.Errorf("the setup: %v", setup)
	}
	for _, k := range []string{"branch", "zones", "stations"} {
		if !reflect.DeepEqual(setup[k], menu[k]) {
			t.Errorf("%s: %v, with the items %v", k, setup[k], menu[k])
		}
	}
	names := owner.want(200, "", "GET", base+"/good-names", nil)["categories"].([]any)
	whole := menu["categories"].([]any)
	if len(names) != len(whole) || len(names) < 2 {
		t.Fatalf("%d categories, %d with the items", len(names), len(whole))
	}
	n := 0
	for i := range names {
		short, long := names[i].(map[string]any), whole[i].(map[string]any)
		a, b := short["items"].([]any), long["items"].([]any)
		if short["id"] != long["id"] || short["name"] != long["name"] || short["name_en"] != long["name_en"] || len(a) != len(b) {
			t.Fatalf("category %d: %v, with the items %v", i, short, long)
		}
		for j := range a {
			n++
			for k, v := range a[j].(map[string]any) {
				if w, ok := b[j].(map[string]any)[k]; !ok || !reflect.DeepEqual(v, w) {
					t.Errorf("item %d.%d %s: %v, on the whole list %v", i, j, k, v, w)
				}
			}
		}
	}
	if n < 2 {
		t.Fatalf("only %d goods compared", n)
	}
	// who may read the one may read the other
	kitchen.want(200, "", "GET", base+"/setup", nil)
	login(t, other.owner).want(404, "NOT_FOUND", "GET", base+"/good-names", nil)
	login(t, other.owner).want(404, "NOT_FOUND", "GET", base+"/setup", nil)
}

// docs/MERCHANT_PERF_DESIGN.md SD12: when a customer writes to the rider, the
// store's page of these conversations hears of it at once, and nothing else
// of the store's does: no page reads its orders again for it. Someone who may
// not read them hears nothing. The page's numbers come with the list.
func TestRiderTalkHint(t *testing.T) {
	f := newFixture(t)
	owner, kitchen, cust := login(t, f.owner), login(t, f.kitchen), verifiedCustomer(t)
	id, token := f.order(t, cust)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	staff := app.Actor{Type: "staff"}
	if _, err := a.Accept(context.Background(), id, 0, staff); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadyAll(context.Background(), id, 1, staff); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AssignRider(context.Background(), id, f.riderID, staff); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the hints of all that are past

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	listen := func(c *client) <-chan string {
		req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1"+base+"/events", nil)
		req.Header.Set("X-Forwarded-For", c.ip)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("the stream: %v %v", resp, err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		heard := make(chan string, 50)
		go func() {
			for in := bufio.NewScanner(resp.Body); in.Scan(); {
				if ev, ok := strings.CutPrefix(in.Text(), "event: "); ok && ev != "beat" {
					heard <- ev
				}
			}
		}()
		if ev := <-heard; ev != "ready" {
			t.Fatalf("the stream began with %s", ev)
		}
		return heard
	}
	desk, pass := listen(owner), listen(kitchen)
	cust.want(200, "", "POST", "/customer/rider-chat/"+token+"/messages", map[string]any{"kind": "text", "text": "到了请打电话", "client_id": "c1"})
	select {
	case ev := <-desk:
		if ev != "rider-chat" {
			t.Errorf("the store heard %s", ev)
		}
	case <-ctx.Done():
		t.Fatal("the store heard nothing")
	}
	select {
	case ev := <-desk:
		t.Errorf("the store also heard %s", ev)
	case ev := <-pass:
		t.Errorf("the kitchen heard %s", ev)
	case <-time.After(400 * time.Millisecond):
	}

	l := owner.want(200, "", "GET", base+"/rider-chats?state=closed&counts=1", nil)
	if n := l["counts"].(map[string]any); l["total"] != 0.0 || n["active"] != 1.0 || n["closed"] != 0.0 || n["missed"] != 0.0 {
		t.Errorf("the numbers with a list of the closed ones: %v", l)
	}
	if l = owner.want(200, "", "GET", base+"/rider-chats", nil); l["counts"] != nil || l["total"] != 1.0 {
		t.Errorf("a list with no numbers asked: %v", l)
	}
}
