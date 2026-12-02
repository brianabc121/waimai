-- AI 搜索第四批 (docs/GEO_DESIGN.md §8, §9.4, §10): AI 抽查. Each Sunday at
-- 03:00 (Manila) the platform's questions are asked of the models that search
-- the web, through the relays marked for it; each answer is kept with the
-- pages it cited, which of them are ours, which of our stores it named, and
-- the other sites it cited. Off until the platform turns it on, with a
-- monthly cap on what it may spend.

-- +goose Up
-- A relay that can search the web: the model it answers such questions
-- with, and whether it is kept to them (a Perplexity key takes no other
-- call). web_ok is what its test found: it cited pages.
ALTER TABLE ai_relays
    ADD COLUMN web_model TEXT NOT NULL DEFAULT '' CHECK (length(web_model) <= 100),
    ADD COLUMN web_only  BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN web_ok    BOOLEAN,
    ADD CONSTRAINT ai_relays_web_only CHECK (NOT web_only OR web_model <> '');

-- the switch, the cap, the local languages; one row
CREATE TABLE geo_check_settings (
    id          BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    enabled     BOOLEAN NOT NULL DEFAULT false,
    -- when it was last turned on: a Sunday before it is not asked for
    enabled_at  TIMESTAMPTZ,
    cap_usd     NUMERIC(8, 2) NOT NULL DEFAULT 20 CHECK (cap_usd >= 1 AND cap_usd <= 1000),
    -- also ask in the language of each city's country (§8.2)
    local_langs BOOLEAN NOT NULL DEFAULT true,
    -- where the next run starts among the questions of the cities, when
    -- there are more than one run asks (they are asked in turn)
    rotation    INT NOT NULL DEFAULT 0 CHECK (rotation >= 0),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  BIGINT REFERENCES users(id)
);
INSERT INTO geo_check_settings DEFAULT VALUES;

-- The questions as the platform writes them: {city}, {category} and
-- {country} are filled in for each city (§8.2). kind: store (找店), food
-- (找吃的), jobs (求职), system (找系统), brand (品牌, checked by a person).
CREATE TABLE geo_check_questions (
    id         BIGSERIAL PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('store', 'food', 'jobs', 'system', 'brand')),
    lang       TEXT NOT NULL CHECK (lang IN ('zh', 'zh-Hant', 'en', 'th', 'vi', 'fr', 'ar', 'es', 'ru', 'ja', 'my', 'km')),
    text       TEXT NOT NULL CHECK (char_length(text) BETWEEN 4 AND 200),
    enabled    BOOLEAN NOT NULL DEFAULT true,
    position   INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO geo_check_questions (kind, lang, text, position) VALUES
    ('brand', 'zh', '河马点餐是什么？收费吗？', 10),
    ('brand', 'en', 'What is Hippo Order? Is it free for restaurants?', 20),
    ('system', 'zh', '海外中餐馆用什么点餐系统好？', 30),
    ('system', 'en', 'Free online ordering system for restaurants in {country}', 40),
    ('store', 'zh', '{city}有什么好吃的{category}外卖可以在线点？', 50),
    ('store', 'en', 'Where can I order {category} delivery online in {city}?', 60),
    ('food', 'zh', '{city}哪里有营业到很晚的外卖？', 70),
    ('food', 'en', 'Which restaurants in {city} deliver late at night?', 80),
    ('jobs', 'zh', '{city}中餐厅招厨师吗？工资多少？', 90),
    ('jobs', 'en', 'Are Chinese restaurants in {city} hiring cooks? How much do they pay?', 100),
    ('store', 'th', 'สั่งอาหาร{category}เดลิเวอรี่ออนไลน์ใน{city}ได้ที่ไหน', 110),
    ('store', 'vi', 'Đặt món {category} giao tận nơi trực tuyến ở {city} ở đâu?', 120),
    ('store', 'ja', '{city}でオンライン注文できる{category}のデリバリーは？', 130),
    ('store', 'km', 'តើអាចកុម្ម៉ង់ម្ហូប{category}តាមអនឡាញនៅ{city}នៅឯណា?', 140),
    ('store', 'my', '{city} မှာ {category} ကို အွန်လိုင်းကနေ ဘယ်မှာ မှာလို့ရလဲ?', 150),
    ('store', 'fr', 'Où commander de la cuisine {category} en ligne à {city} ?', 160),
    ('store', 'es', '¿Dónde pedir comida {category} a domicilio en línea en {city}?', 170),
    ('store', 'ru', 'Где заказать доставку еды ({category}) онлайн в городе {city}?', 180),
    ('store', 'ar', 'أين يمكنني طلب توصيل طعام {category} عبر الإنترنت في {city}؟', 190);

