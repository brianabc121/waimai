package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 新闻评论 (docs/NEWS_DESIGN.md §5.4, §6.7, Q7, Q8): signed-in customers
// comment, answer and like, under the community's rules (the gate, mutes,
// the word list, the model, reports), never as a store; each news says
// whether its comments are open, read first or off, and they close a week
// after it goes out. Editors answer as "河马新闻" (官方), pick up to three,
// hide one, and let out what waits.

const (
	// newsCommentsPerDay a customer writes under news (§5.4)
	newsCommentsPerDay = 50
	// newsPickedMax comments an editor picks for a news
	newsPickedMax = 3
	// newsRepliesShown answers shown under a comment before "展开"
	newsRepliesShown = 3
)

var errNewsCommentNotFound = Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")

// NewsComment is a comment as its readers see it.
type NewsComment struct {
	ID       int64     `json:"id"`
	ParentID int64     `json:"parent_id,omitempty"`
	Author   PostFace  `json:"author"` // kind customer, or editor (河马新闻, 官方)
	ReplyTo  string    `json:"reply_to,omitempty"`
	Body     string    `json:"body"`
	Lang     string    `json:"lang"`
	Status   string    `json:"status"`
	Picked   bool      `json:"picked,omitempty"`
	Likes    int       `json:"likes"`
	Liked    bool      `json:"liked,omitempty"`
	At       time.Time `json:"at"`
	Mine     bool      `json:"mine,omitempty"`
	// the answers under a comment: the first few, and how many in all
	Replies     []NewsComment `json:"replies,omitempty"`
	ReplyCount  int           `json:"reply_count,omitempty"`
	CustomerID  int64         `json:"-"`
	replyToID   int64
	replyWriter [2]int64 // editor, customer
}

// NewsCommentsPage is the comments of a news (效果图 03).
type NewsCommentsPage struct {
	Comment NewsCommentState `json:"comment"`
	Count   int              `json:"count"`
	Picked  []NewsComment    `json:"picked"`
	Items   []NewsComment    `json:"items"`
	More    bool             `json:"more"`
}

const newsCommentCols = `c.id, coalesce(c.parent_id, 0), coalesce(c.reply_to, 0), c.author, coalesce(c.customer_id, 0), c.body, c.lang, c.status,
	c.picked_at IS NOT NULL, c.likes, c.created_at`

func scanNewsComments(rows pgx.Rows) ([]NewsComment, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsComment, error) {
		var c NewsComment
		return c, r.Scan(&c.ID, &c.ParentID, &c.replyToID, &c.Author.Kind, &c.CustomerID, &c.Body, &c.Lang, &c.Status, &c.Picked, &c.Likes, &c.At)
	})
}

// newsCommentSeenSQL: what a reader ($2) sees of a news's comments: those
// out, and their own waiting or hidden (an editor's "隐藏" and a fold leave
// it to its author: review 5b80f72 B26-15); not of those they blocked or
// who blocked them, nor of an account switched off.
const newsCommentSeenSQL = `(c.status = 'published' OR (c.status IN ('checking', 'pending', 'folded') AND $2::bigint <> 0 AND c.customer_id = $2))
	AND (c.customer_id IS NULL OR NOT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = c.customer_id AND cp.off_at IS NOT NULL))
	AND ($2::bigint = 0 OR c.customer_id IS NULL OR c.customer_id = $2 OR NOT EXISTS (SELECT 1 FROM customer_blocks k
		WHERE (k.customer_id = $2 AND k.blocked_id = c.customer_id) OR (k.customer_id = c.customer_id AND k.blocked_id = $2)))`

