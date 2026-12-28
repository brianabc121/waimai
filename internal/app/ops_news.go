package app

// 平台运营接口第四批上② (docs/OPS_API_DESIGN.md §11, YY71–YY79): a key
// pushes leads into 新闻 › 采集箱 as the feeds bring them, writes drafts
// for a responsible editor, and sends 修改稿 of the news it wrote. Nothing
// goes out without the editor (Q12): a draft waits in 写稿 › 待我复核 · 来自
// 接口 and the editor publishes it; a 修改稿 waits at its news until the
// editor puts it out (更新). The key ticks none of the boxes and none of
// the facts: the editor does. No money, no balance.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// OpsNewsLeadsMax leads are pushed in one call; more go in a batch
	OpsNewsLeadsMax = 100
	// opsNewsImagesPerHour a key sends for its drafts, as an editor may
	opsNewsImagesPerHour = 200
	// opsNewsPage: the key's news a page
	opsNewsPage = 50
)

var (
	errOpsNewsNotFound = Err(http.StatusNotFound, "NEWS_NOT_FOUND", "no such news of this key")
	errOpsNewsTaken    = Err(http.StatusConflict, "NEWS_TAKEN", "an editor saved this draft since: it is theirs now, and the key changes it no more")
	errOpsNewsOut      = Err(http.StatusConflict, "NEWS_PUBLISHED", "this news is out: send a 修改稿 (POST /news/articles/{id}/update)")
	errOpsNewsDraft    = Err(http.StatusConflict, "NEWS_DRAFT", "this news is a draft: change it with PUT /news/articles/{id}")
	errOpsNewsWithDesk = Err(http.StatusConflict, "NEWS_STATE", "this news is with the editors now (waiting for a reviewer, scheduled, or taken down)")
	errOpsNewsPending  = Err(http.StatusConflict, "PENDING_EXISTS", "an editor's 修改稿 of this news waits: it is theirs to finish")
	errOpsNewsSame     = Err(http.StatusConflict, "NO_CHANGE", "the 修改稿 says what is out already")
)

// newsOpsMineSQL: a news n the operations API wrote for the editor $1 that
// waits for them: a draft, or one out with the key's 修改稿 not yet sent to
// a reviewer (写稿 › 待我复核 · 来自接口).
const newsOpsMineSQL = `(n.ops_key_id IS NOT NULL AND n.author_id = $1 AND (n.status = 'draft'
	OR n.status = 'published' AND (n.pending->>'ops_key') IS NOT NULL AND NOT n.pending_review))`

// NewsOpsMark is what the desk's page says of a news the API wrote: the
// key's name, whether an editor saved it since (then it is theirs), and
// the key that sent its 修改稿.
type NewsOpsMark struct {
	Key        string `json:"key"`
	Taken      bool   `json:"taken"`
	PendingKey string `json:"pending_key,omitempty"`
}

