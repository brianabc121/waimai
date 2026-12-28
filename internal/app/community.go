package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The community (docs/FEED_PLAZA_DESIGN.md §8, §11, §12, §13): who may write,
// how much and how often, and what is looked at before and after it goes
// out. Posts and comments are in posts.go, the platform's cases and
// decisions in moderation.go.

// CommunityLevel is what a customer of one level may do a day (§12.1).
type CommunityLevel struct {
	Posts    int `json:"posts"`
	Comments int `json:"comments"`
	Likes    int `json:"likes"`
}

// CommunityRules are the platform's numbers (§12, Q16–Q18): all of them
// can be changed in the back office; these are the defaults.
type CommunityRules struct {
	// AIOn: the model reads what customers and stores write; AIModel is the
	// model ("stub" stands in for one in tests).
	AIOn    bool   `json:"ai_on"`
	AIModel string `json:"ai_model"`
	// AIPicSide: a picture is given to the model no longer than this on its
	// longer edge, in pixels (§22.4: what a picture costs grows with its
	// size; one of 1600 is some 2,500 tokens, one of 800 some 640)
	AIPicSide int `json:"ai_pic_side"`
	// AIPicsApart, AIPicCell: the pictures of a post are given to the model
	// on one sheet, all of them up to nine, each no longer than AIPicCell
	// there (§22.5: four of 400 are some 640 tokens together, nine some
	// 1,420; four of 800 one by one are some 2,550, and no more than four
	// were given). AIPicsApart gives them one by one as before, the first
	// four. One picture goes by itself as AIPicSide has it.
	AIPicsApart bool `json:"ai_pics_apart"`
	AIPicCell   int  `json:"ai_pic_cell"`
	// AITagsOff: what a post is about (its tags, keywords and how long it
	// stays useful) is worked out by the rules, and the model is asked only
	// how far it may travel and how good it is (docs/PLAZA_RECO_DESIGN.md
	// §25.9): some 750 tokens less to read and 120 less to write for a post
	AITagsOff bool `json:"ai_tags_off"`
	// AIWriteModel writes stores' posts for them ("帮我写", Q20), at most
	// AIWriteDay times a store a day; 0 turns it off.
	AIWriteModel string `json:"ai_write_model"`
	AIWriteDay   int    `json:"ai_write_day"`
	// SamplePct of what goes out straight away is looked at afterwards (§11.1).
	SamplePct int `json:"sample_pct"`
	// FoldScore: reports adding up to this hide the post or comment (Q16).
	FoldScore float64 `json:"fold_score"`
	// NewHeld: a new customer's first posts are held for the platform (Q17).
	NewHeld int `json:"new_held"`
	// AgeMin is the age customers say they are before writing (Q3).
	AgeMin int `json:"age_min"`
	// the levels (§12.1): new for NewDays after sign-up or until NewWrites
	// things went out; limited for LimitedDays after a decision against them
	New         CommunityLevel `json:"new"`
	Normal      CommunityLevel `json:"normal"`
	Limited     CommunityLevel `json:"limited"`
	NewDays     int            `json:"new_days"`
	NewWrites   int            `json:"new_writes"`
	LimitedDays int            `json:"limited_days"`
	// the pace (§12.2)
	PostGapMinutes  int `json:"post_gap_minutes"`
	CommentGapSecs  int `json:"comment_gap_secs"`
	CommentsPerPost int `json:"comments_per_post"`
	LikesPerMinute  int `json:"likes_per_minute"`
	// a brand: posts a day on its store page, answers a minute (§12.1)
	BrandPostsDay      int `json:"brand_posts_day"`
	BrandRepliesMinute int `json:"brand_replies_minute"`
	// reporters who report a lot that is then kept count for less (§11.3)
	ReportAbuseCount int     `json:"report_abuse_count"`
	ReportAbusePct   int     `json:"report_abuse_pct"`
	ReportLowWeight  float64 `json:"report_low_weight"`
	// AppealDays: how long after a decision it may be appealed (Q25)
	AppealDays int `json:"appeal_days"`
	// Paused: the platform's switch (§12.5): no customer writes anywhere, the
	// stores' posts go on; PausedAt is when it was switched on
	Paused   bool       `json:"paused"`
	PausedAt *time.Time `json:"paused_at,omitempty"`
	// PlazaOpenStores: a city of the plaza is shown once it has this many stores (§10.2)
	PlazaOpenStores int `json:"plaza_open_stores"`
	// a city in "slow" (§12.4): one post a person in this many minutes, one comment in these seconds
	SlowPostMinutes int `json:"slow_post_minutes"`
	SlowCommentSecs int `json:"slow_comment_secs"`
	// SameCount: the same text, or nearly the same picture, this many times in
	// a day across the platform is held from this one on (§12.3)
	SameCount int `json:"same_count"`
	// PlazaDayHour: a store's day in the plaza starts at this hour, its own time (§7.5)
	PlazaDayHour int `json:"plaza_day_hour"`
	// StoreHeldDays: a store the platform decided against within these days,
	// like a new store, has its post of the day held before the plaza (Q7)
	StoreHeldDays int `json:"store_held_days"`
}

