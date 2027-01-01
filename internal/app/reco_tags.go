package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// What a post is about, how far it may travel, how long it stays useful and
// how good its content is (docs/PLAZA_RECO_DESIGN.md §6.2, §8.1): worked out
// when the post is published. The rules say first what they can (RC5); the
// model says the rest in the one call that checks the post (RC38), and where
// no model reads it, the rules alone (RC39). The heat and the plaza's "推荐"
// read what is kept here; a reader never sees it.

const (
	// postTagInterval is how often posts not yet worked out are (RunPostTags)
	postTagInterval = time.Minute
	// recoTagsMax: the tags of one post (RC38)
	recoTagsMax = 3
	// recoKeywordsMax, recoKeywordRunes: the keywords of one post, and how
	// long one may be (RC77)
	recoKeywordsMax  = 6
	recoKeywordRunes = 20
	// recoTagBatch: the posts one run of the sweep works out
	recoTagBatch = 200
	// recoKeywordsRead: the words of the table a post's text is looked
	// through for when no model read it, the most used first
	recoKeywordsRead = 3000
)

// recoGroups are the groups the tags are in (RC36), in their order.
var recoGroups = []string{"food", "shop", "life", "work", "family", "fun", "people", "news", "help"}

var recoLives = []string{"fast", "normal", "ever"}

// RecoTag is one interest tag: what posts are about and what people like.
type RecoTag struct {
	ID    int               `json:"id"`
	Code  string            `json:"code"`
	Group string            `json:"group"`
	Life  string            `json:"life"`
	Sort  int               `json:"sort"`
	Names map[string]string `json:"names"`
	// Words: what in a post's text says the tag where no model reads it
	Words []string `json:"words"`
	Off   bool     `json:"off"`
	// MergedInto: the tag that took its posts (it is off then)
	MergedInto int `json:"merged_into,omitempty"`
	// MadeBy: seed (came with the system), platform (added on the platform's
	// page) or auto (grew by itself, §25.11: MadeOf says on what); Kept: one
	// that grew and the platform has saved since, which is not switched off
	// by itself any more; Retired: one that grew, went cold and was switched
	// off by itself
	MadeBy  string      `json:"made_by"`
	MadeOf  *RecoMadeOf `json:"made_of,omitempty"`
	Kept    bool        `json:"kept,omitempty"`
	Retired bool        `json:"retired,omitempty"`
	// Posts: the posts of the last 30 days that carry it (the platform's page);
	// Fans: the readers who like it now (recoFanSQL)
	Posts int `json:"posts"`
	Fans  int `json:"fans"`
	// ByModel: the posts of the last 30 days the model said are about it
	// first; ByRule: of them, those the rules too found it in (§25.9)
	ByModel int `json:"by_model"`
	ByRule  int `json:"by_rule"`
	// the words as a text is searched for them (reco_words.go)
	find []recoWord
	// took: the codes of the tags merged into it
	took []string
}

// recoTagOf is the tag of a code among some tags: the one that has it, or
// the one it was merged into. nil: none of them.
func recoTagOf(tags []*RecoTag, code string) *RecoTag {
	for _, t := range tags {
		if t.Code == code && t.MergedInto == 0 {
			return t
		}
	}
	for _, t := range tags {
		if slices.Contains(t.took, code) {
			return t
		}
	}
	return nil
}

func (t *RecoTag) name(lang string) string {
	for _, l := range []string{lang, "zh", "en"} {
		if n := t.Names[l]; n != "" {
			return n
		}
	}
	return t.Code
}

// recoTags reads the tags, in their order; live: only those in use.
func recoTags(ctx context.Context, q Querier, live bool) ([]*RecoTag, error) {
	rows, err := q.Query(ctx, `SELECT id, code, grp, life, sort, names, words, off, coalesce(merged_into, 0),
			made_by, made_of, kept_at IS NOT NULL, retired_at IS NOT NULL,
			ARRAY(SELECT o.code FROM reco_tags o WHERE o.merged_into = reco_tags.id ORDER BY o.id) FROM reco_tags
		WHERE NOT $1 OR NOT off ORDER BY array_position($2::text[], grp), sort, id`, live, recoGroups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*RecoTag, error) {
		t := &RecoTag{Names: map[string]string{}}
		var names, madeOf []byte
		if err := r.Scan(&t.ID, &t.Code, &t.Group, &t.Life, &t.Sort, &names, &t.Words, &t.Off, &t.MergedInto,
			&t.MadeBy, &madeOf, &t.Kept, &t.Retired, &t.took); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(names, &t.Names); err != nil {
			return nil, err
		}
		if t.MadeBy == "auto" {
			t.MadeOf = &RecoMadeOf{}
			if err := json.Unmarshal(madeOf, t.MadeOf); err != nil {
				return nil, err
			}
		}
		if t.Words == nil {
			t.Words = []string{}
		}
		t.find = recoWords(t.Words)
		return t, nil
	})
}

