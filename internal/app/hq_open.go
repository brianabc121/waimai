package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Opening and closing stores from the head office (docs/CHAIN_DESIGN.md
// §6.3, §6.4, Q3, Q4): the boss, or an administrator ticked for it, opens a
// store in three steps (where it is, what to copy from a store of theirs,
// who runs it) and closes one once nothing is owed.

// HQCopy is what step 2 copies from the store From. Settings, Templates and
// Items carry prices, so they are copied only into a store of the same
// money (errCopyCurrency); Items needs the templates they use and takes
// them along.
type HQCopy struct {
	Settings  bool `json:"settings"`
	Items     bool `json:"items"`
	Templates bool `json:"templates"`
	Perms     bool `json:"perms"`
	Tables    bool `json:"tables"`
}

// HQOpenPerson is someone who goes to the new store: a person of the
// merchant's stores or head office (UserID), or a new account (New); Role
// is manager, cashier or staff (the store manager is a manager).
type HQOpenPerson struct {
	UserID int64    `json:"user_id"`
	New    *NewUser `json:"new"`
	Role   string   `json:"role"`
}

type HQOpenInput struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	// PhoneExt is the store number's extension (docs/PHONE_CHECK_DESIGN.md §8)
	PhoneExt string      `json:"phone_ext"`
	Modes    []string    `json:"modes"`
	Place    SignupPlace `json:"place"`
	From     int64       `json:"from"`
	Copy     HQCopy      `json:"copy"`
	Groups   []int64     `json:"groups"`
	// Manager runs the store (step 3); People come along from other stores.
	Manager *HQOpenPerson  `json:"manager"`
	People  []HQOpenPerson `json:"people"`
}

// HQOpened is the new store and what went into it.
type HQOpened struct {
	BranchID  int64  `json:"branch_id"`
	Slug      string `json:"slug"`
	Currency  string `json:"currency"`
	Items     int    `json:"items"`
	HQItems   int    `json:"hq_items"`
	Templates int    `json:"templates"`
	Tables    int    `json:"tables"`
	People    int    `json:"people"`
	// Brand: the head office brand the new store is an outlet of, as the
	// store copied from is ("" none).
	Brand string `json:"brand"`
}

// outletLikeFrom makes the new store's main brand an outlet of the head
// office brand the store copied from is itself (its main brand): named
// 品牌名（门店名）, selling as the store does.
func outletLikeFrom(ctx context.Context, tx pgx.Tx, from, to int64, storeName string) (string, error) {
	var chainID int64
	var name, code, color, logo, cover, intro, status string
	err := tx.QueryRow(ctx, `SELECT c.id, c.name, c.code, c.color, c.logo_url, c.cover_url, c.intro, c.status
		FROM brands br JOIN chain_brands c ON c.id = br.chain_brand_id WHERE br.branch_id=$1 AND br.is_main`, from).
		Scan(&chainID, &name, &code, &color, &logo, &cover, &intro, &status)
	if isNoRows(err) || err == nil && status != "active" {
		return "", nil
	} else if err != nil {
		return "", err
	}
	outlet := []rune(name + "（" + storeName + "）")
	if len(outlet) > 40 {
		outlet = outlet[:40]
	}
	if _, err := tx.Exec(ctx, `UPDATE brands SET chain_brand_id=$2, code=$3, name=$4, name_en='', color=$5, logo_url=$6,
			cover_url=$7, intro=$8
		WHERE branch_id=$1 AND is_main`, to, chainID, code, string(outlet), color, logo, cover, intro); err != nil {
		return "", err
	}
	return name, nil
}

var (
	errSelfOpenOff  = Err(http.StatusForbidden, "SELF_OPEN_OFF", "the platform opens this merchant's stores: ask the platform")
	errMaxStores    = Err(http.StatusConflict, "MAX_STORES", "the merchant has as many stores as the platform allows")
	errCopyCurrency = Err(http.StatusConflict, "COPY_CURRENCY", "settings, option templates and goods carry prices: copy them only between stores of the same money")
)

var openModes = []string{"delivery", "pickup", "dine_in", "visit", "home", "parcel"}

func (in *HQOpenInput) clean() error {
	p := &in.Place
	for _, s := range []*string{&in.Name, &in.Phone, &p.CountryCode, &p.Country, &p.Province, &p.City, &p.District, &p.PostalCode, &p.Address, &p.Unit} {
		*s = strings.TrimSpace(*s)
	}
	p.CountryCode = strings.ToUpper(p.CountryCode)
	modes := []string{}
	for _, m := range openModes {
		if slices.Contains(in.Modes, m) {
			modes = append(modes, m)
		}
	}
	for _, m := range in.Modes {
		if !slices.Contains(openModes, m) {
			return ErrValidation("modes are delivery, pickup, dine_in, visit, home or parcel")
		}
	}
	in.Modes = modes
	n := utf8.RuneCountInString
	switch {
	case in.Name == "" || n(in.Name) > 40:
		return ErrValidation("enter the store's name, in up to 40 characters")
	case len(in.Modes) == 0:
		return ErrValidation("choose at least one way of selling")
	case (p.Lat == nil) != (p.Lng == nil) || p.Lat != nil && !validLatLng(LatLng{*p.Lat, *p.Lng}):
		return ErrValidation("pick where the store is on the map")
	case p.Lat == nil && (p.City == "" || p.Address == ""):
		return ErrValidation("enter the store's city and address")
	case len(p.CountryCode) != 2 || CurrencyOf(p.CountryCode) == "":
		return ErrValidation("choose the country the store is in")
	case n(in.Phone) > 40 || n(p.Country) > 100 || n(p.Province) > 100 || n(p.City) > 100 || n(p.District) > 100 ||
		n(p.PostalCode) > 20 || n(p.Address) > 240 || n(p.Unit) > 50:
		return ErrValidation("one of the fields is too long")
	case in.From == 0:
		return ErrValidation("choose the store to copy from")
	}
	if in.Copy.Items {
		in.Copy.Templates = true
	}
	// the store's number as kept, of the country the store is in
	var err error
	in.Phone, in.PhoneExt, err = bizPhone(in.Phone, in.PhoneExt, p.CountryCode)
	return err
}

