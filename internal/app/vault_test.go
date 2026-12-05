package app_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// docs/SECURITY_DESIGN.md §6.2.3: sealed values open only where they were
// sealed, with the master key; a changed DATA_KEY wraps the data keys again;
// a month's key destroyed leaves its month unreadable.
func TestVault(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := testApp
	plain := []byte("我家门牌是 12 号，电话 0917")
	sealed, err := a.Seal(ctx, "settings", "t.col:1", plain)
	noErr(t, err)
	if bytes.Contains(sealed, []byte("门牌")) || app.SealedKey(sealed) == 0 {
		t.Fatalf("sealed: %x", sealed)
	}
	got, err := a.Open(ctx, "t.col:1", sealed)
	noErr(t, err)
	if !bytes.Equal(got, plain) {
		t.Fatalf("opened %q", got)
	}
	// moved to another row, or changed, it does not open
	if _, err := a.Open(ctx, "t.col:2", sealed); err == nil {
		t.Fatal("opened under another row")
	}
	bad := bytes.Clone(sealed)
	bad[len(bad)-1] ^= 1
	if _, err := a.Open(ctx, "t.col:1", bad); err == nil {
		t.Fatal("a changed value opened")
	}
	// another server with the same key reads it
	other := app.New(a.DB, "test-secret")
	if got, err := other.Open(ctx, "t.col:1", sealed); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("another server: %q %v", got, err)
	}
	// another DATA_KEY does not
	stranger := app.New(a.DB, "test-secret")
	stranger.UseDataKey(strings.Repeat("7", 64), "")
	if _, err := stranger.Open(ctx, "t.col:1", sealed); err == nil {
		t.Fatal("another DATA_KEY opened it")
	}
}

