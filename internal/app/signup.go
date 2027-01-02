package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Merchants open their own store (docs/MERCHANT_SIGNUP_DESIGN.md §5): a
// mobile number confirmed with a texted code, a password, the store's name,
// what kind of store it is and how it sells, and where it is. One transaction
// makes the merchant, the store, its main brand and the owner's account, and
// signs the owner in to the back office. The store starts getting ready
// (§6): customers see it as opening soon until the owner opens it.

// How long a self-service store counts as new (§8.2), how many stores one
// network address may open in a day (§8.5) and the other limits are the
// platform's settings (signup_settings, newstore.go). The address's cap, like
// the cap on codes, is not enforced when OTPDevEcho is on, except on the
// public sandbox (ipCapsOn).

// Business types (§5.3) and the mall categories each one starts in. Any
// other industry the platform has on (docs/OPEN_HIRING_DESIGN.md §4.3) is a
// business type too, by its code, in no category of the mall.
var businessTypes = map[string][]string{
	"quick":  {"fastfood", "snacks"},
	"full":   {"chinese"},
	"tea":    {"drinks"},
	"bakery": {"dessert"},
	"mart":   {},
	"other":  {},
	// the services (docs/SERVICE_DESIGN.md §4, Q24; the fourth batch's
	// photo studios, car washes and timed places)
	"hair":    {},
	"nails":   {},
	"skin":    {},
	"massage": {},
	"pet":     {},
	"photo":   {},
	"car":     {},
	"venue":   {},
	// classes (§5.11): a gym or yoga studio, a tutoring school
	"fitness": {},
	"tutor":   {},
	"service": {},
	// a parcel agent (集运, docs/PARCEL_DESIGN.md §5.1)
	"parcel": {},
	// a real estate agent, who only lists homes (docs/HOMES_DESIGN.md FY55)
	"real_estate": {},
}

// businessTypeOK says whether the owner may say the store is this: a kind
// of food place, a grocery, or an industry the platform has on.
func businessTypeOK(ctx context.Context, q Querier, bt string) (bool, error) {
	if _, ok := businessTypes[bt]; ok {
		return true, nil
	}
	if bt == "food" || bt == "retail" || !hireCodeRe.MatchString(bt) {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hire_industries WHERE code=$1 AND active)`, bt).Scan(&ok)
	return ok, err
}

// errHireOnlyClosed: merchants cannot sign up only to hire in the country.
var errHireOnlyClosed = Err(http.StatusForbidden, "HIRE_ONLY_CLOSED", "merchants cannot sign up only to hire in this country yet")

// errHomesOnlyClosed: homes are not open in the country, so an agent who
// only lists homes cannot sign up there yet (docs/HOMES_DESIGN.md FY55).
var errHomesOnlyClosed = Err(http.StatusForbidden, "HOMES_ONLY_CLOSED", "homes are not open in this country yet")

type SignupPlace struct {
	CountryCode string   `json:"country_code"`
	Country     string   `json:"country"`
	Province    string   `json:"province"`
	City        string   `json:"city"`
	District    string   `json:"district"`
	PostalCode  string   `json:"postal_code"`
	Address     string   `json:"address"`
	Unit        string   `json:"unit"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
}

type SignupInput struct {
	Phone        string      `json:"phone"`
	Code         string      `json:"code"`
	Password     string      `json:"password"`
	DisplayName  string      `json:"display_name"`
	StoreName    string      `json:"store_name"`
	BusinessType string      `json:"business_type"`
	Modes        []string    `json:"modes"`
	Place        SignupPlace `json:"place"`
	Agree        bool        `json:"agree"`
	// From is the page the sign-up started on (site, login, me, jobs); Device a
	// random id the browser keeps; Lang the language of the sign-up page,
	// which becomes the language the store writes its items in.
	From   string `json:"from"`
	Device string `json:"device"`
	Lang   string `json:"lang"`
}

// SignupResult is the new owner, signed in, and their store.
type SignupResult struct {
	Token    string `json:"-"`
	User     *User  `json:"user"`
	BranchID int64  `json:"branch_id"`
	Slug     string `json:"slug"`
}

var (
	errPhoneRegistered = Err(http.StatusConflict, "PHONE_REGISTERED", "this number already has an account: sign in instead")
	errSignupLimit     = Err(http.StatusTooManyRequests, "SIGNUP_LIMIT", "too many stores were opened from this network today, please try again tomorrow")
)

