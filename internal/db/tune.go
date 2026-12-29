package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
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
		} else if now, err := settingOf(ctx, url, "jit"); err != nil {
			return notes, err
		} else if now != "on" {
			// a setting of the user's own (ALTER ROLE … SET jit) or of the
			// address goes before the database's (review bea0966 B33-9)
			notes = append(notes, "jit is still off: turned on for the database, and the database user or the connection string has a setting of its own that goes first; "+
				"take that away: ALTER ROLE … RESET jit, or the jit option in the address")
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
	// added is not counting: the server has to load it as it starts, and
	// says so only when the view is read (review bea0966 B33-10)
	var view string
	if err := d.QueryRowContext(ctx, `SELECT quote_ident(n.nspname) || '.pg_stat_statements' FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname = 'pg_stat_statements'`).Scan(&view); err != nil {
		return notes, err
	}
	var pe *pgconn.PgError
	if _, err := d.ExecContext(ctx, `SELECT 1 FROM `+view+` LIMIT 1`); errors.As(err, &pe) && pe.Code == "55000" {
		notes = append(notes, "the slow queries page stays empty: the server does not load pg_stat_statements; "+
			"add it to shared_preload_libraries in the server's settings and restart PostgreSQL")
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

// settingOf is a setting as a new connection to url has it.
func settingOf(ctx context.Context, url, name string) (v string, err error) {
	d, err := sql.Open("pgx", url)
	if err != nil {
		return "", err
	}
	defer d.Close()
	err = d.QueryRowContext(ctx, `SELECT current_setting($1)`, name).Scan(&v)
	return v, err
}