// NewsComments reads the comments of a news: the editors' picks, then the
// first comments by heat (likes and answers, cooling with time) or the
// newest, each with its first answers (§5.4).
func (a *App) NewsComments(ctx context.Context, v NewsViewer, id int64, sort string, offset int) (*NewsCommentsPage, error) {
	n, err := loadNews(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	switch n.Status {
	case "published":
	case "removed":
		return nil, errNewsGone
	default:
		return nil, errNewsNotFound
	}
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	out := &NewsCommentsPage{Comment: n.commentState(), Count: n.Comments, Picked: []NewsComment{}, Items: []NewsComment{}}
	order := `c.id DESC`
	if sort != "new" {
		order = `(c.likes + 2 * (SELECT count(*) FROM news_comments r WHERE r.parent_id = c.id AND r.status = 'published'))
			/ power(extract(epoch FROM now() - c.created_at) / 3600 + 2, 1.5) DESC, c.id DESC`
	}
	var all []NewsComment
	if offset == 0 {
		rows, err := a.DB.Query(ctx, `SELECT `+newsCommentCols+` FROM news_comments c WHERE c.article_id = $1 AND c.picked_at IS NOT NULL
			AND c.status = 'published' AND `+newsCommentSeenSQL+` ORDER BY c.picked_at LIMIT $3`, id, v.CustomerID, newsPickedMax)
		if err != nil {
			return nil, err
		}
		if out.Picked, err = scanNewsComments(rows); err != nil {
			return nil, err
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT `+newsCommentCols+` FROM news_comments c WHERE c.article_id = $1 AND c.parent_id IS NULL
		AND `+newsCommentSeenSQL+` ORDER BY `+order+` LIMIT $3 OFFSET $4`, id, v.CustomerID, newsPageSize+1, offset)
	if err != nil {
		return nil, err
	}
	top, err := scanNewsComments(rows)
	if err != nil {
		return nil, err
	}
	if len(top) > newsPageSize {
		top, out.More = top[:newsPageSize], true
	}
	parents := make([]int64, 0, len(top))
	for _, c := range top {
		parents = append(parents, c.ID)
	}
	replies := map[int64][]NewsComment{}
	counts := map[int64]int{}
	if len(parents) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT `+newsCommentCols+`, count(*) OVER (PARTITION BY c.parent_id) FROM news_comments c
			WHERE c.parent_id = ANY($1) AND `+newsCommentSeenSQL+` ORDER BY c.parent_id, c.id`, parents, v.CustomerID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c NewsComment
			var total int
			if err := rows.Scan(&c.ID, &c.ParentID, &c.replyToID, &c.Author.Kind, &c.CustomerID, &c.Body, &c.Lang, &c.Status, &c.Picked, &c.Likes,
				&c.At, &total); err != nil {
				rows.Close()
				return nil, err
			}
			counts[c.ParentID] = total
			if len(replies[c.ParentID]) < newsRepliesShown {
				replies[c.ParentID] = append(replies[c.ParentID], c)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for i := range top {
		top[i].Replies, top[i].ReplyCount = replies[top[i].ID], counts[top[i].ID]
	}
	all = append(all, out.Picked...)
	all = append(all, top...)
	for _, c := range top {
		all = append(all, c.Replies...)
	}
	if err := a.dressNewsComments(ctx, v, all); err != nil {
		return nil, err
	}
	// dressNewsComments worked on copies: put the faces back where they are shown
	byID := map[int64]NewsComment{}
	for _, c := range all {
		byID[c.ID] = c
	}
	fill := func(list []NewsComment) {
		for i := range list {
			d := byID[list[i].ID]
			list[i].Author, list[i].ReplyTo, list[i].Liked, list[i].Mine = d.Author, d.ReplyTo, d.Liked, d.Mine
		}
	}
	fill(out.Picked)
	fill(top)
	for i := range top {
		fill(top[i].Replies)
	}
	out.Items = top
	return out, nil
}

// NewsCommentReplies reads all the answers under a comment ("展开 12 条回复").
func (a *App) NewsCommentReplies(ctx context.Context, v NewsViewer, commentID int64) ([]NewsComment, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+newsCommentCols+` FROM news_comments c JOIN news_articles n ON n.id = c.article_id
		WHERE c.parent_id = $1 AND n.status = 'published' AND `+newsCommentSeenSQL+` ORDER BY c.id LIMIT 500`, commentID, v.CustomerID)
	if err != nil {
		return nil, err
	}
	list, err := scanNewsComments(rows)
	if err != nil {
		return nil, err
	}
	return list, a.dressNewsComments(ctx, v, list)
}

// dressNewsComments puts the writers' faces, the names answered, and the
// reader's own likes on comments.
func (a *App) dressNewsComments(ctx context.Context, v NewsViewer, list []NewsComment) error {
	if len(list) == 0 {
		return nil
	}
	var people, ids, replyIDs []int64
	for _, c := range list {
		ids = append(ids, c.ID)
		if c.CustomerID != 0 {
			people = append(people, c.CustomerID)
		}
		if c.replyToID != 0 {
			replyIDs = append(replyIDs, c.replyToID)
		}
	}
	replyWho := map[int64]int64{} // comment → customer (0: the editors)
	if len(replyIDs) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT id, coalesce(customer_id, 0) FROM news_comments WHERE id = ANY($1)`, replyIDs)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, c int64
			if err := rows.Scan(&id, &c); err != nil {
				rows.Close()
				return err
			}
			replyWho[id] = c
			if c != 0 {
				people = append(people, c)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	faces, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return err
	}
	liked := map[int64]bool{}
	if v.CustomerID != 0 {
		rows, err := a.DB.Query(ctx, `SELECT comment_id FROM news_comment_likes WHERE customer_id=$1 AND comment_id = ANY($2)`, v.CustomerID, ids)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range got {
			liked[id] = true
		}
	}
	editor := PostFace{Kind: "editor", Name: newsPublisher, NameEn: newsPublisherEn}
	for i := range list {
		c := &list[i]
		if c.Author.Kind == "editor" {
			c.Author = editor
		} else {
			c.Author = faces[c.CustomerID]
		}
		if who, ok := replyWho[c.replyToID]; ok {
			if who == 0 {
				c.ReplyTo = newsPublisher
			} else {
				c.ReplyTo = faces[who].Name
			}
		}
		c.Liked = liked[c.ID]
		c.Mine = v.CustomerID != 0 && c.CustomerID == v.CustomerID
	}
	return nil
}

// newsReplyPlace finds where an answer goes: under the comment at the top
// of its thread (one level), naming the one answered.
func newsReplyPlace(ctx context.Context, tx pgx.Tx, articleID, replyTo, customerID int64) (parent, to *int64, err error) {
	if replyTo == 0 {
		return nil, nil, nil
	}
	var p, who *int64
	var status string
	err = tx.QueryRow(ctx, `SELECT parent_id, status, customer_id FROM news_comments WHERE id=$1 AND article_id=$2`, replyTo, articleID).Scan(&p, &status, &who)
	if isNoRows(err) || err == nil && status != "published" {
		return nil, nil, errNewsCommentNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	// a customer's reply to one who blocked them, or whom they blocked: the
	// one replied to does not see it and would be told of it (review
	// 5b80f72 B26-8)
	if customerID != 0 && who != nil && *who != customerID {
		blocked, err := blockedEither(ctx, tx, customerID, *who)
		if err != nil {
			return nil, nil, err
		}
		if blocked {
			return nil, nil, errNewsCommentNotFound
		}
	}
	if p == nil {
		p = &replyTo
	}
	return p, &replyTo, nil
}

var errNewsCommentsClosed = Err(http.StatusConflict, "COMMENTS_CLOSED", "the comments of this news are closed")

// AddNewsComment writes a customer's comment under a news (§5.4): the
// community's gate, pace and words; a news whose comments are read first
// holds it for the platform ("审核中，只有你看得到").
func (a *App) AddNewsComment(ctx context.Context, customerID, articleID int64, in CommentIn) (*SavedComment, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return nil, err
	}
	out := &SavedComment{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, articleID, true)
		if err != nil {
			return err
		}
		switch {
		case n.Status == "removed":
			return errNewsGone
		case n.Status != "published":
			return errNewsNotFound
		case !n.commentState().Open:
			return errNewsCommentsClosed
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "news_comment", articleID)
		if err != nil {
			return err
		}
		// an account of the platform: whom it may answer and how often
		// (docs/OPS_API_DESIGN.md YY27–YY30), under the news's lock
		if w.ops {
			if err := opsNewsCommentRoom(ctx, tx, customerID, articleID, in.ReplyTo); err != nil {
				return err
			}
		}
		switch {
		case chk.Contact != "":
			return errContact(chk.Contact)
		case chk.Block:
			return errBlocked(chk.BlockRule)
		case chk.Rude && !in.Anyway:
			return errKindness
		}
		parent, to, err := newsReplyPlace(ctx, tx, articleID, in.ReplyTo, customerID)
		if err != nil {
			return err
		}
		key := sameKey(in.Body, commentSameLeast)
		seen, err := seenBefore(ctx, tx, key, 0)
		if err != nil {
			return err
		}
		dupe := key != "" && seen >= rules.SameCount-1
		first := n.CommentMode == "review"
		held := chk.Held || chk.Rude || w.level(rules) == "limited" || dupe || w.heldNoOrder(rules) || first
		status := "published"
		switch {
		case held:
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		if err := tx.QueryRow(ctx, `INSERT INTO news_comments (article_id, parent_id, reply_to, author, customer_id, body, lang, status, held, same_key)
			VALUES ($1,$2,$3,'customer',$4,$5,$6,$7,$8,$9) RETURNING id`, articleID, parent, to, customerID, in.Body, in.Lang, status, held, key).
			Scan(&out.ID); err != nil {
			return err
		}
		out.Status = status
		if held {
			src := "prereview"
			switch {
			case chk.Held || chk.Rude:
				src = "words"
			case dupe:
				src = "dupe"
			case first && !w.heldNoOrder(rules) && w.level(rules) != "limited":
				src = "news_review"
			}
			if _, err := openCase(ctx, tx, caseIn{Kind: "news_comment", ID: out.ID, CustomerID: customerID, Source: src, Priority: 2, Words: chk.Hits}); err != nil {
				return err
			}
			// held only because the news reads its comments first: the
			// news' editors read it, the model does not (its "ai" on the
			// case would leave it to the platform; review 5b80f72 B26-2)
			if a.aiReviewOn(rules) && src != "news_review" {
				return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "news_comment", ID: out.ID})
			}
			return nil
		}
		if status == "checking" {
			return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "news_comment", ID: out.ID})
		}
		return a.newsCommentOut(ctx, tx, rules, out.ID, true)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// recountNewsComments keeps a news's count of the comments that are out.
// (an answer counts while the comment it is under shows: one under a
// comment deleted, folded or taken down shows nowhere, and goes with it at
// the clean-up; review 5b80f72 B26-10)
func recountNewsComments(ctx context.Context, q Querier, articleID int64) error {
	_, err := q.Exec(ctx, `UPDATE news_articles SET comments = (SELECT count(*) FROM news_comments c WHERE c.article_id=$1 AND c.status='published'
			AND (c.parent_id IS NULL OR EXISTS (SELECT 1 FROM news_comments p WHERE p.id = c.parent_id AND p.status = 'published')))
		WHERE id=$1`, articleID)
	return err
}

// newsCommentOut is a comment going out straight away: counted, the one it
// answers told, one in ten looked at afterwards.
func (a *App) newsCommentOut(ctx context.Context, tx pgx.Tx, rules CommunityRules, id int64, sample bool) error {
	t, err := a.loadTarget(ctx, tx, "news_comment", id, false)
	if err != nil {
		return err
	}
	if err := recountNewsComments(ctx, tx, t.PostID); err != nil {
		return err
	}
	if sample && t.CustomerID != 0 && sampled(rules) {
		if _, err := openCase(ctx, tx, caseIn{Kind: "news_comment", ID: id, CustomerID: t.CustomerID, Source: "sample", Priority: 3}); err != nil {
			return err
		}
	}
	return a.newsCommentNotices(ctx, tx, id)
}

// newsCommentNotices tells a customer someone answered them: one message a
// news an hour, however many.
func (a *App) newsCommentNotices(ctx context.Context, tx pgx.Tx, id int64) error {
	// once a comment (review 5b80f72 B24-20)
	if tag, err := tx.Exec(ctx, `UPDATE news_comments SET noticed_at=now() WHERE id=$1 AND noticed_at IS NULL`, id); err != nil || tag.RowsAffected() == 0 {
		return err
	}
	var articleID, writer, replyTo int64
	var author string
	if err := tx.QueryRow(ctx, `SELECT c.article_id, coalesce(c.customer_id, 0), c.author,
			coalesce((SELECT r.customer_id FROM news_comments r WHERE r.id = c.reply_to AND r.status = 'published'), 0)
		FROM news_comments c WHERE c.id=$1`, id).Scan(&articleID, &writer, &author, &replyTo); err != nil {
		return err
	}
	if replyTo == 0 || replyTo == writer {
		return nil
	}
	if writer != 0 {
		if blocked, err := blockedEither(ctx, tx, writer, replyTo); err != nil || blocked {
			return err
		}
	}
	name := newsPublisher
	if author == "customer" {
		f, err := customerFaces(ctx, tx, []int64{writer})
		if err != nil {
			return err
		}
		name = f[writer].Name
	}
	link := fmt.Sprintf("/news/%d", articleID)
	tag, err := tx.Exec(ctx, `UPDATE customer_messages SET msg_args = msg_args || '{"more":"1"}', created_at = now()
		WHERE customer_id=$1 AND kind='community' AND msg_key='nw.reply' AND link=$2 AND read_at IS NULL AND created_at > now() - interval '1 hour'`,
		replyTo, link)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	return tell(ctx, tx, replyTo, Message{Kind: "community", Title: fmt.Sprintf("%s 回复了你的新闻评论", name),
		TitleEn: fmt.Sprintf("%s answered your comment on a news", name), Link: link, Key: "nw.reply", Args: map[string]string{"name": name}})
}

// DeleteMyNewsComment takes down a customer's own comment, at any time.
func (a *App) DeleteMyNewsComment(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, "news_comment", id, true)
		if err == ErrNotFound || err == nil && (t.CustomerID != customerID || t.Status == "deleted" || t.Status == "removed") {
			return errNewsCommentNotFound
		}
		if err != nil {
			return err
		}
		if err := setTargetStatus(ctx, tx, t, "deleted"); err != nil {
			return err
		}
		return a.contentGone(ctx, tx, "news_comment", id, "作者已删除")
	})
}

// LikeNewsComment puts or takes a customer's like on a comment.
func (a *App) LikeNewsComment(ctx context.Context, customerID, id int64, on bool) (int, error) {
	var n int
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var status, articleStatus string
		var writer int64
		err := tx.QueryRow(ctx, `SELECT c.status, n.status, coalesce(c.customer_id, 0) FROM news_comments c JOIN news_articles n ON n.id = c.article_id
			WHERE c.id=$1 FOR UPDATE OF c`, id).Scan(&status, &articleStatus, &writer)
		if isNoRows(err) || err == nil && (status != "published" || articleStatus != "published") && on {
			return errNewsCommentNotFound
		}
		if err != nil {
			return err
		}
		if on {
			if writer != 0 && writer != customerID {
				var blocked bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
					writer, customerID).Scan(&blocked); err != nil {
					return err
				}
				if blocked {
					return errNewsCommentNotFound
				}
			}
			if err := newsPace(ctx, tx, customerID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO news_comment_likes (comment_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, customerID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if _, err := tx.Exec(ctx, `UPDATE news_comments SET likes = likes + 1 WHERE id=$1`, id); err != nil {
					return err
				}
			}
		} else {
			tag, err := tx.Exec(ctx, `DELETE FROM news_comment_likes WHERE comment_id=$1 AND customer_id=$2`, id, customerID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if _, err := tx.Exec(ctx, `UPDATE news_comments SET likes = greatest(likes - 1, 0) WHERE id=$1`, id); err != nil {
					return err
				}
			}
		}
		return tx.QueryRow(ctx, `SELECT likes FROM news_comments WHERE id=$1`, id).Scan(&n)
	})
	return n, err
}

// ---- the editors' side (§6.7) ----

// NewsDeskComment is a comment as the editors see it: whatever its state,
// and why it waits.
type NewsDeskComment struct {
	NewsComment
	Held    bool     `json:"held"`
	Sources []string `json:"sources,omitempty"`
	CaseID  int64    `json:"case_id,omitempty"`
	Reports int      `json:"reports,omitempty"`
	Editor  string   `json:"editor,omitempty"`
}

// NewsDeskComments lists a news's comments for the editors: the waiting
// first, then the newest; status picks one state.
func (a *App) NewsDeskComments(ctx context.Context, d NewsDesk, articleID int64, status string) ([]NewsDeskComment, error) {
	// what writers deleted is theirs, never on the desk: not a status to ask
	// for (review 5b80f72 B26-14)
	if status != "" && !slices.Contains([]string{"checking", "pending", "published", "folded", "removed"}, status) {
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+newsCommentCols+`, c.held, coalesce(m.sources, '{}'), coalesce(m.id, 0),
			(SELECT count(*) FROM content_reports r WHERE r.target_kind = 'news_comment' AND r.target_id = c.id),
			coalesce(e.name, u.display_name, '')
		FROM news_comments c LEFT JOIN moderation_cases m ON m.target_kind = 'news_comment' AND m.target_id = c.id AND m.status = 'open'
			LEFT JOIN news_editors e ON e.user_id = c.editor_id LEFT JOIN users u ON u.id = c.editor_id
		WHERE c.article_id = $1 AND ($2 = '' OR c.status = $2) AND c.status <> 'deleted'
		ORDER BY c.status = 'pending' DESC, c.id DESC LIMIT 500`, articleID, status)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NewsDeskComment, error) {
		var c NewsDeskComment
		return c, r.Scan(&c.ID, &c.ParentID, &c.replyToID, &c.Author.Kind, &c.CustomerID, &c.Body, &c.Lang, &c.Status, &c.Picked, &c.Likes, &c.At,
			&c.Held, &c.Sources, &c.CaseID, &c.Reports, &c.Editor)
	})
	if err != nil {
		return nil, err
	}
	plain := make([]NewsComment, len(list))
	for i := range list {
		plain[i] = list[i].NewsComment
	}
	if err := a.dressNewsComments(ctx, NewsViewer{}, plain); err != nil {
		return nil, err
	}
	for i := range list {
		list[i].NewsComment = plain[i]
	}
	return list, nil
}

// ReplyNewsCommentIn is an editor's answer, as 河马新闻.
type ReplyNewsCommentIn struct {
	Body    string `json:"body"`
	ReplyTo int64  `json:"reply_to"`
}

// ReplyNews writes as 河马新闻 under a news, or in answer to a comment: out
// at once, shown with the official mark (§5.4).
func (a *App) ReplyNews(ctx context.Context, d NewsDesk, articleID int64, in ReplyNewsCommentIn) (int64, error) {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" || runes(in.Body) > 1000 {
		return 0, ErrValidation("an answer is 1 to 1000 characters")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		n, err := loadNews(ctx, tx, articleID, true)
		if err != nil {
			return err
		}
		if n.Status != "published" {
			return errNewsState
		}
		parent, to, err := newsReplyPlace(ctx, tx, articleID, in.ReplyTo, 0)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO news_comments (article_id, parent_id, reply_to, author, editor_id, body, lang, status)
			VALUES ($1,$2,$3,'editor',$4,$5,'zh','published') RETURNING id`, articleID, parent, to, d.UserID, in.Body).Scan(&id); err != nil {
			return err
		}
		if err := recountNewsComments(ctx, tx, articleID); err != nil {
			return err
		}
		if err := a.newsCommentNotices(ctx, tx, id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.reply", "news_comment", id, map[string]any{"news": articleID})
	})
	return id, err
}

// newsDeskComment locks a comment of a news for the editors.
func newsDeskComment(ctx context.Context, tx pgx.Tx, articleID, id int64) (*modTarget, error) {
	t, err := readTarget(ctx, tx, "news_comment", id, true)
	if err == ErrNotFound || err == nil && t.PostID != articleID {
		return nil, errNewsCommentNotFound
	}
	return t, err
}

// PickNewsComment puts a comment among the editors' picks, or takes it out (at most three a news).
func (a *App) PickNewsComment(ctx context.Context, d NewsDesk, articleID, id int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := newsDeskComment(ctx, tx, articleID, id)
		if err != nil {
			return err
		}
		if !on {
			_, err := tx.Exec(ctx, `UPDATE news_comments SET picked_at=NULL WHERE id=$1`, id)
			return err
		}
		if t.Status != "published" {
			return errNewsState
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM news_comments WHERE article_id=$1 AND picked_at IS NOT NULL AND status='published' AND id <> $2`,
			articleID, id).Scan(&n); err != nil {
			return err
		}
		if n >= newsPickedMax {
			return Err(http.StatusConflict, "PICKED_FULL", fmt.Sprintf("a news has at most %d picked comments", newsPickedMax))
		}
		tag, err := tx.Exec(ctx, `UPDATE news_comments SET picked_at=now() WHERE id=$1 AND picked_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 && t.CustomerID != 0 {
			if err := tell(ctx, tx, t.CustomerID, Message{Kind: "community", Title: "你的新闻评论被编辑精选了", TitleEn: "The editors picked your comment",
				Body: "“" + cutText(oneLine(t.Body), 60) + "”", BodyEn: "“" + cutText(oneLine(t.Body), 60) + "”",
				Link: fmt.Sprintf("/news/%d", articleID), Key: "nw.picked", Args: map[string]string{"excerpt": cutText(oneLine(t.Body), 60)}}); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, d.actor(), "news.pick", "news_comment", id, nil)
	})
}

