package db

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

// M18: a waimai_app role that had no rights when the migrations ran (it was
// created by hand afterwards) gets them from the next run of Migrate: it can
// then work with the business tables and still cannot write the books.
func TestMigrateGrantsAppRoleEveryRun(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var may bool
	if err := admin.QueryRowContext(ctx, `SELECT (rolsuper OR rolcreatedb) AND (rolsuper OR rolcreaterole)
		FROM pg_roles WHERE rolname = current_user`).Scan(&may); err != nil {
		t.Fatal(err)
	}
	if !may {
		t.Skip("the test user may not create databases and roles")
	}
	const name = "waimai_grant_test"
	admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+name) //nolint:errcheck
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`) }) //nolint:errcheck
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	target := u.String()
	if err := Migrate(ctx, target); err != nil {
		t.Fatal(err)
	}
	d, err := sql.Open("pgx", target)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// Put the role where a hand-made one starts: no rights in this database.
	for _, q := range []string{
		`REVOKE ALL ON ALL TABLES IN SCHEMA public FROM waimai_app`,
		`REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM waimai_app`,
		`REVOKE ALL ON ALL FUNCTIONS IN SCHEMA public FROM waimai_app`,
		`ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM waimai_app`,
		`ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON SEQUENCES FROM waimai_app`,
		`REVOKE USAGE ON SCHEMA public FROM waimai_app`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	as := func(q string) error {
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback() //nolint:errcheck
		if _, err := tx.ExecContext(ctx, `SET LOCAL ROLE waimai_app`); err != nil {
			t.Fatal(err)
		}
		_, err = tx.ExecContext(ctx, q)
		return err
	}
	const write = `INSERT INTO jobs (kind, payload) VALUES ('sms', '{}')`
	if err := as(write); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("a role without rights wrote a table: %v", err)
	}

	// migrate again: nothing new to apply, but the rights come back
	if err := Migrate(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := as(write); err != nil {
		t.Fatalf("after migrate the app role cannot write a business table: %v", err)
	}
	if err := as(`SELECT count(*) FROM wallet_journals`); err != nil {
		t.Fatalf("the app role cannot read the books: %v", err)
	}
	for _, q := range []string{
		`DELETE FROM wallet_journals`,
		`UPDATE wallet_accounts SET balance = balance + 1`,
		`INSERT INTO wallet_days_closed SELECT * FROM wallet_days_closed`,
	} {
		if err := as(q); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("the app role may %q: %v", q, err)
		}
	}
}

// TestTune: migrate turns the database's JIT on and adds the counting of
// its queries, once; a user who may not is told what to run, and the deploy
// goes on (docs/PERFORMANCE_DESIGN.md P2, P5). A server that does not load
// the counting, or a user whose own setting keeps JIT off, is said each
// time: the notes said it was done (review bea0966 B33-9, B33-10).
func TestTune(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var may bool
	if err := admin.QueryRowContext(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&may); err != nil {
		t.Fatal(err)
	}
	if !may {
		t.Skip("the test user is not a superuser")
	}
	const name, other = "waimai_tune_test", "waimai_tune_other"
	run := func(q string) {
		t.Helper()
		if _, err := admin.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	drop := func() {
		run(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
		run(`DROP ROLE IF EXISTS ` + other)
	}
	drop()
	defer drop()
	run(`CREATE DATABASE ` + name)
	run(`CREATE ROLE ` + other + ` LOGIN PASSWORD 'tune'`)
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	owner := u.String()
	u.User = url.UserPassword(other, "tune")
	guest := u.String()
	jit := func() (v string) {
		t.Helper()
		d, err := sql.Open("pgx", owner)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if err := d.QueryRowContext(ctx, `SHOW jit`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	run(`ALTER DATABASE ` + name + ` SET jit = off`)
	notes, err := Tune(ctx, guest)
	if err != nil || len(notes) < 2 || !strings.Contains(notes[0], "ALTER DATABASE "+name+" SET jit = on") {
		t.Fatalf("as a user who may not: %q %v", notes, err)
	}
	if jit() != "off" {
		t.Fatal("a user who may not turned jit on")
	}
	var preload string
	if err := admin.QueryRowContext(ctx, `SHOW shared_preload_libraries`).Scan(&preload); err != nil {
		t.Fatal(err)
	}
	always := 1 // the counting is not loaded, here and in CI
	if strings.Contains(preload, "pg_stat_statements") {
		always = 0
	}
	said := func(notes []string, part string) bool {
		return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, part) })
	}
	if notes, err = Tune(ctx, owner); err != nil || len(notes) != 2+always || !said(notes, "jit turned on") || said(notes, "shared_preload_libraries") != (always == 1) {
		t.Fatalf("as the owner: %q %v", notes, err)
	}
	if jit() != "on" {
		t.Fatal("jit is still off")
	}
	if notes, err = Tune(ctx, owner); err != nil || len(notes) != always || said(notes, "shared_preload_libraries") != (always == 1) {
		t.Fatalf("a second time: %q %v", notes, err)
	}
	// the user's own setting goes before the database's
	run(`ALTER DATABASE ` + name + ` OWNER TO ` + other)
	run(`ALTER ROLE ` + other + ` SET jit = off`)
	run(`ALTER DATABASE ` + name + ` SET jit = off`)
	if notes, err = Tune(ctx, guest); err != nil || !said(notes, "jit is still off") || said(notes, "jit turned on") {
		t.Fatalf("a user with a setting of their own: %q %v", notes, err)
	}
}

// TestConnectMax: a process may open 20 connections unless told otherwise
// (DB_MAX_CONNS), and an address that says pool_max_conns keeps its own
// number (docs/DEPLOY.md §10.5).
func TestConnectMax(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	own := url + "?pool_max_conns=3"
	if strings.Contains(url, "?") {
		own = url + "&pool_max_conns=3"
	}
	for _, c := range []struct {
		url  string
		max  int
		want int32
	}{{url, 0, DefaultMaxConns}, {url, -1, DefaultMaxConns}, {url, 7, 7}, {own, 7, 3}, {own, 0, 3}} {
		pool, err := ConnectMax(ctx, c.url, c.max)
		if err != nil {
			t.Fatal(err)
		}
		if got := pool.Config().MaxConns; got != c.want {
			t.Errorf("max %d (pool_max_conns in the address: %v): %d connections, want %d", c.max, c.url == own, got, c.want)
		}
		pool.Close()
	}
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if pool.Config().MaxConns != DefaultMaxConns || DefaultMaxConns != 20 {
		t.Fatalf("Connect: %d connections", pool.Config().MaxConns)
	}
	// what the database lets in: its max_connections less the reserved ones
	if room, ok := Room(ctx, pool); !ok || room < int(DefaultMaxConns) {
		t.Fatalf("the database's room: %d %v", room, ok)
	}
}
