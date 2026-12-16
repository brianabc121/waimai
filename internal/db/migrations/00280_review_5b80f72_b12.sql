-- Review 5b80f72, batch 12 (files, media, deployment, migrations).

-- +goose Up

-- B29-5: a file put in the trash keeps orig_left until its original is
-- deleted. A store that fails on that delete is asked again by the next
-- clean-up, so a public file in the trash is not read where it was.
ALTER TABLE uploads ADD COLUMN orig_left BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX uploads_orig_left ON uploads (id) WHERE orig_left;

-- M2-3: a booking staff forced may lie over others, but nothing that is not
-- forced may then be booked over it: the exclusions leave forced rows out,
-- so this looks at them. Two trips may overlap (00171), as there.
-- +goose StatementBegin
CREATE FUNCTION service_busy_over_forced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.forced THEN
        RETURN NEW;
    END IF;
    IF NEW.staff_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.staff_id = NEW.staff_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during
              AND NOT (b.kind = 'trip' AND NEW.kind = 'trip')) THEN
        RAISE EXCEPTION 'the person is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_staff';
    END IF;
    IF NEW.resource_id IS NOT NULL AND EXISTS (SELECT 1 FROM service_busy b
            WHERE b.resource_id = NEW.resource_id AND b.forced AND b.id <> NEW.id AND b.during && NEW.during) THEN
        RAISE EXCEPTION 'the room is busy then' USING ERRCODE = 'exclusion_violation', CONSTRAINT = 'service_busy_resource';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER service_busy_over_forced BEFORE INSERT OR UPDATE OF staff_id, resource_id, during, kind, forced ON service_busy
    FOR EACH ROW EXECUTE FUNCTION service_busy_over_forced();

-- M2-8: what the public pages of a job and of a store's products show,
-- with the fields added after 00137: a change to them is a change of the
-- page for the sitemaps and for telling search engines.
DROP TRIGGER hire_posts_seo ON hire_posts;
CREATE TRIGGER hire_posts_seo BEFORE UPDATE ON hire_posts FOR EACH ROW
    WHEN ((OLD.status, OLD.phase, OLD.expires_at, OLD.held, OLD.branch_id, OLD.brand_id, OLD.category, OLD.title, OLD.kind,
           OLD.headcount, OLD.pay_min, OLD.pay_max, OLD.pay_unit, OLD.pay_note, OLD.shifts, OLD.hours_note, OLD.days_week,
           OLD.hours_week, OLD.perks, OLD.langs, OLD.experience, OLD.permit, OLD.body, OLD.lang, OLD.photos, OLD.tr,
           OLD.currency, OLD.gig_dates, OLD.gig_hours, OLD.poster, OLD.customer_id, OLD.poster_name, OLD.country_code, OLD.city,
           OLD.place_area, OLD.pub_lat, OLD.pub_lng, OLD.live_in)
      IS DISTINCT FROM
          (NEW.status, NEW.phase, NEW.expires_at, NEW.held, NEW.branch_id, NEW.brand_id, NEW.category, NEW.title, NEW.kind,
           NEW.headcount, NEW.pay_min, NEW.pay_max, NEW.pay_unit, NEW.pay_note, NEW.shifts, NEW.hours_note, NEW.days_week,
           NEW.hours_week, NEW.perks, NEW.langs, NEW.experience, NEW.permit, NEW.body, NEW.lang, NEW.photos, NEW.tr,
           NEW.currency, NEW.gig_dates, NEW.gig_hours, NEW.poster, NEW.customer_id, NEW.poster_name, NEW.country_code, NEW.city,
           NEW.place_area, NEW.pub_lat, NEW.pub_lng, NEW.live_in))
    EXECUTE FUNCTION hire_posts_seo();
