// Command admin creates the platform administrator, or resets its password.
// The platform administrator signs in at /admin/login and creates merchants.
//
//	ADMIN_USERNAME=admin ADMIN_PASSWORD='a long password' admin
//
// "admin vapid" prints a new key pair for web push instead.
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

func main() {
	if len(os.Args) > 1 && os.Args[1] == "vapid" {
		private, public, err := app.NewVAPIDKeys()
		if err != nil {
			log.Fatalf("vapid: %v", err)
		}
		fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", public, private)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "buckets" {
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