func (a *App) newsOpsMarkOf(ctx context.Context, out *NewsDeskArticle) error {
	var key string
	var opsRev *int
	err := a.DB.QueryRow(ctx, `SELECT k.name, n.ops_rev FROM news_articles n JOIN ops_keys k ON k.id = n.ops_key_id WHERE n.id = $1`, out.ID).
		Scan(&key, &opsRev)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	out.Ops = &NewsOpsMark{Key: key, Taken: opsRev == nil || *opsRev != out.Rev}
	if out.Pending != nil && out.Pending.OpsKey != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT name FROM ops_keys WHERE id = $1`, out.Pending.OpsKey).Scan(&out.Ops.PendingKey); err != nil && !isNoRows(err) {
			return err
		}
	}
	return nil
}

// ---- the desk's lists, for a key to know what to name ----

// OpsNewsSource is a source of the news's own library (docs/NEWS_DESIGN.md
// §4.2): a lead names one, a draft names those it is from.
type OpsNewsSource struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`
	Country string `json:"country,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Use     string `json:"use"`
	Trust   string `json:"trust"`
	// Licenses: its licences in force, for a licensed copy (kind repost)
	Licenses []OpsNewsLicense `json:"licenses"`
}

// OpsNewsLicense is a licence a licensed copy names.
type OpsNewsLicense struct {
	ID     int64      `json:"id"`
	EndsOn *time.Time `json:"ends_on,omitempty"`
}

// OpsNewsSources lists the news's sources that are not switched off.
func (a *App) OpsNewsSources(ctx context.Context) ([]OpsNewsSource, error) {
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.name, s.url, s.kind, s.country, s.lang, s.use_kind, s.trust,
			coalesce((SELECT json_agg(json_build_object('id', l.id, 'ends_on', l.ends_on) ORDER BY l.id) FROM news_licenses l
				WHERE l.source_id = s.id AND l.scope = 'full' AND l.starts_on <= current_date AND (l.ends_on IS NULL OR l.ends_on >= current_date)), '[]')
		FROM news_sources s WHERE s.status <> 'off' ORDER BY s.name, s.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpsNewsSource, error) {
		var s OpsNewsSource
		var lic []byte
		err := r.Scan(&s.ID, &s.Name, &s.URL, &s.Kind, &s.Country, &s.Lang, &s.Use, &s.Trust, &lic)
		s.Licenses = []OpsNewsLicense{}
		if err == nil {
			var raw []struct {
				ID     int64  `json:"id"`
				EndsOn string `json:"ends_on"`
			}
			_ = json.Unmarshal(lic, &raw)
			for _, l := range raw {
				x := OpsNewsLicense{ID: l.ID}
				if t, err := time.Parse("2006-01-02", l.EndsOn); err == nil {
					x.EndsOn = &t
				}
				s.Licenses = append(s.Licenses, x)
			}
		}
		return s, err
	})
}

// OpsNewsSection is a section a draft goes in, by its code.
type OpsNewsSection struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
	Alert bool   `json:"alert"`
	// Review: its news are looked at by a second editor before they go out
	Review bool `json:"review"`
}

// OpsNewsSections lists the sections in use.
func (a *App) OpsNewsSections(ctx context.Context) ([]OpsNewsSection, error) {
	list, err := a.NewsSections(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []OpsNewsSection{}
	for _, s := range list {
		if s.Active {
			out = append(out, OpsNewsSection{Code: s.Code, Name: s.Name, Scope: s.Scope, Alert: s.Alert, Review: s.Review})
		}
	}
	return out, nil
}

// OpsNewsEditor is an editor a draft is written for (YY74): its byline.
type OpsNewsEditor struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Review bool   `json:"can_review"`
}

// OpsNewsEditors lists the editors at work.
func (a *App) OpsNewsEditors(ctx context.Context) ([]OpsNewsEditor, error) {
	rows, err := a.DB.Query(ctx, `SELECT e.slug, e.name, e.can_review FROM news_editors e JOIN users u ON u.id = e.user_id
		WHERE e.active AND u.active ORDER BY e.name, e.slug`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OpsNewsEditor, error) {
		var e OpsNewsEditor
		return e, r.Scan(&e.Slug, &e.Name, &e.Review)
	})
}

// ---- leads (YY71) ----

// OpsNewsLeadIn is a lead as a key pushes it: a source of the news's
// library, the title, the original's address, when it came out, its
// language and a few sentences of the key's own (never the text). Ninjs
// is the same as an IPTC ninjs 2.x object; what is written beside it wins.
type OpsNewsLeadIn struct {
	SourceID    int64      `json:"source_id"`
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	PublishedAt *time.Time `json:"published_at"`
	Lang        string     `json:"lang"`
	Summary     string     `json:"summary"`
	Ninjs       *OpsNinjs  `json:"ninjs,omitempty"`
}

// OpsNinjs is what a lead takes of an IPTC ninjs 2.x object: its headline,
// its summary, its language, its times and the address of its web page (a
// rendition of text/html, else its uri). Its bodies are not taken (YY79).
type OpsNinjs struct {
	URI          string              `json:"uri"`
	Language     string              `json:"language,omitempty"`
	FirstCreated *time.Time          `json:"firstcreated,omitempty"`
	VersionCreat *time.Time          `json:"versioncreated,omitempty"`
	Headlines    []OpsNinjsText      `json:"headlines,omitempty"`
	Descriptions []OpsNinjsText      `json:"descriptions,omitempty"`
	Renditions   []OpsNinjsRendition `json:"renditions,omitempty"`
}

// OpsNinjsText is a headline or a description of a ninjs object.
type OpsNinjsText struct {
	Role        string `json:"role,omitempty"`
	ContentType string `json:"contenttype,omitempty"`
	Value       string `json:"value"`
}

// OpsNinjsRendition is a rendition of a ninjs object: its web page is one
// of text/html.
type OpsNinjsRendition struct {
	Name        string `json:"name"`
	Href        string `json:"href"`
	ContentType string `json:"contenttype"`
}

// ninjsPick is the text of a role, else the first.
func ninjsPick(list []OpsNinjsText, role string) OpsNinjsText {
	for _, t := range list {
		if t.Role == role {
			return t
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return OpsNinjsText{}
}

func (n *OpsNinjs) fill(in *OpsNewsLeadIn) {
	if in.Title == "" {
		h := ninjsPick(n.Headlines, "main")
		in.Title = h.Value
		if strings.Contains(h.ContentType, "html") {
			in.Title = newsPlainText(h.Value)
		}
	}
	if in.Summary == "" {
		d := ninjsPick(n.Descriptions, "summary")
		in.Summary = d.Value
		if strings.Contains(d.ContentType, "html") {
			in.Summary = newsPlainText(d.Value)
		}
	}
	if in.URL == "" {
		for _, r := range n.Renditions {
			if strings.HasPrefix(r.ContentType, "text/html") && r.Href != "" {
				in.URL = r.Href
				break
			}
		}
		if in.URL == "" && (strings.HasPrefix(n.URI, "https://") || strings.HasPrefix(n.URI, "http://")) {
			in.URL = n.URI
		}
	}
	if in.Lang == "" {
		in.Lang = n.Language
	}
	if in.PublishedAt == nil {
		in.PublishedAt = n.FirstCreated
		if in.PublishedAt == nil {
			in.PublishedAt = n.VersionCreat
		}
	}
}

var leadLangRe = regexp.MustCompile(`^[a-z]{2,3}$`)

// leadLang is a BCP 47 tag as an item keeps it: its language, Traditional
// Chinese as the site writes it.
func leadLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "_", "-")))
	if s == "" {
		return ""
	}
	parts := strings.Split(s, "-")
	if parts[0] == "zh" {
		for _, p := range parts[1:] {
			if p == "hant" || p == "tw" || p == "hk" || p == "mo" {
				return "zh-Hant"
			}
		}
		return "zh"
	}
	if leadLangRe.MatchString(parts[0]) {
		return parts[0]
	}
	return ""
}

// OpsNewsLeadOut is what came of a lead: new (a lead of its own), joined
// (an event the inbox had, told by one more), duplicate (its address was
// there), refused.
type OpsNewsLeadOut struct {
	Seq    int            `json:"seq"`
	Status string         `json:"status"`
	LeadID int64          `json:"lead_id,omitempty"`
	ItemID int64          `json:"item_id,omitempty"`
	Error  map[string]any `json:"error,omitempty"`
}

type opsLead struct {
	src  newsSourceDue
	item FeedItem
	lang string
}

// opsLeadPlan checks a lead: what it says, and its source.
func (a *App) opsLeadPlan(ctx context.Context, q Querier, in OpsNewsLeadIn) (*opsLead, error) {
	if in.Ninjs != nil {
		in.Ninjs.fill(&in)
	}
	in.Title, in.Summary = oneLine(in.Title), oneLine(in.Summary)
	u, _ := cleanWebURL(in.URL)
	switch {
	case in.SourceID == 0:
		return nil, OpenFieldError("source_id", "a source of the news's library (GET /news/sources)")
	case in.Title == "" || runes(in.Title) > 300:
		return nil, OpenFieldError("title", "1 to 300 characters")
	case u == "":
		return nil, OpenFieldError("url", "the original's address (http or https)")
	case runes(in.Summary) > 300:
		// a few sentences of the key's own, never the original's text (YY79)
		return nil, OpenFieldError("summary", "at most 300 characters: a few sentences, not the text")
	case in.PublishedAt != nil && in.PublishedAt.After(time.Now().Add(10*time.Minute)):
		return nil, OpenFieldError("published_at", "not in the future")
	}
	p := &opsLead{item: FeedItem{URL: u, Title: in.Title, Summary: in.Summary, Published: in.PublishedAt}}
	var status string
	err := q.QueryRow(ctx, `SELECT id, name, country, coalesce(plaza_id, 0), lang, status FROM news_sources WHERE id = $1`, in.SourceID).
		Scan(&p.src.ID, &p.src.Name, &p.src.Country, &p.src.PlazaID, &p.src.Lang, &status)
	if isNoRows(err) || err == nil && status == "off" {
		return nil, OpenFieldError("source_id", "a source of the news's library that is not switched off (GET /news/sources)")
	}
	if err != nil {
		return nil, err
	}
	p.lang = firstOf(leadLang(in.Lang), p.src.Lang)
	return p, nil
}

func opsLeadDup(lead int64) *Error {
	return ErrD(http.StatusConflict, "DUPLICATE", "the inbox has this address already", map[string]any{"by": "url", "kind": "news_lead", "lead_id": lead})
}

// opsLeadRoom: n more leads fit in the platform's day (YY77).
func opsLeadRoom(ctx context.Context, q Querier, rules OpsRules, n int) error {
	var today int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM news_feed_items WHERE ops_key_id IS NOT NULL AND fetched_at >= `+opsDayStart).Scan(&today); err != nil {
		return err
	}
	if today+n > rules.NewsLeadDay {
		return errOpsLimit("news_lead_day", rules.NewsLeadDay)
	}
	return nil
}

