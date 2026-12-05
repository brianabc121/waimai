package app

import (
	"context"
	"strings"
	"unicode/utf8"
)

// What a customer's reminder shows of a message (docs/IM_UX_DESIGN.md §7.2,
// Q15): "一品湘：好的，马上给您换成可乐", the first 40 characters of the
// other side's last message, or a word in brackets for a picture, a voice
// message and the like. A customer who switched it off in the message
// settings gets "一品湘 sent you a message" as before. Texts never carry
// what was written.

const pushPreviewRunes = 40

// pushKindKeys name the words in brackets.
var pushKindKeys = map[string]string{
	"image": "sys.push.kind.image", "voice": "sys.push.kind.voice", "video": "sys.push.kind.video",
	"sticker": "sys.push.kind.sticker", "cards": "sys.push.kind.card", "order": "sys.push.kind.order",
}

// previewOf is the preview of one message: a text, or the key of a word.
func previewOf(kind, body string) (text, key string) {
	switch kind {
	case "text", "system":
		body = strings.Join(strings.Fields(body), " ")
		if body == "" {
			return "", ""
		}
		if utf8.RuneCountInString(body) > pushPreviewRunes {
			r := []rune(body)
			body = string(r[:pushPreviewRunes]) + "…"
		}
		return body, ""
	}
	return "", pushKindKeys[kind]
}

// pushPreview puts the preview of the last message the other side wrote in
// the conversation (table chat_messages or support_messages, senders as a
// SQL list) into m's body, when the customer wants previews. A recalled or
// unknown message leaves m as it is.
func (a *App) pushPreview(ctx context.Context, customerID int64, table string, threadID int64, senders string, m *PushMessage) error {
	var on bool
	if err := a.DB.QueryRow(ctx, `SELECT push_preview FROM customers WHERE id=$1`, customerID).Scan(&on); err != nil || !on {
		return err
	}
	var kind, body string
	var recalled bool
	var id int64
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT id, kind, body, recalled_at IS NOT NULL, sealed FROM `+table+`
		WHERE thread_id=$1 AND sender IN (`+senders+`) ORDER BY id DESC LIMIT 1`, threadID).Scan(&id, &kind, &body, &recalled, &sealed)
	if isNoRows(err) || recalled {
		return nil
	}
	if err != nil {
		return err
	}
	body = a.words(ctx, table, id, body, sealed)
	text, key := previewOf(kind, body)
	switch {
	case text != "":
		m.Body, m.BodyKey = text, ""
	case key != "":
		m.BodyKey = key
	}
	return nil
}
