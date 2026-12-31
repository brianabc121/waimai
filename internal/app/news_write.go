package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 写稿 (docs/NEWS_DESIGN.md §6.2, §6.3): the desk's list, the editor's page,
// and the way a news goes: a draft is published at once, at a time, or
// after a second editor looked at it (Q6); a published news is changed with
// its versions kept and its corrections shown (§4.3 rule 7), and taken down
// with a reason (410). The first batch writes reports and briefs; licensed
// copies and links come with the second.

const (
	newsTitleMax   = 40
	newsDekMax     = 80
	newsBlocksMax  = 80
	newsImpactMin  = 2
	newsImpactMax  = 5
	newsSourcesMax = 10
	newsRefsMax    = 30000
	// newsSameRun is how many characters in a row, the same as what the
	// editor pasted, make a sentence "too like its source" (§4.5)
	newsSameRun = 20
	// newsCommentDays: the comments close a week after the news goes out (Q8)
	newsCommentDays = 7
)

var (
	// newsKinds: a report, a brief, a licensed copy, a link (§4.1)
	newsKinds        = []string{"report", "brief", "repost", "link"}
	newsSensitive    = []string{"case", "casualty", "politics", "minor"}
	newsCreditKinds  = []string{"own", "licensed", "public", "stock", "title"}
	newsSourceUsesIn = []string{"ref", "quote", "image"}
	newsWeights      = []string{"normal", "important", "top"}
	newsCommentModes = []string{"open", "review", "off"}
	// newsBodyRunes are the lengths of the text by kind (§4.1); a link has none
	newsBodyRunes = map[string][2]int{"report": {150, 5000}, "brief": {30, 300}, "repost": {30, 20000}}
	// newsFactsMax are the facts of an AI draft the editor checks (§4.5)
	newsFactsMax = 40
)

// NewsBlock is a piece of the text: a paragraph (p), a heading (h), a list
// (ul), a quote (quote), a picture (img), a store (store, a brand's card), a
// table (table: Head and Rows, X its caption) or bars (bars: Rows of a name
// and a share in per cent, X their caption). The platform's monthly data
// writes tables and bars (docs/GEO_DESIGN.md §7).
type NewsBlock struct {
	T      string     `json:"t"`
	X      string     `json:"x,omitempty"`
	By     string     `json:"by,omitempty"`
	Items  []string   `json:"items,omitempty"`
	Head   []string   `json:"head,omitempty"`
	Rows   [][]string `json:"rows,omitempty"`
	URL    string     `json:"url,omitempty"`
	W      int        `json:"w,omitempty"`
	H      int        `json:"h,omitempty"`
	Credit string     `json:"credit,omitempty"`
	ID     int64      `json:"id,omitempty"`
	// Store is the store's card, filled in when the news is read
	Store *CardView `json:"store,omitempty"`
}

// NewsCover is the cover: 1200×675 and a small one 480 wide (§4.4).
type NewsCover struct {
	URL        string `json:"url"`
	W          int    `json:"w"`
	H          int    `json:"h"`
	Small      string `json:"small,omitempty"`
	CreditKind string `json:"credit_kind"`
	Credit     string `json:"credit,omitempty"`
}

// NewsSourceRef is a source a news names at its end.
type NewsSourceRef struct {
	SourceID int64  `json:"source_id,omitempty"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Title    string `json:"title,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Use      string `json:"use"` // ref, quote, image
}

// NewsFact is a number, a date, a name of an AI draft: the editor checks
// each before the news goes out (§4.5).
type NewsFact struct {
	X  string `json:"x"`
	OK bool   `json:"ok"`
	// How it was checked (docs/NEWS_DESK_DESIGN.md §6.2): ok (as the source
	// says), fixed (written again as the source says), other (on another
	// ground, Basis); By and At are stamped by the server when it is ticked
	How   string     `json:"how,omitempty"`
	Basis string     `json:"basis,omitempty"`
	By    string     `json:"by,omitempty"`
	ByID  int64      `json:"by_id,omitempty"`
	At    *time.Time `json:"at,omitempty"`
}

