-- +goose Up
-- 广场的二手、招聘、房屋列表先按索引取一段编号，再过滤，再取内容
-- （docs/PLAZA_CHANNELS_PERF_DESIGN.md SP8–SP10）。

-- SP8 二手：按给人看的位置找，在售和预订中分开，预订中的很少，放在一起要把整个索引走完。
CREATE INDEX market_listings_near ON market_listings USING gist (point(shown_lng, shown_lat))
	WHERE status = 'published' AND phase = 'selling';
CREATE INDEX market_listings_near_reserved ON market_listings USING gist (point(shown_lng, shown_lat))
	WHERE status = 'published' AND phase = 'reserved';
CREATE INDEX market_listings_new ON market_listings (country_code, (coalesce(published_at, created_at)) DESC)
	WHERE status = 'published' AND phase = 'selling';
-- 建在真实位置上，列表查的是模糊过的位置，从来没用上
DROP INDEX market_listings_live;

-- SP10 房屋：已租、已售的过几天就不列了，另外找。
CREATE INDEX house_listings_near ON house_listings USING gist (point(shown_lng, shown_lat))
	WHERE status = 'published' AND phase IN ('open', 'talking');
CREATE INDEX house_listings_new ON house_listings (country_code, deal, (coalesce(first_published_at, created_at)) DESC)
	WHERE status = 'published' AND phase IN ('open', 'talking');
CREATE INDEX house_listings_price ON house_listings (country_code, deal, price)
	WHERE status = 'published' AND phase IN ('open', 'talking');
CREATE INDEX house_listings_done ON house_listings (done_at)
	WHERE status = 'published' AND phase = 'done';

-- SP9 招聘：一个职位在哪、哪个国家、折合时薪多少，都记在自己身上。店铺的跟着门店，
-- 个人的是给人看的那个点；由触发器记，写职位和改门店的代码不用管。
ALTER TABLE hire_posts ADD COLUMN at_lat double precision, ADD COLUMN at_lng double precision, ADD COLUMN at_country text NOT NULL DEFAULT 'PH';

-- +goose StatementBegin
CREATE FUNCTION hire_posts_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	IF NEW.poster = 'person' THEN
		NEW.at_lat := NEW.pub_lat;
		NEW.at_lng := NEW.pub_lng;
		NEW.at_country := upper(coalesce(nullif(NEW.country_code, ''), 'PH'));
	ELSE
		SELECT b.lat, b.lng, upper(coalesce(nullif(b.country_code, ''), 'PH')) INTO NEW.at_lat, NEW.at_lng, NEW.at_country
			FROM branches b WHERE b.id = NEW.branch_id;
		NEW.at_country := coalesce(NEW.at_country, 'PH');
	END IF;
	RETURN NEW;
END $$;

CREATE FUNCTION branches_jobs_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	UPDATE hire_posts SET at_lat = NEW.lat, at_lng = NEW.lng, at_country = upper(coalesce(nullif(NEW.country_code, ''), 'PH'))
		WHERE branch_id = NEW.id AND poster = 'store';
	RETURN NULL;
END $$;
-- +goose StatementEnd

UPDATE hire_posts j SET at_lat = CASE WHEN j.poster = 'person' THEN j.pub_lat ELSE b.lat END,
	at_lng = CASE WHEN j.poster = 'person' THEN j.pub_lng ELSE b.lng END,
	at_country = upper(coalesce(nullif(CASE WHEN j.poster = 'person' THEN j.country_code ELSE b.country_code END, ''), 'PH'))
	FROM hire_posts x LEFT JOIN branches b ON b.id = x.branch_id WHERE x.id = j.id;

CREATE TRIGGER hire_posts_at BEFORE INSERT OR UPDATE OF poster, branch_id, pub_lat, pub_lng, country_code, at_lat, at_lng, at_country ON hire_posts
	FOR EACH ROW EXECUTE FUNCTION hire_posts_at();
