package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brianabc121/waimai/internal/phone"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	SessionTTL         = 14 * 24 * time.Hour
	CustomerSessionTTL = 30 * 24 * time.Hour
	otpTTL             = 5 * time.Minute
	otpMaxAttempts     = 5
	otpResendInterval  = 60 * time.Second
	// Codes are texted at a price per message; these stop one phone or one
	// network address from running up the bill.
	OTPDailyPerPhone = 10
	OTPDailyPerIP    = 30
)

type BranchRole struct {
	BranchID   int64  `json:"branch_id"`
	BranchName string `json:"branch_name"`
	// MerchantID is the store's merchant: its head office, when it has one,
	// is a step away (docs/CHAIN_DESIGN.md §5.2).
	MerchantID int64 `json:"merchant_id"`
	// Via: the role comes from the head office (boss, admin or area), not
	// from the store's own staff page.
	Via      string `json:"via,omitempty"`
	Slug     string `json:"slug"`
	Currency string `json:"currency"`
	// Country is where the store is (ISO, "PH"): a number its staff type
	// without its code is of this country (docs/PHONE_CHECK_DESIGN.md §8).
	Country string `json:"country"`
	// Role is back-office access: owner, manager, cashier or staff (none).
	// What the person works on is in Posts.
	Role  string `json:"role"`
	Posts []Post `json:"posts"`
	// Perms is what the role may do in this store's back office: everything
	// for the owner, what the owner allowed for a manager or an order taker
	// (docs/STAFF_ACCESS_DESIGN.md §6), nothing for staff.
	Perms []string `json:"perms"`
	// Platforms: the store is on at least one delivery platform, so staff can
	// enter its orders (docs/ORDER_TYPES_DESIGN.md §7.1).
	Platforms bool `json:"platforms"`
	// BrandIDs are the brands the person works on; nil means all of them
	// (docs/MULTI_BRAND_DESIGN.md §13). Brands are those brands, main first.
	BrandIDs []int64    `json:"brand_ids"`
	Brands   []BrandRef `json:"brands"`
	// Preparing: the store is getting ready and not open to customers yet
	// (docs/MERCHANT_SIGNUP_DESIGN.md §6); its owner lands on the opening guide.
	Preparing bool `json:"preparing"`
	// FeeLock: the store's merchant can only look for what it owes the
	// platform (docs/PLATFORM_FEE_DESIGN.md §4.9): which book, how much and
	// since when. nil while it works.
	FeeLock *FeeLock `json:"fee_lock,omitempty"`
	// HireOnly: the merchant only hires (docs/OPEN_HIRING_DESIGN.md §4.3):
	// the back office shows its few pages
	HireOnly bool `json:"hire_only"`
	// HomesOnly: a real estate agent who only lists homes
	// (docs/HOMES_DESIGN.md FY55): the back office shows its few pages
	HomesOnly bool `json:"homes_only"`
	// Goods and Services: the store sells goods, services or both
	// (docs/ORDER_KIND_DESIGN.md §8.1): the back office shows the pages of
	// what it sells.
	Goods    bool `json:"goods"`
	Services bool `json:"services"`
	// Tables: the store has tables charged by the time (G6): the tables
	// page (场地状态) shows.
	Tables bool `json:"tables"`
	// Home: the store comes to homes (§5.9 of SERVICE_DESIGN): the page of
	// the day's home visits and the delivery map (its area) show.
	Home bool `json:"home"`
	// Visit: it takes bookings at the store.
	Visit bool `json:"visit"`
	// Parcel: it sends parcels (集运, docs/PARCEL_DESIGN.md §5.1): the
	// parcel pages show.
	Parcel bool `json:"parcel"`
	// Classes: the store sells classes (§5.11 of SERVICE_DESIGN): the
	// timetable (课表) shows.
	Classes bool `json:"classes"`
	// StockDaily: the workbench's 库存 shows (docs/INVENTORY_DESIGN.md §15):
	// the role may do the store's 库存日常, or the owner ticked something
	// for this workbench person; StockActs: what it may do there
	// (docs/INVENTORY_FORM_DESIGN.md §12, Q15): view (查库存), receive,
	// waste, count, make (做了一批), return (申请退货)
	StockDaily  bool     `json:"stock_daily"`
	StockActs   []string `json:"stock_acts"`
	stockTicked []string
	// StockPayLimit: the owner let this workbench person pay a supplier
	// paid on the spot from the drawer when taking its goods in, at most so
	// much at a time (docs/INVENTORY_FORM_DESIGN.md §6, Q3)
	StockPayLimit *int64 `json:"stock_pay_limit,omitempty"`
	// Features: the store's advanced features (docs/MERCHANT_FEATURES_DESIGN.md
	// §14): the pages, buttons and workbench tabs of those off are hidden.
	// nil for a business that only hires or lists homes (GJ20).
	Features *RoleFeatures `json:"features,omitempty"`
}

