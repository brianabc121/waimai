package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The conversations of the two channels (docs/SECONDHAND_JOBS_DESIGN.md
// §6.4, §7.5, §8.4): one per application here, one per listing and buyer in
// the second part. Only from something to talk about, never from one person
// to another; no phone numbers unless given, no links; a message that looks
// like a scam puts a warning under it for the other side; it closes some
// days after what it is about ended, and is deleted after half a year.

const dealBodyMax = 1000

// DealParty is who reads or writes: the customer's side, or the other (a
// store's member of staff, or the seller).
type DealParty struct {
	CustomerID int64
	BranchID   int64
	UserID     int64
}

// sideOf is the party's side of the conversation: the customer's (the
// applicant, the buyer), or the other (the store, the seller).
func (t *dealThread) sideOf(p DealParty) string {
	if p.BranchID != 0 || (t.SellerID != 0 && p.CustomerID == t.SellerID) {
		return "other"
	}
	return "customer"
}

// dealThread is a conversation as the checks need it.
type dealThread struct {
	ID            int64
	Kind          string
	ApplicationID int64
	CustomerID    int64
	BranchID      int64
	SellerID      int64
	ClosesAt      *time.Time
	DeleteAt      *time.Time
	CustBlocked   bool
	OtherBlocked  bool
	Risk          int
}

func (t *dealThread) open() bool { return t.ClosesAt == nil || t.ClosesAt.After(time.Now()) }

// belongs says whether the party is a side of the conversation.
func (t *dealThread) belongs(p DealParty) bool {
	if p.BranchID != 0 {
		return t.BranchID == p.BranchID
	}
	return p.CustomerID != 0 && (t.CustomerID == p.CustomerID || t.SellerID == p.CustomerID)
}

func loadDealThread(ctx context.Context, q Querier, id int64, lock bool) (*dealThread, error) {
	t := &dealThread{ID: id}
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE"
	}
	err := q.QueryRow(ctx, `SELECT kind, coalesce(application_id, 0), customer_id, coalesce(branch_id, 0), coalesce(seller_id, 0), closes_at, delete_at,
			customer_blocked_at IS NOT NULL, other_blocked_at IS NOT NULL, risk FROM deal_threads WHERE id=$1`+forUpdate, id).
		Scan(&t.Kind, &t.ApplicationID, &t.CustomerID, &t.BranchID, &t.SellerID, &t.ClosesAt, &t.DeleteAt, &t.CustBlocked, &t.OtherBlocked, &t.Risk)
	if isNoRows(err) {
		return nil, errDealNotFound
	}
	if err == nil && (t.Kind == "member" || t.Kind == "yp" || t.Kind == "ops") {
		// a private chat of two group mates, a directory entry's (yp_ask.go),
		// an account of the platform's (ops_chat.go): blocked is the people's
		// own block (dm.go)
		err = dmBlocks(ctx, q, t)
	}
	return t, err
}

var (
	errDealNotFound = Err(http.StatusNotFound, "DEAL_NOT_FOUND", "no such conversation")
	errDealClosed   = Err(http.StatusConflict, "DEAL_CLOSED", "the conversation has closed: it can only be read")
	errDealBlocked  = Err(http.StatusConflict, "DEAL_BLOCKED", "the other side no longer takes messages here")
	errDealLink     = Err(http.StatusUnprocessableEntity, "LINK_BLOCKED", "links are not sent here: talk here, meet at the store")
)

