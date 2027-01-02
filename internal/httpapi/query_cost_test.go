package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// queryCostLimit is what the database may guess a query of an everyday page
// to cost at a store with 10,000 orders (docs/PERFORMANCE_DESIGN.md P18). At
// 100,000 (jit_above_cost) it compiles the query before running it, which
// takes longer than the query itself: 0.1 to 1 s at every opening. A tenth of
// that, so that a store ten times the size is clear of it too. A query that
// is over asks for too much at once: find the rows first, then read them by
// id; write a list of the allowed as IN (SELECT …), not as an EXISTS a row.
const queryCostLimit = 10000

// askedQueries keeps the statements sent, with their values.
type askedQueries struct {
	mu  sync.Mutex
	on  bool
	all []pgx.TraceQueryStartData
}

func (q *askedQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.on {
		q.all = append(q.all, d)
	}
	return ctx
}

func (q *askedQueries) start() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.on, q.all = true, nil
}

// stop is what was read since start: the SELECTs.
func (q *askedQueries) stop() (reads []pgx.TraceQueryStartData) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.on = false
	for _, x := range q.all {
		word, _, _ := strings.Cut(strings.TrimSpace(x.SQL), " ")
		if w := strings.ToUpper(word); w == "SELECT" || w == "WITH" {
			reads = append(reads, x)
		}
	}
	return reads
}
func (*askedQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// those asked several at once are asked too
func (q *askedQueries) TraceBatchStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, x := range d.Batch.QueuedQueries {
		if q.on {
			q.all = append(q.all, pgx.TraceQueryStartData{SQL: x.SQL, Args: x.Arguments})
		}
	}
	return ctx
}
func (*askedQueries) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (*askedQueries) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// TestQueryCosts opens the everyday pages in a database of its own that holds
// one busy store, and asks the database what it guesses each query to cost.
// Like the number of queries (TestQueryCounts), and unlike a time, that is the
// same on every machine.
func TestQueryCosts(t *testing.T) {
	ctx := context.Background()
	// a database of its own: 10,000 orders would be in the way of the tests
	// that check every order there is
	name := strings.ReplaceAll(uniq("waimai_cost"), "-", "_")
	var super bool
	if err := a.DB.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		t.Fatal(err)
	}
	if !super {
		t.Skip("only a superuser can add the rows past the triggers")
	}
	if _, err := a.DB.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`) })
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := db.Migrate(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	// what the guesses are made with, as the database comes: a machine set up
	// as docker-compose.yml has it guesses less than half of that
	for k, v := range map[string]string{"random_page_cost": "4", "effective_cache_size": "4GB", "work_mem": "4MB"} {
		cfg.ConnConfig.RuntimeParams[k] = v
	}
	asked := &askedQueries{}
	cfg.ConnConfig.Tracer = asked
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// and without autovacuum (once a minute): when it came by between two of the inserts below, the posts lay in
	// another order on disk and the feed's costliest query was guessed at 11,450 instead of 8,880 (CI, 2026-12-31)
	if _, err := pool.Exec(ctx, `DO $$ DECLARE r record; BEGIN
		FOR r IN SELECT c.oid::regclass AS tbl FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = 'public'::regnamespace LOOP
			EXECUTE format('ALTER TABLE %s SET (autovacuum_enabled = false)', r.tbl);
		END LOOP; END $$`); err != nil {
		t.Fatal(err)
	}
	wasApp, wasServer := a, server
	t.Cleanup(func() { a, server = wasApp, wasServer; pool.Close() })
	a = app.New(pool, "test-secret")
	a.OTPDevEcho = true
	srv := httptest.NewServer(httpapi.NewServer(a, config.Config{}, httpapi.NewHub()).Router())
	server = srv
	t.Cleanup(srv.Close)

	f := newFixture(t)
	owner, cust, admin := login(t, f.owner), verifiedCustomer(t), adminClient(t)
	orderID, _ := f.order(t, cust)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", orderID), map[string]any{})
	manyRows(t, pool, f.branchID, orderID)
	plazaRows(t, pool)
	longChats(t, pool, f.branchID)

	// one of the city's posts, for what is read under it
	var postID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM posts WHERE plaza_id = 100001 ORDER BY publish_at DESC OFFSET 20 LIMIT 1`).Scan(&postID); err != nil {
		t.Fatal(err)
	}

	// and who wrote it, for what the platform looks up of a reader
	var readerID int64
	if err := pool.QueryRow(ctx, `SELECT customer_id FROM posts WHERE id = $1`, postID).Scan(&readerID); err != nil {
		t.Fatal(err)
	}

	guest := newClient(t)

	// the conversations: one of 1,700 messages and one of 60, at the store and
	// at the platform's support (docs/IM_PERF_DESIGN.md LT5)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	bIM := fmt.Sprintf("b_%d", f.branchID)
	const longOne, shortOne = "c_100001", "c_100031"
	middle := map[string]int64{} // the number of the message in the middle of each
	for _, x := range []struct{ key, table, thread string }{
		{"store" + longOne, "chat_messages", "SELECT id FROM chat_threads WHERE customer_id = 100001"}, {"store" + shortOne, "chat_messages", "SELECT id FROM chat_threads WHERE customer_id = 100031"},
		{"desk" + longOne, "support_messages", "SELECT id FROM support_threads WHERE party = 'c_100001'"}, {"desk" + shortOne, "support_messages", "SELECT id FROM support_threads WHERE party = 'c_100031'"}} {
		var id int64
		if err := pool.QueryRow(ctx, `SELECT percentile_disc(0.7) WITHIN GROUP (ORDER BY id) FROM `+x.table+` WHERE thread_id = (`+x.thread+`)`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		middle[x.key] = id
	}
	atStore := func(who string) string { return base + "/im/" + who + "/messages" }
	atDesk := func(who string) string { return "/admin/support/" + who + "/messages" }
	up := func(path string, seq int64) string { return fmt.Sprintf("%s?before=%d", path, seq) }

	day := time.Now().AddDate(0, 0, -30).Format(time.DateOnly)
	measureCosts(t, pool, asked, []costPage{
		{owner, base + "/orders?scope=active"},
		{owner, base + "/orders?scope=history"},
		{owner, base + "/orders?scope=history&q=917"},
		{owner, base + "/order-lookup?q=100123"},
		{owner, base + "/progress"},
		{owner, base + "/progress/done"},
		{owner, base + "/dispatch"},
		{owner, base + "/dispatch/delivered"},
		{owner, base + "/riders?bar=1"},
		{owner, base + "/badges?parts=chat,groups,checklists,requests,mine,comments,meetups,hires"},
		{owner, fmt.Sprintf("/kitchen/branches/%d/board", f.branchID)},
		{owner, base + "/customer-addresses?days=0"},
		{owner, base + "/customer-addresses?days=90&q=main&sort=orders"},
		{owner, base + "/customer-addresses?days=0&q=main%2012"},
		{owner, base + "/member-list"},
		{owner, base + "/chats"},
		{owner, base + "/chats?active=1"},
		{owner, base + "/chats?waiting=1"},
		{owner, base + "/chats?c=1,2,3&o=1,2"},
		{owner, base + "/chats/of-orders?ids=1,2,3"},
		{owner, atStore(longOne)},
		{owner, up(atStore(longOne), middle["store"+longOne])},
		{owner, atStore(longOne) + "?id=long-100001-900"},
		{cust, "/customer/inbox"},
		{cust, "/customer/unread"},
		{cust, "/customer/unread?site=" + f.slug},
		{cust, "/customer/inbox?conv=notices&conv=support&conv=store:1&conv=group:1&conv=deal:1&conv=dm:1&conv=yp:1&conv=ops:1&conv=job:1&conv=hiring:1"},
		{cust, "/customer/im/" + bIM + "/messages"},
		{admin, atDesk(longOne)},
		{admin, up(atDesk(longOne), middle["desk"+longOne])},
		{admin, "/admin/support"},
		{owner, base + "/bills?from=" + day + "&to=" + time.Now().Format(time.DateOnly)},
		{owner, base + "/stock"},
		{cust, "/stores/" + f.slug},
		{cust, "/customer/orders"},
		{cust, "/mall/stores?lat=14.55&lng=121.02"},
		{cust, "/mall/stores?lat=14.55&lng=121.02&q=rice"},
		{cust, "/mall/services?lat=14.55&lng=121.02&limit=3"},
		{cust, "/mall/services?lat=14.55&lng=121.02&q=rice"},
		{cust, "/plaza/100001/feed"},
		{cust, "/plaza/100001/feed?q=lunch"},
		{cust, "/plaza/100001/feed?tab=new"},
		// one city among eighteen: the largest, a middling one and the least
		// of them, read by one signed in (again too) and by one who is not
		{cust, "/plaza/100001/feed?sets=2"},
		{guest, "/plaza/100001/feed?sets=2"},
		{cust, "/plaza/100002/feed?sets=2"},
		{guest, "/plaza/100002/feed?tab=new"},
		{cust, "/plaza/100018/feed?sets=2"},
		{cust, "/plaza/100018/feed?tab=new"},
		{guest, "/plaza/100010/feed?tab=hot"},
		{cust, fmt.Sprintf("/posts/%d/more", postID)},
		{cust, fmt.Sprintf("/posts/%d/more?offset=10&plaza=100001&lat=14.55&lng=121.02", postID)},
		// the plaza's other pages (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP20)
		{guest, "/plaza/channels?country=PH"},
		{guest, "/market/listings?plaza=100001"},
		{cust, "/market/listings?plaza=100001&lat=14.55&lng=121.02&ads=1"},
		{cust, "/market/listings?plaza=100001&tab=new&cat=phone"},
		{cust, "/market/listings?plaza=100001&lat=14.55&lng=121.02&q=917"},
		{guest, "/market/listings?plaza=100018&far=1"},
		{guest, "/jobs?plaza=100001"},
		{cust, "/jobs?plaza=100001&lat=14.55&lng=121.02&kind=part&ads=1"},
		{cust, "/jobs?plaza=100001&sort=pay&cat=cook"},
		{guest, "/jobs?plaza=100018&sort=new"},
		{guest, "/homes/home?plaza=100001"},
		{guest, "/homes/list?plaza=100001"},
		{cust, "/homes/list?plaza=100001&lat=14.55&lng=121.02&beds=2&ads=1"},
		{cust, "/homes/list?plaza=100001&sort=price_asc&offset=100"},
		{guest, "/homes/list?plaza=100018&sort=near&far=1"},
		{guest, "/yp/home?plaza=100001"},
		{guest, "/yp/list?plaza=100001"},
		{cust, "/yp/list?plaza=100001&lat=14.55&lng=121.02&cat=food&ads=1"},
		{cust, "/yp/list?plaza=100001&sort=rec&zh=1"},
		{guest, "/yp/list?plaza=100001&sort=new&offset=100"},
		{cust, "/yp/list?plaza=100001&lat=14.55&lng=121.02&q=917"},
		{guest, "/yp/list?plaza=100018"},
		{guest, "/meetups?plaza=100001"},
		{cust, "/meetups?plaza=100001&lat=14.55&lng=121.02&sort=near"},
		{cust, "/meetups?plaza=100001&map=1"},
		{guest, "/plaza/following/suggest?plaza=100001"},
		{cust, "/plaza/following/suggest?plaza=100001"},
		// what the platform looks up of "推荐" (while the city above is there:
		// a page further down has it joined to the one the seed made)
		{admin, "/admin/community/reco/rules"},
		{admin, "/admin/community/reco/readers?q=917"},
		{admin, fmt.Sprintf("/admin/community/reco/readers/%d?plaza=100001", readerID)},
		{admin, fmt.Sprintf("/admin/community/reco/posts/%d", postID)},
		{cust, "/plaza/following"},
		{cust, "/plaza/following/strip"},
		{cust, "/customer/follows"},
		{admin, "/admin/orders?phone=%2B639171000123"},
		{admin, "/admin/delivery-addresses?days=90"},
		{admin, "/admin/delivery-addresses?days=0&q=main%2012"},
		{admin, "/admin/memberships"},
		{admin, "/admin/items"},
		{admin, "/admin/items?status=sold_out&q=rice"},
		{admin, "/admin/chats"},
	})
	// What a reply and a page further up touch does not grow with the
	// conversation: the guess is not enough to tell, as the query of before
	// was guessed at 4,000 where long conversations are few, and took minutes
	// (IM-1).
	costs := func(c *client, method, path string, body any) int {
		t.Helper()
		asked.start()
		c.want(200, "", method, path, body)
		rows := 0
		for _, q := range asked.stop() {
			if cost := guessedCost(t, pool, q); cost > queryCostLimit {
				t.Errorf("%s %s: a query guessed to cost %.0f, limit %d:\n%s", method, path, cost, queryCostLimit, strings.Join(strings.Fields(q.SQL), " "))
			}
			// (who is asking is looked up now and then only: not counted)
			if strings.Contains(q.SQL, "_messages") {
				rows += touchedRows(t, pool, q)
			}
		}
		return rows
	}
	says := func(n int) map[string]any {
		return map[string]any{"text": fmt.Sprintf("on its way %d", n), "client_id": fmt.Sprintf("cost-%d", n)}
	}
	for i, x := range []struct {
		what        string
		long, short int
	}{
		{"a store's reply", costs(owner, "POST", atStore(longOne), says(1)), costs(owner, "POST", atStore(shortOne), says(2))},
		{"the platform's reply", costs(admin, "POST", atDesk(longOne), says(3)), costs(admin, "POST", atDesk(shortOne), says(4))},
		{"a page further up at the store", costs(owner, "GET", up(atStore(longOne), middle["store"+longOne]), nil), costs(owner, "GET", up(atStore(shortOne), middle["store"+shortOne]), nil)},
		{"a page further up at the platform", costs(admin, "GET", up(atDesk(longOne), middle["desk"+longOne]), nil), costs(admin, "GET", up(atDesk(shortOne), middle["desk"+shortOne]), nil)},
	} {
		t.Logf("%-35s %5d rows touched in a conversation of 1,700, %5d in one of 60", x.what, x.long, x.short)
		// (the last hundred are looked at to count the last minute's; the short one has sixty)
		if room := []int{60, 60, 10, 10}[i]; x.long > x.short+room || x.short > 300 {
			t.Errorf("%s: %d rows touched in a conversation of 1,700 messages, %d in one of 60", x.what, x.long, x.short)
		}
	}
	// the page for the search engines looks each thing for sale up in every
	// city's circle, which costs more the more there are: read without them
	if _, err := pool.Exec(ctx, `TRUNCATE market_listings CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE market_listings`); err != nil {
		t.Fatal(err)
	}
	measureCosts(t, pool, asked, []costPage{{admin, "/admin/seo"}})
}