// opsKeepLead keeps a lead checked: the item of its source, in the lead of
// its event.
func (a *App) opsKeepLead(ctx context.Context, tx pgx.Tx, key *OpsKey, p *opsLead, pool *newsLeadPool, out *OpsNewsLeadOut) error {
	id, lead, joined, err := keepFeedItemTx(ctx, tx, &p.src, p.item, p.lang, key.ID, pool)
	if err != nil {
		return err
	}
	if id == 0 {
		if err := tx.QueryRow(ctx, `SELECT coalesce(lead_id, 0) FROM news_feed_items WHERE url = $1`, p.item.URL).Scan(&lead); err != nil {
			return err
		}
		e := opsLeadDup(lead)
		out.Status, out.LeadID, out.Error = "duplicate", lead, map[string]any{"code": e.Code, "message": e.Message, "details": e.Details}
		return nil
	}
	out.Status, out.LeadID, out.ItemID = "new", lead, id
	if joined {
		out.Status = "joined"
	}
	return nil
}

// OpsPushNewsLeads pushes up to 100 leads into the inbox: each checked on
// its own, the address kept once (duplicate), a title told alike in the
// last two days put in that event's lead (joined). The model reads the new
// leads as it reads those of the feeds.
func (a *App) OpsPushNewsLeads(ctx context.Context, key *OpsKey, leads []OpsNewsLeadIn) ([]OpsNewsLeadOut, error) {
	if len(leads) == 0 || len(leads) > OpsNewsLeadsMax {
		return nil, OpenFieldError("leads", "1 to 100 leads; more in a batch (POST /jobs, kind news_leads)")
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off {
		return nil, errOpsOff
	}
	out := make([]OpsNewsLeadOut, len(leads))
	plans := make([]*opsLead, len(leads))
	ok := 0
	for i, in := range leads {
		out[i].Seq = i
		p, err := a.opsLeadPlan(ctx, a.DB, in)
		var no *Error
		if errors.As(err, &no) {
			out[i].Status, out[i].Error = "refused", map[string]any{"code": no.Code, "message": no.Message, "details": no.Details}
			continue
		}
		if err != nil {
			return nil, err
		}
		plans[i] = p
		ok++
	}
	if ok == 0 {
		return out, nil
	}
	pool, err := a.newsLeadPool(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	ids := []int64{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_news_leads'), 0)`); err != nil {
			return err
		}
		if err := opsLeadRoom(ctx, tx, rules, ok); err != nil {
			return err
		}
		for i, p := range plans {
			if p == nil {
				counts["refused"]++
				continue
			}
			if err := a.opsKeepLead(ctx, tx, key, p, pool, &out[i]); err != nil {
				return err
			}
			counts[out[i].Status]++
			if out[i].ItemID != 0 {
				ids = append(ids, out[i].LeadID)
			}
		}
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "news.leads", Kind: "news_lead", Detail: map[string]any{"counts": counts, "leads": ids}})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// opsCheckLead checks a lead of a batch that only checks.
func (a *App) opsCheckLead(ctx context.Context, in OpsNewsLeadIn) error {
	p, err := a.opsLeadPlan(ctx, a.DB, in)
	if err != nil {
		return err
	}
	var lead int64
	err = a.DB.QueryRow(ctx, `SELECT coalesce(lead_id, 0) FROM news_feed_items WHERE url = $1`, p.item.URL).Scan(&lead)
	if err == nil {
		return opsLeadDup(lead)
	}
	if !isNoRows(err) {
		return err
	}
	return nil
}

// opsPushLead keeps one lead of a batch.
func (a *App) opsPushLead(ctx context.Context, key *OpsKey, in OpsNewsLeadIn, pool *newsLeadPool) (*OpsNewsLeadOut, error) {
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off {
		return nil, errOpsOff
	}
	p, err := a.opsLeadPlan(ctx, a.DB, in)
	if err != nil {
		return nil, err
	}
	out := &OpsNewsLeadOut{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_news_leads'), 0)`); err != nil {
			return err
		}
		if err := opsLeadRoom(ctx, tx, rules, 1); err != nil {
			return err
		}
		if err := a.opsKeepLead(ctx, tx, key, p, pool, out); err != nil {
			return err
		}
		if out.ItemID == 0 {
			return nil
		}
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "news.leads", Kind: "news_lead", ObjectID: out.LeadID,
			Detail: map[string]any{"counts": map[string]int{out.Status: 1}, "leads": []int64{out.LeadID}}})
	})
	if err != nil {
		return nil, err
	}
	if out.Status == "duplicate" {
		return nil, opsLeadDup(out.LeadID)
	}
	return out, nil
}

