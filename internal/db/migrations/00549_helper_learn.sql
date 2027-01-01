-- +goose Up
-- 功能助手自己会成长第二批“学叫法和先后”（docs/HELPER_GROW_DESIGN.md 第 7–9 节、17.1 节）：
-- 每天夜里按第一批记下的信号学叫法（ZS57）、先后（ZS58）、给模型的经验（ZS60）、活的测试句（ZS62），
-- 过第 8 节的检查（ZS65–ZS71）才用上，用上以后观察，不好就撤回（ZS72–ZS77）。

-- 学到的每一样（ZS72）：kind word 叫法、order 先后（card、choose、tip、wish 第三批用）；
-- phrase 说法（取出来的核心说法，不是原话）；entries 指向的条目（叫法一条，先后按大家选的排）；
-- thing 区分同一个说法的几样（叫法是条目编号，先后为空）；
-- status：checking 等模型核对、hold 扣下（why 写原因）、watch 用上了在观察、live 过了观察期、
-- withdrawn 撤回了、merged 代码里的目录也有了；waiting、trial 第三批用；
-- locked 平台锁住（不自动撤回）；withdrawals 自己撤回了几次（第二次以后不再自动学，ZS76）；
-- evidence 几个人、几个商户、各种信号数、问法举例的提问编号；checks 每项检查的结果
CREATE TABLE helper_learned (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  lang text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('word', 'order', 'card', 'choose', 'tip', 'wish')),
  phrase text NOT NULL CHECK (phrase <> '' AND length(phrase) <= 60),
  thing text NOT NULL DEFAULT '',
  entries text[] NOT NULL DEFAULT '{}',
  status text NOT NULL CHECK (status IN ('checking', 'hold', 'waiting', 'trial', 'watch', 'live', 'withdrawn', 'merged')),
  locked boolean NOT NULL DEFAULT false,
  why text NOT NULL DEFAULT '',
  red boolean NOT NULL DEFAULT false,
  evidence jsonb NOT NULL DEFAULT '{}',
  checks jsonb NOT NULL DEFAULT '{}',
  uses int NOT NULL DEFAULT 0,
  good int NOT NULL DEFAULT 0,
  bad int NOT NULL DEFAULT 0,
  withdrawals int NOT NULL DEFAULT 0,
  live_at timestamptz,
  watch_until timestamptz,
  cool_until timestamptz,
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (side, lang, kind, phrase, thing)
);
CREATE INDEX helper_learned_status ON helper_learned (status, updated_at);

-- 平台补的叫法里分出自动学的：src auto 跟着 helper_learned 的状态出现或消失
ALTER TABLE helper_words ADD COLUMN src text NOT NULL DEFAULT 'admin' CHECK (src IN ('admin', 'auto'));
ALTER TABLE helper_words ADD COLUMN learned_id bigint REFERENCES helper_learned (id) ON DELETE CASCADE;

-- 给模型的经验（ZS60）：只从强信号和用上的叫法来，存核心说法；每端最多 2000 条，90 天没被挑中删
CREATE TABLE helper_exp (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  lang text NOT NULL,
  phrase text NOT NULL CHECK (phrase <> '' AND length(phrase) <= 60),
  entry_id text NOT NULL,
  strength int NOT NULL DEFAULT 1,
  last_used_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (side, lang, phrase, entry_id)
);

-- 活的测试句（ZS62）：学会的叫法和强信号的核心说法，要的是哪条；in_file 已经抄进 questions.json
CREATE TABLE helper_tests (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  lang text NOT NULL,
  q text NOT NULL CHECK (q <> '' AND length(q) <= 60),
  want text NOT NULL,
  src text NOT NULL CHECK (src IN ('learned', 'strong', 'support')),
  learned_id bigint REFERENCES helper_learned (id) ON DELETE SET NULL,
  in_file boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (side, lang, q, want)
);

-- 每晚跑了什么：一天一行（马尼拉的日子），counts 学会、扣下、撤回各几样，held 扣下原因的分布
CREATE TABLE helper_learn_runs (
  id bigserial PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('night', 'weekly')),
  day date NOT NULL,
  started_at timestamptz NOT NULL DEFAULT now(),
  ended_at timestamptz,
  counts jsonb NOT NULL DEFAULT '{}',
  held jsonb NOT NULL DEFAULT '{}',
  frozen boolean NOT NULL DEFAULT false,
  UNIQUE (kind, day)
);

-- +goose Down
DROP TABLE helper_learn_runs;
DROP TABLE helper_tests;
DROP TABLE helper_exp;
-- 机器学的叫法也不留，同 00550 的答案卡（review 1184f67 M3-8）
DELETE FROM helper_words WHERE src = 'auto';
ALTER TABLE helper_words DROP COLUMN learned_id;
ALTER TABLE helper_words DROP COLUMN src;
DROP TABLE helper_learned;
