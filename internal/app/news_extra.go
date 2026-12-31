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
	"golang.org/x/sync/singleflight"
)

// The rest of the second batch (docs/NEWS_DESIGN.md §13): complaints
// (§4.6, §6.9), "查看翻译" and the Traditional Chinese (§5.8), the AI's
// first draft (§4.5), and the lists of a country, a section, a city and a
// topic (§7.1).

// ---- complaints ----

var newsComplaintReasons = []string{"copyright", "privacy", "false", "other"}

const (
	// newsComplaintsPerHour from one address (§10)
	newsComplaintsPerHour = 5
	// newsComplaintDays: working days to answer a complaint in (§4.6)
	newsComplaintDays = 2
)

// NewsComplaintIn is a complaint as a reader sends it; Website is a field
// people do not see: a robot fills it in.
type NewsComplaintIn struct {
	Reason  string `json:"reason"`
	Body    string `json:"body"`
	Email   string `json:"email"`
	Website string `json:"website"`
}

var errNewsComplaintLimit = Err(http.StatusTooManyRequests, "COMPLAINT_LIMIT", "too many complaints from here: try again in an hour")

// AddNewsComplaint keeps a complaint about a news; anyone may send one,
// signed in or not, with an e-mail to be answered at (§4.6).
func (a *App) AddNewsComplaint(ctx context.Context, articleID, customerID int64, ip string, in NewsComplaintIn) (int64, error) {
	in.Body, in.Email = strings.TrimSpace(in.Body), strings.TrimSpace(in.Email)
	switch {
	case !slices.Contains(newsComplaintReasons, in.Reason):
		return 0, ErrValidation("pick what the complaint is about")
	case in.Body == "" || runes(in.Body) > 2000:
		return 0, ErrValidation("say what is wrong, in at most 2000 characters")
	case runes(in.Email) > 200 || !validEmail(in.Email):
		return 0, ErrValidation("enter a valid email address")
	}
	if in.Website != "" {
		return 0, nil // a robot: told all went well, nothing kept
	}
	ipHash := a.derive("news-complaint", []byte(ip))
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('news_complaint:' || $1))`, ipHash); err != nil {
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM news_articles WHERE id=$1`, articleID).Scan(&status)
		if isNoRows(err) || (err == nil && status != "published") {
			return errNewsNotFound
		}
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM news_complaints WHERE ip_hash=$1 AND created_at > now() - interval '1 hour'`, ipHash).
			Scan(&n); err != nil {
			return err
		}
		if n >= newsComplaintsPerHour {
			return errNewsComplaintLimit
		}
		return tx.QueryRow(ctx, `INSERT INTO news_complaints (article_id, reason, body, email, customer_id, ip_hash) VALUES ($1,$2,$3,$4,nullif($5,0),$6)
			RETURNING id`, articleID, in.Reason, in.Body, in.Email, customerID, ipHash).Scan(&id)
	})
	return id, err
}

// NewsComplaint is a complaint as the desk handles it (§6.9).
type NewsComplaint struct {
	ID        int64      `json:"id"`
	ArticleID int64      `json:"article_id"`
	Title     string     `json:"title"`
	Article   string     `json:"article_status"`
	Reason    string     `json:"reason"`
	Body      string     `json:"body"`
	Email     string     `json:"email"`
	Customer  bool       `json:"signed_in"`
	Status    string     `json:"status"`
	Result    string     `json:"result"`
	HandledBy string     `json:"handled_by,omitempty"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	Overdue   bool       `json:"overdue"`
}

// workDaysSince counts the working days (Monday to Friday) since t.
func workDaysSince(t, now time.Time) int {
	n := 0
	for d := t.Add(24 * time.Hour); !d.After(now); d = d.Add(24 * time.Hour) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			n++
		}
	}
	return n
}

// NewsComplaints lists the complaints: the open ones first, the oldest of them first.
func (a *App) NewsComplaints(ctx context.Context, d NewsDesk, status string, page int) ([]NewsComplaint, int, error) {
	// the readers' emails and what they wrote are for the editors who may
	// review, who deal with them (§4.6, docs/SECURITY_REVIEW_NEW_MODULES.md R23)
	if !d.lead() {
		return nil, 0, errNewsLead
	}
	if status != "" && status != "open" && status != "done" {
		return nil, 0, ErrValidation("unknown status")
	}
	if page < 1 {
		page = 1
	}
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_complaints WHERE $1 = '' OR ($1 = 'open') = (status = 'open')`, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.article_id, n.title, n.status, c.reason, c.body, c.email, c.customer_id IS NOT NULL, c.status, c.result,
			coalesce(nullif(u.display_name, ''), u.username, ''), c.handled_at, c.created_at
		FROM news_complaints c JOIN news_articles n ON n.id = c.article_id LEFT JOIN users u ON u.id = c.handled_by
		WHERE $1 = '' OR ($1 = 'open') = (c.status = 'open')
		ORDER BY c.status = 'open' DESC, CASE WHEN c.status = 'open' THEN c.created_at END, c.created_at DESC LIMIT 50 OFFSET $2`, status, (page-1)*50)
	if err != nil {
		return nil, 0, err
	}
	now := time.Now()
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsComplaint, error) {
		var c NewsComplaint
		err := r.Scan(&c.ID, &c.ArticleID, &c.Title, &c.Article, &c.Reason, &c.Body, &c.Email, &c.Customer, &c.Status, &c.Result, &c.HandledBy,
			&c.HandledAt, &c.CreatedAt)
		c.Overdue = c.Status == "open" && workDaysSince(c.CreatedAt, now) >= newsComplaintDays
		return c, err
	})
	return list, total, err
}

