package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 新闻频道 (docs/NEWS_DESIGN.md §5.2–§5.6): what customers read — the
// channel of their country and city, a news, what they found useful and
// kept, their comments — and the news card of the conversations (§12).
// Nothing here is chosen by what one customer read: the order is the
// editors' and the time's (§5.2, §15).

const (
	newsPageSize = 20
	// newsDays: older news are found by searching (§5.2)
	newsDays = 30
	// newsFlashMax briefs of the last day head 推荐
	newsFlashMax = 5
	// newsPinnedMax news are pinned at once
	newsPinnedMax = 3
	// newsActsPerMinute: likes, saves and passing on, a customer a minute (§10)
	newsActsPerMinute = 30
)

// NewsViewer is who reads: a customer or a visitor, in a language, at a place.
type NewsViewer struct {
	CustomerID int64
	Lang       string
	Country    string
	PlazaID    int64
}

// NewsCard is a news in a list.
type NewsCard struct {
	ID          int64     `json:"id"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	Dek         string    `json:"dek,omitempty"`
	Section     string    `json:"section"`
	SectionCode string    `json:"section_code"`
	Alert       bool      `json:"alert,omitempty"`
	Scope       string    `json:"scope"`
	Country     string    `json:"country,omitempty"`
	City        string    `json:"city,omitempty"`
	Pic         string    `json:"pic,omitempty"`
	Cover       string    `json:"cover,omitempty"`
	At          time.Time `json:"at"`
	Comments    int       `json:"comments"`
	Likes       int       `json:"likes"`
	Unconfirmed bool      `json:"unconfirmed,omitempty"`
	Pinned      bool      `json:"pinned,omitempty"`
	Weight      string    `json:"weight"`
	// Gone: taken down since (a customer's saved news)
	Gone bool `json:"gone,omitempty"`
	// Link: a link's original, opened in a new window (§4.1)
	Link string `json:"link,omitempty"`
	// Source: the first source's name (a link's, a licensed copy's)
	Source string `json:"source,omitempty"`
}

// NewsSectionTab is a section as the channel's tabs show it.
type NewsSectionTab struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Alert bool   `json:"alert,omitempty"`
}

// NewsHomePage is the channel (效果图 01).
type NewsHomePage struct {
	On       bool             `json:"on"`
	Country  string           `json:"country"`
	PlazaID  int64            `json:"plaza_id"`
	City     string           `json:"city,omitempty"`
	Sections []NewsSectionTab `json:"sections"`
	Top      *NewsCard        `json:"top,omitempty"`
	Flash    []NewsCard       `json:"flash"`
	Topics   []NewsTopicRef   `json:"topics"`
	Items    []NewsCard       `json:"items"`
	More     bool             `json:"more"`
}

// NewsQuery picks what the channel shows: a section, the briefs, a search.
type NewsQuery struct {
	Section string
	Kind    string
	Q       string
	Offset  int
}

// newsShownSQL is a news a reader of the country ($1) and the city ($2)
// sees: everywhere's, the country's, the city's (or any of the country's
// cities, when no city is picked).
const newsShownSQL = `n.status = 'published' AND (n.scope = 'global' OR (n.scope = 'country' AND n.country = $1)
	OR (n.scope = 'city' AND (n.plaza_id = $2 OR ($2::bigint = 0 AND n.country = $1))))
	AND s.active AND (cardinality(s.countries) = 0 OR $1 = ANY(s.countries))`

// newsLiveSQL leaves out a brief past its time (docs/NEWS_DESK_DESIGN.md
// §12.3): it is not picked for the channel or 今日要闻, its page stays.
const newsLiveSQL = ` AND (n.expires_at IS NULL OR n.expires_at > now())`

// newsRankSQL orders the channel (§5.2): pinned first, then by weight,
// place and freshness, an hour of age taking off one point.
const newsRankSQL = `(n.pinned_until > now()) IS TRUE DESC,
	(CASE n.weight WHEN 'top' THEN 36 WHEN 'important' THEN 12 ELSE 0 END
	 + CASE n.scope WHEN 'city' THEN 6 WHEN 'country' THEN 3 ELSE 0 END
	 - extract(epoch FROM now() - n.published_at) / 3600) DESC, n.id DESC`

const newsCardCols = `n.id, n.kind, n.title, n.dek, s.code, s.name, s.names, s.alert, n.scope, n.country, coalesce(p.name, ''), n.cover,
	n.published_at, n.comments, n.likes, n.unconfirmed, (n.pinned_until > now()) IS TRUE, n.weight, n.status, n.link_url,
	coalesce(n.sources->0->>'name', '')`

const newsCardFrom = ` FROM news_articles n JOIN news_sections s ON s.id = n.section_id LEFT JOIN plazas p ON p.id = n.plaza_id`

func (a *App) scanNewsCards(ctx context.Context, rows pgx.Rows, lang string) ([]NewsCard, error) {
	defer rows.Close()
	out := []NewsCard{}
	for rows.Next() {
		var c NewsCard
		var names, cover []byte
		var at *time.Time
		var status string
		sec := NewsSection{}
		if err := rows.Scan(&c.ID, &c.Kind, &c.Title, &c.Dek, &sec.Code, &sec.Name, &names, &c.Alert, &c.Scope, &c.Country, &c.City, &cover,
			&at, &c.Comments, &c.Likes, &c.Unconfirmed, &c.Pinned, &c.Weight, &status, &c.Link, &c.Source); err != nil {
			return nil, err
		}
		_ = unjson(names, &sec.Names)
		c.SectionCode, c.Section = sec.Code, sec.nameIn(a, ctx, lang)
		var cv NewsCover
		if unjson(cover, &cv) == nil {
			c.Cover, c.Pic = cv.URL, firstNonEmpty(cv.Small, cv.URL)
		}
		if at != nil {
			c.At = *at
		}
		c.Gone = status != "published"
		if c.Kind != "link" {
			c.Link = ""
		}
		if c.Kind != "link" && c.Kind != "repost" {
			c.Source = ""
		}
		if lang == "zh-Hant" {
			c.toHant()
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// NewsHome is the channel of a country and a city (§5.2).
func (a *App) NewsHome(ctx context.Context, v NewsViewer, q NewsQuery) (*NewsHomePage, error) {
	if q.Offset < 0 || q.Offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	q.Q = strings.TrimSpace(q.Q)
	if runes(q.Q) > 50 {
		return nil, ErrValidation("search for at most 50 characters")
	}
	out := &NewsHomePage{Sections: []NewsSectionTab{}, Flash: []NewsCard{}, Topics: []NewsTopicRef{}, Items: []NewsCard{}}
	if v.PlazaID != 0 {
		p, _, err := a.plazaCity(ctx, v.PlazaID)
		if err == errPlazaNotFound {
			v.PlazaID = 0
		} else if err != nil {
			return nil, err
		} else {
			v.Country, out.City = p.Country, p.Name
		}
	}
	v.Country = strings.ToUpper(v.Country)
	if v.Country == "" {
		v.Country = "PH"
	}
	out.Country, out.PlazaID = v.Country, v.PlazaID
	on, err := a.newsOn(ctx, v.Country)
	if err != nil {
		return nil, err
	}
	if out.On = on; !on {
		return out, nil
	}
	// a signed-in reader's pushes are of the place they read (§5.7)
	if q.Offset == 0 {
		if err := a.noteNewsPlace(ctx, v.CustomerID, v.Country, v.PlazaID); err != nil {
			return nil, err
		}
	}
	if q.Q != "" {
		return a.readNewsHome(ctx, v, q, out)
	}
	// nothing on it is the reader's own: kept for all who read the same place
	// in the same language (SP4)
	key := strings.Join([]string{v.Country, strconv.FormatInt(v.PlazaID, 10), v.Lang, q.Section, q.Kind, strconv.Itoa(q.Offset)}, "|")
	page, _, err := a.channels.newsHomes.Get(ctx, key, func(ctx context.Context) (*NewsHomePage, error) { return a.readNewsHome(ctx, v, q, out) })
	return page, err
}

func (a *App) readNewsHome(ctx context.Context, v NewsViewer, q NewsQuery, out *NewsHomePage) (*NewsHomePage, error) {
	secs, err := a.newsSectionsOn(ctx)
	if err != nil {
		return nil, err
	}
	feedSecs := []int64{}
	var sectionID int64
	for _, s := range secs {
		if !s.shownIn(v.Country) {
			continue
		}
		out.Sections = append(out.Sections, NewsSectionTab{Code: s.Code, Name: s.nameIn(a, ctx, v.Lang), Alert: s.Alert})
		if s.InFeed {
			feedSecs = append(feedSecs, s.ID)
		}
		if s.Code == q.Section {
			sectionID = s.ID
		}
	}
	if q.Section != "" && sectionID == 0 {
		return nil, Err(http.StatusNotFound, "SECTION_NOT_FOUND", "no such section")
	}
	rec := q.Section == "" && q.Kind == "" && q.Q == ""
	var skip int64
	var topCard *NewsCard
	if rec {
		// 头条: the city's first, then the country's, of the last two days;
		// left out of every page of the list, not only the first, so that the
		// pages do not slip by one (review 5b80f72 B26-5)
		rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE `+newsShownSQL+newsLiveSQL+` AND n.weight = 'top'
			AND n.published_at > now() - interval '48 hours' AND n.section_id = ANY($3)
			ORDER BY (n.scope = 'city') DESC, (n.scope = 'country') DESC, n.published_at DESC LIMIT 1`, v.Country, v.PlazaID, feedSecs)
		if err != nil {
			return nil, err
		}
		top, err := a.scanNewsCards(ctx, rows, v.Lang)
		if err != nil {
			return nil, err
		}
		if len(top) > 0 {
			topCard, skip = &top[0], top[0].ID
		}
	}
	if rec && q.Offset == 0 {
		out.Top = topCard
		rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE `+newsShownSQL+newsLiveSQL+` AND n.kind = 'brief'
			AND n.published_at > now() - interval '24 hours' AND n.id <> $3 ORDER BY n.published_at DESC LIMIT $4`,
			v.Country, v.PlazaID, skip, newsFlashMax)
		if err != nil {
			return nil, err
		}
		if out.Flash, err = a.scanNewsCards(ctx, rows, v.Lang); err != nil {
			return nil, err
		}
		// 专题 (§5.2)
		if out.Topics, err = a.newsHomeTopics(ctx, v.Lang, v.Country, v.PlazaID); err != nil {
			return nil, err
		}
	}
	where := newsShownSQL + ` AND n.id <> $3`
	args := []any{v.Country, v.PlazaID, skip}
	order := newsRankSQL
	switch {
	case q.Q != "":
		args = append(args, like(q.Q))
		where += fmt.Sprintf(` AND n.search ILIKE $%d`, len(args))
		order = `n.published_at DESC, n.id DESC`
	default:
		where += fmt.Sprintf(` AND n.published_at > now() - interval '%d days'`, newsDays)
	}
	if sectionID != 0 {
		args = append(args, sectionID)
		where += fmt.Sprintf(` AND n.section_id = $%d`, len(args))
	}
	if q.Kind != "" {
		args = append(args, q.Kind)
		where += fmt.Sprintf(` AND n.kind = $%d`, len(args))
		order = `n.published_at DESC, n.id DESC`
	}
	if rec {
		args = append(args, feedSecs)
		// the briefs of the day are above already
		where += fmt.Sprintf(` AND n.section_id = ANY($%d) AND NOT (n.kind = 'brief' AND n.published_at > now() - interval '24 hours')`, len(args)) + newsLiveSQL
	}
	args = append(args, newsPageSize+1, q.Offset)
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE `+where+` ORDER BY `+order+
		fmt.Sprintf(` LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	items, err := a.scanNewsCards(ctx, rows, v.Lang)
	if err != nil {
		return nil, err
	}
	if len(items) > newsPageSize {
		items, out.More = items[:newsPageSize], true
	}
	// only the first few pinned stay up
	pinned := 0
	for i := range items {
		if items[i].Pinned {
			if pinned++; pinned > newsPinnedMax {
				items[i].Pinned = false
			}
		}
	}
	out.Items = items
	return out, nil
}

// ---- a news ----

// NewsSectionRef is a news's section.
type NewsSectionRef struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Alert bool   `json:"alert,omitempty"`
}

// NewsCommentState says whether a news takes comments: open, review (read
// first), off, or closed after its days (§5.4).
type NewsCommentState struct {
	Mode  string     `json:"mode"`
	Open  bool       `json:"open"`
	Until *time.Time `json:"until,omitempty"`
}

// NewsView is a news as its reader sees it (效果图 02).
type NewsView struct {
	ID          int64          `json:"id"`
	Kind        string         `json:"kind"`
	Lang        string         `json:"lang"`
	Title       string         `json:"title"`
	Dek         string         `json:"dek"`
	Body        []NewsBlock    `json:"body"`
	Impact      []string       `json:"impact"`
	Cover       *NewsCover     `json:"cover,omitempty"`
	Section     NewsSectionRef `json:"section"`
	Scope       string         `json:"scope"`
	Country     string         `json:"country,omitempty"`
	City        string         `json:"city,omitempty"`
	CitySlug    string         `json:"city_slug,omitempty"`
	Unconfirmed bool           `json:"unconfirmed,omitempty"`
	Author      NewsByline     `json:"author"`
	Publisher   string         `json:"publisher"`
	PublishedAt time.Time      `json:"published_at"`
	ModifiedAt  *time.Time     `json:"modified_at,omitempty"`
	// Expired: a brief past the time it holds until (docs/NEWS_DESK_DESIGN.md §12.3)
	Expired     bool             `json:"expired,omitempty"`
	Sources     []NewsSourceRef  `json:"sources"`
	Corrections []NewsCorrection `json:"corrections"`
	UsedAI      bool             `json:"used_ai,omitempty"`
	Likes       int              `json:"likes"`
	Comments    int              `json:"comments"`
	Saves       int              `json:"saves"`
	Shares      int              `json:"shares"`
	Liked       bool             `json:"liked"`
	Saved       bool             `json:"saved"`
	Comment     NewsCommentState `json:"comment"`
	Related     []NewsCard       `json:"related"`
	// LinkURL: a link's original (it has no page of its own, §4.1)
	LinkURL string `json:"link_url,omitempty"`
	// Repost: a licensed copy's source and original (§5.3)
	Repost *NewsSourceRef `json:"repost,omitempty"`
	Topic  *NewsTopicRef  `json:"topic,omitempty"`
	// CanTranslate: "查看翻译" is offered (§5.8)
	CanTranslate bool `json:"can_translate,omitempty"`
	// Hant: the words were turned into Traditional Chinese
	Hant bool `json:"hant,omitempty"`
	// Preview: a preview link's (docs/NEWS_DESK_DESIGN.md §9), not out yet
	// or not as it is out
	Preview bool `json:"preview,omitempty"`
}

var errNewsGone = Err(http.StatusGone, "NEWS_GONE", "this news was taken down")

func (n *newsRow) commentState() NewsCommentState {
	s := NewsCommentState{Mode: n.CommentMode, Until: n.CommentsUntil}
	s.Open = n.Status == "published" && n.CommentMode != "off" && (n.CommentsUntil == nil || n.CommentsUntil.After(time.Now()))
	return s
}

// NewsDetail is a news for its reader: 410 when taken down, 404 when not out.
func (a *App) NewsDetail(ctx context.Context, v NewsViewer, id int64) (*NewsView, error) {
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	switch n.Status {
	case "published":
	case "removed":
		return nil, errNewsGone
	default:
		return nil, errNewsNotFound
	}
	return a.newsView(ctx, v, n)
}

func (a *App) newsView(ctx context.Context, v NewsViewer, n *newsRow) (*NewsView, error) {
	sec, err := newsSection(ctx, a.DB, n.SectionID)
	if err != nil {
		return nil, err
	}
	out := &NewsView{ID: n.ID, Kind: n.Kind, Lang: n.Lang, Title: n.Title, Dek: n.Dek, Body: n.Body, Impact: n.Impact, Cover: n.Cover,
		Section: NewsSectionRef{Code: sec.Code, Name: sec.nameIn(a, ctx, v.Lang), Alert: sec.Alert}, Scope: n.Scope, Country: n.Country,
		Unconfirmed: n.Unconfirmed, Publisher: newsPublisher, Sources: n.Sources, UsedAI: n.UsedAI,
		Likes: n.Likes, Comments: n.Comments, Saves: n.Saves, Shares: n.Shares, Comment: n.commentState(), Related: []NewsCard{},
		CanTranslate: a.newsCanTranslate(n.Lang, v.Lang), Expired: n.ExpiresAt != nil && n.ExpiresAt.Before(time.Now())}
	switch n.Kind {
	case "link":
		out.LinkURL = n.LinkURL
	case "repost":
		if len(n.Sources) > 0 {
			src := n.Sources[0]
			out.Repost = &src
		}
	}
	if n.TopicID != 0 {
		var t NewsTopicRef
		err := a.DB.QueryRow(ctx, `SELECT slug, name, coalesce(names->>$2, '') FROM news_topics WHERE id=$1 AND active`, n.TopicID, v.Lang).
			Scan(&t.Slug, &t.Name, &t.Intro)
		if err == nil {
			if t.Intro != "" && v.Lang != "zh" {
				t.Name = t.Intro
			}
			t.Intro = ""
			out.Topic = &t
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	if v.Lang != "" && v.Lang != "zh" && v.Lang != "zh-Hant" {
		out.Publisher = newsPublisherEn
	}
	if n.PublishedAt != nil {
		out.PublishedAt = *n.PublishedAt
	}
	// "更新": the text changed after it went out
	if n.ModifiedAt != nil && n.PublishedAt != nil && n.ModifiedAt.Sub(*n.PublishedAt) > time.Minute {
		out.ModifiedAt = n.ModifiedAt
	}
	if n.PlazaID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT name, coalesce(slug, '') FROM plazas WHERE id=$1`, n.PlazaID).Scan(&out.City, &out.CitySlug); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	by, err := newsBylines(ctx, a.DB, []int64{n.AuthorID})
	if err != nil {
		return nil, err
	}
	out.Author = by[n.AuthorID]
	out.Author.Bio = ""
	if n.Byline != "" {
		out.Author = NewsByline{Name: n.Byline}
	}
	if out.Corrections, err = newsCorrections(ctx, a.DB, n.ID); err != nil {
		return nil, err
	}
	// the stores of the text, as their cards (no price, no coupon: §12)
	var refs []CardRef
	for _, b := range out.Body {
		if b.T == "store" {
			refs = append(refs, CardRef{K: "store", ID: b.ID})
		}
	}
	if len(refs) > 0 {
		views, err := a.CardViews(ctx, CardViewer{Kind: "customer", CustomerID: v.CustomerID}, refs, v.Lang)
		if err != nil {
			return nil, err
		}
		byID := map[int64]*CardView{}
		for i := range views {
			byID[views[i].ID] = &views[i]
		}
		body := make([]NewsBlock, 0, len(out.Body))
		for _, b := range out.Body {
			if b.T == "store" {
				if c := byID[b.ID]; c != nil && c.State != "invalid" {
					b.Store = c
				} else {
					continue
				}
			}
			body = append(body, b)
		}
		out.Body = body
	}
	if v.CustomerID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_likes WHERE article_id=$1 AND customer_id=$2),
				EXISTS (SELECT 1 FROM news_saves WHERE article_id=$1 AND customer_id=$2)`, n.ID, v.CustomerID).Scan(&out.Liked, &out.Saved); err != nil {
			return nil, err
		}
	}
	// related: the same topic, then the same section and place, the month's
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE n.status = 'published' AND n.id <> $1
			AND ((n.topic_id = $6 AND $6 <> 0) OR (n.section_id = $2 AND n.scope = $3 AND n.country = $4 AND coalesce(n.plaza_id, 0) = $5
				AND n.published_at > now() - interval '30 days'))
		ORDER BY (n.topic_id = $6 AND $6 <> 0) IS TRUE DESC, n.published_at DESC LIMIT 5`, n.ID, n.SectionID, n.Scope, n.Country, n.PlazaID, n.TopicID)
	if err != nil {
		return nil, err
	}
	if out.Related, err = a.scanNewsCards(ctx, rows, v.Lang); err != nil {
		return nil, err
	}
	// a reader of Traditional Chinese reads it so (§5.8); the cards are already
	if v.Lang == "zh-Hant" && n.Lang == "zh" {
		related := out.Related
		out.Related = nil
		out.toHant()
		out.Related, out.Hant = related, true
	}
	return out, nil
}

