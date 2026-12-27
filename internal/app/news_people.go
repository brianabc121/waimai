package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 新闻写稿页改版第三批 (docs/NEWS_DESK_DESIGN.md §9–§11): one editor writes
// a news at a time and another takes over; editors leave notes on it and @
// each other; what a published news says waits in its 修改稿 until 更新, a
// fact changed in a news that is reviewed waits for a reviewer; a version is
// brought back as the 修改稿; a link shows the news to someone outside the
// desk for 24 hours.

// ---- one editor at a time (§10.4) ----

// newsLockFor: a page keeps its hold every 30 seconds; 90 without, it is gone
const newsLockFor = 90 * time.Second

// lockedBy is the editor writing the news now, when that is not me; 0 when
// nobody is, or I am.
func (n *newsRow) lockedBy(me int64) int64 {
	if n.EditingBy == 0 || n.EditingBy == me || n.EditingAt == nil || time.Since(*n.EditingAt) >= newsLockFor {
		return 0
	}
	return n.EditingBy
}

func (a *App) errNewsLocked(ctx context.Context, q Querier, n *newsRow) error {
	return ErrD(http.StatusConflict, "NEWS_LOCKED", "another editor is writing this news now",
		map[string]any{"by": a.newsPersonName(ctx, q, n.EditingBy), "at": n.UpdatedAt})
}

// NewsEditing says who writes a news: me (Mine), or another (By), who last
// saved it At.
type NewsEditing struct {
	Mine bool       `json:"mine"`
	By   string     `json:"by,omitempty"`
	ByID int64      `json:"by_id,omitempty"`
	At   *time.Time `json:"at,omitempty"`
}

