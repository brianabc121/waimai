-- +goose Up
-- 看广场子页面的次数上限（docs/PLAZA_CHANNELS_PERF_DESIGN.md SP15、Q3）：登录的按账号，
-- 没登录的按 IP。装上以后先只记录会挡到谁，block_from 起才真的挡（平台可以提前或推后）。
CREATE TABLE browse_settings (
	id         boolean PRIMARY KEY DEFAULT true CHECK (id),
	block_from timestamptz NOT NULL DEFAULT now() + interval '7 days'
);
INSERT INTO browse_settings DEFAULT VALUES;
-- 超过上限的：who 是 c:顾客编号 或 ip:地址，n 是这一天超出的次数。留 30 天。
CREATE TABLE browse_over (
	day     date NOT NULL,
	who     text NOT NULL,
	n       int NOT NULL,
	last_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (day, who)
);

-- +goose Down
DROP TABLE browse_over;
DROP TABLE browse_settings;
