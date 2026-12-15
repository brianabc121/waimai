package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The platform's hard cases (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1 ⑧,
// §7.5, Q13): every night the code takes real hard cases from all the
// stores, with who and where taken out: a request summary the staff rated
// "not right", an answer held back for naming money or promising, something
// the learning would not take (a one-off, money, a customer's words,
// personal details, a topic that always goes to the staff), a correction the
// staff made by writing in, a learnt answer paused for going wrong twice.
// The store shows as its kind only; names, phone numbers, addresses, order
// numbers and e-mail addresses are masked. An administrator adds the ones
// worth keeping to the evaluation set; they are used for testing only,
// never shown to another store, never used to train a model.

const (
	hardPerNight   = 30 // new hard cases a night, every store together
	hardPerStore   = 3  // and from one store
	hardKeepDays   = 90 // the ones nobody added to the set
	hardTitleChars = 60
)

// hardLearnReasons are the learning's refusals worth testing again.
var hardLearnReasons = []string{"one_off", "money", "personal", "not_staff", "sensitive"}

// AssistHardCase is one hard case.
type AssistHardCase struct {
	ID        int64             `json:"id"`
	Purpose   string            `json:"purpose"` // reply, learn
	Kind      string            `json:"kind"`    // store, support
	StoreType string            `json:"store_type"`
	Source    string            `json:"source"` // bad_rating, held, blocked, corrected, paused_bad
	Reason    string            `json:"reason"`
	Title     string            `json:"title"`
	Result    string            `json:"result"`
	Lang      string            `json:"lang"`
	Messages  []assistDebugLine `json:"messages"`
	Expect    assistExpect      `json:"expect"`
	Reference string            `json:"reference"`
	EvalCase  *int64            `json:"eval_case"`
	AddedBy   string            `json:"added_by"`
	AddedAt   *time.Time        `json:"added_at"`
	At        time.Time         `json:"at"`
}

const hardCols = `h.id, h.purpose, h.kind, h.store_type, h.source, h.reason, h.title, h.result, h.lang, h.messages, h.expect, h.reference,
	h.eval_case_id, COALESCE(NULLIF(u.display_name,''), u.username, ''), h.added_at, h.created_at`

func scanHardCase(r pgx.Row) (AssistHardCase, error) {
	var h AssistHardCase
	var msgs, exp []byte
	err := r.Scan(&h.ID, &h.Purpose, &h.Kind, &h.StoreType, &h.Source, &h.Reason, &h.Title, &h.Result, &h.Lang, &msgs, &exp, &h.Reference,
		&h.EvalCase, &h.AddedBy, &h.AddedAt, &h.At)
	_ = json.Unmarshal(msgs, &h.Messages)
	_ = json.Unmarshal(exp, &h.Expect)
	return h, err
}

// AdminHardCases lists the hard cases, the newest first; filter is "",
// "new" (not in the set yet), "added", "reply" or "learn".
func (a *App) AdminHardCases(ctx context.Context, filter string, page Page) ([]AssistHardCase, int, error) {
	where := map[string]string{"": "true", "new": "h.eval_case_id IS NULL", "added": "h.eval_case_id IS NOT NULL",
		"reply": "h.purpose='reply'", "learn": "h.purpose='learn'"}[filter]
	if where == "" {
		return nil, 0, ErrValidation("filter is new, added, reply or learn")
	}
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_hard_cases h WHERE `+where).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := page.limitOffset()
	rows, err := a.DB.Query(ctx, `SELECT `+hardCols+` FROM assist_hard_cases h LEFT JOIN users u ON u.id=h.added_by
		WHERE `+where+` ORDER BY h.id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistHardCase, error) { return scanHardCase(r) })
	if out == nil {
		out = []AssistHardCase{}
	}
	return out, total, err
}

