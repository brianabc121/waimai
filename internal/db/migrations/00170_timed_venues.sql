-- +goose Up
-- 服务行业第四批（一）：计时场地（docs/SERVICE_DESIGN.md 第 5.10 节，规则 G6）。
-- 台球桌、KTV 包厢、球场这类只占场地、按实际用时收钱的：场地类型设计时价
-- （块长、平时价、高峰价和高峰时段、宽限、最少几块）；
-- 开台计时，换台、暂停各算一段，每段结束时按 G6 切块，生成普通的台费行。

-- 计时价设在场地类型上（JSON，结构见 internal/app/timed.go 的 TimedPlan），
-- NULL = 不计时；价钱不同的台建成不同的类型（“VIP 台球桌”）
ALTER TABLE resource_kinds ADD COLUMN timed JSONB;

-- 服务怎么约：slot 约时段（默认），timed 计时场地（约的是一段场地时间，
-- 钱按实际用时算），class 约名额（第四批课程）
ALTER TABLE menu_items ADD COLUMN book_shape TEXT NOT NULL DEFAULT 'slot'
    CHECK (book_shape IN ('slot', 'timed', 'class'));

-- 一段计时：一张台从开始到结束。planned 是预约（时间是约的，台费行是预计），
-- running 是正在计时（ends_at 为空），ended 是这一段结束了（暂停、换台、结账），
-- cancelled 是预约取消或没来。
CREATE TABLE timed_sessions (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    order_id      BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    -- 订单里约这张台的那一行（0 元的服务行）
    line_id       BIGINT REFERENCES order_items(id) ON DELETE SET NULL,
    resource_id   BIGINT NOT NULL REFERENCES resources(id),
    resource_name TEXT NOT NULL CHECK (length(resource_name) <= 30),
    -- 这一段按的计时价（开台时的快照；预约的取预约时和开台时低的）
    plan          JSONB NOT NULL,
    state         TEXT NOT NULL CHECK (state IN ('planned', 'running', 'ended', 'cancelled')),
    starts_at     TIMESTAMPTZ NOT NULL,
    ends_at       TIMESTAMPTZ,
    end_reason    TEXT NOT NULL DEFAULT '' CHECK (end_reason IN ('', 'pause', 'switch', 'end')),
    -- 用了几分钟（秒舍去），结束时写
    minutes       INT NOT NULL DEFAULT 0 CHECK (minutes >= 0),
    started_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ended_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((state = 'running') = (ends_at IS NULL)),
    CHECK (ends_at IS NULL OR ends_at >= starts_at),
    CHECK ((state = 'ended') = (end_reason <> ''))
);
-- 一张台同一时间只有一段在计时
CREATE UNIQUE INDEX timed_sessions_running ON timed_sessions (resource_id) WHERE state = 'running';
CREATE INDEX timed_sessions_order ON timed_sessions (order_id);
CREATE INDEX timed_sessions_branch ON timed_sessions (branch_id, state);

-- 台费行是哪一段切出来的（G6）；预约时的预计台费行也挂在 planned 那一段上
ALTER TABLE order_items ADD COLUMN timed_id BIGINT REFERENCES timed_sessions(id) ON DELETE SET NULL;
CREATE INDEX order_items_timed ON order_items (timed_id) WHERE timed_id IS NOT NULL;

-- +goose Down
DROP INDEX order_items_timed;
ALTER TABLE order_items DROP COLUMN timed_id;
DROP TABLE timed_sessions;
ALTER TABLE menu_items DROP COLUMN book_shape;
ALTER TABLE resource_kinds DROP COLUMN timed;
