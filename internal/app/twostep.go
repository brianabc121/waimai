package app

// Two-step sign-in, per-account locks and the platform's shorter sign-in
// (docs/SECURITY_DESIGN.md SEC-6).
//
// The second step is a code from an authenticator app (TOTP, RFC 6238:
// HMAC-SHA1, six digits, 30 seconds), or one of ten backup codes. Platform
// administrators and news editors must use it: their first sign-in after
// this sets it up. Owners and managers may turn it on for themselves; once
// on, every sign-in of the account asks for the code.

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // TOTP is HMAC-SHA1 (RFC 6238); every authenticator app uses it
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	totpPeriod = 30
	// a code of the step before or after is taken too: phones' clocks drift
	totpSkew        = 1
	loginTicketTTL  = 5 * time.Minute
	loginTicketTry  = 5
	lockFails       = 10
	lockWindow      = 15 * time.Minute
	backupCodeCount = 10
	// AdminSessionTTL is the longest a platform sign-in lasts; AdminIdle
	// ends it sooner when nobody used it.
	AdminSessionTTL = 7 * 24 * time.Hour
	AdminIdle       = 12 * time.Hour
	// TwoStepIssuer is the name the authenticator app shows above the code.
	TwoStepIssuer = "Hippo Order"
)

var (
	b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

	errTwoStepCode   = Err(http.StatusUnauthorized, "TWO_STEP_INVALID", "the code is wrong or was used already")
	errTicketGone    = Err(http.StatusUnauthorized, "TWO_STEP_EXPIRED", "sign in again: the step took too long")
	errTwoStepNeeded = Err(http.StatusForbidden, "TWO_STEP_REQUIRED", "this account must keep two-step sign-in on")
	errTwoStepOff    = Err(http.StatusConflict, "TWO_STEP_OFF", "two-step sign-in is not on")
	errTwoStepOn     = Err(http.StatusConflict, "TWO_STEP_ON", "two-step sign-in is on already: turn it off with its code first")
	errBadPassword   = Err(http.StatusUnauthorized, "BAD_PASSWORD", "wrong password")
)

// TOTPCode is the code an authenticator app shows for a secret at a time.
func TOTPCode(secret []byte, at time.Time) string {
	return totpAt(secret, uint64(at.Unix())/totpPeriod)
}

func totpAt(secret []byte, step uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], step)
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	h := m.Sum(nil)
	off := h[len(h)-1] & 0x0f
	v := binary.BigEndian.Uint32(h[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000)
}

// totpStep finds the step a code was made for, near now, after the step last
// taken: a code works once.
func totpStep(secret []byte, code string, last int64, now time.Time) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	cur := int64(now.Unix()) / totpPeriod
	for d := -totpSkew; d <= totpSkew; d++ {
		s := cur + int64(d)
		if s > last && hmac.Equal([]byte(totpAt(secret, uint64(s))), []byte(code)) {
			return s, true
		}
	}
	return 0, false
}

// ParseTOTPSecret reads a secret as the app shows it (base32, spaces allowed).
func ParseTOTPSecret(s string) ([]byte, error) {
	b, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(strings.TrimRight(s, "="), " ", "")))
	if err != nil || len(b) < 16 {
		return nil, ErrValidation("not a secret of an authenticator app")
	}
	return b, nil
}

// TwoStepSetup is what the person adds to their authenticator app: the
// secret as text, and the same as the address the QR code holds.
type TwoStepSetup struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
	// DevCode: the code now, only while OTP_DEV_ECHO is on (tests, demos)
	DevCode string `json:"dev_code,omitempty"`
}

