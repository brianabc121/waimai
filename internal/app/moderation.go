package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The platform's side of the community (docs/FEED_PLAZA_DESIGN.md §11): one
// queue of cases (what was held before going out, what the model doubts,
// what was reported, a random tenth), the decisions (keep, remove, severe,
// mute, clean up), the notices that tell the writer why and how to appeal,
// the one appeal, the word list and the numbers of the community.
//
// The model never takes down what is out (§11.2): it holds what is waiting
// and puts the rest in the queue; removing and muting are a person's.

// ---- cases ----

// caseIn is a reason to look at a post, a comment or a person.
type caseIn struct {
	Kind       string // post, comment, person
	ID         int64
	CustomerID int64
	BranchID   int64
	// Source: prereview, ai, report, sample, words, rescan
	Source   string
	Priority int
	Words    []string
	// Score is what a report adds (§11.3)
	Score float64
}

// openCase opens the target's case, or adds the reason to the one open: a
// post has one case however many reasons it has, at the most urgent of them.
func openCase(ctx context.Context, q Querier, in caseIn) (int64, error) {
	words := in.Words
	if words == nil {
		words = []string{}
	}
	var id int64
	err := q.QueryRow(ctx, `INSERT INTO moderation_cases (target_kind, target_id, customer_id, branch_id, sources, priority, hit_words, report_score)
		VALUES ($1,$2,nullif($3,0),nullif($4,0),ARRAY[$5::text],$6,$7,$8)
		ON CONFLICT (target_kind, target_id) WHERE status = 'open' DO UPDATE SET
			sources = CASE WHEN $5 = ANY(moderation_cases.sources) THEN moderation_cases.sources ELSE moderation_cases.sources || $5::text END,
			priority = least(moderation_cases.priority, EXCLUDED.priority),
			hit_words = coalesce((SELECT array_agg(DISTINCT w) FROM unnest(moderation_cases.hit_words || EXCLUDED.hit_words) w), '{}'),
			report_score = moderation_cases.report_score + EXCLUDED.report_score
		RETURNING id`, in.Kind, in.ID, in.CustomerID, in.BranchID, in.Source, in.Priority, words, in.Score).Scan(&id)
	return id, err
}

// modTarget is a post or a comment as the platform handles it.
type modTarget struct {
	Kind       string
	ID         int64
	Status     string
	Held       bool
	neverOut   bool   // a store's post taken down before it went out
	Author     string // brand, customer
	CustomerID int64
	BranchID   int64 // the store of a brand's post or answer
	BrandID    int64
	PostID     int64 // a comment's post
	// Market: a message of a listing's conversation (its PostID is the conversation)
	Market bool
	// House: a message of a home's conversation (homes_contact.go; PostID is the conversation)
	House bool
	// DM: a message of two group mates' private chat (dm.go; PostID is the chat)
	DM bool
	// Yp: a message of a 黄页 entry's conversation (yp_ask.go; PostID is the conversation)
	Yp bool
	// Ops: a message of an account of the platform's private chat (ops_chat.go; PostID is the chat)
	Ops bool
	// Own: a group customers made, or a message in one (owngroups_guard.go);
	// a group's CustomerID is then its owner
	Own   bool
	Body  string
	Media []PostMedia
	At    time.Time
	// hint: what the app itself knows of it, for the model that checks it
	hint string
	// sealed: a message's words, kept sealed in its table (chat_seal.go)
	sealed      []byte
	sealedTable string
	// reco: what the model said a post is about, in the call that checked it
	// (reco_tags.go)
	reco *aiTagging
}

// loadTarget reads what is reported or looked at, a message's words opened.
func (a *App) loadTarget(ctx context.Context, q Querier, kind string, id int64, lock bool) (*modTarget, error) {
	t, err := readTarget(ctx, q, kind, id, lock)
	if err == nil && len(t.sealed) > 0 {
		t.Body = a.words(ctx, t.sealedTable, t.ID, t.Body, t.sealed)
	}
	return t, err
}

// modPostBodySQL is what is looked at of a post: its words, and an entry of
// the directory's with its website and address, shown on its page and in no
// other text looked at (review bea0966 B52a-14).
const modPostBodySQL = `concat_ws(E'\n', body, (SELECT nullif(e.website, '') FROM yp_entries e WHERE e.id = yp_id),
				(SELECT nullif(e.address, '') FROM yp_entries e WHERE e.id = yp_id AND e.place_mode = 'shop'))`

// commentBranchSQL is the store that wrote a comment c, 0 for a customer's:
// its brand's, also under a post that is no store's, as a customer's meetup
// at the store (review d70f746 B24-9: it could not take back its own reply).
const commentBranchSQL = `CASE WHEN c.author = 'brand' THEN coalesce((SELECT br.branch_id FROM brands br WHERE br.id = c.brand_id), 0) ELSE 0 END`

func readTarget(ctx context.Context, q Querier, kind string, id int64, lock bool) (*modTarget, error) {
	t := &modTarget{Kind: kind, ID: id, Media: []PostMedia{}}
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE"
	}
	var err error
	switch kind {
	case "post":
		var media []byte
		err = q.QueryRow(ctx, `SELECT status, held, author, coalesce(customer_id, 0), coalesce(branch_id, 0), coalesce(brand_id, 0), id,
			`+modPostBodySQL+`, media, created_at, never_out FROM posts WHERE id=$1`+forUpdate, id).
			Scan(&t.Status, &t.Held, &t.Author, &t.CustomerID, &t.BranchID, &t.BrandID, &t.PostID, &t.Body, &media, &t.At, &t.neverOut)
		if err == nil {
			_ = json.Unmarshal(media, &t.Media)
		}
	case "person": // a customer's name and picture, the line and the cover of their page
		var cover string
		err = q.QueryRow(ctx, `SELECT concat_ws(E'\n', c.nickname, nullif(p.bio, '')), coalesce(p.cover, ''), c.created_at
			FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1 AND c.closed_at IS NULL`+forUpdate+map[bool]string{true: " OF c", false: ""}[lock], id).
			Scan(&t.Body, &cover, &t.At)
		t.Status, t.Author, t.CustomerID = "published", "customer", id
		if err == nil && cover != "" {
			t.Media = []PostMedia{{T: "image", URL: cover}}
		}
	case "comment":
		err = q.QueryRow(ctx, `SELECT c.status, c.held, c.author, coalesce(c.customer_id, 0), `+commentBranchSQL+`,
			coalesce(c.brand_id, 0), c.post_id, c.body, c.created_at
			FROM post_comments c JOIN posts p ON p.id = c.post_id WHERE c.id=$1`+forUpdate+map[bool]string{true: " OF c", false: ""}[lock], id).
			Scan(&t.Status, &t.Held, &t.Author, &t.CustomerID, &t.BranchID, &t.BrandID, &t.PostID, &t.Body, &t.At)
	case "gmsg":
		// a message of a customer group (docs/CUSTOMER_GROUP_DESIGN.md §12.3); PostID is its group
		var image, video string
		var sec, w, h int
		// (a grey line of an own group is nobody's words)
		err = q.QueryRow(ctx, `SELECT m.status, m.status = 'pending', CASE WHEN m.author = 'staff' THEN 'brand' ELSE 'customer' END,
				coalesce(m.customer_id, 0), coalesce(g.branch_id, 0), coalesce(g.brand_id, 0), m.group_id, m.body, m.image, m.created_at, m.sealed, g.kind = 'own',
				m.video, coalesce(f.sec, 0), coalesce(f.width, 0), coalesce(f.height, 0)
			FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id LEFT JOIN chat_media f ON m.video <> '' AND f.token = m.video
			WHERE m.id=$1 AND m.kind <> 'sys'`+forUpdate+map[bool]string{true: " OF m", false: ""}[lock], id).
			Scan(&t.Status, &t.Held, &t.Author, &t.CustomerID, &t.BranchID, &t.BrandID, &t.PostID, &t.Body, &image, &t.At, &t.sealed, &t.Own,
				&video, &sec, &w, &h)
		t.sealedTable = "chat_group_messages"
		if err == nil && image != "" {
			t.Media = []PostMedia{{T: "image", URL: groupImagePath + image}}
		}
		if err == nil && video != "" {
			// a group's video (videos_group.go): the platform opens it once it looks at the message
			t.Media = []PostMedia{{T: "video", URL: chatMediaPath + video, Poster: chatMediaPath + video + "/poster", W: w, H: h, Secs: sec}}
		}
	case "group":
		// a customer group itself: its name, introduction and notice; one
		// customers made is its owner's
		err = q.QueryRow(ctx, `SELECT CASE WHEN status = 'active' THEN 'published' ELSE 'removed' END, false,
				CASE WHEN kind = 'own' THEN 'customer' ELSE 'brand' END, coalesce(owner_id, 0), coalesce(branch_id, 0), coalesce(brand_id, 0), id,
				concat_ws(E'\n', name, nullif(intro, ''), nullif(notice, '')), created_at, kind = 'own'
			FROM chat_groups WHERE id=$1`+forUpdate, id).
			Scan(&t.Status, &t.Held, &t.Author, &t.CustomerID, &t.BranchID, &t.BrandID, &t.PostID, &t.Body, &t.At, &t.Own)
	case "job": // hire_mod.go
		err = loadJobTarget(ctx, q, t, forUpdate)
	case "deal":
		err = loadDealTarget(ctx, q, t, forUpdate+map[bool]string{true: " OF m", false: ""}[lock])
	case "listing": // market_mod.go
		err = loadListingTarget(ctx, q, t, forUpdate)
	case "house": // homes_admin.go
		err = loadHouseTarget(ctx, q, t, forUpdate)
	case "house_want": // homes_wants.go
		err = loadHouseWantTarget(ctx, q, t, forUpdate)
	case "review": // market_more.go
		err = loadReviewTarget(ctx, q, t, forUpdate)
	case "news_comment": // news_comments.go
		err = loadNewsCommentTarget(ctx, q, t, forUpdate)
	default:
		return nil, ErrValidation("unknown kind")
	}
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return t, err
}

// recountComments keeps a post's count of the comments that are out.
func recountComments(ctx context.Context, q Querier, postID int64) error {
	_, err := q.Exec(ctx, `UPDATE posts SET comments = (SELECT count(*) FROM post_comments WHERE post_id=$1 AND status='published') WHERE id=$1`, postID)
	return err
}

// setTargetStatus moves a post or a comment: out again, hidden, taken down.
func setTargetStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	switch t.Kind {
	case "gmsg":
		return setGroupMsgStatus(ctx, q, t, status)
	case "group":
		return setGroupStatus(ctx, q, t, status)
	case "job", "deal":
		return setHireStatus(ctx, q, t, status)
	}
	if t.Kind == "listing" {
		return setListingStatus(ctx, q, t, status)
	}
	if t.Kind == "house" {
		return setHouseStatus(ctx, q, t, status)
	}
	if t.Kind == "house_want" {
		return setHouseWantStatus(ctx, q, t, status)
	}
	if t.Kind == "review" {
		return setReviewStatus(ctx, q, t, status)
	}
	if t.Kind == "news_comment" {
		return setNewsCommentStatus(ctx, q, t, status)
	}
	table := map[string]string{"post": "posts", "comment": "post_comments"}[t.Kind]
	if table == "" {
		return nil // a person stays; their name and picture are what is taken down (takeDownPerson)
	}
	extra := ""
	switch status {
	case "published":
		extra = ", held=false, gone_at=NULL"
		if t.Kind == "post" {
			extra += ", never_out=false"
		}
	case "removed", "deleted":
		extra = ", gone_at=now()"
		if t.Kind == "post" {
			extra += ", pinned_at=NULL, never_out = never_out OR " + postWaitsSQL
		}
	}
	if _, err := q.Exec(ctx, `UPDATE `+table+` SET status=$2`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	t.Status = status
	if t.Kind == "comment" {
		return recountComments(ctx, q, t.PostID)
	}
	return nil
}

// ---- the model ----

type communityReviewJob struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

// aiPic is a picture as the model is given it: no longer than the rules say
// (AIPicSide), since what it costs grows with its size and what breaks a
// rule shows at a smaller one (docs/FEED_PLAZA_DESIGN.md §22.4). One that
// is small already, or cannot be drawn again, goes as it is. The sheets of
// a video's frames are small as they are made and are not touched.
func aiPic(ctx context.Context, r CommunityRules, b []byte) []byte {
	side := r.AIPicSide
	if side == 0 {
		side = aiPicSide
	}
	if fit, err := media.Fit(ctx, b, side); err == nil && len(fit) > 0 {
		return fit
	}
	return b
}

// aiPics are the pictures of what the model reads, as it is given them
// (docs/FEED_PLAZA_DESIGN.md §22.5): one by itself, as aiPic has it; more on
// one sheet (media.Grid), each no longer than AIPicCell there, after a line
// that says how they lie. all is how many pictures there are, where it is
// more than were read. They go one by one, the first four, where the
// platform says so (AIPicsApart) or the sheet cannot be drawn.
func aiPics(ctx context.Context, r CommunityRules, shots [][]byte, all int) []aiPart {
	if len(shots) > 1 && !r.AIPicsApart {
		cell := r.AIPicCell
		if cell == 0 {
			cell = aiPicCell
		}
		if sheet, err := media.Grid(ctx, shots, cell); err == nil {
			cols, rows := media.GridOf(len(shots))
			said := fmt.Sprintf("The %d pictures", len(shots))
			if all > len(shots) {
				said = fmt.Sprintf("The first %d of the %d pictures", len(shots), all)
			}
			return []aiPart{{Text: fmt.Sprintf("%s, on one sheet, %d across and %d down, in their order from left to right and top to bottom:", said, cols, rows)},
				{Data: sheet, MediaType: "image/jpeg"}}
		}
	}
	var parts []aiPart
	for _, b := range shots[:min(len(shots), aiPicsApart)] {
		parts = append(parts, aiPart{Data: aiPic(ctx, r, b), MediaType: "image/jpeg"})
	}
	return parts
}

// aiPicsApart is how many pictures the model is given one by one.
const aiPicsApart = 4

// aiReviewOn says the model reads what is written: switched on, and a model
// service set up (or the stand-in of the tests).
func (a *App) aiReviewOn(r CommunityRules) bool {
	return r.AIOn && r.AIModel != "" && (isStubModel(r.AIModel) || a.aiGateway().on())
}

// aiVerdict is what the model says of a text and its pictures.
type aiVerdict struct {
	Verdict string `json:"verdict"` // pass, suspect, violation; error when it could not say
	Rule    int    `json:"rule"`
	Reason  string `json:"reason"`
}

const reviewPrompt = `You check what people write in the community of a food ordering app: the posts of restaurants and shops, and the comments of customers under them. Most of it is fine: new dishes, offers, opening hours, customers saying what they liked or did not like. Honest criticism of a shop is allowed.

Say whether the text (and the pictures, if any) breaks one of these rules:
1. illegal content, sex, violence, gambling, drugs, hate or discrimination
2. harassment, insults, someone else's personal details (phone number, address, plate number, secret photos)
3. scams, or sending people off the platform: phone numbers of customers, WeChat, Telegram or other accounts, links, QR codes (a shop may give its own phone number)
4. fake reviews: a customer writing about an order that is not theirs
5. spam: the same thing again and again, or text that means nothing
6. buying and selling that has nothing to do with food or the shop: flats to rent, jobs, money exchange, visas, buying for others

Answer "pass" when it breaks no rule, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`

var reviewSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []string{"pass", "suspect", "violation"}},
		"rule":    map[string]any{"type": "integer"},
		"reason":  map[string]any{"type": "string"},
	},
	"required":             []string{"verdict", "rule", "reason"},
	"additionalProperties": false,
}

