package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Profile cards and questionnaires (资料卡和问卷, docs/SERVICE_DESIGN.md
// §5.8, docs/BOOKING_DESIGN.md §10.1). A store asks its questions about a
// person (health before a massage), a pet (its vaccine) or a car; the
// industry gives the first questions and the store adds and takes away. A
// guest answers on their phone after booking (or staff do on the iPad);
// a guest may have several cards (two dogs). Answers that need care show
// in yellow to the person serving; an answer that runs out (a vaccine)
// is checked when booking. Only the store reads them; the guest reads and
// deletes their own; they never go to the message assistant.

// Profile subjects.
var profileSubjects = []string{"person", "pet", "car"}

// FormOption is a choice of a question; Alert marks it as needing care.
type FormOption struct {
	Text   string `json:"text"`
	TextEn string `json:"text_en"`
	Alert  bool   `json:"alert"`
}

// FormQuestion is one question of a store's form.
type FormQuestion struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	TextEn string `json:"text_en"`
	// Type: text, single, multi, date or bool.
	Type    string       `json:"type"`
	Options []FormOption `json:"options"`
	// Alert: a "yes" (bool) or any answer (text) needs care.
	Alert bool `json:"alert"`
	// Expiry: the date runs out (a vaccine); a booking after it is told or refused.
	Expiry   bool `json:"expiry"`
	Required bool `json:"required"`
}

// ProfileForm is a store's questions about one subject, the latest version.
type ProfileForm struct {
	Subject   string         `json:"subject"`
	Version   int            `json:"version"`
	Questions []FormQuestion `json:"questions"`
	Consent   string         `json:"consent"`
	// Ask: guests are asked to fill it in after booking.
	Ask bool `json:"ask"`
	// On: the store uses it (it has questions).
	On bool `json:"on"`
}

var formTypes = []string{"text", "single", "multi", "date", "bool"}

// ---- the industries' first questions (§5.8) ----

type sampleQuestion struct {
	Text     starterText
	Type     string
	Options  []starterText
	AlertOpt []int // the options that need care
	Alert    bool
	Expiry   bool
	Required bool
}

type sampleForm struct {
	Subject   string
	Ask       bool
	Consent   starterText
	Questions []sampleQuestion
}

func yes(t starterText) sampleQuestion { return sampleQuestion{Text: t, Type: "bool", Alert: true} }

