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
	// Take: the most candidates found for a reading in each place (§9.1):
	// city (the city's newest), good (the best of its two weeks, where it
	// has more than those), hot (hot enough to be read here from afar),
	// country, world (what may travel by what it is), trial (new posts
	// tried past their city). None: nothing is taken from that place
	// (RC76). What is like a post just liked is ChaseFind, what those who
	// liked the reader's last posts liked AlikeFind; the followed's are the
	// follow rules' (FOLLOW_DESIGN GS39)
	Take map[string]int `json:"take"`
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

	// what a reader likes (§8.2). Acts: what each thing done with a post
	// adds to its tags and keywords in the reader's interests (RC42): open,
	// read, like, save, comment, share, enter (the store, from the post),
	// follow (its writer), search (the tags the words say), order (the kind
	// of the store), pick (a tag the reader picked themselves), skip (so
	// many posts of a tag met in a row and none opened), dislike ("不感兴趣")
	Acts map[string]float64 `json:"acts"`
	// AuthorBy: what following a writer adds to how close they are
	AuthorBy float64 `json:"author_by"`
	// the three ledgers (RC43): the long one loses half in LongDays, the
	// recent one in RecentDays, "now" is the NowMinutes before; Books: what
	// each counts in a strength (long, recent, now); NowBy: the strength of
	// "now" by the heaviest thing done (open, read, act)
	LongDays   float64            `json:"long_days"`
	RecentDays float64            `json:"recent_days"`
	NowMinutes int                `json:"now_minutes"`
	Books      [3]float64         `json:"books"`
	NowBy      map[string]float64 `json:"now_by"`
	// Layers: what the tags, the keywords and "people alike" count in how
	// well a post fits a reader (§8.2); a layer a post has nothing for
	// leaves its share to the others
	Layers [3]float64 `json:"layers"`
	// TagCap: the most one tag is of a reader's interests (RC44)
	TagCap float64 `json:"tag_cap"`
	// liking, the second factor (§8.3) = LikeBase + LikeBy × fit; FollowAdd
	// for a writer the reader follows, else KnownAdd for one they answered
	// to or a store they ordered from; FormAdd for the form they like;
	// times MutedBy for a kind they asked to see less of, for MuteDays
	LikeBase  float64 `json:"like_base"`
	LikeBy    float64 `json:"like_by"`
	FollowAdd float64 `json:"follow_add"`
	KnownAdd  float64 `json:"known_add"`
	FormAdd   float64 `json:"form_add"`
	MutedBy   float64 `json:"muted_by"`
	MuteDays  int     `json:"mute_days"`
	// SkipRun, SkipBy: so many posts of a tag in a row not opened in this
	// sitting, and the rest of the tag counts this much for it (RC80)
	SkipRun int     `json:"skip_run"`
	SkipBy  float64 `json:"skip_by"`
	// OrderWeek: the most a kind of store adds by orders in a week; KwMax:
	// the keywords kept of one reader
	OrderWeek int `json:"order_week"`
	KwMax     int `json:"kw_max"`
	// by what the reader chose (RC12): the city's share of any six, and the
	// distance factor, for "多看本地" and "多看各地" (the default is LocalOf6, Dist)
	LocalOf6Local int                `json:"local_of6_local"`
	LocalOf6Wide  int                `json:"local_of6_wide"`
	DistLocal     map[string]float64 `json:"dist_local"`
	DistWide      map[string]float64 `json:"dist_wide"`
	// "换换口味" (RC63, RC83): FreshSlots places of every batch are of a kind
	// the reader has no interest in, of quality FreshQ at least; a tag shown
	// there FreshRun times in a row and never opened rests FreshDays
	FreshSlots int     `json:"fresh_slots"`
	FreshQ     float64 `json:"fresh_q"`
	FreshRun   int     `json:"fresh_run"`
	FreshDays  int     `json:"fresh_days"`
	// TopTags: so many of a reader's strongest tags have one of any twenty
	// in a row each (RC82)
	TopTags int `json:"top_tags"`
	// what is like a post the reader just did something with (相关追推,
	// RC79, RC80): ChaseSlots places of every batch, ChaseMax posts brought
	// by one post, ChaseFind found for one at most; ChasePass of them in a
	// row passed over and it brings no more
	ChaseSlots int `json:"chase_slots"`
	ChaseMax   int `json:"chase_max"`
	ChaseFind  int `json:"chase_find"`
	ChasePass  int `json:"chase_pass"`
	// "喜欢这条的人还喜欢" (RC81): two posts of the last AlikeDays are alike
	// by the people who liked both, AlikeCommon of them at least; a new
	// customer and one of a circle among them count AlikeHalf; AlikeTop are
	// kept of a post; the reader's last AlikeRecent posts are what the
	// others are held against; AlikeFind found for a reading at most; a
	// card says so of one this alike at least (AlikeSay)
	AlikeDays   int     `json:"alike_days"`
	AlikeCommon float64 `json:"alike_common"`
	AlikeHalf   float64 `json:"alike_half"`
	AlikeTop    int     `json:"alike_top"`
	AlikeRecent int     `json:"alike_recent"`
	AlikeFind   int     `json:"alike_find"`
	AlikeSay    float64 `json:"alike_say"`
}