// recoNorm is a text as it is searched and a word as it is kept: Traditional
// Chinese as Simplified, lower case, without spaces, punctuation and marks
// that show nothing (RC77: one way of writing a word).
func recoNorm(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		if c := convertChinese(s, "zh"); c != "" {
			s = c
		}
	}
	return normText(s)
}

// recoKeyword is a keyword as kept (key) and as shown; "" when it is none:
// too short, too long, or only signs.
func recoKeyword(s string) (key, shown string) {
	shown = strings.Trim(strings.Join(strings.Fields(s), " "), "#＃ ")
	if n := utf8.RuneCountInString(shown); n < 2 || n > recoKeywordRunes {
		return "", ""
	}
	key = recoNorm(shown)
	if utf8.RuneCountInString(key) < 2 {
		return "", ""
	}
	return key, shown
}

// ---- the rules ----

// tagFacts is what the rules read of a post.
type tagFacts struct {
	author string // brand, customer
	topic  string
	// text: its words, with its meetup's own
	text string
	// items: the names of the products it shows (a 晒单 often says no more
	// than "好吃" and shows what was ordered)
	items []string
	media []PostMedia
	cards []CardRef
	// meetup: the post of a meetup; named: it names a store or its products
	meetup, named bool
	// storeType: the kind of the store that wrote it, or of the one it names
	storeType string
	// parcel: its store sends parcels across the country (集运)
	parcel bool
}

// tagShare is a tag of a post with its weight: 1 touches on it, 3 is what
// the post is about.
type tagShare struct {
	Code string
	W    int
}

// tagging is what is worked out of a post. Travel "" and Score -1: not said.
type tagging struct {
	Travel   string
	Tags     []tagShare
	Keywords []string
	Life     string
	Score    int
}

// said is all the rules read for words: the text and the names of the
// products shown.
func (f *tagFacts) said() string {
	return strings.Join(append([]string{f.text}, f.items...), "\n")
}

// localCards: a post that carries one of these is of its city (RC5): a
// coupon, an offer, a 拼单, a meetup.
var localCards = []string{"coupon", "pcoupon", "mycoupon", "promo", "tier", "run", "gorder", "meetup"}

func (f *tagFacts) localCard() bool {
	return f.meetup || slices.ContainsFunc(f.cards, func(c CardRef) bool { return slices.Contains(localCards, c.K) })
}

// ruleTravel is how far a post may travel where the rules say so (RC5 ①):
// one asking for a recommendation never leaves its city; one with an offer,
// a 拼单 or a meetup is of its city; a store's is of its city, a parcel
// agent's of its country. Of the rest the rules say nothing (ok false): the
// model does, and without it the post is of its city (RC5 ③).
func ruleTravel(f *tagFacts) (travel string, ok bool) {
	switch {
	case f.topic == "ask":
		return "local_only", true
	case f.localCard():
		return "local", true
	case f.author == "brand" && f.parcel:
		return "country", true
	case f.author == "brand":
		return "local", true
	}
	return "local", false
}

// topicTags, storeTags: the tag a post's topic says, and the kind of its
// store (RC39).
var (
	topicTags = map[string]string{"ask": "ask", "deal": "deals", "new": "local_news"}
	storeTags = map[string]string{"quick": "eatout", "full": "eatout", "tea": "drinks", "bakery": "drinks", "mart": "mart",
		"pet": "pets", "fitness": "fitness", "tutor": "kids", "parcel": "shipping", "real_estate": "housing"}
)

