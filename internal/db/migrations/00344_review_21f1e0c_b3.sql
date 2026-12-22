-- +goose Up
-- Code review R11 (main 21f1e0c), batch 3: permissions and privacy.

-- B31+B32-2 / B39-1: the page beacon is sent by anyone, signed in or not, so
-- its counts alone never switch a template off. Each hour keeps from how
-- many different sources (an address; an IPv6 /64) its broken opens came:
-- the watch blocks only with enough of them, and tells the platform
-- otherwise (kind few_sources).
ALTER TABLE theme_stats_hourly ADD COLUMN bad_sources INT NOT NULL DEFAULT 0;
ALTER TABLE theme_alerts DROP CONSTRAINT theme_alerts_kind_check;
ALTER TABLE theme_alerts ADD CONSTRAINT theme_alerts_kind_check CHECK (kind IN ('blocked', 'conversion', 'few_sources'));

-- B09+B10+B11+B12a-14: a login code the SMS gateway refused stays, marked,
-- as one of those its address asked for that day (it was deleted, so the
-- address's daily cap never filled).
ALTER TABLE phone_verifications ADD COLUMN unsent BOOLEAN NOT NULL DEFAULT false;

-- B22b…B27-10: a customer the platform stopped for ever (a mute, the market,
-- the jobs) may close their account; the stop is kept here under the number
-- (a keyed hash of it: the number itself is not kept) and goes to the
-- account that signs up with the number next, which takes the row away.
CREATE TABLE phone_stops (
    phone_hash BYTEA PRIMARY KEY,
    muted      BOOLEAN NOT NULL DEFAULT false,
    -- the rule the mute was for (moderation_actions.rule), told again
    mute_rule  INT NOT NULL DEFAULT 0 CHECK (mute_rule BETWEEN 0 AND 6),
    market_off BOOLEAN NOT NULL DEFAULT false,
    hire_off   BOOLEAN NOT NULL DEFAULT false,
    kept_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- M3-7: 00266 gave the stores' managers inventory.return_confirm (which came
-- after their owner last saved the roles) but not the head office's table
-- the stores' copies are made from: the boss handing the table down again
-- took it back. The same test as there: saved before the permission
-- existed, with the permission it goes with.
-- +goose StatementBegin
DO $$
DECLARE
    born timestamptz;
BEGIN
    SELECT min(tstamp) INTO born FROM goose_db_version WHERE version_id = 252 AND is_applied;
    UPDATE hq_role_perms SET perms = array_append(perms, 'inventory.return_confirm')
    WHERE role = 'manager' AND NOT 'inventory.return_confirm' = ANY (perms) AND 'inventory.daily' = ANY (perms)
        AND updated_at < coalesce(born, now());
END $$;
-- +goose StatementEnd

-- M3-11: 00285 named, for each key of every store, whoever touched it last
-- (updated_by) as the one whose stores it reaches; a new value made by
-- another owner is a touch too, and moved the key to that owner's stores.
-- Who last set what a key reaches is in the log: the last open_key.updated,
-- else who made it. (A key changed since 00285 already names that person.)
UPDATE api_keys k SET scope_by = COALESCE(
    (SELECT a.actor_id FROM audit_logs a WHERE a.action = 'open_key.updated' AND a.actor_type = 'staff' AND a.actor_id IS NOT NULL
        AND a.detail->>'key_id' = k.id::text ORDER BY a.id DESC LIMIT 1),
    k.created_by)
WHERE k.all_branches;

-- +goose Down
DROP TABLE phone_stops;
ALTER TABLE phone_verifications DROP COLUMN unsent;
DELETE FROM theme_alerts WHERE kind = 'few_sources';
ALTER TABLE theme_alerts DROP CONSTRAINT theme_alerts_kind_check;
ALTER TABLE theme_alerts ADD CONSTRAINT theme_alerts_kind_check CHECK (kind IN ('blocked', 'conversion'));
ALTER TABLE theme_stats_hourly DROP COLUMN bad_sources;
