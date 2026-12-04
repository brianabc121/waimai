-- +goose Up
-- 快递集运第二批：在平台挑商家（docs/PARCEL_DESIGN.md 第 4.1、4.2、6 节）。
-- 执照规则可以写“所有国家”（*）：某国单独设了用那国的，没设用这条；
-- 经营方式有“集运”的店要过“快递集运”的核对，才进商城、比价页，才能卖储值。
-- 禁寄限寄：平台按目的国（* = 所有国家）的表，商家只能自己再加禁寄。
-- 集运单的评价多“时效”“服务”两项（包装用现有一列）。

ALTER TABLE licence_rules DROP CONSTRAINT licence_rules_country_code_check,
    ADD CONSTRAINT licence_rules_country_code_check CHECK (country_code ~ '^([A-Z]{2}|\*)$');
-- 推荐默认（§6.1）：目的国营业登记或证件、国内仓地址、联系人，国内仓照片
INSERT INTO licence_rules (country_code, industry, name, name_en, fields, photo, active) VALUES ('*', 'parcel', '集运商家核对', 'Parcel forwarder check',
    '[{"key": "reg", "label": "营业登记号或证件号", "label_en": "Business registration or ID number"},
      {"key": "warehouse", "label": "国内仓地址", "label_en": "Warehouse address in China"},
      {"key": "contact", "label": "联系人和电话", "label_en": "Contact person and phone"}]', true, true);

ALTER TABLE reviews ADD COLUMN speed INT CHECK (speed BETWEEN 1 AND 5),
    ADD COLUMN service INT CHECK (service BETWEEN 1 AND 5);

-- 平台的禁寄限寄：禁寄任何线路都不收；限寄只有收这类货（goods）的线路能收
CREATE TABLE parcel_rules (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^([A-Z]{2}|\*)$'),
    kind         TEXT NOT NULL CHECK (kind IN ('ban', 'limit')),
    goods        TEXT CHECK (goods IN ('battery', 'liquid', 'powder', 'food', 'bulky', 'brand', 'medicine')),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    name_en      TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 80),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    note_en      TEXT NOT NULL DEFAULT '' CHECK (length(note_en) <= 300),
    sort         INT NOT NULL DEFAULT 0,
    active       BOOLEAN NOT NULL DEFAULT true,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((kind = 'limit') = (goods IS NOT NULL))
);
CREATE INDEX parcel_rules_country ON parcel_rules (country_code, kind, sort, id);
INSERT INTO parcel_rules (country_code, kind, goods, name, name_en, note, note_en, sort) VALUES
    ('*', 'ban', NULL, '枪支弹药和仿真枪', 'Guns, ammunition and replicas', '含零件、子弹、气枪、仿真枪', 'Including parts, bullets, air guns and replicas', 1),
    ('*', 'ban', NULL, '管制刀具和武器', 'Restricted knives and weapons', '弹簧刀、甩棍、电击器、防身喷雾', 'Switchblades, batons, stun guns, pepper spray', 2),
    ('*', 'ban', NULL, '易燃易爆品', 'Flammables and explosives', '打火机、火柴、烟花、油漆、酒精、气罐', 'Lighters, matches, fireworks, paint, alcohol, gas canisters', 3),
    ('*', 'ban', NULL, '毒品和精神药物', 'Drugs and psychotropics', '含大麻制品、电子烟油', 'Including cannabis products and e-liquids', 4),
    ('*', 'ban', NULL, '有毒、腐蚀、放射性物品', 'Toxic, corrosive or radioactive goods', '农药、强酸强碱、水银', 'Pesticides, strong acids and alkalis, mercury', 5),
    ('*', 'ban', NULL, '现金和有价证券', 'Cash and securities', '现金、银行卡、票据', 'Cash, bank cards, cheques', 6),
    ('*', 'ban', NULL, '文物和珍稀动植物制品', 'Antiques and endangered species products', '象牙、犀角、红木原木', 'Ivory, rhino horn, rosewood logs', 7),
    ('*', 'ban', NULL, '活体动植物', 'Live animals and plants', '宠物、昆虫、种子、土壤', 'Pets, insects, seeds, soil', 8),
    ('*', 'ban', NULL, '假冒侵权商品', 'Counterfeit goods', '仿冒名牌、盗版', 'Fake brands, pirated copies', 9),
    ('*', 'ban', NULL, '违法出版物', 'Illegal publications', '淫秽、反动、赌博内容', 'Obscene, seditious or gambling material', 10),
    ('*', 'limit', 'battery', '带电池的物品', 'Goods with batteries', '手机、耳机、电动牙刷；充电宝多数线路不收', 'Phones, earphones, electric toothbrushes; most lines refuse power banks', 1),
    ('*', 'limit', 'liquid', '化妆品和液体', 'Cosmetics and liquids', '护肤品、香水、洗发水，单瓶不超过线路限量', 'Skincare, perfume, shampoo, within the line''s limit a bottle', 2),
    ('*', 'limit', 'powder', '粉末', 'Powders', '奶粉、蛋白粉、散粉', 'Milk powder, protein powder, loose powder', 3),
    ('*', 'limit', 'food', '食品', 'Food', '密封包装、有保质期；肉蛋奶生鲜不收', 'Sealed and dated; no fresh meat, eggs or dairy', 4),
    ('*', 'limit', 'medicine', '药品和保健品', 'Medicine and supplements', '只收自用合理数量，处方药要处方', 'Personal amounts only; prescription medicine needs the prescription', 5),
    ('*', 'limit', 'brand', '品牌商品', 'Branded goods', '要能拿出购买凭证', 'Keep proof of purchase', 6),
    ('*', 'limit', 'bulky', '大件', 'Bulky items', '家具、家电，按体积计费', 'Furniture and appliances, charged by volume', 7);

-- 商家自己再加的禁寄（只能加严，§6.2）
CREATE TABLE parcel_store_rules (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    sort       INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX parcel_store_rules_branch ON parcel_store_rules (branch_id, sort, id);

-- 真实时效（§6.4）：每条线路近 90 天到达的集运单
CREATE INDEX parcel_shipments_line_arrived ON parcel_shipments (line_id, arrived_at) WHERE arrived_at IS NOT NULL;

-- +goose Down
DROP INDEX parcel_shipments_line_arrived;
DROP TABLE parcel_store_rules;
DROP TABLE parcel_rules;
ALTER TABLE reviews DROP COLUMN speed, DROP COLUMN service;
DELETE FROM licence_rules WHERE country_code = '*';
ALTER TABLE licence_rules DROP CONSTRAINT licence_rules_country_code_check,
    ADD CONSTRAINT licence_rules_country_code_check CHECK (country_code ~ '^[A-Z]{2}$');
