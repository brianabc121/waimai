package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// New stores and the platform's checks on them (docs/MERCHANT_SIGNUP_DESIGN.md
// §8, §9): the self-service sign-up's settings, what a store may do in its
// first weeks, the warning signs raised for the platform, and stores that
// never open. Nothing here touches an amount or a balance: stored value is
// only kept from being offered (a switch on the entry points).

// SignupSettings are the platform's settings of the self-service sign-up
// (§9.4), one row of signup_settings.
type SignupSettings struct {
	Enabled bool `json:"enabled"`
	// Approval: auto (the owner opens the store) or platform (the owner asks
	// and the platform agrees, §8.6).
	Approval string `json:"approval"`
	// Countries are where stores may be opened, by the number's country and
	// the store's; empty is everywhere.
	Countries []string `json:"countries"`
	PerIPDay  int      `json:"per_ip_day"`
	NewDays   int      `json:"new_days"`
	// a new store's limits (§8.2)
	NewSMSDay      int  `json:"new_sms_day"`
	NewVisionDay   int  `json:"new_vision_day"`
	NewStaffMax    int  `json:"new_staff_max"`
	NewUploadMB    int  `json:"new_upload_mb"`
	NewStoredValue bool `json:"new_stored_value"`
	// ReportHide is how many reports take a new store off the mall.
	ReportHide  int      `json:"report_hide"`
	ArchiveDays int      `json:"archive_days"`
	Brands      []string `json:"brands"`
	// OTPAlertDay is the number of codes texted on the whole platform in 24
	// hours that calls for a look (and turns on the human check).
	OTPAlertDay int       `json:"otp_alert_day"`
	Contact     string    `json:"contact"`
	UpdatedAt   time.Time `json:"updated_at"`
	UpdatedBy   string    `json:"updated_by"`
}

func defaultSignupSettings() *SignupSettings {
	return &SignupSettings{Enabled: true, Approval: "auto", Countries: []string{}, PerIPDay: 3, NewDays: 30, NewSMSDay: 50,
		NewVisionDay: 20, NewStaffMax: 10, NewUploadMB: 500, ReportHide: 2, ArchiveDays: 90, Brands: []string{}, OTPAlertDay: 2000}
}

func readSignupSettings(ctx context.Context, q Querier) (*SignupSettings, error) {
	s := &SignupSettings{}
	err := q.QueryRow(ctx, `SELECT s.enabled, s.approval, s.countries, s.per_ip_day, s.new_days, s.new_sms_day, s.new_vision_day,
		s.new_staff_max, s.new_upload_mb, s.new_stored_value, s.report_hide, s.archive_days, s.brands, s.otp_alert_day, s.contact,
		s.updated_at, coalesce(nullif(u.display_name, ''), u.username, '')
		FROM signup_settings s LEFT JOIN users u ON u.id = s.updated_by`).
		Scan(&s.Enabled, &s.Approval, &s.Countries, &s.PerIPDay, &s.NewDays, &s.NewSMSDay, &s.NewVisionDay, &s.NewStaffMax,
			&s.NewUploadMB, &s.NewStoredValue, &s.ReportHide, &s.ArchiveDays, &s.Brands, &s.OTPAlertDay, &s.Contact,
			&s.UpdatedAt, &s.UpdatedBy)
	if isNoRows(err) {
		return defaultSignupSettings(), nil
	}
	if err != nil {
		return nil, err
	}
	if s.Countries == nil {
		s.Countries = []string{}
	}
	if s.Brands == nil {
		s.Brands = []string{}
	}
	return s, nil
}

func (s *SignupSettings) clean() error {
	if s.Approval != "auto" && s.Approval != "platform" {
		return ErrValidation("approval must be auto or platform")
	}
	seen := map[string]bool{}
	countries := []string{}
	for _, c := range s.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || seen[c] {
			continue
		}
		if _, ok := dialCodes[c]; !ok {
			return ErrValidation("unknown country " + c)
		}
		seen[c] = true
		countries = append(countries, c)
	}
	sort.Strings(countries)
	s.Countries = countries
	for _, r := range []struct {
		v      int
		lo, hi int
		name   string
	}{{s.PerIPDay, 1, 1000, "per_ip_day"}, {s.NewDays, 1, 365, "new_days"}, {s.NewSMSDay, 0, 100000, "new_sms_day"},
		{s.NewVisionDay, 0, 10000, "new_vision_day"}, {s.NewStaffMax, 0, 10000, "new_staff_max"},
		{s.NewUploadMB, 1, 1000000, "new_upload_mb"}, {s.ReportHide, 1, 100, "report_hide"},
		{s.ArchiveDays, 14, 3650, "archive_days"}, {s.OTPAlertDay, 1, 10000000, "otp_alert_day"}} {
		if r.v < r.lo || r.v > r.hi {
			return ErrValidation(fmt.Sprintf("%s must be from %d to %d", r.name, r.lo, r.hi))
		}
	}
	brands := []string{}
	seenBrand := map[string]bool{}
	for _, b := range s.Brands {
		b = strings.TrimSpace(b)
		k := strings.ToLower(b)
		if b == "" || seenBrand[k] {
			continue
		}
		if utf8.RuneCountInString(b) > 40 {
			return ErrValidation("a brand name is at most 40 characters")
		}
		seenBrand[k] = true
		brands = append(brands, b)
	}
	if len(brands) > 500 {
		return ErrValidation("at most 500 brand names")
	}
	s.Brands = brands
	s.Contact = strings.TrimSpace(s.Contact)
	if utf8.RuneCountInString(s.Contact) > 200 {
		return ErrValidation("the contact is at most 200 characters")
	}
	return nil
}

// AdminSignupSettings is the "self-service sign-up" tab of the merchants page.
func (a *App) AdminSignupSettings(ctx context.Context) (*SignupSettings, error) {
	return readSignupSettings(ctx, a.DB)
}

