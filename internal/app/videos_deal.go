package app

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The videos of the conversations of two people (docs/CHAT_VIDEO_DESIGN.md
// §8, §11): a private chat of two group mates (dm.go), a listing's
// conversation (market_deal.go) and an application's (deals.go, with a
// store or with the person who posted the job). A video goes the way of the
// other chats' (videos_chat.go): kept sealed in chat_media, its peer
// d_<conversation>, and sent by the server as a message of kind 'video'
// through the conversation's own sending, so that whatever stops a message
// stops it (closed, blocked, a private chat's first few). Nobody looks at
// what is in it; a video comes covered to one who never wrote to its sender
// until they tap it (陌生人先模糊), and may be reported.

// dealVideoKind: a kind of chat that is a conversation of two people.
func dealVideoKind(k string) bool { return k == "member" || k == "listing" || k == "application" }

// dealVideoFamily is the kind whose rules a conversation's videos follow:
// a home's conversation is a listing's, on the same page (homes_contact.go).
func dealVideoFamily(k string) string {
	if k == "house" {
		return "listing"
	}
	return k
}

// dealPeer names a conversation of two people as chat_media's peer.
func dealPeer(threadID int64) string { return "d_" + idStr(threadID) }

// dealOfPeer is the conversation chat_media's peer names (0: not one).
func dealOfPeer(peer string) int64 {
	rest, ok := strings.CutPrefix(peer, "d_")
	if !ok {
		return 0
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// dealVideoConv is where a video of a conversation of two people goes: the
// side may write there now (open, blocked neither way, a private chat's
// first few); the pace is the sending's business.
func (a *App) dealVideoConv(ctx context.Context, tx pgx.Tx, to ChatVideoTo, c *chatVideoConv) error {
	if c.Reply != "" {
		if _, err := strconv.ParseInt(c.Reply, 10, 64); err != nil {
			return ErrValidation("bad reply")
		}
	}
	t, err := loadDealThread(ctx, tx, to.Thread, false)
	if err != nil {
		return err
	}
	if dealVideoFamily(t.Kind) != to.Kind || !t.belongs(to.Deal) {
		return errDealNotFound
	}
	if _, err := a.dealWritable(ctx, tx, to.Deal, t); err != nil {
		return err
	}
	if err := dmMedia(ctx, tx, t, t.sideOf(to.Deal)); err != nil {
		return err // before it is uploaded, not after
	}
	c.Thread, c.Customer, c.User, c.Branch = t.ID, to.Deal.CustomerID, to.Deal.UserID, to.Deal.BranchID
	c.Key = dealVideoKey(t, to.Deal)
	c.Self, c.Peer = customerIM(to.Deal.CustomerID), dealPeer(t.ID)
	if to.Deal.BranchID != 0 {
		c.Self = branchIM(to.Deal.BranchID)
	}
	return nil
}

func dealVideoKey(t *dealThread, p DealParty) string { return "d" + idStr(t.ID) + ":" + t.sideOf(p) }

// sendDealVideo sends the message of a video into a conversation of two
// people, as its side would send it, and answers its id.
func (a *App) sendDealVideo(ctx context.Context, v *video) (string, error) {
	c := v.conv
	p := DealParty{CustomerID: c.Customer, BranchID: c.Branch, UserID: c.User}
	reply, _ := strconv.ParseInt(c.Reply, 10, 64)
	rules, err := a.channelRules(ctx)
	if err != nil {
		return "", err
	}
	data := map[string]any{"token": *v.chatFile, "sec": int(math.Round(v.secs)), "size": v.size, "w": v.w, "h": v.h}
	out := &SentDeal{Tips: []string{}}
	side := ""
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := loadDealThread(ctx, tx, c.Thread, true)
		if err != nil {
			return err
		}
		if !t.belongs(p) {
			return errDealNotFound
		}
		side = t.sideOf(p)
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "video", Data: data, Client: c.ClientID, Reply: reply}, nil, out)
	}); err != nil {
		return "", err
	}
	typingDone(side + "d" + idStr(c.Thread))
	return idStr(out.ID), nil
}

// mayOpenDealMedia: a video of a conversation of two people opens for its
// two sides (at a store, those who may hire, or list homes: whoever has the
// conversation's page, review bea0966 B49-3), and for the platform once a
// message carrying it was reported (§11). The one it was sent to reads it
// while its message is there: recalled or taken down, the link they kept
// opens it no more (B49-11); its sender still does.
func (a *App) mayOpenDealMedia(ctx context.Context, token string, threadID int64, v FileViewer) error {
	var customer, branch, seller int64
	var kind, from string
	var there bool
	err := a.DB.QueryRow(ctx, `SELECT t.kind, t.customer_id, coalesce(t.branch_id, 0), coalesce(t.seller_id, 0), coalesce(m.sender, ''),
			coalesce(m.recalled_at IS NULL AND m.status = 'published', false)
		FROM deal_threads t LEFT JOIN LATERAL (SELECT sender, recalled_at, status FROM deal_messages
			WHERE thread_id = t.id AND kind = 'video' AND data->>'token' = $2 ORDER BY id LIMIT 1) m ON true WHERE t.id=$1`, threadID, token).
		Scan(&kind, &customer, &branch, &seller, &from, &there)
	if isNoRows(err) {
		return errNotTheirFile
	}
	if err != nil {
		return err
	}
	perm := PermHireManage
	if kind == "house" {
		perm = PermHouseWrite
	}
	theirs := func(side string) bool { return there || from == "" || from == side }
	switch {
	case v.CustomerID != 0 && v.CustomerID == customer && theirs("customer"):
		return nil
	case v.CustomerID != 0 && v.CustomerID == seller && theirs("other"):
		return nil
	case branch != 0 && v.staffMay(branch, perm) && theirs("other"):
		return nil
	}
	if v.Platform {
		var reported bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_messages m JOIN content_reports r ON r.target_kind = 'deal' AND r.target_id = m.id
			WHERE m.thread_id = $1 AND m.kind = 'video' AND m.data->>'token' = $2)`, threadID, token).Scan(&reported); err != nil {
			return err
		}
		if reported {
			return nil
		}
	}
	return errNotTheirFile
}

// coverStrangers marks the videos a side was sent before it ever wrote in
// the conversation, when the rules of its kind say so (陌生人先模糊): they
// show once tapped, and those sent after it wrote show at once. Only the
// pages cover them: the side may open the file all the same.
func (a *App) coverStrangers(ctx context.Context, q Querier, threadID int64, side string, list []DealMessage) error {
	if side != "customer" && side != "other" {
		return nil
	}
	some := false
	for _, m := range list {
		some = some || (m.Kind == "video" && !m.Mine && m.Sender != "system")
	}
	if !some {
		return nil
	}
	r, err := readVideoRules(ctx, q)
	if err != nil {
		return err
	}
	var kind string
	var first int64
	if err := q.QueryRow(ctx, `SELECT t.kind, coalesce((SELECT min(m.id) FROM deal_messages m WHERE m.thread_id = t.id AND m.sender = $2), 0)
		FROM deal_threads t WHERE t.id = $1`, threadID, side).Scan(&kind, &first); err != nil {
		return err
	}
	// the one who applied for a job reached out first: the store or the
	// person who posted it is no stranger to them
	if !r.Chat.kind(dealVideoFamily(kind)).Blur || kind == "application" && side == "customer" {
		return nil
	}
	for i := range list {
		m := &list[i]
		if m.Kind == "video" && !m.Mine && m.Sender != "system" && (first == 0 || m.ID < first) {
			m.Blur = true
		}
	}
	return nil
}
