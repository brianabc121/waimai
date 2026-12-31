package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 新闻 (docs/NEWS_DESIGN.md), the first batch (§13): the platform's editors
// write the news in their own words from sources they name, a second editor
// looks at the sensitive ones (Q6), and the news go out; customers read,
// find them useful, save, comment and pass them on; search engines read
// the pages. The news sell nothing: no price, coupon or order is read or
// worked out here (§12).
//
// This file: who works on the news (the desk), the sections, the sources and
// the pictures. The articles are in news_write.go, what customers read in
// news_read.go, the comments in news_comments.go, the pages search engines
// read in news_seo.go.

const (
	// newsPublisher is the name of the publication (Q11)
	newsPublisher   = "河马新闻"
	newsPublisherEn = "Hippo News"
	// newsDeskName signs what an administrator without a byline wrote
	newsDeskName = "河马新闻编辑部"
)

// ---- the desk ----

// NewsEditorRole is a user's place on the news desk (§6.10): the byline,
// the author page, and whether they may review.
type NewsEditorRole struct {
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Review bool   `json:"can_review"`
}

// loadNewsRole reads a user's byline; nil when they have none.
func loadNewsRole(ctx context.Context, q Querier, userID int64) (*NewsEditorRole, error) {
	r := &NewsEditorRole{}
	err := q.QueryRow(ctx, `SELECT name, slug, can_review FROM news_editors WHERE user_id=$1 AND active`, userID).Scan(&r.Name, &r.Slug, &r.Review)
	if isNoRows(err) {
		return nil, nil
	}
	return r, err
}

// NewsDesk is who works on the news: a platform administrator, or a news
// editor, who sees the news only (§6.10, §10).
type NewsDesk struct {
	UserID int64
	// Admin: a platform administrator, who may do everything here
	Admin bool
	// Review: an editor who may review sensitive news, push, take down
	// another's news and run the sections
	Review bool
	IP     string
}

// NewsDeskOf is the desk of a signed-in user: nil when they are neither an
// administrator nor a news editor.
func NewsDeskOf(u *User, ip string) *NewsDesk {
	if u == nil {
		return nil
	}
	switch {
	case u.IsPlatformAdmin:
		return &NewsDesk{UserID: u.ID, Admin: true, Review: true, IP: ip}
	case u.NewsEditor != nil:
		return &NewsDesk{UserID: u.ID, Review: u.NewsEditor.Review, IP: ip}
	}
	return nil
}

func (d NewsDesk) actor() AdminActor { return AdminActor{ID: d.UserID, IP: d.IP} }

// lead says the desk member may review, push and run the desk (§6.10).
func (d NewsDesk) lead() bool { return d.Admin || d.Review }

var errNewsLead = Err(http.StatusForbidden, "NEWS_REVIEWER_ONLY", "only an editor who may review, or an administrator, may do this")

// ---- editors (§6.10) ----

// NewsEditor is a byline, for the administrators' page "新闻编辑".
type NewsEditor struct {
	UserID    int64      `json:"user_id"`
	Username  string     `json:"username"`
	Name      string     `json:"name"`
	Slug      string     `json:"slug"`
	Bio       string     `json:"bio"`
	Avatar    string     `json:"avatar"`
	Review    bool       `json:"can_review"`
	Active    bool       `json:"active"`
	Admin     bool       `json:"admin"`
	Articles  int        `json:"articles"`
	CreatedAt time.Time  `json:"created_at"`
	LastLogin *time.Time `json:"last_login_at,omitempty"`
	// TwoStep: two-step sign-in is set up (docs/SECURITY_DESIGN.md SEC-6)
	TwoStep bool `json:"two_step"`
}

