package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The platform's side of the plaza (docs/FEED_PLAZA_DESIGN.md §10.2,
// §11.4, §12.3–§12.5, §13.3): the cities (merged, named, opened), their
// state, the countries, the switch that stops all customers writing, a
// store kept out of the plaza, a person's name taken down, and the same
// text cleaned away in one go.

// ---- the cities ----

// AdminPlazaPlace is a city of the stores' addresses inside a city of the plaza.
type AdminPlazaPlace struct {
	Province string `json:"province"`
	City     string `json:"city"`
	Stores   int    `json:"stores"`
	// Auto: merged in by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3), to split out again
	Auto bool `json:"auto"`
}

// AdminPlaza is a city of the plaza as the platform sees it.
type AdminPlaza struct {
	ID      int64             `json:"id"`
	Country string            `json:"country"`
	Name    string            `json:"name"`
	Names   map[string]string `json:"names"`
	// Slug is the city's address: /mall/ph/<slug> (docs/SEO_DESIGN.md §8.1).
	Slug       string            `json:"slug"`
	Open       string            `json:"open"`
	Shown      bool              `json:"shown"`
	State      string            `json:"state"`
	StateUntil *time.Time        `json:"state_until,omitempty"`
	Stores     int               `json:"stores"`
	Places     []AdminPlazaPlace `json:"places"`
	// the last day: posts of customers and of stores, and open cases
	Posts24     int `json:"posts_24h"`
	StorePosts  int `json:"store_posts_24h"`
	OpenCases   int `json:"open_cases"`
	CreatedDays int `json:"created_days"`
	// its circle (docs/PLAZA_RADIUS_DESIGN.md §5, §11): the middle (nil while
	// it has none), whether the platform set it; the reach, and the city's
	// own (nil: the country's); never merged into another by itself; the
	// stores in the circle and the posts there in the last 30 days
	Center    *LatLng `json:"center"`
	CenterSet bool    `json:"center_set"`
	RadiusKm  int     `json:"radius_km"`
	OwnRadius *int    `json:"own_radius_km"`
	NoAuto    bool    `json:"no_auto"`
	// HeatIn: the city's plaza shows hot posts from past its circle (docs/PLAZA_HEAT_DESIGN.md §6.5)
	HeatIn       bool `json:"heat_in"`
	CircleStores int  `json:"circle_stores"`
	Posts30      int  `json:"posts_30d"`
}

