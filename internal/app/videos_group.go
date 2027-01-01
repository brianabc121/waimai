package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
)

// The videos of the groups (docs/CHAT_VIDEO_DESIGN.md §8, §11): a store's
// customer group (粉丝群: its members and the store's staff) and a group
// customers made (自建群: its members). A video goes the way of the other
// chats' (videos_chat.go): kept sealed in chat_media, its peer the group
// (g_<id>, as an own group's voice messages), and sent by the server as a
// message of kind 'video' through the group's own sending, so that whatever
// stops a message stops it (muted, the slow mode, the day's messages).
//
// A group may be hundreds of people, so a member's video is looked at
// before it goes, as a group's pictures are (先看画面, Q8): while the
// community's AI review is on, the media worker takes a frame every 10
// seconds and the model looks at them. One it says breaks the rules does
// not go out: it stays in the group for its sender alone (status 'pending'),
// saying at which second and why, and they may appeal; the platform then
// lets it out or takes it down. One it is unsure of goes out, and the
// platform looks at it after. With the review off, or the platform's switch
// of the kind off, a video goes as it is. The store's own videos in its
// group are not looked at, as its pictures are not.

// groupVideoKind: a kind of chat that is a group.
func groupVideoKind(k string) bool { return k == "fan" || k == "own" }

// GroupVideoKind is the kind of chat of a group: fan, or own.
func (a *App) GroupVideoKind(ctx context.Context, groupID int64) (string, error) {
	own, err := isOwnGroup(ctx, a.DB, groupID)
	if own {
		return "own", err
	}
	return "fan", err
}

// groupVideoAppealMax: the words of an appeal.
const groupVideoAppealMax = 300

// chatLooks: the model looks at this chat's video before it goes.
func (a *App) chatLooks(ctx context.Context, v *video) (bool, error) {
	if !groupVideoKind(v.conv.Kind) || v.actorType != "customer" {
		return false, nil
	}
	r, err := readVideoRules(ctx, a.DB)
	if err != nil || !r.Chat.kind(v.conv.Kind).Look {
		return false, err
	}
	c, err := a.communityRules(ctx)
	return err == nil && a.aiReviewOn(c), err
}

// groupVideoPrompt is the plaza's (videoPrompt), for a group's chat.
var groupVideoPrompt = strings.Replace(videoPrompt, "You check the videos people post in the community of a food ordering app.",
	"You check the videos people send in a group chat of a food ordering app: a restaurant's customer group, or a group its customers made.", 1)

// lookAtChatVideo has the model look at the frames of a group's video as
// it is made. When it cannot say, a person looks at it after it went out.
func (a *App) lookAtChatVideo(ctx context.Context, v *video, out *media.LongVideo) (aiVerdict, []videoMark) {
	r, err := a.communityRules(ctx)
	if err != nil || !a.aiReviewOn(r) {
		return aiVerdict{Verdict: "off"}, []videoMark{}
	}
	ctx = withAIUse(ctx, AIUse{Feature: "community_review", BranchID: v.conv.Branch, ActorKind: "system", RefKind: "video", RefID: v.id,
		Detail: fmt.Sprintf("chat video %d", v.id)})
	if isStubModel(r.AIModel) {
		// in tests the name of the file says what the model answers
		s := a.stubReview(ctx, r, &modTarget{Kind: "video", ID: v.id, Body: v.source.Name})
		if s.Verdict == "pass" {
			return s, []videoMark{}
		}
		return s, []videoMark{{T: 1, Note: s.Reason}}
	}
	g := videoGrid{Cols: out.Cols, Rows: out.Rows, CellW: out.CellW, CellH: out.CellH, Times: out.Times}
	said, marks, err := a.askAboutSheets(ctx, r, groupVideoPrompt, v.id, out.Seconds, out.Sheets, g)
	if err != nil {
		return aiVerdict{Verdict: "error", Reason: cutText(err.Error(), 200)}, []videoMark{}
	}
	if marks == nil {
		marks = []videoMark{}
	}
	return said, marks
}