// ---- 有用, 收藏, 阅读, 转发 ----

// newsPace keeps a customer to newsActsPerMinute likes and saves a minute.
func newsPace(ctx context.Context, tx pgx.Tx, customerID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('news:' || $1::bigint::text))`, customerID); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM news_likes WHERE customer_id=$1 AND created_at > now() - interval '1 minute')
		+ (SELECT count(*) FROM news_saves WHERE customer_id=$1 AND created_at > now() - interval '1 minute')
		+ (SELECT count(*) FROM news_comment_likes WHERE customer_id=$1 AND created_at > now() - interval '1 minute')`, customerID).Scan(&n); err != nil {
		return err
	}
	if n >= newsActsPerMinute {
		return errTooSoon(time.Minute)
	}
	return nil
}

// markNews puts or takes a customer's 有用 (likes) or 收藏 (saves) on a news.
func (a *App) markNews(ctx context.Context, table, counter string, customerID, id int64, on bool) (int, error) {
	var n int
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM news_articles WHERE id=$1 FOR UPDATE`, id).Scan(&status); isNoRows(err) {
			return errNewsNotFound
		} else if err != nil {
			return err
		}
		if on {
			if status != "published" {
				return errNewsNotFound
			}
			if err := newsPace(ctx, tx, customerID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO `+table+` (article_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, customerID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if _, err := tx.Exec(ctx, `UPDATE news_articles SET `+counter+` = `+counter+` + 1 WHERE id=$1`, id); err != nil {
					return err
				}
			}
		} else {
			tag, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE article_id=$1 AND customer_id=$2`, id, customerID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if _, err := tx.Exec(ctx, `UPDATE news_articles SET `+counter+` = greatest(`+counter+` - 1, 0) WHERE id=$1`, id); err != nil {
					return err
				}
			}
		}
		return tx.QueryRow(ctx, `SELECT `+counter+` FROM news_articles WHERE id=$1`, id).Scan(&n)
	})
	return n, err
}