var errNewsCommentPlatform = Err(http.StatusForbidden, "NEWS_COMMENT_PLATFORM",
	"this comment waits for the platform's community team (reported, caught words or a new account)")

// ApproveNewsComment lets out a comment that waits: its case is closed as "keep".
func (a *App) ApproveNewsComment(ctx context.Context, d NewsDesk, articleID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := newsDeskComment(ctx, tx, articleID, id)
		if err != nil {
			return err
		}
		if t.Status != "pending" && t.Status != "checking" && t.Status != "folded" {
			return errNewsState
		}
		// An editor lets out what waits because the news reviews its
		// comments first; what readers reported, the words caught, a new
		// account's first ones and the AI's are the platform's community
		// team's (docs/SECURITY_REVIEW_NEW_MODULES.md R24).
		if !d.Admin {
			var others bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_cases WHERE target_kind='news_comment' AND target_id=$1
				AND status='open' AND NOT (sources <@ ARRAY['news_review']::text[]))`, id).Scan(&others); err != nil {
				return err
			}
			if t.Status != "pending" || others {
				return errNewsCommentPlatform
			}
		}
		wasFolded := t.Status == "folded"
		if err := a.contentOut(ctx, tx, t); err != nil {
			return err
		}
		if wasFolded {
			if err := a.noticeRestored(ctx, tx, t); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$2, decision='keep', note='新闻编辑放行'
			WHERE target_kind='news_comment' AND target_id=$1 AND status='open'`, id, d.UserID); err != nil {
			return err
		}
		if err := a.tellReporters(ctx, tx, "news_comment", id, "kept"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.comment_ok", "news_comment", id, nil)
	})
}