type User struct {
	ID              int64        `json:"id"`
	Username        string       `json:"username"`
	DisplayName     string       `json:"display_name"`
	Phone           string       `json:"phone"`
	IsPlatformAdmin bool         `json:"is_platform_admin"`
	Roles           []BranchRole `json:"roles"`
	// Entry is where this sign-in leads: the store's back office, the staff
	// workbench or the platform's back office (docs/STAFF_ACCESS_DESIGN.md §5).
	Entry string `json:"entry,omitempty"`
	// HasApprovePin tells whether the person has set a manager approval code.
	HasApprovePin bool `json:"has_approve_pin"`
	// PhoneVerified: Phone was confirmed with a texted code; the person signs
	// in and resets the password with it (docs/MERCHANT_SIGNUP_DESIGN.md §10.1).
	PhoneVerified bool `json:"phone_verified"`
	// TwoStep: two-step sign-in is on (docs/SECURITY_DESIGN.md SEC-6).
	TwoStep bool `json:"two_step"`
	// NewsEditor: the person works on the news (docs/NEWS_DESIGN.md §6.10);
	// one who is not a platform administrator signs in to the platform's
	// back office and sees the news only.
	NewsEditor *NewsEditorRole `json:"news_editor,omitempty"`
	// HQ is the person's head office roles (docs/CHAIN_DESIGN.md §5): of
	// merchants with two or more stores.
	HQ []HQRole `json:"hq"`
}

// PlatformView says the sign-in is the platform's administrator's, who looks
// at every store's back office (read only). A news editor signs in to the
// platform's back office too, but sees the news only.
func (u *User) PlatformView() bool { return u.Entry == EntryAdmin && u.IsPlatformAdmin }

// Where a sign-in leads.
const (
	EntryOffice = "office"
	EntryWork   = "work"
	EntryAdmin  = "admin"
)

// InOffice reports whether the person has a back-office role in any store.
func (u *User) InOffice() bool {
	if len(u.HQ) > 0 {
		return true
	}
	for _, r := range u.Roles {
		if r.Role != "staff" {
			return true
		}
	}
	return false
}

// FeeLockIn: the store's merchant can only look for what it owes the
// platform (nil when it works, or the user has no role there).
func (u *User) FeeLockIn(branchID int64) *FeeLock {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return r.FeeLock
		}
	}
	return nil
}

// FeeLockOf is FeeLockIn for a merchant the user works for, at its head
// office or in one of its stores.
func (u *User) FeeLockOf(merchantID int64) *FeeLock {
	for _, h := range u.HQ {
		if h.MerchantID == merchantID {
			return h.FeeLock
		}
	}
	for _, r := range u.Roles {
		if r.MerchantID == merchantID {
			return r.FeeLock
		}
	}
	return nil
}

// FeeLockAll: every merchant the user works for can only look (the first
// of them); nil when one works, or the user works for none.
func (u *User) FeeLockAll() *FeeLock {
	var first *FeeLock
	for _, r := range u.Roles {
		if r.FeeLock == nil {
			return nil
		}
		if first == nil {
			first = r.FeeLock
		}
	}
	for _, h := range u.HQ {
		if h.FeeLock == nil {
			return nil
		}
		if first == nil {
			first = h.FeeLock
		}
	}
	return first
}

// RoleIn returns the user's role in a branch, or "".
func (u *User) RoleIn(branchID int64) string {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return r.Role
		}
	}
	return ""
}

// HasPost reports whether the user holds a post of this kind in the branch.
func (u *User) HasPost(branchID int64, kind string) bool {
	for _, r := range u.Roles {
		if r.BranchID != branchID {
			continue
		}
		for _, p := range r.Posts {
			if p.Kind == kind {
				return true
			}
		}
	}
	return false
}

// InStore reports whether the user works a station or the packing counter.
func (u *User) InStore(branchID int64) bool {
	return u.HasPost(branchID, PostStation) || u.HasPost(branchID, PostPacking)
}