// LikeNews puts or takes a customer's "有用" (§5.4).
func (a *App) LikeNews(ctx context.Context, customerID, id int64, on bool) (int, error) {
	return a.markNews(ctx, "news_likes", "likes", customerID, id, on)
}

// KeepNews puts a news in, or takes it out of, the customer's 收藏 (§5.6).
func (a *App) KeepNews(ctx context.Context, customerID, id int64, on bool) (int, error) {
	return a.markNews(ctx, "news_saves", "saves", customerID, id, on)
}

// newsShareWays are where a news is passed on (§5.5).
var newsShareWays = map[string]bool{"system": true, "link": true, "plaza": true, "card": true, "group": true, "image": true, "whatsapp": true,
	"viber": true, "messenger": true, "line": true, "telegram": true, "facebook": true, "wechat": true}

// ShareNews counts a news passed on, and answers the code its link carries
// (§5.5): code, when the page made one up, else a new one. Who passed it on
// is not kept.
func (a *App) ShareNews(ctx context.Context, id int64, way, code string) (string, error) {
	if !newsShareWays[way] {
		return "", ErrValidation("unknown way")
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_articles WHERE id=$1 AND status='published')`, id).Scan(&ok); err != nil {
		return "", err
	}
	if !ok {
		return "", errNewsNotFound
	}
	return a.newsShared(ctx, a.DB, id, way, code)
}

// ---- 我的新闻 (§5.6) ----

// MyNewsSaves are the customer's saved news, the newest saved first; one
// taken down since says so.
func (a *App) MyNewsSaves(ctx context.Context, customerID int64, lang string, offset int) ([]NewsCard, bool, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` JOIN news_saves k ON k.article_id = n.id
		WHERE k.customer_id=$1 AND n.status IN ('published', 'removed') ORDER BY k.created_at DESC LIMIT $2 OFFSET $3`,
		customerID, newsPageSize+1, max(offset, 0))
	if err != nil {
		return nil, false, err
	}
	list, err := a.scanNewsCards(ctx, rows, lang)
	if err != nil {
		return nil, false, err
	}
	more := len(list) > newsPageSize
	if more {
		list = list[:newsPageSize]
	}
	for i := range list {
		if list[i].Gone {
			list[i].Dek, list[i].Pic, list[i].Cover = "", "", ""
		}
	}
	return list, more, nil
}

// MyNewsComment is one of the customer's comments, where it is and how it does.
type MyNewsComment struct {
	ID        int64     `json:"id"`
	NewsID    int64     `json:"news_id"`
	NewsTitle string    `json:"news_title"`
	NewsGone  bool      `json:"news_gone,omitempty"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	Likes     int       `json:"likes"`
	Replies   int       `json:"replies"`
	Picked    bool      `json:"picked,omitempty"`
	At        time.Time `json:"at"`
}