// AdminPlazaCountry is a country's rules (§13.3).
type AdminPlazaCountry struct {
	Code        string `json:"code"`
	Mode        string `json:"mode"`
	AgeMin      int    `json:"age_min"`
	PhonePrefix string `json:"phone_prefix"`
	// the reach of its cities and how close two are to merge by themselves (docs/PLAZA_RADIUS_DESIGN.md §11)
	RadiusKm int `json:"radius_km"`
	MergeKm  int `json:"merge_km"`
	// whether customers and stores may post videos there (docs/PLAZA_VIDEO_DESIGN.md §11)
	CustomerVideo bool       `json:"customer_video"`
	StoreVideo    bool       `json:"store_video"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
}

// AdminPlazaPause is a store kept out of the plaza for now (§11.4).
type AdminPlazaPause struct {
	ID       int64     `json:"id"`
	BranchID int64     `json:"branch_id"`
	Store    string    `json:"store"`
	Rule     int       `json:"rule"`
	Until    time.Time `json:"until"`
	Note     string    `json:"note"`
}

// AdminPlazaList is the page of the cities.
type AdminPlazaList struct {
	Plazas    []AdminPlaza        `json:"plazas"`
	Countries []AdminPlazaCountry `json:"countries"`
	Pauses    []AdminPlazaPause   `json:"pauses"`
	Paused    bool                `json:"paused"`
	PausedAt  *time.Time          `json:"paused_at,omitempty"`
	OpenAt    int                 `json:"open_stores"`
	// Hints: cities close enough to merge that are not (docs/PLAZA_RADIUS_DESIGN.md §11)
	Hints []PlazaMergeHint `json:"hints"`
}

// AdminPlazas lists the cities by country.
func (a *App) AdminPlazas(ctx context.Context) (*AdminPlazaList, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+plazaInfoCols+`,
			(SELECT count(*) FROM posts x WHERE x.author = 'customer' AND x.plaza_id = p.id AND x.created_at > now() - interval '1 day'),
			(SELECT count(*) FROM posts x JOIN branches b ON b.id = x.branch_id JOIN `+plazaCityOf+` WHERE pc.plaza_id = p.id
				AND x.plaza = 'in' AND x.created_at > now() - interval '1 day'),
			(SELECT count(*) FROM moderation_cases m JOIN posts x ON m.target_kind = 'post' AND x.id = m.target_id
				WHERE m.status = 'open' AND x.plaza_id = p.id),
			extract(day FROM now() - p.created_at)::int, p.center_lat IS NOT NULL, p.radius_km, p.no_auto`+plazaInfoFrom+` ORDER BY p.country_code, p.id`)
	if err != nil {
		return nil, err
	}
	out := &AdminPlazaList{Plazas: []AdminPlaza{}, Countries: []AdminPlazaCountry{}, Paused: rules.Paused, PausedAt: rules.PausedAt,
		OpenAt: rules.PlazaOpenStores}
	byID := map[int64]int{}
	for rows.Next() {
		p := &plazaInfo{}
		var names []byte
		var x AdminPlaza
		var lat, lng *float64
		if err := rows.Scan(&p.ID, &p.Country, &p.Name, &names, &p.Open, &p.state, &p.StateUntil, &p.Mode, &p.AgeMin, &p.PhonePrefix, &p.Stores, &p.Slug,
			&lat, &lng, &p.RadiusKm, &x.HeatIn, &p.CustomerVideo, &p.StoreVideo, &x.Posts24, &x.StorePosts, &x.OpenCases, &x.CreatedDays, &x.CenterSet, &x.OwnRadius, &x.NoAuto); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(names, &p.Names)
		if p.Names == nil {
			p.Names = map[string]string{}
		}
		x.ID, x.Country, x.Name, x.Names, x.Open, x.Shown, x.State, x.StateUntil, x.Stores, x.Places, x.Slug =
			p.ID, p.Country, p.Name, p.Names, p.Open, p.shown(rules), p.State(), p.StateUntil, p.Stores, []AdminPlazaPlace{}, p.Slug
		if x.State == "normal" {
			x.StateUntil = nil
		}
		x.RadiusKm = p.RadiusKm
		if lat != nil && lng != nil {
			x.Center = &LatLng{*lat, *lng}
		}
		byID[x.ID] = len(out.Plazas)
		out.Plazas = append(out.Plazas, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts, err := circleCounts(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for i := range out.Plazas {
		x := &out.Plazas[i]
		x.CircleStores, x.Posts30 = counts[x.ID][0], counts[x.ID][1]
		names[x.ID] = x.Name
	}
	if out.Hints, err = mergeHints(ctx, a.DB, names); err != nil {
		return nil, err
	}
	prows, err := a.DB.Query(ctx, `SELECT pc.plaza_id, pc.province, pc.city, pc.auto,
			(SELECT count(*) FROM branches b WHERE upper(b.country_code) = pc.country_code AND b.province = pc.province AND b.city = pc.city AND `+plazaStoreSQL+`)
		FROM plaza_cities pc ORDER BY pc.plaza_id, pc.province, pc.city`)
	if err != nil {
		return nil, err
	}
	for prows.Next() {
		var id int64
		var pl AdminPlazaPlace
		if err := prows.Scan(&id, &pl.Province, &pl.City, &pl.Auto, &pl.Stores); err != nil {
			prows.Close()
			return nil, err
		}
		if i, ok := byID[id]; ok {
			out.Plazas[i].Places = append(out.Plazas[i].Places, pl)
		}
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return nil, err
	}
	crows, err := a.DB.Query(ctx, `SELECT x.code, coalesce(c.mode, 'open'), coalesce(c.age_min, 0), coalesce(c.phone_prefix, ''),
			coalesce(c.radius_km, 100), coalesce(c.merge_km, `+fmt.Sprint(plazaMergeKm)+`), coalesce(c.customer_video, true), coalesce(c.store_video, true), c.updated_at
		FROM (SELECT DISTINCT country_code AS code FROM plazas UNION SELECT country_code FROM plaza_countries) x
		LEFT JOIN plaza_countries c ON c.country_code = x.code ORDER BY x.code`)
	if err != nil {
		return nil, err
	}
	out.Countries, err = pgx.CollectRows(crows, func(r pgx.CollectableRow) (AdminPlazaCountry, error) {
		var c AdminPlazaCountry
		return c, r.Scan(&c.Code, &c.Mode, &c.AgeMin, &c.PhonePrefix, &c.RadiusKm, &c.MergeKm, &c.CustomerVideo, &c.StoreVideo, &c.UpdatedAt)
	})
	if err != nil {
		return nil, err
	}
	// the stores kept out of the plaza for now, to lift early
	srows, err := a.DB.Query(ctx, `SELECT m.id, m.branch_id, b.name, m.rule, m.until, coalesce(m.note, '') FROM moderation_actions m
		JOIN branches b ON b.id = m.branch_id
		WHERE m.kind = 'plaza_pause' AND m.lifted_at IS NULL AND m.until > now() ORDER BY m.until`)
	if err != nil {
		return nil, err
	}
	out.Pauses, err = pgx.CollectRows(srows, func(r pgx.CollectableRow) (AdminPlazaPause, error) {
		var p AdminPlazaPause
		return p, r.Scan(&p.ID, &p.BranchID, &p.Store, &p.Rule, &p.Until, &p.Note)
	})
	return out, err
}

// PlazaIn is what the platform names a city and whether it is open.
type PlazaIn struct {
	Name  string            `json:"name"`
	Names map[string]string `json:"names"`
	Open  string            `json:"open"`
	// Slug changes the city's address; "" keeps it. The old one leads to
	// the new (301).
	Slug string `json:"slug"`
	// HeatIn: the city's plaza shows hot posts from past its circle
	// (docs/PLAZA_HEAT_DESIGN.md §6.5); nil keeps it
	HeatIn *bool `json:"heat_in,omitempty"`
}

var plazaSlugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var errPlazaSlugTaken = Err(http.StatusConflict, "PLAZA_SLUG_TAKEN", "another city of this country has or had this address")

// SavePlaza names a city in each language and opens or closes it (§10.2).
func (a *App) SavePlaza(ctx context.Context, actor AdminActor, id int64, in PlazaIn) error {
	defer a.PlazaChanged()
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 60 {
		return ErrValidation("a city's name is 1 to 60 characters")
	}
	if !slices.Contains([]string{"auto", "on", "off"}, in.Open) {
		return ErrValidation("unknown open")
	}
	names := map[string]string{}
	for k, v := range in.Names {
		v = strings.TrimSpace(v)
		if !IsLang(k) || k == "zh" || v == "" {
			continue
		}
		if utf8.RuneCountInString(v) > 60 {
			return ErrValidation("a city's name is 1 to 60 characters")
		}
		names[k] = v
	}
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	if in.Slug != "" && (!plazaSlugRe.MatchString(in.Slug) || len(in.Slug) > 50 || regexp.MustCompile(`^[0-9]+$`).MatchString(in.Slug)) {
		return ErrValidation("a city's address is 1 to 50 lowercase letters, digits and -, not only digits")
	}
	nj, _ := json.Marshal(names)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var country, slug string
		if err := tx.QueryRow(ctx, `SELECT country_code, slug FROM plazas WHERE id=$1 FOR UPDATE`, id).Scan(&country, &slug); isNoRows(err) {
			return errPlazaNotFound
		} else if err != nil {
			return err
		}
		if in.Slug == "" {
			in.Slug = slug
		}
		if in.Slug != slug {
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plazas WHERE country_code=$1 AND slug=$2 AND id<>$3)
				OR EXISTS (SELECT 1 FROM plaza_slug_history WHERE country_code=$1 AND slug=$2 AND plaza_id<>$3)`, country, in.Slug, id).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return errPlazaSlugTaken
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE plazas SET name=$2, names=$3, open=$4, slug=$5, heat_in=coalesce($6, heat_in) WHERE id=$1`,
			id, in.Name, nj, in.Open, in.Slug, in.HeatIn); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "plaza.save", "plaza", id, in)
	})
}

// TranslatePlazaName puts a city's Chinese name into the other languages ("自动翻译").
func (a *App) TranslatePlazaName(ctx context.Context, name string) (map[string]string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return nil, ErrValidation("a city's name is 1 to 60 characters")
	}
	out := map[string]string{}
	for _, l := range Langs {
		if l == "zh" {
			continue
		}
		t, err := a.translateText(withAIUse(ctx, AIUse{Feature: "translate", ActorKind: "admin", RefKind: "plaza"}), "zh", l, name)
		if err != nil {
			return nil, err
		}
		out[l] = cutText(strings.TrimSpace(t), 60)
	}
	return out, nil
}

// PlazaStateIn is a city's state, until a time or for an hours (0: until changed).
type PlazaStateIn struct {
	State string `json:"state"`
	Hours int    `json:"hours"`
}

// SetPlazaState puts a city in a state (§12.4): normal, slow, strict, readonly.
func (a *App) SetPlazaState(ctx context.Context, actor AdminActor, id int64, in PlazaStateIn) error {
	defer a.PlazaChanged()
	if !slices.Contains([]string{"normal", "slow", "strict", "readonly"}, in.State) {
		return ErrValidation("unknown state")
	}
	if in.Hours < 0 || in.Hours > 24*30 {
		return ErrValidation("for at most 30 days")
	}
	var until *time.Time
	if in.State != "normal" && in.Hours > 0 {
		t := time.Now().Add(time.Duration(in.Hours) * time.Hour)
		until = &t
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE plazas SET state=$2, state_until=$3, state_by=$4 WHERE id=$1`, id, in.State, until, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errPlazaNotFound
		}
		return adminAudit(ctx, tx, actor, "plaza.state", "plaza", id, in)
	})
}

