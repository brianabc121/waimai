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
// A site where no limit of the platform's fee was ever set gets the limits
// the design suggests with it (docs/PLATFORM_FEE_DESIGN.md §13.5): a merchant
// that owes that much can only look, from the first day. A limit the
// platform has set is never changed here.
//
// On the open API's sandbox (OPEN_SANDBOX=true), which deploy/sandbox-rebuild.sh
// wipes and makes again every week, ADMIN_TWO_STEP_KEY gives the new
// administrator the authenticator key it had: the entry on the phone goes on
// working. Never on a real site, where both steps would be in one file.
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
	"strings"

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

// sandboxKey is the authenticator key the administrator keeps from
// ADMIN_TWO_STEP_KEY, "" for none; an error on a site that is not the
// sandbox, or for what is no authenticator key, before anything is done.
func sandboxKey(cfg config.Config, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", nil
	}
	if !cfg.OpenSandbox {
		return "", fmt.Errorf("ADMIN_TWO_STEP_KEY is for the open API's sandbox (OPEN_SANDBOX=true) only: elsewhere the administrator sets up two-step sign-in at the first sign-in")
	}
	if _, err := app.ParseTOTPSecret(key); err != nil {
		return "", fmt.Errorf("ADMIN_TWO_STEP_KEY: %v", err)
	}
	return key, nil
}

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
	// a space around the name is a slip of the hand: kept in the account, the
	// steps after it did not find it (review d70f746 B33-10)
	username, password := strings.TrimSpace(os.Getenv("ADMIN_USERNAME")), os.Getenv("ADMIN_PASSWORD")
	if username == "" {
		username = "admin"
	}
	if len(password) < 10 {
		log.Fatal("set ADMIN_PASSWORD to a password of at least 10 characters")
	}
	cfg := config.Load()
	twoStep, err := sandboxKey(cfg, os.Getenv("ADMIN_TWO_STEP_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()
	a := app.New(pool, cfg.AppSecret)
	if err := a.EnsurePlatformAdmin(ctx, username, password); err != nil {
		log.Fatalf("admin: %v", err)
	}
	if twoStep != "" {
		// only an account without two steps gets it: a reset of the
		// password keeps the key the administrator has
		a.UseDataKey(cfg.DataKey, cfg.DataKeyOld)
		if err := a.SetTwoStepSecret(ctx, strings.ToLower(username), twoStep); err != nil {
			log.Fatalf("two-step: %v", err)
		}
	}
	log.Printf("platform administrator %q is ready", username)
	if !feeLimitsBegin(cfg) {
		return
	}
	limits, err := a.BeginFeeLimits(ctx, username)
	if err != nil {
		log.Fatalf("fee limits: %v (the administrator is ready; run the command again for the limits)", err)
	}
	if len(limits) > 0 {
		log.Printf("what a merchant may owe of the platform's fee before it can only look, to begin with: %s (平台后台 → 平台服务费 → 费率和上限)",
			feeLimitsText(limits))
	}
}

// feeLimitsBegin: does this site get the fee limits the design suggests when
// its administrator is made (docs/PLATFORM_FEE_DESIGN.md §13.5). Every site
// but the open API's sandbox: the stores there are the demo's, nobody pays
// their fees, and with a limit the developers trying the API would find
// them stopped (402 FEE_LOCKED) within the week.
func feeLimitsBegin(cfg config.Config) bool { return !cfg.OpenSandbox }

// feeLimitsText writes the limits for the log: "MYR 150.00, PHP 2000.00".
func feeLimitsText(limits []app.FeeLimit) string {
	out := make([]string, len(limits))
	for i, l := range limits {
		out[i] = fmt.Sprintf("%s %d.%02d", l.Currency, l.Limit/100, l.Limit%100)
	}
	return strings.Join(out, ", ")
}