// phoneTaken says whether a verified account uses the number. A retired
// (deleted) account lets its number go (review 58fcf7d M9, DeleteStaff).
func phoneTaken(ctx context.Context, q Querier, phone string, except int64) (bool, error) {
	var taken bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE phone=$1 AND phone_verified_at IS NOT NULL AND id <> $2)`,
		phone, except).Scan(&taken)
	return taken, err
}

// SignupOTP texts the code that opens a store. A number that already has an
// account is told to sign in instead, before any code is sent. While the
// platform has the sign-up closed, or the number is from a country where
// stores cannot be opened yet, no code is sent either; an address that looks
// busy passes the human check first (captcha, when the platform set it up).
func (a *App) SignupOTP(ctx context.Context, phone, ip, captcha string) (devCode string, err error) {
	phone, err = normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	set, err := readSignupSettings(ctx, a.DB)
	if err != nil {
		return "", err
	}
	if !set.Enabled {
		return "", errSignupClosed
	}
	if !set.phoneAllowed(phone) {
		return "", errSignupCountry
	}
	if err := a.checkCaptcha(ctx, ip, captcha); err != nil {
		return "", err
	}
	return a.sendCode(ctx, phone, ip, CodeMerchantSignup, func(tx pgx.Tx) error {
		taken, err := phoneTaken(ctx, tx, phone, 0)
		if err == nil && taken {
			return errPhoneRegistered
		}
		return err
	})
}

// PhoneHasAccount says whether a verified back-office account uses the
// number: the customer's "open a store" page sends such a number to the
// back office instead.
func (a *App) PhoneHasAccount(ctx context.Context, phone string) (bool, error) {
	return phoneTaken(ctx, a.DB, phone, 0)
}

func (in *SignupInput) clean() error {
	trim := func(ss ...*string) {
		for _, s := range ss {
			*s = strings.TrimSpace(*s)
		}
	}
	p := &in.Place
	trim(&in.DisplayName, &in.StoreName, &in.BusinessType, &in.From, &in.Device, &in.Code,
		&p.CountryCode, &p.Country, &p.Province, &p.City, &p.District, &p.PostalCode, &p.Address, &p.Unit)
	p.CountryCode = strings.ToUpper(p.CountryCode)
	n := utf8.RuneCountInString
	modes := map[string]bool{}
	for _, m := range in.Modes {
		switch m {
		case "delivery", "pickup", "dine_in", "visit", "home", "parcel", "hire", "homes":
			modes[m] = true
		default:
			return ErrValidation("modes are delivery, pickup, dine_in, visit, home, parcel, hire or homes")
		}
	}
	// only hiring (docs/OPEN_HIRING_DESIGN.md §4.3), only listing homes
	// (docs/HOMES_DESIGN.md FY55) go with no way of selling
	if modes["hire"] && len(modes) > 1 {
		return ErrValidation("a merchant who only hires sells nothing")
	}
	if modes["homes"] && len(modes) > 1 {
		return ErrValidation("a real estate agent only lists homes")
	}
	if modes["homes"] {
		in.BusinessType = "real_estate"
	}
	in.Modes = in.Modes[:0]
	for _, m := range []string{"delivery", "pickup", "dine_in", "visit", "home", "parcel", "hire", "homes"} {
		if modes[m] {
			in.Modes = append(in.Modes, m)
		}
	}
	typeOK := in.BusinessType != "" && len(in.BusinessType) <= 20
	switch {
	case !in.Agree:
		return ErrValidation("please agree to the merchant terms and the privacy policy")
	case in.DisplayName == "" || n(in.DisplayName) > 40:
		return ErrValidation("enter what to call you, in up to 40 characters")
	case in.StoreName == "" || n(in.StoreName) > 40:
		return ErrValidation("enter the store's name, in up to 40 characters")
	case !typeOK:
		return ErrValidation("choose what kind of store it is")
	case len(in.Modes) == 0:
		return ErrValidation("choose at least one way of selling")
	case (p.Lat == nil) != (p.Lng == nil) || p.Lat != nil && !validLatLng(LatLng{*p.Lat, *p.Lng}):
		return ErrValidation("pick where the store is on the map")
	case p.Lat == nil && (p.City == "" || p.Address == ""):
		return ErrValidation("enter the store's city and address")
	case len(p.CountryCode) != 2 || CurrencyOf(p.CountryCode) == "":
		return ErrValidation("choose the country the store is in")
	case n(p.Country) > 100 || n(p.Province) > 100 || n(p.City) > 100 || n(p.District) > 100 || n(p.PostalCode) > 20 ||
		n(p.Address) > 240 || n(p.Unit) > 50 || len(in.Device) > 64:
		return ErrValidation("one of the fields is too long")
	}
	switch in.From {
	case "site", "login", "me", "jobs", "homes":
	default:
		in.From = "other"
	}
	if !IsLang(in.Lang) {
		in.Lang = "zh"
	}
	return nil
}

// Signup opens a store. verifiedPhone is the number of the signed-in
// customer who started from "My" (no code is asked for again, §5.1), empty
// otherwise. ip is the caller's address, for the daily cap.
func (a *App) Signup(ctx context.Context, in SignupInput, verifiedPhone, ip string) (*SignupResult, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	phone := verifiedPhone
	if phone == "" {
		var err error
		if phone, err = normalizeCustomerPhone(in.Phone); err != nil {
			return nil, err
		}
	}
	if _, err := hashPassword(in.Password); err != nil {
		return nil, err
	}
	out := &SignupResult{}
	var refused error
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// One sign-up at a time per address and per number, so that neither cap
		// can be raced.
		if ip != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "signup-ip:"+ip); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "otp:"+phone); err != nil {
			return err
		}
		attempt := func(outcome string, merchantID *int64) error {
			_, err := tx.Exec(ctx, `INSERT INTO signup_attempts (ip, device, phone, outcome, merchant_id) VALUES ($1,$2,$3,$4,$5)`,
				ip, in.Device, phone, outcome, merchantID)
			return err
		}
		set, err := readSignupSettings(ctx, tx)
		if err != nil {
			return err
		}
		if !set.Enabled {
			refused = errSignupClosed
			return attempt("closed", nil)
		}
		if !set.phoneAllowed(phone) || !set.countryAllowed(in.Place.CountryCode) {
			refused = errSignupCountry
			return attempt("country", nil)
		}
		if ok, err := businessTypeOK(ctx, tx, in.BusinessType); err != nil {
			return err
		} else if !ok {
			return ErrValidation("choose what kind of store it is")
		}
		hireOnly := slices.Contains(in.Modes, "hire")
		if hireOnly {
			c, err := a.channelCountry(ctx, in.Place.CountryCode)
			if err != nil {
				return err
			}
			if !c.HireOnlySignup || !c.JobsOn {
				refused = errHireOnlyClosed
				return attempt("country", nil)
			}
		}
		homesOnly := slices.Contains(in.Modes, "homes")
		if homesOnly {
			c, err := houseCountry(ctx, tx, in.Place.CountryCode)
			if err != nil {
				return err
			}
			if c.Mode != "open" {
				refused = errHomesOnlyClosed
				return attempt("country", nil)
			}
		}
		if a.ipCapsOn() && ip != "" {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM signup_attempts WHERE ip=$1 AND outcome='created'
				AND at > now() - interval '24 hours'`, ip).Scan(&n); err != nil {
				return err
			}
			if n >= set.PerIPDay {
				refused = errSignupLimit
				return attempt("limited", nil)
			}
		}
		taken, err := phoneTaken(ctx, tx, phone, 0)
		if err != nil {
			return err
		}
		if taken {
			refused = errPhoneRegistered
			return attempt("phone_taken", nil)
		}
		if verifiedPhone == "" {
			ok, err := a.useCode(ctx, tx, phone, in.Code, CodeMerchantSignup)
			if err != nil {
				return err
			}
			if !ok {
				refused = errBadCode
				return nil
			}
		}
		var storeNo int
		if err := tx.QueryRow(ctx, `SELECT nextval('branch_store_no_seq')`).Scan(&storeNo); err != nil {
			return err
		}
		slug, err := freeSlug(ctx, tx, in.StoreName, storeNo)
		if err != nil {
			return err
		}
		code, err := freeStoreCode(ctx, tx, in.StoreName, storeNo)
		if err != nil {
			return err
		}
		p := in.Place
		cur := CurrencyOf(p.CountryCode)
		lat, lng := 0.0, 0.0
		if p.Lat != nil {
			lat, lng = *p.Lat, *p.Lng
		}
		tz := TimezoneOf(p.CountryCode, lat, lng)
		address := p.Address
		if p.Unit != "" {
			address = strings.TrimSpace(p.Unit + " " + address)
		}
		var merchantID int64
		if err := tx.QueryRow(ctx, `INSERT INTO merchants (name, contact_name, contact_phone, source, signup_ip, signup_device,
			signup_from, new_until) VALUES ($1,$2,$3,'self',$4,$5,$6, now() + make_interval(days => $7)) RETURNING id`,
			in.StoreName, in.DisplayName, phone, ip, in.Device, in.From, set.NewDays).Scan(&merchantID); err != nil {
			return err
		}
		has := func(m string) bool {
			for _, x := range in.Modes {
				if x == m {
					return true
				}
			}
			return false
		}
		// The store's defaults (§5.5): open 10:00 to 22:00, no tax, service
		// charge, packaging fee or minimum, no texts to customers, and not
		// open to customers yet; the basic back office, its owner turns on
		// more on the 进阶功能 page (docs/MERCHANT_FEATURES_DESIGN.md GJ1).
		if err := tx.QueryRow(ctx, `INSERT INTO branches (merchant_id, slug, name, timezone, currency, address, phone,
			tax_rate_bp, tax_inclusive, service_charge_bp, packaging_fee, min_order_amount, open_time, close_time,
			delivery_enabled, pickup_enabled, notify_sms, lat, lng, country_code, country, province, city, district, postal_code,
			menu_lang, store_code, store_no, business_type, service_modes, opened_at, try_nonce, features_basic)
			VALUES ($1,$2,$3,$4,$5,$6,'', 0, true, 0, 0, 0, '10:00', '22:00', $7, $8, false, $9, $10, $11, $12, $13, $14, $15, $16,
			$17, $18, $19, $20, $21, NULL, $22, true) RETURNING id`,
			merchantID, slug, in.StoreName, tz, cur, address, has("delivery"), has("pickup"), p.Lat, p.Lng,
			p.CountryCode, p.Country, p.Province, p.City, p.District, p.PostalCode, in.Lang, code, storeNo,
			in.BusinessType, in.Modes, randomBytes(16)).Scan(&out.BranchID); err != nil {
			return err
		}
		out.Slug = slug
		// and what the platform has new stores of its kind open with (GJ18)
		if err := a.newStoreFeatures(ctx, tx, out.BranchID); err != nil {
			return err
		}
		// a store that takes bookings starts with its industry's rules
		// (docs/SERVICE_DESIGN.md §4): who guests may ask for, rooms to pick
		if err := askHome(ctx, tx, out.BranchID, in.Modes); err != nil {
			return err
		}
		if has("visit") || has("home") {
			if _, err := tx.Exec(ctx, `UPDATE branches SET booking_settings=$2 WHERE id=$1`, out.BranchID,
				bookingDefaultsJSON(in.BusinessType)); err != nil {
				return err
			}
			// and its questions about the guest, the pet or the car (§5.8)
			if err := seedForms(ctx, tx, out.BranchID, in.BusinessType); err != nil {
				return err
			}
		}
		// the industry's example option templates and item note tags
		// (docs/OPTION_TEMPLATE_DESIGN.md §4.6), to change or delete
		if set := starterSetOf(in.BusinessType); set != nil {
			if _, err := addStarters(ctx, tx, out.BranchID, set.Templates, set.Key); err != nil {
				return err
			}
		}
		// a parcel store starts with the usual extras, priced 0 and off
		// until the owner prices them (docs/PARCEL_DESIGN.md §5.1)
		if slices.Contains(in.Modes, "parcel") {
			if err := seedParcelStore(ctx, tx, out.BranchID); err != nil {
				return err
			}
		}
		if cats := businessTypes[in.BusinessType]; len(cats) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO branch_categories (branch_id, category_id)
				SELECT $1, id FROM store_categories WHERE code = ANY($2) AND active ON CONFLICT DO NOTHING`, out.BranchID, cats); err != nil {
				return err
			}
		}
		hash, err := hashPassword(in.Password)
		if err != nil {
			return err
		}
		var userID int64
		for i := 0; ; i++ {
			name := fmt.Sprintf("m%d", storeNo)
			if i > 0 {
				name = fmt.Sprintf("m%d-%d", storeNo, i+1)
			}
			err := tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name, phone, phone_verified_at)
				VALUES ($1,$2,$3,$4, now()) ON CONFLICT (username) DO NOTHING RETURNING id`,
				name, hash, in.DisplayName, phone).Scan(&userID)
			if err == nil {
				break
			}
			if !isNoRows(err) || i >= 20 {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,'owner')`,
			userID, out.BranchID); err != nil {
			return err
		}
		if err := makeBoss(ctx, tx, merchantID, userID); err != nil {
			return err
		}
		if err := attempt("created", &merchantID); err != nil {
			return err
		}
		// the warning signs a sign-up shows at once (§8.3)
		if err := signupFlags(ctx, tx, merchantID, set, in.StoreName, phone, p.CountryCode, ip, in.Device); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, AdminActor{ID: userID, IP: ip}, "merchant.self_signup", "merchant", merchantID, map[string]any{
			"name": in.StoreName, "slug": slug, "phone": phone, "from": in.From, "country": p.CountryCode, "hire_only": hireOnly,
			"homes_only": homesOnly}); err != nil {
			return err
		}
		token, th := newToken()
		if _, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at, kind, entry) VALUES ($1,$2,$3,'cookie',$4)`,
			th, userID, time.Now().Add(SessionTTL), EntryOffice); err != nil {
			return err
		}
		out.Token = token
		_, err = tx.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id=$1`, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if refused != nil {
		return nil, refused
	}
	u, err := a.UserBySession(ctx, out.Token)
	if err != nil {
		return nil, err
	}
	out.User = u
	// on the open API's sandbox the store starts with goods to call
	// the API on (docs/OPEN_API_DESIGN.md §10)
	a.SandboxStarter(ctx, out.BranchID, in.Modes)
	return out, nil
}

// slugFrom is the Latin part of a store's name as a link: "Lucky 茶 Bar"
// becomes "lucky-bar"; "" when there is none.
func slugFrom(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
		if b.Len() >= 30 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if !slugRe.MatchString(s) {
		return ""
	}
	return s
}

func slugFree(ctx context.Context, q Querier, slug string) (bool, error) {
	return slugFreeFor(ctx, q, slug, 0)
}

// slugFreeFor is slugFree for store branchID's own new link: its own row,
// its main brand (which follows its link) and its own old links do not
// count (review 5b80f72 B12b-6).
func slugFreeFor(ctx context.Context, q Querier, slug string, branchID int64) (bool, error) {
	var taken bool
	// an old address of a store still leads there (slug_history)
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE slug=$1 AND id<>$2)
		OR EXISTS (SELECT 1 FROM brands WHERE slug=$1 AND NOT (branch_id=$2 AND is_main))
		OR EXISTS (SELECT 1 FROM slug_history h JOIN brands br ON br.id = h.brand_id
			WHERE h.slug=$1 AND NOT (br.branch_id=$2 AND br.is_main))`, slug, branchID).Scan(&taken)
	return !taken, err
}

