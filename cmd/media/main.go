// Command media does the work on uploaded files that runs other people's
// code on them: ffmpeg on recordings, the reader of .xlsx files
// (docs/SECURITY_DESIGN.md SEC-2, SEC-11, Q18). It runs in its own container
// with no database, no key and no internet; the api and the worker send it
// the files (MEDIA_URL). It reads nothing from the environment but ADDR.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/brianabc121/waimai/internal/media"
)

// keys names what must never be in this container: if one is, the compose
// file passed it the api's environment by mistake, and a bad file that took
// over ffmpeg would find it.
var keys = []string{"DATABASE_URL", "DIRECT_DATABASE_URL", "MIGRATE_DATABASE_URL", "APP_SECRET", "DATA_KEY",
	"DATA_KEY_OLD", "APP_DB_PASSWORD", "S3_SECRET_ACCESS_KEY", "ANTHROPIC_API_KEY", "AI_RELAY_API_KEY"}

func main() {
	for _, k := range keys {
		if os.Getenv(k) != "" {
			log.Fatalf("media: %s is set; this container must have no database and no key (docs/DEPLOY.md)", k)
		}
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8090"
	}
	w := media.Local{}
	srv := &http.Server{Addr: addr, Handler: media.Handler(w), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 2 * time.Minute, WriteTimeout: 4 * time.Minute, MaxHeaderBytes: 1 << 16}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Printf("media listening on %s (ffmpeg: %v)", addr, w.Recordings(ctx))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