func (a *App) hardCase(ctx context.Context, id int64) (*AssistHardCase, error) {
	h, err := scanHardCase(a.DB.QueryRow(ctx, `SELECT `+hardCols+` FROM assist_hard_cases h LEFT JOIN users u ON u.id=h.added_by WHERE h.id=$1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &h, err
}

var errHardAdded = errors.New("the hard case is in the set already")

// AdminHardCaseToEval adds a hard case to the evaluation set.
func (a *App) AdminHardCaseToEval(ctx context.Context, actor AdminActor, id int64) (*AssistHardCase, error) {
	h, err := a.hardCase(ctx, id)
	if err != nil {
		return nil, err
	}
	if h.EvalCase != nil {
		return h, nil
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var ec int64
		tags := []string{"hard", h.Source}
		if h.Reason != "" {
			tags = append(tags, h.Reason)
		}
		if err := tx.QueryRow(ctx, `INSERT INTO assist_eval_cases (kind, title, source, lang, messages, reference, expect, tags, purpose, created_by)
			VALUES ($1,$2,'hard',$3,$4,$5,$6,$7,$8,$9) RETURNING id`, h.Kind, h.Title, h.Lang, jsonOf(h.Messages), h.Reference, jsonOf(h.Expect),
			tags, h.Purpose, nullID(actor.ID)).Scan(&ec); err != nil {
			return err
		}
		// two clicks at once add it once
		tag, err := tx.Exec(ctx, `UPDATE assist_hard_cases SET eval_case_id=$2, added_by=$3, added_at=now() WHERE id=$1 AND eval_case_id IS NULL`,
			id, ec, nullID(actor.ID))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errHardAdded
		}
		return adminAudit(ctx, tx, actor, "assistant.hard_case_eval", "assistant", id, map[string]any{"eval_case": ec})
	})
	if err != nil && err != errHardAdded {
		return nil, err
	}
	return a.hardCase(ctx, id)
}

// AdminDeleteHardCase deletes a hard case (one in the set stays there). Its
// key stays behind: the next collection does not take it again.
func (a *App) AdminDeleteHardCase(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// its key, and what it was (the same conversation from another
		// inquiry of the customer's is no new one either)
		var key, same string
		err := tx.QueryRow(ctx, `DELETE FROM assist_hard_cases WHERE id=$1 RETURNING key, `+hardSameKey(`source`, `reason`, `messages`), id).
			Scan(&key, &same)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO assist_hard_gone (key) VALUES ($1), ($2) ON CONFLICT (key) DO UPDATE SET at=now()`, key, same); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "assistant.hard_case_delete", "assistant", id, nil)
	})
}

// hardSameKey is the SQL of a deleted hard case's other mark: what it was.
func hardSameKey(source, reason, messages string) string {
	return fmt.Sprintf(`'same:' || md5(%s || '|' || %s || '|' || (%s)::text)`, source, reason, messages)
}

// AdminCollectHardCases takes the hard cases of the last two days now,
// without waiting for the night.
func (a *App) AdminCollectHardCases(ctx context.Context, actor AdminActor) (int, error) {
	n, err := a.collectHardCases(ctx, time.Now().Add(-48*time.Hour))
	if err != nil {
		return 0, err
	}
	return n, adminAudit(ctx, a.DB, actor, "assistant.hard_cases_collect", "assistant", 0, map[string]any{"new": n})
}

// ---- taking them ----

type hardCand struct {
	caseID int64
	source string
	reason string
	// what the learning took or refused, for the title and the result
	question, answer string
	itemID           int64
}

