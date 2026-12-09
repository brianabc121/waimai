package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Training manuals, the fifth batch (docs/TRAINING_DESIGN.md §15, Q18): the
// platform's templates, the space merchants' files take, and a merchant's
// line on its page in the platform's back office. A template is written in
// Chinese, words only, and translated with the platform's other texts; a
// merchant copies one into its library ("从模板新建"), in its store's
// language, and the copy is its own from then on.

// TrainingTemplate is a template as the platform's page shows it.
type TrainingTemplate struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Icon        string         `json:"icon"`
	Summary     string         `json:"summary"`
	Countries   []string       `json:"countries"` // empty: every country
	Steps       []TrainingStep `json:"steps"`
	Status      string         `json:"status"` // draft, published
	Sort        int            `json:"sort"`
	Copies      int            `json:"copies"`
	PublishedAt *time.Time     `json:"published_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// TrainingTemplateBrief is a template as a merchant picks it, in the
// language of its store.
type TrainingTemplateBrief struct {
	ID      int64    `json:"id"`
	Title   string   `json:"title"`
	Icon    string   `json:"icon"`
	Summary string   `json:"summary"`
	Steps   []string `json:"steps"` // the steps' titles
}

const (
	trainingTplStepsMax     = 50
	trainingTplSummaryMax   = 200
	trainingTplCountriesMax = 60
)

var countryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)

const trainingTplCols = `id, title, icon, summary, countries, doc, status, sort, copies, published_at, updated_at`

func scanTrainingTemplate(row pgx.Row) (*TrainingTemplate, error) {
	var t TrainingTemplate
	var doc []byte
	if err := row.Scan(&t.ID, &t.Title, &t.Icon, &t.Summary, &t.Countries, &doc, &t.Status, &t.Sort, &t.Copies, &t.PublishedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	var d trainingDoc
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, err
	}
	t.Steps = d.Steps
	if t.Steps == nil {
		t.Steps = []TrainingStep{}
	}
	if t.Countries == nil {
		t.Countries = []string{}
	}
	return &t, nil
}

// trainingTplText is a template's text in a language: the platform's
// translation, else the Chinese it was written in.
type trainingTplText struct {
	p  *platformLocale
	id int64
}

func (x trainingTplText) of(field, orig string) string {
	if v := x.p.text("training_tpl", x.id, field, orig, ""); v != "" {
		return v
	}
	return orig
}

// trainingTplFields are the words of a published template to translate:
// its title and summary, each step's title, text and key points.
func trainingTplFields(t *TrainingTemplate, add func(entity string, id int64, field, text, en string)) {
	add("training_tpl", t.ID, "title", t.Title, "")
	add("training_tpl", t.ID, "summary", t.Summary, "")
	for i, st := range t.Steps {
		at := "s" + strconv.Itoa(i) + "."
		add("training_tpl", t.ID, at+"title", st.Title, "")
		add("training_tpl", t.ID, at+"body", st.Body, "")
		for j, p := range st.Points {
			add("training_tpl", t.ID, at+"p"+strconv.Itoa(j), p, "")
		}
	}
}

func publishedTrainingTemplates(ctx context.Context, q Querier) ([]*TrainingTemplate, error) {
	rows, err := q.Query(ctx, `SELECT `+trainingTplCols+` FROM training_templates WHERE status='published' ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*TrainingTemplate
	for rows.Next() {
		t, err := scanTrainingTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// trainingTemplatesFor are the published templates for a store's country.
func (a *App) trainingTemplatesFor(ctx context.Context, branchID int64) ([]*TrainingTemplate, string, error) {
	var country, lang string
	if err := a.DB.QueryRow(ctx, `SELECT upper(country_code), menu_lang FROM branches WHERE id=$1`, branchID).Scan(&country, &lang); err != nil {
		return nil, "", err
	}
	all, err := publishedTrainingTemplates(ctx, a.DB)
	if err != nil {
		return nil, "", err
	}
	out := []*TrainingTemplate{}
	for _, t := range all {
		if len(t.Countries) == 0 || slices.Contains(t.Countries, country) {
			out = append(out, t)
		}
	}
	return out, lang, nil
}

// TrainingTemplates are the platform's templates a merchant may begin a
// manual from, in its store's language.
func (a *App) TrainingTemplates(ctx context.Context, u *User, branchID int64) ([]TrainingTemplateBrief, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	list, lang, err := a.trainingTemplatesFor(ctx, branchID)
	if err != nil {
		return nil, err
	}
	p, err := loadPlatformLocale(ctx, a.DB, lang)
	if err != nil {
		return nil, err
	}
	out := []TrainingTemplateBrief{}
	for _, t := range list {
		x := trainingTplText{p, t.ID}
		b := TrainingTemplateBrief{ID: t.ID, Title: x.of("title", t.Title), Icon: t.Icon, Summary: x.of("summary", t.Summary), Steps: []string{}}
		for i, st := range t.Steps {
			b.Steps = append(b.Steps, x.of("s"+strconv.Itoa(i)+".title", st.Title))
		}
		out = append(out, b)
	}
	return out, nil
}

// UseTrainingTemplateIn is the shelf the copy goes on.
type UseTrainingTemplateIn struct {
	CategoryID *int64 `json:"category_id"`
}

// UseTrainingTemplate copies a template into the merchant's library, a
// draft in its store's language: the owner changes it to the store's ways
// before publishing it.
func (a *App) UseTrainingTemplate(ctx context.Context, u *User, branchID, id int64, in UseTrainingTemplateIn) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if err := a.checkTrainingCategory(ctx, a.DB, s.merchant, in.CategoryID); err != nil {
		return nil, err
	}
	list, lang, err := a.trainingTemplatesFor(ctx, branchID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(t *TrainingTemplate) bool { return t.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	t := list[i]
	p, err := loadPlatformLocale(ctx, a.DB, lang)
	if err != nil {
		return nil, err
	}
	x := trainingTplText{p, t.ID}
	var mid int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		d := trainingDoc{Steps: []TrainingStep{}}
		for i, st := range t.Steps {
			at := "s" + strconv.Itoa(i) + "."
			c := TrainingStep{Title: firstRunes(x.of(at+"title", st.Title), trainingStepTitleMax), Body: firstRunes(x.of(at+"body", st.Body), trainingBodyMax),
				Timer: st.Timer}
			for j, pt := range st.Points {
				c.Points = append(c.Points, firstRunes(x.of(at+"p"+strconv.Itoa(j), pt), trainingPointMax))
			}
			if err := tx.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&c.ID); err != nil {
				return err
			}
			d.Steps = append(d.Steps, c)
		}
		draft, _ := json.Marshal(d)
		mid, err = insertTrainingManual(ctx, tx, s, branchID, u.ID, newManual{category: in.CategoryID,
			title: firstRunes(x.of("title", t.Title), trainingTitleMax), start: "steps", template: "none", draft: string(draft), from: &t.ID})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE training_templates SET copies = copies + 1 WHERE id=$1`, t.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, mid)
}

// ---- the platform's page ----

// AdminTrainingTemplates are all the templates, drafts too.
func (a *App) AdminTrainingTemplates(ctx context.Context) ([]*TrainingTemplate, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+trainingTplCols+` FROM training_templates ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*TrainingTemplate{}
	for rows.Next() {
		t, err := scanTrainingTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// AdminTrainingTemplate is one template.
func (a *App) AdminTrainingTemplate(ctx context.Context, id int64) (*TrainingTemplate, error) {
	t, err := scanTrainingTemplate(a.DB.QueryRow(ctx, `SELECT `+trainingTplCols+` FROM training_templates WHERE id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return t, err
}

// TrainingTemplateIn is a template written on the platform's page.
type TrainingTemplateIn struct {
	Title     string         `json:"title"`
	Icon      string         `json:"icon"`
	Summary   string         `json:"summary"`
	Countries []string       `json:"countries"`
	Steps     []TrainingStep `json:"steps"`
	Status    string         `json:"status"`
	Sort      int            `json:"sort"`
}

var errTrainingTplEmpty = Err(http.StatusUnprocessableEntity, "TRAINING_TPL_EMPTY", "a template is published with at least one step, each with its title")

func cleanTrainingTemplate(in TrainingTemplateIn) (TrainingTemplateIn, error) {
	var err error
	if in.Title, err = cleanTrainingText(in.Title, trainingTitleMax, "the title"); err != nil {
		return in, err
	}
	if in.Title == "" {
		return in, ErrValidation("the template needs a title")
	}
	if in.Summary, err = cleanTrainingText(in.Summary, trainingTplSummaryMax, "the summary"); err != nil {
		return in, err
	}
	if in.Icon = strings.TrimSpace(in.Icon); len([]rune(in.Icon)) > 8 {
		return in, ErrValidation("the icon is an emoji")
	}
	if in.Status != "draft" && in.Status != "published" {
		return in, ErrValidation("a template is a draft or published")
	}
	if in.Sort < 0 || in.Sort > 10000 {
		return in, ErrValidation("the order is 0 to 10000")
	}
	countries := []string{}
	for _, c := range in.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || slices.Contains(countries, c) {
			continue
		}
		if !countryCodeRe.MatchString(c) {
			return in, ErrValidation("a country is its two letters, like PH")
		}
		countries = append(countries, c)
	}
	if len(countries) > trainingTplCountriesMax {
		return in, ErrValidation("too many countries")
	}
	slices.Sort(countries)
	in.Countries = countries
	if len(in.Steps) > trainingTplStepsMax {
		return in, ErrValidation("a template has at most " + strconv.Itoa(trainingTplStepsMax) + " steps")
	}
	steps := []TrainingStep{}
	for i, st := range in.Steps {
		at := "step " + strconv.Itoa(i+1)
		c := TrainingStep{Points: []string{}}
		if c.Title, err = cleanTrainingText(st.Title, trainingStepTitleMax, "the title of "+at); err != nil {
			return in, err
		}
		if c.Body, err = cleanTrainingText(st.Body, trainingBodyMax, "the text of "+at); err != nil {
			return in, err
		}
		for _, p := range st.Points {
			if p, err = cleanTrainingText(p, trainingPointMax, "a key point of "+at); err != nil {
				return in, err
			}
			if p != "" {
				c.Points = append(c.Points, p)
			}
		}
		if len(c.Points) > trainingPointsMax {
			return in, ErrValidation(at + " has at most " + strconv.Itoa(trainingPointsMax) + " key points")
		}
		if st.Timer < 0 || st.Timer > trainingTimerMax {
			return in, ErrValidation("the timer of " + at + " is at most 4 hours")
		}
		c.Timer = st.Timer
		if in.Status == "published" && c.Title == "" {
			return in, errTrainingTplEmpty
		}
		steps = append(steps, c)
	}
	if in.Status == "published" && len(steps) == 0 {
		return in, errTrainingTplEmpty
	}
	in.Steps = steps
	return in, nil
}

// AdminSaveTrainingTemplate adds a template (id 0) or changes one. A
// published one is translated again; the merchants' copies stay as they are.
func (a *App) AdminSaveTrainingTemplate(ctx context.Context, actor AdminActor, id int64, in TrainingTemplateIn) (*TrainingTemplate, error) {
	in, err := cleanTrainingTemplate(in)
	if err != nil {
		return nil, err
	}
	doc, _ := json.Marshal(trainingDoc{Steps: in.Steps})
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO training_templates (title, icon, summary, countries, doc, status, sort, published_at,
					created_by, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,CASE WHEN $6='published' THEN now() END,$8,$8) RETURNING id`,
				in.Title, in.Icon, in.Summary, in.Countries, doc, in.Status, in.Sort, nullID(actor.ID)).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE training_templates SET title=$2, icon=$3, summary=$4, countries=$5, doc=$6, status=$7, sort=$8,
					published_at = CASE WHEN $7='published' THEN coalesce(published_at, now()) END, updated_by=$9, updated_at=now() WHERE id=$1`,
				id, in.Title, in.Icon, in.Summary, in.Countries, doc, in.Status, in.Sort, nullID(actor.ID))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if err := adminAudit(ctx, tx, actor, "training.template", "training_templates", id,
			map[string]any{"title": in.Title, "status": in.Status, "countries": in.Countries, "steps": len(in.Steps)}); err != nil {
			return err
		}
		return queueTranslatePlatform(ctx, tx)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTrainingTemplate(ctx, id)
}

// AdminDeleteTrainingTemplate takes a template away; the merchants' copies
// stay.
func (a *App) AdminDeleteTrainingTemplate(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var title string
		if err := tx.QueryRow(ctx, `DELETE FROM training_templates WHERE id=$1 RETURNING title`, id).Scan(&title); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		return adminAudit(ctx, tx, actor, "training.template_delete", "training_templates", id, map[string]any{"title": title})
	})
}

// ---- the space (§15) ----

// TrainingSpace is the space the merchants' training files take, and the
// videos and PDFs waiting to be turned.
type TrainingSpace struct {
	Used      int64 `json:"used"`
	Merchants int   `json:"merchants"` // merchants with files
	// DB: no object store, the files are in the database with the smaller
	// limits; Default is a merchant's space unless the platform gave more
	DB      bool  `json:"db"`
	Default int64 `json:"default"`
	Queue   struct {
		Waiting int `json:"waiting"`
		Running int `json:"running"`
		Failed  int `json:"failed"` // in the last 7 days
		// AvgSecs: from upload to done, for the last 7 days' files
		AvgSecs int `json:"avg_seconds"`
	} `json:"queue"`
	Rows []TrainingSpaceRow `json:"rows"`
}

// TrainingSpaceRow is a merchant's space.
type TrainingSpaceRow struct {
	MerchantID int64  `json:"merchant_id"`
	Name       string `json:"name"`
	Used       int64  `json:"used"`
	Quota      int64  `json:"quota"`
	Custom     bool   `json:"custom"` // the platform set its space
	Videos     int    `json:"videos"`
	Docs       int    `json:"docs"`
}

func (a *App) trainingDefaultQuota() int64 {
	if a.uploadStore() == nil {
		return trainingQuotaDB
	}
	return TrainingQuotaDefault
}

// AdminTrainingSpace lists the merchants by the space they take, at most
// 100, with those the platform gave more space.
func (a *App) AdminTrainingSpace(ctx context.Context) (*TrainingSpace, error) {
	out := &TrainingSpace{DB: a.uploadStore() == nil, Default: a.trainingDefaultQuota(), Rows: []TrainingSpaceRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(size + src_size), 0)::bigint, count(DISTINCT merchant_id) FROM training_files`).
		Scan(&out.Used, &out.Merchants); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE status='pending' AND (locked_until IS NULL OR locked_until < now())),
			count(*) FILTER (WHERE status='pending' AND locked_until >= now()),
			(SELECT count(*) FROM training_files WHERE kind IN ('video', 'pdf') AND state='failed' AND created_at > now() - interval '7 days'),
			coalesce((SELECT avg(extract(epoch FROM finished_at - created_at)) FROM jobs
				WHERE kind = ANY($1) AND status='done' AND finished_at > now() - interval '7 days'), 0)::int
		FROM jobs WHERE kind = ANY($1)`, trainingJobs).
		Scan(&out.Queue.Waiting, &out.Queue.Running, &out.Queue.Failed, &out.Queue.AvgSecs); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.name, coalesce(sum(f.size + f.src_size), 0)::bigint, m.training_quota_bytes,
			count(f.id) FILTER (WHERE f.kind='video'), count(f.id) FILTER (WHERE f.kind='pdf')
		FROM merchants m LEFT JOIN training_files f ON f.merchant_id = m.id
		WHERE m.training_quota_bytes IS NOT NULL OR EXISTS (SELECT 1 FROM training_files x WHERE x.merchant_id = m.id)
		GROUP BY m.id ORDER BY 3 DESC, m.id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r TrainingSpaceRow
		var quota *int64
		if err := rows.Scan(&r.MerchantID, &r.Name, &r.Used, &quota, &r.Videos, &r.Docs); err != nil {
			return nil, err
		}
		r.Quota, r.Custom = out.Default, quota != nil
		if quota != nil {
			r.Quota = *quota
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// TrainingQuotaIn is a merchant's space in GB; none gives it the platform's
// default again. Giving space is a number, not a sale: nothing is charged
// or booked (§15).
type TrainingQuotaIn struct {
	GB *float64 `json:"gb"`
}

// AdminSetTrainingQuota sets a merchant's space.
func (a *App) AdminSetTrainingQuota(ctx context.Context, actor AdminActor, merchantID int64, in TrainingQuotaIn) error {
	var quota *int64
	if in.GB != nil {
		if *in.GB <= 0 || *in.GB > 1000 || math.IsNaN(*in.GB) {
			return ErrValidation("the space is more than 0 and at most 1000 GB")
		}
		b := int64(math.Round(*in.GB * (1 << 30)))
		quota = &b
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE merchants SET training_quota_bytes=$2 WHERE id=$1`, merchantID, quota)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "training.quota", "merchants", merchantID, map[string]any{"bytes": quota})
	})
}