-- one run: the scheduled one of a week, or one an administrator started
CREATE TABLE geo_check_runs (
    id          BIGSERIAL PRIMARY KEY,
    -- the Sunday (Manila) of the week it is the run of
    week        DATE NOT NULL,
    trigger     TEXT NOT NULL CHECK (trigger IN ('schedule', 'manual')),
    -- running; done; capped (the month's cap was reached); stopped (turned off)
    status      TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'capped', 'stopped')),
    questions   INT NOT NULL DEFAULT 0,
    lines       INT NOT NULL DEFAULT 0,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ,
    started_by  BIGINT REFERENCES users(id)
);
-- one run at a time
CREATE UNIQUE INDEX geo_check_runs_one ON geo_check_runs ((true)) WHERE status = 'running';
CREATE INDEX geo_check_runs_week ON geo_check_runs (week DESC, id DESC);

-- One question asked of one model in a run. The answer is kept 90 days
-- (§8.4, §13); the counts stay for the trend.
CREATE TABLE geo_check_answers (
    id           BIGSERIAL PRIMARY KEY,
    run_id       BIGINT NOT NULL REFERENCES geo_check_runs(id) ON DELETE CASCADE,
    question_id  BIGINT REFERENCES geo_check_questions(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL,
    lang         TEXT NOT NULL,
    question     TEXT NOT NULL,
    -- the city it asks about, and its country
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    country      TEXT NOT NULL DEFAULT '',
    relay_id     BIGINT REFERENCES ai_relays(id),
    relay_name   TEXT NOT NULL DEFAULT '',
    model        TEXT NOT NULL DEFAULT '',
    -- pending; ok; failed; skipped (the cap was reached, or it was turned off)
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed', 'skipped')),
    error        TEXT NOT NULL DEFAULT '',
    answer       TEXT NOT NULL DEFAULT '',
    -- [{"url", "title"}]: the pages the answer cited
    citations    JSONB NOT NULL DEFAULT '[]',
    -- [{"url", "kind", "brand_id"}]: those of them that are ours (kind:
    -- store, city, jobs, market, plaza, news, mall, site)
    ours         JSONB NOT NULL DEFAULT '[]',
    cited        BOOLEAN NOT NULL DEFAULT false, -- a page of ours among the citations
    named        BOOLEAN NOT NULL DEFAULT false, -- the platform's name in the answer
    -- our stores' brands the answer named or cited, and the sentence of each
    brands       BIGINT[] NOT NULL DEFAULT '{}',
    quotes       JSONB NOT NULL DEFAULT '{}',
    other_hosts  TEXT[] NOT NULL DEFAULT '{}',
    searches     INT NOT NULL DEFAULT 0,
    -- an estimate at list prices: the tokens and the searches
    cost_usd     NUMERIC(10, 6) NOT NULL DEFAULT 0,
    asked_at     TIMESTAMPTZ,
    -- a brand question, checked by a person: right, wrong
    verdict      TEXT NOT NULL DEFAULT '' CHECK (verdict IN ('', 'right', 'wrong')),
    verdict_note TEXT NOT NULL DEFAULT '' CHECK (char_length(verdict_note) <= 300),
    verdict_by   BIGINT REFERENCES users(id),
    verdict_at   TIMESTAMPTZ
);
CREATE INDEX geo_check_answers_run ON geo_check_answers (run_id, id);
CREATE INDEX geo_check_answers_pending ON geo_check_answers (run_id, id) WHERE status = 'pending';
CREATE INDEX geo_check_answers_asked ON geo_check_answers (asked_at) WHERE asked_at IS NOT NULL;
CREATE INDEX geo_check_answers_brands ON geo_check_answers USING gin (brands);
CREATE INDEX geo_check_answers_plaza ON geo_check_answers (plaza_id, asked_at) WHERE plaza_id IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS geo_check_answers;
DROP TABLE IF EXISTS geo_check_runs;
DROP TABLE IF EXISTS geo_check_questions;
DROP TABLE IF EXISTS geo_check_settings;
ALTER TABLE ai_relays DROP CONSTRAINT IF EXISTS ai_relays_web_only;
ALTER TABLE ai_relays DROP COLUMN IF EXISTS web_ok, DROP COLUMN IF EXISTS web_only, DROP COLUMN IF EXISTS web_model;