// ruleTags are a post's tags by the rules (RC39): its topic and the kind of
// its store count 2 each, every word of a tag found in its text 1 (3 at
// most); the three with the most, the first of the table first.
func ruleTags(f *tagFacts, tags []*RecoTag) []tagShare {
	pts := map[string]int{}
	// a code whose tag was merged into another says that one
	says := func(code string) {
		if t := recoTagOf(tags, code); t != nil {
			pts[t.Code] += 2
		}
	}
	if c := topicTags[f.topic]; c != "" {
		says(c)
	}
	if c := storeTags[f.storeType]; c != "" && (f.author == "brand" || f.named) {
		says(c)
	} else if f.topic == "show" {
		// 晒单 of a place that is no kind above: eating out
		says("eatout")
	}
	text := newRecoText(f.said())
	for _, t := range tags {
		n := 0
		for _, w := range t.find {
			if text.has(w) {
				n++
			}
		}
		pts[t.Code] += min(n, 3)
	}
	var out []tagShare
	for _, t := range tags { // only tags in use, in the table's order
		if pts[t.Code] > 0 {
			out = append(out, tagShare{t.Code, pts[t.Code]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].W > out[j].W })
	if len(out) > recoTagsMax {
		out = out[:recoTagsMax]
	}
	for i := range out {
		out[i].W = min(out[i].W, 3)
	}
	return out
}

// ruleLife is how long a post stays useful by the rules: an offer, a
// request, a 拼单 or a meetup a few days; else what its first tag says.
func ruleLife(f *tagFacts, first *RecoTag) string {
	switch {
	case f.topic == "ask" || f.topic == "deal" || f.localCard():
		return "fast"
	case first != nil:
		return first.Life
	}
	return "normal"
}

// ruleScore is how good a post's content is where no model says (RC39):
// 30, and for its pictures 15 (three or more, or a video: 25), for its words
// 10 (40 letters or more: 20; 150: 25), for naming a store or its products 10.
func ruleScore(f *tagFacts) int {
	score, pics, video := 30, 0, false
	for _, m := range f.media {
		if m.T == "video" {
			video = true
		} else {
			pics++
		}
	}
	switch {
	case video || pics >= 3:
		score += 25
	case pics > 0:
		score += 15
	}
	switch n := utf8.RuneCountInString(strings.Join(strings.Fields(f.text), "")); {
	case n >= 150:
		score += 25
	case n >= 40:
		score += 20
	case n >= 10:
		score += 10
	}
	if f.named || f.author == "brand" && len(f.cards) > 0 {
		score += 10
	}
	return score
}

// knownWord is a keyword of the table as the rules look for it.
type knownWord struct {
	id   int64
	key  string
	find recoWord
}

// newKnownWord: a keyword by how it is kept (key) and how it was first
// written; ok false for one that is nothing to look for.
func newKnownWord(id int64, key, shown string) (knownWord, bool) {
	w, ok := newRecoWord(shown)
	if ok && w.tight != "" {
		w.tight = recoTight(key)
	}
	return knownWord{id, key, w}, ok && key != ""
}

// ruleKeywords finds in what a post says the words the table has already
// (RC77: where no model read it), the longest first.
func ruleKeywords(said string, known []knownWord) []knownWord {
	text := newRecoText(said)
	var found []knownWord
	for _, k := range known {
		if text.has(k.find) {
			found = append(found, k)
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		return utf8.RuneCountInString(found[i].key) > utf8.RuneCountInString(found[j].key)
	})
	var out []knownWord
	for _, k := range found {
		// "火锅" inside "重庆火锅" says nothing more
		if !slices.ContainsFunc(out, func(o knownWord) bool { return strings.Contains(o.key, k.key) }) {
			out = append(out, k)
		}
		if len(out) == recoKeywordsMax {
			break
		}
	}
	return out
}

// ---- the model ----

// aiTag is a tag the model gave a post.
type aiTag struct {
	Tag string `json:"tag"`
	W   int    `json:"w"`
}

// aiTagging is what the model says a post is about, in the call that
// checks it (RC5 ②, RC38, RC77).
type aiTagging struct {
	Travel   string   `json:"travel"` // local, country, any, unsure
	Tags     []aiTag  `json:"tags"`
	Keywords []string `json:"keywords"`
	Life     string   `json:"life"`
	Score    int      `json:"score"`
	// lite: it was asked only how far the post may travel and how good it
	// is (CommunityRules.AITagsOff): its tags, keywords and life are the rules'
	lite bool
}

// What the model is asked about a post beside whether it may go out: the
// full list (recoPrompt), or only how far it may travel and how good it is
// (recoLitePrompt), where the platform has the rules work out the rest.
const (
	recoPromptHead = `

Besides, say what the post is about, for the readers it will be shown to:
`
	recoPromptTravel = `- travel: how far away the post is still of use. "local": about a place, an event, an offer, a shop or the news of one city (a restaurant visit, a new shop, a power cut). "country": of use to anyone living in the same country (visas and paperwork there, banks, the rules of the country, a guide to living there). "any": of use or fun wherever the reader lives (a recipe, a thought about life, something funny, a product, a journey, tips that hold anywhere). "unsure" when you cannot tell: the post then stays in its city.
`
	recoPromptAbout = `- tags: one to three of the tags listed below that fit best, the best first, each with a weight: 3 for what the post is about, 2 for a second subject, 1 for one it only touches on. An empty list when none fits.
- keywords: three to six short words or names that say what exactly it is about: the food, the kind of place, the name of a place, the thing to get done (for example "重庆火锅", "毛肚", "Poblacion", "9G 签证", "幼儿园"), in the language of the post. Fewer when the post says little, none when it says nothing. Never a word about health or illness, religion, political views, sexual orientation, income or debt, and never the name of a private person. A post about politics is news like any other: its keywords say what happened and where, never a party, a politician or a side.
- life: "fast" when it is out of date within days (an offer, an event, a request for help, news), "ever" when it stays useful for months (a recipe, a guide, how to get something done), else "normal".
`
	recoPromptScore = `- score: 0 to 100, how good the content is: clear pictures, real substance, enough words, naming the place. An ordinary post is 50.
`
	recoPromptList = `
Tags:
`
)

// recoPrompt is the part of the model's instructions about tagging, with
// the tags in use.
func recoPrompt(tags []*RecoTag) string {
	var b strings.Builder
	b.WriteString(recoPromptHead + recoPromptTravel + recoPromptAbout + recoPromptScore + recoPromptList)
	for _, t := range tags {
		b.WriteString(t.Code + ": " + t.name("zh") + " (" + t.name("en") + ")\n")
	}
	return b.String()
}

// recoLitePrompt asks the model only what the rules cannot tell: how far
// the post may travel (RC5 ②) and how good it is.
func recoLitePrompt() string {
	return recoPromptHead + recoPromptTravel + recoPromptScore
}

// recoSchema is reviewSchema with what the model says a post is about.
func recoSchema(tags []*RecoTag) map[string]any {
	codes := make([]string, len(tags))
	for i, t := range tags {
		codes[i] = t.Code
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"verdict": map[string]any{"type": "string", "enum": []string{"pass", "suspect", "violation"}},
			"rule":    map[string]any{"type": "integer"},
			"reason":  map[string]any{"type": "string"},
			"travel":  map[string]any{"type": "string", "enum": []string{"local", "country", "any", "unsure"}},
			"tags": map[string]any{"type": "array", "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tag": map[string]any{"type": "string", "enum": codes},
					"w":   map[string]any{"type": "integer"},
				},
				"required": []string{"tag", "w"}, "additionalProperties": false,
			}},
			"keywords": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"life":     map[string]any{"type": "string", "enum": recoLives},
			"score":    map[string]any{"type": "integer"},
		},
		"required":             []string{"verdict", "rule", "reason", "travel", "tags", "keywords", "life", "score"},
		"additionalProperties": false,
	}
}

