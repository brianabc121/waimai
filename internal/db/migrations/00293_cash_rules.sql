-- +goose Up
-- The cash tables of the countries and what the customer says they will pay
-- with, batch 2 above of docs/CASH_CHANGE_DESIGN.md (§5.1, §5.3, §6; Q8, Q9,
-- Q12, Q13; rule LQ7).
--
-- cash_rules: one row a country, kept by the platform on 付款方式 → 现金和零钱.
-- Amounts in the currency's cents like every amount here. notes and coins are
-- the ones people use (ascending), min_unit is what cash is taken to (the
-- rounding, batch 2 below, rounds to it), big_notes are the notes customers
-- usually hold, float_suggest the change a rider is given (batch 3). Nothing
-- of a row counts until the platform checked it (verified_at): the stores of
-- a country not checked get quick amounts worked out from the currency and no
-- rounding.
CREATE TABLE cash_rules (
    country       TEXT PRIMARY KEY CHECK (country ~ '^[A-Z]{2}$'),
    notes         BIGINT[] NOT NULL DEFAULT '{}' CHECK (0 < ALL (notes)),
    coins         BIGINT[] NOT NULL DEFAULT '{}' CHECK (0 < ALL (coins)),
    min_unit      BIGINT NOT NULL DEFAULT 1 CHECK (min_unit > 0),
    rounding      TEXT NOT NULL DEFAULT 'down' CHECK (rounding IN ('down', 'nearest', 'none')),
    big_notes     BIGINT[] NOT NULL DEFAULT '{}' CHECK (0 < ALL (big_notes)),
    float_suggest BIGINT NOT NULL DEFAULT 0 CHECK (float_suggest >= 0),
    habit         TEXT NOT NULL DEFAULT '' CHECK (length(habit) <= 200),
    verified_by   BIGINT REFERENCES users (id) ON DELETE SET NULL,
    verified_at   TIMESTAMPTZ,
    updated_by    BIGINT REFERENCES users (id) ON DELETE SET NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The first version (§6), not checked yet (Q9): rounding down everywhere
-- (Q10), the platform changes a country to its local rule if it wants.
INSERT INTO cash_rules (country, notes, coins, min_unit, big_notes, float_suggest, habit) VALUES
    ('PH', '{5000,10000,20000,50000,100000}', '{100,500,1000,2000}', 100, '{100000,50000}', 100000, '不凑整，分币很少用'),
    ('MY', '{100,500,1000,2000,5000,10000}', '{5,10,20,50}', 5, '{5000,10000}', 10000, '法定按 5 仙四舍五入'),
    ('SG', '{200,500,1000,5000,10000}', '{5,10,20,50,100}', 5, '{5000}', 10000, '没有法定凑整'),
    ('TH', '{2000,5000,10000,50000,100000}', '{100,200,500,1000}', 100, '{100000,50000}', 100000, '常凑到 25 萨当或整铢'),
    ('VN', '{100000,200000,500000,1000000,2000000,5000000,10000000,20000000,50000000}', '{}', 100000,
        '{50000000,20000000}', 100000000, '凑到 1,000'),
    ('ID', '{100000,200000,500000,1000000,2000000,5000000,10000000}', '{10000,20000,50000,100000}', 50000,
        '{10000000,5000000}', 50000000, '小钱常凑整，不许用糖果代零'),
    ('KH', '{10000,50000,100000,200000,500000,1000000,2000000,5000000,10000000}', '{}', 10000, '{5000000}', 20000000,
        '多用美元标价，找零给瑞尔（多币种不做）'),
    ('MM', '{5000,10000,20000,50000,100000,500000,1000000}', '{}', 5000, '{1000000,500000}', 5000000, '常凑到 100'),
    ('JP', '{100000,500000,1000000}', '{100,500,1000,5000,10000,50000}', 100, '{1000000}', 1000000, '不凑整'),
    ('KR', '{100000,500000,1000000,5000000}', '{1000,5000,10000,50000}', 1000, '{5000000,1000000}', 5000000, '有的店凑到 100'),
    ('CN', '{100,500,1000,2000,5000,10000}', '{10,50,100}', 10, '{10000}', 30000, '很多店抹到角或元'),
    ('HK', '{1000,2000,5000,10000,50000,100000}', '{10,20,50,100,200,500,1000}', 10, '{50000,10000}', 50000, '凑到 1 毫'),
    ('MO', '{1000,2000,5000,10000,50000,100000}', '{10,20,50,100,200,500,1000}', 10, '{50000,10000}', 50000,
        '港币常一起收（多币种不做）'),
    ('TW', '{10000,50000,100000}', '{100,500,1000,5000}', 100, '{100000}', 200000, '不凑整'),
    ('AE', '{500,1000,2000,5000,10000,20000,50000,100000}', '{25,50,100}', 25, '{10000,20000}', 20000, '凑到 25 菲尔'),
    ('US', '{100,500,1000,2000,5000,10000}', '{5,10,25}', 1, '{2000,10000}', 10000, '财政部建议现金按 5 分四舍五入，不强制'),
    ('CA', '{500,1000,2000,5000,10000}', '{5,10,25,100,200}', 5, '{2000,5000}', 10000, '现金凑到 5 分'),
    ('AU', '{500,1000,2000,5000,10000}', '{5,10,20,50,100,200}', 5, '{5000,2000}', 10000, '现金凑到 5 分'),
    ('NZ', '{500,1000,2000,5000,10000}', '{10,20,50,100,200}', 10, '{5000,2000}', 10000, '现金凑到 10 分'),
    ('GB', '{500,1000,2000,5000}', '{1,2,5,10,20,50,100,200}', 1, '{2000}', 10000, '不凑整');
-- the euro: the same notes and coins, some countries take cash to 5 cents
INSERT INTO cash_rules (country, notes, coins, min_unit, big_notes, float_suggest, habit)
SELECT c, '{500,1000,2000,5000,10000,20000}', '{1,2,5,10,20,50,100,200}',
    CASE WHEN c IN ('NL', 'BE', 'FI', 'IE', 'IT') THEN 5 ELSE 1 END, '{5000,2000}', 10000,
    CASE WHEN c IN ('NL', 'BE', 'FI', 'IE', 'IT') THEN '现金凑到 5 分' ELSE '不凑整' END
FROM unnest('{DE,FR,ES,PT,AT,GR,LU,NL,BE,FI,IE,IT}'::text[]) c;

-- what the customer says they will pay with at the door (§5.3, LQ7): only
-- the customer's word, in no amount; the rider's page works out the change
ALTER TABLE orders ADD COLUMN cash_tender BIGINT CHECK (cash_tender IS NULL OR cash_tender > 0);

-- +goose Down
ALTER TABLE orders DROP COLUMN cash_tender;
DROP TABLE cash_rules;