func (a *App) loadUser(ctx context.Context, id int64) (*User, error) {
	u := &User{Roles: []BranchRole{}}
	err := a.DB.QueryRow(ctx, `SELECT id, username, display_name, phone, is_platform_admin, approve_pin_hash IS NOT NULL,
		phone_verified_at IS NOT NULL, totp_on_at IS NOT NULL FROM users WHERE id=$1 AND active`, id).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Phone, &u.IsPlatformAdmin, &u.HasApprovePin, &u.PhoneVerified, &u.TwoStep)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT r.branch_id, b.name, b.merchant_id, COALESCE(r.via, ''), b.slug, b.currency, upper(b.country_code), r.role,
		EXISTS (SELECT 1 FROM branch_platforms bp
			WHERE bp.branch_id = b.id AND bp.enabled), `+ownBrandIDs+`, b.opened_at IS NULL, 'hire' = ANY (b.service_modes), 'homes' = ANY (b.service_modes),
		b.service_modes,
		EXISTS (SELECT 1 FROM resource_kinds k WHERE k.branch_id = b.id AND k.timed IS NOT NULL AND NOT k.archived),
		EXISTS (SELECT 1 FROM menu_items m WHERE m.branch_id = b.id AND m.book_shape = 'class' AND NOT m.archived), r.stock_acts,
		r.stock_pay_limit, fee_locked(b.merchant_id) IS NOT NULL, ARRAY(SELECT k FROM unnest($2::text[]) k WHERE NOT feature_on(b.id, k)),
		ARRAY(SELECT f.feature FROM branch_features f WHERE f.branch_id = b.id AND f.enabled AND f.source NOT IN ('system', 'platform')
			AND f.changed_at > now() - interval '7 days'), `+featureKeptSQL("b")+`, `+roleTipSQL("b", "r.role")+`
		FROM user_branch_roles r
		JOIN branches b ON b.id = r.branch_id JOIN merchants m ON m.id = b.merchant_id
		WHERE r.user_id=$1 AND b.deleted_at IS NULL AND m.deleted_at IS NULL ORDER BY r.branch_id`, id, switchableKeys())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// the merchants that can only look for what they owe the platform
	feeLocked := map[int64]*FeeLock{}
	for rows.Next() {
		r := BranchRole{Posts: []Post{}, Brands: []BrandRef{}}
		var modes, off, fresh, kept []string
		var locked bool
		var tip *roleTip
		if err := rows.Scan(&r.BranchID, &r.BranchName, &r.MerchantID, &r.Via, &r.Slug, &r.Currency, &r.Country, &r.Role, &r.Platforms, &r.BrandIDs, &r.Preparing, &r.HireOnly,
			&r.HomesOnly, &modes, &r.Tables, &r.Classes, &r.stockTicked, &r.StockPayLimit, &locked, &off, &fresh, &kept, &tip); err != nil {
			return nil, err
		}
		r.Features = roleFeatures(modes, off, fresh, kept, a.featureBars(ctx))
		tip.put(r.Features)
		if locked {
			feeLocked[r.MerchantID] = nil
		}
		mb := Branch{ServiceModes: modes}
		r.Goods, r.Services, r.Home, r.Visit = mb.SellsGoods() && !r.HireOnly && !r.HomesOnly, mb.SellsServices(), mb.SellsHome(), mb.SellsVisit()
		r.Parcel = mb.SellsParcel() && !r.HireOnly && !r.HomesOnly
		r.Tables, r.Classes = r.Tables && r.Services, r.Classes && r.Services
		u.Roles = append(u.Roles, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if u.NewsEditor, err = loadNewsRole(ctx, a.DB, id); err != nil {
		return nil, err
	}
	if u.HQ, err = loadHQRoles(ctx, a.DB, id); err != nil {
		return nil, err
	}
	for _, h := range u.HQ {
		if h.feeLocked {
			feeLocked[h.MerchantID] = nil
		}
	}
	for m := range feeLocked {
		// the pass may have ended it between the two reads: then it works
		if feeLocked[m], err = feeLockOf(ctx, a.DB, m); err != nil {
			return nil, err
		}
	}
	for i := range u.Roles {
		u.Roles[i].FeeLock = feeLocked[u.Roles[i].MerchantID]
	}
	for i := range u.HQ {
		u.HQ[i].FeeLock = feeLocked[u.HQ[i].MerchantID]
	}
	posts, err := loadPosts(ctx, a.DB, `p.user_id=$1`, id)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(u.Roles))
	for i, r := range u.Roles {
		ids[i] = r.BranchID
	}
	conf, err := branchPerms(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	if err := roleBrands(ctx, a.DB, u.Roles); err != nil {
		return nil, err
	}
	for i := range u.Roles {
		u.Roles[i].Perms = permsFor(conf, u.Roles[i].BranchID, u.Roles[i].Role)
		u.Roles[i].StockActs = []string{}
		if slices.Contains(u.Roles[i].Perms, PermInventoryDaily) || slices.Contains(u.Roles[i].Perms, PermInventoryManage) {
			u.Roles[i].StockActs = slices.Clone(StockActs)
		} else if u.Roles[i].Role == "staff" {
			u.Roles[i].StockActs = ckStockActs(u.Roles[i].stockTicked)
		}
		u.Roles[i].StockDaily = len(u.Roles[i].StockActs) > 0
		if u.Roles[i].Role != "staff" || !slices.Contains(u.Roles[i].stockTicked, "receive") {
			u.Roles[i].StockPayLimit = nil
		}
		if ps := posts[postKey{id, u.Roles[i].BranchID}]; ps != nil {
			u.Roles[i].Posts = ps
		}
	}
	return u, nil
}

var errBadLogin = Err(http.StatusUnauthorized, "BAD_CREDENTIALS", "wrong username or password")

// PasswordCost is how hard bcrypt works on a password or an approval PIN.
// Only the tests lower it (bcrypt.MinCost, in their TestMain): under -race one
// hash at the default cost takes 0.7 s and they make thousands of accounts,
// which took most of CI's hour. Logins compare at the cost a hash was made
// with, so a lowered cost never touches real accounts.
var PasswordCost = bcrypt.DefaultCost

// dummyHash keeps login timing similar when the username does not exist. It is
// made at PasswordCost the first time it is needed, after a test has set it.
var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("not-a-real-password"), PasswordCost)
	return h
})

// Login verifies credentials and creates a server-side session for the
// store's back office.
func (a *App) Login(ctx context.Context, username, password string) (token string, u *User, err error) {
	return a.LoginTo(ctx, username, password, EntryOffice)
}

// errSecondStep: the account asks for the code from the authenticator app;
// sign in with SignInTo and SignInCode (twostep.go).
var errSecondStep = Err(http.StatusUnauthorized, "SECOND_STEP", "enter the code from the authenticator app")

// LoginTo signs in to the back office, the workbench or the platform with a
// password alone. The platform's accounts sign in only to the platform and
// nobody else does; the refusal does not say that the account exists.
// Someone without a back-office role who asks for it gets a workbench
// session. An account with two steps answers errSecondStep.
func (a *App) LoginTo(ctx context.Context, username, password, entry string) (token string, u *User, err error) {
	s, err := a.SignInTo(ctx, username, password, entry)
	if err != nil {
		return "", nil, err
	}
	if s.Step != "" {
		return "", nil, errSecondStep
	}
	return s.Token, s.User, nil
}

// TokenLogin signs the app in. The app keeps the token itself and sends it in
// a header, so the session lasts longer than a browser's.
func (a *App) TokenLogin(ctx context.Context, username, password string) (token string, u *User, expires time.Time, err error) {
	s, err := a.TokenSignIn(ctx, username, password)
	if err != nil {
		return "", nil, time.Time{}, err
	}
	if s.Step != "" {
		return "", nil, time.Time{}, errSecondStep
	}
	return s.Token, s.User, s.Expires, nil
}

// findLogin finds the account someone signs in as: by username, or by the
// verified mobile number of the account (docs/MERCHANT_SIGNUP_DESIGN.md
// §10.1). A number may be written with its calling code (+63 917 555 0123)
// or without it, as people write it at home (0917 555 0123): without one it
// is the account whose verified number ends in those digits, when only one
// does.
func (a *App) findLogin(ctx context.Context, login string) (id int64, hash string, err error) {
	name := strings.ToLower(strings.TrimSpace(login))
	err = a.DB.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE username=$1 AND active`, name).Scan(&id, &hash)
	if !isNoRows(err) {
		return id, hash, err
	}
	digits := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(name)
	if strings.HasPrefix(digits, "+") || strings.HasPrefix(digits, "00") {
		phone, perr := normalizeContactPhone(digits)
		if perr != nil {
			return 0, "", pgx.ErrNoRows
		}
		err = a.DB.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE phone=$1 AND phone_verified_at IS NOT NULL AND active`,
			phone).Scan(&id, &hash)
		return id, hash, err
	}
	local := strings.TrimLeft(digits, "0")
	if !digitsRe.MatchString(local) || len(local) < 7 {
		return 0, "", pgx.ErrNoRows
	}
	rows, err := a.DB.Query(ctx, `SELECT id, password_hash FROM users
		WHERE phone_verified_at IS NOT NULL AND active AND right(phone, length($1)) = $1 LIMIT 2`, local)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		if err := rows.Scan(&id, &hash); err != nil {
			return 0, "", err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, "", err
	}
	if n != 1 {
		return 0, "", pgx.ErrNoRows
	}
	return id, hash, nil
}

var errNoOffice = Err(http.StatusForbidden, "NO_OFFICE_ROLE", "this account can only use the staff workbench")

// SwitchEntry moves a store's sign-in between the back office and the
// workbench (docs/STAFF_ACCESS_DESIGN.md §5.4). Going to the back office asks
// for the password again, so that a workbench left open on a shared tablet
// does not open the back office; going to the workbench does not.
func (a *App) SwitchEntry(ctx context.Context, token, entry, password string) (*User, error) {
	th := hashToken(token)
	var id int64
	var cur, hash string
	err := a.DB.QueryRow(ctx, `SELECT s.user_id, s.entry, u.password_hash FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now() AND u.active`, th).Scan(&id, &cur, &hash)
	if isNoRows(err) {
		return nil, Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in")
	} else if err != nil {
		return nil, err
	}
	if cur == EntryAdmin || (entry != EntryOffice && entry != EntryWork) {
		return nil, ErrValidation("entry must be office or work")
	}
	u, err := a.loadUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if entry == EntryOffice && cur != EntryOffice {
		if !u.InOffice() {
			return nil, errNoOffice
		}
		if err := a.checkPassword(ctx, id, password); err != nil {
			return nil, err
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE sessions SET entry=$2 WHERE token_hash=$1`, th, entry); err != nil {
		return nil, err
	}
	u.Entry = entry
	return u, nil
}

