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
// a text the other side wrote in a language the reader does not read gets a
// line in the reader's language under it. It is made the first time someone
// reading that language opens it, in the background, kept on the message so
// that it is paid for once, and the pages are told to fetch the message
// again. A store's chat is counted to the store, support to the platform.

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

// chatTranslate fills in the reader's language on a page of messages, and
// orders the translations that are not there yet.
func (a *App) chatTranslate(ctx context.Context, c *chatConv, lang string, rows []trRow, out []ChatWire) error {
	if !IsLang(lang) || a.translator() == nil {
		return nil
	}
	var want []int64
	for _, r := range rows {
		if !r.other || !r.text || !IsLang(r.lang) || sameReading(r.lang, lang) {
			continue
		}
		tr, asked := r.tr[lang]
		switch {
		case !asked:
			want = append(want, r.id)
		case tr != "" && tr != r.body:
			out[r.at].Tr = tr
		}
	}
	if len(want) == 0 {
		return nil
	}
	table := "chat_messages"
	if c.support {
		table = "support_messages"
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// '' marks "asked for": two readers do not both order it
		rows, err := tx.Query(ctx, `UPDATE `+table+` SET tr = tr || jsonb_build_object($2::text, '')
			WHERE id = ANY($1) AND NOT tr ? $2 RETURNING id`, want, lang)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(ids) == 0 {
			return err
		}
		return enqueue(ctx, tx, "chat_tr", chatTrJob{Support: c.support, IDs: ids, Lang: lang})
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
	cols := `m.id, COALESCE(m.ex->>'lang', ''), m.body, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, t.customer_id, t.branch_id, ''`
	if j.Support {
		cols = `m.id, COALESCE(m.ex->>'lang', ''), m.body, COALESCE(NULLIF(m.client_msg_id, ''), m.im_msg_id), m.sender, 0, 0, t.party`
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
		if err := rows.Scan(&m.id, &lang, &m.body, &m.key, &m.sender, &m.customerID, &m.branchID, &m.party); err != nil {
			rows.Close()
			return err
		}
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
		if err != nil {
			return err
		}
		if len(got) != len(list) {
			return fmt.Errorf("chat: %d translations for %d texts", len(got), len(list))
		}
		for i, m := range list {
			s := strings.TrimSpace(got[i])
			if s == "" {
				s = m.body // nothing to show: the page shows none when it reads the same
			}
			b, _ := json.Marshal(map[string]string{j.Lang: s})
			if _, err := a.DB.Exec(ctx, `UPDATE `+table+` SET tr = tr || $2::jsonb WHERE id=$1`, m.id, string(b)); err != nil {
				return err
			}
			c := &chatConv{support: j.Support, customerID: m.customerID, branchID: m.branchID, party: m.party}
			if j.Support {
				c.self, c.peer = platformIM, m.party
			} else {
				c.self, c.peer = customerIM(m.customerID), branchIM(m.branchID)
			}
			a.tellChange(ctx, c, m.key)
		}
	}
	return nil
}
