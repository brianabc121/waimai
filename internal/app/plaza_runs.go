package app

// 拼单发到广场 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §21, GC1–GC12): a 商家拼单
// or a 顾客拼单 as a post in the plaza, its card the post. A store posts its
// own run as one of its brand's posts (GC1, GC2); a customer posts a run
// still taking orders, or the group order they started while its link lets
// people in (GC3, GC4). Whoever reads the post comments on it as on any
// post (GC10) and comes into the group order from its card (GC8). The card
// reads the group order as it is when opened (GC7, GC9); nothing here works
// out what an order costs (GC12).

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// runPlazaDay: a store's posts of its runs in the plaza in one plaza day,
// beside its one post of the day (GC2).
const runPlazaDay = 2

var errGoNotStarter = Err(http.StatusForbidden, "GO_NOT_STARTER", "only who started the group order posts it")

// errGoPosted: the writer has a post of this group order already (GC5).
func errGoPosted(postID int64) error {
	return ErrD(http.StatusConflict, "GO_POSTED", "this group order is in a post of yours already", map[string]any{"post": postID})
}

// goTarget is the group order a post carries: a run or a customer's group order.
type goTarget struct {
	runID, cartID, branchID int64
}

func (g *goTarget) card() CardRef {
	if g.runID != 0 {
		return CardRef{K: "run", ID: g.runID}
	}
	return CardRef{K: "gorder", ID: g.cartID}
}

// goTargetOf is the group order a code names, as a customer who would post
// it may: a run still taking orders (GC3); a group order of theirs that
// takes goods and whose link lets people in (GC4).
func (a *App) goTargetOf(ctx context.Context, q Querier, customerID int64, code string) (*goTarget, error) {
	c, err := gorderByCode(ctx, q, code, false)
	if err == nil {
		if c.starter != customerID {
			return nil, errGoNotStarter
		}
		switch c.state() {
		case "open":
		case "closed":
			return nil, errGOrderClosed
		default:
			return nil, errGOrderOver
		}
		if !c.linkOn {
			return nil, errGOrderLinkOff
		}
		return &goTarget{cartID: c.id, branchID: c.branchID}, nil
	}
	if err != ErrNotFound {
		return nil, err
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" || len(code) > 16 {
		return nil, errRunNotFound
	}
	var id int64
	err = q.QueryRow(ctx, `SELECT id FROM group_runs WHERE code=$1`, code).Scan(&id)
	if isNoRows(err) {
		return nil, errRunNotFound
	}
	if err != nil {
		return nil, err
	}
	r, err := loadRun(ctx, q, id, false)
	if err != nil {
		return nil, err
	}
	if !r.open(time.Now()) {
		return nil, errRunClosed
	}
	return &goTarget{runID: r.id, branchID: r.branchID}, nil
}

