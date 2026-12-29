-- +goose Up
-- 功能助手自己会成长第一批“会记”（docs/HELPER_GROW_DESIGN.md 第 6 节、17.1 节、18 节）：
-- 打字后点了哪条（ZS51）、带我去走到哪一步为什么停（ZS52）、“刚才问的是这个吗？”（ZS53）、
-- 👎 以后哪里不对（ZS54）、平台客服标的答案（ZS55）。这一批只记不学，先攒两周。
-- 打的字照提问的规矩打码存，30 天后清空字、是谁和网络，只留次数（ZS26、Q11）。

-- 面板里打了字以后点了哪条（entry_id、rank 排第几），或者打了字什么都没点就关了（entry_id 为空）；
-- 没点的那次后来自己找到了，“是这里吗”的回答也记一行（taught：yes 说是、no 说不是、seen 没问或没理）
CREATE TABLE helper_picks (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin')),
  account_kind text CHECK (account_kind IN ('customer', 'staff', 'admin')),
  account_id bigint,
  device text NOT NULL DEFAULT '',
  -- 网络（IPv4 前 24 位、IPv6 前 48 位）的哈希：顾客端“不同设备和网络”才算不同的人（ZS65）
  net text NOT NULL DEFAULT '',
  merchant_id bigint,
  branch_id bigint,
  lang text NOT NULL DEFAULT '',
  page text NOT NULL DEFAULT '',
  q_veiled text NOT NULL DEFAULT '',
  entry_id text NOT NULL DEFAULT '',
  rank int NOT NULL DEFAULT 0 CHECK (rank BETWEEN 0 AND 50),
  taught text NOT NULL DEFAULT '' CHECK (taught IN ('', 'yes', 'no', 'seen')),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (account_kind IS NULL OR account_id IS NOT NULL),
  CHECK (taught = '' OR entry_id <> '')
);
CREATE INDEX helper_picks_at ON helper_picks (created_at);

-- 带我去走完或停下（ZS52）：从哪来的（ask 问了以后的卡、pick 打字点的、tip 小河马的提示、other 别的），
-- 走到第几步（reached）共几步（steps），怎么停的：done 走完、left 走到别的页面、esc 自己停了、
-- timeout 等了 3 分钟没等到、missing 页面上找不到要亮的位置（anchor 是哪一个）
CREATE TABLE helper_walks (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin')),
  account_kind text CHECK (account_kind IN ('customer', 'staff', 'admin')),
  account_id bigint,
  device text NOT NULL DEFAULT '',
  merchant_id bigint,
  branch_id bigint,
  entry_id text NOT NULL,
  came text NOT NULL CHECK (came IN ('ask', 'pick', 'tip', 'other')),
  ask_id bigint REFERENCES helper_asks (id) ON DELETE SET NULL,
  reached int NOT NULL DEFAULT 0 CHECK (reached >= 0),
  steps int NOT NULL DEFAULT 0 CHECK (steps >= 0 AND reached <= steps),
  ended text NOT NULL CHECK (ended IN ('done', 'left', 'esc', 'timeout', 'missing')),
  anchor text NOT NULL DEFAULT '',
  page text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (account_kind IS NULL OR account_id IS NOT NULL)
);
CREATE INDEX helper_walks_at ON helper_walks (created_at);

ALTER TABLE helper_asks ADD COLUMN net text NOT NULL DEFAULT '';
-- “刚才问的是这个吗？”（ZS53）：问的是哪一条，yes 说是、no 说不是、seen 没问或没理但自己到了
ALTER TABLE helper_asks ADD COLUMN taught_entry text NOT NULL DEFAULT '';
ALTER TABLE helper_asks ADD COLUMN taught text NOT NULL DEFAULT '' CHECK (taught IN ('', 'yes', 'no', 'seen'));
-- 👎 以后点的（ZS54）：not_this 不是这个、no_button 按钮不在那、unclear 看了还是不会、other 别的（写了一句）
ALTER TABLE helper_asks ADD COLUMN wrong text NOT NULL DEFAULT '' CHECK (wrong IN ('', 'not_this', 'no_button', 'unclear', 'other'));
-- 平台客服在会话卡上标的答案（ZS55）：entries 选了几条、none 系统没有这个功能、bug 是故障不是不会用
ALTER TABLE helper_asks ADD COLUMN support_as text NOT NULL DEFAULT '' CHECK (support_as IN ('', 'entries', 'none', 'bug'));
ALTER TABLE helper_asks ADD COLUMN support_entries text[] NOT NULL DEFAULT '{}';
ALTER TABLE helper_asks ADD COLUMN support_by bigint REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE helper_asks ADD COLUMN support_at timestamptz;

-- +goose Down
ALTER TABLE helper_asks DROP COLUMN support_at;
ALTER TABLE helper_asks DROP COLUMN support_by;
ALTER TABLE helper_asks DROP COLUMN support_entries;
ALTER TABLE helper_asks DROP COLUMN support_as;
ALTER TABLE helper_asks DROP COLUMN wrong;
ALTER TABLE helper_asks DROP COLUMN taught;
ALTER TABLE helper_asks DROP COLUMN taught_entry;
ALTER TABLE helper_asks DROP COLUMN net;
DROP TABLE helper_walks;
DROP TABLE helper_picks;