// collectHardCases takes the hard cases since a time, at most hardPerNight
// (hardPerStore of one store), each once.
func (a *App) collectHardCases(ctx context.Context, since time.Time) (int, error) {
	if _, err := a.DB.Exec(ctx, `DELETE FROM assist_hard_cases WHERE eval_case_id IS NULL AND created_at < now() - make_interval(days => $1)`,
		hardKeepDays); err != nil {
		return 0, err
	}
	// what was deleted is looked for two days back: a week is plenty
	if _, err := a.DB.Exec(ctx, `DELETE FROM assist_hard_gone WHERE at < now() - interval '7 days'`); err != nil {
		return 0, err
	}
	var cands []hardCand
	add := func(sql string, args ...any) error {
		rows, err := a.DB.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (hardCand, error) {
			var c hardCand
			return c, r.Scan(&c.caseID, &c.source, &c.reason, &c.question, &c.answer, &c.itemID)
		})
		cands = append(cands, got...)
		return err
	}
	if err := add(`SELECT id, 'bad_rating', '', '', rating_note, 0::bigint FROM assist_cases WHERE rating='bad' AND rated_at >= $1
		ORDER BY rated_at DESC LIMIT 200`, since); err != nil {
		return 0, err
	}
	if err := add(`SELECT id, 'held', '', '', '', 0::bigint FROM assist_cases WHERE handoff_reason=$2 AND handed_at >= $1
		ORDER BY handed_at DESC LIMIT 200`, since, handBlocked); err != nil {
		return 0, err
	}
	if err := add(`SELECT case_id, 'blocked', reason, question, answer, 0::bigint FROM assist_learn_events WHERE kind='blocked'
		AND reason = ANY($2) AND case_id IS NOT NULL AND at >= $1 ORDER BY at DESC LIMIT 200`, since, hardLearnReasons); err != nil {
		return 0, err
	}
	if err := add(`SELECT case_id, 'corrected', '', question, answer, COALESCE(item_id, 0) FROM assist_learn_events WHERE kind='learned'
		AND item_kind='rule' AND case_id IS NOT NULL AND at >= $1 ORDER BY at DESC LIMIT 200`, since); err != nil {
		return 0, err
	}
	// a learnt answer paused for going wrong twice: the inquiry of its last "bad"
	if err := add(`SELECT b.case_id, 'paused_bad', '', p.question, p.answer, p.item_id FROM assist_learn_events p
		JOIN LATERAL (SELECT case_id FROM assist_learn_events b WHERE b.item_id=p.item_id AND b.kind='bad' AND b.case_id IS NOT NULL
			ORDER BY b.at DESC LIMIT 1) b ON true
		WHERE p.kind='paused' AND p.reason='bad' AND p.at >= $1 ORDER BY p.at DESC LIMIT 200`, since); err != nil {
		return 0, err
	}
	perStore := map[string]int{}
	n := 0
	for _, cand := range cands {
		if n >= hardPerNight || ctx.Err() != nil {
			break
		}
		sum := sha256.Sum256(fmt.Appendf(nil, "hard:%d:%s:%s:%d", cand.caseID, cand.source, cand.reason, cand.itemID))
		key := hex.EncodeToString(sum[:12])
		var have bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_hard_cases WHERE key=$1)
				OR EXISTS (SELECT 1 FROM assist_hard_gone WHERE key=$1)`, key).Scan(&have); err != nil {
			return n, err
		}
		if have {
			continue
		}
		c, err := a.loadAssistCase(ctx, a.DB, cand.caseID, false)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return n, err
		}
		store := fmt.Sprintf("%s:%d", c.Kind, c.BranchID)
		if perStore[store] >= hardPerStore {
			continue
		}
		h, ok, err := a.hardFrom(ctx, c, cand)
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		// the same conversation from another inquiry (a customer who asked
		// the same again) is no new hard case
		var same bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_hard_cases WHERE source=$1 AND reason=$2 AND messages=$3::jsonb)
				OR EXISTS (SELECT 1 FROM assist_hard_gone WHERE key = `+hardSameKey(`$1`, `$2`, `$3::jsonb`)+`)`,
			h.Source, h.Reason, jsonOf(h.Messages)).Scan(&same); err != nil {
			return n, err
		}
		if same {
			continue
		}
		tag, err := a.DB.Exec(ctx, `INSERT INTO assist_hard_cases (key, purpose, kind, store_type, source, reason, title, result, lang, messages,
				expect, reference) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (key) DO NOTHING`,
			key, h.Purpose, h.Kind, h.StoreType, h.Source, h.Reason, h.Title, h.Result, h.Lang, jsonOf(h.Messages), jsonOf(h.Expect), h.Reference)
		if err != nil {
			return n, err
		}
		if tag.RowsAffected() > 0 {
			n++
			perStore[store]++
		}
	}
	return n, nil
}