// NewsEditorIn is an editor added or changed.
type NewsEditorIn struct {
	// Username signs a new editor in; empty with Self gives the administrator
	// who asks a byline of their own
	Username string `json:"username"`
	Self     bool   `json:"self"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Bio      string `json:"bio"`
	Avatar   string `json:"avatar"`
	Review   bool   `json:"can_review"`
	Active   *bool  `json:"active"`
}

var newsSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

func (in *NewsEditorIn) clean() error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Bio = strings.TrimSpace(in.Bio)
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 30:
		return ErrValidation("the byline is 1 to 30 characters")
	case !newsSlugRe.MatchString(in.Slug):
		return ErrValidation("the author page's address is 2 to 40 of a-z, 0-9 and -")
	case utf8.RuneCountInString(in.Bio) > 300:
		return ErrValidation("the introduction is at most 300 characters")
	}
	return nil
}

// cleanEditor is clean, and the picture is one of the news's own.
func (a *App) cleanEditor(in *NewsEditorIn) error {
	if err := in.clean(); err != nil {
		return err
	}
	if in.Avatar != "" && a.newsImageToken(in.Avatar) == "" {
		return ErrValidation("the picture is not one uploaded here")
	}
	return nil
}

func newsSlugTaken(err error) error {
	if isUnique(err, "news_editors_slug_key") {
		return Err(http.StatusConflict, "SLUG_TAKEN", "another editor has this author page")
	}
	return err
}

// NewsEditors lists the bylines, the inactive ones last.
func (a *App) NewsEditors(ctx context.Context) ([]NewsEditor, error) {
	rows, err := a.DB.Query(ctx, `SELECT e.user_id, u.username, e.name, e.slug, e.bio, e.avatar, e.can_review, e.active AND u.active,
			u.is_platform_admin, (SELECT count(*) FROM news_articles n WHERE n.author_id = e.user_id AND n.status = 'published'),
			e.created_at, u.last_login_at, u.totp_on_at IS NOT NULL
		FROM news_editors e JOIN users u ON u.id = e.user_id ORDER BY (e.active AND u.active) DESC, e.created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsEditor, error) {
		var e NewsEditor
		return e, r.Scan(&e.UserID, &e.Username, &e.Name, &e.Slug, &e.Bio, &e.Avatar, &e.Review, &e.Active, &e.Admin, &e.Articles,
			&e.CreatedAt, &e.LastLogin, &e.TwoStep)
	})
}

// CreateNewsEditor adds a news editor: an account that signs in to the
// platform's back office and sees the news only. Its password is answered
// once and never kept in the clear. With Self, the administrator asking gets
// a byline of their own instead.
func (a *App) CreateNewsEditor(ctx context.Context, actor AdminActor, in NewsEditorIn) (*NewsEditor, string, error) {
	if err := a.cleanEditor(&in); err != nil {
		return nil, "", err
	}
	pw := ""
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Self {
			id = actor.ID
			in.Review = true
		} else {
			name := strings.ToLower(strings.TrimSpace(in.Username))
			if !usernameRe.MatchString(name) {
				return ErrValidation("username must be 3-32 chars of a-z, 0-9, _ . -")
			}
			pw = randomPassword(14)
			hash, err := hashPassword(pw)
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name) VALUES ($1,$2,$3)
				ON CONFLICT (username) DO NOTHING RETURNING id`, name, hash, in.Name).Scan(&id)
			if isNoRows(err) {
				return Err(http.StatusConflict, "USERNAME_TAKEN", "username already exists")
			}
			if err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO news_editors (user_id, name, slug, bio, avatar, can_review, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			id, in.Name, in.Slug, in.Bio, in.Avatar, in.Review, actor.ID)
		if isUnique(err, "news_editors_pkey") {
			return Err(http.StatusConflict, "EDITOR_EXISTS", "this account has a byline already")
		}
		if err != nil {
			return newsSlugTaken(err)
		}
		return adminAudit(ctx, tx, actor, "news.editor_add", "user", id, map[string]any{"slug": in.Slug, "can_review": in.Review, "self": in.Self})
	})
	if err != nil {
		return nil, "", err
	}
	list, err := a.NewsEditors(ctx)
	if err != nil {
		return nil, "", err
	}
	for i := range list {
		if list[i].UserID == id {
			return &list[i], pw, nil
		}
	}
	return nil, pw, ErrNotFound
}

// SaveNewsEditor changes a byline, what it may do, or switches the editor
// off: an editor switched off is signed out at once.
func (a *App) SaveNewsEditor(ctx context.Context, actor AdminActor, userID int64, in NewsEditorIn) error {
	if err := a.cleanEditor(&in); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var admin, was bool
		err := tx.QueryRow(ctx, `SELECT u.is_platform_admin, e.active FROM news_editors e JOIN users u ON u.id = e.user_id WHERE e.user_id=$1 FOR UPDATE OF e`,
			userID).Scan(&admin, &was)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		active := was
		if in.Active != nil {
			active = *in.Active
		}
		if admin {
			in.Review = true // an administrator may do everything anyway
		}
		if _, err := tx.Exec(ctx, `UPDATE news_editors SET name=$2, slug=$3, bio=$4, avatar=$5, can_review=$6, active=$7 WHERE user_id=$1`,
			userID, in.Name, in.Slug, in.Bio, in.Avatar, in.Review, active); err != nil {
			return newsSlugTaken(err)
		}
		if !admin {
			if _, err := tx.Exec(ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, userID, in.Name); err != nil {
				return err
			}
			// the account itself follows only a change of the byline's
			// switch, and only an account that is an editor alone: saving a
			// name does not let one stopped elsewhere in again, nor does a
			// byline stop someone's work at a store (review 5b80f72 B26-9)
			if active != was {
				tag, err := tx.Exec(ctx, `UPDATE users SET active=$2 WHERE id=$1
					AND NOT EXISTS (SELECT 1 FROM user_branch_roles WHERE user_id=$1)
					AND NOT EXISTS (SELECT 1 FROM merchant_roles WHERE user_id=$1)`, userID, active)
				if err != nil {
					return err
				}
				if !active && tag.RowsAffected() > 0 {
					if err := endAllSessions(ctx, tx, userID); err != nil {
						return err
					}
				}
			}
		}
		return adminAudit(ctx, tx, actor, "news.editor_save", "user", userID, map[string]any{"slug": in.Slug, "can_review": in.Review, "active": active})
	})
}

// ResetNewsEditorPassword gives an editor a new password, answered once,
// and signs them out everywhere.
func (a *App) ResetNewsEditorPassword(ctx context.Context, actor AdminActor, userID int64) (string, error) {
	pw := randomPassword(14)
	hash, err := hashPassword(pw)
	if err != nil {
		return "", err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users u SET password_hash=$2 FROM news_editors e
			WHERE u.id = e.user_id AND u.id=$1 AND NOT u.is_platform_admin`, userID, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := endAllSessions(ctx, tx, userID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "news.editor_password", "user", userID, nil)
	})
	return pw, err
}