// recoLiteSchema is reviewSchema with how far the post may travel and how
// good it is.
func recoLiteSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"verdict": map[string]any{"type": "string", "enum": []string{"pass", "suspect", "violation"}},
			"rule":    map[string]any{"type": "integer"},
			"reason":  map[string]any{"type": "string"},
			"travel":  map[string]any{"type": "string", "enum": []string{"local", "country", "any", "unsure"}},
			"score":   map[string]any{"type": "integer"},
		},
		"required":             []string{"verdict", "rule", "reason", "travel", "score"},
		"additionalProperties": false,
	}
}

// stubTagging stands in for the model in tests: the rules' tags, the words
// after a # as keywords, and "stubany" or "stubcountry" in the text for how
// far the post may travel.
func stubTagging(t *modTarget, tags []*RecoTag, lite bool) *aiTagging {
	f := &tagFacts{author: t.Author, text: t.Body, media: t.Media}
	out := &aiTagging{Travel: "unsure", Keywords: []string{}, Life: "normal", Score: ruleScore(f), Tags: []aiTag{}, lite: lite}
	n := normText(t.Body)
	switch {
	case strings.Contains(n, "stubany"):
		out.Travel = "any"
	case strings.Contains(n, "stubcountry"):
		out.Travel = "country"
	case strings.Contains(n, "stublocal"):
		out.Travel = "local"
	}
	if lite {
		out.Life = ""
		return out
	}
	for _, s := range ruleTags(f, tags) {
		out.Tags = append(out.Tags, aiTag{s.Code, s.W})
	}
	if len(out.Tags) > 0 {
		for _, tg := range tags {
			if tg.Code == out.Tags[0].Tag {
				out.Life = tg.Life
			}
		}
	}
	for _, w := range strings.Fields(t.Body) {
		if strings.HasPrefix(w, "#") && len(out.Keywords) < recoKeywordsMax {
			out.Keywords = append(out.Keywords, strings.TrimPrefix(w, "#"))
		}
	}
	return out
}