// groupVideoConv is where a group's video goes: a member who may speak
// there now, or the store's staff in its customer group; the rest is the
// sending's business.
func (a *App) groupVideoConv(ctx context.Context, tx pgx.Tx, to ChatVideoTo, c *chatVideoConv) error {
	if c.Reply != "" {
		if _, err := strconv.ParseInt(c.Reply, 10, 64); err != nil {
			return ErrValidation("bad reply")
		}
	}
	g, err := anyGroup(ctx, tx, to.Group, false)
	if err != nil {
		return err
	}
	if g.own() != (to.Kind == "own") {
		return ErrNotFound
	}
	c.Group, c.Peer = g.ID, groupPeer(g.ID)
	if !g.own() {
		c.Branch, c.Brand = g.BranchID, g.BrandID
	}
	switch to.By.Type {
	case "customer":
		m, err := loadMember(ctx, tx, g.ID, to.By.ID)
		if err != nil {
			return err
		}
		if !m.in() {
			return errNotMember
		}
		w, err := a.writer(ctx, tx, to.By.ID)
		if err != nil {
			return err
		}
		why, until, err := a.groupSpeakState(ctx, tx, g, m, to.By.ID, w)
		if err != nil {
			return err
		}
		if why != "" {
			return errCantSpeak(why, until)
		}
		// the community's first words, before the video is sent rather than once it is made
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
		// a day's messages used up: said now, not once twenty minutes of
		// video are sent and made (review bea0966 B49-5)
		if !g.own() {
			rules, err := readGroupRules(ctx, tx)
			if err != nil {
				return err
			}
			crules, err := readCommunityRules(ctx, tx)
			if err != nil {
				return err
			}
			if err := groupDayLeft(ctx, tx, rules, crules, g.ID, to.By.ID, w); err != nil {
				return err
			}
		}
		c.Customer, c.Self, c.Key = to.By.ID, customerIM(to.By.ID), groupVideoKey(to)
	case "staff":
		if g.own() || g.BranchID != to.By.Branch || to.User == nil || !to.User.MayUseBrand(g.BranchID, g.BrandID) {
			return ErrNotFound
		}
		if !g.active() {
			return errGroupGone
		}
		c.User, c.Self, c.Key = to.User.ID, branchIM(g.BranchID), groupVideoKey(to)
	default:
		return ErrNotFound
	}
	return nil
}

func groupVideoKey(to ChatVideoTo) string {
	if to.By.Type == "customer" {
		return "g" + idStr(to.Group) + ":c" + idStr(to.By.ID)
	}
	return "g" + idStr(to.Group) + ":s" + idStr(to.By.Branch)
}

// groupVideoSend is what the server says of a group's video as it sends it.
type groupVideoSend struct {
	token   string
	verdict string
	rule    int
	reason  string
	marks   []videoMark
}

// doubt: the model was not sure, or could not say: it goes out, and the
// platform looks at it after.
func (s *groupVideoSend) doubt() bool {
	return s != nil && (s.verdict == "suspect" || s.verdict == "error")
}

// said is the model's answer as the platform's queue shows it.
func (s *groupVideoSend) said() string {
	out := "视频：" + s.reason
	for _, m := range s.marks {
		out += fmt.Sprintf("；%s %s", videoClock(float64(m.T)), m.Note)
	}
	return cutText(out, 500)
}