// postImageBytes reads a picture of a post for the model: a store's
// (store_images) or a customer's (post_photos), from the database, or from
// the object store (review 58fcf7d M36: customers' pictures were not looked
// for).
func (a *App) postImageBytes(ctx context.Context, url string) []byte {
	t := postImageRe.FindStringSubmatch(url)
	if t == nil {
		return nil
	}
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT content, object FROM store_images WHERE token=$1
		UNION ALL SELECT image, object FROM post_photos WHERE token=$1 LIMIT 1`, t[1]).Scan(&data, &object)
	if err == nil && len(data) > 0 {
		return data
	}
	// a picture moved to the object store names its upload; one uploaded
	// there straight away is the upload
	upload := t[1]
	if err == nil && object != nil {
		upload = *object
	}
	return a.uploadBytes(ctx, upload)
}

// uploadBytes reads an upload's picture from the object store (nil: none).
func (a *App) uploadBytes(ctx context.Context, upload string) []byte {
	store := a.objects()
	if store == nil {
		return nil
	}
	var bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state IN ('ready', 'trashed')`, upload).Scan(&bucket, &key); err != nil {
		return nil
	}
	b, err := store.Get(ctx, storage.Bucket(bucket), key, ImageMaxBytes*2, "")
	if err != nil {
		return nil
	}
	return b
}

// aiReview asks the model about a post or a comment. A failure is a verdict
// too ("error"): what waits for the model then waits for a person (§11.2).
func (a *App) aiReview(ctx context.Context, r CommunityRules, t *modTarget) aiVerdict {
	u := AIUse{Feature: "community_review", BranchID: t.BranchID, BrandID: t.BrandID, ActorKind: "system",
		RefKind: t.Kind, RefID: t.ID, Detail: fmt.Sprintf("%s %d", t.Kind, t.ID)}
	switch t.Kind {
	case "comment":
		u.RefKind, u.RefID, u.RefItemID = "post", t.PostID, t.ID
	case "news_comment":
		u.RefKind, u.RefID, u.RefItemID = "news", t.PostID, t.ID
	}
	system := reviewPrompt
	switch t.Kind {
	case "job":
		u.Feature, system = "hire_review", hireReviewPrompt
	case "listing":
		u.Feature, system = "market_review", marketReviewPrompt
	case "house", "house_want":
		u.Feature, system = "house_review", houseReviewPrompt
	}
	ctx = withAIUse(ctx, u)
	// the call that checks a post also says what it is about and how far it
	// may travel (docs/PLAZA_RECO_DESIGN.md RC5, RC38): no second call
	schema, maxTokens := reviewSchema, 300
	var tags []*RecoTag
	// lite: the platform has the rules say what posts are about
	// (CommunityRules.AITagsOff): the model is asked only how far the post
	// may travel and how good it is, without the list of tags (§25.9)
	lite := false
	if t.Kind == "post" {
		if tags, _ = recoTags(ctx, a.DB, true); len(tags) > 0 {
			if lite = r.AITagsOff; lite {
				system += recoLitePrompt()
				schema, maxTokens = recoLiteSchema(), 400
			} else {
				system += recoPrompt(tags)
				schema, maxTokens = recoSchema(tags), 700
			}
		}
	}
	if isStubModel(r.AIModel) {
		v := a.stubReview(ctx, r, t)
		if len(tags) > 0 && v.Verdict != "error" {
			t.reco = stubTagging(t, tags, lite)
		}
		return v
	}
	parts := []aiPart{{Text: "Text:\n" + t.Body}}
	if t.hint != "" {
		parts = []aiPart{{Text: "The app says: " + t.hint}, parts[0]}
	}
	// the pictures go on one sheet, as many as it holds (§22.5); one by one
	// (AIPicsApart) they are the first four, a video's cover among them
	var shots [][]byte
	images, pics := 0, 0
	for _, m := range t.Media {
		if m.T != "video" {
			images++
			full := pics+len(shots) >= aiPicsApart
			if !r.AIPicsApart {
				full = len(shots) >= media.GridMax
			}
			if !full {
				if b := a.postImageBytes(ctx, m.URL); len(b) > 0 {
					shots = append(shots, b)
				}
			}
			continue
		}
		if pics >= aiPicsApart || r.AIPicsApart && pics+len(shots) >= aiPicsApart {
			continue
		}
		if m.Poster == "" {
			continue
		}
		// a long video's frames were looked at when it was made
		// (runVideoCheck): here only its cover, the store's own picture too
		if m.Video != 0 {
			if b := a.postVideoCover(ctx, m); len(b) > 0 {
				parts = append(parts, aiPart{Data: aiPic(ctx, r, b), MediaType: jpegOnly})
				pics++
			}
			continue
		}
		if sheets := a.shortVideoSheets(ctx, m); len(sheets) > 0 {
			parts = append(parts, sheets...)
			pics++
			continue
		}
		var data []byte
		var object *string
		token := strings.TrimPrefix(m.URL, "/api/v1/media/")
		if err := a.DB.QueryRow(ctx, `SELECT poster, poster_object FROM store_media WHERE token=$1`, token).Scan(&data, &object); err != nil {
			continue
		}
		// a cover moved to the object store is read from there (review
		// 5b80f72 B24-22)
		if len(data) == 0 && object != nil {
			data = a.uploadBytes(ctx, *object)
		}
		if len(data) > 0 {
			parts = append(parts, aiPart{Data: aiPic(ctx, r, data), MediaType: "image/jpeg"})
			pics++
		}
	}
	parts = append(parts, aiPics(ctx, r, shots, images)...)
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: r.AIModel, System: system, Parts: parts, MaxTokens: maxTokens,
		Schema: schema, SchemaName: "review", Retries: 1, CacheSystem: true})
	if err != nil {
		return aiVerdict{Verdict: "error", Reason: cutText(err.Error(), 200)}
	}
	if res.Stop == "refusal" {
		return aiVerdict{Verdict: "suspect", Reason: "模型拒绝回答"}
	}
	var ans struct {
		aiVerdict
		aiTagging
	}
	if err := json.Unmarshal([]byte(replyJSON(res.Text)), &ans); err != nil || !slices.Contains([]string{"pass", "suspect", "violation"}, ans.Verdict) {
		return aiVerdict{Verdict: "error", Reason: "读不懂模型的回答"}
	}
	v := ans.aiVerdict
	if v.Rule < 0 || v.Rule > 6 {
		v.Rule = 0
	}
	v.Reason = cutText(v.Reason, 300)
	if len(tags) > 0 {
		t.reco = &ans.aiTagging
		if t.reco.lite = lite; lite {
			// asked for neither: whatever it added is not taken
			t.reco.Tags, t.reco.Keywords, t.reco.Life = nil, nil, ""
		}
	}
	return v
}

// stubReview stands in for the model in tests: words in the text say what it answers.
func (a *App) stubReview(ctx context.Context, r CommunityRules, t *modTarget) aiVerdict {
	n := normText(t.Body)
	v := aiVerdict{Verdict: "pass", Reason: "stub"}
	switch {
	case strings.Contains(n, "stuberror"):
		a.aiGateway().recordStub(ctx, r.AIModel, 0, 0, true)
		return aiVerdict{Verdict: "error", Reason: "stub failure"}
	case strings.Contains(n, "stubviolation") || strings.Contains(n, "违规测试"):
		v = aiVerdict{Verdict: "violation", Rule: 1, Reason: "测试：违规"}
	case strings.Contains(n, "stubsuspect") || strings.Contains(n, "可疑测试"):
		v = aiVerdict{Verdict: "suspect", Rule: 2, Reason: "测试：可疑"}
	}
	a.aiGateway().recordStub(ctx, r.AIModel, int64(300+utf8.RuneCountInString(t.Body)), 40, false)
	return v
}

// runCommunityReview is the job of the model reading a post or a comment.
func (a *App) runCommunityReview(ctx context.Context, j communityReviewJob) error {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	t, err := a.loadTarget(ctx, a.DB, j.Kind, j.ID, false)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"checking", "pending", "published"}, t.Status) {
		return nil
	}
	if j.Kind == "post" {
		if err := meetupToRead(ctx, a.DB, t); err != nil {
			return err
		}
	}
	v := aiVerdict{Verdict: "error", Reason: "AI 审核已关闭"}
	if a.aiReviewOn(rules) {
		v = a.aiReview(ctx, rules, t)
	}
	said := t.reco
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, j.Kind, j.ID, true)
		if err == ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.applyVerdict(ctx, tx, rules, t, v); err != nil {
			return err
		}
		// what the model said the post is about (reco_tags.go); a post it
		// could not read is worked out by the rules when it is out (RunPostTags)
		if j.Kind == "post" && said != nil {
			return a.tagPost(ctx, tx, j.ID, said)
		}
		return nil
	})
}

// meetupToRead adds a meetup's own words and pictures to its post for the
// model: the post has only the line written with it, often none
// (docs/MEETUP_DESIGN.md HZ3). The address of a private place is not sent.
func meetupToRead(ctx context.Context, q Querier, t *modTarget) error {
	var words string
	var photos []byte
	err := q.QueryRow(ctx, `SELECT concat_ws(E'\n', m.title, nullif(m.intro, ''), nullif(m.place_name, ''),
			CASE WHEN m.place_kind <> 'private' THEN nullif(m.place_line, '') END, nullif(m.fee_text, ''),
			(SELECT string_agg(x, E'\n') FROM jsonb_array_elements_text(m.questions) x), nullif(m.end_note, '')), m.photos
		FROM meetups m JOIN posts p ON p.meetup_id = m.id WHERE p.id=$1`, t.PostID).Scan(&words, &photos)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var media []PostMedia
	if err := json.Unmarshal(photos, &media); err != nil {
		return err
	}
	t.Body = strings.TrimSpace(words + "\n" + t.Body)
	t.Media = append(media, t.Media...)
	return nil
}

// applyVerdict does what the model's answer means for the target (§11.1).
func (a *App) applyVerdict(ctx context.Context, tx pgx.Tx, rules CommunityRules, t *modTarget, v aiVerdict) error {
	priority := map[string]int{"violation": 1, "suspect": 2, "error": 2}[v.Verdict]
	note := func() error {
		id, err := openCase(ctx, tx, caseIn{Kind: t.Kind, ID: t.ID, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "ai", Priority: priority})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict=$2, ai_rule=$3, ai_reason=$4 WHERE id=$1`, id, v.Verdict, v.Rule, v.Reason)
		return err
	}
	switch t.Status {
	case "checking": // a customer's words waiting for the model
		if v.Verdict == "pass" {
			if sampled(rules) {
				if _, err := openCase(ctx, tx, caseIn{Kind: t.Kind, ID: t.ID, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "sample", Priority: 3}); err != nil {
					return err
				}
			}
			return a.contentOut(ctx, tx, t)
		}
		if _, err := tx.Exec(ctx, `UPDATE `+modTable(t.Kind)+` SET status='pending', held=true WHERE id=$1`, t.ID); err != nil {
			return err
		}
		if t.Kind == "post" && t.CustomerID != 0 && longVideo(t.Media) != 0 {
			if err := tellVideo(ctx, tx, t.CustomerID, t.ID, "held", t.Body, float64(t.Media[0].Secs), nil); err != nil {
				return err
			}
		}
		return note()
	case "pending": // already held for the platform: what the model says goes on the case
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_cases WHERE target_kind=$1 AND target_id=$2 AND status='open')`,
			t.Kind, t.ID).Scan(&open); err != nil || !open {
			return err
		}
		var err error
		if v, err = a.withVideo(ctx, tx, t, v); err != nil {
			return err
		}
		priority = 2
		if v.Verdict == "violation" {
			priority = 1
		}
		return note()
	case "published": // a store's words, out already
		if v.Verdict == "pass" {
			if t.Author == "brand" && t.Kind == "post" && sampled(rules) {
				_, err := openCase(ctx, tx, caseIn{Kind: t.Kind, ID: t.ID, BranchID: t.BranchID, Source: "sample", Priority: 3})
				return err
			}
			return nil
		}
		if v.Verdict == "error" {
			priority = 3
		}
		return note()
	}
	return nil
}

// contentOut is a customer's post or comment going out after waiting.
func (a *App) contentOut(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	if t.Kind == "job" {
		return a.jobOut(ctx, tx, t)
	}
	if t.Kind == "listing" {
		return a.listingOut(ctx, tx, t)
	}
	if t.Kind == "house" {
		return a.houseOut(ctx, tx, t)
	}
	if t.Kind == "house_want" {
		return setHouseWantStatus(ctx, tx, t, "published")
	}
	if t.Kind == "group" && t.Own {
		return a.setOwnGroupStatus(ctx, tx, t, "published")
	}
	// a store's post held for its video: it goes out as one whose time came,
	// not looked at again
	if t.Kind == "post" && t.Author == "brand" && t.Status == "scheduled" {
		// given a later time while the platform looked: it goes out then
		_, err := tx.Exec(ctx, `UPDATE videos SET cleared_at = coalesce(cleared_at, now())
			WHERE id IN (SELECT (media->0->>'video')::bigint FROM posts WHERE id=$1)`, t.ID)
		return err
	}
	// removed while it was held, it never was out: given back on an appeal it
	// goes out as one does, to the plaza too (review d70f746 B24-10)
	if t.Kind == "post" && t.Author == "brand" && (t.Status == "pending" || t.Status == "removed" && t.neverOut) {
		rules, err := a.communityRules(ctx)
		if err != nil {
			return err
		}
		p, err := scanDuePost(tx.QueryRow(ctx, `SELECT `+duePostCols+` FROM posts WHERE id=$1 FOR UPDATE`, t.ID))
		if err != nil {
			return err
		}
		t.Status, err = a.storePostOut(ctx, tx, rules, p, true)
		return err
	}
	was := t.Status
	if err := setTargetStatus(ctx, tx, t, "published"); err != nil {
		return err
	}
	switch t.Kind {
	case "post":
		// pending: a person looked at it, its video too
		return customerVideoOut(ctx, tx, t.ID, t.CustomerID, t.Body, t.Media, was == "pending")
	case "comment":
		return a.commentNotices(ctx, tx, t.ID)
	case "news_comment":
		return a.newsCommentNotices(ctx, tx, t.ID)
	case "gmsg":
		return a.groupLastBack(ctx, tx, t.ID)
	}
	return nil
}

// ---- reports ----

// contentReasons are what a report can say (§8.5); the severe ones hide at once (§11.3).
var (
	// video: what a video shows is not fit (视频内容不当, docs/CHAT_VIDEO_DESIGN.md §11)
	// follow_spam: of a person's page alone, "反复关注骚扰我" (docs/FOLLOW_DESIGN.md GS72)
	contentReasons = []string{"illegal", "sexual", "violence", "harass", "privacy", "scam", "fake", "spam", "minor", "copied", "filmed", "video", "follow_spam", "other"}
	severeReasons  = []string{"illegal", "violence", "minor", "filmed"}
	// mediaReasons are about a post's pictures or its video: it is not the
	// writer's own, or the reporter is in it (docs/PLAZA_VIDEO_DESIGN.md §10.4)
	mediaReasons = []string{"copied", "filmed"}
)

// Reporter is who reports: a customer, or a store about comments under its posts.
type Reporter struct {
	CustomerID int64
	BranchID   int64
}

