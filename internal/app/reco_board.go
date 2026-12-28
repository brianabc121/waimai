package app

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's "总览" of "推荐和热度" (docs/PLAZA_RECO_DESIGN.md §12.1,
// 效果图 07): whether "推荐" is read, where what it shows comes from, which
// cities have too little of their own, and whether a few posts take all the
// readers. The last seven days beside the seven before.
//
// Counted from the marks readers leave (post_seen: a person, a post, a day,
// with where in the plaza it was seen and which city's plaza was read), so
// a number here is "a person saw a post that day", not a card served.
//
// Worked out once and kept (reco_boards, a country a day): the page reads
// what is kept, and works it out again when that is over an hour old or the
// platform asks.

const (
	// recoBoardDays: the days of a period
	recoBoardDays = 7
	// recoBoardKeep: for so long what was worked out is read as it is
	recoBoardKeep = time.Hour
	// recoBoardCities: so many cities are listed, those most read first
	recoBoardCities = 60
)

// RecoBoardNums are the numbers of a period.
type RecoBoardNums struct {
	// Readers: people who saw a post in "推荐"; Views: the posts they saw
	// there, a person a post a day; Opens: those they opened
	Readers int `json:"readers"`
	Views   int `json:"views"`
	Opens   int `json:"opens"`
	// Acts: of Views, those the reader liked, kept, commented on or passed
	// on (signed-in readers only: nobody else can)
	Acts int `json:"acts"`
	// Writers: who put a post in the plaza (the platform's own accounts aside)
	Writers int `json:"writers"`
	// Trials: new posts whose first day of readers is over (RC28);
	// TrialsDone: those of them that had their readers by then
	Trials     int `json:"trials"`
	TrialsDone int `json:"trials_done"`
	// No: the "不感兴趣" said in the period and not taken back, of posts
	// their readers met in "推荐" of a city of the country (held against
	// Views: §12.1, §17)
	No int `json:"no"`
}

// RecoBoardSrc is one of the places what "推荐" shows comes from.
type RecoBoardSrc struct {
	// Via: city, follow, hot, country, world, trial, fresh ("换换口味")
	Via   string `json:"via"`
	Views int    `json:"views"`
}

// RecoBoardCity is a city's line: who reads its "推荐", how much new there
// is to read, and how much of what was read is its own.
type RecoBoardCity struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Readers int    `json:"readers"`
	// Posts: new ones of the city in the period
	Posts int `json:"posts"`
	// Views in "推荐" by those who read this city; Local: of the city's own
	Views int `json:"views"`
	Local int `json:"local"`
	// State: ok (half or more is its own), short (less), few (fewer new
	// posts than a small city has, RC62), "" (nobody read it)
	State string `json:"state"`
}

// RecoBoardEven says how evenly the readers are shared out.
type RecoBoardEven struct {
	// Writers: who put a post in the plaza in the period; Seen: those of
	// them one of whose posts somebody saw
	Writers int `json:"writers"`
	Seen    int `json:"seen"`
	// Posts: posts seen in the plaza in the period; Views: how often;
	// TopPosts: the tenth of them most seen; TopViews: what those took
	Posts    int `json:"posts"`
	Views    int `json:"views"`
	TopPosts int `json:"top_posts"`
	TopViews int `json:"top_views"`
}

// RecoBoardCut is a country's thresholds of today.
type RecoBoardCut struct {
	Country string `json:"country"`
	Cuts    []int  `json:"cuts"`
	// Posts: the posts they were worked out from; Src: own (the country's),
	// all (the platform's: the country has too few), none (the floors)
	Posts int    `json:"posts"`
	Src   string `json:"src"`
}

// RecoBoard is the page.
type RecoBoard struct {
	Country string        `json:"country"`
	Days    int           `json:"days"`
	At      time.Time     `json:"at"`
	Now     RecoBoardNums `json:"now"`
	Was     RecoBoardNums `json:"was"`
	// TrialViews: the readers a new post is to have (RC28)
	TrialViews int             `json:"trial_views"`
	Sources    []RecoBoardSrc  `json:"sources"`
	Cities     []RecoBoardCity `json:"cities"`
	// CityCount: all the cities there are to list, Cities the first of them
	CityCount int `json:"city_count"`
	// SmallCity: a city with fewer new posts in the period is "few"
	SmallCity int            `json:"small_city"`
	Even      RecoBoardEven  `json:"even"`
	Cuts      []RecoBoardCut `json:"cuts"`
	// CutsDay: the day the thresholds are of
	CutsDay *time.Time `json:"cuts_day"`
	// Countries: those with a city, to choose from
	Countries []string `json:"countries"`
}

