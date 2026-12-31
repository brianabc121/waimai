package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 授权记录 and 专题 (docs/NEWS_DESIGN.md §4.2, §6.5, §6.6): what a source
// lets us copy, until when, with its signed licence kept privately; the
// topics, stories picked together with a page of their own. Both are run
// by an editor who may review, or an administrator.

// ---- licences ----

// NewsLicense is a licence of a source.
type NewsLicense struct {
	ID         int64     `json:"id"`
	SourceID   int64     `json:"source_id"`
	Source     string    `json:"source"`
	Scope      string    `json:"scope"`
	StartsOn   string    `json:"starts_on"`
	EndsOn     string    `json:"ends_on"`
	MayRetitle bool      `json:"may_retitle"`
	MayIndex   bool      `json:"may_index"`
	Contact    string    `json:"contact"`
	Note       string    `json:"note"`
	HasFile    bool      `json:"has_file"`
	Usable     bool      `json:"usable"`
	Ending     bool      `json:"ending"`
	Ended      bool      `json:"ended"`
	Reposts    int       `json:"reposts"`
	CreatedAt  time.Time `json:"created_at"`
}

// newsLicenseDays: a licence ending within this many days is shown as ending (§4.2)
const newsLicenseDays = 14

var newsDayRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// newsDay: a day as the pages send it, one the calendar has (2026-13-45 is
// not; review 5b80f72 B26-16).
func newsDay(s string) bool {
	if !newsDayRe.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// NewsLicenses lists the licences of a source, or every one in force (source 0).
func (a *App) NewsLicenses(ctx context.Context, d NewsDesk, sourceID int64) ([]NewsLicense, error) {
	rows, err := a.DB.Query(ctx, `SELECT l.id, l.source_id, s.name, l.scope, l.starts_on, l.ends_on, l.may_retitle, l.may_index, l.contact, l.note,
			(l.file_data IS NOT NULL OR l.file_object IS NOT NULL), l.ended_at IS NOT NULL,
			(SELECT count(*) FROM news_articles n WHERE n.license_id = l.id AND n.status IN ('published', 'scheduled')), l.created_at
		FROM news_licenses l JOIN news_sources s ON s.id = l.source_id
		WHERE ($1 = 0 AND l.ended_at IS NULL AND (l.ends_on IS NULL OR l.ends_on >= current_date)) OR l.source_id = $1
		ORDER BY l.ended_at IS NOT NULL, coalesce(l.ends_on, '9999-12-31') DESC, l.id DESC LIMIT 500`, sourceID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsLicense, error) {
		var l NewsLicense
		var starts time.Time
		var ends *time.Time
		var ended bool
		err := r.Scan(&l.ID, &l.SourceID, &l.Source, &l.Scope, &starts, &ends, &l.MayRetitle, &l.MayIndex, &l.Contact, &l.Note, &l.HasFile,
			&ended, &l.Reposts, &l.CreatedAt)
		l.StartsOn = starts.Format("2006-01-02")
		if ends != nil {
			l.EndsOn = ends.Format("2006-01-02")
		}
		if !d.lead() {
			// who to ask at the source is for the editors who may review;
			// an editor picks the licence of a repost (R23)
			l.Contact, l.Note = "", ""
		}
		lic := newsLic{Scope: l.Scope, StartsOn: starts, EndsOn: ends}
		l.Usable = !ended && lic.usable(now)
		day := now.UTC().Truncate(24 * time.Hour)
		l.Ended = ended || (ends != nil && ends.Before(day))
		l.Ending = !l.Ended && ends != nil && !ends.After(day.AddDate(0, 0, newsLicenseDays))
		return l, err
	})
}

// NewsLicenseIn is a licence added or changed.
type NewsLicenseIn struct {
	SourceID   int64  `json:"source_id"`
	Scope      string `json:"scope"`
	StartsOn   string `json:"starts_on"`
	EndsOn     string `json:"ends_on"`
	MayRetitle bool   `json:"may_retitle"`
	MayIndex   bool   `json:"may_index"`
	Contact    string `json:"contact"`
	Note       string `json:"note"`
}