// HQOpenStore opens a store of the merchant (§6.3). It starts getting ready
// (筹备中) with the opening guide, as a store opened by sign-up does.
func (a *App) HQOpenStore(ctx context.Context, s *HQScope, in HQOpenInput) (*HQOpened, error) {
	if s.ReadOnly || !s.Can(PermHQOpen) {
		return nil, errHQForbidden
	}
	if err := in.clean(); err != nil {
		return nil, err
	}
	out := &HQOpened{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		_, status, deletedAt, err := lockMerchant(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		if deletedAt != nil {
			return ErrNotFound
		}
		if status != "active" {
			return errMerchantSuspended
		}
		var selfOpen bool
		var maxStores *int
		var stores int
		if err := tx.QueryRow(ctx, `SELECT m.self_open, m.max_stores,
				(SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)
			FROM merchants m WHERE m.id=$1`, s.MerchantID).Scan(&selfOpen, &maxStores, &stores); err != nil {
			return err
		}
		if !selfOpen {
			return errSelfOpenOff
		}
		if maxStores != nil && stores >= *maxStores {
			return errMaxStores
		}
		// the store copied from
		var from struct {
			currency, businessType, menuLang, country, timezone string
		}
		err = tx.QueryRow(ctx, `SELECT currency, business_type, menu_lang, country_code, timezone FROM branches
			WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL`, in.From, s.MerchantID).
			Scan(&from.currency, &from.businessType, &from.menuLang, &from.country, &from.timezone)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		p := in.Place
		cur := CurrencyOf(p.CountryCode)
		if cur != from.currency && (in.Copy.Settings || in.Copy.Templates || in.Copy.Items) {
			return errCopyCurrency
		}
		lat, lng := 0.0, 0.0
		tz := ""
		switch {
		case p.Lat != nil:
			lat, lng = *p.Lat, *p.Lng
			tz = TimezoneOf(p.CountryCode, lat, lng)
		case p.CountryCode == from.country:
			// not on the map: the clock of the store copied from, in the same
			// country (review 5b80f72 B10-11)
			tz = from.timezone
		case TimezoneNeedsPlace(p.CountryCode):
			return ErrD(http.StatusUnprocessableEntity, "PLACE_NEEDED", "pick the store on the map: the country has more than one time zone",
				map[string]any{"country": p.CountryCode})
		default:
			tz = TimezoneOf(p.CountryCode, 0, 0)
		}
		address := p.Address
		if p.Unit != "" {
			address = strings.TrimSpace(p.Unit + " " + address)
		}
		var storeNo int
		if err := tx.QueryRow(ctx, `SELECT nextval('branch_store_no_seq')`).Scan(&storeNo); err != nil {
			return err
		}
		slug, err := freeSlug(ctx, tx, in.Name, storeNo)
		if err != nil {
			return err
		}
		code, err := freeStoreCode(ctx, tx, in.Name, storeNo)
		if err != nil {
			return err
		}
		has := func(m string) bool { return slices.Contains(in.Modes, m) }
		// the same defaults as a store opened by sign-up (docs/MERCHANT_SIGNUP_DESIGN.md
		// §5.5); not open to customers until its owner opens it; the basics
		// only (普通版), then what the head office hands down, its features
		// too (docs/MERCHANT_FEATURES_DESIGN.md §10)
		if err := tx.QueryRow(ctx, `INSERT INTO branches (merchant_id, slug, name, timezone, currency, address, phone,
			tax_rate_bp, tax_inclusive, service_charge_bp, packaging_fee, min_order_amount, open_time, close_time,
			delivery_enabled, pickup_enabled, notify_sms, lat, lng, country_code, country, province, city, district, postal_code,
			menu_lang, store_code, store_no, business_type, service_modes, opened_at, try_nonce, phone_ext, features_basic)
			VALUES ($1,$2,$3,$4,$5,$6,$7, 0, true, 0, 0, 0, '10:00', '22:00', $8, $9, false, $10, $11, $12, $13, $14, $15, $16, $17,
			$18, $19, $20, $21, $22, NULL, $23, $24, true) RETURNING id`,
			s.MerchantID, slug, in.Name, tz, cur, address, in.Phone, has("delivery"), has("pickup"),
			p.Lat, p.Lng, p.CountryCode, p.Country, p.Province, p.City, p.District, p.PostalCode, from.menuLang, code, storeNo,
			from.businessType, in.Modes, randomBytes(16), in.PhoneExt).Scan(&out.BranchID); err != nil {
			return err
		}
		out.Slug, out.Currency = slug, cur
		bid := out.BranchID
		// what the platform has new stores of its kind open with (GJ18);
		// what the store copied from has, and the hand-down, come over it
		if err := a.newStoreFeatures(ctx, tx, bid); err != nil {
			return err
		}
		// a store that takes parcels is not opened into a wallet shared by
		// the chain (as SaveModes has it; review 5b80f72 B12b-7)
		if err := parcelOwnWallet(ctx, tx, bid, in.Modes); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO branch_categories (branch_id, category_id)
			SELECT $1, category_id FROM branch_categories WHERE branch_id=$2 ON CONFLICT DO NOTHING`, bid, in.From); err != nil {
			return err
		}
		if in.Copy.Settings {
			if err := copyStoreSettings(ctx, tx, in.From, bid); err != nil {
				return err
			}
		} else {
			if err := askHome(ctx, tx, bid, in.Modes); err != nil {
				return err
			}
			if has("visit") || has("home") {
				if _, err := tx.Exec(ctx, `UPDATE branches SET booking_settings=$2 WHERE id=$1`, bid,
					bookingDefaultsJSON(from.businessType)); err != nil {
					return err
				}
			}
		}
		if has("visit") || has("home") {
			if err := seedForms(ctx, tx, bid, from.businessType); err != nil {
				return err
			}
		}
		if has("parcel") {
			// copying the settings brings the store's extras along; a store
			// copied from one with none starts with the usual ones (review
			// 5b80f72 B10-10). The lines are not copied, so an extra offered
			// on some lines only comes switched off, for the store to say
			// which of its own lines have it: on, every line would charge it
			// (review 21f1e0c B09+B10+B11+B12a-5)
			copied := int64(0)
			if in.Copy.Settings {
				tag, err := tx.Exec(ctx, `INSERT INTO parcel_extras (branch_id, name, name_en, price, per, active, sort)
					SELECT $1, name, name_en, price, per, active AND cardinality(line_ids) = 0, sort
					FROM parcel_extras WHERE branch_id=$2 ORDER BY sort, id`, bid, in.From)
				if err != nil {
					return err
				}
				copied = tag.RowsAffected()
			}
			if copied == 0 {
				if err := seedParcelStore(ctx, tx, bid); err != nil {
					return err
				}
			}
		}
		cp := newStoreCopy()
		if in.Copy.Settings || in.Copy.Items {
			if err := cp.stationsOf(ctx, tx, in.From, bid); err != nil {
				return err
			}
		}
		if in.Copy.Templates {
			if out.Templates, err = cp.copyTemplates(ctx, tx, in.From, bid); err != nil {
				return err
			}
		} else if set := starterSetOf(from.businessType); set != nil {
			if _, err := addStarters(ctx, tx, bid, set.Templates, set.Key); err != nil {
				return err
			}
		}
		if in.Copy.Items {
			if err := saleMark(ctx, tx, s.UserID, "new_store"); err != nil {
				return err
			}
			if out.Items, err = cp.copyItems(ctx, tx, in.From, bid); err != nil {
				return err
			}
		}
		// the head office's table when it has one (Q22); otherwise the old
		// store's as it works there, through the store's own save (its
		// change log too); defaults stay defaults
		hqPerms, err := hqPermsToNewStore(ctx, tx, s.UserID, s.MerchantID, bid)
		if err != nil {
			return err
		}
		if in.Copy.Perms && !hqPerms {
			conf, err := branchPerms(ctx, tx, []int64{in.From})
			if err != nil {
				return err
			}
			if err := saveRolePerms(ctx, tx, s.UserID, bid, RolePermsInput{Cashier: permsFor(conf, in.From, "cashier"),
				Manager: permsFor(conf, in.From, "manager")}); err != nil {
				return err
			}
			// with the page they are changed on (角色权限, F40: GJ11)
			if err := writeFeature(ctx, tx, bid, "roles", true, 0, "system"); err != nil {
				return err
			}
		}
		if in.Copy.Tables {
			rows, err := tx.Query(ctx, `SELECT name, active, sort, area, seats FROM dining_tables WHERE branch_id=$1 ORDER BY sort, id`, in.From)
			if err != nil {
				return err
			}
			type table struct {
				name, area  string
				active      bool
				sort, seats int
			}
			var tables []table
			for rows.Next() {
				var t table
				if err := rows.Scan(&t.name, &t.active, &t.sort, &t.area, &t.seats); err != nil {
					rows.Close()
					return err
				}
				tables = append(tables, t)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, t := range tables {
				if _, err := tx.Exec(ctx, `INSERT INTO dining_tables (branch_id, name, qr_token, active, sort, area, seats)
					VALUES ($1,$2,$3,$4,$5,$6,$7)`, bid, t.name, base64.RawURLEncoding.EncodeToString(randomBytes(12)),
					t.active, t.sort, t.area, t.seats); err != nil {
					return err
				}
			}
			out.Tables = len(tables)
		}
		// the groups it is in, then the head office's people (bosses own it,
		// administrators and the groups' area managers manage it)
		if g := uniqueIDs(in.Groups); len(g) > 0 {
			tag, err := tx.Exec(ctx, `INSERT INTO store_group_members (group_id, branch_id)
				SELECT id, $2 FROM store_groups WHERE merchant_id=$1 AND id = ANY($3)`, s.MerchantID, bid, g)
			if err != nil {
				return err
			}
			if int(tag.RowsAffected()) != len(g) {
				return ErrNotFound
			}
		}
		if err := syncHQRoles(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		// the head office's goods for this store, at its groups' prices (§7.2)
		if out.HQItems, err = a.hqToNewStore(ctx, tx, s.MerchantID, bid, s.UserID); err != nil {
			return err
		}
		// the store copied from is an outlet of a head office brand: so is
		// the new one (§8.1, §24.11)
		if !has("parcel") {
			if out.Brand, err = outletLikeFrom(ctx, tx, in.From, bid, in.Name); err != nil {
				return err
			}
			// with its brand's menu, when the head office writes it (§8.2)
			if err := syncOutletMenus(ctx, tx, []int64{bid}); err != nil {
				return err
			}
		}
		// and the head office's promotions for every store (§10.1)
		if err := syncHQPromos(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		// and the settings it last handed down, over those copied (§13)
		if err := a.hqSettingsForNewStore(ctx, tx, s.MerchantID, bid, s.UserID); err != nil {
			return err
		}
		people := in.People
		if in.Manager != nil {
			m := *in.Manager
			m.Role = "manager"
			people = append([]HQOpenPerson{m}, people...)
		}
		// opened with people, it has 员工 on, whatever new stores start with
		if len(people) > 0 {
			on, err := featureLive(ctx, tx, bid, "staff")
			if err != nil {
				return err
			}
			if !on {
				if err := a.switchFeature(ctx, tx, bid, "staff", true, s.UserID, "hq"); err != nil {
					return err
				}
			}
		}
		for _, x := range people {
			added, err := addToStore(ctx, tx, s.MerchantID, bid, in.From, x)
			if err != nil {
				return err
			}
			if added {
				out.People++
			}
		}
		if err := branchChanged(ctx, tx, bid); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "store.open", map[string]any{"branch_id": bid, "name": in.Name,
			"from": in.From, "copy": in.Copy, "items": out.Items, "templates": out.Templates})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var errMerchantSuspended = Err(http.StatusForbidden, "MERCHANT_SUSPENDED", "the platform has stopped this merchant")

// addToStore puts someone of the merchant into one of its stores at a role
// (docs/CHAIN_DESIGN.md §11.1, Q21): a person of its stores or head office,
// or a new account. Someone already there (by the head office too) stays as
// they are; added is false then.
func addToStore(ctx context.Context, tx pgx.Tx, merchantID, branchID, from int64, x HQOpenPerson) (added bool, err error) {
	switch x.Role {
	case "manager", "cashier", "staff":
	default:
		return false, ErrValidation("the role at the store is manager, cashier or staff")
	}
	if x.New != nil {
		nu := *x.New
		nu.Role = x.Role
		// only the manager is made new here: a refused number is theirs
		_, err := createUser(ctx, tx, nu, branchID)
		return err == nil, phoneField(err, "manager")
	}
	var ours bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE u.id=$2 AND u.deleted_at IS NULL AND u.active AND (
			EXISTS (SELECT 1 FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
				WHERE r.user_id = u.id AND b.merchant_id=$1 AND b.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM merchant_roles m WHERE m.user_id = u.id AND m.merchant_id=$1)))`,
		merchantID, x.UserID).Scan(&ours); err != nil {
		return false, err
	}
	if !ours {
		return false, ErrNotFound
	}
	tag, err := tx.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		x.UserID, branchID, x.Role)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	// a rider or packer at the store copied from rides or packs here too;
	// kitchen stations and the store's own posts are set at the new store
	if x.Role == "staff" && from != 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind)
			SELECT DISTINCT user_id, $2::bigint, kind FROM staff_posts WHERE user_id=$1 AND branch_id=$3 AND kind IN ('rider', 'packing')
			ON CONFLICT DO NOTHING`, x.UserID, branchID, from); err != nil {
			return false, err
		}
	}
	return true, nil
}

// HQCopyFrom is what a store would give a new one (§6.3 step 2): its
// settings in short and how many goods, templates and tables it has.
type HQCopyFrom struct {
	BranchID        int64  `json:"branch_id"`
	Currency        string `json:"currency"`
	TaxRateBP       int    `json:"tax_rate_bp"`
	TaxInclusive    bool   `json:"tax_inclusive"`
	ServiceChargeBP int    `json:"service_charge_bp"`
	PackagingFee    int64  `json:"packaging_fee"`
	OpenTime        string `json:"open_time"`
	CloseTime       string `json:"close_time"`
	Items           int    `json:"items"`
	Templates       int    `json:"templates"`
	Tables          int    `json:"tables"`
	PermsOwn        bool   `json:"perms_own"`
	// HQPerms: the head office hands new stores its own table (Q22).
	HQPerms bool `json:"hq_perms"`
}

func (a *App) HQCopyPreview(ctx context.Context, s *HQScope, branchID int64) (*HQCopyFrom, error) {
	if !s.Can(PermHQOpen) {
		return nil, errHQForbidden
	}
	c := &HQCopyFrom{BranchID: branchID}
	err := a.DB.QueryRow(ctx, `SELECT b.currency, b.tax_rate_bp, b.tax_inclusive, b.service_charge_bp, b.packaging_fee,
			b.open_time, b.close_time,
			(SELECT count(*) FROM menu_items i JOIN menu_categories c ON c.id = i.category_id
				WHERE i.branch_id = b.id AND NOT i.archived AND NOT c.archived AND i.hq_item_id IS NULL),
			(SELECT count(*) FROM option_templates t WHERE t.branch_id = b.id AND t.purpose <> 'item_note' AND t.hq_template_id IS NULL),
			(SELECT count(*) FROM dining_tables d WHERE d.branch_id = b.id),
			EXISTS (SELECT 1 FROM branch_role_perms p WHERE p.branch_id = b.id),
			EXISTS (SELECT 1 FROM hq_role_perms h WHERE h.merchant_id = b.merchant_id)
		FROM branches b WHERE b.id=$1 AND b.merchant_id=$2 AND b.deleted_at IS NULL`, branchID, s.MerchantID).
		Scan(&c.Currency, &c.TaxRateBP, &c.TaxInclusive, &c.ServiceChargeBP, &c.PackagingFee, &c.OpenTime, &c.CloseTime,
			&c.Items, &c.Templates, &c.Tables, &c.PermsOwn, &c.HQPerms)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return c, err
}

// storeSettings are the columns of a store copied with its settings (§6.3
// step 2: tax, service charge, packaging fee, order taking, payment
// methods, opening hours and the like); where it is, its name, numbers and
// codes, and its state are its own. A reset time set for later goes with
// day_reset_time, as the pair the store reads its business day from
// (review 4985cb9 D2-2). Whether cash is rounded at the door and change may
// be kept as a balance are on the payments page like the ways to pay
// (review d70f746 B01…B03-10).
const storeSettings = `tax_rate_bp, tax_inclusive, service_charge_bp, packaging_fee, min_order_amount, accept_timeout_minutes,
	open_time, close_time, prep_minutes, zone_mode, zone_tolerance_m, kitchen_slow_minutes, detour_percent,
	detour_meters, notice, intro, contact_fields, tagline, chat_enabled, chat_auto_reply_on, chat_auto_reply,
	menu_langs_off, dine_presets, addon_confirm_minutes, cook_target_minutes, pay_settings, discount_reasons, queue_settings,
	day_reset_time, credit_approve_over, credit_daily_limit, topup_approve_over, chat_reply_time,
	staff_langs, features, booking_settings, service_fee_on_service, pack_approve_over, parcel_settings, notify_sms,
	day_reset_next, day_reset_from, cash_rounding`

func copyStoreSettings(ctx context.Context, tx pgx.Tx, from, to int64) error {
	if _, err := tx.Exec(ctx, `UPDATE branches n SET (`+storeSettings+`) = (SELECT `+storeSettings+` FROM branches s WHERE s.id=$1)
		WHERE n.id=$2`, from, to); err != nil {
		return err
	}
	// and its 进阶功能: a store opened like another has what it has (one
	// opened without its settings has the basics, docs/MERCHANT_FEATURES_DESIGN.md
	// §10); those the new store does not have stay unseen
	_, err := tx.Exec(ctx, `INSERT INTO branch_features (branch_id, feature, enabled, source)
		SELECT $2, k, feature_on($1, k), 'system' FROM unnest($3::text[]) k
		ON CONFLICT (branch_id, feature) DO UPDATE SET enabled = EXCLUDED.enabled, changed_at = now(), source = 'system'`,
		from, to, switchableKeys())
	return err
}

// storeCopy keeps the new ids of what was copied, to point the copies of
// the next tables at.
type storeCopy struct {
	stations, templates, tplItems, cats, items, groups, options map[int64]int64
}

func newStoreCopy() *storeCopy {
	return &storeCopy{stations: map[int64]int64{}, templates: map[int64]int64{}, tplItems: map[int64]int64{},
		cats: map[int64]int64{}, items: map[int64]int64{}, groups: map[int64]int64{}, options: map[int64]int64{}}
}

// stationsOf copies the store's kitchen stations, which goods go to.
func (cp *storeCopy) stationsOf(ctx context.Context, tx pgx.Tx, from, to int64) error {
	return copyEach(ctx, tx, cp.stations, `SELECT id FROM kitchen_stations WHERE branch_id=$1 ORDER BY id`, []any{from},
		`INSERT INTO kitchen_stations (branch_id, name, name_en, active, sort)
		SELECT $2, name, name_en, active, sort FROM kitchen_stations WHERE id=$1 RETURNING id`, to)
}

// copyEach copies the rows the first query lists, one by one, with insert
// (whose $1 is the row's id, the rest args), and keeps old id → new id.
func copyEach(ctx context.Context, tx pgx.Tx, ids map[int64]int64, list string, listArgs []any, insert string, args ...any) error {
	rows, err := tx.Query(ctx, list, listArgs...)
	if err != nil {
		return err
	}
	var old []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		old = append(old, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range old {
		var n int64
		if err := tx.QueryRow(ctx, insert, append([]any{id}, args...)...).Scan(&n); err != nil {
			return fmt.Errorf("copy %d: %w", id, err)
		}
		ids[id] = n
	}
	return nil
}

// keys and values of an id map, as two lists for unnest.
func idPairs(m map[int64]int64) (olds, news []int64) {
	for k, v := range m {
		olds = append(olds, k)
		news = append(news, v)
	}
	return
}

// copyTranslations copies the translations of entity's rows to their
// copies at the new store.
func copyTranslations(ctx context.Context, tx pgx.Tx, entity string, ids map[int64]int64, to int64) error {
	if len(ids) == 0 {
		return nil
	}
	olds, news := idPairs(ids)
	_, err := tx.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash,
			provider, updated_by, updated_at, prev_text)
		SELECT t.entity, m.n, t.field, t.lang, $4, t.text, t.status, t.source_hash, t.provider, t.updated_by, now(), t.prev_text
		FROM content_translations t JOIN unnest($2::bigint[], $3::bigint[]) AS m(o, n) ON m.o = t.entity_id
		WHERE t.entity=$1 ON CONFLICT DO NOTHING`, entity, olds, news, to)
	return err
}