// MyNewsComments are the customer's comments on news, the newest first.
func (a *App) MyNewsComments(ctx context.Context, customerID int64, offset int) ([]MyNewsComment, bool, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.article_id, n.title, n.status <> 'published', c.body, c.status, c.likes,
			(SELECT count(*) FROM news_comments r WHERE r.reply_to = c.id AND r.status = 'published'), c.picked_at IS NOT NULL, c.created_at
		FROM news_comments c JOIN news_articles n ON n.id = c.article_id
		WHERE c.customer_id=$1 AND c.status <> 'deleted' ORDER BY c.id DESC LIMIT $2 OFFSET $3`, customerID, newsPageSize+1, max(offset, 0))
	if err != nil {
		return nil, false, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MyNewsComment, error) {
		var c MyNewsComment
		return c, r.Scan(&c.ID, &c.NewsID, &c.NewsTitle, &c.NewsGone, &c.Body, &c.Status, &c.Likes, &c.Replies, &c.Picked, &c.At)
	})
	if err != nil {
		return nil, false, err
	}
	more := len(list) > newsPageSize
	if more {
		list = list[:newsPageSize]
	}
	return list, more, nil
}

// ---- the author's page (§7.6) ----

// NewsAuthorPage is an editor's page: who they are and what they wrote.
type NewsAuthorPage struct {
	Author NewsByline `json:"author"`
	Items  []NewsCard `json:"items"`
	More   bool       `json:"more"`
}

// NewsAuthor answers an editor's page by its address.
func (a *App) NewsAuthor(ctx context.Context, slug, lang string, offset int) (*NewsAuthorPage, error) {
	out := &NewsAuthorPage{}
	err := a.DB.QueryRow(ctx, `SELECT e.user_id, e.name, e.slug, e.avatar, e.bio FROM news_editors e JOIN users u ON u.id = e.user_id
		WHERE e.slug=$1 AND e.active AND u.active`, slug).Scan(&out.Author.UserID, &out.Author.Name, &out.Author.Slug, &out.Author.Avatar, &out.Author.Bio)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "AUTHOR_NOT_FOUND", "no such editor")
	}
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE n.status = 'published' AND n.author_id = $1
		ORDER BY n.published_at DESC LIMIT $2 OFFSET $3`, out.Author.UserID, newsPageSize+1, max(offset, 0))
	if err != nil {
		return nil, err
	}
	if out.Items, err = a.scanNewsCards(ctx, rows, lang); err != nil {
		return nil, err
	}
	if len(out.Items) > newsPageSize {
		out.Items, out.More = out.Items[:newsPageSize], true
	}
	return out, nil
}

