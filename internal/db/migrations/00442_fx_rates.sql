-- +goose Up
-- 汇率页 (docs/EXCHANGE_RATE_DESIGN.md §11): the daily reference prices of
-- the world's currencies, as how many of each one US dollar buys, read every
-- hour from Frankfurter (the central banks' prices blended) and from the
-- country's own central bank; any two currencies' rate is two of them
-- divided (HL42). Only the rates page reads these tables (HL45): no order,
-- refund, statement, balance, fee or parcel price uses them. No one's money
-- is here.

-- a currency's price on a day: src 'blend' (Frankfurter's blend) or a
-- central bank's key ('BSP', 'CFETS'); the day is the source's date, and
-- Saturdays and Sundays are not kept (HL19)
CREATE TABLE fx_rates (
    src        TEXT NOT NULL CHECK (char_length(src) BETWEEN 1 AND 20),
    ccy        TEXT NOT NULL CHECK (ccy ~ '^[A-Z]{3}$'),
    day        DATE NOT NULL CHECK (extract(isodow FROM day) < 6),
    per_usd    DOUBLE PRECISION NOT NULL CHECK (per_usd > 0),
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (src, ccy, day)
);
CREATE INDEX fx_rates_day ON fx_rates (src, day);

-- each time the prices were read (kept 90 days): the hourly read, one
-- pressed in the back office, a year of history, the list of currencies
CREATE TABLE fx_fetches (
    id      BIGSERIAL PRIMARY KEY,
    at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    kind    TEXT NOT NULL CHECK (kind IN ('hourly', 'manual', 'backfill', 'currencies')),
    source  TEXT NOT NULL DEFAULT '',
    ok      BOOLEAN NOT NULL,
    rows    INT NOT NULL DEFAULT 0,
    held    INT NOT NULL DEFAULT 0,
    note    TEXT NOT NULL DEFAULT '',
    error   TEXT NOT NULL DEFAULT '',
    took_ms INT NOT NULL DEFAULT 0
);
CREATE INDEX fx_fetches_at ON fx_fetches (at DESC);

-- a price that jumped too far from the trading day before (3% for the
-- majors, 8% for the others, HL43), held back until the platform confirms
-- or discards it; 'replaced' when the source sent another price for the
-- day that was in bounds
CREATE TABLE fx_held (
    id           BIGSERIAL PRIMARY KEY,
    ccy          TEXT NOT NULL CHECK (ccy ~ '^[A-Z]{3}$'),
    day          DATE NOT NULL,
    per_usd      DOUBLE PRECISION NOT NULL CHECK (per_usd > 0),
    prev_day     DATE NOT NULL,
    prev_per_usd DOUBLE PRECISION NOT NULL CHECK (prev_per_usd > 0),
    jump         DOUBLE PRECISION NOT NULL,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'discarded', 'replaced')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at   TIMESTAMPTZ,
    decided_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX fx_held_one_pending ON fx_held (ccy, day) WHERE status = 'pending';
CREATE INDEX fx_held_status ON fx_held (status, created_at DESC);

-- the currencies (§12): shown or not, a major (3%), the unit "A = B" is
-- written with (0 = worked out, HL15), the platform's short names and
-- notes by language (缅币's "the market may be very different", HL37), the
-- common amounts of the tables (NULL = by its size, HL26)
CREATE TABLE fx_currencies (
    code       TEXT PRIMARY KEY CHECK (code ~ '^[A-Z]{3}$'),
    name       TEXT NOT NULL DEFAULT '',
    shown      BOOLEAN NOT NULL DEFAULT true,
    major      BOOLEAN NOT NULL DEFAULT false,
    unit       INT NOT NULL DEFAULT 0 CHECK (unit IN (0, 1, 100, 10000, 1000000)),
    short      JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(short) = 'object'),
    note       JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(note) = 'object'),
    amounts    JSONB CHECK (amounts IS NULL OR jsonb_typeof(amounts) = 'array'),
    start_day  DATE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- by country (§12): the ways in shown (Q12, on unless turned off), the
