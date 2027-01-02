package app

import (
	"context"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/media"
)

// NewFromConfig wires an App the same way for api and worker: the keys saved
// in the back office over the ones in the environment. Saved keys that do
// not work together are set aside with a warning rather than keeping the
// server down, so that they can be corrected in the back office.
func NewFromConfig(pool *pgxpool.Pool, cfg config.Config) (*App, error) {
	a := New(pool, cfg.AppSecret)
	a.OTPDevEcho = cfg.OTPDevEcho
	a.OpenSandbox = cfg.OpenSandbox
	a.PublicBaseURL = cfg.PublicBaseURL
	a.SiteURL = strings.TrimRight(cfg.SiteURL, "/")
	a.SEONoIndex = cfg.SEONoIndex
	a.NewsFetchLocal = cfg.NewsFetchLocal
	a.WebhookLocal = cfg.WebhookLocal
	a.TelegramAPI = cfg.TelegramAPI
	if a.NewsFetchLocal {
		log.Print("WARNING: NEWS_FETCH_LOCAL is on: the news's sources may be read from this network. For tests only.")
	}
	SetThemeDev(cfg.ThemeDev)
	if cfg.ThemeDev {
		log.Print("WARNING: THEME_DEV is on: templates still being made are offered to every store. For tests only.")
	}
	a.base = cfg
	a.media = media.For(strings.TrimSpace(cfg.MediaURL))
	if err := a.startVault(context.Background(), cfg); err != nil {
		return nil, err
	}
	// the templates this build carries (docs/STORE_THEME_DESIGN.md §11)
	if err := a.SyncThemes(context.Background()); err != nil {
		log.Printf("WARNING: store templates: this build's were not recorded, only classic is open: %v", err)
	}
	if err := a.LoadThemePresets(context.Background()); err != nil {
		log.Printf("WARNING: store templates: the platform's colour schemes were not read: %v", err)
	}
	if err := a.migrateRelaySettings(context.Background()); err != nil {
		log.Printf("WARNING: relay pool: the relay set up on the keys page was not moved to the pool: %v", err)
	}
	err := a.ReloadSettings(context.Background())
	if err == nil {
		return a, nil
	}
	in, envErr := buildIntegrations(cfg, nil, a.relayRT)
	if envErr != nil {
		return nil, envErr
	}
	log.Printf("WARNING: settings: keys saved in the back office are not in use: %v", err)
	a.install(in, "")
	return a, nil
}
