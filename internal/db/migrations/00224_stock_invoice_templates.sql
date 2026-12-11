-- +goose Up
-- Inventory, fifth batch, second half (docs/INVENTORY_DESIGN.md §9.3, §19,
-- Q16, Q20): a photo of a delivery note read by the picture model into the
-- lines of a receipt (a draft: people check it before the goods are taken
-- in), the names on suppliers' notes remembered against the merchant's
-- stock items, and the platform's starter sets kept in a table it edits.

-- the platform's switch for reading delivery notes: off until the platform
-- turns it on; a merchant may have invoice_day notes read in 24 hours
CREATE TABLE stock_platform (
    id          BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    invoice_on  BOOLEAN NOT NULL DEFAULT false,
    invoice_day INT NOT NULL DEFAULT 20 CHECK (invoice_day >= 0 AND invoice_day <= 500),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  BIGINT REFERENCES users(id)
);
INSERT INTO stock_platform DEFAULT VALUES;

-- a name on a supplier's note (§18: kept as written) and the stock item
-- and unit it was taken in as, the last time; supplier_key 0 is a note of
-- no supplier on the list. name_key is the name folded (case, spaces). A
-- packing unit taken away takes what was remembered of it with it.
CREATE TABLE stock_invoice_names (
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    supplier_key  BIGINT NOT NULL DEFAULT 0,
    name_key      TEXT NOT NULL CHECK (length(name_key) BETWEEN 1 AND 80),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    stock_item_id BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    unit_id       BIGINT REFERENCES stock_units(id) ON DELETE CASCADE,
    used_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, supplier_key, name_key)
);

-- the name a receipt's line had on the delivery note, as read or typed
ALTER TABLE stock_doc_lines ADD COLUMN invoice_name TEXT CHECK (length(invoice_name) <= 80);

-- the starter sets (§19): the categories, stock items (with their packing
-- units and, for a prepared item, what one batch takes) and the waste
-- reasons a merchant gets the first time stock is turned on, by its kind
-- of store; in Chinese and English, the store's menu language picks. A
-- kind of store is in one set at most; a kind in none gets the categories
-- 耗材 and 商品. What a merchant got is its own: changing a set changes no
-- merchant's stock items. used counts the merchants that got it.
CREATE TABLE stock_starter_sets (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    types      TEXT[] NOT NULL DEFAULT '{}',
    body       JSONB NOT NULL DEFAULT '{"cats": [], "items": [], "reasons": []}',
    sort       INT NOT NULL DEFAULT 0,
    used       INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id)
);

INSERT INTO stock_starter_sets (name, types, sort, body) VALUES
('奶茶店', '{tea}', 1, '{
 "cats": [{"key": "tea", "zh": "茶和咖啡", "en": "Tea and coffee"}, {"key": "dairy", "zh": "乳品", "en": "Dairy"},
  {"key": "syrup", "zh": "糖和配料", "en": "Sugar and toppings"}, {"key": "fruit", "zh": "水果", "en": "Fruit"},
  {"key": "pack", "zh": "包材", "en": "Packaging"}],
 "items": [
  {"key": "black_tea", "class": "raw", "zh": "红茶叶", "en": "Black tea leaves", "cat": "tea", "unit": "g", "packs": [{"zh": "包", "en": "pack", "factor": 500000}]},
  {"key": "green_tea", "class": "raw", "zh": "绿茶叶", "en": "Green tea leaves", "cat": "tea", "unit": "g", "packs": [{"zh": "包", "en": "pack", "factor": 500000}]},
  {"key": "milk", "class": "raw", "zh": "鲜奶", "en": "Fresh milk", "cat": "dairy", "unit": "ml", "packs": [{"zh": "盒", "en": "box", "factor": 1000000}]},
  {"key": "syrup", "class": "raw", "zh": "果糖", "en": "Fructose syrup", "cat": "syrup", "unit": "ml", "packs": [{"zh": "盒", "en": "box", "factor": 1000000}]},
  {"key": "raw_pearl", "class": "raw", "zh": "生珍珠", "en": "Tapioca pearls (raw)", "cat": "syrup", "unit": "g", "packs": [{"zh": "袋", "en": "bag", "factor": 1000000}]},
  {"key": "brown_sugar", "class": "raw", "zh": "黑糖", "en": "Brown sugar", "cat": "syrup", "unit": "g", "packs": [{"zh": "袋", "en": "bag", "factor": 1000000}]},
  {"key": "pearl", "class": "semi", "zh": "熟珍珠", "en": "Cooked pearls", "cat": "syrup", "unit": "g", "batch": 2000000,
   "parts": [{"key": "raw_pearl", "qty": 900000}, {"key": "brown_sugar", "qty": 120000}]},
  {"key": "cup_m", "class": "pack", "zh": "杯子 · 中", "en": "Cup · medium", "cat": "pack", "unit": "pc", "packs": [{"zh": "箱", "en": "case", "factor": 1000000}]},
  {"key": "cup_l", "class": "pack", "zh": "杯子 · 大", "en": "Cup · large", "cat": "pack", "unit": "pc", "packs": [{"zh": "箱", "en": "case", "factor": 1000000}]},
  {"key": "lid", "class": "pack", "zh": "杯盖", "en": "Lid", "cat": "pack", "unit": "pc", "packs": [{"zh": "箱", "en": "case", "factor": 1000000}]},
  {"key": "straw", "class": "pack", "zh": "吸管", "en": "Straw", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]},
  {"key": "bag", "class": "pack", "zh": "袋子", "en": "Bag", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]}],
 "reasons": []}'),
