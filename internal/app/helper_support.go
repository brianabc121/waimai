package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// 问人工客服 (docs/HELPER_DESIGN.md ZS31, 第三批下): from the helper's panel
// a customer goes to the platform's support and a store's staff to 平台消息,
// with what they asked and what the helper gave. The person's account sends
// the platform a card of the question, "来自功能助手", which reads its row of
// helper_asks as it is now: the words (veiled, gone after 30 days), the page,
// the cards it gave, 👍👎. Then the person writes their own words under it.

// HelperSupportIn is the question taken to a person: one asked already, or
// what is in the box when it was not asked yet (then kept only, never asked).
type HelperSupportIn struct {
	AskID int64 `json:"ask_id"`
	HelperAskIn
}

// HelperSupportOut says where the conversation is.
type HelperSupportOut struct {
	AskID int64  `json:"ask_id,omitempty"`
	To    string `json:"to"`
}

var errHelperSupportLogin = Err(http.StatusUnauthorized, "LOGIN_REQUIRED", "log in to write to the platform")

// HelperSupport sends the question's card to the platform from the person's
// side of the conversation: the customer (c_<id>), or the store's desk
// (s_<id>) as the member of staff, who may write there (pSupport, checked by
// the caller). The card goes once: sent again it is the same message.
func (a *App) HelperSupport(ctx context.Context, w HelperAsker, in HelperSupportIn) (*HelperSupportOut, error) {
	var self, to string
	var staff *ChatStaff
	switch {
	case w.Kind == "customer" && w.ID > 0:
		self, to = CustomerParty(w.ID), "/me/support/chat"
	case w.Kind == "staff" && w.BranchID > 0:
		self, to, staff = StoreParty(w.BranchID), "/merchant/support", &ChatStaff{ID: w.ID, Name: w.Name}
	case w.Kind == "":
		return nil, errHelperSupportLogin
	default:
		return nil, ErrValidation("only a customer or a store writes to the platform's support")
	}
	id := in.AskID
	if id == 0 {
		if strings.TrimSpace(in.Q) == "" {
			return &HelperSupportOut{To: to}, nil // nothing asked: only the conversation
		}
		ask := in.HelperAskIn
		ask.Sure, ask.human, ask.Follows = false, true, 0
		got, err := a.HelperAsk(ctx, w, ask)
		if err != nil {
			return nil, err
		}
		id = got.AskID
	}
	// asked before they signed in, in this browser: theirs from now on, or
	// the card could not go (review bea0966 B57a-8)
	if w.Kind == "customer" {
		if d := (HelperAsker{Device: w.Device}).device(); d != "" {
			if _, err := a.DB.Exec(ctx, `UPDATE helper_asks SET account_kind='customer', account_id=$2, device='' WHERE id=$1 AND account_kind IS NULL
				AND side='customer' AND device=$3 AND created_at > now() - interval '1 day'`, id, w.ID, d); err != nil {
				return nil, err
			}
		}
	}
	// the person's own question of the last day, of this store when staff ask
	var mine bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM helper_asks WHERE id=$1 AND created_at > now() - interval '1 day'
		AND `+helperMine+` AND ($5::bigint = 0 OR branch_id = $5))`, id, w.Kind, w.ID, w.device(), map[bool]int64{true: w.BranchID}[w.Kind == "staff"]).Scan(&mine)
	if err != nil {
		return nil, err
	}
	if !mine {
		return nil, ErrNotFound
	}
	data, _ := json.Marshal(chatCard{T: "cards", C: []CardRef{{K: "helper", ID: id}}})
	if _, err := a.ChatSend(ctx, self, PlatformParty, staff, ChatSendIn{Data: string(data), ClientID: "helper-" + strconv.FormatInt(id, 10)}); err != nil {
		return nil, err
	}
	if err := a.HelperAskResult(ctx, w, id, HelperAskResultIn{Result: "support"}); err != nil {
		return nil, err
	}
	return &HelperSupportOut{AskID: id, To: to}, nil
}

// helperCardSendable: a question's card goes only into the platform's
// support, and only the person's own (a customer's, or one asked at this store).
func helperCardSendable(ctx context.Context, q Querier, s cardScope, id int64) (bool, error) {
	if !s.Support {
		return false, nil
	}
	var ok bool
	var err error
	switch {
	case s.Sender == "customer" && s.CustomerID > 0:
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM helper_asks WHERE id=$1 AND account_kind='customer' AND account_id=$2)`, id, s.CustomerID).Scan(&ok)
	case s.Sender == "store" && s.BranchID > 0:
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM helper_asks WHERE id=$1 AND account_kind='staff' AND branch_id=$2)`, id, s.BranchID).Scan(&ok)
	}
	return ok, err
}

// viewHelperCards shows the card of a question: to the platform, and to the
// customer or the store who asked it. Name is the question (veiled), Where
// the page it was asked on, Text the cards the helper gave, Vote 👍👎, Status
// what came of it; ended once its words are gone (30 days).
func (a *App) viewHelperCards(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	for _, c := range cs {
		var side, page, text, kind, result, feedback, note, askLang string
		var entries []string
		var who *string
		var account, branch *int64
		var at time.Time
		err := a.DB.QueryRow(ctx, `SELECT side, page, text_veiled, kind, entries, result, feedback, feedback_note, lang,
				account_kind, account_id, branch_id, created_at FROM helper_asks WHERE id=$1`, c.ID).
			Scan(&side, &page, &text, &kind, &entries, &result, &feedback, &note, &askLang, &who, &account, &branch, &at)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		if who == nil && text == "" && (v.Kind == "customer" || v.Kind == "store") {
			// after 30 days whose it was is gone with its words: in their own
			// conversation the card says it ended, and no more (review
			// bea0966 B57a-4: it said it was no card of theirs)
			c.State, c.CreatedAt = "ended", &at
			continue
		}
		switch v.Kind {
		case "platform":
		case "customer":
			if who == nil || *who != "customer" || account == nil || *account != v.CustomerID {
				c.unseen()
				continue
			}
		case "store":
			if who == nil || *who != "staff" || branch == nil || *branch != v.BranchID {
				c.unseen()
				continue
			}
		default:
			c.unseen()
			continue
		}
		c.State, c.CreatedAt = "ok", &at
		if text == "" {
			c.State = "ended"
		}
		c.Name, c.Note, c.Vote, c.Status, c.Answer = text, note, feedback, result, kind
		c.Where = help.PageOf(side, page, lang)
		if c.Where == "" {
			c.Where = page
		}
		var titles []string
		for _, id := range entries {
			if e := a.helperEntry(ctx, side, id); e != nil {
				titles = append(titles, help.TitleOf(e, lang))
			}
		}
		c.Text = strings.Join(titles, " · ")
		if v.Kind == "platform" {
			if c.Helper, err = a.helperCardBit(ctx, c.ID, lang); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- the usage page (§8 of docs/AI_RELAY_DESIGN.md) ----

// HelperAskTrace is a question of the helper as the usage page shows the
// call that answered it: veiled, its words gone after 30 days.
type HelperAskTrace struct {
	ID        int64            `json:"id"`
	Side      string           `json:"side"`
	Page      string           `json:"page"`
	PageTitle string           `json:"page_title"`
	Lang      string           `json:"lang"`
	Text      string           `json:"text"`
	Via       string           `json:"via"`
	Why       string           `json:"why"`
	Kind      string           `json:"kind"`
	Say       string           `json:"say"`
	Entries   []HelperEntryRef `json:"entries"`
	Result    string           `json:"result"`
	Feedback  string           `json:"feedback"`
	Note      string           `json:"note"`
	Follows   *int64           `json:"follows,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
}