// templates copies the store's option templates (sizes, extras, flavours,
// notes), their items and the ways of selling they are used for.
func (cp *storeCopy) copyTemplates(ctx context.Context, tx pgx.Tx, from, to int64) (int, error) {
	// every store has its item note (商品备注, made with the store): the new
	// store's takes the old one's wording and tags
	var oldNote, newNote int64
	err := tx.QueryRow(ctx, `SELECT o.id, n.id FROM option_templates o, option_templates n
		WHERE o.branch_id=$1 AND o.purpose='item_note' AND n.branch_id=$2 AND n.purpose='item_note'`, from, to).Scan(&oldNote, &newNote)
	if err != nil && !isNoRows(err) {
		return 0, err
	}
	if oldNote != 0 {
		if _, err := tx.Exec(ctx, `UPDATE option_templates n SET (name, title, title_en, icon, min_select, max_select, allow_qty,
				priced, free_text, max_chars, placeholder, sort, timed) = (SELECT name, title, title_en, icon, min_select, max_select,
				allow_qty, priced, free_text, max_chars, placeholder, sort, timed FROM option_templates WHERE id=$1)
			WHERE n.id=$2`, oldNote, newNote); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM option_template_items WHERE template_id=$1`, newNote); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM option_template_modes WHERE template_id=$1`, newNote); err != nil {
			return 0, err
		}
		cp.templates[oldNote] = newNote
	}
	if err := copyEach(ctx, tx, cp.templates, `SELECT id FROM option_templates WHERE branch_id=$1 AND purpose <> 'item_note' AND hq_template_id IS NULL ORDER BY id`, []any{from},
		`INSERT INTO option_templates (branch_id, purpose, name, title, title_en, icon, min_select, max_select, allow_qty, priced,
			free_text, max_chars, placeholder, sort, timed)
		SELECT $2, purpose, name, title, title_en, icon, min_select, max_select, allow_qty, priced, free_text, max_chars,
			placeholder, sort, timed FROM option_templates WHERE id=$1 RETURNING id`, to); err != nil {
		return 0, err
	}
	for old, n := range cp.templates {
		if _, err := tx.Exec(ctx, `INSERT INTO option_template_modes (template_id, mode)
			SELECT $2, mode FROM option_template_modes WHERE template_id=$1`, old, n); err != nil {
			return 0, err
		}
		items := map[int64]int64{}
		if err := copyEach(ctx, tx, items, `SELECT id FROM option_template_items WHERE template_id=$1 ORDER BY id`, []any{old},
			`INSERT INTO option_template_items (template_id, code, name, name_en, price, sold_out, active, sort, extra_min, preset)
			SELECT $2, code, name, name_en, price, sold_out, active, sort, extra_min, preset
			FROM option_template_items WHERE id=$1 RETURNING id`, n); err != nil {
			return 0, err
		}
		for k, v := range items {
			cp.tplItems[k] = v
		}
	}
	// what an option uses from the stock, for every item that does not set
	// its own (item_id is null; the items' own come with the items)
	olds, news := idPairs(cp.tplItems)
	if _, err := tx.Exec(ctx, `INSERT INTO option_stock_lines (template_item_id, stock_item_id, mode, qty, pct, channel)
		SELECT m.n, l.stock_item_id, l.mode, l.qty, l.pct, l.channel
		FROM option_stock_lines l JOIN unnest($1::bigint[], $2::bigint[]) AS m(o, n) ON m.o = l.template_item_id
		WHERE l.item_id IS NULL`, olds, news); err != nil {
		return 0, err
	}
	if err := copyTranslations(ctx, tx, "option_template", cp.templates, to); err != nil {
		return 0, err
	}
	return len(cp.templates), copyTranslations(ctx, tx, "option_item", cp.tplItems, to)
}