// ---- pictures (YY76) ----

// OpsSaveNewsImage keeps a picture for a draft: a cover or a picture of the
// text. It is drawn again as a JPEG (whatever the file carried besides the
// picture is dropped); where it is from goes with it in the draft.
func (a *App) OpsSaveNewsImage(ctx context.Context, key *OpsKey, body []byte) (*NewsImage, error) {
	if len(body) == 0 {
		return nil, errOpsPicture
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_images WHERE ops_key_id = $1 AND created_at > now() - interval '1 hour'`, key.ID).
		Scan(&n); err != nil {
		return nil, err
	}
	if n >= opsNewsImagesPerHour {
		return nil, errUploadLimit
	}
	pic, err := a.opsPicture(ctx, body)
	if err != nil {
		return nil, err
	}
	f, err := a.place(ctx, "news", 0, Upload{Data: pic.Data, By: UploadActor{Type: "ops_key", ID: key.ID}}, jpegOnly)
	if err != nil {
		return nil, err
	}
	token := ""
	if f.Object != nil {
		token = *f.Object
	} else {
		token = hex.EncodeToString(randomBytes(12))
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO news_images (token, image, object, w, h, ops_key_id) VALUES ($1,$2,$3,$4,$5,$6)`,
		token, f.Data, f.Object, pic.W, pic.H, key.ID); err != nil {
		return nil, err
	}
	a.makeSmallNow(ctx, token, f.Data)
	img := &NewsImage{URL: imagePath + token, W: pic.W, H: pic.H}
	a.opsDone(ctx, opsAct{KeyID: key.ID, Action: "news.image", Kind: "news_image", Detail: map[string]any{"url": img.URL, "w": img.W, "h": img.H}}, nil)
	return img, nil
}

// ---- drafts (YY72–YY75) ----

// OpsNewsWords are what a news says, as a key writes it: the words, the
// cover and the pictures with where they are from, the sources, the facts
// for the editor to check (numbers, dates, names), and whether AI wrote it.
type OpsNewsWords struct {
	Title   string          `json:"title"`
	Dek     string          `json:"dek"`
	Body    []NewsBlock     `json:"body"`
	Impact  []string        `json:"impact"`
	Cover   *NewsCover      `json:"cover"`
	Sources []NewsSourceRef `json:"sources"`
	LinkURL string          `json:"link_url"`
	// AI: a model wrote it (YY75): the desk says "AI 初稿", the editor checks
	// each fact before it goes out
	AI    bool     `json:"ai"`
	Facts []string `json:"facts"`
	// Refs: the material it was written from, for the editor and the check
	// that it is not copied; never shown
	Refs string `json:"refs"`
}

// OpsNewsIn is a draft as a key writes it (YY72): its kind (report, brief,
// repost a licensed copy, link), the section by its code, where it is of,
// and the responsible editor by their slug, who signs it and puts it out.
type OpsNewsIn struct {
	OpsNewsWords
	Kind      string   `json:"kind"`
	Lang      string   `json:"lang"`
	Section   string   `json:"section"`
	Scope     string   `json:"scope"`
	Country   string   `json:"country"`
	PlazaID   int64    `json:"plaza_id"`
	Editor    string   `json:"editor"`
	LicenseID int64    `json:"license_id"`
	Sensitive []string `json:"sensitive"`
	// LeadID: the inbox's lead it writes up (POST /news/leads answered it)
	LeadID int64  `json:"lead_id"`
	Ref    string `json:"ref"`
	// Rev: PUT says the save it read; 0 does not ask
	Rev int `json:"rev"`
}

// OpsNewsUpdateIn is a 修改稿 of a news out (YY73): what it says now, and
// whether a fact changed, said then in a correction at its end.
type OpsNewsUpdateIn struct {
	OpsNewsWords
	FactChanged bool   `json:"fact_changed"`
	Correction  string `json:"correction"`
	Note        string `json:"note"`
}

// words checks what any news of the key says: every picture says where it
// is from (YY76).
func (w *OpsNewsWords) check() error {
	if c := w.Cover; c != nil && c.URL != "" {
		switch {
		case !slices.Contains(newsCreditKinds, c.CreditKind):
			return OpenFieldError("cover.credit_kind", "where the cover is from: "+strings.Join(newsCreditKinds, ", "))
		case strings.TrimSpace(c.Credit) == "" && c.CreditKind != "own" && c.CreditKind != "title":
			return OpenFieldError("cover.credit", "whose the cover is (its credit)")
		}
	}
	for i, b := range w.Body {
		if b.T == "img" && strings.TrimSpace(b.Credit) == "" {
			return OpenFieldError(fmt.Sprintf("body[%d].credit", i), "where the picture is from")
		}
	}
	if len(w.Facts) > newsFactsMax {
		return OpenFieldError("facts", fmt.Sprintf("at most %d", newsFactsMax))
	}
	return nil
}

// put writes the words into a news: the facts are the editor's to tick, as
// are the boxes before it goes out.
func (w *OpsNewsWords) put(in *NewsIn) {
	in.Title, in.Dek, in.Body, in.Impact, in.Cover, in.Sources, in.LinkURL = w.Title, w.Dek, w.Body, w.Impact, w.Cover, w.Sources, w.LinkURL
	in.UsedAI = w.AI
	in.Facts = []NewsFact{}
	for _, f := range w.Facts {
		in.Facts = append(in.Facts, NewsFact{X: f})
	}
	in.Checks = map[string]bool{}
	in.Refs = w.Refs
}

type opsNewsEditor struct {
	UserID int64
	Slug   string
	Name   string
	Review bool
}

func (e *opsNewsEditor) desk() NewsDesk { return NewsDesk{UserID: e.UserID, Review: e.Review} }

func opsNewsEditorOf(ctx context.Context, q Querier, slug string) (*opsNewsEditor, error) {
	e := &opsNewsEditor{}
	err := q.QueryRow(ctx, `SELECT e.user_id, e.slug, e.name, e.can_review FROM news_editors e JOIN users u ON u.id = e.user_id
		WHERE e.slug = $1 AND e.active AND u.active`, strings.TrimSpace(slug)).Scan(&e.UserID, &e.Slug, &e.Name, &e.Review)
	if isNoRows(err) {
		return nil, OpenFieldError("editor", "the slug of a news editor at work, who signs the news and puts it out (GET /news/editors)")
	}
	return e, err
}

