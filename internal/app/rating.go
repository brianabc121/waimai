package app

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// 商家评分 (docs/RATING_DESIGN.md): one rule for a store's score, wherever
// it shows (the mall's cards, the store's page and its reviews, a brand's
// page, the services list, a job's store, the city lists, the chat's store
// cards, the forwarders' comparison). The platform administrator sets it on
// /admin/ratings: a store with fewer than MinReviews reviews in the last
// Months months shows DefaultScore (5.0 unless changed); with enough, the
// average of those reviews. Older reviews stay on the page, but no longer
// count. Nothing here touches an amount or a balance.

// RatingRules are the platform's rules of a store's score, one row of rating_settings.
type RatingRules struct {
	// DefaultScore is the score of a store without enough recent reviews.
	DefaultScore float64 `json:"default_score"`
	// Months: the score is of the reviews of the last this many months.
	Months int `json:"months"`
	// MinReviews is how many reviews of those months a store needs before they count.
	MinReviews int       `json:"min_reviews"`
	UpdatedAt  time.Time `json:"updated_at"`
	// UpdatedBy is who saved them last ("" while nobody has).
	UpdatedBy string `json:"updated_by"`
}

const (
	ratingMonthsMax     = 24
	ratingMinReviewsMax = 1000
	// seoMinReviews is how many reviews a score needs before it goes into
	// what search engines and AI assistants read (the store's glance, its
	// structured data, a brand's page): a real average of real reviews,
	// never the default score (Google's rules on review snippets).
	seoMinReviews = 5
)

func defaultRatingRules() *RatingRules {
	return &RatingRules{DefaultScore: 5, Months: 2, MinReviews: 1}
}