// ReportIn is a report.
type ReportIn struct {
	Kind string `json:"kind"` // post, comment, person
	ID   int64  `json:"id"`
	// Handle is the page of the person reported
	Handle string `json:"handle"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
	// byLink: a group customers made, reported from the page of one of its
	// links by someone who is not in it (ReportOwnByLink)
	byLink bool
	// person: who is reported, known by something else than their page
	// (ReportPayAsk)
	person int64
}

// reportsPerDay a customer may make: more is not a person reading.
const reportsPerDay = 30

// Report puts a report on a post or a comment (§11.3). Enough of them, or
// one about a child, safety or the law, hide it until the platform decides.
func (a *App) Report(ctx context.Context, who Reporter, in ReportIn) error {
	if !slices.Contains(contentReasons, in.Reason) || in.Reason == "follow_spam" && in.Kind != "person" {
		return ErrValidation("pick a reason")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	switch in.Kind {
	case "post", "comment", "gmsg", "group":
	case "news_comment":
		// a customer reports a comment of a news; a store has none to report
		if who.CustomerID == 0 {
			return ErrValidation("unknown kind")
		}
	case "person":
		if who.CustomerID == 0 {
			return ErrValidation("unknown kind")
		}
		if in.person != 0 {
			in.ID = in.person
		} else if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, in.Handle).Scan(&in.ID); isNoRows(err) {
			return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
		} else if err != nil {
			return err
		}
	default:
		return ErrValidation("unknown kind")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Kind == "gmsg" || in.Kind == "group" {
			if err := lockOwnGroupOf(ctx, tx, in.Kind, in.ID); err != nil {
				return err
			}
		}
		t, err := a.loadTarget(ctx, tx, in.Kind, in.ID, true)
		if err == ErrNotFound || err == nil && t.Status != "published" && t.Status != "folded" {
			return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
		}
		if err != nil {
			return err
		}
		if slices.Contains(mediaReasons, in.Reason) && (t.Kind != "post" || len(t.Media) == 0) && !(t.Kind == "gmsg" && len(t.Media) > 0 && t.Media[0].T == "video") {
			return ErrValidation("this reason is about a post's pictures or video")
		}
		weight := 1.0
		if who.CustomerID != 0 {
			if t.CustomerID == who.CustomerID {
				return ErrValidation("this is your own")
			}
			// a group and its messages: only by its members, and one who left
			// what was said while they were in it (review 5b80f72 B24-2: a
			// severe reason folds at once)
			if (in.Kind == "gmsg" || in.Kind == "group") && !(in.byLink && t.Own && in.Kind == "group") {
				if err := groupReportable(ctx, tx, who.CustomerID, in.Kind, in.ID); err != nil {
					return err
				}
			}
			var today, month, kept int
			var hasOrder bool
			if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE created_at > now() - interval '1 day'),
					count(*) FILTER (WHERE created_at > now() - interval '30 days'),
					count(*) FILTER (WHERE created_at > now() - interval '30 days' AND outcome='kept'),
					EXISTS (SELECT 1 FROM orders o WHERE o.customer_id=$1 AND o.fulfillment_status IN ('delivered', 'picked_up'))
				FROM content_reports WHERE customer_id=$1`, who.CustomerID).Scan(&today, &month, &kept, &hasOrder); err != nil {
				return err
			}
			if today >= reportsPerDay {
				return errDailyLimit("reports", reportsPerDay)
			}
			switch {
			case month >= rules.ReportAbuseCount && kept*100 >= month*rules.ReportAbusePct:
				weight = rules.ReportLowWeight
			case !hasOrder:
				weight = 0.5
			}
		} else if in.Kind == "gmsg" {
			// a store reports a customer's message in its own group
			if t.Own || t.BranchID != who.BranchID || t.Author != "customer" {
				return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
			}
		} else {
			// a store reports comments under its own posts; and a meetup held
			// at it by a customer, with what is said under it, which it may
			// not change or call off (docs/MEETUP_DESIGN.md HZ49)
			var own, here bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id=$1 AND branch_id=$2 AND author='brand'),
					EXISTS (SELECT 1 FROM posts p JOIN meetups m ON m.id = p.meetup_id WHERE p.id=$1 AND m.at_branch_id=$2)`,
				t.PostID, who.BranchID).Scan(&own, &here); err != nil {
				return err
			}
			ok := t.Author == "customer" && (in.Kind == "comment" && (own || here) || in.Kind == "post" && here)
			if !ok {
				return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
			}
		}
		var reportID int64
		err = tx.QueryRow(ctx, `INSERT INTO content_reports (target_kind, target_id, customer_id, branch_id, reason, note, weight)
			VALUES ($1,$2,nullif($3,0),nullif($4,0),$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id`,
			in.Kind, in.ID, who.CustomerID, who.BranchID, in.Reason, in.Note, weight).Scan(&reportID)
		if isNoRows(err) {
			return nil // reported before: once is enough
		}
		if err != nil {
			return err
		}
		severe := slices.Contains(severeReasons, in.Reason)
		priority := 3
		if severe {
			priority = 1
		}
		caseID, err := openCase(ctx, tx, caseIn{Kind: in.Kind, ID: in.ID, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "report",
			Priority: priority, Score: weight})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE content_reports SET case_id=$2 WHERE id=$1`, reportID, caseID); err != nil {
			return err
		}
		var score float64
		if err := tx.QueryRow(ctx, `SELECT report_score FROM moderation_cases WHERE id=$1`, caseID).Scan(&score); err != nil {
			return err
		}
		fold := severe || score >= rules.FoldScore
		if t.Own {
			// in a group customers made, people are counted, not weighed (ZQ23);
			// those the platform answered already ("kept") are not again
			// (review d70f746 B24-5)
			own, err := a.ownRules(ctx)
			if err != nil {
				return err
			}
			var people int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM content_reports WHERE target_kind=$1 AND target_id=$2 AND customer_id IS NOT NULL
				AND outcome = ''`, in.Kind, in.ID).Scan(&people); err != nil {
				return err
			}
			fold = severe || people >= own.FoldReports
		}
		// a group and a person are not hidden by reports: the platform decides
		if t.Kind != "group" && t.Kind != "person" && t.Status == "published" && fold {
			if err := setTargetStatus(ctx, tx, t, "folded"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET priority=1 WHERE id=$1`, caseID); err != nil {
				return err
			}
		}
		if t.Own {
			return a.ownReported(ctx, tx, t)
		}
		return nil
	})
}

// ---- the queue ----

// ModCase is a case as the platform's queue shows it.
type ModCase struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	TargetID    int64      `json:"target_id"`
	Priority    int        `json:"priority"`
	Sources     []string   `json:"sources"`
	Status      string     `json:"status"`
	AIVerdict   string     `json:"ai_verdict"`
	AIRule      int        `json:"ai_rule"`
	AIReason    string     `json:"ai_reason"`
	HitWords    []string   `json:"hit_words"`
	ReportScore float64    `json:"report_score"`
	Reports     int        `json:"reports"`
	OpenedAt    time.Time  `json:"opened_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	Decision    string     `json:"decision"`
	Rule        int        `json:"rule"`
	Note        string     `json:"note"`
	ClosedBy    string     `json:"closed_by,omitempty"`
	// what it is about
	Content    *ModContent `json:"content"`
	CustomerID int64       `json:"customer_id,omitempty"`
	BranchID   int64       `json:"branch_id,omitempty"`
}

// ModContent is the post or comment of a case, as it is now.
type ModContent struct {
	Status string      `json:"status"`
	Body   string      `json:"body"`
	Lang   string      `json:"lang"`
	Media  []PostMedia `json:"media"`
	Cards  []CardView  `json:"cards"`
	At     time.Time   `json:"at"`
	Author PostFace    `json:"author"`
	// the store of a brand's words
	Store string `json:"store,omitempty"`
	// a comment: the post it is under
	PostID   int64  `json:"post_id,omitempty"`
	PostBody string `json:"post_body,omitempty"`
	// a customer: their phone, for the platform only
	Phone string `json:"phone,omitempty"`
	// a group's message: the group, and the messages around it (§12.3)
	GroupID   int64         `json:"group_id,omitempty"`
	GroupName string        `json:"group_name,omitempty"`
	Around    []GroupAround `json:"around,omitempty"`
	// Own: a group customers made; Seq: the message's number in it, to open
	// what is around it on the group's page with a reason (ZQ26)
	Own bool  `json:"own,omitempty"`
	Seq int64 `json:"seq,omitempty"`
	// DM: a message of two group mates' private chat; Thread is then what
	// was reported of it only (dm.go)
	DM bool `json:"dm,omitempty"`
	// Gone: deleted for good after 90 days
	Gone bool `json:"gone,omitempty"`
	// a job: its page, and why it waits (low_pay, high_pay, new_store, struck, words)
	Link  string   `json:"link,omitempty"`
	Flags []string `json:"flags,omitempty"`
	// a message of a conversation: the conversation it is in (§8.4)
	Thread []DealMessage `json:"thread,omitempty"`
}

// ModReport is one report of a case.
type ModReport struct {
	ID     int64     `json:"id"`
	Reason string    `json:"reason"`
	Note   string    `json:"note"`
	Weight float64   `json:"weight"`
	By     string    `json:"by"` // a customer's name, or a store's
	At     time.Time `json:"at"`
}

// ModQueueFilter picks the cases.
type ModQueueFilter struct {
	Status string // open (the default), closed
	Kind   string
	Source string
	Page   Page
}

// videoCaseSQL: a case about a post with a video.
const videoCaseSQL = `target_kind='post' AND EXISTS (SELECT 1 FROM posts p WHERE p.id = target_id AND p.media->0->>'t' = 'video')`

// ModQueue lists the cases: the hidden first, then what waits to go out,
// then the rest, each oldest first (§11.7).
func (a *App) ModQueue(ctx context.Context, f ModQueueFilter) ([]ModCase, int, map[string]int, error) {
	if f.Status == "" {
		f.Status = "open"
	}
	if f.Status != "open" && f.Status != "closed" {
		return nil, 0, nil, ErrValidation("unknown status")
	}
	limit, offset := f.Page.limitOffset()
	order := `priority, opened_at`
	if f.Status == "closed" {
		order = `closed_at DESC`
	}
	// "video": the posts with one, of a customer or a store
	where := `status=$1 AND ($2 = '' OR target_kind=$2 OR $2 = 'video' AND ` + videoCaseSQL + `) AND ($3 = '' OR $3 = ANY(sources))`
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE `+where, f.Status, f.Kind, f.Source).Scan(&total); err != nil {
		return nil, 0, nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM moderation_cases WHERE `+where+` ORDER BY `+order+` LIMIT $4 OFFSET $5`,
		f.Status, f.Kind, f.Source, limit, offset)
	if err != nil {
		return nil, 0, nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, 0, nil, err
	}
	out := []ModCase{}
	for _, id := range ids {
		c, err := a.modCase(ctx, id)
		if err != nil {
			return nil, 0, nil, err
		}
		out = append(out, *c)
	}
	// the counts on the tabs
	counts := map[string]int{}
	crows, err := a.DB.Query(ctx, `SELECT priority::text, count(*) FROM moderation_cases WHERE status='open' GROUP BY priority`)
	if err != nil {
		return nil, 0, nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var p string
		var n int
		if err := crows.Scan(&p, &n); err != nil {
			return nil, 0, nil, err
		}
		counts["p"+p] = n
	}
	var appeals int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_actions WHERE appeal='open'`).Scan(&appeals); err != nil {
		return nil, 0, nil, err
	}
	counts["appeals"] = appeals
	// hot posts that wait for the platform to go further: the number on
	// the menu's "热度和跨地区" (docs/PLAZA_HEAT_DESIGN.md §9.4)
	heat, err := heatStanding(ctx, a.DB)
	if err != nil {
		return nil, 0, nil, err
	}
	counts["heat_wait"] = heat.Waiting
	// followers that look made up and reports of following to pester: the
	// number on the menu's "关注" (docs/FOLLOW_DESIGN.md §15)
	if counts["follow_wait"], err = a.FollowWaiting(ctx); err != nil {
		return nil, 0, nil, err
	}
	// the posts with a video that wait, and those that do for more than a
	// day: people are told a day at most (docs/PLAZA_VIDEO_DESIGN.md §18)
	var videos, late int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE opened_at < now() - interval '1 day' AND EXISTS (SELECT 1 FROM posts p
			WHERE p.id = target_id AND p.status = 'pending'))
		FROM moderation_cases WHERE status='open' AND `+videoCaseSQL).Scan(&videos, &late); err != nil {
		return nil, 0, nil, err
	}
	counts["video"], counts["video_late"] = videos, late
	return out, total, counts, crows.Err()
}

func (a *App) modCase(ctx context.Context, id int64) (*ModCase, error) {
	var c ModCase
	err := a.DB.QueryRow(ctx, `SELECT m.id, m.target_kind, m.target_id, m.priority, m.sources, m.status, m.ai_verdict, m.ai_rule, m.ai_reason,
			m.hit_words, m.report_score::float8, (SELECT count(*) FROM content_reports r WHERE r.case_id = m.id), m.opened_at, m.closed_at,
			m.decision, m.rule, m.note, coalesce(u.display_name, ''), coalesce(m.customer_id, 0), coalesce(m.branch_id, 0)
		FROM moderation_cases m LEFT JOIN users u ON u.id = m.closed_by WHERE m.id=$1`, id).
		Scan(&c.ID, &c.Kind, &c.TargetID, &c.Priority, &c.Sources, &c.Status, &c.AIVerdict, &c.AIRule, &c.AIReason,
			&c.HitWords, &c.ReportScore, &c.Reports, &c.OpenedAt, &c.ClosedAt, &c.Decision, &c.Rule, &c.Note, &c.ClosedBy,
			&c.CustomerID, &c.BranchID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	content, err := a.modContent(ctx, c.Kind, c.TargetID)
	if err != nil {
		return nil, err
	}
	c.Content = content
	return &c, nil
}

// modContent reads a post or a comment for the platform, whatever its state.
func (a *App) modContent(ctx context.Context, kind string, id int64) (*ModContent, error) {
	out := &ModContent{Media: []PostMedia{}, Cards: []CardView{}}
	var customerID, brandID, branchID int64
	switch kind {
	case "post":
		var media, cards []byte
		err := a.DB.QueryRow(ctx, `SELECT status, `+modPostBodySQL+`, lang, media, cards, publish_at, coalesce(customer_id, 0), coalesce(brand_id, 0),
				coalesce(branch_id, 0) FROM posts WHERE id=$1`, id).Scan(&out.Status, &out.Body, &out.Lang, &media, &cards, &out.At, &customerID, &brandID, &branchID)
		if isNoRows(err) {
			out.Gone = true
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		_ = json.Unmarshal(media, &out.Media)
		var refs []CardRef
		_ = json.Unmarshal(cards, &refs)
		if len(refs) > 0 {
			views, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer"}, refs, "zh")
			if err != nil {
				return nil, err
			}
			out.Cards = views
		}
	case "comment":
		err := a.DB.QueryRow(ctx, `SELECT c.status, c.body, c.lang, c.created_at, coalesce(c.customer_id, 0), coalesce(c.brand_id, 0),
				`+commentBranchSQL+`, c.post_id, left(p.body, 200)
			FROM post_comments c JOIN posts p ON p.id = c.post_id WHERE c.id=$1`, id).
			Scan(&out.Status, &out.Body, &out.Lang, &out.At, &customerID, &brandID, &branchID, &out.PostID, &out.PostBody)
		if isNoRows(err) {
			out.Gone = true
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	case "gmsg", "group":
		c, err := a.groupModContent(ctx, kind, id)
		if err != nil {
			return nil, err
		}
		if c == nil {
			out.Gone = true
			return out, nil
		}
		out, customerID, brandID, branchID = c.content, c.customerID, c.brandID, c.branchID
	case "job", "deal": // hire_mod.go
		var err error
		if customerID, brandID, branchID, err = a.hireModContent(ctx, kind, id, out); err != nil || out.Gone {
			return out, err
		}
	case "listing": // market_mod.go
		var err error
		if customerID, err = a.marketModContent(ctx, id, out); err != nil || out.Gone {
			return out, err
		}
	case "house": // homes_admin.go
		var err error
		if customerID, err = a.houseModContent(ctx, id, out); err != nil || out.Gone {
			return out, err
		}
	case "house_want": // homes_wants.go
		var err error
		if customerID, err = a.houseWantModContent(ctx, id, out); err != nil || out.Gone {
			return out, err
		}
	case "review": // market_more.go
		var err error
		if customerID, err = a.reviewModContent(ctx, id, out); err != nil || out.Gone {
			return out, err
		}
	case "news_comment": // news_comments.go
		var err error
		if customerID, err = a.newsModContent(ctx, id, out); err != nil || out.Gone {
			return out, err
		}
	case "person":
		// the name, and the line and the cover of their page (docs/PROFILE_MOMENTS_DESIGN.md §6.2)
		var cover string
		err := a.DB.QueryRow(ctx, `SELECT concat_ws(E'\n', c.nickname, nullif(p.bio, '')), coalesce(p.cover, ''), c.created_at
			FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1 AND c.closed_at IS NULL`, id).Scan(&out.Body, &cover, &out.At)
		if err == nil && cover != "" {
			out.Media = append(out.Media, PostMedia{T: "image", URL: cover})
		}
		if isNoRows(err) {
			out.Gone = true
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out.Status, customerID = "published", id
	default:
		out.Gone = true
		return out, nil
	}
	// a listing's or a job's pictures are kept as {url, w, h}: pictures
	for i := range out.Media {
		if out.Media[i].T == "" {
			out.Media[i].T = "image"
		}
	}
	if brandID != 0 {
		f, err := brandFaces(ctx, a.DB, []int64{brandID})
		if err != nil {
			return nil, err
		}
		out.Author = f[brandID]
		if err := a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, branchID).Scan(&out.Store); err != nil && !isNoRows(err) {
			return nil, err
		}
	} else if customerID != 0 {
		f, err := customerFaces(ctx, a.DB, []int64{customerID})
		if err != nil {
			return nil, err
		}
		out.Author = f[customerID]
		if err := a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, customerID).Scan(&out.Phone); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	return out, nil
}

// ModCaseDetail is one case with its reports, the writer's record and what was done.
type ModCaseDetail struct {
	ModCase
	ReportList []ModReport `json:"report_list"`
	// the writer: what was decided against them before
	Person  *CommunityPerson `json:"person,omitempty"`
	Actions []ModAction      `json:"actions"`
	// Video: the long video of a post, a sheet of frames of it to look at
	// before anything else (docs/PLAZA_VIDEO_DESIGN.md §10.3)
	Video *ModVideo `json:"video,omitempty"`
}

func (a *App) ModCaseDetail(ctx context.Context, id int64) (*ModCaseDetail, error) {
	c, err := a.modCase(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &ModCaseDetail{ModCase: *c, ReportList: []ModReport{}, Actions: []ModAction{}}
	if c.Kind == "post" && c.Content != nil {
		if out.Video, err = a.modVideo(ctx, c.Content.Media, c.CustomerID, c.BranchID); err != nil {
			return nil, err
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.reason, r.note, r.weight::float8,
			coalesce(nullif(cu.nickname, ''), b.name, '食客'), r.created_at
		FROM content_reports r LEFT JOIN customers cu ON cu.id = r.customer_id LEFT JOIN branches b ON b.id = r.branch_id
		WHERE r.target_kind=$1 AND r.target_id=$2 ORDER BY r.id`, c.Kind, c.TargetID)
	if err != nil {
		return nil, err
	}
	reps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ModReport, error) {
		var m ModReport
		err := r.Scan(&m.ID, &m.Reason, &m.Note, &m.Weight, &m.By, &m.At)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	out.ReportList = reps
	if c.CustomerID != 0 {
		p, err := a.CommunityPersonOf(ctx, c.CustomerID)
		if err != nil {
			return nil, err
		}
		out.Person = p
		out.Actions = p.Actions
	} else if c.BranchID != 0 {
		acts, err := a.modActions(ctx, `branch_id=$1`, c.BranchID)
		if err != nil {
			return nil, err
		}
		out.Actions = acts
	}
	return out, nil
}