// ---- sections (§5.2, §6.6, Q2) ----

// NewsSection is a section of the news.
type NewsSection struct {
	ID          int64             `json:"id"`
	Code        string            `json:"code"`
	Name        string            `json:"name"`
	Names       map[string]string `json:"names"`
	Sort        int               `json:"sort"`
	Scope       string            `json:"scope"` // country, global
	Alert       bool              `json:"alert"`
	CommentMode string            `json:"comment_mode"`
	Review      bool              `json:"review"`
	InFeed      bool              `json:"in_feed"`
	Countries   []string          `json:"countries"`
	Active      bool              `json:"active"`
	Articles    int               `json:"articles,omitempty"`
}

const newsSectionCols = `s.id, s.code, s.name, s.names, s.sort, s.scope, s.alert, s.comment_mode, s.review, s.in_feed, s.countries, s.active`

func scanNewsSection(r pgx.CollectableRow) (NewsSection, error) {
	var s NewsSection
	var names []byte
	err := r.Scan(&s.ID, &s.Code, &s.Name, &names, &s.Sort, &s.Scope, &s.Alert, &s.CommentMode, &s.Review, &s.InFeed, &s.Countries, &s.Active)
	_ = json.Unmarshal(names, &s.Names)
	if s.Names == nil {
		s.Names = map[string]string{}
	}
	if s.Countries == nil {
		s.Countries = []string{}
	}
	return s, err
}

// nameIn is the section's name in a language: the platform's own, else the
// pages' word for the sections it came with, else the Chinese.
func (s *NewsSection) nameIn(a *App, ctx context.Context, lang string) string {
	if lang == "zh" || lang == "" {
		return s.Name
	}
	if n := s.Names[lang]; n != "" {
		return n
	}
	if _, ok := sysTexts["sys.seo.nw.sec."+s.Code]; ok {
		return a.sysText(ctx, lang, "sys.seo.nw.sec."+s.Code)
	}
	if n := s.Names["en"]; n != "" {
		return n
	}
	return s.Name
}

