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
	// Key names a rider chat: its order's number, the customer knowing no
	// internal ids (docs/ORDER_NO_DESIGN.md §5.2); ID is then 0
	Key string `json:"key,omitempty"`
	// Msg is the message as its page names it: its client id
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
	// sel and from: the columns kind, id, msg, what, text, url, mine, at,
	// and the message's table, row and sealed words, and where they come
	// from; $1 is the customer
	sel, from string
	// one is the condition on the conversation ($2)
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
		// voice and video are this chat's too (chat_media.go); a
		// conversation deleted keeps what came after (review 5b80f72 B19-3,
		// B19-11)
		sel: `'store', t.id, coalesce(m.client_msg_id, ''), m.kind, m.body,
			CASE WHEN m.kind = 'image' THEN '/api/v1/chat-images/' || m.body
				WHEN m.kind IN ('video', 'voice') THEN '/api/v1/chat-media/' || m.body ELSE '' END, m.sender = 'customer', m.sent_at,
			'chat_messages', m.id, m.sealed`,
		from: `chat_messages m JOIN chat_threads t ON t.id = m.thread_id WHERE t.customer_id = $1
			AND m.sent_at > COALESCE(t.customer_hidden_at, '-infinity') AND m.recalled_at IS NULL`,
		one: `t.id = $2`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind IN ('image', 'video')`, card: `m.kind = 'cards'`, voice: `m.kind = 'voice'`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxSupport,
		sel: `'support', 0, coalesce(m.client_msg_id, ''), m.kind, m.body,
			CASE WHEN m.kind = 'image' THEN '/api/v1/chat-images/' || m.body
				WHEN m.kind IN ('video', 'voice') THEN '/api/v1/chat-media/' || m.body ELSE '' END, m.sender = 'customer', m.sent_at,
			'support_messages', m.id, m.sealed`,
		from: `support_messages m JOIN support_threads t ON t.id = m.thread_id WHERE t.party = 'c_' || $1::bigint AND m.recalled_at IS NULL`,
		one:  `$2 = 0`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind IN ('image', 'video')`, card: `m.kind = 'cards'`, voice: `m.kind = 'voice'`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxRider,
		sel: `'rider', t.order_id, m.id::text, m.kind, CASE WHEN m.kind = 'text' THEN m.body ELSE '' END,
			CASE WHEN m.kind IN ('image', 'video', 'voice') AND m.token <> '' THEN '/api/v1/rider-media/' || m.token ELSE '' END, m.sender = 'customer', m.sent_at,
			'rider_messages', m.id, m.sealed`,
		from: `rider_messages m JOIN rider_threads t ON t.order_id = m.order_id WHERE t.customer_id = $1 AND m.recalled_at IS NULL`,
		one:  `t.order_id = $2`, kindCol: "m.kind", textCol: "m.body", photo: `m.kind IN ('image', 'video')`, card: `false`, voice: `m.kind = 'voice'`,
		at: "m.sent_at", order: "m.id"},
	// a deal or an application: the customer is the buyer or the applicant
	// (side customer), or the seller (side other)
	{kind: InboxDeal,
		sel: `CASE WHEN t.kind = 'member' THEN 'dm' WHEN t.kind = 'yp' THEN 'yp' WHEN t.kind = 'ops' THEN 'ops' WHEN t.application_id IS NULL THEN 'deal' WHEN t.customer_id = $1 THEN 'job' ELSE 'hiring' END,
			coalesce(t.application_id, t.id),
			m.id::text, m.kind, m.body,
			CASE WHEN m.kind = 'photo' THEN coalesce(m.data->>'url', '') ELSE '' END,
			m.sender = CASE WHEN t.customer_id = $1 THEN 'customer' ELSE 'other' END, m.sent_at,
			'deal_messages', m.id, m.sealed`,
		from: `deal_messages m JOIN deal_threads t ON t.id = m.thread_id
			WHERE (t.customer_id = $1 OR t.seller_id = $1) AND m.status = 'published' AND m.recalled_at IS NULL
			AND m.for_side IN ('', CASE WHEN t.customer_id = $1 THEN 'customer' ELSE 'other' END)`,
		kindCol: "m.kind", textCol: "m.body", photo: `m.kind = 'photo'`, card: `false`, voice: `false`,
		at: "m.sent_at", order: "m.id"},
	{kind: InboxGroup,
		sel: `'group', m.group_id, m.seq::text, CASE WHEN coalesce(m.image, '') <> '' THEN 'image' ELSE m.kind END,
				CASE WHEN m.kind = 'cards' THEN m.cards::text ELSE m.body END,
			CASE WHEN coalesce(m.image, '') <> '' THEN '/api/v1/group-images/' || m.image
				WHEN m.kind = 'voice' AND m.voice <> '' THEN '/api/v1/chat-media/' || m.voice ELSE '' END, m.customer_id IS NOT DISTINCT FROM $1, m.created_at,
			'chat_group_messages', m.id, m.sealed`,
		// what the group's page shows the member: from a few days before they
		// joined a store's group, from their joining (or 3 days before, as its
		// owner set) a group customers made; none of its grey lines
		from: `chat_group_messages m JOIN chat_group_members g ON g.group_id = m.group_id AND g.customer_id = $1 AND g.left_at IS NULL
			JOIN chat_groups cg ON cg.id = m.group_id
			WHERE m.status = 'published' AND m.gone_at IS NULL AND m.recalled_at IS NULL AND m.kind <> 'sys'
			AND m.created_at >= g.joined_at - make_interval(days => CASE WHEN cg.kind = 'own' THEN cg.new_see_days
				ELSE coalesce((SELECT (rules->>'history_days')::int FROM group_settings), 3) END)
			AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = m.group_id AND h.customer_id = $1 AND h.hidden_id = m.customer_id)`,
		// voice: in the groups customers made (owngroups_voice.go)
		one: `m.group_id = $2`, kindCol: "m.kind", textCol: "m.body", photo: `coalesce(m.image, '') <> ''`, card: `m.kind = 'cards'`, voice: `m.kind = 'voice'`,
		at: "m.created_at", order: "m.id"},
	// the people on Telegram among their chats (telegram_inbox.go)
	{kind: InboxTelegram,
		sel: `'telegram', c.id, m.id::text, m.kind, '',
			CASE WHEN m.kind IN ('image', 'video', 'voice') AND m.file_state = '' AND m.data->>'token' <> '' THEN '` + teleFilePath + `' || (m.data->>'token') ELSE '' END, m.sender = 'me', m.sent_at,
			'telegram_messages', m.id, m.sealed`,
		from: `telegram_messages m JOIN telegram_chats c ON c.id = m.chat_id WHERE c.customer_id = $1 AND ` + teleTaken + ` AND m.recalled_at IS NULL`,
		one:  `c.id = $2`, kindCol: "m.kind", textCol: "''", photo: `m.kind IN ('image', 'video')`, card: `false`, voice: `m.kind = 'voice'`,
		at: "m.sent_at", order: "m.id"},
}