// goPosted is the writer's post that carries the group order already, if
// any: a customer's (customerID), or a brand's (brandID).
func goPosted(ctx context.Context, q Querier, customerID, brandID int64, g *goTarget) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM posts WHERE (run_id = nullif($3, 0) OR gorder_id = nullif($4, 0))
			AND status NOT IN ('deleted', 'removed')
			AND (($1 <> 0 AND customer_id = $1) OR ($2 <> 0 AND brand_id = $2 AND author = 'brand'))
		ORDER BY id LIMIT 1`, customerID, brandID, g.runID, g.cartID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, err
}

// attachGo makes a customer's post the post of the group order: its card,
// the topic 拼单 (GC6).
func attachGo(ctx context.Context, tx pgx.Tx, postID, customerID int64, g *goTarget) error {
	if g == nil {
		return nil
	}
	if id, err := goPosted(ctx, tx, customerID, 0, g); err != nil {
		return err
	} else if id != 0 && id != postID {
		return errGoPosted(id)
	}
	_, err := tx.Exec(ctx, `UPDATE posts SET run_id = nullif($2, 0), gorder_id = nullif($3, 0), cards = $4, topic = 'run' WHERE id = $1`,
		postID, g.runID, g.cartID, cardsBody([]CardRef{g.card()}))
	return err
}

// RunPlazaIn is a store's post of one of its runs: its words, written for
// it and changed as the store likes (GC1).
type RunPlazaIn struct {
	Body string `json:"body"`
	Lang string `json:"lang"`
}

// RunPlazaOut is the post written, and whether it is in the plaza (Plaza
// "in") or on the store's page only, the plaza's room for the day taken
// (GC2), or held to be looked at first.
type RunPlazaOut struct {
	PostID int64  `json:"post_id"`
	Plaza  string `json:"plaza"`
}

// RunToPlaza posts a store's run to the plaza: one of the brand's posts,
// the run's card on it (GC1). A run of another store, one that takes no
// more orders, or one the brand posted already is not posted (postRun).
func (a *App) RunToPlaza(ctx context.Context, branchID int64, u *User, runID int64, in RunPlazaIn, idemKey string) (*RunPlazaOut, error) {
	r, err := loadRun(ctx, a.DB, runID, false)
	if err != nil {
		return nil, err
	}
	if r.branchID != branchID {
		return nil, errRunNotFound
	}
	if !r.open(time.Now()) {
		return nil, errRunClosed
	}
	g := &goTarget{runID: r.id, branchID: r.branchID}
	var userID int64
	if u != nil {
		userID = u.ID
	}
	saved, err := a.CreatePosts(ctx, branchID, userID, PostIn{Body: in.Body, Lang: in.Lang, BrandIDs: []int64{r.brandID},
		Cards: []CardRef{g.card()}}, idemKey)
	if err != nil {
		return nil, err
	}
	out := &RunPlazaOut{PostID: saved.IDs[0]}
	if err := a.DB.QueryRow(ctx, `SELECT plaza FROM posts WHERE id=$1`, out.PostID).Scan(&out.Plaza); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the cards ----

// runSendable: a run of the store (any store for the platform) still taking orders.
const runSendableSQL = `SELECT EXISTS (SELECT 1 FROM group_runs r WHERE r.id = $1 AND ($2::bigint = 0 OR r.branch_id = $2)
	AND r.status = 'open' AND r.closes_at > now())`

// viewRunCards reads runs as their cards show them, as the fan groups'
// cards do (SJ13): ok while they take orders, gone once full, ended after.
func (a *App) viewRunCards(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	stores := cardBranches{}
	now := time.Now()
	for _, c := range cs {
		r, err := loadRun(ctx, a.DB, c.ID, false)
		if err == errRunNotFound || err == ErrNotFound {
			continue
		}
		if err != nil {
			return err
		}
		if v.Kind == "store" && v.BranchID != r.branchID {
			continue
		}
		cb, err := stores.get(ctx, a, r.branchID, r.brandID)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		pr, state, err := a.perkRunOf(ctx, r.branchID, r.brandID, r.id, v.CustomerID, lang, now)
		if err != nil {
			return err
		}
		cb.dress(c)
		c.StoreNo, c.Logo, c.Run, c.State = cb.brand.StoreNo, cb.brand.LogoURL, pr, state
		if cb.brand.LogoURL == "" {
			c.Logo = cb.b.LogoURL
		}
		if c.State == "" {
			c.State = "ok"
		}
	}
	return nil
}

// viewGOrderCards reads customers' group orders as their cards in the plaza
// show them (GC7): the store, how it is served, when it closes, how many
// put goods in, a treat, its starter's words, never where it goes. The
// link's code only while it lets people in; nothing of what anyone owes.
func (a *App) viewGOrderCards(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	ids := make([]int64, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	r := groupReader{CustomerID: v.CustomerID, Lang: lang}
	if v.Kind != "customer" {
		r.CustomerID = 0
	}
	cards, err := a.gorderCardsWhere(ctx, a.DB, `c.id = ANY($1)`, ids, r, func(msgID int64) string {
		var body string
		var sealed []byte
		if err := a.DB.QueryRow(ctx, `SELECT body, sealed FROM chat_group_messages WHERE id = $1`, msgID).Scan(&body, &sealed); err != nil {
			return ""
		}
		return a.words(ctx, "chat_group_messages", msgID, body, sealed)
	})
	if err != nil {
		return err
	}
	byID := map[int64]gorderCardOf{}
	for _, x := range cards {
		byID[x.c.id] = x
	}
	stores := cardBranches{}
	for _, c := range cs {
		x, ok := byID[c.ID]
		if !ok {
			continue
		}
		if v.Kind == "store" && v.BranchID != x.c.branchID {
			continue
		}
		cb, err := stores.get(ctx, a, x.c.branchID, x.c.brandID)
		if err != nil {
			return err
		}
		if cb == nil {
			continue
		}
		g := *x.v
		g.OrderNo, g.Due = "", nil
		cb.dress(c)
		c.StoreNo, c.GOrder, c.State = cb.brand.StoreNo, &g, "ok"
		if g.Store != "" {
			c.Store = g.Store
		}
		switch {
		case g.State != "open":
			c.State = "ended"
		case !x.c.linkOn:
			c.State = "off"
		default:
			c.Code = x.c.code
		}
	}
	return nil
}

// ---- the plaza's topic 拼单 (GC9) ----

// plazaRunLiveSQL: a post (p) of a group order that still takes people.
const plazaRunLiveSQL = `(EXISTS (SELECT 1 FROM group_runs gr WHERE gr.id = p.run_id AND gr.status = 'open' AND gr.closes_at > now()
		AND (gr.max_orders IS NULL OR (SELECT count(*) FROM orders o WHERE o.group_run_id = gr.id AND ` + runLive + `) < gr.max_orders))
	OR EXISTS (SELECT 1 FROM group_carts gc WHERE gc.id = p.gorder_id AND gc.status = 'open' AND gc.link_on AND gc.closes_at > now()))`

// postRun is the run a store's post carries, if its cards are one: alone,
// of the post's brand, not in a post of the brand already (GC1, GC5).
func postRun(ctx context.Context, q Querier, br *Brand, cards []CardRef) (int64, error) {
	if len(cards) == 0 || cards[0].K != "run" {
		return 0, nil
	}
	if len(cards) > 1 {
		return 0, ErrValidation("a post carries one group order")
	}
	var brandID int64
	if err := q.QueryRow(ctx, `SELECT brand_id FROM group_runs WHERE id=$1`, cards[0].ID).Scan(&brandID); err != nil {
		return 0, err
	}
	if brandID != br.ID {
		return 0, Err(http.StatusUnprocessableEntity, "CARD_NOT_HERE", "the group order is another brand's")
	}
	g := &goTarget{runID: cards[0].ID}
	if id, err := goPosted(ctx, q, 0, br.ID, g); err != nil {
		return 0, err
	} else if id != 0 {
		return 0, errGoPosted(id)
	}
	return g.runID, nil
}