// newsComplaintsOpen counts the open complaints and those late (§6.9).
func (a *App) newsComplaintsOpen(ctx context.Context) (int, int, error) {
	rows, err := a.DB.Query(ctx, `SELECT created_at FROM news_complaints WHERE status = 'open' LIMIT 1000`)
	if err != nil {
		return 0, 0, err
	}
	ats, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return 0, 0, err
	}
	late := 0
	for _, t := range ats {
		if workDaysSince(t, time.Now()) >= newsComplaintDays {
			late++
		}
	}
	return len(ats), late, nil
}

// NewsComplaintAction is what the desk does with a complaint: rejects it,
// corrects the news, or takes it down; Result is told to who complained.
type NewsComplaintAction struct {
	Action     string `json:"action"`
	Result     string `json:"result"`
	Correction string `json:"correction"`
}

// HandleNewsComplaint closes a complaint (§6.9). A copyright complaint that
// held is counted on the news's sources (§4.6).
func (a *App) HandleNewsComplaint(ctx context.Context, d NewsDesk, id int64, in NewsComplaintAction) error {
	defer a.newsChanged()
	if !d.lead() {
		return errNewsLead
	}
	in.Result, in.Correction = strings.TrimSpace(in.Result), oneLine(in.Correction)
	switch {
	case !slices.Contains([]string{"reject", "correct", "remove"}, in.Action):
		return ErrValidation("reject, correct or take down")
	case in.Result == "" || runes(in.Result) > 1000:
		return ErrValidation("write what was done, in at most 1000 characters")
	case in.Action == "correct" && (in.Correction == "" || runes(in.Correction) > 300):
		return ErrValidation("write the correction, in at most 300 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var articleID, customerID int64
		var status, reason, email string
		err := tx.QueryRow(ctx, `SELECT article_id, status, reason, email, coalesce(customer_id, 0) FROM news_complaints WHERE id=$1 FOR UPDATE`, id).
			Scan(&articleID, &status, &reason, &email, &customerID)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return Err(http.StatusConflict, "COMPLAINT_DONE", "this complaint was handled")
		}
		n, err := loadNews(ctx, tx, articleID, true)
		if err != nil {
			return err
		}
		done := map[string]string{"reject": "rejected", "correct": "corrected", "remove": "removed"}[in.Action]
		switch in.Action {
		case "correct":
			if n.Status != "published" {
				return errNewsState
			}
			if _, err := tx.Exec(ctx, `INSERT INTO news_corrections (article_id, note, by_user) VALUES ($1,$2,$3)`, articleID, in.Correction, d.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET modified_at=now(), updated_at=now() WHERE id=$1`, articleID); err != nil {
				return err
			}
		case "remove":
			if n.Status == "published" || n.Status == "scheduled" {
				if _, err := tx.Exec(ctx, `UPDATE news_articles SET status='removed', removed_at=now(), removed_reason=$2, removed_by=$3, pinned_until=NULL,
					updated_at=now() WHERE id=$1`, articleID, firstRunes("投诉成立："+in.Result, 200), d.UserID); err != nil {
					return err
				}
			}
			if reason == "copyright" {
				ids := []int64{}
				for _, s := range n.Sources {
					if s.SourceID != 0 {
						ids = append(ids, s.SourceID)
					}
				}
				if _, err := tx.Exec(ctx, `UPDATE news_sources SET complaints = complaints + 1 WHERE id = ANY($1)`, ids); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE news_complaints SET status=$2, result=$3, handled_by=$4, handled_at=now() WHERE id=$1`,
			id, done, in.Result, d.UserID); err != nil {
			return err
		}
		// who complained is told the result by email (§4.6, §6.9), and in
		// "我的消息" too when they were signed in (review 5b80f72 B26-7)
		title := firstRunes(n.Title, 60)
		head := map[string]string{"rejected": "没有成立", "corrected": "已更正", "removed": "已下架"}[done]
		headEn := map[string]string{"rejected": "was not upheld", "corrected": "led to a correction", "removed": "led to the news being taken down"}[done]
		body := fmt.Sprintf("你对新闻《%s》的投诉%s。\n\n处理结果：%s\n\nYour complaint about \"%s\" %s.\n\nWhat was done: %s\n",
			title, head, in.Result, title, headEn, in.Result)
		if email != "" {
			if err := enqueueMail(ctx, tx, email, "新闻投诉的处理结果 / The result of your complaint", body); err != nil {
				return err
			}
		}
		if customerID != 0 {
			if err := tell(ctx, tx, customerID, Message{Kind: "community", Title: "你的新闻投诉已处理", TitleEn: "Your complaint about a news was handled",
				Body: firstRunes(in.Result, 200), BodyEn: firstRunes(in.Result, 200), Link: fmt.Sprintf("/news/%d", articleID),
				Key: "nw.complaint", Args: map[string]string{"result": firstRunes(in.Result, 200)}}); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, d.actor(), "news.complaint", "news_complaint", id, map[string]any{"action": in.Action, "article": articleID})
	})
}

