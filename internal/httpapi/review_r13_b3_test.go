package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy), over HTTP.

// B34…-4: on the dispatch desk a key reads no rider's phone: not of one in
// trouble, nor of the one an order was given to; a person does.
func TestR13KeyReadsNoRiderPhone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk := twoStepOwner(t, f), login(t, f.cashier)
	const phone = "+639175550188"
	_, err := a.DB.Exec(ctx, `UPDATE users SET phone=$2 WHERE id=$1`, f.riderID, phone)
	noErr(t, err)
	id, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id, "was": 0}}}, "Idempotency-Key", uniq("k"))
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_troubles (rider_id, branch_id, kind, note, place_note) VALUES ($1, $2, 'vehicle', '车坏了', '桥头')`, f.riderID, f.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM rider_troubles WHERE rider_id=$1`, f.riderID)
	})
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermRiderView, app.PermDeliveryDispatch, app.PermOrderView}, "pii": true})
	key := keyed(t, token)
	read := func(c *client, path string, h ...string) string {
		t.Helper()
		b, err := json.Marshal(c.want(200, "", "GET", path, nil, h...))
		noErr(t, err)
		return string(b)
	}
	for _, path := range []string{board, fmt.Sprintf("/merchant/orders/%d", id)} {
		if s := read(owner, path); !strings.Contains(s, phone) {
			t.Fatalf("the owner at %s: no phone of the rider: %s", path, s)
		}
		if s := read(key, path, "Authorization", "Bearer "+token, "X-Requested-With", ""); strings.Contains(s, phone) {
			t.Fatalf("a key reads the rider's phone at %s", path)
		}
	}
}

// B57a-2: what stops a tip for everybody counts a person once a day: one
// telling it over and over stops nothing.
func TestR13TipCountsAPersonOnce(t *testing.T) {
	ctx := context.Background()
	cust := verifiedCustomer(t)
	day := time.Now().In(time.FixedZone("", 8*3600)).Format("2006-01-02")
	const tip = "t.c.home.place"
	sum := func() (shown, ignored int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(shown), 0), coalesce(sum(ignored), 0) FROM helper_tip_daily WHERE tip_id=$1`, tip).Scan(&shown, &ignored))
		return
	}
	s0, i0 := sum()
	for range 4 {
		cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": tip, "outcome": "shown", "day": day})
		cust.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": tip, "outcome": "ignored", "day": day})
	}
	if s1, i1 := sum(); s1 != s0+1 || i1 != i0+1 {
		t.Fatalf("one person, one day: shown %d more, ignored %d more", s1-s0, i1-i0)
	}
	// one never shown is not answered for
	other := verifiedCustomer(t)
	other.want(200, "", "POST", "/customer/helper/tips", map[string]any{"tip": tip, "outcome": "ignored", "day": day})
	if _, i1 := sum(); i1 != i0+1 {
		t.Fatalf("ignored by one it was not shown to: %d more", i1-i0)
	}
	// nor one of another side
	cust.want(422, "VALIDATION", "POST", "/customer/helper/tips", map[string]any{"tip": "t.m.menu.import", "outcome": "shown", "day": day})
}

// B57a-1, B57a-9: a question's page is kept as its route; one of a store's
// people who says no store still asks as of theirs.
func TestR13HelperAskKept(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	keepIntegrations(t)
	adm := adminClient(t)
	set := func(v map[string]string) { adm.want(200, "", "PUT", "/admin/settings", map[string]any{"values": v}) }
	set(map[string]string{"HELPER_MODEL": "stub", "HELPER_LIMITS": "store:1"})
	t.Cleanup(func() { set(map[string]string{"HELPER_MODEL": "", "HELPER_LIMITS": ""}) })
	mark := uniq("qz")
	cust := verifiedCustomer(t)
	cust.want(200, "", "POST", "/customer/helper/ask", map[string]any{"side": "customer", "q": "stub-none 我的订单在哪 " + mark, "lang": "zh", "page": "/o/9f3cA81b27token"})
	var page string
	noErr(t, a.DB.QueryRow(ctx, `SELECT page FROM helper_asks WHERE text_veiled LIKE '%' || $1 || '%'`, mark).Scan(&page))
	if page != "/o/:id" {
		t.Fatalf("the page kept: %q", page)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE detail::text LIKE '%9f3cA81b27token%'`).Scan(&n))
	if n != 0 {
		t.Fatal("the order's own link is written down with the call")
	}
	desk := login(t, f.cashier)
	ask := func() map[string]any {
		return desk.want(200, "", "POST", "/help/ask", map[string]any{"side": "merchant", "q": "stub-none " + uniq("w"), "local": []string{"m.h.sold_out"}, "lang": "zh", "page": "/merchant/orders"})
	}
	ask()
	out := ask()
	if out["why"] != "limit" {
		t.Fatalf("the store's one of the day is used, said or not: %v", out)
	}
}

// B58-3: a part of the menu's numbers is counted once however often it is
// asked for.
func TestR13BadgesOnceEach(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	b := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/badges?parts=%s", f.branchID, strings.Repeat("hires,chat,", 200)), nil)
	if len(b) != 2 || b["hires"] == nil || b["chat"] == nil {
		t.Fatalf("each once: %v", b)
	}
}