// HideNewsComment hides a comment under a news (an editor's own answer is
// deleted): the writer still sees it; nothing is counted against them —
// that is the platform's, in the community's queue (§6.10).
func (a *App) HideNewsComment(ctx context.Context, d NewsDesk, articleID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := newsDeskComment(ctx, tx, articleID, id)
		if err != nil {
			return err
		}
		if t.Status == "deleted" || t.Status == "removed" || t.Status == "folded" {
			return nil
		}
		status := "folded"
		if t.Author == "editor" {
			status = "deleted"
		}
		if err := setTargetStatus(ctx, tx, t, status); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_comments SET picked_at=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$2, note='新闻编辑隐藏'
			WHERE target_kind='news_comment' AND target_id=$1 AND status='open'`, id, d.UserID); err != nil {
			return err
		}
		if err := a.tellReporters(ctx, tx, "news_comment", id, "removed"); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.comment_hide", "news_comment", id, nil)
	})
}

// ---- the community's side: a comment of a news as a case (moderation.go) ----

// loadNewsCommentTarget reads a comment of a news for the platform; PostID is its news.
func loadNewsCommentTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	return q.QueryRow(ctx, `SELECT c.status, c.held, c.author, coalesce(c.customer_id, 0), c.article_id, c.body, c.created_at
		FROM news_comments c WHERE c.id=$1`+forUpdate, t.ID).Scan(&t.Status, &t.Held, &t.Author, &t.CustomerID, &t.PostID, &t.Body, &t.At)
}

// setNewsCommentStatus moves a comment of a news, and counts its news's comments again.
func setNewsCommentStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	extra := ""
	switch status {
	case "published":
		extra = ", held=false, gone_at=NULL"
	case "removed", "deleted":
		extra = ", gone_at=now(), picked_at=NULL"
	}
	if _, err := q.Exec(ctx, `UPDATE news_comments SET status=$2`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	t.Status = status
	return recountNewsComments(ctx, q, t.PostID)
}

// newsModContent reads a comment of a news for the platform's queue.
func (a *App) newsModContent(ctx context.Context, id int64, out *ModContent) (int64, error) {
	var customerID int64
	var author string
	err := a.DB.QueryRow(ctx, `SELECT c.status, c.body, c.lang, c.created_at, coalesce(c.customer_id, 0), c.author, c.article_id, n.title
		FROM news_comments c JOIN news_articles n ON n.id = c.article_id WHERE c.id=$1`, id).
		Scan(&out.Status, &out.Body, &out.Lang, &out.At, &customerID, &author, &out.PostID, &out.PostBody)
	if isNoRows(err) {
		out.Gone = true
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	out.Link = fmt.Sprintf("/news/%d", out.PostID)
	if author == "editor" {
		out.Author = PostFace{Kind: "editor", Name: newsPublisher, NameEn: newsPublisherEn}
	}
	return customerID, nil
}

// modTable is the table of a post's or a comment's words; "" for the other kinds.
func modTable(kind string) string {
	return map[string]string{"post": "posts", "comment": "post_comments", "news_comment": "news_comments"}[kind]
}

// newsReservedNames are in no customer's name: the news and its editors
// speak under them (§5.4, §10), and a name with them would pass for theirs.
var newsReservedNames = []string{"河马新闻", "河馬新聞", "官方", "编辑部", "編輯部", "hipponews"}

var errNameReserved = Err(http.StatusUnprocessableEntity, "NAME_RESERVED", "this name is kept for the platform")

// checkReservedName refuses a customer's name that passes for the news's or the platform's.
func checkReservedName(name string) error {
	n := normText(name)
	for _, r := range newsReservedNames {
		if strings.Contains(n, r) {
			return errNameReserved
		}
	}
	return nil
}