func (a *App) AdminSaveSignupSettings(ctx context.Context, actor AdminActor, in SignupSettings) (*SignupSettings, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO signup_settings (id) VALUES (true) ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE signup_settings SET enabled=$1, approval=$2, countries=$3, per_ip_day=$4, new_days=$5,
			new_sms_day=$6, new_vision_day=$7, new_staff_max=$8, new_upload_mb=$9, new_stored_value=$10, report_hide=$11,
			archive_days=$12, brands=$13, otp_alert_day=$14, contact=$15, updated_by=$16, updated_at=now()`,
			in.Enabled, in.Approval, in.Countries, in.PerIPDay, in.NewDays, in.NewSMSDay, in.NewVisionDay, in.NewStaffMax,
			in.NewUploadMB, in.NewStoredValue, in.ReportHide, in.ArchiveDays, in.Brands, in.OTPAlertDay, in.Contact, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "signup.settings", "settings", 0, map[string]any{"enabled": in.Enabled,
			"approval": in.Approval, "countries": in.Countries, "per_ip_day": in.PerIPDay, "new_days": in.NewDays,
			"new_sms_day": in.NewSMSDay, "new_vision_day": in.NewVisionDay, "new_staff_max": in.NewStaffMax,
			"new_upload_mb": in.NewUploadMB, "new_stored_value": in.NewStoredValue, "report_hide": in.ReportHide,
			"archive_days": in.ArchiveDays, "brands": len(in.Brands), "otp_alert_day": in.OTPAlertDay})
	})
	if err != nil {
		return nil, err
	}
	return readSignupSettings(ctx, a.DB)
}

// phoneAllowed says whether a number's country may open stores.
func (s *SignupSettings) phoneAllowed(phone string) bool {
	if len(s.Countries) == 0 {
		return true
	}
	for _, c := range s.Countries {
		if phoneIn(phone, c) {
			return true
		}
	}
	return false
}

func (s *SignupSettings) countryAllowed(cc string) bool {
	return len(s.Countries) == 0 || slices.Contains(s.Countries, strings.ToUpper(strings.TrimSpace(cc)))
}

var (
	errSignupClosed  = Err(http.StatusForbidden, "SIGNUP_CLOSED", "opening a store yourself is paused for now, please contact us")
	errSignupCountry = Err(http.StatusUnprocessableEntity, "SIGNUP_COUNTRY", "stores cannot be opened in this country yet")
)

// SignupRobot records a sign-up thrown away as a robot's, for the
// platform's numbers (§9.4).
func (a *App) SignupRobot(ctx context.Context, ip, device string) {
	device = truncate(device, 64)
	if _, err := a.DB.Exec(ctx, `INSERT INTO signup_attempts (ip, device, outcome) VALUES ($1,$2,'robot')`, ip, device); err != nil {
		log.Printf("sign-up: record a robot: %v", err)
	}
}

// SignupConfig is what the sign-up page knows before anything is typed.
type SignupConfig struct {
	Open    bool   `json:"open"`
	Contact string `json:"contact,omitempty"`
	// Countries are where stores may be opened; empty is everywhere.
	Countries []string `json:"countries"`
	// Approval: opening the store waits for the platform.
	Approval bool `json:"approval"`
	// CaptchaKey is the human check's site key, when the platform set one up.
	CaptchaKey string `json:"captcha_key,omitempty"`
	// HireOnlyOff are the countries where a merchant may not sign up only to
	// hire (docs/OPEN_HIRING_DESIGN.md §4.3): the platform turned it or the
	// jobs off there.
	HireOnlyOff []string `json:"hire_only_off"`
	// HomesOnlyOff are the countries where homes are not open, so a real
	// estate agent cannot sign up there (docs/HOMES_DESIGN.md FY55)
	HomesOnlyOff []string `json:"homes_only_off"`
}

func (a *App) SignupConfig(ctx context.Context) (*SignupConfig, error) {
	s, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	site, secret := a.turnstileKeys()
	out := &SignupConfig{Open: s.Enabled, Countries: s.Countries, Approval: s.Approval == "platform"}
	if !s.Enabled {
		out.Contact = s.Contact
	}
	if site != "" && secret != "" {
		out.CaptchaKey = site
	}
	if err := a.loadChannels(ctx); err != nil {
		return nil, err
	}
	out.HireOnlyOff = []string{}
	chanCache.mu.Lock()
	for code, c := range chanCache.countries {
		if !c.HireOnlySignup || !c.JobsOn {
			out.HireOnlyOff = append(out.HireOnlyOff, code)
		}
	}
	chanCache.mu.Unlock()
	slices.Sort(out.HireOnlyOff)
	out.HomesOnlyOff = []string{}
	rows, err := a.DB.Query(ctx, `SELECT country_code FROM house_countries WHERE mode <> 'open' ORDER BY country_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cc string
		if err := rows.Scan(&cc); err != nil {
			return nil, err
		}
		out.HomesOnlyOff = append(out.HomesOnlyOff, cc)
	}
	return out, rows.Err()
}

// ---- a new store (§8.2) ----

// newStoreSQL is the condition on merchants m of being in the time as a new
// store: signed up themselves, within new_until, and not yet looked at by
// the platform.
const newStoreSQL = `(m.source = 'self' AND m.reviewed_at IS NULL AND coalesce(m.new_until > now(), false) AND m.deleted_at IS NULL)`

// selfStoreReadySQL is what a store that signed up itself needs to be in the
// mall (§8.4), on branches b: where it is, a delivery area when it
// delivers, five items on sale, a logo and a cover.
const selfStoreReadySQL = `(b.lat IS NOT NULL
	AND b.logo_url <> '' AND b.cover_url <> ''
	AND (NOT b.delivery_enabled OR EXISTS (SELECT 1 FROM delivery_zones z WHERE z.branch_id = b.id AND z.active AND z.polygon IS NOT NULL))
	AND (SELECT count(*) FROM menu_items i WHERE i.branch_id = b.id AND NOT i.archived AND i.published AND i.price > 0) >= 5)`

// newStore is the time as a new store of a store, with the limits that
// apply; nil for a store that is not new.
type newStore struct {
	merchantID int64
	until      time.Time
	set        *SignupSettings
}

func newStoreOf(ctx context.Context, q Querier, branchID int64) (*newStore, error) {
	ns := &newStore{}
	err := q.QueryRow(ctx, `SELECT m.id, m.new_until FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.id=$1 AND `+newStoreSQL, branchID).Scan(&ns.merchantID, &ns.until)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if ns.set, err = readSignupSettings(ctx, q); err != nil {
		return nil, err
	}
	return ns, nil
}

// errNewStore is what a limit of the time as a new store answers. The page
// says it in the store's language from kind and the numbers.
func (ns *newStore) err(kind string, limit int) error {
	return ErrD(http.StatusConflict, "NEW_STORE_LIMIT", fmt.Sprintf("a new store may not do this until %s (%s)",
		ns.until.Format("2006-01-02"), kind), map[string]any{"kind": kind, "limit": limit, "until": ns.until})
}

// NewStoreLimits is what the back office shows a new store of its limits.
type NewStoreLimits struct {
	Until       time.Time `json:"until"`
	SMSDay      int       `json:"sms_day"`
	SMSToday    int       `json:"sms_today"`
	VisionDay   int       `json:"vision_day"`
	StaffMax    int       `json:"staff_max"`
	Staff       int       `json:"staff"`
	UploadMB    int       `json:"upload_mb"`
	UploadUsed  int64     `json:"upload_used"` // bytes
	StoredValue bool      `json:"stored_value"`
}

