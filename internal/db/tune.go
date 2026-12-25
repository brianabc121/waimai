package db

import (
	"context"
	"database/sql"
	"fmt"
)

// Tune sets what the database itself keeps for this database: settings that
// a dump and restore into a new database loses, so cmd/migrate repeats them
// at each run, as it does the rights of waimai_app. Nothing here is needed
// to work: a managed database that refuses one is named in the notes, with
// what to run by hand (docs/DEPLOY.md §10.6).
//
//   - jit on (docs/PERFORMANCE_DESIGN.md P2, P18): PostgreSQL compiles a
//     query it guesses to be costly to machine code before running it, which
//     the big reports are for. It is turned back on where it is off: the
//     releases of 2026-12-24 turned it off, and PostgreSQL 19 comes with it off.
//     The pages stay clear of it by asking for little (P18).
//   - pg_stat_statements, for the back office's "slow queries" page (P5), in
//     a schema of its own: the rights given on every table of public would
//     otherwise be asked for on its views too.
func Tune(ctx context.Context, url string) (notes []string, err error) {
	d, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	var jit, ident string
	if err := d.QueryRowContext(ctx, `SELECT current_setting('jit'), quote_ident(current_database())`).Scan(&jit, &ident); err != nil {
		return nil, err
	}
	if jit != "on" {
		if _, err := d.ExecContext(ctx, `ALTER DATABASE `+ident+` SET jit = on`); err != nil {
			notes = append(notes, fmt.Sprintf("jit is off and could not be turned on (%v); run as the database's owner: ALTER DATABASE %s SET jit = on;", err, ident))
		} else {
			notes = append(notes, "jit turned on for this database")
		}
	}
	var has bool
	if err := d.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements')`).Scan(&has); err != nil {
		return notes, err
	}
	if !has {
		if _, err := d.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS stats; CREATE EXTENSION pg_stat_statements SCHEMA stats`); err != nil {
			return append(notes, fmt.Sprintf("the slow queries page stays empty: pg_stat_statements could not be added (%v); turn the extension on in the database console", err)), nil
		}
		notes = append(notes, "pg_stat_statements added")
	}
	// the app reads it as waimai_app; another owner's schema is left as it is
	if _, err := d.ExecContext(ctx, `DO $$
		BEGIN
			IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'waimai_app') AND EXISTS (SELECT 1 FROM pg_namespace n
				WHERE n.nspname = 'stats' AND pg_has_role(current_user, n.nspowner, 'USAGE')) THEN
				GRANT USAGE ON SCHEMA stats TO waimai_app;
			END IF;
		END $$`); err != nil {
		notes = append(notes, fmt.Sprintf("waimai_app cannot read the slow queries (%v)", err))
	}
	return notes, nil
}
