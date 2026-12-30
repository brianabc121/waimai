package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The platform's page "兴趣标签" (docs/PLAZA_RECO_DESIGN.md §12.6): the
// interest tags, which it adds, renames, merges and switches off, and the
// keywords, which grow by themselves and which it merges and switches off.

var (
	errRecoTagNotFound = Err(http.StatusNotFound, "RECO_TAG_NOT_FOUND", "no such tag")
	errRecoTagTaken    = Err(http.StatusConflict, "RECO_TAG_TAKEN", "a tag has this code already")
	errRecoKwNotFound  = Err(http.StatusNotFound, "RECO_KEYWORD_NOT_FOUND", "no such keyword")
	errRecoMergeWords  = Err(http.StatusUnprocessableEntity, "RECO_MERGE_WORDS", "the two have more words together than one tag may have")
	errRecoMergeSelf   = Err(http.StatusUnprocessableEntity, "RECO_MERGE_SELF", "it cannot be merged into itself, nor into one that is off")

	recoTagCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,23}$`)
)

const (
	// recoTagWordsMax, recoTagsLiveMax: the words of one tag, in all the
	// languages; the tags in use (the model is told all of them with every
	// post). The tags stop growing by themselves at recoGrowLiveMax, which
	// leaves the platform room to add its own.
	recoTagWordsMax = 200
	recoTagsLiveMax = 80
	recoKwPage      = 50
)

// RecoTagsPage is the tags with what the last 30 days' posts say of them.
type RecoTagsPage struct {
	Groups []string   `json:"groups"`
	Tags   []*RecoTag `json:"tags"`
	// Posts: the posts out in the last 30 days; Tagged: of them, with a tag;
	// ByModel: of them, read by the model; Waiting: not worked out yet
	Posts   int `json:"posts"`
	Tagged  int `json:"tagged"`
	ByModel int `json:"by_model"`
	Waiting int `json:"waiting"`
	// Keywords: the words in use
	Keywords int `json:"keywords"`
	// Agree: how well the rules do beside the model (§25.9)
	Agree RecoAgree `json:"agree"`
	// Grow: the tags growing by themselves (§25.11)
	Grow *RecoGrowView `json:"grow"`
}

// recoAgreeDays: the days of posts the rules are held against the model over
const recoAgreeDays = 30

// RecoAgree says how well the rules alone say what a post is about: of the
// posts the model read and gave a tag in the last days, how often the rules
// would have given the same.
type RecoAgree struct {
	Days int `json:"days"`
	// Posts: the posts the model gave a tag
	Posts int `json:"posts"`
	// SameFirst: the rules' first tag is the model's; Share: the rules and
	// the model have a tag in common; None: the rules found no tag
	SameFirst int `json:"same_first"`
	Share     int `json:"share"`
	None      int `json:"none"`
	// ByLang: the same by the language the post was written in, the most
	// posts first
	ByLang []RecoAgreeLang `json:"by_lang"`
}

// RecoAgreeLang is the posts of one language.
type RecoAgreeLang struct {
	Lang  string `json:"lang"`
	Posts int    `json:"posts"`
	Share int    `json:"share"`
}

// recoFanSQL: a line of customer_interests (ci) that says its reader likes
// the tag or the word now ("多少人感兴趣", §12.6): what is left of it in the
// long ledger, which halves every days, is half a point at least (a post of
// it opened counts for those days, one liked for some three times as long),
// and they did not ask to see less of it.
func recoFanSQL(days string) string {
	return `(` + fadeSQL("ci.w_long", days) + ` >= ` + recoFanLeast + ` AND (ci.muted_until IS NULL OR ci.muted_until <= now()))`
}

// recoFanLeast: what is left of an interest for its reader to count as one
// who likes it
const recoFanLeast = `0.5`

// RecoTagsOf is the page of the tags.
func (a *App) RecoTagsOf(ctx context.Context) (*RecoTagsPage, error) {
	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	out := &RecoTagsPage{Groups: recoGroups, Tags: tags}
	byID := map[int]*RecoTag{}
	for _, t := range tags {
		byID[t.ID] = t
	}
	if err := rowsEach(ctx, a.DB, `SELECT pt.tag_id, count(*) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
		WHERE p.status = 'published' AND p.publish_at > now() - interval '30 days' GROUP BY 1`, nil, func(r pgx.Rows) error {
		var id, n int
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		if t := byID[id]; t != nil {
			t.Posts = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT ci.ref_id, count(*) FROM customer_interests ci WHERE ci.kind = 'tag' AND `+recoFanSQL("$1")+` GROUP BY 1`,
		[]any{rr.LongDays}, func(r pgx.Rows) error {
			var id, n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			if t := byID[id]; t != nil {
				t.Fans = n
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM post_tags pt WHERE pt.post_id = p.id)),
			count(*) FILTER (WHERE p.tagged_by = 'ai'), count(*) FILTER (WHERE p.tagged_at IS NULL),
			(SELECT count(*) FROM reco_keywords WHERE NOT off)
		FROM posts p WHERE p.status = 'published' AND p.publish_at > now() - interval '30 days'`).
		Scan(&out.Posts, &out.Tagged, &out.ByModel, &out.Waiting, &out.Keywords); err != nil {
		return nil, err
	}
	// the rules beside the model (§25.9), of the posts the model gave a tag
	out.Agree = RecoAgree{Days: recoAgreeDays, ByLang: []RecoAgreeLang{}}
	const checked = ` FROM post_tag_checks c JOIN posts p ON p.id = c.post_id
		WHERE c.at > now() - make_interval(days => $1) AND cardinality(c.ai_tags) > 0 `
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.rule_tags[1] = c.ai_tags[1]),
			count(*) FILTER (WHERE c.rule_tags && c.ai_tags), count(*) FILTER (WHERE cardinality(c.rule_tags) = 0)`+checked, recoAgreeDays).
		Scan(&out.Agree.Posts, &out.Agree.SameFirst, &out.Agree.Share, &out.Agree.None); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT c.ai_tags[1], count(*), count(*) FILTER (WHERE c.ai_tags[1] = ANY(c.rule_tags))`+checked+` GROUP BY 1`,
		[]any{recoAgreeDays}, func(r pgx.Rows) error {
			var id, n, found int
			if err := r.Scan(&id, &n, &found); err != nil {
				return err
			}
			if t := byID[id]; t != nil {
				t.ByModel, t.ByRule = n, found
			}
			return nil
		}); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT p.lang, count(*), count(*) FILTER (WHERE c.rule_tags && c.ai_tags)`+checked+` GROUP BY 1 ORDER BY 2 DESC, 1`,
		[]any{recoAgreeDays}, func(r pgx.Rows) error {
			var l RecoAgreeLang
			if err := r.Scan(&l.Lang, &l.Posts, &l.Share); err != nil {
				return err
			}
			out.Agree.ByLang = append(out.Agree.ByLang, l)
			return nil
		})
	if err != nil {
		return nil, err
	}
	out.Grow, err = a.recoGrowOf(ctx, tags)
	return out, err
}