func newStoreLimits(ctx context.Context, q Querier, branchID int64) (*NewStoreLimits, error) {
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return nil, err
	}
	l := &NewStoreLimits{Until: ns.until, SMSDay: ns.set.NewSMSDay, VisionDay: ns.set.NewVisionDay, StaffMax: ns.set.NewStaffMax,
		UploadMB: ns.set.NewUploadMB, StoredValue: ns.set.NewStoredValue}
	if err := q.QueryRow(ctx, `SELECT
			coalesce((SELECT d.sent FROM store_sms_days d JOIN branches b ON b.id = d.branch_id
				WHERE d.branch_id=$1 AND d.day = (now() AT TIME ZONE b.timezone)::date), 0),
			(SELECT count(DISTINCT r.user_id) FROM user_branch_roles r JOIN users u ON u.id = r.user_id
				JOIN branches b ON b.id = r.branch_id WHERE b.merchant_id=$2 AND r.role <> 'owner' AND u.deleted_at IS NULL)`,
		branchID, ns.merchantID).Scan(&l.SMSToday, &l.Staff); err != nil {
		return nil, err
	}
	if l.UploadUsed, err = storeBytes(ctx, q, branchID); err != nil {
		return nil, err
	}
	return l, nil
}

// storeTextOK counts a text a store is about to send a customer (an order
// update, a queue call, a chat reminder). A new store stops at its daily
// cap: false means do not send, and the platform sees the store hit it.
func storeTextOK(ctx context.Context, q Querier, branchID int64) (bool, error) {
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return err == nil, err
	}
	var sent int
	err = q.QueryRow(ctx, `INSERT INTO store_sms_days (branch_id, day, sent)
		SELECT b.id, (now() AT TIME ZONE b.timezone)::date, 1 FROM branches b WHERE b.id=$1 AND $2 > 0
		ON CONFLICT (branch_id, day) DO UPDATE SET sent = store_sms_days.sent + 1 WHERE store_sms_days.sent < $2
		RETURNING sent`, branchID, ns.set.NewSMSDay).Scan(&sent)
	if err == nil {
		return true, nil
	}
	if !isNoRows(err) {
		return false, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO store_sms_days (branch_id, day, refused)
		SELECT b.id, (now() AT TIME ZONE b.timezone)::date, 1 FROM branches b WHERE b.id=$1
		ON CONFLICT (branch_id, day) DO UPDATE SET refused = store_sms_days.refused + 1`, branchID); err != nil {
		return false, err
	}
	return false, raiseFlag(ctx, q, ns.merchantID, "sms_cap", fmt.Sprintf("%d", ns.set.NewSMSDay))
}

// visionLimitFor is how many pictures the store may have read in 24 hours:
// fewer for a new store.
func (a *App) visionLimitFor(ctx context.Context, q Querier, branchID int64) (int, error) {
	n := a.visionDailyLimit()
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return n, err
	}
	return min(n, ns.set.NewVisionDay), nil
}

// checkNewStoreStaff refuses another member of staff beyond a new store's cap.
func checkNewStoreStaff(ctx context.Context, q Querier, branchID int64) error {
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return err
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(DISTINCT r.user_id) FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		JOIN branches b ON b.id = r.branch_id WHERE b.merchant_id=$1 AND r.role <> 'owner' AND u.deleted_at IS NULL`,
		ns.merchantID).Scan(&n); err != nil {
		return err
	}
	if n >= ns.set.NewStaffMax {
		return ns.err("staff", ns.set.NewStaffMax)
	}
	return nil
}

// storeBytes is what a store keeps in files: its uploads to the object store
// (not what customers sent it),
// and pictures and videos kept in the database.
func storeBytes(ctx context.Context, q Querier, branchID int64) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT
		coalesce((SELECT sum(size) FROM uploads WHERE branch_id=$1 AND state IN ('pending', 'ready') AND actor_type NOT IN ('move', 'customer') AND kind <> 'rider_media'), 0)
		+ coalesce((SELECT sum(octet_length(content)) FROM store_images WHERE branch_id=$1 AND object IS NULL), 0)
		+ coalesce((SELECT sum(size) FROM store_media WHERE branch_id=$1 AND object IS NULL), 0)`, branchID).Scan(&n)
	return n, err
}

// checkNewStoreUpload refuses a file that would take a new store past its
// total.
func checkNewStoreUpload(ctx context.Context, q Querier, branchID, size int64) error {
	if branchID == 0 {
		return nil
	}
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return err
	}
	used, err := storeBytes(ctx, q, branchID)
	if err != nil {
		return err
	}
	if used+size > int64(ns.set.NewUploadMB)<<20 {
		return ns.err("upload", ns.set.NewUploadMB)
	}
	return nil
}

// checkNewStoreStored refuses stored value (a top-up campaign, a top-up) in a
// new store, unless the platform allows it (§16 Q6).
func checkNewStoreStored(ctx context.Context, q Querier, branchID int64) error {
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil || ns.set.NewStoredValue {
		return err
	}
	return ns.err("stored", 0)
}

// ---- warning signs (§8.3) ----

var flagKinds = []string{"same_ip", "brand", "phone_country", "repeat", "reported", "sms_cap", "cancels", "idle"}

// raiseFlag marks a merchant for the platform; one open sign of each kind.
func raiseFlag(ctx context.Context, q Querier, merchantID int64, kind, detail string) error {
	if utf8.RuneCountInString(detail) > 500 {
		detail = string([]rune(detail)[:500])
	}
	_, err := q.Exec(ctx, `INSERT INTO merchant_flags (merchant_id, kind, detail) VALUES ($1,$2,$3)
		ON CONFLICT (merchant_id, kind) WHERE cleared_at IS NULL DO NOTHING`, merchantID, kind, detail)
	return err
}

// brandHit is the well-known name a store's name contains, "" for none.
func brandHit(name string, brands []string) string {
	n := strings.ToLower(strings.Join(strings.Fields(name), ""))
	for _, b := range brands {
		k := strings.ToLower(strings.Join(strings.Fields(b), ""))
		if k != "" && strings.Contains(n, k) {
			return b
		}
	}
	return ""
}

// signupFlags raises the signs a sign-up shows at once: many stores from one
// address, a well-known name, a number from another country, and an address
// or browser that had a store taken down.
func signupFlags(ctx context.Context, tx pgx.Tx, merchantID int64, set *SignupSettings, name, phone, country, ip, device string) error {
	if ip != "" {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM signup_attempts WHERE ip=$1 AND outcome='created'
			AND at > now() - interval '24 hours'`, ip).Scan(&n); err != nil {
			return err
		}
		if n >= 3 {
			if err := raiseFlag(ctx, tx, merchantID, "same_ip", fmt.Sprintf("%d", n)); err != nil {
				return err
			}
		}
	}
	if b := brandHit(name, set.Brands); b != "" {
		if err := raiseFlag(ctx, tx, merchantID, "brand", b); err != nil {
			return err
		}
	}
	if country != "" && !phoneIn(phone, country) {
		if err := raiseFlag(ctx, tx, merchantID, "phone_country", country); err != nil {
			return err
		}
	}
	var before string
	err := tx.QueryRow(ctx, `SELECT m.name FROM merchants m WHERE m.id <> $1 AND m.source = 'self'
		AND ((m.signup_ip = $2 AND $2 <> '') OR (m.signup_device = $3 AND $3 <> ''))
		AND (m.archived_at IS NOT NULL OR m.status = 'suspended' OR m.deleted_at IS NOT NULL)
		ORDER BY m.id DESC LIMIT 1`, merchantID, ip, device).Scan(&before)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return raiseFlag(ctx, tx, merchantID, "repeat", before)
}