// items copies the store's goods on sale or put away (not those deleted):
// categories, goods, their own options, the templates they use and their
// own prices there, recipes and what they take from the stock.
func (cp *storeCopy) copyItems(ctx context.Context, tx pgx.Tx, from, to int64) (int, error) {
	if err := copyEach(ctx, tx, cp.cats, `SELECT id FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY id`, []any{from},
		`INSERT INTO menu_categories (branch_id, name, name_en, sort, archived, required, hq_category_id)
		SELECT $2, name, name_en, sort, archived, required, hq_category_id FROM menu_categories WHERE id=$1 RETURNING id`, to); err != nil {
		return 0, err
	}
	catOld, catNew := idPairs(cp.cats)
	stOld, stNew := idPairs(cp.stations)
	// the store's own goods; the head office's come from the head office (§7.2)
	if err := copyEach(ctx, tx, cp.items, `SELECT id FROM menu_items WHERE branch_id=$1 AND NOT archived AND hq_item_id IS NULL
			AND category_id = ANY($2) ORDER BY id`, []any{from, catOld},
		`INSERT INTO menu_items (branch_id, category_id, name, name_en, description, image_url, price, published, sold_out,
			needs_prep, delivery_available, pickup_available, sort, archived, station_id, photos, details, dine_in_available, code,
			kind, dur_do, dur_wait, dur_do2, buffer_min, online_bookable, price_from, staff_need, chosen_fee, book_shape, svc_where)
		SELECT $2, c.n, i.name, i.name_en, i.description, i.image_url, i.price, i.published, false, i.needs_prep,
			i.delivery_available, i.pickup_available, i.sort, false, s.n, i.photos, i.details, i.dine_in_available, i.code,
			i.kind, i.dur_do, i.dur_wait, i.dur_do2, i.buffer_min, i.online_bookable, i.price_from, i.staff_need, i.chosen_fee,
			i.book_shape, i.svc_where
		FROM menu_items i JOIN unnest($3::bigint[], $4::bigint[]) AS c(o, n) ON c.o = i.category_id
		LEFT JOIN unnest($5::bigint[], $6::bigint[]) AS s(o, n) ON s.o = i.station_id
		WHERE i.id=$1 RETURNING id`, to, catOld, catNew, stOld, stNew); err != nil {
		return 0, err
	}
	itOld, itNew := idPairs(cp.items)
	tOld, tNew := idPairs(cp.templates)
	tiOld, tiNew := idPairs(cp.tplItems)
	// an item's own option groups and options
	if err := copyEach(ctx, tx, cp.groups, `SELECT id FROM option_groups WHERE item_id = ANY($1) ORDER BY id`, []any{itOld},
		`INSERT INTO option_groups (item_id, name, name_en, min_select, max_select, sort, template_id)
		SELECT m.n, g.name, g.name_en, g.min_select, g.max_select, g.sort, t.n
		FROM option_groups g JOIN unnest($2::bigint[], $3::bigint[]) AS m(o, n) ON m.o = g.item_id
		LEFT JOIN unnest($4::bigint[], $5::bigint[]) AS t(o, n) ON t.o = g.template_id
		WHERE g.id=$1 RETURNING id`, itOld, itNew, tOld, tNew); err != nil {
		return 0, err
	}
	gOld, gNew := idPairs(cp.groups)
	if err := copyEach(ctx, tx, cp.options, `SELECT id FROM options WHERE group_id = ANY($1) ORDER BY id`, []any{gOld},
		`INSERT INTO options (group_id, name, name_en, price_delta, sold_out, sort, code, template_item_id, extra_min, preset, price_custom)
		SELECT g.n, o.name, o.name_en, o.price_delta, false, o.sort, o.code, ti.n, o.extra_min, o.preset, o.price_custom
		FROM options o JOIN unnest($2::bigint[], $3::bigint[]) AS g(o, n) ON g.o = o.group_id
		LEFT JOIN unnest($4::bigint[], $5::bigint[]) AS ti(o, n) ON ti.o = o.template_item_id
		WHERE o.id=$1 RETURNING id`, gOld, gNew, tiOld, tiNew); err != nil {
		return 0, err
	}
	// each statement takes the goods' ids, then the templates' or their items'
	type step struct {
		q    string
		args []any
	}
	byTpl := []any{itOld, itNew, tOld, tNew}
	byTplItem := []any{itOld, itNew, tiOld, tiNew}
	for _, x := range []step{
		{`INSERT INTO menu_item_option_templates (item_id, template_id, sort)
		SELECT i.n, t.n, x.sort FROM menu_item_option_templates x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id
		JOIN unnest($3::bigint[], $4::bigint[]) AS t(o, n) ON t.o = x.template_id`, byTpl},
		{`INSERT INTO menu_item_option_overrides (item_id, template_item_id, price, hidden)
		SELECT i.n, t.n, x.price, x.hidden FROM menu_item_option_overrides x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id
		JOIN unnest($3::bigint[], $4::bigint[]) AS t(o, n) ON t.o = x.template_item_id`, byTplItem},
		{`INSERT INTO item_choice_stock (item_id, template_item_id)
		SELECT i.n, t.n FROM item_choice_stock x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id
		JOIN unnest($3::bigint[], $4::bigint[]) AS t(o, n) ON t.o = x.template_item_id`, byTplItem},
		{`INSERT INTO option_stock_lines (template_item_id, stock_item_id, mode, qty, pct, channel, item_id)
		SELECT t.n, x.stock_item_id, x.mode, x.qty, x.pct, x.channel, i.n FROM option_stock_lines x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id
		JOIN unnest($3::bigint[], $4::bigint[]) AS t(o, n) ON t.o = x.template_item_id`, byTplItem},
		{`INSERT INTO menu_item_stock (item_id, mode, stock_item_id, updated_by, updated_at)
		SELECT i.n, x.mode, x.stock_item_id, x.updated_by, now() FROM menu_item_stock x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id`, []any{itOld, itNew}},
		// a recipe line for one size (spec) goes with the size's copy
		{`INSERT INTO recipe_lines (item_id, spec_id, stock_item_id, qty, yield_pct, channel, sort)
		SELECT i.n, t.n, x.stock_item_id, x.qty, x.yield_pct, x.channel, x.sort FROM recipe_lines x
		JOIN unnest($1::bigint[], $2::bigint[]) AS i(o, n) ON i.o = x.item_id
		LEFT JOIN unnest($3::bigint[], $4::bigint[]) AS t(o, n) ON t.o = x.spec_id
		WHERE x.spec_id IS NULL OR t.n IS NOT NULL`, byTplItem},
	} {
		if _, err := tx.Exec(ctx, x.q, x.args...); err != nil {
			return 0, err
		}
	}
	for entity, ids := range map[string]map[int64]int64{"category": cp.cats, "item": cp.items, "group": cp.groups, "option": cp.options} {
		if err := copyTranslations(ctx, tx, entity, ids, to); err != nil {
			return 0, err
		}
	}
	return len(cp.items), nil
}

