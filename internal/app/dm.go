package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 群友私聊 (docs/USER_GROUP_DESIGN.md §21; brian 2026-12-23: “群组里 用户之间
// 可以私聊”, “商家粉丝群之间 也可以私聊”): two customers who are in one group,
// a store's or one customers made, talk in private. One taps the other's
// picture in the group and writes; nobody has to agree first. What keeps it
// from being a way to pester people:
//
//   - only while the two are in a group together, until the other answered:
//     after that the two talk on wherever they are;
//   - DMFirst messages at most before the other answers;
//   - “谁能主动私聊我” in the privacy settings: group mates and contacts,
//     contacts only, or nobody (docs/CONTACTS_DESIGN.md §6);
//   - what someone who is no contact wrote waits under 陌生消息 until it is
//     taken, and until then only words can be sent (strangers.go);
//   - blocking a person (the same block as everywhere) stops it both ways;
//   - a new account starts DMNewDay new conversations a day;
//   - the community's mute holds here too;
//   - a message can be reported, and the platform reads what was reported,
//     not the conversation.
//
// It is a third kind of the conversations of deals.go ("member"): whoever
// opened it is its customer side, the other its seller side; one for a pair.
//
// Two who follow each other may write the same way, in a group together or
// not (docs/FOLLOW_DESIGN.md GS13, Q13): every rule above holds for them,
// “谁能主动私聊我” too.

var (
	errDMNoGroup = Err(http.StatusForbidden, "DM_NO_GROUP", "you two are not in a group together now")
	errDMOff     = Err(http.StatusForbidden, "DM_OFF", "they do not take private messages from the groups they are in")
	// in a meetup's group only, one of the two not signed up (MEETUP_GROUP_DESIGN HZ86)
	errDMMeetupPre = Err(http.StatusForbidden, "DM_MEETUP_PRE", "in an event's group, people write in private once they signed up")
	errDMGone      = Err(http.StatusConflict, "DM_GONE", "this account is closed")
	errNotDM       = Err(http.StatusNotFound, "DEAL_NOT_FOUND", "no such conversation")
)

func errDMWait(limit int) *Error {
	e := Err(http.StatusTooManyRequests, "DM_WAIT", "wait for their answer before writing more")
	e.Details = map[string]any{"limit": limit}
	return e
}

// dmState is what stands between two customers now.
type dmState struct {
	// group: a group the two are in now (one customers made before a store's,
	// the newest first), 0 for none
	group int64
	// ok: the other takes private messages from this one (谁能主动私聊我)
	ok bool
	// gone: the other's account is closed
	gone bool
	// pre: the two are in a meetup's group only, and one of them is in it
	// before signing up (HZ86): no group for this
	pre bool
	// mutual: the two follow each other (FOLLOW_DESIGN GS13): as good as a
	// group together. Not with an account of the platform: it follows and is
	// followed, and is written to in a conversation of its own kind
	// (docs/OPS_API_DESIGN.md YY51)
	mutual bool
}

// together: the two may start a private chat, by a group or by following
// each other.
func (s dmState) together() bool { return s.group != 0 || s.mutual }

func dmStateOf(ctx context.Context, q Querier, me, other int64) (dmState, error) {
	var s dmState
	err := q.QueryRow(ctx, `SELECT coalesce((SELECT g.id FROM chat_group_members a
				JOIN chat_group_members b ON b.group_id = a.group_id AND b.customer_id = $2 AND b.left_at IS NULL
				JOIN chat_groups g ON g.id = a.group_id AND g.status = 'active'
			WHERE a.customer_id = $1 AND a.left_at IS NULL AND a.meetup_until IS NULL AND b.meetup_until IS NULL
			ORDER BY g.kind = 'own' DESC, g.id DESC LIMIT 1), 0),
			EXISTS (SELECT 1 FROM chat_group_members a
				JOIN chat_group_members b ON b.group_id = a.group_id AND b.customer_id = $2 AND b.left_at IS NULL
				JOIN chat_groups g ON g.id = a.group_id AND g.status = 'active'
			WHERE a.customer_id = $1 AND a.left_at IS NULL AND (a.meetup_until IS NOT NULL OR b.meetup_until IS NOT NULL)),
			CASE coalesce((SELECT p.dm_who FROM community_profiles p WHERE p.customer_id = $2), 'mates')
				WHEN 'mates' THEN true WHEN 'contacts' THEN `+contactSQL("$2", "$1")+` ELSE false END,
			coalesce((SELECT c.closed_at IS NOT NULL FROM customers c WHERE c.id = $2), true),
			`+mutualSQL("$1", "$2"), me, other).Scan(&s.group, &s.pre, &s.ok, &s.gone, &s.mutual)
	s.pre = s.pre && !s.together()
	return s, err
}

// dmBlocks reads a private chat's blocks from the people's own (the block of
// a person is one everywhere): the thread's two marks are not used for it.
func dmBlocks(ctx context.Context, q Querier, t *dealThread) error {
	return q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2),
			EXISTS (SELECT 1 FROM customer_blocks WHERE customer_id=$2 AND blocked_id=$1)`, t.CustomerID, t.SellerID).Scan(&t.CustBlocked, &t.OtherBlocked)
}

// dmOther is the other person of a private chat.
func dmOther(t *dealThread, me int64) int64 {
	if me == t.SellerID {
		return t.CustomerID
	}
	return t.SellerID
}

// memberThread is a private chat the customer is a side of.
func memberThread(ctx context.Context, q Querier, customerID, threadID int64, lock bool) (DealParty, *dealThread, error) {
	p := DealParty{CustomerID: customerID}
	t, err := loadDealThread(ctx, q, threadID, lock)
	if err == errDealNotFound {
		return p, nil, errNotDM
	}
	if err != nil {
		return p, nil, err
	}
	if t.Kind != "member" || !t.belongs(p) {
		return p, nil, errNotDM
	}
	return p, t, nil
}

// MyMemberThread checks the conversation is a private chat of the customer's.
func (a *App) MyMemberThread(ctx context.Context, customerID, threadID int64) (int64, error) {
	_, t, err := memberThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}

// StartedDM is the private chat with a person.
type StartedDM struct {
	ID int64 `json:"id"`
}

// StartDM opens the private chat with a group mate, by their handle, or
// answers the one the two have. Nothing is written yet, and nobody is told:
// a chat nobody wrote in is on nobody's list and goes after a day.
func (a *App) StartDM(ctx context.Context, customerID int64, handle string) (*StartedDM, error) {
	out := &StartedDM{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the one who writes has a page of the community too: its handle is
		// how the other names them
		if _, err := communityProfile(ctx, tx, customerID); err != nil {
			return err
		}
		var other int64
		err := tx.QueryRow(ctx, `SELECT p.customer_id FROM community_profiles p JOIN customers c ON c.id = p.customer_id
			WHERE p.handle=$1 AND c.closed_at IS NULL`, handle).Scan(&other)
		if isNoRows(err) {
			return errPersonNotFound
		}
		if err != nil {
			return err
		}
		if other == customerID {
			return ErrValidation("this is you")
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('dm:' || least($1::bigint, $2::bigint)::text || ':' || greatest($1::bigint, $2::bigint)::text))`,
			customerID, other); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id FROM deal_threads WHERE kind = 'member'
			AND least(customer_id, seller_id) = least($1::bigint, $2::bigint) AND greatest(customer_id, seller_id) = greatest($1::bigint, $2::bigint)`,
			customerID, other).Scan(&out.ID)
		if err == nil {
			// opened again with nothing said yet: not swept while they write
			// (review d70f746 B48-17). The one it was opened for reaches out
			// too: what the other writes is no stranger's (strangers.go)
			_, err = tx.Exec(ctx, `UPDATE deal_threads SET delete_at = now() + interval '1 day',
				other_accepted_at = CASE WHEN seller_id = $2 THEN coalesce(other_accepted_at, now()) ELSE other_accepted_at END
				WHERE id=$1 AND last_sender = ''`, out.ID, customerID)
			return err
		}
		if !isNoRows(err) {
			return err
		}
		t := &dealThread{CustomerID: customerID, SellerID: other}
		if err := dmBlocks(ctx, tx, t); err != nil {
			return err
		}
		if t.CustBlocked || t.OtherBlocked {
			// blocked either way: there is nobody to write to, and why is not said
			return errPersonNotFound
		}
		st, err := dmStateOf(ctx, tx, customerID, other)
		if err != nil {
			return err
		}
		switch {
		case st.pre:
			return errDMMeetupPre
		case !st.together():
			return errDMNoGroup
		case !st.ok:
			return errDMOff
		}
		return tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, customer_id, seller_id, group_id, delete_at)
			VALUES ('member', $1, $2, nullif($3::bigint, 0), now() + interval '1 day') RETURNING id`, customerID, other, st.group).Scan(&out.ID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// dmCounts: how many messages each of the two wrote in a private chat (one
// taken back still counts: it was sent).
func dmCounts(ctx context.Context, q Querier, t *dealThread, me int64) (mine, theirs int, err error) {
	side := "customer"
	if me == t.SellerID {
		side = "other"
	}
	err = q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE sender = $2), count(*) FILTER (WHERE sender <> $2)
		FROM deal_messages WHERE thread_id=$1 AND sender IN ('customer', 'other')`, t.ID, side).Scan(&mine, &theirs)
	return
}

// mayDM is what a private chat asks of its writer beyond a conversation's
// own checks (mayDeal: blocked either way, the pace).
func (a *App) mayDM(ctx context.Context, tx pgx.Tx, t *dealThread, me int64, w *writerState) error {
	switch {
	case w.off:
		return errCommunityOff
	case w.muted != nil:
		return errMuted(*w.muted)
	}
	other := dmOther(t, me)
	st, err := dmStateOf(ctx, tx, me, other)
	if err != nil {
		return err
	}
	if st.gone {
		return errDMGone
	}
	mine, theirs, err := dmCounts(ctx, tx, t, me)
	if err != nil || theirs > 0 {
		// they answered: the two talk on, in a group together or not
		return err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	switch {
	case st.pre:
		return errDMMeetupPre
	case !st.together():
		return errDMNoGroup
	case !st.ok:
		return errDMOff
	case mine >= rules.DMFirst:
		return errDMWait(rules.DMFirst)
	}
	if mine > 0 || !ownNewbie(rules, w.joined, w.hasOrder) {
		return nil
	}
	// a new account's first words to someone: so many people a day
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('dmnew:' || $1::bigint::text))`, me); err != nil {
		return err
	}
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM deal_threads t
		CROSS JOIN LATERAL (SELECT min(m.id) id FROM deal_messages m WHERE m.thread_id = t.id
			AND m.sender = CASE WHEN t.customer_id = $1 THEN 'customer' ELSE 'other' END) first
		WHERE t.kind = 'member' AND (t.customer_id = $1 OR t.seller_id = $1) AND t.id <> $2 AND first.id IS NOT NULL
			AND (SELECT sent_at FROM deal_messages WHERE id = first.id) > now() - interval '1 day'
			AND NOT EXISTS (SELECT 1 FROM deal_messages o WHERE o.thread_id = t.id AND o.id < first.id
				AND o.sender = CASE WHEN t.customer_id = $1 THEN 'other' ELSE 'customer' END)`, me, t.ID).Scan(&today); err != nil {
		return err
	}
	if today >= rules.DMNewDay {
		return errDailyLimit("dms", rules.DMNewDay)
	}
	return nil
}

// dmText checks a private message before anything is written: its length
// and the words nobody may send. Links and contacts go through, as in a
// group customers made (brian: no telling of 导流 and 诈骗话术 by machine).
func (a *App) dmText(ctx context.Context, in *DealIn) error {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		return ErrValidation("write something")
	}
	if utf8.RuneCountInString(in.Body) > dealBodyMax {
		return ErrValidation(fmt.Sprintf("a message is at most %d characters", dealBodyMax))
	}
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return ErrValidation("client id too long")
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	tc, err := a.checkText(ctx, in.Body, true)
	if err != nil {
		return err
	}
	if tc.Block {
		return errBlocked(tc.BlockRule)
	}
	return nil
}

// SendDM writes a message in a private chat.
func (a *App) SendDM(ctx context.Context, customerID, threadID int64, in DealIn) (*SentDeal, error) {
	if err := a.dmText(ctx, &in); err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	side := ""
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := memberThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		side = t.sideOf(p)
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}, nil, out)
	})
	if err != nil {
		return nil, err
	}
	typingDone(side + "d" + idStr(threadID))
	return out, nil
}

// SendDMPhoto sends a picture in a private chat, uploaded first like a post's.
func (a *App) SendDMPhoto(ctx context.Context, customerID, threadID int64, in DealPhotoIn) (*SentDeal, error) {
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return nil, ErrValidation("client id too long")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := memberThread(ctx, tx, customerID, threadID, true)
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

// BlockDM blocks the other person of a private chat, or takes the block
// off: the block of a person, the same as on their card.
func (a *App) BlockDM(ctx context.Context, customerID, threadID int64, on bool) error {
	_, t, err := memberThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return err
	}
	other := dmOther(t, customerID)
	if !on {
		_, err := a.DB.Exec(ctx, `DELETE FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2`, customerID, other)
		if err != nil {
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

// DMView is a private chat for one of the two.
type DMView struct {
	*DealView
	Other PostFace `json:"other"`
	// Group: the group the two were in when it began, while it is there and
	// the reader is in it; GroupKind own or fan
	Group     string `json:"group,omitempty"`
	GroupKind string `json:"group_kind,omitempty"`
	// Left: what the reader may still send before the other answers; -1
	// once they have answered
	Left  int `json:"left"`
	First int `json:"first"`
	// Wait: why the reader cannot write now, beyond a block: wait (the other
	// has not answered), off (they take no private messages), no_group (not
	// in a group together), meetup_pre (in an event's group only, one of the
	// two not signed up), gone (their account is closed), muted
	Wait string `json:"wait,omitempty"`
	// Mutual: the two follow each other (what the page says of how they
	// came to write, where no group is told)
	Mutual bool `json:"mutual,omitempty"`
	// Contact: the other among the reader's contacts, and the name the
	// reader gave them (contacts.go)
	Contact *PersonContact `json:"contact"`
	// Stranger: what the reader sees of who wrote before taking the chat;
	// nil once it is taken, or the other is a contact (strangers.go)
	Stranger *StrangerAbout `json:"stranger,omitempty"`
	// TextOnly: the other has not taken the chat yet, so no pictures and
	// videos go, and whether they read is not told
	TextOnly bool `json:"text_only,omitempty"`
}

// DMOf is a private chat as one of the two reads it.
func (a *App) DMOf(ctx context.Context, customerID, threadID, before int64) (*DMView, error) {
	p, t, err := memberThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return nil, err
	}
	dv, err := a.dealView(ctx, p, t, before)
	if err != nil {
		return nil, err
	}
	out := &DMView{DealView: dv, Left: -1}
	other := dmOther(t, customerID)
	faces, err := customerFaces(ctx, a.DB, []int64{other})
	if err != nil {
		return nil, err
	}
	out.Other = faces[other]
	if err := a.dressPayAsks(ctx, customerID, dv.Messages); err != nil {
		return nil, err
	}
	// where the two met: told while the reader is still in that group
	if err := a.DB.QueryRow(ctx, `SELECT g.name, g.kind FROM deal_threads t JOIN chat_groups g ON g.id = t.group_id
		JOIN chat_group_members m ON m.group_id = g.id AND m.customer_id = $2 AND m.left_at IS NULL WHERE t.id=$1`, t.ID, customerID).
		Scan(&out.Group, &out.GroupKind); err != nil && !isNoRows(err) {
		return nil, err
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	out.First = rules.DMFirst
	st, err := dmStateOf(ctx, a.DB, customerID, other)
	if err != nil {
		return nil, err
	}
	out.Mutual = st.mutual
	if out.Contact, err = personContact(ctx, a.DB, customerID, other); err != nil {
		return nil, err
	}
	waits, err := dmWaits(ctx, a.DB, t)
	if err != nil {
		return nil, err
	}
	switch {
	case waits && customerID == t.SellerID && out.Other.Handle != "":
		if out.Stranger, err = a.strangerAbout(ctx, customerID, other, out.Other.Handle); err != nil {
			return nil, err
		}
	case waits && customerID == t.CustomerID:
		out.TextOnly, out.ReadID, out.Presence = true, 0, nil
	}
	mine, theirs, err := dmCounts(ctx, a.DB, t, customerID)
	if err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	switch {
	case st.gone:
		out.Wait = "gone"
	case w.muted != nil || w.off:
		out.Wait = "muted"
	}
	if theirs == 0 {
		out.Left = max(0, rules.DMFirst-mine)
		switch {
		case out.Wait != "":
		case st.pre:
			out.Wait = "meetup_pre"
		case !st.together():
			out.Wait = "no_group"
		case !st.ok:
			out.Wait = "off"
		case out.Left == 0:
			out.Wait = "wait"
		}
	}
	return out, nil
}

// DMRow is a private chat in a customer's list.
type DMRow struct {
	ID         int64     `json:"id"`
	Other      PostFace  `json:"other"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"` // me, them
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Blocked    bool      `json:"blocked"`
	// Remark is the name the reader gave the other (contacts.go)
	Remark    string `json:"remark,omitempty"`
	blockedMe bool
	// waits: the other has not taken the chat, and is not shown as here
	waits   bool
	otherID int64
}