// aiPicSide is how long a picture given to the model is at most, where the
// platform set no other; aiPicSideMin and aiPicSideMax are what it may set:
// the longest is the pictures as they are kept.
const aiPicSide, aiPicSideMin, aiPicSideMax = 800, 320, 1600

// aiPicCell is how long a picture is at most on the sheet of a post's
// pictures; aiPicCellMin and aiPicCellMax are what the platform may set:
// three of the longest side by side, 3 × 512 + 4, are within the 1,568
// pixels every model takes a picture at without drawing it smaller itself.
const aiPicCell, aiPicCellMin, aiPicCellMax = 400, 200, 512

func defaultCommunityRules() CommunityRules {
	return CommunityRules{
		AIOn: true, AIModel: assistModelHaiku, AIPicSide: aiPicSide, AIPicCell: aiPicCell, AIWriteModel: assistModelHaiku, AIWriteDay: 30, SamplePct: 10, FoldScore: 3, NewHeld: 3, AgeMin: 16,
		New: CommunityLevel{2, 10, 100}, Normal: CommunityLevel{5, 50, 300}, Limited: CommunityLevel{1, 5, 100},
		NewDays: 7, NewWrites: 3, LimitedDays: 30,
		PostGapMinutes: 5, CommentGapSecs: 10, CommentsPerPost: 10, LikesPerMinute: 30,
		BrandPostsDay: 10, BrandRepliesMinute: 10,
		ReportAbuseCount: 10, ReportAbusePct: 90, ReportLowWeight: 0.2,
		AppealDays:      14,
		PlazaOpenStores: 3, SlowPostMinutes: 30, SlowCommentSecs: 60, SameCount: 3, PlazaDayHour: 10, StoreHeldDays: 30,
	}
}

func (r CommunityRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	lvl := func(l CommunityLevel) bool {
		return in(l.Posts, 0, 100) && in(l.Comments, 0, 1000) && in(l.Likes, 0, 5000)
	}
	switch {
	case !in(r.SamplePct, 0, 100), r.FoldScore < 0.5 || r.FoldScore > 100, !in(r.NewHeld, 0, 50), !in(r.AgeMin, 13, 21),
		!lvl(r.New), !lvl(r.Normal), !lvl(r.Limited), !in(r.NewDays, 0, 365), !in(r.NewWrites, 0, 100), !in(r.LimitedDays, 1, 365),
		!in(r.PostGapMinutes, 0, 1440), !in(r.CommentGapSecs, 0, 3600), !in(r.CommentsPerPost, 1, 500), !in(r.LikesPerMinute, 1, 1000),
		!in(r.BrandPostsDay, 1, 100), !in(r.BrandRepliesMinute, 1, 1000),
		!in(r.ReportAbuseCount, 1, 1000), !in(r.ReportAbusePct, 1, 100), r.ReportLowWeight < 0.1 || r.ReportLowWeight > 1,
		!in(r.AppealDays, 1, 90), !in(r.PlazaOpenStores, 1, 1000), !in(r.SlowPostMinutes, 1, 1440), !in(r.SlowCommentSecs, 1, 3600),
		!in(r.SameCount, 2, 100), !in(r.PlazaDayHour, 0, 23), !in(r.StoreHeldDays, 0, 365), !in(r.AIWriteDay, 0, 500),
		!in(r.AIPicSide, aiPicSideMin, aiPicSideMax), !in(r.AIPicCell, aiPicCellMin, aiPicCellMax):
		return ErrValidation("a number of the community rules is out of range")
	}
	for _, m := range []string{r.AIModel, r.AIWriteModel} {
		if utf8.RuneCountInString(m) > 100 || (m != "" && !isStubModel(m) && !validModelName(m)) {
			return ErrValidation("not a model name")
		}
	}
	return nil
}