// openDealThread starts the conversation of an application: with the store,
// or with the person who posted the job (seller_id).
func openDealThread(ctx context.Context, tx pgx.Tx, applicationID, customerID int64, p Poster, keepDays int) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, application_id, customer_id, branch_id, seller_id, delete_at)
		VALUES ('application', $1, $2, nullif($3, 0), nullif($4, 0), now() + make_interval(days => $5))
		ON CONFLICT (application_id) DO UPDATE SET closes_at = NULL RETURNING id`, applicationID, customerID, p.BranchID, p.CustomerID, keepDays).Scan(&id)
	return id, err
}

// dealMsg is one message to put down.
type dealMsg struct {
	Sender string // customer, other, system
	By     int64
	Kind   string
	Body   string
	Data   any
	// Private: what of the card's data is kept sealed (sealPrivate)
	Private map[string]any
	Risk    []string
	ForSide string
	Lang    string
	Client  string
	// AlertKey: what the other side's reminder says, in place of "a new message"
	AlertKey string
	// Reply: the id of the message it quotes (docs/IM_UX_DESIGN.md §6.7)
	Reply int64
}

// postDeal writes a message and keeps the conversation's last line and
// unread counts. It returns the message's id (0 when the client's id was
// seen before).
func (a *App) postDeal(ctx context.Context, tx pgx.Tx, t *dealThread, m dealMsg) (int64, error) {
	data := m.Data
	if data == nil {
		data = map[string]any{}
	}
	dj, _ := json.Marshal(data)
	risk := m.Risk
	if risk == nil {
		risk = []string{}
	}
	id, err := nextID(ctx, tx, "deal_messages")
	if err != nil {
		return 0, err
	}
	// what a person wrote (a text, a note, a place to meet) is kept sealed
	// to its row (chat_seal.go); the system's own words are not theirs
	body, sealed := m.Body, []byte(nil)
	if m.Sender != "system" && m.Body != "" {
		if sealed, err = a.sealString(ctx, "chat", msgWhat("deal_messages", id), m.Body); err != nil {
			return 0, err
		}
		body = ""
	}
	private, err := a.sealPrivate(ctx, privateWhat("deal_messages", "data_sealed", id), m.Private)
	if err != nil {
		return 0, err
	}
	// the message it quotes: one of this conversation's that both sides see
	err = tx.QueryRow(ctx, `INSERT INTO deal_messages (id, thread_id, sender, by_user_id, kind, body, data, risk, for_side, lang, client_id, reply_to,
			sealed, has_link, data_sealed)
		VALUES ($12,$1,$2,nullif($3,0),$4,$5,$6,$7,$8,$9,$10,
			(SELECT r.id FROM deal_messages r WHERE r.id=$11 AND r.thread_id=$1 AND r.for_side='' AND r.sender <> 'system' AND r.status='published'),
			$13, $14, $15)
		ON CONFLICT (thread_id, sender, client_id) WHERE client_id <> '' DO NOTHING RETURNING id`,
		t.ID, m.Sender, m.By, m.Kind, body, dj, risk, m.ForSide, m.Lang, m.Client, m.Reply, id, sealed, m.Kind == "text" && hasLink(m.Body), private).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// the poster's first answer to an application: how soon they answer
	// (docs/JOBS_RESEARCH_DESIGN.md §3)
	if t.Kind == "application" && m.Sender == "other" {
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET answered_at = now() WHERE id=$1 AND answered_at IS NULL`, t.ApplicationID); err != nil {
			return 0, err
		}
	}
	// who it counts as unread for: the other side of a person's message,
	// both of the system's, the one side of a warning
	custUnread, otherUnread := 0, 0
	switch {
	case m.ForSide == "customer":
		custUnread = 1
	case m.ForSide == "other":
		otherUnread = 1
	case m.Sender == "customer":
		otherUnread = 1
	case m.Sender == "other":
		custUnread = 1
	default:
		custUnread, otherUnread = 1, 1
	}
	last := m.Body
	if m.Kind != "text" {
		last = "[" + m.Kind + "]"
	}
	if m.ForSide == "" && m.Kind != "tip" {
		last, lastSealed, err := a.keptLast(ctx, "deal_threads", t.ID, m.Kind, cutText(last, 80))
		if err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `UPDATE deal_threads SET last_at=now(), last_text=$2, last_sender=$3,
			customer_unread = customer_unread + $4, other_unread = other_unread + $5, last_sealed=$6 WHERE id=$1`,
			t.ID, last, m.Sender, custUnread, otherUnread, lastSealed)
		if err != nil {
			return 0, err
		}
	} else {
		_, err = tx.Exec(ctx, `UPDATE deal_threads SET customer_unread = customer_unread + $2, other_unread = other_unread + $3 WHERE id=$1`,
			t.ID, custUnread, otherUnread)
	}
	if err != nil {
		return 0, err
	}
	return id, dealNotify(ctx, tx, t)
}

// storeDealEvent is the hint to a store that a conversation of one of its
// jobs or homes changed.
func storeDealEvent(branchID int64, kind string, threadID, applicationID int64) Event {
	ev := Event{BranchID: branchID}
	switch kind {
	case "application":
		ev.Conv = "hiring:" + idStr(applicationID)
	case "house":
		ev.Conv = "house:" + idStr(threadID)
	}
	return ev
}

// dealNotify tells both sides' pages that the conversation changed.
func dealNotify(ctx context.Context, q Querier, t *dealThread) error {
	if err := notify(ctx, q, Event{CustomerID: t.CustomerID, Conv: t.inboxConv(false)}); err != nil {
		return err
	}
	if t.BranchID != 0 {
		if err := notify(ctx, q, storeDealEvent(t.BranchID, t.Kind, t.ID, t.ApplicationID)); err != nil {
			return err
		}
	}
	if t.SellerID != 0 {
		return notify(ctx, q, Event{CustomerID: t.SellerID, Conv: t.inboxConv(true)})
	}
	return nil
}