// RecoTagIn is a tag as the platform writes it.
type RecoTagIn struct {
	Code  string            `json:"code"`
	Group string            `json:"group"`
	Life  string            `json:"life"`
	Sort  int               `json:"sort"`
	Names map[string]string `json:"names"`
	Words []string          `json:"words"`
	Off   bool              `json:"off"`
}

func (in *RecoTagIn) clean() error {
	in.Code = strings.TrimSpace(in.Code)
	if !slices.Contains(recoGroups, in.Group) {
		return ErrValidation("pick a group")
	}
	if in.Life == "" {
		in.Life = "normal"
	}
	if !slices.Contains(recoLives, in.Life) {
		return ErrValidation("how long its posts stay useful: fast, normal or ever")
	}
	if in.Sort < 0 || in.Sort > 100000 {
		return ErrValidation("the order is out of range")
	}
	names := map[string]string{}
	for l, n := range in.Names {
		n = strings.TrimSpace(n)
		if n == "" || !IsLang(l) {
			continue
		}
		if len([]rune(n)) > 40 {
			return ErrValidation("a name is at most 40 characters")
		}
		names[l] = n
	}
	if names["zh"] == "" {
		return ErrValidation("the Chinese name is needed")
	}
	in.Names = names
	var words []string
	for _, w := range in.Words {
		w = strings.TrimSpace(w)
		if w == "" || slices.ContainsFunc(words, func(x string) bool { return recoNorm(x) == recoNorm(w) }) {
			continue
		}
		if n := len([]rune(recoNorm(w))); n < 2 || n > recoKeywordRunes {
			return ErrValidation("a word is 2 to 20 characters: " + w)
		}
		words = append(words, w)
	}
	if len(words) > recoTagWordsMax {
		return ErrValidation("too many words for one tag")
	}
	if words == nil {
		words = []string{}
	}
	in.Words = words
	return nil
}