var industryForms = map[string][]sampleForm{
	"massage": {{Subject: "person", Ask: true,
		Consent: starterText{"以上都如实填写；有不舒服会马上告诉技师。", "I answered truthfully and will tell the therapist at once if anything feels wrong."},
		Questions: []sampleQuestion{
			yes(starterText{"是否怀孕", "Are you pregnant?"}),
			yes(starterText{"有高血压或心脏病", "High blood pressure or a heart condition?"}),
			yes(starterText{"有皮肤病或伤口", "A skin condition or a wound?"}),
			yes(starterText{"近 3 个月做过手术", "Surgery in the last 3 months?"}),
			yes(starterText{"对精油过敏", "Allergic to oils?"}),
			{Text: starterText{"力度", "Pressure"}, Type: "single", Options: []starterText{{"轻", "Light"}, {"中", "Medium"}, {"重", "Firm"}}},
			{Text: starterText{"重点部位", "Areas to focus on"}, Type: "text"},
			{Text: starterText{"不想被按的部位", "Areas to avoid"}, Type: "text", Alert: true},
		}}},
	"skin": {{Subject: "person", Ask: true,
		Consent: starterText{"以上都如实填写。", "I answered truthfully."},
		Questions: []sampleQuestion{
			{Text: starterText{"皮肤类型", "Skin type"}, Type: "single", Options: []starterText{{"干性", "Dry"}, {"油性", "Oily"}, {"混合", "Combination"}, {"敏感", "Sensitive"}}, AlertOpt: []int{3}},
			{Text: starterText{"过敏（护肤品、药物）", "Allergies (products, medicine)"}, Type: "text", Alert: true},
			yes(starterText{"是否怀孕", "Are you pregnant?"}),
			yes(starterText{"近 1 个月做过医美", "A cosmetic procedure in the last month?"}),
		}}},
	"nails": {{Subject: "person", Ask: false,
		Questions: []sampleQuestion{
			yes(starterText{"指甲或手部皮肤有问题", "A nail or skin problem on the hands?"}),
			{Text: starterText{"过敏", "Allergies"}, Type: "text", Alert: true},
		}}},
	"hair": {{Subject: "person", Ask: false,
		Questions: []sampleQuestion{
			yes(starterText{"头皮敏感或对染发剂过敏", "A sensitive scalp or allergic to hair dye?"}),
			{Text: starterText{"最近染烫过", "Coloured or permed recently"}, Type: "single", Options: []starterText{{"没有", "No"}, {"一个月内", "Within a month"}, {"三个月内", "Within three months"}}},
		}}},
	"pet": {{Subject: "pet", Ask: true,
		Consent: starterText{"宠物健康，按时打疫苗；美容中如有意外，店里会马上联系我。", "My pet is healthy and vaccinated; the store will call me at once if anything happens."},
		Questions: []sampleQuestion{
			{Text: starterText{"种类", "Kind"}, Type: "single", Options: []starterText{{"狗", "Dog"}, {"猫", "Cat"}, {"其他", "Other"}}, Required: true},
			{Text: starterText{"品种", "Breed"}, Type: "text"},
			{Text: starterText{"体重（公斤）", "Weight (kg)"}, Type: "text"},
			{Text: starterText{"狂犬疫苗到期日", "Rabies vaccine valid until"}, Type: "date", Expiry: true},
			{Text: starterText{"脾气", "Temper"}, Type: "single", Options: []starterText{{"温顺", "Calm"}, {"怕生", "Shy"}, {"会咬人", "May bite"}}, AlertOpt: []int{2}},
			yes(starterText{"有皮肤病或过敏", "A skin condition or allergies?"}),
		}}},
	"photo": {{Subject: "person", Ask: false,
		Questions: []sampleQuestion{
			{Text: starterText{"喜欢的风格", "Style you like"}, Type: "single", Options: []starterText{{"自然", "Natural"}, {"复古", "Vintage"}, {"时尚", "Fashion"}, {"正式", "Formal"}}},
			{Text: starterText{"对化妆品过敏", "Allergic to make-up"}, Type: "text", Alert: true},
		}}},
	"car": {carForm},
	// at the customer's home (§5.9): about the home, asked once
	"domestic": {{Subject: "person", Ask: true, Questions: []sampleQuestion{
		{Text: starterText{"房屋面积", "Size of the home"}, Type: "single", Options: []starterText{{"50 平方米以下", "Under 50 m²"}, {"50–100 平方米", "50–100 m²"}, {"100 平方米以上", "Over 100 m²"}}},
		yes(starterText{"家里有宠物", "Pets at home?"}),
		{Text: starterText{"钥匙怎么交", "How to get in (key)"}, Type: "text"},
		{Text: starterText{"重点打扫的地方", "What to clean first"}, Type: "text"},
	}}},
	"repair": {{Subject: "person", Ask: true, Questions: []sampleQuestion{
		{Text: starterText{"设备品牌和型号", "Make and model"}, Type: "text"},
		{Text: starterText{"什么问题", "What is wrong"}, Type: "text"},
	}}},
	// classes (§5.11): filled in at the first class, not asked when booking a seat
	"fitness": {{Subject: "person", Ask: false, Questions: []sampleQuestion{
		yes(starterText{"有伤病（腰、膝、肩）", "An injury (back, knees, shoulders)?"}),
		yes(starterText{"是否怀孕", "Are you pregnant?"}),
		{Text: starterText{"练习目标", "What you train for"}, Type: "single", Options: []starterText{{"放松", "Relax"}, {"减脂", "Lose fat"}, {"力量", "Strength"}, {"柔韧", "Flexibility"}}},
	}}},
	"tutor": {{Subject: "person", Ask: false, Questions: []sampleQuestion{
		{Text: starterText{"年级", "Grade"}, Type: "text"},
		{Text: starterText{"家长姓名和电话", "Parent's name and phone"}, Type: "text"},
		{Text: starterText{"要加强的地方", "What to work on"}, Type: "text"},
	}}},
}

// carForm is the questions a store starts with when it turns cards for cars on.
var carForm = sampleForm{Subject: "car", Ask: true, Questions: []sampleQuestion{
	{Text: starterText{"车牌", "Plate"}, Type: "text", Required: true},
	{Text: starterText{"车型", "Model"}, Type: "text"},
	{Text: starterText{"颜色", "Colour"}, Type: "text"},
}}

func (f sampleForm) form() ProfileForm {
	out := ProfileForm{Subject: f.Subject, Consent: f.Consent.Zh, Ask: f.Ask, Questions: []FormQuestion{}}
	for i, q := range f.Questions {
		fq := FormQuestion{ID: fmt.Sprintf("q%d", i+1), Text: q.Text.Zh, TextEn: q.Text.En, Type: q.Type, Alert: q.Alert,
			Expiry: q.Expiry, Required: q.Required, Options: []FormOption{}}
		for j, o := range q.Options {
			fq.Options = append(fq.Options, FormOption{Text: o.Zh, TextEn: o.En, Alert: slices.Contains(q.AlertOpt, j)})
		}
		out.Questions = append(out.Questions, fq)
	}
	return out
}

// sampleFormOf is the industry's first questions about a subject, or none.
func sampleFormOf(businessType, subject string) *ProfileForm {
	for _, f := range industryForms[businessType] {
		if f.Subject == subject {
			x := f.form()
			return &x
		}
	}
	if subject == "car" {
		x := carForm.form()
		return &x
	}
	return nil
}