// NewsIn is a news as the editor writes it.
type NewsIn struct {
	Kind        string      `json:"kind"`
	Lang        string      `json:"lang"`
	Title       string      `json:"title"`
	Dek         string      `json:"dek"`
	Body        []NewsBlock `json:"body"`
	Impact      []string    `json:"impact"`
	Cover       *NewsCover  `json:"cover"`
	SectionID   int64       `json:"section_id"`
	Scope       string      `json:"scope"`
	Country     string      `json:"country"`
	PlazaID     int64       `json:"plaza_id"`
	Weight      string      `json:"weight"`
	PinnedUntil *time.Time  `json:"pinned_until"`
	Sensitive   []string    `json:"sensitive"`
	CommentMode string      `json:"comment_mode"`
	// CommentDays: the comments close that many days after it goes out; 0 never
	CommentDays *int            `json:"comment_days"`
	Push        bool            `json:"push"`
	UsedAI      bool            `json:"used_ai"`
	Sources     []NewsSourceRef `json:"sources"`
	Checks      map[string]bool `json:"checks"`
	// Refs is what the editor pasted for themselves: never shown (§6.3)
	Refs      string     `json:"refs"`
	PublishAt *time.Time `json:"publish_at"`
	// a published news changed: Correction goes at its end, Note says what changed
	Correction string `json:"correction"`
	Note       string `json:"note"`
	// TopicID puts it in a topic (§6.6)
	TopicID int64 `json:"topic_id"`
	// LicenseID: a licensed copy's licence (§4.1)
	LicenseID int64 `json:"license_id"`
	// LinkURL: a link's original (§4.1)
	LinkURL string     `json:"link_url"`
	Facts   []NewsFact `json:"facts"`
	// Rev is the save the page read (docs/NEWS_DESK_DESIGN.md §13.1): an
	// older one is refused, not written over another's; 0 does not ask
	Rev int `json:"rev"`
	// ExpiresAt: a brief holds until then (docs/NEWS_DESK_DESIGN.md §12.3)
	ExpiresAt *time.Time `json:"expires_at"`
	// StyleSkip are the style marks the editor let be (§6.3)
	StyleSkip []string `json:"style_skip"`
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// textRunes is how long the text is: what readers read, the pictures and stores aside.
func newsTextRunes(blocks []NewsBlock) int {
	n := 0
	for _, b := range blocks {
		n += runes(b.X)
		for _, it := range b.Items {
			n += runes(it)
		}
		for _, it := range b.Head {
			n += runes(it)
		}
		for _, r := range b.Rows {
			for _, it := range r {
				n += runes(it)
			}
		}
	}
	return n
}

// newsPlain is the text as one string, for the search engines' description
// and the likeness check; quotes are left out when own is set.
func newsPlain(blocks []NewsBlock, own bool) string {
	var b strings.Builder
	for _, x := range blocks {
		if own && x.T == "quote" {
			continue
		}
		if x.X != "" {
			b.WriteString(x.X)
			b.WriteString("\n")
		}
		for _, it := range x.Items {
			b.WriteString(it)
			b.WriteString("\n")
		}
		for _, r := range x.Rows {
			b.WriteString(strings.Join(r, " "))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// clean checks what a draft may hold at all; ready checks it may go out.
func (a *App) cleanNews(ctx context.Context, q Querier, in *NewsIn) error {
	in.Title, in.Dek = oneLine(in.Title), oneLine(in.Dek)
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.Note, in.Correction = strings.TrimSpace(in.Note), strings.TrimSpace(in.Correction)
	if in.Kind == "" {
		in.Kind = "report"
	}
	if in.Lang == "" {
		in.Lang = "zh"
	}
	if in.Weight == "" {
		in.Weight = "normal"
	}
	if in.Scope == "" {
		in.Scope = "country"
	}
	switch {
	case !slices.Contains(newsKinds, in.Kind):
		return ErrValidation("a news is a report, a brief, a licensed copy or a link")
	case len(in.Facts) > newsFactsMax:
		return ErrValidation(fmt.Sprintf("at most %d facts to check", newsFactsMax))
	case len(in.StyleSkip) > 200:
		return ErrValidation("at most 200 places let be")
	case in.ExpiresAt != nil && in.Kind != "brief":
		return ErrValidation("only a brief holds until a time")
	case !IsLang(in.Lang):
		return ErrValidation("unknown language")
	case runes(in.Title) > 60 || runes(in.Dek) > 120:
		return ErrValidation("the title or the lead is too long")
	case len(in.Body) > newsBlocksMax:
		return ErrValidation(fmt.Sprintf("a news has at most %d blocks", newsBlocksMax))
	case len(in.Impact) > newsImpactMax:
		return ErrValidation(fmt.Sprintf("“what it means for you” has at most %d lines", newsImpactMax))
	case len(in.Sources) > newsSourcesMax:
		return ErrValidation(fmt.Sprintf("a news names at most %d sources", newsSourcesMax))
	case !slices.Contains(newsWeights, in.Weight):
		return ErrValidation("unknown weight")
	case in.CommentMode != "" && !slices.Contains(newsCommentModes, in.CommentMode):
		return ErrValidation("the comments are open, reviewed or off")
	case in.CommentDays != nil && (*in.CommentDays < 0 || *in.CommentDays > 365):
		return ErrValidation("the comments close after 0 to 365 days")
	case runes(in.Refs) > newsRefsMax:
		return ErrValidation(fmt.Sprintf("the notes are at most %d characters", newsRefsMax))
	case runes(in.Correction) > 300 || runes(in.Note) > 300:
		return ErrValidation("the correction is at most 300 characters")
	case in.Scope != "global" && in.Scope != "country" && in.Scope != "city":
		return ErrValidation("a news is of everywhere, a country or a city")
	}
	sens := []string{}
	for _, s := range in.Sensitive {
		if !slices.Contains(newsSensitive, s) {
			return ErrValidation("unknown sensitive mark")
		}
		if !slices.Contains(sens, s) {
			sens = append(sens, s)
		}
	}
	in.Sensitive = sens
	// the facts to check (§6.2)
	facts := []NewsFact{}
	for _, f := range in.Facts {
		if f.X = firstRunes(oneLine(f.X), 80); f.X == "" || slices.ContainsFunc(facts, func(x NewsFact) bool { return x.X == f.X }) {
			continue
		}
		f.Basis = oneLine(f.Basis)
		switch {
		case !slices.Contains([]string{"", "ok", "fixed", "other"}, f.How):
			return ErrValidation("a fact is checked as the source says, written again, or on another ground")
		case runes(f.Basis) > 200:
			return ErrValidation("the ground of a fact is at most 200 characters")
		case f.OK && f.How == "other" && f.Basis == "":
			return ErrValidation("say on what ground the fact holds")
		}
		if !f.OK {
			f.How, f.Basis = "", ""
		} else if f.How == "" {
			f.How = "ok"
		}
		facts = append(facts, f)
	}
	in.Facts = facts
	skip := []string{}
	for _, k := range in.StyleSkip {
		// as newsStyleKey writes it: the words marked may begin or end with a
		// space (", "), and without it the mark was back (review d70f746 B25…-9)
		if strings.TrimSpace(k) != "" && runes(k) <= 200 && !slices.Contains(skip, k) {
			skip = append(skip, k)
		}
	}
	in.StyleSkip = skip
	// what it means for you
	impact := []string{}
	for _, s := range in.Impact {
		if s = oneLine(s); s != "" {
			if runes(s) > 120 {
				return ErrValidation("a line of “what it means for you” is at most 120 characters")
			}
			impact = append(impact, s)
		}
	}
	in.Impact = impact
	// the blocks
	body := []NewsBlock{}
	for _, b := range in.Body {
		b.Store = nil
		b.X, b.By, b.Credit = strings.TrimSpace(b.X), oneLine(b.By), oneLine(b.Credit)
		switch b.T {
		case "p":
			if b.X == "" {
				continue
			}
			if runes(b.X) > 2000 {
				return ErrValidation("a paragraph is at most 2000 characters")
			}
			b.X = strings.Join(strings.Fields(b.X), " ")
			b = NewsBlock{T: "p", X: b.X}
		case "h":
			if b.X = oneLine(b.X); b.X == "" {
				continue
			}
			if runes(b.X) > 40 {
				return ErrValidation("a heading is at most 40 characters")
			}
			b = NewsBlock{T: "h", X: b.X}
		case "ul":
			items := []string{}
			for _, it := range b.Items {
				if it = oneLine(it); it != "" {
					if runes(it) > 300 {
						return ErrValidation("a line of a list is at most 300 characters")
					}
					items = append(items, it)
				}
			}
			if len(items) == 0 {
				continue
			}
			if len(items) > 20 {
				return ErrValidation("a list has at most 20 lines")
			}
			b = NewsBlock{T: "ul", Items: items}
		case "quote":
			if b.X = oneLine(b.X); b.X == "" {
				continue
			}
			if runes(b.X) > 500 || runes(b.By) > 60 {
				return ErrValidation("a quote is at most 500 characters, who said it at most 60")
			}
			b = NewsBlock{T: "quote", X: b.X, By: b.By}
		case "img":
			ok, err := a.newsImageKnown(ctx, q, b.URL)
			if err != nil {
				return err
			}
			if !ok {
				return ErrValidation("a picture of the text is not one uploaded here")
			}
			if runes(b.Credit) > 60 || runes(b.X) > 120 {
				return ErrValidation("a picture's source is at most 60 characters, its caption at most 120")
			}
			b = NewsBlock{T: "img", URL: b.URL, W: max(b.W, 0), H: max(b.H, 0), Credit: b.Credit, X: oneLine(b.X)}
		case "table", "bars":
			nb, keep, err := cleanNewsTable(b)
			if err != nil {
				return err
			}
			if !keep {
				continue
			}
			b = nb
		case "store":
			ok, err := a.cardSendable(ctx, q, cardScope{Sender: "platform", AnyStore: true}, CardRef{K: "store", ID: b.ID})
			if err != nil {
				return err
			}
			if !ok {
				return Err(http.StatusUnprocessableEntity, "STORE_OFF", "this store cannot be shown")
			}
			b = NewsBlock{T: "store", ID: b.ID}
		default:
			return ErrValidation("unknown block")
		}
		body = append(body, b)
	}
	in.Body = body
	// the cover
	if c := in.Cover; c != nil {
		if c.URL == "" {
			in.Cover = nil
		} else {
			for _, u := range []string{c.URL, c.Small} {
				if u == "" {
					continue
				}
				ok, err := a.newsImageKnown(ctx, q, u)
				if err != nil {
					return err
				}
				if !ok {
					return ErrValidation("the cover is not one uploaded here")
				}
			}
			c.Credit = oneLine(c.Credit)
			if c.CreditKind != "" && !slices.Contains(newsCreditKinds, c.CreditKind) {
				return ErrValidation("unknown source of the cover")
			}
			if runes(c.Credit) > 60 {
				return ErrValidation("the cover's source is at most 60 characters")
			}
			c.W, c.H = max(c.W, 0), max(c.H, 0)
		}
	}
	// the sources
	ids := []int64{}
	for _, s := range in.Sources {
		if s.SourceID != 0 {
			ids = append(ids, s.SourceID)
		}
	}
	known, err := newsSourceMap(ctx, q, ids)
	if err != nil {
		return err
	}
	srcs := []NewsSourceRef{}
	for _, s := range in.Sources {
		s.Name, s.Title = oneLine(s.Name), oneLine(s.Title)
		u, ok := cleanWebURL(s.URL)
		if !ok {
			return ErrValidation("a source's address is not an address of the web")
		}
		s.URL = u
		if s.SourceID != 0 {
			k, ok := known[s.SourceID]
			if !ok {
				return ErrValidation("no such source")
			}
			if s.Name == "" {
				s.Name = k.Name
			}
			if s.Lang == "" {
				s.Lang = k.Lang
			}
		}
		if s.Use == "" {
			s.Use = "ref"
		}
		switch {
		case s.Name == "" && s.URL == "":
			continue
		case s.Name == "" || runes(s.Name) > 60 || runes(s.Title) > 200 || len(s.Lang) > 8:
			return ErrValidation("a source has a name of 1 to 60 characters and a title of at most 200")
		case !slices.Contains(newsSourceUsesIn, s.Use):
			return ErrValidation("a source was a reference, quoted, or gave a picture")
		}
		srcs = append(srcs, s)
	}
	in.Sources = srcs
	if err := a.cleanNewsKind(ctx, q, in); err != nil {
		return err
	}
	checks := map[string]bool{}
	for k, v := range in.Checks {
		if v && len(k) <= 30 {
			checks[k] = true
		}
	}
	in.Checks = checks
	// where
	switch in.Scope {
	case "global":
		in.Country, in.PlazaID = "", 0
	case "country":
		in.PlazaID = 0
		if in.Country != "" && !countryRe.MatchString(in.Country) {
			return ErrValidation("not a country code")
		}
	case "city":
		// no city picked yet: the country it has is still one (review
		// 5b80f72 B26-16)
		if in.PlazaID == 0 && in.Country != "" && !countryRe.MatchString(in.Country) {
			return ErrValidation("not a country code")
		}
		if in.PlazaID != 0 {
			err := q.QueryRow(ctx, `SELECT country_code FROM plazas WHERE id=$1`, in.PlazaID).Scan(&in.Country)
			if isNoRows(err) {
				return ErrValidation("no such city")
			}
			if err != nil {
				return err
			}
		}
	}
	if in.PinnedUntil != nil && in.PinnedUntil.Before(time.Now()) {
		in.PinnedUntil = nil
	}
	return nil
}

// cleanNewsTable checks a table or bars: a table has 1 to 6 columns and at
// most 30 rows, its rows as wide as its head; bars are at most 12 names,
// each with a whole share from 0 to 100. keep is false when nothing is in it.
func cleanNewsTable(b NewsBlock) (out NewsBlock, keep bool, err error) {
	out = NewsBlock{T: b.T, X: oneLine(b.X)}
	if runes(out.X) > 120 {
		return out, false, ErrValidation("a table's caption is at most 120 characters")
	}
	if b.T == "bars" {
		for _, r := range b.Rows {
			if len(r) != 2 {
				return out, false, ErrValidation("a bar is a name and a share")
			}
			name := oneLine(r[0])
			v, err := strconv.Atoi(strings.TrimSpace(r[1]))
			switch {
			case name == "":
				continue
			case runes(name) > 40:
				return out, false, ErrValidation("a bar's name is at most 40 characters")
			case err != nil || v < 0 || v > 100:
				return out, false, ErrValidation("a bar's share is a whole number from 0 to 100")
			}
			out.Rows = append(out.Rows, []string{name, strconv.Itoa(v)})
		}
		if len(out.Rows) > 12 {
			return out, false, ErrValidation("at most 12 bars")
		}
		return out, len(out.Rows) > 0, nil
	}
	for _, h := range b.Head {
		out.Head = append(out.Head, oneLine(h))
	}
	if len(out.Head) == 0 && len(b.Rows) == 0 {
		return out, false, nil // a table added and left empty
	}
	if len(out.Head) == 0 || len(out.Head) > 6 {
		return out, false, ErrValidation("a table has 1 to 6 columns")
	}
	for _, r := range b.Rows {
		row := make([]string, len(out.Head))
		empty := true
		for i := range row {
			if i < len(r) {
				row[i] = oneLine(r[i])
			}
			if runes(row[i]) > 100 {
				return out, false, ErrValidation("a table's cell is at most 100 characters")
			}
			empty = empty && row[i] == ""
		}
		if !empty {
			out.Rows = append(out.Rows, row)
		}
	}
	if len(out.Rows) > 30 {
		return out, false, ErrValidation("a table has at most 30 rows")
	}
	return out, len(out.Rows) > 0, nil
}

// NewsNotReady says what keeps a news from going out, as keys the page
// words: title, dek, body, impact, sources, cover, cover_credit, img_credit,
// checks, similar, where, section.
func errNewsNotReady(missing []string) *Error {
	e := Err(http.StatusUnprocessableEntity, "NEWS_NOT_READY", "the news is not ready to go out")
	e.Details = map[string]any{"missing": missing}
	return e
}

// newsMissing is what a news lacks to go out (§4.1, §4.4, §4.5, §6.3); lic
// is a licensed copy's licence.
func newsMissing(in *NewsIn, sec *NewsSection, refs string, lic *newsLic) []string {
	var miss []string
	add := func(k string) {
		if !slices.Contains(miss, k) {
			miss = append(miss, k)
		}
	}
	if t := runes(in.Title); t == 0 || t > newsTitleMax {
		add("title")
	}
	if runes(in.Dek) > newsDekMax {
		add("dek")
	}
	if in.Kind == "link" {
		// a link is its title, one sentence and the original's address
		if in.Dek == "" {
			add("dek")
		}
		if in.LinkURL == "" {
			add("link")
		}
	} else if lim := newsBodyRunes[in.Kind]; true {
		if n := newsTextRunes(in.Body); n < lim[0] || n > lim[1] {
			add("body")
		}
	}
	if in.Kind == "report" && (len(in.Impact) < newsImpactMin || len(in.Impact) > newsImpactMax) {
		add("impact")
	}
	if len(in.Sources) == 0 {
		add("sources")
	}
	if in.Kind == "repost" && (lic == nil || !lic.usable(time.Now())) {
		add("license")
	}
	switch {
	case in.Cover == nil && in.Kind == "report":
		add("cover")
	case in.Cover != nil && in.Cover.CreditKind == "":
		add("cover_credit")
	case in.Cover != nil && in.Cover.Credit == "" && !slices.Contains([]string{"own", "title"}, in.Cover.CreditKind):
		add("cover_credit")
	}
	for _, b := range in.Body {
		if b.T == "img" && b.Credit == "" {
			add("img_credit")
		}
	}
	for _, k := range newsChecksOf(in.Kind) {
		if !in.Checks[k] {
			add("checks")
		}
	}
	if in.UsedAI && !in.Checks["ai"] {
		add("checks")
	}
	// the facts (§6.2): each one in the text checked; one the material does
	// not say has another ground written down
	for _, st := range newsFactStates(in, refs) {
		switch {
		case st.Bad:
			add("nosrc")
		case st.Open:
			add("facts")
		}
	}
	// a licensed copy is the original's words: there is nothing to rewrite
	if (in.Kind == "report" || in.Kind == "brief") && len(newsSimilar(refs, in.Body)) > 0 {
		add("similar")
	}
	switch {
	case in.Scope == "country" && in.Country == "", in.Scope == "city" && in.PlazaID == 0:
		add("where")
	}
	if sec == nil || !sec.Active {
		add("section")
	}
	return miss
}

// newsGoMissing is newsMissing for a news not out yet: one that holds until
// a time before it goes out would be out for nobody (review d70f746 B25…-11).
func newsGoMissing(in *NewsIn, sec *NewsSection, refs string, lic *newsLic) []string {
	miss := newsMissing(in, sec, refs, lic)
	out := time.Now()
	if in.PublishAt != nil && in.PublishAt.After(out) {
		out = *in.PublishAt
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(out) {
		miss = append(miss, "expires")
	}
	return miss
}

// newsSimilar finds the words of the text (quotes aside) that are the same
// as what the editor pasted for 20 characters or more (§4.5): they are to be
// put in the editor's own words, or quoted.
func newsSimilar(refs string, body []NewsBlock) []string {
	seen := newsSameSeen(refs)
	if seen == nil {
		return nil
	}
	var out []string
	for _, b := range body {
		if b.T == "quote" {
			continue
		}
		for _, t := range append([]string{b.X}, b.Items...) {
			rs := []rune(t)
			for _, sp := range newsSameAt(seen, rs) {
				if len(out) < 20 {
					out = append(out, string(rs[sp[0]:sp[1]]))
				}
			}
		}
	}
	return out
}

// needsReview says a second editor looks at the news before it goes out
// (§6.3, Q6): a section that asks for it, a safety alert, a sensitive news,
// a news to be pushed.
func needsReview(in *NewsIn, sec *NewsSection) bool {
	return sec != nil && (sec.Review || sec.Alert) || len(in.Sensitive) > 0 || in.Push
}

// ---- the desk's list ----

// NewsDeskRow is a news in the desk's list (§6.2).
type NewsDeskRow struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Title       string `json:"title"`
	SectionID   int64  `json:"section_id"`
	Section     string `json:"section"`
	Alert       bool   `json:"alert"`
	Scope       string `json:"scope"`
	Country     string `json:"country"`
	Plaza       string `json:"plaza,omitempty"`
	Weight      string `json:"weight"`
	Pinned      bool   `json:"pinned"`
	AuthorID    int64  `json:"author_id"`
	Author      string `json:"author"`
	Mine        bool   `json:"mine"`
	byline      string
	PublishAt   *time.Time `json:"publish_at,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	RemovedAt   *time.Time `json:"removed_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Views       int        `json:"views"`
	Likes       int        `json:"likes"`
	Comments    int        `json:"comments"`
	Shares      int        `json:"shares"`
	// Waiting: comments waiting for an editor
	Waiting int `json:"waiting"`
	// Missing: what a draft lacks to go out, as newsMissing says
	// (docs/NEWS_DESK_DESIGN.md §12.1)
	Missing []string `json:"missing,omitempty"`
	// SubmittedAt: since when it waits for review
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Expired     bool       `json:"expired,omitempty"`
	// the third batch (§10, §11): sent to a reviewer how many times, who is
	// writing it now (another), a note @-ed me unread, a 修改稿 (waiting
	// for a reviewer)
	Submits       int    `json:"submits"`
	Editing       string `json:"editing,omitempty"`
	editingBy     int64
	Mentioned     bool `json:"mentioned,omitempty"`
	Pending       bool `json:"pending,omitempty"`
	PendingReview bool `json:"pending_review,omitempty"`
	// Ops: written through the platform's operations API, by this key
	// (docs/OPS_API_DESIGN.md YY74, "来自接口"); OpsPending: its 修改稿 is
	// the key's
	Ops        string `json:"ops,omitempty"`
	OpsPending bool   `json:"ops_pending,omitempty"`
}

// NewsDeskFilter picks the desk's news.
type NewsDeskFilter struct {
	Status    string
	Kind      string
	SectionID int64
	Country   string
	Mine      bool
	// View is a quick pick (§12.1): mine (my drafts), review_me (waiting for
	// me to review), ops_me (written through the operations API for me to
	// look at and publish, docs/OPS_API_DESIGN.md YY74)
	View string
	Q    string
	Page Page
}

// NewsDeskPage is a page of the desk's list, with the counts on its tabs.
type NewsDeskPage struct {
	Items  []NewsDeskRow  `json:"items"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
}

// newsBodyHas: a news n says $7 in its text — what a reader reads in the
// blocks, not the JSON they are kept in, whose names and addresses ("store",
// "img", "http") were in every news with a picture (review d70f746 B25…-20).
const newsBodyHas = `EXISTS (SELECT 1 FROM unnest(ARRAY['$[*].x', '$[*].by', '$[*].credit', '$[*].items[*]', '$[*].head[*]', '$[*].rows[*][*]']::jsonpath[]) AS p(at),
	jsonb_path_query(n.body, p.at) AS v(x) WHERE v.x #>> '{}' ILIKE $7)`

// NewsDeskList lists the news for the desk, the newest change first.
func (a *App) NewsDeskList(ctx context.Context, d NewsDesk, f NewsDeskFilter) (*NewsDeskPage, error) {
	if f.Status != "" && !slices.Contains([]string{"draft", "review", "scheduled", "published", "removed"}, f.Status) {
		return nil, ErrValidation("unknown status")
	}
	limit, offset := f.Page.limitOffset()
	// my drafts; the news waiting for another editor who may review, me
	const mineSQL = `(n.status = 'draft' AND n.author_id = $6)`
	const reviewSQL = `((n.status = 'review' OR n.pending_review AND n.status = 'published') AND n.author_id IS DISTINCT FROM $6 AND (n.pending->>'asked_by')::bigint IS DISTINCT FROM $6 AND $8)`
	opsSQL := strings.ReplaceAll(newsOpsMineSQL, "$1", "$6")
	where := `($1 = '' OR n.status = $1 OR $1 = 'review' AND n.pending_review AND n.status = 'published') AND ($2 = '' OR n.kind = $2) AND ($3::bigint = 0 OR n.section_id = $3)
		AND ($4 = '' OR n.country = $4) AND (NOT $5 OR n.author_id = $6)
		AND ($7 = '' OR n.title ILIKE $7 OR n.dek ILIKE $7 OR ` + newsBodyHas + `)`
	switch f.View {
	case "":
	case "mine":
		where += ` AND ` + mineSQL
	case "review_me":
		where += ` AND ` + reviewSQL
	case "ops_me":
		where += ` AND ` + opsSQL
	default:
		return nil, ErrValidation("unknown view")
	}
	args := []any{f.Status, f.Kind, f.SectionID, strings.ToUpper(f.Country), f.Mine, d.UserID, likeOrEmpty(f.Q), d.lead()}
	out := &NewsDeskPage{Items: []NewsDeskRow{}, Counts: map[string]int{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_articles n WHERE `+where+` AND ($8 OR true)`, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT n.id, n.kind, n.status, n.title, n.section_id, s.name, s.alert, n.scope, n.country, coalesce(p.name, ''),
			n.weight, coalesce(n.pinned_until > now(), false), coalesce(n.author_id, 0), n.publish_at, n.published_at, n.removed_at, n.updated_at,
			n.views, n.likes, n.comments, n.shares,
			(SELECT count(*) FROM news_comments c WHERE c.article_id = n.id AND c.status = 'pending'), n.byline,
			n.submitted_at, n.expires_at, n.submits,
			CASE WHEN n.editing_by <> $6 AND n.editing_at > now() - make_interval(secs => $11) THEN n.editing_by ELSE 0 END,
			EXISTS (SELECT 1 FROM news_note_reads r JOIN news_notes o ON o.id = r.note_id WHERE o.article_id = n.id AND r.user_id = $6 AND r.read_at IS NULL),
			n.pending IS NOT NULL AND n.status = 'published', n.pending_review AND n.status = 'published',
			coalesce((SELECT k.name FROM ops_keys k WHERE k.id = n.ops_key_id), ''), n.status = 'published' AND (n.pending->>'ops_key') IS NOT NULL
		FROM news_articles n JOIN news_sections s ON s.id = n.section_id LEFT JOIN plazas p ON p.id = n.plaza_id
		WHERE `+where+` AND ($8 OR true) ORDER BY n.updated_at DESC, n.id DESC LIMIT $9 OFFSET $10`, append(args, limit, offset, newsLockFor.Seconds())...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsDeskRow, error) {
		var x NewsDeskRow
		return x, r.Scan(&x.ID, &x.Kind, &x.Status, &x.Title, &x.SectionID, &x.Section, &x.Alert, &x.Scope, &x.Country, &x.Plaza,
			&x.Weight, &x.Pinned, &x.AuthorID, &x.PublishAt, &x.PublishedAt, &x.RemovedAt, &x.UpdatedAt,
			&x.Views, &x.Likes, &x.Comments, &x.Shares, &x.Waiting, &x.byline, &x.SubmittedAt, &x.ExpiresAt, &x.Submits, &x.editingBy,
			&x.Mentioned, &x.Pending, &x.PendingReview, &x.Ops, &x.OpsPending)
	})
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, x := range list {
		ids = append(ids, x.AuthorID)
	}
	by, err := newsBylines(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		x := &list[i]
		x.Author = firstOf(x.byline, by[x.AuthorID].Name)
		x.Mine = x.AuthorID == d.UserID
		x.Expired = x.ExpiresAt != nil && x.ExpiresAt.Before(time.Now())
		if x.Status != "review" && !x.PendingReview {
			x.SubmittedAt = nil
		}
		if x.editingBy != 0 {
			x.Editing = a.newsPersonName(ctx, a.DB, x.editingBy)
		}
		if x.Status == "draft" {
			if x.Missing, err = a.newsMissingOf(ctx, x.ID); err != nil {
				return nil, err
			}
		}
	}
	out.Items = list
	var mine, review, ops int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE n.status = 'draft' AND n.author_id = $1),
			count(*) FILTER (WHERE (n.status = 'review' OR n.pending_review AND n.status = 'published') AND n.author_id IS DISTINCT FROM $1 AND (n.pending->>'asked_by')::bigint IS DISTINCT FROM $1 AND $2),
			count(*) FILTER (WHERE `+newsOpsMineSQL+`)
		FROM news_articles n`, d.UserID, d.lead()).Scan(&mine, &review, &ops); err != nil {
		return nil, err
	}
	out.Counts["mine"], out.Counts["review_me"], out.Counts["ops_me"] = mine, review, ops
	// the review tab holds the published news whose change waits for a
	// reviewer too: they are in both lists, and counted in both (review
	// d70f746 B25…-21)
	crows, err := a.DB.Query(ctx, `SELECT s, count(*) FROM (SELECT status AS s FROM news_articles
		UNION ALL SELECT 'review' FROM news_articles WHERE pending_review AND status = 'published') x GROUP BY s`)
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var s string
		var n int
		if err := crows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out.Counts[s] = n
	}
	return out, crows.Err()
}

// NewsByline is who signs a news (§7.6).
type NewsByline struct {
	UserID int64  `json:"-"`
	Name   string `json:"name"`
	Slug   string `json:"slug,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Bio    string `json:"bio,omitempty"`
}

// newsBylines reads the bylines of users: an administrator without one
// signs as the desk (newsDeskName).
func newsBylines(ctx context.Context, q Querier, ids []int64) (map[int64]NewsByline, error) {
	out := map[int64]NewsByline{0: {Name: newsDeskName}}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT user_id, name, slug, avatar, bio FROM news_editors WHERE user_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b NewsByline
		if err := rows.Scan(&b.UserID, &b.Name, &b.Slug, &b.Avatar, &b.Bio); err != nil {
			return nil, err
		}
		out[b.UserID] = b
	}
	for _, id := range ids {
		if _, ok := out[id]; !ok {
			out[id] = NewsByline{UserID: id, Name: newsDeskName}
		}
	}
	return out, rows.Err()
}

// ---- one news, as the desk has it ----

// newsRow is a news as it is kept.
type newsRow struct {
	ID            int64           `json:"id"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	Lang          string          `json:"lang"`
	Title         string          `json:"title"`
	Dek           string          `json:"dek"`
	Body          []NewsBlock     `json:"body"`
	Impact        []string        `json:"impact"`
	Cover         *NewsCover      `json:"cover"`
	SectionID     int64           `json:"section_id"`
	Scope         string          `json:"scope"`
	Country       string          `json:"country"`
	PlazaID       int64           `json:"plaza_id"`
	Weight        string          `json:"weight"`
	PinnedUntil   *time.Time      `json:"pinned_until"`
	Sensitive     []string        `json:"sensitive"`
	Unconfirmed   bool            `json:"unconfirmed"`
	CommentMode   string          `json:"comment_mode"`
	CommentDays   int             `json:"comment_days"`
	CommentsUntil *time.Time      `json:"comments_until"`
	Push          bool            `json:"push"`
	UsedAI        bool            `json:"used_ai"`
	Sources       []NewsSourceRef `json:"sources"`
	Checks        map[string]bool `json:"checks"`
	AuthorID      int64           `json:"author_id"`
	ReviewerID    int64           `json:"reviewer_id"`
	SubmittedAt   *time.Time      `json:"submitted_at"`
	PublishAt     *time.Time      `json:"publish_at"`
	PublishedAt   *time.Time      `json:"published_at"`
	ModifiedAt    *time.Time      `json:"modified_at"`
	RemovedAt     *time.Time      `json:"removed_at"`
	RemovedReason string          `json:"removed_reason"`
	ReviewNote    string          `json:"review_note"`
	Likes         int             `json:"likes"`
	Comments      int             `json:"comments"`
	Saves         int             `json:"saves"`
	Shares        int             `json:"shares"`
	Views         int             `json:"views"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	TopicID       int64           `json:"topic_id"`
	LicenseID     int64           `json:"license_id"`
	LeadID        int64           `json:"lead_id"`
	LinkURL       string          `json:"link_url"`
	Facts         []NewsFact      `json:"facts"`
	// Byline signs it instead of its author: 河马数据 (docs/GEO_DESIGN.md §7)
	Byline string `json:"byline,omitempty"`
	// Rev counts the saves (docs/NEWS_DESK_DESIGN.md §13.1)
	Rev int `json:"rev"`
	// ExpiresAt: a brief holds until then
	ExpiresAt *time.Time `json:"expires_at"`
	StyleSkip []string   `json:"style_skip"`
	// the third batch (docs/NEWS_DESK_DESIGN.md §10, §11): who is writing
	// it now, its 修改稿 and whether that waits for a reviewer, how many
	// times it was sent to one
	EditingBy     int64        `json:"-"`
	EditingAt     *time.Time   `json:"-"`
	Pending       *NewsPending `json:"pending,omitempty"`
	PendingByID   int64        `json:"-"`
	PendingAt     *time.Time   `json:"pending_at,omitempty"`
	PendingReview bool         `json:"pending_review"`
	Submits       int          `json:"submits"`
}

const newsCols = `n.id, n.kind, n.status, n.lang, n.title, n.dek, n.body, n.impact, n.cover, n.section_id, n.scope, n.country, coalesce(n.plaza_id, 0),
	n.weight, n.pinned_until, n.sensitive, n.unconfirmed, n.comment_mode, n.comment_days, n.comments_until, n.push, n.used_ai, n.sources, n.checks,
	coalesce(n.author_id, 0), coalesce(n.reviewer_id, 0), n.submitted_at, n.publish_at, n.published_at, n.modified_at, n.removed_at, n.removed_reason,
	n.review_note, n.likes, n.comments, n.saves, n.shares, n.views, n.created_at, n.updated_at,
	coalesce(n.topic_id, 0), coalesce(n.license_id, 0), coalesce(n.lead_id, 0), n.link_url, n.facts, n.byline, n.rev,
	n.expires_at, n.style_skip, coalesce(n.editing_by, 0), n.editing_at, n.pending, coalesce(n.pending_by, 0), n.pending_at, n.pending_review, n.submits`

func scanNews(r pgx.Row) (*newsRow, error) {
	n := &newsRow{}
	var body, impact, cover, sources, checks, facts, skip, pending []byte
	err := r.Scan(&n.ID, &n.Kind, &n.Status, &n.Lang, &n.Title, &n.Dek, &body, &impact, &cover, &n.SectionID, &n.Scope, &n.Country, &n.PlazaID,
		&n.Weight, &n.PinnedUntil, &n.Sensitive, &n.Unconfirmed, &n.CommentMode, &n.CommentDays, &n.CommentsUntil, &n.Push, &n.UsedAI, &sources, &checks,
		&n.AuthorID, &n.ReviewerID, &n.SubmittedAt, &n.PublishAt, &n.PublishedAt, &n.ModifiedAt, &n.RemovedAt, &n.RemovedReason,
		&n.ReviewNote, &n.Likes, &n.Comments, &n.Saves, &n.Shares, &n.Views, &n.CreatedAt, &n.UpdatedAt,
		&n.TopicID, &n.LicenseID, &n.LeadID, &n.LinkURL, &facts, &n.Byline, &n.Rev, &n.ExpiresAt, &skip,
		&n.EditingBy, &n.EditingAt, &pending, &n.PendingByID, &n.PendingAt, &n.PendingReview, &n.Submits)
	if err != nil {
		return nil, err
	}
	if len(pending) > 0 && string(pending) != "null" {
		n.Pending = &NewsPending{}
		_ = json.Unmarshal(pending, n.Pending)
		n.Pending.fill()
	}
	_ = json.Unmarshal(skip, &n.StyleSkip)
	if n.StyleSkip == nil {
		n.StyleSkip = []string{}
	}
	_ = json.Unmarshal(body, &n.Body)
	_ = json.Unmarshal(impact, &n.Impact)
	_ = json.Unmarshal(sources, &n.Sources)
	_ = json.Unmarshal(checks, &n.Checks)
	_ = json.Unmarshal(facts, &n.Facts)
	if n.Facts == nil {
		n.Facts = []NewsFact{}
	}
	if len(cover) > 0 && string(cover) != "null" {
		n.Cover = &NewsCover{}
		_ = json.Unmarshal(cover, n.Cover)
	}
	if n.Body == nil {
		n.Body = []NewsBlock{}
	}
	if n.Impact == nil {
		n.Impact = []string{}
	}
	if n.Sources == nil {
		n.Sources = []NewsSourceRef{}
	}
	if n.Checks == nil {
		n.Checks = map[string]bool{}
	}
	if n.Sensitive == nil {
		n.Sensitive = []string{}
	}
	return n, nil
}

// errNewsChanged: another save came since the page read the news.
func errNewsChanged(n *newsRow) error {
	return ErrD(http.StatusConflict, "NEWS_CHANGED", "this news was saved by someone else since you opened it",
		map[string]any{"id": n.ID, "rev": n.Rev, "at": n.UpdatedAt})
}

var errNewsNotFound = Err(http.StatusNotFound, "NEWS_NOT_FOUND", "no such news")

func loadNews(ctx context.Context, q Querier, id int64, lock bool) (*newsRow, error) {
	sql := `SELECT ` + newsCols + ` FROM news_articles n WHERE n.id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	n, err := scanNews(q.QueryRow(ctx, sql, id))
	if isNoRows(err) {
		return nil, errNewsNotFound
	}
	return n, err
}

// in is the news as the editor's page sends it back.
func (n *newsRow) in() NewsIn {
	days := n.CommentDays
	return NewsIn{Kind: n.Kind, Lang: n.Lang, Title: n.Title, Dek: n.Dek, Body: n.Body, Impact: n.Impact, Cover: n.Cover, SectionID: n.SectionID,
		Scope: n.Scope, Country: n.Country, PlazaID: n.PlazaID, Weight: n.Weight, PinnedUntil: n.PinnedUntil, Sensitive: n.Sensitive,
		CommentMode: n.CommentMode, CommentDays: &days, Push: n.Push, UsedAI: n.UsedAI, Sources: n.Sources, Checks: n.Checks, PublishAt: n.PublishAt,
		TopicID: n.TopicID, LicenseID: n.LicenseID, LinkURL: n.LinkURL, Facts: n.Facts, ExpiresAt: n.ExpiresAt, StyleSkip: n.StyleSkip}
}

// NewsVersion is a saved state of a published news.
// NewsVersion is what a news said before an update (kind update), or what
// was sent to a reviewer (submit).
type NewsVersion struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	By          string          `json:"by"`
	Title       string          `json:"title"`
	Dek         string          `json:"dek"`
	Body        []NewsBlock     `json:"body"`
	Impact      []string        `json:"impact"`
	Cover       *NewsCover      `json:"cover,omitempty"`
	Sources     []NewsSourceRef `json:"sources,omitempty"`
	LinkURL     string          `json:"link_url,omitempty"`
	Note        string          `json:"note"`
	FactChanged bool            `json:"fact_changed"`
	At          time.Time       `json:"at"`
}

// NewsCorrection is a line of "更正记录".
type NewsCorrection struct {
	Note string    `json:"note"`
	At   time.Time `json:"at"`
}

// NewsDeskArticle is a news on the editor's page.
type NewsDeskArticle struct {
	newsRow
	Refs        string           `json:"refs"`
	Author      NewsByline       `json:"author"`
	Reviewer    string           `json:"reviewer,omitempty"`
	Versions    []NewsVersion    `json:"versions"`
	Corrections []NewsCorrection `json:"corrections"`
	// what the checks say now
	NeedsReview bool     `json:"needs_review"`
	Missing     []string `json:"missing"`
	Similar     []string `json:"similar"`
	// what the one asking may do
	MayEdit    bool `json:"may_edit"`
	MayApprove bool `json:"may_approve"`
	MayRemove  bool `json:"may_remove"`
	// Link is its page, once out
	Link string `json:"link,omitempty"`
	// Editing: another editor writing it now (§10.4)
	Editing *NewsEditing `json:"editing,omitempty"`
	// UnreadNotes: the notes that @ the one asking, not read yet (§10.1)
	UnreadNotes int `json:"unread_notes,omitempty"`
	// Ops: written through the platform's operations API
	// (docs/OPS_API_DESIGN.md YY72–YY75)
	Ops *NewsOpsMark `json:"ops,omitempty"`
}

// mayEdit: an editor changes their own news; one who may review, anyone's (§6.10).
// A draft the platform's numbers wrote (Byline, no author) is any editor's
// to check and publish (docs/GEO_DESIGN.md §7).
func (d NewsDesk) mayEdit(n *newsRow) bool {
	return d.lead() || n.AuthorID == d.UserID || (n.AuthorID == 0 && n.Byline != "")
}

// NewsDeskArticleOf answers a news for the editor's page.
func (a *App) NewsDeskArticleOf(ctx context.Context, d NewsDesk, id int64) (*NewsDeskArticle, error) {
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	out := &NewsDeskArticle{newsRow: *n, Versions: []NewsVersion{}, Corrections: []NewsCorrection{}}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT text FROM news_refs WHERE article_id=$1), '')`, id).Scan(&out.Refs); err != nil {
		return nil, err
	}
	by, err := newsBylines(ctx, a.DB, []int64{n.AuthorID, n.ReviewerID})
	if err != nil {
		return nil, err
	}
	out.Author = by[n.AuthorID]
	if n.Byline != "" {
		out.Author = NewsByline{Name: n.Byline}
	}
	if n.ReviewerID != 0 {
		out.Reviewer = by[n.ReviewerID].Name
		var name string
		if err := a.DB.QueryRow(ctx, `SELECT display_name FROM users WHERE id=$1`, n.ReviewerID).Scan(&name); err == nil && name != "" &&
			out.Reviewer == newsDeskName {
			out.Reviewer = name
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT v.id, v.kind, coalesce(e.name, u.display_name, ''), v.title, v.dek, v.body, v.impact, v.cover, v.sources,
			coalesce(v.link_url, ''), v.note, v.fact_changed, v.created_at
		FROM news_versions v LEFT JOIN news_editors e ON e.user_id = v.by_user LEFT JOIN users u ON u.id = v.by_user
		WHERE v.article_id=$1 ORDER BY v.id DESC LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	out.Versions, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsVersion, error) {
		var v NewsVersion
		var body, impact, cover, sources []byte
		err := r.Scan(&v.ID, &v.Kind, &v.By, &v.Title, &v.Dek, &body, &impact, &cover, &sources, &v.LinkURL, &v.Note, &v.FactChanged, &v.At)
		_ = json.Unmarshal(body, &v.Body)
		_ = json.Unmarshal(impact, &v.Impact)
		if len(cover) > 0 && string(cover) != "null" {
			v.Cover = &NewsCover{}
			_ = json.Unmarshal(cover, v.Cover)
		}
		_ = json.Unmarshal(sources, &v.Sources)
		return v, err
	})
	if err != nil {
		return nil, err
	}
	if out.Corrections, err = newsCorrections(ctx, a.DB, id); err != nil {
		return nil, err
	}
	sec, err := newsSection(ctx, a.DB, n.SectionID)
	if err != nil {
		return nil, err
	}
	in := n.in()
	lic, err := newsLicOf(ctx, a.DB, n.LicenseID)
	if err != nil {
		return nil, err
	}
	out.NeedsReview = needsReview(&in, sec)
	if n.Status == "published" {
		out.Missing = newsMissing(&in, sec, out.Refs, lic)
	} else {
		out.Missing = newsGoMissing(&in, sec, out.Refs, lic)
	}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	out.Similar = newsSimilar(out.Refs, n.Body)
	if out.Similar == nil {
		out.Similar = []string{}
	}
	// the page opens on the notes when someone @-ed me there: they were read
	// only on their tab, which said nothing of them (review d70f746 F24-38)
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_note_reads r JOIN news_notes o ON o.id = r.note_id
		WHERE o.article_id=$1 AND r.user_id=$2 AND r.read_at IS NULL`, id, d.UserID).Scan(&out.UnreadNotes); err != nil {
		return nil, err
	}
	out.MayEdit = d.mayEdit(n) && n.Status != "removed"
	out.MayApprove = d.lead() && n.AuthorID != d.UserID && (n.Status == "review" || n.Status == "published" && n.PendingReview && n.askedBy() != d.UserID)
	if h := n.lockedBy(d.UserID); h != 0 {
		out.Editing = &NewsEditing{By: a.newsPersonName(ctx, a.DB, h), ByID: h, At: &n.UpdatedAt}
	}
	if err := a.newsOpsMarkOf(ctx, out); err != nil {
		return nil, err
	}
	if out.Pending != nil {
		p := *out.Pending
		p.By = a.newsPersonName(ctx, a.DB, n.PendingByID)
		if p.OpsKey != 0 && n.PendingByID == 0 && out.Ops != nil {
			p.By = out.Ops.PendingKey
		}
		out.Pending = &p
	}
	out.MayRemove = d.mayEdit(n) && (n.Status == "published" || n.Status == "scheduled")
	if n.Status == "published" {
		out.Link = fmt.Sprintf("/news/%d", n.ID)
	}
	return out, nil
}

func newsCorrections(ctx context.Context, q Querier, id int64) ([]NewsCorrection, error) {
	rows, err := q.Query(ctx, `SELECT note, created_at FROM news_corrections WHERE article_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsCorrection, error) {
		var c NewsCorrection
		return c, r.Scan(&c.Note, &c.At)
	})
}

// NewsSimilarTo answers the sentences of a text too like what was pasted, for the editor's page as they write.
func NewsSimilarTo(refs string, body []NewsBlock) []string {
	out := newsSimilar(refs, body)
	if out == nil {
		out = []string{}
	}
	return out
}

// ---- writing ----

var (
	errNewsRemoved = Err(http.StatusConflict, "NEWS_REMOVED", "this news was taken down")
	errNewsMine    = Err(http.StatusForbidden, "NEWS_NOT_YOURS", "only its writer, or an editor who may review, changes this news")
	errNewsState   = Err(http.StatusConflict, "NEWS_STATE", "the news is not where it can do this now")
)

// SaveNews writes a news: a new draft (id 0), a draft or one waiting, or a
// published news, whose versions are kept and whose correction is shown
// at its end (§4.3 rule 7, §6.3).
func (a *App) SaveNews(ctx context.Context, d NewsDesk, id int64, in NewsIn) (int64, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.saveNewsTx(ctx, tx, d, id, in)
		return err
	})
	return id, err
}