// afterStoreReport takes a new store off the mall once enough customers
// reported it (§8.4); the platform can put it back.
func afterStoreReport(ctx context.Context, q Querier, branchID int64) error {
	ns, err := newStoreOf(ctx, q, branchID)
	if err != nil || ns == nil {
		return err
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM store_reports r JOIN branches b ON b.id = r.branch_id
		WHERE b.merchant_id=$1`, ns.merchantID).Scan(&n); err != nil {
		return err
	}
	if n < ns.set.ReportHide {
		return nil
	}
	if _, err := q.Exec(ctx, `UPDATE branches SET mall_hidden=true WHERE merchant_id=$1 AND NOT mall_hidden AND deleted_at IS NULL`,
		ns.merchantID); err != nil {
		return err
	}
	return raiseFlag(ctx, q, ns.merchantID, "reported", fmt.Sprintf("%d", n))
}

// ---- the platform's look at new stores (§9.2) ----

type MerchantFlag struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Detail    string     `json:"detail"`
	CreatedAt time.Time  `json:"created_at"`
	ClearedAt *time.Time `json:"cleared_at,omitempty"`
	ClearedBy string     `json:"cleared_by,omitempty"`
}

// NewStoreRow is one line of the new stores the platform looks at.
type NewStoreRow struct {
	MerchantID  int64      `json:"merchant_id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Archived    bool       `json:"archived"`
	BranchID    int64      `json:"branch_id"`
	BranchName  string     `json:"branch_name"`
	Slug        string     `json:"slug"`
	Currency    string     `json:"currency"`
	Country     string     `json:"country"`
	CountryCode string     `json:"country_code"`
	Phone       string     `json:"phone"` // the middle hidden
	CreatedAt   time.Time  `json:"created_at"`
	NewUntil    *time.Time `json:"new_until"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	OpenedAt    *time.Time `json:"opened_at"`
	// OpenRequestedAt: the owner asked to open, and the platform's agreement is needed.
	OpenRequestedAt *time.Time `json:"open_requested_at"`
	MallListed      bool       `json:"mall_listed"`
	MallHidden      bool       `json:"mall_hidden"`
	// what the store sells, where the owner came from to sign up, and the
	// pictures customers see
	BusinessType string `json:"business_type"`
	SignupFrom   string `json:"signup_from"`
	// HireOnly: it signed up only to hire (docs/OPEN_HIRING_DESIGN.md §4.3)
	HireOnly bool `json:"hire_only"`
	// HomesOnly: a real estate agent who only lists homes (docs/HOMES_DESIGN.md FY55)
	HomesOnly bool   `json:"homes_only"`
	LogoURL   string `json:"logo_url"`
	CoverURL  string `json:"cover_url"`
	// Done of Total steps of the opening guide; Next is where the store is stuck.
	Done    int            `json:"done"`
	Total   int            `json:"total"`
	Next    string         `json:"next"`
	Items   int            `json:"items"`
	Orders  int            `json:"orders"`
	Reports int            `json:"reports"`
	Flags   []MerchantFlag `json:"flags"`
}

type NewStoreFilter struct {
	Q string
	// Show: "" every new store, flagged (with an open warning sign), opened,
	// preparing (not open yet), requested (waiting to be let open) or
	// reviewed (the platform looked in the last 30 days).
	Show string
	Page
}

type NewStoreList struct {
	Items  []NewStoreRow  `json:"items"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	// Today: the cards on top of the list (§9.3).
	Today OpeningCounts `json:"today"`
}

// nsStoreOrder picks the store a new merchant's row shows: one that asked
// to open and waits for the platform first, else the first store. A
// second store opened from the head office asks too, and its row must show
// it with the approve button (review 5b80f72 B12b-4).
const nsStoreOrder = `ORDER BY (b.open_requested_at IS NOT NULL AND b.opened_at IS NULL) DESC, b.id`

// newStoreListSQL selects the merchants that signed up themselves, with
// the store nsStoreOrder picks; newStoreShow narrows them to one tab.
const newStoreListSQL = `FROM merchants m
	JOIN LATERAL (SELECT * FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL ` + nsStoreOrder + ` LIMIT 1) b ON true
	WHERE m.source = 'self' AND m.deleted_at IS NULL
		AND ($1 = '' OR m.name ILIKE $1 OR (length($P) >= 3 AND m.contact_phone LIKE '%' || $P || '%') OR b.name ILIKE $1 OR b.slug ILIKE $1)`

const (
	nsFlagged   = `EXISTS (SELECT 1 FROM merchant_flags f WHERE f.merchant_id = m.id AND f.cleared_at IS NULL)`
	nsRequested = `(b.open_requested_at IS NOT NULL AND b.opened_at IS NULL)`
	nsReviewed  = `(m.reviewed_at > now() - interval '30 days')`
)

const newStoreShow = `(($2 = '' AND ` + newStoreSQL + `)
	OR ($2 = 'flagged' AND ` + newStoreSQL + ` AND ` + nsFlagged + `)
	OR ($2 = 'opened' AND ` + newStoreSQL + ` AND b.opened_at IS NOT NULL)
	OR ($2 = 'preparing' AND ` + newStoreSQL + ` AND b.opened_at IS NULL)
	OR ($2 = 'requested' AND ` + nsRequested + `)
	OR ($2 = 'reviewed' AND ` + nsReviewed + `))`

func (a *App) AdminNewStores(ctx context.Context, f NewStoreFilter) (*NewStoreList, error) {
	switch f.Show {
	case "", "flagged", "opened", "preparing", "requested", "reviewed":
	default:
		return nil, ErrValidation("show must be flagged, opened, preparing, requested or reviewed")
	}
	pat, ph := like(f.Q), phoneLook(f.Q)
	out := &NewStoreList{Items: []NewStoreRow{}}
	var all, flagged, opened, preparing, requested, reviewed, todo int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+newStoreSQL+`),
		count(*) FILTER (WHERE `+newStoreSQL+` AND `+nsFlagged+`),
		count(*) FILTER (WHERE `+newStoreSQL+` AND b.opened_at IS NOT NULL),
		count(*) FILTER (WHERE `+newStoreSQL+` AND b.opened_at IS NULL),
		count(*) FILTER (WHERE `+nsRequested+`),
		count(*) FILTER (WHERE `+nsReviewed+`),
		count(*) FILTER (WHERE (`+newStoreSQL+` AND `+nsFlagged+`) OR `+nsRequested+`) `+strings.ReplaceAll(newStoreListSQL, "$P", "$2"), pat, ph).
		Scan(&all, &flagged, &opened, &preparing, &requested, &reviewed, &todo); err != nil {
		return nil, err
	}
	// todo: what waits for the platform, the number on the sidebar
	out.Counts = map[string]int{"all": all, "flagged": flagged, "opened": opened, "preparing": preparing,
		"requested": requested, "reviewed": reviewed, "todo": todo}
	out.Total = out.Counts[cmp.Or(f.Show, "all")]
	var err error
	if out.Today, err = openingCounts(ctx, a.DB); err != nil {
		return nil, err
	}
	limit, offset := f.limitOffset()
	// those with a warning sign first, then those waiting to open, then the
	// ones that opened last
	rows, err := a.DB.Query(ctx, `SELECT m.id, b.id `+strings.ReplaceAll(newStoreListSQL, "$P", "$5")+` AND `+newStoreShow+`
		ORDER BY `+nsFlagged+` DESC, `+nsRequested+` DESC, b.opened_at DESC NULLS LAST, m.id DESC
		LIMIT $3 OFFSET $4`, pat, f.Show, limit, offset, ph)
	if err != nil {
		return nil, err
	}
	type pick struct{ merchant, branch int64 }
	picks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pick, error) {
		var p pick
		return p, r.Scan(&p.merchant, &p.branch)
	})
	if err != nil {
		return nil, err
	}
	for _, p := range picks {
		row, err := a.newStoreRow(ctx, p.merchant, p.branch)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, *row)
	}
	return out, nil
}