var errPlazaMergeLooser = Err(http.StatusConflict, "PLAZA_MERGE_RESTRICTED",
	"a city to merge is held back (state, closed or kept out of search engines) in a way the city it goes into is not: set the same there first, or lift it")

// MergePlazas puts the cities of others into one (§10.2: "大马尼拉" of
// Manila, Makati, Pasay …); their posts go with them, the emptied ones go.
// The city stays as the platform made it: it is never merged into another
// by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3).
func (a *App) MergePlazas(ctx context.Context, actor AdminActor, into int64, from []int64) error {
	defer a.PlazaChanged()
	if len(from) == 0 || len(from) > 50 || slices.Contains(from, into) {
		return ErrValidation("choose the cities to merge into this one")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var country string
		if err := tx.QueryRow(ctx, `SELECT country_code FROM plazas WHERE id=$1 FOR UPDATE`, into).Scan(&country); isNoRows(err) {
			return errPlazaNotFound
		} else if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM plazas WHERE id = ANY($1) AND country_code = $2`, from, country).Scan(&n); err != nil {
			return err
		}
		if n != len(from) {
			return ErrValidation("cities of one country are merged")
		}
		// what the platform holds a merged city to, the city it goes into
		// holds to as well, or the merge would lift it (review 2e50bcc M07)
		var looser bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plazas f, plazas t WHERE t.id = $1 AND f.id = ANY($2) AND (
				(`+plazaStateSQL("f")+` <> 'normal' AND `+plazaStateSQL("f")+` <> `+plazaStateSQL("t")+`)
				OR (f.open = 'off' AND t.open <> 'off') OR (f.seo_market_off AND NOT t.seo_market_off) OR (f.seo_plaza_off AND NOT t.seo_plaza_off)))`,
			into, from).Scan(&looser); err != nil {
			return err
		}
		if looser {
			return errPlazaMergeLooser
		}
		if err := mergePlazasTx(ctx, tx, into, from, false); err != nil {
			return err
		}
		// merged by hand: never merged into another by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3)
		if _, err := tx.Exec(ctx, `UPDATE plazas SET no_auto = true WHERE id=$1`, into); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "plaza.merge", "plaza", into, map[string]any{"from": from})
	})
}