// shownIn says the section is shown to customers of a country.
func (s *NewsSection) shownIn(cc string) bool {
	return s.Active && (len(s.Countries) == 0 || slices.Contains(s.Countries, cc))
}

// NewsSections are the sections in their order, with how many news each has;
// all: the hidden ones too. Readers' pages take newsSectionsOn.
func (a *App) NewsSections(ctx context.Context, all bool) ([]NewsSection, error) {
	return a.readNewsSections(ctx, all, true)
}

func (a *App) readNewsSections(ctx context.Context, all, count bool) ([]NewsSection, error) {
	n := `0`
	if count {
		n = `(SELECT count(*) FROM news_articles n WHERE n.section_id = s.id AND n.status = 'published')`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+newsSectionCols+`, `+n+`
		FROM news_sections s WHERE $1 OR s.active ORDER BY s.sort, s.id`, all)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsSection, error) {
		var s NewsSection
		var names []byte
		err := r.Scan(&s.ID, &s.Code, &s.Name, &names, &s.Sort, &s.Scope, &s.Alert, &s.CommentMode, &s.Review, &s.InFeed, &s.Countries,
			&s.Active, &s.Articles)
		_ = json.Unmarshal(names, &s.Names)
		if s.Names == nil {
			s.Names = map[string]string{}
		}
		if s.Countries == nil {
			s.Countries = []string{}
		}
		return s, err
	})
}

func newsSection(ctx context.Context, q Querier, id int64) (*NewsSection, error) {
	rows, err := q.Query(ctx, `SELECT `+newsSectionCols+` FROM news_sections s WHERE s.id=$1`, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanNewsSection)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

var newsSectionCodeRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

// SaveNewsSection adds a section (id 0) or changes one. Only an editor who
// may review, or an administrator, runs the sections (§6.10).
func (a *App) SaveNewsSection(ctx context.Context, d NewsDesk, id int64, in NewsSection) (int64, error) {
	defer a.PlazaChanged()
	if !d.lead() {
		return 0, errNewsLead
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 12:
		return 0, ErrValidation("a section's name is 1 to 12 characters")
	case !newsSectionCodeRe.MatchString(in.Code):
		return 0, ErrValidation("a section's code is 2 to 31 of a-z, 0-9 and -")
	case in.Scope != "country" && in.Scope != "global":
		return 0, ErrValidation("a section is of a country or of everywhere")
	case !slices.Contains([]string{"open", "review", "off"}, in.CommentMode):
		return 0, ErrValidation("the comments are open, reviewed or off")
	}
	names := map[string]string{}
	for k, v := range in.Names {
		if v = strings.TrimSpace(v); IsLang(k) && k != "zh" && v != "" {
			if utf8.RuneCountInString(v) > 30 {
				return 0, ErrValidation("a section's name is at most 30 characters in any language")
			}
			names[k] = v
		}
	}
	countries := []string{}
	for _, c := range in.Countries {
		c = strings.ToUpper(strings.TrimSpace(c))
		if len(c) == 2 && !slices.Contains(countries, c) {
			countries = append(countries, c)
		}
	}
	nj, _ := json.Marshal(names)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO news_sections (code, name, names, sort, scope, alert, comment_mode, review, in_feed, countries, active)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
				in.Code, in.Name, nj, in.Sort, in.Scope, in.Alert, in.CommentMode, in.Review, in.InFeed, countries, in.Active).Scan(&id)
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(ctx, `UPDATE news_sections SET code=$2, name=$3, names=$4, sort=$5, scope=$6, alert=$7, comment_mode=$8, review=$9,
				in_feed=$10, countries=$11, active=$12 WHERE id=$1`,
				id, in.Code, in.Name, nj, in.Sort, in.Scope, in.Alert, in.CommentMode, in.Review, in.InFeed, countries, in.Active)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if isUnique(err, "news_sections_code_key") {
			return Err(http.StatusConflict, "SECTION_CODE_TAKEN", "another section has this code")
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.section", "news_section", id, in)
	})
	return id, err
}

// ---- sources (§4.2) ----