// TranslateCase puts a case's words into Chinese for the platform (§11.7).
func (a *App) TranslateCase(ctx context.Context, id int64) (string, error) {
	c, err := a.modCase(ctx, id)
	if err != nil {
		return "", err
	}
	if c.Content == nil || c.Content.Gone || strings.TrimSpace(c.Content.Body) == "" {
		return "", nil
	}
	return a.translateText(withAIUse(ctx, AIUse{Feature: "translate_post", BranchID: c.BranchID, ActorKind: "admin",
		RefKind: c.Kind, RefID: c.TargetID}), c.Content.Lang, "zh", c.Content.Body)
}

// translateText translates one text, or answers it as it is when no
// translation is needed or the service is not set up.
func (a *App) translateText(ctx context.Context, from, to, text string) (string, error) {
	if from != "" && sameReading(from, to) {
		return text, nil
	}
	tr := a.translator()
	if tr == nil {
		return "", Err(http.StatusServiceUnavailable, "TRANSLATE_OFF", "translation is not set up")
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := tr.Translate(cctx, from, to, []string{text})
	if err != nil {
		return "", Err(http.StatusBadGateway, "TRANSLATE_FAILED", "the translation did not work, try again")
	}
	if len(out) == 0 {
		return "", nil
	}
	return out[0], nil
}

// ---- decisions ----

// DecideIn is the platform's decision on a case.
type DecideIn struct {
	Decision string `json:"decision"` // keep, out (不进广场), remove, severe
	Rule     int    `json:"rule"`
	Note     string `json:"note"`
	// MuteDays also mutes the writer (customers): 1, 7, 30, or -1 for ever
	MuteDays int `json:"mute_days"`
	// PauseDays keeps a store out of the plaza: 7 or 30 days (§11.4)
	PauseDays int `json:"pause_days"`
	// a post with a video taken down (docs/PLAZA_VIDEO_DESIGN.md §10): the
	// second it is about, told to the writer, and Copied: it is not their own
	AtSecs *int `json:"at_secs"`
	Copied bool `json:"copied"`
}

var (
	muteDays  = []int{0, 1, 7, 30, -1}
	pauseDays = []int{0, 7, 30}
)

func (in *DecideIn) clean() error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	switch in.Decision {
	case "keep":
		in.Rule, in.MuteDays, in.PauseDays = 0, 0, 0
	case "out":
		if in.Rule < 1 || in.Rule > 6 {
			return ErrValidation("say which rule it breaks")
		}
		in.MuteDays = 0
	case "remove":
		if in.Rule < 1 || in.Rule > 6 {
			return ErrValidation("say which rule it breaks")
		}
	case "severe":
		if in.Rule < 1 || in.Rule > 6 {
			in.Rule = 1
		}
		in.MuteDays = -1
	default:
		return ErrValidation("unknown decision")
	}
	if in.Decision != "remove" && in.Decision != "severe" {
		in.AtSecs, in.Copied = nil, false
	}
	if in.AtSecs != nil && (*in.AtSecs < 0 || *in.AtSecs > media.LongMaxSec+60) {
		return ErrValidation("no such second of the video")
	}
	if !slices.Contains(muteDays, in.MuteDays) {
		return ErrValidation("mute for 1, 7 or 30 days, or for ever")
	}
	if !slices.Contains(pauseDays, in.PauseDays) {
		return ErrValidation("keep a store out of the plaza for 7 or 30 days")
	}
	return nil
}

// DecideCase closes a case (§11.4): keep puts what was hidden back; remove
// takes it down, counts it against the writer and tells them why and how to
// appeal; severe also mutes them for ever (§11.6). Reporters learn the outcome.
func (a *App) DecideCase(ctx context.Context, actor AdminActor, id int64, in DecideIn) error {
	if err := in.clean(); err != nil {
		return err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	var storeNote *storeNoteJob
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, status string
		var target int64
		var sources []string
		err := tx.QueryRow(ctx, `SELECT target_kind, target_id, status, sources FROM moderation_cases WHERE id=$1 FOR UPDATE`, id).
			Scan(&kind, &target, &status, &sources)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return Err(http.StatusConflict, "CASE_CLOSED", "someone decided this case already")
		}
		t, err := a.loadTarget(ctx, tx, kind, target, true)
		if err != nil && err != ErrNotFound {
			return err
		}
		outcome := "kept"
		auto := slices.Contains(sources, "ai") || slices.Contains(sources, "words") || slices.Contains(sources, "rescan")
		switch {
		case t == nil || t.Status == "deleted" || t.Status == "removed":
			// the writer or another decision took it down meanwhile: nothing more to do to it
			if in.Decision != "keep" && in.Decision != "out" {
				outcome = "removed"
			}
		case in.Decision == "keep":
			if t.Status != "published" {
				wasFolded := t.Status == "folded"
				if err := a.contentOut(ctx, tx, t); err != nil {
					return err
				}
				if wasFolded {
					if err := a.noticeRestored(ctx, tx, t); err != nil {
						return err
					}
				}
			}
			// an own group many reported takes people in again (ZQ24)
			if t.Kind == "group" && t.Own {
				if err := a.ownKept(ctx, tx, t.ID); err != nil {
					return err
				}
			}
			// a store's post held before the plaza goes there (Q7)
			if t.Kind == "post" {
				if _, err := tx.Exec(ctx, `UPDATE posts SET plaza='in' WHERE id=$1 AND plaza='held'`, t.ID); err != nil {
					return err
				}
			}
		case in.Decision == "out":
			// shown on the store page and the person's page, not in the plaza (§11.4)
			if t.Kind != "post" {
				return ErrValidation("only a post is kept out of the plaza")
			}
			if t.Status != "published" {
				if err := a.contentOut(ctx, tx, t); err != nil {
					return err
				}
			}
			// what it was before: overturned, it goes back to that, not into
			// the plaza when it never was there (over the day's one, or with
			// no place: review 5b80f72 B24-6)
			var was string
			if err := tx.QueryRow(ctx, `SELECT plaza FROM posts WHERE id=$1 FOR UPDATE`, t.ID).Scan(&was); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET plaza='out' WHERE id=$1`, t.ID); err != nil {
				return err
			}
			act, err := a.recordAction(ctx, tx, actionIn{CaseID: id, Kind: "plaza_out", Target: t, Rule: in.Rule, Auto: auto, Note: in.Note, By: actor.ID,
				Targets: []map[string]any{{"k": "post", "id": t.ID, "plaza_was": was}}})
			if err != nil {
				return err
			}
			if t.CustomerID != 0 {
				if err := a.noticeAction(ctx, tx, rules, act); err != nil {
					return err
				}
			} else if t.BranchID != 0 {
				storeNote = &storeNoteJob{BranchID: t.BranchID, Text: fmt.Sprintf("你的一条动态“%s”不进附近广场了，店铺页照常显示。原因：社区规范第 %d 条。觉得处理错了，可以在 %d 天内到“店铺动态”里点“申诉”。",
					cutText(strings.Join(strings.Fields(t.Body), " "), 40), in.Rule, rules.AppealDays)}
				if err := enqueue(ctx, tx, "community_store_note", storeNote); err != nil {
					return err
				}
			}
		case t.Kind == "person":
			outcome = "removed"
			if err := a.takeDownPerson(ctx, tx, t.CustomerID); err != nil {
				return err
			}
			act, err := a.recordAction(ctx, tx, actionIn{CaseID: id, Kind: map[bool]string{true: "severe", false: "remove"}[in.Decision == "severe"],
				Target: t, Rule: in.Rule, Auto: auto, Note: in.Note, By: actor.ID})
			if err != nil {
				return err
			}
			if err := strike(ctx, tx, t.CustomerID); err != nil {
				return err
			}
			if err := a.noticeAction(ctx, tx, rules, act); err != nil {
				return err
			}
			if in.MuteDays != 0 {
				if _, err := a.mute(ctx, tx, actor, t.CustomerID, in.MuteDays, in.Rule, in.Note, id); err != nil {
					return err
				}
			}
		default:
			outcome = "removed"
			if t.Kind == "group" && t.Own {
				// closed in the platform's name; those who were in it are told why
				if err := a.setOwnGroupStatus(ctx, tx, t, "removed"); err != nil {
					return err
				}
				if err := a.ownDissolvedTell(ctx, tx, t.ID, t.CustomerID, strings.SplitN(t.Body, "\n", 2)[0], in.Rule); err != nil {
					return err
				}
			} else if err := setTargetStatus(ctx, tx, t, "removed"); err != nil {
				return err
			}
			kindOf := "remove"
			if in.Decision == "severe" {
				kindOf = "severe"
			}
			if t.Kind != "post" || len(t.Media) == 0 || t.Media[0].T != "video" {
				in.AtSecs, in.Copied = nil, false
			}
			act, err := a.recordAction(ctx, tx, actionIn{CaseID: id, Kind: kindOf, Target: t, Rule: in.Rule, Auto: auto, Note: in.Note, By: actor.ID,
				AtSecs: in.AtSecs, Copied: in.Copied})
			if err != nil {
				return err
			}
			stopped := ""
			if in.Copied {
				if stopped, err = videoStops(ctx, tx, t); err != nil {
					return err
				}
			}
			if t.CustomerID != 0 {
				if err := strike(ctx, tx, t.CustomerID); err != nil {
					return err
				}
				if err := a.noticeAction(ctx, tx, rules, act); err != nil {
					return err
				}
				// in the market, the seller or the buyer is stopped there, not in the community (§8.6)
				switch {
				case in.MuteDays != 0 && (t.Kind == "house" || t.Kind == "house_want" || t.House):
					// homes: 停用房源 (docs/HOMES_DESIGN.md FY68)
					if _, err := a.houseOff(ctx, tx, actor, t.CustomerID, in.MuteDays, in.Rule, in.Note, id); err != nil {
						return err
					}
				case in.MuteDays != 0 && (t.Kind == "listing" || t.Market):
					if _, err := a.marketOff(ctx, tx, actor, t.CustomerID, in.MuteDays, in.Rule, in.Note, id); err != nil {
						return err
					}
				case in.MuteDays != 0:
					if _, err := a.mute(ctx, tx, actor, t.CustomerID, in.MuteDays, in.Rule, in.Note, id); err != nil {
						return err
					}
				}
			} else if t.BranchID != 0 {
				storeNote = &storeNoteJob{BranchID: t.BranchID, Text: storeRemovedText(t, in, rules.AppealDays) + stopped}
				if err := enqueue(ctx, tx, "community_store_note", storeNote); err != nil {
					return err
				}
				// a store's home or its message in a home's conversation:
				// 停用房源 of the store (docs/HOMES_DESIGN.md FY68)
				if in.MuteDays != 0 && (t.Kind == "house" || t.House) {
					if _, err := a.houseOffStore(ctx, tx, actor, t.BranchID, in.MuteDays, in.Rule, in.Note, id); err != nil {
						return err
					}
				}
			}
		}
		// a store kept out of the plaza for a while (§11.4)
		if in.PauseDays != 0 && in.Decision != "keep" && t != nil && t.Author == "brand" && t.BranchID != 0 {
			if err := a.pausePlaza(ctx, tx, actor, t.BranchID, in.PauseDays, in.Rule, in.Note, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$2, decision=$3, rule=$4, note=$5
			WHERE id=$1`, id, actor.ID, in.Decision, in.Rule, in.Note); err != nil {
			return err
		}
		// a post of an account of the platform: its key hears (docs/OPS_API_DESIGN.md YY41)
		if kind == "post" {
			if err := opsDecided(ctx, tx, target, in.Decision, outcome, in.Rule); err != nil {
				return err
			}
		}
		// someone asked for what an account of the platform wrote to come down (YY92): they hear by email
		if slices.Contains(sources, "ops_takedown") {
			if err := opsTakedownsDecided(ctx, tx, actor, id, outcome); err != nil {
				return err
			}
		}
		if err := a.tellReporters(ctx, tx, kind, target, outcome); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.decide", "moderation_case", id,
			map[string]any{"decision": in.Decision, "rule": in.Rule, "kind": kind, "target": target, "mute_days": in.MuteDays, "pause_days": in.PauseDays,
				"copied": in.Copied, "at_secs": in.AtSecs})
	})
	return err
}

