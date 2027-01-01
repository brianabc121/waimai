package app

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What a reader sees and sets of how "推荐" treats them
// (docs/PLAZA_RECO_DESIGN.md §10.3–§10.5): "不感兴趣" in its three kinds and
// taking it back, "为什么推荐这条", the page "推荐设置" (the switch, their
// interests, more of the city or of everywhere, their orders, clearing it
// all) and the interests picked the first time. Nothing here is told to a
// store or to another reader (RC47).

const (
	// recoMineTags, recoMineWords: the interests the page lists, beside those
	// the reader picked, and the words under each
	recoMineTags  = 12
	recoMineWords = 3
	// recoNewDays: an interest that grew within so many days is marked new
	recoNewDays = 3
	// recoPicksMax: the tags one may pick at a time
	recoPicksMax = 12
	// recoMineMin: an interest weaker than this is not listed
	recoMineMin = 0.05
)

// recoPickCodes are the tags offered the first time (RC48), in this order.
var recoPickCodes = []string{"eatout", "cooking", "drinks", "hotpot", "mart", "deals", "visa", "housing", "jobs", "kids", "weekend", "travel"}

// RecoTagName is a tag as a reader sees it.
type RecoTagName struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

// RecoMineWord is a keyword among a reader's interests.
type RecoMineWord struct {
	ID   int64  `json:"id"`
	Word string `json:"word"`
}

// RecoMineTag is one of a reader's interests: W how strong (0–1), Picked
// by themselves, New grown these days, Words the words they read most
// under it. Of one they asked to see less of, Days it still holds.
type RecoMineTag struct {
	ID     int            `json:"id"`
	Name   string         `json:"name"`
	W      float64        `json:"w"`
	Picked bool           `json:"picked,omitempty"`
	New    bool           `json:"new,omitempty"`
	Words  []RecoMineWord `json:"words,omitempty"`
	Days   int            `json:"days,omitempty"`
}

// RecoQuiet is a writer the reader does not want to be shown.
type RecoQuiet struct {
	ID   int64    `json:"id"`
	Face PostFace `json:"face"`
}

// RecoMine is the page "推荐设置" (RC69).
type RecoMine struct {
	On     bool   `json:"on"`
	Orders bool   `json:"orders"`
	Mix    string `json:"mix"`
	// Asked: they were asked to pick interests (RC48)
	Asked bool          `json:"asked"`
	Tags  []RecoMineTag `json:"tags"`
	Muted []RecoMineTag `json:"muted"`
	Quiet []RecoQuiet   `json:"quiet"`
	// All: every tag there is, for "+ 添加"; Picks: those offered the first time
	All   []RecoTagName `json:"all"`
	Picks []int         `json:"picks"`
}