// inboxConv names the conversation as the inbox of one of its people does
// (inbox.go): of the one who opened it, or of the other side.
func (t *dealThread) inboxConv(other bool) string {
	switch t.Kind {
	case "listing", "house":
		return inboxKey(InboxDeal, t.ID)
	case "member":
		return inboxKey(InboxDM, t.ID)
	case "yp":
		return inboxKey(InboxYp, t.ID)
	case "ops":
		return inboxKey(InboxOps, t.ID)
	case "application":
		if other {
			return inboxKey(InboxHiring, t.ApplicationID)
		}
		return inboxKey(InboxJob, t.ApplicationID)
	}
	return ""
}

// DealMessage is one message as a side reads it.
type DealMessage struct {
	ID     int64           `json:"id"`
	Sender string          `json:"sender"` // customer, other, system
	Mine   bool            `json:"mine"`
	Kind   string          `json:"kind"`
	Body   string          `json:"body"`
	Data   json.RawMessage `json:"data"`
	Risk   []string        `json:"risk,omitempty"`
	Lang   string          `json:"lang,omitempty"`
	At     time.Time       `json:"at"`
	// Removed: the platform took it down after a report
	Removed bool `json:"removed,omitempty"`
	// By: the member of staff who wrote it, for the store's side
	By string `json:"by,omitempty"`
	// Reply is the message it quotes (docs/IM_UX_DESIGN.md §6.7).
	Reply *MsgQuote `json:"reply,omitempty"`
	// Recalled: its sender took it back; only the platform still reads it (§6.9).
	Recalled bool `json:"recalled,omitempty"`
	// Reacts: one reaction from each side, w being the side (§6.8).
	Reacts []Reaction `json:"reacts,omitempty"`
	// Blur: a video sent before the reader ever wrote here, covered until
	// tapped (docs/CHAT_VIDEO_DESIGN.md §11)
	Blur bool `json:"blur,omitempty"`
}

// dealMessages reads a side's messages, oldest first, up to 200 before an id.
func (a *App) dealMessages(ctx context.Context, q Querier, threadID int64, side string, before int64) ([]DealMessage, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := q.Query(ctx, `SELECT m.id, m.sender, m.kind, m.body, m.data, m.risk, m.lang, m.sent_at, m.status = 'removed', coalesce(u.display_name, ''),
			m.recalled_at IS NOT NULL, `+msgQuoteCol("deal_messages")+`, `+msgReactsCol("deal")+`, m.sealed, m.data_sealed
		FROM deal_messages m LEFT JOIN users u ON u.id = m.by_user_id
		WHERE m.thread_id=$1 AND m.id < $2 AND (m.for_side = '' OR m.for_side = $3 OR $3 = 'platform')
		ORDER BY m.id DESC LIMIT 200`, threadID, before, side)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DealMessage, error) {
		var m DealMessage
		var data, quote, reacts, sealed, private []byte
		err := r.Scan(&m.ID, &m.Sender, &m.Kind, &m.Body, &data, &m.Risk, &m.Lang, &m.At, &m.Removed, &m.By, &m.Recalled, &quote, &reacts, &sealed, &private)
		m.Body = a.words(ctx, "deal_messages", m.ID, m.Body, sealed)
		m.Data = a.withPrivate(ctx, privateWhat("deal_messages", "data_sealed", m.ID), data, private)
		m.Mine = m.Sender == side
		m.Reply, m.Reacts = a.readQuote(ctx, "deal_messages", quote), readReacts(reacts)
		if !m.Mine {
			notNew(m.Reacts)
		}
		if m.Removed && side != "platform" {
			m.Body, m.Data = "", json.RawMessage(`{}`)
		}
		if m.Recalled && side != "platform" {
			// the words stay for the platform only (§6.9)
			m.Kind, m.Body, m.Data, m.Lang, m.Reacts = "text", "", json.RawMessage(`{}`), "", nil
		}
		if side != "other" && side != "platform" {
			m.By = ""
		}
		// the warning tags of a message are the platform's and its
		// writer's business; the other side reads the warning itself
		if side != "platform" {
			m.Risk = nil
		}
		return m, err
	})
	if err != nil {
		return nil, err
	}
	slices.Reverse(list)
	return list, a.coverStrangers(ctx, q, threadID, side, list)
}