// PlazaPlaceIn names a city of the addresses.
type PlazaPlaceIn struct {
	Country  string `json:"country"`
	Province string `json:"province"`
	City     string `json:"city"`
}

// SplitPlaza takes a city of the addresses out of a merged one into a city
// of its own; the customers' posts written there stay where they were.
func (a *App) SplitPlaza(ctx context.Context, actor AdminActor, id int64, in PlazaPlaceIn) (int64, error) {
	defer a.PlazaChanged()
	var newID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM plaza_cities WHERE plaza_id=$1`, id).Scan(&n); err != nil {
			return err
		}
		if n < 2 {
			return ErrValidation("a city of one place cannot be split")
		}
		var cc string
		err := tx.QueryRow(ctx, `SELECT country_code FROM plaza_cities WHERE plaza_id=$1 AND country_code=upper($2) AND province=$3 AND city=$4 FOR UPDATE`,
			id, in.Country, in.Province, in.City).Scan(&cc)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// split out by the platform: never merged back by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3)
		if err := tx.QueryRow(ctx, `INSERT INTO plazas (country_code, name, no_auto) VALUES ($1, left($2, 60), true) RETURNING id`, cc, in.City).Scan(&newID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plaza_cities SET plaza_id=$5, auto=false WHERE plaza_id=$1 AND country_code=$2 AND province=$3 AND city=$4`,
			id, cc, in.Province, in.City, newID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "plaza.split", "plaza", id, map[string]any{"place": in, "new": newID})
	})
	return newID, err
}

