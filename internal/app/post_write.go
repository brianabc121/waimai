package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// "帮我写" (docs/FEED_PLAZA_DESIGN.md §5.2, Q20): a store types a few words,
// chooses what kind of post it is, and the model writes the text. Optional:
// the text goes into the box for the store to change before it posts; what
// it costs is counted to the store on the Token usage page.

var errAIWriteOff = Err(http.StatusConflict, "AI_WRITE_OFF", "writing help is not set up")
var errAIWriteLimit = Err(http.StatusTooManyRequests, "AI_WRITE_LIMIT", "the writing help of today is used up")
var errAIWriteFailed = Err(http.StatusBadGateway, "AI_WRITE_FAILED", "the model did not write anything")

// PostWriteIn is what the store gives.
type PostWriteIn struct {
	BrandID  int64  `json:"brand_id"`
	Template string `json:"template"`
	Hint     string `json:"hint"`
	Lang     string `json:"lang"`
}

// postWriteModel is the model that writes, "" when writing help is off.
func (a *App) postWriteModel(r CommunityRules) string {
	m := r.AIWriteModel
	if r.AIWriteDay <= 0 || m == "" || (!isStubModel(m) && !a.aiGateway().on()) {
		return ""
	}
	return m
}

const postWritePrompt = `You write short posts for a restaurant or shop on a food ordering app, the way a friendly owner would post on WeChat Moments.
Write in the language you are told. 2 to 4 short sentences, at most 120 characters for Chinese or Japanese, 300 for other languages.
Use what the owner typed; do not make up prices, dates, discounts or products they did not mention.
No phone numbers, WeChat, Telegram, LINE, WhatsApp, links or other ways to reach the store outside the app. No hashtags. At most two emoji.
Do not promise health effects or use words like "best in town". Answer with the post's text only.`

var postWriteKinds = map[string]string{
	"":        "anything the owner wants to say",
	"new":     "a new product is on sale",
	"special": "today's special offer",
	"event":   "an offer or event coming up",
	"closed":  "the store is closed today or for a while",
	"soldout": "something is sold out today",
}

// WritePost writes a post's text for a store. userID and actorName are the
// staff member asking, for the usage page.
func (a *App) WritePost(ctx context.Context, branchID, userID int64, actorName string, in PostWriteIn) (string, error) {
	if !slices.Contains(postTemplates, in.Template) {
		return "", ErrValidation("unknown template")
	}
	in.Hint = strings.TrimSpace(in.Hint)
	if utf8.RuneCountInString(in.Hint) > 200 {
		return "", ErrValidation("at most 200 characters")
	}
	if in.Hint == "" && in.Template == "" {
		return "", ErrValidation("say what the post is about")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return "", err
	}
	model := a.postWriteModel(rules)
	if model == "" {
		return "", errAIWriteOff
	}
	var store, brand string
	if err := a.DB.QueryRow(ctx, `SELECT b.name, coalesce((SELECT name FROM brands WHERE id=$2 AND branch_id=b.id), '') FROM branches b WHERE b.id=$1`,
		branchID, in.BrandID).Scan(&store, &brand); err != nil {
		if isNoRows(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	if brand == "" {
		brand = store
	}
	// the day's cap, counted before asking: a call that fails counts too
	var n int
	err = a.DB.QueryRow(ctx, `INSERT INTO post_writes (branch_id, day, n) VALUES ($1, current_date, 1)
		ON CONFLICT (branch_id, day) DO UPDATE SET n = post_writes.n + 1 WHERE post_writes.n < $2 RETURNING n`,
		branchID, rules.AIWriteDay).Scan(&n)
	if isNoRows(err) {
		return "", errAIWriteLimit
	}
	if err != nil {
		return "", err
	}
	lang := langNames[in.Lang]
	if lang == "" {
		lang = langNames["zh"]
	}
	ctx = withAIUse(ctx, AIUse{Feature: "post_write", BranchID: branchID, BrandID: in.BrandID, ActorKind: "staff", ActorID: userID, ActorName: actorName})
	if isStubModel(model) {
		// the tests' stand-in: the words back, shaped like a post
		a.aiGateway().recordStub(ctx, model, int64(200+utf8.RuneCountInString(in.Hint)), 40, false)
		return cutText("【"+brand+"】"+in.Hint+" 欢迎来店里尝尝。", 300), nil
	}
	ask, _ := json.Marshal(map[string]string{"language": lang, "store": brand, "kind": postWriteKinds[in.Template], "owner_typed": in.Hint})
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: postWritePrompt, Parts: []aiPart{{Text: string(ask)}},
		MaxTokens: 400, Retries: 1, CacheSystem: true})
	if err != nil {
		return "", errAIWriteFailed
	}
	text := strings.TrimSpace(strings.Trim(strings.TrimSpace(res.Text), `"“”`))
	if text == "" || res.Stop == "refusal" {
		return "", errAIWriteFailed
	}
	return cutText(text, postBodyMax), nil
}