// ConvFound is what a search found. Partial: words were looked for in the
// customer's latest convSearchMax messages only, and there are older ones.
type ConvFound struct {
	Hits    []ConvHit `json:"hits"`
	Partial bool      `json:"partial,omitempty"`
}

// convSearchMax is how many of the customer's latest texts a search opens:
// the words are sealed (chat_seal.go), so they are looked for in memory,
// never kept anywhere for it (docs/SECURITY_DESIGN.md §6.2.3).
const convSearchMax = 5000

// FindInConvs finds the customer's messages: by words, by kind, in all their
// conversations or in one. The newest come first.
func (a *App) FindInConvs(ctx context.Context, customerID int64, f ConvFind) (*ConvFound, error) {
	f.Q = strings.TrimSpace(f.Q)
	if utf8.RuneCountInString(f.Q) > 50 {
		return nil, ErrValidation("search for fewer words")
	}
	if !convFindTypes[f.Type] {
		return nil, ErrValidation("unknown kind of message")
	}
	if f.Q == "" && f.Type == "" {
		return &ConvFound{Hits: []ConvHit{}}, nil
	}
	if f.Limit <= 0 || f.Limit > 300 {
		f.Limit = 60
	}
	before := f.Before
	if before.IsZero() {
		before = time.Now().Add(time.Hour)
	}
	// words are looked for in the texts the database gives, opened here
	words := f.Q != "" && (f.Type == "" || f.Type == "link")
	take := f.Limit
	if words {
		take = convSearchMax
	}
	args := []any{customerID, f.ID, before, take}
	var parts []string
	for _, s := range convSources {
		if f.Kind != "" && f.Kind != s.kind && !(s.kind == InboxDeal && (f.Kind == InboxJob || f.Kind == InboxHiring || f.Kind == InboxDM || f.Kind == InboxYp || f.Kind == InboxOps)) {
			continue
		}
		cond := []string{s.at + " < $3"}
		switch f.Type {
		case "photo":
			cond = append(cond, s.photo)
		case "card":
			cond = append(cond, s.card)
		case "voice":
			cond = append(cond, s.voice)
		case "link":
			// has_link is set as a text is written; a text from before it
			// still has its words in body
			cond = append(cond, s.kindCol+" = 'text'", "(m.has_link OR "+s.textCol+` ~* 'https?://')`)
		}
		if words {
			cond = append(cond, s.kindCol+" = 'text'")
		}
		if f.Kind != "" {
			switch {
			case f.Kind == InboxDeal:
				cond = append(cond, "t.id = $2 AND t.kind IN ('listing', 'house')")
			case f.Kind == InboxDM:
				cond = append(cond, "t.id = $2 AND t.kind = 'member'")
			case f.Kind == InboxYp:
				cond = append(cond, "t.id = $2 AND t.kind = 'yp'")
			case f.Kind == InboxOps:
				cond = append(cond, "t.id = $2 AND t.kind = 'ops'")
			case f.Kind == InboxJob:
				cond = append(cond, "t.application_id = $2 AND t.customer_id = $1")
			case f.Kind == InboxHiring:
				cond = append(cond, "t.application_id = $2 AND t.seller_id = $1")
			default:
				cond = append(cond, s.one)
			}
		}
		parts = append(parts, fmt.Sprintf("(SELECT %s FROM %s AND %s ORDER BY %s DESC LIMIT $4)",
			s.sel, s.from, strings.Join(cond, " AND "), s.order))
	}
	if len(parts) == 0 {
		return nil, ErrValidation("this conversation cannot be searched")
	}
	// p names every parameter's type, used or not
	rows, err := a.DB.Query(ctx, `WITH p AS (SELECT $1::bigint, $2::bigint, $3::timestamptz, $4::int)
		SELECT * FROM (`+strings.Join(parts, " UNION ALL ")+`) x ORDER BY 8 DESC LIMIT $4`, args...)
	if err != nil {
		return nil, err
	}
	type found struct {
		ConvHit
		table  string
		row    int64
		sealed []byte
	}
	var all []found
	for rows.Next() {
		var h found
		if err := rows.Scan(&h.Kind, &h.ID, &h.Msg, &h.What, &h.Text, &h.URL, &h.Mine, &h.At,
			&h.table, &h.row, &h.sealed); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := &ConvFound{Hits: []ConvHit{}, Partial: words && len(all) >= take}
	q := strings.ToLower(f.Q)
	for _, h := range all {
		if len(out.Hits) >= f.Limit {
			break
		}
		switch h.What {
		case "text":
			h.Text = a.words(ctx, h.table, h.row, h.Text, h.sealed)
		case "cards":
		default:
			h.Text = ""
		}
		if words && !strings.Contains(strings.ToLower(h.Text), q) {
			continue
		}
		if words && f.Type == "link" && !hasLink(h.Text) {
			continue
		}
		out.Hits = append(out.Hits, h.ConvHit)
	}
	if err := riderKeys(ctx, a.DB, out.Hits); err != nil {
		return nil, err
	}
	return out, nil
}

// riderKeys names the rider chats among hits by their orders' numbers.
func riderKeys(ctx context.Context, q Querier, hits []ConvHit) error {
	var ids []int64
	for _, h := range hits {
		if h.Kind == InboxRider {
			ids = append(ids, h.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	nos, err := orderNos(ctx, q, ids)
	if err != nil {
		return err
	}
	for i := range hits {
		if hits[i].Kind == InboxRider {
			hits[i].Key, hits[i].ID = nos[hits[i].ID], 0
		}
	}
	return nil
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
		found, err := a.FindInConvs(ctx, customerID, ConvFind{Type: ty, Kind: kind, ID: id, Limit: 300})
		if err != nil {
			return nil, nil, err
		}
		hits := found.Hits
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