// LockNews keeps the news mine to write while my page is open: it is mine
// when nobody else holds it, or (take, 接手编辑) whoever does. One who may
// not change it only reads.
func (a *App) LockNews(ctx context.Context, d NewsDesk, id int64, take bool) (*NewsEditing, error) {
	out := &NewsEditing{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		holder := n.lockedBy(d.UserID)
		if !d.mayEdit(n) || n.Status == "removed" || holder != 0 && !take {
			if holder != 0 {
				out.By, out.ByID, out.At = a.newsPersonName(ctx, tx, holder), holder, &n.UpdatedAt
			}
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET editing_by=$2, editing_at=now() WHERE id=$1`, id, d.UserID); err != nil {
			return err
		}
		out.Mine = true
		if holder != 0 {
			// the one before reads now; the notes say who took over
			if err := newsNoteTx(ctx, tx, id, d.UserID, "takeover", a.newsPersonName(ctx, tx, holder)); err != nil {
				return err
			}
			return adminAudit(ctx, tx, d.actor(), "news.takeover", "news_article", id, map[string]any{"from": holder})
		}
		return nil
	})
	return out, err
}

// UnlockNews lets the news go when my page closes.
func (a *App) UnlockNews(ctx context.Context, d NewsDesk, id int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE news_articles SET editing_by=NULL, editing_at=NULL WHERE id=$1 AND editing_by=$2`, id, d.UserID)
	return err
}

// ---- 备注 (§10.1) ----

// NewsPerson is someone on the desk, to @.
type NewsPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// NewsNote is a line of a news's notes: an editor's words (note), or a step
// written on its own (return with its reason, submit, approve, takeover).
type NewsNote struct {
	ID       int64        `json:"id"`
	Kind     string       `json:"kind"`
	By       string       `json:"by"`
	ByID     int64        `json:"by_id"`
	Body     string       `json:"body"`
	Quote    string       `json:"quote,omitempty"`
	Mentions []NewsPerson `json:"mentions"`
	At       time.Time    `json:"at"`
	// Unread: it @-ed me and I had not read it
	Unread bool `json:"unread,omitempty"`
}

// NewsNoteIn is a note as an editor writes it.
type NewsNoteIn struct {
	Body     string  `json:"body"`
	Quote    string  `json:"quote"`
	Mentions []int64 `json:"mentions"`
}

const newsNoteMax, newsQuoteMax, newsMentionsMax = 500, 200, 10

// newsPeople are those on the desk: the editors and the platform's
// administrators who sign in.
func (a *App) newsPeople(ctx context.Context) ([]NewsPerson, error) {
	rows, err := a.DB.Query(ctx, `SELECT u.id, `+newsPersonSQL+` FROM users u
		WHERE u.active AND (u.is_platform_admin OR EXISTS (SELECT 1 FROM news_editors e WHERE e.user_id = u.id AND e.active))
		ORDER BY 2, u.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsPerson, error) {
		var p NewsPerson
		return p, r.Scan(&p.ID, &p.Name)
	})
}

// newsNoteTx writes a step in the notes.
func newsNoteTx(ctx context.Context, q Querier, id, by int64, kind, body string) error {
	_, err := q.Exec(ctx, `INSERT INTO news_notes (article_id, by_user, kind, body) VALUES ($1, nullif($2, 0), $3, $4)`, id, by, kind, firstRunes(body, newsNoteMax))
	return err
}

// NewsNotes lists a news's notes, the first first; what @-ed me is read now.
func (a *App) NewsNotes(ctx context.Context, d NewsDesk, id int64) ([]NewsNote, error) {
	if _, err := loadNews(ctx, a.DB, id, false); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.kind, `+newsPersonSQL+`, coalesce(o.by_user, 0), o.body, o.quote, o.created_at,
			coalesce((SELECT json_agg(json_build_object('id', r.user_id, 'name', coalesce(nullif((SELECT e.name FROM news_editors e WHERE e.user_id = m.id), ''), m.display_name, ''))
				ORDER BY r.user_id) FROM news_note_reads r JOIN users m ON m.id = r.user_id WHERE r.note_id = o.id), '[]'),
			EXISTS (SELECT 1 FROM news_note_reads r WHERE r.note_id = o.id AND r.user_id = $2 AND r.read_at IS NULL)
		FROM news_notes o LEFT JOIN users u ON u.id = o.by_user WHERE o.article_id=$1 ORDER BY o.id`, id, d.UserID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsNote, error) {
		var x NewsNote
		var m []byte
		err := r.Scan(&x.ID, &x.Kind, &x.By, &x.ByID, &x.Body, &x.Quote, &x.At, &m, &x.Unread)
		_ = json.Unmarshal(m, &x.Mentions)
		if x.Mentions == nil {
			x.Mentions = []NewsPerson{}
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	// those listed, not one that came while they were read (review d70f746 B25…-19)
	var seen []int64
	for _, x := range out {
		if x.Unread {
			seen = append(seen, x.ID)
		}
	}
	if len(seen) == 0 {
		return out, nil
	}
	_, err = a.DB.Exec(ctx, `UPDATE news_note_reads SET read_at=now() WHERE note_id = ANY($1) AND user_id=$2 AND read_at IS NULL`, seen, d.UserID)
	return out, err
}

// AddNewsNote writes a note; those @-ed see it in their menu until they
// open the news. Anyone on the desk may, also one only reading it.
func (a *App) AddNewsNote(ctx context.Context, d NewsDesk, id int64, in NewsNoteIn) (int64, error) {
	in.Body, in.Quote = strings.TrimSpace(in.Body), oneLine(in.Quote)
	switch {
	case in.Body == "":
		return 0, ErrValidation("write the note")
	case runes(in.Body) > newsNoteMax:
		return 0, ErrValidation("a note is at most 500 characters")
	case runes(in.Quote) > newsQuoteMax:
		return 0, ErrValidation("quote at most 200 characters")
	case len(in.Mentions) > newsMentionsMax:
		return 0, ErrValidation("@ at most 10 people")
	}
	people, err := a.newsPeople(ctx)
	if err != nil {
		return 0, err
	}
	var to []int64
	for _, m := range in.Mentions {
		if !slices.ContainsFunc(people, func(p NewsPerson) bool { return p.ID == m }) {
			return 0, ErrValidation("only someone on the desk is @-ed")
		}
		if m != d.UserID && !slices.Contains(to, m) {
			to = append(to, m)
		}
	}
	var note int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO news_notes (article_id, by_user, kind, body, quote) VALUES ($1,$2,'note',$3,$4) RETURNING id`,
			n.ID, d.UserID, in.Body, in.Quote).Scan(&note); err != nil {
			return err
		}
		for _, m := range to {
			if _, err := tx.Exec(ctx, `INSERT INTO news_note_reads (note_id, user_id) VALUES ($1,$2)`, note, m); err != nil {
				return err
			}
		}
		return nil
	})
	return note, err
}

// newsMentions counts the notes that @-ed me and I have not read.
func (a *App) newsMentions(ctx context.Context, me int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT o.article_id) FROM news_note_reads r JOIN news_notes o ON o.id = r.note_id
		WHERE r.user_id=$1 AND r.read_at IS NULL`, me).Scan(&n)
	return n, err
}

// ---- 修改稿 (§11.1) ----

// NewsPending is what a published news says as changed and not yet out:
// its words, and once it waits for a reviewer, whether a fact changed and
// the correction and note that go with it.
type NewsPending struct {
	Title     string          `json:"title"`
	Dek       string          `json:"dek"`
	Body      []NewsBlock     `json:"body"`
	Impact    []string        `json:"impact"`
	Cover     *NewsCover      `json:"cover"`
	Sources   []NewsSourceRef `json:"sources"`
	Facts     []NewsFact      `json:"facts"`
	LinkURL   string          `json:"link_url"`
	StyleSkip []string        `json:"style_skip"`
	// UsedAI and Checks are of the words: AI helped with the 修改稿, not with
	// what is out, and the boxes are ticked for it before 更新 (review d70f746
	// F24-9: the box missing kept the whole change from being saved)
	UsedAI bool            `json:"used_ai"`
	Checks map[string]bool `json:"checks"`
	// sent to a reviewer with these
	FactChanged bool   `json:"fact_changed,omitempty"`
	Correction  string `json:"correction,omitempty"`
	Note        string `json:"note,omitempty"`
	// AskedBy: who sent it to a reviewer: they are not the one who looks at
	// it, whoever saves a word of it after (review d70f746 B25…-4)
	AskedBy int64 `json:"asked_by,omitempty"`
	// OpsKey: the platform's operations API sent it, with this key
	// (docs/OPS_API_DESIGN.md YY73); it stays so when an editor changes it
	// before 更新
	OpsKey int64 `json:"ops_key,omitempty"`
	// By: who changed it last, for the desk's page (not kept)
	By string `json:"by,omitempty"`
}

// fill makes the lists that are none empty ones.
func (p *NewsPending) fill() {
	if p.Body == nil {
		p.Body = []NewsBlock{}
	}
	if p.Impact == nil {
		p.Impact = []string{}
	}
	if p.Sources == nil {
		p.Sources = []NewsSourceRef{}
	}
	if p.Facts == nil {
		p.Facts = []NewsFact{}
	}
	if p.StyleSkip == nil {
		p.StyleSkip = []string{}
	}
	if p.Checks == nil {
		p.Checks = map[string]bool{}
	}
}

// pendingOf takes the words of a news; what it was sent to a reviewer with
// stays (was).
func pendingOf(in *NewsIn, was *NewsPending) *NewsPending {
	p := &NewsPending{Title: in.Title, Dek: in.Dek, Body: in.Body, Impact: in.Impact, Cover: in.Cover, Sources: in.Sources, Facts: in.Facts,
		LinkURL: in.LinkURL, StyleSkip: in.StyleSkip, UsedAI: in.UsedAI, Checks: in.Checks}
	if was != nil {
		p.FactChanged, p.Correction, p.Note, p.AskedBy, p.OpsKey = was.FactChanged, was.Correction, was.Note, was.AskedBy, was.OpsKey
	}
	p.fill()
	return p
}

// liveWords are the words of a news as they are out.
func (n *newsRow) liveWords() *NewsPending {
	in := n.in()
	return pendingOf(&in, nil)
}

// askedBy is who sent the 修改稿 of a published news to a reviewer, 0: nobody.
func (n *newsRow) askedBy() int64 {
	if n.Pending == nil {
		return 0
	}
	return n.Pending.AskedBy
}

// put writes the words into a news.
func (p *NewsPending) put(in *NewsIn) {
	in.Title, in.Dek, in.Body, in.Impact, in.Cover, in.Sources, in.Facts, in.LinkURL, in.StyleSkip =
		p.Title, p.Dek, p.Body, p.Impact, p.Cover, p.Sources, p.Facts, p.LinkURL, p.StyleSkip
	// a 修改稿 of before these were its own has none
	if p.Checks != nil {
		in.UsedAI, in.Checks = p.UsedAI, p.Checks
	}
}

func (p *NewsPending) words() []any {
	return []any{p.Title, p.Dek, p.Body, p.Impact, p.Cover, p.Sources, p.Facts, p.LinkURL, p.StyleSkip, p.UsedAI, p.Checks}
}

// sameWords: the two say the same.
func (p *NewsPending) sameWords(q *NewsPending) bool { return jsonSame(p.words(), q.words()) }

// same: the two are the same 修改稿, or both none.
func (p *NewsPending) same(q *NewsPending) bool {
	if p == nil || q == nil {
		return p == nil && q == nil
	}
	return jsonSame(p, q)
}

// newsSettingsMissing are the checks of what is not the words: where it
// goes, its section, its licence. They hold when the settings of a
// published news change; its words, and the boxes ticked for them, are
// checked at 更新.
func newsSettingsMissing(miss []string) []string {
	var out []string
	for _, k := range miss {
		if slices.Contains([]string{"where", "section", "license"}, k) {
			out = append(out, k)
		}
	}
	return out
}

// newsSettingsOf are the settings of a news, to tell a change of them.
func newsSettingsOf(in NewsIn) map[string]any {
	return map[string]any{"section_id": in.SectionID, "scope": in.Scope, "country": in.Country, "plaza_id": in.PlazaID, "weight": in.Weight,
		"pinned_until": in.PinnedUntil, "sensitive": in.Sensitive, "comment_mode": in.CommentMode, "comment_days": in.CommentDays, "push": in.Push,
		"topic_id": in.TopicID, "expires_at": in.ExpiresAt}
}

// NewsUpdateIn is "更新…": whether a fact changed (then the correction is
// written), and a note for the versions.
type NewsUpdateIn struct {
	FactChanged bool   `json:"fact_changed"`
	Correction  string `json:"correction"`
	Note        string `json:"note"`
	Rev         int    `json:"rev"`
}

var (
	errNewsNoPending   = Err(http.StatusConflict, "NO_PENDING", "nothing changed to update")
	errNewsPendingWait = Err(http.StatusConflict, "PENDING_REVIEW", "the change waits for a reviewer")
)

// UpdateNews puts a published news's 修改稿 out (§11.1). A fact changed is
// said in a correction at its end; in a news that is reviewed (its section,
// what it touches, a push) it goes to a reviewer first, and what is out
// stays meanwhile. The answer is "published" or "review".
func (a *App) UpdateNews(ctx context.Context, d NewsDesk, id int64, in NewsUpdateIn) (string, error) {
	in.Correction, in.Note = strings.TrimSpace(in.Correction), strings.TrimSpace(in.Note)
	switch {
	case runes(in.Correction) > 300 || runes(in.Note) > 300:
		return "", ErrValidation("the correction and the note are at most 300 characters")
	case in.FactChanged && in.Correction == "":
		return "", ErrValidation("a fact changed: say what in the correction")
	case !in.FactChanged:
		// only the writing changed: no correction
		in.Correction = ""
	}
	out := "published"
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case n.Status != "published":
			return errNewsState
		case !d.mayEdit(n):
			return errNewsMine
		case n.lockedBy(d.UserID) != 0:
			return a.errNewsLocked(ctx, tx, n)
		case n.Pending == nil:
			return errNewsNoPending
		case n.PendingReview:
			return errNewsPendingWait
		case in.Rev != 0 && in.Rev != n.Rev:
			return errNewsChanged(n)
		}
		merged, sec, err := a.newsPendingReady(ctx, tx, n)
		if err != nil {
			return err
		}
		if in.FactChanged && needsReview(merged, sec) {
			// a reviewer looks first; what is out stays
			out = "review"
			p := *n.Pending
			p.FactChanged, p.Correction, p.Note, p.AskedBy = true, in.Correction, in.Note, d.UserID
			pj, _ := json.Marshal(&p)
			if _, err := tx.Exec(ctx, `UPDATE news_articles SET pending=$2, pending_review=true, submitted_at=now(), submits=submits+1, review_note='',
				rev=rev+1, updated_at=now() WHERE id=$1`, id, pj); err != nil {
				return err
			}
			if err := newsVersionTx(ctx, tx, id, d.UserID, "submit", merged, true, in.Note); err != nil {
				return err
			}
			if err := newsNoteTx(ctx, tx, id, d.UserID, "submit", in.Correction); err != nil {
				return err
			}
			return adminAudit(ctx, tx, d.actor(), "news.submit", "news_article", id, map[string]any{"update": true, "correction": in.Correction})
		}
		return a.applyPendingTx(ctx, tx, d, n, merged, in.FactChanged, in.Correction, in.Note)
	})
	return out, err
}

