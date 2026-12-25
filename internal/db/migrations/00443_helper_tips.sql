-- +goose Up
-- 功能助手第二批（docs/HELPER_DESIGN.md 12 节、16.1 节）：小河马发呆时说的提示。
-- 每个人的提示设置和次数记在 helper_prefs 上，每条提示说过几次、怎么收场记在
-- helper_tip_seen；没登录的人都记在浏览器里，不进这两张表。
ALTER TABLE helper_prefs
  -- 提示多少：'' 偶尔（跟着平台设置）、more 多一点、quiet 只在问它时说话（ZS50）
  ADD COLUMN tips text NOT NULL DEFAULT '' CHECK (tips IN ('', 'more', 'quiet')),
  -- 连续 3 句没人理就自己安静 7 天，到这个时候（ZS46）
  ADD COLUMN quiet_until timestamptz,
  ADD COLUMN ignored_run int NOT NULL DEFAULT 0 CHECK (ignored_run >= 0),
  -- 第一次开口的自我介绍说过了（ZS49）
  ADD COLUMN intro_done boolean NOT NULL DEFAULT false,
  -- 这个人当地的哪一天说了几句、上一句什么时候（ZS44；日子由浏览器按当地时间给）
  ADD COLUMN tips_day date,
  ADD COLUMN tips_today int NOT NULL DEFAULT 0 CHECK (tips_today >= 0),
  ADD COLUMN last_tip_at timestamptz;

CREATE TABLE helper_tip_seen (
  account_kind text NOT NULL CHECK (account_kind IN ('customer', 'staff', 'admin')),
  account_id bigint NOT NULL,
  -- internal/help/tips/*.json 里的 id（t.m.menu.import）
  tip_id text NOT NULL,
  shown int NOT NULL DEFAULT 0 CHECK (shown >= 0),
  ignored int NOT NULL DEFAULT 0 CHECK (ignored >= 0),
  last_shown_at timestamptz,
  -- 最后一次怎么收场（ZS45）：clicked 点了带我去、ok 知道了、ignored 没理、never 这条别再说
  outcome text NOT NULL DEFAULT '' CHECK (outcome IN ('', 'clicked', 'ok', 'ignored', 'never')),
  PRIMARY KEY (account_kind, account_id, tip_id)
);

-- +goose Down
DROP TABLE helper_tip_seen;
ALTER TABLE helper_prefs DROP COLUMN tips, DROP COLUMN quiet_until, DROP COLUMN ignored_run, DROP COLUMN intro_done,
  DROP COLUMN tips_day, DROP COLUMN tips_today, DROP COLUMN last_tip_at;
