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
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/brianabc121/waimai/internal/media"
)

// keys names what must never be in this container: if one is, the compose
// file passed it the api's environment by mistake, and a bad file that took
// over ffmpeg would find it. It is every variable of this system that holds a
// key, a password or an address with one in it (the test reads the sources
// and fails when a new one is missing here).
var keys = []string{"DATABASE_URL", "DIRECT_DATABASE_URL", "MIGRATE_DATABASE_URL", "LISTEN_DATABASE_URL", "TEST_DATABASE_URL",
	"APP_SECRET", "DATA_KEY", "DATA_KEY_OLD", "APP_DB_PASSWORD", "ADMIN_PASSWORD", "ADMIN_TWO_STEP_KEY",
	"S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "TEST_S3_KEY", "TEST_S3_SECRET", "CF_PURGE_TOKEN",
	"ANTHROPIC_API_KEY", "AI_RELAY_API_KEY", "AI_ALERT_WEBHOOK", "WALLET_ALERT_WEBHOOK",
	"TWILIO_ACCOUNT_SID", "TWILIO_AUTH_TOKEN", "SMS_WEBHOOK_URL", "SMS_WEBHOOK_AUTH",
	"LIVEKIT_API_KEY", "LIVEKIT_API_SECRET", "VAPID_PRIVATE_KEY", "FCM_SERVICE_ACCOUNT", "TURNSTILE_SECRET_KEY",
	"GOOGLE_INDEXING_ACCOUNT", "GOOGLE_MAPS_API_KEY", "GOOGLE_ROUTES_API_KEY", "GOOGLE_TRANSLATE_API_KEY",
	"GOOGLE_VISION_API_KEY", "TRACK17_KEY", "FX_OXR_APP_ID", "FX_ALERT_WEBHOOK",
	// the mail server's address carries its password: smtp://user:password@host
	// (review 21f1e0c B33-4: it was on no list)
	"MAIL_SMTP_URL"}

// keyWords are how a key is named anywhere: a variable of another program
// (a cloud's token, a database's password) has no place here either.
var keyWords = []string{"SECRET", "PASSWORD", "PASSWD", "TOKEN", "PRIVATE_KEY", "API_KEY", "ACCESS_KEY", "CREDENTIAL", "DATABASE_URL", "SMTP"}

// keyIn names the first variable of an environment ("NAME=value" lines) that
// holds a key, "" when there is none. An empty value is no key: compose
// writes NAME= for what the operator left out.
func keyIn(environ []string) string {
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if value == "" {
			continue
		}
		if slices.Contains(keys, name) {
			return name
		}
		up := strings.ToUpper(name)
		for _, w := range keyWords {
			if strings.Contains(up, w) {
				return name
			}
		}
	}
	return ""
}

func main() {
	if k := keyIn(os.Environ()); k != "" {
		log.Fatalf("media: %s is set; this container must have no database and no key (docs/DEPLOY.md). Outside a container start it with a clean environment: env -i PATH=\"$PATH\" ADDR=:8090 media", k)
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
	defer media.OwnWork(ctx)()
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
