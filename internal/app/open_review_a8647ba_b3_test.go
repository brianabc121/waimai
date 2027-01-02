package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// Review a8647ba of the open API, third batch: limits, signatures and
// reliability (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 3 批”). Each
// of these failed before the fix.

// openKeyFor is a key of the store's owner, two-step sign-in on.
func openKeyFor(t *testing.T, s *store) (*app.User, *app.OpenKey, string) {
	t.Helper()
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	openAPIOn(t, s.branchID)
	k, token, err := testApp.CreateOpenKey(context.Background(), u, s.branchID, app.OpenKeyInput{Name: uniq("k"),
		BranchIDs: []int64{s.branchID}, Perms: []string{"order.view", "menu.edit"}, Password: "password1"})
	noErr(t, err)
	return u, k, token
}

// D-6: an event whose transaction commits after a later one was read comes
// after it, not behind the reader's cursor.
func TestReviewA8647bEventsInPublishedOrder(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	_, k, _ := openKeyFor(t, s) // a store with a key writes events
	publish := func() {
		t.Helper()
		// the events of the last seconds waited before the fix: these are
		// older, so that only the order is tested
		_, err := a.DB.Exec(ctx, `UPDATE open_events SET created_at = now() - interval '5 seconds' WHERE merchant_id=$1`, k.MerchantID)
		noErr(t, err)
		for {
			n, err := a.FanOutEvents(ctx)
			noErr(t, err)
			if n == 0 {
				return
			}
		}
	}
	publish()
	read := func(since int64) []int64 {
		t.Helper()
		l, err := a.OpenEventsSince(ctx, k.MerchantID, nil, nil, app.OpenExportKinds, since, 100)
		noErr(t, err)
		ids := []int64{}
		for _, e := range l {
			ids = append(ids, e.ID)
		}
		return ids
	}
	start := read(0)
	cursor := int64(0)
	if len(start) > 0 {
		cursor = start[len(start)-1]
	}

	// a change begins (its event numbered first), another is written and
	// read meanwhile; the events as the triggers write them, without the
	// changes, which would wait for each other
	slow, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer slow.Rollback(ctx)
	var first, second int64
	_, err = slow.Exec(ctx, `SELECT open_event($1, 'item.sold_out', 'item', $2, '{}')`, s.branchID, s.chicken)
	noErr(t, err)
	noErr(t, slow.QueryRow(ctx, `SELECT max(id) FROM open_events WHERE object_kind='item' AND object_id=$1`, s.chicken).Scan(&first))
	_, err = a.DB.Exec(ctx, `SELECT open_event($1, 'item.sold_out', 'item', $2, '{}')`, s.branchID, s.water)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM open_events WHERE object_kind='item' AND object_id=$1`, s.water).Scan(&second))
	if first == 0 || second <= first {
		t.Fatalf("events %d, %d", first, second)
	}
	publish()
	got := read(cursor)
	if len(got) != 1 || got[0] != second {
		t.Fatalf("while the first is written: %v, want [%d]", got, second)
	}
	cursor = got[0]

	// it commits: read after the cursor, not lost behind it
	noErr(t, slow.Commit(ctx))
	publish()
	if got := read(cursor); len(got) != 1 || got[0] != first {
		t.Fatalf("after the first committed: %v, want [%d]", got, first)
	}
	// from the start, in the order published
	if got := read(0); len(got) < 2 || got[len(got)-2] != second || got[len(got)-1] != first {
		t.Fatalf("all: %v", got)
	}
}

// A-5: a key changed twice within a day: the first value, which the
// program may still use, keeps its own day; a third change waits.
func TestReviewA8647bKeyChangedTwice(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	u, k, v0 := openKeyFor(t, s)
	_, v1, err := a.RotateOpenKey(ctx, u, s.branchID, k.ID, "password1")
	noErr(t, err)
	_, v2, err := a.RotateOpenKey(ctx, u, s.branchID, k.ID, "password1")
	noErr(t, err)
	for i, v := range []string{v0, v1, v2} {
		if c, err := a.OpenCallerByKey(ctx, v); err != nil || c.Key.ID != k.ID {
			t.Fatalf("value %d after two changes: %v", i, err)
		}
	}
	_, _, err = a.RotateOpenKey(ctx, u, s.branchID, k.ID, "password1")
	wantCode(t, err, "KEY_ROTATING")
	// the first one's day over: changed again, the second keeps its day
	_, err = a.DB.Exec(ctx, `UPDATE api_keys SET older_until = now() - interval '1 second' WHERE id=$1`, k.ID)
	noErr(t, err)
	_, err = a.OpenCallerByKey(ctx, v0)
	wantCode(t, err, "KEY_INVALID")
	_, v3, err := a.RotateOpenKey(ctx, u, s.branchID, k.ID, "password1")
	noErr(t, err)
	for i, v := range []string{v1, v2, v3} {
		if _, err := a.OpenCallerByKey(ctx, v); err != nil {
			t.Fatalf("value %d after the third change: %v", i+1, err)
		}
	}
	_, err = a.OpenCallerByKey(ctx, v0)
	wantCode(t, err, "KEY_INVALID")
	// revoked: every value says so
	noErr(t, a.RevokeOpenKey(ctx, u, s.branchID, k.ID, "test", "password1"))
	for _, v := range []string{v1, v2, v3} {
		_, err := a.OpenCallerByKey(ctx, v)
		wantCode(t, err, "KEY_REVOKED")
	}
}

// A-2: a request cut short (the process stopped) leaves its key claimed
// with no answer: after OpenIdemStale the same key runs again.
func TestReviewA8647bIdempotencyKeyCutShort(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	_, k, _ := openKeyFor(t, s)
	key, hash := uniq("idem"), []byte("same body")
	hit, err := a.OpenIdemClaim(ctx, k.ID, "POST /open/v1/x", key, hash)
	noErr(t, err)
	if hit != nil {
		t.Fatalf("first claim: %+v", hit)
	}
	_, err = a.OpenIdemClaim(ctx, k.ID, "POST /open/v1/x", key, hash)
	wantCode(t, err, "IDEMPOTENCY_IN_PROGRESS")
	_, err = a.DB.Exec(ctx, `UPDATE idempotency_records SET created_at = now() - make_interval(secs => $2)
		WHERE key=$1 AND response IS NULL`, key, (app.OpenIdemStale + time.Second).Seconds())
	noErr(t, err)
	hit, err = a.OpenIdemClaim(ctx, k.ID, "POST /open/v1/x", key, hash)
	noErr(t, err)
	if hit != nil {
		t.Fatalf("taken over: %+v", hit)
	}
	// taken over now: running again, the next one waits
	_, err = a.OpenIdemClaim(ctx, k.ID, "POST /open/v1/x", key, hash)
	wantCode(t, err, "IDEMPOTENCY_IN_PROGRESS")
}

// A-9: 0 is no limit for the 15 minutes and the merchant's day, on the
// sandbox too; at a time is at least one.
func TestReviewA8647bLimitOfNothing(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	l := app.DefaultOpenLimits
	l.Quarter.Rate, l.MerchantDaily.Rate = 0, 0
	h := l.Halved()
	if h.Quarter.Rate != 0 || h.MerchantDaily.Rate != 0 || h.Read.Rate != 5 || h.Concurrent.Rate != 2 {
		t.Fatalf("halved: %+v", h)
	}
	_, k, _ := openKeyFor(t, newStore(t, false))
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM api_limit_rules WHERE scope='key' AND scope_id=$1`, k.ID) })
	err := a.SaveOpenLimitRule(ctx, app.AdminActor{ID: 1}, app.OpenLimitRule{Scope: "key", ScopeID: k.ID, Layer: "concurrent", Rate: 0}, false)
	wantCode(t, err, "VALIDATION")
	noErr(t, a.SaveOpenLimitRule(ctx, app.AdminActor{ID: 1}, app.OpenLimitRule{Scope: "key", ScopeID: k.ID, Layer: "concurrent", Rate: 1}, false))
	noErr(t, a.SaveOpenLimitRule(ctx, app.AdminActor{ID: 1}, app.OpenLimitRule{Scope: "key", ScopeID: k.ID, Layer: "quarter", Rate: 0}, false))
}