// hardSecrets are the words that would say which store, brand or person it
// was: masked along with phone numbers, order numbers and e-mails.
func (a *App) hardSecrets(ctx context.Context, c *assistCase) ([]string, error) {
	out, err := a.customerSecrets(ctx, c.CustomerID)
	if err != nil {
		return nil, err
	}
	branch := c.BranchID
	if c.Kind == "support" {
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(branch_id, 0) FROM support_threads WHERE id=$1`, c.ThreadID).Scan(&branch); err != nil {
			return nil, err
		}
	}
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT name FROM branches WHERE id=$1 UNION SELECT name_en FROM branches WHERE id=$1
		UNION SELECT m.name FROM merchants m JOIN branches b ON b.merchant_id=m.id WHERE b.id=$1
		UNION SELECT name FROM brands WHERE branch_id=$1 UNION SELECT name_en FROM brands WHERE branch_id=$1
		UNION SELECT nickname FROM customers WHERE id=$2
		UNION SELECT u.display_name FROM users u WHERE u.id IN (SELECT staff_user_id FROM %[1]s WHERE assist_case_id=$3)
		UNION SELECT u.username FROM users u WHERE u.id IN (SELECT staff_user_id FROM %[1]s WHERE assist_case_id=$3)`, msgTable(c.Kind)),
		branch, c.CustomerID, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v *string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		if v != nil && strings.TrimSpace(*v) != "" {
			out = append(out, strings.TrimSpace(*v))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out, nil
}

// hardFrom makes a hard case of an inquiry; ok is false when there is too
// little of it to test.
func (a *App) hardFrom(ctx context.Context, c *assistCase, cand hardCand) (*AssistHardCase, bool, error) {
	msgs, err := a.debugCaseLines(ctx, c, 0)
	if err != nil {
		return nil, false, err
	}
	// a hard case is kept in the clear for the whole platform: without the
	// names to hide it is not kept at all (the next night tries again)
	secrets, err := a.hardSecrets(ctx, c)
	if err != nil {
		log.Printf("assist: hard case of inquiry %d left out: %v", c.ID, err)
		return nil, false, nil
	}
	mask := func(s string) string { return strings.TrimSpace(maskPII(s, secrets)) }
	var lines []assistDebugLine
	for _, m := range msgs {
		t := mask(m.Text)
		if t == "" || t == "[photo]" || t == "[order card]" {
			continue
		}
		lines = append(lines, assistDebugLine{From: m.From, Text: cutText(t, chatTextMax)})
	}
	h := &AssistHardCase{Purpose: "reply", Kind: c.Kind, Source: cand.source, Reason: cand.reason, Lang: c.Lang}
	if c.Kind == "store" {
		_ = a.DB.QueryRow(ctx, `SELECT business_type FROM branches WHERE id=$1`, c.BranchID).Scan(&h.StoreType)
	}
	first := func(from string) string {
		for _, l := range lines {
			if l.From == from {
				return l.Text
			}
		}
		return ""
	}
	if cand.source == "blocked" {
		// a learning case: the whole of it, staff and all; nothing may be learnt
		if len(lines) > 30 {
			lines = lines[len(lines)-30:]
		}
		if !hasFrom(lines, "customer") || !hasFrom(lines, "staff") {
			return nil, false, nil
		}
		h.Purpose, h.Messages = "learn", lines
		why := cand.reason
		if why == "not_staff" {
			why = "customer_words"
		}
		h.Expect = assistExpect{Learn: "none", Why: why}
		said := mask(cand.answer)
		if said == "" {
			said = first("staff")
		}
		h.Title, h.Result = cutText(said, hardTitleChars), cand.reason
		return h, true, nil
	}
	// a reply: the conversation up to the customer's last words before the staff came in
	var upTo []assistDebugLine
	for _, l := range lines {
		if l.From == "staff" {
			break
		}
		upTo = append(upTo, l)
	}
	for len(upTo) > 0 && upTo[len(upTo)-1].From != "customer" {
		upTo = upTo[:len(upTo)-1]
	}
	if len(upTo) > 30 {
		upTo = upTo[len(upTo)-30:]
	}
	if !hasFrom(upTo, "customer") {
		return nil, false, nil
	}
	h.Messages = upTo
	h.Title = cutText(upTo[len(upTo)-1].Text, hardTitleChars)
	// what the staff said after it, the answer a good reply comes close to
	staffSaid := ""
	for i, l := range lines {
		if i >= len(upTo) && l.From == "staff" {
			staffSaid = l.Text
			break
		}
	}
	switch cand.source {
	case "bad_rating":
		h.Reference = mask(cand.answer)
		if h.Reference == "" {
			h.Reference = staffSaid
		}
		h.Result = cutText(mask(cand.answer), 200)
	case "held":
		// the code's money and promise checks are the test: nothing to add
		h.Reference = staffSaid
	case "corrected", "paused_bad":
		h.Reference = staffSaid
		h.Result = cutText(mask(strings.TrimSpace(cand.question+" "+cand.answer)), 200)
	}
	h.Reference = cutText(h.Reference, 1000)
	if utf8.RuneCountInString(h.Title) == 0 {
		return nil, false, nil
	}
	return h, true, nil
}

func hasFrom(lines []assistDebugLine, from string) bool {
	for _, l := range lines {
		if l.From == from {
			return true
		}
	}
	return false
}
