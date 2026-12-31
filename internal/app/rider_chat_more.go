package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Rider chat, second part (docs/RIDER_CHAT_DESIGN.md): what was typed in
// another language is translated when the reader asks (long-press,
// "translate", as in WeChat: docs/IM_UX_DESIGN.md §6.13), either side can block the
// other on an order or report the conversation, and old files and messages
// are thrown away.

// ---- translation ----

// sameReading reports whether someone who reads `to` needs no translation of
// a text written in `from`: the same language, or the two Chinese scripts.
func sameReading(from, to string) bool {
	base := func(l string) string { return strings.SplitN(l, "-", 2)[0] }
	return from == to || base(from) == base(to)
}

type riderChatTrJob struct {
	OrderID int64   `json:"order_id"`
	IDs     []int64 `json:"ids"`
	Lang    string  `json:"lang"`
}

// riderChatTranslate fills in the translations into the reader's language
// that were asked for (RiderChatTranslate), on the messages of a view and,
// for a page that has older ones, on those: they may have been made since.
// It orders none.
func (a *App) riderChatTranslate(ctx context.Context, t *riderThread, v RiderChatViewer, out *RiderChatView, after int64, until any) error {
	if !IsLang(v.Lang) {
		return nil
	}
	side := v.side()
	for _, ms := range [][]RiderMessage{out.Messages, out.Changed} {
		for i := range ms {
			m := &ms[i]
			if m.Kind != "text" || m.Sender == side || m.Recalled {
				continue
			}
			if tr := a.openTr(ctx, "rider_messages", m.ID, v.Lang, m.tr[v.Lang]); tr != "" && tr != m.Body {
				m.Tr = tr
			}
		}
	}
	if after <= 0 {
		return nil
	}
	// both are sealed (chat_seal.go): one that reads as the words is none
	rows, err := a.DB.Query(ctx, `SELECT id, tr->>$2, body, sealed FROM rider_messages WHERE order_id=$1 AND kind='text' AND id <= $3 AND recalled_at IS NULL
		AND sent_at <= $4 AND sender <> $5 AND COALESCE(tr->>$2, '') <> '' ORDER BY id DESC LIMIT 100`, t.OrderID, v.Lang, after, until, side)
	if err != nil {
		return err
	}
	defer rows.Close()
	out.Translations = map[int64]string{}
	for rows.Next() {
		var id int64
		var s, body string
		var sealed []byte
		if err := rows.Scan(&id, &s, &body, &sealed); err != nil {
			return err
		}
		if s = a.openTr(ctx, "rider_messages", id, v.Lang, s); s != "" && s != a.words(ctx, "rider_messages", id, body, sealed) {
			out.Translations[id] = s
		}
	}
	return rows.Err()
}

// RiderChatTranslate is "translate" on a text the other side of an order's
// conversation wrote: into the reader's language, made in the background when
// it is not there yet; the pages hear when it is.
func (a *App) RiderChatTranslate(ctx context.Context, v RiderChatViewer, orderID, msgID int64) (ChatTrState, error) {
	var st ChatTrState
	side := v.side()
	if side == "staff" || !IsLang(v.Lang) {
		return st, ErrNotFound
	}
	t, err := riderThreadFor(ctx, a.DB, v, orderID, false)
	if err != nil {
		return st, err
	}
	until := time.Now().Add(time.Hour)
	if t.former && t.leftAt != nil {
		until = *t.leftAt
	}
	var sender, kind, from, body, tr string
	var asked, recalled bool
	var sealed []byte
	err = a.DB.QueryRow(ctx, `SELECT sender, kind, lang, body, COALESCE(tr->>$3, ''), tr ? $3, recalled_at IS NOT NULL, sealed FROM rider_messages
		WHERE id=$1 AND order_id=$2 AND sent_at <= $4`, msgID, orderID, v.Lang, until).Scan(&sender, &kind, &from, &body, &tr, &asked, &recalled, &sealed)
	if isNoRows(err) {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	body, tr = a.words(ctx, "rider_messages", msgID, body, sealed), a.openTr(ctx, "rider_messages", msgID, v.Lang, tr)
	switch {
	case sender == side || kind != "text" || recalled:
		return st, ErrNotFound
	case !IsLang(from) || sameReading(from, v.Lang) || tr == body:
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
		// the empty text marks "asked for": two readers do not both order it
		tag, err := tx.Exec(ctx, `UPDATE rider_messages SET tr = tr || jsonb_build_object($2::text, '') WHERE id=$1 AND NOT tr ? $2`, msgID, v.Lang)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return enqueue(ctx, tx, "rider_chat_tr", riderChatTrJob{OrderID: orderID, IDs: []int64{msgID}, Lang: v.Lang})
	})
}

