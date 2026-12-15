// Command admin creates the platform administrator, or resets its password.
// The platform administrator signs in at /admin/login and creates merchants.
//
//	ADMIN_USERNAME=admin ADMIN_PASSWORD='a long password' admin
//
// "admin vapid" prints a new key pair for web push instead.
//
// "admin two-step-off <username>" turns off two-step sign-in for a platform
// account whose phone and backup codes were both lost; it sets it up again at
// its next sign-in (docs/SECURITY_DESIGN.md SEC-6).
//
// "admin buckets" makes the two buckets of a self-hosted object store (MinIO)
// from S3_ENDPOINT, S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY, S3_BUCKET_PUBLIC,
// S3_BUCKET_PRIVATE and CDN_BASE_URL, the public one readable by anyone. At
// Cloudflare R2 and the like the buckets are made in the provider's dashboard.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/storage"
)

const usage = `usage:
  ADMIN_PASSWORD='a long password' admin   create the platform administrator or reset its password (ADMIN_USERNAME, default admin)
  admin vapid                              print a new key pair for web push
  admin two-step-off <username>            turn off two-step sign-in of a platform account
  admin buckets                            make the two buckets of a self-hosted object store`

// command reads the arguments: "" is the administrator's password, the rest
// are the subcommands by name. A name it does not know, a subcommand with
// too few or too many words is an error and nothing is done: a mistyped
// "admin vapi" or "admin two-step-off" without the name must not go on to
// reset the administrator's password (review 5b80f72 B33-9).
func command(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	want, ok := map[string]int{"vapid": 1, "buckets": 1, "two-step-off": 2}[args[0]]
	if !ok {
		return "", fmt.Errorf("unknown command %q", args[0])
	}
	if len(args) != want {
		if args[0] == "two-step-off" {
			return "", fmt.Errorf("two-step-off takes one username")
		}
		return "", fmt.Errorf("%s takes nothing after it", args[0])
	}
	return args[0], nil
}

func main() {
	cmd, err := command(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "admin: %v\n%s\n", err, usage)
		os.Exit(2)
	}
	if cmd == "vapid" {
		private, public, err := app.NewVAPIDKeys()
		if err != nil {
			log.Fatalf("vapid: %v", err)
		}
		fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", public, private)
		return
	}
	if cmd == "buckets" {
		c := config.Load()
		s, err := storage.NewS3(storage.Config{Provider: c.S3Provider, Endpoint: c.S3Endpoint, Region: c.S3Region, AccessKeyID: c.S3AccessKeyID,
			SecretKey: c.S3SecretAccessKey, PublicBucket: c.S3BucketPublic, PrivateBucket: c.S3BucketPrivate, CDNBase: c.CDNBaseURL})
		if err != nil {
			log.Fatalf("buckets: %v", err)
		}
		if err := s.CreateBuckets(context.Background(), true); err != nil {
			log.Fatalf("buckets: %v", err)
		}
		fmt.Printf("buckets %s and %s are ready\n", c.S3BucketPublic, c.S3BucketPrivate)
		return
	}
	if cmd == "two-step-off" {
		cfg := config.Load()
		ctx := context.Background()
		pool, err := db.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("database: %v", err)
		}
		defer pool.Close()
		if err := app.New(pool, cfg.AppSecret).TwoStepOffByName(ctx, os.Args[2]); err != nil {
			log.Fatalf("two-step: %v", err)
		}
		log.Printf("two-step sign-in of %q is off; it is set up again at the next sign-in", os.Args[2])
		return
	}
	username, password := os.Getenv("ADMIN_USERNAME"), os.Getenv("ADMIN_PASSWORD")
	if username == "" {
		username = "admin"
	}
	if len(password) < 10 {
		log.Fatal("set ADMIN_PASSWORD to a password of at least 10 characters")
	}
	cfg := config.Load()
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()
	if err := app.New(pool, cfg.AppSecret).EnsurePlatformAdmin(ctx, username, password); err != nil {
		log.Fatalf("admin: %v", err)
	}
	log.Printf("platform administrator %q is ready", username)
}