// SaveRecoTag adds a tag (id 0) or changes one: its group, names, words,
// order, and whether it is in use. Its code stays as it was made. A tag
// switched off stays on the posts that have it; new posts do not get it.
func (a *App) SaveRecoTag(ctx context.Context, actor AdminActor, id int, in RecoTagIn) (*RecoTag, error) {
	defer a.PlazaChanged()
	if err := in.clean(); err != nil {
		return nil, err
	}
	if id == 0 && !recoTagCodeRe.MatchString(in.Code) {
		return nil, ErrValidation("the code is 2 to 24 small letters, digits or _, a letter first")
	}
	names, err := json.Marshal(in.Names)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reco_tags'))`); err != nil {
			return err
		}
		if !in.Off {
			var live int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM reco_tags WHERE NOT off AND id <> $1`, id).Scan(&live); err != nil {
				return err
			}
			if live >= recoTagsLiveMax {
				return ErrValidation("too many tags in use: merge or switch some off first")
			}
		}
		if id == 0 {
			err := tx.QueryRow(ctx, `INSERT INTO reco_tags (code, grp, life, sort, names, words, off) VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (code) DO NOTHING RETURNING id`, in.Code, in.Group, in.Life, in.Sort, names, in.Words, in.Off).Scan(&id)
			if isNoRows(err) {
				return errRecoTagTaken
			}
			if err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "community.reco_tag_add", "reco_tags", int64(id), map[string]any{"code": in.Code, "name": in.Names["zh"]})
		}
		var merged bool
		if err := tx.QueryRow(ctx, `SELECT merged_into IS NOT NULL FROM reco_tags WHERE id=$1 FOR UPDATE`, id).Scan(&merged); err != nil {
			if isNoRows(err) {
				return errRecoTagNotFound
			}
			return err
		}
		// merged away, it stays off
		if merged && !in.Off {
			return ErrValidation("this tag was merged into another")
		}
		// one that grew by itself and the platform saves in use is the
		// platform's from then on: it is not switched off by itself (§25.11)
		if _, err := tx.Exec(ctx, `UPDATE reco_tags SET grp=$2, life=$3, sort=$4, names=$5, words=$6, off=$7, updated_at=now(),
				kept_at = CASE WHEN made_by = 'auto' AND NOT $7 THEN now() ELSE kept_at END,
				retired_at = CASE WHEN $7 THEN retired_at END WHERE id=$1`,
			id, in.Group, in.Life, in.Sort, names, in.Words, in.Off); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.reco_tag_save", "reco_tags", int64(id), map[string]any{"name": in.Names["zh"], "off": in.Off})
	})
	if err != nil {
		return nil, err
	}
	return a.recoTag(ctx, id)
}

func (a *App) recoTag(ctx context.Context, id int) (*RecoTag, error) {
	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, errRecoTagNotFound
}

// MergeRecoTag merges a tag into another in use: the posts that had it have
// the other (a post with both keeps the two shares as one), its words go to
// the other, and it is off for good.
func (a *App) MergeRecoTag(ctx context.Context, actor AdminActor, id, into int) error {
	defer a.PlazaChanged()
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reco_tags'))`); err != nil {
			return err
		}
		var gone, kept bool
		var words, has []string
		if err := tx.QueryRow(ctx, `SELECT merged_into IS NOT NULL, words FROM reco_tags WHERE id=$1 FOR UPDATE`, id).Scan(&gone, &words); err != nil {
			if isNoRows(err) {
				return errRecoTagNotFound
			}
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT NOT off, words FROM reco_tags WHERE id=$1 FOR UPDATE`, into).Scan(&kept, &has); err != nil {
			if isNoRows(err) {
				return errRecoTagNotFound
			}
			return err
		}
		if id == into || gone || !kept {
			return errRecoMergeSelf
		}
		// its own words first, as they stand, then those of the other it has
		// not. More than a tag may have, it could not be saved again
		for _, w := range words {
			if !slices.Contains(has, w) {
				has = append(has, w)
			}
		}
		if len(has) > recoTagWordsMax {
			return errRecoMergeWords
		}
		// a post with both: the two shares as one
		if _, err := tx.Exec(ctx, `UPDATE post_tags t SET w = least(1, t.w + o.w) FROM post_tags o
			WHERE o.tag_id=$1 AND t.tag_id=$2 AND t.post_id = o.post_id`, id, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_tags o WHERE o.tag_id=$1 AND EXISTS (SELECT 1 FROM post_tags t WHERE t.tag_id=$2 AND t.post_id = o.post_id)`, id, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE post_tags SET tag_id=$2 WHERE tag_id=$1`, id, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE reco_tags SET words = $2, updated_at=now() WHERE id=$1`, into, has); err != nil {
			return err
		}
		// what was merged into it before follows it
		if _, err := tx.Exec(ctx, `UPDATE reco_tags SET off=true, merged_into=$2, updated_at=now() WHERE id=$1 OR merged_into=$1`, id, into); err != nil {
			return err
		}
		// and what readers like of it is what they like of the other now
		if err := tasteMerge(ctx, tx, "tag", int64(id), int64(into)); err != nil {
			return err
		}
		// with the words that stood under it, the "少看这类内容" said of it (taken
		// back, it is looked for by the tag) and what it was compared by
		for _, q := range []string{
			`UPDATE customer_interests SET under = $2 WHERE kind = 'kw' AND under = $1`,
			`UPDATE post_feedback SET tag_id = $2 WHERE tag_id = $1`,
			`UPDATE post_tag_checks SET ai_tags = array_replace(ai_tags, $1::int, $2::int), rule_tags = array_replace(rule_tags, $1::int, $2::int)
				WHERE $1::int = ANY(ai_tags) OR $1::int = ANY(rule_tags)`,
		} {
			if _, err := tx.Exec(ctx, q, id, into); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "community.reco_tag_merge", "reco_tags", int64(id), map[string]any{"into": into})
	})
}

