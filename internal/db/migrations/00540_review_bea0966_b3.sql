-- 审查 bea0966 第 3 批（docs/reviews/R13-bea0966.md 第 7.3 节）：权限和隐私。

-- +goose Up
-- 从来没发出去过的群消息（模型留下的图片、视频）：发的人删掉、平台删除以后，
-- 群里别人和店员那里也不出现“已撤回”“被平台删除”那一行
ALTER TABLE chat_group_messages ADD COLUMN never_out BOOLEAN NOT NULL DEFAULT false;
UPDATE chat_group_messages SET never_out = true WHERE status = 'pending';

-- 广告卡曝光和举报按网络限次数：哪个计划（个人推一推记负的编号）、哪个网络（哈希）
ALTER TABLE tg_seen ADD COLUMN ad BIGINT NOT NULL DEFAULT 0, ADD COLUMN net TEXT NOT NULL DEFAULT '';
CREATE INDEX tg_seen_net ON tg_seen (net, ad, seen_at) WHERE net <> '';
ALTER TABLE tg_reports ADD COLUMN net TEXT NOT NULL DEFAULT '';
CREATE INDEX tg_reports_plan ON tg_reports (plan_id, created_at DESC);

-- 约看房的备注和取消理由只留在会话消息里（加密），看房这一行记是哪条消息；
-- 二手见面地点、面试地点和备注的明文改成加密存（docs/SECURITY_DESIGN.md 第 6.2.3 节）
ALTER TABLE house_viewings DROP COLUMN note, DROP COLUMN cancel_note, ADD COLUMN answer_id BIGINT;
ALTER TABLE deal_messages ADD COLUMN data_sealed BYTEA;
ALTER TABLE hire_applications ADD COLUMN interview_sealed BYTEA;

-- 黄页每人每天的次数：发验证码（code）、填了别人账号的手机号被拒绝（number），留 2 天
CREATE TABLE yp_tries (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('code', 'number')),
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX yp_tries_customer ON yp_tries (customer_id, kind, at);
CREATE INDEX yp_tries_at ON yp_tries (at);

-- 运营密钥上一次换新是什么时候：最长 90 天从建立或换新那天算；
-- 运营号是后台的人暂停的，密钥不能恢复
ALTER TABLE ops_keys ADD COLUMN renewed_at TIMESTAMPTZ;
ALTER TABLE customers ADD COLUMN ops_paused_admin BOOLEAN NOT NULL DEFAULT false;

-- 注销时还在永久停用黄页的，随号码保留（和二手、房源一样）
ALTER TABLE phone_stops ADD COLUMN yp_off BOOLEAN NOT NULL DEFAULT false;

-- 作者打开“只给附近的人看”以前平台手动定的“能走多远”：关掉时回到它
ALTER TABLE posts ADD COLUMN travel_admin TEXT NOT NULL DEFAULT '' CHECK (travel_admin IN ('', 'local', 'country', 'any'));

-- 一句提示对每个人每天最多算一次“显示”和一次“怎么收场”（ZS47）：
-- counted_day 最近算过“显示”的那天，counted_on 这一次还没算收场
ALTER TABLE helper_tip_seen ADD COLUMN counted_day DATE, ADD COLUMN counted_on DATE;

-- 小帮手的问题只记“哪个页面”，不记带凭据的网址；以前记下的去掉
UPDATE helper_asks SET page = '' WHERE page ~ '^/(o|q|news/preview)/';
UPDATE ai_calls SET detail = regexp_replace(detail, '/(o|q/t|news/preview)/[^ ]+', '/\1/:id') WHERE feature = 'helper' AND detail ~ '/(o|q/t|news/preview)/';

-- 店铺模板出错的来源（地址用站点密钥算成的数，不是地址），只留看的那两个小时：
-- 几台服务器、重启以后都按它算，每个来源最多算 3 次
CREATE TABLE theme_bad_opens (
    theme   TEXT NOT NULL,
    version TEXT NOT NULL,
    hour    TIMESTAMPTZ NOT NULL,
    source  BIGINT NOT NULL,
    n       INT NOT NULL CHECK (n > 0),
    PRIMARY KEY (theme, version, hour, source)
);
ALTER TABLE theme_stats_hourly DROP COLUMN bad_sources, DROP COLUMN bad_counted;

-- 学校也先看资质再推（LISTING_ADS_DESIGN 6.3，brian 2026-12-28 定）
INSERT INTO tg_cat_rules (channel, category_id, rule, note)
    SELECT 'yp', c.id, 'review', '学校：先看办学许可或登记证明' FROM yp_categories c WHERE c.slug IN ('intl-school', 'chinese-school')
    ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM tg_cat_rules r USING yp_categories c WHERE r.channel = 'yp' AND c.id = r.category_id AND c.slug IN ('intl-school', 'chinese-school');
ALTER TABLE theme_stats_hourly ADD COLUMN bad_sources INT NOT NULL DEFAULT 0, ADD COLUMN bad_counted INT NOT NULL DEFAULT 0;
DROP TABLE theme_bad_opens;
ALTER TABLE helper_tip_seen DROP COLUMN counted_day, DROP COLUMN counted_on;
ALTER TABLE posts DROP COLUMN travel_admin;
ALTER TABLE phone_stops DROP COLUMN yp_off;
ALTER TABLE customers DROP COLUMN ops_paused_admin;
ALTER TABLE ops_keys DROP COLUMN renewed_at;
DROP TABLE yp_tries;
ALTER TABLE hire_applications DROP COLUMN interview_sealed;
ALTER TABLE deal_messages DROP COLUMN data_sealed;
ALTER TABLE house_viewings DROP COLUMN answer_id, ADD COLUMN cancel_note TEXT NOT NULL DEFAULT '' CHECK (char_length(cancel_note) <= 100),
    ADD COLUMN note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 100);
DROP INDEX tg_reports_plan;
ALTER TABLE tg_reports DROP COLUMN net;
DROP INDEX tg_seen_net;
ALTER TABLE tg_seen DROP COLUMN net, DROP COLUMN ad;
ALTER TABLE chat_group_messages DROP COLUMN never_out;
