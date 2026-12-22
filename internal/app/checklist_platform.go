package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's checklist templates in its back office (docs/CHECKLIST_DESIGN.md
// §16): the built-in ones can be changed or turned off, new ones written.
// Written in Chinese; the platform's translation job does the rest, and a
// store gets one in the language it writes in (English when that is not
// translated yet). Copied into a store's editor, a template is the store's.

var ckTemplateKinds = []string{"food", "drink", "retail", "beauty", "parcel", "rider"}

// CkPlatformTemplate is one template on the platform's page.
type CkPlatformTemplate struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Status string `json:"status"` // on, off
	Sort   int    `json:"sort"`
	// Builtin: one of the code's; Changed: changed or turned off here
	Builtin   bool       `json:"builtin"`
	Changed   bool       `json:"changed"`
	List      Checklist  `json:"list"`
	UpdatedAt *time.Time `json:"updated_at"`
	UpdatedBy string     `json:"updated_by"`
	// Langs: languages it is translated into
	Langs []string `json:"langs"`
}

type ckTplRow struct {
	id        int64
	key, kind string
	status    string
	sort      int
	body      Checklist
	updatedAt time.Time
	updatedBy string
}

func loadTplRows(ctx context.Context, q Querier) (map[string]*ckTplRow, []*ckTplRow, error) {
	byKey := map[string]*ckTplRow{}
	var list []*ckTplRow
	err := rowsEach(ctx, q, `SELECT t.id, t.key, t.kind, t.status, t.sort, t.body, t.updated_at, COALESCE(u.display_name, '')
		FROM checklist_platform_templates t LEFT JOIN users u ON u.id = t.updated_by ORDER BY t.sort, t.id`, nil, func(row pgx.Rows) error {
		r := &ckTplRow{}
		var body []byte
		if err := row.Scan(&r.id, &r.key, &r.kind, &r.status, &r.sort, &body, &r.updatedAt, &r.updatedBy); err != nil {
			return err
		}
		if err := json.Unmarshal(body, &r.body); err != nil {
			return err
		}
		byKey[r.key] = r
		list = append(list, r)
		return nil
	})
	return byKey, list, err
}

// zhStore is a store as the platform writes for: Chinese, open 09:00–22:00.
var zhStore = &Branch{MenuLang: "zh", OpenTime: "09:00", CloseTime: "22:00"}

func builtinTemplate(key string) (tplList, bool) {
	for _, t := range ckTemplates {
		if t.key == key {
			return t, true
		}
	}
	return tplList{}, false
}

