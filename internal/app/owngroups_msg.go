package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Own groups, fourth part (docs/USER_GROUP_DESIGN.md §7, §9.2): what is
// said in a group customers made. The messages are the fan groups' own
// (groups_msg.go); this is what goes another way here: members @ each other
// and answer each other, the owner and the admins @ everyone, grey lines
// say who came, and each member chooses what they are told of.
//
// brian, 2026-12-23: a text is not read for contacts, links or a swindle's
// words (ZQ18, ZQ19): only the community's words that never go out stop it.

// GroupSys is a grey line of an own group as its reader sees it.
type GroupSys struct {
	// Type: create (Who made the group), join (Who came, by By's link),
	// owner (Who owns it now), name (By named it Text); in a 粉丝群, of a
	// 商家拼单 sent to it: run_closed (Text: how many orders), run_failed,
	// run_cancelled, run_arrived (Text: the place); payask_paid (By paid the
	// order of Who, Text: how much)
	Type string `json:"type"`
	By   string `json:"by,omitempty"`
	Who  string `json:"who,omitempty"`
	Text string `json:"text,omitempty"`
}

// ownSysLine is how a grey line is kept: the people by their ids, named
// when it is read.
type ownSysLine struct {
	Type string `json:"t"`
	By   int64  `json:"by,omitempty"`
	Who  int64  `json:"who,omitempty"`
	Text string `json:"x,omitempty"`
}

func readOwnSys(body string) *ownSysLine {
	var l ownSysLine
	_ = json.Unmarshal([]byte(body), &l)
	return &l
}

// ownSys writes a grey line into the group. It is nobody's message: the
// lists do not show it as the group's last one, and it counts as unread to
// no one.
func (a *App) ownSys(ctx context.Context, tx pgx.Tx, g *chatGroup, actor int64, l ownSysLine) error {
	b, _ := json.Marshal(l)
	in := GroupSendIn{Kind: "sys", Body: string(b)}
	_, _, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: g.ID, Author: "customer", CustomerID: actor, In: &in, Status: "published", Quiet: true})
	return err
}

// ownCardKinds are the cards a member may pass on in an own group (§7.3):
// what anyone can open. Never their own coupons, orders or where they are.
// A meetup's (its 分享 sheet, MEETUP_DESIGN HZ32) and a directory entry's
// (YELLOW_PAGES_DESIGN HY16) and a home's (HOMES_DESIGN FY18) too.
var ownCardKinds = []string{"item", "store", "promo", "coupon", "group", "listing", "job", "news", "svc", "meetup", "yp", "house"}

func (a *App) ownCardsOK(ctx context.Context, q Querier, refs []CardRef) ([]CardRef, error) {
	for _, r := range refs {
		if !slices.Contains(ownCardKinds, r.K) {
			return nil, errCardNotHere
		}
		ok, err := a.cardSendable(ctx, q, cardScope{Sender: "customer", AnyStore: true}, r)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errCardNotHere
		}
	}
	stored, _, _ := a.cardsStored(ctx, cardsBody(refs))
	return cardsOfBody(stored), nil
}

var errOwnTooFast = Err(http.StatusTooManyRequests, "TOO_FAST", "too many messages in a minute; wait a little")

// ownSmallGroup: in a group this small every member's list hears of every message.
const ownSmallGroup = 50