// Logout ends the session and forgets the devices registered in it. A shift
// that was started from this sign-in ends with it: a signed-out rider is not
// tracked.
func (a *App) Logout(ctx context.Context, token string) error {
	th := hashToken(token)
	defer a.forgetSession(token)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `DELETE FROM sessions WHERE token_hash=$1 RETURNING user_id`, th).Scan(&userID)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		if err := signedOut(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rider_devices WHERE session_hash=$1`, th); err != nil {
			return err
		}
		var mine bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_status WHERE user_id=$1 AND on_duty AND duty_session=$2)
			OR EXISTS (SELECT 1 FROM staff_shifts WHERE user_id=$1 AND ended_at IS NULL AND NOT voided AND session=$2)`,
			userID, th).Scan(&mine); err != nil || !mine {
			return err
		}
		if err := clockOff(ctx, tx, userID, "logout", time.Now(), nil); err != nil {
			return err
		}
		branches, err := riderBranches(ctx, tx, userID)
		if err != nil {
			return err
		}
		for _, b := range branches {
			if err := notify(ctx, tx, Event{BranchID: b, RiderIDs: []int64{userID}}); err != nil {
				return err
			}
		}
		return nil
	})
}

// UserBySession reads the user and roles afresh, as every request that changes
// something does, so that a role change or deactivation takes effect
// immediately. Those that only read use UserToRead.
func (a *App) UserBySession(ctx context.Context, token string) (*User, error) {
	var id int64
	var entry string
	// the platform's sign-in ends after 12 hours without use (SEC-6)
	err := a.DB.QueryRow(ctx, `SELECT user_id, entry FROM sessions WHERE token_hash=$1 AND expires_at > now()
		AND (entry <> 'admin' OR seen_at > now() - make_interval(secs => $2))`,
		hashToken(token), AdminIdle.Seconds()).Scan(&id, &entry)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	u, err := a.loadUser(ctx, id)
	if err != nil {
		return nil, err
	}
	u.Entry = entry
	return u, nil
}