// freeSlug is the new store's link: the Latin part of its name, then that
// with the store's number, then "s" and the number.
func freeSlug(ctx context.Context, q Querier, name string, storeNo int) (string, error) {
	cands := []string{}
	if s := slugFrom(name); s != "" {
		cands = append(cands, s, fmt.Sprintf("%s-%d", s, storeNo))
	}
	cands = append(cands, fmt.Sprintf("s%d", storeNo))
	for _, c := range cands {
		ok, err := slugFree(ctx, q, c)
		if err != nil || ok {
			return c, err
		}
	}
	return fmt.Sprintf("s%d-%d", storeNo, time.Now().Unix()%10000), nil
}

// freeStoreCode starts the store's staff order numbers (§5.5): the
// initials of the Latin words of its name (Lucky Tea Bar: LTB), the first
// letters of a single word (Jollibee: JOL), with a number when taken, or S
// and the store's number.
func freeStoreCode(ctx context.Context, q Querier, name string, storeNo int) (string, error) {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToUpper(name), func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) {
		if w != "" && unicode.IsLetter(rune(w[0])) {
			words = append(words, w)
		}
	}
	base := ""
	if len(words) >= 2 {
		for _, w := range words {
			if len(base) < 3 {
				base += w[:1]
			}
		}
	} else if len(words) == 1 && len(words[0]) >= 2 {
		base = words[0]
		if len(base) > 3 {
			base = base[:3]
		}
	}
	cands := []string{}
	if storeCodeRe.MatchString(base) {
		cands = append(cands, base)
		for i := 2; i <= 9; i++ {
			cands = append(cands, fmt.Sprintf("%s%d", base, i))
		}
	}
	cands = append(cands, fmt.Sprintf("S%d", storeNo))
	for _, c := range cands {
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE code=$1)
			OR EXISTS (SELECT 1 FROM branches WHERE store_code=$1) OR EXISTS (SELECT 1 FROM chain_brands WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", nil // the code is made the first time one is needed (ensureStoreCode)
}