-- currencies the page lists after the yuan (NULL = the majors and the
-- neighbours of HL13), the central bank of the official line (NULL = the
-- country's own, '' = none, HL36), the embassy's consular number (HL38)
CREATE TABLE fx_countries (
    country_code     TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    entry_on         BOOLEAN NOT NULL DEFAULT true,
    codes            TEXT[] CHECK (codes IS NULL OR cardinality(codes) <= 15),
    bank             TEXT CHECK (bank IS NULL OR char_length(bank) <= 20),
    consular         TEXT NOT NULL DEFAULT '' CHECK (char_length(consular) <= 40),
    consular_checked DATE,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by       BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- the reading's own state: one row. version goes up whenever a price
-- changed (the pages' caches start again); the hours of failures, the
-- history read back so far, the alerts last sent
CREATE TABLE fx_meta (
    id             BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    version        BIGINT NOT NULL DEFAULT 0,
    next_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    tries          INT NOT NULL DEFAULT 0,
    last_try_at    TIMESTAMPTZ,
    last_ok_at     TIMESTAMPTZ,
    fail_since     TIMESTAMPTZ,
    backfill_done  BOOLEAN NOT NULL DEFAULT false,
    backfill_floor DATE,
    currencies_at  TIMESTAMPTZ,
    alerted        JSONB NOT NULL DEFAULT '{}'
);
INSERT INTO fx_meta DEFAULT VALUES;

-- the moneys Frankfurter had on 2026-12-25 (type "currency": no crypto, no
-- metals); new ones are added when its list is read again
INSERT INTO fx_currencies (code, name, major, unit, short, note, start_day) VALUES
('AED', 'United Arab Emirates Dirham', false, 0, '{"zh": "迪拉姆", "zh-Hant": "迪拉姆"}', '{}', '1992-03-25'),
('AFN', 'Afghan Afghani', false, 0, '{}', '{}', '2003-01-07'),
('ALL', 'Albanian Lek', false, 0, '{}', '{}', '1998-07-07'),
('AMD', 'Armenian Dram', false, 0, '{}', '{}', '1994-03-18'),
('ANG', 'Netherlands Antillean Guilder', false, 0, '{}', '{}', '1971-12-18'),
('AOA', 'Angolan Kwanza', false, 0, '{}', '{}', '1999-01-04'),
('ARS', 'Argentine Peso', false, 0, '{}', '{}', '1998-07-07'),
('AUD', 'Australian Dollar', true, 0, '{"zh": "澳元", "zh-Hant": "澳幣"}', '{}', '1971-01-04'),
('AWG', 'Aruban Florin', false, 0, '{}', '{}', '1999-01-04'),
('AZN', 'Azerbaijani Manat', false, 0, '{}', '{}', '2006-01-02'),
('BAM', 'Bosnia and Herzegovina Convertible Mark', false, 0, '{}', '{}', '1998-01-06'),
('BBD', 'Barbadian Dollar', false, 0, '{}', '{}', '1975-07-05'),
('BDT', 'Bangladeshi Taka', false, 0, '{}', '{}', '1992-03-25'),
('BHD', 'Bahraini Dinar', false, 0, '{}', '{}', '1998-07-07'),
('BIF', 'Burundian Franc', false, 0, '{}', '{}', '1999-01-04'),
('BMD', 'Bermudian Dollar', false, 0, '{}', '{}', '1972-02-06'),
('BND', 'Brunei Dollar', false, 0, '{"zh": "文莱元", "zh-Hant": "汶萊元"}', '{}', '1981-01-02'),
('BOB', 'Bolivian Boliviano', false, 0, '{}', '{}', '1998-07-07'),
('BRL', 'Brazilian Real', false, 0, '{}', '{}', '1994-07-01'),
('BSD', 'Bahamian Dollar', false, 0, '{}', '{}', '1999-01-04'),
('BTN', 'Bhutanese Ngultrum', false, 0, '{}', '{}', '1974-01-01'),
('BWP', 'Botswana Pula', false, 0, '{}', '{}', '1999-01-04'),
('BYN', 'Belarusian Ruble', false, 0, '{}', '{}', '2016-07-01'),
('BZD', 'Belize Dollar', false, 0, '{}', '{}', '1976-05-11'),
('CAD', 'Canadian Dollar', false, 0, '{"zh": "加元", "zh-Hant": "加幣"}', '{}', '1953-05-11'),
('CDF', 'Congolese Franc', false, 0, '{}', '{}', '1999-04-02'),
('CHF', 'Swiss Franc', false, 0, '{"zh": "瑞郎", "zh-Hant": "瑞郎"}', '{}', '1949-12-21'),
('CLP', 'Chilean Peso', false, 0, '{}', '{}', '1982-08-09'),
('CMD', 'COMESA Dollar', false, 0, '{}', '{}', '1998-01-01'),
('CNH', 'Chinese Renminbi Yuan Offshore', false, 0, '{}', '{}', '2011-03-09'),
('CNY', 'Chinese Renminbi Yuan', true, 0, '{"zh": "人民币", "zh-Hant": "人民幣"}', '{}', '1981-01-02'),
('COP', 'Colombian Peso', false, 0, '{}', '{}', '1998-07-07'),
('CRC', 'Costa Rican Colón', false, 0, '{}', '{}', '1983-01-01'),
('CUP', 'Cuban Peso', false, 0, '{}', '{}', '1999-01-04'),
('CVE', 'Cape Verdean Escudo', false, 0, '{}', '{}', '1998-07-08'),
('CZK', 'Czech Koruna', false, 0, '{}', '{}', '1991-01-01'),
('DJF', 'Djiboutian Franc', false, 0, '{}', '{}', '1999-01-04'),
('DKK', 'Danish Krone', false, 0, '{}', '{}', '1949-12-21'),
('DOP', 'Dominican Peso', false, 0, '{}', '{}', '1991-01-02'),
('DZD', 'Algerian Dinar', false, 0, '{}', '{}', '1998-07-07'),
('EGP', 'Egyptian Pound', false, 0, '{}', '{}', '1994-03-24'),
('ERN', 'Eritrean Nakfa', false, 0, '{}', '{}', '1999-01-04'),
('ETB', 'Ethiopian Birr', false, 0, '{}', '{}', '1998-07-07'),
('EUR', 'Euro', true, 0, '{"zh": "欧元", "zh-Hant": "歐元"}', '{}', '1999-01-01'),
('FJD', 'Fijian Dollar', false, 0, '{}', '{}', '1999-01-04'),
('FKP', 'Falkland Pound', false, 0, '{}', '{}', '1966-02-14'),
('GBP', 'British Pound', true, 0, '{"zh": "英镑", "zh-Hant": "英鎊"}', '{}', '1949-12-21'),
('GEL', 'Georgian Lari', false, 0, '{}', '{}', '1995-09-29'),
('GGP', 'Guernsey Pound', false, 0, '{}', '{}', '1949-12-21'),
('GHS', 'Ghanaian Cedi', false, 0, '{}', '{}', '2007-07-02'),
('GIP', 'Gibraltar Pound', false, 0, '{}', '{}', '1999-01-04'),
('GMD', 'Gambian Dalasi', false, 0, '{}', '{}', '1999-01-04'),
('GNF', 'Guinean Franc', false, 0, '{}', '{}', '1998-07-07'),
('GTQ', 'Guatemalan Quetzal', false, 0, '{}', '{}', '1999-01-04'),
('GYD', 'Guyanese Dollar', false, 0, '{}', '{}', '1993-04-13'),
('HKD', 'Hong Kong Dollar', true, 0, '{"zh": "港币", "zh-Hant": "港幣"}', '{}', '1981-01-02'),
('HNL', 'Honduran Lempira', false, 0, '{}', '{}', '1999-01-04'),
('HTG', 'Haitian Gourde', false, 0, '{}', '{}', '1999-01-04'),
('HUF', 'Hungarian Forint', false, 0, '{}', '{}', '1993-06-25'),
('IDR', 'Indonesian Rupiah', false, 0, '{"zh": "印尼盾", "zh-Hant": "印尼盾"}', '{}', '1984-01-04'),
('ILS', 'Israeli New Shekel', false, 0, '{}', '{}', '1996-04-11'),
('IMP', 'Isle of Man Pound', false, 0, '{}', '{}', '1949-12-21'),
('INR', 'Indian Rupee', false, 0, '{}', '{}', '1973-01-02'),
('IQD', 'Iraqi Dinar', false, 0, '{}', '{}', '1999-01-04'),
('IRR', 'Iranian Rial', false, 0, '{}', '{}', '1992-03-25'),
('ISK', 'Icelandic Króna', false, 0, '{}', '{}', '1980-01-02'),
('JEP', 'Jersey Pound', false, 0, '{}', '{}', '1949-12-21'),
('JMD', 'Jamaican Dollar', false, 0, '{}', '{}', '1993-04-13'),
('JOD', 'Jordanian Dinar', false, 0, '{}', '{}', '1995-10-23'),
('JPY', 'Japanese Yen', true, 100, '{"zh": "日元", "zh-Hant": "日圓"}', '{}', '1969-12-01'),
('KES', 'Kenyan Shilling', false, 0, '{}', '{}', '1998-07-07'),
('KGS', 'Kyrgyzstani Som', false, 0, '{}', '{}', '1993-11-04'),
('KHR', 'Cambodian Riel', false, 0, '{"zh": "瑞尔", "zh-Hant": "瑞爾"}', '{}', '1999-01-04'),
('KMF', 'Comorian Franc', false, 0, '{}', '{}', '1999-01-04'),
('KPW', 'North Korean Won', false, 0, '{}', '{}', '1999-01-04'),
('KRW', 'South Korean Won', false, 0, '{"zh": "韩元", "zh-Hant": "韓元"}', '{}', '1981-01-02'),
('KWD', 'Kuwaiti Dinar', false, 0, '{}', '{}', '1991-09-23'),
('KYD', 'Cayman Islands Dollar', false, 0, '{}', '{}', '1999-01-04'),
('KZT', 'Kazakhstani Tenge', false, 0, '{}', '{}', '1993-12-16'),
('LAK', 'Lao Kip', false, 0, '{"zh": "基普", "zh-Hant": "基普"}', '{"zh": "这是老挝央行公布的参考价，市面上实际能换到的可能差很多，只供参考。", "zh-Hant": "這是寮國央行公布的參考價，市面上實際能換到的可能差很多，只供參考。", "en": "This is the reference rate the Bank of the Lao P.D.R. publishes; what you can actually get in the market may be very different. For reference only."}', '1999-01-04'),
('LBP', 'Lebanese Pound', false, 0, '{}', '{}', '1993-11-25'),
('LKR', 'Sri Lankan Rupee', false, 0, '{}', '{}', '1973-01-02'),
('LRD', 'Liberian Dollar', false, 0, '{}', '{}', '1999-01-04'),
('LSL', 'Lesotho Loti', false, 0, '{}', '{}', '1999-01-04'),
('LYD', 'Libyan Dinar', false, 0, '{}', '{}', '1999-01-04'),
('MAD', 'Moroccan Dirham', false, 0, '{}', '{}', '1998-01-02'),
('MDL', 'Moldovan Leu', false, 0, '{}', '{}', '1993-12-06'),
('MGA', 'Malagasy Ariary', false, 0, '{}', '{}', '2005-01-03'),
('MKD', 'Macedonian Denar', false, 0, '{}', '{}', '1993-01-01'),
('MMK', 'Myanmar Kyat', false, 0, '{"zh": "缅币", "zh-Hant": "緬幣"}', '{"zh": "这是缅甸央行公布的参考价，市面上实际能换到的可能差很多，只供参考。", "zh-Hant": "這是緬甸央行公布的參考價，市面上實際能換到的可能差很多，只供參考。", "en": "This is the reference rate the Central Bank of Myanmar publishes; what you can actually get in the market may be very different. For reference only."}', '1992-03-25'),
('MNT', 'Mongolian Tögrög', false, 0, '{}', '{}', '1998-07-07'),
('MOP', 'Macanese Pataca', false, 0, '{"zh": "澳门元", "zh-Hant": "澳門幣"}', '{}', '1983-01-01'),
('MRU', 'Mauritanian Ouguiya', false, 0, '{}', '{}', '2018-01-02'),
('MUR', 'Mauritian Rupee', false, 0, '{}', '{}', '1999-01-04'),
('MVR', 'Maldivian Rufiyaa', false, 0, '{}', '{}', '1999-01-04'),
('MWK', 'Malawian Kwacha', false, 0, '{}', '{}', '1999-01-04'),
('MXN', 'Mexican Peso', false, 0, '{}', '{}', '1991-11-12'),
('MYR', 'Malaysian Ringgit', false, 0, '{"zh": "马币", "zh-Hant": "馬幣"}', '{}', '1971-01-04'),
('MZN', 'Mozambican Metical', false, 0, '{}', '{}', '2006-07-03'),
('NAD', 'Namibian Dollar', false, 0, '{}', '{}', '1999-02-01'),
('NGN', 'Nigerian Naira', false, 0, '{}', '{}', '1999-01-04'),
('NIO', 'Nicaraguan Córdoba', false, 0, '{}', '{}', '1999-01-04'),
('NOK', 'Norwegian Krone', false, 0, '{}', '{}', '1949-12-21'),
('NPR', 'Nepalese Rupee', false, 0, '{}', '{}', '1992-03-25'),
('NZD', 'New Zealand Dollar', false, 0, '{"zh": "纽元", "zh-Hant": "紐幣"}', '{}', '1971-01-04'),
('OMR', 'Omani Rial', false, 0, '{}', '{}', '1986-01-01'),
('PAB', 'Panamanian Balboa', false, 0, '{}', '{}', '1998-07-07'),
('PEN', 'Peruvian Sol', false, 0, '{}', '{}', '1997-01-02'),
('PGK', 'Papua New Guinean Kina', false, 0, '{}', '{}', '1999-01-04'),
('PHP', 'Philippine Peso', false, 0, '{"zh": "比索", "zh-Hant": "披索"}', '{}', '1984-01-04'),
('PKR', 'Pakistani Rupee', false, 0, '{}', '{}', '1992-03-25'),
('PLN', 'Polish Złoty', false, 0, '{}', '{}', '1995-01-03'),
('PYG', 'Paraguayan Guaraní', false, 0, '{}', '{}', '1999-01-04'),
('QAR', 'Qatari Riyal', false, 0, '{}', '{}', '1997-01-23'),
('RON', 'Romanian Leu', false, 0, '{}', '{}', '1999-01-04'),
('RSD', 'Serbian Dinar', false, 0, '{}', '{}', '2000-01-03'),
('RUB', 'Russian Ruble', false, 0, '{}', '{}', '1998-01-02'),
('RWF', 'Rwandan Franc', false, 0, '{}', '{}', '1999-01-04'),
('SAR', 'Saudi Riyal', false, 0, '{}', '{}', '1986-06-01'),
('SBD', 'Solomon Islands Dollar', false, 0, '{}', '{}', '1999-01-04'),
('SCR', 'Seychellois Rupee', false, 0, '{}', '{}', '1999-01-04'),
('SDG', 'Sudanese Pound', false, 0, '{}', '{}', '2007-04-02'),
('SEK', 'Swedish Krona', false, 0, '{}', '{}', '1949-12-21'),
('SGD', 'Singapore Dollar', true, 0, '{"zh": "新币", "zh-Hant": "新幣"}', '{}', '1981-01-02'),
('SHP', 'Saint Helenian Pound', false, 0, '{}', '{}', '1976-02-02'),
('SLE', 'New Leone', false, 0, '{}', '{}', '2022-07-01'),
('SOS', 'Somali Shilling', false, 0, '{}', '{}', '1999-01-04'),
('SRD', 'Surinamese Dollar', false, 0, '{}', '{}', '2004-03-01'),
('SSP', 'South Sudanese Pound', false, 0, '{}', '{}', '2013-01-21'),
('STN', 'São Tomé and Príncipe Second Dobra', false, 0, '{}', '{}', '2012-01-03'),
('SVC', 'Salvadoran Colón', false, 0, '{}', '{}', '1999-01-04'),
('SYP', 'Syrian Pound', false, 0, '{}', '{}', '1998-07-07'),
('SZL', 'Swazi Lilangeni', false, 0, '{}', '{}', '1999-01-04'),
('THB', 'Thai Baht', false, 0, '{"zh": "泰铢", "zh-Hant": "泰銖"}', '{}', '1981-01-02'),
('TJS', 'Tajikistani Somoni', false, 0, '{}', '{}', '2000-10-30'),
('TMT', 'Turkmenistani Manat', false, 0, '{}', '{}', '2009-01-01'),
('TND', 'Tunisian Dinar', false, 0, '{}', '{}', '1998-07-07'),
('TOP', 'Tongan Paʻanga', false, 0, '{}', '{}', '1999-01-04'),
('TRY', 'Turkish Lira', false, 0, '{}', '{}', '1996-04-16'),
('TTD', 'Trinidad and Tobago Dollar', false, 0, '{}', '{}', '1991-01-31'),
('TWD', 'New Taiwan Dollar', false, 0, '{"zh": "新台币", "zh-Hant": "新台幣"}', '{}', '1981-01-02'),
('TZS', 'Tanzanian Shilling', false, 0, '{}', '{}', '1998-07-07'),
('UAH', 'Ukrainian Hryvnia', false, 0, '{}', '{}', '1996-09-02'),
('UGX', 'Ugandan Shilling', false, 0, '{}', '{}', '1999-01-04'),
('USD', 'United States Dollar', true, 0, '{"zh": "美元", "zh-Hant": "美元"}', '{}', '1948-06-21'),
('UYU', 'Uruguayan Peso', false, 0, '{}', '{}', '1998-07-07'),
('UZS', 'Uzbekistan Som', false, 0, '{}', '{}', '1994-07-01'),
('VES', 'Venezuelan Bolívar Soberano', false, 0, '{}', '{}', '2018-05-29'),
('VND', 'Vietnamese Đồng', false, 0, '{"zh": "越南盾", "zh-Hant": "越南盾"}', '{}', '1984-01-04'),
('VUV', 'Vanuatu Vatu', false, 0, '{}', '{}', '1999-01-04'),
('WST', 'Samoan Tala', false, 0, '{}', '{}', '1999-01-04'),
('XAF', 'Central African CFA Franc', false, 0, '{}', '{}', '1998-07-07'),
('XCD', 'East Caribbean Dollar', false, 0, '{}', '{}', '1999-01-04'),
('XCG', 'Caribbean Guilder', false, 0, '{}', '{}', '2025-03-31'),
('XDR', 'Special Drawing Rights', false, 0, '{}', '{}', '1981-01-01'),
('XOF', 'West African CFA Franc', false, 0, '{}', '{}', '1998-07-07'),
('XPF', 'CFP Franc', false, 0, '{}', '{}', '1999-01-04'),
('YER', 'Yemeni Rial', false, 0, '{}', '{}', '1998-07-07'),
('ZAR', 'South African Rand', false, 0, '{}', '{}', '1980-01-02'),
('ZMW', 'Zambian Kwacha', false, 0, '{}', '{}', '2013-01-02'),
('ZWG', 'Zimbabwe Gold', false, 0, '{}', '{}', '2024-09-02');

-- +goose Down
DROP TABLE fx_meta;
DROP TABLE fx_countries;
DROP TABLE fx_currencies;
DROP TABLE fx_held;
DROP TABLE fx_fetches;
DROP TABLE fx_rates;
