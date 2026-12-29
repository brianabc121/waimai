-- +goose Up
-- 功能助手自己会成长第三批下（docs/HELPER_GROW_DESIGN.md 7.5、7.7、第 10 节、17.1 节）：
-- 夜里给“最难找”又多半在同一页问的做法写一条发呆提示（ZS61，helper_learned kind tip：phrase 是问的那一页，
-- thing 是条目，话用模板拼，不另存）；每周一体检，比上周差就先停一停（ZS78）；周报（ZS79）；给开发的改进单（ZS64）。

-- 每周一的体检记在 kind weekly 那一行：checks 本地搜索前 1、前 3 条命中，上周的数，这周掉了的句子和可能是哪一样学到的让它掉的，
-- 模型评测（eval_id 那次，跑完了再补进来）；frozen 先停一停了，resumed_at 平台点了“看过了，继续学”
ALTER TABLE helper_learn_runs ADD COLUMN checks jsonb NOT NULL DEFAULT '{}';
ALTER TABLE helper_learn_runs ADD COLUMN eval_id bigint REFERENCES helper_evals (id) ON DELETE SET NULL;
ALTER TABLE helper_learn_runs ADD COLUMN resumed_at timestamptz;
ALTER TABLE helper_learn_runs ADD COLUMN resumed_by bigint REFERENCES users (id) ON DELETE SET NULL;

-- 评测：auto 是每周一体检自动跑的（不是平台手动点的）
ALTER TABLE helper_evals ADD COLUMN auto boolean NOT NULL DEFAULT false;

-- 给开发的改进单（ZS64）：每周一生成。kind broken_step 带路断了、no_button 按钮不在那、hard 最难找、
-- test 该抄进 questions.json 的测试句、wish 想要的功能；key 区分同一类的几条（条目|位置、测试句编号、想要的功能编号）；
-- status new 还没改、done 改好了（下周还在出就重新列一条，again）、ignored 忽略（不再列）；
-- detail 标题、在哪、几次这类说明（不存原话：问法举例看的时候从 30 天内的提问里取）
CREATE TABLE helper_fixes (
  id bigserial PRIMARY KEY,
  week date NOT NULL,
  kind text NOT NULL CHECK (kind IN ('broken_step', 'no_button', 'hard', 'test', 'wish')),
  side text NOT NULL CHECK (side IN ('customer', 'merchant', 'hq', 'work', 'admin')),
  key text NOT NULL CHECK (key <> ''),
  entry_id text NOT NULL DEFAULT '',
  people int NOT NULL DEFAULT 0,
  status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'done', 'ignored')),
  again boolean NOT NULL DEFAULT false,
  detail jsonb NOT NULL DEFAULT '{}',
  by_admin bigint REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (kind, side, key, week)
);
CREATE INDEX helper_fixes_week ON helper_fixes (week DESC, status);

-- +goose Down
DROP TABLE helper_fixes;
ALTER TABLE helper_evals DROP COLUMN auto;
ALTER TABLE helper_learn_runs DROP COLUMN resumed_by;
ALTER TABLE helper_learn_runs DROP COLUMN resumed_at;
ALTER TABLE helper_learn_runs DROP COLUMN eval_id;
ALTER TABLE helper_learn_runs DROP COLUMN checks;