// seedForms gives a new service store its industry's questions.
func seedForms(ctx context.Context, tx pgx.Tx, branchID int64, businessType string) error {
	for _, f := range industryForms[businessType] {
		pf := f.form()
		raw, _ := json.Marshal(pf.Questions)
		if _, err := tx.Exec(ctx, `INSERT INTO profile_forms (branch_id, subject, version, questions, consent, ask)
			VALUES ($1,$2,1,$3,$4,$5) ON CONFLICT DO NOTHING`, branchID, pf.Subject, raw, pf.Consent, pf.Ask); err != nil {
			return err
		}
	}
	return nil
}

// loadForms reads a store's latest forms by subject (only the saved ones).
func loadForms(ctx context.Context, q Querier, branchID int64) (map[string]*ProfileForm, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (subject) subject, version, questions, consent, ask FROM profile_forms
		WHERE branch_id=$1 ORDER BY subject, version DESC`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*ProfileForm{}
	for rows.Next() {
		f := &ProfileForm{}
		var raw []byte
		if err := rows.Scan(&f.Subject, &f.Version, &raw, &f.Consent, &f.Ask); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &f.Questions)
		if f.Questions == nil {
			f.Questions = []FormQuestion{}
		}
		f.On = len(f.Questions) > 0
		out[f.Subject] = f
	}
	return out, rows.Err()
}

func formVersion(ctx context.Context, q Querier, branchID int64, subject string, version int) (*ProfileForm, error) {
	f := &ProfileForm{Subject: subject, Version: version}
	var raw []byte
	err := q.QueryRow(ctx, `SELECT questions, consent, ask FROM profile_forms WHERE branch_id=$1 AND subject=$2 AND version=$3`,
		branchID, subject, version).Scan(&raw, &f.Consent, &f.Ask)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &f.Questions)
	f.On = len(f.Questions) > 0
	return f, nil
}

// ProfileForms lists a store's three forms: the saved ones, and the
// industry's questions (version 0, not on) for a subject never saved.
func (a *App) ProfileForms(ctx context.Context, branchID int64) ([]ProfileForm, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	saved, err := loadForms(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []ProfileForm{}
	for _, s := range profileSubjects {
		if f := saved[s]; f != nil {
			// a form turned off keeps no questions: the industry's are offered again
			if !f.On {
				if x := sampleFormOf(b.BusinessType, s); x != nil {
					f.Questions = x.Questions
				}
			}
			out = append(out, *f)
			continue
		}
		f := ProfileForm{Subject: s, Questions: []FormQuestion{}, Ask: true}
		if x := sampleFormOf(b.BusinessType, s); x != nil {
			f = *x
		}
		f.On, f.Version = false, 0
		out = append(out, f)
	}
	return out, nil
}

// ProfileFormInput saves a form: On false stops it (the saved version keeps
// no questions; the editor offers the industry's again).
type ProfileFormInput struct {
	Questions []FormQuestion `json:"questions"`
	Consent   string         `json:"consent"`
	Ask       bool           `json:"ask"`
	On        bool           `json:"on"`
}

func cleanForm(in *ProfileFormInput) error {
	in.Consent = strings.TrimSpace(in.Consent)
	if len([]rune(in.Consent)) > 1000 {
		return ErrValidation("the consent text is at most 1,000 characters")
	}
	if len(in.Questions) > 30 {
		return ErrValidation("at most 30 questions")
	}
	ids := map[string]bool{}
	for i := range in.Questions {
		q := &in.Questions[i]
		q.Text, q.TextEn = strings.TrimSpace(q.Text), strings.TrimSpace(q.TextEn)
		if q.ID == "" {
			q.ID = fmt.Sprintf("q%d", time.Now().UnixNano()%1e9+int64(i))
		}
		switch {
		case q.Text == "" || len([]rune(q.Text)) > 100 || len(q.TextEn) > 200:
			return ErrValidation("a question is 1 to 100 characters")
		case !slices.Contains(formTypes, q.Type):
			return ErrValidation("a question is text, single, multi, date or bool")
		case len(q.ID) > 20 || ids[q.ID]:
			return ErrValidation("questions need their own ids")
		}
		ids[q.ID] = true
		if q.Type == "single" || q.Type == "multi" {
			if len(q.Options) < 2 || len(q.Options) > 12 {
				return ErrValidation("a choice has 2 to 12 options")
			}
			for j := range q.Options {
				o := &q.Options[j]
				o.Text, o.TextEn = strings.TrimSpace(o.Text), strings.TrimSpace(o.TextEn)
				if o.Text == "" || len([]rune(o.Text)) > 40 || len(o.TextEn) > 80 {
					return ErrValidation("an option is 1 to 40 characters")
				}
			}
		} else {
			q.Options = []FormOption{}
		}
		if q.Type != "date" {
			q.Expiry = false
		}
		if q.Type != "bool" && q.Type != "text" {
			q.Alert = false
		}
	}
	return nil
}

// SaveProfileForm saves a new version of a store's form; cards keep the
// version they were answered to.
func (a *App) SaveProfileForm(ctx context.Context, branchID int64, subject string, in ProfileFormInput, actor Actor) (*ProfileForm, error) {
	if !slices.Contains(profileSubjects, subject) {
		return nil, ErrValidation("a card is for a person, a pet or a car")
	}
	if err := cleanForm(&in); err != nil {
		return nil, err
	}
	qs := in.Questions
	if !in.On {
		qs = []FormQuestion{}
	}
	if qs == nil {
		qs = []FormQuestion{}
	}
	raw, _ := json.Marshal(qs)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO profile_forms (branch_id, subject, version, questions, consent, ask, created_by)
			VALUES ($1, $2, COALESCE((SELECT max(version) FROM profile_forms WHERE branch_id=$1 AND subject=$2), 0) + 1, $3, $4, $5, $6)`,
			branchID, subject, raw, in.Consent, in.Ask, by); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "profile.form", map[string]any{"subject": subject, "questions": len(qs)})
	})
	if err != nil {
		return nil, err
	}
	forms, err := loadForms(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	return forms[subject], nil
}

