-- 求职招聘开放给各行业 (docs/OPEN_HIRING_DESIGN.md, first part): industries
-- over the kinds of job, a one-off job (临时) paid by the job (按次), the
-- minimum wage by kind of job and blocking where the law says so, and the
-- merchants who sign up only to hire (只招人): no licence, no goods, a slim
-- back office.

-- +goose Up

-- The industries (§5.1): the names are the pages' texts jb.ind.<code>;
-- names holds what the platform calls one itself ({"zh","en"}), over them,
-- and the names of an industry it added.
CREATE TABLE hire_industries (
    code   TEXT PRIMARY KEY CHECK (code ~ '^[a-z_]{2,20}$'),
    sort   INT NOT NULL DEFAULT 0,
    active BOOLEAN NOT NULL DEFAULT true,
    -- the picture's name on the pages ('' the industry's code)
    icon   TEXT NOT NULL DEFAULT '' CHECK (icon ~ '^[a-z_]{0,20}$'),
    names  JSONB NOT NULL DEFAULT '{}'
);
INSERT INTO hire_industries (code, sort) VALUES
    ('food', 1), ('retail', 2), ('domestic', 3), ('care', 4), ('education', 5), ('beauty', 6), ('repair', 7),
    ('transport', 8), ('factory', 9), ('office', 10), ('sales', 11), ('hotel', 12), ('tech', 13), ('gig', 14);

-- Each kind of job is of an industry; who may post it (a merchant, a person:
-- the second part), and whether every job of it waits for the platform.
ALTER TABLE hire_categories
    ADD COLUMN industry  TEXT NOT NULL DEFAULT 'food' REFERENCES hire_industries(code),
    ADD COLUMN who       TEXT[] NOT NULL DEFAULT '{merchant}'
        CHECK (cardinality(who) > 0 AND who <@ ARRAY['merchant', 'person']),
    ADD COLUMN prereview BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN names     JSONB NOT NULL DEFAULT '{}';

