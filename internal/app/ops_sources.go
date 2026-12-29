package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Where what the platform's accounts write comes from (docs/OPS_API_DESIGN.md
// §13, YY89–YY94): each source is registered once in the back office, with
// what may be done with it and until when; every post names one (YY90) and
// says so under its words (YY36). The platform's own (平台自己拍写) is there
// from the start. A source whose licence ended takes what came from it away.

// The kinds of a source and what may be done with it (YY89).
var (
	OpsSourceKinds = []string{"own", "licensed", "gov", "open", "ugc"}
	OpsSourceUses  = []string{"link", "summary", "full", "pull"}
)

// opsSourceWarnDays: the source's administrators are told this long before its licence ends (YY94)
const opsSourceWarnDays = 14

type OpsSource struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Kind        string     `json:"kind"`
	Uses        string     `json:"uses"`
	Domains     []string   `json:"domains"`
	Credit      string     `json:"credit"`
	LicenseNote string     `json:"license_note,omitempty"`
	ExpiresOn   *string    `json:"expires_on"`
	Off         bool       `json:"off"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	OffAt       *time.Time `json:"off_at,omitempty"`
	// Posts: how many of the accounts' posts name it; Ended: its licence ended
	Posts int  `json:"posts"`
	Ended bool `json:"ended,omitempty"`
}

// shown is how a post says where it is from: its credit, else its name.
func (s *OpsSource) shown() string {
	if s.Credit != "" {
		return s.Credit
	}
	return s.Name
}

// usable says whether a post may name it now.
func (s *OpsSource) usable(now time.Time) error {
	if s.Off {
		return ErrD(http.StatusConflict, "SOURCE_OFF", "the platform took this source away", map[string]any{"field": "source.id"})
	}
	if s.ended(now) {
		return ErrD(http.StatusConflict, "SOURCE_ENDED", "this source's licence has ended", map[string]any{"field": "source.id"})
	}
	return nil
}

func (s *OpsSource) ended(now time.Time) bool {
	if s.ExpiresOn == nil {
		return false
	}
	d, err := time.ParseInLocation("2006-01-02", *s.ExpiresOn, opsLoc())
	return err == nil && !now.Before(d.AddDate(0, 0, 1))
}

// pullsFrom says whether a picture at link may be fetched as from this
// source (YY43): one that lets its pictures be fetched, from one of its sites.
func (s *OpsSource) pullsFrom(link string, local bool) bool {
	if s.Uses != "pull" {
		return false
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range s.Domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

const opsSourceCols = `s.id, s.name, s.url, s.kind, s.uses, s.domains, s.credit, s.license_note, to_char(s.expires_on, 'YYYY-MM-DD'),
	s.off_at IS NOT NULL, s.created_at, s.updated_at, s.off_at`

func scanOpsSource(row pgx.Row, more ...any) (*OpsSource, error) {
	var s OpsSource
	if err := row.Scan(append([]any{&s.ID, &s.Name, &s.URL, &s.Kind, &s.Uses, &s.Domains, &s.Credit, &s.LicenseNote, &s.ExpiresOn,
		&s.Off, &s.CreatedAt, &s.UpdatedAt, &s.OffAt}, more...)...); err != nil {
		return nil, err
	}
	if s.Domains == nil {
		s.Domains = []string{}
	}
	s.Ended = s.ended(time.Now())
	return &s, nil
}

var errOpsSourceNotFound = ErrD(http.StatusNotFound, "SOURCE_NOT_FOUND", "no such source: register it in the back office first", map[string]any{"field": "source.id"})

func opsSourceByID(ctx context.Context, q Querier, id int64) (*OpsSource, error) {
	s, err := scanOpsSource(q.QueryRow(ctx, `SELECT `+opsSourceCols+` FROM ops_sources s WHERE s.id=$1`, id))
	if isNoRows(err) {
		return nil, errOpsSourceNotFound
	}
	return s, err
}

// OpsSources lists the sources: for a key the ones it may name now, for the
// back office every one with how many posts name it.
func (a *App) OpsSources(ctx context.Context, all bool) ([]*OpsSource, error) {
	where := ``
	if !all {
		where = ` WHERE s.off_at IS NULL AND (s.expires_on IS NULL OR s.expires_on >= (now() AT TIME ZONE '` + opsZone + `')::date)`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+opsSourceCols+`, (SELECT count(*) FROM ops_posts o WHERE o.source_id = s.id)
		FROM ops_sources s`+where+` ORDER BY s.kind = 'own' DESC, s.off_at IS NOT NULL, s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OpsSource{}
	for rows.Next() {
		var n int
		s, err := scanOpsSource(rows, &n)
		if err != nil {
			return nil, err
		}
		s.Posts = n
		if !all {
			s.LicenseNote = ""
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// OpsSourceInput is a source as the back office writes it.
type OpsSourceInput struct {
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Kind        string   `json:"kind"`
	Uses        string   `json:"uses"`
	Domains     []string `json:"domains"`
	Credit      string   `json:"credit"`
	LicenseNote string   `json:"license_note"`
	ExpiresOn   string   `json:"expires_on"`
}

func (in *OpsSourceInput) clean() error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 {
		return OpenFieldError("name", "a name of 1 to 60 characters")
	}
	in.URL = strings.TrimSpace(in.URL)
	if in.URL != "" {
		if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(in.URL) > 300 {
			return OpenFieldError("url", "an address on the web")
		}
	}
	if !slices.Contains(OpsSourceKinds, in.Kind) || in.Kind == "own" {
		return OpenFieldError("kind", "licensed, gov, open or ugc")
	}
	if !slices.Contains(OpsSourceUses, in.Uses) {
		return OpenFieldError("uses", "link, summary, full or pull")
	}
	domains := []string{}
	for _, d := range in.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
		d = strings.TrimSuffix(strings.TrimPrefix(d, "*."), "/")
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "/:@ ") || !strings.Contains(d, ".") || len(d) > 100 {
			return OpenFieldError("domains", "a site's name, like example.com: "+d)
		}
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	if in.Uses == "pull" && len(domains) == 0 {
		return OpenFieldError("domains", "name the sites its pictures are fetched from")
	}
	if in.Uses != "pull" {
		domains = []string{}
	}
	if len(domains) > 10 {
		return OpenFieldError("domains", "at most 10 sites")
	}
	in.Domains = domains
	in.Credit = strings.Join(strings.Fields(in.Credit), " ")
	if utf8.RuneCountInString(in.Credit) > 60 {
		return OpenFieldError("credit", "at most 60 characters")
	}
	in.LicenseNote = strings.TrimSpace(in.LicenseNote)
	if utf8.RuneCountInString(in.LicenseNote) > 500 {
		return OpenFieldError("license_note", "at most 500 characters")
	}
	in.ExpiresOn = strings.TrimSpace(in.ExpiresOn)
	if in.ExpiresOn != "" {
		if _, err := time.Parse("2006-01-02", in.ExpiresOn); err != nil {
			return OpenFieldError("expires_on", "a day, like 2027-06-30")
		}
	}
	// a licence is a licence until a day, or for good: say which
	if in.Kind == "licensed" && in.LicenseNote == "" {
		return OpenFieldError("license_note", "say what the licence is and where it is kept")
	}
	return nil
}