// NewsSourceRow is a source in the sources' list.
type NewsSourceRow struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	URL       string     `json:"url"`
	RSS       string     `json:"rss"`
	Kind      string     `json:"kind"`
	Country   string     `json:"country"`
	PlazaID   int64      `json:"plaza_id"`
	Lang      string     `json:"lang"`
	Use       string     `json:"use"`
	Trust     string     `json:"trust"`
	EveryMin  int        `json:"every_min"`
	Status    string     `json:"status"`
	FetchedAt *time.Time `json:"fetched_at,omitempty"`
	Error     string     `json:"error,omitempty"`
	Articles  int        `json:"articles"`
	CreatedAt time.Time  `json:"created_at"`
	// the second batch (§6.5): failing since, the leads of the last week,
	// copyright complaints that held, the licence in force
	ErrorSince *time.Time `json:"error_since,omitempty"`
	Leads7     int        `json:"leads_7d"`
	Complaints int        `json:"complaints"`
	// LicenseUntil: the last day of the licence in force ("" none, "-" no end)
	LicenseUntil string `json:"license_until"`
	LicenseSoon  bool   `json:"license_soon,omitempty"`
}

var (
	newsSourceKinds  = []string{"gov", "embassy", "local", "chinese", "group", "other"}
	newsSourceUses   = []string{"link", "quote", "licensed", "public"}
	newsSourceTrusts = []string{"official", "major", "normal", "watch"}
)

