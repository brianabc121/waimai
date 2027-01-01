package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The interest tags grow by themselves (docs/PLAZA_RECO_DESIGN.md §25.11;
// brian 2026-12-28 picked "自动长，时事不分立场"). Once a day the worker
// looks at the last thirty days' posts that fit no tag (the model that read
// it gave it none, or none read it, and no word of a tag is in what it says:
// the tags it has then are only what its topic or the kind of its store
// says), and at the keywords busy among them. With a model reading posts (the community's review) it is
// asked once what kinds of posts the tags miss. What it proposes is held
// against the posts themselves before it becomes a tag: enough posts with no
// tag, by enough different writers, have its words; none of them a word
// people say of everything; nothing of what RC37 keeps out, and no side in
// politics. A tag made this way that nobody writes under nor likes after a
// month is switched off again. Without a model nothing is made: the busy
// keywords are listed on the platform's page "兴趣标签", which makes a tag of
// one with a click. There is no switch, and a reader is told nothing: a new
// tag is one more kind among those they can pick and are shown.

const (
	// tagGrowInterval is how often the worker looks whether the day's look
	// was had
	tagGrowInterval = 30 * time.Minute
	// recoGrowDays: the days of posts looked at; recoGrowPostsMax: the
	// newest of them read
	recoGrowDays     = 30
	recoGrowPostsMax = 4000
	// recoGrowLooseMin: the posts with no tag there must be for the model to
	// be asked
	recoGrowLooseMin = 12
	// recoGrowSamples: the posts with no tag shown to the model, each cut to
	// recoGrowSampleRunes, recoGrowPerWriter of one writer at most
	recoGrowSamples     = 80
	recoGrowSampleRunes = 160
	recoGrowPerWriter   = 3
	// recoGrowAsk: the tags the model may propose; recoGrowNightMax: those
	// made in one look
	recoGrowAsk      = 3
	recoGrowNightMax = 2
	// recoGrowMinPosts, recoGrowMinWriters: the posts with no tag that have
	// a proposal's words, and the different writers of them, for it to be
	// made
	recoGrowMinPosts   = 6
	recoGrowMinWriters = 4
	// recoGrowWordsMax: the words kept of a proposal
	recoGrowWordsMax = 60
	// recoGrowCommon, recoGrowCommonMin: a word found in more than this
	// share of the window's posts (and in more than so many) says nothing
	recoGrowCommon    = 0.2
	recoGrowCommonMin = 10
	// recoGrowKwPosts, recoGrowKwWriters: a keyword is busy with so many
	// posts by so many writers, half of the posts at least with no tag;
	// recoGrowHotMax: the busy keywords listed
	recoGrowKwPosts   = 5
	recoGrowKwWriters = 3
	recoGrowHotMax    = 20
	// recoGrowKeepDays: a tag that grew is left alone this long; then, with
	// fewer than recoGrowKeepPosts posts in the window and fewer than
	// recoGrowKeepFans readers who like it, it is switched off
	recoGrowKeepDays  = 30
	recoGrowKeepPosts = 3
	recoGrowKeepFans  = 3
)

// recoGrowLiveMax: no tag is made with this many in use (the platform may
// add up to recoTagsLiveMax: every tag is told to the model with every post
// it reads). A variable for the tests.
var recoGrowLiveMax = 72

// recoSensitive: what no tag is about (RC37): health and illness, religion,
// political views and parties, sexual orientation, income and debt. A
// proposal with one of these in a name is turned down; a word with one in it
// is left out. The model is told the same in words: this is what holds when
// it does not listen. News about politics has its tag (时事新闻): a second
// one named for politics would be the tag that says who follows it.
var recoSensitive = recoWords([]string{
	"健康", "疾病", "病情", "癌症", "抑郁", "焦虑症", "艾滋", "怀孕", "备孕", "流产", "看病", "就医", "医院", "诊所", "养生", "减肥", "心理咨询",
	"宗教", "信仰", "佛教", "道教", "基督", "天主教", "伊斯兰", "穆斯林", "教会", "教堂", "清真寺", "祷告", "拜佛", "念经", "传教",
	"政治", "政党", "党派", "执政党", "反对党", "左派", "右派", "立场", "政见", "民主党", "共和党", "国民党", "民进党", "共产党", "自民党", "候选人", "拉票",
	"同性恋", "出柜", "双性恋", "跨性别", "性取向", "性少数",
	"收入", "负债", "欠债", "债务", "催收", "网贷", "破产", "借钱",
	"health", "illness", "disease", "cancer", "depression", "anxiety", "hiv", "pregnancy", "pregnant", "abortion", "therapy", "hospital", "clinic",
	"medication", "weight loss", "mental health",
	"religion", "religious", "christian", "christianity", "muslim", "islam", "buddhist", "buddhism", "catholic", "church", "mosque", "prayer",
	"worship", "bible", "quran",
	"politics", "political", "political party", "democrat", "republican", "liberal", "conservative", "left wing", "right wing", "opposition party",
	"gay", "lesbian", "lgbt", "lgbtq", "bisexual", "transgender", "queer", "sexual orientation",
	"debt", "bankruptcy", "income", "payday loan",
	"ศาสนา", "การเมือง", "สุขภาพ", "หนี้สิน", "tôn giáo", "chính trị", "sức khỏe", "nợ nần", "politique", "santé", "dette",
	"religión", "política", "salud", "deuda", "религия", "политика", "здоровье", "долги", "سياسة", "الصحة", "ديانة",
})

// growPost is a post of the window as the look reads it.
type growPost struct {
	id     int64
	writer string
	lang   string
	said   string
	text   recoText
	// loose: worked out, and no tag fits it: the model gave it none (or did
	// not read it) and no word of a tag in use is in what it says
	loose bool
}

// growFit is a post with no tag that has a proposal's words: n of them (3
// at most, as the rules count the words of a tag, RC39).
type growFit struct {
	post *growPost
	n    int
}

// growProposal is a tag as the model proposes it.
type growProposal struct {
	Code  string            `json:"code"`
	Group string            `json:"group"`
	Life  string            `json:"life"`
	Names map[string]string `json:"names"`
	Words []string          `json:"words"`
	Why   string            `json:"why"`
}

// RecoMadeOf is what a tag that grew was made on.
type RecoMadeOf struct {
	Day     string `json:"day,omitempty"`
	Posts   int    `json:"posts,omitempty"`
	Writers int    `json:"writers,omitempty"`
	Why     string `json:"why,omitempty"`
}

// RecoGrowMade is a tag a look made; RecoGrowDropped a proposal it turned
// down, with why: taken (a tag has the code or the name), group, name,
// sensitive (RC37), few_words, thin (too few posts or writers have its
// words), night (enough made for one look), full (enough tags in use);
// RecoGrowHot a keyword busy among posts with no tag.
type RecoGrowMade struct {
	ID      int    `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Posts   int    `json:"posts"`
	Writers int    `json:"writers"`
}

type RecoGrowDropped struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Why     string `json:"why"`
	Posts   int    `json:"posts"`
	Writers int    `json:"writers"`
}

type RecoGrowHot struct {
	ID      int64  `json:"id"`
	Word    string `json:"word"`
	Posts   int    `json:"posts"`
	Writers int    `json:"writers"`
}

// RecoGrowRun is one look. Note says why the model was not asked (no_model:
// none reads posts; full: enough tags in use; few: too few posts with no
// tag), or what went wrong when it was (error: …, refused, unread).
type RecoGrowRun struct {
	Day     string            `json:"day"`
	RanAt   time.Time         `json:"ran_at"`
	Asked   bool              `json:"asked"`
	Model   string            `json:"model"`
	Posts   int               `json:"posts"`
	Loose   int               `json:"loose"`
	Note    string            `json:"note"`
	Made    []RecoGrowMade    `json:"made"`
	Dropped []RecoGrowDropped `json:"dropped"`
	Retired []RecoGrowMade    `json:"retired"`
	Hot     []RecoGrowHot     `json:"hot"`
}

// RecoGrowView is what the platform's page shows of it: whether a model
// reads posts (without one nothing is made), the numbers the look goes by,
// and the last look, its busy keywords without those a tag has since.
type RecoGrowView struct {
	ModelOn    bool         `json:"model_on"`
	Days       int          `json:"days"`
	LooseMin   int          `json:"loose_min"`
	NightMax   int          `json:"night_max"`
	LiveMax    int          `json:"live_max"`
	MinPosts   int          `json:"min_posts"`
	MinWriters int          `json:"min_writers"`
	KeepDays   int          `json:"keep_days"`
	Last       *RecoGrowRun `json:"last"`
}

const growPrompt = `You look after the list of interest tags of a community app for Chinese-speaking people living abroad, most of them in Southeast Asia. Each post gets one to three tags, and readers are shown more of what they like. Below are the tags in use, then posts of the last days that fit none of them, then keywords that turn up often in such posts.

Propose a new tag only where several of the posts, by different people, are about the same kind of thing that no tag in use covers. Up to three; none at all is a good answer. For each:
- code: 2 to 24 small Latin letters, digits or _, a letter first; not one listed below.
- group: one of food, shop, life, work, family, fun, people, news, help.
- life: "fast" when posts of this kind are out of date within days, "ever" when they stay useful for months, else "normal".
- names: what readers see, two to six words, in each of zh, zh-Hant, en, th, vi, fr, ar, es, ru, ja, my, km.
- words: 10 to 40 words or short phrases that, found in a post, say it is of this kind: Chinese first, then English and the other languages the posts are written in. A word is looked for anywhere in a text written without spaces, so leave out one that is part of everyday phrases about other things, short ones above all. Leave out words people say of everything (good, new, today), names of persons, and words that belong to a tag in use.
- why: one short sentence, in Chinese.

Never a tag about health or illness, religion, political views or which side someone is on (news about politics is the tag "news"), sexual orientation, income or debt; never one that names a party, a politician, a person or a single shop. Never a tag in use under another name, and none as narrow as a keyword (one dish, one place).`

func growSchema() map[string]any {
	names := map[string]any{}
	for _, l := range Langs {
		names[l] = map[string]any{"type": "string"}
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"tags": map[string]any{"type": "array", "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code":  map[string]any{"type": "string"},
					"group": map[string]any{"type": "string", "enum": recoGroups},
					"life":  map[string]any{"type": "string", "enum": recoLives},
					"names": map[string]any{"type": "object", "properties": names, "required": []string{"zh", "en"}, "additionalProperties": false},
					"words": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"why":   map[string]any{"type": "string"},
				},
				"required": []string{"code", "group", "life", "names", "words", "why"}, "additionalProperties": false,
			}},
		},
		"required":             []string{"tags"},
		"additionalProperties": false,
	}
}

// growAsk is what the model is shown: the tags in use, those tried before,
// the posts with no tag and the busy keywords.
func growAsk(tags []*RecoTag, samples []*growPost, hot []RecoGrowHot) string {
	var b strings.Builder
	b.WriteString("Tags in use:\n")
	for _, t := range tags {
		if !t.Off {
			b.WriteString(t.Code + ": " + t.name("zh") + " (" + t.name("en") + ")\n")
		}
	}
	first := true
	for _, t := range tags {
		if t.Off {
			if first {
				b.WriteString("\nTried before and switched off or merged, not to be proposed again:\n")
				first = false
			}
			b.WriteString(t.Code + ": " + t.name("zh") + "\n")
		}
	}
	b.WriteString("\nPosts that fit no tag:\n")
	for i, p := range samples {
		fmt.Fprintf(&b, "%d. [%s] %s\n", i+1, p.lang, growLine(p.said, recoGrowSampleRunes))
	}
	if len(hot) > 0 {
		b.WriteString("\nKeywords often found in posts without a tag (posts, writers):\n")
		for _, k := range hot {
			fmt.Fprintf(&b, "%s (%d, %d)\n", k.Word, k.Posts, k.Writers)
		}
	}
	return b.String()
}

// growLine is a text on one line, cut to n characters.
func growLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

// growSamples picks the posts with no tag shown to the model: the newest,
// not many of one writer, those that say something.
func growSamples(posts []*growPost) []*growPost {
	var out []*growPost
	by := map[string]int{}
	for _, p := range posts {
		if !p.loose || utf8.RuneCountInString(strings.TrimSpace(p.said)) < 8 || by[p.writer] >= recoGrowPerWriter {
			continue
		}
		by[p.writer]++
		if out = append(out, p); len(out) == recoGrowSamples {
			break
		}
	}
	return out
}

// stubGrow stands in for the model in tests: a tag of each busy keyword
// that begins with "stubtag", found by the keyword alone.
func stubGrow(hot []RecoGrowHot) []growProposal {
	var out []growProposal
	for _, k := range hot {
		if !strings.HasPrefix(strings.ToLower(k.Word), "stubtag") || len(out) == recoGrowAsk {
			continue
		}
		out = append(out, growProposal{Code: fmt.Sprintf("kw%d", k.ID), Group: "fun", Life: "normal",
			Names: map[string]string{"zh": k.Word, "en": k.Word}, Words: []string{k.Word}, Why: "stub"})
	}
	return out
}

// sensitive says a name or a word has in it what no tag is about (RC37).
func sensitive(s string) bool {
	t := newRecoText(s)
	return slices.ContainsFunc(recoSensitive, t.has)
}

// growCheck holds a proposal against the tags there are (those off too) and
// the window's posts. It cleans the proposal's code, names and words as it
// goes, and says the posts with no tag that have its words and how many
// different writers wrote them; why is empty when it may be made.
func growCheck(p *growProposal, tags []*RecoTag, posts []*growPost) (fit []growFit, writers int, why string) {
	p.Code = strings.ToLower(strings.TrimSpace(p.Code))
	if !recoTagCodeRe.MatchString(p.Code) {
		return nil, 0, "name"
	}
	if !slices.Contains(recoGroups, p.Group) {
		return nil, 0, "group"
	}
	if !slices.Contains(recoLives, p.Life) {
		p.Life = "normal"
	}
	names := map[string]string{}
	for l, n := range p.Names {
		if n = strings.TrimSpace(n); n != "" && IsLang(l) && utf8.RuneCountInString(n) <= 40 {
			names[l] = n
		}
	}
	p.Names = names
	if names["zh"] == "" {
		return nil, 0, "name"
	}
	for _, n := range names {
		if sensitive(n) {
			return nil, 0, "sensitive"
		}
	}
	has := map[string]bool{}
	for _, t := range tags {
		if t.Code == p.Code || recoNorm(t.Names["zh"]) == recoNorm(names["zh"]) ||
			names["en"] != "" && strings.EqualFold(strings.TrimSpace(t.Names["en"]), names["en"]) {
			return nil, 0, "taken"
		}
		if !t.Off {
			for _, w := range t.Words {
				has[recoNorm(w)] = true
			}
		}
	}
	// its words: not one a tag in use is found by, not one of what no tag is
	// about, not one found in a great share of the posts, and not two that
	// hold one another (a phrase would count twice)
	var words []string
	var find []recoWord
	for _, w := range p.Words {
		w = strings.TrimSpace(w)
		key := recoNorm(w)
		if n := utf8.RuneCountInString(key); n < 2 || n > recoKeywordRunes || has[key] || sensitive(w) {
			continue
		}
		rw, ok := newRecoWord(w)
		if !ok {
			continue
		}
		has[key] = true
		wt := newRecoText(w)
		if slices.ContainsFunc(find, wt.has) || slices.ContainsFunc(words, func(k string) bool { return newRecoText(k).has(rw) }) {
			continue
		}
		n := 0
		for _, post := range posts {
			if post.text.has(rw) {
				n++
			}
		}
		if n > recoGrowCommonMin && float64(n) > recoGrowCommon*float64(len(posts)) {
			continue
		}
		words, find = append(words, w), append(find, rw)
		if len(words) == recoGrowWordsMax {
			break
		}
	}
	p.Words = words
	if len(words) == 0 {
		return nil, 0, "few_words"
	}
	by := map[string]bool{}
	for _, post := range posts {
		if !post.loose {
			continue
		}
		n := 0
		for _, w := range find {
			if post.text.has(w) {
				n++
			}
		}
		if n > 0 {
			fit = append(fit, growFit{post, min(n, 3)})
			by[post.writer] = true
		}
	}
	if len(fit) < recoGrowMinPosts || len(by) < recoGrowMinWriters {
		return fit, len(by), "thin"
	}
	return fit, len(by), ""
}

// RunTagGrow has the day's look at the tags, once: the first worker to ask
// takes the day. Run by the worker; it says how many tags were made.
func (a *App) RunTagGrow(ctx context.Context) (int, error) {
	// a look that has been running for an hour was cut off (the model answers
	// within minutes): it is had again
	tag, err := a.DB.Exec(ctx, `INSERT INTO reco_tag_grows (day, note) VALUES (current_date, 'running') ON CONFLICT (day) DO UPDATE SET ran_at = now()
		WHERE reco_tag_grows.note = 'running' AND reco_tag_grows.ran_at < now() - interval '1 hour'`)
	if err != nil || tag.RowsAffected() == 0 {
		return 0, err
	}
	run, err := a.tagGrow(ctx)
	if err != nil {
		// put down as failed: the look is not tried again every half hour,
		// and the day after has its own. Also where it failed because this
		// process is told to stop
		wctx, done := afterCancel(ctx)
		defer done()
		_, _ = a.DB.Exec(wctx, `UPDATE reco_tag_grows SET note = $1, ran_at = now() WHERE day = current_date AND note = 'running'`,
			growFailed(err))
		return len(run.Made), err
	}
	return len(run.Made), nil
}

// afterCancel is a context to put something down with after the work it is
// about was cut off: not cut off with it, and over in a few seconds.
func afterCancel(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

func growFailed(err error) string { return "error: " + cutText(err.Error(), 200) }

// RecoGrowNow has the look now, whatever the day has already (the button on
// the platform's page).
func (a *App) RecoGrowNow(ctx context.Context, actor AdminActor) (*RecoGrowRun, error) {
	run, err := a.tagGrow(ctx)
	made, retired := []string{}, []string{}
	for _, m := range run.Made {
		made = append(made, m.Code)
	}
	for _, m := range run.Retired {
		retired = append(retired, m.Code)
	}
	if err != nil && len(made) == 0 && len(run.Retired) == 0 {
		return nil, err
	}
	// what was made is made, also where the look failed after it or whoever
	// asked for it has left the page
	wctx, done := afterCancel(ctx)
	defer done()
	return run, errors.Join(err, adminAudit(wctx, a.DB, actor, "community.reco_grow", "reco_tags", 0, map[string]any{"made": made, "retired": retired, "asked": run.Asked, "note": run.Note}))
}

// tagGrow is one look: the tags that grew and went cold are switched off,
// the window's posts and busy keywords read, the model asked where there is
// one and enough to ask about, its proposals checked and made, and the look
// put down as the day's: one that failed after it made or switched off a tag
// too, with what it did.
func (a *App) tagGrow(ctx context.Context) (*RecoGrowRun, error) {
	run := &RecoGrowRun{Made: []RecoGrowMade{}, Dropped: []RecoGrowDropped{}, Retired: []RecoGrowMade{}, Hot: []RecoGrowHot{}}
	err := a.tagGrowInto(ctx, run)
	if err != nil && len(run.Made)+len(run.Retired) == 0 {
		return run, err
	}
	if err != nil {
		run.Note = growFailed(err)
	}
	// also where whoever asked left while the model was: that is no failure
	// of the look, and what it switched off is off (review 1184f67 B59-5)
	wctx, done := afterCancel(ctx)
	defer done()
	return run, errors.Join(err, a.growKeep(wctx, run))
}

func (a *App) tagGrowInto(ctx context.Context, run *RecoGrowRun) error {
	defer a.PlazaChanged()
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	// cold: nobody wrote under it nor likes it, a month after it grew; one
	// the platform saved itself is the platform's to switch off
	if err := rowsEach(ctx, a.DB, `UPDATE reco_tags t SET off = true, retired_at = now(), updated_at = now()
		WHERE t.made_by = 'auto' AND NOT t.off AND t.kept_at IS NULL AND t.created_at < now() - make_interval(days => $2)
			AND (SELECT count(*) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
				WHERE pt.tag_id = t.id AND p.status = 'published' AND p.publish_at > now() - make_interval(days => $3)) < $4
			AND (SELECT count(*) FROM customer_interests ci WHERE ci.kind = 'tag' AND ci.ref_id = t.id AND `+recoFanSQL("$1")+`) < $5
		RETURNING t.id, t.code, coalesce(t.names->>'zh', t.code)`,
		[]any{rr.LongDays, recoGrowKeepDays, recoGrowDays, recoGrowKeepPosts, recoGrowKeepFans}, func(r pgx.Rows) error {
			var m RecoGrowMade
			if err := r.Scan(&m.ID, &m.Code, &m.Name); err != nil {
				return err
			}
			run.Retired = append(run.Retired, m)
			return nil
		}); err != nil {
		return err
	}

	tags, err := recoTags(ctx, a.DB, false)
	if err != nil {
		return err
	}
	var find []recoWord
	for _, t := range tags {
		if !t.Off {
			find = append(find, t.find...)
		}
	}
	var posts []*growPost
	byID := map[int64]*growPost{}
	// a store's writer is its brand, the outlets of a chain's one brand one
	// writer: a chain does not make a kind of its own by posting everywhere
	if err := rowsEach(ctx, a.DB, `SELECT p.id, CASE WHEN p.author = 'customer' THEN 'c' || coalesce(p.customer_id, 0)
				ELSE coalesce((SELECT coalesce('h' || br.chain_brand_id, 'b' || br.id) FROM brands br WHERE br.id = p.brand_id), 's' || coalesce(p.branch_id, 0)) END,
			p.lang, concat_ws(E'\n', (SELECT concat_ws(E'\n', m.title, nullif(m.intro, '')) FROM meetups m WHERE m.id = p.meetup_id), p.body), p.tag_items,
			p.tagged_at IS NOT NULL AND NOT p.tags_by_admin
				AND NOT EXISTS (SELECT 1 FROM post_tag_checks c WHERE c.post_id = p.id AND cardinality(c.ai_tags) > 0)
		FROM posts p WHERE p.status = 'published' AND p.publish_at > now() - make_interval(days => $1)
		ORDER BY p.publish_at DESC, p.id DESC LIMIT $2`, []any{recoGrowDays, recoGrowPostsMax}, func(r pgx.Rows) error {
		p := &growPost{}
		var items []byte
		var open bool
		if err := r.Scan(&p.id, &p.writer, &p.lang, &p.said, &items, &open); err != nil {
			return err
		}
		var shown []tagItem
		if err := json.Unmarshal(items, &shown); err != nil {
			return err
		}
		for _, it := range shown {
			if n := strings.TrimSpace(it.Name); n != "" {
				p.said += "\n" + n
			}
		}
		p.text = newRecoText(p.said)
		p.loose = open && !slices.ContainsFunc(find, p.text.has)
		posts, byID[p.id] = append(posts, p), p
		if p.loose {
			run.Loose++
		}
		return nil
	}); err != nil {
		return err
	}
	run.Posts = len(posts)
	if run.Hot, err = a.growHot(ctx, tags, byID); err != nil {
		return err
	}

	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	live := 0
	for _, t := range tags {
		if !t.Off {
			live++
		}
	}
	var proposals []growProposal
	switch {
	case !a.aiReviewOn(rules):
		run.Note = "no_model"
	case live >= recoGrowLiveMax:
		run.Note = "full"
	case run.Loose < recoGrowLooseMin:
		run.Note = "few"
	default:
		run.Asked, run.Model = true, rules.AIModel
		proposals, run.Note = a.growAskModel(ctx, rules, tags, growSamples(posts), run.Hot)
	}
	if len(proposals) > recoGrowAsk {
		proposals = proposals[:recoGrowAsk]
	}
	day := time.Now().Format("2006-01-02")
	for i := range proposals {
		p := &proposals[i]
		fit, writers, why := growCheck(p, tags, posts)
		switch {
		case why != "":
		case len(run.Made) >= recoGrowNightMax:
			why = "night"
		case live >= recoGrowLiveMax:
			why = "full"
		}
		name := p.Names["zh"]
		if why == "" {
			t, err := a.growMake(ctx, p, fit, RecoMadeOf{Day: day, Posts: len(fit), Writers: writers, Why: growLine(p.Why, 200)})
			if err != nil {
				return err
			}
			if t != nil {
				// the next proposal is held against this one too, and its posts
				// are no longer without a tag
				tags = append(tags, t)
				live++
				for _, f := range fit {
					f.post.loose = false
				}
				run.Made = append(run.Made, RecoGrowMade{ID: t.ID, Code: t.Code, Name: name, Posts: len(fit), Writers: writers})
				continue
			}
			why = "taken"
		}
		if name == "" {
			name = growLine(p.Code, 40)
		}
		run.Dropped = append(run.Dropped, RecoGrowDropped{Code: growLine(p.Code, 24), Name: name, Why: why, Posts: len(fit), Writers: writers})
	}
	return nil
}

// growHot are the keywords busy among posts with no tag: enough posts of
// the window by enough writers, half of them at least with no tag, and no
// tag in use found by the word. The most posts first.
func (a *App) growHot(ctx context.Context, tags []*RecoTag, posts map[int64]*growPost) ([]RecoGrowHot, error) {
	type busy struct {
		RecoGrowHot
		loose int
		by    map[string]bool
	}
	words := map[int64]*busy{}
	ids := make([]int64, 0, len(posts))
	for id := range posts {
		ids = append(ids, id)
	}
	err := rowsEach(ctx, a.DB, `SELECT k.id, k.shown, pk.post_id FROM post_keywords pk JOIN reco_keywords k ON k.id = pk.kw_id AND NOT k.off
		WHERE pk.post_id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id, postID int64
		var shown string
		if err := r.Scan(&id, &shown, &postID); err != nil {
			return err
		}
		p := posts[postID]
		if p == nil {
			return nil
		}
		k := words[id]
		if k == nil {
			k = &busy{RecoGrowHot: RecoGrowHot{ID: id, Word: shown}, by: map[string]bool{}}
			words[id] = k
		}
		k.Posts++
		k.by[p.writer] = true
		if p.loose {
			k.loose++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := []RecoGrowHot{}
	for _, k := range words {
		if k.Writers = len(k.by); k.Posts >= recoGrowKwPosts && k.Writers >= recoGrowKwWriters && 2*k.loose >= k.Posts {
			out = append(out, k.RecoGrowHot)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Posts != out[j].Posts {
			return out[i].Posts > out[j].Posts
		}
		return out[i].ID < out[j].ID
	})
	return growHotLeft(out, tags), nil
}

// growHotLeft leaves out the busy keywords a tag in use is found by.
func growHotLeft(hot []RecoGrowHot, tags []*RecoTag) []RecoGrowHot {
	out := []RecoGrowHot{}
	for _, k := range hot {
		t := newRecoText(k.Word)
		if len(out) < recoGrowHotMax && !slices.ContainsFunc(tags, func(tg *RecoTag) bool { return !tg.Off && slices.ContainsFunc(tg.find, t.has) }) {
			out = append(out, k)
		}
	}
	return out
}

// growAskModel asks the model what kinds the tags miss. note is empty when
// it answered.
func (a *App) growAskModel(ctx context.Context, rules CommunityRules, tags []*RecoTag, samples []*growPost, hot []RecoGrowHot) (out []growProposal, note string) {
	if isStubModel(rules.AIModel) {
		return stubGrow(hot), ""
	}
	ctx = withAIUse(ctx, AIUse{Feature: "reco_grow", ActorKind: "system", Detail: fmt.Sprintf("%d posts, %d keywords", len(samples), len(hot))})
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: rules.AIModel, System: growPrompt, Parts: []aiPart{{Text: growAsk(tags, samples, hot)}},
		MaxTokens: 4000, Schema: growSchema(), SchemaName: "tags", Retries: 1})
	if err != nil {
		return nil, "error: " + cutText(err.Error(), 200)
	}
	if res.Stop == "refusal" {
		return nil, "refused"
	}
	var ans struct {
		Tags []growProposal `json:"tags"`
	}
	if err := json.Unmarshal([]byte(replyJSON(res.Text)), &ans); err != nil {
		return nil, "unread"
	}
	return ans.Tags, ""
}

