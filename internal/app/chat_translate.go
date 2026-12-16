package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Translation in a store's chat and the platform's support
// (docs/IM_UX_DESIGN.md §6.13), the rider chat's way (rider_chat_more.go):
// as in WeChat, nothing is translated by itself. The reader long-presses a
// text the other side wrote and picks "translate": it is made in the
// background, kept on the message so that it is paid for once, and the pages
// are told to fetch the message again; from then on the line in the reader's
// language is under it whenever that side reads it. A store's chat is counted
// to the store, support to the platform.

// trRow is what a page's read needs to know of a message to translate it.
type trRow struct {
	at          int // its place in the page
	id          int64
	lang, body  string
	tr          map[string]string
	other, text bool // the other side wrote it; a text, not recalled
}

type chatTrJob struct {
	Support bool    `json:"support"`
	IDs     []int64 `json:"ids"`
	Lang    string  `json:"lang"`
}

// chatTranslate fills in the translations into the reader's language that
// were asked for (ChatTranslate); it orders none.
func (a *App) chatTranslate(lang string, rows []trRow, out []ChatWire) {
	if !IsLang(lang) {
		return
	}
	for _, r := range rows {
		if !r.other || !r.text || sameReading(r.lang, lang) {
			continue
		}
		if tr := r.tr[lang]; tr != "" && tr != r.body {
			out[r.at].Tr = tr
		}
	}
}

