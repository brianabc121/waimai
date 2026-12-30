package app

import (
	"context"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the platform is shown of "推荐" without anything being kept of it
// (docs/PLAZA_RECO_DESIGN.md §12.3, §12.5): "推荐试算" (a first page by the
// numbers on the page, saved or not, beside the same by the rules as saved),
// "查一查" of a reader (what is kept of their liking, and the first page
// they would be given now with why each post is there) and of a post (what
// it is about, how far it may travel, who met it, and the platform's hand on
// those).

// RecoTryRow is a post of such a first page with what put it there.
type RecoTryRow struct {
	ID     int64  `json:"id"`
	Body   string `json:"body"`
	Author string `json:"author"`
	Store  bool   `json:"store"`
	City   string `json:"city"`
	// Src: how it came there (recoCand.via): city, follow, hot, country,
	// world, trial, fresh, like, alike; Ring: where it is from, seen from
	// the city read; Rule: which rule of the mixing gave it its place
	// (recoCand.Rule)
	Src  string `json:"src"`
	Ring string `json:"ring"`
	Rule string `json:"rule"`
	// the four factors of its score (§8.3) and what a group order or a
	// meetup about to end counts besides (1: nothing)
	Q     float64 `json:"q"`
	Like  float64 `json:"like"`
	Fresh float64 `json:"fresh"`
	Dist  float64 `json:"dist"`
	Soon  float64 `json:"soon"`
	Score float64 `json:"score"`
	// Fit: how well it fits the reader, 0–1 (what Like is made of); Tags:
	// its tags, the heaviest first; Views: how many met it; New: it is
	// still short of its first readers (RC28)
	Fit   float64  `json:"fit"`
	Tags  []string `json:"tags"`
	Views int      `json:"views"`
	New   bool     `json:"new,omitempty"`
}

// RecoTryPage is a first page: its posts in order, and what it was taken from.
type RecoTryPage struct {
	Rows []RecoTryRow `json:"rows"`
	// Found: the candidates found; Sources: how many of them in each place
	Found   int            `json:"found"`
	Sources map[string]int `json:"sources"`
}

// recoDry works out the first batch of "推荐" of a city for a reader by the
// rules given, with nothing kept of it: no pool, nothing counted as shown.
// made: a reader made up (their liking is that); nil reads v's.
func (a *App) recoDry(ctx context.Context, rr RecoRules, v PostViewer, p *plazaInfo, made *taste, lang string) (*RecoTryPage, error) {
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	stores, _, err := plazaStores(ctx, a.DB, p.ID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	q := PlazaQuery{Tab: "rec", Lang: v.Lang}
	run := &recoRun{a: a, v: v, p: p, stores: stores, hr: hr, rr: rr, q: q, now: now, localEnd: -1, made: made}
	if run.pool, err = a.recoFind(ctx, v, p, stores, hr, rr, q, nil, now, nil, nil); err != nil {
		return nil, err
	}
	if _, err := run.chaseInto(ctx); err != nil {
		return nil, err
	}
	if _, err := run.pick(ctx); err != nil {
		return nil, err
	}
	out := &RecoTryPage{Rows: []RecoTryRow{}, Found: len(run.pool.C), Sources: map[string]int{}}
	for _, c := range run.pool.C {
		src := c.Src
		if c.By != "" {
			src = c.By
		}
		out.Sources[src]++
	}
	ids := make([]int64, len(run.picks))
	for i, c := range run.picks {
		ids[i] = c.ID
	}
	faces, err := a.recoFaces(ctx, ids, lang)
	if err != nil {
		return nil, err
	}
	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	for _, c := range run.picks {
		f := faces[c.ID]
		row := RecoTryRow{ID: c.ID, Body: f.Body, Author: f.Author, Store: c.Store, City: f.City, Src: c.via(), Ring: c.Ring, Rule: c.Rule,
			Q: round3(c.Q), Like: 1, Fresh: round3(run.rm.fresh(c.Life, time.Unix(c.At, 0), now)), Dist: round3(run.rm.dist(c.Ring, c.Km)), Soon: 1,
			Score: round3(run.rm.score(c, now)), Tags: []string{}, Views: c.Views, New: c.Trial}
		if c.Like > 0 {
			row.Like = round3(c.Like)
		}
		if c.Soon {
			row.Soon = run.rm.SoonBy
		}
		fit, _, _ := run.tst.fitOf(run.rm, c)
		row.Fit = round3(fit)
		for _, x := range c.Tags {
			if i := slices.IndexFunc(tags, func(t *RecoTag) bool { return int64(t.ID) == x.ID }); i >= 0 {
				row.Tags = append(row.Tags, tags[i].name(lang))
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// recoFace is a post as the platform's lists of "推荐" name it.
type recoFace struct {
	Body, Author, City string
}

// recoFaces reads the first words of some posts, who wrote them and where.
func (a *App) recoFaces(ctx context.Context, ids []int64, lang string) (map[int64]recoFace, error) {
	out := map[int64]recoFace{}
	if len(ids) == 0 {
		return out, nil
	}
	type line struct {
		id, brand, customer int64
		body, city          string
	}
	rows, err := a.DB.Query(ctx, `SELECT p.id, coalesce(p.brand_id, 0), coalesce(p.customer_id, 0),
			left(regexp_replace(coalesce(nullif(p.body, ''), (SELECT m.title FROM meetups m WHERE m.id = p.meetup_id), ''), '\s+', ' ', 'g'), 80),
			coalesce(CASE WHEN $2 IN ('zh', 'zh-Hant') THEN z.name ELSE coalesce(nullif(z.names->>$2, ''), nullif(z.names->>'en', ''), z.name) END, '')
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE p.id = ANY($1::bigint[])`, ids, lang)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
		var l line
		return l, r.Scan(&l.id, &l.brand, &l.customer, &l.body, &l.city)
	})
	if err != nil {
		return nil, err
	}
	var brands, customers []int64
	for _, l := range lines {
		if l.brand != 0 {
			brands = append(brands, l.brand)
		} else {
			customers = append(customers, l.customer)
		}
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	cf, err := customerFaces(ctx, a.DB, customers)
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		f := recoFace{Body: l.body, City: l.city}
		if l.brand != 0 {
			f.Author = bf[l.brand].Name
		} else {
			f.Author = cf[l.customer].Name
		}
		out[l.id] = f
	}
	return out, nil
}

// RecoTryIn is what "推荐试算" is asked: the numbers on the page, a city,
// and whom to read it as.
type RecoTryIn struct {
	Rules   RecoRulesIn `json:"rules"`
	PlazaID int64       `json:"plaza_id"`
	// Reader: new (nothing is known of them), tags (one who picked Tags as
	// their interests and did nothing else), customer (the account CustomerID,
	// as they are now)
	Reader     string  `json:"reader"`
	Tags       []int64 `json:"tags"`
	CustomerID int64   `json:"customer_id"`
}

// RecoTry is its answer: the first page by the rules as saved, and by the
// numbers given.
type RecoTry struct {
	City string      `json:"city"`
	Now  RecoTryPage `json:"now"`
	Then RecoTryPage `json:"then"`
	// Same: the numbers given are the saved ones
	Same bool `json:"same"`
	// Moved: of the posts of Then, how many are not in Now or stand elsewhere
	Moved int `json:"moved"`
}

// recoTryTagsMax: so many tags a made-up reader may be given
const recoTryTagsMax = 12

// TryRecoRules answers what the first page of "推荐" of a city would be for
// a reader by the numbers given, beside what it is by the rules as saved
// (§12.3). Nothing is kept: no reader's pool, nothing counted as shown.
// Reading it as a real account looks at that person's liking, and is
// written to the platform's log.
func (a *App) TryRecoRules(ctx context.Context, actor AdminActor, in RecoTryIn, lang string) (*RecoTry, error) {
	if err := in.Rules.whole(); err != nil {
		return nil, err
	}
	rules := in.Rules.RecoRules
	saved, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	p, err := loadPlaza(ctx, a.DB, in.PlazaID)
	if err != nil {
		return nil, err
	}
	v := PostViewer{Platform: true, Lang: lang}
	// made: the reader made up, by each set of rules
	made := func(RecoRules) *taste { return nil }
	switch in.Reader {
	case "", "new":
		made = func(rr RecoRules) *taste { return rr.tasteFrom(nil) }
	case "tags":
		if len(in.Tags) == 0 || len(in.Tags) > recoTryTagsMax {
			return nil, ErrValidation("pick one to twelve tags")
		}
		tags, err := recoTags(ctx, a.DB, true)
		if err != nil {
			return nil, err
		}
		var refs []int64
		for _, id := range in.Tags {
			if !slices.ContainsFunc(tags, func(t *RecoTag) bool { return int64(t.ID) == id }) {
				return nil, ErrValidation("unknown tag")
			}
			if !slices.Contains(refs, id) {
				refs = append(refs, id)
			}
		}
		// as picking them writes it (RecoPick): each tag has the points of
		// "pick" in both ledgers
		made = func(rr RecoRules) *taste {
			lines := make([]tasteLine, len(refs))
			for i, id := range refs {
				lines[i] = tasteLine{Kind: "tag", Ref: id, Long: rr.Acts["pick"], Recent: rr.Acts["pick"]}
			}
			return rr.tasteFrom(lines)
		}
	case "customer":
		// in the language of their own pages: what is from another country is
		// picked by it
		if err := a.DB.QueryRow(ctx, `SELECT lang FROM customers WHERE id=$1 AND closed_at IS NULL`, in.CustomerID).Scan(&v.Lang); err != nil {
			if isNoRows(err) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		v.CustomerID = in.CustomerID
		if err := adminAudit(ctx, a.DB, actor, "community.reco_reader", "customer", in.CustomerID, map[string]any{"for": "try", "plaza": p.ID}); err != nil {
			return nil, err
		}
	default:
		return nil, ErrValidation("unknown reader")
	}
	out := &RecoTry{City: p.nameIn(lang), Same: len(recoDiff(saved, rules)) == 0}
	now, err := a.recoDry(ctx, saved, v, p, made(saved), lang)
	if err != nil {
		return nil, err
	}
	out.Now = *now
	then := now
	if !out.Same {
		if then, err = a.recoDry(ctx, rules, v, p, made(rules), lang); err != nil {
			return nil, err
		}
	}
	out.Then = *then
	for i, r := range out.Then.Rows {
		if i >= len(out.Now.Rows) || out.Now.Rows[i].ID != r.ID {
			out.Moved++
		}
	}
	return out, nil
}

// ---- 查一查: a reader ----

// RecoReaderHit is an account found by a name, a handle, a number or its id.
type RecoReaderHit struct {
	ID       int64  `json:"id"`
	Nickname string `json:"nickname"`
	Handle   string `json:"handle"`
	Phone    string `json:"phone"`
	// Ops: an account of the platform (docs/OPS_API_DESIGN.md YY12a: the back office always says so)
	Ops bool `json:"ops,omitempty"`
}

// RecoReaders finds the accounts to look at: by their id, name, handle or
// phone number; ten at most.
func (a *App) RecoReaders(ctx context.Context, q string) ([]RecoReaderHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []RecoReaderHit{}, nil
	}
	id, _ := strconv.ParseInt(strings.TrimPrefix(q, "#"), 10, 64)
	rows, err := a.DB.Query(ctx, `SELECT c.id, coalesce(c.nickname, ''), coalesce(p.handle, ''), c.phone
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id
		WHERE c.closed_at IS NULL AND (c.id = $3 OR c.nickname ILIKE '%' || $1 || '%' OR p.handle = lower($1) OR `+phoneHas("c.phone", "$2")+`)
		ORDER BY (c.id = $3) DESC, c.id DESC LIMIT 10`, q, phoneLook(q), id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RecoReaderHit, error) {
		var h RecoReaderHit
		err := r.Scan(&h.ID, &h.Nickname, &h.Handle, &h.Phone)
		h.Ops = opsPhone(h.Phone)
		return h, err
	})
	if out == nil {
		out = []RecoReaderHit{}
	}
	return out, err
}

// RecoLookLine is an interest of a reader: what is left in the two ledgers,
// what this sitting has, and how strong it counts (0–1, §8.2).
type RecoLookLine struct {
	Kind     string  `json:"kind"`
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Long     float64 `json:"long"`
	Recent   float64 `json:"recent"`
	Now      float64 `json:"now"`
	Strength float64 `json:"strength"`
	// Picked: they said so themselves; Muted: "少看这类内容" holds; Rest:
	// it rests from "换换口味"
	Picked bool `json:"picked,omitempty"`
	Muted  bool `json:"muted,omitempty"`
	Rest   bool `json:"rest,omitempty"`
}

// RecoLookWho is a writer or a store a reader is close to, or does not want
// to be shown.
type RecoLookWho struct {
	// Kind: c a person, b a store
	Kind string  `json:"kind"`
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	W    float64 `json:"w"`
}

// RecoLookNo is a "不感兴趣" of a reader.
type RecoLookNo struct {
	PostID int64  `json:"post_id"`
	Body   string `json:"body"`
	// Kind: post (this one), author (its writer), tag (its kind: Tag)
	Kind string    `json:"kind"`
	Tag  string    `json:"tag,omitempty"`
	At   time.Time `json:"at"`
}

// RecoReader is what "查一查" shows of a reader (§12.5).
type RecoReader struct {
	RecoReaderHit
	// their own settings (RC69): On, "按我的兴趣推荐"; Orders, their orders
	// may say what they like; Mix, more of the city, even, or more from
	// everywhere; AskedAt, when they picked (or passed) their interests;
	// ResetAt, when they last cleared what is remembered
	On      bool       `json:"on"`
	Orders  bool       `json:"orders"`
	Mix     string     `json:"mix"`
	AskedAt *time.Time `json:"asked_at,omitempty"`
	ResetAt *time.Time `json:"reset_at,omitempty"`
	// Form: the form they like, video or picture; "" neither more
	Form  string         `json:"form"`
	Tags  []RecoLookLine `json:"tags"`
	Words []RecoLookLine `json:"words"`
	// Close: the writers and stores they are close to, the closest first;
	// Quiet: those whose posts they do not want to be shown
	Close []RecoLookWho `json:"close"`
	Quiet []RecoLookWho `json:"quiet"`
	No    []RecoLookNo  `json:"no"`
	// the first page they would be given now, in the city they read (or
	// the one asked for)
	PlazaID int64        `json:"plaza_id"`
	City    string       `json:"city"`
	Page    *RecoTryPage `json:"page,omitempty"`
}

// what "查一查" lists of a reader at most
const (
	recoLookWords = 40
	recoLookClose = 20
	recoLookNos   = 20
)

// RecoReaderOf answers what is kept of a reader's liking and the first page
// of "推荐" they would be given now (plazaID: in that city; 0: the one they
// read last). It looks at one person's liking: written to the platform's
// log, with who looked.
func (a *App) RecoReaderOf(ctx context.Context, actor AdminActor, customerID, plazaID int64, lang string) (*RecoReader, error) {
	out := &RecoReader{Tags: []RecoLookLine{}, Words: []RecoLookLine{}, Close: []RecoLookWho{}, Quiet: []RecoLookWho{}, No: []RecoLookNo{}}
	var home int64
	// theirs: the language of their own pages, by which what they can read is
	// picked; lang is the platform's page's
	var theirs string
	err := a.DB.QueryRow(ctx, `SELECT c.id, coalesce(c.nickname, ''), coalesce(p.handle, ''), c.phone, coalesce(p.reco_on, true), coalesce(p.reco_orders, true),
			coalesce(p.reco_mix, 'even'), p.reco_asked_at, p.reco_reset_at, coalesce(p.plaza_id, 0), c.lang
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1 AND c.closed_at IS NULL`, customerID).
		Scan(&out.ID, &out.Nickname, &out.Handle, &out.Phone, &out.On, &out.Orders, &out.Mix, &out.AskedAt, &out.ResetAt, &home, &theirs)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out.Ops = opsPhone(out.Phone)
	if err := adminAudit(ctx, a.DB, actor, "community.reco_reader", "customer", customerID, map[string]any{"for": "look"}); err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	tagName := func(id int64) string {
		if i := slices.IndexFunc(tags, func(t *RecoTag) bool { return int64(t.ID) == id }); i >= 0 {
			return tags[i].name(lang)
		}
		return ""
	}
	// what is kept, as "推荐" reads it (tasteOf), with the names
	var lines []tasteLine
	var looks []RecoLookLine
	err = rowsEach(ctx, a.DB, `SELECT ci.kind, ci.ref_id, `+fadeSQL("ci.w_long", "$2")+`, `+fadeSQL("ci.w_recent", "$3")+`,
			CASE WHEN ci.now_at > now() - make_interval(mins => $4::int) THEN ci.now_w ELSE 0 END,
			coalesce(ci.muted_until > now(), false),
			coalesce(ci.skip_at > now() - make_interval(mins => $4::int), false) AND ci.now_skips >= $5::int,
			coalesce(ci.fresh_until > now(), false), ci.picked,
			CASE WHEN ci.kind = 'kw' THEN coalesce((SELECT k.shown FROM reco_keywords k WHERE k.id = ci.ref_id), '') ELSE '' END
		FROM customer_interests ci WHERE ci.customer_id = $1
			AND (ci.kind = 'kw' OR ci.ref_id IN (SELECT rt.id FROM reco_tags rt WHERE NOT rt.off))`,
		[]any{customerID, rr.LongDays, rr.RecentDays, rr.NowMinutes, max(rr.SkipRun, 1)}, func(rows pgx.Rows) error {
			var l tasteLine
			var k RecoLookLine
			if err := rows.Scan(&l.Kind, &l.Ref, &l.Long, &l.Recent, &l.Now, &l.Muted, &l.Slow, &l.Rest, &k.Picked, &k.Name); err != nil {
				return err
			}
			k.Kind, k.ID, k.Long, k.Recent, k.Now, k.Muted, k.Rest = l.Kind, l.Ref, round3(l.Long), round3(l.Recent), round3(l.Now), l.Muted, l.Rest
			if l.Kind == "tag" {
				k.Name = tagName(l.Ref)
			}
			lines = append(lines, l)
			looks = append(looks, k)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// one who switched it off has nothing kept but what they asked to see
	// less of (tasteForget)
	t := rr.tasteFrom(lines)
	for _, k := range looks {
		if k.Kind == "tag" {
			k.Strength = round3(t.Tags[k.ID])
			out.Tags = append(out.Tags, k)
		} else {
			k.Strength = round3(t.Kws[k.ID])
			out.Words = append(out.Words, k)
		}
	}
	byStrength := func(ls []RecoLookLine) {
		sort.SliceStable(ls, func(i, j int) bool {
			if ls[i].Strength != ls[j].Strength {
				return ls[i].Strength > ls[j].Strength
			}
			if ls[i].Long != ls[j].Long {
				return ls[i].Long > ls[j].Long
			}
			return ls[i].ID < ls[j].ID
		})
	}
	byStrength(out.Tags)
	byStrength(out.Words)
	out.Words = out.Words[:min(len(out.Words), recoLookWords)]

	// whom they are close to, and the form they like
	var forms [2]float64
	type who struct {
		kind string
		id   int64
		w    float64
	}
	var close, quiet []who
	err = rowsEach(ctx, a.DB, `SELECT 'a', ci.kind, ci.ref_id, `+fadeSQL("ci.w", "$2")+` FROM customer_affinity ci WHERE ci.customer_id = $1
		UNION ALL SELECT 'q', qa.kind, qa.author_id, 0 FROM customer_quiet_authors qa WHERE qa.customer_id = $1`,
		[]any{customerID, rr.LongDays}, func(rows pgx.Rows) error {
			var what string
			var w who
			if err := rows.Scan(&what, &w.kind, &w.id, &w.w); err != nil {
				return err
			}
			switch {
			case what == "q":
				quiet = append(quiet, w)
			case w.kind == "f":
				forms[min(max(w.id, 0), 1)] = w.w
			case w.w >= 0.05:
				close = append(close, w)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if all := forms[0] + forms[1]; all >= tasteFormMin {
		switch {
		case forms[1] >= tasteFormShare*all:
			out.Form = "video"
		case forms[0] >= tasteFormShare*all:
			out.Form = "picture"
		}
	}
	sort.SliceStable(close, func(i, j int) bool { return close[i].w > close[j].w })
	close = close[:min(len(close), recoLookClose)]
	var people, brands []int64
	for _, w := range append(append([]who{}, close...), quiet...) {
		if w.kind == "c" {
			people = append(people, w.id)
		} else {
			brands = append(brands, w.id)
		}
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	named := func(ws []who) []RecoLookWho {
		ls := []RecoLookWho{}
		for _, w := range ws {
			l := RecoLookWho{Kind: w.kind, ID: w.id, W: round3(w.w), Name: cf[w.id].Name}
			if w.kind == "b" {
				l.Name = bf[w.id].Name
			}
			ls = append(ls, l)
		}
		return ls
	}
	out.Close, out.Quiet = named(close), named(quiet)

	err = rowsEach(ctx, a.DB, `SELECT fb.post_id, fb.kind, coalesce(fb.tag_id, 0), fb.created_at,
			left(regexp_replace(coalesce(p.body, ''), '\s+', ' ', 'g'), 60)
		FROM post_feedback fb JOIN posts p ON p.id = fb.post_id WHERE fb.customer_id = $1 ORDER BY fb.created_at DESC, fb.post_id DESC LIMIT $2`,
		[]any{customerID, recoLookNos}, func(rows pgx.Rows) error {
			var n RecoLookNo
			var tag int64
			if err := rows.Scan(&n.PostID, &n.Kind, &tag, &n.At, &n.Body); err != nil {
				return err
			}
			n.Tag = tagName(tag)
			out.No = append(out.No, n)
			return nil
		})
	if err != nil {
		return nil, err
	}

	// the first page they would be given now
	if plazaID == 0 {
		plazaID = home
	}
	if plazaID != 0 {
		// a city that is gone since they read it: no page
		p, err := loadPlaza(ctx, a.DB, plazaID)
		if err != nil && err != errPlazaNotFound {
			return nil, err
		}
		if p != nil {
			out.PlazaID, out.City = p.ID, p.nameIn(lang)
			if out.Page, err = a.recoDry(ctx, rr, PostViewer{CustomerID: customerID, Platform: true, Lang: theirs}, p, nil, lang); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// ---- 查一查: a post ----

// RecoLookTag is a tag of a post with its share of it.
type RecoLookTag struct {
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	W    float64 `json:"w"`
}

// RecoLookRing is the readers of a post from one distance: how many met it
// there, how many opened it, and what they made of it against the average
// of its kind, times a hundred (-1: nobody met it there).
type RecoLookRing struct {
	// Scope: city (its own city, or not known), near, country, world
	Scope string `json:"scope"`
	Views int    `json:"views"`
	Q     int    `json:"q"`
}

// RecoLookFan is a kind of reader "推荐" showed a post to: those whose
// strongest interest is the tag.
type RecoLookFan struct {
	Tag    string `json:"tag"`
	People int    `json:"people"`
}

// RecoPost is what "查一查" shows of a post (§12.5).
type RecoPost struct {
	ID      int64     `json:"id"`
	Body    string    `json:"body"`
	Author  string    `json:"author"`
	Store   bool      `json:"store"`
	City    string    `json:"city"`
	Country string    `json:"country"`
	At      time.Time `json:"at"`
	// In: it is out in the plaza for everyone (else Status says what it is)
	In     bool   `json:"in"`
	Status string `json:"status"`
	// what it is about, and who said so (rule, ai, admin; author for how
	// far it travels where its writer keeps it near)
	Tags     []RecoLookTag `json:"tags"`
	TagsBy   string        `json:"tags_by"`
	Words    []string      `json:"words"`
	Travel   string        `json:"travel"`
	TravelBy string        `json:"travel_by"`
	Life     string        `json:"life"`
	LifeBy   string        `json:"life_by"`
	Score    int           `json:"score"`
	ScoreBy  string        `json:"score_by"`
	TaggedAt *time.Time    `json:"tagged_at,omitempty"`
	// Off: the platform keeps it out of "推荐"
	Off bool `json:"off"`
	// its first readers (RC28): Trial, it still is short of them; TrialSeen
	// how many it had when its first day ended (nil: not ended, or it had
	// no trial); TrialViews, TrialUntil: how many it is to have, by when
	Trial      bool       `json:"trial"`
	TrialSeen  *int       `json:"trial_seen,omitempty"`
	TrialViews int        `json:"trial_views"`
	TrialUntil *time.Time `json:"trial_until,omitempty"`
	// its heat in short (the page "热门动态" has all of it)
	Heat    int    `json:"heat"`
	Tier    int    `json:"tier"`
	Q       int    `json:"q"`
	Views   int    `json:"views"`
	People  int    `json:"people"`
	ReachKm int    `json:"reach_km"`
	Mode    string `json:"mode"`
	// Quality: the first factor of its score in "推荐" (§8.3)
	Quality float64        `json:"quality"`
	Rings   []RecoLookRing `json:"rings"`
	// whom "推荐" showed it to (signed-in readers): Readers of them, Fans by
	// their strongest interest (NoTaste: those nothing is known of), and by
	// how it came there (Via)
	Readers int            `json:"readers"`
	NoTaste int            `json:"no_taste"`
	Fans    []RecoLookFan  `json:"fans"`
	Via     map[string]int `json:"via"`
	// NoCount: how many said "不感兴趣" of it; Alike: the posts kept as alike to it
	NoCount int `json:"no_count"`
	Alike   int `json:"alike"`
}

// ringOf is what the readers from exactly so far made of a post (0 its
// city, 1 near, 2 its country, 3 abroad): how many met it and their points
// a reader against the average, times a hundred (-1 where none met it or
// there is no average).
func (r HeatRules) ringOf(c *heatCounts, at int, base float64) (views, q100 int) {
	if c == nil || at < 0 || at > 3 {
		return 0, -1
	}
	views = c.views[at]
	if views == 0 || base <= 0 {
		return views, -1
	}
	one := func(kind string) float64 {
		if c.w[kind] == nil {
			return 0
		}
		return c.w[kind][at]
	}
	pos := 0.0
	for _, k := range heatKinds {
		pos += one(k) * r.Points[k]
	}
	neg := -one(heatDislike) * r.Points[heatDislike]
	pts := pos - math.Max(0, math.Min(neg, pos*float64(r.NegCap)/100))
	return views, int(math.Round(math.Max(0, pts) / float64(views) / base * 100))
}

// RecoPostOf answers what "查一查" shows of a post.
func (a *App) RecoPostOf(ctx context.Context, id int64, lang string) (*RecoPost, error) {
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &RecoPost{ID: id, Tags: []RecoLookTag{}, Words: []string{}, Rings: []RecoLookRing{}, Fans: []RecoLookFan{}, Via: map[string]int{}, TrialViews: rr.TrialViews}
	var taggedBy, form, plaza string
	var tagsAdmin, lifeAdmin, scoreAI bool
	var offAt *time.Time
	var views, q100, tier int
	args := []any{id}
	arg := func(x any) string { args = append(args, x); return "$" + strconv.Itoa(len(args)) }
	err = a.DB.QueryRow(ctx, `SELECT p.status, p.plaza, p.publish_at, coalesce(z.country_code, ''), (`+heatInSQL+`),
			p.travel, p.travel_by, p.life, p.life_by_admin, p.content_score, p.score_by_ai, p.tagged_by, p.tags_by_admin, p.tagged_at, p.reco_off_at,
			p.heat, p.heat_tier, p.heat_q, p.heat_views, p.heat_people, p.reach_km, p.reach_mode, p.trial_seen,
			`+heatFormSQL+`, p.author = 'brand',
			`+recoTrialSQL(rr, arg)+`
		FROM posts p LEFT JOIN plazas z ON z.id = p.plaza_id WHERE p.id=$1 AND p.status <> 'deleted'`, args...).
		Scan(&out.Status, &plaza, &out.At, &out.Country, &out.In, &out.Travel, &out.TravelBy, &out.Life, &lifeAdmin, &out.Score, &scoreAI, &taggedBy, &tagsAdmin,
			&out.TaggedAt, &offAt, &out.Heat, &tier, &q100, &views, &out.People, &out.ReachKm, &out.Mode, &out.TrialSeen, &form, &out.Store, &out.Trial)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out.Tier, out.Q, out.Views, out.Off = tier, q100, views, offAt != nil
	// a post kept out of "推荐" has no first readers to wait for there
	out.Trial = out.Trial && out.In && !out.Off
	if out.Status == "published" && plaza != "in" {
		out.Status = "out"
	}
	if taggedBy == "" {
		taggedBy = "rule"
	}
	out.TagsBy, out.LifeBy, out.ScoreBy = taggedBy, taggedBy, "rule"
	// the model gives the score also where the rules say what the post is
	// about (社区规则 ai_tags_off, §25.9)
	if scoreAI {
		out.ScoreBy = "ai"
	}
	if tagsAdmin {
		out.TagsBy = "admin"
	}
	if lifeAdmin {
		out.LifeBy = "admin"
	}
	if out.Trial {
		until := out.At.Add(time.Duration(rr.TrialHours) * time.Hour)
		out.TrialUntil = &until
	}
	out.Quality = round3(rr.quality(views, q100, out.Score, tier, rr.PassViews))
	faces, err := a.recoFaces(ctx, []int64{id}, lang)
	if err != nil {
		return nil, err
	}
	f := faces[id]
	out.Body, out.Author, out.City = f.Body, f.Author, f.City

	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	tagName := func(id int64) string {
		if i := slices.IndexFunc(tags, func(t *RecoTag) bool { return int64(t.ID) == id }); i >= 0 {
			return tags[i].name(lang)
		}
		return ""
	}
	err = rowsEach(ctx, a.DB, `SELECT pt.tag_id, pt.w FROM post_tags pt WHERE pt.post_id=$1 ORDER BY pt.w DESC, pt.tag_id`, []any{id}, func(rows pgx.Rows) error {
		var t RecoLookTag
		if err := rows.Scan(&t.ID, &t.W); err != nil {
			return err
		}
		t.Name, t.W = tagName(t.ID), round3(t.W)
		out.Tags = append(out.Tags, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT k.shown FROM post_keywords pk JOIN reco_keywords k ON k.id = pk.kw_id WHERE pk.post_id=$1 AND NOT k.off ORDER BY k.posts DESC, k.id`, id)
	if err != nil {
		return nil, err
	}
	if out.Words, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}
	if out.Words == nil {
		out.Words = []string{}
	}

	// who met it, by how far they were, and what they made of it
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := heatCountsAt(ctx, a.DB, []int64{id}, []time.Time{time.Now()}, hr, cr)
	if err != nil {
		return nil, err
	}
	env, err := readHeatEnv(ctx, a.DB, hr)
	if err != nil {
		return nil, err
	}
	base := env.base(out.Country, form)
	for i, scope := range []string{"city", "near", "country", "world"} {
		n, q := hr.ringOf(counts[heatKey{id, 0}], i, base)
		out.Rings = append(out.Rings, RecoLookRing{Scope: scope, Views: n, Q: q})
	}

	// whom "推荐" showed it to: by how it came there, and by what they like most
	err = rowsEach(ctx, a.DB, `SELECT s.via, count(DISTINCT s.who) FROM post_seen s WHERE s.post_id=$1 AND s.kind = 'view' AND s.via LIKE 'rec:%' GROUP BY 1`,
		[]any{id}, func(rows pgx.Rows) error {
			var via string
			var n int
			if err := rows.Scan(&via, &n); err != nil {
				return err
			}
			out.Via[strings.TrimPrefix(via, "rec:")] += n
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `WITH r AS (SELECT DISTINCT substr(s.who, 3)::bigint AS cid FROM post_seen s
			WHERE s.post_id=$1 AND s.kind = 'view' AND s.via LIKE 'rec:%' AND s.who LIKE 'c:%')
		SELECT coalesce(t.ref_id, 0), count(*) FROM r LEFT JOIN LATERAL (SELECT ci.ref_id FROM customer_interests ci
			WHERE ci.customer_id = r.cid AND ci.kind = 'tag' AND ci.w_long > 0 AND ci.ref_id IN (SELECT rt.id FROM reco_tags rt WHERE NOT rt.off)
			ORDER BY `+fadeSQL("ci.w_long", "$2")+` DESC, ci.ref_id LIMIT 1) t ON true
		GROUP BY 1 ORDER BY 2 DESC, 1`, []any{id, rr.LongDays}, func(rows pgx.Rows) error {
		var tag int64
		var n int
		if err := rows.Scan(&tag, &n); err != nil {
			return err
		}
		out.Readers += n
		if tag == 0 {
			out.NoTaste = n
		} else if len(out.Fans) < 8 {
			out.Fans = append(out.Fans, RecoLookFan{Tag: tagName(tag), People: n})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM post_feedback fb WHERE fb.post_id=$1), (SELECT count(*) FROM post_similar s WHERE s.post_id=$1)`, id).
		Scan(&out.NoCount, &out.Alike)
	return out, err
}

// RecoPostIn is the platform's hand on what a post is to "推荐" (§12.5).
// Each part is changed only when it is given.
type RecoPostIn struct {
	// Tags: its tags, one to three, the heaviest first (their shares are
	// worked out from their order: 3 : 2 : 1); TagsAuto gives them back to
	// the rules and the model
	Tags     *[]int64 `json:"tags"`
	TagsAuto bool     `json:"tags_auto"`
	// Travel: local, country, any ("" with TravelAuto: back to the rules)
	Travel     string `json:"travel"`
	TravelAuto bool   `json:"travel_auto"`
	// Life: fast, normal, ever; LifeAuto gives it back
	Life     string `json:"life"`
	LifeAuto bool   `json:"life_auto"`
	// Off: kept out of "推荐" (true), or let in again (false)
	Off *bool `json:"off"`
}

// recoHandTravel: what the platform may say of how far a post travels
// (local_only is its writer's own choice, not the platform's to make)
var recoHandTravel = []string{"local", "country", "any"}

// SaveRecoPost changes by hand what a post is about, how far it may travel,
// how long it stays useful, or keeps it out of "推荐" (§12.5, RC7, RC40).
// What is set by hand stays when the post is worked out again. Each change
// is written to the platform's log.
func (a *App) SaveRecoPost(ctx context.Context, actor AdminActor, id int64, in RecoPostIn, lang string) (*RecoPost, error) {
	defer a.PlazaChanged()
	if in.Travel != "" && !slices.Contains(recoHandTravel, in.Travel) {
		return nil, ErrValidation("unknown travel")
	}
	if in.Life != "" && !slices.Contains(recoLives, in.Life) {
		return nil, ErrValidation("unknown life")
	}
	var tagIDs []int64
	if in.Tags != nil {
		tagIDs = *in.Tags
		if len(tagIDs) < 1 || len(tagIDs) > recoTagsMax {
			return nil, ErrValidation("one to three tags")
		}
		live, err := recoTags(ctx, a.DB, true)
		if err != nil {
			return nil, err
		}
		for i, t := range tagIDs {
			if !slices.ContainsFunc(live, func(x *RecoTag) bool { return int64(x.ID) == t }) || slices.Contains(tagIDs[:i], t) {
				return nil, ErrValidation("unknown tag")
			}
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var travel, travelBy, life string
		var was []int64
		var off bool
		if err := tx.QueryRow(ctx, `SELECT p.travel, p.travel_by, p.life, p.reco_off_at IS NOT NULL,
				coalesce((SELECT array_agg(pt.tag_id::bigint ORDER BY pt.w DESC, pt.tag_id) FROM post_tags pt WHERE pt.post_id = p.id), '{}')
			FROM posts p WHERE p.id=$1 AND p.status <> 'deleted' FOR UPDATE OF p`, id).Scan(&travel, &travelBy, &life, &off, &was); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		changes := map[string]any{}
		again := false
		switch {
		case in.Tags != nil:
			if _, err := tx.Exec(ctx, `DELETE FROM post_tags WHERE post_id=$1`, id); err != nil {
				return err
			}
			// the first counts most: 3 : 2 : 1 of what there are
			total := 0
			for i := range tagIDs {
				total += recoTagsMax - i
			}
			for i, t := range tagIDs {
				w := math.Round(float64(recoTagsMax-i)/float64(total)*1000) / 1000
				if _, err := tx.Exec(ctx, `INSERT INTO post_tags (post_id, tag_id, w) VALUES ($1, $2, $3)`, id, t, w); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET tags_by_admin = true WHERE id=$1`, id); err != nil {
				return err
			}
			changes["tags"] = map[string]any{"from": was, "to": tagIDs}
		case in.TagsAuto:
			if _, err := tx.Exec(ctx, `UPDATE posts SET tags_by_admin = false WHERE id=$1`, id); err != nil {
				return err
			}
			changes["tags"], again = "auto", true
		}
		switch {
		case in.Travel != "":
			// one its writer keeps near ("只给附近的人看") is theirs to let go,
			// not the platform's: "local" would let its heat carry it out too
			if travelBy == "author" {
				return Err(409, "AUTHOR_KEEPS_NEAR", "its writer keeps this post near")
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET travel=$2, travel_by='admin' WHERE id=$1`, id, in.Travel); err != nil {
				return err
			}
			changes["travel"] = map[string]any{"from": travel, "to": in.Travel}
		case in.TravelAuto && travelBy == "admin":
			// one that asks for a recommendation is of its city meanwhile as
			// well (recoEdited)
			if _, err := tx.Exec(ctx, `UPDATE posts SET travel = CASE WHEN author = 'customer' AND topic = 'ask' THEN 'local_only' ELSE 'local' END,
				travel_by='rule' WHERE id=$1`, id); err != nil {
				return err
			}
			changes["travel"], again = "auto", true
		}
		switch {
		case in.Life != "":
			if _, err := tx.Exec(ctx, `UPDATE posts SET life=$2, life_by_admin = true WHERE id=$1`, id, in.Life); err != nil {
				return err
			}
			changes["life"] = map[string]any{"from": life, "to": in.Life}
		case in.LifeAuto:
			if _, err := tx.Exec(ctx, `UPDATE posts SET life_by_admin = false WHERE id=$1`, id); err != nil {
				return err
			}
			changes["life"], again = "auto", true
		}
		if in.Off != nil && *in.Off != off {
			if _, err := tx.Exec(ctx, `UPDATE posts SET reco_off_at = CASE WHEN $2 THEN now() END WHERE id=$1`, id, *in.Off); err != nil {
				return err
			}
			changes["off"] = *in.Off
		}
		if len(changes) == 0 {
			return nil
		}
		// what was given back is worked out again within the minute, by what
		// the model said of the post where it read it (posts.tag_said)
		if again {
			if _, err := tx.Exec(ctx, `UPDATE posts SET tagged_at = NULL WHERE id=$1`, id); err != nil {
				return err
			}
		}
		if err := recoPoolsOver(ctx, tx, 0); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.reco_post", "post", id, changes)
	})
	if err != nil {
		return nil, err
	}
	return a.RecoPostOf(ctx, id, lang)
}