('快餐和中餐', '{quick,full,""}', 2, '{
 "cats": [{"key": "meat", "zh": "肉类", "en": "Meat"}, {"key": "veg", "zh": "蔬菜", "en": "Vegetables"},
  {"key": "staple", "zh": "米面粮油", "en": "Rice, noodles and oil"}, {"key": "season", "zh": "调料干货", "en": "Seasonings"},
  {"key": "drink", "zh": "饮料", "en": "Drinks"}, {"key": "pack", "zh": "包材", "en": "Packaging"}],
 "items": [
  {"key": "chicken_leg", "class": "raw", "zh": "鸡腿", "en": "Chicken leg", "cat": "meat", "unit": "pc", "packs": [{"zh": "箱", "en": "case", "factor": 40000}]},
  {"key": "pork", "class": "raw", "zh": "猪肉", "en": "Pork", "cat": "meat", "unit": "g", "packs": [{"zh": "千克", "en": "kg", "factor": 1000000}]},
  {"key": "rice", "class": "raw", "zh": "大米", "en": "Rice", "cat": "staple", "unit": "g", "packs": [{"zh": "袋", "en": "sack", "factor": 25000000}]},
  {"key": "oil", "class": "raw", "zh": "食用油", "en": "Cooking oil", "cat": "staple", "unit": "ml", "packs": [{"zh": "桶", "en": "drum", "factor": 5000000}]},
  {"key": "egg", "class": "raw", "zh": "鸡蛋", "en": "Eggs", "cat": "staple", "unit": "pc", "packs": [{"zh": "盘", "en": "tray", "factor": 30000}]},
  {"key": "box", "class": "pack", "zh": "打包盒", "en": "Takeout box", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]},
  {"key": "bag", "class": "pack", "zh": "袋子", "en": "Bag", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]},
  {"key": "cutlery", "class": "pack", "zh": "一次性餐具", "en": "Disposable cutlery", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]}],
 "reasons": []}'),
('烘焙', '{bakery}', 3, '{
 "cats": [{"key": "flour", "zh": "面粉和糖", "en": "Flour and sugar"}, {"key": "dairy", "zh": "乳品和蛋", "en": "Dairy and eggs"},
  {"key": "pack", "zh": "包材", "en": "Packaging"}],
 "items": [
  {"key": "flour", "class": "raw", "zh": "面粉", "en": "Flour", "cat": "flour", "unit": "g", "packs": [{"zh": "袋", "en": "sack", "factor": 25000000}]},
  {"key": "sugar", "class": "raw", "zh": "白糖", "en": "Sugar", "cat": "flour", "unit": "g", "packs": [{"zh": "袋", "en": "bag", "factor": 1000000}]},
  {"key": "butter", "class": "raw", "zh": "黄油", "en": "Butter", "cat": "dairy", "unit": "g", "packs": [{"zh": "包", "en": "pack", "factor": 500000}]},
  {"key": "egg", "class": "raw", "zh": "鸡蛋", "en": "Eggs", "cat": "dairy", "unit": "pc", "packs": [{"zh": "盘", "en": "tray", "factor": 30000}]},
  {"key": "milk", "class": "raw", "zh": "牛奶", "en": "Milk", "cat": "dairy", "unit": "ml", "packs": [{"zh": "盒", "en": "box", "factor": 1000000}]},
  {"key": "bread_bag", "class": "pack", "zh": "面包袋", "en": "Bread bag", "cat": "pack", "unit": "pc", "packs": [{"zh": "包", "en": "pack", "factor": 100000}]}],
 "reasons": [{"zh": "当天没卖完", "en": "Unsold at closing", "photo": false, "wasted": true}]}'),
('超市', '{mart}', 4, '{
 "cats": [{"key": "drink", "zh": "饮料", "en": "Drinks"}, {"key": "snack", "zh": "零食", "en": "Snacks"},
  {"key": "grocery", "zh": "粮油调料", "en": "Groceries"}, {"key": "daily", "zh": "日用品", "en": "Household"}],
 "items": [],
 "reasons": [{"zh": "包装破损", "en": "Damaged packaging", "photo": true, "wasted": true}]}');

-- +goose Down
DROP TABLE stock_starter_sets;
ALTER TABLE stock_doc_lines DROP COLUMN invoice_name;
DROP TABLE stock_invoice_names;
DROP TABLE stock_platform;