// ChatTrState is where one message's translation stands: Tr is there, it is
// being made (Pending), or there is none to make (both empty: written in the
// reader's language, or in one not known).
type ChatTrState struct {
	Tr      string `json:"tr,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

// ChatTranslate is "translate" on a text the other side of self's
// conversation wrote: into lang, made in the background when it is not there
// yet; the pages hear when it is.
func (a *App) ChatTranslate(ctx context.Context, self, peer, id, lang string) (ChatTrState, error) {
	var st ChatTrState
	if !IsLang(lang) {
		return st, ErrValidation("which language to translate into")
	}
	c, err := convOf(self, peer)
	if err != nil {
		return st, err
	}
	m, err := a.convMsg(ctx, a.DB, c, id, false, false)
	if err != nil {
		return st, err
	}
	table := "chat_messages"
	if c.support {
		table = "support_messages"
	}
	var kind, from, body, tr string
	var sealed []byte
	var asked bool
	if err := a.DB.QueryRow(ctx, `SELECT kind, COALESCE(ex->>'lang', ''), body, COALESCE(tr->>$2, ''), tr ? $2, sealed FROM `+table+` WHERE id=$1`,
		m.id, lang).Scan(&kind, &from, &body, &tr, &asked, &sealed); err != nil {
		return st, err
	}
	body, tr = a.words(ctx, table, m.id, body, sealed), a.openTr(ctx, table, m.id, lang, tr)
	switch {
	case c.account(m.sender) == self || m.bot || m.recalled || kind != "text":
		return st, ErrNotFound
	case !IsLang(from) || sameReading(from, lang) || tr == body:
		return st, nil
	case tr != "":
		st.Tr = tr
		return st, nil
	case a.translator() == nil:
		return st, errNoTranslator
	}
	st.Pending = true
	if asked {
		return st, nil // being made
	}
	return st, a.inTx(ctx, func(tx pgx.Tx) error {
		// '' marks "asked for": two readers do not both order it
		tag, err := tx.Exec(ctx, `UPDATE `+table+` SET tr = tr || jsonb_build_object($2::text, '') WHERE id=$1 AND NOT tr ? $2`, m.id, lang)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return enqueue(ctx, tx, "chat_tr", chatTrJob{Support: c.support, IDs: []int64{m.id}, Lang: lang})
	})
}

// runChatTr makes the translations of some messages into one language and
// tells both sides' pages.
func (a *App) runChatTr(ctx context.Context, j chatTrJob) error {
	table, threads := "chat_messages", "chat_threads"
	if j.Support {
		table, threads = "support_messages", "support_threads"
	}
	if len(j.IDs) == 0 || !IsLang(j.Lang) {
		return nil
	}
	tr := a.translator()
	if tr == nil {
		// none (any more): forget it was asked, a later read asks again
		_, err := a.DB.Exec(ctx, `UPDATE `+table+` SET tr = tr - $2::text WHERE id = ANY($1) AND tr->>$2 = ''`, j.IDs, j.Lang)
		return err
	}
	cols := `m.id, COALESCE(m.ex->>'lang', ''), m.body, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, t.customer_id, t.branch_id, '', m.sealed`
	if j.Support {
		cols = `m.id, COALESCE(m.ex->>'lang', ''), m.body, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, 0, 0, t.party, m.sealed`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+cols+` FROM `+table+` m JOIN `+threads+` t ON t.id=m.thread_id
		WHERE m.id = ANY($1) AND m.kind='text' AND m.recalled_at IS NULL AND COALESCE(m.tr->>$2, '') = ''`, j.IDs, j.Lang)
	if err != nil {
		return err
	}
	type msg struct {
		id                   int64
		body, key, sender    string
		customerID, branchID int64
		party                string
	}
	byLang := map[string][]msg{}
	for rows.Next() {
		var m msg
		var lang string
		var sealed []byte
		if err := rows.Scan(&m.id, &lang, &m.body, &m.key, &m.sender, &m.customerID, &m.branchID, &m.party, &sealed); err != nil {
			rows.Close()
			return err
		}
		m.body = a.words(ctx, table, m.id, m.body, sealed)
		byLang[lang] = append(byLang[lang], m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for from, list := range byLang {
		if !IsLang(from) {
			continue
		}
		// a store's chat is the store's use, support the platform's (Q13)
		use := AIUse{Feature: "chat_translate", ActorKind: "system", Detail: from + "→" + j.Lang + " · " + fmt.Sprint(len(list))}
		if j.Support {
			use.Feature = "support_translate"
		} else {
			use.BranchID = list[0].branchID
		}
		texts := make([]string, len(list))
		for i, m := range list {
			texts[i] = m.body
		}
		got, err := tr.Translate(withAIUse(ctx, use), from, j.Lang, texts)
		if err == nil && len(got) != len(list) {
			err = fmt.Errorf("chat: %d translations for %d texts", len(got), len(list))
		}
		if err != nil {
			if lastJobTry(ctx) {
				// tried for the last time: forget it was asked, and tell the
				// pages, so "翻译" can be tapped again instead of "翻译中" for
				// good (review 58fcf7d M25)
				ids := make([]int64, len(list))
				for i, m := range list {
					ids[i] = m.id
				}
				if _, uerr := a.DB.Exec(ctx, `UPDATE `+table+` SET tr = tr - $2::text WHERE id = ANY($1) AND tr->>$2 = ''`, ids, j.Lang); uerr != nil {
					return uerr
				}
				for _, m := range list {
					a.tellChange(ctx, chatConvOf(j.Support, m.customerID, m.branchID, m.party), m.key)
				}
			}
			return err
		}
		for i, m := range list {
			s := strings.TrimSpace(got[i])
			if s == "" {
				s = m.body // nothing to show: the page shows none when it reads the same
			}
			// sealed like the words it translates (chat_seal.go)
			kept, err := a.sealTr(ctx, table, m.id, j.Lang, s)
			if err != nil {
				return err
			}
			b, _ := json.Marshal(map[string]string{j.Lang: kept})
			if _, err := a.DB.Exec(ctx, `UPDATE `+table+` SET tr = tr || $2::jsonb WHERE id=$1`, m.id, string(b)); err != nil {
				return err
			}
			a.tellChange(ctx, chatConvOf(j.Support, m.customerID, m.branchID, m.party), m.key)
		}
	}
	return nil
}

// chatConvOf is a conversation, as a job that has only its numbers tells its pages.
func chatConvOf(support bool, customerID, branchID int64, party string) *chatConv {
	c := &chatConv{support: support, customerID: customerID, branchID: branchID, party: party}
	if support {
		c.self, c.peer = platformIM, party
	} else {
		c.self, c.peer = customerIM(customerID), branchIM(branchID)
	}
	return c
}