func (a *App) twoStepSetup(secret []byte, account string) TwoStepSetup {
	text := b32.EncodeToString(secret)
	label := url.PathEscape(TwoStepIssuer + ":" + account)
	q := url.Values{"secret": {text}, "issuer": {TwoStepIssuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {strconv.Itoa(totpPeriod)}}
	s := TwoStepSetup{Secret: text, URI: "otpauth://totp/" + label + "?" + q.Encode()}
	if a.OTPDevEcho {
		s.DevCode = TOTPCode(secret, time.Now())
	}
	return s
}

// The secret is sealed with the account's number bound in, so that it
// cannot be moved to another account.
func (a *App) sealTOTP(ctx context.Context, userID int64, secret []byte) ([]byte, error) {
	return a.sealSetting(ctx, fmt.Sprintf("totp:%d", userID), b32.EncodeToString(secret))
}

func (a *App) openTOTP(ctx context.Context, userID int64, sealed []byte) ([]byte, error) {
	s, err := a.openSetting(ctx, fmt.Sprintf("totp:%d", userID), sealed)
	if err != nil {
		return nil, err
	}
	return b32.DecodeString(s)
}

// mustTwoStep: platform administrators and news editors keep it on.
func (u *User) mustTwoStep() bool { return u.IsPlatformAdmin || u.NewsEditor != nil }

// ---- backup codes ----

// backup codes are written xxxx-xxxx in letters and digits that do not look alike
const backupAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func newBackupCode() string {
	b := randomBytes(8)
	out := make([]byte, 0, 9)
	for i, c := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, backupAlphabet[int(c)%len(backupAlphabet)])
	}
	return string(out)
}

func (a *App) backupHash(userID int64, code string) []byte {
	c := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(code))
	m := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(m, "backup-code:%d:%s", userID, c)
	return m.Sum(nil)
}

// newBackupCodes replaces the account's backup codes with ten new ones.
func (a *App) newBackupCodes(ctx context.Context, tx pgx.Tx, userID int64) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM user_backup_codes WHERE user_id=$1`, userID); err != nil {
		return nil, err
	}
	codes := make([]string, backupCodeCount)
	for i := range codes {
		codes[i] = newBackupCode()
		if _, err := tx.Exec(ctx, `INSERT INTO user_backup_codes (user_id, code_hash) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
			userID, a.backupHash(userID, codes[i])); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// checkSecondStep takes a code from the app, or a backup code, of an
// account whose two steps are on, and uses it up.
func (a *App) checkSecondStep(ctx context.Context, tx pgx.Tx, userID int64, code string) (bool, error) {
	code = strings.TrimSpace(code)
	var sealed []byte
	var last int64
	if err := tx.QueryRow(ctx, `SELECT totp_secret, totp_step FROM users WHERE id=$1 AND totp_on_at IS NOT NULL FOR UPDATE`,
		userID).Scan(&sealed, &last); err != nil {
		if isNoRows(err) {
			return false, errTwoStepOff
		}
		return false, err
	}
	if digits := strings.ReplaceAll(code, " ", ""); len(digits) == 6 && digitsRe.MatchString(digits) {
		secret, err := a.openTOTP(ctx, userID, sealed)
		if err != nil {
			return false, err
		}
		step, ok := totpStep(secret, digits, last, time.Now())
		if !ok {
			return false, nil
		}
		_, err = tx.Exec(ctx, `UPDATE users SET totp_step=$2 WHERE id=$1`, userID, step)
		return err == nil, err
	}
	tag, err := tx.Exec(ctx, `UPDATE user_backup_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`,
		userID, a.backupHash(userID, code))
	return err == nil && tag.RowsAffected() == 1, err
}

// ---- locks ----

func lockKey(id int64, login string) string {
	if id != 0 {
		return "u:" + strconv.FormatInt(id, 10)
	}
	return "n:" + strings.ToLower(strings.TrimSpace(login))
}

func errLocked(until time.Time) error {
	return ErrD(http.StatusTooManyRequests, "ACCOUNT_LOCKED", "too many wrong tries: the account is locked for a while",
		map[string]any{"until": until})
}

