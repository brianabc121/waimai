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
// office's plan, a payment whose picture is gone.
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

	// the words of a tag come back as they were, in their order
	down(534)
	if got, want := one(`SELECT array_to_string(words, ' ') FROM reco_tags WHERE code = 'kids'`), "育儿 孩子 宝宝 幼儿园 国际学校 上学 学校 辅导 奶粉 带娃"; got != want {
		t.Fatalf("the words of kids: %s, not %s", got, want)
	}
	down(489)
	if got := one(`SELECT phone FROM customers WHERE id = 2`); got != "closed:2" {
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