// plan is the news as the desk keeps it, checked as the key may write it.
func (in *OpsNewsIn) plan(ctx context.Context, q Querier) (*NewsIn, *opsNewsEditor, error) {
	if err := in.check(); err != nil {
		return nil, nil, err
	}
	if in.Kind == "" {
		in.Kind = "report"
	}
	switch {
	case !slices.Contains(newsKinds, in.Kind):
		return nil, nil, OpenFieldError("kind", "report, brief, repost (a licensed copy) or link")
	case (in.Kind == "report" || in.Kind == "brief") && len(in.Sources) == 0:
		// as the desk's kinds say (docs/NEWS_DESIGN.md §4.1)
		return nil, nil, OpenFieldError("sources", "a report or a brief names at least one source")
	case in.Kind == "repost" && in.LicenseID == 0:
		return nil, nil, OpenFieldError("license_id", "a licensed copy names its licence (GET /news/sources)")
	case in.Kind == "link" && (strings.TrimSpace(in.LinkURL) == "" || strings.TrimSpace(in.Dek) == ""):
		return nil, nil, OpenFieldError("link_url", "a link is its title, one sentence (dek) and the original's address")
	case in.Kind == "link" && len(in.Body) > 0:
		return nil, nil, OpenFieldError("body", "a link has no text: its title, one sentence (dek) and the original's address")
	}
	e, err := opsNewsEditorOf(ctx, q, in.Editor)
	if err != nil {
		return nil, nil, err
	}
	var sec int64
	err = q.QueryRow(ctx, `SELECT id FROM news_sections WHERE code = $1 AND active`, strings.TrimSpace(in.Section)).Scan(&sec)
	if isNoRows(err) {
		return nil, nil, OpenFieldError("section", "the code of a section in use (GET /news/sections)")
	}
	if err != nil {
		return nil, nil, err
	}
	if in.Kind == "repost" {
		lic, err := newsLicOf(ctx, q, in.LicenseID)
		if err != nil {
			return nil, nil, err
		}
		if !lic.usable(time.Now()) {
			return nil, nil, OpenFieldError("license_id", "a licence in force of the full text (GET /news/sources)")
		}
	}
	n := &NewsIn{Kind: in.Kind, Lang: firstOf(in.Lang, "zh"), SectionID: sec, Scope: in.Scope, Country: in.Country, PlazaID: in.PlazaID,
		LicenseID: in.LicenseID, Sensitive: in.Sensitive, Weight: "normal"}
	in.OpsNewsWords.put(n)
	return n, e, nil
}