// ---- 查看翻译 (§5.8) ----

// NewsTranslation is a news in a reader's language, by machine.
type NewsTranslation struct {
	Lang   string      `json:"lang"`
	Title  string      `json:"title"`
	Dek    string      `json:"dek"`
	Body   []NewsBlock `json:"body"`
	Impact []string    `json:"impact"`
}

// newsCanTranslate says "查看翻译" is offered: a translator is set up and the
// reader's language is not the news's.
func (a *App) newsCanTranslate(newsLang, lang string) bool {
	return lang != "" && !sameReading(newsLang, lang) && a.translator() != nil
}

// TranslateNews translates a news when a reader asks (never by itself),
// and keeps the translation for the next reader.
func (a *App) TranslateNews(ctx context.Context, id int64, lang string) (*NewsTranslation, error) {
	if !IsLang(lang) {
		return nil, ErrValidation("unknown language")
	}
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if n.Status == "removed" {
		return nil, errNewsGone
	}
	if n.Status != "published" {
		return nil, errNewsNotFound
	}
	if sameReading(n.Lang, lang) {
		return nil, ErrValidation("the news is in this language")
	}
	if t, err := a.keptNewsTranslation(ctx, id, lang); t != nil || err != nil {
		return t, err
	}
	tr := a.translator()
	if tr == nil {
		return nil, Err(http.StatusServiceUnavailable, "TRANSLATE_OFF", "translation is not set up")
	}
	// readers who ask at once wait for one translation: only one goes to the
	// model for a news and a language (docs/SECURITY_REVIEW_NEW_MODULES.md R29)
	v, err, _ := newsTranslating.Do(fmt.Sprintf("%d/%s", id, lang), func() (any, error) {
		ctx := context.WithoutCancel(ctx) // the others wait on it too
		if t, err := a.keptNewsTranslation(ctx, id, lang); t != nil || err != nil {
			return t, err
		}
		return a.translateNewsNow(ctx, tr, n, lang)
	})
	if err != nil {
		return nil, err
	}
	return v.(*NewsTranslation), nil
}

var newsTranslating singleflight.Group

// keptNewsTranslation is the translation a reader asked for before, or nil.
func (a *App) keptNewsTranslation(ctx context.Context, id int64, lang string) (*NewsTranslation, error) {
	var kept []byte
	if err := a.DB.QueryRow(ctx, `SELECT tr->$2 FROM news_articles WHERE id=$1`, id, lang).Scan(&kept); err != nil {
		return nil, err
	}
	if len(kept) > 0 && string(kept) != "null" {
		var t NewsTranslation
		if json.Unmarshal(kept, &t) == nil && t.Title != "" {
			return &t, nil
		}
	}
	return nil, nil
}

// translateNewsNow asks the model for a news in lang, and keeps it.
func (a *App) translateNewsNow(ctx context.Context, tr Translator, n *newsRow, lang string) (*NewsTranslation, error) {
	id := n.ID
	// what to translate, in order: the title, the lead, the text, the lines
	texts := []string{n.Title, n.Dek}
	for _, b := range n.Body {
		switch b.T {
		case "p", "h", "quote":
			texts = append(texts, b.X)
		case "ul":
			texts = append(texts, b.Items...)
		case "img":
			texts = append(texts, b.X)
		case "table":
			// the caption and the head; the cells are names of stores and products
			texts = append(append(texts, b.X), b.Head...)
		case "bars":
			texts = append(texts, b.X)
			for _, r := range b.Rows {
				texts = append(texts, r[0])
			}
		}
	}
	texts = append(texts, n.Impact...)
	idx := []int{}
	ask := []string{}
	for i, t := range texts {
		if strings.TrimSpace(t) != "" {
			idx = append(idx, i)
			ask = append(ask, t)
		}
	}
	cctx, cancel := context.WithTimeout(withAIUse(ctx, AIUse{Feature: "translate_news", ActorKind: "system", RefKind: "news_article", RefID: id,
		Detail: n.Lang + "→" + lang}), 60*time.Second)
	defer cancel()
	got, err := tr.Translate(cctx, n.Lang, lang, ask)
	if err != nil || len(got) != len(ask) {
		return nil, Err(http.StatusBadGateway, "TRANSLATE_FAILED", "the translation did not come back: try again")
	}
	out := make([]string, len(texts))
	copy(out, texts)
	for i, j := range idx {
		out[j] = got[i]
	}
	t := &NewsTranslation{Lang: lang, Title: out[0], Dek: out[1], Body: []NewsBlock{}, Impact: []string{}}
	k := 2
	for _, b := range n.Body {
		switch b.T {
		case "p", "h", "quote":
			b.X = out[k]
			k++
		case "ul":
			items := make([]string, len(b.Items))
			for i := range b.Items {
				items[i] = out[k]
				k++
			}
			b.Items = items
		case "img":
			b.X = out[k]
			k++
		case "table":
			b.X = out[k]
			k++
			head := make([]string, len(b.Head))
			for i := range b.Head {
				head[i] = out[k]
				k++
			}
			b.Head = head
		case "bars":
			b.X = out[k]
			k++
			rows := make([][]string, len(b.Rows))
			for i, r := range b.Rows {
				rows[i] = []string{out[k], r[1]}
				k++
			}
			b.Rows = rows
		}
		t.Body = append(t.Body, b)
	}
	t.Impact = append(t.Impact, out[k:]...)
	b, _ := json.Marshal(t)
	// kept only if the words are still the ones it read: changed while the
	// model ran, the reader gets this one and the next asks again (review
	// 5b80f72 B26-11)
	if _, err := a.DB.Exec(ctx, `UPDATE news_articles SET tr = jsonb_set(tr, ARRAY[$2::text], $3::jsonb) WHERE id=$1 AND updated_at=$4`,
		id, lang, b, n.UpdatedAt); err != nil {
		return nil, err
	}
	return t, nil
}

