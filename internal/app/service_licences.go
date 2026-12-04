package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Licences by country (docs/SERVICE_DESIGN.md §9, Q33): the platform says,
// per country and kind of service store, what licence the store fills in
// (Singapore: the police's massage establishment licence; the Philippines:
// the sanitary permit), whether a photo of it is needed, and the hours such
// a store may open. Off until the platform sets a rule. A store that needs
// one and has none checked is not in the marketplace nor the plaza; its own
// page still takes bookings from its regulars. A checked store's page says
// "已登记执照".

// watchedIndustries are the kinds of store whose service names and posts
// get a further look (按摩类, docs/SERVICE_DESIGN.md §9 内容): a service
// named with a word the platform blocks or looks at first is not saved, and
// each of their posts goes to the platform's queue (after it is out).
var watchedIndustries = []string{"massage"}

func watchedIndustry(ind string) bool { return slices.Contains(watchedIndustries, ind) }

func branchIndustry(ctx context.Context, q Querier, branchID int64) (string, error) {
	var ind string
	err := q.QueryRow(ctx, `SELECT business_type FROM branches WHERE id=$1`, branchID).Scan(&ind)
	return ind, err
}

// checkServiceWords refuses a watched store's service whose name or words
// carry a word the platform blocks or looks at first.
func (a *App) checkServiceWords(ctx context.Context, branchID int64, texts ...string) error {
	ind, err := branchIndustry(ctx, a.DB, branchID)
	if err != nil || !watchedIndustry(ind) {
		return err
	}
	chk, err := a.checkText(ctx, strings.Join(texts, "\n"), true)
	if err != nil {
		return err
	}
	if chk.Block || chk.Held {
		return ErrD(http.StatusBadRequest, "SERVICE_WORDS", "a word this kind of store may not use in a service", map[string]any{"words": chk.Hits})
	}
	return nil
}

// LicenceField is one thing the licence asks for (its number, its class).
type LicenceField struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	LabelEn string `json:"label_en"`
}

// LicenceRule is what a country asks of a kind of store.
type LicenceRule struct {
	ID          int64          `json:"id"`
	CountryCode string         `json:"country_code"`
	Industry    string         `json:"industry"`
	Name        string         `json:"name"`
	NameEn      string         `json:"name_en"`
	Fields      []LicenceField `json:"fields"`
	Photo       bool           `json:"photo"`
	// OpenFrom and OpenTo: the earliest opening and latest closing, in
	// minutes of the day (Singapore's class 3: 7:00 to 22:30).
	OpenFrom *int `json:"open_from"`
	OpenTo   *int `json:"open_to"`
	Active   bool `json:"active"`
}

const licenceRuleCols = `id, country_code, industry, name, name_en, fields, photo, open_from, open_to, active`

func scanLicenceRule(r pgx.Row) (*LicenceRule, error) {
	var x LicenceRule
	var raw []byte
	if err := r.Scan(&x.ID, &x.CountryCode, &x.Industry, &x.Name, &x.NameEn, &raw, &x.Photo, &x.OpenFrom, &x.OpenTo, &x.Active); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &x.Fields)
	if x.Fields == nil {
		x.Fields = []LicenceField{}
	}
	return &x, nil
}

// ruleForSQL is a rule (lr) a store (b) must meet: one for its kind of
// store, or the parcel forwarders' when it sends parcels (docs/PARCEL_DESIGN.md
// §6.1); its country's, or the one for every country (*) when its country
// has none of that kind. A country's rule, on or off, stands in for the one
// for every country: turned off, the country asks nothing.
const ruleForSQL = `lr.active AND (lr.industry = b.business_type OR (lr.industry = 'parcel' AND 'parcel' = ANY (b.service_modes)))
	AND (lr.country_code = upper(b.country_code) OR (lr.country_code = '*' AND NOT EXISTS (SELECT 1 FROM licence_rules lc
		WHERE lc.industry = lr.industry AND lc.country_code = upper(b.country_code))))`