// MerchantTraining is a merchant's line on its page in the platform's back
// office (§15): how many manuals, how much of what is a must was learned,
// the space. The platform never reads what the manuals say (§9).
type MerchantTraining struct {
	Manuals   int           `json:"manuals"`
	Published int           `json:"published"`
	Must      int           `json:"must"`      // people a must is sent to, a manual each
	MustDone  int           `json:"must_done"` // of those, learned (and not to read again)
	Usage     TrainingUsage `json:"usage"`
	Custom    bool          `json:"custom"`
}

// AdminMerchantTraining is a merchant's line.
func (a *App) AdminMerchantTraining(ctx context.Context, merchantID int64) (*MerchantTraining, error) {
	out := &MerchantTraining{}
	err := a.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM training_manuals WHERE merchant_id=$1 AND deleted_at IS NULL),
			(SELECT count(*) FROM training_manuals WHERE merchant_id=$1 AND deleted_at IS NULL AND status='published'),
			(SELECT count(*) FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id
				WHERE m.merchant_id=$1 AND m.status='published' AND m.deleted_at IS NULL),
			(SELECT count(*) FROM training_assignments a JOIN training_manuals m ON m.id = a.manual_id
				JOIN training_progress p ON p.manual_id = a.manual_id AND p.user_id = a.user_id
				WHERE m.merchant_id=$1 AND m.status='published' AND m.deleted_at IS NULL AND p.done_at IS NOT NULL AND cardinality(p.again) = 0),
			coalesce((SELECT training_quota_bytes IS NOT NULL FROM merchants WHERE id=$1), false)`, merchantID).
		Scan(&out.Manuals, &out.Published, &out.Must, &out.MustDone, &out.Custom)
	if isNoRows(err) || (err == nil && !out.Custom && out.Manuals == 0 && !a.merchantExists(ctx, merchantID)) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if out.Usage, err = a.trainingUsage(ctx, a.DB, merchantID); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) merchantExists(ctx context.Context, id int64) bool {
	var ok bool
	_ = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchants WHERE id=$1)`, id).Scan(&ok)
	return ok
}