// SaveNewsKeyed is SaveNews for the writing page: a new story is written
// once for its Idempotency-Key, whatever it says by then. The page saves by
// itself and tries again each 10 seconds when no answer came, with what was
// typed since: the first try may have made the story, and each one after
// made another (review d70f746 F24-19). The story made is saved over, as the
// page would have with its number: unless it was saved elsewhere since, on
// another device after the answer was lost here (NEWS_CHANGED, with its
// number; review bea0966 B25…B32-9).
func (a *App) SaveNewsKeyed(ctx context.Context, d NewsDesk, id int64, in NewsIn, key string) (int64, error) {
	defer a.newsChanged()
	if id != 0 || key == "" {
		return a.SaveNews(ctx, d, id, in)
	}
	if len(key) > 100 {
		return 0, ErrValidation("the Idempotency-Key is at most 100 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("news-new:%d", d.UserID)
		var made struct{ ID, Rev int64 }
		again, err := idemBegin(ctx, tx, scope, key, []byte("new"), &made)
		if err != nil {
			return err
		}
		in := in
		if again {
			// two tries at once: the later goes by what the earlier wrote
			var last []byte
			if err := tx.QueryRow(ctx, `SELECT response FROM idempotency_records WHERE scope = $1 AND key = $2 FOR UPDATE`, scope, key).Scan(&last); err != nil {
				return err
			}
			if err := json.Unmarshal(last, &made); err != nil {
				return err
			}
			in.Rev = int(made.Rev)
		}
		if made.ID, err = a.saveNewsTx(ctx, tx, d, made.ID, in); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT rev FROM news_articles WHERE id = $1`, made.ID).Scan(&made.Rev); err != nil {
			return err
		}
		id = made.ID
		return idemSave(ctx, tx, scope, key, made)
	})
	return id, err
}

// saveNewsTx is SaveNews in the caller's transaction.
func (a *App) saveNewsTx(ctx context.Context, tx pgx.Tx, d NewsDesk, id int64, in NewsIn) (int64, error) {
	// only one who may push sets it: a news a reviewer marked keeps it when
	// its writer saves it again (the page sends what it read; review
	// 5b80f72 B26-1), below
	if in.Push && !d.lead() && id == 0 {
		return 0, errNewsLead
	}
	err := func() error {
		if err := a.cleanNews(ctx, tx, &in); err != nil {
			return err
		}
		sec, err := newsSection(ctx, tx, in.SectionID)
		if err == ErrNotFound {
			return ErrValidation("pick a section")
		}
		if err != nil {
			return err
		}
		if in.CommentMode == "" {
			in.CommentMode = sec.CommentMode
		}
		// a sensitive news reads its comments first (§5.4)
		if len(in.Sensitive) > 0 && in.CommentMode == "open" {
			in.CommentMode = "review"
		}
		days := newsCommentDays
		if in.CommentDays != nil {
			days = *in.CommentDays
		}
		if sec.Scope == "global" && in.Scope == "country" && in.Country == "" {
			in.Scope = "global"
		}
		var was *newsRow
		if id != 0 {
			if was, err = loadNews(ctx, tx, id, true); err != nil {
				return err
			}
			switch {
			case was.Status == "removed":
				return errNewsRemoved
			case !d.mayEdit(was):
				return errNewsMine
			case was.lockedBy(d.UserID) != 0:
				// another editor is writing it (§10.4)
				return a.errNewsLocked(ctx, tx, was)
			case in.Rev != 0 && in.Rev != was.Rev:
				// another save came between: theirs stays, this page reads it again
				return errNewsChanged(was)
			case in.Push && !was.Push && !d.lead():
				return errNewsLead
			case was.Push && !in.Push && !d.lead():
				in.Push = true // only one who may push takes it off
			}
			if was.Status == "published" || was.Status == "scheduled" {
				// a news out keeps its kind and its language; what it says may change
				in.Kind, in.Lang = was.Kind, was.Lang
				var refs string
				if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT text FROM news_refs WHERE article_id=$1), '')`, id).Scan(&refs); err != nil {
					return err
				}
				if in.Refs != "" {
					refs = in.Refs
				}
				lic, err := newsLicOf(ctx, tx, in.LicenseID)
				if err != nil {
					return err
				}
				if was.Status == "published" {
					// what it says goes to its 修改稿 and is checked at 更新
					// (§11.1); its settings take effect now
					live := in
					was.liveWords().put(&live)
					if miss := newsSettingsMissing(newsMissing(&live, sec, refs, lic)); len(miss) > 0 {
						return errNewsNotReady(miss)
					}
				} else if miss := newsGoMissing(&in, sec, refs, lic); len(miss) > 0 {
					return errNewsNotReady(miss)
				}
				oldSec, err := newsSection(ctx, tx, was.SectionID)
				if err != nil {
					return err
				}
				if was.Status == "published" && needsReview(&in, sec) && !wasReview(was, oldSec) && !d.lead() {
					// it became sensitive: an editor who may review says so
					return Err(http.StatusConflict, "NEEDS_REVIEW", "this change needs an editor who may review")
				}
				if was.Status == "published" && !needsReview(&in, sec) && wasReview(was, oldSec) && !d.lead() {
					// nor is it made one that needs none by its writer: its
					// facts changed after that would go out unseen (review
					// d70f746 B25…-5)
					return Err(http.StatusConflict, "NEWS_KEEPS_REVIEW", "only an editor who may review takes a news out of what is reviewed")
				}
			}
		}
		var wasFacts []NewsFact
		if was != nil {
			wasFacts = was.Facts
			if was.Pending != nil {
				wasFacts = was.Pending.Facts
			}
		}
		in.Facts = stampFacts(wasFacts, in.Facts, d.UserID, a.newsPersonName(ctx, tx, d.UserID))
		// a published news: its words wait in the 修改稿 (§11.1), what is
		// out stays as it is until 更新
		var pending *NewsPending
		toPending := was != nil && was.Status == "published"
		if toPending {
			pending = pendingOf(&in, was.Pending)
			live := in
			was.liveWords().put(&live)
			if pending.sameWords(pendingOf(&live, nil)) {
				pending = nil
			}
			in = live
		}
		body, _ := json.Marshal(in.Body)
		impact, _ := json.Marshal(in.Impact)
		sources, _ := json.Marshal(in.Sources)
		checks, _ := json.Marshal(in.Checks)
		facts, _ := json.Marshal(in.Facts)
		skip, _ := json.Marshal(in.StyleSkip)
		var cover []byte
		if in.Cover != nil {
			cover, _ = json.Marshal(in.Cover)
		}
		search := strings.TrimSpace(in.Title + " " + in.Dek)
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO news_articles (kind, lang, title, dek, body, impact, cover, section_id, scope, country, plaza_id, weight,
					pinned_until, sensitive, comment_mode, comment_days, push, used_ai, sources, checks, author_id, publish_at, search,
					topic_id, license_id, link_url, facts, expires_at, style_skip)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,0),$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,
					nullif($24,0),nullif($25,0),$26,$27,$28,$29) RETURNING id`,
				in.Kind, in.Lang, in.Title, in.Dek, body, impact, cover, in.SectionID, in.Scope, in.Country, in.PlazaID, in.Weight,
				in.PinnedUntil, in.Sensitive, in.CommentMode, days, in.Push, in.UsedAI, sources, checks, d.UserID, in.PublishAt, search,
				in.TopicID, in.LicenseID, in.LinkURL, facts, in.ExpiresAt, skip).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			changed := was.Title != in.Title || was.Dek != in.Dek || !jsonSame(was.Body, in.Body) || !jsonSame(was.Impact, in.Impact) ||
				was.LinkURL != in.LinkURL
			publishAt := in.PublishAt
			if was.Status == "published" {
				publishAt = was.PublishAt
			}
			if was.Status == "scheduled" && (publishAt == nil) {
				return ErrValidation("a scheduled news has a time")
			}
			// the comments' end moves with the days, from when it went out, and
			// with the mode: opened again, they close when the days say, not
			// never (review 5b80f72 B26-6)
			until := was.CommentsUntil
			if was.PublishedAt != nil && (days != was.CommentDays || in.CommentMode != was.CommentMode) {
				until = commentsUntil(*was.PublishedAt, in.CommentMode, days)
			}
			_, err = tx.Exec(ctx, `UPDATE news_articles SET kind=$2, lang=$3, title=$4, dek=$5, body=$6, impact=$7, cover=$8, section_id=$9, scope=$10,
					country=$11, plaza_id=nullif($12,0), weight=$13, pinned_until=$14, sensitive=$15, comment_mode=$16, comment_days=$17, push=$18,
					used_ai=$19, sources=$20, checks=$21, publish_at=$22, search=$23, comments_until=$24, updated_at=now(), rev=rev+1,
					modified_at = CASE WHEN status = 'published' AND $25 THEN now() ELSE modified_at END,
					unconfirmed = CASE WHEN status = 'published' THEN $26 ELSE unconfirmed END,
					topic_id=nullif($27,0), license_id=nullif($28,0), link_url=$29, facts=$30, expires_at=$31, style_skip=$32,
					-- the translations readers asked for are of the old words
					tr = CASE WHEN $25 THEN '{}' ELSE tr END
				WHERE id=$1`,
				id, in.Kind, in.Lang, in.Title, in.Dek, body, impact, cover, in.SectionID, in.Scope, in.Country, in.PlazaID, in.Weight,
				in.PinnedUntil, in.Sensitive, in.CommentMode, days, in.Push, in.UsedAI, sources, checks, publishAt, search, until, changed,
				newsUnconfirmed(ctx, tx, in.Sources), in.TopicID, in.LicenseID, in.LinkURL, facts, in.ExpiresAt, skip)
			if err != nil {
				return err
			}
			// A scheduled news goes out on its own at its time, as it is
			// then: changed by its writer after an editor who may review
			// looked at it, or so that it needs one now, it is a draft again
			// and goes through review (docs/SECURITY_REVIEW_NEW_MODULES.md R22).
			if was.Status == "scheduled" && !d.lead() && (was.ReviewerID != 0 || needsReview(&in, sec)) &&
				(changed || !jsonSame(was.Cover, in.Cover) || was.SectionID != in.SectionID || was.Push != in.Push ||
					!slices.Equal(was.Sensitive, in.Sensitive)) {
				if _, err := tx.Exec(ctx, `UPDATE news_articles SET status='draft', review_note='', updated_at=now() WHERE id=$1`, id); err != nil {
					return err
				}
			}
		}
		if in.Refs != "" || id != 0 && was != nil {
			if strings.TrimSpace(in.Refs) == "" {
				if _, err := tx.Exec(ctx, `DELETE FROM news_refs WHERE article_id=$1`, id); err != nil {
					return err
				}
			} else if _, err := tx.Exec(ctx, `INSERT INTO news_refs (article_id, text) VALUES ($1,$2)
				ON CONFLICT (article_id) DO UPDATE SET text=EXCLUDED.text, updated_at=now()`, id, in.Refs); err != nil {
				return err
			}
		}
		if toPending && !pending.same(was.Pending) {
			var pj []byte
			if pending != nil {
				pj, _ = json.Marshal(pending)
			}
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET pending=$2,
					pending_by = CASE WHEN $2::jsonb IS NULL THEN NULL ELSE $3::bigint END,
					pending_at = CASE WHEN $2::jsonb IS NULL THEN NULL ELSE now() END,
					pending_review = pending_review AND $2::jsonb IS NOT NULL
				WHERE id=$1`, id, pj, d.UserID); err != nil {
				return err
			}
		}
		if toPending && !jsonSame(newsSettingsOf(was.in()), newsSettingsOf(in)) {
			return adminAudit(ctx, tx, d.actor(), "news.settings", "news_article", id, newsSettingsOf(in))
		}
		return nil
	}()
	return id, err
}