func (a *App) newStoreRow(ctx context.Context, merchantID, branchID int64) (*NewStoreRow, error) {
	r := &NewStoreRow{Flags: []MerchantFlag{}}
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT m.id, m.name, `+merchantStatus+`, m.archived_at IS NOT NULL, b.id, b.name, b.slug, b.currency,
			b.country, b.country_code, m.contact_phone, m.created_at, m.new_until, m.reviewed_at, b.opened_at, b.open_requested_at,
			b.mall_listed, b.mall_hidden, b.business_type, m.signup_from, 'hire' = ANY (b.service_modes),
			'homes' = ANY (b.service_modes), b.logo_url, b.cover_url,
			(SELECT count(*) FROM menu_items i WHERE i.branch_id = b.id AND NOT i.archived),
			(SELECT count(*) FROM orders o WHERE o.branch_id = b.id),
			(SELECT count(*) FROM store_reports s JOIN branches sb ON sb.id = s.branch_id WHERE sb.merchant_id = m.id)
		FROM merchants m JOIN branches b ON b.merchant_id = m.id WHERE m.id=$1 AND b.id=$2`, merchantID, branchID).
		Scan(&r.MerchantID, &r.Name, &r.Status, &r.Archived, &r.BranchID, &r.BranchName, &r.Slug, &r.Currency, &r.Country,
			&r.CountryCode, &phone, &r.CreatedAt, &r.NewUntil, &r.ReviewedAt, &r.OpenedAt, &r.OpenRequestedAt, &r.MallListed,
			&r.MallHidden, &r.BusinessType, &r.SignupFrom, &r.HireOnly, &r.HomesOnly, &r.LogoURL, &r.CoverURL, &r.Items, &r.Orders, &r.Reports)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Phone = maskPhone(phone)
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	d, err := readGuideData(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	o, err := readOnboarding(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	steps, _, _ := guideSteps(b, d, o)
	r.Total = len(steps)
	for _, s := range steps {
		if s.Done || (s.Skipped && !s.Required) {
			r.Done++
		} else if r.Next == "" {
			r.Next = s.Key
		}
	}
	if r.Flags, err = merchantFlags(ctx, a.DB, merchantID, true); err != nil {
		return nil, err
	}
	return r, nil
}

func merchantFlags(ctx context.Context, q Querier, merchantID int64, openOnly bool) ([]MerchantFlag, error) {
	rows, err := q.Query(ctx, `SELECT f.id, f.kind, f.detail, f.created_at, f.cleared_at, coalesce(nullif(u.display_name, ''), u.username, '')
		FROM merchant_flags f LEFT JOIN users u ON u.id = f.cleared_by
		WHERE f.merchant_id=$1 AND (NOT $2 OR f.cleared_at IS NULL) ORDER BY f.cleared_at IS NULL DESC, f.id DESC LIMIT 50`,
		merchantID, openOnly)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MerchantFlag, error) {
		var f MerchantFlag
		return f, r.Scan(&f.ID, &f.Kind, &f.Detail, &f.CreatedAt, &f.ClearedAt, &f.ClearedBy)
	})
}

// NewStoreDetail is the drawer of one new store: its first items, every
// warning sign, the customers' reports and what was done about it.
type NewStoreDetail struct {
	NewStoreRow
	AllFlags []MerchantFlag    `json:"all_flags"`
	Goods    []NewStoreGood    `json:"goods"`
	Reports  []StoreReport     `json:"report_list"`
	History  []AdminAuditEntry `json:"history"`
	// Limits of its time as a new store, with today's use; nil once it ended.
	Limits *NewStoreLimits `json:"limits"`
}

type NewStoreGood struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"`
	ImageURL  string `json:"image_url"`
	Published bool   `json:"published"`
}

