-- +goose Up
-- 功能助手自己会成长第三批上“写答案和交给人”（docs/HELPER_GROW_DESIGN.md 7.3、7.7、第 9 节、17.1 节）：
-- 夜里给一组意思相近、大家后来在几条里找到的问题写答案卡和“你想做哪个？”的选项卡（ZS59），
-- 先给一半提问的人试 14 天（ZS74），比过了才转正；大家在找、目录里确实没有的进“想要的功能”（ZS63）；
-- 设置里打开“先给我看再用”时，过了检查的先等平台点“用上”（ZS80）。

-- 自动写的答案卡也是 helper_cards 的一行：src auto、learned_id 指向学到的那一样，
-- 跟着 helper_learned 的状态出现（watch、live）或消失；试用中的不给浏览器，只由服务器给一半人
ALTER TABLE helper_cards ADD COLUMN src text NOT NULL DEFAULT 'admin' CHECK (src IN ('admin', 'auto'));
ALTER TABLE helper_cards ADD COLUMN learned_id bigint REFERENCES helper_learned (id) ON DELETE CASCADE;
CREATE UNIQUE INDEX helper_cards_learned ON helper_cards (learned_id) WHERE learned_id IS NOT NULL;

-- 提问：via card 是试用中的答案卡给的（A 那一半）；trial_card 这句问到的是哪一张试用的卡（helper_learned 编号），
-- trial_arm a 看到了新答案、b 照旧
ALTER TABLE helper_asks DROP CONSTRAINT helper_asks_via_check;
ALTER TABLE helper_asks ADD CONSTRAINT helper_asks_via_check CHECK (via IN ('local', 'model', 'card'));
ALTER TABLE helper_asks ADD COLUMN trial_card bigint REFERENCES helper_learned (id) ON DELETE SET NULL;
ALTER TABLE helper_asks ADD COLUMN trial_arm text NOT NULL DEFAULT '' CHECK (trial_arm IN ('', 'a', 'b'));
CREATE INDEX helper_asks_trial ON helper_asks (trial_card) WHERE trial_card IS NOT NULL;

-- 学到的：trial 试用到今天两边各几次、找到几次、不好几次、第几轮；trial_until 这一轮试到哪天；
-- wait_until 先给我看再用时等到哪天（过了没人点就作废）
ALTER TABLE helper_learned ADD COLUMN trial jsonb NOT NULL DEFAULT '{}';
ALTER TABLE helper_learned ADD COLUMN trial_until timestamptz;
ALTER TABLE helper_learned ADD COLUMN wait_until timestamptz;

-- 想要的功能（ZS63）：一组问题至少 3 个人、2 个商户问过，谁都没找到过什么，客服也没标过答案
-- （或者客服标了“系统没有这个功能”）。phrase 这组的核心说法；asks 问法举例的提问编号（原话 30 天后跟着提问清空）；
-- status：new 新的、none_card 平台记成了“没有”（card_id 那张“没有”卡）、planned 排进开发、ignored 忽略
CREATE TABLE helper_wishes (
  id bigserial PRIMARY KEY,
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work')),
  lang text NOT NULL,
  phrase text NOT NULL CHECK (phrase <> '' AND length(phrase) <= 60),
  asks bigint[] NOT NULL DEFAULT '{}',
  pages text[] NOT NULL DEFAULT '{}',
  people real NOT NULL DEFAULT 0,
  stores int NOT NULL DEFAULT 0,
  support boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'none_card', 'planned', 'ignored')),
  card_id bigint REFERENCES helper_cards (id) ON DELETE SET NULL,
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  first_at timestamptz NOT NULL DEFAULT now(),
  last_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (side, lang, phrase)
);

-- +goose Down
DROP TABLE helper_wishes;
ALTER TABLE helper_learned DROP COLUMN wait_until;
ALTER TABLE helper_learned DROP COLUMN trial_until;
ALTER TABLE helper_learned DROP COLUMN trial;
DROP INDEX helper_asks_trial;
ALTER TABLE helper_asks DROP COLUMN trial_arm;
ALTER TABLE helper_asks DROP COLUMN trial_card;
UPDATE helper_asks SET via = 'local' WHERE via = 'card';
ALTER TABLE helper_asks DROP CONSTRAINT helper_asks_via_check;
ALTER TABLE helper_asks ADD CONSTRAINT helper_asks_via_check CHECK (via IN ('local', 'model'));
DROP INDEX helper_cards_learned;
-- 机器写的答案卡不留：没有 src 就分不出来，会当成平台手写的给所有人看（review 1184f67 M3-8）
DELETE FROM helper_cards WHERE src = 'auto';
ALTER TABLE helper_cards DROP COLUMN learned_id;
ALTER TABLE helper_cards DROP COLUMN src;
