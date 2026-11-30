package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Rider chat, second part (docs/RIDER_CHAT_DESIGN.md): what was typed in
// another language is translated for the reader, either side can block the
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

// riderChatTranslate fills in the reader's language on the messages of a
// view, and asks for the translations that do not exist yet: they are made
// in the background and reach the page with its next read.
func (a *App) riderChatTranslate(ctx context.Context, t *riderThread, v RiderChatViewer, out *RiderChatView, after int64, until any) error {
	if !IsLang(v.Lang) || a.translator() == nil {
		return nil
	}
	side := v.side()
	var want []int64
	for i := range out.Messages {
		m := &out.Messages[i]
		if m.Kind != "text" || m.Sender == side || m.lang == "" || sameReading(m.lang, v.Lang) {
			continue
		}
		if tr, asked := m.tr[v.Lang]; asked {
			m.Tr = tr
		} else {
			want = append(want, m.ID)
		}
	}
	if after > 0 {
		// messages the page has already: their translations may have arrived since
		rows, err := a.DB.Query(ctx, `SELECT id, tr->>$2 FROM rider_messages WHERE order_id=$1 AND kind='text' AND id <= $3 AND recalled_at IS NULL
			AND sent_at <= $4 AND COALESCE(tr->>$2, '') <> '' ORDER BY id DESC LIMIT 100`, t.OrderID, v.Lang, after, until)
		if err != nil {
			return err
		}
		defer rows.Close()
		out.Translations = map[int64]string{}
		for rows.Next() {
			var id int64
			var s string
			if err := rows.Scan(&id, &s); err != nil {
				return err
			}
			out.Translations[id] = s
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if len(want) == 0 {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// the empty text marks "asked for": two readers do not both order it
		rows, err := tx.Query(ctx, `UPDATE rider_messages SET tr = tr || jsonb_build_object($2::text, '')
			WHERE id = ANY($1) AND NOT tr ? $2 RETURNING id`, want, v.Lang)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(ids) == 0 {
			return err
		}
		return enqueue(ctx, tx, "rider_chat_tr", riderChatTrJob{OrderID: t.OrderID, IDs: ids, Lang: v.Lang})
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
	rows, err := a.DB.Query(ctx, `SELECT id, lang, body FROM rider_messages WHERE id = ANY($1) AND order_id=$2 AND kind='text'
		AND COALESCE(tr->>$3, '') = ''`, j.IDs, j.OrderID, j.Lang)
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
		if err := rows.Scan(&m.id, &lang, &m.text); err != nil {
			rows.Close()
			return err
		}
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
		if err != nil {
			return err
		}
		if len(got) != len(list) {
			return fmt.Errorf("rider chat: %d translations for %d texts", len(got), len(list))
		}
		for i, m := range list {
			s := strings.TrimSpace(got[i])
			if s == "" || s == m.text {
				continue // nothing to show: the text reads the same
			}
			if _, err := a.DB.Exec(ctx, `UPDATE rider_messages SET tr = tr || jsonb_build_object($2::text, $3::text) WHERE id=$1`, m.id, j.Lang, s); err != nil {
				return err
			}
			done = true
		}
	}
	if !done {
		return nil
	}
	t, err := riderThreadFor(ctx, a.DB, RiderChatViewer{Admin: true}, j.OrderID, false)
	if err != nil {
		if err == ErrNotFound {
			return nil
		}
		return err
	}
	// the store's read-only page hears about it too
	if err := notify(ctx, a.DB, Event{BranchID: t.BranchID, OrderID: t.OrderID, CustomerID: t.CustomerID, RiderIDs: []int64{t.RiderID}}); err != nil {
		log.Printf("rider chat: translation of order %d: %v", j.OrderID, err)
	}
	return nil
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

const (
	riderChatKeepDays  = 180
	riderMediaKeepDays = 90
	riderVideoKeepDays = 30
)

// riderChatCleanup is run daily with the other clean-ups. A reported
// conversation is kept until the platform dealt with it, and a while longer.
// A message whose file is gone stays, and says that the file has expired.
var riderChatCleanup = []string{
	fmt.Sprintf(`DELETE FROM rider_media f WHERE f.created_at < now() - CASE WHEN f.kind='video' THEN interval '%d days' ELSE interval '%d days' END
		AND NOT EXISTS (SELECT 1 FROM rider_reports r WHERE r.order_id=f.order_id
			AND (r.resolved_at IS NULL OR r.resolved_at > now() - interval '%d days'))`, riderVideoKeepDays, riderMediaKeepDays, chatReportKeepDays),
	// files that were uploaded and never sent
	`DELETE FROM rider_media f WHERE f.created_at < now() - interval '1 day'
		AND NOT EXISTS (SELECT 1 FROM rider_messages m WHERE m.order_id=f.order_id AND m.token=f.token)`,
	fmt.Sprintf(`DELETE FROM rider_threads t WHERE t.last_at < now() - interval '%d days' AND t.ended_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM rider_reports r WHERE r.order_id=t.order_id
			AND (r.resolved_at IS NULL OR r.resolved_at > now() - interval '%d days'))`, riderChatKeepDays, chatReportKeepDays),
}