// aiSaid is the model's answer as it is kept with the post (posts.tag_said),
// with whether it was asked the short question.
type aiSaid struct {
	aiTagging
	Lite bool `json:"lite,omitempty"`
}

// said turns the model's answer into a tagging: tags it does not know and
// weights out of range are dropped, a score out of range is not one. A tag
// merged into another since is that one.
func (g *aiTagging) said(tags []*RecoTag) tagging {
	out := tagging{Score: -1}
	if g == nil {
		return out
	}
	if slices.Contains([]string{"local", "country", "any"}, g.Travel) {
		out.Travel = g.Travel
	}
	for _, t := range g.Tags {
		is := recoTagOf(tags, t.Tag)
		if is == nil || slices.ContainsFunc(out.Tags, func(x tagShare) bool { return x.Code == is.Code }) || len(out.Tags) == recoTagsMax {
			continue
		}
		out.Tags = append(out.Tags, tagShare{is.Code, min(max(t.W, 1), 3)})
	}
	out.Keywords = g.Keywords
	if slices.Contains(recoLives, g.Life) {
		out.Life = g.Life
	}
	if g.Score >= 0 && g.Score <= 100 {
		out.Score = g.Score
	}
	return out
}

// ---- working a post out ----

// tagPost works out what a post is about and keeps it: by the rules, and
// by what the model said (nil: what it said of the post before, where it
// read it as it is now; else no model read it). What the platform set by
// hand for how far it travels stays (RC7).
func (a *App) tagPost(ctx context.Context, tx pgx.Tx, postID int64, said *aiTagging) error {
	f := &tagFacts{}
	var media, cards, items, before []byte
	var travelBy, body, meetup, named string
	var modes []string
	// tagsKept: the platform set its tags by hand (§12.5): they stay
	var tagsKept bool
	err := tx.QueryRow(ctx, `SELECT p.author, p.topic, p.body, p.media, p.cards, p.meetup_id IS NOT NULL,
			coalesce(p.tag_brand_id, 0) <> 0 OR jsonb_array_length(p.tag_items) > 0, p.travel_by, p.tags_by_admin,
			coalesce(b.business_type, tb.business_type, ''), coalesce(b.service_modes, '{}'),
			coalesce((SELECT concat_ws(E'\n', m.title, nullif(m.intro, '')) FROM meetups m WHERE m.id = p.meetup_id), ''),
			p.tag_items, coalesce(tbr.name, ''), p.tag_said
		FROM posts p LEFT JOIN branches b ON b.id = p.branch_id AND p.author = 'brand'
			LEFT JOIN brands tbr ON tbr.id = p.tag_brand_id LEFT JOIN branches tb ON tb.id = tbr.branch_id
		WHERE p.id=$1 FOR UPDATE OF p`, postID).
		Scan(&f.author, &f.topic, &body, &media, &cards, &f.meetup, &f.named, &travelBy, &tagsKept, &f.storeType, &modes, &meetup, &items, &named, &before)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if said == nil && len(before) > 0 {
		var was aiSaid
		if err := json.Unmarshal(before, &was); err != nil {
			return err
		}
		said = &was.aiTagging
		said.lite = was.Lite
	} else if said != nil {
		if before, err = json.Marshal(aiSaid{aiTagging: *said, Lite: said.lite}); err != nil {
			return err
		}
	}
	f.text = strings.TrimSpace(meetup + "\n" + body)
	f.parcel = f.author == "brand" && slices.Contains(modes, "parcel")
	if err := json.Unmarshal(media, &f.media); err != nil {
		return err
	}
	if err := json.Unmarshal(cards, &f.cards); err != nil {
		return err
	}
	var shown []tagItem
	if err := json.Unmarshal(items, &shown); err != nil {
		return err
	}
	for _, it := range shown {
		if n := strings.TrimSpace(it.Name); n != "" {
			f.items = append(f.items, n)
		}
	}
	tags, err := recoTags(ctx, tx, true)
	if err != nil {
		return err
	}
	ai := said.said(tags)
	// byModel: the model said what the post is about; asked only how far it
	// may travel and how good it is, the rest is the rules'
	byModel := said != nil && !said.lite
	by := "rule"
	if byModel {
		by = "ai"
	}

	// how far: the rules first, then the model; unsure is its city (RC5)
	travel, fixed := ruleTravel(f)
	tby := "rule"
	if !fixed && ai.Travel != "" {
		travel, tby = ai.Travel, "ai"
	}
	rule := ruleTags(f, tags)
	shares := ai.Tags
	if len(shares) == 0 {
		shares = rule
	}
	idOf := func(code string) int {
		for _, t := range tags {
			if t.Code == code {
				return t.ID
			}
		}
		return 0
	}
	var first *RecoTag
	ids := make([]int, len(shares))
	total := 0
	for i, s := range shares {
		ids[i] = idOf(s.Code)
		if at := slices.IndexFunc(tags, func(t *RecoTag) bool { return t.Code == s.Code }); i == 0 && at >= 0 {
			first = tags[at]
		}
		total += s.W
	}
	life := ruleLife(f, first)
	if life != "fast" && ai.Life != "" {
		life = ai.Life
	}
	score := ai.Score
	if score < 0 {
		score = ruleScore(f)
	}

	if _, err := tx.Exec(ctx, `UPDATE posts SET travel = CASE WHEN travel_by IN ('admin', 'author') THEN travel ELSE $2 END,
			travel_by = CASE WHEN travel_by IN ('admin', 'author') THEN travel_by ELSE $3 END,
			life = CASE WHEN life_by_admin THEN life ELSE $4 END, content_score=$5, score_by_ai=$7, tagged_at=now(), tag_failed_at=NULL, tagged_by=$6, tag_said=$8 WHERE id=$1`,
		postID, travel, tby, life, score, by, ai.Score >= 0, before); err != nil {
		return err
	}
	if !tagsKept {
		if _, err := tx.Exec(ctx, `DELETE FROM post_tags WHERE post_id=$1`, postID); err != nil {
			return err
		}
	}
	for i, s := range shares {
		if ids[i] == 0 || tagsKept {
			continue
		}
		w := math.Round(float64(s.W)/float64(total)*1000) / 1000
		if _, err := tx.Exec(ctx, `INSERT INTO post_tags (post_id, tag_id, w) VALUES ($1, $2, $3)`, postID, ids[i], w); err != nil {
			return err
		}
	}
	// what the rules would have said beside what the model did (§25.9: how
	// well the rules do alone); of a post the rules worked out, nothing
	if _, err := tx.Exec(ctx, `DELETE FROM post_tag_checks WHERE post_id=$1`, postID); err != nil {
		return err
	}
	if byModel {
		by := func(list []tagShare) []int {
			out := []int{}
			for _, s := range list {
				out = append(out, idOf(s.Code))
			}
			return out
		}
		if _, err := tx.Exec(ctx, `INSERT INTO post_tag_checks (post_id, ai_tags, rule_tags) VALUES ($1, $2, $3)`, postID, by(ai.Tags), by(rule)); err != nil {
			return err
		}
		return a.keepKeywords(ctx, tx, postID, postWords{given: ai.Keywords, byModel: true})
	}
	// no model said its keywords: the store it names, the words of the
	// table found in what it says, the cities it speaks of
	pw := postWords{said: f.said()}
	if f.author == "customer" && named != "" {
		pw.given = []string{named}
	}
	if pw.places, err = placesSaid(ctx, tx, pw.said); err != nil {
		return err
	}
	return a.keepKeywords(ctx, tx, postID, pw)
}