// ---- forgotten password and adding a number (§10.1) ----

var errPhoneUnknown = Err(http.StatusNotFound, "PHONE_UNKNOWN",
	"no account has this verified number: ask the store owner or the platform to reset the password")

// PasswordResetOTP texts the code that sets a new password. Only an account
// with this verified number can be reset this way.
func (a *App) PasswordResetOTP(ctx context.Context, phone, ip string) (devCode string, err error) {
	phone, err = normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	return a.sendCode(ctx, phone, ip, CodePasswordReset, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE phone=$1 AND phone_verified_at IS NOT NULL
			AND active AND NOT is_platform_admin)`, phone).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errPhoneUnknown
		}
		return nil
	})
}

// ResetPassword sets a new password with a texted code and ends every
// sign-in of the account, on every device. It answers with the account's
// username, to sign in with.
func (a *App) ResetPassword(ctx context.Context, phone, code, password string) (string, error) {
	phone, err := normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return "", err
	}
	var username string
	var refused error
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		ok, err := a.useCode(ctx, tx, phone, code, CodePasswordReset)
		if err != nil || !ok {
			refused = errBadCode
			return err
		}
		var id int64
		err = tx.QueryRow(ctx, `UPDATE users SET password_hash=$2 WHERE phone=$1 AND phone_verified_at IS NOT NULL
			AND active AND NOT is_platform_admin RETURNING id, username`, phone, hash).Scan(&id, &username)
		if isNoRows(err) {
			refused = errPhoneUnknown
			return nil
		} else if err != nil {
			return err
		}
		return endAllSessions(ctx, tx, id)
	})
	if err == nil && refused != nil {
		err = refused
	}
	return username, err
}

// endAllSessions signs a person out everywhere, as Logout does for one
// sign-in: the devices registered in them are forgotten and a shift started
// from one of them ends.
func endAllSessions(ctx context.Context, tx pgx.Tx, userID int64) error {
	return endSessions(ctx, tx, userID, nil)
}

// endSessions is endAllSessions but for the sign-in whose token hash is keep
// (none when nil): the one a person changes their own password from.
// Sign-ins half done go too: a ticket for the second step, handed out for
// the old password, would still open a session for five minutes (review
// 5b80f72 B12a-9).
func endSessions(ctx context.Context, tx pgx.Tx, userID int64, keep []byte) error {
	var onDuty bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_status r JOIN sessions s ON s.token_hash = r.duty_session
			WHERE r.user_id=$1 AND r.on_duty AND s.user_id=$1 AND s.token_hash IS DISTINCT FROM $2)
		OR EXISTS (SELECT 1 FROM staff_shifts f JOIN sessions s ON s.token_hash = f.session
			WHERE f.user_id=$1 AND f.ended_at IS NULL AND NOT f.voided AND s.user_id=$1 AND s.token_hash IS DISTINCT FROM $2)`,
		userID, keep).Scan(&onDuty); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rider_devices WHERE session_hash IN
		(SELECT token_hash FROM sessions WHERE user_id=$1 AND token_hash IS DISTINCT FROM $2)`, userID, keep); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND token_hash IS DISTINCT FROM $2`, userID, keep); err != nil {
		return err
	}
	if err := signedOut(ctx, tx, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM login_tickets WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if !onDuty {
		return nil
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
}

var errPhoneTaken = Err(http.StatusConflict, "PHONE_TAKEN", "another account already uses this number")

// BindPhoneOTP texts the code that adds a verified number to an account that
// has none yet, such as a store owner's account the platform opened.
func (a *App) BindPhoneOTP(ctx context.Context, userID int64, phone, ip string) (devCode string, err error) {
	phone, err = normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	return a.sendCode(ctx, phone, ip, CodePhoneBind, func(tx pgx.Tx) error {
		taken, err := phoneTaken(ctx, tx, phone, userID)
		if err == nil && taken {
			return errPhoneTaken
		}
		return err
	})
}

// BindPhone adds the number to the account, or changes it; from then on it
// signs in with it and can set a new password with it. The sign-in password
// is asked for, so that a sign-in left open (a shared tablet, a back office
// someone walked away from) cannot put another number on the account and
// take it over by resetting the password (CODEX_REVIEW_979ad91 H1).
func (a *App) BindPhone(ctx context.Context, userID int64, phone, code, password string) (string, error) {
	phone, err := normalizeCustomerPhone(phone)
	if err != nil {
		return "", err
	}
	var refused error
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var hash string
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1 AND active FOR UPDATE`, userID).Scan(&hash); err != nil {
			return err
		}
		// before the code, which a wrong password leaves unused
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
			refused = Err(http.StatusUnauthorized, "BAD_PASSWORD", "wrong password")
			return nil
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "otp:"+phone); err != nil {
			return err
		}
		taken, err := phoneTaken(ctx, tx, phone, userID)
		if err != nil {
			return err
		}
		if taken {
			refused = errPhoneTaken
			return nil
		}
		ok, err := a.useCode(ctx, tx, phone, code, CodePhoneBind)
		if err != nil || !ok {
			refused = errBadCode
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE users SET phone=$2, phone_verified_at=now() WHERE id=$1`, userID, phone)
		return err
	})
	if err == nil && refused != nil {
		err = refused
	}
	return phone, err
}