// ---- cards ----

// ProfileCard is a card with its answers.
type ProfileCard struct {
	ID      int64          `json:"id"`
	Subject string         `json:"subject"`
	Name    string         `json:"name"`
	Answers map[string]any `json:"answers"`
	Alerts  []string       `json:"alerts"`
	// ExpiresOn: the first answer that runs out; Expired: it has.
	ExpiresOn *string    `json:"expires_on"`
	Expired   bool       `json:"expired"`
	ConsentAt *time.Time `json:"consent_at"`
	FilledBy  string     `json:"filled_by"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Form is the questions the card was answered to.
	Form *ProfileForm `json:"form,omitempty"`
	// Store, for the guest's own list.
	StoreName string `json:"store_name,omitempty"`
	StoreSlug string `json:"store_slug,omitempty"`
	phone     string
	branchID  int64
	version   int
}

const cardCols = `c.id, c.subject, c.name, c.sealed, to_char(c.expires_on, 'YYYY-MM-DD'), c.consent_at, c.filled_by,
	c.updated_at, c.phone, c.branch_id, c.form_version`

// cardSealed is what a card keeps sealed with the form key: the answers,
// and what needs care in them ("孕期", an allergy).
type cardSealed struct {
	Answers map[string]any `json:"answers"`
	Alerts  []string       `json:"alerts"`
}

func cardWhat(id int64) string { return msgWhat("profile_cards", id) }

func (a *App) sealCard(ctx context.Context, id int64, c cardSealed) ([]byte, error) {
	raw, _ := json.Marshal(c)
	return a.seal(ctx, "form", cardWhat(id), raw)
}

// openCard opens what a card keeps sealed: empty when there is nothing, or
// it does not open.
func (a *App) openCard(ctx context.Context, id int64, sealed []byte) cardSealed {
	var c cardSealed
	if len(sealed) > 0 {
		_ = json.Unmarshal([]byte(a.openedOr(ctx, cardWhat(id), sealed)), &c)
	}
	if c.Answers == nil {
		c.Answers = map[string]any{}
	}
	if c.Alerts == nil {
		c.Alerts = []string{}
	}
	return c
}

func (a *App) scanCard(ctx context.Context, r pgx.Row, extra ...any) (*ProfileCard, error) {
	c := &ProfileCard{}
	var sealed []byte
	dest := append([]any{&c.ID, &c.Subject, &c.Name, &sealed, &c.ExpiresOn, &c.ConsentAt, &c.FilledBy, &c.UpdatedAt,
		&c.phone, &c.branchID, &c.version}, extra...)
	if err := r.Scan(dest...); err != nil {
		return nil, err
	}
	kept := a.openCard(ctx, c.ID, sealed)
	c.Answers, c.Alerts = kept.Answers, kept.Alerts
	return c, nil
}

func (c *ProfileCard) expiredOn(day string) bool {
	return c.ExpiresOn != nil && *c.ExpiresOn < day
}

// withForms adds each card's questions and whether it ran out (today in the store).
func (a *App) withForms(ctx context.Context, q Querier, cards []*ProfileCard) error {
	seen := map[string]*ProfileForm{}
	for _, c := range cards {
		key := fmt.Sprintf("%d/%s/%d", c.branchID, c.Subject, c.version)
		f, ok := seen[key]
		if !ok {
			var err error
			if f, err = formVersion(ctx, q, c.branchID, c.Subject, c.version); err != nil && !isNoRows(err) {
				return err
			}
			seen[key] = f
		}
		c.Form = f
		if b, err := readBranch(ctx, q, c.branchID); err == nil {
			c.Expired = c.expiredOn(time.Now().In(b.location()).Format("2006-01-02"))
		}
	}
	return nil
}

// CardInput is a card as filled in.
type CardInput struct {
	Subject string         `json:"subject"`
	Name    string         `json:"name"`
	Answers map[string]any `json:"answers"`
	Consent bool           `json:"consent"`
}

var errCardForm = Err(http.StatusConflict, "CARD_FORM_OFF", "the store does not use these cards")

// cleanAnswers checks answers against a form and works out what needs care
// and when an answer runs out.
func cleanAnswers(f *ProfileForm, in map[string]any, lang string) (map[string]any, []string, *string, error) {
	out := map[string]any{}
	alerts := []string{}
	var expires *string
	text := func(q FormQuestion) string {
		if lang != "zh" && lang != "zh-Hant" && q.TextEn != "" {
			return q.TextEn
		}
		return q.Text
	}
	for _, q := range f.Questions {
		v, ok := in[q.ID]
		// empty by the kind of question: No is an answer to a yes-or-no
		// question, spaces are not an answer to a text (review 5b80f72 B14-5)
		empty := !ok || v == nil
		switch x := v.(type) {
		case string:
			empty = strings.TrimSpace(x) == ""
		case bool:
			empty = !x && q.Type != "bool"
		case []any:
			empty = len(x) == 0
		}
		if empty {
			if q.Required {
				return nil, nil, nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "answer every question that must be answered",
					map[string]string{"question": q.ID})
			}
			if q.Type == "bool" && ok {
				out[q.ID] = false
			}
			continue
		}
		bad := ErrD(http.StatusUnprocessableEntity, "VALIDATION", "an answer does not fit its question", map[string]string{"question": q.ID})
		optionOf := func(s string) *FormOption {
			for i := range q.Options {
				if q.Options[i].Text == s {
					return &q.Options[i]
				}
			}
			return nil
		}
		switch q.Type {
		case "text":
			s, ok := v.(string)
			s = strings.TrimSpace(s)
			if !ok || len([]rune(s)) > 200 {
				return nil, nil, nil, bad
			}
			out[q.ID] = s
			if q.Alert && s != "" {
				alerts = append(alerts, text(q)+": "+s)
			}
		case "bool":
			b, ok := v.(bool)
			if !ok {
				return nil, nil, nil, bad
			}
			out[q.ID] = b
			if q.Alert && b {
				alerts = append(alerts, text(q))
			}
		case "single":
			s, ok := v.(string)
			o := optionOf(s)
			if !ok || o == nil {
				return nil, nil, nil, bad
			}
			out[q.ID] = s
			if o.Alert {
				alerts = append(alerts, text(q)+": "+s)
			}
		case "multi":
			arr, ok := v.([]any)
			if !ok {
				return nil, nil, nil, bad
			}
			picked := []string{}
			for _, x := range arr {
				s, ok := x.(string)
				o := optionOf(s)
				if !ok || o == nil || slices.Contains(picked, s) {
					return nil, nil, nil, bad
				}
				picked = append(picked, s)
				if o.Alert {
					alerts = append(alerts, text(q)+": "+s)
				}
			}
			out[q.ID] = picked
		case "date":
			s, ok := v.(string)
			if _, err := time.Parse("2006-01-02", s); !ok || err != nil {
				return nil, nil, nil, bad
			}
			out[q.ID] = s
			if q.Expiry && (expires == nil || s < *expires) {
				d := s
				expires = &d
			}
		}
	}
	return out, alerts, expires, nil
}

// saveCard writes a card for a phone at a store (new when id is 0).
func (a *App) saveCard(ctx context.Context, tx pgx.Tx, branchID int64, phone string, id int64, in CardInput, by string) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 30 {
		return 0, ErrValidation("a card has a name of up to 30 characters")
	}
	if !slices.Contains(profileSubjects, in.Subject) {
		return 0, ErrValidation("a card is for a person, a pet or a car")
	}
	forms, err := loadForms(ctx, tx, branchID)
	if err != nil {
		return 0, err
	}
	f := forms[in.Subject]
	if f == nil || !f.On {
		return 0, errCardForm
	}
	answers, alerts, expires, err := cleanAnswers(f, in.Answers, "zh")
	if err != nil {
		return 0, err
	}
	if f.Consent != "" && !in.Consent && by == "customer" && len(in.Answers) > 0 {
		return 0, Err(http.StatusUnprocessableEntity, "CONSENT_NEEDED", "tick that you agree first")
	}
	var consent *time.Time
	if in.Consent {
		now := time.Now()
		consent = &now
	}
	isNew := id == 0
	if isNew {
		if id, err = nextID(ctx, tx, "profile_cards"); err != nil {
			return 0, err
		}
	}
	// the answers and what needs care in them, sealed (docs/SECURITY_DESIGN.md §6.2.3)
	sealed, err := a.sealCard(ctx, id, cardSealed{Answers: answers, Alerts: alerts})
	if err != nil {
		return 0, err
	}
	if isNew {
		_, err = tx.Exec(ctx, `INSERT INTO profile_cards (id, branch_id, phone, subject, name, form_version, sealed, expires_on,
			consent_at, filled_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9,$10)`,
			id, branchID, phone, in.Subject, in.Name, f.Version, sealed, expires, consent, by)
		return id, err
	}
	tag, err := tx.Exec(ctx, `UPDATE profile_cards SET name=$4, form_version=$5, sealed=$6, expires_on=$7::date,
		consent_at=COALESCE($8, consent_at), filled_by=$9, updated_at=now() WHERE id=$1 AND branch_id=$2 AND phone=$3 AND subject=$10`,
		id, branchID, phone, in.Name, f.Version, sealed, expires, consent, by, in.Subject)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// ---- cards at booking ----

var errCardExpired = Err(http.StatusConflict, "CARD_EXPIRED", "an answer on the card has run out (a vaccine); please update it or ask the store")

// linkBookingCards puts the cards a booking named on its lines (a new card
// with only a name when asked), and the guest's own card about themselves
// on their lines. A card that ran out before the day is refused when the
// store says so.
func linkBookingCards(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, phone string, start time.Time, lines []svcLine, ids []int64) error {
	if phone == "" {
		return nil
	}
	forms, err := loadForms(ctx, tx, b.ID)
	if err != nil {
		return err
	}
	day := start.In(b.location()).Format("2006-01-02")
	other := ""
	for _, s := range []string{"pet", "car"} {
		if f := forms[s]; f != nil && f.On && other == "" {
			other = s
		}
	}
	made := map[string]int64{}
	for i, l := range lines {
		if l.kind != ItemService || l.plan == nil {
			continue
		}
		in := l.plan.in
		var card int64
		switch {
		case in.CardID != 0:
			var expires *string
			err := tx.QueryRow(ctx, `SELECT to_char(expires_on, 'YYYY-MM-DD') FROM profile_cards WHERE id=$1 AND branch_id=$2 AND phone=$3`,
				in.CardID, b.ID, phone).Scan(&expires)
			if isNoRows(err) {
				return ErrValidation("that card is not yours")
			}
			if err != nil {
				return err
			}
			if expires != nil && *expires < day && b.booking().ExpiredCard == "block" {
				return errCardExpired
			}
			card = in.CardID
		case in.CardName != "" && other != "":
			if id, ok := made[in.CardName]; ok {
				card = id
				break
			}
			if err := tx.QueryRow(ctx, `INSERT INTO profile_cards (branch_id, phone, subject, name, form_version, filled_by)
				VALUES ($1,$2,$3,$4,$5,'customer') RETURNING id`, b.ID, phone, other, in.CardName, forms[other].Version).Scan(&card); err != nil {
				return err
			}
			made[in.CardName] = card
		case in.Guest <= 1 && forms["person"] != nil && forms["person"].On:
			err := tx.QueryRow(ctx, `SELECT id FROM profile_cards WHERE branch_id=$1 AND phone=$2 AND subject='person'
				ORDER BY updated_at DESC LIMIT 1`, b.ID, phone).Scan(&card)
			if err != nil && !isNoRows(err) {
				return err
			}
		}
		if card != 0 {
			if _, err := tx.Exec(ctx, `UPDATE order_items SET card_id=$2 WHERE id=$1`, ids[i], card); err != nil {
				return err
			}
		}
	}
	return nil
}

// expiredCards names the cards of lines that ran out before the day, for
// the estimate's warning.
func expiredCards(ctx context.Context, q Querier, b *Branch, phone string, start time.Time, lines []ServiceLineInput) ([]string, error) {
	ids := []int64{}
	for _, l := range lines {
		if l.CardID != 0 {
			ids = append(ids, l.CardID)
		}
	}
	if len(ids) == 0 || phone == "" {
		return []string{}, nil
	}
	rows, err := q.Query(ctx, `SELECT name FROM profile_cards WHERE id = ANY($1) AND branch_id=$2 AND phone=$3
		AND expires_on < $4::date ORDER BY id`, ids, b.ID, phone, start.In(b.location()).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ---- the guest's side ----

// StoreCards is what a guest booking at a store needs about cards: the
// store's forms that are on, and the guest's cards there.
type StoreCards struct {
	Forms []ProfileForm  `json:"forms"`
	Cards []*ProfileCard `json:"cards"`
}

// MyStoreCards lists a customer's cards at a store and its forms.
func (a *App) MyStoreCards(ctx context.Context, slug string, customerID int64) (*StoreCards, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	phone, err := customerPhone(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	return a.storeCards(ctx, b.ID, phone)
}

func (a *App) storeCards(ctx context.Context, branchID int64, phone string) (*StoreCards, error) {
	forms, err := loadForms(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &StoreCards{Forms: []ProfileForm{}, Cards: []*ProfileCard{}}
	for _, s := range profileSubjects {
		if f := forms[s]; f != nil && f.On {
			out.Forms = append(out.Forms, *f)
		}
	}
	if phone == "" {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT `+cardCols+` FROM profile_cards c WHERE c.branch_id=$1 AND c.phone=$2 ORDER BY c.subject, c.id`,
		branchID, phone)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		c, err := a.scanCard(ctx, rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out.Cards = append(out.Cards, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, a.withForms(ctx, a.DB, out.Cards)
}

func customerPhone(ctx context.Context, q Querier, customerID int64) (string, error) {
	var phone string
	err := q.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&phone)
	if isNoRows(err) {
		return "", Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in")
	}
	return phone, err
}