// HelperEntryRef is an entry of the catalog by its id and title.
type HelperEntryRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// helperAskTrace reads a question for the usage page, its titles in lang.
func (a *App) helperAskTrace(ctx context.Context, id int64, lang string) (*HelperAskTrace, error) {
	t := &HelperAskTrace{ID: id, Entries: []HelperEntryRef{}}
	var entries []string
	err := a.DB.QueryRow(ctx, `SELECT side, page, lang, text_veiled, via, local_why, kind, say, entries, result, feedback, feedback_note, follows, created_at
		FROM helper_asks WHERE id=$1`, id).Scan(&t.Side, &t.Page, &t.Lang, &t.Text, &t.Via, &t.Why, &t.Kind, &t.Say, &entries,
		&t.Result, &t.Feedback, &t.Note, &t.Follows, &t.CreatedAt)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.PageTitle = help.PageOf(t.Side, t.Page, lang)
	for _, e := range entries {
		r := HelperEntryRef{ID: e, Title: e}
		if en := a.helperEntry(ctx, t.Side, e); en != nil {
			r.Title = help.TitleOf(en, lang)
		}
		t.Entries = append(t.Entries, r)
	}
	// {1} {2} as the person read them
	t.Say = helperMarkRe.ReplaceAllStringFunc(t.Say, func(m string) string {
		n, _ := strconv.Atoi(m[1 : len(m)-1])
		if n >= 1 && n <= len(t.Entries) {
			return "「" + t.Entries[n-1].Title + "」"
		}
		return m
	})
	return t, nil
}
