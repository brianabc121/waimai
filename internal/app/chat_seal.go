package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// The words people write in conversations are kept sealed (docs/
// SECURITY_DESIGN.md §6.2.3): the column sealed of the five message tables
// (chat_messages, support_messages, rider_messages, chat_group_messages,
// deal_messages) holds a text's words with the month's chat key, bound to
// its row; body then stays empty. The lists' preview of a text is
// last_sealed, bound to its conversation; translations are sealed one by
// one in tr. What the system writes (a sticker's number, a picture's token,
// cards, codes) stays in body: the statistics and lists use it.
//
// So the database cannot search the words any more: a customer's own search
// opens their latest messages in memory (conv_find.go), and the back
// offices' lists find conversations by people, phones and orders.

// sealsWords: the kinds of message whose body is words people wrote.
func sealsWords(kind string) bool { return kind == "text" }

// sealsBody: the kinds of message (and of a list's last line) kept sealed:
// words, where someone was (a location message, the place a location card
// names), and what a poll of a group customers made asks (owngroups_poll.go).
func sealsBody(kind string) bool {
	return sealsWords(kind) || kind == "location" || kind == "card:loc" || kind == "poll" || kind == "gorder"
}

// hasLink: the words carry a link (the page of a conversation's links),
// as the page itself finds them (§6.17).
func hasLink(words string) bool { return hasLinkRe.MatchString(words) }

var hasLinkRe = regexp.MustCompile(`(?i)https?://`)

func msgWhat(table string, id int64) string {
	return table + ".sealed:" + strconv.FormatInt(id, 10)
}

func lastWhat(table string, id int64) string {
	return table + ".last_sealed:" + strconv.FormatInt(id, 10)
}

func trWhat(table string, id int64, lang string) string {
	return table + ".tr:" + strconv.FormatInt(id, 10) + ":" + lang
}

// privateWhat is what the private part of a card is bound to: a row of the
// table, and the column that keeps it.
func privateWhat(table, col string, id int64) string {
	return table + "." + col + ":" + strconv.FormatInt(id, 10)
}

// sealPrivate seals the part of a card people wrote, or that says where someone
// will be: a place to meet, who to ask for, the door of a home (review
// bea0966 B51c-12: they stood in the clear in the card's data). nil for none.
func (a *App) sealPrivate(ctx context.Context, what string, private map[string]any) ([]byte, error) {
	if len(private) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(private)
	if err != nil {
		return nil, err
	}
	return a.sealString(ctx, "chat", what, string(b))
}

// withPrivate is a card's data with its private part put back in; what no
// longer opens is left out.
func (a *App) withPrivate(ctx context.Context, what string, data, sealed []byte) json.RawMessage {
	if len(sealed) == 0 {
		return data
	}
	all := map[string]json.RawMessage{}
	_ = json.Unmarshal(data, &all)
	private := map[string]json.RawMessage{}
	if s := a.openedOr(ctx, what, sealed); s != "" {
		_ = json.Unmarshal([]byte(s), &private)
	}
	for k, v := range private {
		all[k] = v
	}
	out, err := json.Marshal(all)
	if err != nil {
		return data
	}
	return out
}