// PlatformChecklistTemplates lists the templates: the built-in ones in
// their order (as changed here), then the ones written here.
func (a *App) PlatformChecklistTemplates(ctx context.Context) ([]CkPlatformTemplate, error) {
	byKey, rows, err := loadTplRows(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	langs := map[int64][]string{}
	if err := rowsEach(ctx, a.DB, `SELECT entity_id, array_agg(DISTINCT lang ORDER BY lang) FROM content_translations
		WHERE branch_id IS NULL AND entity='ck_template' AND field='name' GROUP BY entity_id`, nil, func(row pgx.Rows) error {
		var id int64
		var l []string
		if err := row.Scan(&id, &l); err != nil {
			return err
		}
		langs[id] = l
		return nil
	}); err != nil {
		return nil, err
	}
	out := []CkPlatformTemplate{}
	add := func(r *ckTplRow, builtin bool) {
		x := CkPlatformTemplate{Key: r.key, Kind: r.kind, Status: r.status, Sort: r.sort, Builtin: builtin, Changed: builtin,
			List: r.body, UpdatedAt: &r.updatedAt, UpdatedBy: r.updatedBy, Langs: langs[r.id]}
		if x.Langs == nil {
			x.Langs = []string{}
		}
		out = append(out, x)
	}
	for i, t := range ckTemplates {
		if r := byKey[t.key]; r != nil {
			add(r, true)
			continue
		}
		c := t.build(zhStore)
		c.Branches = []int64{}
		out = append(out, CkPlatformTemplate{Key: t.key, Kind: t.kind, Status: "on", Sort: i, Builtin: true, List: c,
			Langs: []string{"en"}})
	}
	for _, r := range rows {
		if _, ok := builtinTemplate(r.key); !ok {
			add(r, false)
		}
	}
	return out, nil
}

// CkTemplateInput is what the platform's editor sends.
type CkTemplateInput struct {
	Kind   string    `json:"kind"`
	Status string    `json:"status"`
	Sort   int       `json:"sort"`
	List   Checklist `json:"list"`
}

func cleanTemplate(in *CkTemplateInput) error {
	if !slices.Contains(ckTemplateKinds, in.Kind) {
		return ErrValidation("which kind of store is it for?")
	}
	if in.Status != "off" {
		in.Status = "on"
	}
	c := &in.List
	for _, t := range c.Targets {
		if t.Kind == "user" {
			return ErrValidation("a template is sent to posts or roles, not to a person")
		}
	}
	// checked as a checklist of a store open 09:00–22:00
	c.Branches = []int64{0}
	if err := cleanChecklist(c, map[int64]ckStoreRef{0: {Open: "09:00", Close: "22:00"}}); err != nil {
		return err
	}
	c.ID, c.BranchID, c.Branches, c.Status, c.UpdatedBy, c.OffAt, c.Editable = 0, 0, []int64{}, "on", "", nil, false
	c.UpdatedAt = time.Time{}
	for i := range c.Items {
		c.Items[i].ID, c.Items[i].Refs, c.Items[i].ScanCode = 0, []int64{}, ""
		// manuals are a merchant's own: a template has none
		c.Items[i].ManualID, c.Items[i].ManualStep = nil, nil
	}
	return nil
}

func newTemplateKey() string {
	const abc = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return "p_" + string(b)
}

// SavePlatformChecklistTemplate writes a template: a new one when key is
// "", else changes it (a built-in one is kept apart from the code's).
func (a *App) SavePlatformChecklistTemplate(ctx context.Context, actor AdminActor, key string, in CkTemplateInput) (string, error) {
	if err := cleanTemplate(&in); err != nil {
		return "", err
	}
	body, err := json.Marshal(in.List)
	if err != nil {
		return "", err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if key == "" {
			key = newTemplateKey()
		} else {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_platform_templates WHERE key=$1)`, key).Scan(&exists); err != nil {
				return err
			}
			if _, builtin := builtinTemplate(key); !exists && !builtin {
				return ErrNotFound
			}
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO checklist_platform_templates (key, kind, status, sort, body, updated_by)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (key) DO UPDATE SET kind=$2, status=$3, sort=$4, body=$5, updated_by=$6, updated_at=now()
			RETURNING id`, key, in.Kind, in.Status, in.Sort, body, actor.ID).Scan(&id); err != nil {
			return err
		}
		if err := adminAudit(ctx, tx, actor, "checklist_template.save", "checklist_template", id, map[string]any{"key": key, "status": in.Status}); err != nil {
			return err
		}
		return queueTranslatePlatform(ctx, tx)
	})
	return key, err
}