type costPage struct {
	as   *client
	path string
}

// measureCosts opens pages and says what the database guesses each query of
// theirs to cost.
func measureCosts(t *testing.T, pool *pgxpool.Pool, asked *askedQueries, pages []costPage) {
	t.Helper()
	for _, page := range pages {
		asked.start()
		answer := page.as.want(200, "", "GET", page.path, nil)
		most, seen := 0.0, 0
		for _, q := range asked.stop() {
			cost := guessedCost(t, pool, q)
			seen, most = seen+1, max(most, cost)
			if cost > queryCostLimit {
				t.Errorf("%s: a query guessed to cost %.0f, limit %d:\n%s", page.path, cost, queryCostLimit, strings.Join(strings.Fields(q.SQL), " "))
			}
		}
		if seen == 0 {
			t.Errorf("%s: no query seen", page.path)
		}
		// a page of the plaza with nothing on it says nothing of what it costs
		for path, list := range map[string]string{"/market/listings": "listings", "/jobs?": "jobs", "/homes/list": "homes"} {
			if l, _ := answer[list].([]any); strings.HasPrefix(page.path, path) && len(l) < 5 && !strings.Contains(page.path, "q=") {
				t.Errorf("%s: %d %s", page.path, len(l), list)
			}
		}
		if strings.Contains(page.path, "/feed") && !strings.Contains(page.path, "q=") {
			if posts, _ := answer["posts"].([]any); len(posts) < 5 {
				t.Errorf("%s: %d posts", page.path, len(posts))
			}
		}
		t.Logf("%-70s %3d queries, the costliest %6.0f", page.path, seen, most)
	}
}

