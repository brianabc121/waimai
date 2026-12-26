-- +goose Up
-- 功能助手第四批下之一（docs/HELPER_DESIGN.md 12.9 节、11.4 节）：平台自己的提示和新功能公告、按国家的节日日历。

-- 平台自己的提示（12.9 节）：只能挑这一端现成的页面、条件、目录条目，文字按语言存（zh 必填，
-- 其他语言保存时有翻译服务就自动补，平台再看一眼）。kind 是 trick（这页的小技巧）或 news（新功能公告：
-- 从上线那天起 60 天算新功能，每周最多说一次，面板“新功能”一栏照样看得到）。
-- 编号在目录里是 t.<端>.pf.<id>，说的话是 fh.tip.pf.<id>
CREATE TABLE helper_tips (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  kind text NOT NULL CHECK (kind IN ('trick', 'news')),
  -- 在哪一页说（这一端的页面），空着是这一端哪页都行
  page text NOT NULL DEFAULT '',
  if_all text[] NOT NULL DEFAULT '{}',
  unless_any text[] NOT NULL DEFAULT '{}',
  text jsonb NOT NULL,
  -- 带我去 / 看看在哪 指向的目录条目（这一端的、有页面的），空着是不带
  go text NOT NULL DEFAULT '',
  -- 只给这几种店（商家后台、总部），空着是都给
  kinds text[] NOT NULL DEFAULT '{}',
  day_from date,
  day_until date,
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (kind <> 'news' OR day_from IS NOT NULL),
  CHECK (day_until IS NULL OR day_from IS NULL OR day_until >= day_from)
);

-- 节日日历（12.9 节）：代码里带的节日（internal/help/tips/holidays.json）平台能关掉、改给哪些国家；
-- countries 为 NULL 是照文件的
CREATE TABLE helper_holiday_set (
  holiday_id text PRIMARY KEY,
  off boolean NOT NULL DEFAULT false,
  countries text[],
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- 平台自己加的节日：哪几天（MM-DD 每年，或 2027-03-10 这种只一天）、戴什么、说哪句、给哪些国家
-- （空着是所有国家）。编号在目录里是 h.pf.<id>，说的话是 fh.hol.pf.<id>
CREATE TABLE helper_holidays (
  id bigserial PRIMARY KEY,
  days text[] NOT NULL CHECK (cardinality(days) > 0),
  hat text NOT NULL CHECK (hat IN ('santa', 'party')),
  text jsonb NOT NULL,
  countries text[] NOT NULL DEFAULT '{}',
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE helper_holidays;
DROP TABLE helper_holiday_set;
DROP TABLE helper_tips;