// RecoKeyword is a keyword as the platform sees it.
type RecoKeyword struct {
	ID    int64  `json:"id"`
	Word  string `json:"word"`
	Shown string `json:"shown"`
	Off   bool   `json:"off"`
	// Into: the word it was merged into, as shown
	Into string `json:"into,omitempty"`
	// Posts: the posts that carry it; Posts30: of the last 30 days; Fans:
	// the readers who like it now (recoFanSQL)
	Posts   int `json:"posts"`
	Posts30 int `json:"posts_30"`
	Fans    int `json:"fans"`
}

// RecoKeywordList is a page of the keywords, the most used first.
type RecoKeywordList struct {
	Items []RecoKeyword `json:"items"`
	Total int           `json:"total"`
	Page  int           `json:"page"`
	Size  int           `json:"size"`
}

// RecoKeywords lists the keywords: state "" (in use), "off", "all"; q a
// part of the word.
func (a *App) RecoKeywords(ctx context.Context, q, state string, page int) (*RecoKeywordList, error) {
	if page < 1 || page > 2000 {
		page = 1
	}
	where := `($1 = '' OR k.word LIKE '%' || $1 || '%')`
	switch state {
	case "":
		where += ` AND NOT k.off`
	case "off":
		where += ` AND k.off`
	case "all":
	default:
		return nil, ErrValidation("no such state")
	}
	key := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(recoNorm(q))
	out := &RecoKeywordList{Items: []RecoKeyword{}, Page: page, Size: recoKwPage}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM reco_keywords k WHERE `+where, key).Scan(&out.Total); err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT k.id, k.word, k.shown, k.off, coalesce(m.shown, ''), k.posts,
			(SELECT count(*) FROM post_keywords pk JOIN posts p ON p.id = pk.post_id
				WHERE pk.kw_id = k.id AND p.status = 'published' AND p.publish_at > now() - interval '30 days'),
			(SELECT count(*) FROM customer_interests ci WHERE ci.kind = 'kw' AND ci.ref_id = k.id AND `+recoFanSQL("$4")+`)
		FROM reco_keywords k LEFT JOIN reco_keywords m ON m.id = k.merged_into
		WHERE `+where+` ORDER BY k.posts DESC, k.id LIMIT $2 OFFSET $3`, key, recoKwPage, (page-1)*recoKwPage, rr.LongDays)
	if err != nil {
		return nil, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RecoKeyword, error) {
		var k RecoKeyword
		return k, r.Scan(&k.ID, &k.Word, &k.Shown, &k.Off, &k.Into, &k.Posts, &k.Posts30, &k.Fans)
	})
	return out, err
}