func (a *App) AdminNewStore(ctx context.Context, merchantID int64) (*NewStoreDetail, error) {
	var branchID int64
	err := a.DB.QueryRow(ctx, `SELECT b.id FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE m.id=$1 AND b.deleted_at IS NULL `+nsStoreOrder+` LIMIT 1`, merchantID).Scan(&branchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	row, err := a.newStoreRow(ctx, merchantID, branchID)
	if err != nil {
		return nil, err
	}
	out := &NewStoreDetail{NewStoreRow: *row, Goods: []NewStoreGood{}, Reports: []StoreReport{}, History: []AdminAuditEntry{}}
	if out.AllFlags, err = merchantFlags(ctx, a.DB, merchantID, false); err != nil {
		return nil, err
	}
	if out.Limits, err = newStoreLimits(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, name, price, image_url, published FROM menu_items
		WHERE branch_id=$1 AND NOT archived ORDER BY id LIMIT 10`, branchID)
	if err != nil {
		return nil, err
	}
	if out.Goods, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewStoreGood, error) {
		var g NewStoreGood
		return g, r.Scan(&g.ID, &g.Name, &g.Price, &g.ImageURL, &g.Published)
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT r.id, r.branch_id, b.name, r.reason, r.detail, r.contact, r.created_at
		FROM store_reports r JOIN branches b ON b.id = r.branch_id WHERE b.merchant_id=$1 ORDER BY r.id DESC LIMIT 20`, merchantID)
	if err != nil {
		return nil, err
	}
	if out.Reports, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoreReport, error) {
		var s StoreReport
		return s, r.Scan(&s.ID, &s.BranchID, &s.BranchName, &s.Reason, &s.Detail, &s.Contact, &s.CreatedAt)
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT l.id, l.admin_id, coalesce(nullif(u.display_name, ''), u.username), l.action, l.target_type,
			l.target_id, l.detail, l.ip, l.created_at
		FROM admin_audit_logs l JOIN users u ON u.id = l.admin_id
		WHERE (l.target_type = 'merchant' AND l.target_id = $1)
			OR (l.target_type = 'branch' AND l.target_id IN (SELECT id FROM branches WHERE merchant_id = $1))
		ORDER BY l.id DESC LIMIT 20`, merchantID)
	if err != nil {
		return nil, err
	}
	if out.History, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminAuditEntry, error) {
		var e AdminAuditEntry
		return e, r.Scan(&e.ID, &e.AdminID, &e.AdminName, &e.Action, &e.TargetType, &e.TargetID, &e.Detail, &e.IP, &e.CreatedAt)
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkReviewed ends a store's time as a new store: the platform looked and
// found nothing wrong, so its open warning signs are put away too.
func (a *App) MarkReviewed(ctx context.Context, actor AdminActor, merchantID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE merchants SET reviewed_at=now(), reviewed_by=$2, updated_at=now()
			WHERE id=$1 AND deleted_at IS NULL AND reviewed_at IS NULL`, merchantID, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchants WHERE id=$1 AND deleted_at IS NULL)`, merchantID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrNotFound
			}
			return nil
		}
		// the platform looked: the warning signs are put away with it
		tag, err = tx.Exec(ctx, `UPDATE merchant_flags SET cleared_at=now(), cleared_by=$2 WHERE merchant_id=$1 AND cleared_at IS NULL`,
			merchantID, actor.ID)
		if err != nil {
			return err
		}
		if err := merchantChanged(ctx, tx, merchantID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "merchant.reviewed", "merchant", merchantID, map[string]any{"flags_cleared": tag.RowsAffected()})
	})
}

// ApproveOpen opens the stores of a merchant whose owner asked to, while
// opening needs the platform's agreement (§8.6).
func (a *App) ApproveOpen(ctx context.Context, actor AdminActor, merchantID int64) (int, error) {
	opened := 0
	var names []struct {
		id   int64
		name string
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// a merchant stopped or archived since it asked is not opened: as
		// the owner's own 开始营业 refuses it (review 5b80f72 B12b-3)
		var stopped bool
		if err := tx.QueryRow(ctx, `SELECT status = 'suspended' OR archived_at IS NOT NULL OR deleted_at IS NOT NULL
			FROM merchants WHERE id=$1 FOR UPDATE`, merchantID).Scan(&stopped); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if stopped {
			return Err(http.StatusConflict, "MERCHANT_SUSPENDED", "the store is suspended or archived and cannot open")
		}
		rows, err := tx.Query(ctx, `SELECT id, name FROM branches WHERE merchant_id=$1 AND opened_at IS NULL
			AND open_requested_at IS NOT NULL AND deleted_at IS NULL ORDER BY id FOR UPDATE`, merchantID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n struct {
				id   int64
				name string
			}
			if err := rows.Scan(&n.id, &n.name); err != nil {
				rows.Close()
				return err
			}
			names = append(names, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(names) == 0 {
			return Err(http.StatusConflict, "NOT_REQUESTED", "the store has not asked to open")
		}
		for _, n := range names {
			if err := checkReadyToOpen(ctx, tx, n.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE branches SET opened_at=now(), open_requested_at=NULL, try_nonce=NULL WHERE id=$1`, n.id); err != nil {
				return err
			}
			if err := audit(ctx, tx, n.id, 0, Actor{Type: "admin", ID: actor.ID}, "store.open", map[string]any{"approved": true}); err != nil {
				return err
			}
			if err := branchChanged(ctx, tx, n.id); err != nil {
				return err
			}
			opened++
		}
		return adminAudit(ctx, tx, actor, "merchant.approve_open", "merchant", merchantID, map[string]any{"stores": opened})
	})
	if err != nil {
		return 0, err
	}
	for _, n := range names {
		if err := a.sendPlatformNote(ctx, n.id, approvedText(n.name)); err != nil {
			log.Printf("new stores: approval note to store %d: %v", n.id, err)
		}
	}
	return opened, nil
}

func approvedText(name string) string {
	return fmt.Sprintf("「%s」已经可以开始营业了，顾客现在能在店铺页下单。\n%s is open now: customers can order on its page.", name, name)
}

// ClearFlag puts a warning sign away: the platform looked at it.
func (a *App) ClearFlag(ctx context.Context, actor AdminActor, flagID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var kind string
		var merchant int64
		err := tx.QueryRow(ctx, `UPDATE merchant_flags SET cleared_at=now(), cleared_by=$2 WHERE id=$1 AND cleared_at IS NULL
			RETURNING kind, merchant_id`, flagID, actor.ID).Scan(&kind, &merchant)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "merchant.flag_clear", "merchant", merchant, map[string]any{"flag": flagID, "kind": kind})
	})
}

// ---- the funnel (§9.4) ----

// SignupFunnel is how far the stores that signed up in the last 30 days got.
type SignupFunnel struct {
	Days  int          `json:"days"`
	Steps []FunnelStep `json:"steps"`
	// Worst is the step that lost the most stores, "" when none lost any.
	Worst string `json:"worst"`
	// Tried stores placed and accepted an order before opening; TriedOpened of them opened.
	Tried       int `json:"tried"`
	TriedOpened int `json:"tried_opened"`
	// Today: the last 24 hours of the sign-up.
	Codes     int  `json:"codes"`      // sign-up codes texted
	Created   int  `json:"created"`    // stores opened
	Limited   int  `json:"limited"`    // refused by the address's cap
	Robots    int  `json:"robots"`     // refused as robots
	Refused   int  `json:"refused"`    // closed, country, number taken
	OTPAll    int  `json:"otp_all"`    // codes of every kind on the platform
	OTPAlert  int  `json:"otp_alert"`  // the line that calls for a look
	CaptchaOn bool `json:"captcha_on"` // the human check is set up
}

type FunnelStep struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

