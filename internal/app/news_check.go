package app

// 新闻写稿页第二批 (docs/NEWS_DESK_DESIGN.md §6, §13.4): the checks of a
// story in one place. The page asks as the editor writes (CheckNews); going
// out, submitting, approving and updating ask the same newsMissing. Each
// fact, each sentence too like the material and each place the style rules
// point at is marked where it is in the text.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/newsstyle"
)

// ---- the same as the material (§4.5) ----

// newsSameSeen is every run of newsSameRun characters of the material, as
// normText writes them; nil when it is shorter.
func newsSameSeen(refs string) map[string]struct{} {
	src := []rune(normText(refs))
	if len(src) < newsSameRun {
		return nil
	}
	seen := make(map[string]struct{}, len(src))
	for i := 0; i+newsSameRun <= len(src); i++ {
		seen[string(src[i:i+newsSameRun])] = struct{}{}
	}
	return seen
}

// newsQuoteMarks open and close words in quotes: a quote is the source's
// own words, said as theirs.
var newsQuoteMarks = map[rune]rune{'“': '”', '「': '」', '『': '』', '"': '"'}

// newsSameAt is where a text says what the material says for newsSameRun
// characters or more, as rune spans of the text; words in quotes aside.
func newsSameAt(seen map[string]struct{}, rs []rune) [][2]int {
	if seen == nil {
		return nil
	}
	var norm []rune
	var at []int
	var closing rune
	for i, r := range rs {
		if closing != 0 {
			if r == closing {
				closing = 0
			}
			continue
		}
		if c, ok := newsQuoteMarks[r]; ok {
			// one that is never closed opens nothing: all after it went
			// unread (review d70f746 B25…-6). Nor does the inch of 5",
			// which leaves the straight quotes odd
			rest := 0
			for _, x := range rs[i+1:] {
				if x == c {
					rest++
				}
			}
			inch := r == '"' && i > 0 && unicode.IsDigit(rs[i-1]) && rest%2 == 0
			if rest > 0 && !inch {
				closing = c
			}
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		norm = append(norm, unicode.ToLower(r))
		at = append(at, i)
	}
	var out [][2]int
	start, end := -1, -1
	flush := func() {
		if start >= 0 {
			out = append(out, [2]int{at[start], at[end-1] + 1})
		}
		start, end = -1, -1
	}
	for i := 0; i+newsSameRun <= len(norm); i++ {
		if _, ok := seen[string(norm[i:i+newsSameRun])]; ok {
			if start < 0 || i > end {
				flush()
				start = i
			}
			end = i + newsSameRun
		}
	}
	flush()
	return out
}

// ---- the facts (§6.2) ----

// NewsFactState is how a fact of the story stands: Found in the text, said
// by the material (InSrc, with its sentence Src), Open (to check) or Bad
// (the material does not say it and no other ground is written: it keeps
// the story from going out).
type NewsFactState struct {
	Found bool   `json:"found"`
	InSrc bool   `json:"in_src"`
	Src   string `json:"src,omitempty"`
	Open  bool   `json:"open"`
	Bad   bool   `json:"bad"`
}

// newsTexts are the pieces of a story's text a fact may be in.
func newsTexts(in *NewsIn) []string {
	out := []string{in.Title, in.Dek}
	for _, b := range in.Body {
		out = append(out, b.X)
		out = append(out, b.Items...)
		out = append(out, b.Head...)
		for _, r := range b.Rows {
			out = append(out, r...)
		}
	}
	return append(out, in.Impact...)
}

// newsSentences cuts the material into its sentences.
func newsSentences(s string) []string {
	var out []string
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || strings.ContainsRune("。！？!?；", r) {
			if r != '\n' {
				b.WriteRune(r)
			}
			if t := strings.TrimSpace(b.String()); t != "" {
				out = append(out, t)
			}
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	if t := strings.TrimSpace(b.String()); t != "" {
		out = append(out, t)
	}
	return out
}

// factText is a text as facts are looked for in it: as normText writes it,
// but the point of a number and its percent sign stay, and gap says where
// something stood between two characters ("8:00-17:00").
type factText struct {
	rs  []rune
	gap []bool
}

func readFact(s string) factText {
	src := []rune(halfWidth(s))
	digit := func(i int) bool { return i >= 0 && i < len(src) && unicode.IsDigit(src[i]) }
	var out factText
	gap := false
	for i, r := range src {
		switch {
		case r == '%' || r == '‰' || r == '.' && digit(i-1) && digit(i+1):
		case r == ',' && digit(i-1) && digit(i+1) && digit(i+2) && digit(i+3) && !digit(i+4):
			// 18,000 is one number
			continue
		case invisible(r):
			continue
		case unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r):
			gap = true
			continue
		}
		out.rs, out.gap = append(out.rs, unicode.ToLower(r)), append(out.gap, gap)
		gap = false
	}
	return out
}

// factNumber: a character of a number, Arabic or Chinese.
func factNumber(r rune) bool {
	return unicode.IsDigit(r) || strings.ContainsRune("零〇一二两三四五六七八九十百千万亿", r)
}

// says: the text says the fact, and not a longer number it is a piece of:
// "5%" is not in "2025 年", nor "1.5 万" in "15 万" (review d70f746 B25…-7).
func (t factText) says(f factText) bool {
	n := len(f.rs)
	for i := 0; i+n <= len(t.rs); i++ {
		if !slices.Equal(t.rs[i:i+n], f.rs) {
			continue
		}
		if i > 0 && factNumber(f.rs[0]) && (t.rs[i-1] == '.' || factNumber(t.rs[i-1]) && !t.gap[i]) {
			continue
		}
		if j := i + n; j < len(t.rs) && factNumber(f.rs[n-1]) &&
			(t.rs[j] == '.' || t.rs[j] == '%' || t.rs[j] == '‰' || factNumber(t.rs[j]) && (!t.gap[j] || strings.ContainsRune("万亿", t.rs[j]))) {
			continue
		}
		return true
	}
	return false
}

// newsFactStates says how each fact stands; refs is the material the editor
// pasted (with it, a fact it does not say is red).
func newsFactStates(in *NewsIn, refs string) []NewsFactState {
	texts := newsTexts(in)
	material := refs
	for _, s := range in.Sources {
		material += "\n" + s.Name + "：" + s.Title
	}
	sentences := newsSentences(material)
	normed := make([]factText, len(sentences))
	for i, s := range sentences {
		normed[i] = readFact(s)
	}
	hasRefs := strings.TrimSpace(refs) != ""
	out := make([]NewsFactState, len(in.Facts))
	for i, f := range in.Facts {
		st := &out[i]
		x := strings.TrimSpace(f.X)
		for _, t := range texts {
			if x != "" && strings.Contains(t, x) {
				st.Found = true
				break
			}
		}
		if fx := readFact(x); len(fx.rs) > 0 {
			for j, s := range normed {
				if s.says(fx) {
					st.InSrc, st.Src = true, firstRunes(sentences[j], 160)
					break
				}
			}
		}
		if !st.Found {
			continue
		}
		other := f.OK && f.How == "other" && f.Basis != ""
		st.Bad = hasRefs && !st.InSrc && !other
		st.Open = !st.Bad && !f.OK
	}
	return out
}

// stampFacts writes who checked a fact and when: kept from the save before
// when the fact was checked so already, the editor saving now when it is
// newly checked. The page's own names and times are not taken.
func stampFacts(was, in []NewsFact, by int64, name string) []NewsFact {
	now := time.Now()
	for i := range in {
		f := &in[i]
		if !f.OK {
			f.By, f.ByID, f.At = "", 0, nil
			continue
		}
		j := slices.IndexFunc(was, func(w NewsFact) bool {
			return w.X == f.X && w.OK && w.How == f.How && w.Basis == f.Basis
		})
		if j >= 0 && was[j].At != nil {
			f.By, f.ByID, f.At = was[j].By, was[j].ByID, was[j].At
			continue
		}
		f.By, f.ByID, f.At = name, by, &now
	}
	return in
}

// ---- the marks in the text (§6.2) ----

// NewsMark is a place in the text the check points at. Field is title,
// dek, body or impact; Block the body's block or the impact's line, Item a
// list's line (-1 for a block that is no list). From and To count UTF-16
// units, as the page's text does. Kind: fact (to check, yellow), fact_ok
// (checked, green), nosrc (not in the material, red), similar (too like the
// material, red), style (blue).
type NewsMark struct {
	Field string  `json:"field"`
	Block int     `json:"block"`
	Item  int     `json:"item"`
	From  int     `json:"from"`
	To    int     `json:"to"`
	Kind  string  `json:"kind"`
	Text  string  `json:"text"`
	Fact  int     `json:"fact"`
	Rule  string  `json:"rule,omitempty"`
	Fix   *string `json:"fix,omitempty"`
	Hint  string  `json:"hint,omitempty"`
	Word  int64   `json:"word,omitempty"`
	// Key is what "这处不改" keeps for a style mark
	Key string `json:"key,omitempty"`
}

// newsMarksMax: no more marks than a page draws
const newsMarksMax = 400

// newsPiece is a piece of text where marks are drawn: quotes are their
// speaker's words, and only facts are marked in them.
type newsPiece struct {
	field       string
	block, item int
	text        []rune
	quote       bool
}

func newsPieces(in *NewsIn) []newsPiece {
	out := []newsPiece{{field: "title", item: -1, text: []rune(in.Title)}, {field: "dek", item: -1, text: []rune(in.Dek)}}
	for i, b := range in.Body {
		switch b.T {
		case "p", "h", "quote":
			out = append(out, newsPiece{field: "body", block: i, item: -1, text: []rune(b.X), quote: b.T == "quote"})
		case "ul":
			for j, it := range b.Items {
				out = append(out, newsPiece{field: "body", block: i, item: j, text: []rune(it)})
			}
		}
	}
	for i, s := range in.Impact {
		out = append(out, newsPiece{field: "impact", block: i, item: -1, text: []rune(s)})
	}
	return out
}

// u16 is where the i-th rune of rs is, in UTF-16 units.
func u16(rs []rune, i int) int {
	n := 0
	for _, r := range rs[:i] {
		n += utf16.RuneLen(r)
	}
	return n
}

// newsStyleKey names a style mark the editor lets be: its rule, the few
// characters before it and its words; the same words elsewhere are marked.
func newsStyleKey(m newsstyle.Mark, text []rune) string {
	rule := m.Rule
	if m.Word != 0 {
		rule = fmt.Sprintf("word:%d", m.Word)
	}
	before := text[max(0, m.From-6):m.From]
	words := m.Text
	if runes(words) > 60 {
		// a long sentence by its beginning and its sum: a key too long is not
		// kept, and the sentence was marked again (review d70f746 B25…-9)
		sum := sha256.Sum256([]byte(words))
		words = firstRunes(words, 40) + "#" + hex.EncodeToString(sum[:8])
	}
	return rule + "|" + string(before) + "|" + words
}

// newsMarks are the marks of a story's text, as the page has it.
func newsMarks(in *NewsIn, refs string, facts []NewsFactState, rules newsstyle.Rules) []NewsMark {
	pieces := newsPieces(in)
	var out []NewsMark
	add := func(p newsPiece, from, to int, m NewsMark) {
		if len(out) >= newsMarksMax {
			return
		}
		m.Field, m.Block, m.Item = p.field, p.block, p.item
		m.From, m.To, m.Text = u16(p.text, from), u16(p.text, to), string(p.text[from:to])
		out = append(out, m)
	}
	for _, p := range pieces {
		// the facts, each place they are
		for i, f := range in.Facts {
			x := []rune(strings.TrimSpace(f.X))
			if len(x) == 0 || i >= len(facts) {
				continue
			}
			kind := "fact_ok"
			switch {
			case facts[i].Bad:
				kind = "nosrc"
			case !f.OK:
				kind = "fact"
			}
			for k := 0; k+len(x) <= len(p.text); k++ {
				if string(p.text[k:k+len(x)]) == string(x) {
					add(p, k, k+len(x), NewsMark{Kind: kind, Fact: i})
					k += len(x) - 1
				}
			}
		}
	}
	// too like the material: the text of a story, a brief
	if in.Kind == "report" || in.Kind == "brief" {
		if seen := newsSameSeen(refs); seen != nil {
			for _, p := range pieces {
				if p.field != "body" || p.quote {
					continue
				}
				for _, sp := range newsSameAt(seen, p.text) {
					add(p, sp[0], sp[1], NewsMark{Kind: "similar", Fact: -1})
				}
			}
		}
	}
	// the style rules, but in quotes
	var texts []string
	var which []newsPiece
	for _, p := range pieces {
		if !p.quote {
			texts = append(texts, string(p.text))
			which = append(which, p)
		}
	}
	for i, ms := range newsstyle.Check(texts, rules) {
		for _, m := range ms {
			key := newsStyleKey(m, which[i].text)
			if slices.Contains(in.StyleSkip, key) {
				continue
			}
			add(which[i], m.From, m.To, NewsMark{Kind: "style", Fact: -1, Rule: m.Rule, Fix: m.Fix, Hint: m.Hint, Word: m.Word, Key: key})
		}
	}
	order := map[string]int{"title": 0, "dek": 1, "body": 2, "impact": 3}
	slices.SortStableFunc(out, func(a, b NewsMark) int {
		switch {
		case order[a.Field] != order[b.Field]:
			return order[a.Field] - order[b.Field]
		case a.Block != b.Block:
			return a.Block - b.Block
		case a.Item != b.Item:
			return a.Item - b.Item
		}
		return a.From - b.From
	})
	if out == nil {
		out = []NewsMark{}
	}
	return out
}

// ---- the check the page asks for ----

// NewsCheck is how a story stands as the editor writes it: what keeps it
// from going out (Missing, as newsMissing), how each fact stands, the marks
// in the text, whether a second editor reviews it, and whether the model's
// style check may be asked for.
type NewsCheck struct {
	Missing []string        `json:"missing"`
	Facts   []NewsFactState `json:"facts"`
	Marks   []NewsMark      `json:"marks"`
	Style   int             `json:"style"`
	Review  bool            `json:"review"`
	AIStyle bool            `json:"ai_style"`
}

// CheckNews checks a story as the page has it, saved or not: the marks are
// of its blocks as they are on the page, empty ones too.
func (a *App) CheckNews(ctx context.Context, d NewsDesk, in NewsIn) (*NewsCheck, error) {
	raw := in
	if err := a.cleanNews(ctx, a.DB, &in); err != nil {
		return nil, err
	}
	var sec *NewsSection
	if in.SectionID != 0 {
		s, err := newsSection(ctx, a.DB, in.SectionID)
		if err != nil && err != ErrNotFound {
			return nil, err
		}
		sec = s
	}
	lic, err := newsLicOf(ctx, a.DB, in.LicenseID)
	if err != nil {
		return nil, err
	}
	rules, aiOn, err := a.newsStyleRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &NewsCheck{Missing: newsGoMissing(&in, sec, in.Refs, lic), Review: needsReview(&in, sec), AIStyle: aiOn}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	out.Facts = newsFactStates(&raw, raw.Refs)
	out.Marks = newsMarks(&raw, raw.Refs, out.Facts, rules)
	for _, m := range out.Marks {
		if m.Kind == "style" {
			out.Style++
		}
	}
	return out, nil
}

// ---- the style rules and the word list (§6.3) ----

// newsStyleRules reads the rules turned off and the words in use; ai: the
// model's check may be asked for.
func (a *App) newsStyleRules(ctx context.Context, q Querier) (newsstyle.Rules, bool, error) {
	r := newsstyle.Rules{Off: map[string]bool{}}
	ai := false
	rows, err := q.Query(ctx, `SELECT rule, active FROM news_style_rules`)
	if err != nil {
		return r, false, err
	}
	for rows.Next() {
		var rule string
		var on bool
		if err := rows.Scan(&rule, &on); err != nil {
			rows.Close()
			return r, false, err
		}
		if rule == "ai" {
			ai = on
		} else if !on {
			r.Off[rule] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, false, err
	}
	rows, err = q.Query(ctx, `SELECT id, word, suggest, note FROM news_style_words WHERE active ORDER BY id`)
	if err != nil {
		return r, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var w newsstyle.Word
		if err := rows.Scan(&w.ID, &w.Word, &w.Suggest, &w.Note); err != nil {
			return r, false, err
		}
		r.Words = append(r.Words, w)
	}
	return r, ai, rows.Err()
}

// NewsStyleWord is a word of the list.
type NewsStyleWord struct {
	ID        int64     `json:"id"`
	Word      string    `json:"word"`
	Suggest   string    `json:"suggest"`
	Note      string    `json:"note"`
	Active    bool      `json:"active"`
	By        string    `json:"by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewsStyleRule is a rule of the code, on or off; "ai" is the model's check.
type NewsStyleRule struct {
	Rule   string     `json:"rule"`
	Active bool       `json:"active"`
	Why    string     `json:"why"`
	By     string     `json:"by,omitempty"`
	At     *time.Time `json:"at,omitempty"`
	// Reports: the marks of it editors said were wrong, not looked at yet
	Reports int `json:"reports"`
}

// NewsStyleReport is an editor saying a mark was wrong.
type NewsStyleReport struct {
	ID        int64     `json:"id"`
	Rule      string    `json:"rule"`
	WordID    int64     `json:"word_id,omitempty"`
	Word      string    `json:"word,omitempty"`
	Text      string    `json:"text"`
	Context   string    `json:"context"`
	ArticleID int64     `json:"article_id,omitempty"`
	Title     string    `json:"title,omitempty"`
	By        string    `json:"by"`
	CreatedAt time.Time `json:"created_at"`
}

// NewsStylePage is the page of the rules, the words and the reports.
type NewsStylePage struct {
	Rules   []NewsStyleRule   `json:"rules"`
	Words   []NewsStyleWord   `json:"words"`
	Reports []NewsStyleReport `json:"reports"`
}

var errNewsStyleAdmin = Err(403, "NEWS_STYLE_ADMIN", "only the platform's administrators keep the style rules")

// NewsStyle reads the rules, the words and the reports not looked at.
func (a *App) NewsStyle(ctx context.Context, d NewsDesk) (*NewsStylePage, error) {
	out := &NewsStylePage{Rules: []NewsStyleRule{}, Words: []NewsStyleWord{}, Reports: []NewsStyleReport{}}
	set := map[string]NewsStyleRule{}
	rows, err := a.DB.Query(ctx, `SELECT r.rule, r.active, r.why, `+newsPersonSQL+`, r.updated_at
		FROM news_style_rules r LEFT JOIN users u ON u.id = r.by_user`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x NewsStyleRule
		var at time.Time
		if err := rows.Scan(&x.Rule, &x.Active, &x.Why, &x.By, &at); err != nil {
			rows.Close()
			return nil, err
		}
		x.At = &at
		set[x.Rule] = x
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	crows, err := a.DB.Query(ctx, `SELECT rule, count(*) FROM news_style_reports WHERE done_at IS NULL GROUP BY rule`)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var k string
		var n int
		if err := crows.Scan(&k, &n); err != nil {
			crows.Close()
			return nil, err
		}
		counts[k] = n
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}
	for _, code := range append(slices.Clone(newsstyle.Codes), "ai") {
		x, ok := set[code]
		if !ok {
			x = NewsStyleRule{Rule: code, Active: code != "ai"}
		}
		x.Reports = counts[code]
		out.Rules = append(out.Rules, x)
	}
	wrows, err := a.DB.Query(ctx, `SELECT w.id, w.word, w.suggest, w.note, w.active, `+newsPersonSQL+`, w.updated_at
		FROM news_style_words w LEFT JOIN users u ON u.id = w.by_user ORDER BY w.word`)
	if err != nil {
		return nil, err
	}
	for wrows.Next() {
		var w NewsStyleWord
		if err := wrows.Scan(&w.ID, &w.Word, &w.Suggest, &w.Note, &w.Active, &w.By, &w.UpdatedAt); err != nil {
			wrows.Close()
			return nil, err
		}
		out.Words = append(out.Words, w)
	}
	wrows.Close()
	if err := wrows.Err(); err != nil {
		return nil, err
	}
	rrows, err := a.DB.Query(ctx, `SELECT r.id, r.rule, coalesce(r.word_id, 0), coalesce(w.word, ''), r.text, r.context,
			coalesce(r.article_id, 0), coalesce(n.title, ''), `+newsPersonSQL+`, r.created_at
		FROM news_style_reports r LEFT JOIN news_style_words w ON w.id = r.word_id LEFT JOIN news_articles n ON n.id = r.article_id
			LEFT JOIN users u ON u.id = r.by_user
		WHERE r.done_at IS NULL ORDER BY r.created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var x NewsStyleReport
		if err := rrows.Scan(&x.ID, &x.Rule, &x.WordID, &x.Word, &x.Text, &x.Context, &x.ArticleID, &x.Title, &x.By, &x.CreatedAt); err != nil {
			return nil, err
		}
		out.Reports = append(out.Reports, x)
	}
	return out, rrows.Err()
}

// NewsStyleWordIn is a word as the administrator writes it.
type NewsStyleWordIn struct {
	Word    string `json:"word"`
	Suggest string `json:"suggest"`
	Note    string `json:"note"`
	Active  *bool  `json:"active"`
}

// SaveNewsStyleWord adds a word to the list, or changes one (id).
func (a *App) SaveNewsStyleWord(ctx context.Context, d NewsDesk, id int64, in NewsStyleWordIn) (int64, error) {
	if !d.Admin {
		return 0, errNewsStyleAdmin
	}
	in.Word, in.Suggest, in.Note = oneLine(in.Word), oneLine(in.Suggest), oneLine(in.Note)
	switch {
	case in.Word == "" || runes(in.Word) > 30:
		return 0, ErrValidation("a word is 1 to 30 characters")
	case runes(in.Suggest) > 60 || runes(in.Note) > 120:
		return 0, ErrValidation("how to write it is at most 60 characters, why at most 120")
	case in.Word == in.Suggest:
		return 0, ErrValidation("the word is written as it is already")
	}
	active := in.Active == nil || *in.Active
	if id == 0 {
		err := a.DB.QueryRow(ctx, `INSERT INTO news_style_words (word, suggest, note, active, by_user) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (word) DO NOTHING RETURNING id`, in.Word, in.Suggest, in.Note, active, d.UserID).Scan(&id)
		if isNoRows(err) {
			return 0, ErrValidation("the word is on the list already")
		}
		return id, err
	}
	tag, err := a.DB.Exec(ctx, `UPDATE news_style_words SET word=$2, suggest=$3, note=$4, active=$5, by_user=$6, updated_at=now() WHERE id=$1`,
		id, in.Word, in.Suggest, in.Note, active, d.UserID)
	if isUnique(err, "") {
		return 0, ErrValidation("the word is on the list already")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return id, err
}

// DeleteNewsStyleWord takes a word off the list.
func (a *App) DeleteNewsStyleWord(ctx context.Context, d NewsDesk, id int64) error {
	if !d.Admin {
		return errNewsStyleAdmin
	}
	_, err := a.DB.Exec(ctx, `DELETE FROM news_style_words WHERE id=$1`, id)
	return err
}

// NewsStyleRuleIn turns a rule on or off, and says why.
type NewsStyleRuleIn struct {
	Active bool   `json:"active"`
	Why    string `json:"why"`
}

// SetNewsStyleRule turns a rule of the code (or "ai", the model's check) on
// or off; the reports of it are looked at.
func (a *App) SetNewsStyleRule(ctx context.Context, d NewsDesk, rule string, in NewsStyleRuleIn) error {
	if !d.Admin {
		return errNewsStyleAdmin
	}
	if !slices.Contains(newsstyle.Codes, rule) && rule != "ai" {
		return ErrValidation("unknown rule")
	}
	if in.Why = oneLine(in.Why); runes(in.Why) > 200 {
		return ErrValidation("why is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO news_style_rules (rule, active, why, by_user) VALUES ($1,$2,$3,$4)
			ON CONFLICT (rule) DO UPDATE SET active=$2, why=$3, by_user=$4, updated_at=now()`, rule, in.Active, in.Why, d.UserID); err != nil {
			return err
		}
		if in.Active {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE news_style_reports SET done_at=now() WHERE rule=$1 AND done_at IS NULL`, rule)
		return err
	})
}

// NewsStyleReportIn is a mark an editor says is wrong.
type NewsStyleReportIn struct {
	Rule      string `json:"rule"`
	WordID    int64  `json:"word_id"`
	Text      string `json:"text"`
	Context   string `json:"context"`
	ArticleID int64  `json:"article_id"`
}

// ReportNewsStyle sends a mark to the administrators: "这条规则不对？".
func (a *App) ReportNewsStyle(ctx context.Context, d NewsDesk, in NewsStyleReportIn) (int64, error) {
	if in.WordID != 0 {
		in.Rule = "word"
	}
	in.Text, in.Context = firstRunes(oneLine(in.Text), 200), firstRunes(oneLine(in.Context), 300)
	if !slices.Contains(newsstyle.Codes, in.Rule) && in.Rule != "word" && in.Rule != "ai" {
		return 0, ErrValidation("unknown rule")
	}
	if in.Text == "" {
		return 0, ErrValidation("say which words")
	}
	var id int64
	err := a.DB.QueryRow(ctx, `INSERT INTO news_style_reports (rule, word_id, text, context, article_id, by_user)
		VALUES ($1, nullif($2,0), $3, $4, (SELECT id FROM news_articles WHERE id = $5), $6) RETURNING id`,
		in.Rule, in.WordID, in.Text, in.Context, in.ArticleID, d.UserID).Scan(&id)
	if isForeignKey(err) {
		return 0, ErrValidation("no such word")
	}
	return id, err
}

// DoneNewsStyleReport says a report was looked at.
func (a *App) DoneNewsStyleReport(ctx context.Context, d NewsDesk, id int64) error {
	if !d.Admin {
		return errNewsStyleAdmin
	}
	_, err := a.DB.Exec(ctx, `UPDATE news_style_reports SET done_at=now() WHERE id=$1 AND done_at IS NULL`, id)
	return err
}

// newsMissingOf is what a saved story lacks to go out, for the desk's list.
func (a *App) newsMissingOf(ctx context.Context, id int64) ([]string, error) {
	return a.newsMissingOfTx(ctx, a.DB, id)
}

// newsMissingOfTx is newsMissingOf in the caller's transaction q.
func (a *App) newsMissingOfTx(ctx context.Context, q Querier, id int64) ([]string, error) {
	n, err := loadNews(ctx, q, id, false)
	if err != nil {
		return nil, err
	}
	sec, err := newsSection(ctx, q, n.SectionID)
	if err != nil && err != ErrNotFound {
		return nil, err
	}
	var refs string
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT text FROM news_refs WHERE article_id=$1), '')`, id).Scan(&refs); err != nil {
		return nil, err
	}
	lic, err := newsLicOf(ctx, q, n.LicenseID)
	if err != nil {
		return nil, err
	}
	in := n.in()
	return newsGoMissing(&in, sec, refs, lic), nil
}

// newsPersonSQL is how the desk names a user u: their byline, or the name
// they go by.
const newsPersonSQL = `coalesce(nullif((SELECT e.name FROM news_editors e WHERE e.user_id = u.id), ''), u.display_name, '')`

// newsPersonName names a user as the desk does. In a transaction q is it:
// asking the pool for a second connection while holding one, as many saves
// at once as it has connections waited for each other (review d70f746
// B25…-18).
func (a *App) newsPersonName(ctx context.Context, q Querier, id int64) string {
	var name string
	_ = q.QueryRow(ctx, `SELECT `+newsPersonSQL+` FROM users u WHERE u.id = $1`, id).Scan(&name)
	return name
}