// RecoMineOf answers it.
func (a *App) RecoMineOf(ctx context.Context, customerID int64, lang string) (*RecoMine, error) {
	out := &RecoMine{On: true, Orders: true, Mix: "even", Tags: []RecoMineTag{}, Muted: []RecoMineTag{}, Quiet: []RecoQuiet{}, All: []RecoTagName{}, Picks: []int{}}
	var asked *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT reco_on, reco_orders, reco_mix, reco_asked_at FROM community_profiles WHERE customer_id = $1`, customerID).
		Scan(&out.On, &out.Orders, &out.Mix, &asked); err != nil && !isNoRows(err) {
		return nil, err
	}
	out.Asked = asked != nil
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	tags, err := recoTags(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	nameOf := map[int64]string{}
	for _, t := range tags {
		out.All = append(out.All, RecoTagName{ID: t.ID, Name: t.name(lang), Group: t.Group})
		nameOf[int64(t.ID)] = t.name(lang)
	}
	for _, code := range recoPickCodes {
		if t := recoTagOf(tags, code); t != nil && !slices.Contains(out.Picks, t.ID) {
			out.Picks = append(out.Picks, t.ID)
		}
	}
	tst, err := a.tasteOf(ctx, a.DB, rr, customerID, nil)
	if err != nil {
		return nil, err
	}
	type line struct {
		kind         string
		ref          int64
		picked       bool
		under        int64
		muted        *time.Time
		grew         time.Time
		long, recent float64
	}
	// with their interests switched off, there is what they asked to see
	// less of, and no more
	rows, err := a.DB.Query(ctx, `SELECT ci.kind, ci.ref_id, ci.picked, coalesce(ci.under, 0), ci.muted_until, coalesce(ci.grew_at, ci.created_at),
			`+fadeSQL("ci.w_long", "$2")+`, `+fadeSQL("ci.w_recent", "$3")+`
		FROM customer_interests ci WHERE ci.customer_id = $1`, customerID, rr.LongDays, rr.RecentDays)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var l line
		return l, row.Scan(&l.kind, &l.ref, &l.picked, &l.under, &l.muted, &l.grew, &l.long, &l.recent)
	})
	if err != nil {
		return nil, err
	}
	// their words, the strongest first, under the tag they were last met with
	var kws []int64
	for _, l := range lines {
		if l.kind == "kw" && tst.Kws[l.ref] > 0 {
			kws = append(kws, l.ref)
		}
	}
	sort.Slice(kws, func(i, j int) bool {
		if tst.Kws[kws[i]] != tst.Kws[kws[j]] {
			return tst.Kws[kws[i]] > tst.Kws[kws[j]]
		}
		return kws[i] < kws[j]
	})
	shown := map[int64]string{}
	if len(kws) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT id, shown FROM reco_keywords WHERE id = ANY($1::bigint[]) AND NOT off`, kws)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var w string
			if err := rows.Scan(&id, &w); err != nil {
				rows.Close()
				return nil, err
			}
			shown[id] = w
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	under := map[int64]int64{}
	for _, l := range lines {
		if l.kind == "kw" {
			under[l.ref] = l.under
		}
	}
	now := time.Now()
	for _, l := range lines {
		if l.kind != "tag" || nameOf[l.ref] == "" {
			continue
		}
		t := RecoMineTag{ID: int(l.ref), Name: nameOf[l.ref], W: round3(tst.Tags[l.ref]), Picked: l.picked}
		if l.muted != nil && l.muted.After(now) {
			t.W, t.Picked = 0, false
			t.Days = int(l.muted.Sub(now).Hours()/24) + 1
			out.Muted = append(out.Muted, t)
			continue
		}
		if t.W < recoMineMin {
			continue
		}
		t.New = !l.picked && now.Sub(l.grew) < recoNewDays*24*time.Hour
		for _, k := range kws {
			if under[k] == l.ref && shown[k] != "" && len(t.Words) < recoMineWords {
				t.Words = append(t.Words, RecoMineWord{ID: k, Word: shown[k]})
			}
		}
		out.Tags = append(out.Tags, t)
	}
	sort.SliceStable(out.Tags, func(i, j int) bool {
		if out.Tags[i].W != out.Tags[j].W {
			return out.Tags[i].W > out.Tags[j].W
		}
		return out.Tags[i].ID < out.Tags[j].ID
	})
	// the strongest, and every one they picked themselves: one just added is
	// there to be seen and taken out again (review bea0966 F30a-22)
	if len(out.Tags) > recoMineTags {
		rest := slices.DeleteFunc(slices.Clone(out.Tags[recoMineTags:]), func(t RecoMineTag) bool { return !t.Picked })
		out.Tags = append(out.Tags[:recoMineTags:recoMineTags], rest...)
	}
	sort.SliceStable(out.Muted, func(i, j int) bool { return out.Muted[i].ID < out.Muted[j].ID })
	return out, a.recoQuiet(ctx, customerID, out)
}

// recoQuiet lists the writers a reader does not want to be shown, the last first.
func (a *App) recoQuiet(ctx context.Context, customerID int64, out *RecoMine) error {
	rows, err := a.DB.Query(ctx, `SELECT id, kind, author_id FROM customer_quiet_authors WHERE customer_id = $1 ORDER BY created_at DESC, id DESC LIMIT 50`, customerID)
	if err != nil {
		return err
	}
	type line struct {
		id, author int64
		kind       string
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var l line
		return l, row.Scan(&l.id, &l.kind, &l.author)
	})
	if err != nil {
		return err
	}
	var people, brands []int64
	for _, l := range lines {
		if l.kind == "b" {
			brands = append(brands, l.author)
		} else {
			people = append(people, l.author)
		}
	}
	pf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return err
	}
	for _, l := range lines {
		f, ok := pf[l.author]
		if l.kind == "b" {
			f, ok = bf[l.author]
		}
		if ok {
			out.Quiet = append(out.Quiet, RecoQuiet{ID: l.id, Face: f})
		}
	}
	return nil
}

