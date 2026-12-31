package app

import (
	"context"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 黄页 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13, §22.5): someone asks the
// keeper of a person's service, or of a business not on the platform, here
// instead of by phone. It is the conversation of a listing (deals.go,
// market_deal.go) for an entry: one per entry and asker, started by the
// asker's first message; words and a picture, never a link; a message that
// looks like a scam puts a warning under it for the other side; either side
// blocks the other (the block of a person, the same everywhere) and reports
// a message. A store's entry has its store chat instead, an organisation
// none, one someone else listed and nobody claimed nobody to ask.

var (
	errYpNoAsk  = Err(http.StatusConflict, "YP_NO_ASK", "this listing takes no messages here")
	errNotYpAsk = Err(http.StatusNotFound, "DEAL_NOT_FOUND", "no such conversation")
)

const (
	// ypAsksDay new conversations a customer starts a day; ypAsksDayNew a
	// new account's (younger than 7 days, no order finished)
	ypAsksDay    = 20
	ypAsksDayNew = 5
	// ypAskKeepDays a conversation is kept after its last message
	ypAskKeepDays = 180
)

// ypSendableSQL: an entry's card goes in a message (HY16) while it is out,
// of a keeper not switched off and not blocked either way by the one sending
// it ($1; 0 the platform or a group where nobody is named), in a country
// where the directory is not off. Who opens it then is the card's own
// business (viewYps).
const ypSendableSQL = `SELECT EXISTS (SELECT 1` + ypFrom + ` WHERE e.id = $2 AND ` + ypLiveSQL + `
	AND coalesce((SELECT y.mode FROM yp_countries y WHERE y.country_code = e.country_code), 'open') <> 'off')`

// ypAskable: its keeper takes messages here.
func ypAskable(e *ypRow) bool {
	return e.CustomerID != 0 && e.BranchID == 0 && e.ByAdmin == 0 && e.Kind != "org"
}

// ypAskThread is a conversation of an entry that the customer is a side of.
func ypAskThread(ctx context.Context, q Querier, customerID, threadID int64, lock bool) (DealParty, *dealThread, error) {
	p := DealParty{CustomerID: customerID}
	t, err := loadDealThread(ctx, q, threadID, lock)
	if err == errDealNotFound {
		return p, nil, errNotYpAsk
	}
	if err != nil {
		return p, nil, err
	}
	if t.Kind != "yp" || !t.belongs(p) {
		return p, nil, errNotYpAsk
	}
	return p, t, nil
}

// MyYpAskThread checks the conversation is one of an entry the customer is a side of.
func (a *App) MyYpAskThread(ctx context.Context, customerID, threadID int64) (int64, error) {
	_, t, err := ypAskThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}

// ypAskEntry is the entry of a conversation: gone once it was deleted or
// the platform took it down (then the conversation is only read).
func ypAskEntry(ctx context.Context, q Querier, threadID int64) (*ypRow, bool, error) {
	var entryID int64
	if err := q.QueryRow(ctx, `SELECT yp_entry_id FROM deal_threads WHERE id=$1`, threadID).Scan(&entryID); err != nil {
		return nil, false, err
	}
	e, err := loadYp(ctx, q, `e.id = $1`, entryID, false)
	if err != nil {
		return nil, false, err
	}
	return e, !e.there(), nil
}

// ypAskMoved: another keeps the entry now than the one asked (claimed, or
// given back to its owner, HY43): what was said stays theirs to read, no
// more is written there, and who asks again asks the one who keeps it now
// (review bea0966 B52a-12, M3-8, as brian chose).
func ypAskMoved(e *ypRow, t *dealThread) bool { return e.CustomerID != t.SellerID }