// recoBoardSources: the order the places are listed in
// (alike: found by who liked the reader's last few posts, and what is
// like a post they just did something with: rec:alike and rec:like)
var recoBoardSources = []string{"city", "follow", "country", "hot", "world", "trial", "fresh", "alike"}

// RecoBoardOf reads the board of a country ("": the platform), worked out
// again when fresh says so or what is kept is old.
func (a *App) RecoBoardOf(ctx context.Context, country string, fresh bool) (*RecoBoard, error) {
	if country != "" && !countryRe.MatchString(country) {
		return nil, ErrValidation("no such country")
	}
	countries := []string{}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT country_code FROM plazas ORDER BY 1`, nil, func(rows pgx.Rows) error {
		var cc string
		if err := rows.Scan(&cc); err != nil {
			return err
		}
		countries = append(countries, cc)
		return nil
	}); err != nil {
		return nil, err
	}
	if !fresh {
		var raw []byte
		var at time.Time
		err := a.DB.QueryRow(ctx, `SELECT data, at FROM reco_boards WHERE country = $1 AND day = current_date`, country).Scan(&raw, &at)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if err == nil && time.Since(at) < recoBoardKeep {
			var b RecoBoard
			if err := json.Unmarshal(raw, &b); err == nil {
				b.Countries = countries
				return &b, nil
			}
		}
	}
	b, err := a.recoBoard(ctx, country)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO reco_boards (country, day, data, at) VALUES ($1, current_date, $2, $3)
		ON CONFLICT (country, day) DO UPDATE SET data = EXCLUDED.data, at = EXCLUDED.at`, country, raw, b.At); err != nil {
		return nil, err
	}
	// what was kept of days gone by is of no use
	if _, err := a.DB.Exec(ctx, `DELETE FROM reco_boards WHERE day < current_date - 7`); err != nil {
		return nil, err
	}
	b.Countries = countries
	return b, nil
}