// RecoMineIn changes the three settings; what is left out stays.
type RecoMineIn struct {
	On     *bool   `json:"on"`
	Orders *bool   `json:"orders"`
	Mix    *string `json:"mix"`
}

// SaveRecoMine saves them. Switched off, what was kept of the reader's
// liking is thrown away at once, and nothing is kept from then on (RC69);
// switched on again, it starts from nothing.
func (a *App) SaveRecoMine(ctx context.Context, customerID int64, in RecoMineIn, lang string) (*RecoMine, error) {
	if in.Mix != nil && !slices.Contains([]string{"local", "even", "wide"}, *in.Mix) {
		return nil, ErrValidation("unknown mix")
	}
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET reco_on = coalesce($2, reco_on), reco_orders = coalesce($3, reco_orders),
			reco_mix = coalesce($4, reco_mix) WHERE customer_id = $1`, customerID, in.On, in.Orders, in.Mix); err != nil {
			return err
		}
		if in.On != nil && !*in.On {
			// and the list being read: it went on with what their liking had
			// found (review bea0966 B55b-23)
			if _, err := tx.Exec(ctx, `DELETE FROM reco_pools WHERE customer_id = $1`, customerID); err != nil {
				return err
			}
			// what they asked to see less of holds with the switch off, as
			// whom they do not want to be shown does: those lines stay, with
			// nothing in them
			return tasteForget(ctx, tx, customerID, true)
		}
		return recoPoolsOver(ctx, tx, customerID)
	})
	if err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

// tasteForget throws away what is kept of a reader's liking. muted: but for
// what they asked to see less of, of which that alone is kept.
func tasteForget(ctx context.Context, tx pgx.Tx, customerID int64, muted bool) error {
	if _, err := tx.Exec(ctx, `DELETE FROM customer_interests WHERE customer_id = $1 AND NOT ($2 AND kind = 'tag' AND coalesce(muted_until > now(), false))`,
		customerID, muted); err != nil {
		return err
	}
	if muted {
		if _, err := tx.Exec(ctx, `UPDATE customer_interests SET w_long = 0, w_recent = 0, now_w = 0, now_at = NULL, picked = false, skips = 0, now_skips = 0,
				skip_at = NULL, skip_posts = '{}', skip_cut_at = NULL, skip_cut_posts = '{}', skip_cut_long = 0, skip_cut_recent = 0, fresh_run = 0, fresh_until = NULL, grew_at = NULL, created_at = now(), updated_at = now() WHERE customer_id = $1`, customerID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM customer_affinity WHERE customer_id = $1`, customerID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM customer_recent_acts WHERE customer_id = $1`, customerID)
	return err
}

// recoForget is tasteForget with what they said of posts ("不感兴趣"), whom
// they do not want to be shown and the lists made for them: "清空", and an
// account closed (RC47).
func recoForget(ctx context.Context, tx pgx.Tx, customerID int64) error {
	if err := tasteForget(ctx, tx, customerID, false); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM post_feedback WHERE customer_id = $1`, `DELETE FROM customer_quiet_authors WHERE customer_id = $1`,
		`DELETE FROM reco_pools WHERE customer_id = $1`} {
		if _, err := tx.Exec(ctx, q, customerID); err != nil {
			return err
		}
	}
	return nil
}

// recoSayBody is how a post begins, for a line that names it ("你刚赞了「…」").
func recoSayBody(body string) string {
	s := strings.Join(strings.Fields(body), " ")
	if r := []rune(s); len(r) > 16 {
		return string(r[:16]) + "…"
	}
	return s
}

