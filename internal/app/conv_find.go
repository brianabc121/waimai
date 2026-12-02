package app

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Searching the customer's conversations, and what a conversation's page of
// "媒体、链接和卡片" lists (docs/IM_UX_DESIGN.md §6.16, §6.17, mockups 06
// and 07). Only our own copy of the messages is searched, and only what the
// customer can see in their conversations: their store chats, their
// support, the rider chats of their orders, both sides of their deals and
// applications, and the groups they are in. Nothing is stored for it.

// ConvHit is one message found, named as the conversation's page knows it.
type ConvHit struct {
	Kind string `json:"kind"` // store, support, rider, deal, job, group (the inbox's kinds)
	ID   int64  `json:"id"`   // the conversation, as the inbox names it
	// Msg is the message as its page names it: the chat server's message id
	// (store, support), the message's id (rider, deal, job), its number in
	// the group (group).
	Msg  string    `json:"msg"`
	What string    `json:"what"`           // text, image, video, voice, cards, …
	Text string    `json:"text,omitempty"` // the words; a card message's cards, as JSON
	URL  string    `json:"url,omitempty"`  // a picture, a video, a recording
	Mine bool      `json:"mine"`
	At   time.Time `json:"at"`
}

// ConvFind says what to look for. Type narrows to a kind of message:
// photo (pictures and videos), link, card, voice. Kind and ID narrow to one
// conversation; Before pages back.
type ConvFind struct {
	Q      string
	Type   string
	Kind   string
	ID     int64
	Before time.Time
	Limit  int
}

var convFindTypes = map[string]bool{"": true, "photo": true, "link": true, "card": true, "voice": true}

// a source is where one kind of conversation keeps its messages
type convSource struct {
	kind string
	// sel and from: the columns kind, id, msg, what, text, url, mine, at and
	// where they come from; $1 is the customer
	sel, from string
	// one is the condition on the conversation ($3)
	one string
	// the message's kind and text columns, and the kinds that are pictures,
	// cards, voice
	kindCol, textCol   string
	photo, card, voice string
	at                 string
	order              string
}