// StartYpAsk opens the conversation of an entry with the asker's first
// message, or writes in the one they have.
func (a *App) StartYpAsk(ctx context.Context, customerID int64, code string, in DealIn) (*StartedDeal, error) {
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	tags, err := a.dealText(ctx, &in)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &StartedDeal{SentDeal: SentDeal{Tips: []string{}}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := loadYp(ctx, tx, `e.code = $1`, code, false)
		if err != nil {
			return err
		}
		switch st := e.state(); {
		case st == "deleted" || st == "removed" || st == "review":
			return errYpNotFound
		case st != "live" || !ypAskable(e):
			return errYpNoAsk
		case e.CustomerID == customerID:
			return ErrValidation("this is your own listing")
		}
		if shut, err := ypShut(ctx, tx, e); err != nil {
			return err
		} else if shut {
			return errYpNotFound
		}
		// one at a time: sent twice at once, the second found none open and
		// could not open another (review bea0966 B52a-17)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ypask:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		threadID, err := ypAskOf(ctx, tx, e, customerID)
		if err != nil {
			return err
		}
		if threadID == 0 {
			if err := a.mayStartYpAsk(ctx, tx, cr, customerID, e.CustomerID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, yp_entry_id, customer_id, seller_id, delete_at)
				VALUES ('yp', $1, $2, $3, now() + make_interval(days => $4)) RETURNING id`, e.ID, customerID, e.CustomerID, ypAskKeepDays).Scan(&threadID); err != nil {
				return err
			}
			// a way in of its numbers (咨询, HY47): one a person a day
			if _, err := tx.Exec(ctx, `INSERT INTO yp_hits (entry_id, kind, who) VALUES ($1, 'ask', $2) ON CONFLICT DO NOTHING`,
				e.ID, fmt.Sprintf("c:%d", customerID)); err != nil {
				return err
			}
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ID = threadID
		m := dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}
		return a.sendDealIn(ctx, tx, rules, DealParty{CustomerID: customerID}, t, m, tags, &out.SentDeal)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// mayStartYpAsk checks an asker may open a conversation now: the
// community's switch and gate, blocked neither way, the keeper's account
// there, not waiting on the platform, so many a day (counted under the
// asker's lock, StartYpAsk).
func (a *App) mayStartYpAsk(ctx context.Context, tx pgx.Tx, cr CommunityRules, customerID, keeper int64) error {
	if cr.Paused {
		return errCommunityPaused
	}
	var blocked, gone bool
	if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1)),
			coalesce((SELECT closed_at IS NOT NULL FROM customers WHERE id=$2), true)`, customerID, keeper).Scan(&blocked, &gone); err != nil {
		return err
	}
	switch {
	case blocked:
		return errYpNotFound
	case gone:
		return errYpNoAsk
	}
	w, err := a.writer(ctx, tx, customerID)
	if err != nil {
		return err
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
		return errCommunityOff
	case len(need) > 0:
		return errGate(need...)
	case w.muted != nil:
		return errMuted(*w.muted)
	}
	paused, err := dealPaused(ctx, tx, customerID)
	if err != nil {
		return err
	}
	if paused {
		return errDealPaused
	}
	limit := ypAsksDay
	if time.Since(w.joined) < 7*24*time.Hour && !w.hasOrder {
		limit = ypAsksDayNew
	}
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE customer_id=$1 AND kind='yp' AND opened_at > now() - interval '1 day'`,
		customerID).Scan(&today); err != nil {
		return err
	}
	if today >= limit {
		return errDailyLimit("yp_asks", limit)
	}
	return nil
}

// SendYpAsk writes a message in a conversation of an entry.
func (a *App) SendYpAsk(ctx context.Context, customerID, threadID int64, in DealIn) (*SentDeal, error) {
	tags, err := a.dealText(ctx, &in)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	side := ""
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := ypAskThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		side = t.sideOf(p)
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}, tags, out)
	})
	if err != nil {
		return nil, err
	}
	typingDone(side + "d" + idStr(threadID))
	return out, nil
}

// SendYpAskPhoto sends a picture in a conversation of an entry, uploaded first like a post's.
func (a *App) SendYpAskPhoto(ctx context.Context, customerID, threadID int64, in DealPhotoIn) (*SentDeal, error) {
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return nil, ErrValidation("client id too long")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := ypAskThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		photos, _, err := listingPhotos(ctx, tx, customerID, []PostPhoto{in.Photo})
		if err != nil {
			return err
		}
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "photo", Data: photos[0], Client: in.ClientID}, nil, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// BlockYpAsk blocks the other side of a conversation of an entry: the
// block of the person (customer_blocks), as a private chat's (BlockDM), so
// that it holds here and everywhere else, and they ask nothing more.
func (a *App) BlockYpAsk(ctx context.Context, customerID, threadID int64, on bool) error {
	_, t, err := ypAskThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return err
	}
	other := dmOther(t, customerID)
	if !on {
		if _, err := a.DB.Exec(ctx, `DELETE FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2`, customerID, other); err != nil {
			return err
		}
		return dealNotify(ctx, a.DB, t)
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_blocks WHERE customer_id=$1`, customerID).Scan(&n); err != nil {
		return err
	}
	if n >= 1000 {
		return ErrValidation("the block list is full")
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, customerID, other); err != nil {
		return err
	}
	return dealNotify(ctx, a.DB, t)
}

// YpAskView is a conversation of an entry for one of its two sides.
type YpAskView struct {
	*DealView
	// Side: asker (the customer's side), keeper (the entry's)
	Side  string   `json:"side"`
	Entry *YpCard  `json:"entry"`
	Other PostFace `json:"other"`
	// Gone: the entry was deleted or taken down; Moved: another keeps it now:
	// the conversation is only read
	Gone  bool `json:"gone,omitempty"`
	Moved bool `json:"moved,omitempty"`
}

// YpAskOf is a conversation of an entry as one of its sides reads it.
func (a *App) YpAskOf(ctx context.Context, customerID, threadID, before int64) (*YpAskView, error) {
	p, t, err := ypAskThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return nil, err
	}
	dv, err := a.dealView(ctx, p, t, before)
	if err != nil {
		return nil, err
	}
	out := &YpAskView{DealView: dv, Side: "asker"}
	other := t.SellerID
	if t.sideOf(p) == "other" {
		out.Side, other = "keeper", t.CustomerID
	}
	e, gone, err := ypAskEntry(ctx, a.DB, t.ID)
	if err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, false)
	if err != nil {
		return nil, err
	}
	out.Entry, out.Gone, out.Moved = e.card(yr, cats, nil, time.Now()), gone, !gone && ypAskMoved(e, t)
	if out.Gone || out.Moved {
		out.Open = false
	}
	faces, err := customerFaces(ctx, a.DB, []int64{other})
	if err != nil {
		return nil, err
	}
	out.Other = faces[other]
	return out, nil
}