func hashPassword(pw string) (string, error) {
	if len(pw) < 8 || len(pw) > 72 {
		return "", ErrValidation("password must be 8 to 72 characters")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), PasswordCost)
	return string(b), err
}

var usernameRe = regexp.MustCompile(`^[a-z0-9_.-]{3,32}$`)

type NewUser struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Phone       string `json:"phone"`
	// Role is owner, manager, cashier or staff. The former "kitchen" and
	// "rider" roles are still accepted and become staff with matching posts.
	Role  string      `json:"role"`
	Posts []PostInput `json:"posts"`
}

func createUser(ctx context.Context, tx pgx.Tx, in NewUser, branchID int64) (int64, error) {
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if !usernameRe.MatchString(in.Username) {
		return 0, ErrValidation("username must be 3-32 chars of a-z, 0-9, _ . -")
	}
	if strings.TrimSpace(in.DisplayName) == "" {
		return 0, ErrValidation("display_name is required")
	}
	legacy := in.Role
	switch in.Role {
	case "owner", "manager", "cashier", "staff":
	case "kitchen", "rider":
		in.Role = "staff"
	default:
		return 0, ErrValidation("unknown role")
	}
	// a number written without its code is of the store's country (docs/PHONE_CHECK_DESIGN.md §5)
	if strings.TrimSpace(in.Phone) != "" {
		p, err := phoneAt(ctx, tx, branchID, in.Phone, forContact)
		if err != nil {
			return 0, err
		}
		in.Phone = p
	} else {
		in.Phone = ""
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name, phone)
		VALUES ($1,$2,$3,$4) ON CONFLICT (username) DO NOTHING RETURNING id`,
		in.Username, hash, strings.TrimSpace(in.DisplayName), in.Phone).Scan(&id)
	if isNoRows(err) {
		return 0, Err(http.StatusConflict, "USERNAME_TAKEN", "username already exists")
	} else if err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,$3)`, id, branchID, in.Role); err != nil {
		return 0, err
	}
	switch legacy {
	case "kitchen":
		if _, err = tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, station_id)
			SELECT $1, $2, 'station', id FROM kitchen_stations WHERE branch_id=$2 AND active`, id, branchID); err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind) VALUES ($1,$2,'packing')`, id, branchID)
	case "rider":
		if err = ownRidersOn(ctx, tx, branchID); err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind) VALUES ($1,$2,'rider')`, id, branchID)
	default:
		err = setPosts(ctx, tx, id, branchID, in.Posts)
	}
	return id, err
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

// EnsurePlatformAdmin creates or resets the platform admin account (used by seed and first-run setup).
func (a *App) EnsurePlatformAdmin(ctx context.Context, username, password string) error {
	username = strings.TrimSpace(username) // as BeginFeeLimits and the sign-in look for it
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO users (username, password_hash, display_name, is_platform_admin)
		VALUES ($1,$2,'Platform Admin',true)
		ON CONFLICT (username) DO UPDATE SET password_hash=EXCLUDED.password_hash, is_platform_admin=true`,
		strings.ToLower(username), hash)
	return err
}

// ownBrandIDs is the brands a person of a store (row r of user_branch_roles)
// is kept to: the limit the store set on their own role. An owner works on
// every brand, and so does whoever is in the store by a head office role
// (via): a cashier kept to one brand who is made the boss, or an area
// manager, is not held by the limit of the role they had (review 5b80f72
// B10-5). The limit stays in the row and holds again when the head office
// role ends.
const ownBrandIDs = `CASE WHEN r.role = 'owner' OR r.via IS NOT NULL THEN NULL ELSE r.brand_ids END`