// unverifiedSQL: the store (b) has not got the rule (lr) checked.
const unverifiedSQL = `NOT EXISTS (SELECT 1 FROM branch_licences bl WHERE bl.branch_id = b.id AND bl.rule_id = lr.id AND bl.status = 'verified')`

// licensedSQL is a store (b) that needs no licence, or has its licences
// checked: the marketplace and the plaza list only these.
const licensedSQL = `NOT EXISTS (SELECT 1 FROM licence_rules lr WHERE ` + ruleForSQL + ` AND ` + unverifiedSQL + `)`

// parcelCheckedSQL is a store (b) whose parcel side needs no check or was
// checked: the parcel comparison lists only these, and only these sell
// stored value (§6.1, Q15).
const parcelCheckedSQL = `NOT EXISTS (SELECT 1 FROM licence_rules lr WHERE lr.industry = 'parcel' AND ` + ruleForSQL + ` AND ` + unverifiedSQL + `)`

// LicenceRules lists the platform's rules.
func (a *App) LicenceRules(ctx context.Context) ([]*LicenceRule, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+licenceRuleCols+` FROM licence_rules ORDER BY country_code, industry`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LicenceRule{}
	for rows.Next() {
		x, err := scanLicenceRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

var licenceKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,19}$`)

// SaveLicenceRule adds (id 0) or changes a rule.
func (a *App) SaveLicenceRule(ctx context.Context, id int64, in LicenceRule, actor AdminActor) (*LicenceRule, error) {
	in.CountryCode = strings.ToUpper(strings.TrimSpace(in.CountryCode))
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	switch {
	case !countryRe.MatchString(in.CountryCode) && in.CountryCode != "*":
		return nil, ErrValidation("the country is two letters, or * for every country")
	case industryByKey(in.Industry) == nil && in.Industry != "parcel":
		return nil, ErrValidation("not a service industry")
	case in.Name == "" || len([]rune(in.Name)) > 60 || len([]rune(in.NameEn)) > 100:
		return nil, ErrValidation("the name is 1 to 60 characters")
	case len(in.Fields) > 6:
		return nil, ErrValidation("at most 6 fields")
	case (in.OpenFrom == nil) != (in.OpenTo == nil):
		return nil, ErrValidation("give both the earliest opening and the latest closing, or neither")
	case in.OpenFrom != nil && (*in.OpenFrom < 0 || *in.OpenTo > 1440 || *in.OpenFrom >= *in.OpenTo):
		return nil, ErrValidation("the hours are within the day, opening before closing")
	}
	keys := []string{}
	for i := range in.Fields {
		f := &in.Fields[i]
		f.Key, f.Label, f.LabelEn = strings.TrimSpace(f.Key), strings.TrimSpace(f.Label), strings.TrimSpace(f.LabelEn)
		if !licenceKeyRe.MatchString(f.Key) || slices.Contains(keys, f.Key) {
			return nil, ErrValidation("each field has its own key (a-z, 0-9, _)")
		}
		if f.Label == "" || len([]rune(f.Label)) > 30 || len([]rune(f.LabelEn)) > 60 {
			return nil, ErrValidation("a field's label is 1 to 30 characters")
		}
		keys = append(keys, f.Key)
	}
	if len(in.Fields) == 0 && !in.Photo {
		return nil, ErrValidation("ask for a field or a photo")
	}
	raw, _ := json.Marshal(in.Fields)
	var out *LicenceRule
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			out, err = scanLicenceRule(tx.QueryRow(ctx, `INSERT INTO licence_rules (country_code, industry, name, name_en, fields, photo,
				open_from, open_to, active) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+licenceRuleCols,
				in.CountryCode, in.Industry, in.Name, in.NameEn, raw, in.Photo, in.OpenFrom, in.OpenTo, in.Active))
		} else {
			out, err = scanLicenceRule(tx.QueryRow(ctx, `UPDATE licence_rules SET country_code=$2, industry=$3, name=$4, name_en=$5,
				fields=$6, photo=$7, open_from=$8, open_to=$9, active=$10, updated_at=now() WHERE id=$1 RETURNING `+licenceRuleCols,
				id, in.CountryCode, in.Industry, in.Name, in.NameEn, raw, in.Photo, in.OpenFrom, in.OpenTo, in.Active))
		}
		if isUnique(err, "licence_rules_country_code_industry_key") {
			return Err(http.StatusConflict, "RULE_EXISTS", "this country already has a rule for this kind of store")
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "licence.rule_saved", "licence_rule", out.ID, map[string]any{"country": out.CountryCode,
			"industry": out.Industry, "active": out.Active})
	})
	return out, err
}