// YpAskRow is a conversation of an entry in a customer's list.
type YpAskRow struct {
	ID         int64     `json:"id"`
	Side       string    `json:"side"` // asker, keeper
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Other      PostFace  `json:"other"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"` // me, them
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Open       bool      `json:"open"`
	Blocked    bool      `json:"blocked"`
	otherID    int64
}

// ypAskOpen says whether a conversation (t) of an entry (e, its post p) can
// be written in, ypAskListed whether it is on the lists of its two.
const (
	ypAskOpen   = `((t.closes_at IS NULL OR t.closes_at > now()) AND e.status <> 'deleted' AND p.status <> 'removed' AND e.customer_id IS NOT DISTINCT FROM t.seller_id)`
	ypAskListed = `t.last_sender <> '' AND (e.status <> 'deleted' AND p.status <> 'removed' OR t.last_at > now() - interval '30 days')`
)

// MyYpAsks are a customer's conversations of entries, asking and asked,
// someone wrote in, newest first; those of an entry gone more than 30 days
// ago are left out. With ids, only those.
func (a *App) MyYpAsks(ctx context.Context, customerID int64, only ...int64) ([]*YpAskRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.customer_id, t.seller_id, e.code, e.name, t.last_text, t.last_sender, t.last_at, t.customer_unread, t.other_unread,
			`+ypAskOpen+`,
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.customer_id = t.customer_id AND k.blocked_id = t.seller_id),
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.customer_id = t.seller_id AND k.blocked_id = t.customer_id), t.last_sealed
		FROM deal_threads t JOIN yp_entries e ON e.id = t.yp_entry_id JOIN posts p ON p.id = e.post_id
		WHERE t.kind = 'yp' AND (t.customer_id = $1 OR t.seller_id = $1) AND `+ypAskListed+onlyThese("t.id", 2)+`
		ORDER BY t.last_at DESC LIMIT 200`, customerID, only)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*YpAskRow, error) {
		d := &YpAskRow{}
		var asker, keeper int64
		var cu, ou int
		var cb, ob bool
		var sealed []byte
		if err := r.Scan(&d.ID, &asker, &keeper, &d.Code, &d.Name, &d.LastText, &d.LastSender, &d.LastAt, &cu, &ou, &d.Open, &cb, &ob, &sealed); err != nil {
			return nil, err
		}
		d.LastText = a.lastWords(ctx, "deal_threads", d.ID, d.LastText, sealed)
		if asker == customerID {
			d.Side, d.Unread, d.Blocked, d.otherID = "asker", cu, cb, keeper
			d.LastSender = map[string]string{"customer": "me", "other": "them"}[d.LastSender]
		} else {
			d.Side, d.Unread, d.Blocked, d.otherID = "keeper", ou, ob, asker
			d.LastSender = map[string]string{"customer": "them", "other": "me"}[d.LastSender]
		}
		return d, nil
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(list))
	for _, d := range list {
		ids = append(ids, d.otherID)
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		d.Other = faces[d.otherID]
	}
	return list, nil
}

// ypAskOf is the reader's conversation of an entry with the one who keeps
// it now, 0 for none (the entry's page opens it again instead of a new one).
func ypAskOf(ctx context.Context, q Querier, e *ypRow, customerID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE kind='yp' AND yp_entry_id=$1 AND customer_id=$2 AND seller_id=$3), 0)`,
		e.ID, customerID, e.CustomerID).Scan(&id)
	return id, err
}

// runYpAlert reminds a side of a conversation of an entry on their devices:
// someone asked (the keeper), the keeper answered (the asker), and the
// entry's name; never the words.
func (a *App) runYpAlert(ctx context.Context, t *dealThread, j dealAlertJob) error {
	var custUnread, otherUnread int
	var name string
	if err := a.DB.QueryRow(ctx, `SELECT t.customer_unread, t.other_unread, e.name FROM deal_threads t JOIN yp_entries e ON e.id = t.yp_entry_id
		WHERE t.id=$1`, t.ID).Scan(&custUnread, &otherUnread, &name); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	to, unread, blocked, key := t.CustomerID, custUnread, t.CustBlocked, "sys.push.yp.answered"
	if j.To == "other" {
		to, unread, blocked, key = t.SellerID, otherUnread, t.OtherBlocked, "sys.push.yp.asked"
	}
	if to == 0 || blocked || unread == 0 {
		return nil
	}
	return a.pushConv(ctx, to, InboxYp, t.ID, PushMessage{TitleKey: key, Body: name, Tag: fmt.Sprintf("deal-%d", t.ID), URL: fmt.Sprintf("/me/yp-chats/%d", t.ID)})
}