// DemoPlatformAdmin makes the platform account of the demo data (cmd/seed)
// with a password and an authenticator key that anyone can read in the
// sources. An account of that name that is already there keeps its password:
// only a missing one is made, and the key is set only on an account whose
// password is the demo's (made here, now or by an earlier run) and that has
// no two steps yet. theirs reports an account that was left as it is
// (review 5b80f72 B33-1: loading the demo data on a site with a real
// administrator gave it the public password).
func (a *App) DemoPlatformAdmin(ctx context.Context, username, password, twoStepKey string) (theirs bool, err error) {
	username = strings.ToLower(username)
	hash, err := hashPassword(password)
	if err != nil {
		return false, err
	}
	tag, err := a.DB.Exec(ctx, `INSERT INTO users (username, password_hash, display_name, is_platform_admin)
		VALUES ($1,$2,'Platform Admin',true) ON CONFLICT (username) DO NOTHING`, username, hash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		var have string
		if err := a.DB.QueryRow(ctx, `SELECT password_hash FROM users WHERE username=$1`, username).Scan(&have); err != nil {
			return false, err
		}
		if bcrypt.CompareHashAndPassword([]byte(have), []byte(password)) != nil {
			return true, nil
		}
	}
	return false, a.SetTwoStepSecret(ctx, username, twoStepKey)
}

// ---- customer phone verification ----

var digitsRe = regexp.MustCompile(`^[0-9]+$`)

// splitDial splits "+639175550123" into "63" and "9175550123". No calling code
// is the start of another, so the one that fits is the only one.
func splitDial(p string) (dial, local string) {
	d := strings.TrimPrefix(p, "+")
	for n := 3; n >= 1; n-- {
		if len(d) > n && knownDial(d[:n]) {
			return d[:n], d[n:]
		}
	}
	return "", ""
}

var dialSet = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range dialCodes {
		m[d] = true
	}
	return m
}()

func knownDial(d string) bool { return dialSet[d] }

// normalizeCustomerPhone is for the number a customer logs in with: a mobile
// number that can receive the code. The pages send it with its code; one
// without is read as a number of homeCountry.
func normalizeCustomerPhone(p string) (string, error) { return phoneOf(p, homeCountry, phone.SMS) }

// normalizeContactPhone is for the number a rider calls at an address: a
// mobile or a landline.
func normalizeContactPhone(p string) (string, error) { return phoneOf(p, homeCountry, phone.Contact) }

func (a *App) otpHash(phone, code string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("otp:" + phone + ":" + code))
	return m.Sum(nil)
}

// What a texted code is for (phone_verifications.purpose). A code sent for
// one of them does not work for another.
const (
	CodeCustomer       = "customer"
	CodeMerchantSignup = "merchant_signup"
	CodePasswordReset  = "password_reset"
	CodePhoneBind      = "phone_bind"
	// a number put on an entry of the directory (docs/YELLOW_PAGES_DESIGN.md HY21)
	CodeYpPhone = "yp_phone"
)

// RequestOTP texts a 6-digit code to a phone number. ip is the caller's
// network address, for the daily cap; it is not enforced when OTPDevEcho is
// on, where every test comes from one address, unless this is the public
// sandbox (ipCapsOn). The code is returned to the
// caller only when OTPDevEcho is on (development and demos).
func (a *App) RequestOTP(ctx context.Context, phone, ip string) (devCode string, err error) {
	phone, err = normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	return a.sendCode(ctx, phone, ip, CodeCustomer, nil)
}