// sendGroupVideo sends the message of a group's video, and answers its id:
// one the model would not let out stays with its sender.
func (a *App) sendGroupVideo(ctx context.Context, v *video) (string, error) {
	c := v.conv
	reply, _ := strconv.ParseInt(c.Reply, 10, 64)
	send := &groupVideoSend{token: *v.chatFile, verdict: v.verdict, rule: v.rule, reason: v.reason}
	if send.verdict != "" && send.verdict != "off" && send.verdict != "pass" {
		var raw []byte
		if err := a.DB.QueryRow(ctx, `SELECT ai_marks FROM videos WHERE id=$1`, v.id).Scan(&raw); err != nil {
			return "", err
		}
		_ = json.Unmarshal(raw, &send.marks)
	}
	in := GroupSendIn{Kind: "video", ClientID: c.ClientID, ReplyTo: reply, video: send}
	if c.User != 0 {
		u, err := a.loadUser(ctx, c.User)
		if err == ErrNotFound {
			return "", errNotTheirFile // no longer one of the store's
		}
		if err != nil {
			return "", err
		}
		m, err := a.GroupStaffSend(ctx, c.Branch, u, c.Group, in)
		if err != nil {
			return "", err
		}
		return idStr(m.ID), nil
	}
	if send.verdict == "violation" {
		return a.holdGroupVideo(ctx, c.Customer, c.Group, in)
	}
	m, err := a.GroupSend(ctx, c.Customer, c.Group, in)
	if err != nil {
		return "", err
	}
	return idStr(m.ID), nil
}

// groupSpeakState is why a member may not speak in a group now, a store's or
// one customers made.
func (a *App) groupSpeakState(ctx context.Context, q Querier, g *chatGroup, m *groupMember, customerID int64, w *writerState) (string, *time.Time, error) {
	if g.own() {
		return ownSpeakState(ctx, q, g, m, w)
	}
	return a.speakState(ctx, q, g, m, customerID, w)
}

// holdGroupVideo keeps a video the model would not let out in the group for
// its sender alone: nobody else is told of it, and the lists do not move.
func (a *App) holdGroupVideo(ctx context.Context, customerID, groupID int64, in GroupSendIn) (string, error) {
	if err := in.clean(); err != nil {
		return "", err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return "", err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		g, err := anyGroup(ctx, tx, groupID, false)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND author='customer' AND customer_id=$2 AND client_id=$3`,
			groupID, customerID, in.ClientID).Scan(&id)
		if err == nil {
			return nil // kept before
		}
		if !isNoRows(err) {
			return err
		}
		m, err := loadMember(ctx, tx, groupID, customerID)
		if err != nil {
			return err
		}
		if !m.in() {
			return errNotMember
		}
		// one who may not speak has nothing to appeal: let out by the platform
		// it would have been said all the same (review bea0966 B49-12)
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		why, until, err := a.groupSpeakState(ctx, tx, g, m, customerID, w)
		if err != nil {
			return err
		}
		if why != "" {
			return errCantSpeak(why, until)
		}
		if err := groupVideoSent(ctx, tx, in.video, customerIM(customerID), groupID); err != nil {
			return err
		}
		// what it answers goes with it, for when it is let out (review
		// bea0966 B49-13); answered to something gone since, it is held all
		// the same
		sees := customerSees(rules.HistoryDays)
		if g.own() {
			sees = ownSees(g.NewSeeDays)
		}
		replyID, _, err := groupReplyTo(ctx, tx, groupID, customerID, in.ReplyTo, sees)
		var gone *Error
		if err != nil && !errors.As(err, &gone) {
			return err
		}
		if id, _, err = a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: groupID, Author: "customer", CustomerID: customerID, In: &in, ReplyID: replyID, Status: "pending"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID, GroupFor: []int64{customerID}})
	})
	return idStr(id), err
}

// groupVideoSent: a video goes out once, from the one who sent it, in the
// group it was sent for.
func groupVideoSent(ctx context.Context, tx pgx.Tx, s *groupVideoSend, owner string, groupID int64) error {
	var mine, used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_media WHERE token=$1 AND owner=$2 AND peer=$3 AND kind='video'),
		EXISTS (SELECT 1 FROM chat_group_messages WHERE video=$1)`, s.token, owner, groupPeer(groupID)).Scan(&mine, &used); err != nil {
		return err
	}
	if !mine {
		return Err(http.StatusForbidden, "FORBIDDEN", "not a video of this group")
	}
	if used {
		return ErrValidation("send the video again")
	}
	return nil
}