// SetRecoKeyword switches a keyword off (it comes off the posts that have
// it and is not found again) or on again (new posts get it).
func (a *App) SetRecoKeyword(ctx context.Context, actor AdminActor, id int64, off bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var merged bool
		var word string
		if err := tx.QueryRow(ctx, `SELECT merged_into IS NOT NULL, shown FROM reco_keywords WHERE id=$1 FOR UPDATE`, id).Scan(&merged, &word); err != nil {
			if isNoRows(err) {
				return errRecoKwNotFound
			}
			return err
		}
		if merged && !off {
			return ErrValidation("this word was merged into another")
		}
		if _, err := tx.Exec(ctx, `UPDATE reco_keywords SET off=$2, posts = CASE WHEN $2 THEN 0 ELSE posts END, updated_at=now() WHERE id=$1`, id, off); err != nil {
			return err
		}
		if off {
			if _, err := tx.Exec(ctx, `DELETE FROM post_keywords WHERE kw_id=$1`, id); err != nil {
				return err
			}
			// nor is it among what readers like any more
			if _, err := tx.Exec(ctx, `DELETE FROM customer_interests WHERE kind = 'kw' AND ref_id = $1`, id); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "community.reco_keyword", "reco_keywords", id, map[string]any{"word": word, "off": off})
	})
}

// MergeRecoKeyword merges a keyword into another in use (同义的合并): the
// posts that had it have the other, and whoever writes it from now on gets
// the other.
func (a *App) MergeRecoKeyword(ctx context.Context, actor AdminActor, id, into int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var gone, kept bool
		var word, other string
		// the two in the order of their numbers, whichever way they are merged
		first, second := min(id, into), max(id, into)
		for _, k := range []int64{first, second} {
			var merged, off bool
			var shown string
			if err := tx.QueryRow(ctx, `SELECT merged_into IS NOT NULL, off, shown FROM reco_keywords WHERE id=$1 FOR UPDATE`, k).Scan(&merged, &off, &shown); err != nil {
				if isNoRows(err) {
					return errRecoKwNotFound
				}
				return err
			}
			if k == id {
				gone, word = merged, shown
			}
			if k == into {
				kept, other = !off, shown
			}
		}
		if id == into || gone || !kept {
			return errRecoMergeSelf
		}
		if _, err := tx.Exec(ctx, `INSERT INTO post_keywords (post_id, kw_id) SELECT post_id, $2 FROM post_keywords WHERE kw_id=$1 ON CONFLICT DO NOTHING`, id, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_keywords WHERE kw_id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE reco_keywords SET off=true, merged_into=$2, posts=0, updated_at=now() WHERE id=$1 OR merged_into=$1`, id, into); err != nil {
			return err
		}
		if err := tasteMerge(ctx, tx, "kw", id, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE reco_keywords k SET posts = (SELECT count(*) FROM post_keywords pk WHERE pk.kw_id = k.id), updated_at=now() WHERE k.id=$1`, into); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.reco_keyword_merge", "reco_keywords", id, map[string]any{"word": word, "into": other})
	})
}