func wasReview(n *newsRow, sec *NewsSection) bool {
	in := n.in()
	return needsReview(&in, sec)
}

func jsonSame(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// commentsUntil is when the comments of a news close (Q8): nil, never.
func commentsUntil(out time.Time, mode string, days int) *time.Time {
	if mode == "off" || days <= 0 {
		return nil
	}
	t := out.Add(time.Duration(days) * 24 * time.Hour)
	return &t
}

// newsUnconfirmed: a news whose one source is still to be watched says
// "待证实" (§4.3 rule 2).
func newsUnconfirmed(ctx context.Context, q Querier, srcs []NewsSourceRef) bool {
	if len(srcs) != 1 || srcs[0].SourceID == 0 {
		return false
	}
	var trust string
	if err := q.QueryRow(ctx, `SELECT trust FROM news_sources WHERE id=$1`, srcs[0].SourceID).Scan(&trust); err != nil {
		return false
	}
	return trust == "watch"
}

// newsReadyTx loads a news and checks it may go out; it answers the news,
// its section, and whether it needs a second editor.
func (a *App) newsReadyTx(ctx context.Context, tx pgx.Tx, id int64) (*newsRow, *NewsSection, bool, error) {
	n, err := loadNews(ctx, tx, id, true)
	if err != nil {
		return nil, nil, false, err
	}
	sec, err := newsSection(ctx, tx, n.SectionID)
	if err != nil {
		return nil, nil, false, err
	}
	var refs string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT text FROM news_refs WHERE article_id=$1), '')`, id).Scan(&refs); err != nil {
		return nil, nil, false, err
	}
	in := n.in()
	lic, err := newsLicOf(ctx, tx, n.LicenseID)
	if err != nil {
		return nil, nil, false, err
	}
	if miss := newsGoMissing(&in, sec, refs, lic); len(miss) > 0 {
		return nil, nil, false, errNewsNotReady(miss)
	}
	return n, sec, needsReview(&in, sec), nil
}

// goOut sends a news out now, or at its time.
func (a *App) goOut(ctx context.Context, tx pgx.Tx, n *newsRow, reviewer int64) (string, error) {
	status := "published"
	if n.PublishAt != nil && n.PublishAt.After(time.Now().Add(30*time.Second)) {
		status = "scheduled"
	}
	_, err := tx.Exec(ctx, `UPDATE news_articles SET status=$2, reviewer_id=coalesce(nullif($3,0), reviewer_id), review_note='', updated_at=now(),
			unconfirmed=$4, published_at = CASE WHEN $2 = 'published' THEN now() END,
			modified_at = CASE WHEN $2 = 'published' THEN now() END,
			comments_until = CASE WHEN $2 = 'published' AND comment_mode <> 'off' AND comment_days > 0 THEN now() + make_interval(days => comment_days) END
		WHERE id=$1`, n.ID, status, reviewer, newsUnconfirmed(ctx, tx, n.Sources))
	return status, err
}

// PublishNews sends a draft out now or at its time (Q6): a news that needs
// a second editor goes to them instead (SubmitNews).
func (a *App) PublishNews(ctx context.Context, d NewsDesk, id int64) (string, error) {
	defer a.newsChanged()
	var status string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n, _, review, err := a.newsReadyTx(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.Status != "draft":
			return errNewsState
		case review:
			return Err(http.StatusConflict, "NEEDS_REVIEW", "this news goes out after another editor who may review looks at it")
		}
		if status, err = a.goOut(ctx, tx, n, 0); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.publish", "news_article", id, map[string]any{"status": status})
	})
	return status, err
}

// SubmitNews asks a second editor to look at a news (§6.3).
func (a *App) SubmitNews(ctx context.Context, d NewsDesk, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, _, _, err := a.newsReadyTx(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.Status != "draft":
			return errNewsState
		}
		if err := submitNewsTx(ctx, tx, n, d.UserID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.submit", "news_article", id, nil)
	})
}

// submitNewsTx sends a news not out yet to a reviewer. What was sent is
// kept: the next time it comes, the reviewer sees what changed since (§10.2
// "和上次比"); the notes say it came.
func submitNewsTx(ctx context.Context, tx pgx.Tx, n *newsRow, by int64) error {
	if _, err := tx.Exec(ctx, `UPDATE news_articles SET status='review', submitted_at=now(), submits=submits+1, review_note='', updated_at=now()
		WHERE id=$1`, n.ID); err != nil {
		return err
	}
	in := n.in()
	if err := newsVersionTx(ctx, tx, n.ID, by, "submit", &in, false, ""); err != nil {
		return err
	}
	return newsNoteTx(ctx, tx, n.ID, by, "submit", "")
}

// ApproveNews is the second editor's yes: the news goes out now or at its
// time. Its writer never approves it (§6.3). rev is the save the reviewer
// read: its writer may have saved it again since, and what nobody looked at
// does not go out (review d70f746 B25…-3); 0 does not ask.
func (a *App) ApproveNews(ctx context.Context, d NewsDesk, id int64, rev int) (string, error) {
	return a.ApproveNewsAs(ctx, d, id, NewsApproveIn{Rev: rev})
}

// NewsApproveIn is what the reviewer's panel says: the save they read, and
// for a news not out yet how much it weighs and when it goes out. The
// writer's page may still hold the news, so the reviewer's own save is
// refused; what they chose comes with the yes (review d70f746 F24-1: it was
// dropped, and a news put off to the evening went out at once). Without a
// Weight both stay as the writer has them.
type NewsApproveIn struct {
	Rev       int        `json:"rev"`
	Weight    string     `json:"weight"`
	PublishAt *time.Time `json:"publish_at"` // nil: now
}

// ApproveNewsAs is ApproveNews with what the reviewer chose.
func (a *App) ApproveNewsAs(ctx context.Context, d NewsDesk, id int64, in NewsApproveIn) (string, error) {
	defer a.newsChanged()
	rev := in.Rev
	if !d.lead() {
		return "", errNewsLead
	}
	var status string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if rev != 0 && rev != n.Rev {
			return errNewsChanged(n)
		}
		if n.Status == "published" && n.PendingReview {
			// a fact changed in a published news (§11.1): its 修改稿 goes out
			if n.AuthorID == d.UserID || n.askedBy() == d.UserID {
				return Err(http.StatusForbidden, "OWN_NEWS", "another editor looks at the news you wrote")
			}
			// what is checked is the change, not the words it takes the place
			// of: a number put right kept being looked for (review d70f746
			// B25…-2)
			w, _, err := a.newsPendingReady(ctx, tx, n)
			if err != nil {
				return err
			}
			p := n.Pending
			if err := a.applyPendingTx(ctx, tx, d, n, w, p.FactChanged, p.Correction, p.Note); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET reviewer_id=$2, review_note='' WHERE id=$1`, id, d.UserID); err != nil {
				return err
			}
			status = "published"
			return newsNoteTx(ctx, tx, id, d.UserID, "approve", "")
		}
		switch {
		case n.Status != "review":
			return errNewsState
		case n.AuthorID == d.UserID:
			return Err(http.StatusForbidden, "OWN_NEWS", "another editor looks at the news you wrote")
		}
		if in.Weight != "" {
			if !slices.Contains(newsWeights, in.Weight) {
				return ErrValidation("the weight is normal, important or top")
			}
			if in.PublishAt != nil && in.PublishAt.After(time.Now().AddDate(1, 0, 0)) {
				return ErrValidation("it goes out within a year")
			}
			// a save of the page the writer still has open does not put the
			// old ones back (rev)
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET weight=$2, publish_at=$3, rev=rev+1 WHERE id=$1`, id, in.Weight, in.PublishAt); err != nil {
				return err
			}
		}
		if n, _, _, err = a.newsReadyTx(ctx, tx, id); err != nil {
			return err
		}
		if status, err = a.goOut(ctx, tx, n, d.UserID); err != nil {
			return err
		}
		if err := newsNoteTx(ctx, tx, id, d.UserID, "approve", ""); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.approve", "news_article", id, map[string]any{"status": status})
	})
	return status, err
}

// ReturnNews sends a news waiting back to its writer, saying why; its
// writer takes it back the same way, without a reason.
func (a *App) ReturnNews(ctx context.Context, d NewsDesk, id int64, note string) error {
	note = strings.TrimSpace(note)
	if runes(note) > 300 {
		return ErrValidation("the note is at most 300 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		// the writer: its author, or who changed a published one
		writer := n.AuthorID == d.UserID || n.Status == "published" && n.askedBy() == d.UserID
		switch {
		case n.Status != "review" && !(n.Status == "published" && n.PendingReview):
			return errNewsState
		case !writer && !d.lead():
			return errNewsLead
		case !writer && note == "":
			return ErrValidation("say why it goes back")
		}
		if n.Status == "published" {
			// its 修改稿 is the writer's again; what is out stays
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET pending_review=false, review_note=$2, updated_at=now() WHERE id=$1`, id, note); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE news_articles SET status='draft', review_note=$2, reviewer_id=CASE WHEN $3 THEN $4 ELSE reviewer_id END,
			updated_at=now() WHERE id=$1`, id, note, !writer, d.UserID); err != nil {
			return err
		}
		// the reason stays in the notes: the next return does not write over it (§10.1)
		if err := newsNoteTx(ctx, tx, id, d.UserID, "return", note); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.return", "news_article", id, map[string]any{"note": note})
	})
}

// UnscheduleNews takes a news waiting for its time back to the drafts.
func (a *App) UnscheduleNews(ctx context.Context, d NewsDesk, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.Status != "scheduled":
			return errNewsState
		}
		_, err = tx.Exec(ctx, `UPDATE news_articles SET status='draft', updated_at=now() WHERE id=$1`, id)
		return err
	})
}

// RemoveNews takes a news down (§4.6): its page answers 410, its cards go
// grey, the search engines are told. An editor takes down their own; one
// who may review, anyone's.
func (a *App) RemoveNews(ctx context.Context, d NewsDesk, id int64, reason string) error {
	defer a.newsChanged()
	reason = strings.TrimSpace(reason)
	if reason == "" || runes(reason) > 200 {
		return ErrValidation("say why it is taken down, in at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.Status != "published" && n.Status != "scheduled":
			return errNewsState
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET status='removed', removed_at=now(), removed_reason=$2, removed_by=$3, pinned_until=NULL,
			-- its change waits for nobody now: it stayed among what is to be
			-- reviewed, where it could be neither passed nor sent back (review d70f746 B25…-1)
			pending_review=false, updated_at=now() WHERE id=$1`, id, reason, d.UserID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.remove", "news_article", id, map[string]any{"reason": reason})
	})
}