// loginTry counts a try at a password or a code before it is looked at, so
// tries that come at the same moment cannot all be looked at before any of
// them is counted: ten of them are looked at in 15 minutes, never more
// (review 5b80f72 B12a-1; counting after the look let 500 codes sent at once
// all be compared). It refuses while the account is locked, and the try past
// the tenth, which locks. n is this try's number: a wrong answer says so with
// loginWrong(n), which locks at the tenth and texts the account's verified
// number; a right one gives the try back (loginRight) or, signed in, clears
// the count (loginOK).
func (a *App) loginTry(ctx context.Context, key string, userID int64) (int, error) {
	var n int
	var until *time.Time
	err := a.DB.QueryRow(ctx, `INSERT INTO login_failures AS f (key, fails, since) VALUES ($1, 1, now())
		ON CONFLICT (key) DO UPDATE SET
			fails = CASE WHEN f.locked_until > now() THEN f.fails
				WHEN f.since < now() - make_interval(secs => $2) THEN 1 ELSE f.fails + 1 END,
			since = CASE WHEN f.locked_until > now() THEN f.since
				WHEN f.since < now() - make_interval(secs => $2) THEN now() ELSE f.since END
		RETURNING fails, CASE WHEN locked_until > now() THEN locked_until END`, key, lockWindow.Seconds()).Scan(&n, &until)
	if err != nil {
		return 0, err
	}
	if until != nil {
		return 0, errLocked(*until)
	}
	if n > lockFails {
		return 0, errLocked(a.lockLogin(ctx, key, userID))
	}
	return n, nil
}

// loginWrong is a wrong password or code, the try numbered n by loginTry.
// The tenth in 15 minutes locks the account for 15 minutes.
func (a *App) loginWrong(ctx context.Context, key string, userID int64, n int) {
	if n >= lockFails {
		a.lockLogin(ctx, key, userID)
	}
}

// loginRight gives back the try of a right answer that does not sign in (the
// password before a second step, the password asked again).
func (a *App) loginRight(ctx context.Context, key string) {
	if _, err := a.DB.Exec(ctx, `UPDATE login_failures SET fails = fails - 1
		WHERE key=$1 AND fails > 0 AND (locked_until IS NULL OR locked_until <= now())`, key); err != nil {
		log.Printf("sign-in: give a try back: %v", err)
	}
}

// lockLogin locks the account for 15 minutes and texts its verified number,
// once a lock. It answers when the lock ends.
func (a *App) lockLogin(ctx context.Context, key string, userID int64) time.Time {
	until := time.Now().Add(lockWindow)
	tag, err := a.DB.Exec(ctx, `UPDATE login_failures SET locked_until = now() + make_interval(secs => $2), fails = 0, since = now()
		WHERE key=$1 AND (locked_until IS NULL OR locked_until <= now())`, key, lockWindow.Seconds())
	if err != nil {
		log.Printf("sign-in: lock: %v", err)
		return until
	}
	if tag.RowsAffected() == 0 || userID == 0 {
		return until
	}
	var phone string
	if err := a.DB.QueryRow(ctx, `SELECT phone FROM users WHERE id=$1 AND phone_verified_at IS NOT NULL`, userID).Scan(&phone); err != nil {
		return until
	}
	msg := "你的后台账号 15 分钟内密码或验证码错了 10 次，已锁定 15 分钟。不是你本人在登录的话，请尽快改密码。" +
		"Your account had 10 wrong sign-in tries in 15 minutes and is locked for 15 minutes. If it was not you, change your password."
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		log.Printf("sign-in: text the lock: %v", err)
	}
	return until
}

func (a *App) loginOK(ctx context.Context, key string) {
	if _, err := a.DB.Exec(ctx, `DELETE FROM login_failures WHERE key=$1`, key); err != nil {
		log.Printf("sign-in: clear failures: %v", err)
	}
}

// ---- signing in ----

// SignIn is the answer to a password: signed in (Token and User), or a
// second step to take with Ticket. Step "code" asks for the code from the
// app; "setup" first turns two steps on (Setup is what to add to the app).
type SignIn struct {
	Token   string        `json:"-"`
	Expires time.Time     `json:"-"`
	Entry   string        `json:"-"`
	User    *User         `json:"user,omitempty"`
	Step    string        `json:"step,omitempty"`
	Ticket  string        `json:"ticket,omitempty"`
	Setup   *TwoStepSetup `json:"setup,omitempty"`
	DevCode string        `json:"dev_code,omitempty"`
	// BackupCodes: after the setup at sign-in, shown once
	BackupCodes []string `json:"backup_codes,omitempty"`
}

// SignInTo checks a password for a browser's sign-in.
func (a *App) SignInTo(ctx context.Context, username, password, entry string) (*SignIn, error) {
	return a.signIn(ctx, username, password, "cookie", entry)
}