// RecoPick adds tags the reader picked themselves to their interests (the
// first time they open "推荐", RC48, or "+ 添加" on their page): each as
// much as picking counts for; one they had asked to see less of is back.
// None picked is "跳过": they are not asked again either way.
func (a *App) RecoPick(ctx context.Context, customerID int64, ids []int, lang string) (*RecoMine, error) {
	if len(ids) > recoPicksMax {
		return nil, ErrValidation("too many at a time")
	}
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	tags, err := recoTags(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	var refs []int64
	for _, id := range ids {
		if slices.ContainsFunc(tags, func(t *RecoTag) bool { return t.ID == id }) && !slices.Contains(refs, int64(id)) {
			refs = append(refs, int64(id))
		}
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// pressed twice at once, the second finds what the first picked
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET reco_asked_at = coalesce(reco_asked_at, now()) WHERE customer_id = $1`, customerID); err != nil {
			return err
		}
		// one they picked before (asked to see less of since or not) is not
		// added to again: it is worth what picking it is, where it fell under that
		var have []int64
		rows, err := tx.Query(ctx, `UPDATE customer_interests ci SET w_long = greatest(`+fadeSQL("ci.w_long", "$4")+`, $3::real),
				w_recent = greatest(`+fadeSQL("ci.w_recent", "$5")+`, $3::real), grew_at = `+tasteGrewSQL("$3::real")+`, muted_until = NULL, updated_at = now()
			WHERE ci.customer_id = $1 AND ci.kind = 'tag' AND ci.picked AND ci.ref_id = ANY($2::bigint[]) RETURNING ci.ref_id`,
			customerID, refs, rr.Acts["pick"], rr.LongDays, rr.RecentDays)
		if err != nil {
			return err
		}
		if have, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return err
		}
		rest := slices.DeleteFunc(slices.Clone(refs), func(id int64) bool { return slices.Contains(have, id) })
		if err := recoPoolsOver(ctx, tx, customerID); err != nil {
			return err
		}
		return tasteRefs(ctx, tx, rr, customerID, "tag", rest, rr.Acts["pick"], true)
	})
	if err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

// RecoDrop takes a tag (kind tag) or a word (kw) out of a reader's
// interests, a tag with the words that stand under it on their page (they
// would go on counting with nowhere to be seen or taken out); RecoUnmute
// ends "少看这类内容" for a tag before its time.
func (a *App) RecoDrop(ctx context.Context, customerID int64, kind string, id int64, lang string) (*RecoMine, error) {
	if kind != "tag" && kind != "kw" {
		return nil, ErrValidation("unknown kind")
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM customer_interests WHERE customer_id = $1 AND (kind = $2 AND ref_id = $3 OR $2 = 'tag' AND kind = 'kw' AND under = $3)`,
		customerID, kind, id); err != nil {
		return nil, err
	}
	if err := recoPoolsOver(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

func (a *App) RecoUnmute(ctx context.Context, customerID int64, tagID int64, lang string) (*RecoMine, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE customer_interests SET muted_until = NULL WHERE customer_id = $1 AND kind = 'tag' AND ref_id = $2`, customerID, tagID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_feedback WHERE customer_id = $1 AND kind = 'tag' AND tag_id = $2`, customerID, tagID); err != nil {
			return err
		}
		return recoPoolsOver(ctx, tx, customerID)
	})
	if err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

// RecoUnquiet lets a writer's posts be recommended to the reader again.
func (a *App) RecoUnquiet(ctx context.Context, customerID, id int64, lang string) (*RecoMine, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind string
		var author int64
		if err := tx.QueryRow(ctx, `DELETE FROM customer_quiet_authors WHERE id = $2 AND customer_id = $1 RETURNING kind, author_id`, customerID, id).
			Scan(&kind, &author); err != nil {
			if isNoRows(err) {
				return nil
			}
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_feedback fb WHERE fb.customer_id = $1 AND fb.kind = 'author' AND fb.post_id IN (
			SELECT p.id FROM posts p WHERE CASE WHEN $2 = 'b' THEN p.author = 'brand' AND p.brand_id = $3 ELSE p.author = 'customer' AND p.customer_id = $3 END)`,
			customerID, kind, author); err != nil {
			return err
		}
		return recoPoolsOver(ctx, tx, customerID)
	})
	if err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

// RecoClear clears what "推荐" remembers of a reader (RC69): their
// interests, whom and what they turned down, and what they have seen, which
// may all be recommended to them again. Their settings stay.
func (a *App) RecoClear(ctx context.Context, customerID int64, lang string) (*RecoMine, error) {
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := recoForget(ctx, tx, customerID); err != nil {
			return err
		}
		// what they saw stays counted for the posts; "推荐" looks no further
		// back than now: not at the days before, and of today not at what is
		// counted already (the marks are kept by the day)
		if _, err := tx.Exec(ctx, `UPDATE post_seen SET forgot = n WHERE who = 'c:' || $1::bigint::text AND day = current_date AND kind IN ('view', 'open')`, customerID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE community_profiles SET reco_reset_at = now() WHERE customer_id = $1`, customerID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.RecoMineOf(ctx, customerID, lang)
}

// ---- 不感兴趣 ----

var errOwnPost = Err(http.StatusBadRequest, "OWN_POST", "this is your own post")

// PostFeedback is "不感兴趣" said of a post (RC68), or taken back (on
// false): of the post alone (kind post: its tags and words lose in the
// reader's interests, and it counts against the post's heat), of its writer
// (author: none of theirs is recommended to the reader any more; no block,
// and the writer is not told), or of its kind (tag: its first tag counts
// much less for MuteDays). Whichever, the post is not recommended to them
// again. Said again in another kind, the first is taken back.
func (a *App) PostFeedback(ctx context.Context, customerID, postID int64, kind string, tagID int64, on bool) error {
	if !slices.Contains([]string{"post", "author", "tag"}, kind) && on {
		return ErrValidation("unknown kind")
	}
	if on {
		p, err := a.visiblePost(ctx, PostViewer{CustomerID: customerID}, postID)
		if err != nil {
			return err
		}
		if p.customerID == customerID {
			return errOwnPost
		}
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		var brand bool
		var author *int64
		var tag *int64
		if err := tx.QueryRow(ctx, `SELECT p.author = 'brand', CASE WHEN p.author = 'brand' THEN p.brand_id ELSE p.customer_id END,
				(SELECT pt.tag_id FROM post_tags pt JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
					WHERE pt.post_id = p.id ORDER BY pt.w DESC, pt.tag_id LIMIT 1)
			FROM posts p WHERE p.id = $1`, postID).Scan(&brand, &author, &tag); err != nil {
			if isNoRows(err) {
				if on {
					return errPostNotFound
				}
				return nil
			}
			return err
		}
		if err := recoPoolsOver(ctx, tx, customerID); err != nil {
			return err
		}
		ak := "c"
		if brand {
			ak = "b"
		}
		// what was said of it before is taken back first
		var was string
		var wasTag *int64
		var wasAt time.Time
		err := tx.QueryRow(ctx, `DELETE FROM post_feedback WHERE customer_id = $1 AND post_id = $2 RETURNING kind, tag_id, created_at`, customerID, postID).
			Scan(&was, &wasTag, &wasAt)
		if err != nil && !isNoRows(err) {
			return err
		}
		switch was {
		case "post":
			if err := tasteTake(ctx, tx, rr, customerID, postID, "dislike", wasAt); err != nil {
				return err
			}
		case "author":
			// unless another post of theirs still says so
			if author != nil {
				if _, err := tx.Exec(ctx, `DELETE FROM customer_quiet_authors q WHERE q.customer_id = $1 AND q.kind = $2 AND q.author_id = $3
					AND NOT EXISTS (SELECT 1 FROM post_feedback fb JOIN posts p ON p.id = fb.post_id WHERE fb.customer_id = $1 AND fb.kind = 'author'
						AND CASE WHEN $2 = 'b' THEN p.author = 'brand' AND p.brand_id = $3 ELSE p.author = 'customer' AND p.customer_id = $3 END)`,
					customerID, ak, *author); err != nil {
					return err
				}
			}
		case "tag":
			if wasTag != nil {
				if _, err := tx.Exec(ctx, `UPDATE customer_interests ci SET muted_until = NULL WHERE ci.customer_id = $1 AND ci.kind = 'tag' AND ci.ref_id = $2
					AND NOT EXISTS (SELECT 1 FROM post_feedback fb WHERE fb.customer_id = $1 AND fb.kind = 'tag' AND fb.tag_id = $2)`, customerID, *wasTag); err != nil {
					return err
				}
			}
		}
		if !on {
			return nil
		}
		switch kind {
		case "post":
			if err := tasteWrite(ctx, tx, rr, customerID, postID, "dislike", rr.Acts["dislike"]); err != nil {
				return err
			}
			tag = nil
		case "author":
			if author == nil {
				return errPostNotFound
			}
			if _, err := tx.Exec(ctx, `INSERT INTO customer_quiet_authors (customer_id, kind, author_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				customerID, ak, *author); err != nil {
				return err
			}
			tag = nil
		case "tag":
			// the kind they were shown (PostWhy.Tag), which is one of the
			// post's; none named, its heaviest
			if tagID != 0 {
				var has bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_tags pt JOIN reco_tags rt ON rt.id = pt.tag_id AND NOT rt.off
					WHERE pt.post_id = $1 AND pt.tag_id = $2)`, postID, tagID).Scan(&has); err != nil {
					return err
				}
				if !has {
					return ErrValidation("not a kind of this post")
				}
				tag = &tagID
			}
			if tag == nil {
				return ErrValidation("the post has no kind to see less of")
			}
			// a line for it even where nothing else is kept of the reader:
			// what they ask for holds with their interests switched off too
			// (tasteOf). One they picked themselves is so still, for when
			// they take this back
			if _, err := tx.Exec(ctx, `INSERT INTO customer_interests AS ci (customer_id, kind, ref_id, muted_until)
				VALUES ($1, 'tag', $2, now() + make_interval(days => $3::int))
				ON CONFLICT (customer_id, kind, ref_id) DO UPDATE SET muted_until = EXCLUDED.muted_until`,
				customerID, *tag, max(rr.MuteDays, 1)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO post_feedback (customer_id, post_id, kind, tag_id) VALUES ($1, $2, $3, $4)`, customerID, postID, kind, tag)
		return err
	})
}

// ---- 为什么推荐这条 ----

// WhyLine is one reason a post is recommended to a reader, for the page to
// put in plain words (RC68): K says which, the rest what its words name.
//
//	like     like a post they just did something with (Word: how that one begins; Tag: what they did, like, save or read)
//	follow   the reader follows who wrote it
//	store    a store they ordered from
//	tag      of a kind they read much of (Tag; N of its posts opened in 30 days)
//	word     about something they read much of (Word)
//	alike    those who liked a post of the reader's last few read it as well (Word: what that one is about)
//	liked    those who met it did more with it than with others of its kind (Pct more; City where it is from)
//	hot      hot enough to be read in the reader's city (N its heat; City)
//	pick     the platform's own choice
//	travel   of use wherever one is, and tried at home first (City)
//	near     of the reader's city (Km from them, when known)
//	new      new, and shown to its first readers
//	fresh    of a kind they do not read much, to try (Tag)
//	plain    by what it is worth, how new and how near
type WhyLine struct {
	K    string `json:"k"`
	Tag  string `json:"tag,omitempty"`
	Word string `json:"word,omitempty"`
	City string `json:"city,omitempty"`
	N    int    `json:"n,omitempty"`
	Pct  int    `json:"pct,omitempty"`
	Km   *int   `json:"km,omitempty"`
}

// PostWhy is "为什么推荐这条", and what the menu on a card needs: Tag the
// kind "少看这类内容" would be said of (none: no such choice), Said what the
// reader said of it before.
type PostWhy struct {
	Reasons []WhyLine    `json:"reasons"`
	Tag     *RecoTagName `json:"tag,omitempty"`
	Said    string       `json:"said,omitempty"`
	// On: the reader's interests are kept (off: "去推荐设置" says so)
	On bool `json:"on"`
}

// recoWhyMax: the reasons told; recoLikedQ: a post whose quality is this
// much of its kind's is said to be liked where it is from
const (
	recoWhyMax = 3
	recoLikedQ = 120
)

// PostWhyOf answers why a post is in a reader's "推荐" of a city (plazaID, 0
// when it is read elsewhere), the heaviest reason first, three at most.
func (a *App) PostWhyOf(ctx context.Context, v PostViewer, postID, plazaID int64, at *LatLng) (*PostWhy, error) {
	if _, err := a.visiblePost(ctx, v, postID); err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &PostWhy{Reasons: []WhyLine{}, On: true}
	var brandID, writerID, postPlaza int64
	var views, q100, content, tier, heat, reachKm int
	var mode, travel, country string
	var lat, lng *float64
	var video, trial bool
	var publishAt time.Time
	if err := a.DB.QueryRow(ctx, `SELECT CASE WHEN p.author = 'brand' THEN coalesce(p.brand_id, 0) ELSE 0 END, coalesce(p.customer_id, 0), coalesce(p.plaza_id, 0),
			p.heat_views, p.heat_q, p.content_score, p.heat_tier, p.heat, p.reach_km, p.reach_mode, p.travel,
			coalesce((SELECT z.country_code FROM plazas z WHERE z.id = p.plaza_id), ''), p.lat, p.lng,
			coalesce(p.media->0->>'t' = 'video', false), p.publish_at, `+recoTrialSQL(rr, func(x any) string { return strconv.Itoa(x.(int)) })+`
		FROM posts p WHERE p.id = $1`, postID).Scan(&brandID, &writerID, &postPlaza, &views, &q100, &content, &tier, &heat, &reachKm, &mode, &travel,
		&country, &lat, &lng, &video, &publishAt, &trial); err != nil {
		return nil, err
	}
	who := "c" + strconv.FormatInt(writerID, 10)
	if brandID != 0 {
		who = "b" + strconv.FormatInt(brandID, 10)
	}
	facets, kws, kwPlus, err := postFacetsBy(ctx, a.DB, []int64{postID})
	if err != nil {
		return nil, err
	}
	tags, err := recoTags(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	nameOf := func(id int64) string {
		if i := slices.IndexFunc(tags, func(t *RecoTag) bool { return int64(t.ID) == id }); i >= 0 {
			return tags[i].name(v.Lang)
		}
		return ""
	}
	c := recoCand{ID: postID, Who: who, Store: brandID != 0, Video: video, Tags: facets[postID], Kws: kws[postID], KwPlus: kwPlus[postID]}
	c.Q = rr.quality(views, q100, content, tier, rr.PassViews)
	var tst *taste
	if v.CustomerID != 0 {
		if tst, err = a.tasteOf(ctx, a.DB, rr, v.CustomerID, []string{who}); err != nil {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT cp.reco_on FROM community_profiles cp WHERE cp.customer_id = $1), true),
				coalesce((SELECT fb.kind FROM post_feedback fb WHERE fb.customer_id = $1 AND fb.post_id = $2), '')`, v.CustomerID, postID).
			Scan(&out.On, &out.Said); err != nil {
			return nil, err
		}
	}
	has := tst != nil && tst.Has
	_, best, strength := tst.fitOf(rr, c)
	// the kind "少看这类内容" is said of: the one its card gives as the
	// reason, else the post's heaviest
	if len(c.Tags) > 0 && v.CustomerID != 0 && v.CustomerID != writerID {
		less := c.Tags[0].ID
		if best != 0 && strength >= recoReasonMin {
			less = best
		}
		if n := nameOf(less); n != "" {
			out.Tag = &RecoTagName{ID: int(less), Name: n}
		}
	}
	// where it is, seen from the city it is read in
	ring := ""
	var pt *LatLng
	if lat != nil && lng != nil {
		pt = &LatLng{*lat, *lng}
	}
	var reader *plazaInfo
	if plazaID > 0 {
		z, err := loadPlaza(ctx, a.DB, plazaID)
		if err != nil && err != errPlazaNotFound {
			return nil, err
		}
		if err == nil {
			reader = z
			ring = seenScope(z, postPlaza, country, pt, hr.NearKm)
		}
	}
	city := ""
	if postPlaza != 0 {
		if z, err := loadPlaza(ctx, a.DB, postPlaza); err == nil {
			city = z.nameIn(v.Lang)
		} else if err != errPlazaNotFound {
			return nil, err
		}
	}
	// one more than a hundred km away comes without where it is from, here as on its card
	far := false
	if pt != nil {
		from := at
		if from == nil && reader != nil && ring != "city" {
			from = reader.Center
		}
		far = from != nil && plazaKm(*from, *pt) > postPlaceKm
	}
	if far {
		city = ""
	}
	add := func(l WhyLine) {
		if len(out.Reasons) < recoWhyMax {
			out.Reasons = append(out.Reasons, l)
		}
	}
	// brought by a post they just did something with (RC79): said first
	if has {
		var act, body string
		err := a.DB.QueryRow(ctx, `SELECT ra.act, p.body FROM customer_recent_acts ra JOIN posts p ON p.id = ra.post_id
			WHERE ra.customer_id = $1 AND $2::bigint = ANY(ra.brought) ORDER BY ra.at DESC LIMIT 1`, v.CustomerID, postID).Scan(&act, &body)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if err == nil {
			if act != "like" && act != "save" {
				act = "read"
			}
			add(WhyLine{K: "like", Tag: act, Word: recoSayBody(body)})
		}
	}
	if tst != nil && tst.Follows[who] {
		add(WhyLine{K: "follow"})
	}
	if has && c.Store && tst.Ordered[who] {
		add(WhyLine{K: "store"})
	}
	if best != 0 && strength >= recoReasonMin {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT s.post_id) FROM post_seen s JOIN post_tags pt ON pt.post_id = s.post_id AND pt.tag_id = $2
			WHERE s.who = 'c:' || $1::bigint::text AND s.kind = 'open' AND s.day > current_date - 30 AND s.n > s.forgot
				AND s.day >= coalesce((SELECT cp.reco_reset_at::date FROM community_profiles cp WHERE cp.customer_id = $1), '-infinity')`, v.CustomerID, best).Scan(&n); err != nil {
			return nil, err
		}
		add(WhyLine{K: "tag", Tag: nameOf(best), N: n})
	}
	if has {
		var word int64
		var ws float64
		for _, k := range c.Kws {
			if tst.Kws[k] > ws {
				word, ws = k, tst.Kws[k]
			}
		}
		if word != 0 && ws >= recoReasonMin {
			var shown string
			if err := a.DB.QueryRow(ctx, `SELECT shown FROM reco_keywords WHERE id = $1`, word).Scan(&shown); err != nil && !isNoRows(err) {
				return nil, err
			}
			if shown != "" {
				add(WhyLine{K: "word", Word: shown})
			}
		}
	}
	// those who liked one of their last few posts read this one as well (RC81)
	if has {
		recent, err := recoRecent(ctx, a.DB, rr, v.CustomerID)
		if err != nil {
			return nil, err
		}
		sim, of, err := recoAlike(ctx, a.DB, recent, []int64{postID})
		if err != nil {
			return nil, err
		}
		if other := of[postID]; other != 0 && sim[postID] >= rr.AlikeSay {
			words, err := recoSayOf(ctx, a.DB, []int64{other})
			if err != nil {
				return nil, err
			}
			name := words[other]
			if name == "" {
				kinds, _, err := postFacets(ctx, a.DB, []int64{other})
				if err != nil {
					return nil, err
				}
				if len(kinds[other]) > 0 {
					name = nameOf(kinds[other][0].ID)
				}
			}
			if name != "" {
				add(WhyLine{K: "alike", Word: name})
			}
		}
	}
	outside := ring != "" && ring != "city"
	// (one the platform pushed there by hand has no line of its own: the
	// reader is not told, brian 2026-12-27)
	if outside && reachKm > 0 && mode != "manual" {
		add(WhyLine{K: "hot", N: heat, City: city})
	}
	if views >= rr.PassViews && q100 >= recoLikedQ {
		add(WhyLine{K: "liked", Pct: q100 - 100, City: city})
	}
	if outside && (travel == "country" || travel == "any") && reachKm == 0 {
		add(WhyLine{K: "travel", City: city})
	}
	if has && best == 0 && tst.outside(c) && c.Q >= rr.FreshQ && len(c.Tags) > 0 {
		add(WhyLine{K: "fresh", Tag: nameOf(c.Tags[0].ID)})
	}
	if ring == "city" {
		l := WhyLine{K: "near", City: city}
		if at != nil && pt != nil && !far {
			km := plazaKm(*at, *pt)
			l.Km = &km
		}
		add(l)
	}
	if trial {
		add(WhyLine{K: "new"})
	}
	if len(out.Reasons) == 0 {
		add(WhyLine{K: "plain"})
	}
	return out, nil
}