// Changing DATA_KEY: with the old one in DATA_KEY_OLD the server wraps the
// data keys again at start; then the old one alone opens nothing. A real
// site with a DATA_KEY that opens none of the keys does not start.
func TestVaultChangeMasterKey(t *testing.T) {
	need(t)
	ctx := context.Background()
	// a database of its own keys: the other tests' keep the test key
	undo := app.VaultPurpose("t_change", false, 0)
	defer undo()
	oldKey, newKey := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	before := app.New(testApp.DB, "test-secret")
	before.UseDataKey(oldKey, "")
	sealed, err := before.Seal(ctx, "t_change", "t.x:1", []byte("hello"))
	noErr(t, err)
	defer testApp.DB.Exec(ctx, `DELETE FROM data_keys WHERE purpose='t_change'`)

	// started with the new key and without the old one: a demo starts and
	// says so, a real site refuses
	cfg := config.Config{AppSecret: "test-secret", DataKey: newKey}
	lost := app.New(testApp.DB, "test-secret")
	noErr(t, lost.StartVault(ctx, cfg))
	if _, err := lost.Open(ctx, "t.x:1", sealed); err == nil {
		t.Fatal("the new key opened a value of the old one's")
	}
	real := cfg
	real.PublicBaseURL = "https://order.example.com"
	if err := app.New(testApp.DB, "test-secret").StartVault(ctx, real); err == nil || !strings.Contains(err.Error(), "REFUSED") {
		t.Fatalf("a real site with a wrong DATA_KEY: %v", err)
	}

	// with the old one beside it, the keys are wrapped again
	cfg.DataKeyOld = oldKey
	after := app.New(testApp.DB, "test-secret")
	noErr(t, after.StartVault(ctx, cfg))
	if got, err := after.Open(ctx, "t.x:1", sealed); err != nil || string(got) != "hello" {
		t.Fatalf("after the change: %q %v", got, err)
	}
	// from then on the new key alone opens it, and the old one does not
	alone := app.New(testApp.DB, "test-secret")
	noErr(t, alone.StartVault(ctx, config.Config{AppSecret: "test-secret", DataKey: newKey}))
	if got, err := alone.Open(ctx, "t.x:1", sealed); err != nil || string(got) != "hello" {
		t.Fatalf("the new key alone: %q %v", got, err)
	}
	gone := app.New(testApp.DB, "test-secret")
	gone.UseDataKey(oldKey, "")
	if _, err := gone.Open(ctx, "t.x:1", sealed); err == nil {
		t.Fatal("the old key still opens it")
	}
	// the test keys of the other tests stay readable
	var others int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM data_keys WHERE purpose <> 't_change' AND master_id <> (SELECT master_id FROM data_keys WHERE purpose='settings')`).Scan(&others))
	if others != 0 {
		t.Fatalf("%d other keys were wrapped with another master key", others)
	}
}

// A month's key is destroyed a set number of days after the month ends:
// its data then reads as gone; this month's is not touched.
func TestVaultDestroyMonth(t *testing.T) {
	need(t)
	ctx := context.Background()
	undo := app.VaultPurpose("t_month", true, 30)
	defer undo()
	defer testApp.DB.Exec(ctx, `DELETE FROM data_keys WHERE purpose='t_month'`)
	sealed, err := testApp.Seal(ctx, "t_month", "t.m:1", []byte("this month"))
	noErr(t, err)
	// a key of an old month, as the month before last made it
	old := time.Now().UTC().AddDate(0, -3, 0)
	month := time.Date(old.Year(), old.Month(), 1, 0, 0, 0, 0, time.UTC)
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO data_keys (purpose, month, wrapped, master_id)
		SELECT 't_month', $1, wrapped, master_id FROM data_keys WHERE id=$2 RETURNING id`, month, app.SealedKey(sealed)).Scan(new(int32)))

	n, err := testApp.DestroyDataKeys(ctx, time.Now())
	noErr(t, err)
	var left int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM data_keys WHERE purpose='t_month' AND wrapped IS NOT NULL`).Scan(&left))
	if n < 1 || left != 1 {
		t.Fatalf("destroyed %d, %d keys left", n, left)
	}
	if got, err := testApp.Open(ctx, "t.m:1", sealed); err != nil || string(got) != "this month" {
		t.Fatalf("this month's: %q %v", got, err)
	}
	// a value under the destroyed key reads as gone, on a server that had
	// it in hand too (after a while) and on one that never had
	var destroyed int32
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM data_keys WHERE purpose='t_month' AND wrapped IS NULL`).Scan(&destroyed))
	fresh := app.New(testApp.DB, "test-secret")
	moved := bytes.Clone(sealed)
	moved[1], moved[2], moved[3], moved[4] = byte(destroyed>>24), byte(destroyed>>16), byte(destroyed>>8), byte(destroyed)
	if _, err := fresh.Open(ctx, "t.m:1", moved); !errors.Is(err, app.ErrSealedGone) {
		t.Fatalf("a destroyed key: %v", err)
	}
}

// The keys typed in on the keys page before DATA_KEY are sealed again with
// it at start, and keep working.
func TestVaultResealsSavedKeys(t *testing.T) {
	need(t)
	ctx := context.Background()
	defer testApp.DB.Exec(ctx, `DELETE FROM platform_settings WHERE key='GOOGLE_ROUTES_API_KEY'`)
	noErr(t, testApp.SaveLegacySetting(ctx, "GOOGLE_ROUTES_API_KEY", "AIzaRoutesBefore"))
	var before []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key='GOOGLE_ROUTES_API_KEY'`).Scan(&before))
	a := app.New(testApp.DB, "test-secret")
	noErr(t, a.StartVault(ctx, config.Config{AppSecret: "test-secret"}))
	var after []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key='GOOGLE_ROUTES_API_KEY'`).Scan(&after))
	if bytes.Equal(before, after) || app.SealedKey(after) == 0 {
		t.Fatal("not sealed again")
	}
	v, err := a.AdminSettings(ctx)
	noErr(t, err)
	if s := settingOf(t, v, "GOOGLE_ROUTES_API_KEY"); s.Unreadable || s.Value == "" {
		t.Fatalf("the key after: %+v", s)
	}
}