// ownGroupSend is a member's message in an own group (§7.3, §7.4, ZQ21).
func (a *App) ownGroupSend(ctx context.Context, customerID, groupID int64, in GroupSendIn) (*GroupMsg, error) {
	in.AtStore, in.Mentions = false, nil
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	// what the lists say of it, when that is not the words themselves
	var lastKind, lastText string
	said := in.Body
	if in.Kind == "poll" {
		said, lastKind, lastText = in.Poll.words(), "poll", cutText(in.Poll.Question, 80)
	}
	if in.Kind == "gorder" {
		// the lists say the store's name once it is found (gorderStart)
		said, lastKind = in.GOrder.Note, "gorder"
		if err := a.gorderNamed(ctx, customerID, in.GOrder, in.Lang); err != nil {
			return nil, err
		}
	}
	var pollNames map[string]string
	if in.Kind == "poll" {
		if pollNames, err = a.ownPollNames(ctx, customerID, in.Poll, in.Lang); err != nil {
			return nil, err
		}
	}
	if in.Kind == "sticker" {
		if err := a.checkStickerSend(ctx, "customer", 0, in.Body); err != nil {
			return nil, err
		}
		lastKind, lastText = a.stickerStored(ctx, in.Body)
	} else if said != "" {
		// the words that never go out, and nothing else: links, numbers and accounts are let be
		chk, err := a.checkText(ctx, said, true)
		if err != nil {
			return nil, err
		}
		if chk.Block {
			return nil, errBlocked(chk.BlockRule)
		}
	}
	var msgID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		// a poll and an @all are counted against what the group may have: one at
		// a time (review d70f746 B48-19)
		g, err := loadOwnGroup(ctx, tx, groupID, in.AtAll || in.Kind == "poll")
		if err != nil {
			return err
		}
		if in.ClientID != "" {
			err := tx.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND author='customer' AND customer_id=$2 AND client_id=$3`,
				groupID, customerID, in.ClientID).Scan(&msgID)
			if err == nil {
				return nil // sent before: the same message again
			}
			if !isNoRows(err) {
				return err
			}
		}
		m, err := loadMember(ctx, tx, groupID, customerID)
		if err != nil {
			return err
		}
		if !m.in() {
			return errNotMember
		}
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		why, until, err := ownSpeakState(ctx, tx, g, m, w)
		if err != nil {
			return err
		}
		if why != "" {
			return errCantSpeak(why, until)
		}
		var need []string
		if !w.ageOK {
			need = append(need, "age")
		}
		if !w.rulesOK {
			need = append(need, "rules")
		}
		if len(need) > 0 {
			return errGate(need...)
		}
		// the slow mode is the plain members'
		if gap := time.Duration(g.SlowSecs) * time.Second; !m.admin() && gap > 0 && m.LastSpokeAt != nil && time.Since(*m.LastSpokeAt) < gap {
			return errTooSoon(gap - time.Since(*m.LastSpokeAt))
		}
		var lastMinute int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND customer_id=$2 AND kind <> 'sys'
			AND created_at > now() - interval '1 minute'`, groupID, customerID).Scan(&lastMinute); err != nil {
			return err
		}
		if lastMinute >= rules.PerMinute {
			return errOwnTooFast
		}
		picture := ""
		if in.Kind == "image" {
			var used bool
			var review string
			err := tx.QueryRow(ctx, `SELECT review, used, print FROM chat_group_images WHERE token=$1 AND group_id=$2 AND customer_id=$3 FOR UPDATE`,
				in.Image, groupID, customerID).Scan(&review, &used, &picture)
			if isNoRows(err) || err == nil && (used || review == "violation") {
				return ErrValidation("send the picture again")
			}
			if err != nil {
				return err
			}
		}
		if in.Kind == "voice" {
			if err := ownVoiceSent(ctx, tx, customerID, groupID, in.Voice); err != nil {
				return err
			}
		}
		if in.Kind == "video" {
			if err := groupVideoSent(ctx, tx, in.video, customerIM(customerID), groupID); err != nil {
				return err
			}
		}
		var cards []CardRef
		var ask *payAsk
		if in.ask != nil {
			// one made for a meetup is of people who hardly know each other
			if g.MeetupID != 0 {
				return errCardNotHere
			}
			if ask, err = in.ask.begin(ctx, tx, 0, groupID); err != nil || ask == nil {
				msgID = in.ask.there // sent before
				return err
			}
			cards, lastKind = []CardRef{{K: "payask", ID: ask.id}}, "payask"
		} else if in.Kind == "cards" {
			if cards, err = a.ownCardsOK(ctx, tx, in.Cards); err != nil {
				return err
			}
		}
		if in.Kind == "poll" {
			if err := a.ownPollStart(ctx, tx, groupID, &in, pollNames); err != nil {
				return err
			}
		}
		if in.Kind == "gorder" {
			if err := a.gorderStart(ctx, tx, customerID, groupID, &in); err != nil {
				return err
			}
			lastText = cutText(readGOrder(in.Body).S, 80)
		}
		// the message answered: one of the group's that is still there and that they read, no grey line
		replyID, replyCustomer, err := groupReplyTo(ctx, tx, groupID, customerID, in.ReplyTo, ownSees(g.NewSeeDays))
		if err != nil {
			return err
		}
		// those @-ed: members still in the group, by the numbers of their pages
		mentions := []int64{}
		if len(in.At) > 0 {
			rows, err := tx.Query(ctx, `SELECT m.customer_id FROM chat_group_members m JOIN community_profiles p ON p.customer_id = m.customer_id
				WHERE m.group_id=$1 AND p.handle = ANY($2) AND m.left_at IS NULL AND m.customer_id <> $3 ORDER BY m.customer_id LIMIT 20`,
				groupID, in.At, customerID)
			if err != nil {
				return err
			}
			if mentions, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
				return err
			}
		}
		if in.AtAll {
			if !m.admin() {
				return errGroupAdminOnly
			}
			var today int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND at_all AND created_at > now() - interval '1 day'`,
				groupID).Scan(&today); err != nil {
				return err
			}
			if today >= rules.AtAllDay {
				return errDailyLimit("at_all", rules.AtAllDay)
			}
		}
		// the same words, or the same picture, to group after group (ZQ20)
		hash := ""
		switch {
		case in.Body != "" && in.Kind == "text":
			hash = a.normHash(in.Body)
			if utf8.RuneCountInString(normText(in.Body)) >= ownFloodMin {
				if err := ownFlood(ctx, tx, rules, customerID, groupID, hash); err != nil {
					return err
				}
			}
		case in.Kind == "image" && picture != "":
			hash = "p:" + picture
			if err := ownFlood(ctx, tx, rules, customerID, groupID, hash); err != nil {
				return err
			}
		case in.Kind == "poll":
			// the same poll, to group after group
			hash = a.normHash("poll\n" + said)
			if err := ownFlood(ctx, tx, rules, customerID, groupID, hash); err != nil {
				return err
			}
		}
		id, seq, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: groupID, Author: "customer", CustomerID: customerID, In: &in,
			Cards: cards, ReplyID: replyID, Mentions: mentions, Status: "published", Hash: hash, LastKind: lastKind, LastText: lastText,
			AtAll: in.AtAll})
		if err != nil {
			return err
		}
		msgID = id
		if ask != nil {
			if err := in.ask.sent(ctx, tx, ask, 0, 0, groupID, id); err != nil {
				return err
			}
		}
		if in.Kind == "video" && in.video.doubt() {
			// out, and the platform looks at it after (先看画面: the model was not sure)
			if err := groupVideoCase(ctx, tx, in.video, id, customerID, 0); err != nil {
				return err
			}
		}
		if in.Kind == "poll" {
			if err := ownPollStarted(ctx, tx, customerID, groupID, id, in.Poll); err != nil {
				return err
			}
		}
		if in.Kind == "gorder" {
			if err := gorderStarted(ctx, tx, customerID, groupID, id, in.GOrder); err != nil {
				return err
			}
		}
		if len(cards) > 0 && cards[0].K == "news" {
			if _, err := a.newsShared(ctx, tx, cards[0].ID, "group", ""); err != nil {
				return err
			}
		}
		if in.Kind == "sticker" {
			if err := noteStickerSent(ctx, tx, StickerSide{Kind: "customer", CustomerID: customerID}, in.Body, time.Now()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_group_members SET last_spoke_at=now(), read_seq=greatest(read_seq, $3) WHERE group_id=$1 AND customer_id=$2`,
			groupID, customerID, seq); err != nil {
			return err
		}
		if in.Kind == "image" {
			if _, err := tx.Exec(ctx, `UPDATE chat_group_images SET used=true WHERE token=$1`, in.Image); err != nil {
				return err
			}
		}
		// who is told: everyone, or those @-ed and the one answered (red on their lists, a push unless they said none);
		// nobody who hid the one writing
		told := map[int64]bool{}
		if in.AtAll {
			if _, err := tx.Exec(ctx, `UPDATE chat_group_members m SET alert_seq=$2 WHERE m.group_id=$1 AND m.left_at IS NULL AND m.customer_id <> $3 AND `+notHidden("$3"),
				groupID, seq, customerID); err != nil {
				return err
			}
			if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "atall", Seq: seq, Author: customerID}, groupAlertAfter); err != nil {
				return err
			}
		} else {
			for _, c := range append(slices.Clone(mentions), replyCustomer) {
				if c == 0 || c == customerID || told[c] {
					continue
				}
				tag, err := tx.Exec(ctx, `UPDATE chat_group_members m SET alert_seq=$3 WHERE m.group_id=$1 AND m.customer_id=$2 AND m.left_at IS NULL AND `+notHidden("$4"),
					groupID, c, seq, customerID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					continue
				}
				told[c] = true
				if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "customer", CustomerID: c, Seq: seq, Author: customerID}, groupAlertAfter); err != nil {
					return err
				}
			}
		}
		// those who are told of every message, when any of them is due one (a minute apart, ZQ15)
		var due bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members m WHERE m.group_id=$1 AND m.left_at IS NULL AND m.customer_id <> $2 AND `+notHidden("$2")+`
			AND (m.notify_mode = 'all' OR (m.notify_mode = '' AND $3)) AND (m.notified_at IS NULL OR m.notified_at < now() - interval '1 minute'))`,
			groupID, customerID, g.Members < rules.NotifyAllMax).Scan(&due); err != nil {
			return err
		}
		if due {
			if err := enqueueAfter(ctx, tx, "group_alert", groupAlertJob{GroupID: groupID, To: "notify", Seq: seq, Author: customerID}, groupAlertAfter); err != nil {
				return err
			}
		}
		// the group's open pages, and the lists of those it wants: everyone's in a small group
		if in.AtAll || g.Members <= ownSmallGroup {
			rows, err := tx.Query(ctx, `SELECT customer_id FROM chat_group_members WHERE group_id=$1 AND left_at IS NULL AND customer_id <> $2`, groupID, customerID)
			if err != nil {
				return err
			}
			all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
			if err != nil {
				return err
			}
			for _, c := range all {
				told[c] = true
			}
		}
		for c := range told {
			if err := notify(ctx, tx, Event{CustomerID: c, Conv: inboxKey(InboxGroup, groupID)}); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
	if err != nil {
		return nil, a.gorderTwice(ctx, groupID, err)
	}
	return a.groupMsgFor(ctx, groupReader{CustomerID: customerID, Lang: in.Lang}, groupID, msgID)
}

// runOwnAlert sends the pushes of an own group (ZQ15). A push never carries
// what was written; one who muted the group, or set it to "off", gets none.
func (a *App) runOwnAlert(ctx context.Context, g *chatGroup, j groupAlertJob, tag, url string) error {
	rules, err := a.ownRules(ctx)
	if err != nil {
		return err
	}
	push := func(ids []int64, key string) {
		for _, c := range ids {
			if err := a.pushConv(ctx, c, InboxGroup, g.ID, PushMessage{Title: g.Name, BodyKey: key, Tag: tag, URL: url}); err != nil {
				log.Printf("own groups: push to customer %d: %v", c, err)
			}
		}
	}
	switch j.To {
	case "customer": // @-ed or answered
		m, err := loadMember(ctx, a.DB, g.ID, j.CustomerID)
		if err != nil || !m.in() || m.ReadSeq >= j.Seq || m.NotifyMode == "off" {
			return err
		}
		// hid the one writing in the wait
		var hid bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2 AND hidden_id=$3)`,
			g.ID, j.CustomerID, j.Author).Scan(&hid); err != nil || hid {
			return err
		}
		push([]int64{j.CustomerID}, "sys.push.own.at")
	case "atall":
		rows, err := a.DB.Query(ctx, `SELECT m.customer_id FROM chat_group_members m WHERE m.group_id=$1 AND m.left_at IS NULL
			AND m.customer_id IS DISTINCT FROM $2 AND `+notHidden("$2")+` AND m.read_seq < $3 AND m.notify_mode <> 'off'`, g.ID, j.Author, j.Seq)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		push(ids, "sys.push.own.at")
	case "notify":
		rows, err := a.DB.Query(ctx, `UPDATE chat_group_members m SET notified_at=now() WHERE m.group_id=$1 AND m.left_at IS NULL
			AND m.customer_id IS DISTINCT FROM $2 AND `+notHidden("$2")+` AND m.read_seq < $3 AND (m.notify_mode = 'all' OR (m.notify_mode = '' AND $4))
			AND (m.notified_at IS NULL OR m.notified_at < now() - interval '1 minute') RETURNING m.customer_id`,
			g.ID, j.Author, j.Seq, g.Members < rules.NotifyAllMax)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		push(ids, "sys.push.own.new")
	case "request": // someone waits to come in: the owner and the admins
		rows, err := a.DB.Query(ctx, `SELECT m.customer_id FROM chat_group_members m WHERE m.group_id=$1 AND m.left_at IS NULL AND m.role <> 'member'
			AND EXISTS (SELECT 1 FROM group_join_requests r WHERE r.group_id = m.group_id AND r.status = 'pending')`, g.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		push(ids, "sys.push.own.request")
	case "transfer": // offered the group
		if g.TransferTo == j.CustomerID && j.CustomerID != 0 {
			push([]int64{j.CustomerID}, "sys.push.own.transfer")
		}
	case "joined": // let in
		if m, err := loadMember(ctx, a.DB, g.ID, j.CustomerID); err != nil || !m.in() {
			return err
		}
		push([]int64{j.CustomerID}, "sys.push.own.joined")
	}
	return nil
}