// newsPendingReady is a published news with its 修改稿, checked as it would
// go out.
func (a *App) newsPendingReady(ctx context.Context, tx pgx.Tx, n *newsRow) (*NewsIn, *NewsSection, error) {
	merged := n.in()
	n.Pending.put(&merged)
	sec, err := newsSection(ctx, tx, n.SectionID)
	if err != nil {
		return nil, nil, err
	}
	var refs string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT text FROM news_refs WHERE article_id=$1), '')`, n.ID).Scan(&refs); err != nil {
		return nil, nil, err
	}
	lic, err := newsLicOf(ctx, tx, n.LicenseID)
	if err != nil {
		return nil, nil, err
	}
	if miss := newsMissing(&merged, sec, refs, lic); len(miss) > 0 {
		return nil, nil, errNewsNotReady(miss)
	}
	return &merged, sec, nil
}

// newsVersionTx keeps a news's words: what it said before an update, or
// what was sent to a reviewer.
func newsVersionTx(ctx context.Context, q Querier, id, by int64, kind string, w *NewsIn, factChanged bool, note string) error {
	body, _ := json.Marshal(w.Body)
	impact, _ := json.Marshal(w.Impact)
	sources, _ := json.Marshal(w.Sources)
	// one without a cover says so ("null"): NULL is a version of before covers
	// were kept, which leaves the cover alone when it is gone back to (review
	// d70f746 B28…-10)
	cover, _ := json.Marshal(w.Cover)
	_, err := q.Exec(ctx, `INSERT INTO news_versions (article_id, by_user, title, dek, body, impact, note, kind, fact_changed, cover, sources, link_url)
		VALUES ($1, nullif($2, 0), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		id, by, w.Title, w.Dek, body, impact, firstRunes(note, 300), kind, factChanged, cover, sources, w.LinkURL)
	return err
}