// sendCode texts a code for one purpose. All purposes share the limits of a
// number and of an address: a minute between codes, 10 a day for a number, 30
// a day from an address. check runs under the number's lock before the code
// is made, to refuse a number that cannot be used for the purpose.
func (a *App) sendCode(ctx context.Context, phone, ip, purpose string, check func(tx pgx.Tx) error) (devCode string, err error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	var sent int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// Serialise requests per address and per phone so the limits cannot be
		// raced: many numbers asked for at once from one address would
		// otherwise all pass the address's daily cap together. Always the
		// address first, so that two requests never wait for each other.
		if ip != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "otp-ip:"+ip); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "otp:"+phone); err != nil {
			return err
		}
		if check != nil {
			if err := check(tx); err != nil {
				return err
			}
		}
		// One that never went out (unsent) is not the number's: no minute
		// to wait, not one of its ten. It is still one the address asked
		// for, and a number is not tried more than ten times a day that way:
		// asking over and over for numbers the gateway refuses reached the
		// SMS provider every time (review 21f1e0c B09+B10+B11+B12a-14). That
		// is for the hour, not the day: the gateway down for ten minutes
		// kept a customer out until tomorrow (review d70f746 B09…B23-9).
		var recent bool
		var today, failed, fromIP int
		if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM phone_verifications WHERE phone=$1 AND NOT unsent AND created_at > now() - make_interval(secs => $2)),
			(SELECT count(*) FROM phone_verifications WHERE phone=$1 AND NOT unsent AND created_at > now() - interval '24 hours'),
			(SELECT count(*) FROM phone_verifications WHERE phone=$1 AND unsent AND created_at > now() - interval '1 hour'),
			(SELECT count(*) FROM phone_verifications WHERE ip=$3 AND ip <> '' AND created_at > now() - interval '24 hours')`,
			phone, otpResendInterval.Seconds(), ip).Scan(&recent, &today, &failed, &fromIP); err != nil {
			return err
		}
		if recent {
			return Err(http.StatusTooManyRequests, "OTP_WAIT", "please wait a minute before requesting another code")
		}
		if today >= OTPDailyPerPhone || (a.ipCapsOn() && fromIP >= OTPDailyPerIP) {
			return Err(http.StatusTooManyRequests, "OTP_DAILY_LIMIT", "too many codes today, please try again tomorrow")
		}
		if failed >= OTPDailyPerPhone {
			e := Err(http.StatusTooManyRequests, "OTP_DAILY_LIMIT", "the codes for this number could not be sent, please try again in an hour")
			e.Details = map[string]any{"retry": "hour"}
			return e
		}
		// A new code ends the ones before it: an older code must not come
		// back to life once the newer one has been used.
		if _, err := tx.Exec(ctx, `UPDATE phone_verifications SET consumed_at = now()
			WHERE phone=$1 AND purpose=$2 AND consumed_at IS NULL`, phone, purpose); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO phone_verifications (phone, code_hash, expires_at, ip, purpose) VALUES ($1,$2,$3,$4,$5)
			RETURNING id`, phone, a.otpHash(phone, code), time.Now().Add(otpTTL), ip, purpose).Scan(&sent)
	})
	if err != nil {
		return "", err
	}
	msg := fmt.Sprintf("验证码 %s，5 分钟内有效。Your verification code is %s, valid for 5 minutes.", code, code)
	switch purpose {
	case CodeMerchantSignup:
		msg = fmt.Sprintf("开店验证码 %s，5 分钟内有效。Your code to open your store is %s, valid for 5 minutes.", code, code)
	case CodePasswordReset:
		msg = fmt.Sprintf("重设密码验证码 %s，5 分钟内有效，不是你本人操作请忽略。Your password reset code is %s, valid for 5 minutes. Ignore it if you did not ask.", code, code)
	case CodePhoneBind:
		msg = fmt.Sprintf("绑定手机号验证码 %s，5 分钟内有效。Your code to add this number to your account is %s, valid for 5 minutes.", code, code)
	case CodeYpPhone:
		msg = fmt.Sprintf("黄页验证电话的验证码 %s，5 分钟内有效，不是你本人操作请忽略。Your code to check this number for a directory entry is %s, valid for 5 minutes. Ignore it if you did not ask.", code, code)
	}
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		log.Printf("verification code: send: %v", err)
		// a code that never went out is not counted against the number: no
		// minute to wait, not one of the day's ten (review 5b80f72 B12a-12).
		// Its row stays, marked: it is one of those the address asked for.
		if _, derr := a.DB.Exec(ctx, `UPDATE phone_verifications SET unsent = true, consumed_at = now() WHERE id=$1`, sent); derr != nil {
			log.Printf("verification code: mark the unsent: %v", derr)
		}
		return "", Err(http.StatusBadGateway, "SMS_FAILED", "the code could not be sent")
	}
	if a.echoCode(purpose) {
		return code, nil
	}
	return "", nil
}

// echoCode: a code texted for this purpose is also given back to the caller
// (OTP_DEV_ECHO: development and demos). On the open API's sandbox, on the
// internet, only a new store's: a code for an account that is already
// someone's (a new password, signing in, adding a number) would let anyone
// who knows the number take it over (review a8647ba F-3).
func (a *App) echoCode(purpose string) bool {
	return a.OTPDevEcho && (!a.OpenSandbox || purpose == CodeMerchantSignup)
}

// ipCapsOn: the daily caps of an address (stores opened, codes sent) hold.
// Tests and demos with OTPDevEcho come from one address and go without;
// the sandbox echoes codes too but is on the internet, so it keeps them
// (review a8647ba F-4).
func (a *App) ipCapsOn() bool {
	return !a.OTPDevEcho || a.OpenSandbox
}

var errBadCode = Err(http.StatusUnprocessableEntity, "OTP_INVALID", "the code is wrong or expired")

// useCode checks the latest code of a number for a purpose and uses it up.
// A wrong code counts an attempt and answers false; the caller must commit
// the transaction anyway, so that five wrong attempts void the code.
func (a *App) useCode(ctx context.Context, tx pgx.Tx, phone, code, purpose string) (bool, error) {
	var id int64
	var hash []byte
	var attempts int
	err := tx.QueryRow(ctx, `SELECT id, code_hash, attempts FROM phone_verifications
		WHERE phone=$1 AND purpose=$2 AND consumed_at IS NULL AND expires_at > now()
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, phone, purpose).Scan(&id, &hash, &attempts)
	if isNoRows(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if attempts >= otpMaxAttempts {
		return false, nil
	}
	if !hmac.Equal(hash, a.otpHash(phone, strings.TrimSpace(code))) {
		_, err := tx.Exec(ctx, `UPDATE phone_verifications SET attempts = attempts + 1 WHERE id=$1`, id)
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE phone_verifications SET consumed_at = now() WHERE id=$1`, id)
	return err == nil, err
}

