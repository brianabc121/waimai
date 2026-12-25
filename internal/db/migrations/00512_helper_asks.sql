-- +goose Up
-- 功能助手第三批（docs/HELPER_DESIGN.md 10 节、16.1 节）：问一句话的记录和每天的次数。
-- 每按一次“问”一行（本地有把握的也记，给第四批的概况）；问句是打码后的（ZS26），
-- 30 天后清空问句、回答那句话和是谁问的，只留次数（Q11）。
CREATE TABLE helper_asks (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  -- 谁问的：登录的顾客、员工、平台管理员；访客为空，记设备号的哈希
  account_kind text CHECK (account_kind IN ('customer', 'staff', 'admin')),
  account_id bigint,
  device text NOT NULL DEFAULT '',
  merchant_id bigint,
  branch_id bigint,
  lang text NOT NULL DEFAULT '',
  -- 在哪个页面问的（路由，如 /merchant/menu）
  page text NOT NULL DEFAULT '',
  -- 打码后的问句（电话、邮箱、证件号、门牌换成 [PHONE_1] 这种）
  text_veiled text NOT NULL DEFAULT '',
  -- 接着上一句问的（追问、“那手机上呢？”）
  follows bigint REFERENCES helper_asks (id) ON DELETE SET NULL,
  -- local 只用了本地搜索，model 问了模型
  via text NOT NULL CHECK (via IN ('local', 'model')),
  -- 没用上模型的原因：sure 本地有把握、off 平台关了或没有能用的线路、limit 到了每天上限、
  -- budget 平台今天的预算用完、failed 模型出错或超时、dropped 模型回的不合格整条丢掉（ZS22）
  local_why text NOT NULL DEFAULT '' CHECK (local_why IN ('', 'sure', 'off', 'limit', 'budget', 'failed', 'dropped')),
  -- 模型回的：answer 回答、choose 给选项（ZS13）、none 候选里没有
  kind text NOT NULL DEFAULT '' CHECK (kind IN ('', 'answer', 'choose', 'none')),
  -- 给出的目录条目（answer 是做法卡，choose 是选项），按顺序
  entries text[] NOT NULL DEFAULT '{}',
  -- 模型写的那一句（{1} {2} 还没换成卡片标题）
  say text NOT NULL DEFAULT '',
  -- 后来怎么样：clicked 点了带我去、found 到了那一步、support 转了人工
  result text NOT NULL DEFAULT '' CHECK (result IN ('', 'clicked', 'found', 'support')),
  feedback text NOT NULL DEFAULT '' CHECK (feedback IN ('', 'up', 'down')),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (account_kind IS NULL OR account_id IS NOT NULL)
);
CREATE INDEX helper_asks_at ON helper_asks (created_at);
CREATE INDEX helper_asks_who ON helper_asks (account_kind, account_id, created_at) WHERE account_id IS NOT NULL;

-- 每天问模型的次数（ZS24）：v 访客的设备、i 访客的网络地址、c 顾客、s 员工、b 门店；
-- a 是提醒过的事（budget80：今天的预算用到八成，提醒过平台）
CREATE TABLE helper_ask_quota (
  kind text NOT NULL CHECK (kind IN ('v', 'i', 'c', 's', 'b', 'a')),
  who text NOT NULL,
  day date NOT NULL,
  n int NOT NULL DEFAULT 0 CHECK (n >= 0),
  PRIMARY KEY (kind, who, day)
);

-- +goose Down
DROP TABLE helper_ask_quota;
DROP TABLE helper_asks;