// ---- closing a store (§6.4) ----

// HQCloseBlock is what keeps a store from closing: orders not finished,
// money customers hold there, money between it and its staff or its
// suppliers, transfers on the way to or from it or whose loss is still
// asked about, and the stock left on its book (G2). All are settled at the
// store first; the stock can be sent to another store in one go
// (HQStockOut).
type HQCloseBlock struct {
	Orders   int   `json:"orders"`
	Credit   int64 `json:"credit"`
	Staff    bool  `json:"staff"`
	Supplier int64 `json:"supplier"`
	// SupplierOver is what suppliers hold of the store's money (paid too
	// much, or ahead): not taken off what other suppliers are owed. 500.00
	// owed to one and 500.00 ahead at another are two accounts to settle,
	// not nothing (review 5b80f72 B10-13).
	SupplierOver int64  `json:"supplier_over"`
	Currency     string `json:"currency"`
	// Transfers on the way to or from the store; LossOpen of its transfers
	// whose loss on the way is still asked about or disputed
	Transfers int `json:"transfers"`
	LossOpen  int `json:"loss_open"`
	// StockItems on the book (not nothing), StockAmount their cost; Movable
	// of them can be sent (HQStockOut), the rest are written off or counted
	StockItems  int   `json:"stock_items"`
	StockAmount int64 `json:"stock_amount"`
	Movable     int   `json:"movable"`
	// Targets: the stores the stock can go to (the same money, stock on)
	Targets []StockStore `json:"targets"`
}