// nextID takes the number a new row of the table will have, so that its
// words can be sealed to it before it is written.
func nextID(ctx context.Context, q Querier, table string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence($1, 'id'))`, table).Scan(&id)
	return id, err
}

// keptWords is how a new message keeps its body: a text's words and a
// location go sealed (body empty), anything else as it is.
func (a *App) keptWords(ctx context.Context, table string, id int64, kind, body string) (string, []byte, error) {
	if !sealsBody(kind) || body == "" {
		return body, nil, nil
	}
	sealed, err := a.sealString(ctx, "chat", msgWhat(table, id), body)
	return "", sealed, err
}

// words is a message's words: what sealed keeps, or body for what is not
// sealed. A message whose key was destroyed, or that does not open, reads
// as nothing.
func (a *App) words(ctx context.Context, table string, id int64, body string, sealed []byte) string {
	if len(sealed) == 0 {
		return body
	}
	return a.openedOr(ctx, msgWhat(table, id), sealed)
}

// MessageWords is a message's words as one of the five tables keeps them
// (what tests and tools that read the tables need).
func (a *App) MessageWords(ctx context.Context, table string, id int64) (string, error) {
	switch table {
	case "chat_messages", "support_messages", "rider_messages", "chat_group_messages", "deal_messages":
	default:
		return "", ErrValidation("not a table of messages")
	}
	var body string
	var sealed []byte
	if err := a.DB.QueryRow(ctx, `SELECT body, sealed FROM `+table+` WHERE id=$1`, id).Scan(&body, &sealed); err != nil {
		return "", err
	}
	return a.words(ctx, table, id, body, sealed), nil
}

func (a *App) openedOr(ctx context.Context, what string, sealed []byte) string {
	s, err := a.openString(ctx, what, sealed)
	if err != nil {
		if !errors.Is(err, ErrSealedGone) {
			log.Printf("chat: %s does not open: %v", what, err)
		}
		return ""
	}
	return s
}

// keptLast is how a conversation keeps the preview of its last message:
// a text's or a place's sealed, anything else as it is.
func (a *App) keptLast(ctx context.Context, table string, id int64, kind, text string) (string, []byte, error) {
	if !sealsBody(kind) || text == "" {
		return text, nil, nil
	}
	sealed, err := a.sealString(ctx, "chat", lastWhat(table, id), text)
	return "", sealed, err
}

// lastWords is a conversation's preview of its last message.
func (a *App) lastWords(ctx context.Context, table string, id int64, text string, sealed []byte) string {
	if len(sealed) == 0 {
		return text
	}
	return a.openedOr(ctx, lastWhat(table, id), sealed)
}

// sealTr seals a translation for tr: base64, as JSON keeps it. An empty
// one (asked for, not there yet) stays empty.
func (a *App) sealTr(ctx context.Context, table string, id int64, lang, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	sealed, err := a.sealString(ctx, "chat", trWhat(table, id, lang), text)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// openTr opens a translation tr keeps.
func (a *App) openTr(ctx context.Context, table string, id int64, lang, v string) string {
	if v == "" {
		return ""
	}
	sealed, err := base64.StdEncoding.DecodeString(v)
	if err != nil || sealedKey(sealed) == 0 {
		return "" // not one this system sealed
	}
	return a.openedOr(ctx, trWhat(table, id, lang), sealed)
}

// openTrs opens all of a message's translations, as tr::text reads.
func (a *App) openTrs(ctx context.Context, table string, id int64, raw []byte) map[string]string {
	var tr map[string]string
	if json.Unmarshal(raw, &tr) != nil {
		return nil
	}
	for lang, v := range tr {
		tr[lang] = a.openTr(ctx, table, id, lang, v)
	}
	return tr
}

// ---- what outlives its key; recalled words ----

// sealedPlace is a column that holds sealed words.
type sealedPlace struct {
	table, col, idCol string
	// tr: the row also keeps translations, sealed with later keys
	tr bool
	// preview: the conversation lists' line, cleared rather than kept
	preview bool
	// beside: kept beside the words of a message, or not a message at all:
	// taking one back has its own rule (clearRecalled)
	beside bool
}

// what is what the words are bound to: msgWhat, lastWhat or privateWhat.
func (p sealedPlace) what(id int64) string {
	return p.table + "." + p.col + ":" + strconv.FormatInt(id, 10)
}

var chatSealedPlaces = []sealedPlace{
	{table: "chat_messages", col: "sealed", idCol: "id", tr: true},
	{table: "support_messages", col: "sealed", idCol: "id", tr: true},
	{table: "rider_messages", col: "sealed", idCol: "id", tr: true},
	{table: "chat_group_messages", col: "sealed", idCol: "id"},
	{table: "deal_messages", col: "sealed", idCol: "id"},
	{table: "deal_messages", col: "data_sealed", idCol: "id", beside: true},
	{table: "telegram_messages", col: "sealed", idCol: "id", tr: true},
	{table: "telegram_messages", col: "data_sealed", idCol: "id", beside: true},
	{table: "hire_applications", col: "interview_sealed", idCol: "id", beside: true},
	{table: "chat_threads", col: "last_sealed", idCol: "id", preview: true},
	{table: "support_threads", col: "last_sealed", idCol: "id", preview: true},
	{table: "rider_threads", col: "last_sealed", idCol: "order_id", preview: true},
	{table: "deal_threads", col: "last_sealed", idCol: "id", preview: true},
	{table: "telegram_chats", col: "last_sealed", idCol: "id", preview: true},
	{table: "chat_groups", col: "last_sealed", idCol: "id", preview: true},
}

// keepSurvivors runs before data keys are destroyed (destroyDataKeys). The
// messages still kept under them are kept for a reason (a report not dealt
// with yet, or a while after): their words are sealed again with this
// month's evidence key, and their translations dropped (they are made again
// when asked). A list's preview of them goes: the list shows the kind only.
func (a *App) keepSurvivors(ctx context.Context, keys []int32) error {
	prefixes := make([][]byte, len(keys))
	for i, k := range keys {
		prefixes[i] = []byte{vaultV1, byte(k >> 24), byte(k >> 16), byte(k >> 8), byte(k)}
	}
	for _, p := range chatSealedPlaces {
		under := ` WHERE substring(` + p.col + ` from 1 for 5) = ANY($1)`
		if p.preview {
			if _, err := a.DB.Exec(ctx, `UPDATE `+p.table+` SET `+p.col+`=NULL, last_text=''`+under, prefixes); err != nil {
				return err
			}
			continue
		}
		rows, err := a.DB.Query(ctx, `SELECT `+p.idCol+`, `+p.col+` FROM `+p.table+under, prefixes)
		if err != nil {
			return err
		}
		type row struct {
			id     int64
			sealed []byte
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.id, &x.sealed)
			return x, err
		})
		if err != nil {
			return err
		}
		set := p.col + `=$2`
		if p.tr {
			set += `, tr='{}'`
		}
		for _, x := range list {
			var again []byte
			plain, err := a.open(ctx, p.what(x.id), x.sealed)
			if err == nil {
				again, err = a.seal(ctx, "evidence", p.what(x.id), plain)
			}
			if err != nil {
				// what does not open now never will: it reads as expired
				log.Printf("chat: %s kept as expired: %v", p.what(x.id), err)
				again = nil
			}
			if _, err := a.DB.Exec(ctx, `UPDATE `+p.table+` SET `+set+` WHERE `+p.idCol+`=$1`, x.id, again); err != nil {
				return err
			}
		}
	}
	return nil
}

// recallKeepDays: a recalled message's words are kept this long, for a
// report of what was taken back, then cleared (SEC-19, Q10).
const recallKeepDays = 30

// clearRecalled takes the words out of messages recalled more than
// recallKeepDays ago (run daily with the other clean-ups); "recalled" stays.
func (a *App) clearRecalled(ctx context.Context) error {
	for _, p := range chatSealedPlaces {
		if p.preview || p.beside {
			continue
		}
		set := `sealed=NULL, body=''`
		if p.tr {
			set += `, tr='{}'`
		}
		if p.table == "deal_messages" {
			set += `, data='{}', data_sealed=NULL`
		}
		if p.table == "telegram_messages" {
			set += `, data_sealed=NULL`
		}
		if _, err := a.DB.Exec(ctx, `UPDATE `+p.table+` SET `+set+`
			WHERE recalled_at < now() - make_interval(days => $1) AND (sealed IS NOT NULL OR body <> '')`, recallKeepDays); err != nil {
			return err
		}
	}
	return nil
}