// MyDMs are a customer's private chats someone wrote in, newest first; or
// only these. What strangers wrote is not among them (strangers.go).
func (a *App) MyDMs(ctx context.Context, customerID int64, only ...int64) ([]*DMRow, error) {
	return a.dmRows(ctx, customerID, `t.kind = 'member' AND (t.customer_id = $1 OR t.seller_id = $1) AND t.last_sender <> '' AND NOT `+dmStranger, 200, only...)
}

// dmRows are the private chats (t) of customer $1 a condition names, newest first.
func (a *App) dmRows(ctx context.Context, customerID int64, where string, most int, only ...int64) ([]*DMRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.customer_id, t.seller_id, t.last_text, t.last_sender, t.last_at, t.customer_unread, t.other_unread, t.last_sealed,
			t.customer_id = $1 AND `+dmWaiting+`, `+remarkSQL("$1", "CASE WHEN t.customer_id = $1 THEN t.seller_id ELSE t.customer_id END")+`,
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.customer_id = $1 AND k.blocked_id = CASE WHEN t.customer_id = $1 THEN t.seller_id ELSE t.customer_id END),
			EXISTS (SELECT 1 FROM customer_blocks k WHERE k.blocked_id = $1 AND k.customer_id = CASE WHEN t.customer_id = $1 THEN t.seller_id ELSE t.customer_id END)
		FROM deal_threads t WHERE `+where+onlyThese("t.id", 2)+`
		ORDER BY t.last_at DESC LIMIT $3`, customerID, only, most)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*DMRow, error) {
		d := &DMRow{}
		var first, second int64
		var cu, ou int
		var sealed []byte
		if err := r.Scan(&d.ID, &first, &second, &d.LastText, &d.LastSender, &d.LastAt, &cu, &ou, &sealed, &d.waits, &d.Remark, &d.Blocked, &d.blockedMe); err != nil {
			return nil, err
		}
		d.LastText = a.lastWords(ctx, "deal_threads", d.ID, d.LastText, sealed)
		if first == customerID {
			d.Unread, d.otherID = cu, second
			d.LastSender = map[string]string{"customer": "me", "other": "them"}[d.LastSender]
		} else {
			d.Unread, d.otherID = ou, first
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

// PersonDM is what a person's card says about writing to them in private:
// nothing when the two are not in a group together and have no chat.
type PersonDM struct {
	// Can: the reader may write now (or go on with the chat they have)
	Can bool `json:"can"`
	// Why not: off (they take no private messages, or none from the reader),
	// meetup_pre (in an event's group only, one of the two not signed up)
	Why string `json:"why,omitempty"`
}

// personDM answers PersonDM for a reader and the person of a card.
func (a *App) personDM(ctx context.Context, me, other int64) (*PersonDM, error) {
	var has, answered bool
	if err := a.DB.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_or(t.last_sender <> ''), false) FROM deal_threads t WHERE t.kind = 'member'
		AND least(t.customer_id, t.seller_id) = least($1::bigint, $2::bigint) AND greatest(t.customer_id, t.seller_id) = greatest($1::bigint, $2::bigint)`,
		me, other).Scan(&has, &answered); err != nil {
		return nil, err
	}
	if has && answered {
		return &PersonDM{Can: true}, nil
	}
	st, err := dmStateOf(ctx, a.DB, me, other)
	if err != nil {
		return nil, err
	}
	switch {
	case st.gone:
		return nil, nil
	case st.pre:
		return &PersonDM{Why: "meetup_pre"}, nil
	case !st.together():
		return nil, nil
	case !st.ok:
		return &PersonDM{Why: "off"}, nil
	}
	return &PersonDM{Can: true}, nil
}