// recoPlacesMax: the cities kept as keywords of one post
const recoPlacesMax = 2

// placesSaid are the cities of the plaza a text speaks of, by any of their
// names: a place is one of the things a post is about (RC77), and these are
// the places the platform knows the names of. A city is kept by its own name
// whichever of its names the text has, so that it is one keyword.
func placesSaid(ctx context.Context, q Querier, said string) ([]string, error) {
	if strings.TrimSpace(said) == "" {
		return nil, nil
	}
	text := newRecoText(said)
	var out []string
	err := rowsEach(ctx, q, `SELECT name, names FROM plazas ORDER BY id`, nil, func(r pgx.Rows) error {
		var name string
		var raw []byte
		if err := r.Scan(&name, &raw); err != nil {
			return err
		}
		names := map[string]string{}
		if err := json.Unmarshal(raw, &names); err != nil {
			return err
		}
		if len(out) == recoPlacesMax {
			return nil
		}
		list := []string{name}
		for _, l := range slices.Sorted(maps.Keys(names)) {
			list = append(list, names[l])
		}
		for _, n := range list {
			if w, ok := newRecoWord(n); ok && text.has(w) {
				if !slices.Contains(out, name) {
					out = append(out, name)
				}
				return nil
			}
		}
		return nil
	})
	return out, err
}