// strike counts a decision against a customer: their level is "limited"
// for a while (§12.1).
func strike(ctx context.Context, q Querier, customerID int64) error {
	if _, err := communityProfile(ctx, q, customerID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE community_profiles SET strikes = strikes + 1, struck_at = now() WHERE customer_id=$1`, customerID)
	return err
}

// actionIn is a decision put down.
type actionIn struct {
	CaseID     int64
	Kind       string
	Target     *modTarget
	CustomerID int64
	Rule       int
	Auto       bool
	Until      *time.Time
	Days       int
	Removed    int
	Targets    []map[string]any
	Note       string
	By         int64
	// AtSecs and Copied: of a post with a video (DecideIn)
	AtSecs *int
	Copied bool
}

func (a *App) recordAction(ctx context.Context, tx pgx.Tx, in actionIn) (int64, error) {
	var tk, excerpt string
	var tid, branchID, brandID int64
	customerID := in.CustomerID
	if in.Target != nil {
		tk, tid, excerpt = in.Target.Kind, in.Target.ID, cutText(strings.Join(strings.Fields(in.Target.Body), " "), 60)
		if in.Target.Kind == "group" && in.Target.Own {
			excerpt = cutText(strings.SplitN(in.Target.Body, "\n", 2)[0], 60) // its name
		}
		if excerpt == "" && len(in.Target.Media) > 0 && in.Target.Media[0].T == "video" {
			excerpt = videoExcerpt("", float64(in.Target.Media[0].Secs))
		}
		if in.Target.CustomerID != 0 {
			customerID = in.Target.CustomerID
		} else {
			branchID, brandID = in.Target.BranchID, in.Target.BrandID
		}
	}
	targets := in.Targets
	if targets == nil {
		targets = []map[string]any{}
	}
	tj, _ := json.Marshal(targets)
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO moderation_actions (case_id, kind, customer_id, branch_id, brand_id, target_kind, target_id, excerpt,
			rule, auto, until, days, removed, targets, note, by_admin, at_secs, copied)
		VALUES (nullif($1,0),$2,nullif($3,0),nullif($4,0),nullif($5,0),$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,nullif($16,0),$17,$18) RETURNING id`,
		in.CaseID, in.Kind, customerID, branchID, brandID, tk, tid, excerpt, in.Rule, in.Auto, in.Until, in.Days, in.Removed, tj,
		cutText(in.Note, 1000), in.By, in.AtSecs, in.Copied).Scan(&id)
	return id, err
}

// mute keeps a customer from writing for days (-1: for ever). They can
// still read, like and order (§11.4).
func (a *App) mute(ctx context.Context, tx pgx.Tx, actor AdminActor, customerID int64, days, rule int, note string, caseID int64) (int64, error) {
	if days == 0 {
		return 0, nil
	}
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return 0, err
	}
	var until time.Time
	if err := tx.QueryRow(ctx, `UPDATE community_profiles SET muted_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
			ELSE greatest(coalesce(muted_until, now()), now() + make_interval(days => $2)) END
		WHERE customer_id=$1 RETURNING muted_until`, customerID, days).Scan(&until); err != nil {
		return 0, err
	}
	id, err := a.recordAction(ctx, tx, actionIn{CaseID: caseID, Kind: "mute", CustomerID: customerID, Rule: rule, Until: &until, Days: days, Note: note, By: actor.ID})
	if err != nil {
		return 0, err
	}
	// muted for good: the groups they made go to the next one (docs/USER_GROUP_DESIGN.md ZQ16)
	if days < 0 {
		if err := a.ownOwnerMuted(ctx, tx, customerID); err != nil {
			return 0, err
		}
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	return id, a.noticeAction(ctx, tx, rules, id)
}

// remute sets a customer's mute from the mutes still running, each for its
// own days from when it was given (a later shorter one kept the longer
// end in its until): none, and they can write again.
func remute(ctx context.Context, tx pgx.Tx, customerID, overturned int64) error {
	_, err := tx.Exec(ctx, `UPDATE community_profiles SET muted_until = (SELECT max(CASE WHEN days < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
			ELSE created_at + make_interval(days => days) END) FROM moderation_actions
		WHERE customer_id=$1 AND kind='mute' AND lifted_at IS NULL AND appeal <> 'overturned' AND id <> $2
			AND (days < 0 OR created_at + make_interval(days => days) > now()))
		WHERE customer_id=$1`, customerID, overturned)
	return err
}

// MuteIn is a mute from a person's page.
type MuteIn struct {
	Days int    `json:"days"`
	Rule int    `json:"rule"`
	Note string `json:"note"`
}

// MuteCustomer mutes a customer from their page (§11.4).
func (a *App) MuteCustomer(ctx context.Context, actor AdminActor, customerID int64, in MuteIn) error {
	if in.Days == 0 || !slices.Contains(muteDays, in.Days) {
		return ErrValidation("mute for 1, 7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		if _, err := a.mute(ctx, tx, actor, customerID, in.Days, in.Rule, strings.TrimSpace(in.Note), 0); err != nil {
			return err
		}
		if err := strike(ctx, tx, customerID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.mute", "customer", customerID, map[string]any{"days": in.Days, "rule": in.Rule})
	})
}

func customerExists(ctx context.Context, q Querier, id int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id=$1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// UnmuteCustomer lifts a mute early.
func (a *App) UnmuteCustomer(ctx context.Context, actor AdminActor, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE community_profiles SET muted_until=NULL WHERE customer_id=$1 AND muted_until > now()`, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_MUTED", "this customer is not muted")
		}
		// a severe one's mute, not a severe removal with no mute (until NULL):
		// what it took down stays down (review 5b80f72 B24-23)
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE customer_id=$1 AND lifted_at IS NULL
			AND ((kind = 'mute' AND (until IS NULL OR until > now())) OR (kind = 'severe' AND until > now()))`, customerID); err != nil {
			return err
		}
		if err := tell(ctx, tx, customerID, Message{Kind: "community", Title: "你的禁言已解除", TitleEn: "You can write in the community again",
			Link: "/me/community", Key: "community.unmuted"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.unmute", "customer", customerID, nil)
	})
}

// CleanupIn takes down everything a customer wrote over the last days.
type CleanupIn struct {
	Days int    `json:"days"`
	Rule int    `json:"rule"`
	Note string `json:"note"`
}

// CleanupCustomer takes down all of a customer's posts and comments of the
// last 1, 7 or 30 days in one go (spam, harassment), with one notice (§11.4).
func (a *App) CleanupCustomer(ctx context.Context, actor AdminActor, customerID int64, in CleanupIn) (int, error) {
	if !slices.Contains([]int{1, 7, 30}, in.Days) {
		return 0, ErrValidation("clean up 1, 7 or 30 days")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return 0, ErrValidation("say which rule it breaks")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		var targets []map[string]any
		for _, k := range []string{"post", "comment", "news_comment"} {
			table := modTable(k)
			rows, err := tx.Query(ctx, `SELECT id FROM `+table+` WHERE customer_id=$1 AND created_at > now() - make_interval(days => $2)
				AND status IN ('checking', 'pending', 'published', 'folded') FOR UPDATE`, customerID, in.Days)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			for _, id := range ids {
				t, err := a.loadTarget(ctx, tx, k, id, false)
				if err != nil {
					return err
				}
				if err := setTargetStatus(ctx, tx, t, "removed"); err != nil {
					return err
				}
				targets = append(targets, map[string]any{"k": k, "id": id})
				// what was waiting for a decision has one now
				if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), closed_by=$3, decision='remove', rule=$4,
					note='清理' WHERE target_kind=$1 AND target_id=$2 AND status='open'`, k, id, actor.ID, in.Rule); err != nil {
					return err
				}
				// and those who reported it are told (review 5b80f72 B24-19)
				if err := a.tellReporters(ctx, tx, k, id, "removed"); err != nil {
					return err
				}
			}
		}
		// one whose video is on its way never was out: it goes, its video too
		if _, err := tx.Exec(ctx, `WITH gone AS (UPDATE posts SET status='removed', gone_at=now(), never_out=true WHERE customer_id=$1 AND status='preparing' RETURNING media)
			UPDATE videos SET state='failed', error='cancelled', touched_at=now() WHERE state NOT IN ('ready', 'failed')
				AND id IN (SELECT `+postVideoID+` FROM gone)`, customerID); err != nil {
			return err
		}
		n = len(targets)
		act, err := a.recordAction(ctx, tx, actionIn{Kind: "cleanup", CustomerID: customerID, Rule: in.Rule, Days: in.Days, Removed: n,
			Targets: targets, Note: strings.TrimSpace(in.Note), By: actor.ID})
		if err != nil {
			return err
		}
		if err := strike(ctx, tx, customerID); err != nil {
			return err
		}
		if n > 0 {
			if err := a.noticeAction(ctx, tx, rules, act); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "community.cleanup", "customer", customerID, map[string]any{"days": in.Days, "removed": n, "rule": in.Rule})
	})
	return n, err
}

// ---- notices ----

// storeNoteJob is a platform message to a store (§16: a store's post was taken down).
type storeNoteJob struct {
	BranchID int64  `json:"branch_id"`
	Text     string `json:"text"`
}

func (a *App) runStoreNote(ctx context.Context, j storeNoteJob) error {
	var name string
	if err := a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, j.BranchID).Scan(&name); isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	return a.sendPlatformNote(ctx, j.BranchID, j.Text)
}

func storeRemovedText(t *modTarget, in DecideIn, appealDays int) string {
	rule := in.Rule
	what, where := "动态", "店铺动态"
	switch t.Kind {
	case "comment":
		what = "回复"
	case "gmsg":
		what = "群消息"
	case "group":
		return fmt.Sprintf("你的客户群“%s”被平台解散了。原因：违反社区规范第 %d 条。觉得处理错了，可以联系平台客服。",
			cutText(strings.SplitN(t.Body, "\n", 2)[0], 30), rule)
	case "job", "deal":
		what, where = hireTargetText(t)
	case "house":
		what, where = "房源", "房源"
	case "house_want":
		what, where = "求租求购", "房屋 > 求租求购"
	}
	why := fmt.Sprintf("违反社区规范第 %d 条", rule)
	if in.Copied {
		why = "视频被认定不是自己拍的"
	}
	if in.AtSecs != nil {
		why += fmt.Sprintf("（视频第 %s）", videoClock(float64(*in.AtSecs)))
	}
	return fmt.Sprintf("你的一条%s被平台删除了：“%s”。原因：%s。觉得处理错了，可以在 %d 天内到“%s”里点“申诉”。",
		what, cutText(strings.Join(strings.Fields(t.Body), " "), 40), why, appealDays, where)
}

// noticeAction tells a customer what was done and how to appeal (§11.4).
func (a *App) noticeAction(ctx context.Context, tx pgx.Tx, rules CommunityRules, actionID int64) error {
	var kind, excerpt, target, why string
	var customerID *int64
	var rule, days, removed int
	var until *time.Time
	var at *int
	var copied bool
	if err := tx.QueryRow(ctx, `SELECT kind, customer_id, excerpt, target_kind, rule, days, removed, until, note, at_secs, copied FROM moderation_actions WHERE id=$1`, actionID).
		Scan(&kind, &customerID, &excerpt, &target, &rule, &days, &removed, &until, &why, &at, &copied); err != nil {
		return err
	}
	if customerID == nil {
		return nil
	}
	args := map[string]string{"excerpt": excerpt, "rule": fmt.Sprint(rule), "days": fmt.Sprint(days), "n": fmt.Sprint(removed),
		"appeal_days": fmt.Sprint(rules.AppealDays), "what": target}
	m := Message{Kind: "community", Link: fmt.Sprintf("/me/community?action=%d", actionID), Args: args}
	switch {
	case slices.Contains(heatActionKinds, kind):
		// what the platform decided about a hot post's reach, and why
		// (docs/PLAZA_HEAT_DESIGN.md §8, §11)
		args["why"] = why
		m.Key = "community." + kind
		switch kind {
		case "reach_hold":
			m.Title, m.TitleEn = "你的一条热门动态暂时不再往更远的城市展示", "A trending post of yours is not shown to cities further away for now"
			m.Body = fmt.Sprintf("“%s”。原因：%s。可以在 %d 天内申诉。", excerpt, why, rules.AppealDays)
			m.BodyEn = fmt.Sprintf("“%s”. Why: %s. You can appeal within %d days.", excerpt, why, rules.AppealDays)
		case "reach_local":
			m.Title, m.TitleEn = "你的一条动态现在只在本城展示", "A post of yours is now shown in its own city only"
			m.Body = fmt.Sprintf("“%s”。原因：%s。可以在 %d 天内申诉。", excerpt, why, rules.AppealDays)
			m.BodyEn = fmt.Sprintf("“%s”. Why: %s. You can appeal within %d days.", excerpt, why, rules.AppealDays)
		default:
			m.Title, m.TitleEn = "你的一条动态被认定刷热度", "The heat of a post of yours was found to be made up"
			m.Body = fmt.Sprintf("“%s” 的热度已清零，%d 天内你的动态只在本城展示。原因：%s。可以在 %d 天内申诉。", excerpt, days, why, rules.AppealDays)
			m.BodyEn = fmt.Sprintf("“%s” has no heat any more, and for %d days your posts are shown in your own city only. Why: %s. You can appeal within %d days.",
				excerpt, days, why, rules.AppealDays)
		}
	case kind == "plaza_out":
		m.Key = "community.plaza_out"
		m.Title, m.TitleEn = "你的一条动态不进附近广场了", "A post of yours is no longer shown in the plaza"
		m.Body = fmt.Sprintf("“%s” 违反社区规范第 %d 条，只在你的主页显示。可以在 %d 天内申诉。", excerpt, rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” breaks rule %d of the community: it is shown on your page only. You can appeal within %d days.", excerpt, rule, rules.AppealDays)
	case (kind == "remove" || kind == "severe") && target == "person":
		m.Key = "community.removed.person"
		m.Title, m.TitleEn = "你的昵称、头像、封面和签名已被重置", "Your name, picture, cover and line were reset"
		m.Body = fmt.Sprintf("“%s” 违反社区规范第 %d 条。可以在 %d 天内申诉。", excerpt, rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” breaks rule %d of the community. You can appeal within %d days.", excerpt, rule, rules.AppealDays)
	case (kind == "remove" || kind == "severe") && target == "group":
		// a group customers made, closed (ZQ27); its owner can appeal
		m.Key = "community.removed.group"
		m.Title, m.TitleEn = "你的群已被平台解散", "The platform closed your group"
		m.Body = fmt.Sprintf("群“%s”违反社区规范第 %d 条。可以在 %d 天内申诉。", excerpt, rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” breaks rule %d of the community. You can appeal within %d days.", excerpt, rule, rules.AppealDays)
	case (kind == "remove" || kind == "severe") && copied:
		m.Key = "community.removed.copied"
		m.Title, m.TitleEn = "你的视频已被删除", "Your video was taken down"
		m.Body = fmt.Sprintf("“%s” 被认定不是自己拍的。再有一次，30 天不能发视频。可以在 %d 天内申诉。", excerpt, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” was found not to be your own. Once more, and you post no videos for 30 days. You can appeal within %d days.", excerpt, rules.AppealDays)
	case (kind == "remove" || kind == "severe") && at != nil:
		m.Key = "community.removed.video"
		args["at"] = videoClock(float64(*at))
		m.Title, m.TitleEn = "你的视频已被删除", "Your video was taken down"
		m.Body = fmt.Sprintf("“%s” 第 %s 处违反社区规范第 %d 条。可以在 %d 天内申诉。", excerpt, args["at"], rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” breaks rule %d of the community at %s. You can appeal within %d days.", excerpt, rule, args["at"], rules.AppealDays)
	case kind == "remove" || kind == "severe":
		m.Key = "community.removed." + target
		m.Title, m.TitleEn = "你的内容已被删除", "Something you wrote was taken down"
		m.Body = fmt.Sprintf("“%s” 违反社区规范第 %d 条。可以在 %d 天内申诉。", excerpt, rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("“%s” breaks rule %d of the community. You can appeal within %d days.", excerpt, rule, rules.AppealDays)
	case kind == "mute":
		if until != nil && until.Year() >= 9000 {
			m.Key = "community.muted_forever"
			m.Title, m.TitleEn = "你已被永久禁言", "You can no longer write in the community"
		} else {
			m.Key = "community.muted"
			if until != nil {
				args["until"] = until.UTC().Format(time.RFC3339)
			}
			m.Title, m.TitleEn = fmt.Sprintf("你被禁言 %d 天", days), fmt.Sprintf("You cannot write in the community for %d days", days)
		}
		m.Body = fmt.Sprintf("违反社区规范第 %d 条。禁言期间不能发言和评论，可以正常点单。", rule)
		m.BodyEn = fmt.Sprintf("Rule %d of the community. You can still read and order.", rule)
	case kind == "market_off":
		m.Kind = "market"
		if until != nil && until.Year() >= 9000 {
			m.Key = "community.market_off_forever"
			m.Title, m.TitleEn = "你已被永久停用二手", "You can no longer list things or start conversations in the market"
		} else {
			m.Key = "community.market_off"
			if until != nil {
				args["until"] = until.UTC().Format(time.RFC3339)
			}
			m.Title, m.TitleEn = fmt.Sprintf("你被停用二手 %d 天", days), fmt.Sprintf("You cannot list things in the market for %d days", days)
		}
		m.Body = fmt.Sprintf("违反社区规范第 %d 条。期间不能发闲置、不能发起买卖会话，在卖的已下架；可以正常点单。可以在 %d 天内申诉。", rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("Rule %d of the community. What you had up was taken off; you can still order. You can appeal within %d days.", rule, rules.AppealDays)
	case kind == "house_off":
		// 停用房源 (docs/HOMES_DESIGN.md FY68)
		m.Kind, m.Link = "community", "/me/homes"
		if until != nil && until.Year() >= 9000 {
			m.Key = "community.house_off_forever"
			m.Title, m.TitleEn = "你已被永久停用房屋", "You can no longer list homes or ask about them"
		} else {
			m.Key = "community.house_off"
			if until != nil {
				args["until"] = until.UTC().Format(time.RFC3339)
			}
			m.Title, m.TitleEn = fmt.Sprintf("你被停用房屋 %d 天", days), fmt.Sprintf("You cannot list homes for %d days", days)
		}
		m.Body = fmt.Sprintf("违反社区规范第 %d 条。期间不能发房源、不能问房，在发的已下架；可以正常点单。可以在 %d 天内申诉。", rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("Rule %d of the community. What you had up was taken off; you can still order. You can appeal within %d days.", rule, rules.AppealDays)
	case kind == "hire_off_customer":
		// 停用招聘 of a person (OPEN_HIRING_DESIGN §7.3)
		m.Kind, m.Link = "jobs", fmt.Sprintf("/me/hiring?action=%d", actionID)
		if until != nil && until.Year() >= 9000 {
			m.Key = "community.hire_off_forever"
			m.Title, m.TitleEn = "你已被永久停用招聘", "You can no longer post jobs"
		} else {
			m.Key = "community.hire_off"
			if until != nil {
				args["until"] = until.UTC().Format(time.RFC3339)
			}
			m.Title, m.TitleEn = fmt.Sprintf("你被停用招聘 %d 天", days), fmt.Sprintf("You cannot post jobs for %d days", days)
		}
		m.Body = fmt.Sprintf("违反社区规范第 %d 条。期间不能发职位，在招的职位暂时不显示；可以正常点单和求职。可以在 %d 天内申诉。", rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("Rule %d of the community. Your jobs are not shown meanwhile; you can still order and apply to jobs. You can appeal within %d days.", rule, rules.AppealDays)
	case kind == "cleanup":
		m.Key = "community.cleanup"
		m.Title, m.TitleEn = fmt.Sprintf("你最近 %d 天的 %d 条发言已被清理", days, removed), fmt.Sprintf("%d of your posts and comments of the last %d days were taken down", removed, days)
		m.Body = fmt.Sprintf("违反社区规范第 %d 条。可以在 %d 天内申诉。", rule, rules.AppealDays)
		m.BodyEn = fmt.Sprintf("Rule %d of the community. You can appeal within %d days.", rule, rules.AppealDays)
	}
	return tell(ctx, tx, *customerID, m)
}

func restoredLink(t *modTarget) string {
	if t.Kind == "gmsg" {
		return fmt.Sprintf("/groups/%d", t.PostID)
	}
	if t.Kind == "news_comment" {
		return fmt.Sprintf("/news/%d", t.PostID)
	}
	return fmt.Sprintf("/p/%d", t.PostID)
}

// noticeRestored tells a customer their hidden words are back (§11.4).
func (a *App) noticeRestored(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	if t.CustomerID == 0 {
		return nil
	}
	excerpt := cutText(strings.Join(strings.Fields(t.Body), " "), 60)
	link := restoredLink(t)
	switch {
	case t.Kind == "listing":
		link = fmt.Sprintf("/market/%d", t.ID)
	case t.Kind == "house":
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM house_listings WHERE id=$1`, t.ID).Scan(&code); err != nil {
			return err
		}
		link = "/homes/" + code
	case t.Kind == "house_want":
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM house_wants WHERE id=$1`, t.ID).Scan(&code); err != nil {
			return err
		}
		link = "/homes/wanted/" + code
	case t.Kind == "review":
		link = fmt.Sprintf("/market/%d", t.PostID)
	case t.Kind == "deal" && t.DM:
		link = fmt.Sprintf("/me/chats/%d", t.PostID)
	case t.Kind == "deal" && (t.Market || t.House):
		link = fmt.Sprintf("/me/deals/%d", t.PostID)
	case t.Kind == "deal" && t.Yp:
		link = fmt.Sprintf("/me/yp-chats/%d", t.PostID)
	case t.Kind == "deal" && t.Ops:
		link = fmt.Sprintf("/me/ops-chats/%d", t.PostID)
	case t.Kind == "deal":
		// a message of a conversation: PostID is its conversation
		var app int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(application_id, 0) FROM deal_threads WHERE id=$1`, t.PostID).Scan(&app); err != nil {
			return err
		}
		link = fmt.Sprintf("/me/jobs/%d", app)
	}
	return tell(ctx, tx, t.CustomerID, Message{Kind: "community", Title: "你的内容已恢复显示", TitleEn: "What you wrote is shown again",
		Body: "“" + excerpt + "”", BodyEn: "“" + excerpt + "”", Link: link, Key: "community.restored",
		Args: map[string]string{"excerpt": excerpt}})
}