// ---- getting ready and opening (§6, §7.5) ----

// TryDailyLimit is how many new links to try ordering a store may make a day.
const TryDailyLimit = 5

func (a *App) tryToken(b *Branch) string {
	if len(b.tryNonce) == 0 {
		return ""
	}
	return a.derive("store-try:", b.tryNonce)
}

// TryOK says whether a link to try ordering is this store's current one.
// It only works while the store is getting ready.
func (a *App) TryOK(b *Branch, token string) bool {
	return b.Preparing && token != "" && len(b.tryNonce) > 0 && token == a.tryToken(b)
}

// forCustomers refuses a customer's order while the store gets ready, except
// one placed with the link to try ordering.
func (a *App) forCustomers(b *Branch, try string) error {
	if b.Preparing && !a.TryOK(b, try) {
		return errOpeningSoon
	}
	return nil
}

// StorePrep is what the back office shows about a store getting ready.
type StorePrep struct {
	Preparing bool       `json:"preparing"`
	OpenedAt  *time.Time `json:"opened_at"`
	Slug      string     `json:"slug"`
	StoreNo   int        `json:"store_no"`
	// TryToken goes on the store's page as ?try=, for the owner to order as a
	// customer while nobody else can; TryLeft is how many new ones may still
	// be made today.
	TryToken string `json:"try_token,omitempty"`
	TryLeft  int    `json:"try_left"`
	// Sells is whether the store sells for delivery or pickup at all (the
	// mall only lists such stores).
	Sells bool `json:"sells"`
	// NeedsApproval: opening waits for the platform's agreement (§8.6);
	// OpenRequestedAt is when the owner asked.
	NeedsApproval   bool       `json:"needs_approval"`
	OpenRequestedAt *time.Time `json:"open_requested_at"`
	// Archived: the system archived the store because it never opened
	// (§8.7); the owner brings it back with one click.
	Archived bool `json:"archived"`
	// NewStore is the store's limits while it is new (§8.2), nil after.
	NewStore *NewStoreLimits `json:"new_store"`
	// HireOnly: a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §4.3):
	// it never opens; "开通点单" makes it a store that sells
	HireOnly bool `json:"hire_only"`
	// HomesOnly: a real estate agent who only lists homes (docs/HOMES_DESIGN.md FY55): it never opens
	HomesOnly bool `json:"homes_only"`
}

