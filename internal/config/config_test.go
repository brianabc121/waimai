package config

import (
	"os"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPooledDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@pool:6432/db?sslmode=require")
	t.Setenv("LISTEN_DATABASE_URL", "")
	t.Setenv("DIRECT_DATABASE_URL", "")
	if c := Load(); c.DatabaseURL != "postgres://u:p@pool:6432/db?sslmode=require" || c.ListenDatabaseURL != c.DatabaseURL {
		t.Fatalf("without a direct URL nothing changes: %+v", c)
	}

	t.Setenv("DIRECT_DATABASE_URL", "postgres://u:p@db:5432/db?sslmode=require")
	c := Load()
	if c.DatabaseURL != "postgres://u:p@pool:6432/db?sslmode=require&default_query_exec_mode=cache_describe" {
		t.Fatalf("pooled URL: %s", c.DatabaseURL)
	}
	if c.ListenDatabaseURL != "postgres://u:p@db:5432/db?sslmode=require" {
		t.Fatalf("direct URL: %s", c.ListenDatabaseURL)
	}

	// the older variable name still works, and an explicit mode is kept
	t.Setenv("DIRECT_DATABASE_URL", "")
	t.Setenv("LISTEN_DATABASE_URL", "postgres://u:p@db:5432/db")
	t.Setenv("DATABASE_URL", "postgres://u:p@pool:6432/db?default_query_exec_mode=exec")
	if c := Load(); c.DatabaseURL != "postgres://u:p@pool:6432/db?default_query_exec_mode=exec" || c.ListenDatabaseURL != "postgres://u:p@db:5432/db" {
		t.Fatalf("legacy name / explicit mode: %+v", c)
	}
	if got := PoolerSafe("postgres://u:p@pool/db"); got != "postgres://u:p@pool/db?default_query_exec_mode=cache_describe" {
		t.Fatalf("no query string: %s", got)
	}
}

// review 58fcf7d M42: every setting the servers read from the environment
// is passed on by docker-compose.yml, or a line in .env does nothing.
func TestComposePassesConfig(t *testing.T) {
	src, err := os.ReadFile("config.go")
	if err != nil {
		t.Fatal(err)
	}
	compose, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	// the container sets these itself, or they are for one machine
	inside := map[string]bool{"ADDR": true, "EMBED_WORKER": true, "STATIC_DIR": true}
	names := regexp.MustCompile(`env(?:Bool)?\("([A-Z0-9_]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(names) < 50 {
		t.Fatalf("read %d names from config.go", len(names))
	}
	for _, m := range names {
		if inside[m[1]] {
			continue
		}
		if !regexp.MustCompile(`(?m)^      ` + m[1] + `: \$\{` + m[1] + `:-`).Match(compose) {
			t.Errorf("docker-compose.yml does not pass %s on", m[1])
		}
	}
}

// L61: a DATABASE_URL in the keyword form stays one pgx can read, with the
// mode a pooler needs; the URL form too.
func TestReviewPoolerSafeKeywordForm(t *testing.T) {
	for _, in := range []string{
		"host=pool port=6432 user=u password=p dbname=db sslmode=disable",
		"host=pool dbname=db ",
		"postgres://u:p@pool:6432/db?sslmode=disable",
		"postgresql://u:p@pool/db",
	} {
		cfg, err := pgx.ParseConfig(PoolerSafe(in))
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if cfg.Host != "pool" || cfg.Database != "db" || cfg.DefaultQueryExecMode != pgx.QueryExecModeCacheDescribe {
			t.Fatalf("%q: %s %s %v", in, cfg.Host, cfg.Database, cfg.DefaultQueryExecMode)
		}
	}
}