// groupVideoCase puts a video that went out into the platform's queue, with
// what the model said of it.
func groupVideoCase(ctx context.Context, tx pgx.Tx, s *groupVideoSend, msgID, customerID, branchID int64) error {
	id, err := openCase(ctx, tx, caseIn{Kind: "gmsg", ID: msgID, CustomerID: customerID, BranchID: branchID, Source: "ai", Priority: 2})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict='suspect', ai_rule=$2, ai_reason=$3 WHERE id=$1`, id, max(0, min(6, s.rule)), s.said())
	return err
}

// ---- what a page shows ----

// GroupVideo is a group's video as a page plays it.
type GroupVideo struct {
	Src    string `json:"src,omitempty"`
	Poster string `json:"poster,omitempty"`
	Sec    int    `json:"sec"`
	Size   int64  `json:"size,omitempty"`
	W      int    `json:"w,omitempty"`
	H      int    `json:"h,omitempty"`
	// Gone: its file was kept as long as the chats' videos are (the message stays)
	Gone bool `json:"gone,omitempty"`
	// Held: its sender's own, which the model would not let out
	Held *GroupVideoHeld `json:"held,omitempty"`
}

// GroupVideoHeld says to its sender why a video stays with them alone.
type GroupVideoHeld struct {
	Rule  int         `json:"rule"`
	Why   string      `json:"why"`
	Marks []videoMark `json:"marks"`
	// Appealed: they appealed, and the platform looks at it
	Appealed bool `json:"appealed,omitempty"`
}

func groupVideoOf(token string, info []byte, held *GroupVideoHeld) *GroupVideo {
	var f struct {
		Sec  *int  `json:"sec"`
		Size int64 `json:"size"`
		W    int   `json:"w"`
		H    int   `json:"h"`
	}
	if token == "" || len(info) == 0 || json.Unmarshal(info, &f) != nil || f.Sec == nil {
		return &GroupVideo{Gone: true, Held: held}
	}
	src := chatMediaPath + token
	return &GroupVideo{Src: src, Poster: src + "/poster", Sec: *f.Sec, Size: f.Size, W: f.W, H: f.H, Held: held}
}

// heldGroupVideos reads why the reader's own videos that stay with them do.
func heldGroupVideos(ctx context.Context, q Querier, r groupReader, ms []*GroupMsg) (map[int64]*GroupVideoHeld, error) {
	out := map[int64]*GroupVideoHeld{}
	var ids []int64
	for _, m := range ms {
		if m.Kind == "video" && m.Status == "pending" && r.CustomerID != 0 && m.customerID == r.CustomerID {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT m.id, coalesce(v.ai_rule, 0), coalesce(v.ai_reason, ''), coalesce(v.ai_marks, '[]'),
			EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'gmsg' AND c.target_id = m.id AND 'appeal' = ANY(c.sources))
		FROM chat_group_messages m LEFT JOIN videos v ON v.chat_file = m.video WHERE m.id = ANY($1)`, []any{ids}, func(row pgx.Rows) error {
		var id int64
		var raw []byte
		h := &GroupVideoHeld{Marks: []videoMark{}}
		if err := row.Scan(&id, &h.Rule, &h.Why, &raw, &h.Appealed); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &h.Marks)
		out[id] = h
		return nil
	})
	return out, err
}

// groupVideoMedia puts a group's video in the platform's queue, to play.
func (a *App) groupVideoMedia(ctx context.Context, msgID int64, c *ModContent) error {
	var token string
	var sec, w, h int
	err := a.DB.QueryRow(ctx, `SELECT f.token, f.sec, f.width, f.height FROM chat_group_messages m JOIN chat_media f ON f.token = m.video
		WHERE m.id=$1 AND m.video <> ''`, msgID).Scan(&token, &sec, &w, &h)
	if isNoRows(err) {
		return nil // kept as long as the chats' videos are
	}
	if err != nil {
		return err
	}
	c.Media = append(c.Media, PostMedia{T: "video", URL: chatMediaPath + token, Poster: chatMediaPath + token + "/poster", W: w, H: h, Secs: sec})
	return nil
}

// ---- an appeal ----

var errVideoAppealed = Err(http.StatusConflict, "APPEALED", "this video was appealed already: the platform looks at it")

