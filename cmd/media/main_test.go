package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// notKeys are variables whose name sounds like a key and that hold none: the
// halves of a pair that every browser is given, how many tokens the
// assistant may use, and the tests' switch that lets webhooks go to this
// machine.
var notKeys = []string{"VAPID_PUBLIC_KEY", "TURNSTILE_SITE_KEY", "ASSISTANT_DAILY_TOKENS", "ASSISTANT_MONTHLY_TOKENS", "WEBHOOK_LOCAL"}

// Review 5b80f72 B33-15: the list of what must not be in the media container
// names every variable of this system that holds a key. The sources are read
// for the names; one that sounds like a key and is not on the list fails here,
// so a key added later is added to the list too.
func TestKeysNameEveryKeyTheSystemReads(t *testing.T) {
	read := regexp.MustCompile(`(?:Getenv|LookupEnv|env|envBool|envInt|envDur|envFloat)\("([A-Z][A-Z0-9_]+)"`)
	// SMTP: a mail server's address carries its password (review 21f1e0c B33-4)
	sounds := regexp.MustCompile(`SECRET|PASSWORD|TOKEN|KEY|DATABASE_URL|ACCOUNT|AUTH|WEBHOOK|SMTP`)
	seen := map[string]bool{}
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range read.FindAllStringSubmatch(string(b), -1) {
				seen[m[1]] = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !seen["DATABASE_URL"] || !seen["TWILIO_AUTH_TOKEN"] || len(seen) < 60 {
		t.Fatalf("the sources were not read: %d names", len(seen))
	}
	for name := range seen {
		if sounds.MatchString(name) && !slices.Contains(keys, name) && !slices.Contains(notKeys, name) {
			t.Errorf("%s holds a key and is not in the list of what the media container must not have", name)
		}
	}
	for _, k := range keys {
		// the tests' own are read by the tests
		if !seen[k] && !strings.HasPrefix(k, "TEST_") {
			t.Errorf("%s is on the list and nothing reads it any more", k)
		}
	}
}

func TestKeyIn(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want string
	}{
		{[]string{"PATH=/usr/bin", "ADDR=:8090", "HOME=/", "HOSTNAME=media"}, ""},
		// compose writes the name with nothing after it for what was left out
		{[]string{"PATH=/usr/bin", "TWILIO_AUTH_TOKEN=", "DATABASE_URL="}, ""},
		{[]string{"PATH=/usr/bin", "TWILIO_AUTH_TOKEN=abc"}, "TWILIO_AUTH_TOKEN"},
		{[]string{"LIVEKIT_API_SECRET=x"}, "LIVEKIT_API_SECRET"},
		{[]string{"LISTEN_DATABASE_URL=postgres://x"}, "LISTEN_DATABASE_URL"},
		// review 21f1e0c B33-4: the mail server's address, and any other program's
		{[]string{"PATH=/usr/bin", "MAIL_SMTP_URL=smtp://user:password@host:587"}, "MAIL_SMTP_URL"},
		{[]string{"MAIL_SMTP_URL="}, ""},
		{[]string{"RELAY_SMTP_ADDR=smtp://u:p@h"}, "RELAY_SMTP_ADDR"},
		{[]string{"FCM_SERVICE_ACCOUNT={}"}, "FCM_SERVICE_ACCOUNT"},
		{[]string{"SMS_WEBHOOK_AUTH=Bearer x"}, "SMS_WEBHOOK_AUTH"},
		{[]string{"GOOGLE_INDEXING_ACCOUNT={}"}, "GOOGLE_INDEXING_ACCOUNT"},
		{[]string{"TRACK17_KEY=x"}, "TRACK17_KEY"},
		// another program's key
		{[]string{"AWS_SECRET_ACCESS_KEY=x"}, "AWS_SECRET_ACCESS_KEY"},
		{[]string{"github_token=x"}, "github_token"},
		{[]string{"PGPASSWORD=x"}, "PGPASSWORD"},
		// what every browser gets is no key
		{[]string{"VAPID_PUBLIC_KEY=x", "TURNSTILE_SITE_KEY=y", "S3_BUCKET_PUBLIC=z"}, ""},
	} {
		if got := keyIn(c.env); got != c.want {
			t.Errorf("keyIn(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}
