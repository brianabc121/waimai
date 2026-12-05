package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The code an authenticator app shows: RFC 6238, appendix B (SHA-1, the
// 20-byte key "12345678901234567890"), the last six digits.
func TestTOTPCodeKnownAnswers(t *testing.T) {
	key := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := app.TOTPCode(key, time.Unix(at, 0)); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
	if _, err := app.ParseTOTPSecret("JBSW Y3DP EHPK 3PXP JBSW Y3DP EHPK 3PXP"); err != nil {
		t.Fatalf("a key as the app shows it: %v", err)
	}
	if _, err := app.ParseTOTPSecret("JBSWY3DP"); err == nil {
		t.Fatal("a key too short")
	}
}

// A store owner turns two steps on and off themselves; a sign-in then asks
// for the code; a code works once; backup codes work once; a ticket takes
// five wrong codes (docs/SECURITY_DESIGN.md SEC-6).
func TestTwoStepSignIn(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	owner := userByLogin(t, s.ownerName)
	if owner.TwoStep {
		t.Fatal("on from the start")
	}
	st, err := a.TwoStep(ctx, owner)
	noErr(t, err)
	if st.On || st.Required {
		t.Fatalf("an owner's state: %+v", st)
	}

	setup := a.NewTwoStep(owner)
	secret, err := app.ParseTOTPSecret(setup.Secret)
	noErr(t, err)
	if setup.URI == "" || setup.DevCode == "" {
		t.Fatalf("the setup: %+v", setup)
	}
	code := app.TOTPCode(secret, time.Now())
	_, err = a.TwoStepOn(ctx, owner, setup.Secret, code, "password9")
	wantCode(t, err, "BAD_PASSWORD")
	_, err = a.TwoStepOn(ctx, owner, setup.Secret, "000000", "password1")
	if code != "000000" {
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	codes, err := a.TwoStepOn(ctx, owner, setup.Secret, code, "password1")
	noErr(t, err)
	if len(codes) != 10 {
		t.Fatalf("backup codes: %v", codes)
	}

	// the password alone signs in no more
	_, _, err = a.Login(ctx, s.ownerName, "password1")
	wantCode(t, err, "SECOND_STEP")
	in, err := a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	if in.Step != "code" || in.Ticket == "" || in.Token != "" || in.Setup != nil {
		t.Fatalf("asks for the code: %+v", in)
	}
	// the code used to turn it on is used up
	_, err = a.SignInCode(ctx, in.Ticket, code)
	wantCode(t, err, "TWO_STEP_INVALID")
	next := app.TOTPCode(secret, time.Now().Add(30*time.Second))
	done, err := a.SignInCode(ctx, in.Ticket, next)
	noErr(t, err)
	if done.Token == "" || done.User.ID != owner.ID || done.Entry != app.EntryOffice || !done.User.TwoStep {
		t.Fatalf("signed in: %+v", done)
	}
	_, err = a.SignInCode(ctx, in.Ticket, next)
	wantCode(t, err, "TWO_STEP_EXPIRED") // a ticket works once

	// a backup code, once
	in, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	_, err = a.SignInCode(ctx, in.Ticket, codes[0])
	noErr(t, err)
	in, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	_, err = a.SignInCode(ctx, in.Ticket, codes[0])
	wantCode(t, err, "TWO_STEP_INVALID")
	// five wrong codes and the ticket is gone
	for range 4 {
		_, err = a.SignInCode(ctx, in.Ticket, "aaaa-aaaa")
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	_, err = a.SignInCode(ctx, in.Ticket, codes[1])
	wantCode(t, err, "TWO_STEP_EXPIRED")
	// the app's sign-in asks the same
	tin, err := a.TokenSignIn(ctx, s.ownerName, "password1")
	noErr(t, err)
	if tin.Step != "code" {
		t.Fatalf("the app's sign-in: %+v", tin)
	}
	_, _, _, err = a.TokenLogin(ctx, s.ownerName, "password1")
	wantCode(t, err, "SECOND_STEP")

	st, err = a.TwoStep(ctx, owner)
	noErr(t, err)
	if !st.On || st.BackupLeft != 9 {
		t.Fatalf("on, one backup code used: %+v", st)
	}
	// new backup codes take the password and a code; the old ones stop
	_, err = a.NewBackupCodes(ctx, owner, codes[1], "password9")
	wantCode(t, err, "BAD_PASSWORD")
	fresh, err := a.NewBackupCodes(ctx, owner, codes[1], "password1")
	noErr(t, err)
	in, err = a.SignInTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	_, err = a.SignInCode(ctx, in.Ticket, codes[2])
	wantCode(t, err, "TWO_STEP_INVALID")
	_, err = a.SignInCode(ctx, in.Ticket, fresh[0])
	noErr(t, err)

	// the owner turns it off with a code; the password alone signs in again
	wantCode(t, a.TwoStepOff(ctx, owner, "nonsense", "password1"), "TWO_STEP_INVALID")
	noErr(t, a.TwoStepOff(ctx, owner, fresh[1], "password1"))
	_, _, err = a.Login(ctx, s.ownerName, "password1")
	noErr(t, err)
	err = a.TwoStepOff(ctx, owner, fresh[2], "password1")
	wantCode(t, err, "TWO_STEP_OFF")
}

// Platform administrators must have two steps: the first sign-in sets them
// up, they cannot turn them off, another administrator resets them.
func TestTwoStepPlatform(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	name := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	in, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "setup" || in.Setup == nil || in.Setup.Secret == "" || in.DevCode == "" {
		t.Fatalf("the first sign-in sets two steps up: %+v", in)
	}
	secret, err := app.ParseTOTPSecret(in.Setup.Secret)
	noErr(t, err)
	_, err = a.SignInCode(ctx, in.Ticket, "123456")
	if app.TOTPCode(secret, time.Now()) != "123456" {
		wantCode(t, err, "TWO_STEP_INVALID")
	}
	done, err := a.SignInCode(ctx, in.Ticket, app.TOTPCode(secret, time.Now()))
	noErr(t, err)
	if done.Token == "" || len(done.BackupCodes) != 10 || !done.User.TwoStep || done.Expires.Sub(time.Now()) > app.AdminSessionTTL {
		t.Fatalf("signed in with backup codes: %+v", done)
	}
	u := done.User
	wantCode(t, a.TwoStepOff(ctx, u, done.BackupCodes[0], "password1"), "TWO_STEP_REQUIRED")
	st, err := a.TwoStep(ctx, u)
	noErr(t, err)
	if !st.On || !st.Required {
		t.Fatalf("state: %+v", st)
	}

	// another administrator resets it: the sessions end, setup again
	other := adminActor(t)
	wantCode(t, a.ResetTwoStep(ctx, app.AdminActor{ID: u.ID}, u.ID), "VALIDATION")
	noErr(t, a.ResetTwoStep(ctx, other, u.ID))
	_, err = a.UserBySession(ctx, done.Token)
	wantCode(t, err, "NOT_FOUND")
	wantCode(t, a.ResetTwoStep(ctx, other, u.ID), "TWO_STEP_OFF")
	in, err = a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	if in.Step != "setup" {
		t.Fatalf("set up again: %+v", in)
	}
	// and from the command line, for the last administrator
	_, err = a.SignInCode(ctx, in.Ticket, in.DevCode)
	noErr(t, err)
	noErr(t, a.TwoStepOffByName(ctx, name))
	st, err = a.TwoStep(ctx, u)
	noErr(t, err)
	if st.On {
		t.Fatalf("off from the command line: %+v", st)
	}
}

// Ten wrong passwords in 15 minutes lock the account for 15 minutes, the
// right password too; a name that does not exist locks the same.
func TestLoginLocks(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	wrong := func(n int) {
		t.Helper()
		for range n {
			_, _, err := a.Login(ctx, s.ownerName, "password9")
			wantCode(t, err, "BAD_CREDENTIALS")
		}
	}
	// nine, then the right one: the count starts again
	wrong(9)
	_, _, err := a.Login(ctx, s.ownerName, "password1")
	noErr(t, err)
	wrong(10)
	_, _, err = a.Login(ctx, s.ownerName, "password1")
	wantCode(t, err, "ACCOUNT_LOCKED")
	_, _, _, err = a.TokenLogin(ctx, s.ownerName, "password1")
	wantCode(t, err, "ACCOUNT_LOCKED")
	// the lock ends
	_, err = a.DB.Exec(ctx, `UPDATE login_failures SET locked_until = now() - interval '1 second'
		WHERE key = (SELECT 'u:' || id FROM users WHERE username = $1)`, s.ownerName)
	noErr(t, err)
	_, _, err = a.Login(ctx, s.ownerName, "password1")
	noErr(t, err)

	ghost := uniq("ghost")
	for range 10 {
		_, _, err = a.Login(ctx, ghost, "password1")
		wantCode(t, err, "BAD_CREDENTIALS")
	}
	_, _, err = a.Login(ctx, ghost, "password1")
	wantCode(t, err, "ACCOUNT_LOCKED")
}

// A platform sign-in ends after 12 hours unused, and lasts 7 days at most;
// using it keeps it; a store's sign-in does not end for being unused.
func TestAdminSessionIdle(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	name := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	in, err := a.SignInTo(ctx, name, "password1", app.EntryAdmin)
	noErr(t, err)
	done, err := a.SignInCode(ctx, in.Ticket, in.DevCode)
	noErr(t, err)
	if d := time.Until(done.Expires); d > app.AdminSessionTTL || d < app.AdminSessionTTL-time.Minute {
		t.Fatalf("lasts 7 days at most: %v", d)
	}
	idle := func(token string, ago time.Duration) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE sessions SET seen_at = now() - make_interval(secs => $2) WHERE token_hash = sha256(convert_to($1, 'UTF8'))`,
			token, ago.Seconds())
		noErr(t, err)
	}
	idle(done.Token, 11*time.Hour)
	_, err = a.UserBySession(ctx, done.Token)
	noErr(t, err)
	a.TouchSession(ctx, done.Token) // used just now
	var fresh bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT seen_at > now() - interval '1 minute' FROM sessions WHERE token_hash = sha256(convert_to($1, 'UTF8'))`,
		done.Token).Scan(&fresh))
	if !fresh {
		t.Fatal("using the sign-in keeps it")
	}
	idle(done.Token, 13*time.Hour)
	_, err = a.UserBySession(ctx, done.Token)
	wantCode(t, err, "NOT_FOUND")

	s := newStore(t, true)
	token, _, err := a.Login(ctx, s.ownerName, "password1")
	noErr(t, err)
	idle(token, 48*time.Hour)
	_, err = a.UserBySession(ctx, token)
	noErr(t, err)
}