// OTPSentToday is how many verification codes were texted in the last 24
// hours; one that never went out is none (review d70f746 B09…B23-11).
func (a *App) OTPSentToday(ctx context.Context) (n int, err error) {
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM phone_verifications WHERE NOT unsent AND created_at > now() - interval '24 hours'`).Scan(&n)
	return n, err
}

// VerifyOTP checks the latest code for the phone and, on success, logs the
// customer in: the account is created the first time, and earlier orders of
// that phone join it. Five wrong attempts void the code.
func (a *App) VerifyOTP(ctx context.Context, phone, code string) (token string, normalized string, err error) {
	phone, err = normalizeCustomerPhone(phone)
	if err != nil {
		return "", "", err
	}
	var result error
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		ok, err := a.useCode(ctx, tx, phone, code, CodeCustomer)
		if err != nil || !ok {
			result = errBadCode
			return err
		}
		// new is who never signed in, not who has no row yet: staff keeping
		// the change of an order, taking a top-up or handing over a pack make
		// the row of a customer who then signs in for the first time
		// (docs/COUPON_DESIGN.md §13.2, review d70f746 B35+B41-2)
		var customerID int64
		var isNew bool
		if err := tx.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1)
			ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id, last_login_at IS NULL`, phone).Scan(&customerID, &isNew); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customers SET last_login_at = now() WHERE id=$1`, customerID); err != nil {
			return err
		}
		if err := a.carryStops(ctx, tx, customerID, phone); err != nil {
			return err
		}
		if isNew {
			if err := giftNewCustomer(ctx, tx, customerID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET customer_id=$1 WHERE customer_phone=$2 AND customer_id IS NULL`,
			customerID, phone); err != nil {
			return err
		}
		var th []byte
		token, th = newToken()
		_, err = tx.Exec(ctx, `INSERT INTO customer_sessions (token_hash, phone, customer_id, expires_at) VALUES ($1,$2,$3,$4)`,
			th, phone, customerID, time.Now().Add(CustomerSessionTTL))
		return err
	})
	if err != nil {
		return "", "", err
	}
	if result != nil {
		return "", "", result
	}
	return token, phone, nil
}

// Customer is a logged-in customer.
type Customer struct {
	ID    int64  `json:"id"`
	Phone string `json:"phone"`
}

// CustomerBySession returns the customer a session token belongs to. Sessions
// from before accounts existed get their account here.
func (a *App) CustomerBySession(ctx context.Context, token string) (*Customer, error) {
	var c Customer
	var id *int64
	var ops bool
	err := a.DB.QueryRow(ctx, `SELECT s.customer_id, s.phone, coalesce(c.ops_at IS NOT NULL, false) FROM customer_sessions s
		LEFT JOIN customers c ON c.id = s.customer_id WHERE s.token_hash=$1 AND s.expires_at > now()`,
		hashToken(token)).Scan(&id, &c.Phone, &ops)
	if isNoRows(err) {
		return nil, Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "verify your phone number first")
	} else if err != nil {
		return nil, err
	}
	// an account of the platform signs in nowhere: whatever a session of it
	// asks of the customers' pages is refused, all of it in this one place
	// (docs/OPS_API_DESIGN.md YY11, YY15)
	if ops || strings.HasPrefix(c.Phone, "ops:") {
		return nil, ErrOpsNotAllowed
	}
	if id != nil {
		c.ID = *id
		return &c, nil
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1)
			ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id`, c.Phone).Scan(&c.ID); err != nil {
			return err
		}
		if err := a.carryStops(ctx, tx, c.ID, c.Phone); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE customer_sessions SET customer_id=$1 WHERE token_hash=$2`, c.ID, hashToken(token))
		return err
	})
	return &c, err
}

// CustomerPhone returns the verified phone for a customer session token.
func (a *App) CustomerPhone(ctx context.Context, token string) (string, error) {
	c, err := a.CustomerBySession(ctx, token)
	if err != nil {
		return "", err
	}
	return c.Phone, nil
}

// CustomerLogout ends one customer session.
func (a *App) CustomerLogout(ctx context.Context, token string) error {
	_, err := a.DB.Exec(ctx, `DELETE FROM customer_sessions WHERE token_hash=$1`, hashToken(token))
	return err
}

// touchCustomerSessions keeps a customer who orders logged in for another 30 days.
func touchCustomerSessions(ctx context.Context, tx pgx.Tx, phone string) error {
	_, err := tx.Exec(ctx, `UPDATE customer_sessions SET expires_at=$2 WHERE phone=$1 AND expires_at > now()`,
		phone, time.Now().Add(CustomerSessionTTL))
	return err
}