// DealIn is a message a side writes.
type DealIn struct {
	Body     string `json:"body"`
	ClientID string `json:"client_id"`
	Lang     string `json:"lang"`
	// Reply is the id of the message it quotes (docs/IM_UX_DESIGN.md §6.7).
	Reply int64 `json:"reply"`
}

// dealRate keeps a side to so many messages a minute (§9).
func dealRate(ctx context.Context, tx pgx.Tx, t *dealThread, side string, perMinute int) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.sender, m.sent_at FROM deal_messages m
			WHERE `+inThread("m.thread_id", "$1")+` ORDER BY m.thread_id DESC, m.id DESC LIMIT $3) m
		WHERE m.sender=$2 AND m.sent_at > now() - interval '1 minute'`, t.ID, side, perMinute*rateLook).Scan(&n); err != nil {
		return err
	}
	if n >= perMinute {
		return errTooSoon(time.Minute)
	}
	return nil
}

// SentDeal is what a write did.
type SentDeal struct {
	ID int64 `json:"id"`
	// Tips: the warnings the other side got about it
	Tips []string `json:"tips"`
	// again: it was sent before, and only answered (its client id)
	again bool
}

// dealText checks a message before anything is written: its length, links
// (never sent), the words of the platform. It returns the warning tags.
func (a *App) dealText(ctx context.Context, in *DealIn) ([]string, error) {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		return nil, ErrValidation("write something")
	}
	if utf8.RuneCountInString(in.Body) > dealBodyMax {
		return nil, ErrValidation(fmt.Sprintf("a message is at most %d characters", dealBodyMax))
	}
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return nil, ErrValidation("client id too long")
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	tags, link := dealRisk(in.Body)
	if link {
		return nil, errDealLink
	}
	tc, err := a.checkText(ctx, in.Body, true)
	if err != nil {
		return nil, err
	}
	if tc.Block {
		return nil, errBlocked(tc.BlockRule)
	}
	return tags, nil
}

// SendDeal writes a message in a conversation.
func (a *App) SendDeal(ctx context.Context, p DealParty, threadID int64, in DealIn) (*SentDeal, error) {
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
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		side = t.sideOf(p)
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}, tags, out)
	})
	if err != nil {
		return nil, err
	}
	// a message that went ends the writer's "正在输入…": their next one is
	// news at once (typing.go). Only theirs, and only once it is written: a
	// message that was refused, or one for a conversation the caller is not
	// in, ends nobody's.
	typingDone(side + "d" + idStr(threadID))
	return out, nil
}

// mayDeal says whether a side may write in a conversation now: open, not
// blocked either way, not too fast.
func (a *App) mayDeal(ctx context.Context, tx pgx.Tx, rules ChannelRules, p DealParty, t *dealThread) error {
	struck, err := a.dealWritable(ctx, tx, p, t)
	if err != nil {
		return err
	}
	perMinute := rules.MsgsMinute
	if struck {
		perMinute = rules.MsgsMinuteLimited
	}
	return dealRate(ctx, tx, t, t.sideOf(p), perMinute)
}

// dealWritable is mayDeal but for the pace: open, blocked neither way, a
// private chat's own checks. struck: a decision against the customer slows
// them down.
func (a *App) dealWritable(ctx context.Context, tx pgx.Tx, p DealParty, t *dealThread) (struck bool, err error) {
	if !t.open() {
		return false, errDealClosed
	}
	side := t.sideOf(p)
	mine, theirs := t.CustBlocked, t.OtherBlocked
	if side == "other" {
		mine, theirs = theirs, mine
	}
	if theirs {
		return false, errDealBlocked
	}
	if mine {
		return false, Err(http.StatusConflict, "DEAL_YOU_BLOCKED", "you blocked this conversation: unblock it to write")
	}
	if p.CustomerID == 0 {
		return false, nil
	}
	if t.Kind == "application" && side == "customer" {
		if err := askMayWrite(ctx, tx, t.ApplicationID); err != nil {
			return false, err
		}
	}
	w, err := a.writer(ctx, tx, p.CustomerID)
	if err != nil {
		return false, err
	}
	if t.Kind == "member" {
		// group mates in private: in a group together, the few first
		// messages, the community's mute (dm.go)
		if err := a.mayDM(ctx, tx, t, p.CustomerID, w); err != nil {
			return false, err
		}
	}
	if t.Kind == "yp" {
		// a directory entry deleted, taken down or kept by another now: only
		// read (yp_ask.go)
		if e, gone, err := ypAskEntry(ctx, tx, t.ID); err != nil {
			return false, err
		} else if gone || ypAskMoved(e, t) {
			return false, errDealClosed
		}
	}
	if t.Kind == "ops" {
		// an account of the platform closed: only read (ops_chat.go)
		if err := opsChatWritable(ctx, tx, t); err != nil {
			return false, err
		}
	}
	// a mute of the community does not reach a conversation about a job
	// or a listing; a decision against the customer slows them down (§9)
	return w.struckAt != nil && time.Since(*w.struckAt) < 30*24*time.Hour, nil
}

// sendDealIn writes a side's message in the caller's transaction: the
// warning under it for the other side, the reminder on their devices.
func (a *App) sendDealIn(ctx context.Context, tx pgx.Tx, rules ChannelRules, p DealParty, t *dealThread, m dealMsg, tags []string, out *SentDeal) error {
	side := t.sideOf(p)
	// one sent already answers its retry as it was, before the checks of a
	// new one (the pace, closed, blocked: review 5b80f72 B01-7)
	if m.Client != "" {
		err := tx.QueryRow(ctx, `SELECT id FROM deal_messages WHERE thread_id=$1 AND sender=$2 AND client_id=$3`, t.ID, side, m.Client).Scan(&out.ID)
		if err == nil {
			out.again = true
			return nil
		}
		if !isNoRows(err) {
			return err
		}
	}
	if err := a.mayDeal(ctx, tx, rules, p, t); err != nil {
		return err
	}
	if m.Kind != "text" {
		if err := dmMedia(ctx, tx, t, side); err != nil {
			return err
		}
	}
	tags = dealTagsFor(t.Kind, tags)
	m.Sender, m.By, m.Risk = side, p.UserID, tags
	id, err := a.postDeal(ctx, tx, t, m)
	if err != nil {
		return err
	}
	if id == 0 { // sent before
		out.again = true
		return tx.QueryRow(ctx, `SELECT id FROM deal_messages WHERE thread_id=$1 AND sender=$2 AND client_id=$3`, t.ID, side, m.Client).Scan(&out.ID)
	}
	out.ID = id
	// writing also means having read what came before (docs/READ_RECEIPT_DESIGN.md §12.1)
	rs, by := dealSide(t, p)
	if _, err := readBySending(ctx, tx, dealConv, rs, t.ID, id, by); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE deal_threads SET `+rs.col+`_read_id = greatest(`+rs.col+`_read_id, $2), `+rs.col+`_unread = 0 WHERE id=$1`, t.ID, id); err != nil {
		return err
	}
	if t.Kind == "member" || t.Kind == "yp" || t.Kind == "ops" {
		// a private chat, one of a 黄页 entry or of an account of the
		// platform, is kept half a year after its last message
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET delete_at = now() + interval '180 days' WHERE id=$1`, t.ID); err != nil {
			return err
		}
	}
	if t.Kind == "member" && side == "other" {
		// who answers has taken the chat (strangers.go)
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET other_accepted_at = now(), other_ignored_at = NULL WHERE id=$1 AND other_accepted_at IS NULL`, t.ID); err != nil {
			return err
		}
	}
	if t.Kind == "application" && side == "other" {
		// the store answered: the application is being talked about
		if _, err := tx.Exec(ctx, `UPDATE hire_applications SET status='talking', updated_at=now() WHERE id=$1 AND status IN ('new', 'seen')`,
			t.ApplicationID); err != nil {
			return err
		}
	}
	if err := a.warnDeal(ctx, tx, p, t, id, tags); err != nil {
		return err
	}
	if len(tags) > 0 {
		out.Tips = tags
	}
	if m.AlertKey != "" {
		return enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: t.ID, To: otherSide(side), Key: m.AlertKey})
	}
	return a.dealAlert(ctx, tx, t, side)
}