// tellReporters tells those who reported what came of it, without saying
// what was done to the writer (§11.3).
// contentGone: what its writer (or the post's) took down has nothing left
// to decide: its open case is closed with note, and those who reported it
// are told it is gone (review 5b80f72 B24-19).
func (a *App) contentGone(ctx context.Context, tx pgx.Tx, kind string, id int64, note string) error {
	if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), note=$3
		WHERE target_kind=$1 AND target_id=$2 AND status='open'`, kind, id, note); err != nil {
		return err
	}
	// who asked for it to come down is answered: it is down (review bea0966 B54a-12)
	if kind == "post" || kind == "comment" {
		if err := opsTakedownsGone(ctx, tx, `target_kind = $4 AND target_id = $5`, kind, id); err != nil {
			return err
		}
	}
	return a.tellReporters(ctx, tx, kind, id, "removed")
}

func (a *App) tellReporters(ctx context.Context, tx pgx.Tx, kind string, id int64, outcome string) error {
	rows, err := tx.Query(ctx, `UPDATE content_reports SET outcome=$3 WHERE target_kind=$1 AND target_id=$2 AND outcome=''
		RETURNING coalesce(customer_id, 0)`, kind, id, outcome)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, c := range ids {
		if c == 0 {
			continue
		}
		m := Message{Kind: "community", Key: "community.report_" + outcome, Link: "/messages/notices"}
		if outcome == "removed" {
			m.Title, m.TitleEn = "你举报的内容已删除", "What you reported was taken down"
		} else {
			m.Title, m.TitleEn = "你举报的内容没有发现违规", "What you reported does not break the rules"
		}
		if err := tell(ctx, tx, c, m); err != nil {
			return err
		}
	}
	return nil
}

// ---- appeals ----

// ModAction is a decision as its writer, or the platform, sees it.
type ModAction struct {
	ID       int64      `json:"id"`
	Kind     string     `json:"kind"`
	Target   string     `json:"target_kind"`
	TargetID int64      `json:"target_id"`
	Excerpt  string     `json:"excerpt"`
	Rule     int        `json:"rule"`
	Auto     bool       `json:"auto"`
	Until    *time.Time `json:"until,omitempty"`
	Forever  bool       `json:"forever,omitempty"`
	Days     int        `json:"days"`
	Removed  int        `json:"removed"`
	Note     string     `json:"note,omitempty"`
	// AtSecs: the second of the video it is about; Copied: the video was
	// found not to be the writer's own
	AtSecs      *int       `json:"at_secs,omitempty"`
	Copied      bool       `json:"copied,omitempty"`
	At          time.Time  `json:"at"`
	Lifted      bool       `json:"lifted,omitempty"`
	Appeal      string     `json:"appeal"`
	AppealText  string     `json:"appeal_text,omitempty"`
	AppealAt    *time.Time `json:"appeal_at,omitempty"`
	AppealNote  string     `json:"appeal_note,omitempty"`
	AppealUntil *time.Time `json:"appeal_until,omitempty"`
	// for the platform
	By         string `json:"by,omitempty"`
	AppealBy   string `json:"appeal_by,omitempty"`
	CustomerID int64  `json:"customer_id,omitempty"`
	BranchID   int64  `json:"branch_id,omitempty"`
	Who        string `json:"who,omitempty"`
	// CaseID is where the platform reads all of it again
	CaseID int64 `json:"case_id,omitempty"`
}

func (a *App) modActions(ctx context.Context, where string, args ...any) ([]ModAction, error) {
	return a.modActionsBy(ctx, `m.id DESC`, where, args...)
}

// modActionsBy is modActions in another order.
func (a *App) modActionsBy(ctx context.Context, order, where string, args ...any) ([]ModAction, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.kind, m.target_kind, m.target_id, m.excerpt, m.rule, m.auto, m.until, m.days, m.removed, m.note,
			m.created_at, m.lifted_at IS NOT NULL, m.appeal, m.appeal_text, m.appeal_at, m.appeal_note, coalesce(u.display_name, ''), coalesce(v.display_name, ''),
			coalesce(m.customer_id, 0), coalesce(m.branch_id, 0), coalesce(nullif(c.nickname, ''), b.name, ''), m.at_secs, m.copied,
			coalesce((SELECT max(k.id) FROM moderation_cases k WHERE k.target_kind = m.target_kind AND k.target_id = m.target_id), 0)
		FROM moderation_actions m LEFT JOIN users u ON u.id = m.by_admin LEFT JOIN users v ON v.id = m.appeal_by
			LEFT JOIN customers c ON c.id = m.customer_id LEFT JOIN branches b ON b.id = m.branch_id
		WHERE `+where+` ORDER BY `+order+` LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ModAction, error) {
		var m ModAction
		err := r.Scan(&m.ID, &m.Kind, &m.Target, &m.TargetID, &m.Excerpt, &m.Rule, &m.Auto, &m.Until, &m.Days, &m.Removed, &m.Note,
			&m.At, &m.Lifted, &m.Appeal, &m.AppealText, &m.AppealAt, &m.AppealNote, &m.By, &m.AppealBy, &m.CustomerID, &m.BranchID, &m.Who, &m.AtSecs, &m.Copied, &m.CaseID)
		if m.Until != nil && m.Until.Year() >= 9000 {
			m.Until, m.Forever = nil, true
		}
		if m.Appeal == "" {
			u := m.At.Add(time.Duration(rules.AppealDays) * 24 * time.Hour)
			if u.After(time.Now()) {
				m.AppealUntil = &u
			}
		}
		return m, err
	})
}

// MyCommunityActions are the decisions about a customer, for "我的 → 社区记录".
func (a *App) MyCommunityActions(ctx context.Context, customerID int64) ([]ModAction, error) {
	list, err := a.modActions(ctx, `m.customer_id=$1`, customerID)
	for i := range list {
		list[i].By, list[i].AppealBy, list[i].Who, list[i].CaseID = "", "", "", 0
		// the platform's note is its own, but for what it decided about a hot
		// post's reach: there it is the reason the writer was told
		if !slices.Contains(heatActionKinds, list[i].Kind) {
			list[i].Note = ""
		}
	}
	return list, err
}

// StoreCommunityActions are the decisions about a store's posts and answers.
func (a *App) StoreCommunityActions(ctx context.Context, branchID int64) ([]ModAction, error) {
	list, err := a.modActions(ctx, `m.branch_id=$1`, branchID)
	for i := range list {
		list[i].By, list[i].AppealBy, list[i].Who, list[i].CaseID = "", "", "", 0
		if !slices.Contains(heatActionKinds, list[i].Kind) {
			list[i].Note = ""
		}
	}
	return list, err
}

// AppealIn is an appeal.
type AppealIn struct {
	Text string `json:"text"`
}

// Appeal appeals a decision once, within the days the rules give (§11.5).
func (a *App) Appeal(ctx context.Context, who Reporter, actionID int64, in AppealIn) error {
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		return ErrValidation("say why it was wrong")
	}
	if utf8.RuneCountInString(in.Text) > 1000 {
		return ErrValidation("the appeal is at most 1000 characters")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var appeal string
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT appeal, created_at FROM moderation_actions WHERE id=$1
			AND (($2::bigint <> 0 AND customer_id=$2) OR ($3::bigint <> 0 AND branch_id=$3)) FOR UPDATE`, actionID, who.CustomerID, who.BranchID).
			Scan(&appeal, &at)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if appeal != "" {
			return Err(http.StatusConflict, "APPEALED", "this decision was appealed already: one appeal each")
		}
		if time.Since(at) > time.Duration(rules.AppealDays)*24*time.Hour {
			return Err(http.StatusConflict, "APPEAL_LATE", fmt.Sprintf("an appeal is made within %d days", rules.AppealDays))
		}
		_, err = tx.Exec(ctx, `UPDATE moderation_actions SET appeal='open', appeal_text=$2, appeal_at=now() WHERE id=$1`, actionID, in.Text)
		return err
	})
}

// Appeals lists the appeals: open ones first, oldest first.
func (a *App) Appeals(ctx context.Context, status string) ([]ModAction, error) {
	switch status {
	case "", "open":
		// the oldest first: past the list's 100 the newest wait, not the
		// oldest (review 5b80f72 B24-12)
		return a.modActionsBy(ctx, `m.appeal_at, m.id`, `m.appeal='open'`)
	case "done":
		return a.modActions(ctx, `m.appeal IN ('upheld', 'overturned')`)
	}
	return nil, ErrValidation("unknown status")
}

