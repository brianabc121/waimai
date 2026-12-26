-- +goose Up
-- 功能助手第四批上（docs/HELPER_DESIGN.md 第 13 节、11.4 节、12.9 节、16.1 节）：平台后台“系统 → 功能助手”。
-- 平台补的同义词、写好的答案和“没有”（ZS28），每条提示每天的效果和暂停（ZS47），
-- 提问记下浏览器搜到的条目（“最难找的地方”要知道问的是哪条），没找到的问题处理过没有。

-- 平台补的同义词（11.4 节）：某种语言里，这个说法指向目录的这一条
CREATE TABLE helper_words (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  entry_id text NOT NULL,
  lang text NOT NULL,
  word text NOT NULL CHECK (word <> '' AND length(word) <= 60),
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (side, entry_id, lang, word)
);

-- 平台写好的答案（answer：一句话 + 指向几条目录）和“没有”（none：现在没有这个功能）。
-- 标题、那句话按语言存（zh 必填，其他语言保存时有翻译服务就自动补）；words 是按语言的叫法。
CREATE TABLE helper_cards (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  kind text NOT NULL CHECK (kind IN ('answer', 'none')),
  title jsonb NOT NULL,
  say jsonb NOT NULL DEFAULT '{}',
  words jsonb NOT NULL DEFAULT '{}',
  related text[] NOT NULL DEFAULT '{}',
  -- 只给这几种店（商家后台、总部），空着是都给
  kinds text[] NOT NULL DEFAULT '{}',
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- 每条提示每天的效果（“提示”标签和 ZS47）：只有登录的人报的（没登录的记在浏览器里）
CREATE TABLE helper_tip_daily (
  day date NOT NULL,
  tip_id text NOT NULL,
  shown int NOT NULL DEFAULT 0,
  clicked int NOT NULL DEFAULT 0,
  ok int NOT NULL DEFAULT 0,
  ignored int NOT NULL DEFAULT 0,
  never int NOT NULL DEFAULT 0,
  -- 这一句没人理，让那个人安静了 7 天（ZS46）
  quieted int NOT NULL DEFAULT 0,
  PRIMARY KEY (day, tip_id)
);

-- 暂停的提示：auto 是 ZS47 自动停的（显示超过 200 次、没理的超过八成），否则是平台手动停的。
-- 恢复时删掉这一行，since 留在 helper_tip_counted 里：ZS47 只数恢复以后的
CREATE TABLE helper_tip_paused (
  tip_id text PRIMARY KEY,
  auto boolean NOT NULL DEFAULT false,
  shown int NOT NULL DEFAULT 0,
  ignored int NOT NULL DEFAULT 0,
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE helper_tip_counted (
  tip_id text PRIMARY KEY,
  since date NOT NULL
);

-- 平台补的东西一改就加一，各个进程看到变了就重新读（目录接口的版本号跟着变）
CREATE TABLE helper_platform (
  id int PRIMARY KEY CHECK (id = 1),
  v bigint NOT NULL DEFAULT 0
);
INSERT INTO helper_platform (id, v) VALUES (1, 0);

-- 浏览器搜到的前几条（最多 8 条，第一条是有把握直接打开的那条）
ALTER TABLE helper_asks ADD COLUMN local text[] NOT NULL DEFAULT '{}';
-- “没找到的问题”处理过了：word 加成了同义词，card 写成了答案或“没有”，ignored 忽略
ALTER TABLE helper_asks ADD COLUMN handled text NOT NULL DEFAULT '' CHECK (handled IN ('', 'word', 'card', 'ignored'));

-- +goose Down
ALTER TABLE helper_asks DROP COLUMN handled;
ALTER TABLE helper_asks DROP COLUMN local;
DROP TABLE helper_platform;
DROP TABLE helper_tip_counted;
DROP TABLE helper_tip_paused;
DROP TABLE helper_tip_daily;
DROP TABLE helper_cards;
DROP TABLE helper_words;