// postWords is what a post's keywords are worked out of.
type postWords struct {
	// given: the model's words; without it, the name of the store the post
	// names
	given []string
	// byModel: the model read the post: nothing is added to what it gave
	byModel bool
	// said: what the post says, searched for the words of the table
	said string
	// places: the cities it speaks of, kept after the rest
	places []string
}

// keepKeywords keeps a post's keywords (RC77): those given, each in the one
// way it is written, new ones added to the table; where no model read the
// post, also the words of the table found in what it says, the longest
// first, and the cities it speaks of. A word switched off is not kept; one
// merged into another is kept as that one.
func (a *App) keepKeywords(ctx context.Context, tx pgx.Tx, postID int64, pw postWords) error {
	type kw struct{ key, shown string }
	// the words as they are written for this post, each once: the first few
	// given, in the order they were given (the model has the best first)
	words := func(from []string, most int) (list []kw) {
		for _, w := range from {
			if key, shown := recoKeyword(w); key != "" && len(list) < most && !slices.ContainsFunc(list, func(x kw) bool { return x.key == key }) {
				list = append(list, kw{key, shown})
			}
		}
		return list
	}
	given := words(pw.given, recoKeywordsMax)
	var places []kw
	if !pw.byModel {
		places = words(pw.places, recoKeywordsMax)
	}
	// new ones are added to the table, all of them in one order whoever
	// writes them, and before any line of it is locked: two posts with the
	// same words do not wait for each other crosswise (review bea0966 B55b-22)
	add := append(slices.Clone(given), places...)
	sort.Slice(add, func(i, j int) bool { return add[i].key < add[j].key })
	for _, k := range add {
		if _, err := tx.Exec(ctx, `INSERT INTO reco_keywords (word, shown) VALUES ($1, $2) ON CONFLICT (word) DO NOTHING`, k.key, k.shown); err != nil {
			return err
		}
	}
	var now []int64
	keep := func(id int64) {
		if id != 0 && !slices.Contains(now, id) && len(now) < recoKeywordsMax {
			now = append(now, id)
		}
	}
	// what a word written is kept as: itself, or the one it was merged into;
	// nothing where that one is switched off
	keepAll := func(list []kw) error {
		for _, k := range list {
			var id int64
			if err := tx.QueryRow(ctx, `SELECT coalesce(m.id, k.id) FROM reco_keywords k LEFT JOIN reco_keywords m ON m.id = k.merged_into
				WHERE k.word = $1 AND NOT coalesce(m.off, k.off)`, k.key).Scan(&id); err != nil && !isNoRows(err) {
				return err
			}
			keep(id)
		}
		return nil
	}
	if err := keepAll(given); err != nil {
		return err
	}
	if !pw.byModel {
		if strings.TrimSpace(pw.said) != "" {
			// one merged into another is found as it is written and kept as
			// the other
			rows, err := tx.Query(ctx, `SELECT coalesce(k.merged_into, k.id), k.word, k.shown
				FROM reco_keywords k LEFT JOIN reco_keywords m ON m.id = k.merged_into
				WHERE NOT coalesce(m.off, k.off) ORDER BY k.posts DESC, k.id LIMIT $1`, recoKeywordsRead)
			if err != nil {
				return err
			}
			var known []knownWord
			for rows.Next() {
				var id int64
				var key, shown string
				if err := rows.Scan(&id, &key, &shown); err != nil {
					rows.Close()
					return err
				}
				if k, ok := newKnownWord(id, key, shown); ok {
					known = append(known, k)
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			for _, k := range ruleKeywords(pw.said, known) {
				keep(k.id)
			}
		}
		if err := keepAll(places); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `SELECT kw_id FROM post_keywords WHERE post_id=$1`, postID)
	if err != nil {
		return err
	}
	had, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	// every line of the table that changes is locked here, by its number
	// (as merging does); one switched off or merged meanwhile is not kept
	touched := append(slices.Clone(had), now...)
	slices.Sort(touched)
	touched = slices.Compact(touched)
	if rows, err = tx.Query(ctx, `SELECT id, off FROM reco_keywords WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, touched); err != nil {
		return err
	}
	var id int64
	var off bool
	if _, err = pgx.ForEachRow(rows, []any{&id, &off}, func() error {
		if off {
			now = slices.DeleteFunc(now, func(x int64) bool { return x == id })
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM post_keywords WHERE post_id=$1`, postID); err != nil {
		return err
	}
	for _, id := range now {
		if _, err := tx.Exec(ctx, `INSERT INTO post_keywords (post_id, kw_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, postID, id); err != nil {
			return err
		}
	}
	if len(touched) == 0 {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE reco_keywords k SET posts = (SELECT count(*) FROM post_keywords pk WHERE pk.kw_id = k.id)
		WHERE k.id = ANY($1)`, touched)
	return err
}

// recoEdited: a post's words, pictures or topic changed (RC9): what it is
// about is worked out again, and until then it is of its city (one that
// asks for a recommendation never leaves it, RC5: not for a minute either),
// unless the platform said by hand how far it travels. Called inside that
// change, after it.
func recoEdited(ctx context.Context, tx pgx.Tx, postID int64) error {
	// what the model said was of the post as it was
	_, err := tx.Exec(ctx, `UPDATE posts SET tagged_at = NULL, tag_failed_at = NULL, tag_said = NULL,
			travel = CASE WHEN travel_by IN ('admin', 'author') THEN travel WHEN author = 'customer' AND topic = 'ask' THEN 'local_only' ELSE 'local' END,
			travel_by = CASE WHEN travel_by IN ('admin', 'author') THEN travel_by ELSE 'rule' END
		WHERE id=$1`, postID)
	return err
}

// RunPostTags works out the posts that are out and were not worked out
// yet: new ones no model read, and ones changed since. Run by the worker
// every minute; one the model reads later is worked out again by it. One
// that cannot be worked out does not hold up those after it: it is tried
// again behind those not tried yet, and the run says so as it ends, so the
// platform sees the task failing (review 1184f67 B55b-4).
func (a *App) RunPostTags(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM posts WHERE tagged_at IS NULL AND status = 'published'
		ORDER BY tag_failed_at NULLS FIRST, id LIMIT $1`, recoTagBatch)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	done := 0
	var failed []error
	for _, id := range ids {
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			// the model may have got to it meanwhile
			var todo bool
			if err := tx.QueryRow(ctx, `SELECT tagged_at IS NULL FROM posts WHERE id=$1 FOR UPDATE`, id).Scan(&todo); err != nil || !todo {
				if isNoRows(err) {
					return nil
				}
				return err
			}
			return a.tagPost(ctx, tx, id, nil)
		}); err != nil {
			if ctx.Err() != nil {
				return done, err
			}
			failed = append(failed, fmt.Errorf("post %d: %w", id, err))
			if _, err := a.DB.Exec(ctx, `UPDATE posts SET tag_failed_at = now() WHERE id=$1`, id); err != nil {
				return done, errors.Join(append(failed, err)...)
			}
			continue
		}
		done++
	}
	return done, errors.Join(failed...)
}