// A-4: a call that began in the last 15 minutes and ended in these does
// not clear these' counts.
func TestReviewA8647bQuarterNeverGoesBack(t *testing.T) {
	a := need(t)
	st := a.NewOpenStats(t.Logf)
	now := time.Now()
	q := now.UTC().Truncate(15 * time.Minute)
	if now.Sub(q) < 2*time.Second || q.Add(15*time.Minute).Sub(now) < 2*time.Second {
		time.Sleep(3 * time.Second) // not on the edge
		now = time.Now()
		q = now.UTC().Truncate(15 * time.Minute)
	}
	const key, merchant = 987654321, 987654321
	st.Record(app.OpenRequest{At: now, KeyID: key, MerchantID: merchant, Method: "GET", Route: "/open/v1/me", Status: 200})
	st.Record(app.OpenRequest{At: now, KeyID: key, MerchantID: merchant, Method: "GET", Route: "/open/v1/me", Status: 200})
	st.Record(app.OpenRequest{At: q.Add(-time.Second), KeyID: key, MerchantID: merchant, Method: "GET", Route: "/open/v1/me", Status: 200})
	if used, day := st.Used(key, merchant); used != 2 || day != 3 {
		t.Fatalf("15 minutes %d (want 2), day %d (want 3)", used, day)
	}
}