// NewsSources lists the sources, by name; q looks in the name and address.
func (a *App) NewsSources(ctx context.Context, q string) ([]NewsSourceRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.name, s.url, s.rss, s.kind, s.country, coalesce(s.plaza_id, 0), s.lang, s.use_kind, s.trust,
			s.every_min, s.status, s.fetched_at, s.error,
			(SELECT count(*) FROM news_articles n WHERE n.sources @> jsonb_build_array(jsonb_build_object('source_id', s.id))), s.created_at,
			s.error_since, (SELECT count(DISTINCT i.lead_id) FROM news_feed_items i WHERE i.source_id = s.id AND i.fetched_at > now() - interval '7 days'),
			s.complaints,
			coalesce((SELECT CASE WHEN bool_or(l.ends_on IS NULL) THEN '-' ELSE to_char(max(l.ends_on), 'YYYY-MM-DD') END FROM news_licenses l
				WHERE l.source_id = s.id AND l.scope = 'full' AND l.ended_at IS NULL AND l.starts_on <= current_date
				AND (l.ends_on IS NULL OR l.ends_on >= current_date)), '')
		FROM news_sources s WHERE $1 = '' OR s.name ILIKE $1 OR s.url ILIKE $1 ORDER BY s.status = 'off', s.name LIMIT 500`, likeOrEmpty(q))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsSourceRow, error) {
		var s NewsSourceRow
		err := r.Scan(&s.ID, &s.Name, &s.URL, &s.RSS, &s.Kind, &s.Country, &s.PlazaID, &s.Lang, &s.Use, &s.Trust, &s.EveryMin, &s.Status,
			&s.FetchedAt, &s.Error, &s.Articles, &s.CreatedAt, &s.ErrorSince, &s.Leads7, &s.Complaints, &s.LicenseUntil)
		if s.LicenseUntil != "" && s.LicenseUntil != "-" {
			if t, perr := time.Parse("2006-01-02", s.LicenseUntil); perr == nil {
				s.LicenseSoon = !t.After(time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, newsLicenseDays))
			}
		}
		return s, err
	})
}

// isForeignKey says a row pointed at another that is not there.
func isForeignKey(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}

func likeOrEmpty(q string) string {
	if q = strings.TrimSpace(q); q == "" {
		return ""
	}
	return like(q)
}

// cleanWebURL keeps an address of the web: http or https, a host, at most 1000 characters.
func cleanWebURL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(s) > 1000 {
		return "", false
	}
	return u.String(), true
}

// SaveNewsSource adds a source (id 0) or changes one (§6.5). The licences
// of the second batch are an editor's who may review; the source itself
// anyone's on the desk.
func (a *App) SaveNewsSource(ctx context.Context, d NewsDesk, id int64, in NewsSourceRow) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	var ok1, ok2 bool
	in.URL, ok1 = cleanWebURL(in.URL)
	in.RSS, ok2 = cleanWebURL(in.RSS)
	if in.EveryMin == 0 {
		in.EveryMin = 15
	}
	if in.Status == "" {
		in.Status = "ok"
	}
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 60:
		return 0, ErrValidation("a source's name is 1 to 60 characters")
	case !ok1 || !ok2:
		return 0, ErrValidation("not an address of the web")
	case !slices.Contains(newsSourceKinds, in.Kind), !slices.Contains(newsSourceUses, in.Use), !slices.Contains(newsSourceTrusts, in.Trust):
		return 0, ErrValidation("unknown kind, use or trust")
	case in.Country != "" && !countryRe.MatchString(in.Country):
		return 0, ErrValidation("not a country code")
	case in.EveryMin < 5 || in.EveryMin > 120:
		return 0, ErrValidation("a source is read every 5 to 120 minutes")
	case in.Status != "ok" && in.Status != "off" && in.Status != "error":
		return 0, ErrValidation("a source is on or off")
	case in.Lang != "" && !IsLang(in.Lang) && !slices.Contains(HireLangs, in.Lang) && in.Lang != "tl" && in.Lang != "ms" && in.Lang != "id":
		return 0, ErrValidation("unknown language")
	}
	if in.Use == "licensed" && !d.lead() {
		return 0, errNewsLead
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO news_sources (name, url, rss, kind, country, plaza_id, lang, use_kind, trust, every_min, status, created_by)
				VALUES ($1,$2,$3,$4,$5,nullif($6,0),$7,$8,$9,$10,$11,$12) RETURNING id`,
				in.Name, in.URL, in.RSS, in.Kind, in.Country, in.PlazaID, in.Lang, in.Use, in.Trust, in.EveryMin, in.Status, d.UserID).Scan(&id)
		} else {
			var was string
			if err = tx.QueryRow(ctx, `SELECT use_kind FROM news_sources WHERE id=$1 FOR UPDATE`, id).Scan(&was); isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if was == "licensed" && in.Use != was && !d.lead() {
				return errNewsLead
			}
			// a new RSS address is read afresh, at once
			_, err = tx.Exec(ctx, `UPDATE news_sources SET name=$2, url=$3, rss=$4, kind=$5, country=$6, plaza_id=nullif($7,0), lang=$8, use_kind=$9,
				trust=$10, every_min=$11, status=$12,
				etag = CASE WHEN rss <> $4 THEN '' ELSE etag END, last_modified = CASE WHEN rss <> $4 THEN '' ELSE last_modified END,
				fails = CASE WHEN rss <> $4 OR $12 <> status THEN 0 ELSE fails END,
				error = CASE WHEN rss <> $4 OR $12 <> status THEN '' ELSE error END,
				error_since = CASE WHEN rss <> $4 OR $12 <> status THEN NULL ELSE error_since END,
				next_fetch_at = CASE WHEN rss <> $4 OR $12 <> status THEN NULL ELSE next_fetch_at END
				WHERE id=$1`,
				id, in.Name, in.URL, in.RSS, in.Kind, in.Country, in.PlazaID, in.Lang, in.Use, in.Trust, in.EveryMin, in.Status)
		}
		if isForeignKey(err) {
			return ErrValidation("no such city")
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.source", "news_source", id, map[string]any{"name": in.Name, "use": in.Use, "trust": in.Trust})
	})
	return id, err
}

// newsSourceMap reads sources by number.
func newsSourceMap(ctx context.Context, q Querier, ids []int64) (map[int64]NewsSourceRow, error) {
	out := map[int64]NewsSourceRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, name, url, lang, use_kind, trust FROM news_sources WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s NewsSourceRow
		if err := rows.Scan(&s.ID, &s.Name, &s.URL, &s.Lang, &s.Use, &s.Trust); err != nil {
			return nil, err
		}
		out[s.ID] = s
	}
	return out, rows.Err()
}

// ---- pictures (§4.4) ----

// newsImageRe is the address of a picture of the news: served at
// /api/v1/images/<token>, or by the CDN under /p/<token>.jpg.
var newsImageRe = regexp.MustCompile(`^(?:/api/v1/images/|https://[^\s"'<>]+/p/)([0-9a-f]{16,64})(?:\.jpg)?$`)