func (a *App) AdminSignupFunnel(ctx context.Context) (*SignupFunnel, error) {
	out := &SignupFunnel{Days: 30}
	var signed, profile, place, goods, images, opened, ordered int
	if err := a.DB.QueryRow(ctx, `WITH s AS (
		SELECT b.*, (SELECT acks FROM branch_onboarding o WHERE o.branch_id = b.id) AS acks
		FROM merchants m JOIN LATERAL (SELECT * FROM branches b WHERE b.merchant_id = m.id ORDER BY b.id LIMIT 1) b ON true
		WHERE m.source = 'self' AND m.created_at > now() - interval '30 days')
		SELECT count(*),
			count(*) FILTER (WHERE s.phone <> '' AND 'profile' = ANY (coalesce(s.acks, '{}'))),
			count(*) FILTER (WHERE s.lat IS NOT NULL AND (NOT s.delivery_enabled OR EXISTS (SELECT 1 FROM delivery_zones z
				WHERE z.branch_id = s.id AND z.active AND z.polygon IS NOT NULL))),
			count(*) FILTER (WHERE (SELECT count(*) FROM menu_items i WHERE i.branch_id = s.id AND NOT i.archived AND i.published
				AND i.price > 0) >= $1),
			count(*) FILTER (WHERE s.logo_url <> '' AND s.cover_url <> ''),
			count(*) FILTER (WHERE s.opened_at IS NOT NULL),
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = s.id AND o.created_at >= s.opened_at
				AND o.created_at < s.opened_at + interval '7 days' AND o.accepted_at IS NOT NULL)),
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = s.id AND o.accepted_at IS NOT NULL
				AND (s.opened_at IS NULL OR o.created_at < s.opened_at))),
			count(*) FILTER (WHERE s.opened_at IS NOT NULL AND EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = s.id
				AND o.accepted_at IS NOT NULL AND o.created_at < s.opened_at))
		FROM s`, GuideGoodsNeeded).Scan(&signed, &profile, &place, &goods, &images, &opened, &ordered, &out.Tried, &out.TriedOpened); err != nil {
		return nil, err
	}
	out.Steps = []FunnelStep{{"signup", signed}, {"profile", profile}, {"place", place}, {"goods", goods}, {"images", images},
		{"open", opened}, {"first_order", ordered}}
	lost := 0
	for i := 1; i < len(out.Steps); i++ {
		if d := out.Steps[i-1].Count - out.Steps[i].Count; d > lost {
			lost, out.Worst = d, out.Steps[i].Key
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM phone_verifications WHERE purpose = 'merchant_signup' AND NOT unsent AND created_at > now() - interval '24 hours'),
		count(*) FILTER (WHERE outcome = 'created'), count(*) FILTER (WHERE outcome = 'limited'),
		count(*) FILTER (WHERE outcome = 'robot'), count(*) FILTER (WHERE outcome IN ('closed', 'country', 'phone_taken')),
		(SELECT count(*) FROM phone_verifications WHERE NOT unsent AND created_at > now() - interval '24 hours')
		FROM signup_attempts WHERE at > now() - interval '24 hours'`).
		Scan(&out.Codes, &out.Created, &out.Limited, &out.Robots, &out.Refused, &out.OTPAll); err != nil {
		return nil, err
	}
	set, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out.OTPAlert = set.OTPAlertDay
	site, secret := a.turnstileKeys()
	out.CaptchaOn = site != "" && secret != ""
	return out, nil
}

// OpeningCounts is the "opening" card of the platform's overview (§9.3).
type OpeningCounts struct {
	Signups  int `json:"signups"`   // the last 24 hours
	Opened   int `json:"opened"`    // the last 24 hours
	New      int `json:"new"`       // within their time as a new store
	ToReview int `json:"to_review"` // new stores with an open warning sign
	Requests int `json:"requests"`  // waiting for the platform to let them open
}

func openingCounts(ctx context.Context, q Querier) (OpeningCounts, error) {
	var c OpeningCounts
	err := q.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM merchants WHERE source = 'self' AND created_at > now() - interval '24 hours'),
		(SELECT count(*) FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE m.source = 'self'
			AND b.opened_at > now() - interval '24 hours'),
		(SELECT count(*) FROM merchants m WHERE `+newStoreSQL+`),
		(SELECT count(*) FROM merchants m WHERE `+newStoreSQL+` AND EXISTS (SELECT 1 FROM merchant_flags f
			WHERE f.merchant_id = m.id AND f.cleared_at IS NULL)),
		(SELECT count(*) FROM branches b WHERE b.open_requested_at IS NOT NULL AND b.opened_at IS NULL AND b.deleted_at IS NULL)`).
		Scan(&c.Signups, &c.Opened, &c.New, &c.ToReview, &c.Requests)
	return c, err
}

// ---- stores that never open (§8.3, §8.7) ----

// ArchiveReason is the suspension reason of a store the system archived.
const ArchiveReason = "长期未开业自动归档 / Archived: never opened"

// HireOnlyArchiveDays: a merchant who only hires is archived after this many
// days with no job posted and nobody signing in (docs/OPEN_HIRING_DESIGN.md §4.3).
const HireOnlyArchiveDays = 180