// needsApproval says whether a store of the merchant waits for the
// platform to open: the platform asks for it of self-service stores.
func needsApproval(ctx context.Context, q Querier, branchID int64) (bool, error) {
	set, err := readSignupSettings(ctx, q)
	if err != nil || set.Approval != "platform" {
		return false, err
	}
	var self bool
	err = q.QueryRow(ctx, `SELECT m.source = 'self' FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`,
		branchID).Scan(&self)
	return self, err
}

func (a *App) storePrep(ctx context.Context, q Querier, branchID int64) (*StorePrep, error) {
	b, err := scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return nil, err
	}
	var day *time.Time
	var count int
	out := &StorePrep{Preparing: b.Preparing, OpenedAt: b.OpenedAt, Slug: b.Slug, StoreNo: b.StoreNo, Sells: b.DeliveryEnabled || b.PickupEnabled,
		TryLeft: TryDailyLimit, HireOnly: b.HireOnly(), HomesOnly: b.HomesOnly()}
	if err := q.QueryRow(ctx, `SELECT b.try_day, b.try_count, b.open_requested_at, m.archived_at IS NOT NULL AND m.status = 'suspended'
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, branchID).
		Scan(&day, &count, &out.OpenRequestedAt, &out.Archived); err != nil {
		return nil, err
	}
	if b.Preparing {
		if out.NeedsApproval, err = needsApproval(ctx, q, branchID); err != nil {
			return nil, err
		}
	} else {
		out.OpenRequestedAt = nil
	}
	if out.NewStore, err = newStoreLimits(ctx, q, branchID); err != nil {
		return nil, err
	}
	if b.Preparing {
		out.TryToken = a.tryToken(b)
		if day != nil && day.Format("2006-01-02") == time.Now().In(b.location()).Format("2006-01-02") {
			out.TryLeft = max(0, TryDailyLimit-count)
		}
	} else {
		out.TryLeft = 0
	}
	return out, nil
}

// StorePrep tells whether the store is still getting ready, with its link to
// try ordering (made the first time it is asked for).
func (a *App) StorePrep(ctx context.Context, branchID int64) (*StorePrep, error) {
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET try_nonce=$2 WHERE id=$1 AND opened_at IS NULL AND try_nonce IS NULL`,
		branchID, randomBytes(16)); err != nil {
		return nil, err
	}
	return a.storePrep(ctx, a.DB, branchID)
}

