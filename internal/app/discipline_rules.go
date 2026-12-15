package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The store's rules and the rules for warnings (docs/STAFF_REQUEST_DESIGN.md
// §8.1, §8.2): rules belong to the merchant, numbered across it, for every
// store or a few (§12); the staff mark a rule read, and read it again when
// its wording changes.

// PermDiscipline: giving warnings and praise, reviewing them (§11).
const PermDiscipline = "discipline.manage"

var ruleCats = []string{"attendance", "grooming", "service", "hygiene", "cash", "safety", "other"}

const (
	ruleBodyMax    = 500
	ruleSuggestMax = 120
	rulesMax       = 200 // a merchant's rules, stopped ones too
	rulesAtOnce    = 40  // from a template
)

// StoreRule is one rule, as the back office or a person reads it.
type StoreRule struct {
	ID      int64  `json:"id"`
	No      int    `json:"no"`
	Cat     string `json:"cat"`
	Body    string `json:"body"`
	Suggest string `json:"suggest"`
	// BodyTr, SuggestTr: in the reader's language, when it is not the
	// store's and a translation is there (§13)
	BodyTr    string    `json:"body_tr,omitempty"`
	SuggestTr string    `json:"suggest_tr,omitempty"`
	Level     string    `json:"level"`
	Branches  []int64   `json:"branches"`
	Version   int       `json:"version"`
	ChangedAt time.Time `json:"changed_at"`
	Active    bool      `json:"active"`
	// Here: the rule is for the store asked about
	Here bool `json:"here"`
	// the person's own (workbench): when they read this wording
	ReadAt *time.Time `json:"read_at,omitempty"`
	// ReadOld: read an earlier wording, and the rule changed since
	ReadOld bool `json:"read_old,omitempty"`
	// the back office: how many of the store's people read this wording, of
	// how many
	Read  int `json:"read"`
	Staff int `json:"staff"`
}

// StoreRuleInput is a rule as written.
type StoreRuleInput struct {
	Cat      string  `json:"cat"`
	Body     string  `json:"body"`
	Suggest  string  `json:"suggest"`
	Level    string  `json:"level"`
	Branches []int64 `json:"branches"`
	Active   *bool   `json:"active"`
}

type ruleRow struct {
	StoreRule
	merchantID, branchID int64
}

const ruleCols = `r.id, r.merchant_id, r.branch_id, r.no, r.cat, r.body, r.suggest, r.level, r.branches, r.version, r.changed_at, r.active`

func scanRule(row pgx.Row) (*ruleRow, error) {
	r := &ruleRow{}
	err := row.Scan(&r.ID, &r.merchantID, &r.branchID, &r.No, &r.Cat, &r.Body, &r.Suggest, &r.Level, &r.Branches, &r.Version,
		&r.ChangedAt, &r.Active)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "NOT_FOUND", "no such rule")
	}
	return r, err
}

// ruleHere: a rule for every store, or one naming this store.
func ruleHere(r *ruleRow, branchID int64) bool {
	return len(r.Branches) == 0 || slices.Contains(r.Branches, branchID)
}

// ruleHereSQL is ruleHere in SQL, the store being $n.
func ruleHereSQL(n int) string {
	return fmt.Sprintf(`(cardinality(r.branches) = 0 OR $%d = ANY(r.branches))`, n)
}

// mayDiscipline: the owner, or whoever was given the warnings (§11).
func mayDiscipline(u *User, branchID int64) error {
	switch {
	case u.RoleIn(branchID) == "owner", u.Can(branchID, PermDiscipline):
		return nil
	case u.RoleIn(branchID) == "":
		return ErrNotFound
	}
	return Err(http.StatusForbidden, "FORBIDDEN", "your role cannot give warnings or praise")
}

// mayReadRules: the rules are on the settings page too, which those who
// decide requests read.
func mayReadRules(u *User, branchID int64) error {
	if u.Can(branchID, PermRequestApprove) {
		return nil
	}
	return mayDiscipline(u, branchID)
}