// ---- pictures ----

// ownImagePrompt is what the model is asked of a picture of an own group
// (ZQ21): sex and violence. A QR code, a number or an account in a picture
// breaks nothing here (brian, 2026-12-23).
const ownImagePrompt = `You check a picture a member is about to send in a private group chat of friends, family or colleagues on a food ordering app. Almost every picture is fine: food, people, places, screenshots, receipts, QR codes, phone numbers, accounts of messaging apps, links, funny pictures.

Say whether the picture breaks one of these rules:
1. sexual content or nudity; anything sexual with a minor
2. graphic violence, gore, or a threat of violence

Answer "pass" when it breaks no rule, "suspect" when you cannot tell, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`

var errImageUnread = Err(http.StatusServiceUnavailable, "IMAGE_UNREAD", "the picture could not be looked at now; try again later")

// ownGroupImage keeps a member's picture for an own group after the model
// looked at it: a message's, which goes out unless it clearly breaks a
// rule (nobody at the platform reads these groups to decide a doubt), or
// the group's own picture, which must pass.
func (a *App) ownGroupImage(ctx context.Context, g *chatGroup, customerID int64, up Upload, avatar bool) (*GroupImage, error) {
	if up.Token != "" {
		return nil, errChatFileHere
	}
	if !isJPEG(up.Data, ImageMaxBytes) {
		return nil, ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	rules, err := a.ownRules(ctx)
	if err != nil {
		return nil, err
	}
	m, err := loadMember(ctx, a.DB, g.ID, customerID)
	if err != nil {
		return nil, err
	}
	if !m.in() {
		return nil, errNotMember
	}
	if avatar {
		switch {
		case !g.active():
			return nil, errGroupGone
		case !m.admin():
			return nil, errGroupAdminOnly
		}
	} else {
		w, err := a.writer(ctx, a.DB, customerID)
		if err != nil {
			return nil, err
		}
		why, until, err := ownSpeakState(ctx, a.DB, g, m, w)
		if err != nil {
			return nil, err
		}
		if why != "" {
			return nil, errCantSpeak(why, until)
		}
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_images WHERE customer_id=$1 AND created_at > now() - interval '1 hour'`,
		customerID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= rules.ImagesHour {
		return nil, errDailyLimit("group_images", rules.ImagesHour)
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &GroupImage{Token: hex.EncodeToString(randomBytes(16)), Review: "pass"}
	note := ""
	if a.aiReviewOn(crules) {
		v := a.reviewGroupImageBy(ctx, crules, g, customerID, up.Data, ownImagePrompt)
		if avatar && v.Verdict == "error" {
			// the model could not be asked, or did not answer: the group's
			// picture is seen by anyone with a link, so it waits
			return nil, errImageUnread
		}
		if v.Verdict == "violation" || avatar && v.Verdict != "pass" {
			e := *errImageRefused
			e.Details = map[string]any{"rule": v.Rule}
			return nil, &e
		}
		if v.Verdict != "pass" {
			note = v.Reason
		}
	}
	k, err := a.fileKeyOf(ctx, "chat")
	if err != nil {
		return nil, err
	}
	f, err := a.keepChatPicture(ctx, k, "chat", up, 0, "chat_group_images", out.Token)
	if err != nil {
		return nil, err
	}
	// what the picture is, to know it again in another group (ZQ20)
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_group_images (token, group_id, customer_id, content, object, review, review_note, sealed_key, used, print, small, small_object)
		VALUES ($1,$2,$3,$4,$5,'pass',$6,$7,$8,$9,$10,$11)`, out.Token, g.ID, customerID, f.File.Data, f.File.Object, cutText(note, 300), k.id, avatar,
		a.derive("group-picture:", up.Data), f.Small.Data, f.Small.Object); err != nil {
		return nil, err
	}
	return out, nil
}

// SetOwnAvatar gives the group a picture of its own in place of its
// members' faces (ZQ7): its owner's and admins' to choose.
func (a *App) SetOwnAvatar(ctx context.Context, customerID, groupID int64, up Upload) (string, error) {
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return "", err
	}
	img, err := a.ownGroupImage(ctx, g, customerID, up, true)
	if err != nil {
		return "", err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		g, _, err := ownActor(ctx, tx, groupID, customerID, true, false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_groups SET avatar=$2 WHERE id=$1`, groupID, img.Token); err != nil {
			return err
		}
		if g.Avatar != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM chat_group_images WHERE token=$1 AND group_id=$2`, g.Avatar, groupID); err != nil {
				return err
			}
		}
		if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, Action: "edit", ByCustomer: customerID, Detail: map[string]any{"avatar": true}}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID})
	})
	if err != nil {
		return "", err
	}
	return groupImagePath + img.Token, nil
}