// warnDeal is what follows words that look like a scam's, or that lead off
// the platform: a card tells the other side, the conversation counts it, and
// the platform hears of it when there is more (dealRiskCase). id is the
// message they are in; tags as dealTagsFor gives them.
func (a *App) warnDeal(ctx context.Context, tx pgx.Tx, p DealParty, t *dealThread, id int64, tags []string) error {
	if len(tags) > 0 {
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "tip", ForSide: otherSide(t.sideOf(p)),
			Data: map[string]any{"tags": tags, "about": id}}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_threads SET risk = risk + $2 WHERE id=$1`, t.ID, len(tags)); err != nil {
			return err
		}
	}
	if (t.Kind == "listing" || t.Kind == "house") && p.CustomerID != 0 {
		return a.dealRiskCase(ctx, tx, t, p.CustomerID, id, tags)
	}
	return nil
}

// dealAlertJob reminds the side that did not write, on their devices.
type dealAlertJob struct {
	ThreadID int64  `json:"thread_id"`
	To       string `json:"to"` // customer, other
	// Key: what happened to an application (seen, interview, rejected,
	// hired, closed), told in place of "a new message"
	Key string `json:"key,omitempty"`
}

// dealAlert queues the reminder of a new message: a customer's browsers, or
// the store's people who hire (§14).
func (a *App) dealAlert(ctx context.Context, tx pgx.Tx, t *dealThread, from string) error {
	to := "other"
	if from == "other" {
		to = "customer"
	}
	return enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: t.ID, To: to})
}

func (a *App) runDealAlert(ctx context.Context, j dealAlertJob) error {
	t, err := loadDealThread(ctx, a.DB, j.ThreadID, false)
	if err == errDealNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if t.Kind == "listing" {
		return a.runListingAlert(ctx, t, j) // market_deal.go
	}
	if t.Kind == "house" {
		return a.runHouseAlert(ctx, t, j) // homes_contact.go
	}
	if t.Kind == "member" {
		return a.runMemberAlert(ctx, t, j) // dm.go
	}
	if t.Kind == "yp" {
		return a.runYpAlert(ctx, t, j) // yp_ask.go
	}
	if t.Kind == "ops" {
		return a.runOpsChatAlert(ctx, t, j) // ops_chat.go
	}
	var custUnread, otherUnread int
	var store string
	// the store's name, or the name a person posted the job under
	if err := a.DB.QueryRow(ctx, `SELECT t.customer_unread, t.other_unread, coalesce(b.name, p.poster_name, '') FROM deal_threads t
		LEFT JOIN branches b ON b.id = t.branch_id LEFT JOIN hire_applications x ON x.id = t.application_id LEFT JOIN hire_posts p ON p.id = x.post_id
		WHERE t.id=$1`, t.ID).Scan(&custUnread, &otherUnread, &store); err != nil {
		return err
	}
	tag := fmt.Sprintf("deal-%d", t.ID)
	switch j.To {
	case "customer":
		if j.Key != "" {
			return a.pushConv(ctx, t.CustomerID, InboxJob, t.ApplicationID, PushMessage{TitleKey: "sys.push.jobs." + j.Key, Body: store, Tag: tag,
				URL: fmt.Sprintf("/me/jobs/%d", t.ApplicationID)})
		}
		if custUnread == 0 || t.CustBlocked {
			return nil
		}
		wrote := "sys.push.jobs.store_wrote"
		if t.SellerID != 0 {
			wrote = "sys.push.jobs.poster_wrote"
		}
		return a.pushConv(ctx, t.CustomerID, InboxJob, t.ApplicationID, PushMessage{TitleKey: wrote, Body: store, Tag: tag,
			URL: fmt.Sprintf("/me/jobs/%d", t.ApplicationID)})
	case "other":
		if otherUnread == 0 || t.OtherBlocked {
			return nil
		}
		if t.SellerID != 0 {
			// a person's job: the poster's own devices (§9)
			return a.pushConv(ctx, t.SellerID, InboxHiring, t.ApplicationID, PushMessage{TitleKey: "sys.push.jobs.applicant_wrote", Body: store, Tag: tag,
				URL: fmt.Sprintf("/me/hiring/a/%d", t.ApplicationID)})
		}
		if t.BranchID == 0 {
			return nil
		}
		users, err := hireUsers(ctx, a.DB, t.BranchID)
		if err != nil {
			return err
		}
		m := PushMessage{TitleKey: "sys.push.jobs.applicant_wrote", Body: store, Tag: tag, URL: fmt.Sprintf("/merchant/hiring?tab=apps&app=%d", t.ApplicationID)}
		for _, u := range users {
			if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil && err != ErrNotFound {
				continue
			}
		}
	}
	return nil
}

// hireUsers are the store's people who may hire and have a device to remind.
func hireUsers(ctx context.Context, q Querier, branchID int64) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT r.user_id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id = r.user_id)`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		if slices.Contains(permsFor(conf, branchID, role), PermHireManage) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// ReadDeal moves a side's "read up to" forward to message to (0: the last
// one; docs/READ_RECEIPT_DESIGN.md §4). At a store it writes down who read;
// both sides' pages hear of it when it reached something new.
func (a *App) ReadDeal(ctx context.Context, p DealParty, threadID, to int64) (ReadResult, error) {
	var out ReadResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		s, by := dealSide(t, p)
		if out, err = readTo(ctx, tx, dealConv, s, threadID, to, by); err != nil {
			return err
		}
		if s.side == "other" && p.BranchID != 0 {
			// someone at the store opened it: "标为未读" is done with (§6.3)
			tag, err := tx.Exec(ctx, `UPDATE deal_threads SET other_marked_at=NULL, other_marked_by=NULL WHERE id=$1 AND other_marked_at IS NOT NULL`, threadID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				out.moved = true
			}
		}
		if !out.moved {
			return nil
		}
		return dealNotify(ctx, tx, t)
	})
	if err == nil && out.moved && p.CustomerID != 0 {
		// the customer's other devices put its reminders away (§9)
		me := customerIM(p.CustomerID)
		a.tellChatHint(ctx, me, ChatHint{To: me, Peer: fmt.Sprintf("deal:%d", threadID), Read: out.ReadID, Self: true,
			Tag: fmt.Sprintf("deal-%d", threadID)})
	}
	return out, err
}