// newsHant writes a news's words in Traditional Chinese (§5.8): a reader of
// Traditional Chinese reads it so, and its page is listed in it.
func newsHant(s string) string {
	if s == "" {
		return s
	}
	if t := convertChinese(s, "zh-Hant"); t != "" {
		return t
	}
	return s
}

func (v *NewsView) toHant() {
	v.Title, v.Dek = newsHant(v.Title), newsHant(v.Dek)
	for i := range v.Body {
		b := &v.Body[i]
		b.X, b.By, b.Credit = newsHant(b.X), newsHant(b.By), newsHant(b.Credit)
		for j := range b.Items {
			b.Items[j] = newsHant(b.Items[j])
		}
		// a table's head and cells, a bar's name, too (review 5b80f72 B26-12);
		// new slices: the rows are the news's own
		if len(b.Head) > 0 {
			head := make([]string, len(b.Head))
			for j, h := range b.Head {
				head[j] = newsHant(h)
			}
			b.Head = head
		}
		if len(b.Rows) > 0 {
			rows := make([][]string, len(b.Rows))
			for j, r := range b.Rows {
				row := make([]string, len(r))
				for k, c := range r {
					if b.T == "bars" && k > 0 {
						row[k] = c
					} else {
						row[k] = newsHant(c)
					}
				}
				rows[j] = row
			}
			b.Rows = rows
		}
	}
	for i := range v.Sources {
		v.Sources[i].Name, v.Sources[i].Title = newsHant(v.Sources[i].Name), newsHant(v.Sources[i].Title)
	}
	for i := range v.Impact {
		v.Impact[i] = newsHant(v.Impact[i])
	}
	for i := range v.Corrections {
		v.Corrections[i].Note = newsHant(v.Corrections[i].Note)
	}
	if v.Cover != nil {
		c := *v.Cover
		c.Credit = newsHant(c.Credit)
		v.Cover = &c
	}
	v.City = newsHant(v.City)
	for i := range v.Related {
		v.Related[i].toHant()
	}
}

func (c *NewsCard) toHant() {
	c.Title, c.Dek, c.City = newsHant(c.Title), newsHant(c.Dek), newsHant(c.City)
}

// ---- the AI's first draft (§4.5) ----

// NewsDraftIn is what the model drafts from: the editor's notes and the
// sources' titles, the kind of news.
type NewsDraftIn struct {
	Kind    string          `json:"kind"`
	Refs    string          `json:"refs"`
	Sources []NewsSourceRef `json:"sources"`
	// Part asks for one piece only (docs/NEWS_DESK_DESIGN.md §8): titles,
	// dek, impact, or shorter (Text, one paragraph, said in fewer words);
	// empty is the whole draft. Text is what the editor wrote so far.
	Part string `json:"part"`
	Text string `json:"text"`
}

// NewsDraft is the model's first draft: titles to pick from, a lead, the
// text, what it means for the reader, and the facts the editor checks.
type NewsDraft struct {
	Titles []string    `json:"titles"`
	Dek    string      `json:"dek"`
	Body   []NewsBlock `json:"body"`
	Impact []string    `json:"impact"`
	Facts  []NewsFact  `json:"facts"`
	// Style: the model's style check (docs/NEWS_DESK_DESIGN.md §6.3), when
	// the platform turned it on
	Style []NewsAIStyle `json:"style,omitempty"`
}

// NewsAIStyle is a place the model says reads wrong: Text as written in
// the editor's text, Fix what to write instead, Why in a few words.
type NewsAIStyle struct {
	Text string `json:"text"`
	Fix  string `json:"fix"`
	Why  string `json:"why"`
}