// NewTryLink ends the store's link to try ordering and makes another, at
// most five times a day.
func (a *App) NewTryLink(ctx context.Context, branchID int64, actor Actor) (*StorePrep, error) {
	var out *StorePrep
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var opened *time.Time
		var tz string
		var day *time.Time
		var count int
		err := tx.QueryRow(ctx, `SELECT opened_at, timezone, try_day, try_count FROM branches WHERE id=$1 FOR UPDATE`, branchID).
			Scan(&opened, &tz, &day, &count)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if opened != nil {
			return Err(http.StatusConflict, "STORE_OPEN", "the store is open: customers order on its page")
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		today := time.Now().In(loc).Format("2006-01-02")
		if day == nil || day.Format("2006-01-02") != today {
			count = 0
		}
		if count >= TryDailyLimit {
			return Err(http.StatusTooManyRequests, "TRY_LIMIT", "a new link can be made five times a day")
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET try_nonce=$2, try_day=$3::date, try_count=$4 WHERE id=$1`,
			branchID, randomBytes(16), today, count+1); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "store.try_link", nil); err != nil {
			return err
		}
		out, err = a.storePrep(ctx, tx, branchID)
		return err
	})
	return out, err
}

// OpenStore opens a store that was getting ready to customers, once every
// required step of the opening guide is done. mall says whether it is listed
// in the mall too (mall_listed). Opening a store that is already open changes
// nothing. While the platform's agreement is needed (§8.6), the owner asks
// instead, and the platform opens it from its list of new stores.
func (a *App) OpenStore(ctx context.Context, branchID int64, mall bool, actor Actor) (*StorePrep, error) {
	var out *StorePrep
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var suspended bool
		if err := tx.QueryRow(ctx, `SELECT m.status = 'suspended' FROM branches b JOIN merchants m ON m.id = b.merchant_id
			WHERE b.id=$1 FOR UPDATE OF b`, branchID).Scan(&suspended); err != nil {
			return err
		}
		if suspended {
			return Err(http.StatusConflict, "MERCHANT_SUSPENDED", "the store is suspended or archived and cannot open")
		}
		var hireOnly, homesOnly bool
		if err := tx.QueryRow(ctx, `SELECT 'hire' = ANY (service_modes), 'homes' = ANY (service_modes) FROM branches WHERE id=$1`, branchID).
			Scan(&hireOnly, &homesOnly); err != nil {
			return err
		}
		if hireOnly {
			return errHireOnlyStore
		}
		if homesOnly {
			return errHomesOnlyStore
		}
		// the steps of the opening guide it cannot open without (§6.2)
		if err := checkReadyToOpen(ctx, tx, branchID); err != nil {
			return err
		}
		wait, err := needsApproval(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if wait {
			tag, err := tx.Exec(ctx, `UPDATE branches SET open_requested_at=coalesce(open_requested_at, now()), mall_listed=$2
				WHERE id=$1 AND opened_at IS NULL AND deleted_at IS NULL`, branchID, mall)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if err := audit(ctx, tx, branchID, 0, actor, "store.open_request", map[string]any{"mall": mall}); err != nil {
					return err
				}
			}
			out, err = a.storePrep(ctx, tx, branchID)
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE branches SET opened_at=now(), open_requested_at=NULL, mall_listed=$2, try_nonce=NULL
			WHERE id=$1 AND opened_at IS NULL AND deleted_at IS NULL`, branchID, mall)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			if err := audit(ctx, tx, branchID, 0, actor, "store.open", map[string]any{"mall": mall}); err != nil {
				return err
			}
			if err := branchChanged(ctx, tx, branchID); err != nil {
				return err
			}
		}
		out, err = a.storePrep(ctx, tx, branchID)
		return err
	})
	return out, err
}

// SignupWhere is what the third screen of the sign-up shows under the pin:
// the money and the clock that the place gives the store (§5.4). An unknown
// country has no currency, and the store cannot be opened there.
type SignupWhere struct {
	Currency string `json:"currency"`
	Timezone string `json:"timezone"`
}

func SignupWhereOf(cc string, lat, lng float64) SignupWhere {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if CurrencyOf(cc) == "" {
		return SignupWhere{}
	}
	return SignupWhere{Currency: CurrencyOf(cc), Timezone: TimezoneOf(cc, lat, lng)}
}

// SignupCountries are the countries a store can be opened in when the
// platform has no map: the ones whose money is known, in code order.
func SignupCountries() []string {
	out := make([]string, 0, len(currencyByCountry))
	for cc := range currencyByCountry {
		out = append(out, cc)
	}
	sort.Strings(out)
	return out
}

// SaveModes sets how a store sells (docs/ORDER_KIND_DESIGN.md §9): goods
// (delivery, pickup, dine-in), services at the store, or both. The back
// office shows the pages of what it sells. A merchant that only hires opens
// ordering instead (OpenOrdering).
func (a *App) SaveModes(ctx context.Context, branchID int64, modes []string, actor Actor) ([]string, error) {
	clean, err := cleanModes(modes)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		was, err := featStoreAt(ctx, tx, branchID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE branches SET service_modes=$2 WHERE id=$1 AND NOT service_modes && ARRAY['hire', 'homes']
			AND deleted_at IS NULL`, branchID, clean)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var homes bool
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT 'homes' = ANY (service_modes) FROM branches WHERE id=$1), false)`, branchID).
				Scan(&homes); err != nil {
				return err
			}
			if homes {
				return errHomesOnlyStore
			}
			return errHireOnlyStore
		}
		if err := parcelOwnWallet(ctx, tx, branchID, clean); err != nil {
			return err
		}
		if err := askHome(ctx, tx, branchID, clean); err != nil {
			return err
		}
		if err := startModes(ctx, tx, branchID, clean); err != nil {
			return err
		}
		if err := a.newModeFeatures(ctx, tx, branchID, was); err != nil {
			return err
		}
		if err := branchChanged(ctx, tx, branchID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "store.modes", map[string]any{"modes": clean})
	})
	return clean, err
}