// translateRules puts the rules into lang, where the store wrote them in
// another and a translation is there.
func translateRules(ctx context.Context, q Querier, lang string, rules []*StoreRule) error {
	if !IsLang(lang) || len(rules) == 0 {
		return nil
	}
	ids := make([]int64, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	type pair struct{ body, suggest string }
	tr := map[int64]*pair{}
	err := rowsEach(ctx, q, `SELECT t.entity_id, t.field, t.text FROM content_translations t JOIN store_rules r ON r.id = t.entity_id
		JOIN branches b ON b.id = r.branch_id
		WHERE t.entity = 'store_rule' AND t.entity_id = ANY($1) AND t.lang = $2 AND b.menu_lang <> $2
			AND ((t.field = 'body' AND `+transShownSQL("t", "r.body", "b.menu_lang")+`)
				OR (t.field = 'suggest' AND `+transShownSQL("t", "r.suggest", "b.menu_lang")+`))`, []any{ids, lang}, func(row pgx.Rows) error {
		var id int64
		var f, s string
		if err := row.Scan(&id, &f, &s); err != nil {
			return err
		}
		if tr[id] == nil {
			tr[id] = &pair{}
		}
		if f == "body" {
			tr[id].body = s
		} else {
			tr[id].suggest = s
		}
		return nil
	})
	for _, r := range rules {
		if p := tr[r.ID]; p != nil {
			if p.body != "" && p.body != r.Body {
				r.BodyTr = p.body
			}
			if p.suggest != "" && p.suggest != r.Suggest {
				r.SuggestTr = p.suggest
			}
		}
	}
	return err
}

// StoreRulesOf lists the merchant's rules for the back office: those for
// this store first, with how many of its people read each.
func (a *App) StoreRulesOf(ctx context.Context, u *User, branchID int64, lang string) ([]*StoreRule, error) {
	if err := mayReadRules(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []*StoreRule{}
	err = rowsEach(ctx, a.DB, `SELECT `+ruleCols+`,
			(SELECT count(*) FROM store_rule_reads x JOIN user_branch_roles ur ON ur.user_id = x.user_id AND ur.branch_id = $2
				JOIN users u ON u.id = x.user_id AND u.active AND u.deleted_at IS NULL
			WHERE x.rule_id = r.id AND x.version = r.version AND ur.role <> 'owner')
		FROM store_rules r WHERE r.merchant_id=$1 ORDER BY NOT `+ruleHereSQL(2)+`, r.no`, []any{b.merchantID, branchID},
		func(row pgx.Rows) error {
			r := &ruleRow{}
			if err := row.Scan(&r.ID, &r.merchantID, &r.branchID, &r.No, &r.Cat, &r.Body, &r.Suggest, &r.Level, &r.Branches, &r.Version,
				&r.ChangedAt, &r.Active, &r.Read); err != nil {
				return err
			}
			r.Here = ruleHere(r, branchID)
			out = append(out, &r.StoreRule)
			return nil
		})
	if err != nil {
		return nil, err
	}
	var staff int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM user_branch_roles ur JOIN users u ON u.id = ur.user_id
		WHERE ur.branch_id=$1 AND ur.role <> 'owner' AND u.active AND u.deleted_at IS NULL`, branchID).Scan(&staff); err != nil {
		return nil, err
	}
	for _, r := range out {
		r.Staff = staff
	}
	return out, translateRules(ctx, a.DB, lang, out)
}

func (a *App) cleanRule(ctx context.Context, q Querier, merchantID int64, in *StoreRuleInput) error {
	if !slices.Contains(ruleCats, in.Cat) {
		return ErrValidation("the kind of rule is attendance, grooming, service, hygiene, cash, safety or other")
	}
	var err error
	if in.Body, err = cleanText(in.Body, ruleBodyMax, "a rule"); err != nil {
		return err
	}
	if in.Body == "" {
		return ErrValidation("write the rule")
	}
	if in.Suggest, err = cleanText(in.Suggest, ruleSuggestMax, "what is usually done"); err != nil {
		return err
	}
	if in.Level != "" && !slices.Contains(warnLevels, in.Level) {
		return ErrValidation("the level is note, written or final")
	}
	if in.Branches == nil {
		in.Branches = []int64{}
	}
	slices.Sort(in.Branches)
	in.Branches = slices.Compact(in.Branches)
	if len(in.Branches) > 0 {
		var n int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1 AND id = ANY($2)`, merchantID, in.Branches).Scan(&n); err != nil {
			return err
		}
		if n != len(in.Branches) {
			return ErrValidation("a store is not the merchant's")
		}
	}
	return nil
}