const newsDraftPrompt = `You draft news for 河马新闻, a Chinese-language local news service for overseas Chinese, from the material the editor gives you.
Rules:
- Write in simplified Chinese, plainly, in your own words: never copy 20 characters in a row from the material. Quote at most two short sentences, in quotation marks, saying who said them.
- Use only the facts in the material. Do not add numbers, dates, names, places or reasons that are not there. When the material is unclear, say less.
- No opinions on politics, religion or ethnicity. Do not name private people involved in cases or accidents ("一名中国籍男子"), unless officials named them.
- titles: three headlines to choose from, each at most 40 characters.
- dek: one sentence, at most 80 characters.
- paragraphs: the text. A report is 3 to 8 paragraphs (150 to 1500 characters in all); a brief is 1 or 2 paragraphs (30 to 300 characters in all).
- impact: for a report, 2 to 5 short lines on what it means for readers living there and what to do (documents, where, deadlines), each at most 60 characters; for a brief, none.
- facts: every number, date, person's name and organisation's name in your text, each as written in it, at most 40.
Answer as JSON only.`

var newsDraftSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"titles":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"dek":        map[string]any{"type": "string"},
		"paragraphs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"impact":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"facts":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"titles", "dek", "paragraphs", "impact", "facts"},
	"additionalProperties": false,
}

var (
	errNewsDraftOff    = Err(http.StatusServiceUnavailable, "AI_OFF", "no model is set up to draft")
	errNewsDraftFailed = Err(http.StatusBadGateway, "AI_DRAFT_FAILED", "the draft did not come back: try again")
)

// DraftNews asks the model for a first draft. Nothing is kept: the editor
// takes what they want into the news, checks each fact, and sends it.
func (a *App) DraftNews(ctx context.Context, d NewsDesk, in NewsDraftIn) (*NewsDraft, error) {
	if in.Kind != "brief" {
		in.Kind = "report"
	}
	if in.Part != "" {
		return a.draftNewsPart(ctx, d, in)
	}
	in.Refs = strings.TrimSpace(in.Refs)
	var material strings.Builder
	for _, s := range in.Sources {
		if s.Name != "" || s.Title != "" {
			fmt.Fprintf(&material, "%s：%s\n", oneLine(s.Name), oneLine(s.Title))
		}
	}
	material.WriteString(in.Refs)
	if runes(strings.TrimSpace(material.String())) < 20 {
		return nil, ErrValidation("paste the sources' text in the notes first")
	}
	if runes(in.Refs) > newsRefsMax {
		return nil, ErrValidation(fmt.Sprintf("the notes are at most %d characters", newsRefsMax))
	}
	model, err := a.newsAIModel(ctx, true)
	if err != nil {
		return nil, err
	}
	if model == "" {
		return nil, errNewsDraftOff
	}
	ctx = withAIUse(ctx, AIUse{Feature: "news_draft", ActorKind: "admin", ActorID: d.UserID, ActorName: a.adminName(ctx, d.UserID)})
	var raw struct {
		Titles     []string `json:"titles"`
		Dek        string   `json:"dek"`
		Paragraphs []string `json:"paragraphs"`
		Impact     []string `json:"impact"`
		Facts      []string `json:"facts"`
	}
	if isStubModel(model) {
		// the tests' stand-in: a draft of its own words, the same every time
		a.aiGateway().recordStub(ctx, model, int64(runes(material.String())), 600, false)
		raw.Titles = []string{"移民局公布年度报告新安排", "年度报告今年起可网上办理", "外国人年度报告怎么办"}
		raw.Dek = "移民局说明了今年年度报告的办理时间和地点。"
		raw.Paragraphs = []string{
			"移民局本周发出通知，在当地长期居住的外国人需要在规定期限内完成年度报告。今年起，大部分人可以先在网上预约，再到指定地点核验护照。",
			"通知列出了办理需要的材料，包括护照原件、居留卡和缴费凭证。没有按时办理的，可能需要缴纳罚款。",
			"移民局提醒，节假日前后办理的人较多，最好提前预约，并留意官方网站上的最新安排。",
			"当地华人社团也提醒大家，办理前先核对护照有效期和居留卡信息，避免到现场后因为材料不全而白跑一趟。"}
		if in.Kind == "brief" {
			raw.Paragraphs = raw.Paragraphs[:1]
			raw.Impact = nil
		} else {
			raw.Impact = []string{"带好护照原件和居留卡", "先在网上预约再去现场", "逾期办理可能要缴罚款"}
		}
		raw.Facts = []string{"移民局", "本周", "年度报告"}
	} else {
		ask, _ := json.Marshal(map[string]any{"kind": in.Kind, "material": material.String()})
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: newsDraftPrompt, Parts: []aiPart{{Text: string(ask)}},
			MaxTokens: 3000, Schema: newsDraftSchema, SchemaName: "news_draft", Retries: 1, CacheSystem: true})
		if err != nil || res.Stop == "refusal" {
			return nil, errNewsDraftFailed
		}
		if json.Unmarshal([]byte(replyJSON(res.Text)), &raw) != nil {
			return nil, errNewsDraftFailed
		}
	}
	out := &NewsDraft{Titles: []string{}, Body: []NewsBlock{}, Impact: []string{}, Facts: []NewsFact{}}
	for _, t := range raw.Titles {
		if t = firstRunes(oneLine(t), newsTitleMax); t != "" && len(out.Titles) < 3 {
			out.Titles = append(out.Titles, t)
		}
	}
	out.Dek = firstRunes(oneLine(raw.Dek), newsDekMax)
	for _, p := range raw.Paragraphs {
		if p = firstRunes(strings.Join(strings.Fields(p), " "), 2000); p != "" && len(out.Body) < 20 {
			out.Body = append(out.Body, NewsBlock{T: "p", X: p})
		}
	}
	for _, s := range raw.Impact {
		if s = firstRunes(oneLine(s), 120); s != "" && len(out.Impact) < newsImpactMax {
			out.Impact = append(out.Impact, s)
		}
	}
	for _, f := range raw.Facts {
		if f = firstRunes(oneLine(f), 80); f != "" && len(out.Facts) < newsFactsMax && !slices.ContainsFunc(out.Facts, func(x NewsFact) bool { return x.X == f }) {
			out.Facts = append(out.Facts, NewsFact{X: f})
		}
	}
	if len(out.Titles) == 0 || len(out.Body) == 0 {
		return nil, errNewsDraftFailed
	}
	return out, nil
}