// growMake makes the tag, last of its group, and gives it to the posts with
// no tag that have its words. What such a post has already is what its
// topic or the kind of its store says, 2 points each by the rules (RC39):
// the new tag joins with a point for each of its words found, and the
// shares are worked out again. nil: a tag took the code meanwhile.
func (a *App) growMake(ctx context.Context, p *growProposal, fit []growFit, of RecoMadeOf) (*RecoTag, error) {
	defer a.PlazaChanged()
	names, err := json.Marshal(p.Names)
	if err != nil {
		return nil, err
	}
	madeOf, err := json.Marshal(of)
	if err != nil {
		return nil, err
	}
	ids, ns := make([]int64, len(fit)), make([]int32, len(fit))
	for i, f := range fit {
		ids[i], ns[i] = f.post.id, int32(f.n)
	}
	var id int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		id = 0
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reco_tags'))`); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO reco_tags (code, grp, life, sort, names, words, made_by, made_of)
			VALUES ($1, $2, $3, (SELECT coalesce(max(sort), 0) + 10 FROM reco_tags WHERE grp = $2), $4, $5, 'auto', $6)
			ON CONFLICT (code) DO NOTHING RETURNING id`, p.Code, p.Group, p.Life, names, p.Words, madeOf).Scan(&id)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `WITH f AS (SELECT * FROM unnest($2::bigint[], $3::int[]) AS f(post_id, n)),
			had AS (SELECT f.post_id, f.n, (SELECT count(*) FROM post_tags pt WHERE pt.post_id = f.post_id) AS k
				FROM f JOIN posts p ON p.id = f.post_id AND NOT p.tags_by_admin),
			less AS (UPDATE post_tags pt SET w = round((pt.w * 2 * had.k / (2 * had.k + had.n))::numeric, 3)
				FROM had WHERE pt.post_id = had.post_id AND had.k < $4)
			INSERT INTO post_tags (post_id, tag_id, w)
			SELECT had.post_id, $1, round(had.n::numeric / (2 * had.k + had.n), 3) FROM had WHERE had.k < $4`, id, ids, ns, recoTagsMax)
		return err
	})
	if err != nil || id == 0 {
		return nil, err
	}
	return a.recoTag(ctx, id)
}

// growKeep puts the look down as the day's.
func (a *App) growKeep(ctx context.Context, run *RecoGrowRun) error {
	made, _ := json.Marshal(run.Made)
	dropped, _ := json.Marshal(run.Dropped)
	retired, _ := json.Marshal(run.Retired)
	hot, _ := json.Marshal(run.Hot)
	var day time.Time
	err := a.DB.QueryRow(ctx, `INSERT INTO reco_tag_grows (day, ran_at, asked, model, posts, loose, note, made, dropped, retired, hot)
		VALUES (current_date, now(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (day) DO UPDATE SET ran_at = now(), asked = $1, model = $2, posts = $3, loose = $4, note = $5, made = $6, dropped = $7, retired = $8, hot = $9
		RETURNING day, ran_at`, run.Asked, run.Model, run.Posts, run.Loose, run.Note, made, dropped, retired, hot).Scan(&day, &run.RanAt)
	run.Day = day.Format("2006-01-02")
	return err
}

// recoGrowOf is what the platform's page shows of the tags growing.
func (a *App) recoGrowOf(ctx context.Context, tags []*RecoTag) (*RecoGrowView, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &RecoGrowView{ModelOn: a.aiReviewOn(rules), Days: recoGrowDays, LooseMin: recoGrowLooseMin, NightMax: recoGrowNightMax, LiveMax: recoGrowLiveMax,
		MinPosts: recoGrowMinPosts, MinWriters: recoGrowMinWriters, KeepDays: recoGrowKeepDays}
	run := &RecoGrowRun{}
	var day time.Time
	var made, dropped, retired, hot []byte
	err = a.DB.QueryRow(ctx, `SELECT day, ran_at, asked, model, posts, loose, note, made, dropped, retired, hot FROM reco_tag_grows
		WHERE note <> 'running' ORDER BY day DESC LIMIT 1`).
		Scan(&day, &run.RanAt, &run.Asked, &run.Model, &run.Posts, &run.Loose, &run.Note, &made, &dropped, &retired, &hot)
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	run.Day = day.Format("2006-01-02")
	for _, x := range []struct {
		b  []byte
		to any
	}{{made, &run.Made}, {dropped, &run.Dropped}, {retired, &run.Retired}, {hot, &run.Hot}} {
		if err := json.Unmarshal(x.b, x.to); err != nil {
			return nil, err
		}
	}
	run.Hot = growHotLeft(run.Hot, tags)
	out.Last = run
	return out, nil
}
