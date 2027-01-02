package db

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// TestRollBackWithData: migrations go down over the rows that stopped them,
// or were left without their rule, and up again (review bea0966 M3-13 to
// M3-18): an appeal of a job's click, an account of the platform, a head
// office's plan, a payment whose picture is gone; and of review 1184f67 (M3-6
// to M3-10) a home's post sent again, a transfer's photo sent in again, what
// the helper wrote by itself.
func TestRollBackWithData(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var may bool
	if err := admin.QueryRowContext(ctx, `SELECT rolcreatedb OR rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&may); err != nil {
		t.Fatal(err)
	}
	if !may {
		t.Skip("the test user may not make databases")
	}
	const name = "waimai_rollback_test"
	drop := func() {
		if _, err := admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
			t.Fatal(err)
		}
	}
	drop()
	defer drop()
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := Migrate(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	d, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	run := func(q string) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	one := func(q string) (v string) {
		t.Helper()
		if err := d.QueryRowContext(ctx, q).Scan(&v); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return v
	}
	down := func(to int64) {
		t.Helper()
		if err := goose.DownToContext(ctx, d, "migrations", to); err != nil {
			t.Fatalf("down to %d: %v", to, err)
		}
	}

	run(`INSERT INTO merchants (id, name) VALUES (1, 'M');
		INSERT INTO branches (id, merchant_id, slug, name) VALUES (1, 1, 'roll-back', 'B');
		INSERT INTO brands (id, branch_id, name, slug) SELECT 901, 1, 'R', 'roll-back-2';
		INSERT INTO chain_brands (id, merchant_id, name, code, slug) VALUES (1, 1, 'H', 'HH', 'hh');
		INSERT INTO users (id, username, password_hash, display_name) VALUES (1, 'root', 'x', 'Root');
		INSERT INTO customers (id, phone) VALUES (1, '+639170000001');
		INSERT INTO customers (id, phone, ops_at) VALUES (2, 'ops:2', now())`)
	// 00586: the posts of group orders are put away, the open case of one
	// closed; the rest stay, and the run with its order is not touched
	down(585)
	run(`INSERT INTO group_runs (id, branch_id, brand_id, code, mode, serve_at, closes_at) VALUES (1, 1, 901, 'run1', 'pickup', now() + interval '2 hours', now() + interval '1 hour');
		INSERT INTO group_carts (id, customer_id, branch_id, brand_id, service_type, closes_at, code, origin) VALUES (1, 1, 1, 901, 'pickup', now() + interval '1 hour', 'cart1', 'store');
		INSERT INTO posts (id, author, branch_id, brand_id, customer_id, status, run_id, gorder_id, body, pinned_at) VALUES
			(11, 'brand', 1, 901, NULL, 'published', 1, NULL, 'x', now()), (12, 'customer', NULL, NULL, 1, 'pending', NULL, 1, 'x', NULL),
			(13, 'customer', NULL, NULL, 1, 'removed', 1, NULL, 'x', NULL), (14, 'customer', NULL, NULL, 1, 'published', NULL, NULL, 'x', NULL);
		INSERT INTO moderation_cases (target_kind, target_id, sources, priority) VALUES ('post', 12, '{words}', 2), ('post', 14, '{words}', 2), ('review', 12, '{words}', 2)`)
	if err := Migrate(ctx, u.String()); err != nil {
		t.Fatal(err)
	}
	if got := one(`SELECT string_agg(id || ':' || status || ':' || (gone_at IS NOT NULL) || ':' || (pinned_at IS NOT NULL), ' ' ORDER BY id) FROM posts`); got !=
		"11:deleted:true:false 12:deleted:true:false 13:removed:false:false 14:published:false:false" {
		t.Fatalf("the posts of group orders: %s", got)
	}
	if got := one(`SELECT string_agg(target_kind || target_id || ':' || status, ' ' ORDER BY id) FROM moderation_cases`); got != "post12:closed post14:open review12:open" {
		t.Fatalf("the cases: %s", got)
	}
	if got := one(`SELECT (SELECT status FROM group_runs) || ' ' || (SELECT status FROM group_carts)`); got != "open open" {
		t.Fatalf("the group orders: %s", got)
	}
	down(585)
	run(`DELETE FROM moderation_cases; DELETE FROM posts; DELETE FROM group_runs; DELETE FROM group_carts`)
	// 00533: a click of a job's boost and its appeal
	run(`INSERT INTO tg_boosts (id, customer_id, channel, target_kind, target_id, kind, country_code, currency, tz, daily, days, bid, suggested, starts_at, ends_at, idem_key)
			VALUES (1, 1, 'jobs', 'job', 5, 'jobs', 'PH', 'PHP', 'Asia/Manila', 1000, 1, 100, 100, now(), now() + interval '1 day', 'k');
		INSERT INTO tgc_clicks (id, boost_id, customer_id, currency, channel, target_kind, target_id, kind, slot, bid, q_e, q_c, q_r, quality, floor, price,
				charged, reason, day, viewer, nonce, shown_at)
			VALUES (1, 1, 1, 'PHP', 'jobs', 'job', 5, 'jobs', 1, 100, 1, 1, 1, 1, 50, 50, false, 'again', current_date, 'v', 'n', now());
		INSERT INTO tgc_appeals (click_id, customer_id, note) VALUES (1, 1, 'not me')`)
	// 00482: a head office's plan with a click
	run(`INSERT INTO tg_plans (id, merchant_id, branch_id, chain_brand_id, currency, daily_budget) VALUES (1, 1, 1, 1, 'PHP', 10000);
		INSERT INTO tg_day_spend (plan_id, day, spent) VALUES (1, current_date, 0);
		INSERT INTO tg_clicks (plan_id, merchant_id, branch_id, brand_id, currency, kind, slot, bid, q_e, q_c, q_r, quality, floor, price, charged, reason, day, viewer, nonce, shown_at)
			VALUES (1, 1, 1, 901, 'PHP', 'nearby', 1, 100, 1, 1, 1, 1, 50, 50, false, 'again', current_date, 'v', 'n', now())`)
	// 00490: two of the platform's keys called the same route in the same hour
	run(`INSERT INTO open_api_stats (grain, bucket, key_id, partner_id, ops_key_id, merchant_id, method, route, class, count, sum_ms, max_ms, hist)
		SELECT 'h', date_trunc('hour', now()), 0, 0, k, 0, 'GET', '/ops/v1/me', 2, 1, 1, 1, '{}' FROM generate_series(1, 2) k`)
	// 00466: an entry of the yellow pages with the platform's post is deleted with it
	run(`INSERT INTO yp_entries (id, category_id, lat, lng, place_mode, name, kind, code)
			SELECT 1, min(id), 14.5, 121, 'shop', 'Entry', 'business', 'AB12CD34' FROM yp_categories;
		INSERT INTO posts (id, author, status, yp_id, body) VALUES (1, 'platform', 'published', 1, 'x');
		UPDATE yp_entries SET post_id = 1 WHERE id = 1;
		DELETE FROM yp_entries WHERE id = 1`)
	if n := one(`SELECT count(*) FROM posts`); n != "0" {
		t.Fatalf("%s posts of a deleted entry", n)
	}

	// 00542: a home's post, deleted and sent again
	run(`INSERT INTO house_listings (id, code, customer_id, role, deal, kind, lat, lng, shown_lat, shown_lng, size_sqm, price, currency, title, expires_at)
			VALUES (1, 'AB12CD34', 1, 'owner', 'rent', 'whole', 14.5, 121, 14.5, 121, 40, 100, 'PHP', 'A home', now());
		INSERT INTO posts (id, author, customer_id, status, house_id, body) VALUES (2, 'customer', 1, 'deleted', 1, 'x'), (3, 'customer', 1, 'published', 1, 'x')`)
	// 00538: a photo whose first payment was taken back or turned down, in again
	run(`INSERT INTO fee_files (id, merchant_id, kind, image) VALUES (1, 1, 'proof', 'x'), (2, 1, 'proof', 'y');
		INSERT INTO fee_payments (id, merchant_id, branch_id, currency, source, amount, due_then, proof_file, status, decided_at)
			VALUES (1, 1, 1, 'PHP', 'merchant', 100, 0, 1, 'withdrawn', now()), (2, 1, 1, 'PHP', 'merchant', 100, 0, 1, 'submitted', NULL);
		INSERT INTO tg_topups (id, merchant_id, branch_id, currency, source, amount, proof_file, status, decided_at)
			VALUES (1, 1, 1, 'PHP', 'merchant', 100, 2, 'rejected', now()), (2, 1, 1, 'PHP', 'merchant', 100, 2, 'submitted', NULL);
		INSERT INTO fee_pay_accounts (id, country, currency, title) VALUES (1, 'PH', 'PHP', 'GCash');
		INSERT INTO tgc_topups (id, customer_id, currency, amount, account_id, method, paid_at, ref_tail, payer, payer_tail, proof_file, status, decided_at)
			VALUES (1, 1, 'PHP', 100, 1, 'GCash', now(), '123456', 'P', '1234', 2, 'rejected', now()),
				(2, 1, 'PHP', 100, 1, 'GCash', now(), '123456', 'P', '1234', 2, 'submitted', NULL)`)
	// 00550, 00549: a card and a word of the helper's own, and one of each by hand
	run(`INSERT INTO helper_learned (id, side, lang, kind, phrase, status) VALUES (1, 'customer', 'zh', 'card', 'a', 'trial'), (2, 'customer', 'zh', 'word', 'b', 'live');
		INSERT INTO helper_cards (side, kind, title, src, learned_id) VALUES ('customer', 'answer', '{"zh":"auto"}', 'auto', 1), ('customer', 'answer', '{"zh":"hand"}', 'admin', NULL);
		INSERT INTO helper_words (side, entry_id, lang, word, src, learned_id) VALUES ('customer', 'c.p.home', 'zh', 'auto', 'auto', 2), ('customer', 'c.p.home', 'zh', 'hand', 'admin', NULL)`)

	down(541)
	if got := one(`SELECT string_agg(id || ':' || coalesce(house_id, 0), ' ' ORDER BY id) FROM posts`); got != "2:0 3:1" {
		t.Fatalf("the home's posts: %s", got)
	}
	if got := one(`SELECT (SELECT string_agg(title->>'zh', ',') FROM helper_cards) || ' ' || (SELECT string_agg(word, ',') FROM helper_words)`); got != "hand hand" {
		t.Fatalf("cards and words left: %s", got)
	}
	down(537)
	if got := one(`SELECT (SELECT string_agg(id || ':' || coalesce(proof_file, 0), ' ' ORDER BY id) FROM fee_payments) || ', ' || (SELECT string_agg(id::text, ' ') FROM tg_topups)
		|| ', ' || (SELECT string_agg(id::text, ' ') FROM tgc_topups)`); got != "1:0 2:1, 2, 2" {
		t.Fatalf("the payments: %s", got)
	}
	// the words of a tag come back as they were, in their order
	down(534)
	if got, want := one(`SELECT array_to_string(words, ' ') FROM reco_tags WHERE code = 'kids'`), "育儿 孩子 宝宝 幼儿园 国际学校 上学 学校 辅导 奶粉 带娃"; got != want {
		t.Fatalf("the words of kids: %s, not %s", got, want)
	}
	down(489)
	if got := one(`SELECT phone || (CASE WHEN closed_at IS NULL THEN ' open' ELSE '' END) FROM customers WHERE id = 2`); got != "closed:2" {
		t.Fatalf("the platform's account: %s", got)
	}
	down(481)
	if got := one(`SELECT is_nullable FROM information_schema.columns WHERE table_name = 'tg_plans' AND column_name = 'brand_id'`); got != "NO" {
		t.Fatal("a plan may be nobody's")
	}
	down(428)
	// a file that a payment points to is not deleted, as it was before 00429
	if got := one(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'order_pay_claims_file_id_fkey'`); strings.Contains(got, "ON DELETE") {
		t.Fatalf("the payment's file: %s", got)
	}
	if err := Migrate(ctx, u.String()); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