// startModes gives a store that takes bookings or parcels on later what
// signing up with them gives (review 5b80f72 B12b-14): its industry's
// booking rules while it has none of its own, its questions about the
// guest, and the usual parcel extras while it has none.
func startModes(ctx context.Context, tx pgx.Tx, branchID int64, modes []string) error {
	var bt string
	if err := tx.QueryRow(ctx, `SELECT business_type FROM branches WHERE id=$1`, branchID).Scan(&bt); err != nil {
		return err
	}
	if slices.Contains(modes, "visit") || slices.Contains(modes, "home") {
		if _, err := tx.Exec(ctx, `UPDATE branches SET booking_settings=$2 WHERE id=$1 AND booking_settings = '{}'::jsonb`,
			branchID, bookingDefaultsJSON(bt)); err != nil {
			return err
		}
		if err := seedForms(ctx, tx, branchID, bt); err != nil {
			return err
		}
	}
	if slices.Contains(modes, "parcel") {
		var has bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcel_extras WHERE branch_id=$1)`, branchID).Scan(&has); err != nil {
			return err
		}
		if !has {
			return seedParcelStore(ctx, tx, branchID)
		}
	}
	return nil
}

// errHireOnlyStore: a merchant who only hires has nothing to open; it opens
// ordering first (OpenOrdering).
var errHireOnlyStore = Err(http.StatusConflict, "HIRE_ONLY", "this merchant only hires: open ordering first")

// errHomesOnlyStore: a real estate agent who only lists homes has nothing to
// open nor to sell (docs/HOMES_DESIGN.md FY55).
var errHomesOnlyStore = Err(http.StatusConflict, "HOMES_ONLY", "this store only lists homes")

// parcelOwnWallet: a parcel forwarder's store keeps its balances its own
// (claims are paid into them), so a store whose merchant's wallet of its
// currency is one for all stores cannot take parcels on (WALLET_PARCEL).
func parcelOwnWallet(ctx context.Context, tx pgx.Tx, branchID int64, modes []string) error {
	if !slices.Contains(modes, "parcel") {
		return nil
	}
	var cur string
	if err := tx.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&cur); err != nil {
		return err
	}
	if _, chain, err := walletBook(ctx, tx, branchID, cur); err != nil {
		return err
	} else if chain {
		return errWalletParcel
	}
	return nil
}

// OpenOrdering makes a merchant who only hires a store that sells
// (docs/OPEN_HIRING_DESIGN.md §4.3, "开通点单"): the ways it will sell take
// the place of "hire", and the opening guide takes it from there, as for any
// store getting ready.
func (a *App) OpenOrdering(ctx context.Context, branchID int64, modes []string, actor Actor) error {
	clean, err := cleanModes(modes)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, m := range clean {
		want[m] = true
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET service_modes=$2, delivery_enabled=$3, pickup_enabled=$4
			WHERE id=$1 AND 'hire' = ANY (service_modes) AND deleted_at IS NULL`, branchID, clean, want["delivery"], want["pickup"])
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_HIRE_ONLY", "the store sells already")
		}
		// the days a store still getting ready has (SweepNewStores) count
		// from now, not from when it signed up to hire (review 5b80f72 B12b-5)
		if _, err := tx.Exec(ctx, `UPDATE merchants SET restored_at=now()
			WHERE id = (SELECT merchant_id FROM branches WHERE id=$1)`, branchID); err != nil {
			return err
		}
		// as SaveModes has it (review 5b80f72 B12b-7: this way in left it out)
		if err := parcelOwnWallet(ctx, tx, branchID, clean); err != nil {
			return err
		}
		if err := askHome(ctx, tx, branchID, clean); err != nil {
			return err
		}
		if err := startModes(ctx, tx, branchID, clean); err != nil {
			return err
		}
		// it begins basic (docs/MERCHANT_FEATURES_DESIGN.md §4, GJ20), but it
		// was hiring: 招聘 stays on, with its jobs and their applicants
		if err := a.switchFeature(ctx, tx, branchID, "hiring", true, 0, "system"); err != nil {
			return err
		}
		// and what the platform has new stores of its kind open with (GJ18)
		if err := a.newStoreFeatures(ctx, tx, branchID); err != nil {
			return err
		}
		// the people it has go on signing in: 员工 on, whatever new stores
		// start with (GJ31)
		if people, err := staffSigningIn(ctx, tx, branchID); err != nil {
			return err
		} else if people[0].Count > 0 {
			if err := a.staffOn(ctx, tx, branchID, 0, "system"); err != nil {
				return err
			}
		}
		if err := branchChanged(ctx, tx, branchID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "store.open_ordering", map[string]any{"modes": clean})
	})
}