// the pieces the AI helper writes one at a time (docs/NEWS_DESK_DESIGN.md §8)
var newsDraftParts = map[string]struct {
	ask    string
	schema map[string]any
}{
	"titles": {"Write three headlines to choose from for this news, each at most 40 characters.",
		map[string]any{"titles": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}},
	"dek": {"Write the lead: one sentence, at most 80 characters, saying what happened and why it matters to readers living there.",
		map[string]any{"dek": map[string]any{"type": "string"}}},
	"impact": {"Write 2 to 5 short lines on what this news means for readers living there and what to do (documents, where, deadlines), each at most 60 characters.",
		map[string]any{"impact": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}},
	"shorter": {"Say the paragraph given as \"text\" in about half as many characters, keeping every number, date, name and place in it. Add nothing.",
		map[string]any{"text": map[string]any{"type": "string"}}},
	"style": {"Find in \"text\" the wrong characters, the missing or extra words and the sentences that do not read well, at most 20. For each give the words exactly as written in the text (text, at most 30 characters), what to write instead (fix) and why in a few Chinese words (why). Give none when the text is right. Do not change facts.",
		map[string]any{"style": map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": false,
			"required":   []string{"text", "fix", "why"},
			"properties": map[string]any{"text": map[string]any{"type": "string"}, "fix": map[string]any{"type": "string"}, "why": map[string]any{"type": "string"}}}}}},
}

// newsPartTokens is how long the answer may be: a paragraph said shorter is
// about as long as half of it, and twenty places to put right take more than
// a headline. Cut off, the answer is no JSON and all of it is lost (review
// d70f746 B25…-15).
func newsPartTokens(part, text string) int {
	switch part {
	case "shorter":
		return min(max(1200, 400+2*runes(text)), 16000)
	case "style":
		return 6000
	}
	return 1200
}

var errNewsStyleAIOff = Err(http.StatusServiceUnavailable, "STYLE_AI_OFF", "the model's style check is off")

const newsPartPrompt = `You help an editor of 河马新闻, a Chinese-language local news service for overseas Chinese, with one piece of a news at a time.
Rules:
- Write in simplified Chinese, plainly, in your own words: never copy 20 characters in a row from the material.
- Use only the facts in the material and the editor's text. Do not add numbers, dates, names, places or reasons that are not there.
- No opinions on politics, religion or ethnicity. Do not name private people involved in cases or accidents.
Answer as JSON only.`