// TokenSignIn checks a password for the app's sign-in.
func (a *App) TokenSignIn(ctx context.Context, username, password string) (*SignIn, error) {
	return a.signIn(ctx, username, password, "token", EntryWork)
}

func sessionTTL(kind, entry string) time.Duration {
	switch {
	case kind == "token":
		return TokenSessionTTL
	case entry == EntryAdmin:
		return AdminSessionTTL
	}
	return SessionTTL
}

func (a *App) signIn(ctx context.Context, username, password, kind, entry string) (*SignIn, error) {
	if entry != EntryOffice && entry != EntryWork && entry != EntryAdmin {
		return nil, ErrValidation("entry must be office, work or admin")
	}
	id, hash, err := a.findLogin(ctx, username)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	key := lockKey(id, username)
	n, lerr := a.loginTry(ctx, key, id)
	if lerr != nil {
		return nil, lerr
	}
	if isNoRows(err) {
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		a.loginWrong(ctx, key, 0, n)
		return nil, errBadLogin
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		a.loginWrong(ctx, key, id, n)
		return nil, errBadLogin
	}
	u, err := a.loadUser(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case (entry == EntryAdmin) != (u.IsPlatformAdmin || u.NewsEditor != nil):
		// the right password at the wrong door: not a wrong password
		a.loginRight(ctx, key)
		return nil, errBadLogin
	case entry == EntryOffice && !u.InOffice():
		entry = EntryWork
	}
	on := u.TwoStep
	if !on && !(entry == EntryAdmin && u.mustTwoStep()) {
		a.loginOK(ctx, key)
		return a.startSession(ctx, u, kind, entry)
	}
	// the password was right; the code is tried on its own
	a.loginRight(ctx, key)
	// the second step
	ticket, th := newToken()
	out := &SignIn{Step: "code", Ticket: ticket}
	var setup []byte
	var devCode *string
	if !on {
		secret := randomBytes(20)
		if setup, err = a.sealTOTP(ctx, id, secret); err != nil {
			return nil, err
		}
		s := a.twoStepSetup(secret, u.Username)
		out.Step, out.Setup, out.DevCode = "setup", &s, s.DevCode
	} else if a.OTPDevEcho && !a.OpenSandbox {
		// a code of this ticket's own: the app's code works once in its 30 seconds.
		// Not on the open API's sandbox, which is on the internet with
		// OTP_DEV_ECHO on for the developers signing up there
		// (docs/OPEN_API_DESIGN.md §10): everyone there types the
		// authenticator's code, or knowing a password (reset with a texted
		// code) would be enough (review a8647ba F-3)
		out.DevCode = fmt.Sprintf("%06d", binary.BigEndian.Uint32(randomBytes(4))%1000000)
		devCode = &out.DevCode
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO login_tickets (token_hash, user_id, kind, entry, setup_secret, dev_code, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, th, id, kind, entry, setup, devCode, time.Now().Add(loginTicketTTL)); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) startSession(ctx context.Context, u *User, kind, entry string) (*SignIn, error) {
	token, th := newToken()
	ttl := sessionTTL(kind, entry)
	if _, err := a.DB.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at, kind, entry) VALUES ($1,$2,$3,$4,$5)`,
		th, u.ID, time.Now().Add(ttl), kind, entry); err != nil {
		return nil, err
	}
	if _, err := a.DB.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id=$1`, u.ID); err != nil {
		return nil, err
	}
	u.Entry = entry
	return &SignIn{Token: token, Expires: time.Now().Add(ttl), Entry: entry, User: u}, nil
}

