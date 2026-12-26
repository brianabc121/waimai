-- +goose Up
-- 功能助手第四批下之二（docs/HELPER_DESIGN.md 5 节、11.3 节第 6 项、18.1 节）：
-- 平台后台也有功能助手（Q4），所以提问、平台补的同义词和答案多一端 admin；
-- “没找到的问题”补好以后记下补到了哪几条，好挑成测试句；模型评测每跑一次一行。
ALTER TABLE helper_asks DROP CONSTRAINT helper_asks_side_check;
ALTER TABLE helper_asks ADD CONSTRAINT helper_asks_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin'));
ALTER TABLE helper_words DROP CONSTRAINT helper_words_side_check;
ALTER TABLE helper_words ADD CONSTRAINT helper_words_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin'));
ALTER TABLE helper_cards DROP CONSTRAINT helper_cards_side_check;
ALTER TABLE helper_cards ADD CONSTRAINT helper_cards_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin'));

-- 补到了目录的哪几条：加同义词是那一条，写答案是答案指向的几条（“没有”是空的）
ALTER TABLE helper_asks ADD COLUMN handled_to text[] NOT NULL DEFAULT '{}';

-- 模型评测（11.3 节最后一段）：平台后台手动跑，拿常见问题测试集问服务器挑的候选和模型，
-- 记下用的模型和目录的版本、命中多少、花了多少；results 是每一句的结果（问句是测试集里的，不是谁问的）
CREATE TABLE helper_evals (
  id bigserial PRIMARY KEY,
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  status text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
  model text NOT NULL DEFAULT '',
  -- 目录（文件）和平台补的东西的版本
  catalog text NOT NULL DEFAULT '',
  platform_v bigint NOT NULL DEFAULT 0,
  n int NOT NULL DEFAULT 0,
  done int NOT NULL DEFAULT 0,
  -- 服务器自己搜：第一条就对、前三条里有、候选（前 12 条）里有
  top1 int NOT NULL DEFAULT 0,
  top3 int NOT NULL DEFAULT 0,
  in_cands int NOT NULL DEFAULT 0,
  -- 模型：答对（做法卡里有）、给选项里有、说没有、答错、出错或不合格丢掉
  right_n int NOT NULL DEFAULT 0,
  choose_n int NOT NULL DEFAULT 0,
  none_n int NOT NULL DEFAULT 0,
  wrong_n int NOT NULL DEFAULT 0,
  failed_n int NOT NULL DEFAULT 0,
  results jsonb NOT NULL DEFAULT '[]',
  error text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz
);

-- +goose Down
DROP TABLE helper_evals;
ALTER TABLE helper_asks DROP COLUMN handled_to;
DELETE FROM helper_cards WHERE side = 'admin';
DELETE FROM helper_words WHERE side = 'admin';
DELETE FROM helper_asks WHERE side = 'admin';
ALTER TABLE helper_cards DROP CONSTRAINT helper_cards_side_check;
ALTER TABLE helper_cards ADD CONSTRAINT helper_cards_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work'));
ALTER TABLE helper_words DROP CONSTRAINT helper_words_side_check;
ALTER TABLE helper_words ADD CONSTRAINT helper_words_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work'));
ALTER TABLE helper_asks DROP CONSTRAINT helper_asks_side_check;
ALTER TABLE helper_asks ADD CONSTRAINT helper_asks_side_check CHECK (side IN ('customer', 'merchant', 'hq', 'work'));
