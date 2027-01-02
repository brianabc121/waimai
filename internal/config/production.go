package config

import (
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/brianabc121/waimai/internal/safeurl"
	"github.com/brianabc121/waimai/internal/storage"
)

// DevSecret is APP_SECRET when none is set: everybody can read it here.
const DevSecret = "dev-secret-change-me"

// Production reports whether this is a real site: PUBLIC_BASE_URL is an
// https address on the internet. Test and demo setups (no address, http,
// localhost) are not.
func (c Config) Production() bool {
	u, err := url.Parse(strings.TrimSpace(c.PublicBaseURL))
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && !safeurl.Local(u.Hostname())
}

// ProductionProblems lists what a real site must not run with
// (docs/SECURITY_DESIGN.md Q16, SEC-3, SEC-10, SEC-13, SEC-15, SEC-16): a
// guessable APP_SECRET or DATA_KEY, the tests' switches, a database reached over the
// internet without checking its certificate, plain-text addresses for
// webhooks, relays, calls and the object store. api and worker refuse to
// start with any of them. Nil when this is not Production.
func (c Config) ProductionProblems() []string {
	if !c.Production() {
		return nil
	}
	var out []string
	if weakSecret(c.AppSecret) {
		out = append(out, "APP_SECRET must be at least 32 random characters (openssl rand -hex 32), not the default or the template's placeholder")
	}
	switch dk := strings.TrimSpace(c.DataKey); {
	case weakSecret(dk):
		out = append(out, "DATA_KEY must be at least 32 random characters (openssl rand -hex 32), not the template's placeholder")
	case dk == strings.TrimSpace(c.AppSecret):
		out = append(out, "DATA_KEY must not be APP_SECRET: the key of the stored data is kept apart")
	case strings.TrimSpace(c.DataKeyOld) == dk:
		out = append(out, "DATA_KEY_OLD is the same as DATA_KEY: leave it empty unless DATA_KEY is being changed")
	}
	if !c.CookieSecure {
		out = append(out, "COOKIE_SECURE must not be false on an https site")
	}
	if u, err := url.Parse(strings.TrimSpace(c.MediaURL)); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		out = append(out, "MEDIA_URL must name the media container (http://media:8090): ffmpeg and the uploaded spreadsheets stay out of the process that has the keys")
	}
	// The open API's sandbox (docs/OPEN_API_DESIGN.md §10) is made up and
	// rebuilt every week: anyone signs up there with the code shown on the
	// page and the maps are the tests' fake; it must stay out of search
	// engines.
	if c.OTPDevEcho && !c.OpenSandbox {
		out = append(out, "OTP_DEV_ECHO=true returns the sign-in codes in the answers: tests only (and the open API's sandbox, OPEN_SANDBOX=true)")
	}
	if c.OpenSandbox && strings.TrimSpace(strings.ToLower(c.SEONoIndex)) != "true" {
		out = append(out, "SEO_NOINDEX must be true on the open API's sandbox (OPEN_SANDBOX=true): its made-up stores stay out of search engines")
	}
	if c.NewsFetchLocal {
		out = append(out, "NEWS_FETCH_LOCAL=true lets the news reader fetch from this server's own network: tests only")
	}
	if c.WebhookLocal {
		out = append(out, "WEBHOOK_LOCAL=true lets webhooks go to this server's own network: tests only")
	}
	if c.TelegramAPI != "" {
		out = append(out, "TELEGRAM_API sends the Telegram bots' requests, with their keys, somewhere else than Telegram: tests only")
	}
	if c.ThemeDev {
		out = append(out, "THEME_DEV=true offers templates still being made to every store: tests only")
	}
	if c.GeoTrustLocal {
		out = append(out, "GEO_TRUST_LOCAL=true counts this machine's requests as the AIs' reads: tests only")
	}
	for _, s := range []struct{ key, v string }{
		{"GOOGLE_MAPS_API_KEY", c.GoogleMapsKey}, {"GOOGLE_ROUTES_API_KEY", c.GoogleRoutesKey},
		{"MENU_VISION_MODEL", c.MenuVisionModel}, {"TRACK17_KEY", c.Track17Key},
		{"ASSISTANT_MODEL", c.AssistantModel}, {"TRANSLATE_PROVIDER", c.TranslateProvider},
		{"FX_SOURCE", c.FXSource}, {"HELPER_MODEL", c.HelperModel},
	} {
		if strings.EqualFold(strings.TrimSpace(s.v), "stub") && !c.OpenSandbox {
			out = append(out, s.key+"=stub is the tests' fake service")
		}
	}
	for _, d := range []struct{ key, v string }{
		{"DATABASE_URL", c.DatabaseURL}, {"DIRECT_DATABASE_URL", c.ListenDatabaseURL}, {"MIGRATE_DATABASE_URL", c.MigrateDatabaseURL},
	} {
		if p := dbProblem(d.v); p != "" {
			out = append(out, d.key+" "+p)
		}
	}
	for _, w := range []struct{ key, v, secure, plain string }{
		{"SMS_WEBHOOK_URL", c.SMSWebhookURL, "https", "http"},
		{"AI_ALERT_WEBHOOK", c.AIAlertWebhook, "https", "http"},
		{"WALLET_ALERT_WEBHOOK", c.WalletAlertWebhook, "https", "http"},
		{"FX_ALERT_WEBHOOK", c.FXAlertWebhook, "https", "http"},
		{"FX_SOURCE_URL", c.FXSourceURL, "https", "http"},
		{"AI_RELAY_BASE_URL", c.AIRelayBaseURL, "https", "http"},
		// as storage reads it: an R2 account id or a bare host name is an
		// https address (review 5b80f72 B33-3)
		{"S3_ENDPOINT", storage.Config{Provider: c.S3Provider, Endpoint: c.S3Endpoint}.Normalize().Endpoint, "https", "http"},
		{"CDN_BASE_URL", c.CDNBaseURL, "https", "http"},
		{"LIVEKIT_URL", c.LiveKitURL, "wss", "ws"},
	} {
		if strings.TrimSpace(w.v) == "" {
			continue
		}
		if err := safeurl.Check(w.v, w.secure, w.plain); err != nil {
			out = append(out, w.key+" "+err.Error())
		}
	}
	return out
}

// weakSecret: shorter than 32 bytes, the default, or a placeholder left in.
func weakSecret(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	if len(l) < 32 || l == DevSecret {
		return true
	}
	for _, p := range []string{"change", "example", "secret-here", "placeholder", "xxxxxxxx"} {
		if strings.Contains(l, p) {
			return true
		}
	}
	return false
}

// dbProblem: a database on this machine or the Docker network may go
// without TLS; one elsewhere must check the server's certificate and name
// (sslmode=verify-full with the provider's CA, docs/DEPLOY.md §10), or a
// forged server on the way could read everything (SEC-10).
func dbProblem(dsn string) string {
	if strings.TrimSpace(dsn) == "" {
		return ""
	}
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return "cannot be read: " + err.Error()
	}
	all := append([]*pgconn.FallbackConfig{{Host: cfg.Host, Port: cfg.Port, TLSConfig: cfg.TLSConfig}}, cfg.Fallbacks...)
	for _, f := range all {
		if strings.HasPrefix(f.Host, "/") || safeurl.Local(f.Host) {
			continue
		}
		if f.TLSConfig == nil || f.TLSConfig.InsecureSkipVerify || f.TLSConfig.ServerName == "" {
			return "reaches " + f.Host + " without checking its certificate: use sslmode=verify-full and sslrootcert=<the provider's CA>"
		}
	}
	return ""
}