// SaveNewsLicense adds a licence (id 0) or changes one (§6.5); a licence
// moved to end later than it ended is in force again.
func (a *App) SaveNewsLicense(ctx context.Context, d NewsDesk, id int64, in NewsLicenseIn) (int64, error) {
	defer a.newsChanged()
	if !d.lead() {
		return 0, errNewsLead
	}
	in.Contact, in.Note = oneLine(in.Contact), strings.TrimSpace(in.Note)
	if in.Scope == "" {
		in.Scope = "full"
	}
	if in.StartsOn == "" {
		in.StartsOn = time.Now().UTC().Format("2006-01-02")
	}
	switch {
	case !slices.Contains([]string{"full", "summary", "image"}, in.Scope):
		return 0, ErrValidation("a licence is of the whole text, a summary or the pictures")
	case !newsDay(in.StartsOn) || (in.EndsOn != "" && !newsDay(in.EndsOn)):
		return 0, ErrValidation("a day is written 2026-12-31")
	case in.EndsOn != "" && in.EndsOn < in.StartsOn:
		return 0, ErrValidation("a licence ends after it starts")
	case utf8.RuneCountInString(in.Contact) > 200 || utf8.RuneCountInString(in.Note) > 500:
		return 0, ErrValidation("the contact is at most 200 characters, the note at most 500")
	}
	var ends *string
	if in.EndsOn != "" {
		ends = &in.EndsOn
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO news_licenses (source_id, scope, starts_on, ends_on, may_retitle, may_index, contact, note, created_by)
				VALUES ($1,$2,$3::date,$4::date,$5,$6,$7,$8,$9) RETURNING id`,
				in.SourceID, in.Scope, in.StartsOn, ends, in.MayRetitle, in.MayIndex, in.Contact, in.Note, d.UserID).Scan(&id)
			if isForeignKey(err) {
				return ErrValidation("no such source")
			}
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(ctx, `UPDATE news_licenses SET scope=$2, starts_on=$3::date, ends_on=$4::date, may_retitle=$5, may_index=$6, contact=$7,
					note=$8, updated_at=now(),
					ended_at = CASE WHEN $4::date IS NULL OR $4::date >= current_date THEN NULL ELSE ended_at END,
					reminded_at = CASE WHEN ends_on IS DISTINCT FROM $4::date THEN NULL ELSE reminded_at END
				WHERE id=$1`, id, in.Scope, in.StartsOn, ends, in.MayRetitle, in.MayIndex, in.Contact, in.Note)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.license", "news_license", id, in)
	})
	return id, err
}

// SaveNewsLicenseFile keeps the picture of a signed licence, privately (§6.5).
func (a *App) SaveNewsLicenseFile(ctx context.Context, d NewsDesk, id int64, up Upload) error {
	if !d.lead() {
		return errNewsLead
	}
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the licence's picture must be a JPEG")
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_licenses WHERE id=$1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	f, err := a.place(ctx, "news_doc", 0, up, jpegOnly)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE news_licenses SET file_data=$2, file_object=$3, updated_at=now() WHERE id=$1`, id, f.Data, f.Object); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.license_file", "news_license", id, nil)
	})
}