// guessedCost is what the database expects a query to cost, with the values
// it was sent with.
func guessedCost(t *testing.T, pool *pgxpool.Pool, q pgx.TraceQueryStartData) float64 {
	t.Helper()
	var plan []byte
	if err := pool.QueryRow(context.Background(), `EXPLAIN (FORMAT JSON) `+q.SQL, q.Args...).Scan(&plan); err != nil {
		t.Fatalf("%v\n%s", err, q.SQL)
	}
	var out []struct {
		Plan struct {
			Cost float64 `json:"Total Cost"`
		}
	}
	if err := json.Unmarshal(plan, &out); err != nil || len(out) != 1 {
		t.Fatalf("%v: %s", err, plan)
	}
	return out[0].Plan.Cost
}

// manyRows makes the store a busy one: 10,000 delivered orders of 2,000
// customers at 500 addresses, a conversation with each of them, 3,000 things
// on its menu, 500 in its stock, and 10,000 posts of those customers in its
// city, each about two things, 500 of whom the first customer follows.
func manyRows(t *testing.T, pool *pgxpool.Pool, branchID, orderID int64) {
	t.Helper()
	ctx := context.Background()
	c, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := c.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	// copies adds n rows like the one of table with that id: i counts them,
	// and other says what is not as in the first
	copies := func(table string, id int64, n int, other map[string]string) {
		t.Helper()
		rows, err := c.Query(ctx, `SELECT quote_ident(column_name) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'NEVER' ORDER BY ordinal_position`, table)
		if err != nil {
			t.Fatal(err)
		}
		cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		vals := make([]string, len(cols))
		for i, col := range cols {
			if vals[i] = `s.` + col; other[col] != "" {
				vals[i] = other[col]
			}
		}
		run(`INSERT INTO `+table+` (`+strings.Join(cols, ", ")+`) SELECT `+strings.Join(vals, ", ")+`
			FROM `+table+` s, generate_series(1, $2::int) i WHERE s.id = $1`, id, n)
	}
	run(`SET session_replication_role = replica`)
	var custID, itemRow, itemID int64
	if err := c.QueryRow(ctx, `SELECT o.customer_id, oi.id, oi.item_id FROM orders o JOIN order_items oi ON oi.order_id = o.id WHERE o.id = $1`,
		orderID).Scan(&custID, &itemRow, &itemID); err != nil {
		t.Fatal(err)
	}
	copies("customers", custID, 2000, map[string]string{"id": `100000 + i`, "phone": `'+63917' || (1000000 + i)`})
	copies("orders", orderID, 10000, map[string]string{"id": `100000 + i`, "customer_id": `100001 + i % 2000`,
		"customer_phone": `'+63917' || (1000001 + i % 2000)`, "order_no": `(9000000000000000000 + i) || order_no_check((9000000000000000000 + i)::text)::text`, "public_no": `'C-' || i`,
		"access_token_hash": `sha256(('cost' || i)::bytea)`, "day_seq": `100000 + i`, "quote_id": `NULL`, "address_line": `(i % 500) || ' Main St'`,
		"created_at": `now() - i * interval '13 minutes'`, "completed_at": `now() - i * interval '13 minutes' + interval '40 minutes'`,
		"fulfillment_status": `'delivered'`, "prep_status": `'ready'`})
	copies("order_items", itemRow, 10000, map[string]string{"id": `100000 + i`, "order_id": `100000 + i`, "prep_status": `'ready'`})
	run(`INSERT INTO plazas (id, country_code, name, slug, open, center_lat, center_lng, radius_km) VALUES (100001, 'PH', 'Makati', 'cost', 'on', 14.55, 121.02, 100)`)
	run(`INSERT INTO posts (author, customer_id, plaza_id, plaza, body, status, lat, lng, publish_at, created_at)
		SELECT 'customer', 100001 + i % 2000, 100001, 'in', 'Lunch number ' || i || ', the best in town', 'published', 14.55, 121.02,
			now() - i * interval '3 minutes', now() - i * interval '3 minutes' FROM generate_series(1, 10000) i`)
	// 17 cities more, nine of its country and eight of others, each with half
	// as many posts as the one before, 8 at the least: with one city alone a
	// plan that goes through every other city's posts looks like a good one
	// (docs/PLAZA_PERF_DESIGN.md PF17)
	run(`INSERT INTO plazas (id, country_code, name, slug, open, center_lat, center_lng, radius_km)
		SELECT 100000 + i, CASE WHEN i <= 10 THEN 'PH' ELSE (ARRAY['TH', 'VN', 'MY', 'SG'])[1 + i % 4] END, 'City ' || i, 'cost' || i, 'on', 14.55 - i * 2.5, 121.02 - i, 100
		FROM generate_series(2, 18) i`)
	run(`INSERT INTO posts (author, customer_id, plaza_id, plaza, body, status, lang, lat, lng, publish_at, created_at)
		SELECT 'customer', 100001 + k % 2000, z.id, 'in', 'Dinner number ' || k || ' of ' || z.name, 'published', 'en', z.center_lat, z.center_lng,
			now() - k * interval '7 minutes', now() - k * interval '7 minutes'
		FROM plazas z, LATERAL generate_series(1, greatest(8, 8000 >> (z.id - 100002)::int)) k WHERE z.id BETWEEN 100002 AND 100018`)
	// a third may travel, half were met by enough readers to say how good
	// they are, one in 200 is hot enough to be read further off
	run(`UPDATE posts SET travel = CASE id % 9 WHEN 0 THEN 'country' WHEN 1 THEN 'any' WHEN 2 THEN 'any' ELSE 'local' END, life = 'ever',
			heat_views = id % 60, heat_q = 60 + id * 7 % 120, heat = id % 90, reach_km = CASE WHEN id % 200 = 0 THEN 1500 ELSE 0 END
		WHERE plaza_id BETWEEN 100001 AND 100018`)
	// the lists the worker makes with the heat (makePlazaPicks)
	run(`INSERT INTO plaza_picks (kind, plaza_id, post_id) SELECT 'good', z.id, x.id FROM plazas z, LATERAL (SELECT p.id FROM posts p
		WHERE p.plaza_id = z.id ORDER BY CASE WHEN p.heat_views >= 30 THEN p.heat_q ELSE 100 END DESC, p.heat DESC, p.id DESC LIMIT 400) x WHERE z.id BETWEEN 100001 AND 100018`)
	run(`INSERT INTO plaza_picks (kind, plaza_id, post_id) SELECT 'travel', z.id, x.id FROM plazas z, LATERAL (SELECT p.id FROM posts p
		WHERE p.plaza_id = z.id AND p.travel IN ('country', 'any') AND p.heat_views >= 30 AND p.heat_q >= 100
		ORDER BY p.heat_q DESC, p.heat DESC, p.id DESC LIMIT 400) x WHERE z.id BETWEEN 100001 AND 100018`)
	run(`INSERT INTO community_settings (id, picks_at, picks_views, picks_q) VALUES (true, now(), 30, 100)
		ON CONFLICT (id) DO UPDATE SET picks_at = EXCLUDED.picks_at, picks_views = EXCLUDED.picks_views, picks_q = EXCLUDED.picks_q`)
	// (what a trigger keeps, switched off here)
	run(`INSERT INTO plaza_spans (plaza_id, lat_min, lat_max, lng_min, lng_max) SELECT plaza_id, min(lat), max(lat), min(lng), max(lng) FROM posts
		WHERE plaza_id BETWEEN 100001 AND 100018 GROUP BY plaza_id`)
	// each about two of the things posts are about (docs/PLAZA_RECO_DESIGN.md §8.1)
	run(`INSERT INTO post_tags (post_id, tag_id, w) SELECT p.id, g.id, 0.8 FROM posts p,
		LATERAL (SELECT id FROM reco_tags ORDER BY id OFFSET p.id % 20 LIMIT 2) g WHERE p.plaza_id = 100001`)
	run(`INSERT INTO chat_threads (branch_id, customer_id, last_at) SELECT $1, 100000 + i, now() - i * interval '1 hour' FROM generate_series(1, 2000) i`, branchID)
	run(`UPDATE branches SET lat = 14.55, lng = 121.02, opened_at = coalesce(opened_at, now()), country_code = 'PH', city = 'Makati' WHERE id = $1`, branchID)
	copies("menu_items", itemID, 3000, map[string]string{"id": `100000 + i`, "name": `'Rice bowl ' || i`, "sort": `i`})
	run(`INSERT INTO community_profiles (customer_id, handle) SELECT 100000 + i, 'eater' || i FROM generate_series(1, 2000) i`)
	run(`INSERT INTO customer_follows (follower_id, target_id) SELECT $1, 100000 + i FROM generate_series(1, 500) i`, custID)
	run(`INSERT INTO stock_items (id, merchant_id, class, name, unit) SELECT 100000 + i, b.merchant_id, 'raw', 'Flour ' || i, 'kg'
		FROM branches b, generate_series(1, 500) i WHERE b.id = $1`, branchID)
	run(`INSERT INTO recipe_lines (item_id, stock_item_id, qty) SELECT 100000 + i, 100001 + (i * 7 + k * 31) % 500, 1000 FROM generate_series(1, 300) i, generate_series(1, 5) k`)
	run(`SET session_replication_role = DEFAULT`)
	run(`ANALYZE`)
}