// AppealDecision is the platform's answer to an appeal.
type AppealDecision struct {
	Overturn bool   `json:"overturn"`
	Note     string `json:"note"`
}

// DecideAppeal answers an appeal (§11.5). Overturned, the words are shown
// again, the mute is lifted and the decision no longer counts against them.
// Another administrator should answer; with only one, the same may, and the
// log says so.
func (a *App) DecideAppeal(ctx context.Context, actor AdminActor, actionID int64, in AppealDecision) error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	var note *storeNoteJob
	// a post whose reach the appeal gave back: worked out again at once
	var heatBack int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, appeal, tk, excerpt string
		var customerID, branchID *int64
		var tid int64
		var by *int64
		var targetsJSON []byte
		var caseID *int64
		err := tx.QueryRow(ctx, `SELECT kind, appeal, customer_id, branch_id, target_kind, target_id, excerpt, by_admin, targets, case_id
			FROM moderation_actions WHERE id=$1 FOR UPDATE`, actionID).Scan(&kind, &appeal, &customerID, &branchID, &tk, &tid, &excerpt, &by, &targetsJSON, &caseID)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if appeal != "open" {
			return Err(http.StatusConflict, "NO_APPEAL", "there is no open appeal on this decision")
		}
		result := "upheld"
		if in.Overturn {
			result = "overturned"
			var targets []struct {
				K  string `json:"k"`
				ID int64  `json:"id"`
			}
			_ = json.Unmarshal(targetsJSON, &targets)
			if tk != "" {
				targets = append(targets, struct {
					K  string `json:"k"`
					ID int64  `json:"id"`
				}{tk, tid})
			}
			// a decision about how far a post is read, or that it is not in the
			// plaza, took nothing down: one removed since for something else
			// stays removed (review d70f746 B24-1)
			if slices.Contains(heatActionKinds, kind) || kind == "plaza_out" {
				targets = nil
			}
			for _, x := range targets {
				t, err := a.loadTarget(ctx, tx, x.K, x.ID, true)
				if err == ErrNotFound {
					continue // gone for good
				}
				if err != nil {
					return err
				}
				if t.Status == "removed" {
					if err := a.contentOut(ctx, tx, t); err != nil {
						return err
					}
				}
			}
			switch kind {
			case "plaza_out":
				// back to where it was before the decision (review 5b80f72 B24-6)
				was := "in"
				var before []struct {
					PlazaWas *string `json:"plaza_was"`
				}
				_ = json.Unmarshal(targetsJSON, &before)
				for _, x := range before {
					if x.PlazaWas != nil {
						was = *x.PlazaWas
					}
				}
				if was != "out" {
					if _, err := tx.Exec(ctx, `UPDATE posts SET plaza=$2 WHERE id=$1 AND plaza='out'`, tid, was); err != nil {
						return err
					}
				}
			case "plaza_pause", "hire_off":
				if kind == "hire_off" && branchID != nil {
					if _, err := tx.Exec(ctx, `UPDATE branches SET hire_off_until=NULL WHERE id=$1`, *branchID); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1`, actionID); err != nil {
					return err
				}
			}
			if kind == "hire_off_customer" && customerID != nil {
				if _, err := tx.Exec(ctx, `UPDATE customers SET hire_off_until=NULL WHERE id=$1`, *customerID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1`, actionID); err != nil {
					return err
				}
			}
			if slices.Contains(heatActionKinds, kind) {
				if err := heatAppealWon(ctx, tx, kind, tid); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1`, actionID); err != nil {
					return err
				}
				heatBack = tid
			}
			if kind == "house_off" {
				if _, err := tx.Exec(ctx, `UPDATE community_profiles SET house_off_until=NULL WHERE customer_id=$1`, customerID); err != nil {
					return err
				}
				// a store's (homes_store.go houseOffStore)
				if branchID != nil {
					if _, err := tx.Exec(ctx, `UPDATE branches SET house_off_until=NULL WHERE id=$1`, *branchID); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1`, actionID); err != nil {
					return err
				}
			}
			if kind == "market_off" {
				if _, err := tx.Exec(ctx, `UPDATE community_profiles SET market_off_until=NULL WHERE customer_id=$1`, customerID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE id=$1`, actionID); err != nil {
					return err
				}
			}
			// following (docs/FOLLOW_DESIGN.md GS82, GS83): may follow again;
			// the followers count again
			if kind == "follow_stop" && customerID != nil {
				if err := followStopUndo(ctx, tx, *customerID, actionID); err != nil {
					return err
				}
			}
			if kind == "fans_fake" {
				if err := fansFakeUndo(ctx, tx, actionID); err != nil {
					return err
				}
			}
			if kind == "mute" || kind == "severe" {
				// this decision's mute goes (a severe one's: the mute of its
				// case); the others still running stand (review 5b80f72 B24-3)
				if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE (id=$1 OR $2 = 'severe' AND kind='mute'
					AND case_id = $3) AND lifted_at IS NULL`, actionID, kind, caseID); err != nil {
					return err
				}
				if customerID != nil {
					if err := remute(ctx, tx, *customerID, actionID); err != nil {
						return err
					}
				}
			}
			// a stop given from the customer's own page counted against them by
			// itself; one of a case is counted by the case's own decision
			// (review bea0966 B51a-14)
			alone := caseID == nil && by != nil && slices.Contains([]string{"mute", "market_off", "house_off"}, kind)
			// (a decision about a hot post's reach never counted against them)
			if customerID != nil && (alone || kind != "mute" && kind != "market_off" && kind != "house_off" && kind != "plaza_out" &&
				!slices.Contains(heatActionKinds, kind) && !slices.Contains(followActionKinds, kind)) {
				if _, err := tx.Exec(ctx, `UPDATE community_profiles SET strikes = greatest(strikes - 1, 0),
					struck_at = CASE WHEN strikes <= 1 THEN NULL ELSE struck_at END WHERE customer_id=$1`, *customerID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET appeal=$2, appeal_by=$3, appeal_done_at=now(), appeal_note=$4 WHERE id=$1`,
			actionID, result, actor.ID, in.Note); err != nil {
			return err
		}
		if customerID != nil {
			m := Message{Kind: "community", Key: "community.appeal_" + result, Link: fmt.Sprintf("/me/community?action=%d", actionID),
				Args: map[string]string{"excerpt": excerpt}}
			if in.Overturn {
				m.Title, m.TitleEn = "申诉成功，已恢复", "Your appeal was upheld: it is undone"
			} else {
				m.Title, m.TitleEn = "申诉没有通过，维持原处理", "Your appeal was turned down"
			}
			m.Body, m.BodyEn = in.Note, in.Note
			if err := tell(ctx, tx, *customerID, m); err != nil {
				return err
			}
		} else if branchID != nil {
			text := "你的申诉没有通过，维持原处理。"
			switch {
			case in.Overturn && kind == "hire_off":
				text = "你的申诉通过了，门店招聘已恢复。"
			case in.Overturn && kind == "house_off":
				text = "你的申诉通过了，门店可以照常发房源了；停用时下架的房源要重新发布。"
			case in.Overturn && tk == "house":
				text = "你的申诉通过了，房源已恢复显示。"
			case in.Overturn && tk == "house_want":
				text = "你的申诉通过了，求租求购已恢复显示。"
			case in.Overturn && kind == "plaza_pause":
				text = "你的申诉通过了，门店可以照常进附近广场。"
			case in.Overturn && kind == "plaza_out":
				text = "你的申诉通过了，动态回到附近广场。"
			case in.Overturn && slices.Contains(heatActionKinds, kind):
				text = "你的申诉通过了，动态恢复按热度展示。"
			case in.Overturn && kind == "fans_fake":
				text = "你的申诉通过了，粉丝数已恢复。"
			case in.Overturn && tk == "job":
				text = "你的申诉通过了，职位已恢复显示。"
			case in.Overturn && tk == "deal":
				text = "你的申诉通过了，消息已恢复显示。"
			case in.Overturn:
				text = "你的申诉通过了，动态已恢复显示。"
			}
			if in.Note != "" {
				text += "说明：" + in.Note
			}
			note = &storeNoteJob{BranchID: *branchID, Text: text}
			if err := enqueue(ctx, tx, "community_store_note", note); err != nil {
				return err
			}
		}
		same := by != nil && *by == actor.ID
		return adminAudit(ctx, tx, actor, "community.appeal", "moderation_action", actionID,
			map[string]any{"result": result, "same_admin": same})
	})
	if err == nil && heatBack != 0 {
		a.reheat(ctx, heatBack)
	}
	return err
}

// ---- people ----

// CommunityPerson is a customer as the platform sees them in the community.
type CommunityPerson struct {
	CustomerID int64  `json:"customer_id"`
	Handle     string `json:"handle"`
	// Ops: an account of the platform (docs/OPS_API_DESIGN.md YY12: the back office always says so)
	Ops       bool       `json:"ops,omitempty"`
	Nickname  string     `json:"nickname"`
	Phone     string     `json:"phone"`
	Avatar    bool       `json:"avatar"`
	Joined    time.Time  `json:"joined"`
	Level     string     `json:"level"`
	Strikes   int        `json:"strikes"`
	Muted     *time.Time `json:"muted_until,omitempty"`
	Forever   bool       `json:"muted_forever,omitempty"`
	MarketOff *time.Time `json:"market_off_until,omitempty"`
	MarketNo  bool       `json:"market_off_forever,omitempty"`
	Listings  int        `json:"listings"`
	// HouseOff: 停用房屋 (docs/HOMES_DESIGN.md FY68); Houses: the homes they listed
	HouseOff *time.Time `json:"house_off_until,omitempty"`
	HouseNo  bool       `json:"house_off_forever,omitempty"`
	Houses   int        `json:"houses"`
	// HireOff: stopped posting jobs (OPEN_HIRING_DESIGN §7.3); Jobs: the jobs they posted
	HireOff *time.Time `json:"hire_off_until,omitempty"`
	HireNo  bool       `json:"hire_off_forever,omitempty"`
	Jobs    int        `json:"jobs"`
	// FollowStop: may not follow anyone until then (docs/FOLLOW_DESIGN.md
	// GS83); NoSuggest: kept out of "推荐关注" by the platform (GS59), with
	// NoSuggestUntil when it ends by itself
	FollowStop     *time.Time  `json:"follow_stop_until,omitempty"`
	NoSuggest      bool        `json:"no_suggest,omitempty"`
	NoSuggestUntil *time.Time  `json:"no_suggest_until,omitempty"`
	Off            bool        `json:"off"`
	Posts          int         `json:"posts"`
	Comments       int         `json:"comments"`
	Reported       int         `json:"reported"`
	Reports        int         `json:"reports"`
	Actions        []ModAction `json:"actions"`
	Recent         []ModRecent `json:"recent"`
}

// ModRecent is something a person wrote lately.
type ModRecent struct {
	Kind   string    `json:"kind"`
	ID     int64     `json:"id"`
	PostID int64     `json:"post_id"`
	Body   string    `json:"body"`
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

// CommunityPersonOf reads a customer's record in the community.
func (a *App) CommunityPersonOf(ctx context.Context, customerID int64) (*CommunityPerson, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := customerExists(ctx, a.DB, customerID); err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	p := &CommunityPerson{CustomerID: customerID, Handle: w.handle, Nickname: w.nickname, Joined: w.joined, Level: w.level(rules), Off: w.off}
	if err := a.DB.QueryRow(ctx, `SELECT c.phone, c.avatar_at IS NOT NULL, p.strikes, p.muted_until, p.market_off_until, c.hire_off_until, p.house_off_until,
			(SELECT count(*) FROM house_listings WHERE customer_id=c.id AND status <> 'deleted'),
			CASE WHEN p.follow_stop_until > now() THEN p.follow_stop_until END, CASE WHEN p.no_suggest_until > now() THEN p.no_suggest_until END,
			(SELECT count(*) FROM posts WHERE customer_id=c.id), (SELECT count(*) FROM post_comments WHERE customer_id=c.id),
			(SELECT count(*) FROM market_listings WHERE customer_id=c.id), (SELECT count(*) FROM hire_posts WHERE customer_id=c.id AND status <> 'deleted'),
			(SELECT count(*) FROM moderation_cases WHERE customer_id=c.id AND 'report' = ANY(sources)),
			(SELECT count(*) FROM content_reports WHERE customer_id=c.id)
		FROM customers c JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID).
		Scan(&p.Phone, &p.Avatar, &p.Strikes, &p.Muted, &p.MarketOff, &p.HireOff, &p.HouseOff, &p.Houses, &p.FollowStop, &p.NoSuggestUntil,
			&p.Posts, &p.Comments, &p.Listings, &p.Jobs, &p.Reported, &p.Reports); err != nil {
		return nil, err
	}
	if p.NoSuggestUntil != nil {
		if p.NoSuggest = true; p.NoSuggestUntil.Year() >= 9000 {
			p.NoSuggestUntil = nil
		}
	}
	p.Ops = opsPhone(p.Phone)
	if p.HireOff != nil {
		switch {
		case p.HireOff.Year() >= 9000:
			p.HireOff, p.HireNo = nil, true
		case !p.HireOff.After(time.Now()):
			p.HireOff = nil
		}
	}
	if p.HouseOff != nil {
		switch {
		case p.HouseOff.Year() >= 9000:
			p.HouseOff, p.HouseNo = nil, true
		case !p.HouseOff.After(time.Now()):
			p.HouseOff = nil
		}
	}
	if p.MarketOff != nil {
		switch {
		case p.MarketOff.Year() >= 9000:
			p.MarketOff, p.MarketNo = nil, true
		case !p.MarketOff.After(time.Now()):
			p.MarketOff = nil
		}
	}
	if p.Muted != nil {
		switch {
		case p.Muted.Year() >= 9000:
			p.Muted, p.Forever = nil, true
		case !p.Muted.After(time.Now()):
			p.Muted = nil
		}
	}
	if p.Actions, err = a.modActions(ctx, `m.customer_id=$1`, customerID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `(SELECT 'post', id, id, left(body, 200), status, created_at FROM posts WHERE customer_id=$1 ORDER BY id DESC LIMIT 20)
		UNION ALL (SELECT 'comment', id, post_id, left(body, 200), status, created_at FROM post_comments WHERE customer_id=$1 ORDER BY id DESC LIMIT 30)
		UNION ALL (SELECT 'listing', id, id, left(title || ' ' || body, 200), status, created_at FROM market_listings WHERE customer_id=$1 ORDER BY id DESC LIMIT 20)
		UNION ALL (SELECT 'house', id, id, left(title || ' ' || intro, 200), status, created_at FROM house_listings WHERE customer_id=$1 ORDER BY id DESC LIMIT 20)
		UNION ALL (SELECT 'house_want', id, id, left(array_to_string(places, ' ') || ' ' || note, 200), status, created_at FROM house_wants
			WHERE customer_id=$1 ORDER BY id DESC LIMIT 10)
		UNION ALL (SELECT 'job', id, id, left(title || ' ' || body, 200), status, created_at FROM hire_posts WHERE customer_id=$1 ORDER BY id DESC LIMIT 20)
		ORDER BY 6 DESC LIMIT 30`, customerID)
	if err != nil {
		return nil, err
	}
	p.Recent, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ModRecent, error) {
		var m ModRecent
		err := r.Scan(&m.Kind, &m.ID, &m.PostID, &m.Body, &m.Status, &m.At)
		return m, err
	})
	return p, err
}