// SweepNewStores raises the warning signs that need time to show (a store
// not open after 14 days, many cancelled orders) and archives the stores
// still getting ready, with no order, after the platform's number of days.
// It answers how many stores it archived.
func (a *App) SweepNewStores(ctx context.Context) (int, error) {
	set, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	// not open 14 days after signing up (raised once: a cleared sign stays cleared)
	if _, err := a.DB.Exec(ctx, `INSERT INTO merchant_flags (merchant_id, kind, detail)
		SELECT m.id, 'idle', '' FROM merchants m
		WHERE m.source = 'self' AND m.deleted_at IS NULL AND m.archived_at IS NULL AND m.created_at < now() - interval '14 days'
			AND EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL AND b.opened_at IS NULL
				AND NOT b.service_modes && ARRAY['hire', 'homes'])
			AND NOT EXISTS (SELECT 1 FROM merchant_flags f WHERE f.merchant_id = m.id AND f.kind = 'idle')
		ON CONFLICT (merchant_id, kind) WHERE cleared_at IS NULL DO NOTHING`); err != nil {
		return 0, err
	}
	// of the first 20 orders after opening, more than half cancelled (at
	// least six orders, so that one test order is not a sign)
	if _, err := a.DB.Exec(ctx, `INSERT INTO merchant_flags (merchant_id, kind, detail)
		SELECT m.id, 'cancels', c.cancelled || '/' || c.total FROM merchants m
		JOIN LATERAL (SELECT count(*) AS total, count(*) FILTER (WHERE o.acceptance_status IN ('cancelled', 'rejected')) AS cancelled
			FROM (SELECT o.acceptance_status FROM orders o JOIN branches b ON b.id = o.branch_id
				WHERE b.merchant_id = m.id AND b.opened_at IS NOT NULL AND o.created_at >= b.opened_at
				ORDER BY o.id LIMIT 20) o) c ON true
		WHERE `+newStoreSQL+` AND c.total >= 6 AND c.cancelled * 2 > c.total
			AND NOT EXISTS (SELECT 1 FROM merchant_flags f WHERE f.merchant_id = m.id AND f.kind = 'cancels')
		ON CONFLICT (merchant_id, kind) WHERE cleared_at IS NULL DO NOTHING`); err != nil {
		return 0, err
	}
	// one that only hires (docs/OPEN_HIRING_DESIGN.md §4.3), or only lists
	// homes (docs/HOMES_DESIGN.md FY55), is archived once it posted no job
	// nor home and nobody of it signed in for HireOnlyArchiveDays
	rows, err := a.DB.Query(ctx, `SELECT m.id FROM merchants m
		WHERE m.source = 'self' AND m.deleted_at IS NULL AND m.status = 'active' AND m.archived_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL AND b.opened_at IS NOT NULL)
			AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.merchant_id = m.id)
			-- one that asked to open waits for the platform, not for itself
			-- (review 5b80f72 B12b-9)
			AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL
				AND b.open_requested_at IS NOT NULL)
			AND CASE WHEN EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL
					AND b.service_modes && ARRAY['hire', 'homes'])
				THEN coalesce(m.restored_at, m.created_at) < now() - make_interval(days => $2)
					AND NOT EXISTS (SELECT 1 FROM hire_posts p JOIN branches b ON b.id = p.branch_id
						WHERE b.merchant_id = m.id AND p.created_at > now() - make_interval(days => $2))
					-- nor one that lists homes (docs/HOMES_DESIGN.md FY55)
					AND NOT EXISTS (SELECT 1 FROM house_listings h JOIN branches b ON b.id = h.branch_id
						WHERE b.merchant_id = m.id AND h.created_at > now() - make_interval(days => $2))
					AND NOT EXISTS (SELECT 1 FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id JOIN users u ON u.id = r.user_id
						WHERE b.merchant_id = m.id AND u.last_login_at > now() - make_interval(days => $2))
				ELSE coalesce(m.restored_at, m.created_at) < now() - make_interval(days => $1) END
		ORDER BY m.id LIMIT 200`, set.ArchiveDays, HireOnlyArchiveDays)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	archived := 0
	var failed []error
	for _, id := range ids {
		// counted once its archive is saved; one that fails is told and the
		// others go on, or the first one holds back the rest for good
		// (review 5b80f72 B12b-21)
		done := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			done = false
			tag, err := tx.Exec(ctx, `UPDATE merchants SET status='suspended', suspend_reason=$2, suspended_at=now(), archived_at=now(),
				updated_at=now() WHERE id=$1 AND status='active' AND archived_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.merchant_id = $1)`, id, ArchiveReason)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			done = true
			if err := merchantChanged(ctx, tx, id); err != nil {
				return err
			}
			var branch int64
			if err := tx.QueryRow(ctx, `SELECT id FROM branches WHERE merchant_id=$1 ORDER BY id LIMIT 1`, id).Scan(&branch); err != nil {
				return err
			}
			return audit(ctx, tx, branch, 0, Actor{Type: "system"}, "merchant.archive", map[string]any{"days": set.ArchiveDays})
		})
		if err != nil {
			failed = append(failed, fmt.Errorf("merchant %d: %w", id, err))
			continue
		}
		if done {
			archived++
		}
	}
	return archived, errors.Join(failed...)
}

// RestoreArchived brings back a store the system archived, still getting
// ready (§8.7). Only the owner does, and only for an archive, never for a
// suspension by the platform. The days until archiving count again from
// now, and a store the platform has not looked at is new again from now, so
// that it gets looked at once it opens.
func (a *App) RestoreArchived(ctx context.Context, branchID int64, actor Actor) error {
	set, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var merchant int64
		err := tx.QueryRow(ctx, `UPDATE merchants m SET status='active', suspend_reason='', suspended_at=NULL, archived_at=NULL,
			restored_at=now(), new_until = CASE WHEN m.reviewed_at IS NULL
				THEN greatest(m.new_until, now() + make_interval(days => $2)) ELSE m.new_until END,
			updated_at=now() FROM branches b WHERE b.id=$1 AND m.id = b.merchant_id AND m.archived_at IS NOT NULL
			AND m.status = 'suspended' AND m.deleted_at IS NULL RETURNING m.id`, branchID, set.NewDays).Scan(&merchant)
		if isNoRows(err) {
			return Err(http.StatusConflict, "NOT_ARCHIVED", "the store is not archived")
		}
		if err != nil {
			return err
		}
		if err := merchantChanged(ctx, tx, merchant); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "merchant.restore_archived", nil)
	})
}

// ---- the human check (§8.5) ----

// CaptchaVerifier checks a human check's answer with its service.
type CaptchaVerifier func(ctx context.Context, secret, token, ip string) (bool, error)

// turnstileVerify asks Cloudflare whether a Turnstile answer is good.
func turnstileVerify(ctx context.Context, secret, token, ip string) (bool, error) {
	form := url.Values{"secret": {secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://challenges.cloudflare.com/turnstile/v0/siteverify",
		strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return false, err
	}
	return out.Success, nil
}

func (a *App) turnstileKeys() (site, secret string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	cfg := a.effective
	if cfg == nil {
		cfg = &a.base
	}
	return strings.TrimSpace(cfg.TurnstileSiteKey), strings.TrimSpace(cfg.TurnstileSecretKey)
}

var (
	errCaptchaNeeded = Err(http.StatusPreconditionRequired, "CAPTCHA_REQUIRED", "please confirm you are not a robot")
	errCaptchaBad    = Err(http.StatusUnprocessableEntity, "CAPTCHA_INVALID", "the check did not pass, please try again")
)

// checkCaptcha asks for the human check only of an address that looks busy:
// one that opened a store in the last day or asked for several codes in the
// last hour, or anyone while the platform texts more codes than its alert
// line. Without the platform's keys there is no check.
func (a *App) checkCaptcha(ctx context.Context, ip, token string) error {
	site, secret := a.turnstileKeys()
	if site == "" || secret == "" {
		return nil
	}
	set, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return err
	}
	var stores, codes, all int
	if err := a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM signup_attempts WHERE ip=$1 AND $1 <> '' AND outcome='created' AND at > now() - interval '24 hours'),
		(SELECT count(*) FROM phone_verifications WHERE ip=$1 AND $1 <> '' AND created_at > now() - interval '1 hour'),
		(SELECT count(*) FROM phone_verifications WHERE NOT unsent AND created_at > now() - interval '24 hours')`, ip).Scan(&stores, &codes, &all); err != nil {
		return err
	}
	if stores == 0 && codes < 3 && all < set.OTPAlertDay {
		return nil
	}
	if strings.TrimSpace(token) == "" {
		return errCaptchaNeeded
	}
	verify := a.CaptchaVerify
	if verify == nil {
		verify = turnstileVerify
	}
	ok, err := verify(ctx, secret, token, ip)
	if err != nil {
		return wrap("human check", err)
	}
	if !ok {
		return errCaptchaBad
	}
	return nil
}