// recoBoard works the board out.
func (a *App) recoBoard(ctx context.Context, country string) (*RecoBoard, error) {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	b := &RecoBoard{Country: country, Days: recoBoardDays, At: time.Now().UTC().Truncate(time.Second), TrialViews: rr.TrialViews, SmallCity: rr.SmallCity,
		Sources: []RecoBoardSrc{}, Cities: []RecoBoardCity{}, Cuts: []RecoBoardCut{}}
	// a period is the seven days up to today, or the seven before: $1 days
	// back to $2 days back; $3 the country ("": all)
	nums := func(from, to int) (RecoBoardNums, error) {
		var n RecoBoardNums
		// the marks of "推荐", of those who read a city of the country; what
		// they did with what they met, done in the period as well: the period
		// before does not grow by what is done today
		// w.cid: the customer of a mark, when it is a customer's
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT s.who) FILTER (WHERE s.kind = 'view'), count(*) FILTER (WHERE s.kind = 'view'),
				count(*) FILTER (WHERE s.kind = 'open'),
				count(*) FILTER (WHERE s.kind = 'view' AND w.cid IS NOT NULL AND (
					(s.post_id, w.cid) IN (SELECT l.post_id, l.customer_id FROM post_likes l WHERE l.created_at >= (current_date - $1::int + 1)::timestamptz AND l.created_at < (current_date - $2::int + 1)::timestamptz)
					OR (s.post_id, w.cid) IN (SELECT k.post_id, k.customer_id FROM post_saves k WHERE k.created_at >= (current_date - $1::int + 1)::timestamptz AND k.created_at < (current_date - $2::int + 1)::timestamptz)
					OR (s.post_id, w.cid) IN (SELECT c.post_id, c.customer_id FROM post_comments c
						WHERE c.created_at >= (current_date - $1::int + 1)::timestamptz AND c.created_at < (current_date - $2::int + 1)::timestamptz
							AND c.customer_id IS NOT NULL AND c.status = 'published')
					OR (s.post_id, s.who) IN (SELECT h.post_id, h.who FROM post_seen h WHERE h.kind = 'share' AND h.day > current_date - $1::int AND h.day <= current_date - $2::int)))
			FROM post_seen s LEFT JOIN plazas z ON z.id = s.city
				CROSS JOIN LATERAL (SELECT CASE WHEN s.who ~ '^c:[0-9]+$' THEN substr(s.who, 3)::bigint END AS cid) w
			WHERE s.day > current_date - $1::int AND s.day <= current_date - $2::int AND s.via LIKE 'rec:%' AND s.kind IN ('view', 'open')
				AND ($3 = '' OR z.country_code = $3)`, from, to, country).Scan(&n.Readers, &n.Views, &n.Opens, &n.Acts); err != nil {
			return n, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT coalesce('c' || p.customer_id, 'b' || p.brand_id)),
				count(*) FILTER (WHERE p.trial_seen IS NOT NULL), count(*) FILTER (WHERE p.trial_seen >= $4::int)
			FROM posts p JOIN plazas z ON z.id = p.plaza_id
			WHERE p.plaza = 'in' AND p.status IN ('published', 'folded') AND p.ops_src IS NULL
				AND p.publish_at > now() - make_interval(days => $1::int) AND p.publish_at <= now() - make_interval(days => $2::int)
				AND ($3 = '' OR z.country_code = $3)`, from, to, country, rr.TrialViews).Scan(&n.Writers, &n.Trials, &n.TrialsDone); err != nil {
			return n, err
		}
		// "不感兴趣" said of a post its reader met in "推荐" of a city of the country
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM post_feedback fb
			WHERE fb.created_at >= (current_date - $1::int + 1)::timestamptz AND fb.created_at < (current_date - $2::int + 1)::timestamptz
				AND EXISTS (SELECT 1 FROM post_seen s LEFT JOIN plazas z ON z.id = s.city
					WHERE s.post_id = fb.post_id AND s.who = 'c:' || fb.customer_id AND s.via LIKE 'rec:%'
						AND ($3 = '' OR z.country_code = $3))`, from, to, country).Scan(&n.No); err != nil {
			return n, err
		}
		return n, nil
	}
	if b.Now, err = nums(recoBoardDays, 0); err != nil {
		return nil, err
	}
	if b.Was, err = nums(2*recoBoardDays, recoBoardDays); err != nil {
		return nil, err
	}

	// where what was seen in "推荐" came from
	by := map[string]int{}
	if err := rowsEach(ctx, a.DB, `SELECT substr(s.via, 5), count(*)::int FROM post_seen s LEFT JOIN plazas z ON z.id = s.city
		WHERE s.day > current_date - $1::int AND s.kind = 'view' AND s.via LIKE 'rec:%' AND ($2 = '' OR z.country_code = $2) GROUP BY 1`,
		[]any{recoBoardDays, country}, func(rows pgx.Rows) error {
			var via string
			var n int
			if err := rows.Scan(&via, &n); err != nil {
				return err
			}
			by[via] = n
			return nil
		}); err != nil {
		return nil, err
	}
	by["alike"] += by["like"]
	for _, via := range recoBoardSources {
		b.Sources = append(b.Sources, RecoBoardSrc{Via: via, Views: by[via]})
	}

	// city by city: the cities customers can open, with what was read there
	// and what was written there
	cities := map[int64]*RecoBoardCity{}
	if err := rowsEach(ctx, a.DB, `SELECT z.id, z.name, z.country_code FROM plazas z
		WHERE $1 = '' OR z.country_code = $1`, []any{country}, func(rows pgx.Rows) error {
		var c RecoBoardCity
		if err := rows.Scan(&c.ID, &c.Name, &c.Country); err != nil {
			return err
		}
		cities[c.ID] = &c
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT s.city, count(DISTINCT s.who)::int, count(*)::int, (count(*) FILTER (WHERE s.scope = 'city'))::int
		FROM post_seen s WHERE s.day > current_date - $1::int AND s.kind = 'view' AND s.via LIKE 'rec:%' AND s.city > 0 GROUP BY s.city`,
		[]any{recoBoardDays}, func(rows pgx.Rows) error {
			var id int64
			var readers, views, local int
			if err := rows.Scan(&id, &readers, &views, &local); err != nil {
				return err
			}
			if c := cities[id]; c != nil {
				c.Readers, c.Views, c.Local = readers, views, local
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT p.plaza_id, count(*)::int FROM posts p
		WHERE p.plaza = 'in' AND p.status IN ('published', 'folded') AND p.plaza_id IS NOT NULL
			AND p.publish_at > now() - make_interval(days => $1::int) GROUP BY p.plaza_id`, []any{recoBoardDays}, func(rows pgx.Rows) error {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		if c := cities[id]; c != nil {
			c.Posts = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, c := range cities {
		// a city nobody read and nobody wrote in has nothing to say
		if c.Readers == 0 && c.Posts == 0 {
			continue
		}
		switch {
		case c.Posts < rr.SmallCity:
			c.State = "few"
		case c.Views == 0:
		case 2*c.Local >= c.Views:
			c.State = "ok"
		default:
			c.State = "short"
		}
		b.Cities = append(b.Cities, *c)
	}
	sort.Slice(b.Cities, func(i, j int) bool {
		x, y := b.Cities[i], b.Cities[j]
		if x.Readers != y.Readers {
			return x.Readers > y.Readers
		}
		if x.Posts != y.Posts {
			return x.Posts > y.Posts
		}
		return x.ID < y.ID
	})
	b.CityCount = len(b.Cities)
	if len(b.Cities) > recoBoardCities {
		b.Cities = b.Cities[:recoBoardCities]
	}

	// how evenly: the writers somebody read, and what the tenth of the
	// posts most seen took of all that was seen in the plaza
	b.Even.Writers = b.Now.Writers
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT coalesce('c' || p.customer_id, 'b' || p.brand_id))
		FROM posts p JOIN plazas z ON z.id = p.plaza_id
		WHERE p.plaza = 'in' AND p.status IN ('published', 'folded') AND p.ops_src IS NULL AND p.publish_at > now() - make_interval(days => $1::int)
			AND ($2 = '' OR z.country_code = $2)
			AND p.id IN (SELECT d.post_id FROM post_stats_daily d WHERE d.day > current_date - $1::int AND d.pz_views > 0)`,
		recoBoardDays, country).Scan(&b.Even.Seen); err != nil {
		return nil, err
	}
	var seen []int
	if err := rowsEach(ctx, a.DB, `SELECT sum(d.pz_views)::int FROM post_stats_daily d JOIN posts p ON p.id = d.post_id LEFT JOIN plazas z ON z.id = p.plaza_id
		WHERE d.day > current_date - $1::int AND d.pz_views > 0 AND p.plaza = 'in' AND p.status IN ('published', 'folded') AND p.ops_src IS NULL
			AND ($2 = '' OR z.country_code = $2) GROUP BY d.post_id ORDER BY 1 DESC, d.post_id`,
		[]any{recoBoardDays, country}, func(rows pgx.Rows) error {
			var n int
			if err := rows.Scan(&n); err != nil {
				return err
			}
			seen = append(seen, n)
			return nil
		}); err != nil {
		return nil, err
	}
	b.Even.Posts = len(seen)
	// the tenth most seen: one at least, rounded up
	b.Even.TopPosts = (len(seen) + 9) / 10
	for i, n := range seen {
		b.Even.Views += n
		if i < b.Even.TopPosts {
			b.Even.TopViews += n
		}
	}

	// today's thresholds, country by country
	env, err := readHeatEnv(ctx, a.DB, hr)
	if err != nil {
		return nil, err
	}
	b.CutsDay = env.day
	for cc := range env.tops {
		if cc == "" || country != "" && cc != country {
			continue
		}
		b.Cuts = append(b.Cuts, RecoBoardCut{Country: cc, Cuts: env.cuts(cc), Posts: env.posts[cc], Src: env.src[cc]})
	}
	sort.Slice(b.Cuts, func(i, j int) bool { return b.Cuts[i].Country < b.Cuts[j].Country })
	return b, nil
}

// closeTrials notes, of the new posts whose first day of readers is over
// (RC28: they had their readers, or the day ran out), how many had seen
// them by then: what "新动态保底完成" on the board is counted from. A post
// that never had a place kept for it (recoTrialSQL) is left as it is. Looked
// at for a day past TrialHours, however long the rules have that.
func (a *App) closeTrials(ctx context.Context) error {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts p SET trial_seen = p.heat_views
		WHERE p.trial_seen IS NULL AND p.status = 'published' AND p.plaza = 'in' AND p.publish_at > now() - make_interval(hours => greatest(72, $2::int + 24))
			AND (p.heat_views >= $1::int OR p.publish_at <= now() - make_interval(hours => $2::int))
			AND p.ops_src IS NULL AND p.heat_gamed_at IS NULL AND p.reach_mode <> 'held'
			AND (p.customer_id IS NULL OR (SELECT count(*) FROM posts o WHERE o.customer_id = p.customer_id AND o.plaza <> '' AND o.id < p.id
				AND o.created_at >= date_trunc('day', p.created_at)) < $3::int)`, rr.TrialViews, rr.TrialHours, rr.TrialADay)
	return err
}