// AddStoreRules writes new rules (one, or a template's), numbered after the
// merchant's last; only the owner (§8.1).
func (a *App) AddStoreRules(ctx context.Context, u *User, branchID int64, in []StoreRuleInput) ([]int64, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnlyRq
	}
	if len(in) == 0 || len(in) > rulesAtOnce {
		return nil, ErrValidation(fmt.Sprintf("1 to %d rules at once", rulesAtOnce))
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for i := range in {
		if err := a.cleanRule(ctx, a.DB, b.merchantID, &in[i]); err != nil {
			return nil, err
		}
	}
	ids := []int64{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// a merchant's rules are numbered one at a time
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(205, $1::int)`, b.merchantID%2147483647); err != nil {
			return err
		}
		var no, n int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(no), 0), count(*) FROM store_rules WHERE merchant_id=$1`, b.merchantID).Scan(&no, &n); err != nil {
			return err
		}
		if n+len(in) > rulesMax {
			return Err(http.StatusConflict, "TOO_MANY_RULES", fmt.Sprintf("at most %d rules", rulesMax))
		}
		for _, r := range in {
			no++
			active := r.Active == nil || *r.Active
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO store_rules (merchant_id, branch_id, no, cat, body, suggest, level, branches, active,
					created_by, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10) RETURNING id`,
				b.merchantID, branchID, no, r.Cat, r.Body, r.Suggest, r.Level, r.Branches, active, u.ID).Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// into the staff's languages (§13)
	_ = a.QueueTranslate(ctx, branchID, false)
	return ids, nil
}

// SaveStoreRule changes a rule; a new wording is a new version, which the
// staff read again (§8.1). A rule is stopped, never deleted: warnings point
// at it.
func (a *App) SaveStoreRule(ctx context.Context, u *User, branchID, id int64, in StoreRuleInput) (*StoreRule, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnlyRq
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := a.cleanRule(ctx, a.DB, b.merchantID, &in); err != nil {
		return nil, err
	}
	var written int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		r, err := scanRule(tx.QueryRow(ctx, `SELECT `+ruleCols+` FROM store_rules r WHERE r.id=$1 AND r.merchant_id=$2 FOR UPDATE`,
			id, b.merchantID))
		if err != nil {
			return err
		}
		written = r.branchID
		active := r.Active
		if in.Active != nil {
			active = *in.Active
		}
		_, err = tx.Exec(ctx, `UPDATE store_rules SET cat=$2, body=$3, suggest=$4, level=$5, branches=$6, active=$7,
				version = version + CASE WHEN body <> $3 THEN 1 ELSE 0 END,
				changed_at = CASE WHEN body <> $3 THEN now() ELSE changed_at END,
				updated_by=$8, updated_at=now()
			WHERE id=$1`, id, in.Cat, in.Body, in.Suggest, in.Level, in.Branches, active, u.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	_ = a.QueueTranslate(ctx, written, false)
	r, err := scanRule(a.DB.QueryRow(ctx, `SELECT `+ruleCols+` FROM store_rules r WHERE r.id=$1`, id))
	if err != nil {
		return nil, err
	}
	r.Here = ruleHere(r, branchID)
	return &r.StoreRule, nil
}

// MyStoreRules are the rules of the store a person works in, in their
// language, with what they read (workbench "我的 → 店规").
type MyStoreRules struct {
	Rules  []*StoreRule `json:"rules"`
	Unread int          `json:"unread"`
}

func (a *App) MyStoreRulesOf(ctx context.Context, u *User, branchID int64, lang string) (*MyStoreRules, error) {
	if u.RoleIn(branchID) == "" {
		return nil, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &MyStoreRules{Rules: []*StoreRule{}}
	err = rowsEach(ctx, a.DB, `SELECT `+ruleCols+`, x.read_at, x.version
		FROM store_rules r LEFT JOIN store_rule_reads x ON x.rule_id = r.id AND x.user_id = $3
		WHERE r.merchant_id=$1 AND r.active AND `+ruleHereSQL(2)+` ORDER BY r.no`, []any{b.merchantID, branchID, u.ID},
		func(row pgx.Rows) error {
			r := &ruleRow{}
			var at *time.Time
			var ver *int
			if err := row.Scan(&r.ID, &r.merchantID, &r.branchID, &r.No, &r.Cat, &r.Body, &r.Suggest, &r.Level, &r.Branches, &r.Version,
				&r.ChangedAt, &r.Active, &at, &ver); err != nil {
				return err
			}
			r.Here = true
			if at != nil && ver != nil && *ver == r.Version {
				r.ReadAt = at
			} else if u.RoleIn(branchID) != "owner" {
				r.ReadOld = ver != nil
				out.Unread++
			}
			out.Rules = append(out.Rules, &r.StoreRule)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, translateRules(ctx, a.DB, lang, out.Rules)
}

// unreadRules counts the rules a person has not read in their wording now.
func unreadRules(ctx context.Context, q Querier, merchantID, branchID, userID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM store_rules r
		WHERE r.merchant_id=$1 AND r.active AND `+ruleHereSQL(2)+`
			AND NOT EXISTS (SELECT 1 FROM store_rule_reads x WHERE x.rule_id = r.id AND x.user_id = $3 AND x.version = r.version)`,
		merchantID, branchID, userID).Scan(&n)
	return n, err
}