// communityCache keeps the rules and the word list for half a minute: every
// post and comment reads them (§18.4).
type communityCache struct {
	mu sync.Mutex
	at time.Time
	// gen counts the times the cache was forgotten: a reading begun before
	// a save is not kept after it (it would hold the old rules for half a
	// minute)
	gen   uint64
	rules CommunityRules
	words []communityWord
}

var commCache = &communityCache{}

const communityCacheFor = 30 * time.Second

type communityWord struct {
	ID   int64
	Word string // as written
	norm string
	Kind string // block, watch, rude
	Rule int
}

// communityRules are the rules in force.
func (a *App) communityRules(ctx context.Context) (CommunityRules, error) {
	if err := a.loadCommunity(ctx, false); err != nil {
		return CommunityRules{}, err
	}
	commCache.mu.Lock()
	defer commCache.mu.Unlock()
	return commCache.rules, nil
}

func (a *App) communityWords(ctx context.Context) ([]communityWord, error) {
	if err := a.loadCommunity(ctx, false); err != nil {
		return nil, err
	}
	commCache.mu.Lock()
	defer commCache.mu.Unlock()
	return commCache.words, nil
}

// forgetCommunity makes the next read load the rules and words again.
func forgetCommunity() {
	commCache.mu.Lock()
	commCache.at = time.Time{}
	commCache.gen++
	commCache.mu.Unlock()
}

func (a *App) loadCommunity(ctx context.Context, force bool) error {
	for try := 0; ; try++ {
		commCache.mu.Lock()
		fresh := !force && !commCache.at.IsZero() && time.Since(commCache.at) < communityCacheFor
		gen := commCache.gen
		commCache.mu.Unlock()
		if fresh {
			return nil
		}
		rules, err := readCommunityRules(ctx, a.DB)
		if err != nil {
			return err
		}
		rows, err := a.DB.Query(ctx, `SELECT id, word, kind, rule FROM community_words ORDER BY id`)
		if err != nil {
			return err
		}
		words, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (communityWord, error) {
			var w communityWord
			err := r.Scan(&w.ID, &w.Word, &w.Kind, &w.Rule)
			w.norm = normText(w.Word)
			return w, err
		})
		if err != nil {
			return err
		}
		commCache.mu.Lock()
		// saved while this was read: read again, what was read may be the old
		if commCache.gen != gen && try < 3 {
			commCache.mu.Unlock()
			continue
		}
		commCache.rules, commCache.words = rules, words
		if commCache.gen == gen {
			commCache.at = time.Now()
		}
		commCache.mu.Unlock()
		return nil
	}
}

// lockCommunity: one change of the rules at a time, to the end of tx; the
// rules saved and the pause switched read what the other wrote (review
// 5b80f72 B24-8).
func lockCommunity(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community_settings'))`)
	return err
}

func readCommunityRules(ctx context.Context, q Querier) (CommunityRules, error) {
	r := defaultCommunityRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// saved numbers over the defaults: a rule added later keeps its default
	_ = json.Unmarshal(raw, &r)
	return r, nil
}

// ---- reading what is written ----

