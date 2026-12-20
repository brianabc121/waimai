package app

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Menu translation (docs/I18N_DESIGN.md §6). The menu tables keep what the
// merchant wrote; content_translations has it in the other languages. A
// "translate_menu" job brings a store's translations up to date after any
// change to its menu.

// transField is one piece of a store's menu that gets translated.
type transField struct {
	Entity string `json:"entity"` // category, item, group, option, promotion
	ID     int64  `json:"entity_id"`
	Field  string `json:"field"` // name, description, details
	Text   string `json:"text"`
	// En is the English name kept on the record itself (name_en), if any.
	En string `json:"-"`
	// Owner is the record whose language window shows this text: an option
	// belongs to its item, a flavour tag to its template.
	Owner string `json:"owner"`
}

func (f transField) key(lang string) string {
	return f.Entity + "/" + strconv.FormatInt(f.ID, 10) + "/" + f.Field + "/" + lang
}

func sourceHash(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// transHash is the version of what the translation service or the Chinese
// conversion made: of the text and of the language it was made from (review
// 2e50bcc M13). A person's own translation is of the text alone (sourceHash).
func transHash(from, s string) string { return sourceHash(from + "\x1f" + s) }

// current says a translation is of the text as it is now, written in from:
// a person's own by the text alone, the service's and conversions by both.
// Rows made before the language counted (the text alone) still are, until
// the store changes the language its menu is written in (SaveMenuLangs).
func (t Translation) current(from, text string) bool {
	return t.hash == sourceHash(text) || t.hash == transHash(from, text)
}

// shown says customers read it in place of text: a person's own always
// (they keep it up in the language window), the service's and conversions
// only while they are of the text as it is now (review 2e50bcc M13).
func (t Translation) shown(from, text string) bool {
	return t.Status == "human" || t.Status == "stale" || t.current(from, strings.TrimSpace(text))
}

// transShownSQL is shown in SQL: the translation t of the text (an SQL
// expression) written in from (another).
func transShownSQL(t, text, from string) string {
	return `(` + t + `.status IN ('human', 'stale') OR ` + t + `.source_hash = md5(btrim(` + text + `))
		OR ` + t + `.source_hash = md5(` + from + ` || chr(31) || btrim(` + text + `)))`
}

// storeInfoLang: a store's or brand's name goes into Simplified Chinese,
// English and Traditional Chinese on its own; a name is a sign, and a machine
// making up eleven of them does harm. The merchant may write any other
// language by hand (docs/I18N_SIMPLE_DESIGN.md §4.5).
func storeInfoLang(l string) bool { return l == "zh" || l == "en" || l == "zh-Hant" }

// nameOnly reports the texts storeInfoLang holds back.
func nameOnly(f transField) bool {
	return (f.Entity == "branch" || f.Entity == "brand") && f.Field == "name"
}

// brandItemKey names a brand's own name of an item in the translations: the
// row has no id of its own, and is written again on every save of the brand's
// catalog.
func brandItemKey(brandID, itemID int64) int64 { return brandID<<32 + itemID }

// menuFields lists everything of a store that gets translated.
func menuFields(ctx context.Context, q Querier, branchID int64) ([]transField, error) {
	var out []transField
	add := func(sql string, fields ...string) error {
		rows, err := q.Query(ctx, sql, branchID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var en, owner string
			texts := make([]string, len(fields))
			dst := []any{&id, &en, &owner}
			for i := range texts {
				dst = append(dst, &texts[i])
			}
			if err := rows.Scan(dst...); err != nil {
				return err
			}
			for i, f := range fields {
				ent := strings.SplitN(f, ".", 2)
				tf := transField{Entity: ent[0], ID: id, Field: ent[1], Text: strings.TrimSpace(texts[i]), Owner: owner}
				if i == 0 { // the English kept on the record is of its name
					tf.En = strings.TrimSpace(en)
				}
				if tf.Text != "" {
					out = append(out, tf)
				}
			}
		}
		return rows.Err()
	}
	steps := []struct {
		sql    string
		fields []string
	}{
		{`SELECT id, name_en, 'category/' || id, name FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, []string{"category.name"}},
		{`SELECT id, name_en, 'item/' || id, name, description, details FROM menu_items WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`,
			[]string{"item.name", "item.description", "item.details"}},
		{`SELECT g.id, g.name_en, 'item/' || i.id, g.name FROM option_groups g JOIN menu_items i ON i.id = g.item_id
			WHERE i.branch_id=$1 AND NOT i.archived AND g.template_id IS NULL ORDER BY g.sort, g.id`, []string{"group.name"}},
		{`SELECT o.id, o.name_en, 'item/' || i.id, o.name FROM options o JOIN option_groups g ON g.id = o.group_id JOIN menu_items i ON i.id = g.item_id
			WHERE i.branch_id=$1 AND NOT i.archived AND o.template_item_id IS NULL ORDER BY o.sort, o.id`, []string{"option.name"}},
		// option templates are translated once, on the template, for every item that uses it
		{`SELECT id, title_en, 'option_template/' || id, title, placeholder FROM option_templates WHERE branch_id=$1
			ORDER BY purpose <> 'item_note', sort, id`, []string{"option_template.title", "option_template.placeholder"}},
		{`SELECT x.id, x.name_en, 'option_template/' || t.id, x.name FROM option_template_items x JOIN option_templates t ON t.id = x.template_id
			WHERE t.branch_id=$1 ORDER BY t.purpose <> 'item_note', t.sort, t.id, x.sort, x.id`, []string{"option_item.name"}},
		{`SELECT id, name_en, 'promotion/' || id, name FROM promotions WHERE branch_id=$1 AND status <> 'ended' ORDER BY id`, []string{"promotion.name"}},
		// the store's own name and texts (docs/I18N_SIMPLE_DESIGN.md §4.5)
		{`SELECT id, name_en, 'branch/' || id, name, notice, intro FROM branches WHERE id=$1`, []string{"branch.name", "branch.notice", "branch.intro"}},
		// the rest of what customers read (§4.8)
		{`SELECT id, name_en, 'brand/' || id, name, intro FROM brands WHERE branch_id=$1 AND NOT is_main ORDER BY id`, []string{"brand.name", "brand.intro"}},
		{`SELECT c.id, c.name_en, 'brand_category/' || c.id, c.name FROM brand_categories c JOIN brands b ON b.id = c.brand_id
			WHERE b.branch_id=$1 ORDER BY b.id, c.sort, c.id`, []string{"brand_category.name"}},
		{`SELECT (bi.brand_id << 32) + bi.item_id, bi.name_en, 'brand_item/' || ((bi.brand_id << 32) + bi.item_id), bi.name
			FROM brand_items bi JOIN brands b ON b.id = bi.brand_id WHERE b.branch_id=$1 AND bi.name <> '' ORDER BY b.id, bi.sort`, []string{"brand_item.name"}},
		{`SELECT id, COALESCE(names->>'en', ''), 'stored_campaign/' || id, name, note FROM stored_campaigns
			WHERE branch_id=$1 AND (ends_at IS NULL OR ends_at > now()) ORDER BY id`, []string{"stored_campaign.name", "stored_campaign.note"}},
		{`SELECT t.id, '', 'stored_campaign/' || c.id, t.label FROM stored_tiers t JOIN stored_campaigns c ON c.id = t.campaign_id
			WHERE c.branch_id=$1 AND NOT t.removed AND (c.ends_at IS NULL OR c.ends_at > now()) ORDER BY c.id, t.sort, t.id`, []string{"stored_tier.label"}},
		{`SELECT id, name_en, 'coupon_batch/' || id, name FROM coupon_batches WHERE branch_id=$1 AND status <> 'ended' ORDER BY id`, []string{"coupon_batch.name"}},
		{`SELECT id, '', 'media/' || id, title FROM store_media WHERE branch_id=$1 AND purpose='carousel' ORDER BY id`, []string{"media.title"}},
		{`SELECT id, label_en, 'queue/' || branch_id, label FROM queue_groups WHERE branch_id=$1 AND active ORDER BY sort, id`, []string{"queue_group.label"}},
		// the training manuals written in the store, as they were published
		// (docs/TRAINING_DESIGN.md §11): staff read them in their language
		{`SELECT id, '', 'training/' || id, title FROM training_manuals WHERE branch_id=$1 AND version > 0 AND deleted_at IS NULL ORDER BY id`,
			[]string{"training.title"}},
		{`SELECT (st->>'id')::bigint, '', 'training/' || m.id, coalesce(st->>'title', ''), coalesce(st->>'body', '')
			FROM training_manuals m, jsonb_array_elements(m.published->'steps') st
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_step.title", "training_step.body"}},
		{`SELECT ((st->>'id')::bigint << 8) + (p.i - 1), '', 'training/' || m.id, p.v
			FROM training_manuals m, jsonb_array_elements(m.published->'steps') st,
				jsonb_array_elements_text(coalesce(st->'points', '[]'::jsonb)) WITH ORDINALITY p(v, i)
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_point.text"}},
		// an ingredient table's columns (sizes) and ingredients (second batch, §5.2)
		{`SELECT ((st->>'id')::bigint << 8) + (c.i - 1), '', 'training/' || m.id, c.v
			FROM training_manuals m, jsonb_array_elements(m.published->'steps') st,
				jsonb_array_elements_text(coalesce(st->'table'->'cols', '[]'::jsonb)) WITH ORDINALITY c(v, i)
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_col.text"}},
		{`SELECT ((st->>'id')::bigint << 8) + (r.i - 1), '', 'training/' || m.id, coalesce(r.v->>'name', '')
			FROM training_manuals m, jsonb_array_elements(m.published->'steps') st,
				jsonb_array_elements(coalesce(st->'table'->'rows', '[]'::jsonb)) WITH ORDINALITY r(v, i)
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_row.text"}},
		// the quiz's questions and options (fourth batch, §6.6)
		{`SELECT (q->>'id')::bigint, '', 'training/' || m.id, coalesce(q->>'text', ''), coalesce(q->>'explain', '')
			FROM training_manuals m, jsonb_array_elements(coalesce(m.published->'quiz'->'questions', '[]'::jsonb)) q
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_quiz.text", "training_quiz.explain"}},
		{`SELECT ((q->>'id')::bigint << 8) + (o.i - 1), '', 'training/' || m.id, o.v
			FROM training_manuals m, jsonb_array_elements(coalesce(m.published->'quiz'->'questions', '[]'::jsonb)) q,
				jsonb_array_elements_text(coalesce(q->'options', '[]'::jsonb)) WITH ORDINALITY o(v, i)
			WHERE m.branch_id=$1 AND m.version > 0 AND m.deleted_at IS NULL ORDER BY m.id`, []string{"training_option.text"}},
		{`SELECT id, '', 'training_category/' || id, name FROM training_categories WHERE branch_id=$1 ORDER BY sort, id`, []string{"training_category.name"}},
		// the questions written in the bank (docs/TRAINING_EXAM_DESIGN.md §12)
		{`SELECT id, '', 'training_bank/' || id, text, explain FROM training_bank_questions
			WHERE branch_id=$1 AND status = 'live' AND deleted_at IS NULL ORDER BY id`, []string{"training_bank.text", "training_bank.explain"}},
		{`SELECT (q.id << 8) + (o.i - 1), '', 'training_bank/' || q.id, o.v
			FROM training_bank_questions q, jsonb_array_elements_text(q.options) WITH ORDINALITY o(v, i)
			WHERE q.branch_id=$1 AND q.status = 'live' AND q.deleted_at IS NULL ORDER BY q.id`, []string{"training_bank_option.text"}},
		// the exams' names (second batch, §12)
		{`SELECT id, '', 'training_exam/' || id, title FROM training_exams WHERE branch_id=$1 AND status <> 'draft' AND deleted_at IS NULL ORDER BY id`,
			[]string{"training_exam.title"}},
		// the daily checklists staff read on the workbench, in the store they
		// were written in (docs/CHECKLIST_DESIGN.md §13)
		{`SELECT id, '', 'checklist/' || id, name FROM checklists WHERE branch_id=$1 ORDER BY id`, []string{"checklist.name"}},
		// an item's choices (what can be done about a number out of range,
		// the reasons to skip it) go one a line
		{`SELECT i.id, '', 'checklist/' || c.id, i.name, i.note, array_to_string(i.fixes, E'\n'), array_to_string(i.skip_reasons, E'\n')
			FROM checklist_items i JOIN checklists c ON c.id = i.checklist_id
			WHERE c.branch_id=$1 AND i.deleted_at IS NULL ORDER BY c.id, i.sort, i.id`,
			[]string{"checklist_item.name", "checklist_item.note", "checklist_item.fixes", "checklist_item.skips"}},
		// the merchant's own kinds of leave, on the staff's requests
		// (docs/STAFF_REQUEST_DESIGN.md §13)
		{`SELECT id, '', 'leave_type/' || id, name FROM leave_types WHERE branch_id=$1 AND name <> '' ORDER BY id`, []string{"leave_type.name"}},
		// the store's rules the staff read (§8.1)
		{`SELECT id, '', 'store_rule/' || id, body, suggest FROM store_rules WHERE branch_id=$1 AND active ORDER BY no`,
			[]string{"store_rule.body", "store_rule.suggest"}},
	}
	for _, s := range steps {
		if err := add(s.sql, s.fields...); err != nil {
			return nil, err
		}
	}
	// the owner's words on the store's page (docs/STORE_THEME_DESIGN.md §7.3 文字)
	themed, err := themeTextFields(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	return append(out, themed...), nil
}

// Translation is one stored translation.
type Translation struct {
	Entity    string    `json:"entity"`
	EntityID  int64     `json:"entity_id"`
	Field     string    `json:"field"`
	Lang      string    `json:"lang"`
	Text      string    `json:"text"`
	Status    string    `json:"status"` // machine, converted, human, stale
	Provider  string    `json:"provider"`
	UpdatedAt time.Time `json:"updated_at"`
	// Prev is the merchant's own translation of an earlier wording, replaced
	// when the original changed; the language window offers it back.
	Prev string `json:"prev,omitempty"`
	hash string
}

func loadTranslations(ctx context.Context, q Querier, branchID int64, langs []string) (map[string]Translation, error) {
	rows, err := q.Query(ctx, `SELECT entity, entity_id, field, lang, text, status, provider, updated_at, source_hash, prev_text
		FROM content_translations WHERE branch_id=$1 AND (COALESCE(cardinality($2::text[]), 0) = 0 OR lang = ANY($2))`, branchID, langs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Translation{}
	for rows.Next() {
		var t Translation
		if err := rows.Scan(&t.Entity, &t.EntityID, &t.Field, &t.Lang, &t.Text, &t.Status, &t.Provider, &t.UpdatedAt, &t.hash, &t.Prev); err != nil {
			return nil, err
		}
		out[transField{Entity: t.Entity, ID: t.EntityID, Field: t.Field}.key(t.Lang)] = t
	}
	return out, rows.Err()
}

// upsertTranslation stores one translation. prev is the merchant's own earlier
// translation it replaces, "" for none.
func upsertTranslation(ctx context.Context, q Querier, branchID any, f transField, lang, text, status, provider, prev string,
	by *int64) error {
	return writeTranslation(ctx, q, branchID, f, lang, text, status, provider, prev, by, true, nil, sourceHash(f.Text))
}

// autoTranslation stores what the job made (a conversion or the service's
// translation) only while the row is still the one the job read before it
// asked the service: seen is that row's updated_at, nil when there was none.
// A translation the merchant saved in the meantime is theirs and stays, and
// so does the English name it put on the record (codex review 979ad91, M11).
// from is the language f.Text is written in: what is made is of both
// (transHash), so a text or a language changed since is never taken for it.
func autoTranslation(ctx context.Context, q Querier, branchID any, f transField, from, lang, text, status, provider, prev string,
	seen *time.Time) error {
	return writeTranslation(ctx, q, branchID, f, lang, text, status, provider, prev, nil, false, seen, transHash(from, f.Text))
}

func writeTranslation(ctx context.Context, q Querier, branchID any, f transField, lang, text, status, provider, prev string,
	by *int64, always bool, seen *time.Time, hash string) error {
	tag, err := q.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status,
			source_hash, provider, updated_by, updated_at, prev_text)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now(),$11)
		ON CONFLICT (entity, entity_id, field, lang) DO UPDATE SET text=$6, status=$7, source_hash=$8, provider=$9,
			updated_by=$10, updated_at=now(), prev_text=$11
		WHERE $12::boolean OR content_translations.updated_at = $13::timestamptz`,
		f.Entity, f.ID, f.Field, lang, branchID, text, status, hash, provider, by, prev, always, seen)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return syncNameEn(ctx, q, f, lang, text, status)
}

// syncNameEn keeps a record's name_en equal to the merchant's own English
// name, and empty when the English is the translation service's: kitchen
// screens and tickets print name_en next to the original, and only what the
// merchant wrote belongs there.
func syncNameEn(ctx context.Context, q Querier, f transField, lang, text, status string) error {
	sql := nameEnSQL[f.Entity+"."+f.Field]
	if lang != "en" || sql == "" {
		return nil
	}
	if status != "human" {
		text = ""
	}
	if text == f.En {
		return nil
	}
	_, err := q.Exec(ctx, sql, f.ID, text)
	return err
}

// ---- the job ----

type translateJob struct {
	BranchID int64 `json:"branch_id"`
	// Force translates again what the service translated before (the
	// merchant's own translations are kept).
	Force bool `json:"force,omitempty"`
}

// QueueTranslate asks for the store's menu to be translated a few seconds
// from now. Saves in quick succession share one job.
func (a *App) QueueTranslate(ctx context.Context, branchID int64, force bool) error {
	return queueTranslate(ctx, a.DB, branchID, force)
}

// queueTranslate is QueueTranslate in a transaction of the caller's.
func queueTranslate(ctx context.Context, q Querier, branchID int64, force bool) error {
	p, _ := json.Marshal(translateJob{BranchID: branchID, Force: force})
	_, err := q.Exec(ctx, `INSERT INTO jobs (kind, payload, run_at)
		SELECT 'translate_menu', $1::jsonb, now() + interval '3 seconds'
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE kind='translate_menu' AND status='pending' AND attempts=0
			AND payload = $1::jsonb)`, p)
	return err
}

// TranslateMenu brings a store's translations up to date: new and changed
// text is translated, the merchant's own translations of changed text are
// marked for checking, and Traditional Chinese is converted from Simplified.
func (a *App) TranslateMenu(ctx context.Context, branchID int64, force bool) error {
	ctx = withAIUse(ctx, AIUse{Feature: "translate_menu", BranchID: branchID})
	var menuLang string
	var off []string
	if err := a.DB.QueryRow(ctx, `SELECT menu_lang, menu_langs_off FROM branches WHERE id=$1`, branchID).
		Scan(&menuLang, &off); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	fields, err := menuFields(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	have, err := loadTranslations(ctx, a.DB, branchID, nil)
	if err != nil {
		return err
	}
	skip := func(f transField, l string) bool {
		return l == menuLang || (l != "en" && slices.Contains(off, l) && !nameOnly(f)) ||
			(nameOnly(f) && !storeInfoLang(l))
	}
	return a.translateDone(ctx, branchID, a.syncTranslations(ctx, branchID, menuLang, fields, have, skip, force))
}

// syncTranslations brings the translations of fields up to date. owner is the
// store's id, or nil for the platform's own texts.
func (a *App) syncTranslations(ctx context.Context, owner any, from string, fields []transField,
	have map[string]Translation, skip func(transField, string) bool, force bool) error {
	todo := map[string][]transField{}
	hints := map[string]string{} // key -> the merchant's own translation of the earlier wording
	// the row as the job read it, see autoTranslation
	seen := func(key string) *time.Time {
		if t, ok := have[key]; ok {
			return &t.UpdatedAt
		}
		return nil
	}
	for _, f := range fields {
		for _, l := range Langs {
			if skip(f, l) {
				continue
			}
			t, ok := have[f.key(l)]
			// An English name put on the record outside the language window (an
			// import, the platform's forms) is the writer's own.
			// The platform's own texts always take the English typed on its forms.
			// name_en only ever holds a person's English: one the same as the
			// service's translation makes that translation the person's,
			// rather than clearing what they wrote (review 5b80f72 B11-3)
			if l == "en" && f.En != "" && (owner == nil || !ok || t.Text != f.En || t.Status != "human") {
				if !ok || t.Text != f.En || !t.current(from, f.Text) || t.Status != "human" {
					if err := upsertTranslation(ctx, a.DB, owner, f, "en", f.En, "human", "", "", nil); err != nil {
						return err
					}
				}
				continue
			}
			hint := ""
			if ok {
				if t.current(from, f.Text) && !(force && t.Status == "machine") {
					if err := syncNameEn(ctx, a.DB, f, l, t.Text, t.Status); err != nil {
						return err
					}
					continue
				}
				// The original changed: translate again, the merchant's own
				// translation too, and keep theirs to offer back (§4.4).
				hint = t.Prev
				if t.Status == "human" || t.Status == "stale" {
					hint = t.Text
				}
			}
			if (l == "zh-Hant" && from == "zh") || (l == "zh" && from == "zh-Hant") {
				if s := convertChinese(f.Text, l); s != "" {
					if err := autoTranslation(ctx, a.DB, owner, f, from, l, s, "converted", "opencc", hint, seen(f.key(l))); err != nil {
						return err
					}
				}
				continue
			}
			if hint != "" {
				hints[f.key(l)] = hint
			}
			todo[l] = append(todo[l], f)
		}
	}
	tr := a.translator()
	if tr == nil || len(todo) == 0 {
		return nil
	}
	for _, l := range Langs {
		list := todo[l]
		for start := 0; start < len(list); start += translateBatch {
			part := list[start:min(start+translateBatch, len(list))]
			texts := make([]string, len(part))
			earlier := make([]string, len(part))
			hinted := false
			for i, f := range part {
				texts[i] = f.Text
				earlier[i] = hints[f.key(l)]
				hinted = hinted || earlier[i] != ""
			}
			var out []string
			var err error
			bctx := withAIDetail(ctx, fmt.Sprintf("%s→%s · %d", from, l, len(texts)))
			if ht, ok := tr.(HintTranslator); ok && hinted {
				out, err = ht.TranslateWithHints(bctx, from, l, texts, earlier)
			} else {
				out, err = tr.Translate(bctx, from, l, texts)
			}
			if err != nil {
				return err
			}
			for i, f := range part {
				if err := autoTranslation(ctx, a.DB, owner, f, from, l, out[i], "machine", tr.Name(), earlier[i], seen(f.key(l))); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// translateDone notes on the store whether the last run failed, so the
// merchant sees it on the menu page.
func (a *App) translateDone(ctx context.Context, branchID int64, runErr error) error {
	msg := ""
	if runErr != nil {
		msg = truncate(runErr.Error(), 300)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET translate_error=$2,
		translate_error_at = CASE WHEN $2 = '' THEN NULL ELSE now() END WHERE id=$1`, branchID, msg); err != nil {
		return err
	}
	return runErr
}

// ---- what customers see ----

// menuLocale picks the text of the store's menu in one language.
type menuLocale struct {
	lang, menuLang string
	tr             map[string]Translation
	// Machine is set once a machine translation was shown.
	Machine bool
}

// localeFor loads a store's translations for a customer reading lang. It
// returns nil when the customer reads the menu's own language.
func localeFor(ctx context.Context, q Querier, b *Branch, lang string) (*menuLocale, error) {
	if !IsLang(lang) || lang == b.MenuLang {
		return nil, nil
	}
	if slices.Contains(b.MenuLangsOff, lang) {
		lang = "en"
		if lang == b.MenuLang {
			return nil, nil
		}
	}
	tr, err := loadTranslations(ctx, q, b.ID, []string{lang, "en"})
	if err != nil {
		return nil, err
	}
	return &menuLocale{lang: lang, menuLang: b.MenuLang, tr: tr}, nil
}

// text is the field in the customer's language, falling back to English;
// "" leaves the original.
func (m *menuLocale) text(entity string, id int64, field, orig, origEn string) string {
	if m == nil || strings.TrimSpace(orig) == "" {
		return ""
	}
	f := transField{Entity: entity, ID: id, Field: field}
	// a machine translation of an earlier wording, or from another language, is not shown (review 2e50bcc M13)
	if t, ok := m.tr[f.key(m.lang)]; ok && t.shown(m.menuLang, orig) {
		m.Machine = m.Machine || t.Status == "machine"
		return t.Text
	}
	if m.lang == "zh-Hant" && m.menuLang == "zh" {
		return convertChinese(orig, "zh-Hant")
	}
	if m.lang == "en" || m.menuLang == "en" {
		return origEn
	}
	if t, ok := m.tr[f.key("en")]; ok && t.shown(m.menuLang, orig) {
		m.Machine = m.Machine || t.Status == "machine"
		return t.Text
	}
	return origEn
}

func (m *menuLocale) item(it *Item) {
	it.NameTr = m.text("item", it.ID, "name", it.Name, it.NameEn)
	if it.BaseName != "" {
		// a brand's own name for the dish: the store's translations are of its name
		it.NameTr = m.text("brand_item", it.brandKey, "name", it.Name, it.NameEn)
	}
	it.DescriptionTr = m.text("item", it.ID, "description", it.Description, "")
	it.DetailsTr = m.text("item", it.ID, "details", it.Details, "")
	for i := range it.Groups {
		g := &it.Groups[i]
		g.NameTr = m.text("group", g.ID, "name", g.Name, g.NameEn)
		if g.TemplateID != nil { // translated once, on the template
			g.NameTr = m.text("option_template", *g.TemplateID, "title", g.Name, g.NameEn)
		}
		for j := range g.Options {
			o := &g.Options[j]
			o.NameTr = m.text("option", o.ID, "name", o.Name, o.NameEn)
			if o.TemplateItemID != nil {
				o.NameTr = m.text("option_item", *o.TemplateItemID, "name", o.Name, o.NameEn)
			}
		}
	}
	for i := range it.Notes {
		m.noteGroup(&it.Notes[i])
	}
}

// noteGroup names a free template and its tags in the customer's language.
func (m *menuLocale) noteGroup(g *NoteGroup) {
	g.NameTr = m.text("option_template", g.ID, "title", g.Name, g.NameEn)
	if g.Placeholder != "" {
		g.PlaceholderTr = m.text("option_template", g.ID, "placeholder", g.Placeholder, "")
	}
	for j := range g.Tags {
		x := &g.Tags[j]
		x.NameTr = m.text("option_item", x.ID, "name", x.Name, x.NameEn)
	}
}

// LocalizeStorefront fills in the menu in the customer's language.
func (a *App) LocalizeStorefront(ctx context.Context, sf *Storefront, lang string) error {
	if err := localizeBranch(ctx, a.DB, sf.Branch, lang); err != nil {
		return err
	}
	m, err := localeFor(ctx, a.DB, sf.Branch, lang)
	if err != nil || m == nil {
		return err
	}
	for i := range sf.Media {
		x := &sf.Media[i]
		x.TitleTr = m.text("media", x.ID, "title", x.Title, "")
	}
	for i := range sf.Categories {
		c := &sf.Categories[i]
		entity := "category"
		if c.brand {
			entity = "brand_category" // a brand's own: the store's translations are not of it
		}
		c.NameTr = m.text(entity, c.ID, "name", c.Name, c.NameEn)
		for j := range c.Items {
			m.item(&c.Items[j])
		}
	}
	for i := range sf.Promotions {
		p := &sf.Promotions[i]
		p.NameTr = m.text("promotion", p.ID, "name", p.Name, p.NameEn)
	}
	for i := range sf.OrderNotes {
		m.noteGroup(&sf.OrderNotes[i].NoteGroup)
	}
	sf.MachineTranslated = m.Machine
	return nil
}

// localizeLines names the priced lines in the customer's language; an order
// keeps that name next to the original.
func localizeLines(ctx context.Context, q Querier, b *Branch, lang string, lines []QuoteLine) error {
	m, err := localeFor(ctx, q, b, lang)
	if err != nil || m == nil {
		return err
	}
	items, err := loadItems(ctx, q, b.ID, true)
	if err != nil {
		return err
	}
	byID := map[int64]*Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	for i := range lines {
		l := &lines[i]
		it := byID[l.ItemID]
		if it == nil {
			continue
		}
		m.item(it)
		l.NameTr = it.NameTr
		if l.BaseName != "" {
			l.NameTr = ""
			if b.brandID != 0 {
				l.NameTr = m.text("brand_item", brandItemKey(b.brandID, it.ID), "name", l.Name, l.NameEn)
			}
		}
		opts := map[string]string{}
		groups := map[string]string{}
		for _, g := range it.Groups {
			groups[g.Name] = g.NameTr
			for _, o := range g.Options {
				opts[g.Name+"\x00"+o.Name] = o.NameTr
			}
		}
		for j := range l.Options {
			o := &l.Options[j]
			o.GroupTr, o.NameTr = groups[o.Group], opts[o.Group+"\x00"+o.Name]
		}
		tags := map[int64][2]string{}
		for _, g := range it.Notes {
			for _, x := range g.Tags {
				tags[x.ID] = [2]string{g.NameTr, x.NameTr}
			}
		}
		for j := range l.NoteTags {
			x := &l.NoteTags[j]
			x.GroupTr, x.NameTr = tags[x.ID][0], tags[x.ID][1]
		}
	}
	return nil
}

// ---- the merchant's view ----

// MenuTranslations is what the language window, the settings card and the
// page of all translations show.
type MenuTranslations struct {
	MenuLang     string     `json:"menu_lang"`
	MenuLangsOff []string   `json:"menu_langs_off"`
	Provider     string     `json:"provider"` // "" when no service is set up
	Pending      bool       `json:"pending"`  // a translation run is waiting or running
	Error        string     `json:"error"`
	ErrorAt      *time.Time `json:"error_at"`
	// DefaultLang is the language the window opens on: the one this store's
	// customers ordered in most over the last 30 days, English without orders.
	DefaultLang  string        `json:"default_lang"`
	UpdatedAt    *time.Time    `json:"updated_at"` // the newest translation
	Fields       []transField  `json:"fields"`
	Translations []Translation `json:"translations"`
}

// MenuTranslations lists a store's texts and their translations. scope narrows
// it to one record's language window ("item/12", "branch/3"); "" is everything
// and "none" only the settings.
func (a *App) MenuTranslations(ctx context.Context, branchID int64, scope string) (*MenuTranslations, error) {
	out := &MenuTranslations{Fields: []transField{}, Translations: []Translation{}}
	if err := a.DB.QueryRow(ctx, `SELECT menu_lang, menu_langs_off, translate_error, translate_error_at,
			EXISTS (SELECT 1 FROM jobs WHERE kind='translate_menu' AND status='pending' AND (payload->>'branch_id')::bigint = branches.id),
			(SELECT max(updated_at) FROM content_translations WHERE branch_id = branches.id)
		FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID).
		Scan(&out.MenuLang, &out.MenuLangsOff, &out.Error, &out.ErrorAt, &out.Pending, &out.UpdatedAt); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if tr := a.translator(); tr != nil {
		out.Provider = tr.Name()
	}
	out.DefaultLang = "en"
	var top string
	err := a.DB.QueryRow(ctx, `SELECT customer_lang FROM orders WHERE branch_id=$1 AND created_at > now() - interval '30 days'
		AND customer_lang <> '' AND customer_lang <> $2 AND customer_lang <> ALL($3)
		GROUP BY customer_lang ORDER BY count(*) DESC, customer_lang LIMIT 1`, branchID, out.MenuLang, out.MenuLangsOff).Scan(&top)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if IsLang(top) {
		out.DefaultLang = top
	} else if out.MenuLang == "en" {
		out.DefaultLang = "zh"
	}
	if scope == "none" {
		return out, nil
	}
	fields, err := menuFields(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	shown := map[string]bool{}
	for _, f := range fields {
		if scope == "" || f.Owner == scope {
			out.Fields = append(out.Fields, f)
			shown[f.key("")] = true
		}
	}
	have, err := loadTranslations(ctx, a.DB, branchID, nil)
	if err != nil {
		return nil, err
	}
	for _, t := range have {
		if shown[transField{Entity: t.Entity, ID: t.EntityID, Field: t.Field}.key("")] {
			out.Translations = append(out.Translations, t)
		}
	}
	slices.SortFunc(out.Translations, func(x, y Translation) int {
		return strings.Compare(transField{Entity: x.Entity, ID: x.EntityID, Field: x.Field}.key(x.Lang),
			transField{Entity: y.Entity, ID: y.EntityID, Field: y.Field}.key(y.Lang))
	})
	return out, nil
}

// TranslationEdit is the merchant changing one translation.
type TranslationEdit struct {
	Entity   string `json:"entity"`
	EntityID int64  `json:"entity_id"`
	Field    string `json:"field"`
	Lang     string `json:"lang"`
	// Text is the merchant's translation; "" hands it back to the service.
	Text string `json:"text"`
}

// nameEnSQL sets the English kept on a record itself ($1 the id, $2 the text).
var nameEnSQL = map[string]string{
	"category.name": `UPDATE menu_categories SET name_en=$2 WHERE id=$1`, "item.name": `UPDATE menu_items SET name_en=$2 WHERE id=$1`,
	"group.name": `UPDATE option_groups SET name_en=$2 WHERE id=$1`, "option.name": `UPDATE options SET name_en=$2 WHERE id=$1`,
	"promotion.name": `UPDATE promotions SET name_en=$2 WHERE id=$1`, "branch.name": `UPDATE branches SET name_en=$2 WHERE id=$1`,
	"brand.name": `UPDATE brands SET name_en=$2 WHERE id=$1`, "brand_category.name": `UPDATE brand_categories SET name_en=$2 WHERE id=$1`,
	"brand_item.name":   `UPDATE brand_items SET name_en=$2 WHERE brand_id = $1::bigint >> 32 AND item_id = $1::bigint & 4294967295`,
	"coupon_batch.name": `UPDATE coupon_batches SET name_en=$2 WHERE id=$1`,
	"queue_group.label": `UPDATE queue_groups SET label_en=$2 WHERE id=$1`,
	// the groups and options copied onto the items follow
	"option_template.title": `WITH a AS (UPDATE option_templates SET title_en=$2 WHERE id=$1) UPDATE option_groups SET name_en=$2 WHERE template_id=$1`,
	"option_item.name":      `WITH a AS (UPDATE option_template_items SET name_en=$2 WHERE id=$1) UPDATE options SET name_en=$2 WHERE template_item_id=$1`,
	"stored_campaign.name": `UPDATE stored_campaigns SET names = CASE WHEN $2::text = '' THEN names - 'en'
		ELSE jsonb_set(names, '{en}', to_jsonb($2::text)) END WHERE id=$1`,
}

// SaveTranslation stores the merchant's own translation of one field.
func (a *App) SaveTranslation(ctx context.Context, branchID int64, in TranslationEdit, actor Actor) error {
	return a.SaveTranslations(ctx, branchID, []TranslationEdit{in}, actor)
}

// SaveTranslations stores what the merchant changed in a language window: all
// of it or none.
func (a *App) SaveTranslations(ctx context.Context, branchID int64, edits []TranslationEdit, actor Actor) error {
	if len(edits) == 0 {
		return nil
	}
	if len(edits) > 500 {
		return ErrValidation("too many translations at once")
	}
	fields, err := menuFields(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	byKey := map[string]*transField{}
	for i := range fields {
		byKey[fields[i].key("")] = &fields[i]
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		for _, in := range edits {
			in.Text = strings.TrimSpace(in.Text)
			if !IsLang(in.Lang) {
				return ErrValidation("unknown language")
			}
			if len(in.Text) > 4000 {
				return ErrValidation("translation is too long")
			}
			f := byKey[transField{Entity: in.Entity, ID: in.EntityID, Field: in.Field}.key("")]
			if f == nil {
				return ErrNotFound
			}
			if in.Text == "" {
				if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE entity=$1 AND entity_id=$2 AND field=$3 AND lang=$4`,
					f.Entity, f.ID, f.Field, in.Lang); err != nil {
					return err
				}
				// the next run fills the English name in again
				if sql := nameEnSQL[f.Entity+"."+f.Field]; in.Lang == "en" && sql != "" {
					if _, err := tx.Exec(ctx, sql, f.ID, ""); err != nil {
						return err
					}
				}
				continue
			}
			if err := upsertTranslation(ctx, tx, branchID, *f, in.Lang, in.Text, "human", "", "", by); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return a.QueueTranslate(ctx, branchID, false)
}

// SaveMenuLangs sets the language the menu is written in and the languages
// customers get in English instead.
func (a *App) SaveMenuLangs(ctx context.Context, branchID int64, menuLang string, off []string) error {
	if !IsLang(menuLang) {
		return ErrValidation("unknown menu language")
	}
	clean := []string{}
	for _, l := range off {
		if !IsLang(l) {
			return ErrValidation("unknown language " + l)
		}
		if l != "en" && l != menuLang && !slices.Contains(clean, l) {
			clean = append(clean, l)
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var was string
		if err := tx.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, branchID).Scan(&was); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET menu_lang=$2, menu_langs_off=$3 WHERE id=$1`, branchID, menuLang, clean); err != nil {
			return err
		}
		if was == menuLang {
			return nil
		}
		// what the service and the conversion made from the language before
		// is out of date: no longer shown, and made again (review 2e50bcc M13)
		_, err := tx.Exec(ctx, `UPDATE content_translations SET source_hash = '' WHERE branch_id=$1 AND status IN ('machine', 'converted')`, branchID)
		return err
	})
	if err != nil {
		return err
	}
	return a.QueueTranslate(ctx, branchID, false)
}

var errNoTranslator = Err(http.StatusConflict, "NO_TRANSLATOR", "no translation service is set up")

// Retranslate translates the whole menu again; the merchant's own
// translations stay.
func (a *App) Retranslate(ctx context.Context, branchID int64) error {
	if a.translator() == nil {
		return errNoTranslator
	}
	return a.QueueTranslate(ctx, branchID, true)
}

// ---- the store's name, notice and introduction ----

// StoreTexts are a store's name, notice and introduction as one customer reads them.
// Tagline is a brand's own line on its mall card.
type StoreTexts struct{ Name, Notice, Intro, Tagline string }

// textsKey is where storeTexts puts a store's texts: under the store's id, or
// under minus the brand's for a brand that goes by its own name (several
// brands of one store are listed side by side in the mall).
func (b *Branch) textsKey() int64 {
	if b.brandNamed {
		return -b.brandID
	}
	return b.ID
}

// storeTexts picks the stores' texts for a customer reading lang
// (docs/I18N_SIMPLE_DESIGN.md §4.5): the customer's language when there is a
// translation (the notice and introduction go into every language, the name
// into three unless the merchant wrote more), then English, then the original.
// Readers of the language the store writes in get the original, and a language
// the store turned off reads English. "" leaves a field as it is.
func storeTexts(ctx context.Context, q Querier, lang string, stores []*Branch) (map[int64]StoreTexts, error) {
	out := map[int64]StoreTexts{}
	if len(stores) == 0 || !IsLang(lang) {
		return out, nil
	}
	ids := make([]int64, len(stores))
	for i, b := range stores {
		ids[i] = b.ID
	}
	var brands []int64
	for _, b := range stores {
		if b.brandNamed {
			brands = append(brands, b.brandID)
		}
	}
	rows, err := q.Query(ctx, `SELECT entity, entity_id, field, lang, text, status, source_hash FROM content_translations
		WHERE ((entity='branch' AND entity_id = ANY($1)) OR (entity='brand' AND entity_id = ANY($3))) AND lang IN ($2, 'en')`,
		ids, lang, brands)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tr := map[string]Translation{}
	for rows.Next() {
		var id int64
		var entity, field, l string
		var t Translation
		if err := rows.Scan(&entity, &id, &field, &l, &t.Text, &t.Status, &t.hash); err != nil {
			return nil, err
		}
		tr[entity+"/"+strconv.FormatInt(id, 10)+"/"+field+"/"+l] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, b := range stores {
		if lang == b.MenuLang {
			continue
		}
		want := lang
		if slices.Contains(b.MenuLangsOff, lang) {
			want = "en"
			if b.MenuLang == "en" {
				continue
			}
		}
		pickOf := func(entity string, id int64, field, orig, origEn string) string {
			if strings.TrimSpace(orig) == "" {
				return ""
			}
			key := entity + "/" + strconv.FormatInt(id, 10) + "/" + field + "/"
			if t, ok := tr[key+want]; ok && t.shown(b.MenuLang, orig) {
				return t.Text
			}
			if want == "zh-Hant" && b.MenuLang == "zh" {
				return convertChinese(orig, "zh-Hant")
			}
			if want == "en" || b.MenuLang == "en" {
				return origEn
			}
			if t, ok := tr[key+"en"]; ok && t.shown(b.MenuLang, orig) {
				return t.Text
			}
			return origEn
		}
		pick := func(field, orig, origEn string) string { return pickOf("branch", b.ID, field, orig, origEn) }
		x := StoreTexts{Name: pick("name", b.Name, b.NameEn), Notice: pick("notice", b.Notice, ""), Intro: pick("intro", b.Intro, "")}
		if b.brandNamed {
			x.Name = pickOf("brand", b.brandID, "name", b.Name, b.NameEn)
			x.Tagline = pickOf("brand", b.brandID, "intro", b.brandIntro, "")
		}
		out[b.textsKey()] = x
	}
	return out, nil
}

// localizeBranch fills in one store's texts in the customer's language.
func localizeBranch(ctx context.Context, q Querier, b *Branch, lang string) error {
	t, err := storeTexts(ctx, q, lang, []*Branch{b})
	if err != nil {
		return err
	}
	x := t[b.textsKey()]
	b.NameTr, b.NoticeTr, b.IntroTr = x.Name, x.Notice, x.Intro
	return nil
}

// storeNames are the stores' names in the customer's language, where they differ.
func storeNames(ctx context.Context, q Querier, lang string, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 || !IsLang(lang) {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT `+branchCols+` FROM branches WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	var list []*Branch
	for rows.Next() {
		b, err := scanBranch(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	t, err := storeTexts(ctx, q, lang, list)
	if err != nil {
		return nil, err
	}
	for id, x := range t {
		if x.Name != "" {
			out[id] = x.Name
		}
	}
	return out, nil
}