// OpsNewsOut is a news the key wrote, and where it stands.
type OpsNewsOut struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Title  string `json:"title"`
	Editor string `json:"editor"`
	// EditorName signs it
	EditorName string `json:"editor_name"`
	Rev        int    `json:"rev"`
	// Taken: an editor saved it since the key did: it is theirs now
	Taken bool `json:"taken"`
	// Missing: what it lacks to go out, as the desk says; the boxes and
	// the facts are the editor's to tick
	Missing []string `json:"missing"`
	AI      bool     `json:"ai"`
	// Pending: a 修改稿 waits; PendingOps: the key's; PendingReview: it
	// waits for a reviewer
	Pending       bool       `json:"pending"`
	PendingOps    bool       `json:"pending_ops,omitempty"`
	PendingReview bool       `json:"pending_review,omitempty"`
	Link          string     `json:"link,omitempty"`
	LeadID        int64      `json:"lead_id,omitempty"`
	Ref           string     `json:"ref,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	PublishedAt   *time.Time `json:"published_at,omitempty"`
	// Existing: its ref was written before; this is that news
	Existing bool `json:"existing,omitempty"`
	// KeyID, Key: the key that wrote it (the back office's list)
	KeyID int64  `json:"key_id,omitempty"`
	Key   string `json:"key,omitempty"`
}

const opsNewsCols = `n.id, n.kind, n.status, n.title, coalesce(e.slug, ''), coalesce(e.name, ''), n.rev, n.ops_rev IS NOT DISTINCT FROM n.rev,
	n.used_ai, n.pending IS NOT NULL AND n.status = 'published', n.status = 'published' AND (n.pending->>'ops_key') IS NOT NULL,
	n.pending_review AND n.status = 'published', coalesce(n.lead_id, 0),
	coalesce((SELECT r.ref FROM ops_refs r WHERE r.key_id = n.ops_key_id AND r.kind = 'news' AND r.object_id = n.id LIMIT 1), ''),
	n.created_at, n.updated_at, n.published_at, n.ops_key_id, coalesce(k.name, '')`

const opsNewsFrom = ` FROM news_articles n LEFT JOIN news_editors e ON e.user_id = n.author_id LEFT JOIN ops_keys k ON k.id = n.ops_key_id`

func (a *App) scanOpsNews(ctx context.Context, r pgx.Row) (*OpsNewsOut, error) {
	x := &OpsNewsOut{}
	var same bool
	if err := r.Scan(&x.ID, &x.Kind, &x.Status, &x.Title, &x.Editor, &x.EditorName, &x.Rev, &same, &x.AI, &x.Pending, &x.PendingOps,
		&x.PendingReview, &x.LeadID, &x.Ref, &x.CreatedAt, &x.UpdatedAt, &x.PublishedAt, &x.KeyID, &x.Key); err != nil {
		return nil, err
	}
	x.Taken = !same
	x.Missing = []string{}
	if x.Status == "published" {
		x.Link = fmt.Sprintf("/news/%d", x.ID)
	}
	return x, nil
}

// opsNewsOf is a news of the key, with what it lacks.
func (a *App) opsNewsOf(ctx context.Context, q Querier, key *OpsKey, id int64) (*OpsNewsOut, error) {
	var keyID int64
	if key != nil {
		keyID = key.ID
	}
	x, err := a.scanOpsNews(ctx, q.QueryRow(ctx, `SELECT `+opsNewsCols+opsNewsFrom+` WHERE n.id = $1 AND n.ops_key_id IS NOT NULL
		AND ($2::bigint = 0 OR n.ops_key_id = $2)`, id, keyID))
	if isNoRows(err) {
		return nil, errOpsNewsNotFound
	}
	if err != nil {
		return nil, err
	}
	if x.Status == "draft" {
		if x.Missing, err = a.newsMissingOfTx(ctx, q, x.ID); err != nil {
			return nil, err
		}
	}
	if key != nil {
		x.KeyID, x.Key = 0, ""
	}
	return x, nil
}

// OpsNewsOf is one news the key wrote.
func (a *App) OpsNewsOf(ctx context.Context, key *OpsKey, id int64) (*OpsNewsOut, error) {
	return a.opsNewsOf(ctx, a.DB, key, id)
}

// OpsNewsList lists the news the key wrote, newest first; status= one
// state; before: the last one read, for the next page.
func (a *App) OpsNewsList(ctx context.Context, key *OpsKey, status string, before int64, offset int) ([]*OpsNewsOut, bool, error) {
	return a.opsNewsList(ctx, key.ID, status, before, offset)
}

// AdminOpsNews lists the news every key wrote (冷启动 › 运营内容), or one key's.
func (a *App) AdminOpsNews(ctx context.Context, keyID int64, status string, before int64) ([]*OpsNewsOut, bool, error) {
	return a.opsNewsList(ctx, keyID, status, before, 0)
}

func (a *App) opsNewsList(ctx context.Context, keyID int64, status string, before int64, offset int) ([]*OpsNewsOut, bool, error) {
	if status != "" && !slices.Contains([]string{"draft", "review", "scheduled", "published", "removed"}, status) {
		return nil, false, OpenFieldError("status", "draft, review, scheduled, published or removed")
	}
	out := []*OpsNewsOut{}
	err := rowsEach(ctx, a.DB, `SELECT `+opsNewsCols+opsNewsFrom+` WHERE n.ops_key_id IS NOT NULL AND ($1::bigint = 0 OR n.ops_key_id = $1)
		AND ($2 = '' OR n.status = $2) AND ($5::bigint = 0 OR n.id < $5) ORDER BY n.id DESC LIMIT $3 OFFSET $4`,
		[]any{keyID, status, opsNewsPage + 1, max(offset, 0), before},
		func(r pgx.Rows) error {
			x, err := a.scanOpsNews(ctx, r)
			if err == nil {
				out = append(out, x)
			}
			return err
		})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > opsNewsPage
	if more {
		out = out[:opsNewsPage]
	}
	// what each draft lacks, as reading one says (review bea0966 F29-6: every
	// one of the list was "ready")
	for _, x := range out {
		if x.Status == "draft" {
			if x.Missing, err = a.newsMissingOfTx(ctx, a.DB, x.ID); isNoRows(err) || err == ErrNotFound {
				x.Missing = []string{} // gone meanwhile
			} else if err != nil {
				return nil, false, err
			}
		}
	}
	return out, more, nil
}

// opsNewsNote writes in the news's notes what the key did (YY78), @-ing
// its editor: their menu says so until they open it.
func opsNewsNote(ctx context.Context, tx pgx.Tx, id int64, kind string, key *OpsKey, editor int64) error {
	var note int64
	if err := tx.QueryRow(ctx, `INSERT INTO news_notes (article_id, kind, body) VALUES ($1, $2, $3) RETURNING id`, id, kind, firstRunes(key.Name, newsNoteMax)).
		Scan(&note); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO news_note_reads (note_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, note, editor)
	return err
}

// opsNewsRef is the news its ref was written as before (YY8), nil when
// none, or when an editor deleted that draft since: it is written anew then
// (review bea0966 B54b-20).
func (a *App) opsNewsRef(ctx context.Context, q Querier, key *OpsKey, ref string) (*OpsNewsOut, error) {
	if ref == "" {
		return nil, nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT object_id FROM ops_refs WHERE key_id = $1 AND kind = 'news' AND ref = $2`, key.ID, ref).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	x, err := a.opsNewsOf(ctx, q, key, id)
	if err == errOpsNewsNotFound {
		return nil, nil
	}
	if err == nil {
		x.Existing = true
	}
	return x, err
}