INSERT INTO hire_categories (code, sort, role, post_kind, industry, who, prereview) VALUES
    ('shop_assistant', 101, 'staff', '', 'retail', '{merchant}', false),
    ('checkout', 102, 'cashier', '', 'retail', '{merchant}', false),
    ('shelf', 103, 'staff', '', 'retail', '{merchant}', false),
    ('stock_keeper', 104, 'staff', '', 'retail', '{merchant}', false),
    ('store_manager', 105, 'manager', '', 'retail', '{merchant}', false),
    ('housekeeper', 201, 'staff', '', 'domestic', '{merchant,person}', false),
    ('live_in', 202, 'staff', '', 'domestic', '{merchant,person}', false),
    ('home_cook', 203, 'staff', '', 'domestic', '{merchant,person}', false),
    ('pet_care', 204, 'staff', '', 'domestic', '{merchant,person}', false),
    ('childcare', 301, 'staff', '', 'care', '{merchant,person}', false),
    ('confinement', 302, 'staff', '', 'care', '{merchant,person}', true),
    ('elder_care', 303, 'staff', '', 'care', '{merchant,person}', false),
    ('caregiver', 304, 'staff', '', 'care', '{merchant,person}', true),
    ('tutor', 401, 'staff', '', 'education', '{merchant,person}', false),
    ('chinese_teacher', 402, 'staff', '', 'education', '{merchant,person}', false),
    ('preschool', 403, 'staff', '', 'education', '{merchant}', false),
    ('class_teacher', 404, 'staff', '', 'education', '{merchant}', false),
    ('teaching_aide', 405, 'staff', '', 'education', '{merchant}', false),
    ('hairdresser', 501, 'staff', '', 'beauty', '{merchant}', false),
    ('nail_tech', 502, 'staff', '', 'beauty', '{merchant}', false),
    ('beautician', 503, 'staff', '', 'beauty', '{merchant}', false),
    ('massage', 504, 'staff', '', 'beauty', '{merchant}', true),
    ('apprentice', 505, 'staff', '', 'beauty', '{merchant}', false),
    ('renovator', 601, 'staff', '', 'repair', '{merchant,person}', false),
    ('electrician', 602, 'staff', '', 'repair', '{merchant,person}', false),
    ('carpenter', 603, 'staff', '', 'repair', '{merchant,person}', false),
    ('painter', 604, 'staff', '', 'repair', '{merchant,person}', false),
    ('appliance_fix', 605, 'staff', '', 'repair', '{merchant,person}', false),
    ('handyman', 606, 'staff', '', 'repair', '{merchant,person}', false),
    ('private_driver', 701, 'staff', '', 'transport', '{merchant,person}', false),
    ('truck_driver', 702, 'staff', '', 'transport', '{merchant}', false),
    ('courier', 703, 'staff', '', 'transport', '{merchant}', false),
    ('mover', 704, 'staff', '', 'transport', '{merchant,person}', false),
    ('warehouse', 801, 'staff', '', 'factory', '{merchant}', false),
    ('general_worker', 802, 'staff', '', 'factory', '{merchant}', false),
    ('packaging', 803, 'staff', '', 'factory', '{merchant}', false),
    ('qc', 804, 'staff', '', 'factory', '{merchant}', false),
    ('clerk', 901, 'staff', '', 'office', '{merchant}', false),
    ('accountant', 902, 'staff', '', 'office', '{merchant}', false),
    ('receptionist', 903, 'staff', '', 'office', '{merchant}', false),
    ('translator', 904, 'staff', '', 'office', '{merchant}', false),
    ('hr', 905, 'staff', '', 'office', '{merchant}', false),
    ('salesperson', 1001, 'staff', '', 'sales', '{merchant}', false),
    ('service_rep', 1002, 'staff', '', 'sales', '{merchant}', false),
    ('promoter', 1003, 'staff', '', 'sales', '{merchant}', false),
    ('front_desk', 1101, 'staff', '', 'hotel', '{merchant}', false),
    ('room_attendant', 1102, 'staff', '', 'hotel', '{merchant}', false),
    ('tour_guide', 1103, 'staff', '', 'hotel', '{merchant}', false),
    ('it_support', 1201, 'staff', '', 'tech', '{merchant}', false),
    ('designer', 1202, 'staff', '', 'tech', '{merchant}', false),
    ('photographer', 1203, 'staff', '', 'tech', '{merchant}', false),
    ('ecommerce', 1204, 'staff', '', 'tech', '{merchant}', false),
    ('moving_help', 1301, 'staff', '', 'gig', '{merchant,person}', false),
    ('event_help', 1302, 'staff', '', 'gig', '{merchant,person}', false),
    ('loading_help', 1303, 'staff', '', 'gig', '{merchant,person}', false),
    ('gig_other', 1304, 'staff', '', 'gig', '{merchant,person}', false);
CREATE INDEX hire_categories_industry ON hire_categories (industry, sort);

-- A one-off job (§6.2): its days ([{"date","start","end"}]) and about how
-- many hours; paid by the job only then.
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_kind_check,
    ADD CONSTRAINT hire_posts_kind_check CHECK (kind IN ('full', 'part', 'hourly', 'gig'));
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_pay_unit_check,
    ADD CONSTRAINT hire_posts_pay_unit_check CHECK (pay_unit IN ('hour', 'day', 'month', 'job'));
ALTER TABLE hire_posts
    ADD COLUMN gig_dates JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN gig_hours INT NOT NULL DEFAULT 0 CHECK (gig_hours BETWEEN 0 AND 24),
    ADD CONSTRAINT hire_posts_job_pay CHECK (pay_unit <> 'job' OR kind = 'gig');