// MarkStoreDeal is the store's "标为未读" on an application's conversation
// (docs/READ_RECEIPT_DESIGN.md §6.3): one mark for the whole store, gone
// when someone there opens it; unread false takes it away.
func (a *App) MarkStoreDeal(ctx context.Context, branchID, threadID, by int64, unread bool) error {
	q := `UPDATE deal_threads SET other_marked_at=NULL, other_marked_by=NULL WHERE id=$1 AND branch_id=$2 AND $3::bigint = $3`
	if unread {
		q = `UPDATE deal_threads SET other_marked_at=now(), other_marked_by=NULLIF($3::bigint, 0) WHERE id=$1 AND branch_id=$2`
	}
	var kind string
	var application *int64
	err := a.DB.QueryRow(ctx, q+` RETURNING kind, application_id`, threadID, branchID, by).Scan(&kind, &application)
	if isNoRows(err) {
		return errDealNotFound
	}
	if err != nil {
		return err
	}
	return notify(ctx, a.DB, storeDealEvent(branchID, kind, threadID, deref(application)))
}

// ReadAllStoreDeals is "全部标为已读" on the store's applications: every
// conversation with something unread or marked, read to its last message.
// It says how many.
func (a *App) ReadAllStoreDeals(ctx context.Context, branchID, by int64) (int, error) {
	return a.readAllStoreDeals(ctx, branchID, by, "application")
}