DROP TRIGGER seo_page_items_edit ON menu_items;
CREATE TRIGGER seo_page_items_edit AFTER UPDATE ON menu_items FOR EACH ROW
    WHEN ((OLD.name, OLD.name_en, OLD.description, OLD.image_url, OLD.price, OLD.published, OLD.sold_out, OLD.delivery_available,
           OLD.pickup_available, OLD.sort, OLD.archived, OLD.category_id, OLD.photos, OLD.details, OLD.dine_in_available, OLD.kind,
           OLD.dur_do, OLD.dur_wait, OLD.dur_do2, OLD.online_bookable, OLD.price_from, OLD.book_shape, OLD.svc_where,
           OLD.staff_need, OLD.chosen_fee, OLD.hq_off)
      IS DISTINCT FROM
          (NEW.name, NEW.name_en, NEW.description, NEW.image_url, NEW.price, NEW.published, NEW.sold_out, NEW.delivery_available,
           NEW.pickup_available, NEW.sort, NEW.archived, NEW.category_id, NEW.photos, NEW.details, NEW.dine_in_available, NEW.kind,
           NEW.dur_do, NEW.dur_wait, NEW.dur_do2, NEW.online_bookable, NEW.price_from, NEW.book_shape, NEW.svc_where,
           NEW.staff_need, NEW.chosen_fee, NEW.hq_off))
    EXECUTE FUNCTION seo_page_changed('branch');

-- M3-2: a store's code is no other shop's or chain brand's: a store whose
-- main brand is an outlet keeps its own code apart from the brand's, and
-- that code was never looked at against the other merchants' brands. The
-- merchant's own chain brands may share it (00233).
-- +goose StatementBegin
CREATE FUNCTION branches_code_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.store_code <> '' AND (
        EXISTS (SELECT 1 FROM chain_brands WHERE code = NEW.store_code AND merchant_id <> NEW.merchant_id)
        OR EXISTS (SELECT 1 FROM brands br JOIN branches b ON b.id = br.branch_id
            WHERE br.code = NEW.store_code AND b.merchant_id <> NEW.merchant_id)) THEN
        RAISE EXCEPTION 'store code taken' USING ERRCODE = 'unique_violation', CONSTRAINT = 'branches_store_code';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER branches_code_free BEFORE INSERT OR UPDATE OF store_code, merchant_id ON branches
    FOR EACH ROW EXECUTE FUNCTION branches_code_free();

-- +goose Down
DROP TRIGGER branches_code_free ON branches;
DROP FUNCTION branches_code_free();
DROP TRIGGER seo_page_items_edit ON menu_items;
CREATE TRIGGER seo_page_items_edit AFTER UPDATE ON menu_items FOR EACH ROW
    WHEN ((OLD.name, OLD.name_en, OLD.description, OLD.image_url, OLD.price, OLD.published, OLD.sold_out, OLD.delivery_available,
           OLD.pickup_available, OLD.sort, OLD.archived, OLD.category_id)
      IS DISTINCT FROM
          (NEW.name, NEW.name_en, NEW.description, NEW.image_url, NEW.price, NEW.published, NEW.sold_out, NEW.delivery_available,
           NEW.pickup_available, NEW.sort, NEW.archived, NEW.category_id))
    EXECUTE FUNCTION seo_page_changed('branch');
DROP TRIGGER hire_posts_seo ON hire_posts;
CREATE TRIGGER hire_posts_seo BEFORE UPDATE ON hire_posts FOR EACH ROW
    WHEN ((OLD.status, OLD.phase, OLD.expires_at, OLD.held, OLD.branch_id, OLD.brand_id, OLD.category, OLD.title, OLD.kind,
           OLD.headcount, OLD.pay_min, OLD.pay_max, OLD.pay_unit, OLD.pay_note, OLD.shifts, OLD.hours_note, OLD.days_week,
           OLD.hours_week, OLD.perks, OLD.langs, OLD.experience, OLD.permit, OLD.body, OLD.lang, OLD.photos, OLD.tr)
      IS DISTINCT FROM
          (NEW.status, NEW.phase, NEW.expires_at, NEW.held, NEW.branch_id, NEW.brand_id, NEW.category, NEW.title, NEW.kind,
           NEW.headcount, NEW.pay_min, NEW.pay_max, NEW.pay_unit, NEW.pay_note, NEW.shifts, NEW.hours_note, NEW.days_week,
           NEW.hours_week, NEW.perks, NEW.langs, NEW.experience, NEW.permit, NEW.body, NEW.lang, NEW.photos, NEW.tr))
    EXECUTE FUNCTION hire_posts_seo();
DROP TRIGGER service_busy_over_forced ON service_busy;
DROP FUNCTION service_busy_over_forced();
DROP INDEX uploads_orig_left;
ALTER TABLE uploads DROP COLUMN orig_left;
