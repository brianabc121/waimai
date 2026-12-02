-- +goose Up
-- AI 搜索第二批“店铺事实” (docs/GEO_DESIGN.md §6.4): what a store's
-- staff can speak and what it has, both picked from fixed lists (no free
-- text: nothing to exaggerate, every language translated by the platform).
-- They belong to the store itself, so every brand of it shows the same.
-- Not money.

-- the languages staff speak (internal/app/storefacts.go StaffLangs)
ALTER TABLE branches ADD COLUMN staff_langs TEXT[] NOT NULL DEFAULT '{}'
    CONSTRAINT branches_staff_langs_check CHECK (staff_langs <@ ARRAY['zh', 'yue', 'nan', 'teo', 'hak', 'en', 'tl', 'th', 'vi',
        'ms', 'id', 'km', 'my', 'ja', 'ko', 'fr', 'es', 'ar', 'ru']::text[] AND cardinality(staff_langs) <= 19);

-- what the store has (StoreFeatures); 'none' alone: the owner says it has none of them
ALTER TABLE branches ADD COLUMN features TEXT[] NOT NULL DEFAULT '{}'
    CONSTRAINT branches_features_check CHECK (features <@ ARRAY['halal', 'vegetarian', 'private_room', 'parking', 'kids_seat',
        'pets', 'groups', 'wifi', 'accessible', 'invoice', 'buyout', 'none']::text[]
        AND (NOT 'none' = ANY(features) OR cardinality(features) = 1));

-- the store's page shows them, its payment methods, its minimum order,
-- whether it takes scheduled orders, numbers for a table and messages:
-- search engines are told when they change (seo_page_changes, 00137)
CREATE TRIGGER seo_page_facts AFTER UPDATE ON branches FOR EACH ROW
    WHEN ((OLD.staff_langs, OLD.features, OLD.pay_settings, OLD.min_order_amount, OLD.scheduling_enabled, OLD.chat_enabled,
           OLD.queue_settings->'restaurant')
      IS DISTINCT FROM
          (NEW.staff_langs, NEW.features, NEW.pay_settings, NEW.min_order_amount, NEW.scheduling_enabled, NEW.chat_enabled,
           NEW.queue_settings->'restaurant'))
    EXECUTE FUNCTION seo_page_changed('id');

-- +goose Down
DROP TRIGGER seo_page_facts ON branches;
ALTER TABLE branches DROP COLUMN features;
ALTER TABLE branches DROP COLUMN staff_langs;