// runMemberAlert reminds the side of a private chat that did not write, on
// their devices: who wrote, never what.
func (a *App) runMemberAlert(ctx context.Context, t *dealThread, j dealAlertJob) error {
	var custUnread, otherUnread int
	if err := a.DB.QueryRow(ctx, `SELECT customer_unread, other_unread FROM deal_threads WHERE id=$1`, t.ID).Scan(&custUnread, &otherUnread); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	to, from, unread, blocked := t.CustomerID, t.SellerID, custUnread, t.CustBlocked
	if j.To == "other" {
		to, from, unread, blocked = t.SellerID, t.CustomerID, otherUnread, t.OtherBlocked
	}
	if to == 0 || blocked || unread == 0 {
		return nil
	}
	if to == t.SellerID {
		// a stranger's message is told of once a day, with the others
		// (strangers.go)
		if waits, err := dmWaits(ctx, a.DB, t); err != nil || waits {
			return err
		}
	}
	faces, err := customerFaces(ctx, a.DB, []int64{from})
	if err != nil {
		return err
	}
	c, err := personContact(ctx, a.DB, to, from)
	if err != nil {
		return err
	}
	name := faces[from].Name
	if c.Remark != "" {
		name = c.Remark
	}
	title, args := "sys.push.dm.wrote", []string(nil)
	if j.Key != "" {
		title, args = "sys.push.dm."+j.Key, []string{"name", name}
	}
	return a.pushConv(ctx, to, InboxDM, t.ID, PushMessage{TitleKey: title, Args: args, Body: name, Tag: fmt.Sprintf("deal-%d", t.ID),
		URL: fmt.Sprintf("/me/chats/%d", t.ID)})
}