var errOpsSourceOver = ErrD(http.StatusUnprocessableEntity, "SOURCE_DAY_PAST", "that day has gone by: what came from the source would be put away at once",
	map[string]any{"field": "expires_on"})

// over: its last day has gone by.
func (in *OpsSourceInput) over() bool { return in.ExpiresOn != "" && in.ExpiresOn < opsDay(time.Now()) }

// AdminSaveOpsSource registers a source, or changes one (id ≠ 0). The
// platform's own is not changed here.
func (a *App) AdminSaveOpsSource(ctx context.Context, actor AdminActor, id int64, in OpsSourceInput) (*OpsSource, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		detail := map[string]any{"name": in.Name, "kind": in.Kind, "uses": in.Uses, "domains": in.Domains, "expires_on": in.ExpiresOn}
		if id == 0 {
			if in.over() {
				return errOpsSourceOver
			}
			if err := tx.QueryRow(ctx, `INSERT INTO ops_sources (name, url, kind, uses, domains, credit, license_note, expires_on, created_by, updated_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,nullif($8, '')::date,$9,$9) RETURNING id`, in.Name, in.URL, in.Kind, in.Uses, in.Domains, in.Credit,
				in.LicenseNote, in.ExpiresOn, actor.ID).Scan(&id); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "ops_source.created", "ops_source", id, detail)
		}
		// a day gone by puts everything from it away within minutes, for good:
		// a slip of the year, not a licence (review bea0966 B54b-12). One that
		// ended keeps its day while its other lines are changed.
		var was string
		if err := tx.QueryRow(ctx, `SELECT coalesce(to_char(expires_on, 'YYYY-MM-DD'), '') FROM ops_sources WHERE id=$1 AND kind <> 'own' FOR UPDATE`, id).
			Scan(&was); isNoRows(err) {
			return errOpsSourceNotFound
		} else if err != nil {
			return err
		}
		if in.ExpiresOn != was && in.over() {
			return errOpsSourceOver
		}
		tag, err := tx.Exec(ctx, `UPDATE ops_sources SET name=$2, url=$3, kind=$4, uses=$5, domains=$6, credit=$7, license_note=$8,
				expires_on=nullif($9, '')::date, updated_by=$10, updated_at=now()
			WHERE id=$1 AND kind <> 'own'`, id, in.Name, in.URL, in.Kind, in.Uses, in.Domains, in.Credit, in.LicenseNote, in.ExpiresOn, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errOpsSourceNotFound
		}
		return adminAudit(ctx, tx, actor, "ops_source.updated", "ops_source", id, detail)
	})
	if err != nil {
		return nil, err
	}
	return opsSourceByID(ctx, a.DB, id)
}