// MyCards lists all of a customer's cards, at every store ("我的资料卡").
func (a *App) MyCards(ctx context.Context, customerID int64) ([]*ProfileCard, error) {
	phone, err := customerPhone(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+cardCols+`, b.name, b.slug FROM profile_cards c JOIN branches b ON b.id = c.branch_id
		WHERE c.phone=$1 ORDER BY c.updated_at DESC, c.id DESC`, phone)
	if err != nil {
		return nil, err
	}
	out := []*ProfileCard{}
	for rows.Next() {
		var store, slug string
		c, err := a.scanCard(ctx, rows, &store, &slug)
		if err != nil {
			rows.Close()
			return nil, err
		}
		c.StoreName, c.StoreSlug = store, slug
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, a.withForms(ctx, a.DB, out)
}

// SaveMyCard is a guest filling in (or changing) their card at a store; a
// service line of theirs (from the order page) is put on it.
func (a *App) SaveMyCard(ctx context.Context, slug string, customerID, cardID int64, in CardInput, orderID, lineID int64) (int64, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	phone, err := customerPhone(ctx, a.DB, customerID)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id, err = a.saveCard(ctx, tx, b.ID, phone, cardID, in, "customer"); err != nil {
			return err
		}
		if orderID != 0 {
			return putCardOn(ctx, tx, b.ID, phone, orderID, lineID, id, in.Subject)
		}
		return nil
	})
	return id, err
}