// F-4: the sandbox, on the internet with OTP_DEV_ECHO on, keeps the daily
// cap of codes by address (and of new stores, the same switch).
func TestReviewA8647bSandboxKeepsAddressCaps(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	if !a.OTPDevEcho {
		t.Skip("the tests run with OTP_DEV_ECHO")
	}
	ip := fmt.Sprintf("198.51.100.%d", time.Now().UnixNano()%200+20)
	_, err := a.DB.Exec(ctx, `DELETE FROM phone_verifications WHERE ip=$1`, ip)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO phone_verifications (phone, code_hash, expires_at, ip, purpose)
		SELECT '+6391' || lpad(g::text, 8, '0'), '\x00'::bytea, now(), $1, 'customer' FROM generate_series(1, $2) g`, ip, app.OTPDailyPerIP)
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM phone_verifications WHERE ip=$1`, ip) })
	phone := func() string { return fmt.Sprintf("+6392%08d", time.Now().UnixNano()%1e8) }
	// tests and demos: no cap by address
	_, err = a.RequestOTP(ctx, phone(), ip)
	noErr(t, err)
	sandbox(t)
	_, err = a.RequestOTP(ctx, phone(), ip)
	wantCode(t, err, "OTP_DAILY_LIMIT")
}

// E-6: a rider update with a time far ahead does not hold back the real
// ones; at the same second the further status stands; once taken away the
// rider does not go back; and an update without a time (ours) a little
// behind the platform's last one still counts.
func TestReviewA8647bRiderNeverGoesBack(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	push := func() (app.PushRef, int64) {
		t.Helper()
		no := uniq("GF-")
		r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
		noErr(t, err)
		id := pushedOrder(t, r.OrderID)
		checked(t, "推单", id)
		return app.PushRef{No: no}, id
	}
	rider := func(ref app.PushRef, status string, at *time.Time) *app.PushResult {
		t.Helper()
		r, err := a.PushRider(ctx, f.partner, ref, app.PushRiderInput{Status: status, OccurredAt: at})
		noErr(t, err)
		return r
	}
	kept := func(id int64) (string, time.Time) {
		t.Helper()
		var st string
		var at time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT rider_status, rider_at FROM platform_pushes WHERE order_id=$1`, id).Scan(&st, &at))
		return st, at
	}

	// an hour ahead (a wrong time zone): taken as now
	ref, id := push()
	ahead := time.Now().Add(time.Hour)
	rider(ref, "assigned", &ahead)
	if _, at := kept(id); at.After(time.Now().Add(time.Minute)) {
		t.Fatalf("kept an hour ahead: %v", at)
	}
	if r := rider(ref, "picked_up", nil); r.Ignored || r.RiderStatus != "picked_up" {
		t.Fatalf("picked up after a time ahead: %+v", r)
	}
	checked(t, "骑手取走", id)

	// the same second, out of order: delivered stands
	ref, id = push()
	sec := time.Now().Truncate(time.Second)
	rider(ref, "delivered", &sec)
	if r := rider(ref, "picked_up", &sec); !r.Ignored || r.RiderStatus != "delivered" {
		t.Fatalf("picked up over delivered at the same second: %+v", r)
	}
	// taken away: an earlier status later does not go back over it
	later := sec.Add(time.Second)
	if r := rider(ref, "assigned", &later); !r.Ignored || r.RiderStatus != "delivered" {
		t.Fatalf("assigned over delivered: %+v", r)
	}

	// the platform's clock a minute ahead, then an update without a time
	ref, id = push()
	soon := time.Now().Add(time.Minute)
	rider(ref, "assigned", &soon)
	if r := rider(ref, "arrived", nil); r.Ignored || r.RiderStatus != "arrived" {
		t.Fatalf("arrived (our time) a minute behind assigned (theirs): %+v", r)
	}
	if st, at := kept(id); st != "arrived" || at.Before(soon.Add(-time.Second)) {
		t.Fatalf("kept %s at %v: the time went back", st, at)
	}
	// but an older status of before stays ignored
	before := time.Now().Add(-time.Minute)
	if r := rider(ref, "assigned", &before); !r.Ignored {
		t.Fatalf("an older assigned: %+v", r)
	}
	checked(t, "骑手到店", id)
}

// E2-1: a pushed order the store accepts itself tells the order desk at
// once, as any new order does.
func TestReviewA8647bStoreAcceptedPushRings(t *testing.T) {
	f := newPushStore(t, "store")
	ctx, a := context.Background(), testApp
	lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(lctx, os.Getenv("TEST_DATABASE_URL"))
	noErr(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(lctx, "LISTEN "+app.NotifyChannel)
	noErr(t, err)
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(uniq("GF-"), 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "门店接单的推单", id)
	if r.Status != "pending" {
		t.Fatalf("pushed: %+v", r)
	}
	for {
		n, err := conn.WaitForNotification(lctx)
		if err != nil {
			t.Fatalf("the order desk was not told of order %d: %v", id, err)
		}
		var ev app.Event
		if json.Unmarshal([]byte(n.Payload), &ev) == nil && ev.OrderID == id && ev.BranchID == f.s.branchID {
			return
		}
	}
}

// E2-8 (PRICING_CHECK §3 row 78, KF1): a brand with a menu of its own: a
// pushed line finds by code only the goods the brand sells, named as the
// brand names them; the store's other goods are 未对应. The prices are the
// platform's as ever.
func TestReviewA8647bPushToABrandsMenu(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	grab := grabFor(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET code = CASE id WHEN $1 THEN 'A12' WHEN $2 THEN 'D03' END WHERE id IN ($1, $2)`,
		s.chicken, s.water)
	noErr(t, err)
	var chickenName string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM menu_items WHERE id=$1`, s.chicken).Scan(&chickenName))
	hd, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("HD"), Delivery: true})
	noErr(t, err)
	var in app.BrandMenuInput
	noErr(t, jsonInto(`{"own_menu": true, "categories": [{"key": "a", "name": "招牌"}],
		"items": [{"item_id": `+itoa(s.chicken)+`, "category_key": "a", "name": "招牌鸡", "published": true}]}`, &in))
	_, err = a.SaveBrandMenu(ctx, s.branchID, hd.ID, s.staff, in)
	noErr(t, err)
	c, m := 3000, 2000
	_, err = a.SaveBranchPlatforms(ctx, s.branchID, hd.ID, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		OwnCommission: &c, OwnMarkup: &m, RoundStep: 100}})
	noErr(t, err)
	p, _, err := a.AdminCreatePartner(ctx, app.AdminActor{ID: 1}, app.OpenPartnerInput{Name: uniq("聚合"), PlatformIDs: []int64{grab},
		AcceptMode: "auto"})
	noErr(t, err)
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	code, err := a.NewBindingCode(ctx, u, s.branchID, hd.ID, grab, "password1")
	noErr(t, err)
	shop := uniq("GF-")
	_, err = a.BindShop(ctx, p, code.Code, shop)
	noErr(t, err)

	// KF-S1's lines: chicken 205.00 × 2, water 36.00; the store's 50.00,
	// Grab's 20.00, paid 376.00
	fx := &pushFixture{s: s, grab: grab, partner: p, shop: shop}
	r, err := a.PushOrder(ctx, p, fx.kfs1(uniq("GF-"), 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "品牌推单", id)
	type line struct {
		name, base string
		item       int64
		hidden     bool
		total      int64
	}
	rows, err := a.DB.Query(ctx, `SELECT oi.name, oi.base_name, oi.item_id, mi.placeholder, oi.unit_price * oi.qty
		FROM order_items oi JOIN menu_items mi ON mi.id = oi.item_id WHERE oi.order_id=$1 ORDER BY oi.id`, id)
	noErr(t, err)
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
		var l line
		return l, r.Scan(&l.name, &l.base, &l.item, &l.hidden, &l.total)
	})
	noErr(t, err)
	if len(lines) != 2 {
		t.Fatalf("lines %+v", lines)
	}
	// the brand's chicken, its name and the store's beside it
	if lines[0].item != s.chicken || lines[0].name != "招牌鸡" || lines[0].base != chickenName || lines[0].total != 41000 {
		t.Fatalf("the brand's chicken: %+v (store's name %q)", lines[0], chickenName)
	}
	// the water the brand does not sell: 未对应, at the platform's 36.00
	if lines[1].item == s.water || !lines[1].hidden || lines[1].total != 3600 {
		t.Fatalf("the water: %+v", lines[1])
	}
	// KF-S1's figures as ever: 376.00, one line not matched
	if r.Total != 37600 || r.AmountCheck != "ok" || r.UnmatchedLines != 1 {
		t.Fatalf("pushed: %+v", r)
	}
	if !strings.Contains(r.PublicNo, "Grab") {
		t.Fatalf("number %q", r.PublicNo)
	}
}