// normText is a text as the word list compares it: lower case, full-width
// letters and digits as plain ones, without spaces and punctuation, so that
// "加 V 信" and "加v信" are the same.
func normText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || invisible(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// invisible says a character shows nothing: control and format characters
// (zero-width spaces and joiners, marks of direction), fillers and variation
// selectors. Put inside a word, it looks the same and is not found; a name of
// nothing else looks empty (review d70f746 B42-16).
func invisible(r rune) bool {
	switch {
	case unicode.IsSpace(r):
		return false
	case unicode.In(r, unicode.Cc, unicode.Cf):
		return true
	case r == 0x034F, r == 0x115F, r == 0x1160, r == 0x17B4, r == 0x17B5, r == 0x2800, r == 0x3164, r == 0xFFA0:
		return true
	}
	return r >= 0x180B && r <= 0x180F || r >= 0xFE00 && r <= 0xFE0F || r >= 0xE0100 && r <= 0xE01EF
}

// shownRunes is how many characters of s show something.
func shownRunes(s string) int {
	n := 0
	for _, r := range s {
		if !invisible(r) && !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// noInvisible is a name as people read it. What joins an emoji of several
// (a zero-width joiner) and the zero-width marks that Khmer, Burmese,
// Arabic and others write with stay where they stand between two characters
// that show, the first of them with its variation selector, if it has one
// (🏳️‍🌈; review bea0966 B24-7); a selector stays right after a character that
// shows; a name of nothing that shows is empty.
func noInvisible(s string) string {
	rs := []rune(s)
	shows := func(i int) bool { return i >= 0 && i < len(rs) && !invisible(rs[i]) && !unicode.IsSpace(rs[i]) }
	var b strings.Builder
	for i, r := range rs {
		picks := func(i int) bool { return i >= 0 && rs[i] >= 0xFE00 && rs[i] <= 0xFE0F }
		stays := picks(i) && shows(i-1)
		if r == 0x200C || r == 0x200D {
			stays = (shows(i-1) || picks(i-1) && shows(i-2)) && shows(i+1)
		}
		if invisible(r) && !stays {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// halfWidth turns full-width letters and digits into plain ones and lowers
// them, keeping the spaces: what the patterns of contacts read.
func halfWidth(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

var (
	// a link: an address with a scheme or www, a known short link, or a name
	// with a common ending
	postLinkRe = regexp.MustCompile(`https?://|www\.|\b(?:t\.me|wa\.me|line\.me|bit\.ly|u\.wechat\.com|weixin\.qq\.com)/|\b[a-z0-9-]{2,}\.(?:com|net|org|cn|me|io|co|ph|my|sg|vn|th|id|kh|mm|info|link|xyz|top|cc|tv|app|shop|site|online)\b`)
	// a contact of a messaging service: its name, then an account of five or
	// more letters and digits. A name in letters starts a word: the "tg" of
	// "postgraduate" or "outgrowing" is none (review 5b80f72 B24-10).
	imRe = regexp.MustCompile(`(?:微信|威信|薇信|徽信|v信|加v|加微|电报|飞机|纸飞机|扣扣|\b(?:vx|wx|weixin|wechat|telegram|tg|whatsapp|whats app|wa号|line ?id|line号|qq|zalo|viber|kakao))\s*(?:号|id|账号|帐号)?\s*[:：=是]?\s*@?[a-z0-9_\-.]{5,}`)
	// seven digits or more, allowing spaces, dashes, dots and brackets between them, and a + in front
	postPhoneRe = regexp.MustCompile(`\+?\(?\d[\d\s\-.()]{5,}\d`)
)

// contactIn says what of a text leads people off the platform (§8.3 rule 3,
// Q35): a link, an account of WeChat, Telegram, WhatsApp and the like, or a
// phone number. A store may give a phone number; customers may not.
func contactIn(text string, phoneOK bool) string {
	s := halfWidth(text)
	if m := postLinkRe.FindString(s); m != "" {
		return m
	}
	if m := imRe.FindString(s); m != "" {
		return m
	}
	if !phoneOK {
		for _, m := range postPhoneRe.FindAllString(s, -1) {
			digits := 0
			for _, r := range m {
				if r >= '0' && r <= '9' {
					digits++
				}
			}
			if digits >= 7 {
				return m
			}
		}
	}
	return ""
}

// TextCheck is what the word list and the contact patterns found.
type TextCheck struct {
	Block     bool     // a word that never goes out
	BlockRule int      // its rule
	Held      bool     // a word the platform looks at first
	Rude      bool     // a word to ask the writer about first (§8.4)
	Hits      []string // the words found
	Contact   string   // a contact found
}

// checkText reads a text against the word list.
func (a *App) checkText(ctx context.Context, text string, phoneOK bool) (*TextCheck, error) {
	words, err := a.communityWords(ctx)
	if err != nil {
		return nil, err
	}
	out := &TextCheck{Contact: contactIn(text, phoneOK)}
	n := normText(text)
	var hit []int64
	for _, w := range words {
		// "heat" words stop nothing from being written (heatFlags reads them)
		if w.norm == "" || w.Kind == "heat" || !strings.Contains(n, w.norm) {
			continue
		}
		out.Hits = append(out.Hits, w.Word)
		hit = append(hit, w.ID)
		switch w.Kind {
		case "block":
			if !out.Block {
				out.Block, out.BlockRule = true, w.Rule
			}
		case "watch":
			out.Held = true
		case "rude":
			out.Rude = true
		}
	}
	if len(hit) > 0 {
		if _, err := a.DB.Exec(ctx, `UPDATE community_words SET hits = hits + 1 WHERE id = ANY($1)`, hit); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// errContact asks the writer to take a contact out (§8.3 rule 3).
func errContact(found string) *Error {
	e := Err(http.StatusUnprocessableEntity, "CONTACT_FOUND", "take the contact details out and send again")
	e.Details = map[string]any{"found": found, "rule": 3}
	return e
}

func errBlocked(rule int) *Error {
	e := Err(http.StatusUnprocessableEntity, "WORDS_BLOCKED", "this cannot go out: it breaks the community rules")
	e.Details = map[string]any{"rule": rule}
	return e
}

// errKindness is the reminder before something that may hurt goes out
// (§8.4): the writer changes it, or sends it again with "anyway".
var errKindness = Err(http.StatusConflict, "KINDNESS", "this may upset people; change it, or send it anyway")

// ---- who may write ----

// CommunityMe is a customer's place in the community, for their own pages.
type CommunityMe struct {
	Handle   string `json:"handle"`
	Nickname string `json:"nickname"`
	Avatar   bool   `json:"avatar"`
	AgeOK    bool   `json:"age_ok"`
	RulesOK  bool   `json:"rules_ok"`
	// HasOrder: a finished order; without one the first posts and comments wait for the platform (§8.1)
	HasOrder bool       `json:"has_order"`
	Muted    *time.Time `json:"muted_until,omitempty"`
	Off      bool       `json:"off"`
	Level    string     `json:"level"` // new, normal, limited
	AgeMin   int        `json:"age_min"`
	// AgeSaid is the age they said they are at least; Paused the platform's switch
	AgeSaid int  `json:"age_said"`
	Paused  bool `json:"paused,omitempty"`
	// Bio and Cover are the line and the cover of their page
	// (docs/PROFILE_MOMENTS_DESIGN.md §6.2); BioLeft how many more changes
	// of the line the 7 days allow
	Bio     string `json:"bio"`
	Cover   string `json:"cover"`
	BioLeft int    `json:"bio_left"`
}

const handleLetters = "abcdefghjkmnpqrstuvwxyz23456789"

func newHandle() string {
	b := make([]byte, 10)
	for i := range b {
		b[i] = handleLetters[rand.IntN(len(handleLetters))]
	}
	return string(b)
}

// communityProfile makes sure the customer has a row, and answers its handle.
func communityProfile(ctx context.Context, q Querier, customerID int64) (string, error) {
	var h string
	err := q.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, customerID).Scan(&h)
	if err == nil || !isNoRows(err) {
		return h, err
	}
	for range 5 {
		// following: the stores they kept before they had a page are followed (follows.go)
		err = q.QueryRow(ctx, `INSERT INTO community_profiles (customer_id, handle, following)
			VALUES ($1, $2, (SELECT count(*) FROM customer_favorites WHERE customer_id = $1))
			ON CONFLICT (customer_id) DO UPDATE SET customer_id = EXCLUDED.customer_id RETURNING handle`, customerID, newHandle()).Scan(&h)
		if err == nil || !isUnique(err, "community_profiles_handle_key") {
			return h, err
		}
	}
	return "", err
}

// writerState is what the checks before writing need of a customer.
type writerState struct {
	handle   string
	nickname string
	ageOK    bool
	rulesOK  bool
	hasOrder bool
	muted    *time.Time
	off      bool
	joined   time.Time
	writes   int // posts and comments that went out
	posts    int // posts that went out
	struckAt *time.Time
	// ageMin is the age they said they are; phone their number (§13.1, §13.3)
	ageMin int
	phone  string
	// ops: an account of the platform (docs/OPS_API_DESIGN.md YY23): its
	// words are checked as anyone's, but it is not new and has no orders to
	// wait for; what it may write a day are the ops rules' (YY30)
	ops bool
}

func (a *App) writer(ctx context.Context, q Querier, customerID int64) (*writerState, error) {
	h, err := communityProfile(ctx, q, customerID)
	if err != nil {
		return nil, err
	}
	w := &writerState{handle: h}
	err = q.QueryRow(ctx, `SELECT c.nickname, c.created_at, p.age_ok_at IS NOT NULL, p.rules_ok_at IS NOT NULL, p.muted_until, p.off_at IS NOT NULL, p.struck_at,
			EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND `+levelDoneSQL+`),
			(SELECT count(*) FROM posts WHERE customer_id = c.id AND status IN ('published', 'folded')),
			(SELECT count(*) FROM post_comments WHERE customer_id = c.id AND status IN ('published', 'folded'))
			+ (SELECT count(*) FROM news_comments WHERE customer_id = c.id AND status IN ('published', 'folded')),
			p.age_ok_min, c.phone, c.ops_at IS NOT NULL
		FROM customers c JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).
		Scan(&w.nickname, &w.joined, &w.ageOK, &w.rulesOK, &w.muted, &w.off, &w.struckAt, &w.hasOrder, &w.posts, &w.writes,
			&w.ageMin, &w.phone, &w.ops)
	w.writes += w.posts
	if w.muted != nil && !w.muted.After(time.Now()) {
		w.muted = nil
	}
	return w, err
}

// heldNoOrder: a customer who has had no order here waits for the platform
// with their first posts and comments (rules.NewHeld of them, §8.1).
func (w *writerState) heldNoOrder(r CommunityRules) bool {
	return !w.ops && !w.hasOrder && w.writes < r.NewHeld
}

// level is the customer's level (§12.1).
func (w *writerState) level(r CommunityRules) string {
	if w.struckAt != nil && time.Since(*w.struckAt) < time.Duration(r.LimitedDays)*24*time.Hour {
		return "limited"
	}
	if !w.ops && (time.Since(w.joined) < time.Duration(r.NewDays)*24*time.Hour || w.writes < r.NewWrites) {
		return "new"
	}
	return "normal"
}

func (r CommunityRules) of(level string) CommunityLevel {
	switch level {
	case "limited":
		return r.Limited
	case "new":
		return r.New
	}
	return r.Normal
}

// CommunityOf answers the customer's place in the community.
func (a *App) CommunityOf(ctx context.Context, customerID int64) (*CommunityMe, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	out := &CommunityMe{Handle: w.handle, Nickname: w.nickname, AgeOK: w.ageOK, RulesOK: w.rulesOK, HasOrder: w.hasOrder,
		Muted: w.muted, Off: w.off, Level: w.level(rules), AgeMin: rules.AgeMin, AgeSaid: w.ageMin, Paused: rules.Paused}
	var bioAt *time.Time
	var bioN int
	err = a.DB.QueryRow(ctx, `SELECT c.avatar_at IS NOT NULL, p.bio, p.cover, p.bio_at, p.bio_n FROM customers c
		JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).Scan(&out.Avatar, &out.Bio, &out.Cover, &bioAt, &bioN)
	out.BioLeft = bioTimes
	if bioAt != nil && time.Since(*bioAt) < bioDays*24*time.Hour {
		out.BioLeft = max(bioTimes-bioN, 0)
	}
	return out, err
}

// CommunityJoin is what a customer says the first time they write (§8.1):
// they are old enough, they take the rules, and the name they go by.
type CommunityJoin struct {
	AgeOK    bool   `json:"age_ok"`
	RulesOK  bool   `json:"rules_ok"`
	Nickname string `json:"nickname"`
	// AgeMin is the age they said they are at least: the platform's, or a
	// country's that asks more (§13.1); 0 is the platform's
	AgeMin int `json:"age_min"`
}

// JoinCommunity notes the customer's answers. A customer without a name
// gets "食客 3821": never their phone number (§8.1).
func (a *App) JoinCommunity(ctx context.Context, customerID int64, in CommunityJoin) (*CommunityMe, error) {
	if !in.AgeOK || !in.RulesOK {
		return nil, ErrValidation("say you are old enough and take the rules")
	}
	name := strings.Join(strings.Fields(in.Nickname), " ")
	if utf8.RuneCountInString(name) > 20 {
		return nil, ErrValidation("the nickname is at most 20 characters")
	}
	if err := checkReservedName(name); err != nil {
		return nil, err
	}
	if name != "" {
		chk, err := a.checkText(ctx, name, false)
		if err != nil {
			return nil, err
		}
		if chk.Contact != "" {
			return nil, errContact(chk.Contact)
		}
		if chk.Block {
			return nil, errBlocked(chk.BlockRule)
		}
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if in.AgeMin < rules.AgeMin {
		in.AgeMin = rules.AgeMin
	}
	if in.AgeMin > 21 {
		return nil, ErrValidation("unknown age")
	}
	// one already in the community changes the name here as on "my page":
	// not while muted, once in 7 days (review 58fcf7d M6)
	dated := false
	if name != "" {
		if dated, err = a.checkNewName(ctx, customerID, name); err != nil {
			return nil, err
		}
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := communityProfile(ctx, tx, customerID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET age_ok_at = coalesce(age_ok_at, now()),
			rules_ok_at = coalesce(rules_ok_at, now()), age_ok_min = greatest(age_ok_min, $2) WHERE customer_id=$1`, customerID, in.AgeMin); err != nil {
			return err
		}
		if name == "" {
			name = fmt.Sprintf("食客 %04d", rand.IntN(10000))
			_, err := tx.Exec(ctx, `UPDATE customers SET nickname=$2 WHERE id=$1 AND nickname = ''`, customerID, name)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customers SET nickname=$2 WHERE id=$1`, customerID, name); err != nil {
			return err
		}
		if dated {
			_, err := tx.Exec(ctx, `UPDATE community_profiles SET name_at=now() WHERE customer_id=$1`, customerID)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.CommunityOf(ctx, customerID)
}

// errGate says what is missing before a customer can write.
func errGate(need ...string) *Error {
	e := Err(http.StatusForbidden, "COMMUNITY_GATE", "say you are old enough and take the community rules first")
	e.Details = map[string]any{"need": need}
	return e
}

var errNeedOrder = Err(http.StatusForbidden, "NEED_ORDER", "customers who have had an order can write here")

func errMuted(until time.Time) *Error {
	e := Err(http.StatusForbidden, "MUTED", "you cannot write in the community for now")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}

var errCommunityOff = Err(http.StatusForbidden, "COMMUNITY_OFF", "the community is switched off for this account")

// errCommunityPaused is the platform's switch (§12.5): reading only, everywhere.
var errCommunityPaused = Err(http.StatusForbidden, "COMMUNITY_PAUSED", "the community is read-only for now")

// errDailyLimit and errTooSoon are the pace (§12.6): said plainly, never "system error".
func errDailyLimit(what string, n int) *Error {
	e := Err(http.StatusTooManyRequests, "DAILY_LIMIT", "that is all for today")
	e.Details = map[string]any{"what": what, "limit": n}
	return e
}

func errTooSoon(wait time.Duration) *Error {
	e := Err(http.StatusTooManyRequests, "TOO_SOON", "wait a little before writing again")
	secs := int(wait.Seconds() + 0.999)
	e.Details = map[string]any{"wait_secs": max(secs, 1)}
	return e
}

// lockWriter has one writer's checks and writes go one at a time: two quick
// comments are counted as two.
func lockWriter(ctx context.Context, tx pgx.Tx, customerID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID)
	return err
}

// mayWrite checks the customer can write now: the gate (§8.1), mutes, and
// how much they wrote today. What is "a comment" or "a post" is the caller's.
// No order is needed (brian, 2026-12-01): a customer who has had none has
// their first few held for the platform instead (heldNoOrder).
func (a *App) mayWrite(ctx context.Context, tx pgx.Tx, customerID int64, kind string, postID int64) (*writerState, CommunityRules, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, rules, err
	}
	if rules.Paused {
		return nil, rules, errCommunityPaused
	}
	if err := lockWriter(ctx, tx, customerID); err != nil {
		return nil, rules, err
	}
	w, err := a.writer(ctx, tx, customerID)
	if err != nil {
		return nil, rules, err
	}
	var need []string
	if !w.ageOK {
		need = append(need, "age")
	}
	if !w.rulesOK {
		need = append(need, "rules")
	}
	switch {
	case w.off:
		return nil, rules, errCommunityOff
	case len(need) > 0:
		return nil, rules, errGate(need...)
	case w.muted != nil:
		return nil, rules, errMuted(*w.muted)
	}
	lvl := rules.of(w.level(rules))
	if w.level(rules) == "normal" {
		// a level adds to what a day allows, on top of "普通" only: never for
		// one decided against lately (docs/USER_LEVEL_DESIGN.md §8.1)
		perks, _, err := levelPerks(ctx, tx, customerID)
		if err != nil {
			return nil, rules, err
		}
		lvl.Posts, lvl.Comments = lvl.Posts+perks.Posts, lvl.Comments+perks.Comments
	}
	var today, perPost int
	var last *time.Time
	switch kind {
	case "comment":
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE created_at > now() - interval '1 day'),
				count(*) FILTER (WHERE created_at > now() - interval '1 day' AND post_id = $2), max(created_at)
			FROM post_comments WHERE customer_id=$1 AND created_at > now() - interval '1 day'`, customerID, postID).Scan(&today, &perPost, &last); err != nil {
			return nil, rules, err
		}
		if today >= lvl.Comments {
			return nil, rules, errDailyLimit("comments", lvl.Comments)
		}
		if perPost >= rules.CommentsPerPost {
			return nil, rules, errDailyLimit("comments_here", rules.CommentsPerPost)
		}
		if gap := time.Duration(rules.CommentGapSecs) * time.Second; last != nil && time.Since(*last) < gap {
			return nil, rules, errTooSoon(gap - time.Since(*last))
		}
	case "news_comment":
		// a news's comments: 50 a day (§5.4), fewer for one decided against lately
		limit := newsCommentsPerDay
		if w.level(rules) == "limited" {
			limit = min(limit, lvl.Comments)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE created_at > now() - interval '1 day'),
				count(*) FILTER (WHERE created_at > now() - interval '1 day' AND article_id = $2), max(created_at)
			FROM news_comments WHERE customer_id=$1 AND created_at > now() - interval '1 day'`, customerID, postID).Scan(&today, &perPost, &last); err != nil {
			return nil, rules, err
		}
		if today >= limit {
			return nil, rules, errDailyLimit("comments", limit)
		}
		if perPost >= rules.CommentsPerPost {
			return nil, rules, errDailyLimit("comments_here", rules.CommentsPerPost)
		}
		if gap := time.Duration(rules.CommentGapSecs) * time.Second; last != nil && time.Since(*last) < gap {
			return nil, rules, errTooSoon(gap - time.Since(*last))
		}
	case "post", "video":
		// an account of the platform's posts go by its own numbers (ops_posts.go, docs/OPS_API_DESIGN.md YY39)
		if w.ops {
			break
		}
		// (a video is for a post of the day: begun, its post follows, so the
		// pause between two posts is for the post)
		// a meetup's post, and a 晒一晒, counts when it goes to the feed (docs/MEETUP_DESIGN.md HZ13, HZ37);
		// one sent there later, on the day it was sent (feed_at); an entry of
		// the directory's too (it has its own limits, docs/YELLOW_PAGES_DESIGN.md HY25)
		if err := tx.QueryRow(ctx, `SELECT count(*), max(coalesce(feed_at, created_at)) FROM posts WHERE customer_id=$1
				AND coalesce(feed_at, created_at) > now() - interval '1 day' AND (meetup_id IS NULL AND shot_of IS NULL AND yp_id IS NULL OR plaza <> '')`,
			customerID).Scan(&today, &last); err != nil {
			return nil, rules, err
		}
		if today >= lvl.Posts {
			return nil, rules, errDailyLimit("posts", lvl.Posts)
		}
		if gap := time.Duration(rules.PostGapMinutes) * time.Minute; kind == "post" && last != nil && time.Since(*last) < gap {
			return nil, rules, errTooSoon(gap - time.Since(*last))
		}
	}
	return w, rules, nil
}

// sampled says whether something that went out straight away is looked at afterwards.
func sampled(r CommunityRules) bool { return r.SamplePct > 0 && rand.IntN(100) < r.SamplePct }