var convSources = []convSource{
	{kind: InboxStore,
		sel: `'store', t.id, coalesce(m.client_msg_id, ''), m.kind, m.body,
			CASE WHEN m.kind = 'image' THEN '/api/v1/chat-images/' || m.body ELSE '' END, m.sender = 'customer', m.sent_at`,
		from: `chat_messages m JOIN chat_threads t ON t.id = m.thread_id WHERE t.customer_id = $1 AND t.customer_hidden_at IS NULL AND m.recalled_at IS NULL`,
		one:  `t.id = $3`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind = 'image'`, card: `m.kind = 'cards'`, voice: `false`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxSupport,
		sel: `'support', 0, coalesce(m.client_msg_id, ''), m.kind, m.body,
			CASE WHEN m.kind = 'image' THEN '/api/v1/chat-images/' || m.body ELSE '' END, m.sender = 'customer', m.sent_at`,
		from: `support_messages m JOIN support_threads t ON t.id = m.thread_id WHERE t.party = 'c_' || $1::bigint AND m.recalled_at IS NULL`,
		one:  `$3 = 0`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind = 'image'`, card: `m.kind = 'cards'`, voice: `false`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxRider,
		sel: `'rider', t.order_id, m.id::text, m.kind, CASE WHEN m.kind = 'text' THEN m.body ELSE '' END,
			CASE WHEN m.kind IN ('image', 'video', 'voice') AND m.token <> '' THEN '/api/v1/rider-media/' || m.token ELSE '' END, m.sender = 'customer', m.sent_at`,
		from: `rider_messages m JOIN rider_threads t ON t.order_id = m.order_id WHERE t.customer_id = $1 AND m.recalled_at IS NULL`,
		one:  `t.order_id = $3`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind IN ('image', 'video')`, card: `false`, voice: `m.kind = 'voice'`,
		at: "m.sent_at", order: "m.id"},
	// a deal or an application: the customer is the buyer or the applicant
	// (side customer), or the seller (side other)
	{kind: InboxDeal,
		sel: `CASE WHEN t.application_id IS NULL THEN 'deal' WHEN t.customer_id = $1 THEN 'job' ELSE 'hiring' END, coalesce(t.application_id, t.id),
			m.id::text, m.kind, m.body,
			CASE WHEN m.kind = 'photo' THEN coalesce(m.data->>'url', '') ELSE '' END,
			m.sender = CASE WHEN t.customer_id = $1 THEN 'customer' ELSE 'other' END, m.sent_at`,
		from: `deal_messages m JOIN deal_threads t ON t.id = m.thread_id
			WHERE (t.customer_id = $1 OR t.seller_id = $1) AND m.status = 'published' AND m.recalled_at IS NULL
			AND m.for_side IN ('', CASE WHEN t.customer_id = $1 THEN 'customer' ELSE 'other' END)`,
		kindCol: "m.kind", textCol: "m.body", photo: `m.kind = 'photo'`, card: `false`, voice: `false`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxGroup,
		sel: `'group', m.group_id, m.seq::text, CASE WHEN coalesce(m.image, '') <> '' THEN 'image' ELSE m.kind END,
				CASE WHEN m.kind = 'cards' THEN m.cards::text ELSE m.body END,
			CASE WHEN coalesce(m.image, '') <> '' THEN '/api/v1/group-images/' || m.image ELSE '' END, m.customer_id IS NOT DISTINCT FROM $1, m.created_at`,
		from: `chat_group_messages m JOIN chat_group_members g ON g.group_id = m.group_id AND g.customer_id = $1 AND g.left_at IS NULL
			WHERE m.status = 'published' AND m.gone_at IS NULL AND m.recalled_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = m.group_id AND h.customer_id = $1 AND h.hidden_id = m.customer_id)`,
		one: `m.group_id = $3`, kindCol: "m.kind", textCol: "m.body", photo: `coalesce(m.image, '') <> ''`, card: `m.kind = 'cards'`, voice: `false`,
		at: "m.created_at", order: "m.id"},
}

// FindInConvs finds the customer's messages: by words, by kind, in all their
// conversations or in one. The newest come first.
func (a *App) FindInConvs(ctx context.Context, customerID int64, f ConvFind) ([]ConvHit, error) {
	f.Q = strings.TrimSpace(f.Q)
	if utf8.RuneCountInString(f.Q) > 50 {
		return nil, ErrValidation("search for fewer words")
	}
	if !convFindTypes[f.Type] {
		return nil, ErrValidation("unknown kind of message")
	}
	if f.Q == "" && f.Type == "" {
		return []ConvHit{}, nil
	}
	if f.Limit <= 0 || f.Limit > 300 {
		f.Limit = 60
	}
	before := f.Before
	if before.IsZero() {
		before = time.Now().Add(time.Hour)
	}
	args := []any{customerID, f.Q, f.ID, before, f.Limit}
	var parts []string
	for _, s := range convSources {
		if f.Kind != "" && f.Kind != s.kind && !(s.kind == InboxDeal && (f.Kind == InboxJob || f.Kind == InboxHiring)) {
			continue
		}
		cond := []string{s.at + " < $4"}
		switch f.Type {
		case "photo":
			cond = append(cond, s.photo)
		case "card":
			cond = append(cond, s.card)
		case "voice":
			cond = append(cond, s.voice)
		case "link":
			cond = append(cond, s.kindCol+" = 'text'", s.textCol+` ~* 'https?://'`)
		}
		if f.Q != "" && (f.Type == "" || f.Type == "link") {
			cond = append(cond, s.kindCol+" = 'text'", "position(lower($2) in lower("+s.textCol+")) > 0")
		}
		if f.Kind != "" {
			switch {
			case f.Kind == InboxDeal:
				cond = append(cond, "t.id = $3 AND t.application_id IS NULL")
			case f.Kind == InboxJob:
				cond = append(cond, "t.application_id = $3 AND t.customer_id = $1")
			case f.Kind == InboxHiring:
				cond = append(cond, "t.application_id = $3 AND t.seller_id = $1")
			default:
				cond = append(cond, s.one)
			}
		}
		parts = append(parts, fmt.Sprintf("(SELECT %s FROM %s AND %s ORDER BY %s DESC LIMIT $5)",
			s.sel, s.from, strings.Join(cond, " AND "), s.order))
	}
	if len(parts) == 0 {
		return nil, ErrValidation("this conversation cannot be searched")
	}
	// p names every parameter's type, used or not
	rows, err := a.DB.Query(ctx, `WITH p AS (SELECT $1::bigint, $2::text, $3::bigint, $4::timestamptz, $5::int)
		SELECT * FROM (`+strings.Join(parts, " UNION ALL ")+`) x ORDER BY 8 DESC LIMIT $5`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConvHit{}
	for rows.Next() {
		var h ConvHit
		if err := rows.Scan(&h.Kind, &h.ID, &h.Msg, &h.What, &h.Text, &h.URL, &h.Mine, &h.At); err != nil {
			return nil, err
		}
		if h.What != "text" && h.What != "cards" {
			h.Text = ""
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ConvMediaCount is what a conversation's information page counts.
type ConvMediaCount struct {
	Photos int `json:"photos"`
	Links  int `json:"links"`
	Cards  int `json:"cards"`
}

// CountInConv counts a conversation's pictures and videos, links and cards,
// and gives its latest pictures for the row on the information page.
func (a *App) CountInConv(ctx context.Context, customerID int64, kind string, id int64) (*ConvMediaCount, []ConvHit, error) {
	out := &ConvMediaCount{}
	var latest []ConvHit
	for _, ty := range []string{"photo", "link", "card"} {
		hits, err := a.FindInConvs(ctx, customerID, ConvFind{Type: ty, Kind: kind, ID: id, Limit: 300})
		if err != nil {
			return nil, nil, err
		}
		switch ty {
		case "photo":
			out.Photos = len(hits)
			latest = hits[:min(len(hits), 8)]
		case "link":
			out.Links = len(hits)
		case "card":
			out.Cards = len(hits)
		}
	}
	return out, latest, nil
}