// AdminOpsSourceOff takes a source away from what posts may name (on) or
// gives it back; what named it stays.
func (a *App) AdminOpsSourceOff(ctx context.Context, actor AdminActor, id int64, off bool) (*OpsSource, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE ops_sources SET off_at = CASE WHEN $2 THEN coalesce(off_at, now()) END, updated_by=$3, updated_at=now()
			WHERE id=$1 AND kind <> 'own'`, id, off, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errOpsSourceNotFound
		}
		return adminAudit(ctx, tx, actor, "ops_source.off", "ops_source", id, map[string]any{"off": off})
	})
	if err != nil {
		return nil, err
	}
	return opsSourceByID(ctx, a.DB, id)
}

// RollOpsSources puts away what came from a source whose licence ended
// (YY94); the platform heard of it 14 days before (open alerts,
// AlertOpsSourceEnding), and the directory's entries put in from it
// (rollOpsYp). It answers how many posts and entries were put away.
func (a *App) RollOpsSources(ctx context.Context) (int, error) {
	// each as the platform takes one down (review bea0966 B54b-5: they stayed
	// for ever, a look at them waited in the queue, who reported them heard
	// nothing)
	n := 0
	var last int64
	for {
		done := false
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `SELECT p.id FROM posts p JOIN ops_posts o ON o.post_id = p.id JOIN ops_sources s ON s.id = o.source_id
				WHERE p.id > $1 AND s.expires_on < (now() AT TIME ZONE '`+opsZone+`')::date
					AND p.status IN ('scheduled', 'preparing', 'checking', 'pending', 'published', 'folded')
				ORDER BY p.id LIMIT 1 FOR UPDATE OF p`, last).Scan(&last)
			if isNoRows(err) {
				done = true
				return nil
			}
			if err != nil {
				return err
			}
			t, err := a.loadTarget(ctx, tx, "post", last, true)
			if err != nil {
				return err
			}
			var raw []byte
			if err := tx.QueryRow(ctx, `UPDATE posts SET held = false WHERE id = $1 RETURNING media`, last).Scan(&raw); err != nil {
				return err
			}
			if t.Status == "preparing" {
				var media []PostMedia
				_ = json.Unmarshal(raw, &media)
				if err := dropPostVideo(ctx, tx, media); err != nil {
					return err
				}
			}
			if err := setTargetStatus(ctx, tx, t, "removed"); err != nil {
				return err
			}
			return a.contentGone(ctx, tx, "post", last, "来源的授权到期")
		}); err != nil {
			return n, err
		}
		if done {
			break
		}
		n++
	}
	yp, err := rollOpsYp(ctx, a.DB)
	return n + yp, err
}

// opsSourcesEnding names the sources whose licence ends within 14 days, with the day.
func opsSourcesEnding(ctx context.Context, q Querier) ([]string, error) {
	var out []string
	err := rowsEach(ctx, q, `SELECT name || '（' || to_char(expires_on, 'YYYY-MM-DD') || '）' FROM ops_sources
		WHERE off_at IS NULL AND expires_on >= (now() AT TIME ZONE '`+opsZone+`')::date
			AND expires_on <= (now() AT TIME ZONE '`+opsZone+`')::date + $1::int
		ORDER BY expires_on, name`, []any{opsSourceWarnDays}, func(r pgx.Rows) error {
		var s string
		err := r.Scan(&s)
		out = append(out, s)
		return err
	})
	return out, err
}