// OpsCreateNews writes a draft for its editor (YY72, YY74): it waits in
// their 待我复核 · 来自接口; nothing goes out until they put it out. The
// same ref again answers the draft it wrote (Existing).
func (a *App) OpsCreateNews(ctx context.Context, key *OpsKey, in OpsNewsIn) (*OpsNewsOut, error) {
	in.Ref = strings.TrimSpace(in.Ref)
	if runes(in.Ref) > 100 {
		return nil, OpenFieldError("ref", "at most 100 characters")
	}
	if x, err := a.opsNewsRef(ctx, a.DB, key, in.Ref); err != nil || x != nil {
		return x, err
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off {
		return nil, errOpsOff
	}
	var out *OpsNewsOut
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_news'), 0)`); err != nil {
			return err
		}
		// the same ref sent twice at once: the other went in first (B54b-13)
		if x, err := a.opsNewsRef(ctx, tx, key, in.Ref); err != nil || x != nil {
			out = x
			return err
		}
		var today int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM news_articles WHERE ops_key_id IS NOT NULL AND created_at >= `+opsDayStart).Scan(&today); err != nil {
			return err
		}
		if today >= rules.NewsDraftDay {
			return errOpsLimit("news_draft_day", rules.NewsDraftDay)
		}
		n, e, err := in.plan(ctx, tx)
		if err != nil {
			return err
		}
		if in.LeadID != 0 {
			var status string
			var article int64
			err := tx.QueryRow(ctx, `SELECT l.status, coalesce((SELECT a.id FROM news_articles a WHERE a.id = l.article_id AND a.status <> 'removed'), 0)
				FROM news_leads l WHERE l.id = $1 FOR UPDATE OF l`, in.LeadID).Scan(&status, &article)
			switch {
			case isNoRows(err):
				return OpenFieldError("lead_id", "a lead of the inbox")
			case err != nil:
				return err
			case status == "merged":
				return Err(http.StatusConflict, "LEAD_MERGED", "this lead was put into another")
			case article != 0:
				return ErrD(http.StatusConflict, "LEAD_WRITTEN", "this lead was written up already", map[string]any{"article_id": article})
			}
		}
		id, err := a.saveNewsTx(ctx, tx, e.desk(), 0, *n)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET ops_key_id = $2, ops_rev = rev, lead_id = nullif($3, 0) WHERE id = $1`, id, key.ID, in.LeadID); err != nil {
			return err
		}
		if in.LeadID != 0 {
			if _, err := tx.Exec(ctx, `UPDATE news_leads SET status = 'written', article_id = $2, handled_by = $3, updated_at = now() WHERE id = $1`,
				in.LeadID, id, e.UserID); err != nil {
				return err
			}
		}
		if in.Ref != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO ops_refs (key_id, kind, ref, object_id) VALUES ($1, 'news', $2, $3)
				ON CONFLICT (key_id, kind, ref) DO UPDATE SET object_id = EXCLUDED.object_id, created_at = now()`, key.ID, in.Ref, id); err != nil {
				return err
			}
		}
		if err := opsNewsNote(ctx, tx, id, "ops_create", key, e.UserID); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "news.create", Kind: "news", ObjectID: id, Ref: in.Ref,
			Detail: map[string]any{"kind": n.Kind, "title": n.Title, "editor": e.Slug, "ai": n.UsedAI, "lead": in.LeadID}}); err != nil {
			return err
		}
		out, err = a.opsNewsOf(ctx, tx, key, id)
		return err
	})
	return out, err
}

// opsNewsMine is a news of the key, locked: one an editor is writing in
// now is theirs for the while.
func (a *App) opsNewsMine(ctx context.Context, tx pgx.Tx, key *OpsKey, id int64) (*newsRow, *int, error) {
	// the save it was read at, with the row held: two of the key's at once
	// read the one before and the other's (review bea0966 B54b-16)
	var opsRev *int
	err := tx.QueryRow(ctx, `SELECT ops_rev FROM news_articles WHERE id = $1 AND ops_key_id = $2 FOR UPDATE`, id, key.ID).Scan(&opsRev)
	if isNoRows(err) {
		return nil, nil, errOpsNewsNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	n, err := loadNews(ctx, tx, id, true)
	if err != nil {
		return nil, nil, err
	}
	if n.lockedBy(0) != 0 {
		return nil, nil, a.errNewsLocked(ctx, tx, n)
	}
	return n, opsRev, nil
}

// OpsSaveNews changes a draft of the key while nobody on the desk saved it
// since (then it is theirs: NEWS_TAKEN). A news out takes a 修改稿 instead.
func (a *App) OpsSaveNews(ctx context.Context, key *OpsKey, id int64, in OpsNewsIn) (*OpsNewsOut, error) {
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off {
		return nil, errOpsOff
	}
	var out *OpsNewsOut
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		was, opsRev, err := a.opsNewsMine(ctx, tx, key, id)
		if err != nil {
			return err
		}
		switch {
		case was.Status == "published":
			return errOpsNewsOut
		case was.Status != "draft":
			return errOpsNewsWithDesk
		case opsRev == nil || *opsRev != was.Rev:
			return errOpsNewsTaken
		case in.Rev != 0 && in.Rev != was.Rev:
			return errNewsChanged(was)
		}
		n, e, err := in.plan(ctx, tx)
		if err != nil {
			return err
		}
		if e.UserID != was.AuthorID {
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET author_id = $2 WHERE id = $1`, id, e.UserID); err != nil {
				return err
			}
		}
		if _, err := a.saveNewsTx(ctx, tx, e.desk(), id, *n); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET ops_rev = rev WHERE id = $1`, id); err != nil {
			return err
		}
		if err := opsNewsNote(ctx, tx, id, "ops_edit", key, e.UserID); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "news.edit", Kind: "news", ObjectID: id,
			Detail: map[string]any{"title": n.Title, "editor": e.Slug, "ai": n.UsedAI}}); err != nil {
			return err
		}
		out, err = a.opsNewsOf(ctx, tx, key, id)
		return err
	})
	return out, err
}

// OpsUpdateNews sends a 修改稿 of a news of the key that is out (YY73): what
// is out stays until its editor looks and puts it out (更新), with the
// correction at its end when a fact changed. A 修改稿 of the key's waiting
// is replaced; an editor's is theirs to finish (PENDING_EXISTS).
func (a *App) OpsUpdateNews(ctx context.Context, key *OpsKey, id int64, in OpsNewsUpdateIn) (*OpsNewsOut, error) {
	in.Correction, in.Note = strings.TrimSpace(in.Correction), strings.TrimSpace(in.Note)
	switch {
	case in.FactChanged && in.Correction == "":
		return nil, OpenFieldError("correction", "a fact changed: say what, it goes at the news's end")
	case runes(in.Correction) > 300 || runes(in.Note) > 300:
		return nil, OpenFieldError("correction", "the correction and the note are at most 300 characters")
	case !in.FactChanged:
		in.Correction = ""
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off {
		return nil, errOpsOff
	}
	var out *OpsNewsOut
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		n, _, err := a.opsNewsMine(ctx, tx, key, id)
		if err != nil {
			return err
		}
		switch {
		case n.Status == "draft":
			return errOpsNewsDraft
		case n.Status != "published":
			return errOpsNewsWithDesk
		case n.PendingReview:
			return errNewsPendingWait
		case n.Pending != nil && (n.Pending.OpsKey == 0 || n.PendingByID != 0):
			// an editor's, or the key's one saved since: what they wrote and
			// ticked is theirs (review bea0966 B54b-3)
			return errOpsNewsPending
		}
		w := n.in()
		in.OpsNewsWords.put(&w)
		if err := a.cleanNews(ctx, tx, &w); err != nil {
			return err
		}
		p, live := pendingOf(&w, nil), n.liveWords()
		if jsonSame([]any{p.Title, p.Dek, p.Body, p.Impact, p.Cover, p.Sources, p.LinkURL},
			[]any{live.Title, live.Dek, live.Body, live.Impact, live.Cover, live.Sources, live.LinkURL}) {
			return errOpsNewsSame
		}
		p.FactChanged, p.Correction, p.Note, p.OpsKey = in.FactChanged, in.Correction, in.Note, key.ID
		pj, _ := json.Marshal(p)
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET pending = $2, pending_by = NULL, pending_at = now(), pending_review = false,
				rev = rev + 1, updated_at = now() WHERE id = $1`, id, pj); err != nil {
			return err
		}
		if strings.TrimSpace(w.Refs) != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO news_refs (article_id, text) VALUES ($1, $2)
				ON CONFLICT (article_id) DO UPDATE SET text = EXCLUDED.text, updated_at = now()`, id, w.Refs); err != nil {
				return err
			}
		}
		if err := opsNewsNote(ctx, tx, id, "ops_update", key, n.AuthorID); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "news.update", Kind: "news", ObjectID: id,
			Detail: map[string]any{"title": w.Title, "fact_changed": in.FactChanged, "correction": in.Correction, "ai": w.UsedAI}}); err != nil {
			return err
		}
		out, err = a.opsNewsOf(ctx, tx, key, id)
		return err
	})
	return out, err
}

// ---- the accounts' comments under the news (YY27–YY33) ----

// opsNewsCommentRoom is what an account of the platform may write under a
// news, asked inside AddNewsComment with the news locked: as under a post,
// one comment of its own and three of every account's, answers only to one
// who answered it, and its day's numbers with its comments under posts.
func opsNewsCommentRoom(ctx context.Context, tx pgx.Tx, accountID, articleID, replyTo int64) error {
	rules, err := readOpsRules(ctx, tx)
	if err != nil {
		return err
	}
	if rules.Off {
		return errOpsOff
	}
	var mine, all int
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM news_comments WHERE article_id=$2 AND customer_id=$1 AND parent_id IS NULL AND status NOT IN ('deleted', 'removed')),
			(SELECT count(*) FROM news_comments c JOIN customers o ON o.id = c.customer_id AND o.ops_at IS NOT NULL
				WHERE c.article_id=$2 AND c.parent_id IS NULL AND c.status NOT IN ('deleted', 'removed'))`, accountID, articleID).Scan(&mine, &all); err != nil {
		return err
	}
	if err := opsCommentPace(ctx, tx, rules, accountID); err != nil {
		return err
	}
	if replyTo == 0 {
		if mine >= 1 {
			return ErrD(http.StatusConflict, "OPS_ONE_HERE", "an account writes one comment of its own under a news", map[string]any{"limit": "account_post"})
		}
		if all >= rules.CommentPost {
			return ErrD(http.StatusConflict, "OPS_ENOUGH_HERE", fmt.Sprintf("the platform's accounts write at most %d comments under a news", rules.CommentPost),
				map[string]any{"limit": "post_all", "max": rules.CommentPost})
		}
		return nil
	}
	var answered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_comments c
			LEFT JOIN news_comments r ON r.id = c.reply_to LEFT JOIN news_comments t ON t.id = c.parent_id
		WHERE c.id=$2 AND c.article_id=$3 AND coalesce(c.customer_id, 0) <> $1 AND (r.customer_id = $1 OR (t.customer_id = $1 AND c.reply_to = t.id)))`,
		accountID, replyTo, articleID).Scan(&answered); err != nil {
		return err
	}
	if !answered {
		return ErrD(http.StatusForbidden, "OPS_REPLY_RULE", "an account of the platform answers only one who answered it", map[string]any{"field": "reply_to"})
	}
	return nil
}

// OpsNewsCommentIn is a comment under a news written as an account.
type OpsNewsCommentIn struct {
	OpsCommentIn
	NewsID int64 `json:"news_id"`
}

// OpsNewsComment writes a comment under a news as an account of the
// platform: through the community's checks and the news's own (its
// comments open, read first where the news says so).
func (a *App) OpsNewsComment(ctx context.Context, key *OpsKey, in OpsNewsCommentIn) (*SavedComment, error) {
	if in.NewsID <= 0 {
		return nil, OpenFieldError("news_id", "a news that is out")
	}
	o, _, err := a.opsWriter(ctx, a.DB, key, in.AccountID)
	if err != nil {
		return nil, err
	}
	saved, err := a.AddNewsComment(ctx, o.ID, in.NewsID, CommentIn{Body: in.Body, Lang: in.Lang, ReplyTo: in.ReplyTo, Anyway: in.Anyway})
	if err != nil {
		return nil, err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "news_comment.create", Kind: "news_comment", ObjectID: saved.ID,
		PlazaID: o.PlazaID, Detail: map[string]any{"news_id": in.NewsID, "reply_to": in.ReplyTo, "status": saved.Status}}, nil)
	return saved, nil
}

// OpsDeleteNewsComment takes down a comment under a news one of the key's
// accounts wrote.
func (a *App) OpsDeleteNewsComment(ctx context.Context, key *OpsKey, id int64) error {
	var who int64
	err := a.DB.QueryRow(ctx, `SELECT c.customer_id FROM news_comments c JOIN customers o ON o.id = c.customer_id AND o.ops_at IS NOT NULL
		WHERE c.id=$1`, id).Scan(&who)
	if isNoRows(err) {
		return errNewsCommentNotFound
	} else if err != nil {
		return err
	}
	o, err := a.OpsAccountOf(ctx, key, who)
	if err != nil {
		return errNewsCommentNotFound
	}
	if err := a.DeleteMyNewsComment(ctx, o.ID, id); err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "news_comment.delete", Kind: "news_comment", ObjectID: id, PlazaID: o.PlazaID}, nil)
	return nil
}

// OpsNewsComments reads a news's comments as a customer signed in reads
// them: as one of the key's accounts (as), or as nobody in particular.
func (a *App) OpsNewsComments(ctx context.Context, key *OpsKey, newsID, as int64, offset int, lang string) (*NewsCommentsPage, error) {
	v := NewsViewer{Lang: firstOf(lang, "zh")}
	if as != 0 {
		o, err := a.OpsAccountOf(ctx, key, as)
		if err != nil {
			return nil, err
		}
		v.CustomerID, v.PlazaID = o.ID, o.PlazaID
	}
	return a.NewsComments(ctx, v, newsID, "new", offset)
}
