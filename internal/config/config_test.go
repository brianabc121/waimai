package config

import (
	"os"
	"regexp"
	"strings"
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
	// the container sets these itself, or they are for one machine, or for
	// the tests alone (TELEGRAM_API: a stand-in for Telegram)
	inside := map[string]bool{"ADDR": true, "EMBED_WORKER": true, "STATIC_DIR": true, "TELEGRAM_API": true}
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
	// Unset, the setting falls back to config.go's default (secure on an
	// https site), not to a false of compose's own (review 5b80f72 B33-11).
	if !regexp.MustCompile(`(?m)^      COOKIE_SECURE: \$\{COOKIE_SECURE:-\}$`).Match(compose) {
		t.Error("docker-compose.yml gives COOKIE_SECURE a default of its own")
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

// docs/SECURITY_DESIGN.md Q16: a real site refuses to start with a guessable
// secret, the tests' switches, an unchecked database or plain-text addresses.
func TestProductionProblems(t *testing.T) {
	good := Config{
		PublicBaseURL: "https://order.example.com", AppSecret: "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		DataKey:      "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
		CookieSecure: true, DatabaseURL: "postgres://waimai:pw@postgres:5432/waimai?sslmode=disable",
		ListenDatabaseURL: "postgres://waimai:pw@postgres:5432/waimai", MigrateDatabaseURL: "host=/var/run/postgresql dbname=waimai",
		SMSWebhookURL: "https://sms.example.com/send", LiveKitURL: "wss://order.example.com", S3Endpoint: "http://minio:9000",
		GoogleMapsKey: "AIzaSyExample", AIRelayBaseURL: "http://10.0.0.5:3000", MediaURL: "http://media:8090",
	}
	if p := good.ProductionProblems(); len(p) != 0 {
		t.Fatalf("a sound setup: %v", p)
	}
	for name, bad := range map[string]func(c *Config){
		"default secret":       func(c *Config) { c.AppSecret = DevSecret },
		"template secret":      func(c *Config) { c.AppSecret = "CHANGE" + strings.Repeat("x", 40) },
		"short secret":         func(c *Config) { c.AppSecret = "0123456789abcdef" },
		"no data key":          func(c *Config) { c.DataKey = "" },
		"template data key":    func(c *Config) { c.DataKey = "CHANGE" },
		"data key is secret":   func(c *Config) { c.DataKey = c.AppSecret },
		"old data key same":    func(c *Config) { c.DataKeyOld = c.DataKey },
		"cookies":              func(c *Config) { c.CookieSecure = false },
		"no media container":   func(c *Config) { c.MediaURL = "" },
		"media not an address": func(c *Config) { c.MediaURL = "media:8090" },
		"codes echoed":         func(c *Config) { c.OTPDevEcho = true },
		"news from inside":     func(c *Config) { c.NewsFetchLocal = true },
		"AIs from inside":      func(c *Config) { c.GeoTrustLocal = true },
		"webhooks inside":      func(c *Config) { c.WebhookLocal = true },
		"telegram elsewhere":   func(c *Config) { c.TelegramAPI = "http://127.0.0.1:8099" },
		"templates being made": func(c *Config) { c.ThemeDev = true },
		"stub maps":            func(c *Config) { c.GoogleMapsKey = "stub" },
		"stub 17track":         func(c *Config) { c.Track17Key = "stub" },
		"stub vision":          func(c *Config) { c.MenuVisionModel = "stub" },
		"stub helper":          func(c *Config) { c.HelperModel = "stub" },
		"database require":     func(c *Config) { c.DatabaseURL = "postgres://u:p@db.example.com:5432/w?sslmode=require" },
		"database prefer":      func(c *Config) { c.ListenDatabaseURL = "postgres://u:p@db.example.com:5432/w" },
		"plain sms webhook":    func(c *Config) { c.SMSWebhookURL = "http://sms.example.com/send" },
		"plain relay":          func(c *Config) { c.AIRelayBaseURL = "http://relay.example.com" },
		"plain calls":          func(c *Config) { c.LiveKitURL = "ws://call.example.com" },
		"plain wallet alert":   func(c *Config) { c.WalletAlertWebhook = "http://hooks.example.com/x" },
	} {
		c := good
		bad(&c)
		if p := c.ProductionProblems(); len(p) != 1 {
			t.Errorf("%s: %v", name, p)
		}
	}
	// the storage endpoint as storage reads it: an R2 account id or a host
	// with no scheme is https (review 5b80f72 B33-3)
	for _, end := range []string{"0123456789abcdef0123456789abcdef", "s3.amazonaws.com", "https://s3.amazonaws.com"} {
		c := good
		c.S3Endpoint = end
		if p := c.ProductionProblems(); len(p) != 0 {
			t.Errorf("S3_ENDPOINT=%s: %v", end, p)
		}
	}
	c := good
	c.S3Endpoint = "http://s3.example.com"
	if p := c.ProductionProblems(); len(p) != 1 {
		t.Errorf("a plain storage address outside: %v", p)
	}
	// a database elsewhere that checks the certificate is fine
	c = good
	c.DatabaseURL = "postgres://u:p@db.example.com:5432/w?sslmode=verify-full"
	if p := c.ProductionProblems(); len(p) != 0 {
		t.Fatalf("verify-full: %v", p)
	}
	// the open API's sandbox (docs/OPEN_API_DESIGN.md §10): codes on the
	// page and the fake maps are what it is, out of search engines it must be
	c = good
	c.OpenSandbox, c.OTPDevEcho, c.GoogleMapsKey, c.MenuVisionModel, c.SEONoIndex = true, true, "stub", "stub", "true"
	if p := c.ProductionProblems(); len(p) != 0 {
		t.Fatalf("a sandbox: %v", p)
	}
	c.SEONoIndex = ""
	if p := c.ProductionProblems(); len(p) != 1 || !strings.Contains(p[0], "SEO_NOINDEX") {
		t.Fatalf("a sandbox search engines may list: %v", p)
	}
	c.SEONoIndex, c.WebhookLocal = "true", true
	if p := c.ProductionProblems(); len(p) != 1 || !strings.Contains(p[0], "WEBHOOK_LOCAL") {
		t.Fatalf("a sandbox's webhooks still stay outside: %v", p)
	}
	t.Setenv("OPEN_SANDBOX_URL", " https://sandbox.order.example.com/ ")
	if u := Load().OpenSandboxURL; u != "https://sandbox.order.example.com" {
		t.Fatalf("OPEN_SANDBOX_URL: %q", u)
	}
	// tests and demos are not checked
	for _, base := range []string{"", "http://order.example.com", "https://localhost:8443"} {
		c := good
		c.PublicBaseURL, c.AppSecret, c.OTPDevEcho = base, DevSecret, true
		if p := c.ProductionProblems(); p != nil {
			t.Errorf("%q is not a real site: %v", base, p)
		}
	}
	// an https address turns secure cookies on by itself
	t.Setenv("PUBLIC_BASE_URL", "https://order.example.com")
	t.Setenv("COOKIE_SECURE", "")
	if !Load().CookieSecure {
		t.Fatal("cookies are secure on an https site")
	}
	t.Setenv("PUBLIC_BASE_URL", "http://localhost:8000")
	if Load().CookieSecure {
		t.Fatal("not on http")
	}
}

// DB_MAX_CONNS: each process's connections (docs/DEPLOY.md §10.5); 0, the
// default of the pool, when it is empty or not a number above zero.
func TestDBMaxConns(t *testing.T) {
	for in, want := range map[string]int{"": 0, "abc": 0, "-3": 0, "0": 0, " 12 ": 12, "20": 20, "1000": 1000, "3000000000": 1000, "99999999999999999999": 1000,
		"-99999999999999999999": 0} {
		if got := dbMaxConns(in); got != want {
			t.Errorf("DB_MAX_CONNS=%q: %d, want %d", in, got, want)
		}
	}
	t.Setenv("DB_MAX_CONNS", "15")
	if c := Load(); c.DBMaxConns != 15 {
		t.Fatalf("loaded %d", c.DBMaxConns)
	}
}