// errRulesChanged: a rule was saved again while the person read it; they
// read the new words first (review 5b80f72 B16-33)
var errRulesChanged = Err(http.StatusConflict, "RULES_CHANGED", "a rule changed since it was shown")

// RuleSeen is a rule as the page showed it: its id and the version of its
// words.
type RuleSeen struct {
	ID      int64 `json:"id"`
	Version int   `json:"version"`
}

// ReadStoreRules marks the rules read in the words the page showed: when
// one was saved again since, nothing is marked (RULES_CHANGED) and the page
// shows the new words.
func (a *App) ReadStoreRules(ctx context.Context, u *User, branchID int64, seen []RuleSeen) (int, error) {
	if u.RoleIn(branchID) == "" {
		return 0, ErrNotFound
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	if len(seen) == 0 {
		return 0, ErrValidation("the rules read, as shown")
	}
	if len(seen) > rulesMax {
		return 0, ErrValidation("too many rules")
	}
	ids, vers := make([]int64, len(seen)), make([]int32, len(seen))
	for i, x := range seen {
		ids[i], vers[i] = x.ID, int32(x.Version)
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var changed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM unnest($4::bigint[], $5::int[]) AS s(id, version)
				JOIN store_rules r ON r.id = s.id
			WHERE r.merchant_id=$1 AND r.active AND `+ruleHereSQL(2)+` AND r.version <> s.version AND $3::bigint > 0)`,
			b.merchantID, branchID, u.ID, ids, vers).Scan(&changed); err != nil {
			return err
		}
		if changed {
			return errRulesChanged
		}
		tag, err := tx.Exec(ctx, `INSERT INTO store_rule_reads (rule_id, user_id, version)
			SELECT r.id, $3, r.version FROM store_rules r JOIN unnest($4::bigint[], $5::int[]) AS s(id, version)
				ON s.id = r.id AND s.version = r.version
			WHERE r.merchant_id=$1 AND r.active AND `+ruleHereSQL(2)+`
			ON CONFLICT (rule_id, user_id) DO UPDATE SET version = EXCLUDED.version, read_at = now()
				WHERE store_rule_reads.version <> EXCLUDED.version`, b.merchantID, branchID, u.ID, ids, vers)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// ---- the store's rules for warnings (§8.2, §8.3) ----

// DisciplineSettings: how long each level of warning counts, and the days to
// explain before a final warning is reviewed.
type DisciplineSettings struct {
	NoteMonths    int `json:"note_months"`
	WrittenMonths int `json:"written_months"`
	FinalMonths   int `json:"final_months"`
	// ExplainDays: the store's own (nil: the country's, ExplainDefault)
	ExplainDays    *int `json:"explain_days"`
	ExplainDefault int  `json:"explain_default"`
	// LateHint: late this many times in a month suggests a warning (0: never);
	// HonorBoard: the month's praise shown to the staff, of those who agree
	LateHint   int        `json:"late_hint"`
	HonorBoard bool       `json:"honor_board"`
	UpdatedBy  string     `json:"updated_by"`
	UpdatedAt  *time.Time `json:"updated_at"`
}

// explainDays: the Philippines' "at least five calendar days to explain in
// writing" (DOLE D.O. 147-15), three elsewhere (§2.4, §8.3).
func explainDaysOf(country string) int {
	if strings.EqualFold(country, "PH") {
		return 5
	}
	return 3
}

func (s *DisciplineSettings) explainDays() int {
	if s.ExplainDays != nil {
		return *s.ExplainDays
	}
	return s.ExplainDefault
}

func (s *DisciplineSettings) months(level string) int {
	switch level {
	case "note":
		return s.NoteMonths
	case "written":
		return s.WrittenMonths
	}
	return s.FinalMonths
}

func disciplineSettings(ctx context.Context, q Querier, b *rqBranch) (*DisciplineSettings, error) {
	s := &DisciplineSettings{NoteMonths: 6, WrittenMonths: 12, FinalMonths: 12, ExplainDefault: explainDaysOf(b.country), LateHint: 3}
	var at time.Time
	err := q.QueryRow(ctx, `SELECT d.note_months, d.written_months, d.final_months, d.explain_days, d.late_hint, d.honor_board,
			COALESCE(u.display_name, ''), d.updated_at
		FROM discipline_settings d LEFT JOIN users u ON u.id = d.updated_by WHERE d.branch_id=$1`, b.id).
		Scan(&s.NoteMonths, &s.WrittenMonths, &s.FinalMonths, &s.ExplainDays, &s.LateHint, &s.HonorBoard, &s.UpdatedBy, &at)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if err == nil {
		s.UpdatedAt = &at
	}
	return s, nil
}

// DisciplineSettingsOf reads a store's rules for warnings.
func (a *App) DisciplineSettingsOf(ctx context.Context, u *User, branchID int64) (*DisciplineSettings, error) {
	if err := mayReadRules(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	return disciplineSettings(ctx, a.DB, b)
}

// SaveDisciplineSettings changes them; only the owner.
func (a *App) SaveDisciplineSettings(ctx context.Context, u *User, branchID int64, in DisciplineSettings) (*DisciplineSettings, error) {
	if u.RoleIn(branchID) != "owner" {
		return nil, errOwnerOnlyRq
	}
	for _, m := range []int{in.NoteMonths, in.WrittenMonths, in.FinalMonths} {
		if m < 1 || m > 36 {
			return nil, ErrValidation("a warning counts 1 to 36 months")
		}
	}
	if in.ExplainDays != nil && (*in.ExplainDays < 1 || *in.ExplainDays > 14) {
		return nil, ErrValidation("1 to 14 days to explain")
	}
	if in.LateHint < 0 || in.LateHint > 31 {
		return nil, ErrValidation("late 0 to 31 times a month before a warning is suggested")
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO discipline_settings (branch_id, note_months, written_months, final_months, explain_days, late_hint,
			honor_board, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (branch_id) DO UPDATE SET note_months=$2, written_months=$3, final_months=$4,
			explain_days=$5, late_hint=$6, honor_board=$7, updated_by=$8, updated_at=now()`, branchID, in.NoteMonths, in.WrittenMonths,
		in.FinalMonths, in.ExplainDays, in.LateHint, in.HonorBoard, u.ID); err != nil {
		return nil, err
	}
	return a.DisciplineSettingsOf(ctx, u, branchID)
}
