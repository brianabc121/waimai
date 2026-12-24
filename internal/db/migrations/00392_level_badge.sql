-- +goose Up
-- 用户等级第二批下（docs/USER_LEVEL_DESIGN.md 第 9.4、10 节）：别人看到的
-- 等级只有一个出处。customer_lv 是别人（顾客、商家）看到的：总开关没
-- 打开、顾客在隐私设置里关了，都是 0（不显示）；customer_level 是平台
-- 自己用的真实等级（客服收件箱），只看总开关。

-- +goose StatementBegin
CREATE FUNCTION customer_lv(cid BIGINT) RETURNS INT LANGUAGE sql STABLE AS $f$
    SELECT coalesce((SELECT CASE WHEN c.level_shown AND r.rules->>'mode' = 'on'
            THEN least(coalesce(l.level, 1), jsonb_array_length(r.rules->'levels')) ELSE 0 END
        FROM customers c JOIN level_rules r ON r.id = 1 LEFT JOIN customer_levels l ON l.customer_id = c.id
        WHERE c.id = cid), 0)
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION customer_level(cid BIGINT) RETURNS INT LANGUAGE sql STABLE AS $f$
    SELECT coalesce((SELECT CASE WHEN r.rules->>'mode' = 'on'
            THEN least(coalesce(l.level, 1), jsonb_array_length(r.rules->'levels')) ELSE 0 END
        FROM customers c JOIN level_rules r ON r.id = 1 LEFT JOIN customer_levels l ON l.customer_id = c.id
        WHERE c.id = cid), 0)
$f$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION customer_level(BIGINT);
DROP FUNCTION customer_lv(BIGINT);