// ---- the news card (§5.5, §12) ----

// unjson reads JSON kept in a row; a NULL or broken one leaves v as it is.
func unjson(b []byte, v any) error {
	if len(b) == 0 {
		return fmt.Errorf("empty")
	}
	return json.Unmarshal(b, v)
}

var newsLinkRe = regexp.MustCompile(`^/(?:[a-zA-Z-]{2,7}/)?news/(\d+)/?$`)

// newsLinkCard is the card a link to a news is.
func newsLinkCard(path string) (CardRef, bool) {
	m := newsLinkRe.FindStringSubmatch(path)
	if m == nil {
		return CardRef{}, false
	}
	var id int64
	_, _ = fmt.Sscan(m[1], &id)
	return CardRef{K: "news", ID: id}, id > 0
}

// newsSendableSQL: a news out now.
const newsSendableSQL = `SELECT EXISTS (SELECT 1 FROM news_articles WHERE id=$1 AND status='published')`

// viewNews dresses news cards: the cover, the title, the section, when it
// went out; "off" once taken down. The page shows "河马新闻 官方" by the
// card's kind, which no sender can change (§10).
func (a *App) viewNews(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	for _, c := range cs {
		rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE n.id = $1 AND n.status IN ('published', 'removed')`, c.ID)
		if err != nil {
			return err
		}
		list, err := a.scanNewsCards(ctx, rows, lang)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			continue
		}
		n := list[0]
		c.Store = newsPublisher
		if lang != "" && lang != "zh" && lang != "zh-Hant" {
			c.Store = newsPublisherEn
		}
		if n.Gone {
			c.State = "off"
			continue
		}
		c.Name, c.Pic, c.Text, c.State = n.Title, n.Pic, n.Section, "ok"
		at := n.At
		c.CreatedAt = &at
	}
	return nil
}

// attachNews makes a customer's post the one that passes a news on (§5.5):
// the news's card is in it, and search engines leave it out, its words
// being mostly the news's (seo_community.go).
func (a *App) attachNews(ctx context.Context, tx pgx.Tx, postID, newsID int64) error {
	if newsID == 0 {
		return nil
	}
	var ok bool
	if err := tx.QueryRow(ctx, newsSendableSQL, newsID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errNewsNotFound
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET news_id=$2, cards=$3 WHERE id=$1`, postID, newsID, cardsBody([]CardRef{{K: "news", ID: newsID}})); err != nil {
		return err
	}
	_, err := a.newsShared(ctx, tx, newsID, "plaza", "")
	return err
}

// ---- "关于河马新闻" and "编辑方针" (§7.6) ----

// NewsTextPage is one of the publication's own pages, in the reader's language.
type NewsTextPage struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

// NewsTextPageOf answers "about" or "policy": the words the search engines'
// first screen has too.
func (a *App) NewsTextPageOf(ctx context.Context, lang, which string) (*NewsTextPage, error) {
	if which != "about" && which != "policy" {
		return nil, ErrNotFound
	}
	out := &NewsTextPage{Title: a.sysText(ctx, lang, "sys.seo.nw."+which+"_title")}
	out.Lines = nonEmpty(strings.Split(a.sysText(ctx, lang, "sys.seo.nw."+which+"_body"), "\n")...)
	return out, nil
}