func readRatingRules(ctx context.Context, q Querier) (*RatingRules, error) {
	r := &RatingRules{}
	err := q.QueryRow(ctx, `SELECT s.default_score::float8, s.months, s.min_reviews, s.updated_at,
		coalesce(nullif(u.display_name, ''), u.username, '')
		FROM rating_settings s LEFT JOIN users u ON u.id = s.updated_by`).
		Scan(&r.DefaultScore, &r.Months, &r.MinReviews, &r.UpdatedAt, &r.UpdatedBy)
	if isNoRows(err) {
		return defaultRatingRules(), nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

// since is when the reviews that count begin.
func (r *RatingRules) since(now time.Time) time.Time {
	return now.AddDate(0, -r.Months, 0)
}

// score is a store's score from the average of its reviews of the last
// months and how many there are; def says it is the default one.
func (r *RatingRules) score(recentAvg float64, recent int) (score float64, def bool) {
	if recent > 0 && recent >= r.MinReviews {
		return recentAvg, false
	}
	return r.DefaultScore, true
}

// forSEO says the score may go into what search engines and AI assistants
// read: the average of seoMinReviews recent reviews or more, and those are
// the reviews it is said to be of.
func (s *ReviewSummary) forSEO() bool {
	return !s.Default && s.Recent >= seoMinReviews
}

// seoRating is a card's score for what search engines read: only a real
// average of enough reviews (seoMinReviews), never the default score.
func (s *MallStore) seoRating() *float64 {
	if s.Rating == nil || s.RatingDefault || s.reviews < seoMinReviews {
		return nil
	}
	return s.Rating
}

func (r *RatingRules) clean() error {
	if math.IsNaN(r.DefaultScore) || r.DefaultScore < 1 || r.DefaultScore > 5 {
		return ErrValidation("default_score must be from 1 to 5")
	}
	// one decimal, as the stores show it
	r.DefaultScore = math.Round(r.DefaultScore*10) / 10
	if r.Months < 1 || r.Months > ratingMonthsMax {
		return ErrValidation(fmt.Sprintf("months must be from 1 to %d", ratingMonthsMax))
	}
	if r.MinReviews < 1 || r.MinReviews > ratingMinReviewsMax {
		return ErrValidation(fmt.Sprintf("min_reviews must be from 1 to %d", ratingMinReviewsMax))
	}
	return nil
}

// AdminRatingRules is the settings of the "商家评分" page.
func (a *App) AdminRatingRules(ctx context.Context) (*RatingRules, error) {
	return readRatingRules(ctx, a.DB)
}

func (a *App) AdminSaveRatingRules(ctx context.Context, actor AdminActor, in RatingRules) (*RatingRules, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO rating_settings (id) VALUES (true) ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE rating_settings SET default_score=$1, months=$2, min_reviews=$3, updated_by=$4,
			updated_at=now()`, in.DefaultScore, in.Months, in.MinReviews, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "rating.rules", "settings", 0, map[string]any{"default_score": in.DefaultScore,
			"months": in.Months, "min_reviews": in.MinReviews})
	})
	if err != nil {
		return nil, err
	}
	return readRatingRules(ctx, a.DB)
}

// ---- the stores' scores, on the same page ----

// RatingStoreFilter: Q is a store, brand or merchant name or a store's
// address; Show is "" (every store), scored (by its reviews), default, or
// removed (those whose customers deleted many bad reviews, RemovedFlag).
type RatingStoreFilter struct {
	Q    string
	Show string
	Page
}

// RatingStoreRow is one of a store's brands (each is a card of the mall
// and a page of its own) with its score under the rules.
type RatingStoreRow struct {
	BrandID  int64  `json:"brand_id"`
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	// Brand is set for a brand other than the store's own.
	Brand      string `json:"brand,omitempty"`
	Slug       string `json:"slug"`
	MerchantID int64  `json:"merchant_id"`
	Merchant   string `json:"merchant"`
	City       string `json:"city"`
	// every review, and their average
	Reviews int     `json:"reviews"`
	Average float64 `json:"average"`
	// the reviews of the last months, and their average
	Recent    int     `json:"recent"`
	RecentAvg float64 `json:"recent_avg"`
	// Score is what customers see; Default: it is the default score.
	Score   float64 `json:"score"`
	Default bool    `json:"default"`
	// Removed is how many of its reviews their writers deleted in the last
	// months (docs/STORE_REVIEW_DESIGN.md PJ11), RemovedBad those of 1 or 2
	// stars among them. RemovedFlag: removedBadMin of those or more, and at
	// least half of the store's bad reviews of the same months (deleted and
	// still there). It is only shown to the platform; nothing follows from it.
	Removed     int  `json:"removed"`
	RemovedBad  int  `json:"removed_bad"`
	RemovedFlag bool `json:"removed_flag"`
}

// removedBadMin is how many deleted bad reviews a store needs in the months
// of a score before RemovedFlag can be set (PJ11).
const removedBadMin = 5

type RatingStoreList struct {
	Items []RatingStoreRow `json:"items"`
	Total int              `json:"total"`
	// Counts: all, scored, default, removed
	Counts map[string]int `json:"counts"`
	Rules  *RatingRules   `json:"rules"`
	Since  time.Time      `json:"since"`
}

// ratingStoresSQL is each active brand of a live store, with its reviews.
const ratingStoresSQL = `WITH s AS (
	SELECT br.id AS brand_id, b.id AS branch_id, b.name AS store, CASE WHEN br.is_main THEN '' ELSE br.name END AS brand,
		coalesce(nullif(br.slug, ''), b.slug) AS slug, m.id AS merchant_id, m.name AS merchant, b.city,
		(SELECT count(*) FROM reviews r WHERE r.brand_id = br.id) AS n_all,
		coalesce((SELECT round(avg(r.rating), 1) FROM reviews r WHERE r.brand_id = br.id), 0)::float8 AS avg_all,
		(SELECT count(*) FROM reviews r WHERE r.brand_id = br.id AND r.created_at >= $2) AS n_recent,
		coalesce((SELECT round(avg(r.rating), 1) FROM reviews r WHERE r.brand_id = br.id AND r.created_at >= $2), 0)::float8 AS avg_recent,
		(SELECT count(*) FROM reviews r WHERE r.brand_id = br.id AND r.created_at >= $2 AND r.rating <= 2) AS n_bad_recent,
		(SELECT count(*) FROM review_removals x WHERE x.brand_id = br.id AND x.removed_at >= $2) AS n_removed,
		(SELECT count(*) FROM review_removals x WHERE x.brand_id = br.id AND x.removed_at >= $2 AND x.rating <= 2) AS n_removed_bad
	FROM brands br JOIN branches b ON b.id = br.branch_id JOIN merchants m ON m.id = b.merchant_id
	WHERE br.status = 'active' AND b.deleted_at IS NULL AND m.deleted_at IS NULL
		AND ($1 = '' OR b.name ILIKE $1 OR br.name ILIKE $1 OR m.name ILIKE $1 OR b.slug ILIKE $1 OR b.address ILIKE $1))
`

// ratingRemovedFlag is RatingStoreRow.RemovedFlag over ratingStoresSQL.
var ratingRemovedFlag = fmt.Sprintf(`(n_removed_bad >= %d AND n_removed_bad * 2 >= n_removed_bad + n_bad_recent)`, removedBadMin)

// AdminRatingStores lists the stores with their scores under the rules:
// those whose customers deleted many bad reviews first (RemovedFlag), then
// those with the most recent reviews.
func (a *App) AdminRatingStores(ctx context.Context, f RatingStoreFilter) (*RatingStoreList, error) {
	switch f.Show {
	case "", "scored", "default", "removed":
	default:
		return nil, ErrValidation("show must be scored, default or removed")
	}
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	since := rules.since(time.Now())
	out := &RatingStoreList{Items: []RatingStoreRow{}, Rules: rules, Since: since}
	pat := like(f.Q)
	var all, scored, removed int
	// scored: as RatingRules.score has it ($3 is at least 1)
	if err := a.DB.QueryRow(ctx, ratingStoresSQL+`SELECT count(*), count(*) FILTER (WHERE n_recent >= $3),
			count(*) FILTER (WHERE `+ratingRemovedFlag+`) FROM s`,
		pat, since, rules.MinReviews).Scan(&all, &scored, &removed); err != nil {
		return nil, err
	}
	out.Counts = map[string]int{"all": all, "scored": scored, "default": all - scored, "removed": removed}
	out.Total = out.Counts[map[string]string{"": "all", "scored": "scored", "default": "default", "removed": "removed"}[f.Show]]
	limit, offset := f.limitOffset()
	rows, err := a.DB.Query(ctx, ratingStoresSQL+`SELECT brand_id, branch_id, store, brand, slug, merchant_id, merchant, city,
			n_all, avg_all, n_recent, avg_recent, n_removed, n_removed_bad, `+ratingRemovedFlag+`
		FROM s WHERE CASE $4 WHEN '' THEN true WHEN 'removed' THEN `+ratingRemovedFlag+` ELSE ($4 = 'scored') = (n_recent >= $3) END
		ORDER BY `+ratingRemovedFlag+` DESC, n_recent DESC, n_all DESC, brand_id DESC LIMIT $5 OFFSET $6`, pat, since, rules.MinReviews, f.Show, limit, offset)
	if err != nil {
		return nil, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RatingStoreRow, error) {
		var x RatingStoreRow
		err := r.Scan(&x.BrandID, &x.BranchID, &x.Store, &x.Brand, &x.Slug, &x.MerchantID, &x.Merchant, &x.City,
			&x.Reviews, &x.Average, &x.Recent, &x.RecentAvg, &x.Removed, &x.RemovedBad, &x.RemovedFlag)
		x.Score, x.Default = rules.score(x.RecentAvg, x.Recent)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []RatingStoreRow{}
	}
	return out, nil
}