// SignInCode takes the second step. At a setup it turns two steps on and
// hands out the backup codes.
func (a *App) SignInCode(ctx context.Context, ticket, code string) (*SignIn, error) {
	th := hashToken(ticket)
	var userID int64
	var kind, entry string
	var setup []byte
	var devCode *string
	err := a.DB.QueryRow(ctx, `SELECT user_id, kind, entry, setup_secret, dev_code FROM login_tickets
		WHERE token_hash=$1 AND expires_at > now()`, th).Scan(&userID, &kind, &entry, &setup, &devCode)
	if isNoRows(err) {
		return nil, errTicketGone
	} else if err != nil {
		return nil, err
	}
	// counted before the code is looked at, and the ticket's own tries read
	// again under its lock: codes sent at the same moment wait there one
	// after another, and the sixth finds the ticket gone (review 5b80f72
	// B12a-1: all of them read tries = 0 before any was counted)
	key := lockKey(userID, "")
	n, err := a.loginTry(ctx, key, userID)
	if err != nil {
		return nil, err
	}
	var codes []string
	ok, gone := false, false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// the ticket is used once: a second try at the same moment waits here
		// and finds it gone (codex review 08d6ec0 H01)
		var tries int
		if err := tx.QueryRow(ctx, `SELECT tries FROM login_tickets WHERE token_hash=$1 AND expires_at > now() FOR UPDATE`,
			th).Scan(&tries); isNoRows(err) {
			gone = true
			return nil
		} else if err != nil {
			return err
		}
		if tries >= loginTicketTry {
			gone = true
			_, err := tx.Exec(ctx, `DELETE FROM login_tickets WHERE token_hash=$1`, th)
			return err
		}
		// a wrong code: one more try of the ticket's five, the last ends it
		wrong := func() error {
			var err error
			if tries+1 >= loginTicketTry {
				_, err = tx.Exec(ctx, `DELETE FROM login_tickets WHERE token_hash=$1`, th)
			} else {
				_, err = tx.Exec(ctx, `UPDATE login_tickets SET tries = tries + 1 WHERE token_hash=$1`, th)
			}
			return err
		}
		if setup == nil {
			if a.OTPDevEcho && devCode != nil && hmac.Equal([]byte(*devCode), []byte(strings.TrimSpace(code))) {
				ok = true
			} else if ok, err = a.checkSecondStep(ctx, tx, userID, code); err != nil {
				return err
			} else if !ok {
				return wrong()
			}
			_, err = tx.Exec(ctx, `DELETE FROM login_tickets WHERE token_hash=$1`, th)
			return err
		}
		secret, err := a.openTOTP(ctx, userID, setup)
		if err != nil {
			return err
		}
		step, good := totpStep(secret, strings.ReplaceAll(strings.TrimSpace(code), " ", ""), 0, time.Now())
		if !good {
			return wrong()
		}
		// only an account still without an app takes one: another setup
		// ticket of the same sign-in cannot replace the app just set up
		tag, err := tx.Exec(ctx, `UPDATE users SET totp_secret=$2, totp_on_at=now(), totp_step=$3 WHERE id=$1 AND totp_on_at IS NULL`,
			userID, setup, step)
		if err != nil {
			return err
		} else if tag.RowsAffected() == 0 {
			return errTicketGone
		}
		ok = true
		if codes, err = a.newBackupCodes(ctx, tx, userID); err != nil {
			return err
		}
		// this ticket and every other setup ticket of the account
		if _, err := tx.Exec(ctx, `DELETE FROM login_tickets WHERE token_hash=$1 OR (user_id=$2 AND setup_secret IS NOT NULL)`,
			th, userID); err != nil {
			return err
		}
		return userAudit(ctx, tx, userID, "two_step.on", map[string]any{"at": "sign_in"})
	})
	if err != nil || gone {
		// no code was looked at: the try goes back
		a.loginRight(ctx, key)
		if err == nil {
			err = errTicketGone
		}
		return nil, err
	}
	if !ok {
		a.loginWrong(ctx, key, userID, n)
		return nil, errTwoStepCode
	}
	a.loginOK(ctx, key)
	u, err := a.loadUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out, err := a.startSession(ctx, u, kind, entry)
	if err != nil {
		return nil, err
	}
	out.BackupCodes = codes
	return out, nil
}

// userAudit notes what happened to an account's sign-in in the platform's
// audit log, the account being the actor.
func userAudit(ctx context.Context, q Querier, userID int64, action string, detail any) error {
	return adminAudit(ctx, q, AdminActor{ID: userID}, action, "user", userID, detail)
}

// ---- the person's own settings ----