// newsImageToken answers the token of a picture address of the news's own,
// "" for any other: /api/v1/images/<token>, or <token>.jpg under this site's
// own CDN. An address on another site is not one, whatever it ends in
// (docs/SECURITY_REVIEW_NEW_MODULES.md R25).
func (a *App) newsImageToken(u string) string {
	m := newsImageRe.FindStringSubmatch(u)
	switch {
	case m == nil:
		return ""
	case u == imagePath+m[1]:
		return m[1]
	}
	if cdn := a.CDNImages(); cdn != "" && (u == cdn+m[1] || u == cdn+m[1]+".jpg") {
		return m[1]
	}
	return ""
}

// NewsImage is a picture just uploaded.
type NewsImage struct {
	URL string `json:"url"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

// newsImagesPerHour an editor may upload: a cover, its small one, the
// pictures of the text.
const newsImagesPerHour = 200

// SaveNewsImage keeps a picture the browser drew or shrank to a JPEG: a
// cover (1200×675) and its small one (480 wide), a picture of the text, an
// editor's own picture.
func (a *App) SaveNewsImage(ctx context.Context, d NewsDesk, up Upload, w, h int) (*NewsImage, error) {
	if up.Token == "" && !isJPEG(up.Data, ImageMaxBytes) {
		return nil, ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	if w < 0 || h < 0 || w > uploadMaxPixels || h > uploadMaxPixels {
		w, h = 0, 0
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_images WHERE by_user=$1 AND created_at > now() - interval '1 hour'`, d.UserID).
		Scan(&n); err != nil {
		return nil, err
	}
	if n >= newsImagesPerHour {
		return nil, errUploadLimit
	}
	f, err := a.place(ctx, "news", 0, up, jpegOnly)
	if err != nil {
		return nil, err
	}
	token := ""
	if f.Object != nil {
		token = *f.Object
	} else {
		token = hex.EncodeToString(randomBytes(12))
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO news_images (token, image, object, w, h, by_user) VALUES ($1,$2,$3,$4,$5,$6)`,
		token, f.Data, f.Object, w, h, d.UserID); err != nil {
		return nil, err
	}
	a.makeSmallNow(ctx, token, f.Data)
	return &NewsImage{URL: imagePath + token, W: w, H: h}, nil
}

// newsImageKnown says a picture's address is one of the news's own.
func (a *App) newsImageKnown(ctx context.Context, q Querier, u string) (bool, error) {
	token := a.newsImageToken(u)
	if token == "" {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_images WHERE token=$1)`, token).Scan(&ok)
	return ok, err
}

// ---- places ----