// applyPendingTx puts the 修改稿 out: what it said is kept as a version,
// the correction goes at its end, the search engines are told (modified_at).
func (a *App) applyPendingTx(ctx context.Context, tx pgx.Tx, d NewsDesk, n *newsRow, w *NewsIn, factChanged bool, correction, note string) error {
	was := n.in()
	if err := newsVersionTx(ctx, tx, n.ID, n.PendingByID, "update", &was, factChanged, firstNonEmpty(note, correction)); err != nil {
		return err
	}
	if correction != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO news_corrections (article_id, note, by_user) VALUES ($1,$2,$3)`, n.ID, correction, d.UserID); err != nil {
			return err
		}
	}
	changed := n.Title != w.Title || n.Dek != w.Dek || !jsonSame(n.Body, w.Body) || !jsonSame(n.Impact, w.Impact) || n.LinkURL != w.LinkURL
	body, _ := json.Marshal(w.Body)
	impact, _ := json.Marshal(w.Impact)
	sources, _ := json.Marshal(w.Sources)
	facts, _ := json.Marshal(w.Facts)
	skip, _ := json.Marshal(w.StyleSkip)
	checks, _ := json.Marshal(w.Checks)
	var cover []byte
	if w.Cover != nil {
		cover, _ = json.Marshal(w.Cover)
	}
	if _, err := tx.Exec(ctx, `UPDATE news_articles SET title=$2, dek=$3, body=$4, impact=$5, cover=$6, sources=$7, facts=$8, link_url=$9, style_skip=$10,
			search=$11, unconfirmed=$12, modified_at = CASE WHEN $13 THEN now() ELSE modified_at END,
			-- the translations readers asked for are of the old words
			tr = CASE WHEN $13 THEN '{}' ELSE tr END, used_ai=$14, checks=$15,
			pending=NULL, pending_by=NULL, pending_at=NULL, pending_review=false, rev=rev+1, updated_at=now()
		WHERE id=$1`, n.ID, w.Title, w.Dek, body, impact, cover, sources, facts, w.LinkURL, skip,
		strings.TrimSpace(w.Title+" "+w.Dek), newsUnconfirmed(ctx, tx, w.Sources), changed, w.UsedAI, checks); err != nil {
		return err
	}
	return adminAudit(ctx, tx, d.actor(), "news.edit", "news_article", n.ID, map[string]any{"correction": correction, "note": note, "fact_changed": factChanged})
}

// DiscardNewsPending throws the 修改稿 away: what is out stays.
func (a *App) DiscardNewsPending(ctx context.Context, d NewsDesk, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case !d.mayEdit(n):
			return errNewsMine
		case n.lockedBy(d.UserID) != 0:
			return a.errNewsLocked(ctx, tx, n)
		case n.Pending == nil:
			return errNewsNoPending
		}
		_, err = tx.Exec(ctx, `UPDATE news_articles SET pending=NULL, pending_by=NULL, pending_at=NULL, pending_review=false, rev=rev+1, updated_at=now()
			WHERE id=$1`, id)
		return err
	})
}

// RestoreNewsVersion makes a version the 修改稿 (§11.2): it goes out at 更新.
// rev is the save the page read: a 修改稿 it did not show is not written
// over (review d70f746 B25…-12); without one (0) none is.
func (a *App) RestoreNewsVersion(ctx context.Context, d NewsDesk, id, vid int64, rev int) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case n.Status != "published":
			return errNewsState
		case !d.mayEdit(n):
			return errNewsMine
		case n.lockedBy(d.UserID) != 0:
			return a.errNewsLocked(ctx, tx, n)
		case n.PendingReview:
			return errNewsPendingWait
		case rev != 0 && rev != n.Rev, rev == 0 && n.Pending != nil:
			return errNewsChanged(n)
		}
		// the version's words over what is out (its facts, the places let
		// be); new slices, so that what is out stays as it is
		was := n.liveWords()
		p := *was
		p.Body, p.Impact, p.Sources = nil, nil, append([]NewsSourceRef(nil), was.Sources...)
		var body, impact, cover, sources []byte
		var link *string // NULL: a version of before it was kept
		err = tx.QueryRow(ctx, `SELECT title, dek, body, impact, cover, sources, link_url FROM news_versions WHERE id=$1 AND article_id=$2 AND kind='update'`, vid, id).
			Scan(&p.Title, &p.Dek, &body, &impact, &cover, &sources, &link)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_ = json.Unmarshal(body, &p.Body)
		_ = json.Unmarshal(impact, &p.Impact)
		if len(cover) > 0 {
			p.Cover = nil
			_ = json.Unmarshal(cover, &p.Cover)
		}
		if len(sources) > 0 && string(sources) != "null" {
			p.Sources = nil
			_ = json.Unmarshal(sources, &p.Sources)
		}
		if link != nil {
			p.LinkURL = *link
		}
		p.fill()
		var pj []byte
		if !p.sameWords(was) {
			pj, _ = json.Marshal(&p)
		}
		if _, err = tx.Exec(ctx, `UPDATE news_articles SET pending=$2, pending_by = CASE WHEN $2::jsonb IS NULL THEN NULL ELSE $3::bigint END,
				pending_at = CASE WHEN $2::jsonb IS NULL THEN NULL ELSE now() END, rev=rev+1, updated_at=now()
			WHERE id=$1`, id, pj, d.UserID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.restore", "news_article", id, map[string]any{"version": vid, "over_draft": n.Pending != nil})
	})
}

// ---- 预览链接 (§9) ----

// NewsPreviewLinkOut is a link to a news as it will read, for 24 hours.
type NewsPreviewLinkOut struct {
	Path      string    `json:"path"`
	ExpiresAt time.Time `json:"expires_at"`
}

const newsPreviewFor = 24 * time.Hour

// NewsPreviewLink makes a link that shows the news, its 修改稿 if it has
// one, to someone not on the desk: read only, kept out of search engines,
// not counted as a read.
func (a *App) NewsPreviewLink(ctx context.Context, d NewsDesk, id int64) (*NewsPreviewLinkOut, error) {
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if n.Status == "removed" {
		return nil, errNewsRemoved
	}
	token := base64.RawURLEncoding.EncodeToString(randomBytes(18))
	out := &NewsPreviewLinkOut{Path: "/news/preview/" + token}
	if err := a.DB.QueryRow(ctx, `INSERT INTO news_preview_links (token, article_id, by_user, expires_at) VALUES ($1,$2,$3, now() + make_interval(secs => $4))
		RETURNING expires_at`, token, id, d.UserID, newsPreviewFor.Seconds()).Scan(&out.ExpiresAt); err != nil {
		return nil, err
	}
	return out, nil
}

// NewsPreview answers a preview link's news as its reader will see it.
func (a *App) NewsPreview(ctx context.Context, v NewsViewer, token string) (*NewsView, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT article_id FROM news_preview_links WHERE token=$1 AND expires_at > now()`, token).Scan(&id)
	if isNoRows(err) {
		return nil, Err(http.StatusGone, "PREVIEW_GONE", "this preview link has ended")
	}
	if err != nil {
		return nil, err
	}
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if n.Status == "removed" {
		return nil, errNewsGone
	}
	if n.Pending != nil {
		in := n.in()
		n.Pending.put(&in)
		n.Title, n.Dek, n.Body, n.Impact, n.Cover, n.Sources, n.LinkURL = in.Title, in.Dek, in.Body, in.Impact, in.Cover, in.Sources, in.LinkURL
		n.UsedAI = in.UsedAI
	}
	out, err := a.newsView(ctx, v, n)
	if err != nil {
		return nil, err
	}
	out.Preview = true
	if n.Status != "published" {
		// as if it went out now, or at its time: a draft with none was dated
		// the year 1 (review d70f746 B25…-14)
		out.PublishedAt = time.Now()
		if n.PublishAt != nil {
			out.PublishedAt = *n.PublishAt
		}
	}
	return out, nil
}