// runRiderChatTr translates messages into one language and tells the pages.
func (a *App) runRiderChatTr(ctx context.Context, j riderChatTrJob) error {
	tr := a.translator()
	if len(j.IDs) == 0 {
		return nil
	}
	if tr == nil {
		// this process has no translator (yet): forget that it was asked, so that a later read asks again
		_, err := a.DB.Exec(ctx, `UPDATE rider_messages SET tr = tr - $2::text WHERE id = ANY($1) AND tr->>$2 = ''`, j.IDs, j.Lang)
		return err
	}
	// a message taken back is not translated (review 5b80f72 B19-4)
	rows, err := a.DB.Query(ctx, `SELECT id, lang, body, sealed FROM rider_messages WHERE id = ANY($1) AND order_id=$2 AND kind='text'
		AND recalled_at IS NULL AND COALESCE(tr->>$3, '') = ''`, j.IDs, j.OrderID, j.Lang)
	if err != nil {
		return err
	}
	type msg struct {
		id   int64
		text string
	}
	byLang := map[string][]msg{}
	for rows.Next() {
		var m msg
		var lang string
		var sealed []byte
		if err := rows.Scan(&m.id, &lang, &m.text, &sealed); err != nil {
			rows.Close()
			return err
		}
		m.text = a.words(ctx, "rider_messages", m.id, m.text, sealed)
		byLang[lang] = append(byLang[lang], m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	done := false
	for from, list := range byLang {
		texts := make([]string, len(list))
		for i, m := range list {
			texts[i] = m.text
		}
		got, err := tr.Translate(ctx, from, j.Lang, texts)
		if err == nil && len(got) != len(list) {
			err = fmt.Errorf("rider chat: %d translations for %d texts", len(got), len(list))
		}
		if err != nil {
			if lastJobTry(ctx) {
				// tried for the last time: forget it was asked and tell the
				// pages, so "翻译" can be tapped again instead of "翻译中" for
				// good, as the store's chat (review 5b80f72 B19-4)
				if _, uerr := a.DB.Exec(ctx, `UPDATE rider_messages SET tr = tr - $2::text WHERE id = ANY($1) AND tr->>$2 = ''`,
					j.IDs, j.Lang); uerr != nil {
					return uerr
				}
				a.tellRiderChat(ctx, j.OrderID)
			}
			return err
		}
		for i, m := range list {
			s := strings.TrimSpace(got[i])
			if s == "" {
				s = m.text // nothing to show: the page shows none when it reads the same
			}
			// sealed like the words it translates (chat_seal.go)
			kept, err := a.sealTr(ctx, "rider_messages", m.id, j.Lang, s)
			if err != nil {
				return err
			}
			if _, err := a.DB.Exec(ctx, `UPDATE rider_messages SET tr = tr || jsonb_build_object($2::text, $3::text) WHERE id=$1`, m.id, j.Lang, kept); err != nil {
				return err
			}
			// the same words back are told too: the page stops "翻译中"
			// (review 5b80f72 B19-4)
			done = true
		}
	}
	if done {
		a.tellRiderChat(ctx, j.OrderID)
	}
	return nil
}

// tellRiderChat tells the pages of an order's rider chat that it changed,
// the store's read-only page too.
func (a *App) tellRiderChat(ctx context.Context, orderID int64) {
	t, err := riderThreadFor(ctx, a.DB, RiderChatViewer{Admin: true}, orderID, false)
	if err != nil {
		if err != ErrNotFound {
			log.Printf("rider chat: telling order %d: %v", orderID, err)
		}
		return
	}
	if err := notify(ctx, a.DB, Event{OrderID: t.OrderID, CustomerID: t.CustomerID, Conv: t.inboxConv(), RiderIDs: []int64{t.RiderID}, RiderTalk: t.BranchID}); err != nil {
		log.Printf("rider chat: translation of order %d: %v", orderID, err)
	}
}

// ---- blocks ----

// RiderChatBlock stops the other side from writing or calling on this order,
// or lets them again. The other side is not told; their messages just do not
// arrive.
func (a *App) RiderChatBlock(ctx context.Context, v RiderChatViewer, orderID int64, blocked bool) error {
	side := v.side()
	if side == "staff" {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := riderThreadFor(ctx, tx, v, orderID, true)
		if err != nil {
			return err
		}
		if t.former {
			return errRiderChatReplaced
		}
		col := side // customer or rider: fixed words, not input
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE rider_threads SET %[1]s_blocked_at = CASE WHEN $2 THEN COALESCE(%[1]s_blocked_at, now()) END
			WHERE order_id=$1`, col), orderID, blocked); err != nil {
			return err
		}
		return riderChatNotify(ctx, tx, t)
	})
}

// ---- reports ----

// RiderChatReport files a complaint about the conversation for the platform.
func (a *App) RiderChatReport(ctx context.Context, v RiderChatViewer, orderID int64, reason, detail string) error {
	side := v.side()
	detail = strings.TrimSpace(detail)
	if side == "staff" {
		return ErrNotFound
	}
	if !chatReportReasons[reason] {
		return ErrValidation("choose a reason")
	}
	if utf8.RuneCountInString(detail) > 500 {
		return ErrValidation("text too long")
	}
	if reason == "other" && detail == "" {
		return ErrValidation("describe the problem")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := riderThreadFor(ctx, tx, v, orderID, true); err != nil {
			return err
		}
		// one open complaint per side: a second one adds nothing for the platform
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_reports WHERE order_id=$1 AND reported_by=$2 AND resolved_at IS NULL)`,
			orderID, side).Scan(&open); err != nil || open {
			return err
		}
		var rider *int64
		if side == "rider" {
			rider = &v.RiderID
		}
		_, err := tx.Exec(ctx, `INSERT INTO rider_reports (order_id, reported_by, rider_id, reason, detail) VALUES ($1,$2,$3,$4,$5)`,
			orderID, side, rider, reason, detail)
		return err
	})
}

// ---- what is thrown away ----

// a video is kept as long as the rules of the chats' videos say
// (cleanChatVideos)
const (
	riderChatKeepDays  = 180
	riderMediaKeepDays = 90
)

// riderChatCleanup is run daily with the other clean-ups. A reported
// conversation is kept until the platform dealt with it, and a while longer.
// A message whose file is gone stays, and says that the file has expired.
var riderChatCleanup = []string{
	fmt.Sprintf(`DELETE FROM rider_media f WHERE f.kind <> 'video' AND f.created_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM rider_reports r WHERE r.order_id=f.order_id
			AND (r.resolved_at IS NULL OR r.resolved_at > now() - interval '%d days'))`, riderMediaKeepDays, chatReportKeepDays),
	// files that were uploaded and never sent
	`DELETE FROM rider_media f WHERE f.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM rider_messages m WHERE m.order_id=f.order_id AND m.token=f.token)`,
	fmt.Sprintf(`DELETE FROM rider_threads t WHERE t.last_at < now() - interval '%d days' AND t.ended_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM rider_reports r WHERE r.order_id=t.order_id
			AND (r.resolved_at IS NULL OR r.resolved_at > now() - interval '%d days'))`, riderChatKeepDays, chatReportKeepDays),
}
