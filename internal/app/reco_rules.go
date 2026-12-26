package app

import (
	"context"
	"encoding/json"
	"math"
	"time"
)

// The numbers "推荐" of the plaza goes by (docs/PLAZA_RECO_DESIGN.md §6.3,
// §7.5, §8.3, §9). The defaults are the design's; the platform's own are
// saved over them (community_settings.reco_rules). The page to change them
// on comes with the third batch (§12.2).

// RecoRules are those numbers.
type RecoRules struct {
	// Batch: how many posts go out at a time (RC65); PoolMinutes: how long
	// what was found for a reader is kept
	Batch       int `json:"batch"`
	PoolMinutes int `json:"pool_minutes"`
	// LocalOf6: of any six in a row, so many are the city's own while it has
	// any the reader has not seen (RC10, RC13)
	LocalOf6 int `json:"local_of6"`
	// SeenViews, SeenDays: a post seen so many times, or opened, is not
	// recommended again for so many days (RC52)
	SeenViews int `json:"seen_views"`
	SeenDays  int `json:"seen_days"`
	// a new post's first readers (RC28–RC30): TrialViews people within
	// TrialHours of its going out; after TrialWiden hours one that may travel
	// is tried in its whole country; TrialADay of a customer's posts a day
	TrialViews int `json:"trial_views"`
	TrialHours int `json:"trial_hours"`
	TrialWiden int `json:"trial_widen"`
	TrialADay  int `json:"trial_a_day"`
	// TrialSlots: of every Batch, one place is a new post's; two in a city
	// with fewer than SmallCity posts in seven days (RC62)
	SmallCity int `json:"small_city"`
	// PassViews, PassQ: a post that may travel by what it is does once so
	// many met it and it did no worse than its kind (RC8)
	PassViews int     `json:"pass_views"`
	PassQ     float64 `json:"pass_q"`
	// the score (§8.3): quality × liking × freshness × distance.
	// QNew, QContent: the quality of a post too few have met is QNew +
	// its content score ÷ 100 × QContent; TierBy: times this at each tier
	QNew     float64   `json:"q_new"`
	QContent float64   `json:"q_content"`
	TierBy   []float64 `json:"tier_by"`
	// HalfHours, MaxDays: by how long it stays useful (fast, normal, ever),
	// the hours in which it loses half its freshness, and the days after
	// which it is not recommended
	HalfHours map[string]float64 `json:"half_hours"`
	MaxDays   map[string]int     `json:"max_days"`
	// Dist: by where it is from (city, near, country, world); CloseKm,
	// CloseBy: one within so many km of the reader counts this much more
	Dist    map[string]float64 `json:"dist"`
	CloseKm float64            `json:"close_km"`
	CloseBy float64            `json:"close_by"`
	// SoonBy: a group order or a meetup of the city that ends within a day
	SoonBy float64 `json:"soon_by"`
	// the mixing (§9.3): of one account AuthorOf20 in any twenty; of one tag
	// TagRun in a row, VideoRun videos in a row; FirstStores stores' posts
	// among the first four (RC56, RC57, RC64)
	AuthorOf20  int `json:"author_of20"`
	TagRun      int `json:"tag_run"`
	VideoRun    int `json:"video_run"`
	FirstStores int `json:"first_stores"`
}

func defaultRecoRules() RecoRules {
	return RecoRules{
		Batch: 10, PoolMinutes: 30, LocalOf6: 3, SeenViews: 2, SeenDays: 14,
		TrialViews: 50, TrialHours: 24, TrialWiden: 6, TrialADay: 3, SmallCity: 50,
		PassViews: 30, PassQ: 1.0,
		QNew: 0.6, QContent: 0.8, TierBy: []float64{1.1, 1.2, 1.3},
		HalfHours: map[string]float64{"fast": 12, "normal": 48, "ever": 168},
		MaxDays:   map[string]int{"fast": 3, "normal": 14, "ever": 90},
		Dist:      map[string]float64{"city": 1.5, "near": 1.2, "country": 1.0, "world": 0.8},
		CloseKm:   5, CloseBy: 1.1, SoonBy: 1.3,
		AuthorOf20: 2, TagRun: 2, VideoRun: 3, FirstStores: 1,
	}
}

func readRecoRules(ctx context.Context, q Querier) (RecoRules, error) {
	r := defaultRecoRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT reco_rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	d := defaultRecoRules()
	_ = json.Unmarshal(raw, &r)
	// a saved list that leaves a kind out keeps the default's
	for k, v := range d.HalfHours {
		if _, ok := r.HalfHours[k]; !ok {
			r.HalfHours[k] = v
		}
	}
	for k, v := range d.MaxDays {
		if _, ok := r.MaxDays[k]; !ok {
			r.MaxDays[k] = v
		}
	}
	for k, v := range d.Dist {
		if _, ok := r.Dist[k]; !ok {
			r.Dist[k] = v
		}
	}
	if len(r.TierBy) == 0 {
		r.TierBy = d.TierBy
	}
	if r.Batch < 1 || r.Batch > 50 {
		r.Batch = d.Batch
	}
	if r.LocalOf6 < 0 || r.LocalOf6 > 6 {
		r.LocalOf6 = d.LocalOf6
	}
	return r, nil
}

// quality is the first factor (§8.3): of a post enough people met, its heat's
// quality factor (q100, times a hundred); of one too few have, what its
// content is worth. A post at a tier of its heat counts more.
func (r RecoRules) quality(views, q100, content, tier int, passViews int) float64 {
	q := r.QNew + float64(content)/100*r.QContent
	if views >= passViews {
		q = float64(q100) / 100
	}
	if tier >= 1 && len(r.TierBy) > 0 {
		q *= r.TierBy[min(tier, len(r.TierBy))-1]
	}
	return q
}

// fresh is the third: a post loses half of it in the hours of its kind, and
// has none left after the days of its kind.
func (r RecoRules) fresh(life string, at, now time.Time) float64 {
	half, ok := r.HalfHours[life]
	if !ok || half <= 0 {
		half = 48
	}
	age := now.Sub(at).Hours()
	if age < 0 {
		age = 0
	}
	if days, ok := r.MaxDays[life]; ok && age > float64(days)*24 {
		return 0
	}
	return math.Pow(0.5, age/half)
}

// dist is the fourth: by where the post is from, and a little more for one
// of the city close to the reader (km < 0: not known).
func (r RecoRules) dist(ring string, km float64) float64 {
	d, ok := r.Dist[ring]
	if !ok {
		d = 1
	}
	if ring == "city" && km >= 0 && km <= r.CloseKm {
		d *= r.CloseBy
	}
	return d
}