func (b HQCloseBlock) any() bool {
	return b.Orders > 0 || b.Credit != 0 || b.Staff || b.Supplier != 0 || b.SupplierOver != 0 || b.Transfers > 0 || b.LossOpen > 0 ||
		b.StockItems > 0
}

func (b HQCloseBlock) details() map[string]any {
	return map[string]any{"orders": b.Orders, "credit": b.Credit, "staff": b.Staff, "supplier": b.Supplier,
		"supplier_over": b.SupplierOver, "currency": b.Currency,
		"transfers": b.Transfers, "loss_open": b.LossOpen, "stock_items": b.StockItems, "stock_amount": b.StockAmount,
		"movable": b.Movable}
}

// movableStock is what of the store's book can be sent to another store:
// what is there and not held, of stock items that keep a book and are not
// a good's own (as transferLines takes them).
const movableStock = `SELECT l.stock_item_id, l.qty - l.held FROM stock_levels l JOIN stock_items i ON i.id = l.stock_item_id
	WHERE l.branch_id=$1 AND l.qty - l.held > 0 AND NOT i.archived AND i.for_item IS NULL AND i.for_hq_item IS NULL
		AND NOT (i.class = 'semi' AND i.semi_mode = 'expand')`

var errLastStore = Err(http.StatusConflict, "LAST_STORE", "a merchant keeps at least one store: the platform closes a merchant")