func defaultRecoRules() RecoRules {
	return RecoRules{
		Batch: 10, PoolMinutes: 30, LocalOf6: 3, SeenViews: 2, SeenDays: 14,
		Take:       map[string]int{"city": recoCityNew, "good": recoCityGood, "hot": recoHotMax, "country": recoTravelMax, "world": recoTravelMax, "trial": recoTrialMax},
		TrialViews: 50, TrialHours: 24, TrialWiden: 6, TrialADay: 3, SmallCity: 50,
		PassViews: 30, PassQ: 1.0,
		QNew: 0.6, QContent: 0.8, TierBy: []float64{1.1, 1.2, 1.3},
		HalfHours: map[string]float64{"fast": 12, "normal": 48, "ever": 168},
		MaxDays:   map[string]int{"fast": 3, "normal": 14, "ever": 90},
		Dist:      map[string]float64{"city": 1.5, "near": 1.2, "country": 1.0, "world": 0.8},
		CloseKm:   5, CloseBy: 1.1, SoonBy: 1.3,
		AuthorOf20: 2, TagRun: 2, VideoRun: 3, FirstStores: 1,

		Acts: map[string]float64{"open": 1, "read": 2, "like": 3, "save": 4, "comment": 4, "share": 5, "enter": 3, "follow": 3,
			"search": 2, "order": 1, "pick": 10, "skip": -0.5, "dislike": -3},
		AuthorBy: 6, LongDays: 30, RecentDays: 3, NowMinutes: 30,
		Books: [3]float64{0.4, 0.4, 0.2}, NowBy: map[string]float64{"open": 0.3, "read": 0.6, "act": 1},
		Layers: [3]float64{0.5, 0.3, 0.2}, TagCap: 0.4,
		LikeBase: 0.6, LikeBy: 1.6, FollowAdd: 0.5, KnownAdd: 0.3, FormAdd: 0.2, MutedBy: 0.3, MuteDays: 30,
		SkipRun: 3, SkipBy: 0.7, OrderWeek: 3, KwMax: 200,
		LocalOf6Local: 5, LocalOf6Wide: 1,
		DistLocal:  map[string]float64{"city": 2.0, "near": 1.2, "country": 0.8, "world": 0.5},
		DistWide:   map[string]float64{"city": 1.2, "near": 1.1, "country": 1.0, "world": 1.0},
		FreshSlots: 1, FreshQ: 1.3, FreshRun: 3, FreshDays: 14, TopTags: 3,
		ChaseSlots: 2, ChaseMax: 6, ChaseFind: 30, ChasePass: 2,
		AlikeDays: 30, AlikeCommon: 3, AlikeHalf: 0.5, AlikeTop: 20, AlikeRecent: 20, AlikeFind: 60, AlikeSay: 0.2,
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
	for k, v := range d.Take {
		if n, ok := r.Take[k]; !ok || n < 0 {
			r.Take[k] = v
		}
	}
	for _, m := range []struct{ have, def map[string]float64 }{{r.Dist, d.Dist}, {r.DistLocal, d.DistLocal}, {r.DistWide, d.DistWide},
		{r.Acts, d.Acts}, {r.NowBy, d.NowBy}} {
		for k, v := range m.def {
			if _, ok := m.have[k]; !ok {
				m.have[k] = v
			}
		}
	}
	if r.LongDays <= 0 {
		r.LongDays = d.LongDays
	}
	if r.RecentDays <= 0 {
		r.RecentDays = d.RecentDays
	}
	if r.NowMinutes < 1 {
		r.NowMinutes = d.NowMinutes
	}
	if r.Books[0]+r.Books[1]+r.Books[2] <= 0 {
		r.Books = d.Books
	}
	if r.Layers[0]+r.Layers[1]+r.Layers[2] <= 0 {
		r.Layers = d.Layers
	}
	if r.TagCap <= 0 || r.TagCap > 1 {
		r.TagCap = d.TagCap
	}
	if r.KwMax < 10 {
		r.KwMax = d.KwMax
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
	if r.AlikeDays < 1 {
		r.AlikeDays = d.AlikeDays
	}
	if r.AlikeCommon < 1 {
		r.AlikeCommon = d.AlikeCommon
	}
	if r.AlikeHalf <= 0 || r.AlikeHalf > 1 {
		r.AlikeHalf = d.AlikeHalf
	}
	if r.AlikeTop < 1 || r.AlikeTop > 100 {
		r.AlikeTop = d.AlikeTop
	}
	if r.AlikeRecent < 1 || r.AlikeRecent > 100 {
		r.AlikeRecent = d.AlikeRecent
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