// readAllStoreDeals reads the store's conversations of a kind (application,
// house: the conversations of its homes, homes_store.go).
func (a *App) readAllStoreDeals(ctx context.Context, branchID, by int64, kind string) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM deal_threads WHERE branch_id=$1 AND kind=$2 AND (other_unread > 0 OR other_marked_at IS NOT NULL)`, branchID, kind)
	if err != nil {
		return 0, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if _, err := a.ReadDeal(ctx, DealParty{BranchID: branchID, UserID: by}, id, 0); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// dealSide is a party's side of the conversation as reading sees it, and
// at a store who of them it is.
func dealSide(t *dealThread, p DealParty) (readSide, int64) {
	if t.sideOf(p) == "other" {
		if p.BranchID != 0 {
			return dealOtherSide, p.UserID
		}
		return dealOtherSide, 0
	}
	return dealCustomerSide, 0
}

// BlockDeal stops (or lets again) the other side writing to this side here.
func (a *App) BlockDeal(ctx context.Context, p DealParty, threadID int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		col := "customer_blocked_at"
		if t.sideOf(p) == "other" {
			col = "other_blocked_at"
		}
		val := "NULL"
		if on {
			val = "coalesce(" + col + ", now())"
		}
		if _, err = tx.Exec(ctx, `UPDATE deal_threads SET `+col+` = `+val+` WHERE id=$1`, threadID); err != nil {
			return err
		}
		if on && t.Kind == "application" && t.SellerID != 0 && col == "customer_blocked_at" {
			return blockedPoster(ctx, tx, t)
		}
		return nil
	})
}

// blockedPoster: an applicant blocked the person who posted a job. Two
// applicants or more in 30 days (blocking or reporting) and the platform
// looks at the job, and the person posts no new one until it has (§7.4).
func blockedPoster(ctx context.Context, tx pgx.Tx, t *dealThread) error {
	paused, err := personPaused(ctx, tx, t.SellerID)
	if err != nil || !paused {
		return err
	}
	var jobID int64
	if err := tx.QueryRow(ctx, `SELECT post_id FROM hire_applications WHERE id=$1`, t.ApplicationID).Scan(&jobID); err != nil {
		return err
	}
	_, err = openCase(ctx, tx, caseIn{Kind: "job", ID: jobID, CustomerID: t.SellerID, Source: "blocks", Priority: 1})
	return err
}

// DealView is a conversation with its messages, for one side.
type DealView struct {
	ID        int64         `json:"id"`
	Kind      string        `json:"kind"`
	Open      bool          `json:"open"`
	ClosesAt  *time.Time    `json:"closes_at,omitempty"`
	Blocked   bool          `json:"blocked"`    // this side blocked it
	BlockedMe bool          `json:"blocked_me"` // the other side did
	Messages  []DealMessage `json:"messages"`
	ReadID    int64         `json:"other_read_id"`
	// Me is the reader's side (customer, other): reactions name the side (docs/IM_UX_DESIGN.md §6.8).
	Me string `json:"me"`
	// Presence: the other side (presence.go)
	Presence *Presence `json:"presence,omitempty"`
	// Video: this server makes videos for the chats (docs/CHAT_VIDEO_DESIGN.md)
	Video bool `json:"video"`
}

func (a *App) dealView(ctx context.Context, p DealParty, t *dealThread, before int64) (*DealView, error) {
	side := t.sideOf(p)
	v := &DealView{ID: t.ID, Kind: t.Kind, Open: t.open(), ClosesAt: t.ClosesAt, Me: side}
	_, v.Video = a.ChatMediaOn()
	v.Blocked, v.BlockedMe = t.CustBlocked, t.OtherBlocked
	if side == "other" {
		v.Blocked, v.BlockedMe = t.OtherBlocked, t.CustBlocked
	}
	col := "other_read_id"
	if side == "other" {
		col = "customer_read_id"
	}
	if err := a.DB.QueryRow(ctx, `SELECT `+col+` FROM deal_threads WHERE id=$1`, t.ID).Scan(&v.ReadID); err != nil {
		return nil, err
	}
	msgs, err := a.dealMessages(ctx, a.DB, t.ID, side, before)
	if err != nil {
		return nil, err
	}
	v.Messages = msgs
	if v.Presence, err = a.dealPresence(ctx, t, p); err != nil {
		return nil, err
	}
	return v, nil
}

// DealOf is a conversation for one of its sides.
func (a *App) DealOf(ctx context.Context, p DealParty, threadID, before int64) (*DealView, error) {
	t, err := loadDealThread(ctx, a.DB, threadID, false)
	if err != nil {
		return nil, err
	}
	if !t.belongs(p) {
		return nil, errDealNotFound
	}
	return a.dealView(ctx, p, t, before)
}

// DealUnread is what a customer has not read in their conversations of
// listings and jobs, for the dot on the messages button (§5.3). A private
// chat with a group mate is not one of them (dm.go): the inbox counts it.
func (a *App) DealUnread(ctx context.Context, customerID int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(CASE WHEN customer_id=$1 THEN customer_unread ELSE other_unread END), 0)
		FROM deal_threads WHERE (customer_id=$1 OR seller_id=$1) AND kind <> 'member'
			AND (closes_at IS NULL OR closes_at > now() - interval '30 days')`, customerID).Scan(&n)
	return n, err
}