// NewsLicenseFile is the signed licence, for an editor who may review.
func (a *App) NewsLicenseFile(ctx context.Context, d NewsDesk, id int64) (File, error) {
	if !d.lead() {
		return File{}, errNewsLead
	}
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT file_data, file_object FROM news_licenses WHERE id=$1`, id).Scan(&data, &object)
	if isNoRows(err) || (err == nil && data == nil && object == nil) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	return a.fileOf(ctx, data, object)
}

// ---- topics (§6.6) ----

// NewsTopic is a topic.
type NewsTopic struct {
	ID       int64             `json:"id"`
	Slug     string            `json:"slug"`
	Name     string            `json:"name"`
	Names    map[string]string `json:"names"`
	Intro    string            `json:"intro"`
	Cover    *NewsCover        `json:"cover"`
	StartsOn string            `json:"starts_on"`
	EndsOn   string            `json:"ends_on"`
	Active   bool              `json:"active"`
	Articles int               `json:"articles"`
}

// nameIn is the topic's name in a language.
func (t *NewsTopic) nameIn(lang string) string {
	if n := t.Names[lang]; n != "" && lang != "zh" {
		return n
	}
	return t.Name
}

const newsTopicCols = `t.id, t.slug, t.name, t.names, t.intro, t.cover, t.starts_on, t.ends_on, t.active,
	(SELECT count(*) FROM news_articles n WHERE n.topic_id = t.id AND n.status = 'published')`

func scanNewsTopic(r pgx.CollectableRow) (NewsTopic, error) {
	var t NewsTopic
	var names, cover []byte
	var starts, ends *time.Time
	err := r.Scan(&t.ID, &t.Slug, &t.Name, &names, &t.Intro, &cover, &starts, &ends, &t.Active, &t.Articles)
	_ = unjson(names, &t.Names)
	if t.Names == nil {
		t.Names = map[string]string{}
	}
	if len(cover) > 0 && string(cover) != "null" {
		t.Cover = &NewsCover{}
		_ = json.Unmarshal(cover, t.Cover)
	}
	if starts != nil {
		t.StartsOn = starts.Format("2006-01-02")
	}
	if ends != nil {
		t.EndsOn = ends.Format("2006-01-02")
	}
	return t, err
}

// NewsTopics lists the topics, the newest first; all: those switched off too.
func (a *App) NewsTopics(ctx context.Context, all bool) ([]NewsTopic, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+newsTopicCols+` FROM news_topics t WHERE $1 OR t.active ORDER BY t.active DESC, t.id DESC LIMIT 200`, all)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanNewsTopic)
}

// newsTopicBySlug is a topic switched on, by its address.
func (a *App) newsTopicBySlug(ctx context.Context, slug string) (*NewsTopic, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+newsTopicCols+` FROM news_topics t WHERE t.slug = $1 AND t.active`, slug)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanNewsTopic)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, Err(http.StatusNotFound, "TOPIC_NOT_FOUND", "no such topic")
	}
	return &list[0], nil
}

var newsTopicSlugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SaveNewsTopic adds a topic (id 0) or changes one.
func (a *App) SaveNewsTopic(ctx context.Context, d NewsDesk, id int64, in NewsTopic) (int64, error) {
	defer a.newsChanged()
	if !d.lead() {
		return 0, errNewsLead
	}
	in.Name, in.Slug, in.Intro = oneLine(in.Name), strings.ToLower(strings.TrimSpace(in.Slug)), strings.TrimSpace(in.Intro)
	switch {
	case in.Name == "" || runes(in.Name) > 30:
		return 0, ErrValidation("a topic's name is 1 to 30 characters")
	case !newsTopicSlugRe.MatchString(in.Slug) || len(in.Slug) > 60:
		return 0, ErrValidation("a topic's address is at most 60 of a-z, 0-9 and -")
	case runes(in.Intro) > 300:
		return 0, ErrValidation("a topic's introduction is at most 300 characters")
	case (in.StartsOn != "" && !newsDay(in.StartsOn)) || (in.EndsOn != "" && !newsDay(in.EndsOn)):
		return 0, ErrValidation("a day is written 2026-12-31")
	}
	names := map[string]string{}
	for k, v := range in.Names {
		if v = oneLine(v); IsLang(k) && k != "zh" && v != "" {
			if runes(v) > 60 {
				return 0, ErrValidation("a topic's name is at most 60 characters in any language")
			}
			names[k] = v
		}
	}
	var cover []byte
	if c := in.Cover; c != nil && c.URL != "" {
		for _, u := range []string{c.URL, c.Small} {
			if u == "" {
				continue
			}
			ok, err := a.newsImageKnown(ctx, a.DB, u)
			if err != nil {
				return 0, err
			}
			if !ok {
				return 0, ErrValidation("the cover is not one uploaded here")
			}
		}
		cover, _ = json.Marshal(NewsCover{URL: c.URL, W: max(c.W, 0), H: max(c.H, 0), Small: c.Small, CreditKind: c.CreditKind, Credit: oneLine(c.Credit)})
	}
	nj, _ := json.Marshal(names)
	day := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO news_topics (slug, name, names, intro, cover, starts_on, ends_on, active, created_by)
				VALUES ($1,$2,$3,$4,$5,$6::date,$7::date,$8,$9) RETURNING id`,
				in.Slug, in.Name, nj, in.Intro, cover, day(in.StartsOn), day(in.EndsOn), in.Active, d.UserID).Scan(&id)
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(ctx, `UPDATE news_topics SET slug=$2, name=$3, names=$4, intro=$5, cover=$6, starts_on=$7::date, ends_on=$8::date, active=$9,
				updated_at=now() WHERE id=$1`, id, in.Slug, in.Name, nj, in.Intro, cover, day(in.StartsOn), day(in.EndsOn), in.Active)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if isUnique(err, "news_topics_slug_key") {
			return Err(http.StatusConflict, "TOPIC_SLUG_TAKEN", "another topic has this address")
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.topic", "news_topic", id, map[string]any{"slug": in.Slug, "active": in.Active})
	})
	return id, err
}

// ---- the sweep (§4.2, §6.4) ----

// newsSweepInterval is how often the licences are looked at.
const newsSweepInterval = 10 * time.Minute

// NewsSweep is the worker's task for the licences: those ending within two
// weeks are marked for the desk; those ended take their copies down (410),
// the reports written from the source staying as they are (§4.2).
func (a *App) NewsSweep(ctx context.Context) (int, error) {
	n := 0
	tag, err := a.DB.Exec(ctx, `UPDATE news_licenses SET reminded_at = now() WHERE reminded_at IS NULL AND ended_at IS NULL
		AND ends_on IS NOT NULL AND ends_on <= current_date + $1::int`, newsLicenseDays)
	if err != nil {
		return 0, err
	}
	n += int(tag.RowsAffected())
	rows, err := a.DB.Query(ctx, `SELECT id FROM news_licenses WHERE ended_at IS NULL AND ends_on < current_date ORDER BY id LIMIT 100`)
	if err != nil {
		return n, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return n, err
	}
	for _, id := range ids {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE news_articles SET status='removed', removed_at=now(), removed_reason=$2, pinned_until=NULL, updated_at=now()
				WHERE license_id=$1 AND kind='repost' AND status IN ('published', 'scheduled')`, id, newsLicenseEndedReason)
			if err != nil {
				return err
			}
			n += int(tag.RowsAffected())
			_, err = tx.Exec(ctx, `UPDATE news_licenses SET ended_at=now() WHERE id=$1`, id)
			return err
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// newsLicenseEndedReason is why a licensed copy was taken down by itself.
const newsLicenseEndedReason = "授权到期"

// newsLicenseCounts are the licences ending soon, for the desk's frame.
func (a *App) newsLicenseEnding(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM news_licenses WHERE ended_at IS NULL AND ends_on IS NOT NULL
		AND ends_on >= current_date AND ends_on <= current_date + %d`, newsLicenseDays)).Scan(&n)
	return n, err
}
