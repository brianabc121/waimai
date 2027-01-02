package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// queryLimits is how many statements each of the most used requests may send
// to the database (docs/PERFORMANCE_DESIGN.md P17). Unlike a time, the
// number is the same on every machine. When a change really needs more, raise
// it here and say why in the pull request; when it needs fewer, lower it.
var queryLimits = map[string]int{
	"store page":           31,
	"quote":                40, // +1: whether a friend may pay it (payAskReady, docs/PAY_FOR_ME_DESIGN.md §4.1)
	"the customer's order": 28, // +3: who looks at it, whether a friend pays it or was asked to, and whether one may be (friendPayOf, docs/PAY_FOR_ME_DESIGN.md §4.3)
	"the customer's list":  8,
	"who is signed in":     8,
	"order desk":           22, // +1: the outside courier booked or on the way (loadCouriers, docs/COURIER_PICKUP_DESIGN.md §5); +1: which orders a friend pays, all of the list in one (deskPayAsks, docs/PAY_FOR_ME_DESIGN.md §7)
	"riders":               12,
	"menu numbers":         18,
	"kitchen":              22, // +1: which orders were sent back to it (markSentBack, docs/ORDER_ACTIONS_DESIGN.md); +1: the courier coming for the bag (loadCouriers, docs/COURIER_PICKUP_DESIGN.md §6)
	"dispatch":             38, // +1: which orders a friend pays (deskPayAsks, as the order desk)
	"bills":                4,  // the sums are of the whole period, the orders of one page (docs/MERCHANT_PERF_DESIGN.md SD9)
	"head office":          23,
	"members":              4,
	"the whole inbox":      18, // +1: who waits under 陌生消息 (inboxStrangers, docs/CONTACTS_DESIGN.md §6); +2: the people on Telegram, and the customer's bot (docs/TELEGRAM_DESIGN.md HT7, HT8)
	"a row of the inbox":   6,  // +1: the same line, told again with the row that changed; +1: how the customer's Telegram bot is, a line of the page too
	"the number on 消息":     2,
}

// queryCount counts the statements sent for one request, by the request's context.
type queryCount struct{}

func (queryCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if n, ok := ctx.Value(queryCount{}).(*countedQueries); ok {
		n.n.Add(1)
		if n.log != nil {
			n.log(d.SQL)
		}
	}
	return ctx
}
func (queryCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type countedQueries struct {
	n   atomic.Int64
	log func(sql string)
}

func TestQueryCounts(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Tracer = queryCount{}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ca := app.New(pool, "test-secret")
	ca.OTPDevEcho = true
	router := httpapi.NewServer(ca, config.Config{}, httpapi.NewHub()).Router()
	var now atomic.Pointer[countedQueries]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := now.Load(); q != nil {
			r = r.WithContext(context.WithValue(r.Context(), queryCount{}, q))
		}
		router.ServeHTTP(w, r)
	}))
	was := server
	server = srv
	t.Cleanup(func() { server = was; srv.Close() })

	f := newFixture(t)
	owner, cust := login(t, f.owner), verifiedCustomer(t)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	_, token := f.order(t, cust)
	// a chain of two stores, and more of them for the second count
	chain, admin := newFixture(t), adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, chain.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	store := func() {
		t.Helper()
		admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Another", "slug": uniq("another")})
	}
	store()
	boss := login(t, chain.owner)
	order := func() {
		t.Helper()
		id, _ := f.order(t, cust)
		owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
		owner.want(200, "", "PUT", base+"/members/0", map[string]any{"name": "Ann", "phone": newPhone(), "source": "phone"})
	}
	reads := []struct {
		name string
		run  func()
	}{
		{"store page", func() { cust.want(200, "", "GET", "/stores/"+f.slug, nil) }},
		{"quote", func() {
			cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
				"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
		}},
		{"the customer's order", func() { cust.want(200, "", "GET", "/customer/orders/"+token, nil) }},
		{"the customer's list", func() { cust.want(200, "", "GET", "/customer/orders", nil) }},
		{"who is signed in", func() { owner.want(200, "", "GET", "/auth/me", nil) }},
		{"order desk", func() { owner.want(200, "", "GET", base+"/orders?scope=active", nil) }},
		{"riders", func() { owner.want(200, "", "GET", base+"/riders?bar=1", nil) }},
		{"menu numbers", func() {
			owner.want(200, "", "GET", base+"/badges?parts=chat,groups,checklists,requests,mine,comments,meetups,hires", nil)
		}},
		{"kitchen", func() { owner.want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/board", f.branchID), nil) }},
		{"dispatch", func() { owner.want(200, "", "GET", base+"/dispatch", nil) }},
		{"bills", func() { owner.want(200, "", "GET", base+"/bills?from=2026-01-01&to=2026-12-31", nil) }},
		// what docs/RECOMPUTE_DESIGN.md made one reading of all the stores, and
		// of what is kept by member (CF12, CF5)
		{"head office", func() { boss.want(200, "", "GET", fmt.Sprintf("/hq/%d/overview?period=month", mid), nil) }},
		// what a message has the open pages read (docs/IM_PERF_DESIGN.md LT9)
		{"the whole inbox", func() { cust.want(200, "", "GET", "/customer/inbox", nil) }},
		{"a row of the inbox", func() { cust.want(200, "", "GET", "/customer/inbox?conv=notices", nil) }},
		{"the number on 消息", func() { cust.want(200, "", "GET", "/customer/unread", nil) }},
		{"members", func() { owner.want(200, "", "GET", base+"/member-list", nil) }},
	}
	// twice: what is kept for a while is there the second time
	count := func(run func(), log func(string)) int {
		run()
		q := &countedQueries{log: log}
		now.Store(q)
		defer now.Store(nil)
		run()
		return int(q.n.Load())
	}
	few := map[string]int{}
	order()
	order()
	for _, r := range reads {
		few[r.name] = count(r.run, nil)
	}
	for range 6 {
		order()
	}
	store()
	store()
	for _, r := range reads {
		n := count(r.run, nil)
		limit, ok := queryLimits[r.name]
		if !ok {
			t.Fatalf("no limit for %q", r.name)
		}
		t.Logf("%-22s%3d statements, limit %d", r.name, n, limit)
		// one more statement for each order, or store, is what makes a busy one slow
		if n > few[r.name] {
			t.Errorf("%s: %d statements with 3 orders and 2 stores, %d with 9 and 4: some are sent for each", r.name, few[r.name], n)
		}
		if n > limit {
			t.Errorf("%s: %d statements, the limit is %d (queryLimits says what to do)", r.name, n, limit)
			count(r.run, func(sql string) { t.Logf("  %.160s", sql) })
		}
	}
}
