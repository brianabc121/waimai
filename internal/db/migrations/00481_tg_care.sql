-- +goose Up
-- 竞价推广第三批下（docs/MALL_ADS_DESIGN.md §8.2、§10、§11、§12、§14、§18.6）：
-- 商家对点击申诉、顾客举报广告、平台禁投、点击明细 13 个月后去掉看的人。
-- 申诉通过照第二批退回无效点击的记法（tg_click_back，W74、W78），不加新凭证。

-- an appeal of a paid click by its merchant, within 30 days (TG38): asked,
-- then given back (the click's tg_click_back) or refused with why
CREATE TABLE tg_appeals (
    id          BIGSERIAL PRIMARY KEY,
    click_id    BIGINT NOT NULL UNIQUE REFERENCES tg_clicks(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    note        TEXT NOT NULL CHECK (char_length(note) BETWEEN 2 AND 200),
    status      TEXT NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'backed', 'refused')),
    answer      TEXT NOT NULL DEFAULT '' CHECK (char_length(answer) <= 200),
    asked_by    BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by  BIGINT REFERENCES users(id),
    decided_at  TIMESTAMPTZ,
    CONSTRAINT tg_appeals_decided CHECK ((status = 'asked') = (decided_at IS NULL) AND (status <> 'refused' OR answer <> ''))
);
CREATE INDEX tg_appeals_asked ON tg_appeals (created_at) WHERE status = 'asked';
CREATE INDEX tg_appeals_merchant ON tg_appeals (merchant_id, id DESC);

-- a customer's report of an ad (§11): which card (its plan, place and word),
-- why, the person's hash (one a plan a day; gone after 13 months); the
-- platform marks it looked at
CREATE TABLE tg_reports (
    id          BIGSERIAL PRIMARY KEY,
    plan_id     BIGINT NOT NULL REFERENCES tg_plans(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    brand_id    BIGINT NOT NULL REFERENCES brands(id),
    kind        TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    term        TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL CHECK (reason IN ('wrong', 'misleading', 'offensive', 'other')),
    detail      TEXT NOT NULL DEFAULT '' CHECK (char_length(detail) <= 500),
    viewer      TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at     TIMESTAMPTZ,
    done_by     BIGINT REFERENCES users(id),
    answer      TEXT NOT NULL DEFAULT '' CHECK (char_length(answer) <= 200),
    CONSTRAINT tg_reports_done CHECK ((done_at IS NULL) = (done_by IS NULL) AND (done_at IS NULL OR answer <> ''))
);
CREATE INDEX tg_reports_open ON tg_reports (created_at) WHERE done_at IS NULL;
CREATE INDEX tg_reports_viewer ON tg_reports (viewer, plan_id, created_at DESC);

-- a merchant kept off the ads by the platform (TG52), with why, until a
-- time or until lifted; one standing a merchant
CREATE TABLE tg_blocks (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    note        TEXT NOT NULL CHECK (char_length(note) BETWEEN 2 AND 200),
    until       TIMESTAMPTZ,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    lifted_at   TIMESTAMPTZ,
    lifted_by   BIGINT REFERENCES users(id),
    lift_note   TEXT NOT NULL DEFAULT '' CHECK (char_length(lift_note) <= 200),
    CONSTRAINT tg_blocks_until CHECK (until IS NULL OR until > created_at),
    CONSTRAINT tg_blocks_lifted CHECK ((lifted_at IS NULL) = (lifted_by IS NULL) AND (lifted_at IS NULL OR lift_note <> ''))
);
CREATE UNIQUE INDEX tg_blocks_standing ON tg_blocks (merchant_id) WHERE lifted_at IS NULL;

-- tg_blocked: the merchant is kept off the ads now
-- +goose StatementBegin
CREATE FUNCTION tg_blocked(p_merchant BIGINT) RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM tg_blocks WHERE merchant_id = p_merchant AND lifted_at IS NULL AND (until IS NULL OR until > now()))
$$;
-- +goose StatementEnd

-- a click older than 13 months loses who clicked it (TG59): the person's
-- and the network's hashes go; its amounts and journals stay for the books
ALTER TABLE tg_clicks DROP CONSTRAINT tg_clicks_viewer_check;
ALTER TABLE tg_clicks ADD COLUMN forgot_at TIMESTAMPTZ,
    ADD CONSTRAINT tg_clicks_viewer CHECK ((forgot_at IS NULL) = (viewer <> '') AND (forgot_at IS NULL OR net = ''));
CREATE INDEX tg_clicks_to_forget ON tg_clicks (created_at) WHERE forgot_at IS NULL;
CREATE INDEX tg_clicks_brand_viewer ON tg_clicks (brand_id, viewer, created_at);

-- +goose Down
DROP INDEX tg_clicks_brand_viewer;
DROP INDEX tg_clicks_to_forget;
UPDATE tg_clicks SET viewer = 'gone' WHERE viewer = '';
ALTER TABLE tg_clicks DROP CONSTRAINT tg_clicks_viewer, DROP COLUMN forgot_at;
ALTER TABLE tg_clicks ADD CONSTRAINT tg_clicks_viewer_check CHECK (viewer <> '');
DROP FUNCTION tg_blocked(BIGINT);
DROP TABLE tg_blocks;
DROP TABLE tg_reports;
DROP TABLE tg_appeals;
