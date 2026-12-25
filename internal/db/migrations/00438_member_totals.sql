-- +goose Up
-- 会员累计（docs/RECOMPUTE_DESIGN.md CF8）：会员列表按消费、单数、最近下单排序要先知道每个人的总数，
-- 以前每次打开都把全部会员的历史订单加一遍。这里存一份副本：订单和会员一变就记一行“待重算”，
-- 后台几秒内把那位会员整个重算（不加一减一），每晚再验算。原始数据永远是订单，收钱、退款不看这张表。
CREATE TABLE member_totals (
    member_id       BIGINT PRIMARY KEY REFERENCES store_members (id) ON DELETE CASCADE,
    -- 和会员详情现算的一样：同一品牌（总部品牌是全部分店）记在会员名下或同一手机号的单，不算拒单和取消的
    orders          INT NOT NULL CHECK (orders >= 0),
    -- 会员所在门店币种的那些单的总额
    spent           BIGINT NOT NULL,
    last_at         TIMESTAMPTZ,
    last_branch_id  BIGINT,
    usual_branch_id BIGINT,
    worked_out_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 待重算的：直接指一位会员，或指一个品牌里用这个手机号的会员。brand_id 总有：单的品牌，或会员所在的品牌，
-- 一家店打开会员列表时先把自己的算完，不管别家店还有多少在等
CREATE TABLE member_totals_due (
    id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    member_id BIGINT,
    brand_id  BIGINT NOT NULL,
    phone     TEXT NOT NULL DEFAULT '',
    at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX member_totals_due_brand ON member_totals_due (brand_id);

-- 存下来的数和现算的对不上：钱的数记在这里，页面改回现算，等平台看过再重算（docs/RECOMPUTE_DESIGN.md 5.1）；
-- 不是钱的数自动改正，也留一行（fixed_at 有值、fixed_by 为空）
CREATE TABLE stored_faults (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind       TEXT NOT NULL,
    -- 哪一格：member_spent、member_count 是会员编号；scope_id 是它所在的品牌
    ref_id     BIGINT NOT NULL,
    scope_id   BIGINT NOT NULL,
    part       TEXT NOT NULL DEFAULT '',
    stored     TEXT NOT NULL,
    live       TEXT NOT NULL,
    found_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    seen_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    alerted_at TIMESTAMPTZ,
    fixed_at   TIMESTAMPTZ,
    fixed_by   BIGINT REFERENCES users (id)
);
CREATE UNIQUE INDEX stored_faults_open ON stored_faults (kind, ref_id, part) WHERE fixed_at IS NULL;

-- 每晚验算跑过哪些
CREATE TABLE stored_checks (
    id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind     TEXT NOT NULL,
    ran_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    checked  INT NOT NULL,
    wrong    INT NOT NULL
);
CREATE INDEX stored_checks_last ON stored_checks (kind, ran_at DESC);

-- 订单：新的、金额或状态变了、换了会员、手机号、品牌、币种的
-- +goose StatementBegin
CREATE FUNCTION orders_member_due() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP <> 'INSERT' AND (OLD.member_id IS NOT NULL OR OLD.customer_phone <> '') THEN
        INSERT INTO member_totals_due (member_id, brand_id, phone) VALUES (OLD.member_id, OLD.brand_id, OLD.customer_phone);
    END IF;
    IF TG_OP <> 'DELETE' AND (NEW.member_id IS NOT NULL OR NEW.customer_phone <> '') AND (TG_OP = 'INSERT'
            OR (NEW.member_id, NEW.brand_id, NEW.customer_phone) IS DISTINCT FROM (OLD.member_id, OLD.brand_id, OLD.customer_phone)) THEN
        INSERT INTO member_totals_due (member_id, brand_id, phone) VALUES (NEW.member_id, NEW.brand_id, NEW.customer_phone);
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER orders_member_due_new AFTER INSERT ON orders FOR EACH ROW
    WHEN (NEW.member_id IS NOT NULL OR NEW.customer_phone <> '') EXECUTE FUNCTION orders_member_due();
CREATE TRIGGER orders_member_due AFTER UPDATE ON orders FOR EACH ROW
    WHEN ((OLD.total, OLD.acceptance_status, OLD.member_id, OLD.customer_phone, OLD.brand_id, OLD.branch_id, OLD.currency, OLD.created_at)
        IS DISTINCT FROM (NEW.total, NEW.acceptance_status, NEW.member_id, NEW.customer_phone, NEW.brand_id, NEW.branch_id, NEW.currency, NEW.created_at))
    EXECUTE FUNCTION orders_member_due();
CREATE TRIGGER orders_member_due_gone AFTER DELETE ON orders FOR EACH ROW EXECUTE FUNCTION orders_member_due();

-- 会员：新的、换了手机号、并到别的品牌、换了所在门店
-- +goose StatementBegin
CREATE FUNCTION store_members_total_due() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    INSERT INTO member_totals_due (member_id, brand_id) VALUES (NEW.id, NEW.brand_id);
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER store_members_total_due_new AFTER INSERT ON store_members FOR EACH ROW EXECUTE FUNCTION store_members_total_due();
CREATE TRIGGER store_members_total_due AFTER UPDATE ON store_members FOR EACH ROW
    WHEN ((OLD.phone, OLD.brand_id, OLD.branch_id) IS DISTINCT FROM (NEW.phone, NEW.brand_id, NEW.branch_id))
    EXECUTE FUNCTION store_members_total_due();

-- 品牌进了、出了总部品牌：两边的会员都要重算
-- +goose StatementBegin
CREATE FUNCTION brands_member_due() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    INSERT INTO member_totals_due (member_id, brand_id) SELECT m.id, m.brand_id FROM store_members m JOIN brands b ON b.id = m.brand_id
        WHERE b.id = NEW.id OR b.chain_brand_id IN (OLD.chain_brand_id, NEW.chain_brand_id);
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER brands_member_due AFTER UPDATE ON brands FOR EACH ROW
    WHEN (OLD.chain_brand_id IS DISTINCT FROM NEW.chain_brand_id) EXECUTE FUNCTION brands_member_due();

-- 门店换了币种：消费只加同一币种的单
-- +goose StatementBegin
CREATE FUNCTION branches_member_due() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    INSERT INTO member_totals_due (member_id, brand_id) SELECT m.id, m.brand_id FROM store_members m WHERE m.branch_id = NEW.id;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER branches_member_due AFTER UPDATE ON branches FOR EACH ROW
    WHEN (OLD.currency IS DISTINCT FROM NEW.currency) EXECUTE FUNCTION branches_member_due();

-- 已有的会员排队，后台任务第一轮就算好
INSERT INTO member_totals_due (member_id, brand_id) SELECT id, brand_id FROM store_members;

-- +goose Down
DROP TRIGGER branches_member_due ON branches;
DROP FUNCTION branches_member_due();
DROP TRIGGER brands_member_due ON brands;
DROP FUNCTION brands_member_due();
DROP TRIGGER store_members_total_due ON store_members;
DROP TRIGGER store_members_total_due_new ON store_members;
DROP FUNCTION store_members_total_due();
DROP TRIGGER orders_member_due_gone ON orders;
DROP TRIGGER orders_member_due ON orders;
DROP TRIGGER orders_member_due_new ON orders;
DROP FUNCTION orders_member_due();
DROP TABLE stored_checks;
DROP TABLE stored_faults;
DROP TABLE member_totals_due;
DROP TABLE member_totals;
