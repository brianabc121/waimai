// Command api serves the JSON API and SSE.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/httpapi"
)

func main() {
	cfg := config.Load()
	refuseUnsafe(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.ConnectAPI(ctx, cfg.DatabaseURL, cfg.DBMaxConns, db.APILimit, cfg.Pooled)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	a, err := app.NewFromConfig(pool, cfg)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if cfg.OpenSandbox {
		log.Print("open API sandbox: keys are hm_test_ (docs/OPEN_API_DESIGN.md §10)")
	}
	if cfg.OTPDevEcho {
		log.Print("WARNING: OTP_DEV_ECHO is on; verification codes are returned in API responses. Never use in production.")
	}
	if cfg.AppSecret == config.DevSecret {
		log.Print("WARNING: APP_SECRET is the development default.")
	}

	a.KeepPlaza(httpapi.KeepsPages(cfg))
	go a.WatchSettings(ctx, log.Printf)

	hub := httpapi.NewHub()
	go hub.Listen(ctx, cfg.ListenDatabaseURL)
	workerDone := make(chan struct{})
	if cfg.EmbedWorker {
		go func() {
			defer close(workerDone)
			// its jobs take as long as they take, as in a process of their own
			a.RunWorker(db.WithLimit(ctx, 0), log.Printf, true)
		}()
	} else {
		close(workerDone)
	}

	server := httpapi.NewServer(a, cfg, hub)
	server.Metrics = a.NewMetrics(log.Printf)
	server.Metrics.Hints = hub.Came
	server.Geo = a.NewGeoTally(log.Printf)
	if cfg.GeoTrustLocal {
		server.Geo.TrustLocal()
	}
	go server.KeepPresent(ctx)
	// What is counted in memory is written as long as requests are answered,
	// and the last of it once those at work are done: not as the stop comes,
	// 25 seconds of them before the end (review 1184f67 B59-6).
	counting, stopCounting := context.WithCancel(context.WithoutCancel(ctx))
	defer stopCounting()
	metricsDone := make(chan struct{})
	go func() {
		defer close(metricsDone)
		geoDone := make(chan struct{})
		go func() {
			defer close(geoDone)
			server.Geo.Run(counting)
		}()
		// the open API's counts and request log (docs/OPEN_API_DESIGN.md §9.4)
		openDone := make(chan struct{})
		go func() {
			defer close(openDone)
			server.OpenStats.Run(counting)
		}()
		// the merchants' webhooks (§6.8): every API server sends a share
		hookDone := make(chan struct{})
		go func() {
			defer close(hookDone)
			server.Webhooks.Run(ctx)
		}()
		// the store templates' counts (docs/STORE_THEME_DESIGN.md §9)
		themeDone := make(chan struct{})
		go func() {
			defer close(themeDone)
			server.ThemeStats.Run(counting)
		}()
		// how often entries and jobs were opened (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP19)
		viewsDone := make(chan struct{})
		go func() {
			defer close(viewsDone)
			a.RunViews(counting, log.Printf)
		}()
		// who reads the plaza's pages more often than the limit (SP15)
		browseDone := make(chan struct{})
		go func() {
			defer close(browseDone)
			server.RunBrowse(counting)
		}()
		server.Metrics.Run(counting)
		<-geoDone
		<-openDone
		<-hookDone
		<-themeDone
		<-viewsDone
		<-browseDone
	}()

	srv := &http.Server{Addr: cfg.Addr, Handler: server.Router(), ReadHeaderTimeout: 10 * time.Second}
	// open SSE streams end at once and their clients reconnect
	srv.RegisterOnShutdown(hub.Close)
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		// Stop taking requests and let those at work finish (a checkout
		// halfway) before the database pool closes (review 58fcf7d M38).
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	log.Printf("api listening on %s", cfg.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	// ListenAndServe returns as soon as the shutdown starts: wait for it
	<-shutdownDone
	stopCounting()
	// let the embedded worker sign off and the last counts be written before the pool closes
	<-workerDone
	<-metricsDone
}

// shutdownWait is how long the requests at work have to finish: within the
// grace docker gives (stop_grace_period in docker-compose.yml).
const shutdownWait = 25 * time.Second

// refuseUnsafe stops a real site (PUBLIC_BASE_URL https) that runs with a
// guessable secret, the tests' switches, an unchecked database or plain-text
// addresses, and says which (docs/SECURITY_DESIGN.md Q16).
func refuseUnsafe(cfg config.Config) {
	problems := cfg.ProductionProblems()
	if len(problems) == 0 {
		return
	}
	for _, p := range problems {
		log.Printf("REFUSED: %s", p)
	}
	log.Fatalf("not starting: %d setting(s) above are unsafe for %s (docs/DEPLOY.md §3)", len(problems), cfg.PublicBaseURL)
}
