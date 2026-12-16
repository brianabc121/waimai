package app_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// What a delivery platform hears of the stores it pushes for (回调,
// docs/OPEN_API_DESIGN.md §7.3) and reads of them (the catalog, §7.4).

type cbRow struct {
	id     int64
	typ    string
	object int64
	data   map[string]any
	status string
}

// callbacksOf lists a partner's callbacks after a number, oldest first.
func callbacksOf(t *testing.T, partnerID, after int64) []cbRow {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT id, type, COALESCE(object_id, 0), data, status FROM partner_callbacks
		WHERE partner_id=$1 AND id > $2 ORDER BY id`, partnerID, after)
	noErr(t, err)
	defer rows.Close()
	var out []cbRow
	for rows.Next() {
		var r cbRow
		noErr(t, rows.Scan(&r.id, &r.typ, &r.object, &r.data, &r.status))
		out = append(out, r)
	}
	return out
}

func cbTypes(l []cbRow) string {
	var s []string
	for _, r := range l {
		s = append(s, r.typ)
	}
	return strings.Join(s, " ")
}

func lastCallback(l []cbRow) int64 {
	if len(l) == 0 {
		return 0
	}
	return l[len(l)-1].id
}

// listen gives the fixture's partner an address; its callbacks go with the
// test.
func (f *pushFixture) listen(t *testing.T, accept string) *app.OpenPartner {
	t.Helper()
	ctx, a := context.Background(), testApp
	p, err := a.AdminUpdatePartner(ctx, app.AdminActor{ID: 1}, f.partner.ID, app.OpenPartnerInput{Name: f.partner.Name,
		PlatformIDs: []int64{f.grab}, AcceptMode: accept, CallbackURL: "https://partner.example/cb"})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM partner_callbacks WHERE partner_id=$1`, p.ID)
	})
	return p
}

// takeMine claims what is due and keeps the partner's; the rest goes back.
func takeMine(t *testing.T, partnerID int64) []app.DueCallback {
	t.Helper()
	ctx, a := context.Background(), testApp
	due, err := a.ClaimPartnerCallbacks(ctx, 1000, 1000)
	noErr(t, err)
	var mine []app.DueCallback
	var others []int64
	for _, d := range due {
		if d.PartnerID == partnerID {
			mine = append(mine, d)
		} else {
			others = append(others, d.ID)
		}
	}
	noErr(t, a.ReleasePartnerCallbacks(ctx, others))
	return mine
}