// DeleteNewsDraft throws a draft away; what went out is taken down instead.
func (a *App) DeleteNewsDraft(ctx context.Context, d NewsDesk, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.Status != "draft":
			return errNewsState
		}
		// the leads it was written from are leads again: no news came of
		// them (review 5b80f72 B26-21)
		if _, err := tx.Exec(ctx, `UPDATE news_leads SET status='new', article_id=NULL, handled_by=NULL, updated_at=now()
			WHERE article_id=$1 AND status='written'`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM news_articles WHERE id=$1`, id)
		return err
	})
}

// CopyNews starts a new draft from a news (§6.2 "复制成新稿").
func (a *App) CopyNews(ctx context.Context, d NewsDesk, id int64) (int64, error) {
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return 0, err
	}
	in := n.in()
	facts := n.Facts
	if n.Pending != nil {
		// the words the desk shows are those of its 修改稿 (review d70f746 F24-35)
		n.Pending.put(&in)
		facts = n.Pending.Facts
	}
	in.Push = in.Push && d.lead()
	// when it goes out and until when it holds were the other's; nor did the
	// one copying check its facts (review d70f746 B25…-10, -11)
	in.PublishAt, in.ExpiresAt = nil, nil
	in.Checks = map[string]bool{}
	in.Facts = make([]NewsFact, len(facts))
	for i, f := range facts {
		in.Facts[i] = NewsFact{X: f.X}
	}
	return a.SaveNews(ctx, d, 0, in)
}

// NewsCommentsIn opens, reviews or closes the comments of a news, and moves when they close.
type NewsCommentsIn struct {
	Mode string `json:"mode"`
	// Until: when they close; nil keeps them open for good
	Until *time.Time `json:"until"`
}

// SetNewsComments changes the comments of a news (§5.4: "编辑可以给某篇延长或提前关").
func (a *App) SetNewsComments(ctx context.Context, d NewsDesk, id int64, in NewsCommentsIn) error {
	if !slices.Contains(newsCommentModes, in.Mode) {
		return ErrValidation("the comments are open, reviewed or off")
	}
	if in.Until != nil && in.Until.After(time.Now().AddDate(1, 0, 0)) {
		return ErrValidation("the comments close within a year")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case n.Status == "removed":
			return errNewsRemoved
		case !d.mayEdit(n): // docs/SECURITY_REVIEW_NEW_MODULES.md R28
			return errNewsMine
		case len(n.Sensitive) > 0 && in.Mode == "open":
			// as saving does: a sensitive news's comments are reviewed first
			return ErrValidation("a sensitive news's comments are reviewed first or off")
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET comment_mode=$2, comments_until=$3, updated_at=now() WHERE id=$1`, id, in.Mode, in.Until); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.comments", "news_article", id, in)
	})
}

// PublishDueNews sends out the news whose time has come (the worker, each
// minute with the posts). Nothing goes out by itself that an editor did not
// send (§4.5).
func (a *App) PublishDueNews(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `UPDATE news_articles SET status='published', published_at=now(), modified_at=now(), updated_at=now(),
			comments_until = CASE WHEN comment_mode <> 'off' AND comment_days > 0 THEN now() + make_interval(days => comment_days) END
		WHERE status='scheduled' AND publish_at <= now()`)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() > 0 {
		a.newsChanged()
	}
	return int(tag.RowsAffected()), nil
}