// draftNewsPart is one piece of a draft: from the editor's text so far and
// the material, cheaper than the whole draft again.
func (a *App) draftNewsPart(ctx context.Context, d NewsDesk, in NewsDraftIn) (*NewsDraft, error) {
	p, ok := newsDraftParts[in.Part]
	if !ok {
		return nil, ErrValidation("ask for titles, dek, impact, shorter or style")
	}
	if in.Part == "style" {
		if _, on, err := a.newsStyleRules(ctx, a.DB); err != nil {
			return nil, err
		} else if !on {
			return nil, errNewsStyleAIOff
		}
	}
	in.Refs, in.Text = strings.TrimSpace(in.Refs), strings.TrimSpace(in.Text)
	if runes(in.Refs) > newsRefsMax || runes(in.Text) > 20000 {
		return nil, ErrValidation(fmt.Sprintf("the notes are at most %d characters", newsRefsMax))
	}
	var material strings.Builder
	for _, s := range in.Sources {
		if s.Name != "" || s.Title != "" {
			fmt.Fprintf(&material, "%s：%s\n", oneLine(s.Name), oneLine(s.Title))
		}
	}
	material.WriteString(in.Refs)
	if in.Part == "shorter" || in.Part == "style" {
		if runes(in.Text) < 20 {
			return nil, ErrValidation("pick a paragraph of 20 characters or more")
		}
	} else if runes(strings.TrimSpace(material.String()))+runes(in.Text) < 20 {
		return nil, ErrValidation("write some of the news or paste the sources' text in the notes first")
	}
	model, err := a.newsAIModel(ctx, true)
	if err != nil {
		return nil, err
	}
	if model == "" {
		return nil, errNewsDraftOff
	}
	ctx = withAIUse(ctx, AIUse{Feature: "news_draft", ActorKind: "admin", ActorID: d.UserID, ActorName: a.adminName(ctx, d.UserID)})
	var raw struct {
		Titles []string      `json:"titles"`
		Dek    string        `json:"dek"`
		Impact []string      `json:"impact"`
		Text   string        `json:"text"`
		Style  []NewsAIStyle `json:"style"`
	}
	if isStubModel(model) {
		// the tests' stand-in: the same every time
		a.aiGateway().recordStub(ctx, model, int64(runes(material.String())+runes(in.Text)), 120, false)
		switch in.Part {
		case "titles":
			raw.Titles = []string{"年度报告今年起可网上预约", "移民局公布年度报告新安排", "外国人年度报告这样办"}
		case "dek":
			raw.Dek = "移民局公布了今年年度报告的办理时间、地点和要带的材料。"
		case "impact":
			raw.Impact = []string{"带好护照原件和居留卡", "先在网上预约再去现场", "逾期办理可能要缴罚款"}
		case "shorter":
			r := []rune(in.Text)
			raw.Text = strings.TrimRight(string(r[:(len(r)+1)/2]), "，、；： ") + "。"
		case "style":
			if strings.Contains(in.Text, "以经") {
				raw.Style = []NewsAIStyle{{Text: "以经", Fix: "已经", Why: "错别字"}}
			}
		}
	} else {
		ask, _ := json.Marshal(map[string]any{"kind": in.Kind, "task": p.ask, "material": material.String(), "text": in.Text})
		var keys []string
		for k := range p.schema {
			keys = append(keys, k)
		}
		schema := map[string]any{"type": "object", "properties": p.schema, "required": keys, "additionalProperties": false}
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: newsPartPrompt, Parts: []aiPart{{Text: string(ask)}},
			MaxTokens: newsPartTokens(in.Part, in.Text), Schema: schema, SchemaName: "news_part", Retries: 1, CacheSystem: true})
		if err != nil || res.Stop == "refusal" {
			return nil, errNewsDraftFailed
		}
		if json.Unmarshal([]byte(replyJSON(res.Text)), &raw) != nil {
			return nil, errNewsDraftFailed
		}
	}
	out := &NewsDraft{Titles: []string{}, Body: []NewsBlock{}, Impact: []string{}, Facts: []NewsFact{}}
	for _, t := range raw.Titles {
		if t = firstRunes(oneLine(t), newsTitleMax); t != "" && len(out.Titles) < 3 {
			out.Titles = append(out.Titles, t)
		}
	}
	out.Dek = firstRunes(oneLine(raw.Dek), newsDekMax)
	for _, s := range raw.Impact {
		if s = firstRunes(oneLine(s), 120); s != "" && len(out.Impact) < newsImpactMax {
			out.Impact = append(out.Impact, s)
		}
	}
	if t := firstRunes(strings.Join(strings.Fields(raw.Text), " "), 2000); t != "" && in.Part != "style" {
		out.Body = append(out.Body, NewsBlock{T: "p", X: t})
	}
	if in.Part == "style" {
		// only the words that are in the text, as written
		out.Style = []NewsAIStyle{}
		for _, x := range raw.Style {
			x.Fix, x.Why = firstRunes(oneLine(x.Fix), 60), firstRunes(oneLine(x.Why), 30)
			if x.Text != "" && runes(x.Text) <= 30 && x.Text != x.Fix && strings.Contains(in.Text, x.Text) && len(out.Style) < 20 {
				out.Style = append(out.Style, x)
			}
		}
		return out, nil
	}
	if len(out.Titles)+len(out.Impact)+len(out.Body) == 0 && out.Dek == "" {
		return nil, errNewsDraftFailed
	}
	return out, nil
}

// ---- the lists of a place, a section, a topic (§7.1) ----

// NewsListQuery names a list: a country's ("ph", "china", "world"), with a
// section's code or a city's address, or a topic's address.
type NewsListQuery struct {
	Place  string
	Sub    string
	Topic  string
	Offset int
}

// NewsTopicRef is a topic as its page and the channel show it.
type NewsTopicRef struct {
	Slug     string     `json:"slug"`
	Name     string     `json:"name"`
	Intro    string     `json:"intro,omitempty"`
	Cover    *NewsCover `json:"cover,omitempty"`
	Pic      string     `json:"pic,omitempty"`
	Articles int        `json:"articles"`
}

// NewsListPage is a list of news: what it is, and the news newest first.
type NewsListPage struct {
	Kind     string          `json:"kind"` // country, section, city, topic, global
	Country  string          `json:"country,omitempty"`
	Section  *NewsSectionTab `json:"section,omitempty"`
	City     string          `json:"city,omitempty"`
	CitySlug string          `json:"city_slug,omitempty"`
	PlazaID  int64           `json:"plaza_id,omitempty"`
	Topic    *NewsTopicRef   `json:"topic,omitempty"`
	Items    []NewsCard      `json:"items"`
	More     bool            `json:"more"`
	// Recent: how many went out in the last 30 days (the city's, for search engines)
	Total int `json:"total"`
}

var errNewsListNotFound = Err(http.StatusNotFound, "NEWS_LIST_NOT_FOUND", "no such list of news")

