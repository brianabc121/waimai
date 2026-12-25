-- +goose Up
-- 功能助手第一批（docs/HELPER_DESIGN.md 16.1 节）：每个人的开关、位置和样子。
-- 顾客按顾客账号，商家后台、总部、工作台按员工账号（一个人一行，几端共用），
-- 平台后台按管理员账号；没登录的人记在浏览器里，不进这张表。
CREATE TABLE helper_prefs (
  account_kind text NOT NULL CHECK (account_kind IN ('customer', 'staff', 'admin')),
  account_id bigint NOT NULL,
  -- on 打开；today_off 今天先关（到 off_until 自己回来）；off 关掉，到“我的 → 帮助”或左下角那一行再打开
  state text NOT NULL DEFAULT 'on' CHECK (state IN ('on', 'today_off', 'off')),
  off_until timestamptz,
  -- 按钮在哪一边（'' 跟着语言：从右往左写的在左边）、离底部多高（屏幕高度的几分之几）
  side text NOT NULL DEFAULT '' CHECK (side IN ('', 'left', 'right')),
  y real CHECK (y >= 0 AND y <= 1),
  -- 小河马还是简洁按钮（'' 跟着平台设置 HELPER_LOOK）
  look text NOT NULL DEFAULT '' CHECK (look IN ('', 'pet', 'plain')),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_kind, account_id),
  CHECK (state <> 'today_off' OR off_until IS NOT NULL)
);

-- +goose Down
DROP TABLE helper_prefs;