func closeBlocks(ctx context.Context, q Querier, branchID int64) (HQCloseBlock, error) {
	var b HQCloseBlock
	if err := q.QueryRow(ctx, `SELECT b.currency, `+openWork+`,
			(SELECT COALESCE(sum(balance) FILTER (WHERE balance > 0), 0) FROM wallet_accounts WHERE kind = 'supplier_due' AND branch_id = b.id),
			(SELECT COALESCE(-sum(balance) FILTER (WHERE balance < 0), 0) FROM wallet_accounts WHERE kind = 'supplier_due' AND branch_id = b.id)
		FROM branches b WHERE b.id=$1`, branchID).Scan(&b.Currency, &b.Orders, &b.Supplier, &b.SupplierOver); err != nil {
		return b, err
	}
	var err error
	if b.Credit, err = branchCreditOwed(ctx, q, branchID); err != nil {
		return b, err
	}
	if b.Staff, err = staffMoneyOpen(ctx, q, branchID); err != nil {
		return b, err
	}
	if err := q.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM stock_docs WHERE kind='transfer' AND status='sent' AND $1 IN (branch_id, other_branch)),
			(SELECT count(*) FROM stock_docs WHERE kind='transfer' AND loss_state IN ('asked', 'disputed') AND $1 IN (branch_id, other_branch))`,
		branchID).Scan(&b.Transfers, &b.LossOpen); err != nil {
		return b, err
	}
	b.Targets = []StockStore{}
	on, err := stockEnabled(ctx, q, branchID)
	if err != nil || !on {
		// a store not keeping stock has no book to settle
		return b, err
	}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0) FROM stock_levels WHERE branch_id=$1 AND (qty <> 0 OR amount <> 0)`,
		branchID).Scan(&b.StockItems, &b.StockAmount); err != nil {
		return b, err
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM (`+movableStock+`) m`, branchID).Scan(&b.Movable); err != nil {
		return b, err
	}
	others, err := otherStores(ctx, q, branchID)
	if err != nil {
		return b, err
	}
	for _, o := range others {
		if o.Enabled && o.Currency == b.Currency {
			b.Targets = append(b.Targets, o)
		}
	}
	return b, nil
}

// HQStockOut sends all the stock that can go from a store to another of
// the merchant, as transfers written by the head office person (up to 100
// lines each): before the store closes. The other store takes them in as
// any transfer; the store closes once they are taken in.
func (a *App) HQStockOut(ctx context.Context, s *HQScope, branchID, toBranch int64, idemKey string) ([]TransferDoc, error) {
	if s.ReadOnly || !s.Can(PermHQOpen) {
		return nil, errHQForbidden
	}
	if err := hqOwnStore(ctx, a.DB, s.MerchantID, branchID); err != nil {
		return nil, err
	}
	if err := hqOwnStore(ctx, a.DB, s.MerchantID, toBranch); err != nil {
		return nil, err
	}
	// sent already with this key (a retry): those transfers, and what is
	// still left that can go is sent on after them. The transfers are
	// written one by one, so a call that failed half way left the first
	// ones sent: the same key again goes on from there, and says it is done
	// only when nothing is left (review 5b80f72 B10-6)
	out := []TransferDoc{}
	if idemKey != "" {
		var ids []int64
		prefix := fmt.Sprintf("%d:transfer:hq-out:%s:", branchID, idemKey)
		if err := rowsEach(ctx, a.DB, `SELECT id FROM stock_docs WHERE branch_id=$1 AND kind='transfer' AND left(idem, length($2)) = $2
			ORDER BY id`, []any{branchID, prefix}, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			ids = append(ids, id)
			return err
		}); err != nil {
			return nil, err
		}
		for _, id := range ids {
			d, err := a.TransferOne(ctx, nil, branchID, id)
			if err != nil {
				return nil, err
			}
			out = append(out, *d)
		}
	}
	sent := len(out)
	var lines []TransferLineInput
	if err := rowsEach(ctx, a.DB, movableStock+` ORDER BY i.id`, []any{branchID}, func(r pgx.Rows) error {
		var l TransferLineInput
		err := r.Scan(&l.StockItemID, &l.UnitQty)
		lines = append(lines, l)
		return err
	}); err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		if sent > 0 {
			return out, nil
		}
		return nil, ErrValidation("nothing left that can be sent")
	}
	actor := Actor{Type: "staff", ID: s.UserID}
	for n, part := range stockOutParts(lines) {
		key := ""
		if idemKey != "" {
			key = fmt.Sprintf("hq-out:%s:%d", idemKey, sent+n)
		}
		d, err := a.SendTransfer(ctx, nil, branchID, TransferInput{ToBranch: toBranch, Note: "关店，剩货全部调走", Lines: part}, key, actor)
		if err != nil {
			return out, err
		}
		out = append(out, *d)
	}
	return out, nil
}

// stockOutParts cuts all that goes into transfers: up to 100 lines each, a
// stock item once in each, a line no more than a transfer line holds
// (stockQtyMax). More of a stock item than one line holds goes on in the
// next transfers, as many as it takes.
func stockOutParts(lines []TransferLineInput) [][]TransferLineInput {
	var parts [][]TransferLineInput
	for len(lines) > 0 {
		var now, rest []TransferLineInput
		for _, l := range lines {
			if l.UnitQty > stockQtyMax {
				rest = append(rest, TransferLineInput{StockItemID: l.StockItemID, UnitQty: l.UnitQty - stockQtyMax})
				l.UnitQty = stockQtyMax
			}
			now = append(now, l)
		}
		for i := 0; i < len(now); i += transferLinesMax {
			parts = append(parts, now[i:min(i+transferLinesMax, len(now))])
		}
		lines = rest
	}
	return parts
}

// HQCloseCheck tells the head office what still keeps a store from closing.
func (a *App) HQCloseCheck(ctx context.Context, s *HQScope, branchID int64) (*HQCloseBlock, error) {
	if !s.Can(PermHQOpen) {
		return nil, errHQForbidden
	}
	if err := hqOwnStore(ctx, a.DB, s.MerchantID, branchID); err != nil {
		return nil, err
	}
	b, err := closeBlocks(ctx, a.DB, branchID)
	return &b, err
}

func hqOwnStore(ctx context.Context, q Querier, merchantID, branchID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL)`,
		branchID, merchantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// HQCloseStore closes a store: it takes no more orders and leaves the
// customers' pages, its records stay. Its people who are at no other store
// of the merchant (nor at its head office) are signed out, as when the
// platform deletes a store.
func (a *App) HQCloseStore(ctx context.Context, s *HQScope, branchID int64) error {
	if s.ReadOnly || !s.Can(PermHQOpen) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var name string
		var left int
		err := tx.QueryRow(ctx, `SELECT b.name, (SELECT count(*) FROM branches x WHERE x.merchant_id = b.merchant_id AND x.deleted_at IS NULL)
			FROM branches b WHERE b.id=$1 AND b.merchant_id=$2 AND b.deleted_at IS NULL FOR UPDATE`, branchID, s.MerchantID).Scan(&name, &left)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if left <= 1 {
			return errLastStore
		}
		b, err := closeBlocks(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if b.any() {
			return ErrD(http.StatusConflict, "CLOSE_BLOCKED", "settle what is still open at the store first", b.details())
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET deleted_at=now() WHERE id=$1`, branchID); err != nil {
			return err
		}
		if err := storeGone(ctx, tx, s.MerchantID, branchID); err != nil {
			return err
		}
		if err := dropSessions(ctx, tx); err != nil {
			return err
		}
		if err := branchChanged(ctx, tx, branchID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "store.close", map[string]any{"branch_id": branchID, "name": name})
	})
}

// storeGone tidies the head office after a store closed (or the platform
// deleted it): it leaves its groups, the head office's rows there go, and
// the store's own staff keep their roles there as its records.
func storeGone(ctx context.Context, tx pgx.Tx, merchantID, branchID int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM store_group_members WHERE branch_id=$1`, branchID); err != nil {
		return err
	}
	// down to one store: the head office stays, or what it locked and handed
	// down there could not be undone by anyone (review 5b80f72 B10-3)
	if _, err := tx.Exec(ctx, `UPDATE merchants SET hq_kept = true WHERE id=$1 AND NOT hq_kept
		AND (SELECT count(*) FROM branches x WHERE x.merchant_id = $1 AND x.deleted_at IS NULL) = 1`, merchantID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_branch_roles WHERE branch_id=$1 AND via IS NOT NULL AND base_role IS NULL`,
		branchID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE user_branch_roles SET role=base_role, via=NULL, base_role=NULL
		WHERE branch_id=$1 AND via IS NOT NULL`, branchID); err != nil {
		return err
	}
	return syncHQRoles(ctx, tx, merchantID)
}

// HQClosedStore is a store the merchant closed, listed under its open ones.
type HQClosedStore struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	City     string    `json:"city"`
	ClosedAt time.Time `json:"closed_at"`
}

func hqClosedStores(ctx context.Context, q Querier, merchantID int64) ([]HQClosedStore, error) {
	out := []HQClosedStore{}
	err := rowsEach(ctx, q, `SELECT id, name, city, deleted_at FROM branches WHERE merchant_id=$1 AND deleted_at IS NOT NULL
		ORDER BY deleted_at DESC LIMIT 50`, []any{merchantID}, func(r pgx.Rows) error {
		var c HQClosedStore
		if err := r.Scan(&c.ID, &c.Name, &c.City, &c.ClosedAt); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// ---- the platform's side (§15) ----

// AdminChain is the head office block of the platform's merchant page:
// whether the merchant opens stores itself and how many it may have, its
// store groups and head office people, and its closed stores.
type AdminChain struct {
	SelfOpen  bool            `json:"self_open"`
	MaxStores *int            `json:"max_stores"`
	Stores    int             `json:"stores"`
	Groups    []HQGroup       `json:"groups"`
	People    []AdminHQPerson `json:"people"`
	Closed    []HQClosedStore `json:"closed"`
}

type AdminHQPerson struct {
	UserID   int64  `json:"user_id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func (a *App) adminChain(ctx context.Context, merchantID int64) (*AdminChain, error) {
	c := &AdminChain{People: []AdminHQPerson{}}
	if err := a.DB.QueryRow(ctx, `SELECT m.self_open, m.max_stores,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)
		FROM merchants m WHERE m.id=$1`, merchantID).Scan(&c.SelfOpen, &c.MaxStores, &c.Stores); err != nil {
		return nil, err
	}
	var err error
	if c.Groups, err = a.hqGroups(ctx, merchantID); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, u.username, m.role FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id=$1 AND u.deleted_at IS NULL
		ORDER BY CASE m.role WHEN 'boss' THEN 0 WHEN 'admin' THEN 1 WHEN 'area' THEN 2 ELSE 3 END, u.id`, []any{merchantID},
		func(r pgx.Rows) error {
			var p AdminHQPerson
			if err := r.Scan(&p.UserID, &p.Name, &p.Username, &p.Role); err != nil {
				return err
			}
			c.People = append(c.People, p)
			return nil
		}); err != nil {
		return nil, err
	}
	c.Closed, err = hqClosedStores(ctx, a.DB, merchantID)
	return c, err
}

// AdminChainInput is what the platform sets for a merchant's stores (Q3):
// whether it opens stores itself, and at most how many it may have (nil:
// any number).
type AdminChainInput struct {
	SelfOpen  bool `json:"self_open"`
	MaxStores *int `json:"max_stores"`
}

func (a *App) AdminSetChain(ctx context.Context, actor AdminActor, merchantID int64, in AdminChainInput) error {
	if in.MaxStores != nil && (*in.MaxStores < 1 || *in.MaxStores > 10000) {
		return ErrValidation("at most how many stores: 1 or more, or no limit")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE merchants SET self_open=$2, max_stores=$3 WHERE id=$1 AND deleted_at IS NULL`,
			merchantID, in.SelfOpen, in.MaxStores)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "merchant.chain", "merchant", merchantID, in)
	})
}