// NewsList is a list of news (§7.1): a country's, a section of a country,
// a city's, the China and world sections, a topic's.
func (a *App) NewsList(ctx context.Context, lang string, q NewsListQuery) (*NewsListPage, error) {
	if q.Offset < 0 || q.Offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	out := &NewsListPage{Items: []NewsCard{}}
	where := `n.status = 'published' AND s.active`
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	secs, err := a.newsSectionsOn(ctx)
	if err != nil {
		return nil, err
	}
	secByCode := func(code string) *NewsSection {
		for i := range secs {
			if secs[i].Code == code {
				return &secs[i]
			}
		}
		return nil
	}
	switch {
	case q.Topic != "":
		t, err := a.newsTopicBySlug(ctx, q.Topic)
		if err != nil {
			return nil, err
		}
		out.Kind = "topic"
		out.Topic = &NewsTopicRef{Slug: t.Slug, Name: t.nameIn(lang), Intro: t.Intro, Cover: t.Cover, Articles: t.Articles}
		where += ` AND n.topic_id = ` + arg(t.ID)
	case q.Place == "china" || q.Place == "world":
		s := secByCode(q.Place)
		if s == nil || q.Sub != "" {
			return nil, errNewsListNotFound
		}
		out.Kind = "global"
		out.Section = &NewsSectionTab{Code: s.Code, Name: s.nameIn(a, ctx, lang), Alert: s.Alert}
		where += ` AND n.section_id = ` + arg(s.ID)
	default:
		cc := strings.ToUpper(q.Place)
		if !countryRe.MatchString(cc) {
			return nil, errNewsListNotFound
		}
		on, err := a.newsOn(ctx, cc)
		if err != nil {
			return nil, err
		}
		if !on {
			return nil, errNewsListNotFound
		}
		out.Kind, out.Country = "country", cc
		if q.Sub == "" {
			// the country's own news, of the sections shown there
			where += ` AND n.country = ` + arg(cc) + ` AND (cardinality(s.countries) = 0 OR ` + arg(cc) + ` = ANY(s.countries))`
			break
		}
		if s := secByCode(q.Sub); s != nil && s.shownIn(cc) {
			out.Kind = "section"
			out.Section = &NewsSectionTab{Code: s.Code, Name: s.nameIn(a, ctx, lang), Alert: s.Alert}
			where += ` AND n.section_id = ` + arg(s.ID) + ` AND n.country = ` + arg(cc)
			break
		}
		var pid int64
		err = a.DB.QueryRow(ctx, `SELECT id, name, slug FROM plazas WHERE country_code = $1 AND slug = $2 AND open <> 'off'`, cc, q.Sub).
			Scan(&pid, &out.City, &out.CitySlug)
		if isNoRows(err) {
			return nil, errNewsListNotFound
		}
		if err != nil {
			return nil, err
		}
		out.Kind, out.PlazaID = "city", pid
		where += ` AND n.scope = 'city' AND n.plaza_id = ` + arg(pid)
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_articles n JOIN news_sections s ON s.id = n.section_id WHERE `+where+
		` AND n.published_at > now() - interval '30 days'`, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	lim, off := arg(newsPageSize+1), arg(q.Offset)
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE `+where+` ORDER BY n.published_at DESC, n.id DESC LIMIT `+lim+` OFFSET `+off, args...)
	if err != nil {
		return nil, err
	}
	if out.Items, err = a.scanNewsCards(ctx, rows, lang); err != nil {
		return nil, err
	}
	if len(out.Items) > newsPageSize {
		out.Items, out.More = out.Items[:newsPageSize], true
	}
	if out.Topic != nil && out.Topic.Cover != nil {
		out.Topic.Pic = firstNonEmpty(out.Topic.Cover.Small, out.Topic.Cover.URL)
	}
	if lang == "zh-Hant" {
		out.City = newsHant(out.City)
		if out.Topic != nil {
			out.Topic.Name, out.Topic.Intro = newsHant(out.Topic.Name), newsHant(out.Topic.Intro)
		}
	}
	return out, nil
}

// newsHomeTopics are the topics of the channel (§5.2): those running, with
// a news a reader of the country sees.
func (a *App) newsHomeTopics(ctx context.Context, lang, cc string, plazaID int64) ([]NewsTopicRef, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+newsTopicCols+` FROM news_topics t WHERE t.active
			AND (t.starts_on IS NULL OR t.starts_on <= current_date) AND (t.ends_on IS NULL OR t.ends_on >= current_date)
			AND EXISTS (SELECT 1 FROM news_articles n JOIN news_sections s ON s.id = n.section_id WHERE n.topic_id = t.id AND `+newsShownSQL+`)
		ORDER BY t.id DESC LIMIT 6`, cc, plazaID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanNewsTopic)
	if err != nil {
		return nil, err
	}
	out := []NewsTopicRef{}
	for _, t := range list {
		r := NewsTopicRef{Slug: t.Slug, Name: t.nameIn(lang), Articles: t.Articles}
		if t.Cover != nil {
			r.Pic = firstNonEmpty(t.Cover.Small, t.Cover.URL)
		}
		if lang == "zh-Hant" {
			r.Name = newsHant(r.Name)
		}
		out = append(out, r)
	}
	return out, nil
}