// PlazaCountryIn is what a country allows (§13.3, Q27, Q28).
type PlazaCountryIn struct {
	Mode        string `json:"mode"`
	AgeMin      int    `json:"age_min"`
	PhonePrefix string `json:"phone_prefix"`
	// the reach of its cities (5–500 km) and how close two are to merge by
	// themselves (0–100 km, 0: never), docs/PLAZA_RADIUS_DESIGN.md §11; nil keeps them
	RadiusKm *int `json:"radius_km,omitempty"`
	MergeKm  *int `json:"merge_km,omitempty"`
	// whether customers and stores may post videos there
	// (docs/PLAZA_VIDEO_DESIGN.md §11); nil keeps them
	CustomerVideo *bool `json:"customer_video,omitempty"`
	StoreVideo    *bool `json:"store_video,omitempty"`
}

var phonePrefixRe = regexp.MustCompile(`^(\+[0-9]{1,4})?$`)

// SavePlazaCountry sets what a country allows: customers writing, the
// stores' posts only, or no plaza; an age above the platform's; the
// numbers that may write.
func (a *App) SavePlazaCountry(ctx context.Context, actor AdminActor, code string, in PlazaCountryIn) error {
	defer a.PlazaChanged()
	code = strings.ToUpper(strings.TrimSpace(code))
	if !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(code) {
		return ErrValidation("unknown country")
	}
	if !slices.Contains([]string{"open", "stores", "closed"}, in.Mode) {
		return ErrValidation("unknown mode")
	}
	if in.AgeMin != 0 && (in.AgeMin < 13 || in.AgeMin > 21) {
		return ErrValidation("the age is 13 to 21")
	}
	in.PhonePrefix = strings.TrimSpace(in.PhonePrefix)
	if !phonePrefixRe.MatchString(in.PhonePrefix) {
		return ErrValidation("a country's code, like +84")
	}
	if in.RadiusKm != nil && (*in.RadiusKm < 5 || *in.RadiusKm > 500) {
		return ErrValidation("a reach of 5 to 500 km")
	}
	if in.MergeKm != nil && (*in.MergeKm < 0 || *in.MergeKm > 100) {
		return ErrValidation("cities merge within 0 to 100 km")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plaza_countries (country_code, mode, age_min, phone_prefix, radius_km, merge_km, customer_video, store_video, updated_at, updated_by)
			VALUES ($1,$2,nullif($3,0),$4,coalesce($6::int, 100),coalesce($7::int, `+fmt.Sprint(plazaMergeKm)+`),coalesce($8::bool, true),coalesce($9::bool, true),now(),$5)
			ON CONFLICT (country_code) DO UPDATE SET mode=EXCLUDED.mode, age_min=EXCLUDED.age_min, phone_prefix=EXCLUDED.phone_prefix,
				radius_km=coalesce($6::int, plaza_countries.radius_km), merge_km=coalesce($7::int, plaza_countries.merge_km),
				customer_video=coalesce($8::bool, plaza_countries.customer_video), store_video=coalesce($9::bool, plaza_countries.store_video),
				updated_at=now(), updated_by=EXCLUDED.updated_by`, code, in.Mode, in.AgeMin, in.PhonePrefix, actor.ID, in.RadiusKm, in.MergeKm,
			in.CustomerVideo, in.StoreVideo); err != nil {
			return err
		}
		// closer cities may merge now
		if in.MergeKm != nil {
			if _, err := autoMergeTx(ctx, tx, []string{code}); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "plaza.country", "plaza_country", 0, map[string]any{"country": code, "in": in})
	})
}

// SetCommunityPause turns the platform's switch on or off (§12.5): no
// customer writes anywhere while it is on; the stores' posts go on.
func (a *App) SetCommunityPause(ctx context.Context, actor AdminActor, on bool) error {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		r, err := readCommunityRules(ctx, tx)
		if err != nil {
			return err
		}
		if r.Paused == on {
			return nil
		}
		r.Paused, r.PausedAt = on, nil
		if on {
			now := time.Now()
			r.PausedAt = &now
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=$1, updated_at=now(), updated_by=$2`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.pause", "community_settings", 0, map[string]any{"on": on})
	})
	if err == nil {
		forgetCommunity()
	}
	return err
}