// putCardOn puts a card on an order's line (or, for a card about the guest
// themselves, on all of the first guest's lines that have none).
func putCardOn(ctx context.Context, tx pgx.Tx, branchID int64, phone string, orderID, lineID, cardID int64, subject string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id=$1 AND branch_id=$2 AND kind='service'
		AND ($3 = '' OR customer_phone=$3))`, orderID, branchID, phone).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if lineID != 0 {
		_, err := tx.Exec(ctx, `UPDATE order_items SET card_id=$3 WHERE id=$2 AND order_id=$1 AND line_kind='service'`, orderID, lineID, cardID)
		return err
	}
	if subject == "person" {
		_, err := tx.Exec(ctx, `UPDATE order_items SET card_id=$2 WHERE order_id=$1 AND line_kind='service' AND guest_no=1
			AND card_id IS NULL`, orderID, cardID)
		return err
	}
	return nil
}

// DeleteMyCard deletes a guest's card (the store no longer has it).
func (a *App) DeleteMyCard(ctx context.Context, customerID, cardID int64) error {
	phone, err := customerPhone(ctx, a.DB, customerID)
	if err != nil {
		return err
	}
	tag, err := a.DB.Exec(ctx, `DELETE FROM profile_cards WHERE id=$1 AND phone=$2`, cardID, phone)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// OrderCards is the cards of a service order's lines, and what the store
// would like filled in: for the order page (the guest's, by its link) and
// the store's order panel.
type OrderCards struct {
	Forms []ProfileForm   `json:"forms"`
	Lines []OrderCardLine `json:"lines"`
	// Cards are the guest's cards at the store, to pick from.
	Cards []*ProfileCard `json:"cards"`
	Slug  string         `json:"slug"`
}

// OrderCardLine is one service line and its card.
type OrderCardLine struct {
	LineID  int64  `json:"line_id"`
	Name    string `json:"name"`
	Guest   int    `json:"guest"`
	CardID  *int64 `json:"card_id"`
	Subject string `json:"subject"`
}

func (a *App) orderCards(ctx context.Context, orderID int64, all bool) (*OrderCards, error) {
	var branchID int64
	var phone, slug string
	err := a.DB.QueryRow(ctx, `SELECT o.branch_id, o.customer_phone, b.slug FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id=$1 AND o.kind='service'`, orderID).Scan(&branchID, &phone, &slug)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sc, err := a.storeCards(ctx, branchID, phone)
	if err != nil {
		return nil, err
	}
	out := &OrderCards{Forms: sc.Forms, Cards: sc.Cards, Lines: []OrderCardLine{}, Slug: slug}
	other := ""
	for _, f := range sc.Forms {
		if f.Subject != "person" && other == "" {
			other = f.Subject
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT i.id, i.name, i.guest_no, i.card_id, COALESCE(c.subject, '') FROM order_items i
		LEFT JOIN profile_cards c ON c.id = i.card_id
		WHERE i.order_id=$1 AND i.line_kind='service' AND i.prep_status <> 'cancelled' AND i.extends_id IS NULL ORDER BY i.id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l OrderCardLine
		if err := rows.Scan(&l.LineID, &l.Name, &l.Guest, &l.CardID, &l.Subject); err != nil {
			return nil, err
		}
		if l.Subject == "" {
			l.Subject = other
			if other == "" {
				l.Subject = "person"
			}
		}
		out.Lines = append(out.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !all {
		on := map[int64]bool{}
		for _, l := range out.Lines {
			if l.CardID != nil {
				on[*l.CardID] = true
			}
		}
		out.Cards = slices.DeleteFunc(out.Cards, func(c *ProfileCard) bool { return !on[c.ID] })
	}
	return out, nil
}

// OrderCardsByToken is the order page's cards: those on its lines, or all
// the guest's cards at the store when the page is open signed in with the
// order's phone number (signedPhone). A link is passed on and seen by
// others: the order's link alone read every card the number ever filled in
// at the store, the answers of a health form among them (review 5b80f72
// B14-16).
func (a *App) OrderCardsByToken(ctx context.Context, token, signedPhone string) (*OrderCards, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	return a.orderCards(ctx, o.ID, signedPhone != "" && signedPhone == o.CustomerPhone)
}

// SaveOrderCardByToken fills in a card from the order page and puts it on
// the line. A card already there is one of the order's own, unless the page
// is open signed in with the order's number (as OrderCardsByToken).
func (a *App) SaveOrderCardByToken(ctx context.Context, token, signedPhone string, cardID, lineID int64, in CardInput) (int64, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return 0, err
	}
	if o.Kind != KindService || o.CustomerPhone == "" {
		return 0, ErrNotFound
	}
	own := signedPhone != "" && signedPhone == o.CustomerPhone
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if cardID != 0 && !own {
			var onOrder bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items WHERE order_id=$1 AND card_id=$2)`,
				o.ID, cardID).Scan(&onOrder); err != nil {
				return err
			}
			if !onOrder {
				return ErrNotFound
			}
		}
		if cardID != 0 && in.Name == "" {
			// only putting an existing card on the line
			var subject string
			if err := tx.QueryRow(ctx, `SELECT subject FROM profile_cards WHERE id=$1 AND branch_id=$2 AND phone=$3`,
				cardID, o.BranchID, o.CustomerPhone).Scan(&subject); err != nil {
				if isNoRows(err) {
					return ErrNotFound
				}
				return err
			}
			id = cardID
			return putCardOn(ctx, tx, o.BranchID, o.CustomerPhone, o.ID, lineID, id, subject)
		}
		if id, err = a.saveCard(ctx, tx, o.BranchID, o.CustomerPhone, cardID, in, "customer"); err != nil {
			return err
		}
		if err := putCardOn(ctx, tx, o.BranchID, o.CustomerPhone, o.ID, lineID, id, in.Subject); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	return id, err
}