// plazaRows fills the plaza's other pages (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP20): things for sale, homes, jobs, shops of the directory and events,
// thousands in the first cities of manyRows and a few in the last, up to
// 40 km from the middle of each.
func plazaRows(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	c, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	run := func(sql string) {
		t.Helper()
		if _, err := c.Exec(ctx, sql); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	run(`SET session_replication_role = replica`)
	const spread = `FROM plazas z, LATERAL generate_series(1, CASE z.id WHEN 100001 THEN %d ELSE greatest(8, %d >> (z.id - 100002)::int) END) k,
		LATERAL (SELECT z.center_lat + ((k * 37) %% 71 - 35) * 0.01 lat, z.center_lng + ((k * 53) %% 73 - 36) * 0.01 lng) x WHERE z.id BETWEEN 100001 AND 100018`
	run(`INSERT INTO market_listings (customer_id, status, phase, country_code, plaza_id, category, title, body, condition, currency, price, lat, lng, shown_lat, shown_lng, expires_at, published_at)
		SELECT 100001 + k % 2000, 'published', CASE WHEN k % 30 = 0 THEN 'reserved' ELSE 'selling' END, z.country_code, z.id, (ARRAY['phone', 'furniture', 'home'])[1 + k % 3],
			'Thing number ' || k, 'As good as new, to be fetched', 'light', 'PHP', 1000 * (1 + k % 500), x.lat, x.lng, x.lat, x.lng, now() + interval '20 days', now() - k * interval '3 minutes' ` +
		fmt.Sprintf(spread, 10000, 8000))
	run(`INSERT INTO house_listings (customer_id, status, phase, country_code, plaza_id, deal, kind, role, code, title, currency, price, size_sqm, beds, lat, lng, shown_lat, shown_lng, expires_at, first_published_at)
		SELECT 100001 + k % 2000, 'published', 'open', z.country_code, z.id, CASE WHEN k % 4 = 0 THEN 'sale' ELSE 'rent' END, CASE WHEN k % 4 = 0 THEN 'ready' ELSE 'whole' END, 'owner', lpad((z.id % 100 * 10000 + k)::text, 8, 'H'), 'Home number ' || k,
			'PHP', 100000 * (1 + k % 500), 20 + k % 100, k / 4 % 4, x.lat, x.lng, x.lat, x.lng, now() + interval '20 days', now() - k * interval '7 minutes' ` + fmt.Sprintf(spread, 6000, 4000))
	run(`INSERT INTO hire_posts (customer_id, poster, poster_name, status, phase, country_code, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency, permit,
			place_lat, place_lng, pub_lat, pub_lng, at_lat, at_lng, at_country, expires_at, published_at)
		SELECT 100001 + k % 2000, 'person', 'Ann', 'published', 'open', z.country_code, (ARRAY['nanny', 'cook', 'waiter'])[1 + k % 3], 'Job number ' || k, CASE WHEN k % 2 = 0 THEN 'full' ELSE 'part' END, 1,
			50000 + 100 * (k % 90), 50000 + 1000 * (k % 90), 'day', 'PHP', 'have', x.lat, x.lng, x.lat, x.lng, x.lat, x.lng, z.country_code, now() + interval '20 days', now() - k * interval '9 minutes' ` +
		fmt.Sprintf(spread, 5000, 4000))
	// each entry of the directory with its post, one in ten recommended by a
	// reader, some of a customer's own; the events of forty people
	run(`INSERT INTO yp_entries (id, code, kind, customer_id, category_id, extra_cats, name, intro, place_mode, visit_km, lat, lng, plaza_id, country_code, tz, langs, post_id, rec, rec_at, created_at)
		SELECT x.id, 'Y' || lpad(x.id::text, 7, '0'), 'business', CASE WHEN x.k % 80 = 0 THEN 100001 + x.k % 2000 END, 1 + x.k % 40, CASE WHEN x.k % 5 = 0 THEN ARRAY[1 + (x.k + 9) % 40]::bigint[] ELSE '{}' END,
			'Shop number ' || x.k, 'Open since 1990, near the station', CASE x.k % 6 WHEN 0 THEN 'visit' WHEN 1 THEN 'online' ELSE 'shop' END, CASE WHEN x.k % 12 = 0 THEN 20 END,
			x.lat, x.lng, x.plaza, x.country_code, 'Asia/Manila', CASE WHEN x.k % 2 = 0 THEN '{zh,en}'::text[] ELSE '{en}' END, 1000000 + x.id, CASE WHEN x.k % 10 = 0 THEN 1 ELSE 0 END,
			CASE WHEN x.k % 10 = 0 THEN now() END, now() - x.k * interval '11 minutes'
		FROM (SELECT 200000 + row_number() OVER () AS id, z.id AS plaza, z.country_code, k, x.lat, x.lng ` + fmt.Sprintf(spread, 8000, 4000) + `) x`)
	run(`INSERT INTO posts (id, author, customer_id, plaza_id, plaza, topic, body, status, lat, lng, yp_id, likes, publish_at, created_at)
		SELECT e.post_id, CASE WHEN e.customer_id IS NULL THEN 'platform' ELSE 'customer' END, e.customer_id, e.plaza_id, '', 'yp', e.name, 'published', e.lat, e.lng, e.id, e.rec, e.created_at, e.created_at
		FROM yp_entries e WHERE e.id > 200000`)
	run(`INSERT INTO post_likes (post_id, customer_id) SELECT e.post_id, 100001 + e.id % 2000 FROM yp_entries e WHERE e.id > 200000 AND e.rec > 0`)
	run(`INSERT INTO meetups (id, code, host_kind, customer_id, title, category, starts_at, ends_at, tz, place_kind, place_name, lat, lng, plaza_id, country_code, max_people, closes_at, going, post_id)
		SELECT x.id, 'M' || lpad(x.id::text, 7, '0'), 'customer', 100001 + x.k % 40, 'Meetup number ' || x.k, (ARRAY['sport', 'food', 'hobby'])[1 + x.k % 3], now() + x.k * interval '1 hour',
			now() + x.k * interval '1 hour' + interval '2 hours', 'Asia/Manila', 'public', 'The park', x.lat, x.lng, x.plaza, x.country_code, 50, now() + x.k * interval '1 hour' - interval '30 minutes', 41, 2000000 + x.id
		FROM (SELECT 300000 + row_number() OVER () AS id, z.id AS plaza, z.country_code, k, x.lat, x.lng ` + fmt.Sprintf(spread, 300, 100) + `) x`)
	run(`INSERT INTO posts (id, author, customer_id, plaza_id, plaza, topic, body, status, lat, lng, meetup_id, publish_at, created_at)
		SELECT m.post_id, 'customer', m.customer_id, m.plaza_id, '', 'meetup', m.title, 'published', m.lat, m.lng, m.id, now() - interval '1 day', now() - interval '1 day' FROM meetups m WHERE m.id > 300000`)
	run(`INSERT INTO meetup_people (meetup_id, customer_id, status) SELECT m.id, 100001 + (m.id * 7 + n * 13) % 2000, 'going' FROM meetups m, generate_series(1, 40) n WHERE m.id > 300000`)
	run(`SET session_replication_role = DEFAULT`)
	run(`ANALYZE`)
}

// touchedRows is how many rows the database reads for a query: those it
// takes and those it throws away, each time over.
func touchedRows(t *testing.T, pool *pgxpool.Pool, q pgx.TraceQueryStartData) int {
	t.Helper()
	var plan []byte
	if err := pool.QueryRow(context.Background(), `EXPLAIN (ANALYZE, TIMING OFF, FORMAT JSON) `+q.SQL, q.Args...).Scan(&plan); err != nil {
		t.Fatalf("%v\n%s", err, q.SQL)
	}
	type node struct {
		Table   string  `json:"Relation Name"`
		Rows    float64 `json:"Actual Rows"`
		Loops   float64 `json:"Actual Loops"`
		Dropped float64 `json:"Rows Removed by Filter"`
		Plans   []node
	}
	var out []struct{ Plan node }
	if err := json.Unmarshal(plan, &out); err != nil || len(out) != 1 {
		t.Fatalf("%v: %s", err, plan)
	}
	n := 0.0
	var walk func(x node)
	walk = func(x node) {
		if x.Table != "" {
			n += (x.Rows + x.Dropped) * x.Loops
		}
		for _, y := range x.Plans {
			walk(y)
		}
	}
	walk(out[0].Plan)
	return int(n)
}

// longChats gives thirty of the store's conversations 1,700 messages each,
// and one 60, and twenty of the platform's the same: with all of them short
// a query that goes through the conversation once for each of its messages
// looks like a good one (docs/IM_PERF_DESIGN.md LT5).
func longChats(t *testing.T, pool *pgxpool.Pool, branchID int64) {
	t.Helper()
	ctx := context.Background()
	c, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	for _, sql := range []string{
		`SET session_replication_role = replica`,
		`INSERT INTO chat_messages (thread_id, sender, staff_user_id, kind, body, im_msg_id, client_msg_id, sent_at)
			SELECT t.id, CASE WHEN i % 2 = 0 THEN 'store' ELSE 'customer' END, CASE WHEN i % 2 = 0 THEN (SELECT min(id) FROM users) END, 'text', 'Message number ' || i,
				'im-long-' || t.customer_id || '-' || i, 'long-' || t.customer_id || '-' || i, now() - (1701 - i) * interval '10 minutes'
			FROM chat_threads t, LATERAL generate_series(1, CASE WHEN t.customer_id = 100031 THEN 60 ELSE 1700 END) i
			WHERE t.customer_id BETWEEN 100001 AND 100031 ORDER BY i, t.id`,
		`INSERT INTO support_threads (party, customer_id, last_at) SELECT 'c_' || c, c, now() - (c - 100000) * interval '1 hour' FROM generate_series(100001, 100031) c`,
		`INSERT INTO support_messages (thread_id, sender, staff_user_id, kind, body, im_msg_id, client_msg_id, sent_at)
			SELECT t.id, CASE WHEN i % 2 = 0 THEN 'platform' ELSE 'customer' END, CASE WHEN i % 2 = 0 THEN (SELECT min(id) FROM users) END, 'text', 'Message number ' || i,
				'im-desk-' || t.customer_id || '-' || i, 'desk-' || t.customer_id || '-' || i, now() - (1701 - i) * interval '10 minutes'
			FROM support_threads t, LATERAL generate_series(1, CASE WHEN t.customer_id = 100031 THEN 60 ELSE 1700 END) i
			WHERE t.customer_id BETWEEN 100012 AND 100031 OR t.customer_id = 100001 ORDER BY i, t.id`,
		`SET session_replication_role = DEFAULT`,
		`ANALYZE`,
	} {
		if _, err := c.Exec(ctx, sql); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
}