// ---- a store kept out of the plaza ----

// pausePlaza keeps a store out of the plaza for days; its store page goes
// on (§11.4). The store is told by the platform's message.
func (a *App) pausePlaza(ctx context.Context, tx pgx.Tx, actor AdminActor, branchID int64, days, rule int, note string, caseID int64) error {
	until := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	if _, err := tx.Exec(ctx, `INSERT INTO moderation_actions (case_id, kind, branch_id, rule, until, days, note, by_admin)
		VALUES (nullif($1,0),'plaza_pause',$2,$3,$4,$5,$6,nullif($7,0))`, caseID, branchID, rule, until, days, cutText(note, 1000), actor.ID); err != nil {
		return err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: branchID,
		Text: fmt.Sprintf("你的门店 %d 天内不能进附近广场（社区规范第 %d 条），店铺页的动态照常显示。觉得处理错了，可以在 %d 天内到“店铺动态”里点“申诉”。",
			days, rule, rules.AppealDays)})
}

// PausePlazaIn keeps a store out of the plaza from its page in the back office.
type PausePlazaIn struct {
	Days int    `json:"days"`
	Rule int    `json:"rule"`
	Note string `json:"note"`
}

// PausePlazaStore keeps a store out of the plaza for 7 or 30 days.
func (a *App) PausePlazaStore(ctx context.Context, actor AdminActor, branchID int64, in PausePlazaIn) error {
	if in.Days != 7 && in.Days != 30 {
		return ErrValidation("keep a store out of the plaza for 7 or 30 days")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL)`, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if err := a.pausePlaza(ctx, tx, actor, branchID, in.Days, in.Rule, strings.TrimSpace(in.Note), 0); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "plaza.pause_store", "branch", branchID, in)
	})
}

// LiftPlazaPause lets a store into the plaza again before its time.
func (a *App) LiftPlazaPause(ctx context.Context, actor AdminActor, actionID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1 AND kind='plaza_pause' AND lifted_at IS NULL AND until > now()`, actionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_PAUSED", "the store is not kept out of the plaza")
		}
		return adminAudit(ctx, tx, actor, "plaza.lift_pause", "moderation_action", actionID, nil)
	})
}

// ---- a person's name and picture ----