// AppealGroupVideo asks the platform to look at a video of the sender's
// that the model would not let out: the platform lets it out, or takes it
// down. One appeal each.
func (a *App) AppealGroupVideo(ctx context.Context, customerID, groupID, seq int64, text string) error {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > groupVideoAppealMax {
		return ErrValidation(fmt.Sprintf("the appeal is at most %d characters", groupVideoAppealMax))
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id, branchID int64
		var why string
		var rule int
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT m.id, coalesce(g.branch_id, 0), v.ai_rule, v.ai_reason, v.ai_marks
			FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id JOIN videos v ON v.chat_file = m.video
				JOIN chat_media f ON f.token = m.video -- its days over, there is nothing to look at again (review 1184f67 B46-5)
			WHERE m.group_id=$1 AND m.seq=$2 AND m.customer_id=$3 AND m.kind='video' AND m.status='pending' AND v.ai_verdict='violation'
			FOR UPDATE OF m`, groupID, seq, customerID).Scan(&id, &branchID, &rule, &why, &raw)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var appealed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_cases WHERE target_kind='gmsg' AND target_id=$1 AND 'appeal' = ANY(sources))`,
			id).Scan(&appealed); err != nil {
			return err
		}
		if appealed {
			return errVideoAppealed
		}
		s := &groupVideoSend{rule: rule, reason: why}
		_ = json.Unmarshal(raw, &s.marks)
		said := s.said()
		if text != "" {
			said = cutText(said, 180) + "\n申诉：" + text
		}
		caseID, err := openCase(ctx, tx, caseIn{Kind: "gmsg", ID: id, CustomerID: customerID, BranchID: branchID, Source: "appeal", Priority: 1})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict='violation', ai_rule=$2, ai_reason=$3 WHERE id=$1`,
			caseID, max(0, min(6, rule)), said); err != nil {
			return err
		}
		return notify(ctx, tx, Event{GroupID: groupID, GroupFor: []int64{customerID}})
	})
}

// ---- who may play one ----

// mayOpenGroupVideo: a video sent in a group. Its sender; the members while
// its message is out; the store's staff of its customer group, by the
// brands they work on; and the platform once it looks at the message (held,
// unsure, appealed or reported).
func (a *App) mayOpenGroupVideo(ctx context.Context, token, owner string, groupID int64, v FileViewer) error {
	if v.CustomerID != 0 && owner == customerIM(v.CustomerID) {
		return nil
	}
	var status string
	var branchID, brandID int64
	var own, never bool
	err := a.DB.QueryRow(ctx, `SELECT m.status, coalesce(g.branch_id, 0), coalesce(g.brand_id, 0), g.kind = 'own', m.never_out
		FROM chat_group_messages m JOIN chat_groups g ON g.id = m.group_id WHERE m.group_id=$1 AND m.video=$2`, groupID, token).
		Scan(&status, &branchID, &brandID, &own, &never)
	if isNoRows(err) {
		return errNotTheirFile
	}
	if err != nil {
		return err
	}
	// each sign-in of the browser on its own: a boss who is a customer too, and
	// not in the group, read "not found" (review bea0966 B49-2)
	ok := !own && !never && status != "pending" && v.staffMay(branchID, PermChatReply) && v.Staff.MayUseBrand(branchID, brandID)
	if !ok && v.CustomerID != 0 && status == "published" {
		if own {
			// a closed one is read for a while more, as its pictures and voices
			// are (review bea0966 B46…-8)
			if ok, err = ownReads(ctx, a.DB, groupID, v.CustomerID); err != nil {
				return err
			}
		} else if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL)`,
			groupID, v.CustomerID).Scan(&ok); err != nil {
			return err
		}
	}
	if !ok && v.Platform {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_messages m
			JOIN moderation_cases c ON c.target_kind = 'gmsg' AND c.target_id = m.id WHERE m.group_id=$1 AND m.video=$2)`, groupID, token).Scan(&ok); err != nil {
			return err
		}
	}
	if !ok {
		return errNotTheirFile
	}
	return nil
}