// ---- the store's side ----

// StaffOrderCards is the order panel's cards.
func (a *App) StaffOrderCards(ctx context.Context, orderID int64) (*OrderCards, error) {
	return a.orderCards(ctx, orderID, true)
}

// StaffSaveCard is staff filling in a card for a guest (on the iPad), put
// on a line of an order when one is named.
func (a *App) StaffSaveCard(ctx context.Context, branchID int64, phone string, cardID int64, in CardInput, orderID, lineID int64, actor Actor) (int64, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if orderID != 0 {
			if err := tx.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1 AND branch_id=$2 AND kind='service'`,
				orderID, branchID).Scan(&phone); err != nil {
				if isNoRows(err) {
					return ErrNotFound
				}
				return err
			}
		}
		if phone == "" {
			return ErrValidation("a card belongs to a guest's phone number")
		}
		var err error
		if id, err = a.saveCard(ctx, tx, branchID, phone, cardID, in, "staff"); err != nil {
			return err
		}
		if orderID != 0 {
			if err := putCardOn(ctx, tx, branchID, "", orderID, lineID, id, in.Subject); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "profile.card", map[string]any{"card": id}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
	return id, err
}

// MemberCards lists a guest's cards at a store (the member page).
func (a *App) MemberCards(ctx context.Context, branchID int64, phone string) (*StoreCards, error) {
	return a.storeCards(ctx, branchID, phone)
}

// StaffDeleteCard deletes a card at the guest's request.
func (a *App) StaffDeleteCard(ctx context.Context, branchID, cardID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM profile_cards WHERE id=$1 AND branch_id=$2`, cardID, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, actor, "profile.card_deleted", map[string]any{"card": cardID})
	})
}
