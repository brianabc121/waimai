-- 造一份大数据：3 万个顾客、600 家店（每家 40 个商品）、20 万张订单（门店 1 一年 6 万张，
-- 另外 100 家店各 1,400 张）。只给压测用的库跑，不要在正式库跑：
--   make migrate seed（DATABASE_URL 指向新建的空库），在页面上下一单并送达，然后
--   psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/perf/bulk.sql
-- 都是照演示数据复制的，内容重复，压缩率会比真数据好看；订单没有明细行。
SET session_replication_role = replica;
SET synchronous_commit = off;

INSERT INTO customers SELECT r.* FROM generate_series(1, 30000) g,
  (SELECT to_jsonb(t) j FROM customers t ORDER BY id LIMIT 1) c,
  LATERAL jsonb_populate_record(NULL::customers, c.j || jsonb_build_object('id', 100000 + g, 'phone', '+639' || lpad((100000000 + g)::text, 9, '0'))) r;

-- 照门店 3–8 复制，散在马卡蒂周围
INSERT INTO branches SELECT r.* FROM generate_series(1, 600) g
  JOIN LATERAL (SELECT to_jsonb(t) j FROM branches t WHERE id = 3 + (g % 6)) c ON true,
  LATERAL jsonb_populate_record(NULL::branches, c.j || jsonb_build_object('id', 10000 + g, 'slug', 'bulk' || g, 'store_no', 500000 + g, 'store_code', '',
    'name', (c.j->>'name') || g, 'lat', (c.j->>'lat')::float8 + (random() - 0.5) * 0.2, 'lng', (c.j->>'lng')::float8 + (random() - 0.5) * 0.2)) r;
INSERT INTO brands SELECT r.* FROM generate_series(1, 600) g
  JOIN LATERAL (SELECT to_jsonb(t) j FROM brands t WHERE branch_id = 3 + (g % 6) AND is_main LIMIT 1) c ON true,
  LATERAL jsonb_populate_record(NULL::brands, c.j || jsonb_build_object('id', 10000 + g, 'branch_id', 10000 + g, 'slug', 'bulk' || g, 'store_no', 500000 + g,
    'code', '', 'run_code', null, 'chain_brand_id', null)) r;
INSERT INTO menu_items SELECT r.* FROM generate_series(1, 600) g CROSS JOIN generate_series(1, 40) k
  JOIN LATERAL (SELECT to_jsonb(t) j FROM menu_items t WHERE branch_id = 1 ORDER BY id OFFSET k % 8 LIMIT 1) c ON true,
  LATERAL jsonb_populate_record(NULL::menu_items, c.j || jsonb_build_object('id', 1000000 + g * 100 + k, 'branch_id', 10000 + g,
    'name', (c.j->>'name') || k, 'hq_item_id', null)) r;

-- 订单照门店 1 第一张已完成的复制
CREATE FUNCTION pg_temp.ono(n bigint) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE a text := '2025' || lpad(n::text, 15, '0');
BEGIN
  FOR d IN 0..9 LOOP IF order_no_check(a || d) = 0 THEN RETURN a || d; END IF; END LOOP;
  RETURN NULL;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM orders WHERE branch_id = 1 AND completed_at IS NOT NULL) THEN
    RAISE EXCEPTION '门店 1 还没有已完成的订单，先下一单并送达';
  END IF;
END $$;
CREATE TEMP TABLE n AS SELECT g AS k, 1000000 + g AS id, CASE WHEN g <= 60000 THEN 1 ELSE 10001 + (g % 100) END AS b,
  now() - CASE WHEN g <= 60000 THEN g * 525.0 ELSE (g - 60000) * 225.0 END * interval '1 second' AS at FROM generate_series(1, 200000) g;
INSERT INTO orders SELECT r.* FROM n
  JOIN (SELECT to_jsonb(t) j FROM orders t WHERE branch_id = 1 AND completed_at IS NOT NULL ORDER BY id LIMIT 1) c ON true,
  LATERAL jsonb_populate_record(NULL::orders, c.j || jsonb_build_object('id', n.id, 'branch_id', n.b, 'brand_id', n.b,
    'merchant_id', (SELECT merchant_id FROM branches WHERE id = n.b), 'order_no', pg_temp.ono(n.id), 'access_token_hash', 'bulk' || n.id,
    'customer_id', 100001 + (n.k % 30000), 'day_seq', n.k, 'seq_day', n.at::date, 'biz_date', n.at::date, 'created_at', n.at,
    'updated_at', n.at + interval '40 minutes', 'accepted_at', n.at + interval '1 minute', 'completed_at', n.at + interval '40 minutes', 'paid_at', n.at + interval '40 minutes')) r;
ANALYZE;