// closeDeal sets a conversation to close some days from now (§7.5).
func closeDeal(ctx context.Context, q Querier, applicationID int64, days int) error {
	_, err := q.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + make_interval(days => $2)
		WHERE application_id=$1 AND (closes_at IS NULL OR closes_at > now() + make_interval(days => $2))`, applicationID, days)
	return err
}

// SweepDeals deletes the conversations past their time: half a year after
// they opened, unless a report on them is still open (§10), or it is the
// conversation of an application still under way, which the poster still
// deals with in it (review 5b80f72 B25-12).
func (a *App) SweepDeals(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `DELETE FROM deal_threads t WHERE t.delete_at < now()
		AND NOT EXISTS (SELECT 1 FROM deal_messages m JOIN moderation_cases c ON c.target_kind='deal' AND c.target_id = m.id
			WHERE m.thread_id = t.id AND (c.status = 'open' OR c.closed_at > now() - interval '90 days'))
		AND NOT EXISTS (SELECT 1 FROM hire_applications x WHERE x.id = t.application_id AND x.status IN ('new', 'seen', 'talking', 'interview'))`)
	if err != nil {
		return 0, err
	}
	// who only asked has nothing left without the conversation (hire_ask.go)
	if _, err := a.DB.Exec(ctx, `DELETE FROM hire_applications x WHERE x.status='asking' AND x.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM deal_threads t WHERE t.application_id = x.id)`); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