func TestPartnerCallbacks(t *testing.T) {
	f := newPushStore(t, "store")
	ctx, a := context.Background(), testApp
	admin := app.AdminActor{ID: 1}
	staff := f.s.staff

	// no address: nothing is written
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37600), nil)
	noErr(t, err)
	_, err = a.Accept(ctx, mustID(t, r.OrderID), 0, staff)
	noErr(t, err)
	if l := callbacksOf(t, f.partner.ID, 0); len(l) != 0 {
		t.Fatalf("callbacks with no address: %s", cbTypes(l))
	}

	// the address set; a new secret, the one made with the partner signs
	// for a day more
	p := f.listen(t, "store")
	if !strings.HasPrefix(p.CallbackHint, "whsec_…") || p.CallbackSecret != "" {
		t.Fatalf("hint %q secret shown %q", p.CallbackHint, p.CallbackSecret)
	}
	p2, err := a.AdminRenewCallbackSecret(ctx, admin, p.ID)
	noErr(t, err)
	sec := p2.CallbackSecret
	if !strings.HasPrefix(sec, "whsec_") || !strings.HasSuffix(p2.CallbackHint, sec[len(sec)-4:]) || p2.OldCallbackUntil == nil ||
		p2.OldCallbackUntil.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("renewed: %q %q %v", sec, p2.CallbackHint, p2.OldCallbackUntil)
	}
	secrets, err := a.PartnerCallbackSecrets(ctx, p.ID)
	noErr(t, err)
	if len(secrets) != 2 || secrets[0] != sec || secrets[1] == sec || !strings.HasPrefix(secrets[1], "whsec_") {
		t.Fatalf("signing with %d secrets", len(secrets))
	}

	// orders: accepted and ready here; rejected here; cancelled by the
	// platform (it knows); cancelled by the store after accepting
	no1, no2, no3, no4 := uniq("GF-"), uniq("GF-"), uniq("GF-"), uniq("GF-")
	push := func(no string) int64 {
		r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
		noErr(t, err)
		if r.Status != "pending" {
			t.Fatalf("%s pushed %s", no, r.Status)
		}
		return mustID(t, r.OrderID)
	}
	id1, id2, id3, id4 := push(no1), push(no2), push(no3), push(no4)
	if l := callbacksOf(t, p.ID, 0); len(l) != 0 {
		t.Fatalf("callbacks for pushing: %s", cbTypes(l))
	}
	_, err = a.Accept(ctx, id1, 0, staff)
	noErr(t, err)
	_, err = a.ReadyAll(ctx, id1, 1, staff)
	noErr(t, err)
	_, err = a.Reject(ctx, id2, 0, "太忙了", staff)
	noErr(t, err)
	_, err = a.PushCancel(ctx, f.partner, app.PushRef{No: no3}, "顾客取消", nil)
	noErr(t, err)
	_, err = a.Accept(ctx, id4, 0, staff)
	noErr(t, err)
	_, err = a.StaffCancel(ctx, id4, 0, "没有鸡了", staff)
	noErr(t, err)
	l := callbacksOf(t, p.ID, 0)
	if cbTypes(l) != "order.accepted order.ready order.rejected order.accepted order.cancelled_by_store" ||
		l[0].object != id1 || l[1].object != id1 || l[2].object != id2 || l[3].object != id4 || l[4].object != id4 ||
		l[0].data["platform_order_no"] != no1 {
		t.Fatalf("order callbacks: %s %+v", cbTypes(l), l)
	}
	_ = id3
	mark := lastCallback(l)

	// goods sold out by hand and back; by stock (卖完就停) and back; the
	// store paused and open again
	yes, no := true, false
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.chicken, app.ItemPatch{SoldOut: &yes}, staff))
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.chicken, app.ItemPatch{SoldOut: &no}, staff))
	_, err = a.DB.Exec(ctx, `INSERT INTO stock_sold_out (branch_id, key, why) VALUES ($1, 'i' || $2::bigint, '牛奶')`, f.s.branchID, f.s.water)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM stock_sold_out WHERE branch_id=$1 AND key = 'i' || $2::bigint`, f.s.branchID, f.s.water)
	noErr(t, err)
	noErr(t, a.PatchStoreOpen(ctx, f.s.branchID, app.StoreOpenPatch{Paused: &yes}))
	l = callbacksOf(t, p.ID, mark)
	if cbTypes(l) != "item.sold_out item.back_in_stock item.sold_out item.back_in_stock store.status_changed" ||
		l[0].object != f.s.chicken || l[0].data["code"] != "A12" || l[0].data["item_id"] != strconv.FormatInt(f.s.chicken, 10) ||
		l[2].object != f.s.water || l[2].data["code"] != "D03" {
		t.Fatalf("item and store callbacks: %s %+v", cbTypes(l), l)
	}

	// as posted: the order's state now, the reason the store gave, the
	// item's, the store's
	mine := takeMine(t, p.ID)
	if len(mine) != 10 {
		t.Fatalf("%d due, want 10", len(mine))
	}
	body := map[int64]map[string]any{}
	for _, d := range mine {
		raw, err := a.PartnerCallbackMessage(ctx, p, d)
		noErr(t, err)
		var m map[string]any
		noErr(t, json.Unmarshal(raw, &m))
		if m["id"] != app.CallbackMessageID(d.ID) || m["type"] != d.Type || m["api_version"] != "v1" || m["platform"] != "Grab" ||
			m["shop_ref"] != f.shop || m["created_at"] == "" {
			t.Fatalf("message %s", raw)
		}
		body[d.ID] = m["data"].(map[string]any)
	}
	all := callbacksOf(t, p.ID, 0)
	want := []map[string]any{
		{"order_id": strconv.FormatInt(id1, 10), "platform_order_no": no1, "status": "ready"}, // its state now
		{"order_id": strconv.FormatInt(id1, 10), "status": "ready"},
		{"order_id": strconv.FormatInt(id2, 10), "status": "rejected", "reason": "太忙了"},
		{"order_id": strconv.FormatInt(id4, 10), "status": "cancelled"},
		{"order_id": strconv.FormatInt(id4, 10), "status": "cancelled", "reason": "没有鸡了"},
		{"sold_out": false, "code": "A12"}, // sold out by hand and back since: false now
		{"sold_out": false},
		{"sold_out": false, "code": "D03"},
		{"sold_out": false},
		{"status": "paused"},
	}
	for i, w := range want {
		got := body[all[i].id]
		for k, v := range w {
			if got[k] != v {
				t.Fatalf("message %d (%s) %s = %v, want %v: %v", i, all[i].typ, k, got[k], v, got)
			}
		}
	}

	// sent: done; one failing tries again in 5 s, and gives up after a day
	for _, d := range mine[1:] {
		noErr(t, a.PartnerCallbackDone(ctx, d, app.DeliveryResult{OK: true, Code: 204, Ms: 12}))
	}
	noErr(t, a.PartnerCallbackDone(ctx, mine[0], app.DeliveryResult{Code: 503, Error: "HTTP 503", Ms: 40}))
	var status string
	var attempts int
	var wait float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, attempts, extract(epoch FROM next_at - now()) FROM partner_callbacks WHERE id=$1`,
		mine[0].ID).Scan(&status, &attempts, &wait))
	if status != "pending" || attempts != 1 || wait < 3 || wait > 6 {
		t.Fatalf("after one failure: %s %d next in %.1fs", status, attempts, wait)
	}
	if len(takeMine(t, p.ID)) != 0 {
		t.Fatal("taken again before its time")
	}
	d := mine[0]
	d.Attempts, d.CreatedAt = 9, time.Now().Add(-25*time.Hour)
	noErr(t, a.PartnerCallbackDone(ctx, d, app.DeliveryResult{Code: 0, Error: "timeout"}))
	failed, _, err := a.AdminPartnerCallbacks(ctx, p.ID, "failed", 1)
	noErr(t, err)
	if len(failed) != 1 || failed[0].ID != d.ID || failed[0].LastError != "timeout" {
		t.Fatalf("failed: %+v", failed)
	}
	noErr(t, a.AdminResendPartnerCallback(ctx, admin, p.ID, d.ID))
	again := takeMine(t, p.ID)
	if len(again) != 1 || again[0].ID != d.ID || time.Since(again[0].CreatedAt) > time.Minute {
		t.Fatalf("sent again: %+v", again)
	}
	noErr(t, a.PartnerCallbackDone(ctx, again[0], app.DeliveryResult{OK: true, Code: 200}))
	err = a.AdminResendPartnerCallback(ctx, admin, p.ID, d.ID)
	wantCode(t, err, "NOT_FOUND")

	// the catalog: changed above, told once it has been quiet for 30 s; a
	// change while one waits makes no second one
	shopRow := func() (changed, told *time.Time) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT catalog_changed_at, catalog_told_at FROM branch_platforms WHERE partner_id=$1 AND shop_ref=$2`,
			p.ID, f.shop).Scan(&changed, &told))
		return
	}
	if c, _ := shopRow(); c == nil {
		t.Fatal("the catalog was not marked changed")
	}
	mark = lastCallback(callbacksOf(t, p.ID, 0))
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	if l := callbacksOf(t, p.ID, mark); len(l) != 0 {
		t.Fatalf("told before it was quiet: %s", cbTypes(l))
	}
	quiet := func() {
		_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET catalog_changed_at = now() - interval '31 seconds',
			catalog_told_at = CASE WHEN catalog_told_at IS NULL THEN NULL ELSE now() - interval '1 minute' END
			WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
		noErr(t, err)
	}
	quiet()
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	l = callbacksOf(t, p.ID, mark)
	if cbTypes(l) != "catalog.changed" {
		t.Fatalf("catalog: %s", cbTypes(l))
	}
	if c, told := shopRow(); told == nil || told.Before(*c) {
		t.Fatalf("told %v changed %v", told, c)
	}
	// the store's markup changed while it waits: marked, not told twice
	_, err = a.DB.Exec(ctx, `UPDATE branch_platforms SET markup_bp = 2500 WHERE partner_id=$1 AND shop_ref=$2`, p.ID, f.shop)
	noErr(t, err)
	quiet()
	_, err = a.PartnerCatalogDue(ctx)
	noErr(t, err)
	if l := callbacksOf(t, p.ID, mark); len(l) != 1 {
		t.Fatalf("catalog told twice while one waits: %s", cbTypes(l))
	}
	cat := takeMine(t, p.ID)
	if len(cat) != 1 {
		t.Fatalf("catalog due: %d", len(cat))
	}
	raw, err := a.PartnerCallbackMessage(ctx, p, cat[0])
	noErr(t, err)
	if !strings.Contains(string(raw), `"catalog":"/platform/v1/stores/`+f.shop+`/catalog"`) {
		t.Fatalf("catalog message %s", raw)
	}
	noErr(t, a.PartnerCallbackDone(ctx, cat[0], app.DeliveryResult{OK: true, Code: 200}))

	// the owner disconnects: the partner hears it, and nothing more after
	mark = lastCallback(callbacksOf(t, p.ID, 0))
	u := ownerUser(t, f.s.ownerName)
	noErr(t, a.UnbindShop(ctx, u, f.s.branchID, 0, f.grab))
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.chicken, app.ItemPatch{SoldOut: &yes}, staff))
	noErr(t, a.PatchStoreOpen(ctx, f.s.branchID, app.StoreOpenPatch{Paused: &no}))
	l = callbacksOf(t, p.ID, mark)
	if cbTypes(l) != "store.status_changed" || l[0].data["status"] != "disconnected" {
		t.Fatalf("disconnected: %s %+v", cbTypes(l), l)
	}
	last := takeMine(t, p.ID)
	raw, err = a.PartnerCallbackMessage(ctx, p, last[0])
	noErr(t, err)
	if !strings.Contains(string(raw), `"status":"disconnected"`) {
		t.Fatalf("disconnected message %s", raw)
	}
	noErr(t, a.PartnerCallbackDone(ctx, last[0], app.DeliveryResult{OK: true, Code: 200}))
}

// A paused partner hears nothing; the platform's admin resumes it.
func TestPartnerCallbacksPaused(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	_, err := a.AdminPartnerAction(ctx, app.AdminActor{ID: 1}, p.ID, "pause", "对接方系统出错")
	noErr(t, err)
	yes := true
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.chicken, app.ItemPatch{SoldOut: &yes}, f.s.staff))
	if l := callbacksOf(t, p.ID, 0); len(l) != 0 {
		t.Fatalf("a paused partner told: %s", cbTypes(l))
	}
	_, err = a.AdminPartnerAction(ctx, app.AdminActor{ID: 1}, p.ID, "resume", "已修好")
	noErr(t, err)
	no := false
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.chicken, app.ItemPatch{SoldOut: &no}, f.s.staff))
	if l := callbacksOf(t, p.ID, 0); cbTypes(l) != "item.back_in_stock" {
		t.Fatalf("resumed: %s", cbTypes(l))
	}
}

// The catalog a partner reads: the shop's goods at the platform's prices,
// sold out by hand or by stock, the options' prices marked up too.
func TestPlatformCatalog(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	read := func() map[int64]app.CatalogItem {
		c, err := a.PartnerCatalog(ctx, f.partner, app.ShopRef{Ref: f.shop}, "")
		noErr(t, err)
		if c.ShopRef != f.shop || c.Platform != "Grab" || c.Currency != "PHP" || len(c.Categories) == 0 {
			t.Fatalf("catalog %+v", c)
		}
		out := map[int64]app.CatalogItem{}
		for _, cat := range c.Categories {
			for _, it := range cat.Items {
				out[it.ID] = it
			}
		}
		return out
	}
	items := read()
	// × 1.2 to the whole peso: 169.00 → 202.80 → 203.00; 69.00 → 83.00;
	// 30.00 → 36.00; hot +10.00 → +12.00
	ch := items[f.s.chicken]
	if ch.Price != 20300 || items[f.s.tea].Price != 8300 || items[f.s.water].Price != 3600 || ch.Code != "A12" || ch.SoldOut ||
		!ch.Delivery || len(ch.OptionGroups) != 1 || len(ch.OptionGroups[0].Options) != 2 || ch.OptionGroups[0].MinSelect != 1 {
		t.Fatalf("catalog items %+v", items)
	}
	for _, o := range ch.OptionGroups[0].Options {
		if (o.Name == "hot" && o.Price != 1200) || (o.Name == "mild" && o.Price != 0) {
			t.Fatalf("option %+v", o)
		}
	}
	// a price set for Grab by hand; the water sold out; the tea taken off
	// the menu; the limited one has none left
	_, err := a.DB.Exec(ctx, `INSERT INTO item_platform_prices (item_id, platform_id, price) VALUES ($1, $2, 4000)`, f.s.water, f.grab)
	noErr(t, err)
	yes, no, zero := true, false, int64(0)
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.water, app.ItemPatch{SoldOut: &yes}, f.s.staff))
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.tea, app.ItemPatch{Published: &no}, f.s.staff))
	noErr(t, a.PatchItem(ctx, f.s.branchID, f.s.limited, app.ItemPatch{LimitSet: true, Limit: &zero}, f.s.staff))
	items = read()
	if w := items[f.s.water]; w.Price != 4000 || !w.SoldOut {
		t.Fatalf("water %+v", w)
	}
	if _, ok := items[f.s.tea]; ok {
		t.Fatal("an item off the menu in the catalog")
	}
	if l := items[f.s.limited]; !l.SoldOut {
		t.Fatalf("none left, not sold out: %+v", l)
	}
	_, err = a.PartnerCatalog(ctx, f.partner, app.ShopRef{Ref: uniq("GF-")}, "")
	wantCode(t, err, "STORE_NOT_BOUND")
}