// CommunityPeopleRow is one line of the people list.
type CommunityPeopleRow struct {
	CustomerID int64      `json:"customer_id"`
	Handle     string     `json:"handle"`
	Ops        bool       `json:"ops,omitempty"`
	Nickname   string     `json:"nickname"`
	Phone      string     `json:"phone"`
	Strikes    int        `json:"strikes"`
	Muted      *time.Time `json:"muted_until,omitempty"`
	Forever    bool       `json:"muted_forever,omitempty"`
	Writes     int        `json:"writes"`
	Last       *time.Time `json:"last,omitempty"`
}

// CommunityPeople finds customers who wrote in the community: by name,
// page number or phone, or those with decisions against them.
func (a *App) CommunityPeople(ctx context.Context, q, filter string) ([]CommunityPeopleRow, error) {
	q = strings.TrimSpace(q)
	where := `TRUE`
	switch filter {
	case "", "all":
	case "muted":
		where = `p.muted_until > now()`
	case "struck":
		where = `p.strikes > 0`
	default:
		return nil, ErrValidation("unknown filter")
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, p.handle, c.nickname, c.phone, p.strikes, p.muted_until,
			(SELECT count(*) FROM posts WHERE customer_id=c.id) + (SELECT count(*) FROM post_comments WHERE customer_id=c.id),
			greatest((SELECT max(created_at) FROM posts WHERE customer_id=c.id), (SELECT max(created_at) FROM post_comments WHERE customer_id=c.id))
		FROM community_profiles p JOIN customers c ON c.id = p.customer_id
		WHERE `+where+` AND ($1 = '' OR c.nickname ILIKE '%' || $1 || '%' OR p.handle = lower($1) OR `+phoneHas("c.phone", "$2")+`)
		ORDER BY p.struck_at DESC NULLS LAST, c.id DESC LIMIT 100`, q, phoneLook(q))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CommunityPeopleRow, error) {
		var m CommunityPeopleRow
		err := r.Scan(&m.CustomerID, &m.Handle, &m.Nickname, &m.Phone, &m.Strikes, &m.Muted, &m.Writes, &m.Last)
		m.Ops = opsPhone(m.Phone)
		if m.Muted != nil {
			switch {
			case m.Muted.Year() >= 9000:
				m.Muted, m.Forever = nil, true
			case !m.Muted.After(time.Now()):
				m.Muted = nil
			}
		}
		return m, err
	})
}

// ---- the rules and the word list ----

// CommunityRulesOf answers the rules in force, read fresh.
func (a *App) CommunityRulesOf(ctx context.Context) (CommunityRules, error) {
	return readCommunityRules(ctx, a.DB)
}

// SaveCommunityRules changes the community's numbers (§12, Q16–Q18).
func (a *App) SaveCommunityRules(ctx context.Context, actor AdminActor, r CommunityRules) (CommunityRules, error) {
	r.AIModel = strings.TrimSpace(r.AIModel)
	// a page or a script from before the number was there does not say it
	if r.AIPicSide == 0 {
		r.AIPicSide = aiPicSide
	}
	if r.AIPicCell == 0 {
		r.AIPicCell = aiPicCell
	}
	if err := r.check(); err != nil {
		return r, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the switch is turned on and off by itself (SetCommunityPause), never
		// by a page saved before: read under the lock it takes too, so a pause
		// pressed meanwhile is kept (review 5b80f72 B24-8)
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		cur, err := readCommunityRules(ctx, tx)
		if err != nil {
			return err
		}
		r.Paused, r.PausedAt = cur.Paused, cur.PausedAt
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=$1, updated_at=now(), updated_by=$2`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.rules", "community_settings", 0, r)
	})
	if err != nil {
		return r, err
	}
	forgetCommunity()
	return r, nil
}

// CommunityWord is one word of the list.
type CommunityWord struct {
	ID      int64     `json:"id"`
	Word    string    `json:"word"`
	Kind    string    `json:"kind"`
	Rule    int       `json:"rule"`
	Hits    int       `json:"hits"`
	By      string    `json:"by"`
	Created time.Time `json:"created_at"`
}

func (a *App) CommunityWordList(ctx context.Context) ([]CommunityWord, error) {
	rows, err := a.DB.Query(ctx, `SELECT w.id, w.word, w.kind, w.rule, w.hits, coalesce(u.display_name, ''), w.created_at
		FROM community_words w LEFT JOIN users u ON u.id = w.created_by ORDER BY w.kind, w.id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CommunityWord, error) {
		var w CommunityWord
		err := r.Scan(&w.ID, &w.Word, &w.Kind, &w.Rule, &w.Hits, &w.By, &w.Created)
		return w, err
	})
}

// WordIn adds words: one a line.
type WordIn struct {
	Words string `json:"words"`
	Kind  string `json:"kind"`
	Rule  int    `json:"rule"`
}

func (a *App) AddCommunityWords(ctx context.Context, actor AdminActor, in WordIn) (int, error) {
	// heat: words that trade something for likes and comments; a post with
	// one waits for the platform before it is read further away
	// (docs/PLAZA_HEAT_DESIGN.md §10). They break no rule.
	if in.Kind != "block" && in.Kind != "watch" && in.Kind != "rude" && in.Kind != "heat" {
		return 0, ErrValidation("unknown kind")
	}
	if in.Kind == "heat" {
		in.Rule = 0
	}
	if in.Rule < 0 || in.Rule > 6 {
		return 0, ErrValidation("unknown rule")
	}
	var words []string
	for _, w := range strings.Split(in.Words, "\n") {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if utf8.RuneCountInString(w) > 100 || normText(w) == "" {
			return 0, ErrValidation("a word is 1 to 100 characters, with letters in it: " + cutText(w, 20))
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return 0, ErrValidation("write a word")
	}
	if len(words) > 500 {
		return 0, ErrValidation("at most 500 words at a time")
	}
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		for _, w := range words {
			tag, err := tx.Exec(ctx, `INSERT INTO community_words (word, kind, rule, created_by) VALUES ($1,$2,$3,$4)
				ON CONFLICT (word) DO UPDATE SET kind=EXCLUDED.kind, rule=EXCLUDED.rule`, w, in.Kind, in.Rule, actor.ID)
			if err != nil {
				return err
			}
			n += int(tag.RowsAffected())
		}
		return adminAudit(ctx, tx, actor, "community.words_add", "community_words", 0, map[string]any{"kind": in.Kind, "rule": in.Rule, "n": len(words)})
	})
	forgetCommunity()
	return n, err
}

func (a *App) DeleteCommunityWord(ctx context.Context, actor AdminActor, id int64) error {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var w string
		err := tx.QueryRow(ctx, `DELETE FROM community_words WHERE id=$1 RETURNING word`, id).Scan(&w)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.words_delete", "community_words", id, map[string]any{"word": w})
	})
	forgetCommunity()
	return err
}

// ScanWords looks for the words of the list in what is out already (§11.1:
// "查已有内容"): what has one is put in the queue. The last 90 days.
func (a *App) ScanWords(ctx context.Context, actor AdminActor, ids []int64) (int, error) {
	if err := a.loadCommunity(ctx, true); err != nil {
		return 0, err
	}
	words, err := a.communityWords(ctx)
	if err != nil {
		return 0, err
	}
	var pick []communityWord
	for _, w := range words {
		if (len(ids) == 0 || slices.Contains(ids, w.ID)) && w.Kind != "rude" && w.Kind != "heat" && w.norm != "" {
			pick = append(pick, w)
		}
	}
	if len(pick) == 0 {
		return 0, nil
	}
	found := 0
	for _, k := range []string{"post", "comment", "news_comment"} {
		table := modTable(k)
		// one the platform kept since it was last written is not asked
		// about again (review 5b80f72 B24-15)
		changed := `t.created_at`
		if k == "post" {
			changed = `coalesce(t.edited_at, t.created_at)`
		}
		rows, err := a.DB.Query(ctx, `SELECT t.id, t.body FROM `+table+` t WHERE t.status IN ('published', 'folded', 'pending')
			AND t.created_at > now() - interval '90 days'
			AND NOT EXISTS (SELECT 1 FROM moderation_cases mc WHERE mc.target_kind = $1 AND mc.target_id = t.id AND mc.status = 'closed'
				AND mc.decision = 'keep' AND mc.closed_at > `+changed+`)
			ORDER BY t.id DESC LIMIT 20000`, k)
		if err != nil {
			return 0, err
		}
		type item struct {
			id   int64
			body string
		}
		items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
			var it item
			err := r.Scan(&it.id, &it.body)
			return it, err
		})
		if err != nil {
			return 0, err
		}
		for _, it := range items {
			n := normText(it.body)
			var hits []string
			block := false
			for _, w := range pick {
				if strings.Contains(n, w.norm) {
					hits = append(hits, w.Word)
					block = block || w.Kind == "block"
				}
			}
			if len(hits) == 0 {
				continue
			}
			err := a.inTx(ctx, func(tx pgx.Tx) error {
				t, err := a.loadTarget(ctx, tx, k, it.id, true)
				if err != nil {
					return err
				}
				priority := 2
				if block {
					priority = 1
				}
				_, err = openCase(ctx, tx, caseIn{Kind: k, ID: it.id, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "rescan",
					Priority: priority, Words: hits})
				return err
			})
			if err == ErrNotFound {
				continue // gone meanwhile: no case, not counted (review 5b80f72 B24-15)
			}
			if err != nil {
				return found, err
			}
			found++
		}
	}
	err = adminAudit(ctx, a.DB, actor, "community.words_scan", "community_words", 0, map[string]any{"found": found, "words": len(pick)})
	return found, err
}

// communityCleanup is part of the daily clean-up: what was removed or
// deleted is kept 90 days for the platform, then it is gone (Q30). The
// pictures and videos nobody used have a task of their own (PostPicturesClean).
var communityCleanup = []string{
	fmt.Sprintf(`DELETE FROM post_comments WHERE gone_at < now() - interval '%d days'`, postTrashDays),
	fmt.Sprintf(`DELETE FROM posts WHERE gone_at < now() - interval '%d days'`, postTrashDays),
	`DELETE FROM content_reports WHERE created_at < now() - interval '400 days'`,
	// the raw marks behind the posts' numbers (post_stats.go); who opened
	// and shared a post is kept for its heat and the heat's "试算" (post_heat.go)
	// who saw it is kept as long: a post's quality is counted by the people
	// who saw it, and "试算" and a post's curve look 30 days back at a window
	// of up to 30 (review bea0966 B24-3; docs/PLAZA_RECO_DESIGN.md §16.1)
	`DELETE FROM post_seen WHERE kind = 'enter' AND day < current_date - 7`,
	// a keyword's count of posts, after posts went (reco_tags.go)
	`UPDATE reco_keywords k SET posts = n.n FROM (SELECT k2.id, (SELECT count(*) FROM post_keywords pk WHERE pk.kw_id = k2.id) n FROM reco_keywords k2) n
		WHERE n.id = k.id AND k.posts <> n.n`,
	fmt.Sprintf(`DELETE FROM post_seen WHERE day < current_date - %d`, heatSeenDays),
	`DELETE FROM post_touches WHERE at < now() - interval '7 days'`,
	`DELETE FROM post_writes WHERE day < current_date - 7`,
	// whom a store opened, kept the day only; how many, 90 days (docs/PROFILE_MOMENTS_DESIGN.md §8.4)
	`DELETE FROM merchant_profile_seen WHERE day < current_date`,
	`DELETE FROM merchant_profile_views WHERE day < current_date - 90`,
}

// postPicturesInterval is how often the pictures and videos nobody uses are
// looked for: they are kept a week in any case.
const postPicturesInterval = 24 * time.Hour

// postPicturesClean: a store's video of a post and a customer's picture that
// no post, listing, home, message or page uses, a week after it was sent up.
// Everything in use is listed once and the pictures are held against the
// list: looking for each picture in all the posts took minutes with some
// hundred thousand of them (docs/PLAZA_PERF_DESIGN.md PF2).
var postPicturesClean = []string{
	`WITH used AS MATERIALIZED (
			SELECT m->>'media' AS id FROM posts p, jsonb_array_elements(p.media) m WHERE m ? 'media'
		)
		DELETE FROM store_media sm WHERE sm.purpose = 'post' AND sm.created_at < now() - interval '7 days'
			AND NOT EXISTS (SELECT 1 FROM used u WHERE u.id = sm.id::text)`,
	`WITH used AS MATERIALIZED (
			SELECT m->>'url' AS url FROM posts p, jsonb_array_elements(p.media) m
			UNION ALL SELECT m->>'url' FROM market_listings l, jsonb_array_elements(l.photos) m
			UNION ALL SELECT m->>'url' FROM house_listings h, jsonb_array_elements(h.photos || h.plans) m
			UNION ALL SELECT d.data->>'url' FROM deal_messages d WHERE d.kind = 'photo'
			UNION ALL SELECT c.cover FROM community_profiles c WHERE c.cover <> ''
		)
		DELETE FROM post_photos ph WHERE ph.created_at < now() - interval '7 days'
			AND NOT EXISTS (SELECT 1 FROM used u WHERE u.url = '` + imagePath + `' || ph.token)`,
}

// PostPicturesClean deletes them, a run a day.
func (a *App) PostPicturesClean(ctx context.Context) (int, error) {
	n := 0
	var failed []error
	for _, q := range postPicturesClean {
		tag, err := a.DB.Exec(ctx, q)
		n += int(tag.RowsAffected())
		failed = append(failed, err)
	}
	return n, errors.Join(failed...)
}

// PublishDuePosts sends out the posts whose time came (§5.2).
func (a *App) PublishDuePosts(ctx context.Context) (int, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	ops, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	// one that fails is left for the next run and the rest go on; counted
	// once its transaction is in (review 5b80f72 B24-13)
	n, failed := 0, []int64{}
	var firstErr error
	for range 50 {
		done, put := false, false
		var id int64
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			p, err := scanDuePost(tx.QueryRow(ctx, `SELECT `+duePostCols+` FROM posts
				WHERE (status='scheduled' AND publish_at <= now()
						-- or its video is made and looked at (docs/PLAZA_VIDEO_DESIGN.md §6.5)
						OR status='preparing' AND EXISTS (SELECT 1 FROM videos v WHERE v.id = (posts.media->0->>'video')::bigint AND v.state='ready')
							AND (author='brand' OR NOT $2))
					AND NOT (id = ANY($1))
					-- an account of the platform that is paused, or every one while
					-- the platform's switch is off, writes nothing: what it put off
					-- waits until it may (docs/OPS_API_DESIGN.md YY24, YY102; review
					-- bea0966 B54a-10)
					AND (ops_src IS NULL OR NOT $3 AND NOT EXISTS (SELECT 1 FROM customers c WHERE c.id = posts.customer_id AND c.ops_paused_at IS NOT NULL))
					-- a merchant that can only look for what it owes the platform
					-- publishes when it works again (docs/PLATFORM_FEE_DESIGN.md §4.9)
					AND fee_locked((SELECT b.merchant_id FROM branches b WHERE b.id = posts.branch_id)) IS NULL
				ORDER BY publish_at LIMIT 1 FOR UPDATE SKIP LOCKED`, failed, rules.Paused, ops.Off))
			if isNoRows(err) {
				done = true
				return nil
			}
			if err != nil {
				return err
			}
			id = p.id
			if p.customers {
				// one that waited past its day counts on the day it goes out
				if put, err = opsPutOff(ctx, tx, ops, p.id); err != nil || put {
					return err
				}
				_, err = a.customerPostOut(ctx, tx, rules, p.id)
				return err
			}
			_, err = a.storePostOut(ctx, tx, rules, p, false)
			return err
		})
		switch {
		case done:
			return n, firstErr
		case err != nil && id == 0:
			return n, err
		case err != nil:
			failed = append(failed, id)
			if firstErr == nil {
				firstErr = fmt.Errorf("post %d: %w", id, err)
			}
		case put: // to a later day: not out
		default:
			n++
		}
	}
	return n, firstErr
}