// takeDownPerson resets a customer's name and takes their picture, the
// cover and the line of their page away (a report on their page that was
// upheld; docs/PROFILE_MOMENTS_DESIGN.md §6.2).
func (a *App) takeDownPerson(ctx context.Context, tx pgx.Tx, customerID int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM customer_avatars WHERE customer_id=$1`, customerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customers SET nickname=$2, avatar_at=NULL WHERE id=$1`, customerID, fmt.Sprintf("食客 %04d", rand.IntN(10000))); err != nil {
		return err
	}
	// the 7 days before the next new name count from here: the name taken
	// down is not put back a minute later (review 5b80f72 B24-21)
	// and the line's: its 7 days count from here, with no change left
	_, err := tx.Exec(ctx, `UPDATE community_profiles SET name_at=now(), bio='', cover='', bio_at=now(), bio_n=$2 WHERE customer_id=$1`, customerID, bioTimes)
	return err
}

// ---- the same again ----

// CleanSame takes down, in one go, the posts and comments of the last two
// days with the same text as a case's (§12.3: "一键清理这一批"). Each writer
// is told, as for any removal, and may appeal.
func (a *App) CleanSame(ctx context.Context, actor AdminActor, caseID int64, rule int) (int, error) {
	if rule < 1 || rule > 6 {
		rule = 5
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var kind string
		var target int64
		if err := tx.QueryRow(ctx, `SELECT target_kind, target_id FROM moderation_cases WHERE id=$1`, caseID).Scan(&kind, &target); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var key string
		switch kind {
		case "post":
			err = tx.QueryRow(ctx, `SELECT same_key FROM posts WHERE id=$1`, target).Scan(&key)
		case "comment":
			err = tx.QueryRow(ctx, `SELECT same_key FROM post_comments WHERE id=$1`, target).Scan(&key)
		case "news_comment":
			err = tx.QueryRow(ctx, `SELECT same_key FROM news_comments WHERE id=$1`, target).Scan(&key)
		}
		if err != nil && !isNoRows(err) {
			return err
		}
		if key == "" {
			return Err(http.StatusConflict, "NOT_SAME", "nothing else has the same text")
		}
		rows, err := tx.Query(ctx, `SELECT 'post', id FROM posts WHERE same_key=$1 AND author='customer' AND created_at > now() - interval '2 days'
				AND status NOT IN ('deleted', 'removed')
			UNION ALL SELECT 'comment', id FROM post_comments WHERE same_key=$1 AND author='customer' AND created_at > now() - interval '2 days'
				AND status NOT IN ('deleted', 'removed')
			UNION ALL SELECT 'news_comment', id FROM news_comments WHERE same_key=$1 AND author='customer' AND created_at > now() - interval '2 days'
				AND status NOT IN ('deleted', 'removed')`, key)
		if err != nil {
			return err
		}
		type one struct {
			k  string
			id int64
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var o one
			return o, r.Scan(&o.k, &o.id)
		})
		if err != nil {
			return err
		}
		for _, o := range list {
			t, err := a.loadTarget(ctx, tx, o.k, o.id, true)
			if err == ErrNotFound {
				continue
			}
			if err != nil {
				return err
			}
			if err := setTargetStatus(ctx, tx, t, "removed"); err != nil {
				return err
			}
			act, err := a.recordAction(ctx, tx, actionIn{Kind: "remove", Target: t, Rule: rule, Auto: true, Note: "重复内容一键清理", By: actor.ID})
			if err != nil {
				return err
			}
			if err := strike(ctx, tx, t.CustomerID); err != nil {
				return err
			}
			if err := a.noticeAction(ctx, tx, rules, act); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$3, decision='remove', rule=$4,
				note='重复内容一键清理' WHERE target_kind=$1 AND target_id=$2 AND status='open'`, o.k, o.id, actor.ID, rule); err != nil {
				return err
			}
			if err := a.tellReporters(ctx, tx, o.k, o.id, "removed"); err != nil {
				return err
			}
			n++
		}
		return adminAudit(ctx, tx, actor, "community.clean_same", "moderation_case", caseID, map[string]any{"removed": n, "rule": rule})
	})
	return n, err
}