-- The minimum wage of one kind of job (§6.3: '' every kind), and whether
-- the country blocks a job paying less (Australia: advertising it is
-- against the law, Q8).
ALTER TABLE hire_min_wages ADD COLUMN category TEXT NOT NULL DEFAULT '' CHECK (category ~ '^[a-z_]{0,20}$');
ALTER TABLE hire_min_wages DROP CONSTRAINT hire_min_wages_country_code_region_key,
    ADD CONSTRAINT hire_min_wages_place_key UNIQUE (country_code, region, category);
ALTER TABLE channel_countries
    ADD COLUMN min_wage_block   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN hire_only_signup BOOLEAN NOT NULL DEFAULT true;
UPDATE channel_countries SET min_wage_block = true WHERE country_code = 'AU';

-- A store's industry is what the owner picked when signing up (quick, full,
-- tea, bakery, other: food; mart: retail; the other industries by their
-- code, checked against hire_industries by the code); 'hire' as its only
-- way of selling is a merchant who only hires (§4.3).
ALTER TABLE branches DROP CONSTRAINT branches_business_type_check,
    ADD CONSTRAINT branches_business_type_check CHECK (business_type ~ '^[a-z_]{0,20}$');
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
CREATE INDEX branches_hire_only ON branches (id) WHERE 'hire' = ANY (service_modes);

ALTER TABLE merchants DROP CONSTRAINT merchants_signup_from_check,
    ADD CONSTRAINT merchants_signup_from_check CHECK (signup_from IN ('', 'site', 'login', 'me', 'jobs', 'other'));

-- +goose Down
-- What only this version could hold goes first, or the narrower checks
-- below refuse it (review 5b80f72 M2-7): the jobs of the other trades and
-- the gigs, the minimum wages by trade, the stores that only hire, the
-- trades of stores, the sign-ups from the jobs.
DELETE FROM hire_posts WHERE kind = 'gig' OR pay_unit = 'job'
    OR category IN (SELECT code FROM hire_categories WHERE industry <> 'food');
DELETE FROM hire_min_wages WHERE category <> '';
UPDATE branches SET service_modes = array_remove(service_modes, 'hire') WHERE 'hire' = ANY (service_modes);
UPDATE branches SET business_type = 'other' WHERE business_type NOT IN ('', 'quick', 'full', 'tea', 'bakery', 'mart', 'other');
UPDATE merchants SET signup_from = 'other' WHERE signup_from = 'jobs';
ALTER TABLE merchants DROP CONSTRAINT merchants_signup_from_check,
    ADD CONSTRAINT merchants_signup_from_check CHECK (signup_from IN ('', 'site', 'login', 'me', 'other'));
DROP INDEX branches_hire_only;
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in']);
ALTER TABLE branches DROP CONSTRAINT branches_business_type_check,
    ADD CONSTRAINT branches_business_type_check CHECK (business_type IN ('', 'quick', 'full', 'tea', 'bakery', 'mart', 'other'));
ALTER TABLE channel_countries DROP COLUMN hire_only_signup, DROP COLUMN min_wage_block;
ALTER TABLE hire_min_wages DROP CONSTRAINT hire_min_wages_place_key,
    ADD CONSTRAINT hire_min_wages_country_code_region_key UNIQUE (country_code, region);
ALTER TABLE hire_min_wages DROP COLUMN category;
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_job_pay, DROP COLUMN gig_hours, DROP COLUMN gig_dates;
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_pay_unit_check,
    ADD CONSTRAINT hire_posts_pay_unit_check CHECK (pay_unit IN ('hour', 'day', 'month'));
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_kind_check,
    ADD CONSTRAINT hire_posts_kind_check CHECK (kind IN ('full', 'part', 'hourly'));
DROP INDEX hire_categories_industry;
DELETE FROM hire_categories WHERE industry <> 'food';
ALTER TABLE hire_categories DROP COLUMN names, DROP COLUMN prereview, DROP COLUMN who, DROP COLUMN industry;
DROP TABLE hire_industries;