CREATE TRIGGER branches_jobs_at AFTER UPDATE OF lat, lng, country_code ON branches
	FOR EACH ROW WHEN ((OLD.lat, OLD.lng, OLD.country_code) IS DISTINCT FROM (NEW.lat, NEW.lng, NEW.country_code))
	EXECUTE FUNCTION branches_jobs_at();

-- 折合时薪：一天 8 小时，一个月 26 天，按次的按写的小时数，没写按 4 小时（hire.go 的 perHour）
ALTER TABLE hire_posts ADD COLUMN pay_hour double precision NOT NULL GENERATED ALWAYS AS (CASE pay_unit
	WHEN 'day' THEN pay_max::float8 / 8 WHEN 'month' THEN pay_max::float8 / 208
	WHEN 'job' THEN pay_max::float8 / (CASE WHEN gig_hours <= 0 THEN 4 ELSE gig_hours END) ELSE pay_max::float8 END) STORED;

CREATE INDEX hire_posts_near ON hire_posts USING gist (point(at_lng, at_lat)) WHERE status = 'published' AND phase = 'open';
CREATE INDEX hire_posts_new ON hire_posts (at_country, (coalesce(published_at, created_at)) DESC) WHERE status = 'published' AND phase = 'open';
CREATE INDEX hire_posts_pay ON hire_posts (at_country, pay_hour DESC) WHERE status = 'published' AND phase = 'open';

-- 注销了账号的、停了发招聘的，都很少，列表先问出这几个人再去掉他们的
CREATE INDEX customers_closed ON customers (id) WHERE closed_at IS NOT NULL;
CREATE INDEX customers_hire_off ON customers (id, hire_off_until) WHERE hire_off_until IS NOT NULL;

-- SP20：房源的动态、黄页的动态，在它的房源、条目还在外面时才给人看（houseOutSQL、ypPostOutSQL）。
-- 这样的动态很少，写在查询里数据库会以为每条动态都要查一次，房源一多就把看动态的查询估贵几倍；
-- 放进函数，只有真是房源、黄页的那几条才查。
-- +goose StatementBegin
CREATE FUNCTION house_post_out(house bigint) RETURNS boolean LANGUAGE plpgsql STABLE COST 1 AS $$
BEGIN
	RETURN EXISTS (SELECT 1 FROM house_listings h WHERE h.id = house AND h.status = 'published' AND h.phase IN ('open', 'talking') AND h.expires_at > now()
		AND NOT EXISTS (SELECT 1 FROM house_countries k WHERE k.country_code = h.country_code AND k.mode = 'off'));
END $$;
CREATE FUNCTION yp_post_out(entry bigint) RETURNS boolean LANGUAGE plpgsql STABLE COST 1 AS $$
BEGIN
	RETURN EXISTS (SELECT 1 FROM yp_entries e WHERE e.id = entry AND e.status = 'live'
		AND NOT EXISTS (SELECT 1 FROM yp_countries k WHERE k.country_code = e.country_code AND k.mode = 'off'));
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION yp_post_out(bigint), house_post_out(bigint);
DROP INDEX customers_hire_off, customers_closed;
DROP INDEX hire_posts_pay, hire_posts_new, hire_posts_near;
DROP TRIGGER branches_jobs_at ON branches;
DROP TRIGGER hire_posts_at ON hire_posts;
DROP FUNCTION branches_jobs_at();
DROP FUNCTION hire_posts_at();
ALTER TABLE hire_posts DROP COLUMN pay_hour, DROP COLUMN at_country, DROP COLUMN at_lng, DROP COLUMN at_lat;
DROP INDEX house_listings_done, house_listings_price, house_listings_new, house_listings_near;
CREATE INDEX market_listings_live ON market_listings (lat, lng) WHERE status = 'published' AND phase IN ('selling', 'reserved');
DROP INDEX market_listings_new, market_listings_near_reserved, market_listings_near;