// DeleteLicenceRule removes a rule and what stores filled in for it.
func (a *App) DeleteLicenceRule(ctx context.Context, id int64, actor AdminActor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM licence_rules WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "licence.rule_deleted", "licence_rule", id, nil)
	})
}

// BranchLicence is what a store filled in for a rule.
type BranchLicence struct {
	ID          int64             `json:"id"`
	RuleID      int64             `json:"rule_id"`
	Answers     map[string]string `json:"answers"`
	HasPhoto    bool              `json:"has_photo"`
	Status      string            `json:"status"`
	Note        string            `json:"note"`
	SubmittedAt time.Time         `json:"submitted_at"`
	ReviewedAt  *time.Time        `json:"reviewed_at"`
	// For the platform's list.
	BranchID   int64        `json:"branch_id,omitempty"`
	StoreName  string       `json:"store_name,omitempty"`
	StoreSlug  string       `json:"store_slug,omitempty"`
	Merchant   string       `json:"merchant,omitempty"`
	Rule       *LicenceRule `json:"rule,omitempty"`
	Industry   string       `json:"industry,omitempty"`
	StoreCity  string       `json:"store_city,omitempty"`
	ReviewedBy string       `json:"reviewed_by,omitempty"`
}

const branchLicenceCols = `bl.id, bl.rule_id, bl.answers, (bl.photo_image IS NOT NULL OR bl.photo_object IS NOT NULL), bl.status, bl.note,
	bl.submitted_at, bl.reviewed_at`

func scanBranchLicence(r pgx.Row, extra ...any) (*BranchLicence, error) {
	var x BranchLicence
	var raw []byte
	if err := r.Scan(append([]any{&x.ID, &x.RuleID, &raw, &x.HasPhoto, &x.Status, &x.Note, &x.SubmittedAt, &x.ReviewedAt}, extra...)...); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &x.Answers)
	if x.Answers == nil {
		x.Answers = map[string]string{}
	}
	return &x, nil
}

// LicenceNeed is a rule a store must meet, and what it filled in.
type LicenceNeed struct {
	Rule    *LicenceRule   `json:"rule"`
	Licence *BranchLicence `json:"licence"`
}