// TwoStepState is what the account page shows.
type TwoStepState struct {
	On       bool       `json:"on"`
	Since    *time.Time `json:"since,omitempty"`
	Required bool       `json:"required"`
	// BackupLeft: backup codes not used yet
	BackupLeft int `json:"backup_left"`
}

func (a *App) TwoStep(ctx context.Context, u *User) (*TwoStepState, error) {
	s := &TwoStepState{Required: u.mustTwoStep()}
	err := a.DB.QueryRow(ctx, `SELECT totp_on_at, (SELECT count(*) FROM user_backup_codes WHERE user_id=$1 AND used_at IS NULL)
		FROM users WHERE id=$1`, u.ID).Scan(&s.Since, &s.BackupLeft)
	s.On = s.Since != nil
	return s, err
}

// NewTwoStep makes a secret to add to the app. Nothing is kept until
// TwoStepOn checks a code of it.
func (a *App) NewTwoStep(u *User) TwoStepSetup {
	return a.twoStepSetup(randomBytes(20), u.Username)
}

// checkPassword is the account's password again, counted like a sign-in.
func (a *App) checkPassword(ctx context.Context, userID int64, password string) error {
	key := lockKey(userID, "")
	var hash string
	if err := a.DB.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 AND active`, userID).Scan(&hash); isNoRows(err) {
		// switched off meanwhile: its sign-in is over, not a server error
		return Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in")
	} else if err != nil {
		return err
	}
	n, err := a.loginTry(ctx, key, userID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		a.loginWrong(ctx, key, userID, n)
		return errBadPassword
	}
	a.loginRight(ctx, key)
	return nil
}

// TwoStepOn turns two steps on with a secret from NewTwoStep and a code of
// it, and hands out the backup codes.
func (a *App) TwoStepOn(ctx context.Context, u *User, secretText, code, password string) ([]string, error) {
	secret, err := ParseTOTPSecret(secretText)
	if err != nil {
		return nil, err
	}
	if err := a.checkPassword(ctx, u.ID, password); err != nil {
		return nil, err
	}
	key := lockKey(u.ID, "")
	n, err := a.loginTry(ctx, key, u.ID)
	if err != nil {
		return nil, err
	}
	step, ok := totpStep(secret, strings.ReplaceAll(strings.TrimSpace(code), " ", ""), 0, time.Now())
	if !ok {
		a.loginWrong(ctx, key, u.ID, n)
		return nil, errTwoStepCode
	}
	a.loginRight(ctx, key)
	sealed, err := a.sealTOTP(ctx, u.ID, secret)
	if err != nil {
		return nil, err
	}
	var codes []string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// an app already on is changed only by turning it off with its own
		// code first: a signed-in page and the password are not enough to
		// put another app in its place (codex review 08d6ec0 N1)
		tag, err := tx.Exec(ctx, `UPDATE users SET totp_secret=$2, totp_on_at=now(), totp_step=$3 WHERE id=$1 AND totp_on_at IS NULL`,
			u.ID, sealed, step)
		if err != nil {
			return err
		} else if tag.RowsAffected() == 0 {
			return errTwoStepOn
		}
		if codes, err = a.newBackupCodes(ctx, tx, u.ID); err != nil {
			return err
		}
		return userAudit(ctx, tx, u.ID, "two_step.on", nil)
	})
	return codes, err
}

// secondStepAgain checks the password and a code of an account whose two
// steps are on, for changing them.
func (a *App) secondStepAgain(ctx context.Context, tx pgx.Tx, u *User, code, password string) error {
	if err := a.checkPassword(ctx, u.ID, password); err != nil {
		return err
	}
	key := lockKey(u.ID, "")
	n, err := a.loginTry(ctx, key, u.ID)
	if err != nil {
		return err
	}
	ok, err := a.checkSecondStep(ctx, tx, u.ID, code)
	if err != nil {
		a.loginRight(ctx, key)
		return err
	}
	if !ok {
		a.loginWrong(ctx, key, u.ID, n)
		return errTwoStepCode
	}
	a.loginRight(ctx, key)
	return nil
}

// TwoStepOff turns two steps off; those who must keep them cannot.
func (a *App) TwoStepOff(ctx context.Context, u *User, code, password string) error {
	if u.mustTwoStep() {
		return errTwoStepNeeded
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.secondStepAgain(ctx, tx, u, code, password); err != nil {
			return err
		}
		return turnTwoStepOff(ctx, tx, u.ID)
	})
}

func turnTwoStepOff(ctx context.Context, tx pgx.Tx, userID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE users SET totp_secret=NULL, totp_on_at=NULL, totp_step=0 WHERE id=$1`, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM user_backup_codes WHERE user_id=$1`, userID)
	return err
}

// NewBackupCodes replaces the backup codes.
func (a *App) NewBackupCodes(ctx context.Context, u *User, code, password string) ([]string, error) {
	var codes []string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := a.secondStepAgain(ctx, tx, u, code, password); err != nil {
			return err
		}
		var err error
		codes, err = a.newBackupCodes(ctx, tx, u.ID)
		return err
	})
	return codes, err
}

// ResetTwoStep is the platform turning someone's two steps off, when they
// lost their phone and their backup codes. They set it up again at their
// next sign-in if they must have it; their sessions end, and they are told
// by text.
func (a *App) ResetTwoStep(ctx context.Context, actor AdminActor, userID int64) error {
	if actor.ID == userID {
		return ErrValidation("ask another administrator")
	}
	var phone string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var verified bool
		err := tx.QueryRow(ctx, `SELECT phone, phone_verified_at IS NOT NULL FROM users WHERE id=$1 AND totp_on_at IS NOT NULL`,
			userID).Scan(&phone, &verified)
		if isNoRows(err) {
			return errTwoStepOff
		} else if err != nil {
			return err
		}
		if !verified {
			phone = ""
		}
		if err := turnTwoStepOff(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
			return err
		}
		if err := signedOut(ctx, tx, userID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "two_step.reset", "user", userID, nil)
	})
	if err != nil || phone == "" {
		return err
	}
	msg := "平台管理员关闭了你账号的两步验证。不是你本人申请的话，请马上联系平台。" +
		"The platform turned off two-step sign-in for your account. If you did not ask for it, contact the platform at once."
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		log.Printf("two-step reset: text: %v", err)
	}
	return nil
}

// SetTwoStepSecret turns two steps on with a known key, for demo data
// (cmd/seed) only; it leaves an account that has them on as it is.
func (a *App) SetTwoStepSecret(ctx context.Context, username, secretText string) error {
	secret, err := ParseTOTPSecret(secretText)
	if err != nil {
		return err
	}
	var id int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, username).Scan(&id); err != nil {
		return err
	}
	sealed, err := a.sealTOTP(ctx, id, secret)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `UPDATE users SET totp_secret=$2, totp_on_at=now() WHERE id=$1 AND totp_on_at IS NULL`, id, sealed)
	return err
}

// TwoStepOffByName is the same from the server's command line (cmd/admin),
// for the last administrator, whom nobody else can reset.
func (a *App) TwoStepOffByName(ctx context.Context, username string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, strings.ToLower(strings.TrimSpace(username))).Scan(&id)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := turnTwoStepOff(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id); err != nil {
			return err
		}
		if err := signedOut(ctx, tx, id); err != nil {
			return err
		}
		return userAudit(ctx, tx, id, "two_step.reset", map[string]any{"by": "command line"})
	})
}

// ---- the platform's sign-in lasts while it is used ----

// TouchSession notes that the person used a platform sign-in just now.
func (a *App) TouchSession(ctx context.Context, token string) {
	if _, err := a.DB.Exec(ctx, `UPDATE sessions SET seen_at = now()
		WHERE token_hash=$1 AND entry='admin' AND seen_at < now() - interval '1 minute'`, hashToken(token)); err != nil {
		log.Printf("session: touch: %v", err)
	}
}

// twoStepCleanup goes with the daily clean-up: tickets nobody finished, and
// failures long past.
var twoStepCleanup = []string{
	`DELETE FROM login_tickets WHERE expires_at < now() - interval '1 hour'`,
	`DELETE FROM login_failures WHERE since < now() - interval '1 day' AND (locked_until IS NULL OR locked_until < now())`,
}