// NewsPlace is a city of the plaza, or a country, as the desk picks it.
type NewsPlace struct {
	ID      int64  `json:"id"`
	Country string `json:"country"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
}

// newsPlaces are the cities of the plaza, for the desk's scope picker.
func (a *App) newsPlaces(ctx context.Context) ([]NewsPlace, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, country_code, name, coalesce(slug, '') FROM plazas WHERE open <> 'off' ORDER BY country_code, name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsPlace, error) {
		var p NewsPlace
		return p, r.Scan(&p.ID, &p.Country, &p.Name, &p.Slug)
	})
}

// newsOn says the news channel is open in a country (§5.1).
func (a *App) newsOn(ctx context.Context, cc string) (bool, error) {
	c, err := a.channelCountry(ctx, cc)
	return c.NewsOn, err
}

// NewsDeskInfo is what the desk's pages need: who is working, the sections,
// the cities.
type NewsDeskInfo struct {
	Admin    bool            `json:"admin"`
	Review   bool            `json:"can_review"`
	Editor   *NewsEditorRole `json:"editor,omitempty"`
	Sections []NewsSection   `json:"sections"`
	Places   []NewsPlace     `json:"places"`
	// Countries are those with stores or cities, for the country picker
	Countries []string `json:"countries"`
	// Waiting: news waiting for a reviewer (not the asker's own)
	Waiting int `json:"waiting"`
	// the second batch: the inbox's new and urgent leads, the licences
	// ending, the complaints open and late, the topics, a model to draft
	Inbox     int         `json:"inbox"`
	Urgent    int         `json:"urgent"`
	Ending    int         `json:"licenses_ending"`
	Complain  int         `json:"complaints"`
	Late      int         `json:"complaints_late"`
	Topics    []NewsTopic `json:"topics"`
	AIDraft   bool        `json:"ai_draft"`
	Translate bool        `json:"translate"`
	// the third batch (docs/NEWS_DESK_DESIGN.md §10.1): the news whose notes
	// @-ed me unread, and who is on the desk to @
	Mentions int          `json:"mentions"`
	People   []NewsPerson `json:"people"`
	// Ops: what the operations API wrote for me that waits for me
	// (docs/OPS_API_DESIGN.md YY74, 待我复核 · 来自接口)
	Ops int `json:"ops"`
}

// NewsDeskInfoOf answers the desk's frame.
func (a *App) NewsDeskInfoOf(ctx context.Context, d NewsDesk) (*NewsDeskInfo, error) {
	out := &NewsDeskInfo{Admin: d.Admin, Review: d.lead()}
	var err error
	if out.Editor, err = loadNewsRole(ctx, a.DB, d.UserID); err != nil {
		return nil, err
	}
	if out.Sections, err = a.NewsSections(ctx, true); err != nil {
		return nil, err
	}
	if out.Places, err = a.newsPlaces(ctx); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT c ORDER BY c), '{}') FROM (
			SELECT upper(country_code) AS c FROM branches WHERE deleted_at IS NULL AND coalesce(country_code, '') <> ''
			UNION SELECT country_code FROM plazas) x`).Scan(&out.Countries); err != nil {
		return nil, err
	}
	if out.Review {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_articles WHERE (status='review' OR pending_review AND status='published') AND coalesce(author_id, 0) <> $1
			AND coalesce((pending->>'asked_by')::bigint, 0) <> $1`, d.UserID).Scan(&out.Waiting); err != nil {
			return nil, err
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'new'), count(*) FILTER (WHERE status = 'new' AND weight = 'urgent')
		FROM news_leads`).Scan(&out.Inbox, &out.Urgent); err != nil {
		return nil, err
	}
	if out.Ending, err = a.newsLicenseEnding(ctx); err != nil {
		return nil, err
	}
	if out.Complain, out.Late, err = a.newsComplaintsOpen(ctx); err != nil {
		return nil, err
	}
	if out.Topics, err = a.NewsTopics(ctx, false); err != nil {
		return nil, err
	}
	m, err := a.newsAIModel(ctx, true)
	if err != nil {
		return nil, err
	}
	out.AIDraft, out.Translate = m != "", a.translator() != nil
	if out.Mentions, err = a.newsMentions(ctx, d.UserID); err != nil {
		return nil, err
	}
	if out.People, err = a.newsPeople(ctx); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_articles n WHERE `+newsOpsMineSQL, d.UserID).Scan(&out.Ops); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- clean-up ----

// newsCleanup is part of the daily clean-up: what editors pasted for
// themselves goes after 30 days (§6.3), a picture no news uses after a
// month, a comment taken down after the days the community keeps them.
var newsCleanup = []string{
	`DELETE FROM news_refs WHERE updated_at < now() - interval '30 days'`,
	fmt.Sprintf(`DELETE FROM news_comments WHERE gone_at < now() - interval '%d days'`, postTrashDays),
	// a preview link's day is long over
	`DELETE FROM news_preview_links WHERE expires_at < now() - interval '7 days'`,
	`DELETE FROM news_images i WHERE i.created_at < now() - interval '30 days'
		AND NOT EXISTS (SELECT 1 FROM news_articles n WHERE n.cover::text LIKE '%' || i.token || '%' OR n.body::text LIKE '%' || i.token || '%'
			OR n.pending::text LIKE '%' || i.token || '%')
		AND NOT EXISTS (SELECT 1 FROM news_versions v WHERE v.body::text LIKE '%' || i.token || '%' OR v.cover::text LIKE '%' || i.token || '%')
		AND NOT EXISTS (SELECT 1 FROM news_editors e WHERE e.avatar LIKE '%' || i.token || '%')
		AND NOT EXISTS (SELECT 1 FROM news_topics t WHERE t.cover::text LIKE '%' || i.token || '%')`,
}