// StoreLicences lists what a store must fill in, by its country and kind.
func (a *App) StoreLicences(ctx context.Context, branchID int64) ([]LicenceNeed, error) {
	rules, err := storeRules(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []LicenceNeed{}
	for _, r := range rules {
		n := LicenceNeed{Rule: r}
		l, err := scanBranchLicence(a.DB.QueryRow(ctx, `SELECT `+branchLicenceCols+` FROM branch_licences bl WHERE bl.branch_id=$1 AND bl.rule_id=$2`,
			branchID, r.ID))
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		n.Licence = l
		out = append(out, n)
	}
	return out, nil
}

// storeRules are the active rules for a store's country and kind (ruleForSQL).
func storeRules(ctx context.Context, q Querier, branchID int64) ([]*LicenceRule, error) {
	rows, err := q.Query(ctx, `SELECT `+licenceRuleCols+` FROM licence_rules lr WHERE EXISTS (SELECT 1 FROM branches b
		WHERE b.id=$1 AND `+ruleForSQL+`) ORDER BY lr.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*LicenceRule{}
	for rows.Next() {
		x, err := scanLicenceRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// LicenceInput is what a store fills in; the photo comes on its own.
type LicenceInput struct {
	Answers map[string]string `json:"answers"`
}

// SubmitLicence saves a store's licence for a rule; the platform checks it again.
func (a *App) SubmitLicence(ctx context.Context, branchID, ruleID int64, in LicenceInput, photo *Upload, actor Actor) (*BranchLicence, error) {
	rules, err := storeRules(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var rule *LicenceRule
	for _, r := range rules {
		if r.ID == ruleID {
			rule = r
		}
	}
	if rule == nil {
		return nil, ErrNotFound
	}
	answers := map[string]string{}
	for _, f := range rule.Fields {
		v := strings.TrimSpace(in.Answers[f.Key])
		if v == "" || len([]rune(v)) > 60 {
			return nil, ErrD(http.StatusBadRequest, "VALIDATION", "fill in each field, at most 60 characters", map[string]any{"field": f.Key})
		}
		answers[f.Key] = v
	}
	var placed *placed
	if photo != nil {
		if photo.Token == "" && !isJPEG(photo.Data, ProofMaxBytes) {
			return nil, ErrValidation("the photo must be a JPEG of at most 600 KB")
		}
		if placed, err = a.place(ctx, "licence", branchID, *photo, jpegOnly); err != nil {
			return nil, err
		}
	}
	raw, _ := json.Marshal(answers)
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	var out *BranchLicence
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var hasPhoto bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branch_licences WHERE branch_id=$1 AND rule_id=$2
			AND (photo_image IS NOT NULL OR photo_object IS NOT NULL))`, branchID, ruleID).Scan(&hasPhoto); err != nil {
			return err
		}
		if rule.Photo && placed == nil && !hasPhoto {
			return Err(http.StatusBadRequest, "PHOTO_NEEDED", "add a photo of the licence")
		}
		var img []byte
		var obj *string
		if placed != nil {
			img, obj = placed.Data, placed.Object
		}
		var err error
		out, err = scanBranchLicence(tx.QueryRow(ctx, `INSERT INTO branch_licences AS bl (branch_id, rule_id, answers, photo_image, photo_object,
			status, submitted_by) VALUES ($1,$2,$3,$4,$5,'pending',$6)
			ON CONFLICT (branch_id, rule_id) DO UPDATE SET answers=EXCLUDED.answers,
				photo_image=CASE WHEN $7 THEN EXCLUDED.photo_image ELSE bl.photo_image END,
				photo_object=CASE WHEN $7 THEN EXCLUDED.photo_object ELSE bl.photo_object END,
				status='pending', note='', submitted_by=EXCLUDED.submitted_by, submitted_at=now(), reviewed_by=NULL, reviewed_at=NULL
			RETURNING `+branchLicenceCols, branchID, ruleID, raw, img, obj, by, placed != nil))
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "licence.submitted", map[string]any{"rule": ruleID}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return out, err
}

// LicencePhoto answers the photo to the store.
func (a *App) LicencePhoto(ctx context.Context, branchID, ruleID int64) (File, error) {
	return a.fileBy(ctx, errNoPhoto, `SELECT photo_image, photo_object FROM branch_licences WHERE branch_id=$1 AND rule_id=$2
		AND (photo_image IS NOT NULL OR photo_object IS NOT NULL)`, branchID, ruleID)
}

// AdminLicencePhoto answers the photo to the platform.
func (a *App) AdminLicencePhoto(ctx context.Context, id int64) (File, error) {
	return a.fileBy(ctx, errNoPhoto, `SELECT photo_image, photo_object FROM branch_licences WHERE id=$1
		AND (photo_image IS NOT NULL OR photo_object IS NOT NULL)`, id)
}

// AdminLicences lists stores' licences by status (pending first; done: checked or turned down).
func (a *App) AdminLicences(ctx context.Context, status string) ([]*BranchLicence, error) {
	if status != "" && !slices.Contains([]string{"pending", "verified", "rejected", "done"}, status) {
		return nil, ErrValidation("status is pending, verified, rejected or done")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+branchLicenceCols+`, b.id, b.name, b.slug, m.name, b.business_type, b.city,
		COALESCE(u.display_name, '')
		FROM branch_licences bl JOIN branches b ON b.id = bl.branch_id JOIN merchants m ON m.id = b.merchant_id
		LEFT JOIN users u ON u.id = bl.reviewed_by
		WHERE ($1 = '' OR bl.status = $1 OR ($1 = 'done' AND bl.status <> 'pending')) AND b.deleted_at IS NULL
		ORDER BY bl.status = 'pending' DESC, bl.submitted_at DESC LIMIT 200`, status)
	if err != nil {
		return nil, err
	}
	out := []*BranchLicence{}
	for rows.Next() {
		x := &BranchLicence{}
		y, err := scanBranchLicence(rows, &x.BranchID, &x.StoreName, &x.StoreSlug, &x.Merchant, &x.Industry, &x.StoreCity, &x.ReviewedBy)
		if err != nil {
			rows.Close()
			return nil, err
		}
		y.BranchID, y.StoreName, y.StoreSlug, y.Merchant, y.Industry, y.StoreCity, y.ReviewedBy =
			x.BranchID, x.StoreName, x.StoreSlug, x.Merchant, x.Industry, x.StoreCity, x.ReviewedBy
		out = append(out, y)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rules := map[int64]*LicenceRule{}
	list, err := a.LicenceRules(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		rules[r.ID] = r
	}
	for _, x := range out {
		x.Rule = rules[x.RuleID]
	}
	return out, nil
}

// ReviewLicence checks (verified) or turns down (rejected, with a note) a licence.
func (a *App) ReviewLicence(ctx context.Context, id int64, status, note string, actor AdminActor) error {
	note = strings.TrimSpace(note)
	switch {
	case status != "verified" && status != "rejected":
		return ErrValidation("status is verified or rejected")
	case status == "rejected" && note == "":
		return ErrValidation("say why it is turned down")
	case len([]rune(note)) > 300:
		return ErrValidation("the note is at most 300 characters")
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var branchID int64
		err := tx.QueryRow(ctx, `UPDATE branch_licences SET status=$2, note=$3, reviewed_by=$4, reviewed_at=now() WHERE id=$1
			RETURNING branch_id`, id, status, note, by).Scan(&branchID)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "licence.reviewed", "branch", branchID, map[string]any{"licence": id, "status": status}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// VerifiedLicences names a store's checked licences, for its page ("已登记执照").
func verifiedLicences(ctx context.Context, q Querier, branchID int64, lang string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT lr.name, lr.name_en FROM branch_licences bl JOIN licence_rules lr ON lr.id = bl.rule_id
		WHERE bl.branch_id=$1 AND bl.status='verified' AND lr.active ORDER BY lr.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var zh, en string
		if err := rows.Scan(&zh, &en); err != nil {
			return nil, err
		}
		if lang != "zh" && lang != "zh-Hant" && en != "" {
			zh = en
		}
		out = append(out, zh)
	}
	return out, rows.Err()
}

// checkLicenceHours refuses opening hours outside what a store's licence
// allows (§9: Singapore's class 3, 7:00 to 22:30).
func checkLicenceHours(ctx context.Context, q Querier, branchID int64, open, close string) error {
	rules, err := storeRules(ctx, q, branchID)
	if err != nil {
		return err
	}
	o, c := clockMin(open), clockMin(close)
	if c == 0 {
		c = 1440
	}
	for _, r := range rules {
		if r.OpenFrom == nil {
			continue
		}
		if o < *r.OpenFrom || c > *r.OpenTo || c <= o {
			return ErrD(http.StatusConflict, "HOURS_LIMITED", "the licence allows opening only within its hours",
				map[string]any{"from": *r.OpenFrom, "to": *r.OpenTo, "rule": r.Name})
		}
	}
	return nil
}