// DropPlatformChecklistTemplate deletes one written here, or puts a
// built-in one back as the code has it.
func (a *App) DropPlatformChecklistTemplate(ctx context.Context, actor AdminActor, key string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `DELETE FROM checklist_platform_templates WHERE key=$1 RETURNING id`, key).Scan(&id)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE branch_id IS NULL AND entity='ck_template' AND entity_id=$1`, id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "checklist_template.drop", "checklist_template", id, map[string]any{"key": key})
	})
}

// tplFields are a template's texts to translate: its name, and each item's
// name, note, fixes and reasons to skip (a line each).
func tplFields(id int64, c Checklist) []transField {
	var out []transField
	add := func(field, text string) {
		if text = strings.TrimSpace(text); text != "" {
			out = append(out, transField{Entity: "ck_template", ID: id, Field: field, Text: text})
		}
	}
	add("name", c.Name)
	for i, it := range c.Items {
		add(fmt.Sprintf("i%d.name", i), it.Name)
		add(fmt.Sprintf("i%d.note", i), it.Note)
		add(fmt.Sprintf("i%d.fixes", i), strings.Join(it.Fixes, "\n"))
		add(fmt.Sprintf("i%d.skips", i), strings.Join(it.SkipReasons, "\n"))
	}
	return out
}

func templateFields(ctx context.Context, q Querier) ([]transField, error) {
	_, rows, err := loadTplRows(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []transField
	for _, r := range rows {
		if r.status == "on" {
			out = append(out, tplFields(r.id, r.body)...)
		}
	}
	return out, nil
}

// localTemplate is a template written here, for a store: in its language
// (the translation, else English, else as written), from its opening or at
// clock times when it is open all day.
func localTemplate(r *ckTplRow, b *Branch, tr map[string]string) Checklist {
	c := r.body
	items := make([]ChecklistItem, len(r.body.Items))
	copy(items, r.body.Items)
	c.Items = items
	c.Targets = append([]ChecklistTarget{}, r.body.Targets...)
	text := func(field, def string) string {
		if v, ok := tr[field]; ok && v != "" {
			return v
		}
		return def
	}
	lines := func(field string, def []string) []string {
		v, ok := tr[field]
		if !ok {
			return append([]string{}, def...)
		}
		out := strings.Split(v, "\n")
		if len(out) != len(def) {
			return append([]string{}, def...)
		}
		return out
	}
	c.Name = text("name", c.Name)
	for i := range c.Items {
		it := &c.Items[i]
		it.Name = text(fmt.Sprintf("i%d.name", i), it.Name)
		it.Note = text(fmt.Sprintf("i%d.note", i), it.Note)
		it.Fixes = lines(fmt.Sprintf("i%d.fixes", i), it.Fixes)
		it.SkipReasons = lines(fmt.Sprintf("i%d.skips", i), it.SkipReasons)
		it.Refs = []int64{}
	}
	c.Status, c.Branches = "on", []int64{b.ID}
	if b.OpenTime == b.CloseTime && (c.Anchor == "open" || c.Anchor == "close") {
		c.StartAt = map[string]string{"open": "09:00", "close": "22:00"}[c.Anchor]
		c.Anchor, c.Offset, c.DueAnchor = "fixed", 0, false
	}
	return c
}

// templateTexts are the translations of the templates written here into the
// store's language, or into English when the store's is not there: only
// those of the template as it is now. A field is an item's place (i0.name),
// so a translation made before the items were moved or one was taken out
// would name another item's (B18-10).
func templateTexts(ctx context.Context, q Querier, rows []*ckTplRow, lang string) (map[int64]map[string]string, error) {
	out := map[int64]map[string]string{}
	if len(rows) == 0 || lang == "zh" {
		return out, nil
	}
	ids := make([]int64, 0, len(rows))
	src := map[string]string{} // entity id/field → the text now
	for _, r := range rows {
		ids = append(ids, r.id)
		for _, f := range tplFields(r.id, r.body) {
			src[strconv.FormatInt(r.id, 10)+"/"+f.Field] = f.Text
		}
	}
	alt := "en"
	if strings.HasPrefix(lang, "zh") {
		alt = lang // traditional Chinese falls back to the Chinese written
	}
	// a template in one language: the store's when it is there, else English
	by := map[int64]map[string]map[string]string{}
	err := rowsEach(ctx, q, `SELECT entity_id, field, lang, text, status, source_hash FROM content_translations
		WHERE branch_id IS NULL AND entity='ck_template' AND entity_id = ANY($1) AND lang IN ($2, $3) AND text <> ''`,
		[]any{ids, lang, alt}, func(row pgx.Rows) error {
			var id int64
			var field, l, text string
			var t Translation
			if err := row.Scan(&id, &field, &l, &text, &t.Status, &t.hash); err != nil {
				return err
			}
			// also one a person wrote: a field is a place, and theirs was
			// written for the item that was there (review 21f1e0c
			// B17a…B22a-12). The job translates the place again, offering
			// theirs back.
			if now, ok := src[strconv.FormatInt(id, 10)+"/"+field]; !ok || !t.current(platformLang, strings.TrimSpace(now)) {
				return nil // of an earlier wording, or of a text gone
			}
			if by[id] == nil {
				by[id] = map[string]map[string]string{}
			}
			if by[id][l] == nil {
				by[id][l] = map[string]string{}
			}
			by[id][l][field] = text
			return nil
		})
	for id, m := range by {
		if m[lang] != nil {
			out[id] = m[lang]
		} else {
			out[id] = m[alt]
		}
	}
	return out, err
}
